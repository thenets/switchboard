package server

// A plan's runs (TN-502): each starts from the plan's latest revision and
// keeps its own per-step state. Steps a run has finished lock for that run;
// the next run starts them all over.

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Run statuses.
const (
	RunRunning   = "running"
	RunWaiting   = "waiting" // a step waits on Luiz's approval
	RunDone      = "done"
	RunFailed    = "failed"
	RunCancelled = "cancelled"
)

// Step states within a run.
const (
	RSPending  = "pending"
	RSRunning  = "running"
	RSDone     = "done" // locked for the rest of the run
	RSNeedsSSH = "needs_ssh"
	RSWaiting  = "waiting"
	RSRedone   = "redone" // done, then sent back to be done again
	RSFailed   = "failed"
	RSSkipped  = "skipped" // its approval was declined, or one it depends on failed
	RSApproved = "approved"
)

// Run is one run of a plan.
type Run struct {
	MainDispatch bool       `json:"main_dispatch,omitempty"`
	ID           string     `json:"id"`
	N            int        `json:"n"`
	Status       string     `json:"status"`
	Origin       string     `json:"origin"` // luiz, main, schedule, event, channel
	Rev          int        `json:"rev"`    // the plan's revision when it started
	Started      time.Time  `json:"started"`
	Ended        *time.Time `json:"ended,omitempty"`
	Note         string     `json:"note,omitempty"` // why it ended, when not done
	Steps        []*RunStep `json:"steps"`
	// Notes are the changes and words for the channel made while it ran,
	// in order; the channel gets each once (RunNote.Sent).
	Notes []*RunNote `json:"notes,omitempty"`
	// Session is the channel session the run's steps go to.
	Session string `json:"session,omitempty"`
}

// RunStep is one step's state in a run.
type RunStep struct {
	Machine string     `json:"machine,omitempty"`
	Step    string     `json:"step"`
	State   string     `json:"state"`
	Task    string     `json:"task,omitempty"`    // the message that ran it last
	Request string     `json:"request,omitempty"` // its approval request, while it waits
	Started *time.Time `json:"started,omitempty"`
	Ended   *time.Time `json:"ended,omitempty"`
	Result  string     `json:"result,omitempty"` // the channel's summary, or why it failed
	Redos   int        `json:"redos,omitempty"`
	Attempt int        `json:"attempt,omitempty"` // retries spent
	// Text is the step's text when it ran (the plan's may change later).
	Text string `json:"text,omitempty"`
}

// RunNote is one note for the channel during a run.
type RunNote struct {
	N      int       `json:"n"`
	Time   time.Time `json:"time"`
	Author string    `json:"author"`
	Text   string    `json:"text"`
	Why    string    `json:"why,omitempty"`
	// Step: the step that was running when it came (redo it if the note
	// changes it).
	Step string `json:"step,omitempty"`
	// Sent: the channel has it (a note of its own change is sent).
	Sent bool `json:"sent,omitempty"`
}

func (r *Run) open() bool { return r.Status == RunRunning || r.Status == RunWaiting }

func (r *Run) clone() *Run {
	c := *r
	c.Steps = make([]*RunStep, len(r.Steps))
	for i, st := range r.Steps {
		x := *st
		c.Steps[i] = &x
	}
	c.Notes = slices.Clone(r.Notes)
	return &c
}

// activeRun is the plan's open run, if any.
func (p *Plan) activeRun() *Run {
	for i := len(p.Runs) - 1; i >= 0; i-- {
		if p.Runs[i].open() {
			return p.Runs[i]
		}
	}
	return nil
}

func (r *Run) runStep(id string) *RunStep {
	for _, st := range r.Steps {
		if st.Step == id {
			return st
		}
	}
	return nil
}

// stateOf is a step's state in the run ("" if it is not in it).
func (r *Run) stateOf(id string) string {
	if st := r.runStep(id); st != nil {
		return st.State
	}
	return ""
}

