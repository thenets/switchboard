package main

// Running as a service (docs/production.md, step 2): serve's log,
// waiting for Docker, `switchboard install`, `uninstall`, `doctor` and
// `logs`.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/client"
	"switchboard/internal/doctor"
	"switchboard/internal/host"
	"switchboard/internal/logx"
	"switchboard/internal/server"
	"switchboard/internal/service"
	"switchboard/internal/version"
)

// ---- serve's log ----

// startServeLog points serve's logging at path ("-": stderr): log/slog
// with a text handler becomes the default logger (so the standard log
// package's lines go there too), and, for a file, os.Stderr is piped into
// it line by line, so the older fmt.Fprintln(os.Stderr, …) lines land in
// the same file. What bypasses os.Stderr (a Go panic, written to fd 2)
// still reaches the real stderr: under a service manager, the crash log.
// stop undoes it all and flushes; call it before printing serve's error.
func startServeLog(path string) (stop func(), err error) {
	if path == "-" {
		slog.SetDefault(logx.New(os.Stderr))
		return func() {}, nil
	}
	w, err := logx.Open(path)
	if err != nil {
		return nil, fmt.Errorf("log %s: %w", path, err)
	}
	logger := logx.New(w)
	slog.SetDefault(logger)
	orig := os.Stderr
	pr, pw, err := os.Pipe()
	if err != nil {
		w.Close()
		return nil, err
	}
	fmt.Fprintf(orig, "switchboard: logging to %s (switchboard logs -f)\n", path)
	os.Stderr = pw
	done := make(chan struct{})
	go func() {
		defer close(done)
		lw := &logx.LineWriter{Log: logger, Level: slog.LevelInfo}
		_, _ = io.Copy(lw, pr)
		lw.Flush()
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			os.Stderr = orig
			pw.Close()
			<-done
			pr.Close()
			w.Close()
		})
	}, nil
}

// dockerRetryFirst is the first wait before trying Docker again; it
// doubles up to a minute.
var dockerRetryFirst = 5 * time.Second

// prepareSandbox gets the Docker side ready, waiting for Docker when it is
// not up yet (Colima still starting after a login): it tries at once, then
// in the background with a backoff from 5 s to 1 min until it works or ctx
// ends. Meanwhile serve runs, /health's docker check fails, and container
// sessions refuse to start with the reason. ok is called once it is ready.
func prepareSandbox(ctx context.Context, prepare func() error, ok func()) {
	err := prepare()
	if err == nil {
		ok()
		return
	}
	slog.Warn("sandbox not ready; waiting for Docker (container sessions can't start until then)", "err", err)
	wait := dockerRetryFirst
	go func() {
		for attempt := 2; ; attempt++ {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			err := prepare()
			if err == nil {
				slog.Info("sandbox ready after waiting for Docker", "attempt", attempt)
				ok()
				return
			}
			wait = min(wait*2, time.Minute)
			slog.Warn("still waiting for Docker", "attempt", attempt, "next_in", wait.String(), "err", err)
		}
	}()
}

// ---- install, uninstall ----

func userLayout() service.Layout {
	home, _ := os.UserHomeDir()
	data := filepath.Join(home, ".local", "share")
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		data = d
	}
	cfg := filepath.Join(home, ".config")
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		cfg = d
	}
	return service.Layout{
		GOOS: runtime.GOOS, Home: home, UID: os.Getuid(),
		DataDir: filepath.Join(data, "switchboard"), ConfigHome: cfg, LogDir: logx.Dir(),
	}
}

// serviceEnv is the service's environment: a PATH with Homebrew, and the
// XDG folders this shell uses (so the service finds the same state).
func serviceEnv() map[string]string {
	env := map[string]string{"PATH": service.DefaultPATH}
	if runtime.GOOS != "darwin" {
		env["PATH"] = service.LinuxPATH
	}
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "SWITCHBOARD_ASR_WORKER", "SWITCHBOARD_TTS_WORKER"} {
		if v := os.Getenv(k); v != "" {
			env[k] = v
		}
	}
	return env
}

func loginName() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return os.Getenv("USER")
}

