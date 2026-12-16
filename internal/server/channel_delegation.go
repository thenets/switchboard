package server

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
	"unicode"

	"switchboard/internal/agent"
)

const delegationPrefix = "delegate-"
const delegationConstraints = "Work only inside the channel workspace. No commits, branch changes, merges, pushes, network access or external actions. Report the result and any remaining steps. For bug fixes, identify the coverage gap, add a sanitized regression test and observe its predicted assertion fail before production edits. Keep the test and report the same command passing afterward, affected suite results and any unverified steps."

// The original turn remains in Task.Text for audit. Only this reviewed
// assignment reaches the relay. Replace snapshots instead of mutating them
// because API responses hold shallow copies of Task.
type ChannelDelegation struct {
	FallbackFrom   string     `json:"fallback_from,omitempty"`
	ReplaceSession string     `json:"replace_session,omitempty"`
	Generation     uint64     `json:"generation"`
	State          string     `json:"state"`
	Objective      string     `json:"objective"`
	Worker         string     `json:"worker"`
	Session        string     `json:"session,omitempty"`
	Workspace      string     `json:"workspace"`
	Branch         string     `json:"branch,omitempty"`
	Head           string     `json:"head,omitempty"`
	Dependency     string     `json:"dependency,omitempty"`
	PlanRevision   int        `json:"plan_revision,omitempty"`
	Expires        time.Time  `json:"expires"`
	ApprovedAt     *time.Time `json:"approved_at,omitempty"`
	ApprovedBy     string     `json:"approved_by,omitempty"`
}

func (t *Task) setDelegationState(state string) {
	d := *t.Delegation
	d.State = state
	t.Delegation = &d
}

func (d ChannelDelegation) prompt(id string) string {
	text := fmt.Sprintf("Assignment %s in %s\nObjective: %s\nConstraints: %s", id, d.Workspace, d.Objective, delegationConstraints)
	if d.Head != "" {
		text += "\nTarget: " + d.Branch + " at " + d.Head
	}
	if d.Dependency != "" {
		text += "\nPrerequisite: " + d.Dependency + " completed successfully."
	}
	return text + "\nStart your final answer with a plain paragraph of one or two short sentences for speech. Lead with the verified outcome and any important blocker. All prose is spoken. Use Markdown tables, lists and fenced code or logs for screen-only details."
}

func delegationCard(t *Task) ActionRequest {
	d := t.Delegation
	title, detail := "Send this assignment to "+d.Worker+"?", d.prompt(t.ID)
	if d.ReplaceSession != "" {
		title = "Close the idle session and ask a new restricted Codex worker?"
		detail = "Approval closes idle session " + d.ReplaceSession + " and starts a fresh worker without its conversation history.\n\n" + detail
	}
	if d.FallbackFrom != "" {
		if d.ReplaceSession == "" {
			title = "Send this assignment to restricted Codex?"
		}
		detail = "The channel uses " + agent.DisplayName(d.FallbackFrom) + ". This assignment uses local restricted Codex for workspace isolation. The channel keeps its configured harness.\n\n" + detail
	}
	if t.Origin == OriginMain && d.ReplaceSession == "" && d.FallbackFrom == "" {
		title = "Send Main’s assignment to restricted Codex?"
	}
	return ActionRequest{ID: delegationPrefix + t.ID, Channel: t.Channel, Target: t.ID, Kind: "channel.delegate", Label: d.Worker,
		Title: title, Detail: detail, Why: "Requested: " + t.Text, Asked: t.Created, Expires: &d.Expires}
}

func (s *Server) delegationCards() []ActionRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []ActionRequest
	for _, t := range s.reg.Tasks {
		if d := t.Delegation; d != nil && t.Status == TaskWaiting && d.State == "awaiting_approval" && s.now().Before(d.Expires) {
			out = append(out, delegationCard(t))
		}
	}
	return out
}

