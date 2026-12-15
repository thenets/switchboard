package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/native"
)

const (
	permissionReminderAfter = 2 * time.Minute
	terminalQuestionAfter   = 30 * time.Second
	repeatedFailureCount    = 3
)

const (
	watchPermission = "permission"
	watchTerminal   = "terminal_input"
	watchRepeat     = "repeated_failure"
	watchExit       = "unexpected_exit"
)

// WorkerIncident is the scoped summary returned to clients. Evidence hashes,
// timers and completion IDs stay in the registry.
type WorkerIncident struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Summary     string `json:"summary"`
	Session     string `json:"session"`
	Task        string `json:"task,omitempty"`
	Request     string `json:"request,omitempty"`
	ManualInput bool   `json:"manual_input,omitempty"`
	Recovery    string `json:"recovery,omitempty"`
	Replacement string `json:"replacement,omitempty"`
}

type watchdogWait struct {
	Task     string          `json:"task,omitempty"` // terminal question; permissions are scoped by Key
	Manual   bool            `json:"manual,omitempty"`
	Inactive bool            `json:"inactive,omitempty"`
	Key      string          `json:"key,omitempty"`
	Since    time.Time       `json:"since"`
	Incident *WorkerIncident `json:"incident,omitempty"`
}

type watchdogRuns struct {
	Task        string          `json:"task"`
	Seen        map[string]bool `json:"seen,omitempty"`
	Full        bool            `json:"full,omitempty"`
	Signature   string          `json:"signature,omitempty"`
	Count       int             `json:"count,omitempty"`
	Incident    *WorkerIncident `json:"incident,omitempty"`
	Terminal    []string        `json:"terminal,omitempty"`
	Sampled     bool            `json:"sampled,omitempty"`
	ScreenEpoch uint64          `json:"screen_epoch,omitempty"`
	Screen      string          `json:"screen,omitempty"`
}

type workerWatchdog struct {
	Permissions map[string]watchdogWait `json:"permissions,omitempty"`
	Terminal    *watchdogWait           `json:"terminal,omitempty"`
	Runs        *watchdogRuns           `json:"runs,omitempty"`
	Exit        *WorkerIncident         `json:"exit,omitempty"`
}

func watchdogKey(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		fmt.Fprintf(h, "%d:", len(part))
		h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Server) watchdogWorker(sess *Session) bool {
	def := s.cfg.Agents[sess.Agent]
	return sess.Mode != ModeProject && (def == nil || !def.IsMain())
}

func (s *Server) watchdogFor(sess *Session) *workerWatchdog {
	if s.reg.Watchdog == nil {
		s.reg.Watchdog = make(map[string]*workerWatchdog)
	}
	w := s.reg.Watchdog[sess.ID]
	if w == nil {
		w = &workerWatchdog{}
		s.reg.Watchdog[sess.ID] = w
	}
	return w
}

func incidentFor(sess *Session, task, kind, evidence, summary string) *WorkerIncident {
	return &WorkerIncident{ID: watchdogKey(sess.Channel, sess.ID, task, kind, evidence),
		Kind: kind, Summary: summary, Session: sess.ID, Task: task}
}

func (s *Server) watchdogChangedLocked() {
	s.dirty, s.watchdogDirty = true, true
}

func (s *Server) watchdogUpdate(sess *Session, incident *WorkerIncident, cleared bool) {
	if incident == nil {
		return
	}
	s.watchdogChangedLocked()
	if !cleared && (incident.Kind == watchRepeat || incident.Kind == watchExit) {
		task := s.taskLocked(incident.Task)
		if task == nil {
			task = &Task{Session: sess.ID, Channel: sess.Channel}
		}
		s.recordBugLocked("worker", "watchdog", task, "", s.now(), 0)
	}
	status, summary := incident.Kind, incident.Summary
	if cleared {
		status, summary = "cleared", ""
	}
	s.watchdogEvents = append(s.watchdogEvents, Event{Type: "session.watchdog", Session: sess.ID,
		Channel: sess.Channel, Task: incident.Task, Request: incident.Request, Status: status,
		Text: summary, Data: map[string]any{"incident": incident.ID}})
}

