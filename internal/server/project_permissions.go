package server

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/fsutil"
	"switchboard/internal/redact"
)

const (
	ActProjectPermission = "worker.permission"
	projectPromptTTL     = 10 * time.Minute
	brokerHint           = "Use a local worker or channel with the project harness for verified actions, or ask Luiz to work directly in the coding harness."
)

var errProjectAudit = errors.New("the permission audit could not be saved; the action is held")

// ProjectAction is a single operation with no shell, options, network address,
// credentials, or environment supplied by the caller.
type ProjectAction struct {
	Tool    string `json:"tool"`
	Target  string `json:"target"`
	Content string `json:"content,omitempty"`
	Before  string `json:"before,omitempty"`
}

type projectActionInput ProjectAction

func (a *projectActionInput) UnmarshalJSON(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if first, err := d.Token(); err != nil || first != json.Delim('{') {
		return errProjectInput
	}
	fields := map[string]*string{"tool": &a.Tool, "target": &a.Target, "content": &a.Content, "before": &a.Before}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] == nil {
			return errProjectInput
		}
		var value *string
		if d.Decode(&value) != nil || value == nil {
			return errProjectInput
		}
		*fields[name] = *value
		delete(fields, name)
	}
	if _, err := d.Token(); err != nil {
		return errProjectInput
	}
	return nil
}

type ProjectRule struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	Tool    string `json:"tool"`
	Target  string `json:"target"`
}

type projectJob struct {
	Action      ProjectAction   `json:"action"`
	Worker      string          `json:"worker"`
	Actor       string          `json:"actor,omitempty"`
	Parent      string          `json:"parent,omitempty"`
	Operation   string          `json:"operation,omitempty"`
	DispatchKey string          `json:"dispatch_key,omitempty"`
	Rewrite     *projectRewrite `json:"rewrite,omitempty"`
	Content     []byte          `json:"-"`
	Before      []byte          `json:"-"`
}

type projectApproval struct {
	card      ActionRequest
	task      *Task
	job       projectJob
	where     projectLocation
	file      fileVersion
	rule      string
	described bool
}

type projectLocation struct{ project, dir string }

type projectAudit struct {
	Time     time.Time `json:"time"`
	Request  string    `json:"request"`
	Parent   string    `json:"parent,omitempty"`
	Review   string    `json:"review,omitempty"`
	Worker   string    `json:"worker,omitempty"`
	Project  string    `json:"project,omitempty"`
	Task     string    `json:"task,omitempty"`
	Decision string    `json:"decision"`
	Tool     string    `json:"tool,omitempty"`
	Rule     string    `json:"rule,omitempty"`
	Reason   string    `json:"reason"`
	Actor    string    `json:"actor"`
	Device   string    `json:"device,omitempty"`
}

func (s *Server) permissionDir() string { return filepath.Join(s.cfg.StateDir, "project-permissions") }

func (s *Server) auditProject(a projectAudit) error {
	a.Time = s.now().UTC()
	data, err := json.Marshal(a)
	if err == nil {
		file := a.Time.Format("20060102T150405.000000000Z") + "-" + newProjectID("a") + ".json"
		err = fsutil.WriteFileAtomic(filepath.Join(s.permissionDir(), "audit", file), append(data, '\n'))
	}
	if err == nil {
		// WriteFileAtomic syncs the audit directory itself. Sync the new
		// directory entries up to StateDir on the first recorded decision.
		for _, dir := range []string{s.permissionDir(), s.cfg.StateDir} {
			var d *os.File
			d, err = os.Open(dir)
			if err == nil {
				err = d.Sync()
				_ = d.Close()
			}
			if err != nil {
				break
			}
		}
	}
	if err != nil {
		return errProjectAudit
	}
	return nil
}

func newProjectID(prefix string) string { return prefix + "-" + strings.ToLower(rand.Text()) }

func projectID(path string) string {
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:])
}

func projectTool(tool string) string {
	switch tool {
	case "read", "write", "edit", "remove", "go.test", "go.build":
		return tool
	default:
		return ""
	}
}

var projectPathChars = regexp.MustCompile(`^[A-Za-z0-9_./-]{1,200}$`)

