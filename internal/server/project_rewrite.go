package server

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"switchboard/internal/auth"
)

const maxProjectRewrites = 2

var (
	errProjectQueue  = errors.New("the project action could not be queued")
	errProjectInput  = errors.New("unsupported action or protected input")
	errNoProjectRule = errors.New("there is no standing rule for this project, tool and target")
	errEditFragment  = errors.New("the edit must match exactly one fragment of the file")
)

// projectRewrite lives on the task even after its notice has been read. A
// rewrite offer never enters the queue. Only an explicit, authorized retry
// can add a child, and the child and parent link are saved together.
type projectRewrite struct {
	Owner   string         `json:"owner_device,omitempty"`
	Scope   string         `json:"scope,omitempty"`
	Attempt int            `json:"attempt"`
	Parent  string         `json:"parent,omitempty"`
	Next    string         `json:"next,omitempty"`
	Pattern *ProjectAction `json:"pattern,omitempty"`
	Input   string         `json:"input,omitempty"` // digest of the exact offered request, including any original edit/write text
}

func (s *Server) projectRewriteOwnerLocked(c auth.Caller) string {
	if c.Role == auth.Owner {
		return c.Device
	}
	if c.Role == auth.Main {
		sess, err := s.mainCallerLocked(c)
		turn := s.findTaskLocked(c.MainTurn)
		if err == nil && turn != nil && turn.Session == sess.ID && turn.Origin == OriginLuiz &&
			turn.MainClaimed && !turn.MainCompleted && turn.open() && turn.Status != TaskQueued {
			return turn.OwnerDevice
		}
	}
	return ""
}

func projectRewriteScope(where projectLocation, dir string) string {
	project := projectDirectoryIdentity(where.project)
	if project == "" || dir == "" {
		return ""
	}
	return projectID(where.project + "\x00" + project + "\x00" + where.dir + "\x00" + dir)
}

func projectRewriteTarget(tool, target string) bool {
	switch tool {
	case "read", "write", "edit", "remove":
	default:
		return false
	}
	if !validProjectTarget(tool, target) {
		return false
	}
	// Advice is deliberately narrower than the supported actions. Reject
	// policy and audit names, including case and punctuation variants, as
	// well as source files whose names suggest credentials or private state.
	for part := range strings.SplitSeq(target, "/") {
		name := strings.ToLower(strings.NewReplacer("-", "", "_", "", ".", "").Replace(part))
		for _, marker := range []string{"audit", "policy", "policies", "permission", "rule", "authjson", "registry", "machinesjson", "eventsjson", "knownhosts", "password", "secret", "credential", "token", "apikey"} {
			if strings.Contains(name, marker) {
				return false
			}
		}
	}
	return true
}

// Recognize one harmless spelling change. Cleaning, URL decoding and
// resolving links would make traversal or a different target look valid.
func (s *Server) relativeProjectRewriteLocked(where projectLocation, a ProjectAction) (ProjectAction, bool) {
	var target string
	switch {
	case strings.HasPrefix(a.Target, "./"):
		target = strings.TrimPrefix(a.Target, "./")
	case strings.HasPrefix(a.Target, where.dir+"/"):
		target = strings.TrimPrefix(a.Target, where.dir+"/")
	default:
		return ProjectAction{}, false
	}
	a.Target = target
	if !projectRewriteTarget(a.Tool, target) {
		return ProjectAction{}, false
	}
	if _, err := s.matchProjectRuleLocked(where, a); err != nil || !inspectProjectRewriteTarget(where, a.Tool, target) {
		return ProjectAction{}, false
	}
	return a, true
}

func inspectProjectRewriteTarget(where projectLocation, tool, target string) bool {
	root, err := openVerifiedProject(where.dir)
	if err != nil {
		return false
	}
	defer root.Close()
	parent, base, err := openProjectParent(root, target)
	if err != nil {
		return false
	}
	defer parent.Close()
	if tool == "write" {
		_, err := parent.Lstat(base)
		return errors.Is(err, fs.ErrNotExist)
	}
	data, _, err := readProjectFile(parent, base)
	return err == nil && exportableProjectFile(data)
}

func (rw *projectRewrite) offer(a ProjectAction) {
	rw.Input = projectDispatchKey("", a)
	a.Content, a.Before = "", ""
	rw.Pattern = &a
}

