package server

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"switchboard/internal/auth"
)

func (s *Server) projectTaskLocked(t *Task) {
	where, err := s.projectWhereLocked(t)
	if err != nil {
		s.rejectProjectTaskLocked(t, where, err.Error())
		return
	}
	a := t.ProjectJob.Action
	if t.ProjectJob.Parent != "" {
		if _, err := s.projectParentLocked(t, where); err != nil {
			s.rejectProjectTaskLocked(t, where, err.Error())
			return
		}
		if a.Tool != "read" && a.Tool != "remove" {
			s.rejectProjectTaskLocked(t, where, errProjectInput.Error())
			return
		}
	}
	rule, err := s.matchProjectRuleLocked(where, a)
	if err != nil {
		s.rejectProjectTaskWithRewriteLocked(t, where, err)
		return
	}
	if a.Tool == "go.test" || a.Tool == "go.build" {
		if s.projectGoRunning {
			return
		}
		s.projectGoRunning = true
		now := s.now()
		t.Status, t.Started = TaskRunning, &now
		s.emit(Event{Type: "task.status", Session: t.Session, Task: t.ID, Status: TaskRunning})
		s.launches.Go(func() { s.executeProjectGo(t, where, a, rule.ID) })
		return
	}
	root, err := s.openProjectWorkspaceLocked(t, where)
	if err != nil {
		s.rejectProjectTaskLocked(t, where, err.Error())
		return
	}
	defer root.Close()
	parent, base, err := openProjectParent(root, a.Target)
	if err != nil {
		s.rejectProjectTaskLocked(t, where, err.Error())
		return
	}
	defer parent.Close()
	switch a.Tool {
	case "read", "edit", "remove":
		data, version, err := readProjectFile(parent, base)
		if err != nil {
			s.rejectProjectTaskLocked(t, where, err.Error())
			return
		}
		if !exportableProjectFile(data) {
			s.rejectProjectTaskLocked(t, where, "the project file may contain protected or unsupported contents")
			return
		}
		if a.Tool == "remove" {
			s.holdProjectRemovalLocked(t, where, rule, version)
			return
		}
		if a.Tool == "read" {
			if t.ProjectJob.Parent != "" {
				if !s.executeRememberedProjectReadLocked(t, where, rule, version) {
					s.holdProjectReadLocked(t, where, rule, version)
				}
				return
			}
			if !s.allowProjectTaskLocked(t, where, rule) {
				return
			}
			s.finishLocked(t, TaskDone, string(data), "")
			return
		}
		before, content := t.ProjectJob.Before, t.ProjectJob.Content
		if len(before) == 0 || bytes.Count(data, before) != 1 || bytes.Equal(data, before) {
			s.rejectProjectTaskWithRewriteLocked(t, where, errEditFragment)
			return
		}
		updated := bytes.Replace(data, before, content, 1)
		if len(updated) > maxProjectFile || !exportableProjectFile(updated) {
			s.rejectProjectTaskLocked(t, where, "the edited file exceeds the limit or may contain protected contents")
			return
		}
		if s.allowProjectTaskLocked(t, where, rule) {
			err := verifyProjectParent(where.dir, a.Target, parent)
			if err == nil {
				err = replaceProjectFile(parent, base, updated, version)
			}
			s.finishProjectOperationLocked(t, "Edited "+a.Target+".", err)
		}
	case "write":
		if t.ProjectJob.Content == nil {
			s.rejectProjectTaskLocked(t, where, "the server restarted before the write; send a fresh project action")
			return
		}
		if s.allowProjectTaskLocked(t, where, rule) {
			err := verifyProjectParent(where.dir, a.Target, parent)
			if err == nil {
				err = createProjectFile(parent, base, t.ProjectJob.Content)
			}
			s.finishProjectOperationLocked(t, "Created "+a.Target+".", err)
		}
	}
}

func (s *Server) rejectProjectTaskWithRewriteLocked(t *Task, where projectLocation, cause error) {
	if err := s.auditProject(t.projectAudit(t.ID, where.project, "block", "", cause.Error())); err != nil {
		s.finishLocked(t, TaskFailed, "", err.Error())
		return
	}
	s.offerProjectReadLocked(t, where, cause)
	note := cause.Error()
	if t.pendingProjectRewrite() {
		note += ". A read-only rewrite is available."
	}
	s.finishLocked(t, TaskFailed, "", note)
}

func (s *Server) rejectProjectTaskLocked(t *Task, where projectLocation, reason string) {
	if err := s.auditProject(t.projectAudit(t.ID, where.project, "block", "", reason)); err != nil {
		reason = err.Error()
	}
	s.finishLocked(t, TaskFailed, "", reason)
}

