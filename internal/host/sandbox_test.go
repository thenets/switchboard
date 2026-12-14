package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckProjectDir(t *testing.T) {
	s := Sandbox{SharedRoot: "/Users/luiz", ProjectsRoot: "/Users/luiz/projects"}
	for _, d := range []string{"/Users/luiz/projects/foo", "/Users/luiz/projects/foo/sub",
		"/Users/luiz/projects/.switchboard-channels/foo-x"} {
		if err := s.CheckProjectDir(d); err != nil {
			t.Errorf("%s refused: %v", d, err)
		}
	}
	for _, d := range []string{"/Users/luiz", "/Users", "/tmp/x", "/Users/luiz/.ssh", "/Users/luiz/.config/x",
		"/Users/luiz/Library/Keychains", "/Users/luiz/projects/../.aws",
		"/Users/luiz/projects", "/Users/luiz/projects/", "/Users/luiz/Documents", "/Users/luiz/Desktop/x",
		"/Users/luiz/Downloads", "/Users/luiz/projects/.git", "/Users/luiz/projects/foo/.ssh",
		"/Users/luiz/projects/.switchboard-channels"} {
		if err := s.CheckProjectDir(d); err == nil {
			t.Errorf("%s accepted", d)
		}
	}
	if err := (Sandbox{SharedRoot: "/Users/luiz"}).CheckProjectDir("/Users/luiz/projects/foo"); err == nil {
		t.Error("accepted a folder with no projects root set")
	}
}

func TestCheckProjectDirFollowsSymlinks(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "projects")
	if err := os.MkdirAll(filepath.Join(proj, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "Documents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "Documents"), filepath.Join(proj, "docs")); err != nil {
		t.Fatal(err)
	}
	s := Sandbox{SharedRoot: home, ProjectsRoot: proj}
	if err := s.CheckProjectDir(filepath.Join(proj, "real")); err != nil {
		t.Errorf("real project refused: %v", err)
	}
	if err := s.CheckProjectDir(filepath.Join(proj, "docs")); err == nil {
		t.Error("a link from projects to ~/Documents was accepted")
	}
}

func TestCommandMountsOnlyTheProject(t *testing.T) {
	s := DefaultSandbox()
	argv := strings.Join(s.Command(RunSpec{Name: "sb-x", Image: "img", ProjectDir: "/Users/luiz/projects/foo",
		OutboxDir: "/Users/luiz/.local/state/switchboard/sessions/x/outbox", Cmd: []string{"opencode"}}), " ")
	for _, want := range []string{"--network switchboard", "--cap-drop ALL", "no-new-privileges", "-v /Users/luiz/projects/foo:/work", ":/switchboard", "img opencode"} {
		if !strings.Contains(argv, want) {
			t.Errorf("missing %q in %s", want, argv)
		}
	}
	if strings.Count(argv, " -v ") != 2 || strings.Contains(argv, "docker.sock") || strings.Contains(argv, "--privileged") {
		t.Errorf("unexpected mounts or privileges: %s", argv)
	}
}

func TestControlNetworkReachesOnlyTheServer(t *testing.T) {
	s := DefaultSandbox()
	s.ServerPort = 7317
	fw := s.firewallScript()
	ctl := fw[strings.Index(fw, "SWITCHBOARD-CTL"):]
	allow := "-A SWITCHBOARD-CTL -d 192.168.5.2/32 -p tcp --dport 7317 -j RETURN"
	i := strings.Index(ctl, allow)
	if i < 0 {
		t.Fatalf("no server exception in %s", ctl)
	}
	// The exception comes before the private-range drops, and is the only one.
	if j := strings.Index(ctl, "-d 192.168.0.0/16 -j DROP"); j < i {
		t.Fatalf("exception after the drop: %s", ctl)
	}
	if strings.Count(fw, "-j RETURN") != 1 {
		t.Fatalf("more than one exception: %s", fw)
	}
	argv := strings.Join(s.Command(RunSpec{Name: "sb-m", Image: "main", OutboxDir: "/o", Control: true,
		Mounts: []Mount{{Host: "/k", Container: "/run/sb/k", ReadOnly: true}}}), " ")
	if !strings.Contains(argv, "--network switchboard-control") || !strings.Contains(argv, "-v /k:/run/sb/k:ro") || strings.Contains(argv, ":/work") {
		t.Fatalf("argv %s", argv)
	}
}

func TestMemAvailable(t *testing.T) {
	got, ok := memAvailable("MemTotal:        2005504 kB\nMemFree:           31744 kB\nMemAvailable:      59392 kB\n")
	if !ok || got != 59392<<10 {
		t.Fatalf("memAvailable = %d, %v", got, ok)
	}
	if _, ok := memAvailable("MemTotal: 1 kB\n"); ok {
		t.Error("no MemAvailable line read as ok")
	}
}