func cmdInstall(args []string) error {
	fs := flag.NewFlagSet("install", flag.ExitOnError)
	lan := fs.Bool("lan", false, "serve --lan: also listen on this machine's private LAN/Tailscale addresses")
	anyAddr := fs.Bool("any-address", false, "serve --any-address: RISKY, listen on every address, public ones too (docs/security.md)")
	var addrs []string
	fs.Func("addr", "serve --addr, repeatable", func(v string) error { addrs = append(addrs, v); return nil })
	binary := fs.String("binary", "", "the switchboard binary to install (default: this one)")
	noCopy := fs.Bool("no-copy", false, "run --binary where it is instead of a copy under ~/.local/share/switchboard/versions")
	logFile := fs.String("log", "", "serve --log FILE (default "+logx.DefaultPath()+")")
	dry := fs.Bool("dry-run", false, "print what it would do, change nothing")
	takeover := fs.Bool("takeover", false, "stop a server started by hand (SIGTERM, graceful) instead of refusing")
	uninstall := fs.Bool("uninstall", false, "unload and remove the service instead (same as switchboard uninstall)")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: switchboard install [--lan | --any-address] [--addr A]... [--binary PATH] [--no-copy] [--log FILE] [--dry-run] [--takeover] [-- SERVE-FLAGS...]")
		fs.PrintDefaults()
	}
	_ = fs.Parse(args)
	if *uninstall {
		return runUninstall(*dry)
	}
	serveArgs := []string{}
	if *lan && *anyAddr {
		return errors.New("--any-address already listens on every address: drop --lan")
	}
	if *lan {
		serveArgs = append(serveArgs, "--lan")
	}
	if *anyAddr {
		warnAnyAddress(os.Stdout)
		serveArgs = append(serveArgs, "--any-address")
	}
	for _, a := range addrs {
		serveArgs = append(serveArgs, "--addr", a)
	}
	addr := defaultAddr
	fixed, _ := privateListeners(addrs)
	if h, _, err := net.SplitHostPort(fixed[0]); err == nil && (h == "localhost" || net.ParseIP(h).IsLoopback()) {
		addr = fixed[0]
	}
	if *logFile != "" {
		abs, err := filepath.Abs(*logFile)
		if err != nil {
			return err
		}
		serveArgs = append(serveArgs, "--log", abs)
	}
	serveArgs = append(serveArgs, fs.Args()...) // after --
	bin := *binary
	if bin == "" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		bin, _ = filepath.EvalSymlinks(exe)
	}
	opts := service.InstallOptions{
		Layout: userLayout(), Binary: bin, NoCopy: *noCopy, ServeArgs: serveArgs, Addr: addr,
		Env: serviceEnv(), Takeover: *takeover, User: loginName(),
	}
	plan, err := service.PlanInstall(opts, service.RealSystem())
	if errors.Is(err, service.ErrBusy) && *dry {
		// Show the plan anyway, as --takeover would run it.
		fmt.Printf("%v\n\nWith --takeover, ", err)
		opts.Takeover = true
		plan, err = service.PlanInstall(opts, service.RealSystem())
	}
	if err != nil {
		return err
	}
	if *dry {
		plan.Print(os.Stdout)
		return nil
	}
	return plan.Execute(os.Stdout)
}

// cmdUninstall stops and removes the service and the installed binaries;
// --purge also deletes the state, the config and the logs (docs/install.md,
// "Uninstall").
func cmdUninstall(args []string) error {
	fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
	dry := fs.Bool("dry-run", false, "print what it would do, change nothing")
	keepBin := fs.Bool("keep-binaries", false, "remove only the service; keep the installed versions")
	purge := fs.Bool("purge", false, "also delete the state (sessions, pairings), the config (the API key) and the logs")
	yes := fs.Bool("yes", false, "--purge: do not ask")
	state := fs.String("state", defaultStateDir(), "the server's state directory (--purge)")
	_ = fs.Parse(args)
	home, _ := os.UserHomeDir()
	l := userLayout()
	plan, err := service.PlanUninstallWith(l, service.RealSystem(), service.UninstallOptions{
		Binaries: !*keepBin, BinLink: filepath.Join(home, ".local", "bin", "switchboard"),
		Purge: *purge, StateDir: *state, ConfigDir: configDir(),
	})
	if err != nil {
		return err
	}
	if *dry {
		plan.Print(os.Stdout)
		return nil
	}
	if *purge && !*yes {
		plan.Print(os.Stdout)
		fmt.Print("\n--purge deletes every session record, every paired device and the API key; this can't be undone. Go on? [y/N] ")
		var a string
		fmt.Scanln(&a)
		if a != "y" && a != "Y" && a != "yes" {
			return errors.New("nothing removed")
		}
	}
	fmt.Println()
	return plan.Execute(os.Stdout)
}

func runUninstall(dry bool) error {
	plan, err := service.PlanUninstall(userLayout(), service.RealSystem())
	if err != nil {
		return err
	}
	if dry {
		plan.Print(os.Stdout)
		return nil
	}
	return plan.Execute(os.Stdout)
}

// ---- doctor ----

func cmdDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	state := fs.String("state", defaultStateDir(), "the server's state directory")
	agentsDir := fs.String("agents", filepath.Join(configDir(), "agents"), "extra agent key files")
	_ = fs.Parse(args)

	var images []string
	var codexHome string
	if defs, err := agent.LoadAll(*agentsDir); err == nil {
		codexHome = defs["codex"].CodexDir(configDir())
		seen := map[string]bool{}
		for _, n := range agent.Names(defs) {
			if d := defs[n]; d.Container != nil && !seen[d.Container.Image] {
				seen[d.Container.Image] = true
				images = append(images, d.Container.Image)
			}
		}
	}
	var addrs []doctor.NetAddr
	_, port, _ := net.SplitHostPort(defaultAddr)
	for _, a := range server.Classify(server.Interfaces()) {
		if a.Class == server.ClassLoopback || a.IP.IsLinkLocalUnicast() {
			continue
		}
		addrs = append(addrs, doctor.NetAddr{Addr: net.JoinHostPort(a.IP.String(), port), Class: string(a.Class), Serve: a.Servable()})
	}
	sys := service.RealSystem()
	e := doctor.Env{
		GOOS: runtime.GOOS, User: loginName(), Version: version.Version,
		StateDir: *state, ConfigDir: configDir(), RepoDir: repoDir(), Layout: userLayout(),
		Addr: defaultAddr, Addrs: addrs, Images: images, CodexHome: codexHome, Registry: host.ImageRegistry(version.ReleaseRepo),
		LookPath: exec.LookPath, Run: timeoutRunner{10 * time.Second}, Stat: os.Stat, Busy: sys.Busy,
		Health: localHealth, FreeBytes: freeBytes,
	}
	rs := doctor.Run(e)
	doctor.Print(os.Stdout, rs)
	if fails, _ := doctor.Count(rs); fails > 0 {
		os.Exit(1)
	}
	return nil
}

// timeoutRunner runs a command with a deadline (a hung docker must not
// hang doctor).
type timeoutRunner struct{ d time.Duration }

func (r timeoutRunner) Run(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), r.d)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// repoDir is the checkout this binary sits in (bin/switchboard beside a
// Makefile), for the `make agent-images` fix. "" otherwise.
func repoDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	exe, _ = filepath.EvalSymlinks(exe)
	dir := filepath.Dir(filepath.Dir(exe))
	if _, err := os.Stat(filepath.Join(dir, "Makefile")); err == nil {
		if _, err := os.Stat(filepath.Join(dir, "cmd", "switchboard")); err == nil {
			return dir
		}
	}
	return ""
}

// localHealth asks the server on this machine for GET /health: open on
// loopback, so no token is sent; the TLS pin comes from this Mac's
// client.json.
func localHealth() (doctor.HealthReport, error) {
	cred, err := client.LoadCredentials(clientConfigPath())
	if err != nil {
		return doctor.HealthReport{}, err
	}
	if cred.Pin == "" {
		return doctor.HealthReport{}, fmt.Errorf("no TLS pin in %s yet (serve writes it)", clientConfigPath())
	}
	c, err := client.New(client.Credentials{URL: cred.URL, Pin: cred.Pin})
	if err != nil {
		return doctor.HealthReport{}, err
	}
	c.HTTP.Timeout = 5 * time.Second
	code, body, err := c.Get("/health")
	if err != nil {
		return doctor.HealthReport{}, err
	}
	var h server.Health
	if err := json.Unmarshal(body, &h); err != nil || (code != http.StatusOK && code != http.StatusServiceUnavailable) {
		return doctor.HealthReport{}, fmt.Errorf("HTTP %d", code)
	}
	r := doctor.HealthReport{OK: h.OK, Version: h.Version, Build: h.Build}
	for _, ch := range h.Checks {
		if !ch.OK {
			r.Failing = append(r.Failing, ch.Name+": "+ch.Detail)
		}
		switch ch.Name {
		case "main_backend":
			r.MainBackend = ch.Detail
		case "container_workers":
			r.ContainerWorkers = ch.Detail
		case "listeners":
			// A list of {addr, class} since step 5 (a count before).
			var ls []server.Listener
			if b, err := json.Marshal(ch.Value); err == nil && json.Unmarshal(b, &ls) == nil {
				r.Listeners = []doctor.NetAddr{}
				for _, l := range ls {
					r.Listeners = append(r.Listeners, doctor.NetAddr{Addr: l.Addr, Class: string(l.Class)})
				}
			}
		}
	}
	return r, nil
}

func freeBytes(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// ---- logs ----

func cmdLogs(args []string) error {
	fs := flag.NewFlagSet("logs", flag.ExitOnError)
	follow := fs.Bool("f", false, "keep printing what is added (through rotations); Ctrl-C ends")
	n := fs.Int("n", 50, "how many of the last lines to print")
	path := fs.String("log", logx.DefaultPath(), "the log file")
	_ = fs.Parse(args)
	lines, err := logx.Tail(*path, *n)
	if err != nil && !(os.IsNotExist(err) && *follow) {
		if os.IsNotExist(err) {
			return fmt.Errorf("no log at %s yet (serve writes it; --log FILE for another)", *path)
		}
		return err
	}
	for _, l := range lines {
		fmt.Println(l)
	}
	if !*follow {
		return nil
	}
	var from int64
	if st, err := os.Stat(*path); err == nil {
		from = st.Size()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return logx.Follow(ctx, *path, from, os.Stdout, 250*time.Millisecond)
}

// serveLogPath resolves serve's --log value.
func serveLogPath(v string) string {
	if v == "" {
		return logx.DefaultPath()
	}
	if v == "-" {
		return v
	}
	if abs, err := filepath.Abs(v); err == nil {
		return abs
	}
	return v
}