func (s *Server) allowProjectTaskLocked(t *Task, where projectLocation, rule ProjectRule) bool {
	const reason = "exact project rule and verified boundary"
	if err := s.auditProject(t.projectAudit(t.ID, where.project, "allow", rule.ID, reason)); err != nil {
		s.finishLocked(t, TaskFailed, "", err.Error())
		return false
	}
	return true
}

func (s *Server) finishProjectOperationLocked(t *Task, reply string, err error) {
	if err != nil {
		s.finishLocked(t, TaskFailed, "", err.Error())
	} else {
		s.finishLocked(t, TaskDone, reply, "")
	}
}

func (s *Server) holdProjectRemovalLocked(t *Task, where projectLocation, rule ProjectRule, v fileVersion) {
	id := newProjectID("r")
	const reason = "removing a project file always requires owner approval"
	if err := s.auditProject(t.projectAudit(id, where.project, "ask", rule.ID, reason)); err != nil {
		s.finishLocked(t, TaskFailed, "", err.Error())
		return
	}
	a := t.ProjectJob.Action
	target := a.Target
	label := t.ProjectJob.Worker
	if t.Channel != "" {
		if ch, err := s.findChannelLocked(t.Channel); err == nil {
			label = "#" + ch.Name + " (" + label + ")"
		}
	}
	card := ActionRequest{
		ID: id, Kind: ActProjectPermission, Target: target, Label: label,
		Title: "Remove " + target + "?", Asked: s.now(), Why: reason,
		Advisory: &ActionRisk{Level: "unrated", Reason: "The automated risk check has no result."},
		Detail:   fmt.Sprintf("Project %s, worker %s. One file will be removed.", projectLabel(where.project), label),
	}
	s.projectApprovals[id] = &projectApproval{card: card, task: t, job: *t.ProjectJob, where: where, file: v, rule: rule.ID}
	t.Status, t.Started = TaskWaiting, &card.Asked
	s.emit(Event{Type: "task.status", Session: t.Session, Task: t.ID, Status: TaskWaiting})
	s.emit(Event{Type: "request.filed", Request: id, Status: ActProjectPermission, Text: card.Title})
	s.rateProjectRemovalLocked(id, target)
}

func projectLabel(path string) string {
	basename := filepath.Base(path)
	if projectPathChars.MatchString(basename) {
		return basename
	}
	return projectID(path)[:12]
}

func (s *Server) projectRequestValidLocked(p *projectApproval) error {
	t := p.task
	if t.Status != TaskWaiting || t.ProjectJob == nil || t.ProjectJob.Action != p.job.Action ||
		t.ProjectJob.Worker != p.job.Worker || t.ProjectJob.Actor != p.job.Actor || t.ProjectJob.Parent != p.job.Parent ||
		!s.now().Before(p.card.Asked.Add(projectPromptTTL)) {
		return errors.New("this project action request is stale")
	}
	where, err := s.projectWhereLocked(t)
	if err != nil || where != p.where {
		return errors.New("the worker or project changed while the request was waiting")
	}
	if t.ProjectJob.Parent != "" {
		_, err := s.projectParentLocked(t, where)
		return err
	}
	return nil
}

