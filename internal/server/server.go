// Package server runs agent sessions, sends them work and collects answers.
//
// The flow for one message (see docs/contract.md):
//
//  1. Send queues a task for a session.
//  2. When the session's screen reads idle, the watcher pastes the text into
//     its terminal, marked [voice] (the first one carries the standing
//     instruction), and presses submit.
//  3. The agent answers by running `switchboard speak "<short line>"`, which
//     calls the server and finishes the task with that reply.
//  4. Every change is an Event: kept in events.jsonl and pushed to
//     subscribers (the CLI today, the main session later).
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"switchboard/internal/agent"
)

// StandingInstruction goes in front of the first message a session gets.
// exe is the switchboard binary's absolute path: agents' shells often reset
// PATH from the user's profile, so a bare `switchboard` may not resolve.
func StandingInstruction(exe string) string {
	return `[voice] You are being driven by voice through Switchboard. Messages marked [voice] come from Luiz, who is listening, not reading.
When you finish handling each [voice] message, reply by running this shell command once, as your last step:
  ` + exe + ` speak "<one or two short spoken sentences>"
Say only what a listener needs: the outcome, or the one question you need answered. Keep code, tables, paths and long output on screen, never in the spoken line.`
}

// ExePlaceholder in a key file's command is replaced by the binary's path.
const ExePlaceholder = "{switchboard}"

// Host owns the terminals sessions run in (internal/host.Tmux).
type Host interface {
	Start(name, dir string, env map[string]string, argv []string, logPath string) error
	Status(name string) (exists, exited bool, exitCode string)
	Capture(name string) (string, error)
	Paste(name, text string) error
	Keys(name string, keys ...string) error
	Kill(name string) error
	AttachCommand(name string) []string
}

// Config sets up a Server.
type Config struct {
	StateDir string                // registry.json, events.jsonl, sessions/<id>/terminal.log
	URL      string                // how sessions reach this server (SWITCHBOARD_URL)
	Exe      string                // absolute path of the switchboard binary, for `speak`
	Agents   map[string]*agent.Def // key files
	Host     Host
	Poll     time.Duration // screen check interval
	// IdleGrace is how long a session must sit idle, after working on a task,
	// before the task counts as finished without a spoken reply.
	IdleGrace time.Duration
	// PasteDelay is the pause between pasting text and pressing submit.
	PasteDelay time.Duration
}

// Server holds the registry and drives sessions.
type Server struct {
	cfg  Config
	mu   sync.Mutex
	reg  *registry
	subs map[chan Event]struct{}
}

// New loads the registry and reconciles it with the terminals that are
// really alive: sessions whose terminal is gone are marked lost, never guessed.
func New(cfg Config) (*Server, error) {
	if cfg.Poll == 0 {
		cfg.Poll = time.Second
	}
	if cfg.IdleGrace == 0 {
		cfg.IdleGrace = 4 * time.Second
	}
	if cfg.PasteDelay == 0 {
		cfg.PasteDelay = 400 * time.Millisecond
	}
	if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
		return nil, err
	}
	reg, err := loadRegistry(cfg.registryPath())
	if err != nil {
		return nil, fmt.Errorf("registry: %w", err)
	}
	s := &Server{cfg: cfg, reg: reg, subs: map[chan Event]struct{}{}}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sess := range reg.Sessions {
		if !sess.live() {
			continue
		}
		exists, exited, code := cfg.Host.Status(sess.Terminal)
		switch {
		case !exists:
			s.endSession(sess, SessLost, "", TaskLost, "terminal gone while the server was away")
		case exited:
			s.endSession(sess, SessExited, code, TaskFailed, "agent exited while the server was away")
		default:
			// Re-read everything from the screen; a pending prompt is asked again.
			sess.Status, sess.Prompt, sess.PromptTxt = SessStarting, "", ""
			s.emit(Event{Type: "session.reattached", Session: sess.ID})
		}
	}
	s.saveLocked()
	return s, nil
}

func (c Config) registryPath() string { return filepath.Join(c.StateDir, "registry.json") }
func (c Config) eventsPath() string   { return filepath.Join(c.StateDir, "events.jsonl") }

// ---- public operations (called by the API) ----

