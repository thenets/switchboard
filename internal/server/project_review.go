package server

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"switchboard/internal/auth"
)

const (
	ActProjectReview = "worker.permission.review"
	projectTaskTTL   = 30 * time.Minute
	maxProjectReview = 12
)

var errProjectReviewStale = errors.New("the review changed or expired; review the current actions before answering")

// A project scope is a real task in the registry. Only the same authenticated
// actor can submit actions to it. Grants and review snapshots live in memory.
type projectTaskScope struct {
	Actor    string    `json:"actor"`
	Boundary string    `json:"boundary"`
	Expires  time.Time `json:"expires"`
}

type ProjectTask struct {
	ID      string    `json:"id"`
	Worker  string    `json:"worker"`
	Status  string    `json:"status"`
	Expires time.Time `json:"expires"`
}

type ProjectReviewAction struct {
	ID     string `json:"id"`
	Tool   string `json:"tool"`
	Target string `json:"target"`
}

type ProjectReviewDecision struct {
	Members  []string `json:"members"`
	Remember string   `json:"remember,omitempty"`
}

type ProjectGrant struct {
	ID      string    `json:"id"`
	Task    string    `json:"task"`
	Worker  string    `json:"worker"`
	Project string    `json:"project"`
	Tool    string    `json:"tool"`
	Target  string    `json:"target"`
	Expires time.Time `json:"expires"`
}

type projectGrant struct {
	ProjectGrant
	where projectLocation
	rule  string
	file  fileVersion
}

func projectTaskSnapshot(t *Task) ProjectTask {
	return ProjectTask{ID: t.ID, Worker: t.Session, Status: t.Status, Expires: t.ProjectScope.Expires}
}

func (s *Server) openProjectTask(ref string, caller auth.Caller) (ProjectTask, error) {
	if caller.Role != auth.Owner && caller.Role != auth.Main || caller.Device == "" {
		return ProjectTask{}, errForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.messageTargetLocked(ref)
	if err != nil || sess.Mode != ModeProject || sess.Channel != "" || sess.PendingStart {
		return ProjectTask{}, errors.New("select an approved standalone verified project worker")
	}
	now := s.now()
	t := &Task{ID: newProjectID("t"), Session: sess.ID, Origin: OriginMain, Text: "Review project actions",
		Status: TaskWaiting, Created: now, Started: &now, MainTurn: caller.MainTurn, MainOp: caller.MainOp}
	if caller.Role == auth.Owner {
		t.Origin = OriginLuiz
	}
	where, err := s.projectWhereLocked(t)
	if err != nil {
		return ProjectTask{}, err
	}
	boundary := projectRewriteScope(where, projectDirectoryIdentity(where.dir))
	if boundary == "" {
		return ProjectTask{}, errors.New("the project workspace could not be verified")
	}
	t.ProjectScope = &projectTaskScope{Actor: caller.Device, Boundary: boundary, Expires: now.Add(projectTaskTTL)}
	if err := s.storeProjectTaskLocked(t); err != nil {
		return ProjectTask{}, err
	}
	s.emit(Event{Type: "task.status", Session: t.Session, Task: t.ID, Status: t.Status, Text: t.Text})
	s.saveLocked()
	return projectTaskSnapshot(t), nil
}

func (s *Server) queueScopedProjectJob(id, operation string, a ProjectAction, c auth.Caller) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	parent := s.findTaskLocked(id)
	if parent == nil || parent.ProjectScope == nil || parent.ProjectScope.Actor != c.Device ||
		!(c.Role == auth.Owner && parent.Origin == OriginLuiz || c.Role == auth.Main && parent.Origin == OriginMain) {
		return Task{}, errors.New("no such project task")
	}
	if len(operation) == 0 || len(operation) > 80 || !projectPathChars.MatchString(operation) ||
		!projectActionBodyValid(a) || a.Tool != "read" && a.Tool != "remove" {
		return Task{}, errors.New("use a unique operation ID and a read or remove action for this project task")
	}
	pending := 0
	for _, t := range s.reg.Tasks {
		if t.ProjectJob == nil || t.ProjectJob.Parent != id {
			continue
		}
		if t.ProjectJob.Operation == operation {
			if t.ProjectJob.Action != a {
				return Task{}, errors.New("this operation ID already identifies a different project action")
			}
			return snapshotProjectTask(t), nil
		}
		if t.open() {
			pending++
		}
	}
	if pending >= maxProjectReview {
		return Task{}, errors.New("answer the waiting project actions before adding more to this task")
	}
	return s.queueProjectJobLocked(parent.Session, false, a, c, id, operation)
}

