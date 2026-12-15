package server

// Retention keeps the state folder's size bounded (docs/production.md,
// step 3: the policy):
//
//   - a local session's terminal.log is written by `switchboard pipe-log`,
//     which rotates it at the cap (one old file kept); a machine session's
//     is rotated here as its records arrive;
//   - events.jsonl is rotated at its cap, three old files kept;
//   - once an hour, ended sessions older than the retention period lose
//     their folder and their registry entry, and their finished tasks move
//     to tasks-archive.jsonl, which GET /tasks/archive pages through.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/fsutil"
)

// Retention defaults and limits.
const (
	DefaultRetentionDays  = 14
	DefaultTerminalLogMB  = 5
	DefaultEventsMB       = 20
	DefaultTasksArchiveMB = 64

	maxRetentionDays = 3650
	maxCapMB         = 1024

	terminalLogKeep = 1
	eventsKeep      = 3
	archiveKeep     = 1

	// pruneEvery is how often the watcher loop prunes; the first pass
	// runs pruneFirst after the server starts.
	pruneEvery = time.Hour
	pruneFirst = 10 * time.Minute

	// LogPipeCapped marks a session whose terminal.log goes through
	// `switchboard pipe-log` (Session.LogPipe).
	LogPipeCapped = "pipe-log"
)

const mib = 1 << 20

func intPtr(v int) *int { return &v }

