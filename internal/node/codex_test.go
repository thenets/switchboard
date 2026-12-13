package node

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCodexProbe(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	exe := filepath.Join(home, "fake")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n[ \"$1\" = --version ] || exit 1\necho codex-cli 0.177.4\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if h := probeHarness("codex", exe, home, false); !h.Found || h.LoggedIn != No {
		t.Fatalf("missing %+v", h)
	}
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "auth.json"), nil, 0000); err != nil {
		t.Fatal(err)
	}
	if h := probeHarness("codex", exe, home, false); h.LoggedIn != Yes {
		t.Fatalf("present %+v", h)
	}
}
