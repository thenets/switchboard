package server

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"switchboard/internal/auth"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A session's folder: committed, modified, untracked and deleted files
// all show, newest first, one entry per path, with the session's name.
func TestRecentFilesAcrossSessions(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)

	repo := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "init", "--quiet", "-b", "main")
	write(t, filepath.Join(repo, "README.md"), "one\n")
	write(t, filepath.Join(repo, "gone.txt"), "x\n")
	write(t, filepath.Join(repo, "docs", "plan.md"), "plan\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "--quiet", "-m", "first")
	// Uncommitted: a change, a new file and a deletion.
	write(t, filepath.Join(repo, "README.md"), "two\n")
	write(t, filepath.Join(repo, "new", "notes.patch"), "+x\n")
	if err := os.Remove(filepath.Join(repo, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(repo, "README.md"), old, old); err != nil {
		t.Fatal(err)
	}

	plain := t.TempDir() // not a git folder: nothing from it
	write(t, filepath.Join(plain, "x.md"), "x\n")

	if _, err := s.StartSession("fake", repo, "builder", luiz); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartSession("fake", plain, "", luiz); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartSession("fake", repo, "second", luiz); err != nil { // same folder: read once
		t.Fatal(err)
	}

	got := s.RecentFiles(50, time.Now())
	byRel := map[string]RecentFile{}
	for _, f := range got {
		if _, dup := byRel[f.Rel]; dup {
			t.Fatalf("%s listed twice", f.Rel)
		}
		byRel[f.Rel] = f
	}
	want := map[string]string{
		"README.md":       "modified",
		"new/notes.patch": "untracked",
		"gone.txt":        "deleted",
		"docs/plan.md":    "committed",
	}
	if len(byRel) != len(want) {
		t.Fatalf("got %d files %v, want %v", len(byRel), got, want)
	}
	for rel, change := range want {
		f, ok := byRel[rel]
		if !ok {
			t.Fatalf("%s missing: %v", rel, got)
		}
		if f.Change != change {
			t.Errorf("%s: change %q, want %q", rel, f.Change, change)
		}
		if f.Path != filepath.Join(repo, rel) || f.Folder != repo || f.Name != filepath.Base(rel) {
			t.Errorf("%s: path %q folder %q name %q", rel, f.Path, f.Folder, f.Name)
		}
		if f.SessionName != "second" || f.Agent != "fake" {
			t.Errorf("%s: session %q agent %q, want the newest session", rel, f.SessionName, f.Agent)
		}
	}
	for i := 1; i < len(got); i++ {
		if got[i].Modified.After(got[i-1].Modified) {
			t.Fatalf("not newest first: %v", got)
		}
	}
	if got[len(got)-1].Rel != "README.md" {
		t.Errorf("the hour-old change should be last, got %v", got)
	}
	if two := s.RecentFiles(2, time.Now()); len(two) != 2 {
		t.Errorf("limit 2: got %d", len(two))
	}
}

// Reading a worker's clone must not run what it planted in .git/config.
func TestRecentFilesIgnoresPlantedConfig(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	root := t.TempDir()
	dir := filepath.Join(root, "clone")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "--quiet", "-b", "main")
	write(t, filepath.Join(dir, "a.txt"), "one\n")
	write(t, filepath.Join(dir, ".gitattributes"), "*.txt filter=evil\n")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "--quiet", "-m", "first")
	write(t, filepath.Join(dir, "a.txt"), "two\n")
	marker := filepath.Join(root, "ran")
	for k, v := range map[string]string{
		"core.fsmonitor":     "sh -c 'echo fsmonitor >> " + marker + "'",
		"filter.evil.clean":  "sh -c 'echo clean >> " + marker + "; cat'",
		"filter.evil.smudge": "sh -c 'echo smudge >> " + marker + "; cat'",
		"core.pager":         "sh -c 'echo pager >> " + marker + "'",
	} {
		runGit(t, dir, "config", k, v)
	}
	if _, err := s.StartSession("fake", dir, "", luiz); err != nil {
		t.Fatal(err)
	}
	got := s.RecentFiles(50, time.Now())
	if len(got) == 0 {
		t.Fatal("no files")
	}
	if b, err := os.ReadFile(marker); err == nil {
		t.Fatalf("planted config ran: %s", b)
	}
}

func TestInsideFolder(t *testing.T) {
	for _, rel := range []string{"", "..", "../x", "/etc/passwd", ".git", ".git/config", "a/../../x"} {
		if _, ok := insideFolder("/r", rel); ok {
			t.Errorf("%q accepted", rel)
		}
	}
	if p, ok := insideFolder("/r", "a/b.md"); !ok || p != "/r/a/b.md" {
		t.Errorf("a/b.md: %q %v", p, ok)
	}
}

func TestParseLogNames(t *testing.T) {
	out := "\x1e200\n\nb.md\na.md\n\x1e100\n\na.md\n\"q\\tx\"\nc.md\n"
	got := parseLogNames(out)
	var names []string
	for _, e := range got {
		names = append(names, e.rel+"@"+strconv.FormatInt(e.at.Unix(), 10))
	}
	if strings.Join(names, ",") != "b.md@200,a.md@200,c.md@100" {
		t.Fatalf("got %v", names)
	}
}

// GET /files/recent is the owner's: the main session may not list a
// channel's files.
func TestRecentFilesRoute(t *testing.T) {
	h := newFakeHost()
	dir := t.TempDir()
	s := newTestServer(t, dir, h)
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	api := s.Handler()
	for _, c := range []struct {
		tok  string
		want int
	}{{"", 401}, {mainTok, 403}, {ownerTok, 200}} {
		r := httptest.NewRequest("GET", "/files/recent?limit=5", nil)
		if c.tok != "" {
			r.Header.Set("Authorization", "Bearer "+c.tok)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("token %q: got %d, want %d", c.tok, w.Code, c.want)
		}
		if c.want == 200 && strings.TrimSpace(w.Body.String()) != "[]" {
			t.Errorf("no sessions: got %s", w.Body.String())
		}
	}
}