func orDefault(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

// fillRetention sets every retention field to its value or its default.
func (st *Settings) fillRetention() {
	st.RetentionDays = intPtr(orDefault(st.RetentionDays, DefaultRetentionDays))
	st.TerminalLogMB = intPtr(orDefault(st.TerminalLogMB, DefaultTerminalLogMB))
	st.EventsMB = intPtr(orDefault(st.EventsMB, DefaultEventsMB))
	st.TasksArchiveMB = intPtr(orDefault(st.TasksArchiveMB, DefaultTasksArchiveMB))
}

// setRetention takes the retention fields in sets (nil keeps a value).
func (st *Settings) setRetention(in Settings) error {
	if in.RetentionDays != nil {
		if v := *in.RetentionDays; v < 0 || v > maxRetentionDays {
			return fmt.Errorf("retention_days must be 0 (keep everything) to %d", maxRetentionDays)
		}
		st.RetentionDays = intPtr(*in.RetentionDays)
	}
	for _, c := range []struct {
		name    string
		in, out **int
	}{
		{"terminal_log_mb", &in.TerminalLogMB, &st.TerminalLogMB},
		{"events_mb", &in.EventsMB, &st.EventsMB},
		{"tasks_archive_mb", &in.TasksArchiveMB, &st.TasksArchiveMB},
	} {
		if *c.in == nil {
			continue
		}
		if v := **c.in; v < 1 || v > maxCapMB {
			return fmt.Errorf("%s must be 1 to %d", c.name, maxCapMB)
		}
		*c.out = intPtr(**c.in)
	}
	return nil
}

func (st Settings) retentionText() string {
	st.fillRetention()
	return fmt.Sprintf(" retention_days=%d terminal_log_mb=%d events_mb=%d tasks_archive_mb=%d",
		*st.RetentionDays, *st.TerminalLogMB, *st.EventsMB, *st.TasksArchiveMB)
}

// capOf is a cap in bytes, from a setting in MB.
func capOf(p *int, def int) int64 { return int64(orDefault(p, def)) * mib }

// ---- terminal.log ----

// piper is a host that can pipe a terminal's output through a command of
// ours (host.Tmux): the capped `switchboard pipe-log`.
type piper interface {
	StartPiped(name, dir string, env map[string]string, argv []string, pipe []string) error
	Repipe(name string, pipe []string) error
}

// logPipe is the command that writes a local session's terminal.log, or
// nil when there is no binary to run it (tests): then `cat >>`, uncapped.
func (s *Server) logPipe(logPath string, maxBytes int64) []string {
	if s.cfg.Exe == "" || maxBytes <= 0 {
		return nil
	}
	if st, err := os.Stat(s.cfg.Exe); err != nil || st.IsDir() {
		return nil
	}
	return []string{s.cfg.Exe, "pipe-log", "--max", strconv.FormatInt(maxBytes, 10), logPath}
}

func (s *Server) terminalLogCapLocked() int64 {
	return capOf(s.reg.Settings.TerminalLogMB, DefaultTerminalLogMB)
}

// startTerminal starts a local session's terminal, its log through
// pipe-log when the host can. Called off the lock.
func (s *Server) startTerminal(sess *Session, cwd string, env map[string]string, argv []string) error {
	s.mu.Lock()
	limit := s.terminalLogCapLocked()
	s.mu.Unlock()
	if p, ok := s.cfg.Host.(piper); ok {
		if pipe := s.logPipe(sess.Log, limit); pipe != nil {
			if err := p.StartPiped(sess.Terminal, cwd, env, argv, pipe); err != nil {
				return err
			}
			sess.LogPipe = LogPipeCapped
			return nil
		}
	}
	return s.cfg.Host.Start(sess.Terminal, cwd, env, argv, sess.Log)
}

// repipeLocked moves live local sessions still logging through `cat >>`
// (started before retention existed) to pipe-log, once. s.mu held.
func (s *Server) repipeLocked() {
	p, ok := s.cfg.Host.(piper)
	if !ok {
		return
	}
	limit := s.terminalLogCapLocked()
	for _, sess := range s.reg.Sessions {
		if !sess.live() || sess.Machine != "" || sess.Terminal == "" || sess.PendingStart || sess.Launching || sess.LogPipe == LogPipeCapped {
			continue
		}
		pipe := s.logPipe(sess.Log, limit)
		if pipe == nil {
			return
		}
		if err := p.Repipe(sess.Terminal, pipe); err != nil {
			slog.Warn("moving terminal.log to pipe-log", "session", sess.ID, "err", err)
			continue
		}
		sess.LogPipe = LogPipeCapped
	}
}

// rotateMachineLogLocked rotates a machine session's log before n more
// bytes go in, when they would pass the cap. The registry is saved at
// once with the new offset, so the crash repair (truncateMachineLogs)
// keeps working. s.mu held.
func (s *Server) rotateMachineLogLocked(sess *Session, n int) bool {
	limit := s.terminalLogCapLocked()
	if limit <= 0 || sess.NodeLogBytes == 0 || sess.NodeLogBytes+int64(n) <= limit {
		return false
	}
	if err := fsutil.Rotate(sess.Log, terminalLogKeep); err != nil {
		slog.Warn("rotating terminal.log", "session", sess.ID, "err", err)
		return false
	}
	sess.NodeLogBytes = 0
	s.saveLocked()
	return true
}

// ---- events.jsonl ----

// writeEventLocked appends one event to events.jsonl, rotating it at its
// cap. The file is opened for each event, as before. s.mu held.
func (s *Server) writeEventLocked(e Event) {
	line, err := json.Marshal(e)
	if err != nil {
		return
	}
	f := fsutil.CappedFile{Path: s.cfg.eventsPath(), Keep: eventsKeep,
		Max: capOf(s.reg.Settings.EventsMB, DefaultEventsMB)}
	_, _ = f.Write(append(line, '\n'))
	_ = f.Close()
}

// replayEvents calls send with every stored event after seq, oldest first,
// from the rotated files and the current one, until send says stop. gap
// is true when events after seq were already rotated away. The files are
// opened under the lock, so a rotation meanwhile changes nothing read.
func (s *Server) replayEvents(after int64, send func(Event) bool) (last int64, gap bool) {
	s.mu.Lock()
	upper := s.reg.Seq
	var files []*os.File
	for _, p := range fsutil.RotatedFiles(s.cfg.eventsPath(), eventsKeep) {
		if f, err := os.Open(p); err == nil {
			files = append(files, f)
		}
	}
	s.mu.Unlock()
	defer func() {
		for _, f := range files {
			_ = f.Close()
		}
	}()
	last, first := after, true
	for _, f := range files {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 16*mib)
		for sc.Scan() {
			var e Event
			if json.Unmarshal(sc.Bytes(), &e) != nil || e.Seq <= last || e.Seq > upper {
				continue
			}
			if first {
				gap, first = e.Seq > after+1 && after > 0, false
			}
			last = e.Seq
			if !send(e) {
				return last, gap
			}
		}
	}
	if first && after > 0 && after < s.currentSeq() {
		gap = true // nothing on disk after it, yet there were events
	}
	return last, gap
}