// locked: the run finished the step; it can't change in this run.
func (r *Run) locked(id string) bool {
	switch r.stateOf(id) {
	case RSDone, RSFailed, RSSkipped:
		return true
	}
	return false
}

// addStep puts a step the plan gained mid-run into the run, pending.
func (r *Run) addStep(id string) {
	if r.runStep(id) == nil {
		r.Steps = append(r.Steps, &RunStep{Step: id, State: RSPending})
	}
}

// dropStep takes a step the plan lost out of the run, unless the run
// already did it (it stays in the run's record).
func (r *Run) dropStep(id string) {
	r.Steps = slices.DeleteFunc(r.Steps, func(st *RunStep) bool {
		return st.Step == id && (st.State == RSPending || st.State == RSWaiting || st.State == RSApproved)
	})
}

// planNoteLocked adds a note for the channel to the run.
func (s *Server) planNoteLocked(p *Plan, run *Run, author, text, why string) {
	cur := ""
	for _, st := range run.Steps {
		if st.State == RSRunning {
			cur = st.Step
		}
	}
	run.Notes = append(run.Notes, &RunNote{N: len(run.Notes) + 1, Time: time.Now(), Author: author,
		Text: text, Why: clip(oneLine(why), planWhyMax), Step: cur, Sent: author == AuthorChannel})
}

// planLogLocked adds a line to a plan's log.
func (s *Server) planLogLocked(p *Plan, kind, run, step, text string) {
	p.Log = append(p.Log, &PlanLog{Time: time.Now(), Kind: kind, Run: run, Step: step, Text: text})
	for len(p.Log) > logKept {
		s.archivePlanLocked(p, "log", p.Log[0])
		p.Log = p.Log[1:]
	}
	s.dirty = true
}

// ---- running a plan (s.mu held) ----

// runsKept is how many runs a plan keeps in the registry; older ones go
// to the plan history file (planhist.go).
const runsKept = 20

// startRunLocked starts a run from the plan's latest revision. Its steps
// then go to the channel one at a time (decision 1), in the plan's order
// as far as their dependencies allow.
func (s *Server) startRunLocked(p *Plan, origin string, mainDispatch bool, now time.Time) *Run {
	p.RunSeq++
	run := &Run{ID: fmt.Sprintf("%s-r%d", p.ID, p.RunSeq), N: p.RunSeq, Status: RunRunning, Origin: origin,
		Rev: p.rev(), Started: now, MainDispatch: mainDispatch || origin == OriginMain || p.CreatedBy == OriginMain}
	for _, st := range p.Steps {
		run.Steps = append(run.Steps, &RunStep{Step: st.ID, State: RSPending})
	}
	p.Runs = append(p.Runs, run)
	p.LastRun = &now
	s.planLogLocked(p, "run", run.ID, "", fmt.Sprintf("Run %d started (%s).", run.N, origin))
	s.emit(Event{Type: "plan.run", Channel: p.Channel, Plan: p.ID, Status: RunRunning,
		Text: fmt.Sprintf("Run %d of %s", run.N, p.describe(s))})
	s.advanceRunLocked(p, run)
	s.trimRunsLocked(p)
	return run
}

// RunPlan starts a run now (Luiz's Run button; the channel's step_start
// with nothing running). A run already going is not doubled.
func (s *Server) RunPlan(id, origin string) (Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.findPlanLocked(id)
	if err != nil {
		return Plan{}, err
	}
	if p.SSHHold != "" {
		return Plan{}, errors.New("schedule waiting for SSH renewal")
	}
	if r := p.activeRun(); r != nil {
		return Plan{}, fmt.Errorf("run %d is still %s", r.N, r.Status)
	}
	if len(p.Steps) == 0 {
		return Plan{}, errors.New("the task has no steps yet")
	}
	ch, err := s.findChannelLocked(p.Channel)
	if err != nil {
		return Plan{}, err
	}
	if ch.Archived || ch.Pending {
		return Plan{}, fmt.Errorf("channel %s can't run anything now", ch.Name)
	}
	s.startRunLocked(p, origin, false, time.Now())
	s.saveLocked()
	return p.view(), nil
}

