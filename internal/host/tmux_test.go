package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTmuxStatusTreatsMissingTargetAsMissing(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	const script = `#!/bin/sh
printf '%s\n' '  '
`
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if exists, _, _ := (Tmux{Socket: "test"}).Status("missing"); exists {
		t.Fatal("tmux's empty response reported a missing session as live")
	}
}

func TestTmuxExitedRelay(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	const script = `#!/bin/sh
case "$5" in
	pipe-pane) echo "target pane has exited" >&2; exit 1 ;;
	capture-pane) echo "sb-relay: starting claude: executable file not found in PATH" ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	err := (Tmux{Socket: "test"}).Start("pane", bin, nil, []string{"sb-relay", "claude"}, "log")
	if err == nil || !strings.Contains(err.Error(), "starting claude") {
		t.Fatalf("missing relay error: %v", err)
	}
}
