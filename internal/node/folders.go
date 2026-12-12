package node

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"switchboard/internal/gitsafe"
)

// ChannelsDirName is the one hidden folder allowed under a root: it holds
// the clones of channels on this machine, as on the server.
const ChannelsDirName = ".switchboard-channels"

// Folder is a candidate project folder under a root (GET /folders?machine=).
type Folder struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Git  bool   `json:"git"`
}

// ExpandRoot turns a leading ~ into the home folder.
func ExpandRoot(root string) string {
	if root == "~" || strings.HasPrefix(root, "~/") || strings.HasPrefix(root, `~\`) {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, root[1:])
	}
	return root
}

func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	// Resolve the part that exists, keep the rest.
	parent, base := filepath.Dir(p), filepath.Base(p)
	if parent == p {
		return p
	}
	return filepath.Join(resolve(parent), base)
}

func hidden(name string) bool { return strings.HasPrefix(name, ".") }

// CheckDir allows a folder strictly inside one of roots (§2.2 step 6): not
// a root itself, nothing hidden on the way (but a channel's clone under
// .switchboard-channels), symlinks resolved first. It returns the cleaned
// absolute path.
func CheckDir(roots []string, dir string) (string, error) {
	if len(roots) == 0 {
		return "", errors.New("this machine has no folder roots: add one with switchboard machines add --root")
	}
	if !filepath.IsAbs(dir) {
		dir = ExpandRoot(dir)
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("a folder must be an absolute path: %q", dir)
	}
	dir = filepath.Clean(dir)
	real := resolve(dir)
	for _, root := range roots {
		r := resolve(filepath.Clean(ExpandRoot(root)))
		rel, err := filepath.Rel(r, real)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		parts := strings.Split(rel, string(filepath.Separator))
		for i, p := range parts {
			if hidden(p) && !(i == 0 && p == ChannelsDirName && len(parts) > 1) {
				return "", fmt.Errorf("refusing hidden folder %s in %s", p, dir)
			}
		}
		return dir, nil
	}
	return "", fmt.Errorf("%s is not strictly inside a root of this machine (%s)", dir, strings.Join(roots, ", "))
}

// CheckDirExists is CheckDir plus: the folder exists.
func CheckDirExists(roots []string, dir string) (string, error) {
	d, err := CheckDir(roots, dir)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(d); err != nil || !st.IsDir() {
		return "", fmt.Errorf("no folder %s on this machine", d)
	}
	return d, nil
}

// ListFolders lists the folders one level under each root that a session
// could use, sorted by name then path.
func ListFolders(roots []string) []Folder {
	out := []Folder{}
	seen := map[string]bool{}
	for _, root := range roots {
		r := filepath.Clean(ExpandRoot(root))
		entries, err := os.ReadDir(r)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if hidden(e.Name()) {
				continue
			}
			p := filepath.Join(r, e.Name())
			if st, err := os.Stat(p); err != nil || !st.IsDir() || seen[p] {
				continue
			}
			if _, err := CheckDir(roots, p); err != nil {
				continue
			}
			seen[p] = true
			out = append(out, Folder{Name: e.Name(), Path: p, Git: gitsafe.IsRepo(p)})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a != b {
			return a < b
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// ChannelClone is where a channel's clone of repo goes on a machine: in
// the hidden channels folder of the root that holds repo.
func ChannelClone(roots []string, repo, name string) (string, error) {
	repo, err := CheckDir(roots, repo)
	if err != nil {
		return "", err
	}
	real := resolve(repo)
	for _, root := range roots {
		r := resolve(filepath.Clean(ExpandRoot(root)))
		if rel, err := filepath.Rel(r, real); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.Join(r, ChannelsDirName, filepath.Base(repo)+"-"+name), nil
		}
	}
	return "", fmt.Errorf("no root holds %s", repo)
}
