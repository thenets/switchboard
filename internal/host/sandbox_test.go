package host

import (
	"strings"
	"testing"
)

func TestCheckProjectDir(t *testing.T) {
	s := Sandbox{SharedRoot: "/Users/luiz"}
	for _, d := range []string{"/Users/luiz/projects/foo", "/Users/luiz/projects"} {
		if err := s.CheckProjectDir(d); err != nil {
			t.Errorf("%s refused: %v", d, err)
		}
	}
	for _, d := range []string{"/Users/luiz", "/Users", "/tmp/x", "/Users/luiz/.ssh", "/Users/luiz/.config/x", "/Users/luiz/Library/Keychains", "/Users/luiz/projects/../.aws"} {
		if err := s.CheckProjectDir(d); err == nil {
			t.Errorf("%s accepted", d)
		}
	}
}

func TestCommandMountsOnlyTheProject(t *testing.T) {
	s := DefaultSandbox()
	argv := strings.Join(s.Command("sb-x", "img", "/Users/luiz/projects/foo", "/Users/luiz/.local/state/switchboard/sessions/x/outbox", nil, []string{"opencode"}), " ")
	for _, want := range []string{"--network switchboard", "--cap-drop ALL", "no-new-privileges", "-v /Users/luiz/projects/foo:/work", ":/switchboard", "img opencode"} {
		if !strings.Contains(argv, want) {
			t.Errorf("missing %q in %s", want, argv)
		}
	}
	if strings.Count(argv, " -v ") != 2 || strings.Contains(argv, "docker.sock") || strings.Contains(argv, "--privileged") {
		t.Errorf("unexpected mounts or privileges: %s", argv)
	}
}
