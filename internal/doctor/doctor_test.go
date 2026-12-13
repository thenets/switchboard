package doctor

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"switchboard/internal/service"
)

type fakeRun map[string]string // command line prefix -> output; missing = fails

func (f fakeRun) Run(name string, args ...string) ([]byte, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	best, found := "", false
	for k := range f {
		if strings.HasPrefix(line, k) && len(k) >= len(best) {
			best, found = k, true
		}
	}
	if !found {
		return nil, errors.New("exit status 1")
	}
	return []byte(f[best]), nil
}

type fakeInfo struct {
	name string
	size int64
	mode fs.FileMode
}

func (f fakeInfo) Name() string       { return f.name }
func (f fakeInfo) Size() int64        { return f.size }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return nil }

type world struct {
	env   Env
	files map[string]fakeInfo
	tools map[string]bool
	run   fakeRun
	busy  bool
	hrep  *HealthReport
	free  uint64
}

// healthyMac: everything in place, the service running and well.
func healthyMac() *world {
	w := &world{
		files: map[string]fakeInfo{},
		tools: map[string]bool{"tmux": true, "git": true, "docker": true, "colima": true},
		run: fakeRun{
			"/bin/tmux -V":                                      "tmux 3.5a",
			"/bin/git --version":                                "git version 2.47.0",
			"/bin/docker --version":                             "Docker version 27.3.1",
			"/bin/colima version":                               "colima version 0.8.1",
			"docker version --format":                           "27.3.1",
			"docker image inspect":                              "sha256:abc",
			"launchctl print gui/501/" + service.Label:          "gui/501/org.thenets.switchboard = {\n\tstate = running\n\tpid = 777\n}",
			"launchctl print user/501/" + service.WatchdogLabel: "user/501/org.thenets.switchboard.watchdog = {\n\tstate = not running\n}",
		},
		busy: true,
		hrep: &HealthReport{OK: true, Version: "1.4.0", Build: 812, Listeners: []NetAddr{
			{Addr: "127.0.0.1:7317", Class: "loopback"}, {Addr: "192.168.50.16:7317", Class: "lan"}, {Addr: "100.80.0.7:7317", Class: "tailnet"}}},
		free: 50 << 30,
	}
	home := "/Users/ana"
	l := service.Layout{GOOS: "darwin", Home: home, UID: 501, DataDir: home + "/.local/share/switchboard",
		ConfigHome: home + "/.config", LogDir: home + "/Library/Logs/Switchboard"}
	w.files[l.ServiceFile()] = fakeInfo{mode: 0o644}
	w.files[l.WatchdogFile()] = fakeInfo{mode: 0o644}
	w.files[home+"/Library/LaunchAgents/homebrew.mxcl.colima.plist"] = fakeInfo{mode: 0o644}
	w.files[home+"/.config/switchboard/anthropic-api-key"] = fakeInfo{size: 108, mode: 0o600}
	w.files[home+"/.local/state/switchboard"] = fakeInfo{mode: fs.ModeDir | 0o700}
	w.files[home+"/.local/state/switchboard/tls-key.pem"] = fakeInfo{mode: 0o600}
	w.files[l.LogDir+"/server.log"] = fakeInfo{size: 2 << 20, mode: 0o600}
	w.env = Env{
		GOOS: "darwin", User: "ana", Version: "1.4.0",
		StateDir: home + "/.local/state/switchboard", ConfigDir: home + "/.config/switchboard",
		RepoDir: "/Users/ana/projects/switchboard", Layout: l,
		Addr: "127.0.0.1:7317", Addrs: []NetAddr{{"192.168.50.16:7317", "lan", true}, {"192.168.64.1:7317", "docker-vm", false}},
		Images: []string{"switchboard-opencode:2.5.1-relay1", "switchboard-main:1"},
	}
	return w
}

