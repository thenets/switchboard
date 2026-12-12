package server

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Folder is a candidate project folder for a new channel (GET /folders).
type Folder struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Git  bool   `json:"git"`
}

func (c Config) folderRoots() []string {
	if len(c.FolderRoots) > 0 {
		return c.FolderRoots
	}
	home, _ := os.UserHomeDir()
	return []string{filepath.Join(home, "projects")}
}

// Folders lists the subfolders of the project roots that a channel could
// use: no hidden ones (channels' clones live in a hidden folder), and, with
// the sandbox, only the ones it would mount. Sorted by name, then path.
func (s *Server) Folders() []Folder {
	out := []Folder{}
	seen := map[string]bool{}
	for _, root := range s.cfg.folderRoots() {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			p := filepath.Join(filepath.Clean(root), name)
			// A symlink counts if it leads to a folder.
			if st, err := os.Stat(p); err != nil || !st.IsDir() {
				continue
			}
			if seen[p] {
				continue
			}
			if s.cfg.Sandbox != nil && s.cfg.Sandbox.CheckProjectDir(p) != nil {
				continue
			}
			seen[p] = true
			out = append(out, Folder{Name: name, Path: p, Git: isGitRepo(p)})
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
