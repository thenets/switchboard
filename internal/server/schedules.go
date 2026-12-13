package server

// Schedules: a channel's task queued every so often, or when a task in
// another channel ends (an event trigger). See docs/channels.md.
//
// Since registry schema 2 (TN-502) a schedule is a plan (plans.go) with a
// timer or an event trigger: Schedule is the old shape, kept as the view
// /schedules serves (the app builds and the main session that use it) and
// as what the migration reads.

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"switchboard/internal/auth"
)

// Schedule queues Text on Channel every Every, or on an event.
type Schedule struct {
	SSHHold string `json:"ssh_hold,omitempty"`
	ID      string `json:"id"`
	Channel string `json:"channel"`
	Text    string `json:"text"`
	// Every is a Go duration ("30m", "6h"), at least 5 minutes; or
	Every string `json:"every,omitempty"`
	// On is "done:<channel id>" or "failed:<channel id>" (failed covers lost).
	On         string     `json:"on,omitempty"`
	NextRun    *time.Time `json:"next_run,omitempty"`
	LastRun    *time.Time `json:"last_run,omitempty"`
	LastTask   string     `json:"last_task,omitempty"`
	Failures   int        `json:"failures"` // runs in a row that failed, retries spent
	Paused     bool       `json:"paused,omitempty"`
	PausedWhy  string     `json:"paused_why,omitempty"`
	MaxRetries int        `json:"max_retries"`
	// LimitMin is each run's wall-clock limit in minutes. Workers run free
	// models whose token counts on screen can't be trusted, so time is the
	// budget.
	LimitMin  int       `json:"limit_min"`
	CreatedBy string    `json:"created_by,omitempty"`
	Created   time.Time `json:"created"`
}

const (
	minEvery          = 5 * time.Minute
	defaultMaxRetries = 2
	defaultLimitMin   = 30
	pauseAfter        = 3 // failed runs in a row
)

// retryBackoff is the wait before retry N (1-based).
var retryBackoff = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute}

// ScheduleSpec is POST /schedules.
type ScheduleSpec struct {
	Channel    string `json:"channel"`
	Text       string `json:"text"`
	Every      string `json:"every"`
	On         string `json:"on"`
	MaxRetries *int   `json:"max_retries"`
	LimitMin   int    `json:"limit_min"`
}

// AddSchedule creates a schedule: a plan with one step and a timer or
// event trigger. An event trigger may not watch its own channel: with
// event-started tasks never firing triggers, that rules out loops.
func (s *Server) AddSchedule(in ScheduleSpec, caller auth.Caller) (Schedule, error) {
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" {
		return Schedule{}, errors.New("a schedule needs a text")
	}
	if (in.Every == "") == (in.On == "") {
		return Schedule{}, errors.New("give a schedule either every (a duration) or on (done:<channel> or failed:<channel>)")
	}
	tr := Trigger{Kind: TrigEvery, Every: in.Every}
	if in.On != "" {
		tr = Trigger{Kind: TrigEvent, Event: in.On}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.createPlanLocked(PlanSpec{Channel: in.Channel, Steps: []StepSpec{{Text: in.Text}}, Trigger: &tr,
		MaxRetries: in.MaxRetries, LimitMin: in.LimitMin}, authorOf(caller), newID("sc"))
	if err != nil {
		return Schedule{}, err
	}
	s.emit(Event{Type: "schedule.created", Channel: p.Channel, Schedule: p.ID, Plan: p.ID, Text: p.describe(s)})
	return p.schedule(), nil
}

// schedule is a plan in the old schedule shape: its steps' texts are its
// text.
func (p *Plan) schedule() Schedule {
	sch := Schedule{SSHHold: p.heldSSH(), ID: p.ID, Channel: p.Channel, Text: p.text(), NextRun: p.Trigger.NextRun, LastRun: p.LastRun,
		LastTask: p.LastTask, Failures: p.Failures, Paused: p.Paused, PausedWhy: p.PausedWhy,
		MaxRetries: p.MaxRetries, LimitMin: p.LimitMin, CreatedBy: p.CreatedBy, Created: p.Created}
	switch p.Trigger.Kind {
	case TrigEvery:
		sch.Every = p.Trigger.Every
	case TrigEvent:
		sch.On, sch.NextRun = p.Trigger.Event, nil
	}
	return sch
}