func (s *Server) supersedeLocked(t *Task, note string) {
	t.setDelegationState("superseded")
	s.emit(Event{Type: "request.dropped", Request: delegationPrefix + t.ID, Task: t.ID, Channel: t.Channel})
	s.finishLocked(t, TaskFailed, "", note)
}

// Record the actual checkout, not just the configured branch name.
func delegationTarget(ch *Channel) (branch, head string, err error) {
	if ch.Machine != "" {
		return "", "", errors.New("remote delegation is not isolated")
	}
	if ch.Branch == "" && !isGitRepo(ch.Dir) {
		return "", "", nil
	}
	out, err := git(ch.Dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", "", errors.New("could not verify the channel branch")
	}
	oid, err := git(ch.Dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", "", errors.New("could not verify the channel revision")
	}
	return strings.TrimSpace(out), strings.TrimSpace(oid), nil
}

func validAssignmentObjective(objective string) bool {
	return len(objective) <= 2400 && len(foldWords(objective)) >= 3 && !isChannelResponse(objective) &&
		strings.IndexFunc(objective, func(r rune) bool { return unicode.IsControl(r) && r != '\n' || unicode.Is(unicode.Cf, r) }) < 0
}

func (s *Server) proposeDelegationLocked(t *Task, objective, session, dependency string) error {
	ch, err := s.findChannelLocked(t.Channel)
	if err != nil || ch.Pending || ch.Archived {
		return errors.New("channel unavailable")
	}
	objective = strings.TrimSpace(objective)
	if !validAssignmentObjective(objective) {
		return errors.New("Please describe the work and its target in a complete instruction.")
	}
	sess, err := s.channelSessionExpectedLocked(ch.ID, session)
	if err != nil {
		return errors.New("The channel session changed. Please review the request again.")
	}
	worker := ch.Agent
	if sess != nil {
		worker = sess.Agent
	}
	fallbackFrom := ""
	if (ch.Agent == "claude" || ch.Agent == "opencode") && t.Origin == OriginMain &&
		t.Plan == "" && t.Run == "" && t.Step == "" && t.Schedule == "" && dependency == "" {
		if t.Continues != "" && (sess == nil || sess.ID != t.Continues || !sess.ChannelRestricted || sess.Agent != "codex") {
			return errors.New("Continuing this session requires Luiz to send the assignment directly. Use fresh to review a restricted Codex assignment without its conversation history.")
		}
		if !s.mainFallbackAvailableLocked(ch) {
			return errors.New("This assignment needs local restricted Codex in macOS host mode.")
		}
		if sess != nil && (sess.ChannelRestricted && sess.Agent != "codex" || !sess.ChannelRestricted && sess.Agent != ch.Agent) {
			return errors.New("The channel session changed. Please review the request again.")
		}
		fallbackFrom, worker = ch.Agent, "codex"
	}
	if worker != "codex" || ch.Machine != "" {
		return errors.New("This harness lacks verified isolation. Select local Codex for delegated work.")
	}
	source := worker
	if fallbackFrom != "" {
		source = fallbackFrom
	}
	replace := ""
	if sess != nil && (!sess.ChannelRestricted || t.Origin == OriginMain && (t.Fresh || s.wantsFreshLocked(t))) {
		if !s.canReplaceForDelegationLocked(ch, sess, source) {
			return errors.New("Start a new local Codex session in host mode to enable restricted assignments.")
		}
		replace = sess.ID
	}
	if t.Origin == OriginMain && (sess == nil || replace != "") {
		if err := s.mainRestrictedCodexLocked(); err != nil {
			return err
		}
	}
	branch, head, err := delegationTarget(ch)
	if err != nil {
		return err
	}
	d := &ChannelDelegation{FallbackFrom: fallbackFrom, ReplaceSession: replace, State: "awaiting_approval", Generation: ch.WorkGeneration, Objective: objective, Worker: worker, Workspace: ch.Dir, Session: session, Dependency: dependency,
		Branch: branch, Head: head, Expires: s.now().Add(10 * time.Minute)}
	if t.Plan != "" {
		p, err := s.findPlanLocked(t.Plan)
		if err != nil || p.Channel != ch.ID {
			return errors.New("Task unavailable")
		}
		d.PlanRevision = p.rev()
	}
	for _, other := range s.reg.Tasks {
		if other == t || other.Channel != t.Channel || other.Delegation == nil {
			continue
		}
		if other.DeliveryUncertain && !other.Resolved {
			return errors.New("Check the earlier assignment in the worker transcript and mark it resolved first.")
		}
		if strings.EqualFold(oneLine(other.Delegation.Objective), oneLine(objective)) && (other.open() || other.Status == TaskDone && other.Ended != nil && other.Ended.After(t.Created)) {
			return errors.New("That assignment is already pending or completed. Check its result before requesting more work.")
		}
	}
	t.Delegation = d
	t.Status = TaskWaiting
	t.Note = "Review this assignment in the channel before sending it to " + worker + "."
	if fallbackFrom != "" {
		t.Note = "Review the assignment in the channel before sending it to restricted Codex."
	}
	if replace != "" {
		t.Note = "Review the assignment on screen. Approving closes the idle session and starts a restricted Codex worker."
	}
	s.emit(Event{Type: "request.filed", Request: delegationPrefix + t.ID, Task: t.ID, Channel: t.Channel, Plan: t.Plan, Text: t.Note})
	s.emit(Event{Type: "task.status", Task: t.ID, Channel: t.Channel, Plan: t.Plan, Status: t.Status})
	if t.Conversation {
		s.emit(Event{Type: "voice.ack", Task: t.ID, Channel: t.Channel, Plan: t.Plan, Text: t.Note})
	}
	return nil
}