func (w *world) results() []Result {
	e := w.env
	e.LookPath = func(n string) (string, error) {
		if w.tools[n] {
			return "/bin/" + n, nil
		}
		return "", errors.New("not found")
	}
	e.Run = w.run
	e.Stat = func(p string) (os.FileInfo, error) {
		if f, ok := w.files[p]; ok {
			f.name = filepath.Base(p)
			return f, nil
		}
		return nil, os.ErrNotExist
	}
	e.Busy = func(string) bool { return w.busy }
	e.Health = func() (HealthReport, error) {
		if w.hrep == nil {
			return HealthReport{}, errors.New("connection refused")
		}
		return *w.hrep, nil
	}
	e.FreeBytes = func(string) (uint64, error) { return w.free, nil }
	return Run(e)
}

func find(t *testing.T, rs []Result, name string) Result {
	t.Helper()
	for _, r := range rs {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no %s check in %v", name, Names(rs, OK))
	return Result{}
}

func TestAllGood(t *testing.T) {
	rs := healthyMac().results()
	if p := Names(rs, Warn); len(p) != 0 {
		t.Fatalf("problems on a healthy Mac: %v", p)
	}
	var b bytes.Buffer
	Print(&b, rs)
	if !strings.Contains(b.String(), "All good.") || !strings.Contains(b.String(), "running (launchd, pid 777)") {
		t.Fatalf("%s", b.String())
	}
	if r := find(t, rs, "api-key"); r.Detail != "present, 108 bytes, mode 0600" {
		t.Errorf("api-key: %q", r.Detail)
	}
}

func TestMissingTmuxIsAMustHave(t *testing.T) {
	w := healthyMac()
	delete(w.tools, "tmux")
	rs := w.results()
	r := find(t, rs, "tmux")
	if r.Level != Fail || !r.Must || r.Fix != "brew install tmux" {
		t.Fatalf("%+v", r)
	}
	if fails, _ := Count(rs); fails != 1 {
		t.Fatalf("fails %d", fails)
	}
	var b bytes.Buffer
	Print(&b, rs)
	// The fix stands on a line of its own, no prompt, no indent.
	if !strings.Contains(b.String(), "\n\nbrew install tmux\n\n") || !strings.Contains(b.String(), "1 must-have(s) missing") {
		t.Fatalf("%s", b.String())
	}
}

func TestLinuxFixes(t *testing.T) {
	w := healthyMac()
	w.env.GOOS = "linux"
	w.env.Layout.GOOS = "linux"
	delete(w.tools, "git")
	w.files[w.env.Layout.ServiceFile()] = fakeInfo{mode: 0o644}
	w.run["systemctl --user is-active"] = ""
	w.run["loginctl show-user ana"] = "Linger=no\n"
	rs := w.results()
	if r := find(t, rs, "git"); r.Fix != "sudo apt-get install -y git" {
		t.Errorf("git fix %q", r.Fix)
	}
	if r := find(t, rs, "linger"); r.Level != Warn || r.Fix != "sudo loginctl enable-linger ana" {
		t.Errorf("linger %+v", r)
	}
	for _, r := range rs {
		if strings.HasPrefix(r.Name, "colima") {
			t.Errorf("colima checked on Linux")
		}
	}
	if r := find(t, rs, "service"); r.Level != OK {
		t.Errorf("service %+v", r)
	}
}

func TestBusyPortByHand(t *testing.T) {
	w := healthyMac()
	delete(w.files, w.env.Layout.ServiceFile()) // not installed; a server started by hand answers
	rs := w.results()
	if r := find(t, rs, "service"); r.Level != Warn || r.Fix != "switchboard install --lan --dry-run" {
		t.Errorf("service %+v", r)
	}
	if r := find(t, rs, "listen"); r.Level != Warn || r.Fix != "switchboard install --lan --takeover" {
		t.Errorf("listen %+v", r)
	}
	if fails, _ := Count(rs); fails != 0 {
		t.Errorf("a server by hand is not a missing must-have")
	}
}

func TestPortTakenByAStranger(t *testing.T) {
	w := healthyMac()
	w.hrep = nil // something holds 7317 but /health fails
	r := find(t, w.results(), "health")
	if r.Level != Fail || !r.Must || !strings.Contains(r.Detail, "is taken") {
		t.Fatalf("%+v", r)
	}
}

func TestWatchdog(t *testing.T) {
	w := healthyMac()
	if r := find(t, w.results(), "watchdog"); r.Level != OK {
		t.Errorf("watchdog %+v", r)
	}
	delete(w.run, "launchctl print user/501/"+service.WatchdogLabel)
	if r := find(t, w.results(), "watchdog"); r.Level != Warn || !strings.HasPrefix(r.Fix, "launchctl bootstrap user/501 ") {
		t.Errorf("not loaded: %+v", r)
	}
	delete(w.files, w.env.Layout.WatchdogFile())
	if r := find(t, w.results(), "watchdog"); r.Level != Warn || r.Fix != "switchboard install --lan" {
		t.Errorf("not installed: %+v", r)
	}
}

func TestNothingRunning(t *testing.T) {
	w := healthyMac()
	w.hrep, w.busy = nil, false
	w.run["launchctl print gui/501/"+service.Label] = "state = not running\nlast exit code = 1\n"
	rs := w.results()
	if r := find(t, rs, "service"); r.Level != Fail || r.Fix != "launchctl kickstart -k gui/501/"+service.Label || !strings.Contains(r.Detail, "last exit code 1") {
		t.Errorf("service %+v", r)
	}
	if r := find(t, rs, "health"); r.Level != Warn {
		t.Errorf("health %+v", r)
	}
}

func TestUnhealthyAndStaleVersion(t *testing.T) {
	w := healthyMac()
	w.hrep = &HealthReport{OK: false, Version: "1.3.0", Failing: []string{"tick: no pass in 31s"}}
	r := find(t, w.results(), "health")
	if r.Level != Fail || !strings.Contains(r.Detail, "tick: no pass") {
		t.Fatalf("%+v", r)
	}
	w.hrep = &HealthReport{OK: true, Version: "1.3.0"}
	r = find(t, w.results(), "health")
	if r.Level != Warn || !strings.Contains(r.Why, "1.3.0") {
		t.Fatalf("%+v", r)
	}
}

func TestDockerDownAndImages(t *testing.T) {
	w := healthyMac()
	delete(w.run, "docker version --format")
	delete(w.files, "/Users/ana/Library/LaunchAgents/homebrew.mxcl.colima.plist")
	rs := w.results()
	if r := find(t, rs, "docker-daemon"); r.Level != Warn || r.Fix != "colima start" {
		t.Errorf("%+v", r)
	}
	if r := find(t, rs, "colima-login"); r.Level != Warn || r.Fix != "brew services start colima" {
		t.Errorf("%+v", r)
	}
	if r := find(t, rs, "images"); r.Level != Info {
		t.Errorf("images with docker down: %+v", r)
	}
	if fails, _ := Count(rs); fails != 0 {
		t.Errorf("docker down is a warning, not a missing must-have")
	}

	w = healthyMac()
	delete(w.run, "docker image inspect")
	r := find(t, w.results(), "images")
	if r.Level != Warn || r.Fix != "make -C /Users/ana/projects/switchboard agent-images" {
		t.Errorf("%+v", r)
	}

	// Installed from a release (TN-493): no checkout; the images come from
	// the release's registry, and the fix pulls them.
	w = healthyMac()
	delete(w.run, "docker image inspect")
	w.env.RepoDir = ""
	w.env.Registry = "ghcr.io/ana"
	w.env.Images = []string{"switchboard-main:1"}
	r = find(t, w.results(), "images")
	if r.Level != Warn || r.Fix != "docker pull ghcr.io/ana/switchboard-main:1 && docker tag ghcr.io/ana/switchboard-main:1 switchboard-main:1" ||
		!strings.Contains(r.Why, "pulls") {
		t.Errorf("release install: %+v", r)
	}
}

func TestSecretsAndModes(t *testing.T) {
	w := healthyMac()
	delete(w.files, "/Users/ana/.config/switchboard/anthropic-api-key")
	w.files["/Users/ana/.local/state/switchboard"] = fakeInfo{mode: fs.ModeDir | 0o755}
	w.files["/Users/ana/.local/state/switchboard/tls-key.pem"] = fakeInfo{mode: 0o644}
	rs := w.results()
	if r := find(t, rs, "api-key"); r.Level != Warn || !strings.Contains(r.Fix, "pbpaste > /Users/ana/.config/switchboard/anthropic-api-key") {
		t.Errorf("%+v", r)
	}
	if r := find(t, rs, "state-dir"); r.Level != Warn || r.Fix != "chmod 700 /Users/ana/.local/state/switchboard" {
		t.Errorf("%+v", r)
	}
	if r := find(t, rs, "tls-key"); r.Level != Fail || !r.Must {
		t.Errorf("%+v", r)
	}
	w.files["/Users/ana/.config/switchboard/anthropic-api-key"] = fakeInfo{size: 108, mode: 0o644}
	if r := find(t, w.results(), "api-key"); r.Fix != "chmod 600 /Users/ana/.config/switchboard/anthropic-api-key" {
		t.Errorf("%+v", r)
	}
}

func TestDisk(t *testing.T) {
	w := healthyMac()
	w.free = 100 << 20
	if r := find(t, w.results(), "disk"); r.Level != Fail || !r.Must {
		t.Errorf("%+v", r)
	}
	w.free = 1 << 30
	if r := find(t, w.results(), "disk"); r.Level != Warn {
		t.Errorf("%+v", r)
	}
}

func TestListenersByClass(t *testing.T) {
	w := healthyMac()
	rs := w.results()
	if r := find(t, rs, "listen"); r.Level != Info || r.Detail != "with --lan: 127.0.0.1:7317 (loopback), 192.168.50.16:7317 (lan); never served: 192.168.64.1:7317 (docker-vm)" {
		t.Errorf("listen %+v", r)
	}
	if r := find(t, rs, "listeners"); r.Level != OK || r.Detail != "127.0.0.1:7317 (loopback), 192.168.50.16:7317 (lan), 100.80.0.7:7317 (tailnet)" {
		t.Errorf("listeners %+v", r)
	}

	// A listener on a public address: a warning, with the fix.
	w.hrep.Listeners = append(w.hrep.Listeners, NetAddr{Addr: "203.0.113.9:7317", Class: "public"})
	if r := find(t, w.results(), "listeners"); r.Level != Warn || !strings.Contains(r.Why, "203.0.113.9:7317") || r.Fix != "switchboard install --lan" {
		t.Errorf("public listener %+v", r)
	}
	// --any-address: a loud warning, and the way back to private only.
	w.hrep.Listeners = []NetAddr{{Addr: "0.0.0.0:7317", Class: "any"}}
	if r := find(t, w.results(), "listeners"); r.Level != Warn || !strings.Contains(r.Why, "every address") || r.Fix != "switchboard install --lan" {
		t.Errorf("any-address listener %+v", r)
	}
	// An older build still on the Docker VM's bridge.
	w.hrep.Listeners = []NetAddr{{Addr: "127.0.0.1:7317", Class: "loopback"}, {Addr: "192.168.64.1:7317", Class: "docker-vm"}}
	if r := find(t, w.results(), "listeners"); r.Level != Warn || !strings.Contains(r.Why, "Docker VM") {
		t.Errorf("docker-vm listener %+v", r)
	}
	// A server too old to list its listeners, or none running: no line.
	w.hrep.Listeners = nil
	for _, r := range w.results() {
		if r.Name == "listeners" {
			t.Errorf("listeners shown without a report: %+v", r)
		}
	}
}

func TestCodexLogin(t *testing.T) {
	w := healthyMac()
	home := t.TempDir()
	t.Setenv("HOME", home)
	w.env.CodexHome = filepath.Join(home, ".config", "switchboard", "codex")
	const login = "mkdir -m 700 -p ~/.config/switchboard/codex && CODEX_HOME=~/.config/switchboard/codex codex login --device-auth"
	if r := find(t, w.results(), "codex-login"); r.Level != Warn || r.Fix != login {
		t.Fatalf("missing login %+v", r)
	}
	if err := os.MkdirAll(w.env.CodexHome, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.env.CodexHome, "auth.json"), nil, 0000); err != nil {
		t.Fatal(err)
	}
	if r := find(t, w.results(), "codex-login"); r.Level != OK {
		t.Fatalf("signed in %+v", r)
	}
}