func (s *Server) currentSeq() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reg.Seq
}

// ---- pruning ----

// PrunePlan is what one pruning pass removes.
type PrunePlan struct {
	Cutoff   time.Time
	Sessions []*Session // removed, folder and all
	Tasks    []*Task    // archived, then dropped from the registry
	Orphans  []string   // session folders no session names
}

// planPrune decides what a pass removes; it changes nothing. agents tell
// which sessions are main sessions (by key file; "main" without one).
func planPrune(reg *registry, agents map[string]*agent.Def, stateDir string, days int, now time.Time, busy map[string]bool) PrunePlan {
	plan := PrunePlan{}
	if days <= 0 {
		return plan
	}
	plan.Cutoff = now.Add(-time.Duration(days) * 24 * time.Hour)

	isMain := func(sess *Session) bool {
		if d := agents[sess.Agent]; d != nil {
			return d.IsMain()
		}
		return sess.Agent == "main"
	}
	// The current main session: the live one, else the newest.
	var mainSess *Session
	for _, sess := range reg.Sessions {
		if !isMain(sess) {
			continue
		}
		if mainSess == nil || (sess.live() && !mainSess.live()) ||
			(sess.live() == mainSess.live() && sess.Created.After(mainSess.Created)) {
			mainSess = sess
		}
	}
	// The newest session of each channel still in use.
	active := map[string]bool{}
	for _, ch := range reg.Channels {
		if !ch.Archived {
			active[ch.ID] = true
		}
	}
	newestOf := map[string]*Session{}
	for _, sess := range reg.Sessions {
		if sess.Channel == "" || !active[sess.Channel] {
			continue
		}
		if o := newestOf[sess.Channel]; o == nil || !sess.Created.Before(o.Created) {
			newestOf[sess.Channel] = sess
		}
	}
	requested := map[string]bool{}
	for _, r := range reg.Requests {
		requested[r.Target] = true
	}
	for _, p := range reg.Plans {
		if id := p.heldSSH(); id != "" {
			requested[id] = true
		}
	}
	tasksOf := map[string][]*Task{}
	for _, t := range reg.Tasks {
		tasksOf[t.Session] = append(tasksOf[t.Session], t)
	}

	gone := map[string]bool{}
	for _, sess := range reg.Sessions {
		if !prunable(sess, plan.Cutoff, busy) || sess == mainSess || requested[sess.ID] ||
			(sess.Channel != "" && newestOf[sess.Channel] == sess) {
			continue
		}
		keep := false
		for _, t := range tasksOf[sess.ID] {
			if t.open() || requested[t.ID] {
				keep = true
				break
			}
		}
		if keep {
			continue
		}
		plan.Sessions = append(plan.Sessions, sess)
		gone[sess.ID] = true
	}

	known := map[string]bool{}
	for _, sess := range reg.Sessions {
		if !gone[sess.ID] {
			known[sess.ID] = true
		}
	}
	// Each active channel's newest finished task stays: its status line.
	newestTask := map[string]*Task{}
	for _, t := range reg.Tasks {
		if t.Channel == "" || !active[t.Channel] || t.open() {
			continue
		}
		if o := newestTask[t.Channel]; o == nil || taskEnd(t).After(taskEnd(o)) {
			newestTask[t.Channel] = t
		}
	}
	for _, t := range reg.Tasks {
		switch {
		case t.MainClaimed && !t.MainCompleted:
		case gone[t.Session]:
			plan.Tasks = append(plan.Tasks, t)
		case t.Session != "" && known[t.Session]:
		case t.open(), requested[t.ID], !taskEnd(t).Before(plan.Cutoff):
		case t.Channel != "" && newestTask[t.Channel] == t:
		default: // finished long ago, its session already gone
			plan.Tasks = append(plan.Tasks, t)
		}
	}

	entries, _ := os.ReadDir(filepath.Join(stateDir, "sessions"))
	for _, e := range entries {
		if !e.IsDir() || known[e.Name()] || gone[e.Name()] {
			continue
		}
		dir := filepath.Join(stateDir, "sessions", e.Name())
		if newestWrite(dir).Before(plan.Cutoff) {
			plan.Orphans = append(plan.Orphans, dir)
		}
	}
	return plan
}