func (s *Server) offerProjectReadLocked(t *Task, where projectLocation, cause error) {
	rw := t.ProjectJob.Rewrite
	a := t.ProjectJob.Action
	if rw == nil || rw.Attempt >= maxProjectRewrites || a.Tool != "edit" ||
		(!errors.Is(cause, errNoProjectRule) && !errors.Is(cause, errEditFragment)) ||
		!projectRewriteTarget("read", a.Target) || rw.Scope != projectRewriteScope(where, projectDirectoryIdentity(where.dir)) {
		return
	}
	a.Tool = "read"
	if _, err := s.matchProjectRuleLocked(where, a); err == nil && inspectProjectRewriteTarget(where, a.Tool, a.Target) {
		rw.offer(a)
	}
}

func (s *Server) retryProjectJob(id string, a ProjectAction, c auth.Caller) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	owner := s.projectRewriteOwnerLocked(c)
	if owner == "" {
		return Task{}, errForbidden
	}
	prior := s.findTaskLocked(id)
	if prior == nil || prior.ProjectJob == nil || prior.ProjectJob.Rewrite == nil || prior.ProjectJob.Rewrite.Owner != owner ||
		(c.Role == auth.Main && (prior.Origin != OriginMain || prior.ProjectJob.Actor != c.Device)) {
		return Task{}, errForbidden
	}
	if c.Role == auth.Main && c.MainTurn == prior.MainTurn {
		return Task{}, errors.New("refer this rewrite to Luiz before submitting it in a new owner turn")
	}
	rw := prior.ProjectJob.Rewrite
	if prior.Status != TaskFailed || rw.Attempt >= maxProjectRewrites || rw.Pattern == nil {
		return Task{}, errors.New("this task has no project rewrite available")
	}
	if !projectActionBodyValid(a) || !projectRewriteTarget(a.Tool, a.Target) || rw.Input != projectDispatchKey("", a) {
		return Task{}, errors.New("use the offered tool and project-relative target with the original file text, if required")
	}
	if rw.Next != "" {
		if child := s.findTaskLocked(rw.Next); child != nil && child.ProjectJob != nil &&
			child.ProjectJob.Rewrite != nil && child.ProjectJob.Rewrite.Parent == prior.ID &&
			(c.Role == auth.Owner || child.ProjectJob.Actor == c.Device) {
			return snapshotProjectTask(child), nil
		}
		return Task{}, errors.New("this rewrite was already submitted; check its task " + rw.Next)
	}
	where, err := s.projectWhereLocked(prior)
	if err != nil || rw.Scope != projectRewriteScope(where, projectDirectoryIdentity(where.dir)) {
		return Task{}, errors.New("the worker or workspace changed since the project rewrite was offered")
	}
	origin := OriginMain
	if c.Role == auth.Owner {
		origin = OriginLuiz
	}
	t := &Task{ID: newProjectID("t"), Session: prior.Session, Channel: prior.Channel, Origin: origin,
		MainTurn: c.MainTurn, Status: TaskQueued, Created: s.now()}
	t.ProjectJob = &projectJob{Worker: prior.ProjectJob.Worker, Actor: c.Device,
		DispatchKey: projectDispatchKey(prior.ProjectJob.Worker, a),
		Rewrite:     &projectRewrite{Owner: owner, Scope: rw.Scope, Attempt: rw.Attempt + 1, Parent: prior.ID}}
	t.setProjectAction(a)
	rw.Next = t.ID
	if err := s.storeProjectTaskLocked(t); err != nil {
		rw.Next = ""
		return Task{}, err
	}
	s.emit(Event{Type: "task.queued", Channel: t.Channel, Session: t.Session, Task: t.ID, Status: t.Status, Text: t.Text})
	return snapshotProjectTask(t), nil
}