func (s *Server) answerProjectLocked(p *projectApproval, allow, voice bool, device string) (ActionRequest, error) {
	audit := p.task.projectAudit(p.card.ID, p.where.project, "deny", "", "owner denied this action")
	audit.Actor, audit.Device = "owner", device
	if voice {
		audit.Actor = "owner voice"
	}
	drop := func(err error) (ActionRequest, error) {
		audit.Decision, audit.Reason = "block", err.Error()
		if auditErr := s.auditProject(audit); auditErr != nil {
			return p.card, auditErr
		}
		s.finishProjectRequestLocked(p, "failed", err.Error())
		return p.card, err
	}
	if err := s.projectRequestValidLocked(p); err != nil {
		return drop(err)
	}
	if !allow {
		if err := s.auditProject(audit); err != nil {
			return p.card, err
		}
		s.finishProjectRequestLocked(p, "deny", "Luiz declined the project action.")
		return p.card, nil
	}
	rule, err := s.matchProjectRuleLocked(p.where, p.job.Action)
	if err != nil {
		return drop(err)
	}
	if rule.ID != p.rule {
		return drop(errors.New("the rule changed while the request was waiting"))
	}
	root, err := s.openProjectWorkspaceLocked(p.task, p.where)
	if err != nil {
		return drop(err)
	}
	defer root.Close()
	parent, base, err := openProjectParent(root, p.job.Action.Target)
	if err != nil {
		return drop(err)
	}
	defer parent.Close()
	_, current, err := readProjectFile(parent, base)
	if err != nil || !p.file.same(current) {
		return drop(errors.New("the file changed while the request was waiting; send a fresh action"))
	}
	audit.Decision, audit.Rule, audit.Reason = "approve", rule.ID, "owner approved this exact removal"
	if err := s.auditProject(audit); err != nil {
		return p.card, err
	}
	if p.job.Parent != "" {
		_, err = s.projectParentLocked(p.task, p.where)
	}
	if err == nil {
		err = verifyProjectParent(p.where.dir, p.job.Action.Target, parent)
	}
	if err == nil {
		err = removeProjectFile(parent, base, p.file)
	}
	if err != nil {
		audit.Decision, audit.Reason = "failed", "the approved file could not be safely removed"
		_ = s.auditProject(audit)
		s.finishProjectRequestLocked(p, "failed", err.Error())
		return p.card, err
	}
	s.finishProjectRequestLocked(p, "allow", "Removed "+p.card.Target+".")
	return p.card, nil
}

func (s *Server) finishProjectRequestLocked(p *projectApproval, verdict, message string) {
	delete(s.projectApprovals, p.card.ID)
	if p.task.open() {
		switch verdict {
		case "allow":
			s.finishLocked(p.task, TaskDone, message, "")
		default:
			s.finishLocked(p.task, TaskFailed, "", message)
		}
	}
	if verdict == "allow" && isProjectReview(p) {
		message = "Approved the project file read."
	}
	s.emit(Event{Type: "request.answered", Request: p.card.ID, Status: verdict, Text: message})
	s.saveLocked()
}

func (s *Server) expireProjectRequestsLocked() {
	for _, p := range s.projectApprovals {
		if err := s.projectRequestValidLocked(p); err != nil {
			if auditErr := s.auditProject(p.task.projectAudit(p.card.ID, p.where.project, "block", "", err.Error())); auditErr == nil {
				s.finishProjectRequestLocked(p, "failed", err.Error())
			}
		}
	}
}

func (s *Server) recoverProjectTasksLocked() {
	for _, t := range s.reg.Tasks {
		if t.ProjectScope != nil && t.open() {
			s.finishLocked(t, TaskLost, "", "The server restarted during the project task.")
		}
	}
	for _, t := range s.reg.Tasks {
		if t.ProjectJob == nil {
			continue
		}
		if t.ProjectJob.Parent != "" && t.open() {
			s.rejectProjectTaskLocked(t, projectLocation{}, "the parent project task ended when the server restarted")
			continue
		}
		switch t.Status {
		case TaskWaiting:
			t.Status, t.Started = TaskQueued, nil // consent must be obtained again
		case TaskRunning:
			s.finishLocked(t, TaskLost, "", "the server restarted while the project action was running; check its result before retrying")
		}
	}
}

func openVerifiedProject(path string) (*os.Root, error) {
	st, err := os.Lstat(path)
	if err != nil || !st.IsDir() {
		return nil, errors.New("the workspace could not be verified")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, errors.New("the workspace could not be opened")
	}
	now, err := root.Stat(".")
	if err != nil || !os.SameFile(st, now) {
		root.Close()
		return nil, errors.New("the workspace changed before it could be opened")
	}
	return root, nil
}

func (s *Server) projectActionForCaller(id string, c auth.Caller) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.projectJobForCallerLocked(id, c.Device, c.Role == auth.Owner)
}

func (s *Server) projectJobForCallerLocked(id, device string, owner bool) (Task, error) {
	t := s.findTaskLocked(id)
	if t == nil || t.ProjectJob == nil || (!owner && t.ProjectJob.Actor != device) {
		return Task{}, errors.New("no such project action")
	}
	return snapshotProjectTask(t), nil
}