func protectedProjectName(part string) bool {
	part = strings.ToLower(part)
	if strings.HasPrefix(part, ".") {
		return true
	}
	switch part {
	case "auth.json", "registry.json", "machines.json", "project-permissions", "permissions.json",
		"events.jsonl", "known_hosts", "id_rsa", "id_ed25519":
		return true
	}
	ext := filepath.Ext(part)
	switch ext {
	case ".go", ".swift", ".rs", ".ts", ".js", ".jsx", ".tsx", ".py", ".java", ".c", ".cpp", ".h":
		// Source names can describe credentials without storing their values.
	default:
		for _, name := range []string{"password", "secret", "credential", "token", "api-key", "api_key", "apikey"} {
			if strings.Contains(part, name) {
				return true
			}
		}
	}
	for _, suffix := range []string{".key", ".pem", ".p12", ".pfx", ".kdbx", ".socket", ".sock", ".env"} {
		if strings.HasSuffix(part, suffix) {
			return true
		}
	}
	return false
}

func validProjectTarget(tool, target string) bool {
	if target == "." {
		return tool == "go.test" || tool == "go.build"
	}
	if !projectPathChars.MatchString(target) || !filepath.IsLocal(target) ||
		filepath.ToSlash(filepath.Clean(target)) != target || redact.String(target) != target {
		return false
	}
	for part := range strings.SplitSeq(target, "/") {
		if protectedProjectName(part) {
			return false
		}
	}
	return true
}

func sameOrBelow(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

// existsWithin compares existing ancestor identities as well as paths.
// An alternate case or a mount alias can name the same directory.
func existsWithin(parent, child string) bool {
	if sameOrBelow(parent, child) {
		return true
	}
	want, err := os.Stat(parent)
	if err != nil {
		return false
	}
	for p := child; ; p = filepath.Dir(p) {
		if found, err := os.Stat(p); err == nil && os.SameFile(want, found) {
			return true
		}
		if p == filepath.Dir(p) {
			return false
		}
	}
}

// configuredProject accepts one actual project under an owner-configured root.
// It rejects symlink aliases and overlaps with server state and sign-in files.
func (s *Server) configuredProject(path string) (string, error) {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.Base(path), ".") {
		return "", errors.New("select a configured local project folder")
	}
	for _, root := range s.cfg.folderRoots() {
		root, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		// Configured roots may themselves contain macOS path aliases.
		dir, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil || dir != root {
			continue
		}
		path = filepath.Join(root, filepath.Base(path))
		if err := s.checkProjectPath(path); err != nil {
			return "", err
		}
		return path, nil
	}
	return "", errors.New("select a configured local project folder")
}

func (s *Server) checkProjectPath(path string) error {
	st, err := os.Lstat(path)
	if err != nil || !st.IsDir() {
		return errors.New("the project directory is missing, inaccessible or symlinked")
	}
	if s.projectOverlapsProtected(path) {
		return errors.New("the project overlaps protected server state")
	}
	return nil
}

func (s *Server) projectOverlapsProtected(path string) bool {
	for _, protected := range []string{s.cfg.StateDir, s.cfg.ConfigDir, s.cfg.MainKeyFile} {
		if protected == "" {
			continue
		}
		if real, err := filepath.EvalSymlinks(protected); err == nil {
			protected = real
		}
		if existsWithin(path, protected) || existsWithin(protected, path) {
			return true
		}
	}
	return false
}

func (s *Server) projectRulesLocked() ([]ProjectRule, error) {
	raw, err := os.ReadFile(filepath.Join(s.permissionDir(), "rules.json"))
	rules := []ProjectRule{}
	if errors.Is(err, os.ErrNotExist) {
		return rules, nil
	}
	if err != nil || json.Unmarshal(raw, &rules) != nil || rules == nil {
		return nil, errors.New("the project rules could not be loaded")
	}
	return rules, nil
}

