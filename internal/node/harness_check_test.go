//go:build !windows

package node

import (
	"path/filepath"
	"testing"
)

func TestCheckDirRechecksExecutable(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		command string
		found   bool
	}{{"/bin/echo", true}, {"/bin/false", false}, {dir + "/missing", false}} {
		m := &Msg{Op: "checkdir", Roots: []string{filepath.Dir(dir)}, Dir: dir, Harness: &Harness{Name: "codex", Command: test.command}}
		r := new(Daemon).request(nil, m)
		if !r.OK || r.Harness == nil || r.Harness.Found != test.found {
			t.Fatalf("%s: %+v", test.command, r)
		}
	}
}