func (s *Server) watchdogPermissionsLocked(sess *Session) {
	if !s.watchdogWorker(sess) {
		return
	}
	t := s.runningTaskLocked(sess.ID)
	w := s.reg.Watchdog[sess.ID]
	if t == nil && w == nil {
		return
	}
	if t == nil {
		for _, wait := range w.Permissions {
			if !wait.Inactive {
				s.watchdogUpdate(sess, wait.Incident, true)
			}
		}
		if len(w.Permissions) > 0 {
			w.Permissions = nil
			s.watchdogChangedLocked()
		}
		return
	}
	if !s.machineOnline(sess.Machine) || s.credentialError(sess.Machine) != nil {
		return
	}
	if len(sess.Permissions) == 0 && (w == nil || len(w.Permissions) == 0) {
		return
	}
	if w == nil {
		w = s.watchdogFor(sess)
	}
	if w.Permissions == nil {
		w.Permissions = make(map[string]watchdogWait)
	}
	pending := make(map[string]bool, len(sess.Permissions))
	now := s.now()
	for _, p := range sess.Permissions {
		key := watchdogKey(t.ID, p.Session, p.Request)
		pending[key] = true
		wait, exists := w.Permissions[key]
		switch {
		case !exists:
			w.Permissions[key] = watchdogWait{Since: now}
			s.watchdogChangedLocked()
		case wait.Inactive:
			wait.Inactive = false
			w.Permissions[key] = wait
			s.watchdogChangedLocked()
		case wait.Incident == nil && now.Sub(wait.Since) >= permissionReminderAfter:
			wait.Incident = incidentFor(sess, t.ID, watchPermission, key, "A permission request is still waiting for your answer.")
			wait.Incident.Request = p.Request
			w.Permissions[key] = wait
			s.watchdogUpdate(sess, wait.Incident, false)
		}
	}
	for key, wait := range w.Permissions {
		if !pending[key] && !wait.Inactive {
			// A dispatched answer can fail and put the same request back
			// on the card. Keep its timer and identity until the task ends.
			wait.Inactive = true
			w.Permissions[key] = wait
			s.watchdogChangedLocked()
			s.watchdogUpdate(sess, wait.Incident, true)
		}
	}
}

var (
	terminalCredential = regexp.MustCompile(`(?i)^(?:\[sudo\]\s+)?(?:(?:enter |type )?(?:password|passphrase|api key|access token|verification code)(?: (?:for|to|of) [^\r\n]+)?|[^\s]+@[^\s]+'s password):\s*$`)
	terminalQuestion   = regexp.MustCompile(`(?i)^(?:(?:question|input required):\s*\S.*\?|(?:continue|proceed|retry|try again|confirm|abort|overwrite)(?: [^?]*)?\?\s*\[(?:y\s*/\s*n|yes\s*/\s*no)\])[ :]*$`)
	terminalChrome     = regexp.MustCompile(`(?i)^(?:[⠁-⣿✢✳✶✻✽])\s+.*(?:…|\.\.\.|\besc\b)|^[•·]\s+(?:working|thinking)\s+\(.*esc[^)]*\)$|^(?:esc\s+(?:to\s+)?interrupt|ctrl\+p commands|[❯›]|[─━═]+)$`)
	terminalExitCode   = regexp.MustCompile(`(?i)^exit code:\s*(-?\d+)$`)
)

func watchdogScreenLines(screen string) []string {
	var lines []string
	for line := range strings.Lines(screen) {
		line = strings.TrimSpace(line)
		if line != "" && !terminalChrome.MatchString(line) {
			lines = append(lines, line)
		}
	}
	return lines
}

func watchdogRedactTerminalPrompt(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if terminalCredential.MatchString(strings.TrimSpace(line)) {
			lines[i] = "[credential prompt]"
		}
	}
	return strings.Join(lines, "\n")
}

func watchdogTerminalPrompt(read agent.Reading, lines []string) (kind string, manual bool) {
	if len(lines) == 0 {
		return "", false
	}
	last := lines[len(lines)-1]
	// Never echo a credential prompt, even if a local key file classifies it
	// as a normal approval.
	if terminalCredential.MatchString(last) {
		return "credential", true
	}
	if read.Prompt != nil {
		return read.Prompt.Name, false
	}
	if terminalQuestion.MatchString(last) {
		return "question", true
	}
	return "", false
}

