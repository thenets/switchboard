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
