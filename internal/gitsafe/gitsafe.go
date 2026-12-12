// Package gitsafe runs git on folders an agent can write, without letting
// what the agent planted there run anything: the server uses it on this
// machine, and sb-node uses the very same code on remote machines
// (docs/machines.md §7).
package gitsafe

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// A channel on a git repo works in a local clone of it (docs/channels.md):
// `git clone --local` hardlinks the objects, so it is cheap, and the clone's
// .git is a plain folder inside it, so the worker container needs nothing
// mounted but the clone itself.

// SafeFlags go before every git command the server runs. A worker can
// write anything into its channel clone, and git honours settings that run
// programs (docs/isolation.md): these turn off the ones that need no named
// driver. Commands that read a worker's clone also go through SafeGitDir,
// which drops the clone's own config altogether.
var SafeFlags = []string{
	"-c", "core.fsmonitor=false",
	"-c", "core.hooksPath=/dev/null",
	"-c", "protocol.ext.allow=never",
	"-c", "core.sshCommand=false",
	"-c", "diff.external=",
}

func Git(dir string, args ...string) (string, error) {
	var out, errb bytes.Buffer
	full := append(append(append([]string{}, SafeFlags...), "-C", dir), args...)
	c := exec.Command("git", full...)
	c.Stdout, c.Stderr = &out, &errb
	// Never ask for anything: no editor, no credentials, no pager.
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "GIT_PAGER=cat",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_NO_REPLACE_OBJECTS=1")
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		return out.String(), fmt.Errorf("git %s: %v: %s", args[0], err, msg)
	}
	return out.String(), nil
}

// GitIn runs git on the work tree dir, reading the repository through gitdir.
func GitIn(gitdir, dir string, args ...string) (string, error) {
	return Git(dir, append([]string{"--git-dir=" + gitdir, "--work-tree=" + dir}, args...)...)
}

// SafeGitDir makes a throw-away git directory for a worker's clone: its
// HEAD, index, refs and excludes, its objects borrowed through alternates,
// and a fresh config of our own. Git run on it never reads the clone's
// config, so nothing the worker planted there (fsmonitor, filter drivers,
// core.worktree, hooks) can run on this machine. A .git that is not a plain
// directory, or holds symlinks where we copy, is refused. The caller removes
// the returned directory.
func SafeGitDir(dir string) (string, error) {
	src := filepath.Join(dir, ".git")
	if fi, err := os.Lstat(src); err != nil {
		return "", err
	} else if !fi.IsDir() {
		return "", fmt.Errorf("%s is not a plain git directory", src)
	}
	tmp, err := os.MkdirTemp("", "sb-gitdir-")
	if err != nil {
		return "", err
	}
	fail := func(err error) (string, error) { _ = os.RemoveAll(tmp); return "", err }
	for _, name := range []string{"HEAD", "index", "packed-refs", "info/exclude"} {
		if err := copyPlainFile(filepath.Join(src, name), filepath.Join(tmp, name)); err != nil && !os.IsNotExist(err) {
			return fail(err)
		}
	}
	if fi, err := os.Lstat(filepath.Join(src, "refs")); err == nil {
		if !fi.IsDir() {
			return fail(fmt.Errorf("%s/refs is not a directory", src))
		}
		if err := os.CopyFS(filepath.Join(tmp, "refs"), os.DirFS(filepath.Join(src, "refs"))); err != nil {
			return fail(err)
		}
	}
	objs := filepath.Join(src, "objects")
	if fi, err := os.Lstat(objs); err != nil || !fi.IsDir() {
		return fail(fmt.Errorf("%s has no plain objects directory", src))
	}
	if err := os.MkdirAll(filepath.Join(tmp, "objects", "info"), 0o700); err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, "refs"), 0o700); err != nil {
		return fail(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "objects", "info", "alternates"), []byte(objs+"\n"), 0o600); err != nil {
		return fail(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "config"), []byte("[core]\n\trepositoryformatversion = 0\n\tbare = false\n"), 0o600); err != nil {
		return fail(err)
	}
	return tmp, nil
}

// copyPlainFile copies a regular file, refusing symlinks and anything else.
func copyPlainFile(from, to string) error {
	fi, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", from)
	}
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return os.WriteFile(to, b, 0o600)
}

// IsRepo says whether dir is the top of a git work tree.
func IsRepo(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// Clone makes dir a local clone of repo on a new branch.
func Clone(repo, dir, branch string) error {
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("%s already exists", dir)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	if _, err := Git(filepath.Dir(dir), "clone", "--quiet", "--local", "--", repo, dir); err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	if _, err := Git(dir, "checkout", "--quiet", "-b", branch); err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	return nil
}

// Removable says why a channel's clone may not be deleted, or "" if it
// may: uncommitted files, or commits on its branch the repo does not have
// (neither merged nor fetched).
func Removable(repo, dir, branch string) (string, error) {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return "", nil // already gone
	}
	gd, err := SafeGitDir(dir)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(gd)
	st, err := GitIn(gd, dir, "status", "--porcelain", "--ignore-submodules=all")
	if err != nil {
		return "", err
	}
	if st = strings.TrimRight(st, "\n"); st != "" {
		lines := strings.Split(st, "\n")
		if len(lines) > 5 {
			lines = append(lines[:5], fmt.Sprintf("… and %d more", len(lines)-5))
		}
		return "the clone has uncommitted changes:\n" + strings.Join(lines, "\n"), nil
	}
	sha, err := GitIn(gd, dir, "rev-parse", "--verify", "--quiet", branch+"^{commit}")
	if err != nil {
		return "", nil // no commits on the branch at all
	}
	sha = strings.TrimSpace(sha)
	if _, err := Git(repo, "cat-file", "-e", sha+"^{commit}"); err != nil {
		return fmt.Sprintf("%s has commits that %s does not have (merge the channel first)", branch, repo), nil
	}
	return "", nil
}

// Merge fetches the channel's branch into repo and merges it into
// the repo's current branch. It refuses when the repo has uncommitted
// changes to tracked files, and aborts a merge that conflicts.
func Merge(repo, dir, branch string) (string, error) {
	if st, err := Git(repo, "status", "--porcelain", "--untracked-files=no"); err != nil {
		return "", err
	} else if strings.TrimSpace(st) != "" {
		return "", fmt.Errorf("%s has uncommitted changes; commit or stash them first", repo)
	}
	// Fetch from a clean copy of the clone's git directory, so git never
	// reads the config the worker could have written.
	gd, err := SafeGitDir(dir)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(gd)
	if _, err := Git(repo, "fetch", "--quiet", "--no-recurse-submodules", gd, branch); err != nil {
		return "", err
	}
	out, err := Git(repo, "merge", "--no-edit", "FETCH_HEAD")
	if err != nil {
		_, _ = Git(repo, "merge", "--abort")
		return "", fmt.Errorf("the merge did not go cleanly and was undone: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return lines[0], nil
}
