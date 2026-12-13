package server

import (
	"errors"
	"time"

	"switchboard/internal/sshca"
)

const sshWait = "Attempt failed · waiting for SSH renewal"

func (s *Server) credentialError(machine string) error {
	if h, ok := s.cfg.Machines.(interface{ CredentialError(string) error }); ok && machine != "" {
		return h.CredentialError(machine)
	}
	return nil
}

// Only a definitely undelivered message may acquire a new once-key.
func (s *Server) failExpiredLocked(t *Task, machine string, err error) bool {
	var expired sshca.Expired
	if t == nil || !t.open() || t.DeliveryUncertain || (t.Run == "" && t.Schedule == "") || !errors.As(err, &expired) {
		return false
	}
	ch, err := s.findChannelLocked(t.Channel)
	if err != nil || ch.Machine != machine {
		return false
	}
	t.ErrorCode, t.SSHMachine, t.SSHAgent = expired.Code(), machine, ch.Agent
	s.finishLocked(t, TaskFailed, "", expired.Error())
	return true
}

func (r *Run) sshStep() *RunStep {
	if r != nil {
		for _, st := range r.Steps {
			if st.State == RSNeedsSSH {
				return st
			}
		}
	}
	return nil
}

func (p *Plan) heldSSH() string {
	if st := p.activeRun().sshStep(); st != nil {
		return st.Task
	}
	return p.SSHHold
}

// Called before evaluating timers, including on the first tick after restart.
// The replacement and hold transition are saved in the same registry update.
func (s *Server) resumeSSHLocked(p *Plan, now time.Time) bool {
	id := p.heldSSH()
	if id == "" {
		return false
	}
	// Advance the timer on its original cadence while blocked. No skipped
	// runs or failure events are created, even after a long restart.
	if tr := &p.Trigger; tr.Kind == TrigEvery && tr.NextRun != nil && !now.Before(*tr.NextRun) {
		every := tr.every()
		if every <= 0 {
			return true
		}
		at := now.Add(every - now.Sub(*tr.NextRun)%every)
		tr.NextRun = &at
		s.dirty = true
	}
	if p.Paused {
		return true
	}
	ch, err := s.findChannelLocked(p.Channel)
	t := s.findTaskLocked(id)
	if err != nil || ch.Pending || ch.Archived || t == nil || t.Channel != ch.ID {
		return true
	}
	if t.Status != TaskFailed || t.ErrorCode != "ssh_cert_expired" || t.DeliveryUncertain || t.SSHMachine == "" || ch.Machine != t.SSHMachine || ch.Agent != t.SSHAgent {
		return true
	}
	if s.credentialError(ch.Machine) != nil || !s.machineOnline(ch.Machine) {
		return true
	}
	run := p.activeRun()
	rs := run.sshStep()
	if rs != nil {
		if run.ID != t.Run || rs.Step != t.Step || rs.Machine != ch.Machine || rs.Request != "" || p.step(rs.Step) == nil || t.Plan != p.ID {
			return true
		}
		if ready, _ := p.stepReady(run, p.step(rs.Step)); !ready {
			return true
		}
	} else if p.LastTask != id || t.Schedule != p.ID || t.Run != "" {
		return true
	}
	next := s.copyAttemptLocked(p, t)
	if rs != nil {
		rs.State, rs.Task, rs.Result, rs.Machine = RSRunning, next.ID, "", ""
		s.runStatusLocked(p, run, RunRunning)
	} else {
		p.SSHHold = ""
	}
	s.planLogLocked(p, "resume", t.Run, t.Step, "SSH renewed. Resuming "+id+" as "+next.ID+".")
	if ca := s.cfg.SSH; ca != nil {
		_ = ca.RecordMachine("resumed", "scheduler", id, ch.Machine, "", "", "")
	}
	s.queueLocked(next)
	return true
}

// SkipSSH requires the failed attempt ID so a stale tap cannot skip a later step.
func (s *Server) SkipSSH(plan, task string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.findPlanLocked(plan)
	if err != nil {
		return err
	}
	if task == "" || p.heldSSH() != task {
		return errors.New("that attempt is no longer waiting for SSH")
	}
	if r := p.activeRun(); r != nil && r.sshStep() != nil {
		rs := r.sshStep()
		s.skipStepLocked(p, r, rs, "skipped by Luiz while waiting for SSH")
		s.planLogLocked(p, "skip", r.ID, rs.Step, rs.Result)
		s.advanceRunLocked(p, r)
	} else {
		p.SSHHold = ""
	}
	s.saveLocked()
	return nil
}