// fakeDocker is a docker CLI that knows the images listed in have/ (one
// file per image, "/" and ":" as "_") and logs every call.
func fakeDocker(t *testing.T, have ...string) (bin, logFile, dir string) {
	dir = t.TempDir()
	logFile = filepath.Join(dir, "calls")
	os.MkdirAll(filepath.Join(dir, "have"), 0o755)
	for _, h := range have {
		os.WriteFile(filepath.Join(dir, "have", strings.NewReplacer("/", "_", ":", "_").Replace(h)), nil, 0o644)
	}
	bin = filepath.Join(dir, "docker")
	script := `#!/bin/sh
echo "$*" >> ` + logFile + `
key() { printf %s "$1" | tr '/:' '__'; }
case "$1 $2" in
"image inspect") [ -e ` + dir + `/have/$(key "$3") ] ;;
"pull "*) case "$2" in *missing*) echo "not found" >&2; exit 1 ;; esac; touch ` + dir + `/have/$(key "$2") ;;
"tag "*) touch ` + dir + `/have/$(key "$3") ;;
*) exit 2 ;;
esac
`
	os.WriteFile(bin, []byte(script), 0o755)
	return bin, logFile, dir
}

// TN-493: a fresh install has no agent images; the server pulls each
// missing one from the release's registry and tags it with the name the
// key files use. Images already here (built by make agent-images) are
// left alone.
func TestPullMissingImages(t *testing.T) {
	bin, logFile, _ := fakeDocker(t, "switchboard-main:1")
	s := Sandbox{Docker: bin, Registry: "ghcr.io/luiz"}
	if err := s.CheckImage("switchboard-claude:2.1.346-relay2"); err == nil || !strings.Contains(err.Error(), "ghcr.io/luiz") {
		t.Fatalf("missing image: %v", err)
	}
	err := s.PullMissing([]string{"switchboard-main:1", "switchboard-claude:2.1.346-relay2", "switchboard-missing:1"}, nil)
	if err == nil || !strings.Contains(err.Error(), "switchboard-missing:1") {
		t.Fatalf("want the failed pull named: %v", err)
	}
	calls, _ := os.ReadFile(logFile)
	for _, want := range []string{"pull ghcr.io/luiz/switchboard-claude:2.1.346-relay2",
		"tag ghcr.io/luiz/switchboard-claude:2.1.346-relay2 switchboard-claude:2.1.346-relay2"} {
		if !strings.Contains(string(calls), want+"\n") {
			t.Errorf("no %q in\n%s", want, calls)
		}
	}
	if strings.Contains(string(calls), "pull ghcr.io/luiz/switchboard-main") {
		t.Error("pulled an image that was already here")
	}
	if err := s.CheckImage("switchboard-claude:2.1.346-relay2"); err != nil {
		t.Fatalf("after the pull: %v", err)
	}
	// No registry (a build that names no release repository): nothing is
	// pulled, and the message says to build them.
	bin2, log2, _ := fakeDocker(t)
	s2 := Sandbox{Docker: bin2}
	if err := s2.PullMissing([]string{"switchboard-main:1"}, nil); err != nil {
		t.Fatal(err)
	}
	if calls, _ := os.ReadFile(log2); strings.Contains(string(calls), "pull") {
		t.Fatal("pulled with no registry")
	}
	if err := s2.CheckImage("switchboard-main:1"); err == nil || !strings.Contains(err.Error(), "make agent-images") {
		t.Fatalf("no registry: %v", err)
	}
}

func TestImageRegistry(t *testing.T) {
	for repo, want := range map[string]string{"Luiz/switchboard": "ghcr.io/luiz", "": "", "CHANGEME/switchboard": ""} {
		if got := ImageRegistry(repo); got != want {
			t.Errorf("ImageRegistry(%q) = %q, want %q", repo, got, want)
		}
	}
}

func TestOfficialImageSources(t *testing.T) {
	registry := ImageRegistry("TheNets/switchboard")
	for _, name := range []string{"main", "claude", "opencode", "codex"} {
		tag := ":release-tag"
		if got := RemoteImage(registry, "switchboard-"+name+tag); got != "dist.thenets.org/switchboard/"+name+tag {
			t.Errorf("official image %s: %s", name, got)
		}
	}
}

func TestSandboxForOS(t *testing.T) {
	if s, err := SandboxFor("darwin"); err != nil || s.VMShell[0] != "colima" {
		t.Fatalf("darwin: %v %+v", err, s)
	}
	if s, err := SandboxFor("linux"); err != nil || !s.Linux || len(s.VMShell) != 0 || s.MinAvailable != 0 || s.HostGateway != "" {
		t.Fatalf("linux: %+v %v", s, err)
	}
	if _, err := SandboxFor("windows"); err == nil {
		t.Fatal("windows has a sandbox")
	}
}