// CancelRun ends the plan's open run: its running step's message is
// cancelled, its approvals withdrawn.
func (s *Server) CancelRun(id string) (Plan, error) {
	s.mu.Lock()
	p, err := s.findPlanLocked(id)
	if err != nil {
		s.mu.Unlock()
		return Plan{}, err
	}
	run := p.activeRun()
	if run == nil && p.SSHHold != "" {
		p.SSHHold = ""
		s.planLogLocked(p, "cancel", "", "", noteCancelled)
		s.saveLocked()
		s.mu.Unlock()
		return s.GetPlan(id)
	}
	if run == nil {
		s.mu.Unlock()
		return Plan{}, errors.New("no run is going")
	}
	var open []string
	for _, rs := range run.Steps {
		if rs.State == RSRunning && rs.Task != "" {
			open = append(open, rs.Task)
		}
	}
	s.endRunLocked(p, run, RunCancelled, noteCancelled)
	s.saveLocked()
	s.mu.Unlock()
	for _, tid := range open {
		_, _ = s.CancelTask(tid) // the run is over either way
	}
	return s.GetPlan(id)
}

// stepReady says whether a pending step can start, must wait, or will
// never run (a step it depends on failed or was skipped).
func (p *Plan) stepReady(run *Run, st *Step) (ready, never bool) {
	ready = true
	for _, d := range st.DependsOn {
		switch run.stateOf(d) {
		case RSDone, "":
		case RSFailed, RSSkipped:
			return false, true
		default:
			ready = false
		}
	}
	return ready, false
}

// advanceRunLocked moves a run on: the next step that can go is sent to
// the channel, unless one is running; a step that needs Luiz waits for
// his approval, and so do the steps that depend on it, while the others
// keep going. With nothing left to send, the run waits or ends.
func (s *Server) advanceRunLocked(p *Plan, run *Run) {
	if !run.open() {
		return
	}
	if run.sshStep() != nil {
		s.runStatusLocked(p, run, RunWaiting)
		return
	}
	// Skips can cascade: go round until nothing changes.
	for changed := true; changed; {
		changed = false
		for _, st := range p.Steps {
			rs := run.runStep(st.ID)
			if rs == nil || (rs.State != RSPending && rs.State != RSRedone && rs.State != RSApproved && rs.State != RSWaiting) {
				continue
			}
			if _, never := p.stepReady(run, st); never {
				s.skipStepLocked(p, run, rs, "a step it depends on did not happen")
				changed = true
			}
		}
	}
	for _, rs := range run.Steps {
		if rs.State == RSRunning || s.messageOpenLocked(rs.Task) {
			s.runStatusLocked(p, run, RunRunning)
			return
		}
	}
	for _, st := range p.Steps {
		rs := run.runStep(st.ID)
		if rs == nil || (rs.State != RSPending && rs.State != RSRedone && rs.State != RSApproved) {
			continue
		}
		if ready, _ := p.stepReady(run, st); !ready {
			continue
		}
		if st.NeedsApproval && rs.State != RSApproved {
			s.askApprovalLocked(p, run, st, rs)
			continue
		}
		s.sendStepLocked(p, run, st, rs)
		if !run.open() {
			return
		}
		s.runStatusLocked(p, run, RunRunning)
		return
	}
	waiting, failed := false, false
	for _, rs := range run.Steps {
		switch rs.State {
		case RSWaiting:
			waiting = true
		case RSFailed:
			failed = true
		case RSPending, RSRedone, RSApproved:
			waiting = true // behind an approval
		}
	}
	switch {
	case waiting:
		s.runStatusLocked(p, run, RunWaiting)
	case failed:
		s.endRunLocked(p, run, RunFailed, "a step failed")
	default:
		s.endRunLocked(p, run, RunDone, "")
	}
}

