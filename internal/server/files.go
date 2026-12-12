package server

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The Make tab lists the files the sessions changed lately
// (docs/design/tasks.md §9): every session's folder and every channel's
// folder that is a git work tree, read through safeGitDir so nothing a
// worker planted in its clone runs here. A file counts when git status
// shows it (uncommitted: added, modified, deleted, untracked) or a commit
// on HEAD touched it within RecentFilesWindow.

// RecentFilesWindow is how far back commits count.
const RecentFilesWindow = 14 * 24 * time.Hour

// recentFolderLimit caps the folders read per request (newest sessions
// first), so a long session history does not make the call slow.
const recentFolderLimit = 40

// RecentFile is one changed file, as GET /files/recent shows it.
type RecentFile struct {
	Path   string `json:"path"`   // absolute, on the Mac
	Rel    string `json:"rel"`    // inside its folder
	Name   string `json:"name"`   // the last path element
	Folder string `json:"folder"` // the work tree it is in
	// Change: added, modified, deleted, renamed, untracked (uncommitted),
	// or committed (a recent commit on HEAD; deleted if it is gone since).
	Change   string    `json:"change"`
	Modified time.Time `json:"modified"`
	// The newest session working in the folder, and its channel.
	Session     string `json:"session,omitempty"`
	SessionName string `json:"session_name,omitempty"`
	Agent       string `json:"agent,omitempty"`
	Channel     string `json:"channel,omitempty"`
}

type recentFolder struct {
	dir                                  string
	session, sessionName, agent, channel string
	active                               time.Time
}

