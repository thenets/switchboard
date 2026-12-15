package server

// Tasks as living plans (TN-502, docs/tasks.md). A plan is what the Tasks
// tab calls a task: steps Luiz builds by conversation with one channel,
// run now, every so often, on a day, or when another channel's task ends.
// Every change is an append-only revision with its author and reason, kept
// forever, and any of them can be undone (itself a revision).
//
// The registry's Task stays what it was: one message to a session and its
// reply. A plan's runs and its planning conversation are made of them
// (Task.Plan, Task.Run, Task.Step).
//
// Schedules (schedules.go) are plans: registry schema 2 folded them in,
// and /schedules is kept as a view of the plans with a timer or an event
// trigger, for the app builds and the main session that still use it.

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"switchboard/internal/auth"
)

// Plan is a task of the Tasks tab.
type Plan struct {
	SSHHold string `json:"ssh_hold,omitempty"`
	ID      string `json:"id"`
	Channel string `json:"channel"`
	Title   string `json:"title"`
	// Steps is the current plan, in order.
	Steps []*Step `json:"steps"`
	// Revs is every change ever made, oldest first; Revs[i].N == i+1.
	Revs    []*Revision `json:"revisions"`
	StepSeq int         `json:"step_seq"` // the last step number given out
	Trigger Trigger     `json:"trigger"`
	// Runs are the recent runs, oldest first (older ones are in the
	// plan history file, planhist.go).
	Runs   []*Run `json:"runs,omitempty"`
	RunSeq int    `json:"run_seq,omitempty"`
	// Log is the recent notes on the task: skipped runs, approvals,
	// notes (older ones are in the history file).
	Log []*PlanLog `json:"log,omitempty"`

	Paused     bool       `json:"paused,omitempty"`
	PausedWhy  string     `json:"paused_why,omitempty"`
	Failures   int        `json:"failures"` // runs in a row that failed, retries spent
	MaxRetries int        `json:"max_retries"`
	LimitMin   int        `json:"limit_min"` // each step's wall-clock limit, minutes
	LastRun    *time.Time `json:"last_run,omitempty"`
	LastTask   string     `json:"last_task,omitempty"` // the last message a run queued
	CreatedBy  string     `json:"created_by,omitempty"`
	Created    time.Time  `json:"created"`
	Updated    time.Time  `json:"updated"`
}

// Step is one step of a plan.
type Step struct {
	ID            string   `json:"id"`
	Text          string   `json:"text"`
	NeedsApproval bool     `json:"needs_approval,omitempty"`
	DependsOn     []string `json:"depends_on,omitempty"`
	// Author: luiz, channel or main; Why: the reason the channel (or
	// main) gave for its change.
	Author string `json:"author"`
	Why    string `json:"why,omitempty"`
	Rev    int    `json:"rev"` // the revision that last changed it
	// Replaces: the finished step this one was made from (an edit to a
	// step the current run had already done).
	Replaces string `json:"replaces,omitempty"`
}

func (st *Step) clone() *Step {
	c := *st
	c.DependsOn = slices.Clone(st.DependsOn)
	return &c
}

// Revision ops.
const (
	RevCreate  = "create"
	RevAdd     = "add"
	RevEdit    = "edit"
	RevRemove  = "remove"
	RevTrigger = "trigger"
	RevTitle   = "title"
	RevUndo    = "undo"
)

// Revision is one change to a plan.
type Revision struct {
	N      int       `json:"n"`
	Time   time.Time `json:"time"`
	Author string    `json:"author"`
	Why    string    `json:"why,omitempty"`
	Op     string    `json:"op"`
	Step   string    `json:"step,omitempty"`
	// Before and After are the step as it was and as it became (nil:
	// it did not exist, or no longer does). Index is its position in
	// Steps before a remove, after an add.
	Before *Step `json:"before,omitempty"`
	After  *Step `json:"after,omitempty"`
	Index  int   `json:"index,omitempty"`
	// Trigger and title changes: what it was and what it became.
	TriggerBefore *Trigger `json:"trigger_before,omitempty"`
	TriggerAfter  *Trigger `json:"trigger_after,omitempty"`
	TitleBefore   string   `json:"title_before,omitempty"`
	TitleAfter    string   `json:"title_after,omitempty"`
	// Undoes: the revision an undo reverted.
	Undoes int `json:"undoes,omitempty"`
	// Run: the run in progress when it was made, if any.
	Run string `json:"run,omitempty"`
}

