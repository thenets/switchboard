package server

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/machines"
)

// Action requests: what the main session may ask Luiz to let it do
// (docs/contract.md, "What the main session can do").
//
// Closing a worker (stop.go) was the first of these. Everything else that
// closes, removes or stops something goes through this one mechanism: the
// main session files a request (one per action and target), Luiz answers
// it with a tap on its card, `switchboard approve|deny ID --request`, or a
// short spoken "allow" (voiceApproval), and only then does the server do
// it, exactly as Luiz's own route would. The main session never answers a
// request, and the owner never files one: he does these things himself.

// Action kinds.
const (
	ActEnrollMachine  = "machine.enroll"
	ActArchiveChannel = "channel.archive" // close a channel (it can be re-opened)
	ActDeleteChannel  = "channel.delete"  // archive it, then delete it
	ActStopChannel    = "channel.stop"    // stop a channel's session
	ActCancelTask     = "task.cancel"     // cancel a queued or running task
	ActDeleteSchedule = "schedule.delete" // remove a schedule
	// ActStopSession is a stop request (stop.go), listed with the others
	// by GET /requests under the id "stop-<session id>".
	ActStopSession = "session.stop"
	// ActApproveStep: a task's step that needs Luiz (planrun.go). The
	// server files it, never the main session; its target is
	// plan/run/step.
	ActApproveStep = "plan.step"
)

// stopRequestPrefix marks a stop request's id in GET /requests.
const stopRequestPrefix = "stop-"

// noteCancelled ends a task Luiz cancelled: never retried.
const noteCancelled = "cancelled by Luiz"

// ActionRequest is one request waiting for Luiz.
type ActionRequest struct {
	Channel    string               `json:"channel,omitempty"` // originating channel, independent of the action target
	Enrollment *machines.Enrollment `json:"enrollment,omitempty"`
	Advisory   *ActionRisk          `json:"advisory,omitempty"`
	ID         string               `json:"id"`
	Kind       string               `json:"kind"`
	Target     string               `json:"target"` // the channel's, task's, schedule's or session's id
	// Label names the target for people ("#docs", "a task on vita");
	// Title is the card's question ("Close #docs?") and Detail what
	// approving does.
	Label   string                `json:"label"`
	Title   string                `json:"title"`
	Detail  string                `json:"detail,omitempty"`
	Why     string                `json:"why,omitempty"`
	Asked   time.Time             `json:"asked"`
	Members []ProjectReviewAction `json:"members,omitempty"`
	Expires *time.Time            `json:"expires,omitempty"`
}

// verb is what approving it does, as a spoken phrase: "closing #docs".
func (r *ActionRequest) verb() string {
	switch r.Kind {
	case ActEnrollMachine:
		return "enrolling"
	case ActArchiveChannel, ActStopSession:
		return "closing"
	case ActDeleteChannel:
		return "deleting"
	case ActStopChannel:
		return "stopping"
	case ActCancelTask:
		return "cancelling"
	case ActDeleteSchedule:
		return "removing"
	case ActApproveStep:
		return "running"
	}
	return "doing"
}

// actionKinds is every kind RequestAction takes, with its alias for the
// CLI ("archive-channel" style is accepted too).
var actionKinds = map[string]bool{
	ActArchiveChannel: true, ActDeleteChannel: true, ActStopChannel: true, ActCancelTask: true, ActDeleteSchedule: true,
}

// NormalizeActionKind accepts "channel.archive", "channel-archive" and
// "archive-channel".
func NormalizeActionKind(k string) string {
	k = strings.ToLower(strings.TrimSpace(k))
	if actionKinds[k] {
		return k
	}
	if a, b, ok := strings.Cut(k, "-"); ok {
		if actionKinds[a+"."+b] {
			return a + "." + b
		}
		if actionKinds[b+"."+a] {
			return b + "." + a
		}
	}
	return k
}

