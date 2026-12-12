package service

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/service -update)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the golden file:\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

func goldenSpec() Spec {
	return Spec{
		Label:       Label,
		Argv:        []string{"/Users/ana/.local/share/switchboard/current/bin/switchboard", "serve", "--lan", "--log", "/tmp/a b/100%&<x>.log"},
		Home:        "/Users/ana",
		Env:         EnvList(map[string]string{"PATH": DefaultPATH, "XDG_CONFIG_HOME": "/Users/ana/.cfg"}),
		LogFile:     "/Users/ana/Library/Logs/Switchboard/server.log",
		CrashLog:    "/Users/ana/Library/Logs/Switchboard/crash.log",
		Throttle:    10,
		StopTimeout: 30,
	}
}

func TestRenderLaunchdGolden(t *testing.T) {
	out, err := RenderLaunchd(goldenSpec())
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "launchd.plist.golden", out)
	for _, want := range []string{
		"<key>KeepAlive</key>\n\t<true/>", "<key>RunAtLoad</key>\n\t<true/>",
		"<key>AbandonProcessGroup</key>\n\t<true/>", "<key>ThrottleInterval</key>\n\t<integer>10</integer>",
		"100%&amp;&lt;x&gt;.log", "<string>/opt/homebrew/bin:",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("plist lacks %q", want)
		}
	}
	// The plist must be one launchd accepts (lint only: nothing is loaded).
	if runtime.GOOS == "darwin" {
		if _, err := exec.LookPath("plutil"); err == nil {
			f := filepath.Join(t.TempDir(), "x.plist")
			os.WriteFile(f, out, 0o644)
			if b, err := exec.Command("plutil", "-lint", f).CombinedOutput(); err != nil {
				t.Fatalf("plutil -lint: %v: %s", err, b)
			}
		}
	}
}

func TestRenderSystemdGolden(t *testing.T) {
	s := goldenSpec()
	s.Argv[0] = "/home/ana/.local/share/switchboard/current/bin/switchboard"
	s.Home = "/home/ana"
	s.Env = EnvList(map[string]string{"PATH": LinuxPATH})
	s.LogFile = "/home/ana/.local/state/switchboard/log/server.log"
	out, err := RenderSystemd(s)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "systemd.service.golden", out)
	for _, want := range []string{"Restart=always", "KillMode=process", "WantedBy=default.target",
		`"/tmp/a b/100%%&<x>.log"`, "TimeoutStopSec=30"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("unit lacks %q", want)
		}
	}
}

func TestSystemdQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/usr/bin/x": "/usr/bin/x",
		"a b":        `"a b"`,
		`say "hi"`:   `"say \"hi\""`,
		"50%":        "50%%",
		"$HOME":      "$$HOME",
		"":           `""`,
	} {
		if got := systemdQuote(in); got != want {
			t.Errorf("systemdQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

// fakeRun answers commands from a table (by the command line's prefix)
// and records every call. A command not in the table fails.
type fakeRun struct {
	mu    sync.Mutex
	calls []string
	ans   map[string]answer
}

type answer struct {
	out string
	err error
}

func (f *fakeRun) Run(name string, args ...string) ([]byte, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, line)
	best := ""
	for k := range f.ans {
		if strings.HasPrefix(line, k) && len(k) > len(best) {
			best = k
		}
	}
	if best == "" {
		return []byte("not found"), errors.New("exit status 1")
	}
	a := f.ans[best]
	return []byte(a.out), a.err
}

func (f *fakeRun) called(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

type fixture struct {
	home, bin string
	run       *fakeRun
	busy      bool
	signalled []int
	sys       System
	layout    Layout
}

// newFixture: a temporary home, a "repo" with bin/switchboard and its
// sb-node builds, and a fake system where nothing is loaded and the port
// is free.
func newFixture(t *testing.T, goos string) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{home: filepath.Join(root, "home"), run: &fakeRun{ans: map[string]answer{}}}
	repo := filepath.Join(root, "repo")
	f.bin = filepath.Join(repo, "bin", "switchboard")
	os.MkdirAll(filepath.Dir(f.bin), 0o755)
	os.WriteFile(f.bin, []byte("#!/bin/sh\necho fake\n"), 0o755)
	nd := filepath.Join(repo, "share", "switchboard", "sb-node", "linux-arm64")
	os.MkdirAll(nd, 0o755)
	os.WriteFile(filepath.Join(nd, "sb-node"), []byte("node"), 0o755)
	os.WriteFile(filepath.Join(repo, "share", "switchboard", "sb-node", "SHA256SUMS"), []byte("sums"), 0o644)
	f.run.ans[f.bin+" version --json"] = answer{out: `{"version":"1.4.0","build":812}`}
	f.run.ans["launchctl kickstart"] = answer{}
	f.layout = Layout{
		GOOS: goos, Home: f.home, UID: 501,
		DataDir:    filepath.Join(f.home, ".local", "share", "switchboard"),
		ConfigHome: filepath.Join(f.home, ".config"),
		LogDir:     filepath.Join(f.home, "Library", "Logs", "Switchboard"),
	}
	if goos != "darwin" {
		f.layout.LogDir = filepath.Join(f.home, ".local", "state", "switchboard", "log")
	}
	f.sys = System{
		Run:  f.run,
		// The started service listens: the port is taken once it is kickstarted.
		Busy: func(string) bool { return f.busy || f.run.called("launchctl kickstart") },
		Signal: func(pid int, sig syscall.Signal) error {
			if sig != syscall.SIGTERM {
				return fmt.Errorf("signal %v", sig)
			}
			f.signalled = append(f.signalled, pid)
			f.busy = false
			return nil
		},
		Sleep: func(time.Duration) {},
	}
	return f
}

func (f *fixture) opts() InstallOptions {
	return InstallOptions{
		Layout: f.layout, Binary: f.bin, ServeArgs: []string{"--lan"}, Addr: "127.0.0.1:7317",
		Env: map[string]string{"PATH": DefaultPATH}, User: "ana",
	}
}

func TestInstallDryRunGolden(t *testing.T) {
	for _, goos := range []string{"darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			f := newFixture(t, goos)
			p, err := PlanInstall(f.opts(), f.sys)
			if err != nil {
				t.Fatal(err)
			}
			var b bytes.Buffer
			p.Print(&b)
			root := filepath.Dir(f.home)
			out := b.String()
			if real, err := filepath.EvalSymlinks(root); err == nil {
				out = strings.ReplaceAll(out, real, "$ROOT") // macOS: /private/var/…
			}
			out = strings.ReplaceAll(out, root, "$ROOT")
			golden(t, "install-dry-run-"+goos+".golden", []byte(out))
			// Looking is all a dry run does.
			for _, c := range f.run.calls {
				if strings.Contains(c, "bootstrap") || strings.Contains(c, "enable") || strings.Contains(c, "bootout") {
					t.Errorf("dry run ran %q", c)
				}
			}
			if _, err := os.Stat(f.home); !os.IsNotExist(err) {
				t.Errorf("dry run wrote into the home folder")
			}
		})
	}
}

