package main

// The self-updater (docs/production.md, "Step 7"; internal/update):
// serve's part, `switchboard update status|check|apply`, and the hidden
// `switchboard update-guard` an apply starts from the old binary.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"switchboard/internal/distupdate"
	"switchboard/internal/server"
	"switchboard/internal/tlsx"
	"switchboard/internal/update"
	"switchboard/internal/version"
)

// updateConfigPath is ~/.config/switchboard/update.json.
func updateConfigPath() string { return filepath.Join(configDir(), "update.json") }

// newServeUpdater makes serve's updater and finishes an apply that was in
// flight (update.Recover), before anything reads the state. An error other
// than update.ErrRestartNeeded is logged and serve goes on without it.
func newServeUpdater(stateDir, exe string) (*update.Updater, error) {
	cfg, err := update.LoadConfig(updateConfigPath())
	if err != nil {
		slog.Warn("update.json", "err", err)
	}
	v := server.VersionInfo()
	u, err := update.New(update.Options{
		DataDir: userLayout().DataDir, StateDir: stateDir, Exe: exe,
		Running: update.Running{Version: v.Version, Build: v.Build, Commit: v.Commit, API: v.API,
			NodeProto: v.NodeProto, MinNodeProto: v.MinNodeProto, RelayProto: v.RelayProto,
			Schema: v.RegistrySchema, MinAppBuild: version.MinAppBuild},
		Platform: distupdate.Platform(runtime.GOOS), Arch: distupdate.Arch(runtime.GOARCH),
		Config: cfg, System: update.RealSystem(runtime.GOOS),
		Log: slog.Default().With("part", "update"),
	})
	if err != nil {
		slog.Warn("updater off", "err", err)
		return nil, nil
	}
	if err := u.Recover(); err != nil {
		if errors.Is(err, update.ErrRestartNeeded) {
			return nil, err
		}
		slog.Error("update recovery", "err", err)
	}
	return u, nil
}

// updaterOf is u as server.Config's Updater (nil stays nil).
func updaterOf(u *update.Updater) server.Updater {
	if u == nil {
		return nil
	}
	return u
}

// startUpdater runs the periodic check, and, if this is the new build of
// an apply, confirms its health over its own loopback GET /health.
func startUpdater(ctx context.Context, u *update.Updater, srv *server.Server, stop func(), localURL, pin string) {
	if u == nil {
		return
	}
	u.SetHooks(srv.DiagLog, stop)
	u.SetBusy(srv.BusySessions)
	go u.Run(ctx)
	hc := &http.Client{CheckRedirect: tlsx.NoRedirect, Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: tlsx.ClientConfig(pin)}}
	go u.ConfirmHealthy(ctx, func(ctx context.Context) (bool, string) {
		req, _ := http.NewRequestWithContext(ctx, "GET", localURL+"/health", nil)
		resp, err := hc.Do(req)
		if err != nil {
			return false, err.Error()
		}
		defer resp.Body.Close()
		var h update.HealthReport
		if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
			return false, "health: " + err.Error()
		}
		if h.Build != version.Build {
			return false, fmt.Sprintf("health answered by build %d", h.Build)
		}
		return h.Healthy()
	})
}