// text is the plan's steps as one message: the step alone, or numbered.
func (p *Plan) text() string {
	if len(p.Steps) == 1 {
		return p.Steps[0].Text
	}
	if len(p.Steps) == 0 {
		return p.Title
	}
	var b strings.Builder
	for i, st := range p.Steps {
		fmt.Fprintf(&b, "%d. %s\n", i+1, st.Text)
	}
	return strings.TrimSpace(b.String())
}

// scheduled: the plan runs on a timer or an event (a schedule, to /schedules).
func (p *Plan) scheduled() bool { return p.Trigger.Kind == TrigEvery || p.Trigger.Kind == TrigEvent }

// Schedules lists the schedules: the plans that run on a timer or an
// event. The main role sees none of archived channels.
func (s *Server) Schedules(caller auth.Caller) []Schedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Schedule{}
	for _, p := range s.reg.Plans {
		if !p.scheduled() {
			continue
		}
		if caller.Role == auth.Main {
			if ch, err := s.findChannelLocked(p.Channel); err != nil || ch.Archived {
				continue
			}
		}
		out = append(out, p.schedule())
	}
	return out
}

// PauseSchedule stops a schedule from running (the main session may).
func (s *Server) PauseSchedule(id, why string) (Schedule, error) {
	p, err := s.PausePlan(id, why)
	return p.schedule(), err
}

// whyMainPaused is the PausedWhy of a schedule the main session paused.
const whyMainPaused = "paused by the main session"

// pausedByMain: the main session may resume only what it paused itself.
func (s *Server) pausedByMain(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.findPlanLocked(id)
	if err != nil {
		return fmt.Errorf("no schedule %q", id)
	}
	if !p.Paused || p.PausedWhy != whyMainPaused {
		return fmt.Errorf("schedule %s was not paused by the main session: only Luiz resumes it", p.ID)
	}
	return nil
}

// ResumeSchedule runs a paused schedule again (owner only), with its
// failure count reset. An overdue one runs once, at the next tick.
func (s *Server) ResumeSchedule(id string) (Schedule, error) {
	p, err := s.ResumePlan(id)
	return p.schedule(), err
}

// DeleteSchedule removes a schedule (owner only). Its tasks stay.
func (s *Server) DeleteSchedule(id string) error { return s.DeletePlan(id) }

// ---- running them (s.mu held) ----

// plansLocked starts the timed plans that are due. After a restart an
// overdue one runs once: NextRun moves on from now, no catch-up.
func (s *Server) plansLocked(now time.Time) {
	for _, p := range s.reg.Plans {
		if s.resumeSSHLocked(p, now) {
			continue
		}
		tr := &p.Trigger
		if p.Paused || tr.NextRun == nil || now.Before(*tr.NextRun) {
			continue
		}
		if tr.Kind != TrigEvery && tr.Kind != TrigOn {
			continue
		}
		if ch, err := s.findChannelLocked(p.Channel); err != nil || ch.Archived || ch.Pending {
			continue
		}
		if tr.Kind == TrigEvery {
			next := now.Add(tr.every())
			tr.NextRun = &next
		} else {
			tr.NextRun = nil // once
		}
		s.dirty = true
		s.fireLocked(p, OriginSchedule, now)
	}
}

// fireLocked starts one run of a plan, unless the last is still going:
// then the skip is noted on the task (decision 5: a note, no alert).
func (s *Server) fireLocked(p *Plan, origin string, now time.Time) *Run {
	if p.heldSSH() != "" {
		return nil
	}
	if r := p.activeRun(); r != nil {
		why := "the previous run is still " + r.Status
		s.planLogLocked(p, "skip", r.ID, "", "Skipped a run: "+why+".")
		s.emit(Event{Type: "schedule.skipped", Channel: p.Channel, Schedule: p.ID, Plan: p.ID, Text: why})
		return nil
	}
	if t := s.findTaskLocked(p.LastTask); t != nil && t.open() {
		why := "the previous run is still " + t.Status
		s.planLogLocked(p, "skip", "", "", "Skipped a run: "+why+".")
		s.emit(Event{Type: "schedule.skipped", Channel: p.Channel, Schedule: p.ID, Plan: p.ID, Text: why})
		return nil
	}
	return s.startRunLocked(p, origin, now)
}