// RequestAction files the main session's request to do kind on ref. It
// returns the request and whether this call filed it: asking again for the
// same action on the same target changes nothing.
func (s *Server) RequestAction(kind, ref, why string, caller auth.Caller) (ActionRequest, bool, error) {
	if caller.Role != auth.Main {
		return ActionRequest{}, false, errors.New("only the main session asks for this; Luiz does it himself")
	}
	kind = NormalizeActionKind(kind)
	if !actionKinds[kind] {
		return ActionRequest{}, false, fmt.Errorf("unknown action %q (have: channel.archive, channel.delete, channel.stop, task.cancel, schedule.delete)", kind)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	req, err := s.actionTargetLocked(kind, ref)
	if err != nil {
		return ActionRequest{}, false, err
	}
	for _, r := range s.reg.Requests {
		if r.Kind == kind && r.Target == req.Target {
			return *r, false, nil
		}
	}
	req.ID, req.Why, req.Asked = newID("r"), clip(why, 200), time.Now()
	s.reg.Requests = append(s.reg.Requests, &req)
	text := "The main session asks: " + req.Title
	if req.Why != "" {
		text += " " + req.Why
	}
	s.emit(Event{Type: "request.filed", Request: req.ID, Status: kind, Text: text})
	s.saveLocked()
	return req, true, nil
}

// actionTargetLocked checks that kind may be asked for on ref now, as the
// main session sees things, and describes it. It is also how a waiting
// request is checked again (pruneRequestsLocked).
func (s *Server) actionTargetLocked(kind, ref string) (ActionRequest, error) {
	r := ActionRequest{Kind: kind}
	switch kind {
	case ActArchiveChannel, ActDeleteChannel, ActStopChannel:
		ch, err := s.findChannelLocked(ref)
		if err != nil {
			return r, err
		}
		if ch.Pending {
			if ch.CreatedBy == OriginMain {
				return r, fmt.Errorf("channel %s is your own request that Luiz has not answered: withdraw it instead (switchboard channel withdraw %s)", ch.Name, ch.Name)
			}
			return r, fmt.Errorf("channel %s waits for Luiz's answer", ch.Name)
		}
		r.Target, r.Label = ch.ID, "#"+ch.Name
		switch kind {
		case ActArchiveChannel:
			if ch.Archived {
				return r, fmt.Errorf("channel %s is already archived", ch.Name)
			}
			r.Title = "Close #" + ch.Name + "?"
			r.Detail = "Archives it: its session stops, its queued tasks fail and its schedules pause. " +
				"Its folder stays as it is, and it can be re-opened."
		case ActDeleteChannel:
			r.Title = "Delete #" + ch.Name + "?"
			r.Detail = "Archives it, then removes the channel, its tasks and its schedules. " +
				"The project folder `" + ch.Repo + "` is never touched."
			if ch.Branch != "" {
				r.Detail += " Its clone goes only if it has nothing uncommitted or unmerged."
			}
		case ActStopChannel:
			if ch.Archived {
				return r, fmt.Errorf("channel %s is archived", ch.Name)
			}
			if s.channelSessionLocked(ch.ID) == nil {
				return r, fmt.Errorf("channel %s has no session running", ch.Name)
			}
			r.Title = "Stop #" + ch.Name + "'s session?"
			r.Detail = "Its running task fails; the queue goes on with a new session."
		}
		return r, nil
	case ActCancelTask:
		t := s.findTaskLocked(ref)
		if t == nil || !s.taskForMainLocked(t) {
			return r, fmt.Errorf("no task %q", ref)
		}
		if !t.open() {
			return r, fmt.Errorf("task %s is already %s", t.ID, t.Status)
		}
		where := ""
		if t.Channel != "" {
			if ch, err := s.findChannelLocked(t.Channel); err == nil {
				where = "#" + ch.Name
			}
		} else if sess, err := s.findLocked(t.Session); err == nil {
			where = label(sess)
		}
		r.Target, r.Label = t.ID, "a task on "+where
		r.Title = "Cancel a task on " + where + "?"
		state := "It has not started."
		if t.Status != TaskQueued {
			state = "It is running: its session is stopped or interrupted."
		}
		r.Detail = "\"" + clip(t.Text, 120) + "\" " + state
		return r, nil
	case ActDeleteSchedule:
		p, err := s.findPlanLocked(ref)
		if err != nil {
			return r, fmt.Errorf("no schedule %q", ref)
		}
		ch, err := s.findChannelLocked(p.Channel)
		if err != nil || ch.Archived {
			return r, fmt.Errorf("no schedule %q", ref)
		}
		r.Target, r.Label = p.ID, "the schedule on #"+ch.Name
		r.Title = "Remove a schedule on #" + ch.Name + "?"
		r.Detail = p.describe(s) + ". Tasks it already queued stay."
		return r, nil
	case ActApproveStep:
		p, run, rs, err := s.stepOfTargetLocked(ref)
		if err != nil {
			return r, err
		}
		st := p.step(rs.Step)
		if st == nil {
			return r, fmt.Errorf("step %s is gone", rs.Step)
		}
		name := p.Channel
		if ch, err := s.findChannelLocked(p.Channel); err == nil {
			name = ch.Name
		}
		r.Target, r.Label = ref, "a step of "+p.Title
		r.Title = fmt.Sprintf("Run step %s of %s on #%s?", st.ID, p.Title, name)
		r.Detail = fmt.Sprintf("Run %d waits for you: \"%s\". Declining skips it and the steps that depend on it.", run.N, clip(st.Text, 200))
		return r, nil
	}
	return r, fmt.Errorf("unknown action %q", kind)
}

// taskForMainLocked: the main session may see (and ask to cancel) the
// task: one of its workers' tasks, or a channel task it queued itself.
// Never a task of the main session itself.
func (s *Server) taskForMainLocked(t *Task) bool {
	if t.Channel != "" {
		return t.Origin == OriginMain
	}
	sess, err := s.findLocked(t.Session)
	if err != nil || sess.Channel != "" {
		return false
	}
	def := s.cfg.Agents[sess.Agent]
	return def == nil || !def.IsMain()
}

// Requests lists what waits for Luiz, oldest first: the action requests
// and the stop requests (as session.stop, id "stop-<session>").
func (s *Server) Requests() []ActionRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneRequestsLocked()
	s.expireProjectTasksLocked()
	s.expireProjectRequestsLocked()
	out := []ActionRequest{}
	for _, sess := range s.reg.Sessions {
		if sess.StopAsked != nil && sess.live() {
			out = append(out, ActionRequest{ID: stopRequestPrefix + sess.ID, Kind: ActStopSession, Target: sess.ID,
				Label: label(sess), Title: "Close " + label(sess) + "?", Detail: "Stops the worker; it stays listed as exited.",
				Why: sess.StopWhy, Asked: *sess.StopAsked})
		}
	}
	for _, r := range s.reg.Requests {
		out = append(out, *r)
	}
	for _, p := range s.projectApprovals {
		if !isProjectReview(p) && s.projectRequestValidLocked(p) == nil {
			out = append(out, p.card)
		}
	}
	for id, group := range s.projectReviewsLocked() {
		out = append(out, s.projectReviewCardLocked(id, group))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Asked.Before(out[j].Asked) })
	return out
}