func TestInstallDarwin(t *testing.T) {
	f := newFixture(t, "darwin")
	f.run.ans["launchctl bootstrap"] = answer{}
	p, err := PlanInstall(f.opts(), f.sys)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := p.Execute(&b); err != nil {
		t.Fatalf("%v\n%s", err, b.String())
	}
	l := f.layout
	if got, _ := os.Readlink(l.Current()); got != filepath.Join("versions", "1.4.0") {
		t.Errorf("current -> %q", got)
	}
	if st, err := os.Stat(l.CurrentBinary()); err != nil || st.Mode().Perm() != 0o755 {
		t.Errorf("installed binary: %v %v", st, err)
	}
	if _, err := os.Stat(filepath.Join(l.Current(), "share", "switchboard", "sb-node", "linux-arm64", "sb-node")); err != nil {
		t.Errorf("sb-node builds not copied: %v", err)
	}
	plist, err := os.ReadFile(filepath.Join(f.home, "Library", "LaunchAgents", Label+".plist"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plist), "<string>"+l.CurrentBinary()+"</string>\n\t\t<string>serve</string>\n\t\t<string>--lan</string>") {
		t.Errorf("plist argv:\n%s", plist)
	}
	if st, _ := os.Stat(l.LogDir); st == nil || st.Mode().Perm() != 0o700 {
		t.Errorf("log dir: %v", st)
	}
	want := "launchctl bootstrap gui/501 " + l.ServiceFile()
	if !f.run.called(want) {
		t.Errorf("no %q in %q", want, f.run.calls)
	}
	if f.run.called("launchctl bootout") {
		t.Errorf("booted out a service that was not loaded")
	}
	if !strings.Contains(b.String(), "switchboard health") {
		t.Errorf("no next step: %s", b.String())
	}

	// Again, now loaded (an upgrade): stop it, wait, load again.
	f.run.ans["launchctl print gui/501/"+Label] = answer{out: "state = running"}
	f.run.ans["launchctl bootout"] = answer{}
	f.run.calls = nil
	p, err = PlanInstall(f.opts(), f.sys)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Execute(&b); err != nil {
		t.Fatal(err)
	}
	if !f.run.called("launchctl bootout gui/501/"+Label) || !f.run.called("launchctl bootstrap") {
		t.Errorf("upgrade calls: %q", f.run.calls)
	}
}

func TestInstallNoCopy(t *testing.T) {
	f := newFixture(t, "darwin")
	o := f.opts()
	o.NoCopy = true
	p, err := PlanInstall(o, f.sys)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	p.Print(&b)
	if strings.Contains(b.String(), "copy ") || strings.Contains(b.String(), "current") {
		t.Errorf("--no-copy still copies:\n%s", b.String())
	}
	if f.run.called(f.bin + " version") {
		t.Errorf("asked the binary's version without needing it")
	}
}

func TestInstallBusyPort(t *testing.T) {
	f := newFixture(t, "darwin")
	f.busy = true
	f.run.ans["lsof -nP -iTCP:7317 -sTCP:LISTEN -t"] = answer{out: "4242\n"}
	f.run.ans["ps -o command= -p 4242"] = answer{out: "./bin/switchboard serve --lan\n"}

	_, err := PlanInstall(f.opts(), f.sys)
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("want ErrBusy, got %v", err)
	}
	for _, want := range []string{"pid 4242 (./bin/switchboard serve --lan)", "\nkill -TERM 4242\n", "--takeover"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message lacks %q:\n%s", want, err)
		}
	}

	o := f.opts()
	o.Takeover = true
	f.run.ans["launchctl bootstrap"] = answer{}
	p, err := PlanInstall(o, f.sys)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := p.Execute(&b); err != nil {
		t.Fatal(err)
	}
	if len(f.signalled) != 1 || f.signalled[0] != 4242 {
		t.Errorf("signalled %v", f.signalled)
	}
	// SIGTERM comes after the files are written and before the load.
	out := b.String()
	if !(strings.Index(out, "write ") < strings.Index(out, "SIGTERM") && strings.Index(out, "SIGTERM") < strings.Index(out, "bootstrap")) {
		t.Errorf("order:\n%s", out)
	}
}

func TestInstallTakeoverRefusesOthers(t *testing.T) {
	f := newFixture(t, "darwin")
	f.busy = true
	f.run.ans["lsof"] = answer{out: "99\n"}
	f.run.ans["ps -o command= -p 99"] = answer{out: "/usr/bin/python3 -m http.server 7317"}
	o := f.opts()
	o.Takeover = true
	if _, err := PlanInstall(o, f.sys); err == nil || !strings.Contains(err.Error(), "not switchboard") {
		t.Fatalf("got %v", err)
	}
	if len(f.signalled) != 0 {
		t.Fatal("signalled a stranger")
	}
}