// cmdUpdate is `switchboard update status|check|apply`.
func cmdUpdate(args []string) error {
	sub := "status"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("update "+sub, flag.ExitOnError)
	asJSON := fs.Bool("json", false, "print the server's answer as JSON")
	yes := fs.Bool("yes", false, "apply: do not ask")
	appBuild := fs.Int("app-build", 0, "apply: the iPhone app's build, when the release needs a minimum")
	anyway := fs.Bool("restart-anyway", false, "apply: go on while sessions are at work, without asking")
	_ = fs.Parse(args)
	c := api()
	var st update.Status
	switch sub {
	case "status":
		if err := c.Do("GET", "/update", nil, &st); err != nil {
			return err
		}
	case "check":
		c.HTTP.Timeout = 6 * time.Minute
		if err := c.Do("POST", "/update/check", map[string]any{}, &st); err != nil {
			return err
		}
	case "apply":
		if err := c.Do("GET", "/update", nil, &st); err != nil {
			return err
		}
		if st.Available == nil {
			printUpdate(st)
			return errors.New("no update to apply (switchboard update check)")
		}
		if st.Blocked != "" {
			printUpdate(st)
			return errors.New("blocked: " + st.Blocked)
		}
		if st.Confirm == "" {
			printUpdate(st)
			return errors.New("the server offers no confirmation for it: only an owner client may apply, and not while one is in progress")
		}
		if !*yes {
			fmt.Printf("Update the server from %s (build %d) to %s (build %d)? It restarts; sessions keep running; it rolls back if not healthy within a minute. [y/N] ",
				st.Current.Version, st.Current.Build, st.Available.Version, st.Available.Build)
			if !askYes() {
				return errors.New("not applied")
			}
		}
		// Sessions at work: say which, and ask again (--restart-anyway
		// answers; --yes alone does not).
		if len(st.BusySessions) > 0 && !*anyway {
			fmt.Println(server.BusyWarning(st.BusySessions))
			if !isTerminal(os.Stdin) {
				return errors.New("not applied: sessions are at work (pass --restart-anyway to go on)")
			}
			fmt.Print("Restart anyway? [y/N] ")
			if !askYes() {
				return errors.New("not applied")
			}
			*anyway = true
		}
		if err := c.Do("POST", "/update/apply", map[string]any{"confirm": st.Confirm, "app_build": *appBuild, "restart_anyway": *anyway}, &st); err != nil {
			return err
		}
		fmt.Println("applying; follow it with: switchboard update status")
	default:
		return fmt.Errorf("update %s: want status, check or apply", sub)
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(st)
	}
	printUpdate(st)
	return nil
}

func printUpdate(st update.Status) {
	fmt.Printf("server %s (build %d), channel %s, policy %s\n", st.Current.Version, st.Current.Build, st.Channel, st.Policy)
	if st.Feed != "" {
		fmt.Printf("feed %s (%s)\n", st.Feed, st.Source)
	}
	switch {
	case st.Checking:
		fmt.Println("checking now")
	case st.LastCheck == nil:
		fmt.Println("not checked yet")
	default:
		fmt.Printf("last checked %s\n", st.LastCheck.Local().Format(time.DateTime))
	}
	if st.LastError != "" {
		fmt.Println("last check failed:", st.LastError)
	}
	if st.NoRelease {
		if st.Source == update.SourceGitHub {
			fmt.Println("no release yet (GitHub answers the same for a repository whose releases are not public)")
		} else {
			fmt.Println("no release on this channel yet")
		}
	}
	if a := st.Available; a != nil {
		fmt.Printf("update available: %s (build %d)\n", a.Version, a.Build)
		if st.Blocked != "" {
			fmt.Println("  blocked:", st.Blocked)
		}
		for _, w := range st.Warnings {
			fmt.Println("  note:", w)
		}
		if st.Staged != "" {
			fmt.Println("  staged and verified")
		}
		for _, b := range st.BusySessions {
			fmt.Printf("  at work: %s %s (%s): applying restarts the server under it\n", b.ID, b.Name, b.Status)
		}
	} else if st.LastCheck != nil && !st.NoRelease && st.LastError == "" {
		fmt.Println("up to date")
	}
	if ap := st.Apply; ap != nil {
		fmt.Printf("apply: %s %s -> %s: %s (%s)\n", ap.State, ap.From, ap.To, ap.Detail, ap.At.Local().Format(time.DateTime))
	}
}

// cmdUpdateGuard is the guard an apply starts from the old binary
// (update.Guard): it outlives the old server and rolls back a new build
// that is not healthy in time.
func cmdUpdateGuard(args []string) error {
	fs := flag.NewFlagSet("update-guard", flag.ExitOnError)
	state := fs.String("state", defaultStateDir(), "the server's state folder")
	data := fs.String("data", userLayout().DataDir, "the install folder (versions/, current)")
	_ = fs.Parse(args)
	signal.Ignore(syscall.SIGHUP)
	lg := log.New(os.Stderr, "", log.LstdFlags)
	lg.Printf("update-guard %s, pid %d", version.String(), os.Getpid())
	err := update.Guard(context.Background(), update.GuardOptions{
		StateDir: *state, DataDir: *data, System: update.RealSystem(runtime.GOOS),
		Log: func(m string) { lg.Print(m) },
	})
	if err != nil {
		lg.Printf("error: %v", err)
	}
	return err
}

// askYes reads one answer from stdin: y or yes.
func askYes() bool {
	var a string
	fmt.Scanln(&a)
	return a == "y" || a == "Y" || a == "yes"
}

// isTerminal says whether f is a terminal (a character device).
func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}
