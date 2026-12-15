package server

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"switchboard/internal/auth"
)

// Closing a worker the main session asked to close (docs/contract.md,
// "Closing sessions").
//
// The main session never stops anything itself. It files a request (its
// stop_worker tool), one per session, and the session carries it
// (StopAsked) until Luiz answers: a tap on the card in the app, `switchboard
// approve SESSION --stop`, or a short spoken "allow" (voiceApproval below).
// Approving does what DELETE /sessions/{id} does (the worker is stopped and
// stays listed as exited, like Archive in the app); declining only drops the
// request. Either way an event tells the main session the outcome.

// promptStop is the prompt name a stop request answers to
// (`POST /sessions/{id}/approve?prompt=stop`).
const promptStop = "stop"

// promptAction marks an action request (actions.go) among the pending
// confirmations.
const promptAction = "action"

// RequestStop files the main session's request to close a worker. It
// returns the session and whether this call filed it: asking again while a
// request waits changes nothing.
func (s *Server) RequestStop(ref, why string, caller auth.Caller) (Session, bool, error) {
	if caller.Role != auth.Main {
		return Session{}, false, errors.New("only the main session asks to close a session; Luiz closes it himself")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil || sess.Channel != "" { // a channel's session does not exist for main
		return Session{}, false, fmt.Errorf("no session %q", ref)
	}
	if def := s.cfg.Agents[sess.Agent]; def != nil && def.IsMain() {
		return Session{}, false, errors.New("the main session cannot ask to close itself")
	}
	if !sess.live() {
		return Session{}, false, fmt.Errorf("session %s is already %s", label(sess), sess.Status)
	}
	if sess.PendingStart {
		return Session{}, false, fmt.Errorf("session %s has not started: its start waits for Luiz, who can deny it", label(sess))
	}
	if sess.StopAsked != nil {
		return *sess, false, nil
	}
	now := time.Now()
	sess.StopAsked, sess.StopWhy = &now, clip(why, 200)
	text := "The main session wants to close " + label(sess) + "."
	if sess.StopWhy != "" {
		text = "The main session wants to close " + label(sess) + ": " + sess.StopWhy
	}
	s.emit(Event{Type: "session.stop_requested", Session: sess.ID, Status: promptStop, Text: text})
	s.saveLocked()
	return *sess, true, nil
}

// AnswerStop approves or declines a stop request. Only Luiz calls it (the
// API's owner right, or his voice through voiceApproval).
func (s *Server) AnswerStop(ref string, allow, voice bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil {
		return err
	}
	return s.answerStopLocked(sess, allow, voice)
}

func (s *Server) answerStopLocked(sess *Session, allow, voice bool) error {
	if sess.StopAsked == nil {
		return fmt.Errorf("session %s has no request to close it", label(sess))
	}
	if allow {
		if err := s.canStopProjectJobsLocked(sess.ID); err != nil {
			return err
		}
	}
	sess.StopAsked, sess.StopWhy = nil, ""
	how := ""
	if voice {
		how = " by voice"
	}
	if !allow {
		sess.ActiveAt = s.now()
		s.emit(Event{Type: "session.stop_answered", Session: sess.ID, Status: "deny",
			Text: "Luiz declined closing " + label(sess) + how + "."})
		s.saveLocked()
		return nil
	}
	s.emit(Event{Type: "session.stop_answered", Session: sess.ID, Status: "allow",
		Text: "Luiz approved closing " + label(sess) + how + "."})
	if sess.live() {
		s.killLocked(sess, TaskFailed, "closed by Luiz at the main session's request")
	}
	s.saveLocked()
	return nil
}

// label is how a session is named to Luiz and the main session.
func label(sess *Session) string {
	switch {
	case sess.Name != "":
		return sess.Name
	case sess.Title != "":
		return sess.Title
	}
	return sess.ID
}

// ---- voice approval ----

// Words that approve on their own, as heard (docs/contract.md, "Voice
// approval"). English, and the Portuguese the call already takes.
var approveWords = map[string]bool{
	"allow": true, "approve": true, "approved": true, "yes": true, "yeah": true, "yep": true,
	"confirm": true, "confirmed": true,
	"sim": true, "aprovar": true, "aprova": true, "aprovado": true, "aprovo": true,
}

// Two-word phrases that approve too.
var approvePhrases = map[string]bool{"go ahead": true, "do it": true}

// Words that may come with an approval without changing what it means:
// what is approved ("all", "them", "close them") and politeness.
var approveExtras = map[string]bool{
	"all": true, "them": true, "it": true, "both": true, "everything": true, "these": true, "those": true,
	"the": true, "sessions": true, "close": true, "stop": true, "do": true, "go": true, "ahead": true,
	// The other requests (actions.go): "yes, delete them", "allow the channels".
	"channel": true, "channels": true, "archive": true, "delete": true, "remove": true,
	"task": true, "tasks": true, "schedule": true, "schedules": true,
}

// Filler dropped before matching.
var approveFiller = map[string]bool{
	"please": true, "ok": true, "okay": true, "um": true, "uh": true, "oh": true, "well": true,
	"so": true, "just": true, "now": true, "then": true,
}

// maxApproveWords: an approval is short. Anything longer is a sentence for
// the main session.
const maxApproveWords = 5

// IsVoiceApproval says whether a spoken message is a short affirmative
// ("allow", "yes close them", "approve all"): after lower-casing, dropping
// punctuation and filler, every word is from the lists above, at least one
// approves, and there are at most maxApproveWords. "allow me to explain"
// is not one: "me", "to" and "explain" are not on the lists.
func IsVoiceApproval(text string) bool {
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !(r >= 'a' && r <= 'z')
	}) {
		if !approveFiller[w] {
			words = append(words, w)
		}
	}
	if len(words) == 0 || len(words) > maxApproveWords {
		return false
	}
	approves := false
	for i, w := range words {
		switch {
		case approveWords[w]:
			approves = true
		case i+1 < len(words) && approvePhrases[w+" "+words[i+1]]:
			approves = true
		case !approveExtras[w]:
			return false
		}
	}
	return approves
}

