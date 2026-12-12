package server

// Schedules: a channel's task queued every so often, or when a task in
// another channel ends (an event trigger). See docs/channels.md.

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"switchboard/internal/auth"
)

// Schedule queues Text on Channel every Every, or on an event.
type Schedule struct {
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

func (sch *Schedule) every() time.Duration {
	d, _ := time.ParseDuration(sch.Every)
	return d
}

// onChannel is the channel an event trigger watches ("" for a timer).
func (sch *Schedule) onChannel() string {
	_, ch, _ := strings.Cut(sch.On, ":")
	return ch
}

// ScheduleSpec is POST /schedules.
type ScheduleSpec struct {
	Channel    string `json:"channel"`
	Text       string `json:"text"`
	Every      string `json:"every"`
	On         string `json:"on"`
	MaxRetries *int   `json:"max_retries"`
	LimitMin   int    `json:"limit_min"`
}

// AddSchedule creates a schedule. An event trigger may not watch its own
// channel: with event-started tasks never firing triggers, that rules out
// loops.
func (s *Server) AddSchedule(in ScheduleSpec, caller auth.Caller) (Schedule, error) {
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" {
		return Schedule{}, errors.New("a schedule needs a text")
	}
	if (in.Every == "") == (in.On == "") {
		return Schedule{}, errors.New("give a schedule either every (a duration) or on (done:<channel> or failed:<channel>)")
	}
	sch := &Schedule{ID: newID("sc"), Text: in.Text, MaxRetries: defaultMaxRetries, LimitMin: defaultLimitMin,
		Created: time.Now(), CreatedBy: OriginLuiz}
	if caller.Role == auth.Main {
		sch.CreatedBy = OriginMain
	}
	if in.MaxRetries != nil {
		if *in.MaxRetries < 0 || *in.MaxRetries > 5 {
			return Schedule{}, errors.New("max_retries is 0 to 5")
		}
		sch.MaxRetries = *in.MaxRetries
	}
	if in.LimitMin != 0 {
		if in.LimitMin < 1 || in.LimitMin > 24*60 {
			return Schedule{}, errors.New("limit_min is 1 to 1440 minutes")
		}
		sch.LimitMin = in.LimitMin
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, err := s.findChannelLocked(in.Channel)
	if err != nil {
		return Schedule{}, err
	}
	if ch.Archived {
		return Schedule{}, fmt.Errorf("channel %s is archived", ch.Name)
	}
	sch.Channel = ch.ID
	if in.Every != "" {
		d, err := time.ParseDuration(in.Every)
		if err != nil || d < minEvery {
			return Schedule{}, fmt.Errorf("every must be a duration of at least %s (like 30m or 6h), not %q", minEvery, in.Every)
		}
		sch.Every = d.String()
		next := time.Now().Add(d)
		sch.NextRun = &next
	} else {
		kind, ref, _ := strings.Cut(in.On, ":")
		if kind != "done" && kind != "failed" {
			return Schedule{}, fmt.Errorf("on must be done:<channel> or failed:<channel>, not %q", in.On)
		}
		src, err := s.findChannelLocked(ref)
		if err != nil {
			return Schedule{}, err
		}
		if src.ID == ch.ID {
			return Schedule{}, errors.New("an event trigger may not watch its own channel")
		}
		sch.On = kind + ":" + src.ID
	}
	s.reg.Schedules = append(s.reg.Schedules, sch)
	s.emit(Event{Type: "schedule.created", Channel: ch.ID, Schedule: sch.ID, Text: sch.describe(s)})
	s.saveLocked()
	return *sch, nil
}

// describe says what a schedule does, for events and lists.
func (sch *Schedule) describe(s *Server) string {
	name := sch.Channel
	if ch, err := s.findChannelLocked(sch.Channel); err == nil {
		name = ch.Name
	}
	when := "every " + sch.Every
	if sch.On != "" {
		kind, src, _ := strings.Cut(sch.On, ":")
		if ch, err := s.findChannelLocked(src); err == nil {
			src = ch.Name
		}
		when = "when a task in " + src + " ends " + kind
	}
	return fmt.Sprintf("%s, %s: %s", name, when, clip(sch.Text, 80))
}

// Schedules lists schedules. The main role sees none of archived channels.
func (s *Server) Schedules(caller auth.Caller) []Schedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Schedule{}
	for _, sch := range s.reg.Schedules {
		if caller.Role == auth.Main {
			if ch, err := s.findChannelLocked(sch.Channel); err != nil || ch.Archived {
				continue
			}
		}
		out = append(out, *sch)
	}
	return out
}

func (s *Server) findScheduleLocked(id string) (*Schedule, error) {
	for _, sch := range s.reg.Schedules {
		if sch.ID == id {
			return sch, nil
		}
	}
	return nil, fmt.Errorf("no schedule %q", id)
}

// PauseSchedule stops a schedule from running (the main session may).
func (s *Server) PauseSchedule(id, why string) (Schedule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sch, err := s.findScheduleLocked(id)
	if err != nil {
		return Schedule{}, err
	}
	if why == "" {
		why = "paused"
	}
	sch.Paused, sch.PausedWhy = true, why
	s.emit(Event{Type: "schedule.paused", Channel: sch.Channel, Schedule: sch.ID, Text: why})
	s.saveLocked()
	return *sch, nil
}

// whyMainPaused is the PausedWhy of a schedule the main session paused.
const whyMainPaused = "paused by the main session"

