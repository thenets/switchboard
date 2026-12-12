package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"switchboard/internal/auth"
	"switchboard/internal/host"
)

func TestFolders(t *testing.T) {
	gitEnv(t)
	home := t.TempDir()
	projects := filepath.Join(home, "projects")
	other := filepath.Join(home, "work")
	for _, d := range []string{
		filepath.Join(projects, "beta"),
		filepath.Join(projects, "Alpha"),
		filepath.Join(projects, ".switchboard-channels", "alpha-x"),
		filepath.Join(other, "gamma"),
		filepath.Join(home, "Library", "secret"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	run(t, filepath.Join(projects, "beta"), "init", "--quiet")
	os.WriteFile(filepath.Join(projects, "notes.txt"), []byte("x"), 0o644)
	os.Symlink(filepath.Join(other, "gamma"), filepath.Join(projects, "linked"))

	s := newTestServer(t, t.TempDir(), newFakeHost())
	// The real sandbox rule: nothing under ~/Library or a hidden folder.
	s.cfg.Sandbox = host.Sandbox{SharedRoot: home}
	s.cfg.FolderRoots = []string{projects, other, home, filepath.Join(home, "missing")}

	got := s.Folders()
	want := []Folder{
		{Name: "Alpha", Path: filepath.Join(projects, "Alpha")},
		{Name: "beta", Path: filepath.Join(projects, "beta"), Git: true},
		{Name: "gamma", Path: filepath.Join(other, "gamma")},
		{Name: "linked", Path: filepath.Join(projects, "linked")},
		{Name: "projects", Path: projects},
		{Name: "work", Path: other},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Folders:\n got  %+v\n want %+v", got, want)
	}

	// Without the sandbox, ~/Library is a folder like any other.
	s.cfg.Sandbox = nil
	s.cfg.FolderRoots = []string{home}
	names := []string{}
	for _, f := range s.Folders() {
		names = append(names, f.Name)
	}
	if want := []string{"Library", "projects", "work"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("no sandbox: %v, want %v", names, want)
	}
}

func TestFoldersDefaultRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, "projects", "demo"), 0o755)
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	s := newTestServer(t, t.TempDir(), newFakeHost())
	got := s.Folders()
	if len(got) != 1 || got[0].Path != filepath.Join(home, "projects", "demo") {
		t.Fatalf("default root: %+v", got)
	}
}

func TestFoldersAPI(t *testing.T) {
	dir := t.TempDir()
	s := newTestServer(t, dir, newFakeHost())
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "demo"), 0o755)
	s.cfg.FolderRoots = []string{root}
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	api := s.Handler()
	for _, c := range []struct {
		who, tok string
		want     int
	}{{"nobody", "", 401}, {"owner", ownerTok, 200}, {"main", mainTok, 200}, {"agent", store.AgentToken("s1"), 403}} {
		r := httptest.NewRequest("GET", "/folders", nil)
		if c.tok != "" {
			r.Header.Set("Authorization", "Bearer "+c.tok)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatalf("%s: %d, want %d", c.who, w.Code, c.want)
		}
		if w.Code != 200 {
			continue
		}
		var out []map[string]any
		if err := json.NewDecoder(w.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		want := []map[string]any{{"name": "demo", "path": filepath.Join(root, "demo"), "git": false}}
		if !reflect.DeepEqual(out, want) {
			t.Fatalf("%s: %v", c.who, out)
		}
	}
}