func (s *Server) mainFallbackAvailableLocked(ch *Channel) bool {
	return ch.Machine == "" && s.mainReviewEnabledLocked()
}

func (s *Server) canReplaceForDelegationLocked(ch *Channel, sess *Session, source string) bool {
	return runtime.GOOS == "darwin" && s.settingsLocked().Isolation == isolationHost && ch.Agent == source &&
		((!sess.ChannelRestricted && sess.Agent == source) || (sess.ChannelRestricted && sess.Agent == "codex")) && sess.Dir == ch.Dir && sess.Terminal != "" && sess.Machine == "" && sess.Container == "" &&
		!s.channelBusyLocked(ch.ID) && s.channelSessionIdleLocked(sess)
}

func (s *Server) delegationValidLocked(t *Task, verifyGit bool) error {
	d := t.Delegation
	if !s.now().Before(d.Expires) {
		return errors.New("Assignment expired. Review it again.")
	}
	if t.Origin == OriginMain && !s.mainReviewEnabledLocked() {
		return errChannelIsolation
	}
	if t.Channel == "" {
		return s.mainWorkerValidLocked(t, verifyGit)
	}
	ch, err := s.findChannelLocked(t.Channel)
	if err != nil || ch.Archived || ch.Pending || ch.Dir != d.Workspace || ch.Machine != "" || ch.WorkGeneration != d.Generation {
		return errors.New("The assignment target changed.")
	}
	source := d.Worker
	if d.FallbackFrom != "" {
		source = d.FallbackFrom
		if ch.Agent != source || !s.mainFallbackAvailableLocked(ch) {
			return errors.New("The configured harness or host isolation changed. Review the assignment again.")
		}
	}
	sess, err := s.channelSessionExpectedLocked(ch.ID, d.Session)
	if d.ReplaceSession != "" && d.Session == d.ReplaceSession {
		if err != nil || sess == nil || !s.canReplaceForDelegationLocked(ch, sess, source) {
			return errors.New("The idle session changed. Review the assignment again.")
		}
	} else if err != nil || sess != nil && (sess.Agent != d.Worker || sess.Dir != d.Workspace || !sess.ChannelRestricted) || sess == nil && ch.Agent != source {
		return errors.New("The channel session changed. Review the assignment again.")
	}
	if t.Plan != "" {
		p, err := s.findPlanLocked(t.Plan)
		if err != nil || p.Channel != t.Channel || p.rev() != d.PlanRevision || t.Run != "" && (p.Paused || p.activeRun() == nil || p.activeRun().ID != t.Run) {
			return errors.New("The Task changed. Review the assignment again.")
		}
	}
	if d.Dependency != "" {
		prior := s.taskLocked(d.Dependency)
		if prior == nil || prior.Channel != t.Channel || !prior.open() && prior.Status != TaskDone {
			return errors.New("Previous work did not complete successfully.")
		}
		if prior.Status == TaskDone && (d.ApprovedAt == nil || prior.Ended == nil || prior.Ended.After(*d.ApprovedAt)) {
			return errors.New("The worker finished. Check its result before requesting further work.")
		}
	}
	if verifyGit {
		if ch.CreatedBy == OriginMain {
			if dir, err := s.configuredProject(ch.Dir); err != nil || dir != ch.Dir {
				return errors.New("The configured project changed. Review the assignment again.")
			}
		}
		branch, head, err := delegationTarget(ch)
		if err != nil || branch != d.Branch || head != d.Head {
			return errors.New("The branch or revision changed. Review the assignment again.")
		}
	}
	return nil
}