func (s *Server) watchdogTerminalLocked(sess *Session, screen string, read agent.Reading) {
	if !s.watchdogWorker(sess) {
		return
	}
	if screen == "" {
		s.watchdogScreenUnavailableLocked(sess)
		return
	}
	t := s.runningTaskLocked(sess.ID)
	w := s.reg.Watchdog[sess.ID]
	if t == nil && (w == nil || w.Terminal == nil) {
		return
	}
	lines := watchdogScreenLines(screen)
	kind, manual := watchdogTerminalPrompt(read, lines)
	if w == nil {
		w = s.watchdogFor(sess)
	}
	var task string
	if t != nil {
		task = t.ID
	} else {
		task = w.Terminal.Task
	}
	key := watchdogKey(task, kind, strings.Join(lines[max(0, len(lines)-24):], "\n"))
	if kind == "" || (t == nil && w.Terminal.Key != key) {
		if w.Terminal != nil {
			s.watchdogUpdate(sess, w.Terminal.Incident, true)
			w.Terminal = nil
			s.watchdogChangedLocked()
		}
	} else {
		now := s.now()
		if w.Terminal == nil || w.Terminal.Key != key {
			if w.Terminal != nil {
				s.watchdogUpdate(sess, w.Terminal.Incident, true)
			}
			w.Terminal = &watchdogWait{Key: key, Task: task, Manual: manual, Since: now}
			s.watchdogChangedLocked()
		} else if w.Terminal.Incident == nil && now.Sub(w.Terminal.Since) >= terminalQuestionAfter {
			summary := "The worker has a question in its terminal."
			if kind == "credential" {
				summary = "The worker needs manual input in its terminal."
			} else if !manual {
				summary = "A terminal prompt is still waiting for your answer."
			}
			w.Terminal.Incident = incidentFor(sess, task, watchTerminal, watchdogKey(key, w.Terminal.Since.Format(time.RFC3339Nano)), summary)
			w.Terminal.Incident.ManualInput = manual
			s.watchdogUpdate(sess, w.Terminal.Incident, false)
		}
	}
	if t != nil && (read.State == agent.Busy || read.State == agent.Waiting || t.sawBusy) {
		s.watchdogTerminalRunsLocked(sess, w, t, lines, !sess.watchdogScreen)
	}
	sess.watchdogScreen = true
}

// Baseline the first view of each task. Count only appended completions
// while earlier complete blocks remain visible and unchanged. A screen
// replacement or scroll can show old results, so it just sets a baseline.
func (s *Server) watchdogTerminalRunsLocked(sess *Session, w *workerWatchdog, t *Task, lines []string, revalidate bool) {
	var results []terminalCompletion
	var command string
	var output []string
	for _, line := range lines {
		if cmd, ok := strings.CutPrefix(line, "$ "); ok {
			command, output = cmd, nil

		} else if code := terminalExitCode.FindStringSubmatch(line); command != "" && code != nil {
			exit, err := strconv.Atoi(code[1])
			if err == nil {
				results = append(results, terminalCompletion{command, strings.Join(output, "\n"), strconv.Itoa(exit)})
			}
			command, output = "", nil
		} else if command != "" {
			output = append(output, line)
		}
	}
	runs := s.watchdogRuns(w, t)
	keys := make([]string, 0, len(results))
	for _, result := range results {
		keys = append(keys, watchdogKey(result.command, result.output, result.exit))
	}
	screen := watchdogKey(strings.Join(lines, "\n"))
	preserved := runs.Sampled && (!revalidate || runs.Screen == screen)
	sameResults := preserved && slices.Equal(keys, runs.Terminal)
	if runs.Screen != screen {
		runs.Screen = screen
		s.watchdogChangedLocked()
	}
	if sameResults {
		return
	}
	previous := len(runs.Terminal)
	appendOnly := preserved && previous <= len(keys) && slices.Equal(runs.Terminal, keys[:previous])
	runs.Terminal, runs.Sampled = keys, true
	s.watchdogChangedLocked()
	if !appendOnly {
		runs.ScreenEpoch++
		s.watchdogResetRuns(sess, runs)
		return
	}
	for i := previous; i < len(results); i++ {
		r := results[i]
		s.watchdogOutcome(sess, runs, fmt.Sprintf("terminal:%d:%d", runs.ScreenEpoch, i), r.command, r.output, r.exit, r.exit != "0")
	}
}

type terminalCompletion struct{ command, output, exit string }

func (s *Server) watchdogRuns(w *workerWatchdog, t *Task) *watchdogRuns {
	if w.Runs == nil || w.Runs.Task != t.ID {
		w.Runs = &watchdogRuns{Task: t.ID}
		s.watchdogChangedLocked()
	}
	return w.Runs
}