func (s *Server) runStatusLocked(p *Plan, run *Run, status string) {
	if run.Status == status {
		return
	}
	run.Status = status
	s.emit(Event{Type: "plan.run", Channel: p.Channel, Plan: p.ID, Status: status, Text: fmt.Sprintf("Run %d of %s", run.N, p.Title)})
}

// sendStepLocked queues the message that carries out one step. The first
// step of a timed run starts a fresh session; the rest continue it.
func (s *Server) sendStepLocked(p *Plan, run *Run, st *Step, rs *RunStep) {
	now := time.Now()
	t := &Task{ID: newID("t"), Channel: p.Channel, Text: st.Text, Status: TaskQueued, Created: now,
		Origin: run.Origin, Plan: p.ID, Run: run.ID, Step: st.ID, LimitMin: p.LimitMin}
	if run.MainDispatch || p.CreatedBy == OriginMain || st.Author == OriginMain {
		run.MainDispatch = true
		t.Origin = OriginMain
	}
	if p.scheduled() || p.Trigger.Kind == TrigOn {
		t.Schedule = p.ID
	}
	switch {
	case run.Session != "":
		t.Continues = run.Session
	case run.Origin == OriginSchedule || run.Origin == OriginEvent:
		t.Fresh = true
	default:
		if sess := s.channelSessionLocked(p.Channel); sess != nil {
			t.Continues = sess.ID
		}
	}
	if rs.State == RSRedone {
		rs.Redos++
	}
	rs.State, rs.Task, rs.Text, rs.Started, rs.Ended, rs.Result = RSRunning, t.ID, st.Text, &now, nil, ""
	p.LastTask = t.ID
	if s.cfg.ChannelAssistant != nil && !run.MainDispatch && (run.Origin == AuthorChannel || st.Author == AuthorChannel) {
		// Never turn a model-authored step into an unrestricted text command.
		t.Assistant = true
		s.reg.Tasks = append(s.reg.Tasks, t)
		dep := ""
		if active := s.channelRunningLocked(t.Channel); active != nil {
			dep = active.ID
		}
		if err := s.proposeDelegationLocked(t, "Task "+p.Title+" — "+st.Text, t.Continues, dep); err != nil {
			s.endRunLocked(p, run, RunCancelled, err.Error())
			s.finishLocked(t, TaskFailed, "", err.Error())
		}
		return
	}
	s.queueLocked(t)
}

// askApprovalLocked puts a step that needs Luiz on hold, with an approval
// card (an action request, so it shows under Needs you). It waits with no
// timeout.
func (s *Server) askApprovalLocked(p *Plan, run *Run, st *Step, rs *RunStep) {
	if rs.State == RSWaiting && rs.Request != "" {
		return
	}
	rs.State = RSWaiting
	rs.Request = s.fileStepApprovalLocked(p, run, st).ID
	s.planLogLocked(p, "approval", run.ID, st.ID, "Step "+st.ID+" waits for Luiz's approval.")
}

// skipStepLocked marks a step that will not run in this run.
func (s *Server) skipStepLocked(p *Plan, run *Run, rs *RunStep, why string) {
	now := time.Now()
	if rs.Request != "" {
		s.dropRequestLocked(rs.Request)
		rs.Request = ""
	}
	rs.Machine = ""
	rs.State, rs.Result, rs.Ended = RSSkipped, why, &now
}

// endRunLocked closes a run: what never ran is skipped, its approvals
// withdrawn, the failure count kept, and the event triggers watching the
// channel fire (a run counts as one task for them).
func (s *Server) endRunLocked(p *Plan, run *Run, status, note string) {
	if !run.open() {
		return
	}
	now := time.Now()
	for _, rs := range run.Steps {
		switch rs.State {
		case RSPending, RSWaiting, RSApproved, RSRedone, RSRunning, RSNeedsSSH:
			s.skipStepLocked(p, run, rs, firstNonEmpty(note, "the run ended"))
		}
	}
	run.Status, run.Note, run.Ended = status, note, &now
	text := fmt.Sprintf("Run %d %s", run.N, status)
	if note != "" {
		text += ": " + note
	}
	s.planLogLocked(p, "run", run.ID, "", text+".")
	s.emit(Event{Type: "plan.run", Channel: p.Channel, Plan: p.ID, Status: status, Text: text + " — " + p.Title})
	switch status {
	case RunDone:
		p.Failures = 0
	case RunFailed:
		s.runFailedLocked(p, note)
	}
	if status != RunCancelled && run.Origin != OriginEvent {
		kind := "failed"
		if status == RunDone {
			kind = "done"
		}
		s.fireEventsLocked(p.Channel, kind, run.MainDispatch || run.Origin == OriginMain)
	}
}