// RecentFiles lists up to limit changed files across the sessions'
// folders, newest first, one entry per path.
func (s *Server) RecentFiles(limit int, now time.Time) []RecentFile {
	if limit <= 0 {
		limit = 50
	}
	folders := s.recentFolders()
	byPath := map[string]RecentFile{}
	for _, f := range folders {
		for _, rf := range folderChanges(f, now) {
			if old, ok := byPath[rf.Path]; !ok || rf.Modified.After(old.Modified) {
				byPath[rf.Path] = rf
			}
		}
	}
	out := make([]RecentFile, 0, len(byPath))
	for _, rf := range byPath {
		out = append(out, rf)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Modified.Equal(out[j].Modified) {
			return out[i].Modified.After(out[j].Modified)
		}
		return out[i].Path < out[j].Path
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// recentFolders: each distinct folder, with the newest session in it
// (sessions newest first, then channels without a session).
func (s *Server) recentFolders() []recentFolder {
	s.mu.Lock()
	var list []recentFolder
	seen := map[string]bool{}
	add := func(f recentFolder) {
		if f.dir == "" {
			return
		}
		f.dir = filepath.Clean(f.dir)
		if seen[f.dir] {
			return
		}
		seen[f.dir] = true
		list = append(list, f)
	}
	sessions := append([]*Session(nil), s.reg.Sessions...)
	sort.SliceStable(sessions, func(i, j int) bool { return sessionTime(sessions[i]).After(sessionTime(sessions[j])) })
	for _, sess := range sessions {
		if sess.PendingStart {
			continue
		}
		name := sess.Title
		if name == "" {
			name = sess.Name
		}
		add(recentFolder{dir: sess.Dir, session: sess.ID, sessionName: name, agent: sess.Agent,
			channel: sess.Channel, active: sessionTime(sess)})
	}
	for _, c := range s.reg.Channels {
		if !c.Pending {
			add(recentFolder{dir: c.Dir, agent: c.Agent, channel: c.ID})
		}
	}
	s.mu.Unlock()
	if len(list) > recentFolderLimit {
		list = list[:recentFolderLimit]
	}
	return list
}

func sessionTime(s *Session) time.Time {
	if !s.ActiveAt.IsZero() {
		return s.ActiveAt
	}
	if !s.Updated.IsZero() {
		return s.Updated
	}
	return s.Created
}

// folderChanges reads one folder's changes; a folder that is not a plain
// git work tree, or that git cannot read, gives nothing.
func folderChanges(f recentFolder, now time.Time) []RecentFile {
	if !isGitRepo(f.dir) {
		return nil
	}
	gd, err := safeGitDir(f.dir)
	if err != nil {
		return nil
	}
	defer os.RemoveAll(gd)
	var out []RecentFile
	seen := map[string]bool{}
	mk := func(rel, change string, at time.Time) {
		path, ok := insideFolder(f.dir, rel)
		if !ok || seen[rel] {
			return
		}
		seen[rel] = true
		out = append(out, RecentFile{Path: path, Rel: rel, Name: filepath.Base(rel), Folder: f.dir,
			Change: change, Modified: at, Session: f.session, SessionName: f.sessionName,
			Agent: f.agent, Channel: f.channel})
	}
	if st, err := gitIn(gd, f.dir, "status", "--porcelain=v1", "-z", "--untracked-files=all",
		"--ignore-submodules=all", "--no-renames"); err == nil {
		for _, e := range parseStatusZ(st) {
			at := f.active
			if fi, err := os.Lstat(filepath.Join(f.dir, e.rel)); err == nil {
				at = fi.ModTime()
			}
			if at.IsZero() {
				at = now
			}
			mk(e.rel, e.change, at)
		}
	}
	since := now.Add(-RecentFilesWindow).UTC().Format("2006-01-02 15:04:05 -0700")
	if lg, err := gitIn(gd, f.dir, "-c", "core.quotePath=false", "log", "--no-renames", "--name-only",
		"--format=%x1e%ct", "-n", "100", "--since="+since, "HEAD", "--"); err == nil {
		for _, c := range parseLogNames(lg) {
			change := "committed"
			if _, err := os.Lstat(filepath.Join(f.dir, c.rel)); err != nil {
				change = "deleted"
			}
			mk(c.rel, change, c.at)
		}
	}
	return out
}

// insideFolder joins rel to dir, refusing anything that leaves it or
// points into .git.
func insideFolder(dir, rel string) (string, bool) {
	if rel == "" || filepath.IsAbs(rel) {
		return "", false
	}
	clean := filepath.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false
	}
	if clean == ".git" || strings.HasPrefix(clean, ".git"+string(filepath.Separator)) {
		return "", false
	}
	return filepath.Join(dir, clean), true
}

type statusEntry struct{ rel, change string }

// parseStatusZ reads `git status --porcelain=v1 -z` (renames off).
func parseStatusZ(out string) []statusEntry {
	var list []statusEntry
	for _, rec := range strings.Split(out, "\x00") {
		if len(rec) < 4 {
			continue
		}
		xy, rel := rec[:2], rec[3:]
		if strings.HasSuffix(rel, "/") {
			continue // a whole untracked folder (should not happen with -uall)
		}
		change := "modified"
		switch {
		case xy == "??":
			change = "untracked"
		case strings.ContainsRune(xy, 'D'):
			change = "deleted"
		case strings.ContainsRune(xy, 'A'):
			change = "added"
		}
		list = append(list, statusEntry{rel: rel, change: change})
	}
	return list
}

type logEntry struct {
	rel string
	at  time.Time
}

// parseLogNames reads `git log --name-only --format=%x1e%ct`, newest
// first: each file once, at the newest commit that touched it. Paths git
// still quotes (control characters) are skipped.
func parseLogNames(out string) []logEntry {
	var list []logEntry
	seen := map[string]bool{}
	for _, commit := range strings.Split(out, "\x1e") {
		lines := strings.Split(strings.TrimSpace(commit), "\n")
		if len(lines) == 0 || lines[0] == "" {
			continue
		}
		secs, err := strconv.ParseInt(strings.TrimSpace(lines[0]), 10, 64)
		if err != nil {
			continue
		}
		at := time.Unix(secs, 0)
		for _, l := range lines[1:] {
			l = strings.TrimRight(l, "\r")
			if l == "" || strings.HasPrefix(l, `"`) || seen[l] {
				continue
			}
			seen[l] = true
			list = append(list, logEntry{rel: l, at: at})
		}
	}
	return list
}

// serveRecentFiles is GET /files/recent?limit=N (default 50, at most 200).
func (s *Server) serveRecentFiles(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	reply(w, s.RecentFiles(limit, time.Now()), nil)
}