func (s *Server) watchdogResetRuns(sess *Session, runs *watchdogRuns) {
	if runs == nil || runs.Count == 0 {
		return
	}
	s.watchdogUpdate(sess, runs.Incident, true)
	runs.Signature, runs.Count, runs.Incident = "", 0, nil
	s.watchdogChangedLocked()
}

// Observe explicit native completions. Closing a turn can mark unfinished
// calls failed, but those ops carry no result and do not count as executions.
func (s *Server) watchdogNativeLocked(sess *Session, op native.Op, tr *native.Transcript, existed bool) {
	if !s.watchdogWorker(sess) {
		return
	}
	t := s.runningTaskLocked(sess.ID)
	if t == nil {
		return
	}
	item, fields := op.Item, op.Item
	if op.Op == "update" {
		item, fields = tr.Get(op.ID), op.Patch
	}
	switch item.Type() {
	case "user_message":
		if op.Op == "add" && !existed && item.Str("origin") == "terminal" {
			if w := s.reg.Watchdog[sess.ID]; w != nil {
				s.watchdogResetRuns(sess, w.Runs)
			}
		}
	case "tool_call":
		status := fields.Str("status")
		if (status != "done" && status != "failed") || fields.Str("ended") == "" {
			return
		}
		tool, _ := item["tool"].(map[string]any)
		kind, _ := tool["kind"].(string)
		out, _ := fields["output"].(map[string]any)
		if kind != "shell" {
			if status == "done" && (kind == "edit" || kind == "write") && (out != nil || fields["files"] != nil) {
				s.watchdogOutcome(sess, s.watchdogRuns(s.watchdogFor(sess), t), item.ID(), "", "", "", false)
			}
			return
		}
		if out == nil || fields["_process_completed"] != true || item["_permission_rejected"] == true {
			return
		}
		command := item.Str("command")
		output, _ := out["text"].(string)
		truncated, _ := out["truncated"].(bool)
		// A clipped command or result can't establish exact equality.
		if truncated || strings.HasSuffix(command, "…") || strings.HasSuffix(output, "…") {
			command = ""
		}
		exit := ""
		if item["exit"] != nil {
			exit = strconv.Itoa(item.Int("exit"))
		}
		s.watchdogOutcome(sess, s.watchdogRuns(s.watchdogFor(sess), t), item.ID(), command, output, exit, status == "failed")
	}
}

func (s *Server) watchdogOutcome(sess *Session, runs *watchdogRuns, id, command, output, exit string, failed bool) {
	if id == "" || runs.Full {
		return
	}
	key := watchdogKey(id)
	if runs.Seen[key] {
		return
	}
	if len(runs.Seen) >= 4096 {
		runs.Seen, runs.Full = nil, true
		s.watchdogResetRuns(sess, runs)
		s.watchdogChangedLocked()
		return
	}
	if runs.Seen == nil {
		runs.Seen = make(map[string]bool)
	}
	runs.Seen[key] = true
	s.watchdogChangedLocked()
	command = strings.TrimSpace(command)
	var lines []string
	for line := range strings.Lines(output) {
		lines = append(lines, strings.TrimSpace(line))
	}
	output = strings.TrimSpace(strings.Join(lines, "\n"))
	if !failed || command == "" || (output == "" && exit == "") {
		s.watchdogResetRuns(sess, runs)
		return
	}
	signature := watchdogKey(command, output, exit)
	if runs.Signature != signature {
		s.watchdogResetRuns(sess, runs)
		runs.Signature = signature
	}
	runs.Count++
	if runs.Count == repeatedFailureCount {
		reason := "the same command failed three times"
		if exit != "" && exit != "0" {
			reason += " with exit code " + exit
		} else {
			reason += " with the same error"
		}
		runs.Incident = incidentFor(sess, runs.Task, watchRepeat, key, "Repeated failure: "+reason+".")
		s.watchdogUpdate(sess, runs.Incident, false)
	}
}

func (s *Server) watchdogOwnerInputLocked(sess *Session) {
	if w := s.reg.Watchdog[sess.ID]; w != nil {
		s.watchdogResetRuns(sess, w.Runs)
		if w.Terminal != nil {
			s.watchdogUpdate(sess, w.Terminal.Incident, true)
			w.Terminal = nil
			s.watchdogChangedLocked()
		}
		if runs := w.Runs; runs != nil && runs.Sampled {
			runs.Sampled = false // the user's terminal input can redraw or scroll
			s.watchdogChangedLocked()
		}
	}
}