func (s *Server) projectVoiceLocked(mainID, text string, explicit []string, batch bool) (Task, bool) {
	s.expireProjectRequestsLocked()
	if len(s.projectApprovals) == 0 {
		return Task{}, false
	}
	if !s.soleProjectVoiceRequestLocked() {
		return s.voiceResultLocked(mainID, text, "ambiguous", "Several requests are waiting. Select the request in Pending approvals.")
	}
	for id, p := range s.projectApprovals {
		if isProjectReview(p) {
			return s.voiceResultLocked(mainID, text, "pending", "Review the project file reads in Pending approvals.")
		}
		if len(explicit) == 3 && strings.EqualFold(explicit[2], id) && p.described {
			allow := strings.EqualFold(explicit[0], "approve")
			verdict, message := "deny", "Denied "+p.card.Title
			if allow {
				verdict, message = "allow", "Approved "+p.card.Title
			}
			if _, err := s.answerProjectLocked(p, allow, true, ""); err != nil {
				verdict, message = "failed", err.Error()
			}
			return s.voiceResultLocked(mainID, text, verdict, message)
		}
		p.described = true
		message := p.card.Title + " " + p.card.Detail + " " + p.card.Why + ". Select the request in Pending approvals."
		if !batch {
			message += " You can say approve request " + id + " or deny request " + id + "."
		}
		return s.voiceResultLocked(mainID, text, "pending", message)
	}
	return Task{}, false
}

func (s *Server) soleProjectVoiceRequestLocked() bool {
	if len(s.projectApprovals) != 1 || len(s.reg.Requests) != 0 {
		return false
	}
	for _, sess := range s.reg.Sessions {
		if sess.live() && (sess.PendingStart || sess.StopAsked != nil || len(sess.Permissions) != 0) {
			return false
		}
	}
	return true
}