// Trigger kinds.
const (
	TrigNow   = "now"   // when Luiz (or the channel) starts it
	TrigEvery = "every" // every Every
	TrigOn    = "on"    // once, at At
	TrigEvent = "event" // when a task in another channel ends (Event)
)

// Trigger is when a plan runs.
type Trigger struct {
	Kind  string     `json:"kind"`
	Every string     `json:"every,omitempty"` // a Go duration, at least 5 minutes
	At    *time.Time `json:"at,omitempty"`
	// Event is "done:<channel id>" or "failed:<channel id>" (failed
	// covers lost).
	Event   string     `json:"event,omitempty"`
	NextRun *time.Time `json:"next_run,omitempty"`
}

func (tr Trigger) every() time.Duration {
	d, _ := time.ParseDuration(tr.Every)
	return d
}

// onChannel is the channel an event trigger watches ("" otherwise).
func (tr Trigger) onChannel() string {
	if tr.Kind != TrigEvent {
		return ""
	}
	_, ch, _ := strings.Cut(tr.Event, ":")
	return ch
}

// PlanLog is one note on a task's history.
type PlanLog struct {
	Time time.Time `json:"time"`
	Kind string    `json:"kind"` // skip, run, approval, note
	Run  string    `json:"run,omitempty"`
	Step string    `json:"step,omitempty"`
	Text string    `json:"text"`
}

// Authors of plan changes.
const (
	AuthorLuiz    = OriginLuiz
	AuthorMain    = OriginMain
	AuthorChannel = "channel"
)

// authorOf is who a caller is, for a plan change.
func authorOf(caller auth.Caller) string {
	if caller.Role == auth.Main {
		return AuthorMain
	}
	return AuthorLuiz
}

const (
	planTitleMax = 120
	stepTextMax  = 4000
	planStepsMax = 50
	planWhyMax   = 300
)

// PlanSpec is POST /plans.
type PlanSpec struct {
	Channel string     `json:"channel"`
	Title   string     `json:"title"`
	Steps   []StepSpec `json:"steps"`
	Trigger *Trigger   `json:"trigger"`
	// Text: Luiz's first words about it, sent to the channel as the start
	// of the task's conversation (the title comes from them if none).
	Text       string `json:"text"`
	Voice      bool   `json:"voice"`
	MaxRetries *int   `json:"max_retries"`
	LimitMin   int    `json:"limit_min"`
}

// StepSpec is a step given whole (POST /plans, an add).
type StepSpec struct {
	Text          string   `json:"text"`
	NeedsApproval bool     `json:"needs_approval"`
	DependsOn     []string `json:"depends_on"`
}

// CreatePlan makes a task on a channel, with its first steps if given.
func (s *Server) CreatePlan(in PlanSpec, caller auth.Caller) (Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.createPlanLocked(in, authorOf(caller), "")
	if err != nil {
		return Plan{}, err
	}
	return p.view(), nil
}

