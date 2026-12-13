package server

// Structured sessions (docs/native-sessions.md): the worker runs its
// harness's structured mode through sb-relay inside its container, and the
// server reads the harness's events from the relay's raw.jsonl instead of
// scraping a screen.
//
//   - Status (busy, idle, waiting on Luiz) comes from the stream.
//   - A task goes in as a prompt command (in.jsonl), not as keystrokes, and
//     ends exactly when the harness's turn ends.
//   - A permission the harness asks is the session's prompt; approve/deny
//     answer it through the relay.
//   - Interrupt is the harness's abort.
//   - Every event is folded into items (internal/native) kept in the
//     session's items.jsonl, served at /sessions/{id}/items and streamed at
//     /sessions/{id}/stream.
//
// The terminal keeps running: it shows the harness's own TUI attached to
// the same session (opencode --server), and stays the fallback for
// harnesses without a structured stream.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/native"
	"switchboard/internal/version"
)

// Session modes.
const (
	ModeTerminal   = "terminal"
	ModeStructured = "structured"
)

// relayLabel marks an image that carries sb-relay (containers/opencode);
// its value is the relay protocol, version.RelayProto.
const relayLabel = "org.thenets.switchboard.relay"

// errNotStructured: the session runs in its terminal (no items).
var errNotStructured = errors.New("this session runs in its terminal: it has no structured transcript")

// structuredOnLocked says whether the server lets sessions run structured
// (the structured_sessions setting, on by default).
func (s *Server) structuredOnLocked() bool {
	st := s.reg.Settings.StructuredSessions
	return st == nil || *st
}

// chooseMode decides a new session's mode (docs/native-sessions.md §4.1):
// structured only for a key file with a known adapter, a local container,
// the setting on, and an image that carries the relay. Anything else runs
// in the terminal as before, with the reason in ModeNote.
func (s *Server) chooseMode(sess *Session, def *agent.Def) {
	sess.Mode = ModeTerminal
	if def.Structured == nil || def.IsMain() || sess.Machine != "" {
		return
	}
	s.mu.Lock()
	on := s.structuredOnLocked()
	s.mu.Unlock()
	switch {
	case !def.StructuredOn():
		sess.ModeNote = "structured mode is off for " + def.Name
	case !on:
		sess.ModeNote = "structured sessions are turned off in the settings"
	case s.cfg.Sandbox == nil:
		sess.ModeNote = "no container sandbox"
	case !s.imageHasRelay(def.Container.Image):
		sess.ModeNote = "image " + def.Container.Image + " has no sb-relay: run `make agent-images`"
	default:
		sess.Mode, sess.Harness = ModeStructured, def.Structured.Adapter
	}
}

// imageHasRelay reads the image's relay label. A sandbox of the tests says
// so itself.
func (s *Server) imageHasRelay(image string) bool {
	if r, ok := s.cfg.Sandbox.(interface{ HasRelay(image string) bool }); ok {
		return r.HasRelay(image)
	}
	out, err := exec.Command("docker", "image", "inspect", "-f", `{{index .Config.Labels "`+relayLabel+`"}}`, image).Output()
	return err == nil && strings.TrimSpace(string(out)) == strconv.Itoa(version.RelayProto)
}

// relayCommand is what the container runs for a structured session.
func relayCommand(def *agent.Def) []string {
	argv := append([]string{}, def.Structured.Command...)
	if len(def.Structured.Ask) > 0 {
		argv = append(argv, "--ask", strings.Join(def.Structured.Ask, ","))
	}
	return argv
}

func (sess *Session) structured() bool { return sess.Mode == ModeStructured }

// ---- the journal of each session ----

func (s *Server) itemsPath(sess *Session) string {
	return filepath.Join(filepath.Dir(sess.Log), "items.jsonl")
}

