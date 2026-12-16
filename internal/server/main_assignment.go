package server

import (
	"errors"
	"runtime"
	"strings"
	"time"
)

// Only a new direct request may create a review. Never turn queued legacy
// text, an automation or a bare acknowledgment into a worker instruction.
func (s *Server) mainReviewEnabledLocked() bool {
	return runtime.GOOS == "darwin" && s.cfg.ChannelAssistant != nil && s.structuredOnLocked() && s.settingsLocked().Isolation == isolationHost
}

func (s *Server) reviewMainChannelLocked(ch *Channel, t *Task) (bool, error) {
	if t.Origin != OriginMain || t.Plan != "" || t.Run != "" || t.Schedule != "" {
		return false, nil
	}
	if ch.Pending && (ch.Agent == "project" || known(ch.Agent)) {
		return true, errors.New("Ask Luiz to approve the channel in Pending approvals before sending an assignment")
	}
	if ch.Agent == "project" {
		return true, errors.New("This channel uses verified project actions. Use run_project_action, or ask Luiz to work directly in a coding harness")
	}
	if !known(ch.Agent) {
		return false, nil
	}
	if ch.Machine != "" {
		return true, errors.New("Main coding assignments require restricted Codex on the local Mac. " + brokerHint)
	}
	session := ""
	if sess := s.channelSessionLocked(ch.ID); sess != nil {
		session = sess.ID
	}
	if !s.mainReviewEnabledLocked() {
		if err := s.mainRestrictedCodexLocked(); err != nil {
			return true, err
		}
	}
	if err := s.proposeDelegationLocked(t, t.Text, session, ""); err != nil {
		return true, err
	}
	t.Assistant = true // a waiting review does not occupy the worker
	s.reg.Tasks = append(s.reg.Tasks, t)
	s.saveLocked()
	return true, nil
}

func (t *Task) approvedMainAssignment() bool {
	d := t.Delegation
	return t.Origin == OriginMain && t.Plan == "" && t.Schedule == "" && t.Run == "" && t.Step == "" && t.ProjectJob == nil &&
		d != nil && d.Worker == "codex" && d.ApprovedAt != nil && d.Objective == strings.TrimSpace(t.Text)
}

func (s *Server) proposeMainWorkerLocked(sess *Session, t *Task) error {
	objective := strings.TrimSpace(t.Text)
	if !validAssignmentObjective(objective) {
		return errors.New("Describe the work and its target in a complete instruction.")
	}
	for _, other := range s.reg.Tasks {
		if other.Session == sess.ID && (other.open() || other.DeliveryUncertain && !other.Resolved) {
			return errors.New("Check the previous worker assignment before sending another.")
		}
	}
	branch, head, err := delegationTarget(&Channel{Dir: sess.Dir})
	if err != nil {
		return err
	}
	t.Delegation = &ChannelDelegation{State: "awaiting_approval", Objective: objective, Worker: "codex", Session: sess.ID, Workspace: sess.Dir, Branch: branch, Head: head, Expires: s.now().Add(10 * time.Minute)}
	t.Status, t.Note = TaskWaiting, "Review this assignment in Pending approvals before sending it to restricted Codex."
	s.reg.Tasks = append(s.reg.Tasks, t)
	s.emit(Event{Type: "request.filed", Request: delegationPrefix + t.ID, Task: t.ID, Session: sess.ID, Text: t.Note})
	s.emit(Event{Type: "task.status", Task: t.ID, Session: sess.ID, Status: t.Status})
	s.saveLocked()
	return nil
}

func (s *Server) mainWorkerValidLocked(t *Task, verifyGit bool) error {
	d := t.Delegation
	sess, err := s.findLocked(t.Session)
	if err != nil || !sess.live() || !sess.restrictedMainWorker() || sess.ID != d.Session || sess.Dir != d.Workspace || !s.mainReviewEnabledLocked() || t.Origin != OriginMain || d.Worker != "codex" {
		return errors.New("The restricted worker changed. Review the assignment again.")
	}
	if verifyGit {
		if _, err := s.configuredProject(sess.Dir); err != nil {
			return err
		}
		branch, head, err := delegationTarget(&Channel{Dir: sess.Dir})
		if err != nil || branch != d.Branch || head != d.Head {
			return errors.New("The worker checkout changed. Review the assignment again.")
		}
	}
	return nil
}