func (s *Server) watchdogTaskEndedLocked(t *Task) {
	if w := s.reg.Watchdog[t.Session]; w != nil {
		sess, err := s.findLocked(t.Session)
		if err != nil {
			return
		}
		if w.Runs != nil && w.Runs.Task == t.ID {
			s.watchdogResetRuns(sess, w.Runs)
			w.Runs = nil
			s.watchdogChangedLocked()
		}
		// An explicit question can be on the TUI input box even when the
		// terminal heuristic reports that the turn has ended. Keep that
		// specific question until the visible prompt changes.
		if w.Terminal != nil && w.Terminal.Task == t.ID &&
			(!w.Terminal.Manual || t.Status != TaskDone || t.Note != "finished without a spoken reply; see the screen") {
			s.watchdogUpdate(sess, w.Terminal.Incident, true)
			w.Terminal = nil
			s.watchdogChangedLocked()
		}
		s.watchdogPermissionsLocked(sess)
		if len(w.Permissions) == 0 && w.Terminal == nil && w.Runs == nil && w.Exit == nil {
			delete(s.reg.Watchdog, t.Session)
			s.watchdogChangedLocked()
		}
	}
}

// This is called only for an observed loss or actual process exit,
// independently of the existing end and recovery handlers.
func (s *Server) endObservedSession(sess *Session, status, code, taskStatus, why string) {
	t := s.runningTaskLocked(sess.ID)
	recovering := sess.Recovering
	s.endSession(sess, status, code, taskStatus, why)
	if !s.watchdogWorker(sess) || recovering {
		return
	}
	exit, err := strconv.Atoi(code)
	signal := 0
	if value, signaled := strings.CutPrefix(code, "signal "); signaled {
		signal, _ = strconv.Atoi(value)
	}
	if status != SessLost && signal <= 0 && (err != nil || exit == 0) {
		return
	}
	w := s.watchdogFor(sess)
	if w.Exit != nil {
		return
	}
	task := ""
	if t != nil {
		task = t.ID
	}
	summary := "Worker session was unexpectedly lost."
	if status != SessLost {
		if signal > 0 {
			summary = fmt.Sprintf("Worker was unexpectedly terminated by signal %d.", signal)
		} else {
			summary = fmt.Sprintf("Worker exited unexpectedly with code %d.", exit)
		}
	}
	w.Exit = incidentFor(sess, task, watchExit, code, summary)
	s.watchdogUpdate(sess, w.Exit, false)
}

func (s *Server) watchdogIncidentsLocked(sess *Session) []WorkerIncident {
	w := s.reg.Watchdog[sess.ID]
	if w == nil {
		return nil
	}
	if w.Exit != nil {
		crash := *w.Exit
		switch {
		case sess.ReplacedBy != "":
			s.watchdogRecoveryLocked(sess, &crash)
		case strings.HasPrefix(sess.ModeNote, "recovery failed"):
			crash.Summary, crash.Recovery = "Worker recovery failed. Open the session for details.", "failed"
		case sess.RecoveryAttempted && sess.Status == SessLost && s.recovering:
			crash.Summary, crash.Recovery = "Worker recovery is in progress.", "recovering"
		case sess.RecoveryAttempted && strings.HasPrefix(sess.ModeNote, "recovery interrupted"):
			crash.Summary, crash.Recovery = "Worker recovery was interrupted. Open the session for details.", "interrupted"
		case s.recoverableLocked(sess) && !s.machineOnline(sess.Machine):
			crash.Summary, crash.Recovery = "Worker recovery is waiting for its machine to reconnect.", "offline"
		case s.recoverableLocked(sess):
			crash.Summary, crash.Recovery = "Worker session was lost. Recovery is pending.", "pending"
		}
		return []WorkerIncident{crash}
	}
	if !sess.live() || !s.machineOnline(sess.Machine) || s.credentialError(sess.Machine) != nil {
		return nil
	}
	var out []WorkerIncident
	if w.Terminal != nil && w.Terminal.Incident != nil && sess.watchdogScreen {
		out = append(out, *w.Terminal.Incident)
	}
	if t := s.runningTaskLocked(sess.ID); t != nil {
		for _, p := range sess.Permissions {
			if wait := w.Permissions[watchdogKey(t.ID, p.Session, p.Request)]; wait.Incident != nil {
				out = append(out, *wait.Incident)
			}
		}
		if w.Runs != nil && w.Runs.Task == t.ID && w.Runs.Incident != nil {
			out = append(out, *w.Runs.Incident)
		}
	}
	return out
}