func (s *Server) serveProjectRewrite(w http.ResponseWriter, r *http.Request) {
	d := json.NewDecoder(r.Body)
	var input projectActionInput
	if err := d.Decode(&input); err != nil {
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			fail(w, http.StatusRequestEntityTooLarge, errTooLarge)
		} else {
			reply(w, nil, errProjectInput)
		}
		return
	}
	if d.Decode(new(json.RawMessage)) != io.EOF {
		reply(w, nil, errProjectInput)
		return
	}
	c := callerOf(r)
	if c.Role == auth.Main {
		c.MainTurn = r.Header.Get(mainTurnHeader)
		operation := r.Header.Get(mainOpHeader)
		if c.MainTurn == "" || operation == "" || len(operation) > 96 {
			fail(w, http.StatusForbidden, errForbidden)
			return
		}
	}
	t, err := s.retryProjectJob(r.PathValue("id"), ProjectAction(input), c)
	replyProjectAction(w, t, err)
}

func replyProjectAction(w http.ResponseWriter, task Task, err error) {
	switch {
	case errors.Is(err, errForbidden):
		fail(w, http.StatusForbidden, err)
	case errors.Is(err, errProjectQueue), errors.Is(err, errProjectAudit):
		fail(w, http.StatusServiceUnavailable, err)
	default:
		reply(w, task, err)
	}
}

func (t *Task) openProjectWorkspace(where projectLocation) (*os.Root, error) {
	root, err := openVerifiedProject(where.dir)
	if err != nil {
		return nil, err
	}
	if rw := t.ProjectJob.Rewrite; rw != nil && rw.Parent != "" {
		st, statErr := root.Stat(".")
		if statErr != nil || rw.Scope == "" || rw.Scope != projectRewriteScope(where, projectFileIdentity(st)) {
			root.Close()
			return nil, errors.New("the project rewrite workspace changed before execution")
		}
	}
	return root, nil
}

func (t *Task) setProjectAction(a ProjectAction) {
	t.ProjectJob.Content, t.ProjectJob.Before = []byte(a.Content), []byte(a.Before)
	a.Content, a.Before = "", ""
	t.ProjectJob.Action = a
	t.Text = a.Tool + " " + a.Target
}

func (t *Task) projectRewriteNote(note string) string {
	if rw := t.ProjectJob.Rewrite; rw != nil && rw.Attempt == maxProjectRewrites {
		return "Two project action rewrites failed. Luiz needs to review this task. " + note
	}
	return note
}

func (t *Task) pendingProjectRewrite() bool {
	if t.ProjectJob == nil || t.ProjectJob.Rewrite == nil {
		return false
	}
	rw := t.ProjectJob.Rewrite
	return rw.Next == "" && rw.Pattern != nil
}

func snapshotProjectTask(t *Task) Task {
	out := *t
	job := *t.ProjectJob
	if job.Rewrite != nil {
		rw := *job.Rewrite
		// All callers already have a scoped task. The internal owner, scope
		// and input digest are meaningful to the server only.
		rw.Owner, rw.Scope, rw.Input = "", "", ""
		job.Rewrite = &rw
	}
	out.ProjectJob = &job
	return out
}

func (s *Server) blockForRelativeProjectRewriteLocked(t *Task, where projectLocation, a ProjectAction) (Task, error) {
	const reason = "the action needs an exact project-relative path"
	t.ProjectJob.Action = ProjectAction{Tool: a.Tool, Target: a.Target}
	if err := s.auditProject(t.projectAudit(t.ID, where.project, "block", "", reason)); err != nil {
		return Task{}, err
	}
	t.ProjectJob.Rewrite.offer(a)
	t.Text = a.Tool + " (project path rejected)"
	t.Status, t.Note = TaskFailed, reason+". A typed rewrite is available."
	now := s.now()
	t.Ended = &now
	if err := s.storeProjectTaskLocked(t); err != nil {
		return Task{}, err
	}
	s.finishLocked(t, t.Status, "", t.Note)
	s.saveLocked()
	return snapshotProjectTask(t), nil
}

func (s *Server) storeProjectTaskLocked(t *Task) error {
	s.reg.Tasks = append(s.reg.Tasks, t)
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		s.reg.Tasks = s.reg.Tasks[:len(s.reg.Tasks)-1]
		return errProjectQueue
	}
	return nil
}

// Verify the current directory entry as well as the configured path. The
// same worker and path can refer to a replacement checkout after reconnect.
func projectDirectoryIdentity(path string) string {
	if path == "" {
		return ""
	}
	st, err := os.Lstat(path)
	if err != nil || !st.IsDir() {
		return ""
	}
	return projectFileIdentity(st)
}
