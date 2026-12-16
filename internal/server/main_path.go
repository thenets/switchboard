package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

var errMainPathScope = errors.New("select a non-hidden, unprotected path inside a configured local project root")
var errMainPathUnsafe = errors.New("the path could not be checked safely")

type mainPathResult struct {
	Exists bool   `json:"exists"`
	Kind   string `json:"kind,omitempty"`
}

func (s *Server) serveMainProjectPath(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Turn string `json:"turn"`
		Path string `json:"path"`
	}
	if !decode(w, r, &in) {
		return
	}
	s.mu.Lock()
	sess, err := s.mainCallerLocked(callerOf(r))
	turn := s.findTaskLocked(in.Turn)
	allowed := err == nil && turn != nil && turn.Session == sess.ID && turn.Origin == OriginLuiz &&
		turn.MainClaimed && !turn.MainCompleted && turn.open()
	s.mu.Unlock()
	if !allowed {
		fail(w, http.StatusForbidden, errForbidden)
		return
	}

	out, err := s.mainProjectPath(in.Path)
	reply(w, out, err)
}

func (s *Server) mainProjectPath(path string) (mainPathResult, error) {
	if !filepath.IsAbs(path) || len(path) > 4096 || strings.ContainsFunc(path, unicode.IsControl) {
		return mainPathResult{}, errMainPathScope
	}
	for part := range strings.SplitSeq(path, string(filepath.Separator)) {
		if part == ".." {
			return mainPathResult{}, errMainPathScope
		}
	}
	path = filepath.Clean(path)

	for _, configured := range s.cfg.folderRoots() {
		realRoot, err := filepath.EvalSymlinks(configured)
		if err != nil {
			continue
		}
		// Match the configured root and its canonical spelling. Resolve only
		// the configured root so a caller cannot supply a symlink into it.
		for _, root := range []string{filepath.Clean(configured), realRoot} {
			rel, err := filepath.Rel(root, path)
			if err != nil || rel == "." || !filepath.IsLocal(rel) {
				continue
			}
			parts := strings.Split(rel, string(filepath.Separator))
			for _, part := range parts {
				if protectedProjectName(part) {
					return mainPathResult{}, errMainPathScope
				}
			}
			return s.statMainProjectPath(realRoot, parts)
		}
	}
	return mainPathResult{}, errMainPathScope
}

func (s *Server) statMainProjectPath(realRoot string, parts []string) (mainPathResult, error) {
	root, err := openVerifiedProject(realRoot)
	if err != nil {
		return mainPathResult{}, errMainPathUnsafe
	}
	defer func() { root.Close() }()
	dir, err := root.Stat(".")
	if err != nil {
		return mainPathResult{}, errMainPathUnsafe
	}

	for i, part := range parts {
		st, err := root.Lstat(part)
		missing := errors.Is(err, os.ErrNotExist)
		if !missing && (err != nil || !projectSameDevice(dir, st) ||
			(!st.IsDir() && (!st.Mode().IsRegular() || !projectSingleLink(st)))) {
			return mainPathResult{}, errMainPathUnsafe
		}
		if i == 0 && s.projectOverlapsProtected(filepath.Join(realRoot, part)) {
			return mainPathResult{}, errMainPathScope
		}
		if missing {
			return mainPathResult{}, nil
		}
		if !st.IsDir() {
			if i != len(parts)-1 {
				return mainPathResult{}, nil
			}
			return mainPathResult{Exists: true, Kind: "file"}, nil
		}
		if i == len(parts)-1 {
			return mainPathResult{Exists: true, Kind: "directory"}, nil
		}
		child, err := root.OpenRoot(part)
		if err != nil {
			return mainPathResult{}, errMainPathUnsafe
		}
		root.Close()
		root = child
		dir, err = root.Stat(".")
		if err != nil || !os.SameFile(st, dir) {
			return mainPathResult{}, errMainPathUnsafe
		}
	}
	return mainPathResult{}, errMainPathScope
}