// createPlanLocked makes a plan; id "" gives it a new one.
func (s *Server) createPlanLocked(in PlanSpec, author, id string) (*Plan, error) {
	ch, err := s.findChannelLocked(in.Channel)
	if err != nil {
		return nil, err
	}
	if ch.Archived {
		return nil, fmt.Errorf("channel %s is archived", ch.Name)
	}
	title := oneLine(in.Title)
	if len([]rune(title)) > planTitleMax {
		return nil, fmt.Errorf("a task's title is at most %d characters", planTitleMax)
	}
	if len(in.Steps) > planStepsMax {
		return nil, fmt.Errorf("a task has at most %d steps", planStepsMax)
	}
	if title == "" && len(in.Steps) > 0 {
		title = clip(oneLine(in.Steps[0].Text), 60)
	}
	if title == "" {
		title = clip(oneLine(in.Text), 60)
	}
	if title == "" {
		return nil, errors.New("a task needs a title or a first step")
	}
	now := time.Now()
	if id == "" {
		id = newID("tk")
	}
	p := &Plan{ID: id, Channel: ch.ID, Title: title, MaxRetries: defaultMaxRetries, LimitMin: defaultLimitMin,
		CreatedBy: author, Created: now, Updated: now, Trigger: Trigger{Kind: TrigNow}}
	if in.MaxRetries != nil {
		if *in.MaxRetries < 0 || *in.MaxRetries > 5 {
			return nil, errors.New("max_retries is 0 to 5")
		}
		p.MaxRetries = *in.MaxRetries
	}
	if in.LimitMin != 0 {
		if in.LimitMin < 1 || in.LimitMin > 24*60 {
			return nil, errors.New("limit_min is 1 to 1440 minutes")
		}
		p.LimitMin = in.LimitMin
	}
	if in.Trigger != nil {
		tr, err := s.checkTriggerLocked(*in.Trigger, ch.ID, now)
		if err != nil {
			return nil, err
		}
		p.Trigger = tr
	}
	p.addRev(&Revision{Author: author, Op: RevCreate, TitleAfter: title, TriggerAfter: ptrTo(p.Trigger)}, now)
	for _, sp := range in.Steps {
		if _, err := p.addStep(sp, "", author, "", now, ""); err != nil {
			return nil, err
		}
	}
	s.reg.Plans = append(s.reg.Plans, p)
	s.emit(Event{Type: "plan.created", Channel: ch.ID, Plan: p.ID, Text: p.describe(s)})
	s.saveLocked()
	return p, nil
}

func ptrTo[T any](v T) *T { return &v }

// oneLine folds runs of white space into one space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// checkTriggerLocked validates a trigger for a plan on channel chID and
// sets its next run.
func (s *Server) checkTriggerLocked(tr Trigger, chID string, now time.Time) (Trigger, error) {
	out := Trigger{Kind: tr.Kind}
	switch tr.Kind {
	case "", TrigNow:
		out.Kind = TrigNow
	case TrigEvery:
		d, err := time.ParseDuration(tr.Every)
		if err != nil || d < minEvery {
			return Trigger{}, fmt.Errorf("every must be a duration of at least %s (like 30m or 6h), not %q", minEvery, tr.Every)
		}
		out.Every = d.String()
		next := now.Add(d)
		out.NextRun = &next
	case TrigOn:
		if tr.At == nil || tr.At.IsZero() {
			return Trigger{}, errors.New("an on trigger needs a time (at)")
		}
		at := *tr.At
		out.At, out.NextRun = &at, &at
	case TrigEvent:
		kind, ref, _ := strings.Cut(tr.Event, ":")
		if kind != "done" && kind != "failed" {
			return Trigger{}, fmt.Errorf("on must be done:<channel> or failed:<channel>, not %q", tr.Event)
		}
		src, err := s.findChannelLocked(ref)
		if err != nil {
			return Trigger{}, err
		}
		if src.ID == chID {
			return Trigger{}, errors.New("an event trigger may not watch its own channel")
		}
		out.Event = kind + ":" + src.ID
	default:
		return Trigger{}, fmt.Errorf("a trigger is now, every, on or event, not %q", tr.Kind)
	}
	return out, nil
}

// addRev appends a revision, numbering it.
func (p *Plan) addRev(r *Revision, now time.Time) *Revision {
	r.N, r.Time = len(p.Revs)+1, now
	r.Why = clip(oneLine(r.Why), planWhyMax)
	p.Revs = append(p.Revs, r)
	p.Updated = now
	return r
}

func (p *Plan) rev() int { return len(p.Revs) }

func (p *Plan) stepIndex(id string) int {
	return slices.IndexFunc(p.Steps, func(st *Step) bool { return st.ID == id })
}

func (p *Plan) step(id string) *Step {
	if i := p.stepIndex(id); i >= 0 {
		return p.Steps[i]
	}
	return nil
}