// pruneRequestsLocked drops the requests that no longer apply: the
// channel, task or schedule is gone, or already in the state asked for.
func (s *Server) pruneRequestsLocked() {
	var keep []*ActionRequest
	for _, r := range s.reg.Requests {
		if r.Kind == ActEnrollMachine && r.Enrollment != nil {
			keep = append(keep, r)
			continue
		}
		if _, err := s.actionTargetLocked(r.Kind, r.Target); err != nil {
			s.emit(Event{Type: "request.dropped", Request: r.ID, Status: r.Kind,
				Text: "The request \"" + r.Title + "\" no longer applies: " + err.Error()})
			s.dirty = true
			continue
		}
		keep = append(keep, r)
	}
	s.reg.Requests = keep
}

// takeRequestLocked removes the request id and returns it.
func (s *Server) takeRequestLocked(id string) (*ActionRequest, error) {
	for i, r := range s.reg.Requests {
		if r.ID == id {
			s.reg.Requests = append(s.reg.Requests[:i:i], s.reg.Requests[i+1:]...)
			return r, nil
		}
	}
	return nil, fmt.Errorf("no request %q", id)
}

// AnswerAction approves or declines a request. Only Luiz calls it (the
// API's owner right, or his voice through voiceApproval). An approved
// request is done as Luiz's own route does it; if that fails, the request
// is still gone and the error says why. A stop request ("stop-<id>") is
// answered as POST /sessions/{id}/approve?prompt=stop does.
func (s *Server) AnswerAction(id string, allow, voice bool) (ActionRequest, error) {
	return s.answerAction(id, allow, voice, "")
}
func (s *Server) answerAction(id string, allow, voice bool, device string) (ActionRequest, error) {
	if task, ok := strings.CutPrefix(id, delegationPrefix); ok {
		if voice {
			return ActionRequest{}, errors.New("review this assignment on screen")
		}
		return s.answerDelegation(task, allow, device)
	}
	if strings.HasPrefix(id, mcpApprovalPrefix) {
		if voice {
			return ActionRequest{}, errors.New("Review MCP tool calls on the approval card")
		}
		return s.mcpAnswer(id, allow)
	}
	if sid, ok := strings.CutPrefix(id, stopRequestPrefix); ok {
		s.mu.Lock()
		sess, err := s.findLocked(sid)
		if err != nil {
			s.mu.Unlock()
			return ActionRequest{}, fmt.Errorf("no request %q", id)
		}
		r := ActionRequest{ID: id, Kind: ActStopSession, Target: sess.ID, Label: label(sess), Title: "Close " + label(sess) + "?"}
		err = s.answerStopLocked(sess, allow, voice)
		s.mu.Unlock()
		return r, err
	}
	s.mu.Lock()
	if p := s.projectApprovals[id]; p != nil {
		defer s.mu.Unlock()
		if voice || isProjectReview(p) {
			return ActionRequest{}, errors.New("select the exact project action on screen")
		}
		return s.answerProjectLocked(p, allow, false, device)
	}
	for _, r := range s.reg.Requests {
		if r.ID == id && r.Kind == ActEnrollMachine {
			defer s.mu.Unlock()
			return s.answerEnrollmentLocked(r, allow, device)
		}
	}
	r, err := s.takeRequestLocked(id)
	if err != nil {
		s.mu.Unlock()
		return ActionRequest{}, err
	}
	how := ""
	if voice {
		how = " by voice"
	}
	if r.Kind == ActApproveStep {
		// A task's step: answered here, under the lock.
		defer s.mu.Unlock()
		err := s.answerStepLocked(r.Target, allow)
		verdict := map[bool]string{true: "allow", false: "deny"}[allow]
		planID, _, _ := strings.Cut(r.Target, "/")
		s.emit(Event{Type: "request.answered", Request: r.ID, Status: verdict, Plan: planID,
			Text: "Luiz " + map[bool]string{true: "approved", false: "declined"}[allow] + " " + r.Label + how + "."})
		s.saveLocked()
		return *r, err
	}
	if !allow {
		s.emit(Event{Type: "request.answered", Request: r.ID, Status: "deny",
			Text: "Luiz declined " + r.verb() + " " + r.Label + how + "."})
		s.saveLocked()
		s.mu.Unlock()
		return *r, nil
	}
	s.saveLocked()
	s.mu.Unlock()

	err = s.doAction(r)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.emit(Event{Type: "request.answered", Request: r.ID, Status: "failed",
			Text: "Luiz approved " + r.verb() + " " + r.Label + how + ", but it could not be done: " + err.Error()})
		s.saveLocked()
		return *r, err
	}
	s.emit(Event{Type: "request.answered", Request: r.ID, Status: "allow",
		Text: "Luiz approved " + r.verb() + " " + r.Label + how + ". It is done."})
	s.saveLocked()
	return *r, nil
}

