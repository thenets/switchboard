package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestMainContinuityChecksLocalPathWithoutWorker(t *testing.T) {
	f := newContinuityFixture(t)
	project := configureTestProject(t, f.s)
	root := filepath.Dir(project)
	outside := t.TempDir()
	fixtureFile(t, project, "doc/read me.txt", "test contents")
	fixtureFile(t, root, "root.txt", "test contents")
	fixtureFile(t, project, ".git/config", "test protected contents")
	fixtureFile(t, outside, "private.txt", "test contents")
	if err := os.Symlink(outside, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(project, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(project, "doc"), filepath.Join(project, "inside-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "private.txt"), filepath.Join(project, "linked.txt")); err != nil {
		t.Fatal(err)
	}
	privateProject := filepath.Join(root, "private-project")
	fixtureFile(t, privateProject, "state/config", "test state")
	f.s.cfg.ConfigDir = filepath.Join(privateProject, "state")

	turn := f.ownerTurn("Check whether the example folder exists")
	sessions, tasks, channels := len(f.s.reg.Sessions), len(f.s.reg.Tasks), len(f.s.reg.Channels)
	starts := len(f.terminal.started)
	check := func(token, turnID, path string) (int, string) {
		return f.do(token, "POST", "/main/project-path", map[string]string{"turn": turnID, "path": path})
	}
	for _, tc := range []struct {
		name, path, kind string
		exists           bool
	}{
		{"project", project, "directory", true},
		{"missing project", filepath.Join(root, "future-project"), "", false},
		{"file", filepath.Join(project, "doc/read me.txt"), "file", true},
		{"root file", filepath.Join(root, "root.txt"), "file", true},
		{"missing file", filepath.Join(project, "doc/missing.txt"), "", false},
		{"missing parent", filepath.Join(project, "not-created/missing.txt"), "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, body := check(f.main, turn.ID, tc.path)
			var out struct {
				Exists bool
				Kind   string
			}
			if code != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil || out.Exists != tc.exists || out.Kind != tc.kind {
				t.Fatalf("local path check %s = %d %s, want exists=%v kind=%q", tc.name, code, body, tc.exists, tc.kind)
			}
		})
	}
	for _, path := range []string{
		root, filepath.Join(outside, "private.txt"), project + "/../root.txt",
		filepath.Join(root, "alias/private.txt"), filepath.Join(project, "alias/missing.txt"),
		filepath.Join(project, "inside-link/read me.txt"), filepath.Join(project, "linked.txt"),
		filepath.Join(project, ".git/config"), filepath.Join(root, ".switchboard-channels/example"),
		filepath.Join(privateProject, "state/config"),
	} {
		if code, body := check(f.main, turn.ID, path); code != http.StatusBadRequest {
			t.Errorf("out-of-scope or unsafe path %q returned %d %s", path, code, body)
		}
	}
	for _, denied := range []struct{ token, turn string }{{f.agent, turn.ID}, {f.owner, turn.ID}, {f.main, ""}, {f.main, "stale-turn"}} {
		if code, body := check(denied.token, denied.turn, project); code != http.StatusForbidden {
			t.Errorf("unauthorized path check returned %d %s", code, body)
		}
	}
	if len(f.s.reg.Sessions) != sessions || len(f.s.reg.Tasks) != tasks || len(f.s.reg.Channels) != channels || len(f.terminal.started) != starts {
		t.Fatal("a path check created a session, task, channel or terminal")
	}
}