// stepEndedLocked: a message carrying out a step ended.
func (s *Server) stepEndedLocked(t *Task) {
	p, err := s.findPlanLocked(t.Plan)
	if err != nil {
		return
	}
	run := p.findRun(t.Run)
	if run == nil || !run.open() {
		return
	}
	rs := run.runStep(t.Step)
	if rs == nil || rs.Task != t.ID {
		return // an older message of a step sent again
	}
	if t.Session != "" {
		run.Session = t.Session
	}
	now := time.Now()
	switch {
	case t.Status == TaskDone:
		if rs.State == RSRunning {
			rs.State, rs.Ended, rs.Result = RSDone, &now, clip(oneLine(firstNonEmpty(rs.Result, firstNonEmpty(t.Final, t.Reply))), 500)
		}
	case t.Delegation != nil || t.Note == noteStopped || t.Note == noteArchived || t.Note == noteDenied || t.Note == noteCancelled:
		s.endRunLocked(p, run, RunCancelled, t.Note)
		return
	case t.ErrorCode == "ssh_cert_expired" && rs.State == RSRunning:
		rs.State, rs.Machine, rs.Result = RSNeedsSSH, t.SSHMachine, sshWait
		s.planLogLocked(p, "failed", run.ID, rs.Step, t.ID+": "+t.Note)
		s.emit(Event{Type: "plan.step", Plan: p.ID, Channel: p.Channel, Task: t.ID, Status: RSNeedsSSH, Text: sshWait})
	case rs.Attempt < p.MaxRetries && !p.Paused && rs.State == RSRunning:
		rs.Attempt++
		r := s.retryTaskLocked(p, t, rs.Attempt)
		if r.Continues == "" && run.Session != "" {
			r.Continues = run.Session
		}
		rs.Task = r.ID
		s.queueLocked(r)
		return
	default:
		rs.State, rs.Ended, rs.Result = RSFailed, &now, clip(t.Note, 300)
	}
	s.advanceRunLocked(p, run)
}

// messageOpenLocked: the message id is queued or running.
func (s *Server) messageOpenLocked(id string) bool {
	t := s.findTaskLocked(id)
	return t != nil && t.open()
}