func (s *Server) answerDescribedProjectVoice(id string, allow bool, owner auth.Caller) (ActionRequest, error) {
	if owner.Role != auth.Owner {
		return ActionRequest{}, errForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.projectApprovals[id]
	if p == nil || isProjectReview(p) || !s.soleProjectVoiceRequestLocked() {
		return ActionRequest{}, errors.New("select the specific pending request on screen")
	}
	return s.answerProjectLocked(p, allow, true, owner.Device)
}

func projectVoiceWords(text string) []string {
	fields := strings.Fields(strings.Trim(text, " \t\r\n.!?,…"))
	if len(fields) == 3 && strings.EqualFold(fields[1], "request") &&
		(strings.EqualFold(fields[0], "approve") || strings.EqualFold(fields[0], "deny")) {
		return fields
	}
	return nil
}

func (s *Server) dispatchStandaloneProjectJobsLocked(now time.Time) {
	for _, t := range s.reg.Tasks {
		if t.Channel != "" || t.Status != TaskQueued || t.RetryAt != nil && now.Before(*t.RetryAt) {
			continue
		}
		if sess, err := s.findLocked(t.Session); err == nil {
			if sess.PendingStart {
				continue
			}
			if t.ProjectJob != nil {
				s.projectTaskLocked(t)
			} else if t.Delegation == nil { // reviewed work is checked at structured delivery, after relay startup
				s.guardTextTaskLocked(t, sess)
			}
		}
	}
}

const ModeProject = "project"

func (s *Server) startProjectWorker(dir, name, machine string, caller auth.Caller) (Session, error) {
	if !isThisServer(machine) {
		return Session{}, errors.New("verified project workers require a local project")
	}
	project, err := s.configuredProject(dir)
	if err != nil {
		return Session{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if caller.Role == auth.Main && s.inChannelDirLocked("", project) {
		return Session{}, errors.New("that folder belongs to a channel; send the project action to the channel")
	}
	for _, prior := range s.reg.Sessions {
		if prior.live() && name != "" && prior.Name == name {
			return Session{}, fmt.Errorf("a live session is already named %q", name)
		}
	}
	now := s.now()
	sess := &Session{ID: newID("s"), Name: name, Agent: "project", Dir: project,
		Status: SessIdle, Mode: ModeProject, Created: now, Updated: now, ActiveAt: now,
		ModeNote: "Verified project actions; this worker has no terminal."}
	if caller.Role == auth.Main {
		sess.StartedBy = OriginMain
		if s.settingsLocked().MainStartsWorkers == StartAsk {
			sess.PendingStart = true
			sess.Status, sess.Prompt = SessWaiting, "start"
			sess.PromptTxt = "The main session wants to start a verified worker for " + projectLabel(project) + "."
		}
	}
	s.reg.Sessions = append(s.reg.Sessions, sess)
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		s.reg.Sessions = s.reg.Sessions[:len(s.reg.Sessions)-1]
		return Session{}, errors.New("the verified worker could not be registered")
	}
	if sess.PendingStart {
		s.emit(Event{Type: "session.prompt", Session: sess.ID, Status: "start", Text: sess.PromptTxt})
		s.emit(Event{Type: "session.status", Session: sess.ID, Status: SessWaiting})
	} else {
		s.started(sess)
	}
	s.saveLocked()
	return *sess, nil
}

// A known legacy Main turn can have text already pasted in its terminal.
// Retire it before the watcher or a reconnect can submit more input.
func (s *Server) quarantineLegacyMainLocked(sess *Session) bool {
	if !sess.live() || sess.Mode == ModeProject || s.isMainLocked(sess.ID) {
		return false
	}
	t := s.runningTaskLocked(sess.ID)
	if sess.restrictedMainWorker() && t == nil {
		return false
	}
	if t != nil && t.approvedMainAssignment() && t.Delegation.Session == sess.ID &&
		(t.Delegation.State == "submitting" || t.Delegation.State == "delivered") && s.channelIsolationErrorLocked(sess) == nil {
		return false
	}
	if sess.StartedBy != OriginMain && (t == nil || t.ProjectJob != nil || !s.mainDispatchedLocked(t)) {
		return false
	}
	if !s.machineOnline(sess.Machine) {
		s.markWaitingLocked(sess)
		return true
	}
	reason := guardedTextError().Error()
	if t != nil {
		_ = s.auditProject(t.projectAudit(t.ID, sess.Dir, "block", "", "unverified legacy worker delivery"))
	}
	s.killLocked(sess, TaskFailed, reason)
	return true
}

const legacyOriginUnknown = "legacy_origin_unknown"

func (s *Server) resendLegacyTask(id, session string, caller auth.Caller) (Task, error) {
	if caller.Role != auth.Owner {
		return Task{}, errForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prior := s.findTaskLocked(id)
	if prior == nil || prior.ErrorCode != legacyOriginUnknown || prior.Status != TaskFailed || prior.Origin != "" {
		return Task{}, errors.New("only a held message with an unknown legacy sender can be resent here")
	}
	if prior.ResentAs != "" {
		return Task{}, fmt.Errorf("the message was already resent as task %s", prior.ResentAs)
	}
	if session == "" {
		session = prior.Session
	}
	sess, err := s.findLocked(session)
	if err != nil || !sess.live() || sess.PendingStart || sess.Launching ||
		sess.Channel != "" || sess.StartedBy == OriginMain || sess.Mode == ModeProject ||
		s.cfg.Agents[sess.Agent] == nil || s.cfg.Agents[sess.Agent].IsMain() {
		return Task{}, errors.New("select a live direct owner worker with switchboard resend TASK WORKER")
	}
	t := &Task{ID: newID("t"), Session: sess.ID, Text: prior.Text, Origin: OriginLuiz,
		Status: TaskQueued, Created: s.now()}
	prior.ResentAs = t.ID
	s.reg.Tasks = append(s.reg.Tasks, t)
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		prior.ResentAs = ""
		s.reg.Tasks = s.reg.Tasks[:len(s.reg.Tasks)-1]
		return Task{}, errors.New("the owner resend could not be saved")
	}
	s.emit(Event{Type: "task.queued", Session: sess.ID, Task: t.ID, Status: t.Status, Text: t.Text})
	s.saveLocked()
	return *t, nil
}

func (t Task) projectSummary() string {
	if t.Status == TaskDone {
		return "Verified project action completed."
	}
	return t.Note
}

// The scoped result endpoint is the only Main API that exposes broker
// results. Shared task listings, events and model contexts use a summary.
func (t Task) sharedProjectTask() Task {
	t.ProjectScope = nil
	if t.ProjectJob != nil {
		t.Reply, t.Spoken, t.Final, t.Details = t.projectSummary(), "", "", ""
		t.ProjectJob = nil
	}
	return t
}

var errProjectRunning = errors.New("the isolated Go action is running; wait for its container to stop")

func (s *Server) cancelProjectJobLocked(t *Task, reason string) error {
	if t.Status == TaskRunning {
		return errProjectRunning
	}
	for _, p := range s.projectApprovals {
		if p.task == t {
			a := t.projectAudit(p.card.ID, p.where.project, "deny", p.rule, "owner cancelled the held action")
			a.Actor, a.Device = "owner", ""
			if err := s.auditProject(a); err != nil {
				return err
			}
			s.finishProjectRequestLocked(p, "deny", reason)
			return nil
		}
	}
	s.finishLocked(t, TaskFailed, "", reason)
	s.saveLocked()
	return nil
}

func (s *Server) canStopProjectJobsLocked(session string) error {
	for _, t := range s.reg.Tasks {
		if t.Session == session && t.ProjectJob != nil && t.Status == TaskRunning {
			return errProjectRunning
		}
	}
	return nil
}