// pausedByMain: the main session may resume only what it paused itself.
func (s *Server) pausedByMain(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sch, err := s.findScheduleLocked(id)
	if err != nil {
		return err
	}
	if !sch.Paused || sch.PausedWhy != whyMainPaused {
		return fmt.Errorf("schedule %s was not paused by the main session: only Luiz resumes it", sch.ID)
	}
	return nil
}

// ResumeSchedule runs a paused schedule again (owner only), with its
// failure count reset. An overdue one runs once, at the next tick.
func (s *Server) ResumeSchedule(id string) (Schedule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sch, err := s.findScheduleLocked(id)
	if err != nil {
		return Schedule{}, err
	}
	if ch, err := s.findChannelLocked(sch.Channel); err == nil && ch.Archived {
		return Schedule{}, fmt.Errorf("channel %s is archived", ch.Name)
	}
	sch.Paused, sch.PausedWhy, sch.Failures = false, "", 0
	s.emit(Event{Type: "schedule.resumed", Channel: sch.Channel, Schedule: sch.ID})
	s.saveLocked()
	return *sch, nil
}

// DeleteSchedule removes a schedule (owner only). Its tasks stay.
func (s *Server) DeleteSchedule(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.findScheduleLocked(id); err != nil {
		return err
	}
	var keep []*Schedule
	for _, sch := range s.reg.Schedules {
		if sch.ID != id {
			keep = append(keep, sch)
		}
	}
	s.reg.Schedules = keep
	s.emit(Event{Type: "schedule.deleted", Schedule: id})
	s.saveLocked()
	return nil
}

// ---- running them (s.mu held) ----

// schedulesLocked queues the timers that are due. After a restart an
// overdue one runs once: NextRun moves on from now, no catch-up.
func (s *Server) schedulesLocked(now time.Time) {
	for _, sch := range s.reg.Schedules {
		if sch.Paused || sch.Every == "" || sch.NextRun == nil || now.Before(*sch.NextRun) {
			continue
		}
		if ch, err := s.findChannelLocked(sch.Channel); err != nil || ch.Archived || ch.Pending {
			continue
		}
		next := now.Add(sch.every())
		sch.NextRun = &next
		s.fireLocked(sch, OriginSchedule, now)
	}
}

// fireLocked queues one run of a schedule, unless the last is still open.
func (s *Server) fireLocked(sch *Schedule, origin string, now time.Time) {
	if t := s.findTaskLocked(sch.LastTask); t != nil && t.open() {
		s.emit(Event{Type: "schedule.skipped", Channel: sch.Channel, Schedule: sch.ID,
			Text: "the previous run is still " + t.Status})
		s.dirty = true
		return
	}
	t := &Task{ID: newID("t"), Channel: sch.Channel, Text: sch.Text, Status: TaskQueued, Created: now,
		Origin: origin, Fresh: true, Schedule: sch.ID, LimitMin: sch.LimitMin}
	sch.LastRun, sch.LastTask = &now, t.ID
	s.queueLocked(t)
}

// scheduledEndLocked applies a schedule's rules to one of its runs that
// ended: a retry with backoff, or a failure counted (and a pause at 3).
func (s *Server) scheduledEndLocked(t *Task) {
	sch, err := s.findScheduleLocked(t.Schedule)
	if err != nil {
		return
	}
	if t.Status == TaskDone {
		sch.Failures = 0
		return
	}
	if t.Note == noteStopped || t.Note == noteArchived || t.Note == noteDenied || t.Note == noteCancelled {
		return // Luiz ended it: not a failure, nothing to retry
	}
	if t.Attempt < sch.MaxRetries && !sch.Paused {
		n := t.Attempt + 1
		at := time.Now().Add(retryBackoff[min(n, len(retryBackoff))-1])
		text := fmt.Sprintf("Retry %d of a scheduled task. The last attempt failed: %s. "+
			"First check what it already did (commits, pushes, messages, files) and don't repeat any of it.\n\n%s",
			n, t.Note, sch.Text)
		r := &Task{ID: newID("t"), Channel: t.Channel, Text: text, Status: TaskQueued, Created: time.Now(),
			Origin: t.Origin, Fresh: true, Schedule: sch.ID, Attempt: n, RetryAt: &at, LimitMin: t.LimitMin}
		sch.LastTask = r.ID
		s.queueLocked(r)
		return
	}
	sch.Failures++
	if sch.Failures >= pauseAfter && !sch.Paused {
		sch.Paused = true
		sch.PausedWhy = fmt.Sprintf("failed %d times in a row; last: %s", sch.Failures, t.Note)
		s.emit(Event{Type: "schedule.paused", Channel: sch.Channel, Schedule: sch.ID, Text: sch.describe(s) + " — " + sch.PausedWhy})
	}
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
	for _, sch := range s.reg.Schedules {
		if sch.Paused || sch.On != kind+":"+t.Channel {
			continue
		}
		if ch, err := s.findChannelLocked(sch.Channel); err != nil || ch.Archived || ch.Pending {
			continue
		}
		s.fireLocked(sch, OriginEvent, time.Now())
	}
}

// taskEndedLocked runs after any task ends (finishLocked).
func (s *Server) taskEndedLocked(t *Task) {
	if t.Channel == "" {
		return
	}
	if t.Schedule != "" {
		s.scheduledEndLocked(t)
	}
	s.triggersLocked(t)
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