func (s *Server) watchdogRecoveryLocked(sess *Session, crash *WorkerIncident) {
	next, err := s.findLocked(sess.ReplacedBy)
	visited := map[string]bool{sess.ID: true}
	for err == nil && next.Channel == sess.Channel && next.ReplacedBy != "" && !visited[next.ID] {
		visited[next.ID] = true
		next, err = s.findLocked(next.ReplacedBy)
	}
	if err != nil || next.Channel != sess.Channel || visited[next.ID] {
		return
	}
	crash.Replacement = next.ID
	switch {
	case next.Launching || next.Recovering:
		crash.Summary, crash.Recovery = "Worker recovery is in progress.", "recovering"
	case !next.live() || strings.HasPrefix(next.ModeNote, "recovery failed"):
		crash.Summary, crash.Recovery = "Worker recovery ended. Open the replacement session for details.", "ended"
	case !s.machineOnline(next.Machine):
		crash.Summary, crash.Recovery = "The replacement worker's machine is offline.", "offline"
	default:
		crash.Summary, crash.Recovery = "Worker recovered in a replacement session.", "recovered"
	}
}

func (s *Server) watchdogTaskLocked(t *Task) Task {
	copy := *t
	if t.ProjectJob != nil {
		copy = snapshotProjectTask(t)
	}
	w := s.reg.Watchdog[t.Session]
	if w == nil {
		return copy
	}
	crashed := w.Exit != nil && w.Exit.Task == t.ID
	waiting := w.Terminal != nil && w.Terminal.Task == t.ID && w.Terminal.Incident != nil
	looping := w.Runs != nil && w.Runs.Task == t.ID && w.Runs.Incident != nil
	if !crashed && !waiting && !looping && (!t.open() || len(w.Permissions) == 0) {
		return copy
	}
	if sess, err := s.findLocked(t.Session); err == nil && sess.Channel == t.Channel {
		for _, incident := range s.watchdogIncidentsLocked(sess) {
			if incident.Task == t.ID {
				copy.Incidents = append(copy.Incidents, incident)
			}
		}
	}
	return copy
}

func (s *Server) watchdogCancelRecoveryLocked(sess *Session) {
	if w := s.reg.Watchdog[sess.ID]; w != nil {
		s.watchdogUpdate(sess, w.Exit, true)
		w.Exit = nil
	}
}

func (s *Server) watchdogScreenUnavailableLocked(sess *Session) {
	sess.watchdogScreen = false
	if w := s.reg.Watchdog[sess.ID]; w != nil {
		if w.Terminal != nil && w.Terminal.Incident == nil {
			w.Terminal = nil
			s.watchdogChangedLocked()
		}
	}
}

// Only answer with incidents from this channel or, for a task call, the
// exact plan. Stop at the latest delivery to avoid reporting an older
// incident while a replacement is already doing newer work.
func (s *Server) watchdogChannelStatusLocked(channel, plan string) string {
	for i := len(s.reg.Tasks) - 1; i >= 0; i-- {
		t := s.reg.Tasks[i]
		if t.Channel != channel || (plan != "" && t.Plan != plan) || t.Session == "" || t.Started == nil {
			continue
		}
		if incidents := s.watchdogTaskLocked(t).Incidents; len(incidents) != 0 {
			return incidents[0].Summary
		}
		return ""
	}
	if plan == "" {
		for i := len(s.reg.Sessions) - 1; i >= 0; i-- {
			if sess := s.reg.Sessions[i]; sess.Channel == channel {
				if incidents := s.watchdogIncidentsLocked(sess); len(incidents) != 0 {
					return incidents[0].Summary
				}
				break
			}
		}
	}
	return ""
}

func (s *Server) watchdogMainStatusLocked(job *voiceJob) string {
	if job == nil {
		return ""
	}
	for i := len(s.reg.Sessions) - 1; i >= 0; i-- {
		sess := s.reg.Sessions[i]
		// Main's conversation is readable by the Main device. Private
		// channel incidents can be requested in that channel's call.
		if _, ok := job.Targets[sess.ID]; sess.Channel == "" && ok {
			if incidents := s.watchdogIncidentsLocked(sess); len(incidents) != 0 {
				return incidents[0].Summary
			}
		}
	}
	return ""
}
