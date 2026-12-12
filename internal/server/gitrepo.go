package server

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

func git(dir string, args ...string) (string, error) {
	var out, errb bytes.Buffer
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Stdout, c.Stderr = &out, &errb
	// Never ask for anything: no editor, no credentials, no pager.
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "GIT_PAGER=cat")
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		return out.String(), fmt.Errorf("git %s: %v: %s", args[0], err, msg)
	}
	return out.String(), nil
}

// isGitRepo says whether dir is the top of a git work tree.
func isGitRepo(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// cloneChannel makes dir a local clone of repo on a new branch.
func cloneChannel(repo, dir, branch string) error {
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("%s already exists", dir)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	if _, err := git(filepath.Dir(dir), "clone", "--quiet", "--local", "--", repo, dir); err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	if _, err := git(dir, "checkout", "--quiet", "-b", branch); err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	return nil
}

// cloneRemovable says why a channel's clone may not be deleted, or "" if it
// may: uncommitted files, or commits on its branch the repo does not have
// (neither merged nor fetched).
func cloneRemovable(repo, dir, branch string) (string, error) {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return "", nil // already gone
	}
	st, err := git(dir, "status", "--porcelain")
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
	sha, err := git(dir, "rev-parse", "--verify", "--quiet", branch+"^{commit}")
	if err != nil {
		return "", nil // no commits on the branch at all
	}
	sha = strings.TrimSpace(sha)
	if _, err := git(repo, "cat-file", "-e", sha+"^{commit}"); err != nil {
		return fmt.Sprintf("%s has commits that %s does not have (merge the channel first)", branch, repo), nil
	}
	return "", nil
}

// mergeChannel fetches the channel's branch into repo and merges it into
// the repo's current branch. It refuses when the repo has uncommitted
// changes to tracked files, and aborts a merge that conflicts.
func mergeChannel(repo, dir, branch string) (string, error) {
	if st, err := git(repo, "status", "--porcelain", "--untracked-files=no"); err != nil {
		return "", err
	} else if strings.TrimSpace(st) != "" {
		return "", fmt.Errorf("%s has uncommitted changes; commit or stash them first", repo)
	}
	if _, err := git(repo, "fetch", "--quiet", dir, branch); err != nil {
		return "", err
	}
	out, err := git(repo, "merge", "--no-edit", "FETCH_HEAD")
	if err != nil {
		_, _ = git(repo, "merge", "--abort")
		return "", fmt.Errorf("the merge did not go cleanly and was undone: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return lines[0], nil
}