func TestInstallWaitTimesOut(t *testing.T) {
	f := newFixture(t, "darwin")
	f.run.ans["launchctl print"] = answer{}
	f.run.ans["launchctl bootout"] = answer{}
	f.busy = true // never lets go
	slept := time.Duration(0)
	f.sys.Sleep = func(d time.Duration) { slept += d }
	p, err := PlanInstall(f.opts(), f.sys)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	err = p.Execute(&b)
	if err == nil || !strings.Contains(err.Error(), "still taken after 30s") {
		t.Fatalf("got %v", err)
	}
	if slept != StopWait {
		t.Errorf("waited %s", slept)
	}
	if f.run.called("launchctl bootstrap") {
		t.Errorf("loaded while the port was taken")
	}
}

func TestInstallLinux(t *testing.T) {
	f := newFixture(t, "linux")
	f.run.ans["systemctl --user daemon-reload"] = answer{}
	f.run.ans["systemctl --user enable --now "+UnitName] = answer{}
	o := f.opts()
	o.Env = map[string]string{"PATH": LinuxPATH}
	p, err := PlanInstall(o, f.sys)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := p.Execute(&b); err != nil {
		t.Fatal(err)
	}
	unit, err := os.ReadFile(filepath.Join(f.home, ".config", "systemd", "user", UnitName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unit), "ExecStart="+f.layout.CurrentBinary()+" serve --lan\n") {
		t.Errorf("unit:\n%s", unit)
	}
	if !f.run.called("systemctl --user enable --now") {
		t.Errorf("calls %q", f.run.calls)
	}
	if !strings.Contains(b.String(), "\nsudo loginctl enable-linger ana\n") || f.run.called("loginctl") || f.run.called("sudo") {
		t.Errorf("linger: shown %v, run %v", strings.Contains(b.String(), "enable-linger"), f.run.calls)
	}
}

func TestUninstall(t *testing.T) {
	for _, goos := range []string{"darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			f := newFixture(t, goos)
			file := f.layout.ServiceFile()
			os.MkdirAll(filepath.Dir(file), 0o755)
			os.WriteFile(file, []byte("x"), 0o644)
			state := filepath.Join(f.home, ".local", "state", "switchboard")
			os.MkdirAll(state, 0o700)
			os.WriteFile(filepath.Join(state, "registry.json"), []byte("{}"), 0o600)
			os.MkdirAll(f.layout.LogDir, 0o700)
			os.WriteFile(filepath.Join(f.layout.LogDir, "server.log"), []byte("log"), 0o600)
			f.run.ans["launchctl"] = answer{}
			f.run.ans["systemctl"] = answer{}

			p, err := PlanUninstall(f.layout, f.sys)
			if err != nil {
				t.Fatal(err)
			}
			var b bytes.Buffer
			if err := p.Execute(&b); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(file); !os.IsNotExist(err) {
				t.Errorf("service file still there")
			}
			for _, keep := range []string{filepath.Join(state, "registry.json"), filepath.Join(f.layout.LogDir, "server.log")} {
				if _, err := os.Stat(keep); err != nil {
					t.Errorf("uninstall removed %s", keep)
				}
			}
			stop := "launchctl bootout gui/501/" + Label
			if goos == "linux" {
				stop = "systemctl --user disable --now " + UnitName
			}
			if !f.run.called(stop) {
				t.Errorf("no %q in %q", stop, f.run.calls)
			}
			if !strings.Contains(b.String(), "rm -rf ") || f.run.called("rm") {
				t.Errorf("the rm command must be shown, not run")
			}
		})
	}
}

func TestUninstallNothingInstalled(t *testing.T) {
	f := newFixture(t, "darwin")
	p, err := PlanUninstall(f.layout, f.sys)
	if err != nil || len(p.Steps) != 0 {
		t.Fatalf("%v %+v", err, p)
	}
}

func TestUnsupportedOS(t *testing.T) {
	f := newFixture(t, "windows")
	if _, err := PlanInstall(f.opts(), f.sys); err == nil {
		t.Fatal("installed on windows")
	}
}

func TestBinaryVersionRejectsUnsafe(t *testing.T) {
	f := newFixture(t, "darwin")
	f.run.ans[f.bin+" version --json"] = answer{out: `{"version":"../../etc"}`}
	if _, err := PlanInstall(f.opts(), f.sys); err == nil {
		t.Fatal("accepted a version that escapes versions/")
	}
}