// journalLocked opens (once) a structured session's journal.
func (s *Server) journalLocked(sess *Session) (*native.Journal, error) {
	if j := s.journals[sess.ID]; j != nil {
		return j, nil
	}
	j, err := native.OpenJournal(s.itemsPath(sess))
	if err != nil {
		return nil, err
	}
	s.journals[sess.ID] = j
	if s.folders[sess.ID] == nil {
		s.folders[sess.ID] = native.NewAdapter(sess.Harness)
	}
	return j, nil
}

// Journal returns a structured session's journal, for /items and /stream.
func (s *Server) Journal(ref string) (*native.Journal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil {
		return nil, err
	}
	if !sess.structured() {
		return nil, errNotStructured
	}
	return s.journalLocked(sess)
}

// restoreStructuredLocked, after a restart, takes a live structured
// session's status from its journal (not from a screen), with the
// permission it still waits on, if any.
func (s *Server) restoreStructuredLocked(sess *Session) {
	j, err := s.journalLocked(sess)
	if err != nil {
		return
	}
	snap := j.Snapshot(0)
	switch snap.State.Status {
	case "busy", "idle":
		sess.Status = snap.State.Status
	case "waiting":
		sess.Status = SessBusy
		for _, it := range snap.Items {
			if it.Type() == "permission" && it.Str("status") == "waiting" {
				sess.Status, sess.Prompt, sess.PromptTxt = SessWaiting, it.Str("action"), it.Str("title")
				sess.PromptReq = it.Str("request")
			}
		}
		tr := j.Lock()
		for _, id := range tr.Order {
			if it := tr.Items[id]; it.Str("request") == sess.PromptReq {
				sess.PromptSess = it.Str("_session")
			}
		}
		j.Unlock()
	default:
		sess.Status = SessStarting // the relay's ready line is still to come
	}
	for _, t := range s.reg.Tasks {
		if t.Session == sess.ID && (t.Status == TaskRunning || t.Status == TaskWaiting) {
			t.sawBusy = true // it was delivered before the restart
		}
	}
}

// ---- reading the relay's stream ----

// Pump folds what every live structured session's relay wrote since the
// last call. Run calls it often (the token stream wants it) and Tick once.
func (s *Server) Pump() {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.reg.Seq
	for _, sess := range s.reg.Sessions {
		if sess.live() && sess.structured() && !sess.PendingStart && !sess.Launching {
			s.pumpLocked(sess)
		}
	}
	if s.reg.Seq != before || s.dirty {
		s.saveLocked()
		s.dirty = false
	}
}

// maxPump is the most read from one raw.jsonl at a time.
const maxPump = 8 << 20

func (s *Server) pumpLocked(sess *Session) {
	if sess.Outbox == "" {
		return
	}
	j, err := s.journalLocked(sess)
	if err != nil {
		return
	}
	f, err := os.Open(filepath.Join(sess.Outbox, "raw.jsonl"))
	if err != nil {
		return
	}
	defer f.Close()
	tr := j.Lock()
	defer j.Unlock()
	off := tr.RawOff
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return
	}
	data, _ := io.ReadAll(io.LimitReader(f, maxPump))
	end := bytes.LastIndexByte(data, '\n')
	if end < 0 {
		if len(data) == maxPump { // one line longer than the cap: skipped
			_ = j.Flush(off + int64(len(data)))
		}
		return
	}
	oc := s.folders[sess.ID]
	for _, line := range bytes.Split(data[:end], []byte("\n")) {
		for _, sig := range oc.Fold(tr, j.Add, line) {
			s.signalLocked(sess, sig)
		}
	}
	if act := tr.State.Activity; act != s.activity[sess.ID] {
		s.activity[sess.ID] = act
		s.jobActivityLocked(sess, act) // a voice job's step (pacing.go)
	}
	if err := j.Flush(off + int64(end+1)); err != nil {
		fmt.Fprintln(os.Stderr, "switchboard: items of", sess.ID+":", err)
	}
}