// triggersLocked fires the event triggers that watch t's channel. Tasks an
// event started never fire any.
func (s *Server) triggersLocked(t *Task) {
	if t.Origin == OriginEvent {
		return
	}
	kind := "failed"
	if t.Status == TaskDone {
		kind = "done"
	}
	if t.Note == noteArchived || t.Note == noteDenied {
		return
	}
	s.fireEventsLocked(t.Channel, kind)
}

// fireEventsLocked starts the plans whose event trigger is kind ("done"
// or "failed") in channel.
func (s *Server) fireEventsLocked(channel, kind string) {
	for _, p := range s.reg.Plans {
		if p.Paused || p.Trigger.Kind != TrigEvent || p.Trigger.Event != kind+":"+channel {
			continue
		}
		if ch, err := s.findChannelLocked(p.Channel); err != nil || ch.Archived || ch.Pending {
			continue
		}
		s.fireLocked(p, OriginEvent, time.Now())
	}
}

// taskEndedLocked runs after any task ends (finishLocked). A plan's
// messages never fire event triggers themselves: its run does, when it
// ends (planrun.go).
func (s *Server) taskEndedLocked(t *Task) {
	if t.Channel == "" {
		return
	}
	switch {
	case t.Run != "":
		s.stepEndedLocked(t)
		return
	case t.Plan != "":
		return // the task's planning conversation
	case t.Schedule != "":
		if t.ErrorCode == "ssh_cert_expired" {
			if p, err := s.findPlanLocked(t.Schedule); err == nil && p.LastTask == t.ID {
				p.SSHHold = t.ID
				s.planLogLocked(p, "failed", "", "", t.ID+": "+t.Note)
			}
			return
		}
		s.legacyRunEndedLocked(t)
	}
	s.triggersLocked(t)
}

// legacyRunEndedLocked: a message a schedule queued before schedules
// became plans ended. Its retries and failures count on the plan.
func (s *Server) legacyRunEndedLocked(t *Task) {
	p, err := s.findPlanLocked(t.Schedule)
	if err != nil {
		return
	}
	if t.Status == TaskDone {
		p.Failures = 0
		return
	}
	if t.Note == noteStopped || t.Note == noteArchived || t.Note == noteDenied || t.Note == noteCancelled {
		return
	}
	if t.Attempt < p.MaxRetries && !p.Paused {
		r := s.retryTaskLocked(p, t, t.Attempt+1)
		r.Schedule = p.ID
		s.queueLocked(r)
		return
	}
	s.runFailedLocked(p, t.Note)
}

// retryTaskLocked is retry n of a failed message, after its backoff.
func (s *Server) retryTaskLocked(p *Plan, t *Task, n int) *Task {
	at := time.Now().Add(retryBackoff[min(n, len(retryBackoff))-1])
	body := t.Text
	if t.Attempt > 0 {
		if _, rest, ok := strings.Cut(body, "\n\n"); ok {
			body = rest
		}
	}
	text := fmt.Sprintf("Retry %d of a scheduled task. The last attempt failed: %s. "+
		"First check what it already did (commits, pushes, messages, files) and don't repeat any of it.\n\n%s",
		n, t.Note, body)
	r := s.copyAttemptLocked(p, t)
	r.Text, r.Attempt, r.RetryAt = text, n, &at
	return r
}

func (s *Server) copyAttemptLocked(p *Plan, t *Task) *Task {
	r := &Task{ID: newID("t"), Channel: t.Channel, Text: t.Text, Status: TaskQueued, Created: time.Now(),
		Origin: t.Origin, Fresh: t.Fresh, Continues: t.Continues, Schedule: t.Schedule, Plan: t.Plan, Run: t.Run,
		Step: t.Step, Attempt: t.Attempt, LimitMin: t.LimitMin}
	p.LastTask = r.ID
	return r
}

// runFailedLocked counts a failed run, and pauses the plan at 3 in a row.
func (s *Server) runFailedLocked(p *Plan, note string) {
	p.Failures++
	if p.Failures >= pauseAfter && !p.Paused {
		p.Paused = true
		p.PausedWhy = fmt.Sprintf("failed %d times in a row; last: %s", p.Failures, note)
		s.emit(Event{Type: "schedule.paused", Channel: p.Channel, Schedule: p.ID, Plan: p.ID, Text: p.describe(s) + " — " + p.PausedWhy})
	}
}

func (s *Server) findTaskLocked(id string) *Task {
	if id == "" {
		return nil
	}
	for _, t := range s.reg.Tasks {
		if t.ID == id {
			return t
		}
	}
	return nil
}