// checkDeps: every dependency is another step of the plan, and there is
// no cycle once st is in place.
func (p *Plan) checkDeps(st *Step) error {
	for _, d := range st.DependsOn {
		if d == st.ID {
			return errors.New("a step may not depend on itself")
		}
		if p.step(d) == nil {
			return fmt.Errorf("no step %q to depend on", d)
		}
	}
	// A cycle: walking the dependencies from st comes back to it.
	seen := map[string]bool{}
	var walk func(id string) bool
	walk = func(id string) bool {
		if id == st.ID {
			return true
		}
		if seen[id] {
			return false
		}
		seen[id] = true
		if o := p.step(id); o != nil {
			for _, d := range o.DependsOn {
				if walk(d) {
					return true
				}
			}
		}
		return false
	}
	for _, d := range st.DependsOn {
		if walk(d) {
			return errors.New("that dependency would make a loop")
		}
	}
	return nil
}

// addStep adds a step after the step after ("" = at the end; "^" = first).
func (p *Plan) addStep(sp StepSpec, after, author, why string, now time.Time, run string) (*Step, error) {
	text := strings.TrimSpace(sp.Text)
	if text == "" {
		return nil, errors.New("a step needs a text")
	}
	if len([]rune(text)) > stepTextMax {
		return nil, fmt.Errorf("a step is at most %d characters", stepTextMax)
	}
	if len(p.Steps) >= planStepsMax {
		return nil, fmt.Errorf("a task has at most %d steps", planStepsMax)
	}
	idx := len(p.Steps)
	switch after {
	case "":
	case "^":
		idx = 0
	default:
		i := p.stepIndex(after)
		if i < 0 {
			return nil, fmt.Errorf("no step %q", after)
		}
		idx = i + 1
	}
	p.StepSeq++
	st := &Step{ID: fmt.Sprintf("s%d", p.StepSeq), Text: text, NeedsApproval: sp.NeedsApproval,
		DependsOn: dedup(sp.DependsOn), Author: author}
	if author != AuthorLuiz {
		st.Why = clip(oneLine(why), planWhyMax)
	}
	if err := p.checkDeps(st); err != nil {
		p.StepSeq--
		return nil, err
	}
	r := p.addRev(&Revision{Author: author, Why: why, Op: RevAdd, Step: st.ID, Index: idx, Run: run}, now)
	st.Rev = r.N
	r.After = st.clone()
	p.Steps = slices.Insert(p.Steps, idx, st)
	return st, nil
}