// doAction does what an approved request asked for, through the same
// code as Luiz's own routes.
func (s *Server) doAction(r *ActionRequest) error {
	switch r.Kind {
	case ActArchiveChannel:
		return s.ArchiveChannel(r.Target)
	case ActDeleteChannel:
		// As the app does it: archive first, then delete. A delete refused
		// (uncommitted or unmerged work in the clone) leaves it archived.
		s.mu.Lock()
		ch, err := s.findChannelLocked(r.Target)
		archived := err == nil && ch.Archived
		s.mu.Unlock()
		if err != nil {
			return err
		}
		if !archived {
			if err := s.ArchiveChannel(r.Target); err != nil {
				return err
			}
		}
		if err := s.DeleteChannel(r.Target); err != nil {
			return fmt.Errorf("it is archived, but %w", err)
		}
		return nil
	case ActStopChannel:
		return s.StopChannel(r.Target)
	case ActCancelTask:
		_, err := s.CancelTask(r.Target)
		return err
	case ActDeleteSchedule:
		return s.DeleteSchedule(r.Target)
	}
	return fmt.Errorf("unknown action %q", r.Kind)
}

// WithdrawAction drops one of the main session's own requests before
// Luiz answers it (main only: he declines instead).
func (s *Server) WithdrawAction(id string, caller auth.Caller) (ActionRequest, error) {
	if caller.Role != auth.Main {
		return ActionRequest{}, errors.New("only the main session withdraws its requests; Luiz declines them")
	}
	if strings.HasPrefix(id, stopRequestPrefix) {
		return ActionRequest{}, errors.New("a request to close a worker can't be withdrawn: Luiz answers it")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.takeRequestLocked(id)
	if err != nil {
		return ActionRequest{}, err
	}
	s.emit(Event{Type: "request.withdrawn", Request: r.ID, Status: r.Kind,
		Text: "The main session withdrew its request: " + r.Title})
	s.saveLocked()
	return *r, nil
}

// CancelTask ends an open task "cancelled by Luiz": a queued one never
// runs; a running channel task's session is stopped (the queue goes on
// with a new one); a running worker task's agent is interrupted. A
// scheduled run cancelled is not retried.
func (s *Server) CancelTask(id string) (Task, error) {
	s.mu.Lock()
	t := s.findTaskLocked(id)
	if t == nil {
		s.mu.Unlock()
		return Task{}, fmt.Errorf("no task %q", id)
	}
	if !t.open() {
		s.mu.Unlock()
		return Task{}, fmt.Errorf("task %s is already %s", t.ID, t.Status)
	}
	if t.ProjectScope != nil {
		defer s.mu.Unlock()
		s.closeProjectTaskLocked(t, TaskFailed, noteCancelled)
		return t.sharedProjectTask(), nil
	}
	if t.ProjectJob != nil {
		err := s.cancelProjectJobLocked(t, noteCancelled)
		out := *t
		s.mu.Unlock()
		return out, err
	}
	var send func() error
	sess, _ := s.findLocked(t.Session)
	switch {
	case t.Status == TaskQueued || sess == nil || !sess.live():
		s.finishLocked(t, TaskFailed, "", noteCancelled)
	case t.Channel != "":
		s.killLocked(sess, TaskFailed, noteCancelled)
	default:
		if def := s.cfg.Agents[sess.Agent]; def != nil && !sess.PendingStart {
			h, terminal, keys := s.hostFor(sess), sess.Terminal, def.Keys.Interrupt
			send = func() error { return h.Keys(terminal, keys...) }
			s.emit(Event{Type: "session.interrupted", Session: sess.ID})
		}
		s.finishLocked(t, TaskFailed, "", noteCancelled)
	}
	out := *t
	s.saveLocked()
	s.mu.Unlock()
	if send != nil {
		_ = send() // the task is cancelled either way
	}
	return out, nil
}

// ---- what the main session does directly (harmless, reversible) ----

// RenameChannel gives a channel a new name. A pending channel's clone and
// branch are named after it, as if it had been asked for with that name;
// an approved channel keeps its clone folder and branch (sb/<old name>).
func (s *Server) RenameChannel(ref, name string, caller auth.Caller) (Channel, error) {
	name = strings.TrimSpace(name)
	if !channelNameRe.MatchString(name) || name == "main" || name == "all" {
		return Channel{}, fmt.Errorf("a channel name is 1 to 32 of a-z, 0-9 and -, and not main or all: %q", name)
	}
	s.chanMu.Lock()
	defer s.chanMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, err := s.findChannelLocked(ref)
	if err != nil || (caller.Role == auth.Main && ch.Archived) {
		return Channel{}, fmt.Errorf("no channel %q", ref)
	}
	if ch.Name == name {
		return *ch, nil
	}
	for _, o := range s.reg.Channels {
		if o.Name == name {
			return Channel{}, fmt.Errorf("a channel is already named %q", name)
		}
	}
	old := ch.Name
	if ch.Pending && ch.Machine == "" && ch.Branch != "" {
		ch.Dir = strings.TrimSuffix(ch.Dir, "-"+old) + "-" + name
		ch.Branch = "sb/" + name
	}
	ch.Name = name
	for _, sess := range s.reg.Sessions {
		if sess.Channel == ch.ID && sess.Name == "#"+old {
			sess.Name = "#" + name
		}
	}
	who := "Luiz"
	if caller.Role == auth.Main {
		who = "The main session"
	}
	s.emit(Event{Type: "channel.renamed", Channel: ch.ID, Status: old,
		Text: fmt.Sprintf("%s renamed channel %s to %s.", who, old, name)})
	s.saveLocked()
	return *ch, nil
}

// topicMax caps a channel's topic (one line).
const topicMax = 200

// SetChannelTopic sets what a channel is for.
func (s *Server) SetChannelTopic(ref, topic string, caller auth.Caller) (Channel, error) {
	topic = strings.Join(strings.Fields(topic), " ")
	if n := len([]rune(topic)); n > topicMax {
		return Channel{}, fmt.Errorf("a topic is at most %d characters, not %d", topicMax, n)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, err := s.findChannelLocked(ref)
	if err != nil || (caller.Role == auth.Main && ch.Archived) {
		return Channel{}, fmt.Errorf("no channel %q", ref)
	}
	ch.Topic = topic
	who := "Luiz"
	if caller.Role == auth.Main {
		who = "The main session"
	}
	s.emit(Event{Type: "channel.updated", Channel: ch.ID, Status: "topic",
		Text: fmt.Sprintf("%s set channel %s's topic: %s", who, ch.Name, firstNonEmpty(topic, "(none)"))})
	s.saveLocked()
	return *ch, nil
}

// WithdrawChannel drops a channel the main session asked for and Luiz has
// not answered (main only: he denies it instead). Nothing was made on disk
// yet, so nothing is removed there.
func (s *Server) WithdrawChannel(ref string, caller auth.Caller) (Channel, error) {
	if caller.Role != auth.Main {
		return Channel{}, errors.New("only the main session withdraws its channel requests; Luiz denies them")
	}
	s.chanMu.Lock()
	defer s.chanMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, err := s.findChannelLocked(ref)
	if err != nil || ch.Archived {
		return Channel{}, fmt.Errorf("no channel %q", ref)
	}
	if !ch.Pending || ch.CreatedBy != OriginMain {
		return Channel{}, fmt.Errorf("channel %s is not a request of yours waiting for Luiz", ch.Name)
	}
	s.failChannelTasksLocked(ch.ID, noteDenied)
	s.removeChannelLocked(ch.ID)
	s.emit(Event{Type: "channel.withdrawn", Channel: ch.ID,
		Text: fmt.Sprintf("The main session withdrew its request for channel %s.", ch.Name)})
	s.saveLocked()
	return *ch, nil
}

// WithdrawStart drops a worker start the main session asked for and Luiz
// has not answered (main only). There is no terminal yet.
func (s *Server) WithdrawStart(ref string, caller auth.Caller) (Session, error) {
	if caller.Role != auth.Main {
		return Session{}, errors.New("only the main session withdraws its start requests; Luiz denies them")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil || sess.Channel != "" {
		return Session{}, fmt.Errorf("no session %q", ref)
	}
	if !sess.PendingStart || sess.StartedBy != "main" || !sess.live() {
		return Session{}, fmt.Errorf("session %s is not a start of yours waiting for Luiz", label(sess))
	}
	sess.PendingStart = false
	sess.Prompt, sess.PromptTxt = "", ""
	s.endSession(sess, SessExited, "", TaskFailed, "withdrawn by the main session")
	s.emit(Event{Type: "session.withdrawn", Session: sess.ID,
		Text: fmt.Sprintf("The main session withdrew its request to start %s.", label(sess))})
	s.saveLocked()
	return *sess, nil
}