// prunable: ended before cutoff, and nothing about it waits on anyone.
func prunable(sess *Session, cutoff time.Time, busy map[string]bool) bool {
	if sess.live() || sess.PendingStart || sess.Launching || sess.StopAsked != nil || sess.Prompt != "" || busy[sess.ID] {
		return false
	}
	return lastSessionActivity(sess).Before(cutoff)
}

// lastSessionActivity includes status changes and task activity. For a
// stopped session both timestamps record when it ended.
func lastSessionActivity(sess *Session) time.Time {
	if sess.Updated.After(sess.ActiveAt) {
		return sess.Updated
	}
	return sess.ActiveAt
}

func taskEnd(t *Task) time.Time {
	if t.Ended != nil {
		return *t.Ended
	}
	return t.Created
}

// newestWrite is the latest modification time of anything in dir.
func newestWrite(dir string) time.Time {
	var newest time.Time
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := d.Info(); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	return newest
}

// sessionDir is a session's own folder, or "" for an id that can't be one.
func sessionDir(stateDir, id string) string {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`) {
		return ""
	}
	return filepath.Join(stateDir, "sessions", id)
}

func (s *Server) archivePath() string { return filepath.Join(s.cfg.StateDir, "tasks-archive.jsonl") }

// maybePrune runs a pruning pass when the last was pruneEvery ago. Called
// from Tick, off the lock.
func (s *Server) maybePrune(now time.Time) {
	s.mu.Lock()
	if s.nextPrune.IsZero() {
		s.nextPrune = now.Add(pruneFirst)
	}
	due := !now.Before(s.nextPrune)
	if due {
		s.nextPrune = now.Add(pruneEvery)
	}
	s.mu.Unlock()
	if due {
		s.Prune(now)
	}
}

// PruneResult says what a pass removed.
type PruneResult struct {
	Sessions []string
	Tasks    int
	Orphans  int
	Freed    int64 // bytes of folders removed
}

// Prune removes what the retention policy says is done with: the
// registry first (tasks archived, then sessions and tasks dropped, saved),
// then, off the lock, the folders and dead terminals.
func (s *Server) Prune(now time.Time) (PruneResult, error) {
	var res PruneResult
	s.mu.Lock()
	days := orDefault(s.reg.Settings.RetentionDays, DefaultRetentionDays)
	plan := planPrune(s.reg, s.cfg.Agents, s.cfg.StateDir, days, now, s.titling)
	if len(plan.Sessions) == 0 && len(plan.Tasks) == 0 && len(plan.Orphans) == 0 {
		s.mu.Unlock()
		return res, nil
	}
	if len(plan.Tasks) > 0 {
		if err := s.archiveTasksLocked(plan.Tasks); err != nil {
			s.mu.Unlock()
			slog.Error("prune: archiving tasks failed; nothing removed", "err", err)
			return res, err
		}
	}
	dropSess := map[string]bool{}
	for _, sess := range plan.Sessions {
		dropSess[sess.ID] = true
		res.Sessions = append(res.Sessions, sess.ID)
		delete(s.journals, sess.ID)
		delete(s.folders, sess.ID)
		delete(s.lastScreen, sess.ID)
		delete(s.resizedAt, sess.ID)
		delete(s.reg.Watchdog, sess.ID)
	}
	dropTask := map[*Task]bool{}
	for _, t := range plan.Tasks {
		dropTask[t] = true
	}
	res.Tasks = len(plan.Tasks)
	keptS := s.reg.Sessions[:0:0]
	for _, sess := range s.reg.Sessions {
		if !dropSess[sess.ID] {
			keptS = append(keptS, sess)
		}
	}
	keptT := s.reg.Tasks[:0:0]
	for _, t := range s.reg.Tasks {
		if !dropTask[t] {
			keptT = append(keptT, t)
		}
	}
	s.reg.Sessions, s.reg.Tasks = keptS, keptT
	s.saveLocked()
	s.mu.Unlock()

	for _, sess := range plan.Sessions {
		if sess.Machine == "" && sess.Terminal != "" {
			// remain-on-exit keeps a dead pane (and its history) around.
			if exists, exited, _ := s.cfg.Host.Status(sess.Terminal); exists && exited {
				_ = s.cfg.Host.Kill(sess.Terminal)
			}
		}
		if dir := sessionDir(s.cfg.StateDir, sess.ID); dir != "" {
			res.Freed += dirSize(dir)
			if err := os.RemoveAll(dir); err != nil {
				slog.Warn("prune: removing a session folder", "dir", dir, "err", err)
			}
		}
	}
	for _, dir := range plan.Orphans {
		res.Freed += dirSize(dir)
		if err := os.RemoveAll(dir); err != nil {
			slog.Warn("prune: removing an orphan folder", "dir", dir, "err", err)
			continue
		}
		res.Orphans++
	}
	slog.Info(fmt.Sprintf("prune: removed %d sessions%s, archived %d tasks, %d orphan folders, freed %.1f MB",
		len(res.Sessions), listIDs(res.Sessions), res.Tasks, res.Orphans, float64(res.Freed)/mib))
	return res, nil
}

func listIDs(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	if len(ids) > 20 {
		return " (" + strings.Join(ids[:20], ", ") + fmt.Sprintf(", and %d more)", len(ids)-20)
	}
	return " (" + strings.Join(ids, ", ") + ")"
}

func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// ---- tasks-archive.jsonl ----

// archiveTasksLocked appends tasks to the archive, one JSON object a line,
// fsynced: they leave the registry only once this worked. s.mu held.
func (s *Server) archiveTasksLocked(tasks []*Task) error {
	f := fsutil.CappedFile{Path: s.archivePath(), Keep: archiveKeep,
		Max: capOf(s.reg.Settings.TasksArchiveMB, DefaultTasksArchiveMB)}
	defer f.Close()
	var buf []byte
	for _, t := range tasks {
		line, err := json.Marshal(t)
		if err != nil {
			return err
		}
		buf = append(buf, line...)
		buf = append(buf, '\n')
		if len(buf) >= mib {
			if _, err := f.Write(buf); err != nil {
				return err
			}
			buf = buf[:0]
		}
	}
	if len(buf) > 0 {
		if _, err := f.Write(buf); err != nil {
			return err
		}
	}
	return syncFile(s.archivePath())
}

func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// ArchiveQuery pages through archived tasks.
type ArchiveQuery struct {
	Session string    // one session's ("" any)
	Channel string    // one channel's, "all" any channel's ("" no filter)
	NoChan  bool      // only tasks with no channel (the main role)
	Before  time.Time // created before it (zero: no bound)
	Limit   int
}

// ArchivedTasks reads tasks-archive.jsonl (and its rotated file), newest
// first, at most q.Limit (default 50, at most 500).
func (s *Server) ArchivedTasks(q ArchiveQuery) ([]Task, error) {
	if q.Limit <= 0 {
		q.Limit = 50
	}
	q.Limit = min(q.Limit, 500)
	s.mu.Lock()
	var files []*os.File
	for _, p := range fsutil.RotatedFiles(s.archivePath(), archiveKeep) {
		if f, err := os.Open(p); err == nil {
			files = append(files, f)
		}
	}
	s.mu.Unlock()
	return readArchive(files, q)
}

func readArchive(files []*os.File, q ArchiveQuery) ([]Task, error) {
	out := []Task{}
	for _, f := range files {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 16*mib)
		for sc.Scan() {
			var t Task
			if json.Unmarshal(sc.Bytes(), &t) != nil {
				continue
			}
			switch {
			case q.Session != "" && t.Session != q.Session,
				q.Channel == "all" && t.Channel == "",
				q.Channel != "" && q.Channel != "all" && t.Channel != q.Channel,
				q.NoChan && t.Channel != "",
				!q.Before.IsZero() && !t.Created.Before(q.Before):
				continue
			}
			out = append(out, t)
		}
		err := sc.Err()
		_ = f.Close()
		if err != nil {
			return nil, err
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	if len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

// ---- the dry run ----

// PruneReport is what `switchboard prune --dry-run` prints.
type PruneReport struct {
	Days     int
	Cutoff   time.Time
	Sessions []PruneSession
	Tasks    int
	Orphans  []PruneFolder
	Freed    int64
	// Logs over their caps, rotated on their next write.
	OverCap []PruneFolder
}

// PruneSession is one session the pass would remove.
type PruneSession struct {
	ID, Agent, Name, Title, Status, Channel string
	Ended                                   time.Time
	Tasks                                   int
	Bytes                                   int64
}

// PruneFolder is a path and its size.
type PruneFolder struct {
	Path  string
	Bytes int64
}

// DryRunPrune reads a state folder, never writing to it, and says what
// the next pruning pass would remove. days < 0 uses the folder's setting.
func DryRunPrune(stateDir string, agents map[string]*agent.Def, days int, now time.Time) (PruneReport, error) {
	reg := &registry{}
	data, err := os.ReadFile(filepath.Join(stateDir, "registry.json"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return PruneReport{Days: days}, nil
		}
		return PruneReport{}, err
	}
	if err := json.Unmarshal(data, reg); err != nil {
		return PruneReport{}, fmt.Errorf("registry.json: %w", err)
	}
	st := reg.Settings
	st.fillRetention()
	if days < 0 {
		days = *st.RetentionDays
	}
	plan := planPrune(reg, agents, stateDir, days, now, nil)
	rep := PruneReport{Days: days, Cutoff: plan.Cutoff, Tasks: len(plan.Tasks)}
	count := map[string]int{}
	for _, t := range plan.Tasks {
		count[t.Session]++
	}
	for _, sess := range plan.Sessions {
		ps := PruneSession{ID: sess.ID, Agent: sess.Agent, Name: sess.Name, Title: sess.Title, Status: sess.Status,
			Channel: sess.Channel, Ended: lastSessionActivity(sess), Tasks: count[sess.ID]}
		if dir := sessionDir(stateDir, sess.ID); dir != "" {
			ps.Bytes = dirSize(dir)
		}
		rep.Freed += ps.Bytes
		rep.Sessions = append(rep.Sessions, ps)
	}
	for _, dir := range plan.Orphans {
		n := dirSize(dir)
		rep.Freed += n
		rep.Orphans = append(rep.Orphans, PruneFolder{Path: dir, Bytes: n})
	}
	termCap, evCap := capOf(st.TerminalLogMB, DefaultTerminalLogMB), capOf(st.EventsMB, DefaultEventsMB)
	if fi, err := os.Stat(filepath.Join(stateDir, "events.jsonl")); err == nil && fi.Size() > evCap {
		rep.OverCap = append(rep.OverCap, PruneFolder{Path: filepath.Join(stateDir, "events.jsonl"), Bytes: fi.Size()})
	}
	removed := map[string]bool{}
	for _, sess := range plan.Sessions {
		removed[sess.ID] = true
	}
	for _, sess := range reg.Sessions {
		if removed[sess.ID] || sess.Log == "" || !sess.live() {
			continue
		}
		if fi, err := os.Stat(sess.Log); err == nil && fi.Size() > termCap {
			rep.OverCap = append(rep.OverCap, PruneFolder{Path: sess.Log, Bytes: fi.Size()})
		}
	}
	return rep, nil
}