// StartSession launches an agent in a new terminal.
func (s *Server) StartSession(agentName, dir, name string) (Session, error) {
	def, ok := s.cfg.Agents[agentName]
	if !ok {
		return Session{}, fmt.Errorf("unknown agent %q (have: %s)", agentName, strings.Join(agent.Names(s.cfg.Agents), ", "))
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() || !filepath.IsAbs(dir) {
		return Session{}, fmt.Errorf("dir must be an existing absolute directory: %q", dir)
	}
	s.mu.Lock()
	if name != "" {
		for _, o := range s.reg.Sessions {
			if o.Name == name && o.live() {
				s.mu.Unlock()
				return Session{}, fmt.Errorf("a live session is already named %q (%s)", name, o.ID)
			}
		}
	}
	id := newID("s")
	sess := &Session{
		ID: id, Name: name, Agent: agentName, Dir: dir,
		Terminal: "sb-" + id,
		Log:      filepath.Join(s.cfg.StateDir, "sessions", id, "terminal.log"),
		Status:   SessStarting, Created: time.Now(), Updated: time.Now(),
	}
	s.mu.Unlock()

	if err := ensureDir(sess.Log); err != nil {
		return Session{}, err
	}
	env := map[string]string{
		"SWITCHBOARD_SESSION": id,
		"SWITCHBOARD_URL":     s.cfg.URL,
	}
	argv := make([]string, len(def.Command))
	for i, a := range def.Command {
		argv[i] = strings.ReplaceAll(a, ExePlaceholder, s.cfg.Exe)
	}
	if err := s.cfg.Host.Start(sess.Terminal, dir, env, argv, sess.Log); err != nil {
		return Session{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.reg.Sessions = append(s.reg.Sessions, sess)
	s.emit(Event{Type: "session.started", Session: id, Text: agentName + " in " + dir})
	s.saveLocked()
	return *sess, nil
}

// Send queues a message for a session. The watcher delivers it when the
// session is idle.
func (s *Server) Send(ref, text string) (Task, error) {
	if strings.TrimSpace(text) == "" {
		return Task{}, errors.New("empty message")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil {
		return Task{}, err
	}
	if !sess.live() {
		return Task{}, fmt.Errorf("session %s is %s", sess.ID, sess.Status)
	}
	t := &Task{ID: newID("t"), Session: sess.ID, Text: text, Status: TaskQueued, Created: time.Now()}
	s.reg.Tasks = append(s.reg.Tasks, t)
	s.emit(Event{Type: "task.queued", Session: sess.ID, Task: t.ID, Status: t.Status, Text: text})
	s.saveLocked()
	return *t, nil
}

// Speak is the agent's reply: it finishes the session's running task.
func (s *Server) Speak(sessionID, text string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(sessionID)
	if err != nil {
		return "", err
	}
	t := s.runningTaskLocked(sess.ID)
	taskID := ""
	if t != nil {
		taskID = t.ID
	}
	s.emit(Event{Type: "speak", Session: sess.ID, Task: taskID, Text: text})
	if t != nil {
		s.finishLocked(t, TaskDone, text, "")
	}
	s.saveLocked()
	return taskID, nil
}

// Answer sends the Allow or Deny keys for the prompt the session waits on.
// It is only ever called on a human's request; nothing answers on its own.
func (s *Server) Answer(ref string, allow bool) (string, error) {
	s.mu.Lock()
	sess, err := s.findLocked(ref)
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	if sess.Status != SessWaiting {
		s.mu.Unlock()
		return "", fmt.Errorf("session %s is %s, nothing is waiting for an answer", sess.ID, sess.Status)
	}
	p := s.cfg.Agents[sess.Agent].PromptByName(sess.Prompt)
	if p == nil {
		s.mu.Unlock()
		return "", fmt.Errorf("agent %s has no prompt %q", sess.Agent, sess.Prompt)
	}
	keys, verb := p.Deny, "deny"
	if allow {
		keys, verb = p.Allow, "allow"
	}
	terminal, promptName := sess.Terminal, sess.Prompt
	// Re-read the screen before anything else is answered.
	sess.Status, sess.Prompt, sess.PromptTxt = SessStarting, "", ""
	s.emit(Event{Type: "session.answered", Session: sess.ID, Status: verb, Text: promptName})
	s.saveLocked()
	s.mu.Unlock()
	return promptName, s.cfg.Host.Keys(terminal, keys...)
}

// Interrupt sends the agent's interrupt keys.
func (s *Server) Interrupt(ref string) error {
	s.mu.Lock()
	sess, err := s.findLocked(ref)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	terminal, keys := sess.Terminal, s.cfg.Agents[sess.Agent].Keys.Interrupt
	s.emit(Event{Type: "session.interrupted", Session: sess.ID})
	s.mu.Unlock()
	return s.cfg.Host.Keys(terminal, keys...)
}

// Stop kills a session's terminal.
func (s *Server) Stop(ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil {
		return err
	}
	if sess.live() {
		_ = s.cfg.Host.Kill(sess.Terminal)
		s.endSession(sess, SessExited, "", TaskFailed, "session stopped")
	}
	s.saveLocked()
	return nil
}

// Screen returns what the session's terminal shows now.
func (s *Server) Screen(ref string) (string, error) {
	s.mu.Lock()
	sess, err := s.findLocked(ref)
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	return s.cfg.Host.Capture(sess.Terminal)
}

// Attach returns the command a human runs to take over the terminal.
func (s *Server) Attach(ref string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil {
		return nil, err
	}
	return s.cfg.Host.AttachCommand(sess.Terminal), nil
}

// Sessions lists sessions, newest first.
func (s *Server) Sessions() []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Session, 0, len(s.reg.Sessions))
	for i := len(s.reg.Sessions) - 1; i >= 0; i-- {
		out = append(out, *s.reg.Sessions[i])
	}
	return out
}

// Session returns one session by id or name.
func (s *Server) Session(ref string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil {
		return Session{}, err
	}
	return *sess, nil
}

// Tasks lists tasks, newest first, optionally for one session.
func (s *Server) Tasks(sessionRef string) ([]Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := ""
	if sessionRef != "" {
		sess, err := s.findLocked(sessionRef)
		if err != nil {
			return nil, err
		}
		id = sess.ID
	}
	var out []Task
	for i := len(s.reg.Tasks) - 1; i >= 0; i-- {
		if t := s.reg.Tasks[i]; id == "" || t.Session == id {
			out = append(out, *t)
		}
	}
	return out, nil
}

// Task returns one task.
func (s *Server) Task(id string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.reg.Tasks {
		if t.ID == id {
			return *t, nil
		}
	}
	return Task{}, fmt.Errorf("no task %q", id)
}

// Subscribe returns a channel of new events. Call cancel when done.
func (s *Server) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 64)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
}