func (s *Server) ProjectRules(c auth.Caller) ([]ProjectRule, error) {
	if c.Role != auth.Owner {
		return nil, errForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.projectRulesLocked()
}

func (s *Server) SetProjectRule(in ProjectRule, revoke bool, c auth.Caller) (ProjectRule, error) {
	if c.Role != auth.Owner {
		return ProjectRule{}, errForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rules, err := s.projectRulesLocked()
	if err != nil {
		return ProjectRule{}, err
	}
	change := "rule.add"
	if revoke {
		i := slices.IndexFunc(rules, func(r ProjectRule) bool { return r.ID == in.ID })
		if i == -1 {
			return ProjectRule{}, errors.New("no such project rule")
		}
		in, rules = rules[i], slices.Delete(rules, i, i+1)
		change = "rule.revoke"
	} else {
		in.Project, err = s.configuredProject(in.Project)
		if err != nil {
			return ProjectRule{}, err
		}
		if projectTool(in.Tool) == "" || !validProjectTarget(in.Tool, in.Target) {
			return ProjectRule{}, errors.New("use a supported tool and an exact, unprotected project-relative target")
		}
		for _, r := range rules {
			if r.Project == in.Project && r.Tool == in.Tool && r.Target == in.Target {
				return r, nil
			}
		}
		in.ID = newProjectID("rule")
		rules = append(rules, in)
	}
	audit := projectAudit{Request: newID("p"), Project: projectID(in.Project), Decision: change, Tool: in.Tool,
		Rule: in.ID, Reason: "owner changed a standing rule", Actor: "owner", Device: c.Device}
	if err := s.auditProject(audit); err != nil {
		return ProjectRule{}, err
	}
	data, err := json.Marshal(rules)
	if err == nil {
		err = fsutil.WriteFileAtomic(filepath.Join(s.permissionDir(), "rules.json"), data)
	}
	if err != nil {
		audit.Decision, audit.Reason = "rule.error", "standing rule could not be saved"
		_ = s.auditProject(audit)
		return ProjectRule{}, errors.New("the project rule could not be saved")
	}
	if revoke {
		for id, grant := range s.projectGrants {
			if grant.rule == in.ID {
				delete(s.projectGrants, id)
			}
		}
	}
	return in, nil
}

func (s *Server) matchProjectRuleLocked(where projectLocation, a ProjectAction) (ProjectRule, error) {
	if projectTool(a.Tool) == "" || !validProjectTarget(a.Tool, a.Target) {
		return ProjectRule{}, errors.New("the action has no supported boundary or targets protected material")
	}
	rules, err := s.projectRulesLocked()
	if err != nil {
		return ProjectRule{}, err
	}
	for _, r := range rules {
		if r.Project == where.project && r.Tool == a.Tool && r.Target == a.Target {
			return r, nil
		}
	}
	return ProjectRule{}, errNoProjectRule
}

func (s *Server) projectWhereLocked(t *Task) (projectLocation, error) {
	var project, dir, machine string
	if t.Channel != "" {
		ch, err := s.findChannelLocked(t.Channel)
		if err != nil || ch.Archived {
			return projectLocation{}, errors.New("the channel is unavailable")
		}
		project, dir, machine = ch.Repo, ch.Dir, ch.Machine
	} else {
		sess, err := s.findLocked(t.Session)
		if err != nil || !sess.live() || sess.Launching || sess.Mode != ModeProject &&
			(s.cfg.Agents[sess.Agent] == nil || s.cfg.Agents[sess.Agent].IsMain()) {
			return projectLocation{}, errors.New("the worker is unavailable")
		}
		project, dir, machine = sess.Dir, sess.Dir, sess.Machine
	}
	if machine != "" {
		return projectLocation{}, errors.New("the remote machine has no verified project action boundary")
	}
	project, err := s.configuredProject(project)
	if err != nil {
		return projectLocation{}, err
	}
	if filepath.Clean(dir) != filepath.Clean(project) {
		// A channel may work in its server-created clone. Its root can
		// have a host path alias, but the clone cannot be a symlink.
		parent, err := filepath.EvalSymlinks(filepath.Dir(dir))
		if err != nil {
			return projectLocation{}, errors.New("the project workspace is unavailable")
		}
		dir = filepath.Join(parent, filepath.Base(dir))
		if dir != project {
			clones, err := filepath.EvalSymlinks(s.cfg.channelsDir())
			if t.Channel == "" || err != nil || filepath.Dir(dir) != clones {
				return projectLocation{}, errors.New("the channel workspace is outside its verified project boundary")
			}
		}
	}
	if err := s.checkProjectPath(dir); err != nil {
		return projectLocation{}, err
	}
	where := projectLocation{project, dir}
	if t.ProjectJob != nil && t.ProjectJob.Rewrite != nil {
		rw := t.ProjectJob.Rewrite
		if rw.Parent != "" && (rw.Scope == "" || rw.Scope != projectRewriteScope(where, projectDirectoryIdentity(where.dir))) {
			return projectLocation{}, errors.New("the project rewrite workspace changed before execution")
		}
	}
	return where, nil
}

func (s *Server) queueProjectJob(ref string, channel bool, a ProjectAction, c auth.Caller) (Task, error) {
	if c.Role != auth.Main && c.Role != auth.Owner {
		return Task{}, errForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.queueProjectJobLocked(ref, channel, a, c, "", "")
}

func (s *Server) queueProjectJobLocked(ref string, channel bool, a ProjectAction, c auth.Caller, parent, operation string) (Task, error) {
	t := &Task{ID: newProjectID("t"), Origin: OriginMain, Status: TaskQueued, Created: s.now(), MainTurn: c.MainTurn, MainOp: c.MainOp}
	if c.Role == auth.Owner {
		t.Origin = OriginLuiz
	}
	worker := ""
	if channel {
		ch, err := s.findChannelLocked(ref)
		if err != nil || ch.Archived {
			return Task{}, errors.New("the channel is unavailable")
		}
		t.Channel, worker = ch.ID, ch.ID
	} else {
		sess, err := s.messageTargetLocked(ref)
		if err != nil {
			return Task{}, err
		}
		if sess.Channel != "" {
			return Task{}, errors.New("send the project action to the channel")
		}
		t.Session, worker = sess.ID, sess.ID
	}
	t.ProjectJob = &projectJob{Worker: worker, Actor: c.Device, Parent: parent, Operation: operation}
	blockInput := func() (Task, error) {
		if err := s.auditProject(t.projectAudit(t.ID, "", "block", "", errProjectInput.Error())); err != nil {
			return Task{}, err
		}
		return Task{}, errProjectInput
	}
	if !projectActionBodyValid(a) {
		return blockInput()
	}
	if c.MainTurn != "" && parent == "" {
		// Names and IDs reach the same destination. Key the stored intent
		// after destination resolution, including all arguments.
		t.ProjectJob.DispatchKey = projectDispatchKey(worker, a)
		for _, prior := range s.reg.Tasks {
			if prior.MainTurn == c.MainTurn && prior.ProjectJob != nil &&
				prior.ProjectJob.Actor == c.Device && prior.ProjectJob.DispatchKey == t.ProjectJob.DispatchKey {
				return snapshotProjectTask(prior), nil
			}
		}
	}
	where, err := s.projectWhereLocked(t)
	targetOK := validProjectTarget(a.Tool, a.Target)
	if !targetOK && err != nil {
		return blockInput()
	}
	if err != nil {
		t.ProjectJob.Action.Tool = a.Tool
		if auditErr := s.auditProject(t.projectAudit(t.ID, "", "block", "", err.Error())); auditErr != nil {
			return Task{}, auditErr
		}
		return Task{}, fmt.Errorf("%w. %s", err, brokerHint)
	}
	if parent != "" {
		if _, err := s.projectParentLocked(t, where); err != nil {
			return Task{}, err
		}
	}
	if owner := s.projectRewriteOwnerLocked(c); owner != "" && parent == "" {
		if scope := projectRewriteScope(where, projectDirectoryIdentity(where.dir)); scope != "" {
			t.ProjectJob.Rewrite = &projectRewrite{Owner: owner, Scope: scope}
		}
	}
	if !targetOK {
		if t.ProjectJob.Rewrite != nil {
			if candidate, ok := s.relativeProjectRewriteLocked(where, a); ok {
				return s.blockForRelativeProjectRewriteLocked(t, where, candidate)
			}
		}
		return blockInput()
	}
	// The broker keeps source text in memory. It cannot be replayed after
	// a restart and never goes into registry JSON, prompts or the audit.
	t.setProjectAction(a)
	if err := s.storeProjectTaskLocked(t); err != nil {
		return Task{}, err
	}
	s.emit(Event{Type: "task.queued", Channel: t.Channel, Session: t.Session, Task: t.ID, Status: t.Status, Text: t.Text})
	return snapshotProjectTask(t), nil
}

func projectActionBodyValid(a ProjectAction) bool {
	return projectTool(a.Tool) != "" && len(a.Content) <= maxProjectFile && len(a.Before) <= 8<<10 &&
		(a.Tool == "write" || a.Tool == "edit" || a.Content == "") && (a.Tool == "edit") == (a.Before != "") &&
		exportableProjectFile([]byte(a.Content)) && exportableProjectFile([]byte(a.Before))
}

func projectDispatchKey(worker string, a ProjectAction) string {
	// This struct contains only strings. Marshaling cannot fail.
	identity, _ := json.Marshal(struct {
		Worker string
		Action ProjectAction
	}{worker, a})
	sum := sha256.Sum256(identity)
	return hex.EncodeToString(sum[:])
}

func (t *Task) projectAudit(id, project, verdict, rule, reason string) projectAudit {
	a := projectAudit{Request: id, Worker: t.Session, Task: t.ID, Decision: verdict,
		Rule: rule, Reason: reason, Actor: t.Origin}
	if t.Channel != "" {
		a.Worker = t.Channel
	}
	if project != "" {
		a.Project = projectID(project)
	}
	if t.ProjectJob != nil {
		a.Device = t.ProjectJob.Actor
		a.Tool = t.ProjectJob.Action.Tool
		a.Parent = t.ProjectJob.Parent
	}
	return a
}

func (s *Server) blockWorkerTaskLocked(t *Task, reason string) {
	project := ""
	if ch, err := s.findChannelLocked(t.Channel); t.Channel != "" && err == nil {
		project = ch.Repo
	} else if sess, err := s.findLocked(t.Session); t.Session != "" && err == nil {
		project = sess.Dir
	}
	auditReason := reason
	if t.ErrorCode == legacyOriginUnknown {
		auditReason = "legacy message sender was not recorded"
	}
	if err := s.auditProject(t.projectAudit(t.ID, project, "block", "", auditReason)); err != nil {
		reason = err.Error()
	}
	s.finishLocked(t, TaskFailed, "", reason)
}

// mainDispatchedLocked handles messages queued by older versions of the
// scheduler, whose task Origin could say "schedule" for a Main-owned plan.
func (s *Server) mainDispatchedLocked(t *Task) bool {
	if t.Origin == OriginMain {
		return true
	}
	if id := firstNonEmpty(t.Plan, t.Schedule); id != "" {
		if p, err := s.findPlanLocked(id); err == nil {
			run := p.findRun(t.Run)
			st := p.step(t.Step)
			if p.CreatedBy == OriginMain || run != nil && (run.MainDispatch || run.Origin == OriginMain) ||
				st != nil && st.Author == OriginMain {
				t.Origin = OriginMain
				return true
			}
		}
	}
	return false
}

// guardedTextError is used at launch/delivery, never as an action classifier.
func guardedTextError() error {
	return errors.New("this harness, mode and machine have no verified pre-execution permissions boundary. " + brokerHint)
}

func (s *Server) guardTextTaskLocked(t *Task, sess *Session) bool {
	if t.Delegation != nil {
		if !s.validateDeliveryLocked(t, sess) {
			return false
		}
		if t.approvedMainAssignment() && s.mainReviewEnabledLocked() && (sess.StartedBy != OriginMain || sess.restrictedMainWorker()) {
			return true
		}
	}
	if t.Channel != "" && s.cfg.ChannelAssistant != nil && t.Delegation == nil && t.ProjectJob == nil && t.Origin == OriginLuiz && t.Run == "" && t.Schedule == "" {
		s.finishLocked(t, TaskFailed, "", "Unreviewed channel message held. Send a new request for review.")
		return false
	}
	if t.ProjectJob != nil {
		return false // consumed only by the action broker
	}
	if def := s.cfg.Agents[sess.Agent]; def != nil && def.IsMain() {
		return true
	}
	if s.mainDispatchedLocked(t) || sess.StartedBy == OriginMain || sess.Mode == ModeProject {
		s.blockWorkerTaskLocked(t, guardedTextError().Error())
		return false
	}
	if t.Origin == "" {
		t.ErrorCode = legacyOriginUnknown
		s.blockWorkerTaskLocked(t, "The original sender was not recorded. Review the message and resend it directly as the owner, or use switchboard resend "+t.ID+".")
		return false
	}
	return true
}