func (s *Server) answerDelegation(id string, allow bool, device string) (ActionRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.taskLocked(id)
	if t == nil || t.Status != TaskWaiting || t.Delegation == nil || t.Delegation.State != "awaiting_approval" {
		return ActionRequest{}, errors.New("this assignment is no longer pending")
	}
	card := delegationCard(t)
	defer s.saveLocked()
	if !allow {
		s.supersedeLocked(t, "Assignment declined.")
		return card, nil
	}
	if err := s.delegationValidLocked(t, true); err != nil {
		s.supersedeLocked(t, err.Error())
		return card, err
	}
	d := *t.Delegation
	if t.Origin == OriginMain && t.Channel != "" && (d.ReplaceSession != "" || d.Session == "") {
		if err := s.mainRestrictedCodexLocked(); err != nil {
			s.supersedeLocked(t, err.Error())
			return card, err
		}
	}
	if d.ReplaceSession != "" {
		// Only this explicit card can retire the exact, still-idle legacy session.
		old := s.channelSessionLocked(t.Channel)
		if err := s.hostFor(old).Kill(old.Terminal); err != nil {
			s.supersedeLocked(t, "Could not close the idle session. Nothing was sent.")
			return card, err
		}
		s.endSession(old, SessExited, "", TaskFailed, "replaced by an approved restricted assignment")
		d.Session = ""
	}
	now := s.now()
	d.ApprovedAt, d.ApprovedBy, d.State = &now, device, "queued"
	t.Delegation = &d
	t.Assistant, t.Started, t.Status, t.Note = false, nil, TaskQueued, ""
	s.emit(Event{Type: "request.answered", Request: card.ID, Task: id, Channel: t.Channel, Status: "allow"})
	s.emit(Event{Type: "task.queued", Channel: t.Channel, Plan: t.Plan, Task: id, Status: t.Status, Text: d.Objective})
	return card, nil
}

func (s *Server) expireDelegationsLocked(now time.Time) {
	for _, t := range s.reg.Tasks {
		if d := t.Delegation; d != nil && t.open() && (d.State == "awaiting_approval" || d.State == "queued") {
			if err := s.delegationValidLocked(t, false); err != nil {
				s.supersedeLocked(t, err.Error())
			}
		}
	}
}

func (s *Server) validateDeliveryLocked(t *Task, sess *Session) bool {
	d := t.Delegation
	if d.State != "queued" || d.ApprovedAt == nil || d.Session != sess.ID || !sess.structured() || sess.Channel != t.Channel {
		s.supersedeLocked(t, "Missing authorization for this session.")
		return false
	}
	if err := s.delegationValidLocked(t, true); err != nil {
		s.supersedeLocked(t, err.Error())
		return false
	}
	if err := s.channelIsolationErrorLocked(sess); err != nil {
		s.supersedeLocked(t, err.Error())
		return false
	}
	return true
}