// pendingConfirmation is one thing waiting for Luiz's yes that a spoken
// approval may answer.
type pendingConfirmation struct {
	session, prompt, label string
	asked                  time.Time
}

// Match Call.decision on iOS. The broader batch vocabulary ("yes",
// "close them", etc.) must never authorize a worker command.
func workerDecision(text string) (allow, matched bool) {
	switch strings.ToLower(strings.Trim(text, " \t\r\n.!?,…")) {
	case "allow", "allowed", "approve", "approved", "permitir", "permitido", "permito", "permite",
		"aprovar", "aprovado", "aprova", "aprovo":
		return true, true
	case "deny", "denied", "negar", "nega", "negado", "nego":
		return false, true
	}
	return false, false
}

// voiceApproval answers a single structured worker permission or
// the batch of confirmations pending now: the main session's stop
// requests, its other action requests (actions.go) and the worker starts
// it asked for. It is decided here, from the
// words as heard (no model), and only for an owner's dictated message (the
// API checks that). It returns consumed = false when the message is not an
// approval or nothing waits; the message then goes to the main session as
// usual. A consumed message is kept as a finished task of the main
// session, with what was approved as its reply.
func (s *Server) voiceApproval(ref, text string) (Task, bool) {
	allow, decision := workerDecision(text)
	batch := IsVoiceApproval(text)
	explicit := projectVoiceWords(text)
	if !batch && !decision && explicit == nil {
		return Task{}, false
	}
	s.mu.Lock()
	sess, err := s.findLocked(ref)
	if err != nil || !sess.live() || s.cfg.Agents[sess.Agent] == nil || !s.cfg.Agents[sess.Agent].IsMain() {
		s.mu.Unlock()
		return Task{}, false
	}
	mainID := sess.ID
	var pending []pendingConfirmation
	var workers []*Session
	for _, o := range s.reg.Sessions {
		switch {
		case !o.live() || o.Channel != "":
			continue
		case o.StopAsked != nil:
			pending = append(pending, pendingConfirmation{o.ID, promptStop, label(o), *o.StopAsked})
		case o.PendingStart && o.StartedBy == "main":
			pending = append(pending, pendingConfirmation{o.ID, "start", label(o), o.Created})
		}
		if decision && o.ID != mainID && o.structured() && o.Status == SessWaiting && !o.PendingStart && o.PromptReq != "" {
			workers = append(workers, o)
		}
	}
	s.pruneRequestsLocked()
	for _, r := range s.reg.Requests {
		if r.Kind == ActEnrollMachine {
			continue
		}
		pending = append(pending, pendingConfirmation{r.ID, promptAction, r.Label, r.Asked})
	}
	if t, consumed := s.projectVoiceLocked(mainID, text, explicit, batch && !decision); consumed {
		s.mu.Unlock()
		return t, true
	}
	// Keep selection and dispatch under the same lock. A tap cannot
	// replace this request with another permission between the two.
	if len(workers) > 0 {
		defer s.mu.Unlock()
		if len(workers) != 1 || len(workers[0].Permissions) != 1 || len(pending) > 0 {
			return s.voiceResultLocked(mainID, text, "ambiguous", "Several requests are waiting. Tap the one you mean.")
		}
		w := workers[0]
		status, reply := "deny", "Denied the request from "+label(w)+"."
		if allow {
			status, reply = "allow", "Approved the request from "+label(w)+"."
		}
		if _, err := s.answerStructuredLocked(w, allow, w.PromptReq); err != nil {
			status, reply = "failed", "I couldn't answer the request from "+label(w)+"."
		}
		return s.voiceResultLocked(mainID, text, status, reply)
	}
	s.mu.Unlock()
	if !batch || len(pending) == 0 {
		return Task{}, false
	}
	sort.SliceStable(pending, func(i, j int) bool { return pending[i].asked.Before(pending[j].asked) })

	// What was approved, by what it does, in this order.
	verbs := []string{"closing", "deleting", "stopping", "cancelling", "removing", "starting"}
	done := map[string][]string{}
	var failed []string
	for _, p := range pending {
		switch p.prompt {
		case promptStop:
			if s.AnswerStop(p.session, true, true) == nil {
				done["closing"] = append(done["closing"], p.label)
			}
		case promptAction:
			r, err := s.AnswerAction(p.session, true, true)
			switch {
			case err == nil:
				done[r.verb()] = append(done[r.verb()], p.label)
			case r.ID != "":
				failed = append(failed, r.verb()+" "+p.label)
			}
		default:
			if _, err := s.AnswerPrompt(p.session, true, "start"); err == nil {
				done["starting"] = append(done["starting"], p.label)
			}
		}
	}

	var parts []string
	for _, v := range verbs {
		if len(done[v]) > 0 {
			parts = append(parts, v+" "+joinNames(done[v]))
		}
	}
	reply := "Nothing was left to approve."
	if len(parts) > 0 {
		reply = "Approved: " + strings.Join(parts, ", and ") + "."
	}
	if len(failed) > 0 {
		reply += " Could not finish " + joinNames(failed) + "."
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.voiceResultLocked(mainID, text, "allow", reply)
}

func (s *Server) voiceResultLocked(mainID, text, status, reply string) (Task, bool) {
	now := time.Now()
	t := &Task{ID: newID("t"), Session: mainID, Text: strings.TrimSpace(text), Status: TaskRunning,
		Created: now, Started: &now, Voice: true}
	s.reg.Tasks = append(s.reg.Tasks, t)
	event := "voice.approved"
	if status != "allow" {
		event = "voice.decision"
	}
	s.emit(Event{Type: event, Session: mainID, Task: t.ID, Status: status,
		Text: fmt.Sprintf("Luiz said %q by voice. %s", strings.TrimSpace(text), reply)})
	// Said back like a reply (the call reads "speak" aloud), then done.
	s.emit(Event{Type: "speak", Session: mainID, Task: t.ID, Text: reply})
	s.finishLocked(t, TaskDone, reply, "")
	s.saveLocked()
	return *t, true
}

// joinNames: "a", "a and b", "a, b and c".
func joinNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}