func (p *Plan) findRun(id string) *Run {
	for _, r := range p.Runs {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// trimRunsLocked keeps the last runsKept finished runs in the registry;
// older ones go to the history file.
func (s *Server) trimRunsLocked(p *Plan) {
	for len(p.Runs) > runsKept && !p.Runs[0].open() {
		s.archivePlanLocked(p, "run", p.Runs[0])
		p.Runs = p.Runs[1:]
	}
}

// ---- approvals ----

// stepTarget is an approval request's target: plan/run/step.
func stepTarget(p *Plan, run *Run, step string) string { return p.ID + "/" + run.ID + "/" + step }

// fileStepApprovalLocked files the approval card for a step (the server
// files it, on the plan's behalf; Luiz answers it like any request).
func (s *Server) fileStepApprovalLocked(p *Plan, run *Run, st *Step) ActionRequest {
	target := stepTarget(p, run, st.ID)
	for _, r := range s.reg.Requests {
		if r.Kind == ActApproveStep && r.Target == target {
			return *r
		}
	}
	req, _ := s.actionTargetLocked(ActApproveStep, target)
	req.ID, req.Asked = newID("r"), time.Now()
	req.Why = st.Why
	s.reg.Requests = append(s.reg.Requests, &req)
	s.emit(Event{Type: "request.filed", Request: req.ID, Status: ActApproveStep, Channel: p.Channel, Plan: p.ID,
		Text: req.Title + " " + clip(st.Text, 200)})
	return req
}

// stepOfTargetLocked finds an approval request's plan, run and step.
func (s *Server) stepOfTargetLocked(target string) (*Plan, *Run, *RunStep, error) {
	parts := strings.Split(target, "/")
	if len(parts) != 3 {
		return nil, nil, nil, fmt.Errorf("no step %q", target)
	}
	p, err := s.findPlanLocked(parts[0])
	if err != nil {
		return nil, nil, nil, err
	}
	run := p.findRun(parts[1])
	if run == nil || !run.open() {
		return nil, nil, nil, fmt.Errorf("run %s is over", parts[1])
	}
	rs := run.runStep(parts[2])
	if rs == nil || rs.State != RSWaiting {
		return nil, nil, nil, fmt.Errorf("step %s does not wait for an approval", parts[2])
	}
	return p, run, rs, nil
}

// answerStepLocked approves or declines a step that waits: approved, it
// runs in its turn; declined, it and the steps that depend on it are
// skipped, and the run goes on with the rest.
func (s *Server) answerStepLocked(target string, allow bool) error {
	p, run, rs, err := s.stepOfTargetLocked(target)
	if err != nil {
		return err
	}
	rs.Request = ""
	if allow {
		rs.State = RSApproved
		s.planLogLocked(p, "approval", run.ID, rs.Step, "Luiz approved step "+rs.Step+".")
	} else {
		s.skipStepLocked(p, run, rs, "Luiz declined it")
		s.planLogLocked(p, "approval", run.ID, rs.Step, "Luiz declined step "+rs.Step+".")
	}
	s.advanceRunLocked(p, run)
	return nil
}

// dropRequestLocked removes a request that no longer applies.
func (s *Server) dropRequestLocked(id string) {
	s.reg.Requests = slices.DeleteFunc(s.reg.Requests, func(r *ActionRequest) bool { return r.ID == id })
	s.dirty = true
}

// ---- what the channel is told (s.mu held) ----

// planContextLocked goes ahead of a plan message's text when it is
// delivered: which task, run and step it is, and the notes that came
// since the channel last heard (decision 3: never the whole history).
// It also records the session the run is on.
func (s *Server) planContextLocked(t *Task) string {
	if t.Plan == "" {
		return ""
	}
	p, err := s.findPlanLocked(t.Plan)
	if err != nil {
		return ""
	}
	// The tools go through a container's outbox: a session without one
	// (on another machine) is told the plan, not the tools.
	tools := true
	if sess, err := s.findLocked(t.Session); err == nil && sess.Outbox == "" && sess.Machine != "" {
		tools = false
	}
	var b strings.Builder
	run := p.findRun(t.Run)
	if run == nil {
		fmt.Fprintf(&b, "[task %s %q, planning: Luiz is building this task's plan with you, in its own conversation]\n", p.ID, p.Title)
		b.WriteString("[the plan now]\n" + s.planSummaryLocked(p, 3) + "\n[end of the plan]\n")
		if tools {
			b.WriteString(planToolsHelp)
		}
		return b.String()
	}
	if t.Session != "" {
		run.Session = t.Session
	}
	n, of := 0, 0
	for i, st := range p.Steps {
		if st.ID == t.Step {
			n = i + 1
		}
		of++
	}
	fmt.Fprintf(&b, "[task %s %q, run %d, step %s (%d of %d)]\n", p.ID, p.Title, run.N, t.Step, n, of)
	if notes := s.takeNotesLocked(run, false); len(notes) > 0 {
		b.WriteString("[changes to the plan since your last step: redo the step in progress (switchboard step redo) if one changes it]\n")
		for _, n := range notes {
			b.WriteString(n.line() + "\n")
		}
	}
	if tools {
		b.WriteString(stepToolsHelp)
	}
	return b.String()
}