// ---- watcher ----

// Run watches every live session until ctx ends.
func (s *Server) Run(ctx context.Context) {
	tick := time.NewTicker(s.cfg.Poll)
	defer tick.Stop()
	for {
		s.Tick()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

type dispatch struct {
	task, terminal, text string
	submit               []string
}

// Tick checks every live session once: reads its screen, updates statuses,
// finishes or delivers tasks.
func (s *Server) Tick() {
	s.mu.Lock()
	var live []*Session
	for _, sess := range s.reg.Sessions {
		if sess.live() {
			live = append(live, sess)
		}
	}
	s.mu.Unlock()

	var sends []dispatch
	for _, sess := range live {
		exists, exited, code := s.cfg.Host.Status(sess.Terminal)
		screen := ""
		if exists && !exited {
			screen, _ = s.cfg.Host.Capture(sess.Terminal)
		}
		s.mu.Lock()
		before := s.reg.Seq
		switch {
		case !sess.live(): // stopped meanwhile
		case !exists:
			s.endSession(sess, SessLost, "", TaskLost, "terminal disappeared")
		case exited:
			s.endSession(sess, SessExited, code, TaskFailed, "agent exited")
		default:
			if d := s.observeLocked(sess, screen); d != nil {
				sends = append(sends, *d)
			}
		}
		if s.reg.Seq != before { // something changed
			s.saveLocked()
		}
		s.mu.Unlock()
	}

	for _, d := range sends {
		err := s.cfg.Host.Paste(d.terminal, d.text)
		if err == nil {
			time.Sleep(s.cfg.PasteDelay)
			err = s.cfg.Host.Keys(d.terminal, d.submit...)
		}
		if err != nil {
			s.mu.Lock()
			for _, t := range s.reg.Tasks {
				if t.ID == d.task && t.open() {
					s.finishLocked(t, TaskFailed, "", "could not type into the terminal: "+err.Error())
				}
			}
			s.saveLocked()
			s.mu.Unlock()
		}
	}
}

// observeLocked applies one screen reading to a session and its task, and
// returns a message to deliver if the session is ready for one.
func (s *Server) observeLocked(sess *Session, screen string) *dispatch {
	def := s.cfg.Agents[sess.Agent]
	r := def.Classify(screen)

	status := sess.Status
	switch r.State {
	case agent.Waiting:
		status = SessWaiting
	case agent.Busy:
		status = SessBusy
	case agent.Idle:
		status = SessIdle
	case agent.Starting:
		// Unrecognised screen: keep what we knew, unless we knew nothing.
	}
	if status != sess.Status || (r.Prompt != nil && r.Prompt.Name != sess.Prompt) {
		sess.Status, sess.Updated = status, time.Now()
		sess.Prompt, sess.PromptTxt = "", ""
		if r.Prompt != nil {
			sess.Prompt, sess.PromptTxt = r.Prompt.Name, agent.Tail(screen, 15)
			s.emit(Event{Type: "session.prompt", Session: sess.ID, Status: r.Prompt.Name, Text: sess.PromptTxt})
		}
		s.emit(Event{Type: "session.status", Session: sess.ID, Status: status})
	}

	if t := s.runningTaskLocked(sess.ID); t != nil {
		want := TaskRunning
		if status == SessWaiting {
			want = TaskWaiting
		}
		if t.Status != want {
			t.Status = want
			s.emit(Event{Type: "task.status", Session: sess.ID, Task: t.ID, Status: want})
		}
		switch status {
		case SessBusy, SessWaiting:
			t.sawBusy, t.idleSince = true, time.Time{}
		case SessIdle:
			// Agent finished its turn without calling speak.
			if t.idleSince.IsZero() {
				t.idleSince = time.Now()
			}
			startedLongAgo := t.Started != nil && time.Since(*t.Started) > 20*time.Second
			if (t.sawBusy || startedLongAgo) && time.Since(t.idleSince) >= s.cfg.IdleGrace {
				s.finishLocked(t, TaskDone, "", "finished without a spoken reply; see the screen")
			}
		}
		return nil
	}

	if status != SessIdle {
		return nil
	}
	for _, t := range s.reg.Tasks {
		if t.Session == sess.ID && t.Status == TaskQueued {
			now := time.Now()
			t.Status, t.Started = TaskRunning, &now
			text := "[voice] " + t.Text
			if !sess.Primed {
				text = StandingInstruction(s.cfg.Exe) + "\n\n" + text
				sess.Primed = true
			}
			// Assume busy until the screen says otherwise, so the next queued
			// task is not delivered on top of this one.
			sess.Status = SessBusy
			s.emit(Event{Type: "task.status", Session: sess.ID, Task: t.ID, Status: TaskRunning})
			return &dispatch{task: t.ID, terminal: sess.Terminal, text: text, submit: def.Keys.Submit}
		}
	}
	return nil
}

// ---- helpers (call with s.mu held) ----

func (s *Server) findLocked(ref string) (*Session, error) {
	for _, sess := range s.reg.Sessions {
		if sess.ID == ref {
			return sess, nil
		}
	}
	// By name: prefer the newest live one.
	for i := len(s.reg.Sessions) - 1; i >= 0; i-- {
		if sess := s.reg.Sessions[i]; ref != "" && sess.Name == ref {
			return sess, nil
		}
	}
	return nil, fmt.Errorf("no session %q", ref)
}

func (s *Server) runningTaskLocked(sessionID string) *Task {
	for _, t := range s.reg.Tasks {
		if t.Session == sessionID && (t.Status == TaskRunning || t.Status == TaskWaiting) {
			return t
		}
	}
	return nil
}

func (s *Server) finishLocked(t *Task, status, reply, note string) {
	now := time.Now()
	t.Status, t.Reply, t.Note, t.Ended = status, reply, note, &now
	text := reply
	if text == "" {
		text = note
	}
	s.emit(Event{Type: "task." + status, Session: t.Session, Task: t.ID, Status: status, Text: text})
}

func (s *Server) endSession(sess *Session, status, code, taskStatus, why string) {
	sess.Status, sess.ExitCode, sess.Updated = status, code, time.Now()
	sess.Prompt, sess.PromptTxt = "", ""
	s.emit(Event{Type: "session.status", Session: sess.ID, Status: status, Text: why})
	for _, t := range s.reg.Tasks {
		if t.Session == sess.ID && t.open() {
			s.finishLocked(t, taskStatus, "", why)
		}
	}
}

func (s *Server) emit(e Event) {
	s.reg.Seq++
	e.Seq, e.Time = s.reg.Seq, time.Now()
	if f, err := os.OpenFile(s.cfg.eventsPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		_ = json.NewEncoder(f).Encode(e)
		_ = f.Close()
	}
	for ch := range s.subs {
		select {
		case ch <- e:
		default: // slow subscriber: drop rather than block the server
		}
	}
}

func (s *Server) saveLocked() {
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		fmt.Fprintln(os.Stderr, "switchboard: saving registry:", err)
	}
}

// agentList is used by the API.
func (s *Server) agentList() []map[string]any {
	var out []map[string]any
	for _, n := range agent.Names(s.cfg.Agents) {
		d := s.cfg.Agents[n]
		out = append(out, map[string]any{"name": n, "command": d.Command})
	}
	return out
}