func (s *Server) finishProjectTask(id string, caller auth.Caller) (ProjectTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.findTaskLocked(id)
	if t == nil || t.ProjectScope == nil || !(caller.Role == auth.Owner && t.Origin == OriginLuiz ||
		caller.Role == auth.Main && t.Origin == OriginMain) || t.ProjectScope.Actor != caller.Device {
		return ProjectTask{}, errors.New("no such project task")
	}
	if t.open() {
		s.closeProjectTaskLocked(t, TaskDone, "Project task finished.")
	}
	return projectTaskSnapshot(t), nil
}

func (s *Server) closeProjectTaskLocked(t *Task, status, note string) {
	s.finishLocked(t, status, "", note)
	for _, child := range s.reg.Tasks {
		if child.ProjectJob == nil || child.ProjectJob.Parent != t.ID || !child.open() {
			continue
		}
		if child.Status == TaskWaiting {
			continue // expire the held request with its own audit entry below
		}
		s.rejectProjectTaskLocked(child, projectLocation{}, "the parent project task ended")
	}
	s.expireProjectRequestsLocked()
	s.saveLocked()
}

func (s *Server) projectScopeValidLocked(parent *Task, where projectLocation) bool {
	if parent == nil || parent.ProjectScope == nil || parent.Status != TaskWaiting ||
		!s.now().Before(parent.ProjectScope.Expires) {
		return false
	}
	sess, err := s.findLocked(parent.Session)
	return err == nil && sess.live() && sess.Mode == ModeProject && sess.Channel == "" && !sess.PendingStart &&
		parent.ProjectScope.Boundary == projectRewriteScope(where, projectDirectoryIdentity(where.dir))
}

func (s *Server) projectParentLocked(t *Task, where projectLocation) (*Task, error) {
	parent := s.findTaskLocked(t.ProjectJob.Parent)
	if !s.projectScopeValidLocked(parent, where) || parent.Session != t.Session || parent.Origin != t.Origin ||
		parent.ProjectScope.Actor != t.ProjectJob.Actor {
		return nil, errors.New("the parent project task is unavailable or its workspace changed")
	}
	return parent, nil
}

func (s *Server) openProjectWorkspaceLocked(t *Task, where projectLocation) (*os.Root, error) {
	root, err := t.openProjectWorkspace(where)
	if err != nil || t.ProjectJob.Parent == "" {
		return root, err
	}
	parent, err := s.projectParentLocked(t, where)
	info, statErr := root.Stat(".")
	if err != nil || statErr != nil ||
		parent.ProjectScope.Boundary != projectRewriteScope(where, projectFileIdentity(info)) {
		root.Close()
		return nil, errors.New("the parent project task workspace changed before execution")
	}
	return root, nil
}

func (s *Server) expireProjectTasksLocked() {
	for _, t := range s.reg.Tasks {
		if t.ProjectScope == nil || !t.open() {
			continue
		}
		where, err := s.projectWhereLocked(t)
		if err != nil || !s.projectScopeValidLocked(t, where) {
			s.closeProjectTaskLocked(t, TaskFailed, "The project task expired or its worker became unavailable.")
		}
	}
}

func isProjectReview(p *projectApproval) bool {
	return p.job.Parent != "" && p.job.Action.Tool == "read"
}

func (s *Server) holdProjectReadLocked(t *Task, where projectLocation, rule ProjectRule, version fileVersion) {
	id := newProjectID("r")
	const reason = "This project task requests your approval to read the listed files."
	if err := s.auditProject(t.projectAudit(id, where.project, "ask", rule.ID, reason)); err != nil {
		s.finishLocked(t, TaskFailed, "", err.Error())
		return
	}
	now := s.now()
	card := ActionRequest{ID: id, Asked: now, Why: reason}
	s.projectApprovals[id] = &projectApproval{card: card, task: t, job: *t.ProjectJob, where: where, file: version, rule: rule.ID}
	t.Status, t.Started = TaskWaiting, &now
	s.emit(Event{Type: "task.status", Session: t.Session, Task: t.ID, Status: TaskWaiting})
	s.emit(Event{Type: "request.filed", Request: id, Status: ActProjectReview, Text: "A project file read needs owner approval."})
}

