package server

// A plan's runs (TN-502): each starts from the plan's latest revision and
// keeps its own per-step state. Steps a run has finished lock for that run;
// the next run starts them all over.

import (
	"slices"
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
	RSWaiting  = "waiting"
	RSRedone   = "redone" // done, then sent back to be done again
	RSFailed   = "failed"
	RSSkipped  = "skipped" // its approval was declined, or one it depends on failed
	RSApproved = "approved"
)

// Run is one run of a plan.
type Run struct {
	ID      string     `json:"id"`
	N       int        `json:"n"`
	Status  string     `json:"status"`
	Origin  string     `json:"origin"` // luiz, main, schedule, event, channel
	Rev     int        `json:"rev"`    // the plan's revision when it started
	Started time.Time  `json:"started"`
	Ended   *time.Time `json:"ended,omitempty"`
	Note    string     `json:"note,omitempty"` // why it ended, when not done
	Steps   []*RunStep `json:"steps"`
	// Notes are the changes and words for the channel made while it ran,
	// in order; NotesSent is how many the channel has been given.
	Notes     []*RunNote `json:"notes,omitempty"`
	NotesSent int        `json:"notes_sent,omitempty"`
	// Session is the channel session the run's steps go to.
	Session string `json:"session,omitempty"`
}

// RunStep is one step's state in a run.
type RunStep struct {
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
		Text: text, Why: clip(oneLine(why), planWhyMax), Step: cur})
}

// planLogLocked adds a line to a plan's log.
func (s *Server) planLogLocked(p *Plan, kind, run, step, text string) {
	p.Log = append(p.Log, &PlanLog{Time: time.Now(), Kind: kind, Run: run, Step: step, Text: text})
	s.dirty = true
}