// signalLocked applies what the stream says to the session and its task.
func (s *Server) signalLocked(sess *Session, sig native.Signal) {
	setStatus := func(st string) {
		if sess.Status != st {
			sess.Status, sess.Updated, sess.ActiveAt = st, time.Now(), time.Now()
			s.emit(Event{Type: "session.status", Session: sess.ID, Status: st})
		}
	}
	t := s.runningTaskLocked(sess.ID)
	switch sig.Kind {
	case "ready":
		sess.HarnessSession, sess.HarnessVersion = sig.Session, sig.Version
		if want := native.AdapterVersions[sess.Harness]; sig.Version != "" && want != "" && !strings.HasPrefix(sig.Version, want) {
			sess.ModeNote = fmt.Sprintf("%s %s is untested (the adapter knows %sx)", agent.DisplayName(sess.Harness), sig.Version, want)
		}
		s.dirty = true
		if sess.Status == SessStarting {
			setStatus(SessIdle)
		}
	case "busy":
		if t != nil {
			t.sawBusy = true
		}
		if sess.Status != SessWaiting {
			setStatus(SessBusy)
		}
	case "waiting":
		p := sig.Prompt
		sess.Prompt, sess.PromptTxt, sess.PromptReq, sess.PromptSess = p.Name, p.Text, p.Request, p.Session
		setStatus(SessWaiting)
		s.emit(Event{Type: "session.prompt", Session: sess.ID, Status: p.Name, Text: p.Text,
			Data: map[string]any{"tool": p.Name, "request": p.Request}})
		if t != nil && t.Status != TaskWaiting {
			t.Status = TaskWaiting
			s.emit(Event{Type: "task.status", Session: sess.ID, Task: t.ID, Status: TaskWaiting})
		}
	case "answered":
		sess.Prompt, sess.PromptTxt, sess.PromptReq, sess.PromptSess = "", "", "", ""
		setStatus(SessBusy)
		if t != nil && t.Status == TaskWaiting {
			t.Status = TaskRunning
			s.emit(Event{Type: "task.status", Session: sess.ID, Task: t.ID, Status: TaskRunning})
		}
	case "idle":
		sess.Prompt, sess.PromptTxt, sess.PromptReq, sess.PromptSess = "", "", "", ""
		setStatus(SessIdle)
		if t == nil || !t.sawBusy {
			return // a turn the agent started itself, or not ours yet
		}
		t.Final = sig.Final
		switch sig.Outcome {
		case "interrupted":
			s.finishLocked(t, TaskDone, "", "Stopped.")
		case "failed":
			s.finishLocked(t, TaskFailed, "", "the agent's turn failed; see the session")
		default:
			// The spoken reply (`switchboard speak`) finished it already
			// when it came; otherwise the exact last answer, when short.
			if len(sig.Final) > 0 && len(sig.Final) <= maxFinalReply {
				s.finishLocked(t, TaskDone, sig.Final, "")
			} else {
				s.finishLocked(t, TaskDone, "", "finished without a spoken reply; see the session")
			}
		}
	case "failed_command":
		if t != nil && !t.sawBusy {
			s.finishLocked(t, TaskFailed, "", "the agent didn't take it: "+sig.Error)
			setStatus(SessIdle)
		}
	case "fatal":
		sess.ModeNote = "the structured stream ended: " + sig.Error
		s.dirty = true
		s.emit(Event{Type: "session.mode", Session: sess.ID, Status: ModeStructured, Text: sess.ModeNote})
	}
}

// maxFinalReply: a turn's last answer up to this long stands as the reply
// when the agent didn't speak one.
const maxFinalReply = 400

// ---- sending to the relay ----