func dedup(ids []string) []string {
	var out []string
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// PlanEdit is one change to a plan (POST /plans/{id}/edit, the channel's
// plan_edit).
type PlanEdit struct {
	// Op: add, edit, remove, trigger, title.
	Op   string `json:"op"`
	Step string `json:"step,omitempty"`
	// add: where (after a step; "^" first; "" last).
	After         string    `json:"after,omitempty"`
	Text          *string   `json:"text,omitempty"`
	NeedsApproval *bool     `json:"needs_approval,omitempty"`
	DependsOn     *[]string `json:"depends_on,omitempty"`
	Trigger       *Trigger  `json:"trigger,omitempty"`
	Title         *string   `json:"title,omitempty"`
	Why           string    `json:"why,omitempty"`
}

// EditResult says what an edit did: the revision, and the step it made
// or changed (an edit to a finished step makes a new one: NewStep).
type EditResult struct {
	Rev     int    `json:"rev"`
	Step    string `json:"step,omitempty"`
	NewStep bool   `json:"new_step,omitempty"`
	Note    string `json:"note,omitempty"`
	Plan    Plan   `json:"plan"`
}

// EditPlan changes a plan as Luiz or the main session.
func (s *Server) EditPlan(id string, e PlanEdit, caller auth.Caller) (EditResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editPlanLocked(id, e, authorOf(caller))
}

// editPlanLocked applies one edit. The channel's edits need a reason.
// While a run is going, a step it already finished is locked: an edit to
// it becomes a new step after it, and an edit to a step not yet run
// reaches the channel as a note (planrun.go).
func (s *Server) editPlanLocked(id string, e PlanEdit, author string) (EditResult, error) {
	p, err := s.findPlanLocked(id)
	if err != nil {
		return EditResult{}, err
	}
	e.Why = strings.TrimSpace(e.Why)
	if author == AuthorChannel && e.Why == "" {
		return EditResult{}, errors.New("say why: the channel's changes always carry a reason")
	}
	now := time.Now()
	run := p.activeRun()
	if held := run.sshStep(); held != nil && held.Step == e.Step && (e.Op == RevEdit || e.Op == RevRemove) {
		return EditResult{}, errors.New("skip or cancel the step waiting for SSH before changing it")
	}
	runID := ""
	if run != nil {
		runID = run.ID
	}
	res := EditResult{}
	switch e.Op {
	case RevAdd:
		if e.Text == nil {
			return res, errors.New("add needs a text")
		}
		sp := StepSpec{Text: *e.Text}
		if e.NeedsApproval != nil {
			sp.NeedsApproval = *e.NeedsApproval
		}
		if e.DependsOn != nil {
			sp.DependsOn = *e.DependsOn
		}
		st, err := p.addStep(sp, e.After, author, e.Why, now, runID)
		if err != nil {
			return res, err
		}
		res.Step = st.ID
		if run != nil {
			run.addStep(st.ID)
			s.planNoteLocked(p, run, author, fmt.Sprintf("added step %s: %s", st.ID, clip(st.Text, 200)), e.Why)
		}
	case RevEdit:
		old := p.step(e.Step)
		if old == nil {
			return res, fmt.Errorf("no step %q", e.Step)
		}
		upd := old.clone()
		if e.Text != nil {
			t := strings.TrimSpace(*e.Text)
			if t == "" {
				return res, errors.New("a step needs a text: remove it instead")
			}
			if len([]rune(t)) > stepTextMax {
				return res, fmt.Errorf("a step is at most %d characters", stepTextMax)
			}
			upd.Text = t
		}
		if e.NeedsApproval != nil {
			upd.NeedsApproval = *e.NeedsApproval
		}
		if e.DependsOn != nil {
			upd.DependsOn = dedup(*e.DependsOn)
		}
		if upd.Text == old.Text && upd.NeedsApproval == old.NeedsApproval && slices.Equal(upd.DependsOn, old.DependsOn) {
			return res, errors.New("that changes nothing")
		}
		if run != nil && run.locked(old.ID) {
			// Finished in this run: the change becomes a new step after it.
			sp := StepSpec{Text: upd.Text, NeedsApproval: upd.NeedsApproval, DependsOn: upd.DependsOn}
			st, err := p.addStep(sp, old.ID, author, e.Why, now, runID)
			if err != nil {
				return res, err
			}
			st.Replaces = old.ID
			p.Revs[len(p.Revs)-1].After = st.clone()
			run.addStep(st.ID)
			res.Step, res.NewStep = st.ID, true
			res.Note = fmt.Sprintf("step %s is already done in this run, so the change is a new step, %s", old.ID, st.ID)
			s.planNoteLocked(p, run, author, fmt.Sprintf("step %s was done already; its change is new step %s: %s", old.ID, st.ID, clip(st.Text, 200)), e.Why)
			break
		}
		upd.Author, upd.Why = author, ""
		if author != AuthorLuiz {
			upd.Why = clip(oneLine(e.Why), planWhyMax)
		}
		if err := p.checkDeps(upd); err != nil {
			return res, err
		}
		r := p.addRev(&Revision{Author: author, Why: e.Why, Op: RevEdit, Step: old.ID, Before: old.clone(), Run: runID}, now)
		upd.Rev = r.N
		r.After = upd.clone()
		p.Steps[p.stepIndex(old.ID)] = upd
		res.Step = upd.ID
		if run != nil {
			s.planNoteLocked(p, run, author, fmt.Sprintf("changed step %s: %s", upd.ID, clip(upd.Text, 200)), e.Why)
			if run.stateOf(upd.ID) == RSRunning {
				res.Note = "that step is running: the channel gets the change as a note, and redoes the step if it came too late"
			}
		}
	case RevRemove:
		i := p.stepIndex(e.Step)
		if i < 0 {
			return res, fmt.Errorf("no step %q", e.Step)
		}
		old := p.Steps[i]
		if run != nil {
			switch run.stateOf(old.ID) {
			case RSRunning:
				return res, fmt.Errorf("step %s is running: stop the run first, or change the step", old.ID)
			}
		}
		for _, o := range p.Steps {
			if slices.Contains(o.DependsOn, old.ID) {
				return res, fmt.Errorf("step %s depends on %s: change it first", o.ID, old.ID)
			}
		}
		p.addRev(&Revision{Author: author, Why: e.Why, Op: RevRemove, Step: old.ID, Before: old.clone(), Index: i, Run: runID}, now)
		p.Steps = slices.Delete(p.Steps, i, i+1)
		res.Step = old.ID
		if run != nil {
			run.dropStep(old.ID)
			s.planNoteLocked(p, run, author, fmt.Sprintf("removed step %s: %s", old.ID, clip(old.Text, 200)), e.Why)
		}
	case RevTrigger:
		if e.Trigger == nil {
			return res, errors.New("trigger needs a trigger")
		}
		tr, err := s.checkTriggerLocked(*e.Trigger, p.Channel, now)
		if err != nil {
			return res, err
		}
		before := p.Trigger
		p.addRev(&Revision{Author: author, Why: e.Why, Op: RevTrigger, TriggerBefore: &before, TriggerAfter: ptrTo(tr), Run: runID}, now)
		p.Trigger = tr
	case RevTitle:
		if e.Title == nil {
			return res, errors.New("title needs a title")
		}
		t := oneLine(*e.Title)
		if t == "" || len([]rune(t)) > planTitleMax {
			return res, fmt.Errorf("a task's title is 1 to %d characters", planTitleMax)
		}
		p.addRev(&Revision{Author: author, Why: e.Why, Op: RevTitle, TitleBefore: p.Title, TitleAfter: t, Run: runID}, now)
		p.Title = t
	default:
		return res, fmt.Errorf("an edit is add, edit, remove, trigger or title, not %q", e.Op)
	}
	res.Rev = p.rev()
	s.emit(Event{Type: "plan.edited", Channel: p.Channel, Plan: p.ID, Status: e.Op,
		Text: fmt.Sprintf("%s: %s", whoName(author), p.Revs[len(p.Revs)-1].summary())})
	s.saveLocked()
	res.Plan = p.view()
	return res, nil
}

func whoName(author string) string {
	switch author {
	case AuthorChannel:
		return "the channel"
	case AuthorMain:
		return "the main session"
	}
	return "Luiz"
}

// summary is a revision in a few words.
func (r *Revision) summary() string {
	switch r.Op {
	case RevCreate:
		return "created the task"
	case RevAdd:
		return "added step " + r.Step + ": " + clip(r.After.Text, 80)
	case RevEdit:
		return "changed step " + r.Step + ": " + clip(r.After.Text, 80)
	case RevRemove:
		return "removed step " + r.Step + ": " + clip(r.Before.Text, 80)
	case RevTrigger:
		return "set it to run " + r.TriggerAfter.describe()
	case RevTitle:
		return "renamed it " + r.TitleAfter
	case RevUndo:
		return fmt.Sprintf("undid change %d", r.Undoes)
	}
	return r.Op
}

// describe says when a trigger runs a plan.
func (tr Trigger) describe() string {
	switch tr.Kind {
	case TrigEvery:
		return "every " + tr.Every
	case TrigOn:
		if tr.At != nil {
			return "on " + tr.At.Local().Format("Jan 2 15:04")
		}
	case TrigEvent:
		kind, src, _ := strings.Cut(tr.Event, ":")
		return "when a task in " + src + " ends " + kind
	}
	return "when started"
}

// Undo reverts revision n of a plan: a step's earlier version comes back
// (or an added step goes, or a removed one returns). The undo is itself a
// revision. While a run is going, it applies to the steps the run has not
// done yet; a done step stays done in this run (decision 4).
func (s *Server) UndoPlan(id string, n int, caller auth.Caller) (EditResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.undoPlanLocked(id, n, authorOf(caller), "")
}

func (s *Server) undoPlanLocked(id string, n int, author, why string) (EditResult, error) {
	p, err := s.findPlanLocked(id)
	if err != nil {
		return EditResult{}, err
	}
	if n < 1 || n > len(p.Revs) {
		return EditResult{}, fmt.Errorf("no change %d (the task has %d)", n, len(p.Revs))
	}
	r := p.Revs[n-1]
	now := time.Now()
	run := p.activeRun()
	if held := run.sshStep(); held != nil && held.Step == r.Step {
		return EditResult{}, errors.New("skip or cancel the step waiting for SSH before undoing its revision")
	}
	runID := ""
	if run != nil {
		runID = run.ID
	}
	u := &Revision{Author: author, Why: why, Op: RevUndo, Undoes: n, Step: r.Step, Run: runID}
	// Every revision says what it changed as before and after, an undo
	// too: undoing one puts the before back.
	switch {
	case r.Op == RevCreate:
		return EditResult{}, errors.New("the task's creation can't be undone: delete the task instead")
	case r.TriggerBefore != nil:
		tr, err := s.checkTriggerLocked(*r.TriggerBefore, p.Channel, now)
		if err != nil {
			return EditResult{}, err
		}
		u.TriggerBefore, u.TriggerAfter = ptrTo(p.Trigger), ptrTo(tr)
		p.Trigger = tr
	case r.TitleBefore != "":
		u.TitleBefore, u.TitleAfter = p.Title, r.TitleBefore
		p.Title = r.TitleBefore
	case r.Before == nil && r.After != nil: // a step was added: it goes
		i := p.stepIndex(r.Step)
		if i < 0 {
			return EditResult{}, fmt.Errorf("step %s is already gone", r.Step)
		}
		if run != nil && run.stateOf(r.Step) == RSRunning {
			return EditResult{}, fmt.Errorf("step %s is running now", r.Step)
		}
		for _, o := range p.Steps {
			if slices.Contains(o.DependsOn, r.Step) {
				return EditResult{}, fmt.Errorf("step %s depends on %s: change it first", o.ID, r.Step)
			}
		}
		u.Before, u.Index = p.Steps[i].clone(), i
		p.Steps = slices.Delete(p.Steps, i, i+1)
		if run != nil {
			run.dropStep(r.Step)
		}
	case r.Before != nil && r.After == nil: // a step was removed: it comes back
		if p.step(r.Step) != nil {
			return EditResult{}, fmt.Errorf("step %s is already back", r.Step)
		}
		back := r.Before.clone()
		back.DependsOn = slices.DeleteFunc(back.DependsOn, func(d string) bool { return p.step(d) == nil })
		back.Rev = len(p.Revs) + 1
		i := min(r.Index, len(p.Steps))
		p.Steps = slices.Insert(p.Steps, i, back)
		u.After, u.Index = back.clone(), i
		if run != nil {
			run.addStep(back.ID)
		}
	case r.Before != nil: // a step was changed: its earlier version comes back
		cur := p.step(r.Step)
		if cur == nil {
			return EditResult{}, fmt.Errorf("step %s is gone", r.Step)
		}
		back := r.Before.clone()
		if err := p.checkDeps(back); err != nil {
			return EditResult{}, err
		}
		u.Before = cur.clone()
		back.Rev = len(p.Revs) + 1
		u.After = back.clone()
		p.Steps[p.stepIndex(r.Step)] = back
	default:
		return EditResult{}, fmt.Errorf("change %d (%s) can't be undone", n, r.Op)
	}
	p.addRev(u, now)
	if run != nil {
		s.planNoteLocked(p, run, author, fmt.Sprintf("undid change %d (%s)", n, r.summary()), why)
	}
	s.emit(Event{Type: "plan.edited", Channel: p.Channel, Plan: p.ID, Status: RevUndo,
		Text: fmt.Sprintf("%s: %s", whoName(author), u.summary())})
	s.saveLocked()
	return EditResult{Rev: p.rev(), Step: u.Step, Plan: p.view()}, nil
}

// findPlanLocked finds a plan by id.
func (s *Server) findPlanLocked(id string) (*Plan, error) {
	for _, p := range s.reg.Plans {
		if p.ID == id {
			return p, nil
		}
	}
	return nil, fmt.Errorf("no task %q", id)
}

// Plans lists the tasks of one channel ("" or "all": every channel's),
// newest first.
func (s *Server) Plans(channel string) ([]Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := ""
	if channel != "" && channel != "all" {
		ch, err := s.findChannelLocked(channel)
		if err != nil {
			return nil, err
		}
		id = ch.ID
	}
	out := []Plan{}
	for i := len(s.reg.Plans) - 1; i >= 0; i-- {
		if p := s.reg.Plans[i]; id == "" || p.Channel == id {
			out = append(out, p.view())
		}
	}
	return out, nil
}

// GetPlan is one task.
func (s *Server) GetPlan(id string) (Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.findPlanLocked(id)
	if err != nil {
		return Plan{}, err
	}
	return p.view(), nil
}

// view is a deep enough copy to hand out of the lock.
func (p *Plan) view() Plan {
	v := *p
	v.Steps = make([]*Step, len(p.Steps))
	for i, st := range p.Steps {
		v.Steps[i] = st.clone()
	}
	v.Revs = slices.Clone(p.Revs)
	v.Runs = make([]*Run, len(p.Runs))
	for i, r := range p.Runs {
		v.Runs[i] = r.clone()
	}
	v.Log = slices.Clone(p.Log)
	if p.Trigger.NextRun != nil {
		v.Trigger.NextRun = ptrTo(*p.Trigger.NextRun)
	}
	return v
}

// describe says what a plan is, for events and lists.
func (p *Plan) describe(s *Server) string {
	name := p.Channel
	if ch, err := s.findChannelLocked(p.Channel); err == nil {
		name = ch.Name
	}
	when := p.Trigger.describe()
	if p.Trigger.Kind == TrigEvent {
		kind, src, _ := strings.Cut(p.Trigger.Event, ":")
		if ch, err := s.findChannelLocked(src); err == nil {
			src = ch.Name
		}
		when = "when a task in " + src + " ends " + kind
	}
	return fmt.Sprintf("%s, %s: %s", name, when, clip(p.Title, 80))
}

// PausePlan stops a plan's trigger from running it.
func (s *Server) PausePlan(id, why string) (Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.findPlanLocked(id)
	if err != nil {
		return Plan{}, err
	}
	if why == "" {
		why = "paused"
	}
	p.Paused, p.PausedWhy = true, why
	s.emit(Event{Type: "schedule.paused", Channel: p.Channel, Schedule: p.ID, Plan: p.ID, Text: why})
	s.saveLocked()
	return p.view(), nil
}

// ResumePlan runs a paused plan again, with its failure count reset. An
// overdue one runs once, at the next tick.
func (s *Server) ResumePlan(id string) (Plan, error) {
	return s.resumePlan(id, auth.Caller{Role: auth.Owner})
}

func (s *Server) resumePlan(id string, caller auth.Caller) (Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.findPlanLocked(id)
	if err != nil {
		return Plan{}, err
	}
	if caller.Role == auth.Main && (p.CreatedBy != OriginMain || !p.Paused || p.PausedWhy != whyMainPaused) {
		return Plan{}, fmt.Errorf("only Luiz can resume schedule %s", p.ID)
	}
	if ch, err := s.findChannelLocked(p.Channel); err == nil && ch.Archived {
		return Plan{}, fmt.Errorf("channel %s is archived", ch.Name)
	}
	p.Paused, p.PausedWhy, p.Failures = false, "", 0
	s.emit(Event{Type: "schedule.resumed", Channel: p.Channel, Schedule: p.ID, Plan: p.ID})
	s.saveLocked()
	return p.view(), nil
}

// DeletePlan removes a task. The messages it queued stay.
func (s *Server) DeletePlan(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.findPlanLocked(id); err != nil {
		return err
	}
	s.reg.Plans = slices.DeleteFunc(s.reg.Plans, func(p *Plan) bool { return p.ID == id })
	s.emit(Event{Type: "schedule.deleted", Schedule: id, Plan: id})
	s.saveLocked()
	return nil
}