func (s *Server) projectReviewsLocked() map[string][]*projectApproval {
	byTask := make(map[string][]*projectApproval)
	for _, p := range s.projectApprovals {
		if isProjectReview(p) && s.projectRequestValidLocked(p) == nil {
			byTask[p.job.Parent] = append(byTask[p.job.Parent], p)
		}
	}
	out := make(map[string][]*projectApproval, len(byTask))
	for parent, group := range byTask {
		sort.Slice(group, func(i, j int) bool { return group[i].card.ID < group[j].card.ID })
		var ids []string
		for _, p := range group {
			ids = append(ids, p.card.ID)
		}
		out["review-"+projectID(parent+" "+strings.Join(ids, " "))] = group
	}
	return out
}

func (s *Server) projectReviewCardLocked(id string, group []*projectApproval) ActionRequest {
	first := group[0]
	parent := s.findTaskLocked(first.job.Parent)
	worker, _ := s.findLocked(parent.Session)
	r := ActionRequest{ID: id, Kind: ActProjectReview, Label: label(worker), Target: parent.ID,
		Title: fmt.Sprintf("Allow %d project file reads?", len(group)), Why: first.card.Why, Asked: first.card.Asked,
		Detail:  fmt.Sprintf("Project %s · Worker %s · Task %s", projectLabel(first.where.project), label(worker), parent.ID),
		Expires: &parent.ProjectScope.Expires}
	if len(group) == 1 {
		r.Title = "Allow this project file read?"
	}
	for _, p := range group {
		r.Members = append(r.Members, ProjectReviewAction{ID: p.card.ID, Tool: p.job.Action.Tool, Target: p.job.Action.Target})
		if p.card.Asked.Before(r.Asked) {
			r.Asked = p.card.Asked
		}
	}
	return r
}