// commandLocked appends one command to the session's in.jsonl.
func (s *Server) commandLocked(sess *Session, c native.Command) error {
	if sess.Outbox == "" {
		return errors.New("the session has no relay folder")
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(sess.Outbox, "in.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// observeStructuredLocked is Tick's check of a structured session: it
// delivers the next queued task once the stream says the session is idle.
func (s *Server) observeStructuredLocked(sess *Session) {
	if sess.Status != SessIdle || s.runningTaskLocked(sess.ID) != nil {
		return
	}
	def := s.cfg.Agents[sess.Agent]
	for _, t := range s.reg.Tasks {
		if t.Session != sess.ID || t.Status != TaskQueued {
			continue
		}
		now := time.Now()
		t.Status, t.Started, t.lastSubmit = TaskRunning, &now, now
		sess.ActiveAt = now
		if strings.HasPrefix(t.Note, "waiting for ") {
			t.Note = ""
		}
		text := s.channelInstructionsLocked(t) + s.planContextLocked(t) + pasteText(t)
		if !sess.Primed && def != nil && def.WantsStandingInstruction() {
			// The image's own `switchboard`, which writes to the outbox.
			text = StandingInstruction("switchboard") + "\n\n" + text
			sess.Primed = true
		}
		if err := s.commandLocked(sess, native.Command{ID: t.ID, Op: "prompt", Text: text}); err != nil {
			s.finishLocked(t, TaskFailed, "", "could not reach the agent's relay: "+err.Error())
			return
		}
		origin := t.Origin
		if origin == "" {
			origin = OriginLuiz
		}
		if t.Channel != "" && origin == OriginLuiz {
			origin = "channel"
		}
		if ad := s.folders[sess.ID]; ad != nil {
			ad.Sent(native.Sent{Text: text, Show: t.Text, Task: t.ID, Origin: origin})
		}
		// Busy until the stream says otherwise, so the next queued task
		// isn't sent on top of this one.
		sess.Status = SessBusy
		s.emit(Event{Type: "task.status", Session: sess.ID, Task: t.ID, Status: TaskRunning})
		return
	}
}

// interruptStructuredLocked aborts the harness's turn (the ■).
func (s *Server) interruptStructuredLocked(sess *Session) error {
	s.emit(Event{Type: "session.interrupted", Session: sess.ID})
	return s.commandLocked(sess, native.Command{ID: newID("c"), Op: "interrupt"})
}

// answerStructuredLocked answers the harness's permission request: allow
// once, or reject.
func (s *Server) answerStructuredLocked(sess *Session, allow bool) (string, error) {
	if sess.PromptReq == "" {
		return "", fmt.Errorf("session %s waits on nothing the agent asked", sess.ID)
	}
	decision, verb := "reject", "deny"
	if allow {
		decision, verb = "once", "allow"
	}
	name := sess.Prompt
	err := s.commandLocked(sess, native.Command{ID: newID("c"), Op: "permission", Request: sess.PromptReq,
		Session: sess.PromptSess, Decision: decision})
	if err != nil {
		return "", err
	}
	// Busy until the stream confirms the reply.
	sess.Status, sess.Prompt, sess.PromptTxt, sess.PromptReq, sess.PromptSess = SessBusy, "", "", "", ""
	s.emit(Event{Type: "session.answered", Session: sess.ID, Status: verb, Text: name})
	s.saveLocked()
	return name, nil
}

// StopBackground stops a background job of a structured session.
func (s *Server) StopBackground(ref, item string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil {
		return err
	}
	if !sess.structured() {
		return errNotStructured
	}
	j, err := s.journalLocked(sess)
	if err != nil {
		return err
	}
	tr := j.Lock()
	it := tr.Get(item)
	shell := ""
	if it != nil && it.Type() == "background" && it.Str("status") == "running" {
		shell = it.Str("_shell")
	}
	j.Unlock()
	if shell == "" {
		return fmt.Errorf("no running background job %q", item)
	}
	return s.commandLocked(sess, native.Command{ID: newID("c"), Op: "stop_shell", Shell: shell})
}
