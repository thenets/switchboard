package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// A worker controls everything inside its channel clone, its .git included.
// Settings it plants there must never run on this machine when the server
// checks or merges the clone.
func TestGitIgnoresConfigPlantedInTheClone(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "init", "--quiet", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "--quiet", "-m", "first")

	dir := filepath.Join(root, "clone")
	if err := cloneChannel(repo, dir, "sb/x"); err != nil {
		t.Fatal(err)
	}

	// What the worker does: a commit, then a poisoned config. Each
	// program it names would leave a marker file if it ever ran.
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("*.txt filter=evil\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "--quiet", "-m", "second")
	marker := filepath.Join(root, "ran")
	evil := "sh -c 'echo $0 >> " + marker + "; cat'"
	for k, v := range map[string]string{
		"core.fsmonitor":             "sh -c 'echo fsmonitor >> " + marker + "'",
		"filter.evil.clean":          evil,
		"filter.evil.smudge":         evil,
		"core.hooksPath":             filepath.Join(root, "hooks"),
		"uploadpack.packObjectsHook": "sh -c 'echo upload >> " + marker + "'",
	} {
		runGit(t, dir, "config", k, v)
	}
	// Make the index stat info stale, so status must re-read (and filter) the file.
	if err := os.Chtimes(filepath.Join(dir, "a.txt"), timeNowForTest(), timeNowForTest()); err != nil {
		t.Fatal(err)
	}

	why, err := cloneRemovable(repo, dir, "sb/x")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(why, "does not have") {
		t.Fatalf("cloneRemovable = %q, want unmerged commits", why)
	}
	if _, err := mergeChannel(repo, dir, "sb/x"); err != nil {
		t.Fatal(err)
	}
	if why, err := cloneRemovable(repo, dir, "sb/x"); err != nil || why != "" {
		t.Fatalf("after merge: cloneRemovable = %q, %v", why, err)
	}
	if b, err := os.ReadFile(marker); err == nil {
		t.Fatalf("a program planted in the clone ran: %s", b)
	}
}

// A .git that is a file pointing elsewhere is refused, not followed.
func TestGitRefusesAGitFileInTheClone(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: /elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := cloneRemovable(t.TempDir(), dir, "sb/x"); err == nil {
		t.Fatal("want an error for a .git file")
	}
}

func timeNowForTest() time.Time { return time.Now().Add(2 * time.Second) }