func (s *Server) answerProjectReview(id string, in ProjectReviewDecision, allow bool, c auth.Caller) (ActionRequest, error) {
	if c.Role != auth.Owner {
		return ActionRequest{}, errForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	group := s.projectReviewsLocked()[id]
	if len(group) == 0 {
		return ActionRequest{}, errProjectReviewStale
	}
	r := s.projectReviewCardLocked(id, group)
	expected := make([]string, 0, len(group))
	for _, p := range group {
		expected = append(expected, p.card.ID)
	}
	if !slices.Equal(expected, in.Members) ||
		in.Remember != "" && (!allow || !slices.Contains(expected, in.Remember)) {
		return r, errProjectReviewStale
	}

	audits := make([]projectAudit, len(group))
	contents := make([]string, len(group))
	var stale error
	for i, p := range group {
		a := p.task.projectAudit(p.card.ID, p.where.project, "deny", p.rule, "owner denied the reviewed read")
		a.Actor, a.Device, a.Review = "owner", c.Device, r.ID
		if allow {
			if _, err := s.readReviewedProjectFileLocked(p); err != nil {
				stale = err
			}
			a.Decision, a.Reason = "approve", "owner approved the reviewed read"
			if in.Remember == p.card.ID {
				a.Reason = "owner approved and chose to remember the exact reviewed read"
			}
		}
		audits[i] = a
	}
	for _, a := range audits {
		if stale != nil {
			a.Decision, a.Reason = "block", stale.Error()
		}
		if err := s.auditProject(a); err != nil {
			return r, err
		}
	}

	// The audit may have taken time. Collect only freshly verified contents,
	// and release no read results if any reviewed action no longer matches.
	if allow && stale == nil {
		for i, p := range group {
			var err error
			contents[i], err = s.readReviewedProjectFileLocked(p)
			if err != nil {
				stale = err
				break
			}
		}
		if stale != nil {
			for _, a := range audits {
				a.Decision, a.Reason = "block", stale.Error()
				if err := s.auditProject(a); err != nil {
					return r, err
				}
			}
		}
	}
	for i, p := range group {
		switch {
		case stale != nil:
			s.finishProjectRequestLocked(p, "failed", stale.Error())
		case allow:
			if in.Remember == p.card.ID {
				s.rememberProjectReadLocked(p, *r.Expires)
			}
			s.finishProjectRequestLocked(p, "allow", contents[i])
		default:
			s.finishProjectRequestLocked(p, "deny", "Luiz declined the project read.")
		}
	}
	return r, stale
}

func (s *Server) readReviewedProjectFileLocked(p *projectApproval) (string, error) {
	if err := s.projectRequestValidLocked(p); err != nil {
		return "", err
	}
	return s.readProjectSnapshotLocked(p.task, p.where, p.rule, p.file)
}

func (s *Server) readProjectSnapshotLocked(t *Task, where projectLocation, ruleID string, snapshot fileVersion) (string, error) {
	action := t.ProjectJob.Action
	rule, err := s.matchProjectRuleLocked(where, action)
	if err != nil || rule.ID != ruleID {
		return "", errors.New("a standing rule changed; submit a fresh project action")
	}
	root, err := s.openProjectWorkspaceLocked(t, where)
	if err != nil {
		return "", err
	}
	defer root.Close()
	parent, base, err := openProjectParent(root, action.Target)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	data, current, err := readProjectFile(parent, base)
	if err != nil || !snapshot.same(current) || !exportableProjectFile(data) {
		return "", errors.New("a reviewed file changed; submit a fresh project action")
	}
	if err := verifyProjectParent(where.dir, action.Target, parent); err != nil {
		return "", err
	}
	if _, err := s.projectParentLocked(t, where); err != nil {
		return "", err
	}
	return string(data), nil
}

func projectGrantKey(task, target string) string {
	return task + " " + target
}

func (s *Server) rememberProjectReadLocked(p *projectApproval, expires time.Time) {
	a := p.job.Action
	key := projectGrantKey(p.job.Parent, a.Target)
	s.projectGrants[key] = projectGrant{ProjectGrant: ProjectGrant{ID: newProjectID("grant"), Task: p.job.Parent, Worker: p.job.Worker,
		Project: projectLabel(p.where.project), Tool: a.Tool, Target: a.Target, Expires: expires},
		where: p.where, rule: p.rule, file: p.file}
}

func (s *Server) executeRememberedProjectReadLocked(t *Task, where projectLocation, rule ProjectRule, v fileVersion) bool {
	key := projectGrantKey(t.ProjectJob.Parent, t.ProjectJob.Action.Target)
	g, ok := s.projectGrants[key]
	if !ok {
		return false
	}
	if g.where != where || g.Worker != t.ProjectJob.Worker || g.rule != rule.ID || !g.file.same(v) ||
		!s.now().Before(g.Expires) {
		delete(s.projectGrants, key)
		return false
	}
	a := t.projectAudit(t.ID, where.project, "approve.remembered", rule.ID, "the exact read was remembered for this task")
	a.Review = g.ID
	if err := s.auditProject(a); err != nil {
		s.finishLocked(t, TaskFailed, "", err.Error())
		return true
	}
	data, err := s.readProjectSnapshotLocked(t, where, rule.ID, g.file)
	if err != nil {
		delete(s.projectGrants, key)
		s.rejectProjectTaskLocked(t, where, err.Error())
		return true
	}
	s.finishLocked(t, TaskDone, data, "")
	return true
}

func (s *Server) ProjectGrants(c auth.Caller) ([]ProjectGrant, error) {
	if c.Role != auth.Owner {
		return nil, errForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Expiring a scope also invalidates all of its held requests.
	s.expireProjectTasksLocked()
	out := []ProjectGrant{}
	for id, g := range s.projectGrants {
		parent := s.findTaskLocked(g.Task)
		rule, err := s.matchProjectRuleLocked(g.where, ProjectAction{Tool: g.Tool, Target: g.Target})
		if !s.projectScopeValidLocked(parent, g.where) || err != nil || rule.ID != g.rule {
			delete(s.projectGrants, id)
			continue
		}
		out = append(out, g.ProjectGrant)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *Server) revokeProjectGrant(id string, c auth.Caller) error {
	if c.Role != auth.Owner {
		return errForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, g := range s.projectGrants {
		if g.ID != id {
			continue
		}
		err := s.auditProject(projectAudit{Request: id, Task: g.Task, Worker: g.Worker, Project: projectID(g.where.project),
			Tool: g.Tool, Rule: g.rule, Decision: "remember.revoke", Reason: "owner revoked the remembered permission",
			Actor: "owner", Device: c.Device})
		if err != nil {
			return err
		}
		delete(s.projectGrants, key)
		return nil
	}
	return errors.New("no such remembered project permission")
}
