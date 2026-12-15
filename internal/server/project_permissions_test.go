package server

import (
	"archive/tar"
	"context"
	"io"

	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"switchboard/internal/auth"
	"testing"
	"time"
)

func projectFixture(t *testing.T) (*Server, *fakeHost, string) {
	t.Helper()
	h := newFakeHost()
	s := newChannelServer(t, h)
	return s, h, configureTestProject(t, s)
}

func configureTestProject(t *testing.T, s *Server) string {
	t.Helper()
	root := t.TempDir()
	s.cfg.FolderRoots = []string{root}
	dir := filepath.Join(root, "example")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func fixtureFile(t *testing.T, dir, path, contents string) {
	t.Helper()
	full := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func projectRule(t *testing.T, s *Server, dir, tool, path string) ProjectRule {
	t.Helper()
	r, err := s.SetProjectRule(ProjectRule{Project: dir, Tool: tool, Target: path}, false, luiz)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func submitProject(t *testing.T, a *apiCaller, ref string, action ProjectAction) Task {
	t.Helper()
	code, data := a.do(a.main, "POST", ref, map[string]any{"action": action})
	if code != 200 {
		t.Fatalf("queue %s: %s (%d)", action.Tool, data, code)
	}
	var task Task
	if err := json.Unmarshal([]byte(data), &task); err != nil || task.ID == "" || task.Origin != OriginMain {
		t.Fatalf("queued task: %s (%v)", data, err)
	}
	return task
}

func readPermissionAudit(t *testing.T, s *Server) []projectAudit {
	t.Helper()
	dir := filepath.Join(s.permissionDir(), "audit")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []projectAudit
	for _, entry := range entries {
		b, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "super-private-value") || strings.Contains(string(b), "README.md") {
			t.Fatalf("project input reached audit: %s", b)
		}
		var row projectAudit
		if err := json.Unmarshal(b, &row); err != nil {
			t.Fatal(err)
		}
		if row.Request == "" || row.Time.IsZero() || row.Actor == "" || row.Reason == "" {
			t.Fatalf("incomplete audit record: %+v", row)
		}
		out = append(out, row)
	}
	return out
}

func TestProjectPermissionsThroughWorker(t *testing.T) {
	s, h, dir := projectFixture(t)
	a := newAPICaller(t, s)
	sess, err := s.StartSession("fake", dir, "owner-worker", luiz)
	if err != nil {
		t.Fatal(err)
	}
	path := "/sessions/" + sess.ID + "/messages"
	h.set(sess.Terminal, "> ")
	fixtureFile(t, dir, "README.md", "plain project text")
	rule := projectRule(t, s, dir, "read", "README.md")
	read := submitProject(t, a, path, ProjectAction{Tool: "read", Target: "README.md"})
	tick(s)
	if got := mustTask(t, s, read.ID); got.Status != TaskDone || got.Reply != "plain project text" {
		t.Fatalf("read task: %+v", got)
	}
	code, data := a.do(a.main, "POST", path, map[string]string{"text": "unguarded worker text"})
	if code != 200 {
		t.Fatalf("enqueue main text: %d %s", code, data)
	}
	var sent Task
	_ = json.Unmarshal([]byte(data), &sent)
	tick(s)
	if got := mustTask(t, s, sent.ID); got.Origin != OriginMain || got.Status != TaskFailed || len(h.pasted) != 0 {
		t.Fatalf("unguarded main dispatch: %+v, pasted=%v", got, h.pasted)
	}
	owner, err := s.Send(sess.ID, "owner's direct work")
	if err != nil {
		t.Fatal(err)
	}
	tick(s)
	if got := mustTask(t, s, owner.ID); got.Status != TaskRunning || len(h.pasted) != 1 {
		t.Fatalf("direct owner work lost: %+v, pasted=%v", got, h.pasted)
	}

	projectRule(t, s, dir, "edit", "README.md")
	edit := submitProject(t, a, path, ProjectAction{Tool: "edit", Target: "README.md", Before: "plain", Content: "ordinary"})
	tick(s)
	if got := mustTask(t, s, edit.ID); got.Status != TaskDone {
		t.Fatalf("edit task: %+v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "README.md")); string(b) != "ordinary project text" {
		t.Fatalf("edit: %q", b)
	}
	projectRule(t, s, dir, "write", "new.txt")
	write := submitProject(t, a, path, ProjectAction{Tool: "write", Target: "new.txt", Content: "a new file"})
	tick(s)
	if got := mustTask(t, s, write.ID); got.Status != TaskDone {
		t.Fatalf("write task: %+v", got)
	}
	if _, err := s.SetProjectRule(rule, true, luiz); err != nil {
		t.Fatal(err)
	}
	read = submitProject(t, a, path, ProjectAction{Tool: "read", Target: "README.md"})
	tick(s)
	if got := mustTask(t, s, read.ID); got.Status != TaskFailed {
		t.Fatalf("revoked read: %+v", got)
	}
}

func TestProjectPermissionsApprovalAndRuleRights(t *testing.T) {
	s, _, dir := projectFixture(t)
	a := newAPICaller(t, s)
	ch, err := s.CreateChannel("protected", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	path := "/channels/" + ch.ID + "/tasks"
	projectRule(t, s, dir, "remove", "README.md")
	fixtureFile(t, dir, "README.md", "file to remove")
	task := submitProject(t, a, path, ProjectAction{Tool: "remove", Target: "README.md"})
	tick(s)
	req := s.Requests()
	if len(req) != 1 || req[0].Kind != ActProjectPermission || req[0].Target != "README.md" ||
		!strings.Contains(req[0].Detail, ch.Name) || mustTask(t, s, task.ID).Status != TaskWaiting {
		t.Fatalf("approval: %+v", req)
	}
	full := filepath.Join(dir, "README.md")
	for _, token := range []string{a.main, a.agent} {
		if status, _ := a.do(token, "POST", "/requests/"+req[0].ID+"/approve", nil); status != 403 {
			t.Fatalf("non-owner answer status = %d", status)
		}
		if status, _ := a.do(token, "POST", "/project-permissions/rules", ProjectRule{}); status != 403 {
			t.Fatalf("non-owner rule mutation status = %d", status)
		}
	}
	if _, err := os.Stat(full); err != nil {
		t.Fatal("approval did not hold the removal")
	}
	if code, msg := a.do(a.owner, "POST", "/requests/"+req[0].ID+"/deny", nil); code != 200 {
		t.Fatalf("owner deny: %d %s", code, msg)
	}
	if _, err := os.Stat(full); err != nil {
		t.Fatal("denial removed the file")
	}
	submitProject(t, a, path, ProjectAction{Tool: "remove", Target: "README.md"})
	tick(s)
	req = s.Requests()
	if code, msg := a.do(a.owner, "POST", "/requests/"+req[0].ID+"/approve", nil); code != 200 {
		t.Fatalf("owner approve: %d %s", code, msg)
	}
	if _, err := os.Stat(full); !os.IsNotExist(err) {
		t.Fatal("owner approval did not remove the file")
	}
	fixtureFile(t, dir, "README.md", "replacement")
	if code, _ := a.do(a.owner, "POST", "/requests/"+req[0].ID+"/approve", nil); code == 200 {
		t.Fatal("duplicate approval accepted")
	}
	if _, err := os.Stat(full); err != nil {
		t.Fatal("duplicate approval removed the replacement")
	}
	for _, action := range []ProjectAction{
		{Tool: "remove", Target: "."}, {Tool: "read", Target: ".env"},
		{Tool: "read", Target: "credentials.json"}, {Tool: "write", Target: "project-permissions/rules.json"},
		{Tool: "write", Target: "events.jsonl"}, {Tool: "push", Target: "origin"},
		{Tool: "write", Target: "data.txt", Content: "sk-ant-super-private-value"},
	} {
		if code, msg := a.do(a.main, "POST", path, map[string]any{"action": action}); code == 200 || strings.Contains(msg, "super-private-value") {
			t.Fatalf("protected action accepted or leaked: %d %s", code, msg)
		}
	}
	for _, target := range []string{".env", "registry.json", "project-permissions/rules.json"} {
		if code, msg := a.do(a.owner, "POST", "/project-permissions/rules", ProjectRule{Project: dir, Tool: "read", Target: target}); code == 200 {
			t.Fatalf("owner rule overrides a protected path: %s", msg)
		}
	}
	got := map[string]bool{}
	for _, row := range readPermissionAudit(t, s) {
		got[row.Decision] = true
	}
	for _, want := range []string{"rule.add", "ask", "approve", "deny", "block"} {
		if !got[want] {
			t.Fatalf("missing audit verdict %s: %v", want, got)
		}
	}
}

func TestProjectPermissionsRestartExpiryAndReplacement(t *testing.T) {
	s, h, dir := projectFixture(t)
	a := newAPICaller(t, s)
	ch, err := s.CreateChannel("protected", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	path := "/channels/" + ch.ID + "/tasks"
	full := filepath.Join(dir, "README.md")
	fixtureFile(t, dir, "README.md", "original")
	remove := ProjectAction{Tool: "remove", Target: "README.md"}
	rule := projectRule(t, s, dir, remove.Tool, remove.Target)
	task := submitProject(t, a, path, remove)
	next, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(next.StopVocab)
	tick(next)
	req := next.Requests()[0]
	if got := mustTask(t, next, task.ID); got.Origin != OriginMain || got.Status != TaskWaiting || len(h.pasted) != 0 {
		t.Fatalf("recovered main action bypassed admission: %+v", got)
	}

	restarted, err := New(next.cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restarted.StopVocab)
	tick(restarted)
	fresh := restarted.Requests()[0]
	if fresh.ID == req.ID {
		t.Fatal("restart reused a pre-restart request")
	}
	if _, err := restarted.AnswerAction(req.ID, true, false); err == nil {
		t.Fatal("pre-restart decision was accepted")
	}
	newContent := filepath.Join(dir, "changed")
	fixtureFile(t, dir, "changed", "different")
	if err := os.Rename(newContent, full); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.AnswerAction(fresh.ID, true, false); err == nil {
		t.Fatal("approval for replaced file was accepted")
	}
	a = newAPICaller(t, restarted)
	submitProject(t, a, path, remove)
	tick(restarted)
	req = restarted.Requests()[0]
	if _, err := restarted.SetProjectRule(rule, true, luiz); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.AnswerAction(req.ID, true, false); err == nil {
		t.Fatal("approval after rule revocation was accepted")
	}
	projectRule(t, restarted, dir, remove.Tool, remove.Target)
	submitProject(t, a, path, remove)
	tick(restarted)
	req = restarted.Requests()[0]
	restarted.clock = func() time.Time { return req.Asked.Add(projectPromptTTL) }
	if _, err := restarted.AnswerAction(req.ID, true, false); err == nil {
		t.Fatal("expired decision was accepted")
	}
	if got, _ := os.ReadFile(full); string(got) != "different" {
		t.Fatalf("after stale and revoked approvals: %q", got)
	}
}

func TestProjectPermissionsAuditFailureHoldsEffects(t *testing.T) {
	s, _, dir := projectFixture(t)
	a := newAPICaller(t, s)
	ch, err := s.CreateChannel("protected", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	path := "/channels/" + ch.ID + "/tasks"
	projectRule(t, s, dir, "remove", "README.md")
	projectRule(t, s, dir, "write", "new.txt")
	fixtureFile(t, dir, "README.md", "original")
	submitProject(t, a, path, ProjectAction{Tool: "remove", Target: "README.md"})
	tick(s)
	r := s.Requests()[0]
	audit := filepath.Join(s.permissionDir(), "audit")
	if err := os.Rename(audit, audit+".saved"); err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, s.permissionDir(), "audit", "simulated audit failure")
	if _, err := s.AnswerAction(r.ID, true, false); err != errProjectAudit {
		t.Fatalf("approval audit failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "README.md")); err != nil || len(s.Requests()) != 1 {
		t.Fatal("audit failure consumed permission or removed the file")
	}
	// A standalone job has no queue dependency on the waiting channel request.
	sess, err := s.StartSession("fake", dir, "owner-worker", luiz)
	if err != nil {
		t.Fatal(err)
	}
	write := submitProject(t, a, "/sessions/"+sess.ID+"/messages", ProjectAction{Tool: "write", Target: "new.txt", Content: "new"})
	tick(s)
	if got := mustTask(t, s, write.ID); got.Status != TaskFailed || !strings.Contains(got.Note, "audit") {
		t.Fatalf("allow was not held: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); !os.IsNotExist(err) {
		t.Fatal("allow audit failure wrote the file")
	}
}

func TestProjectPermissionsRejectsDifferentProjectAndLinks(t *testing.T) {
	s, _, dir := projectFixture(t)
	a := newAPICaller(t, s)
	other := filepath.Join(filepath.Dir(dir), "other")
	fixtureFile(t, other, "hello.txt", "private to the other project")
	projectRule(t, s, dir, "read", "hello.txt")
	c1, err := s.CreateChannel("other", other, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := s.CreateChannel("example", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, "hello.txt"), filepath.Join(dir, "hello.txt")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []Channel{c1, c2} {
		task := submitProject(t, a, "/channels/"+c.ID+"/tasks", ProjectAction{Tool: "read", Target: "hello.txt"})
		tick(s)
		if got := mustTask(t, s, task.ID); got.Status != TaskFailed || got.Reply != "" {
			t.Fatalf("project or link escape: %+v", got)
		}
	}
}

func TestProjectPermissionsOfflineGo(t *testing.T) {
	if err := exec.Command("docker", "image", "inspect", projectGoImage).Run(); err != nil {
		t.Skip("pinned Go image unavailable in local Docker")
	}
	s, _, dir := projectFixture(t)
	a := newAPICaller(t, s)
	ch, err := s.CreateChannel("protected", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	path := "/channels/" + ch.ID + "/tasks"
	fixtureFile(t, dir, "go.mod", "module example.com/guarded\n\ngo 1.27\n")
	fixtureFile(t, dir, "baseline.go", "package guarded\n")
	fixtureFile(t, dir, ".env", "super-private-value")
	fixtureFile(t, dir, "unapproved.txt", "unrelated project data")
	fixtureFile(t, dir, "baseline_test.go", `package guarded
import ("net"; "os"; "testing")
func TestEnvironment(t *testing.T) {
   if _, err := os.Stat(".env"); !os.IsNotExist(err) { t.Fatal("protected file exposed") }
   if _, err := os.Stat("unapproved.txt"); !os.IsNotExist(err) { t.Fatal("unapproved file exposed") }
   if _, err := os.Stat("/var/run/docker.sock"); !os.IsNotExist(err) { t.Fatal("runtime socket exposed") }
   if _, err := os.Stat("/run/anthropic/api-key"); !os.IsNotExist(err) { t.Fatal("provider key exposed") }
   if err := os.WriteFile("worker-write-test", []byte("private"), 0600); err != nil { t.Fatal(err) }
   ifaces, err := net.Interfaces()
   if err != nil { t.Fatal(err) }
   for _, iface := range ifaces { if iface.Flags & net.FlagLoopback == 0 { t.Fatal("unexpected egress interface") } }
}
`)
	for _, file := range []string{"go.mod", "baseline.go", "baseline_test.go"} {
		projectRule(t, s, dir, "read", file)
	}
	projectRule(t, s, dir, "go.test", ".")
	task := submitProject(t, a, path, ProjectAction{Tool: "go.test", Target: "."})
	tick(s)
	if got := mustTask(t, s, task.ID); got.Status != TaskDone {
		t.Fatalf("offline Go test did not pass: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "worker-write-test")); !os.IsNotExist(err) {
		t.Fatal("isolated test changed the host project")
	}
	fixtureFile(t, dir, "baseline_test.go", "package guarded\n")
	empty := submitProject(t, a, path, ProjectAction{Tool: "go.test", Target: "."})
	tick(s)
	if got := mustTask(t, s, empty.ID); got.Status != TaskFailed || !strings.Contains(got.Note, "zero executed tests") {
		t.Fatalf("empty Go run counted as a passed test: %+v", got)
	}
	for _, row := range readPermissionAudit(t, s) {
		if row.Decision == "allow" && row.Task == task.ID {
			return
		}
	}
	t.Fatal("no durable allow for offline Go test")
}

func TestProjectPermissionsRefusesLegacyHarnesses(t *testing.T) {
	s, h, dir := projectFixture(t)
	def := s.cfg.Agents["fake"]
	for _, harness := range []string{"claude", "codex", "opencode"} {
		s.cfg.Agents[harness] = def
		for _, machine := range []string{"", "remote"} {
			if _, err := s.StartSessionOn(harness, dir, "", machine, mainCaller); err == nil || !strings.Contains(err.Error(), "verified") {
				t.Fatalf("unsafe %s launch on %q: %v", harness, machine, err)
			}
		}
		for _, mode := range []string{ModeTerminal, ModeStructured} {
			t.Run(harness+"/"+mode, func(t *testing.T) {
				s.mu.Lock()
				id := newID("s")
				worker := &Session{ID: id, Agent: harness, Mode: mode, Dir: dir, Status: SessIdle,
					Terminal: "sb-" + id, Harness: harness,
					Outbox: filepath.Join(s.cfg.StateDir, id)}
				s.reg.Sessions = append(s.reg.Sessions, worker)
				s.mu.Unlock()
				if err := os.Mkdir(worker.Outbox, 0o700); err != nil {
					t.Fatal(err)
				}
				h.set(worker.Terminal, "> ")
				work, err := s.SendFrom(id, "run arbitrary worker code", OriginMain)
				if err != nil {
					t.Fatal(err)
				}
				tick(s)
				if got := mustTask(t, s, work.ID); got.Status != TaskFailed || len(h.pasted) != 0 {
					t.Fatalf("unguarded dispatch: %+v, pasted=%v", got, h.pasted)
				}
				if _, err := os.Stat(filepath.Join(worker.Outbox, "in.jsonl")); !os.IsNotExist(err) {
					t.Fatal("the legacy structured relay received a command")
				}
			})
		}
	}
}

func TestProjectPermissionsVoiceAndConcurrentRequests(t *testing.T) {
	s, _, main, _ := withMain(t)
	dir := configureTestProject(t, s)
	a := newAPICaller(t, s)
	ch1, err := s.CreateChannel("first", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	ch2, err := s.CreateChannel("second", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	for i, ch := range []Channel{ch1, ch2} {
		file := []string{"first.md", "second.md"}[i]
		fixtureFile(t, dir, file, file)
		projectRule(t, s, dir, "remove", file)
		submitProject(t, a, "/channels/"+ch.ID+"/tasks", ProjectAction{Tool: "remove", Target: file})
	}
	tick(s)
	req := s.Requests()
	if len(req) != 2 || req[0].ID == req[1].ID || req[0].Target == req[1].Target {
		t.Fatalf("two distinct holds expected: %+v", req)
	}
	talk := func(words string) string {
		t.Helper()
		r, err := s.SendSpoken(main.ID, words)
		if err != nil || r.Status != TaskDone {
			t.Fatalf("voice %q: %+v, %v", words, r, err)
		}
		return r.Reply
	}
	if reply := talk("approve all"); !strings.Contains(reply, "Several requests") || len(s.Requests()) != 2 {
		t.Fatalf("batch voice resolved requests: %q", reply)
	}
	if code, _ := a.do(a.owner, "POST", "/requests/"+req[0].ID+"/approve?voice=true", nil); code == 200 {
		t.Fatal("the voice route answered a request while another waited")
	}
	if code, msg := a.do(a.owner, "POST", "/requests/"+req[0].ID+"/deny", nil); code != 200 {
		t.Fatalf("answer one of two requests: %d %s", code, msg)
	}
	remaining := s.Requests()[0]
	if remaining.ID != req[1].ID {
		t.Fatal("answering one request changed another")
	}
	if reply := talk("approve request " + remaining.ID); !strings.Contains(reply, remaining.Target) || len(s.Requests()) != 1 {
		t.Fatalf("the unknown request was approved before description: %q", reply)
	}
	if reply := talk("allow"); !strings.Contains(reply, remaining.Target) || len(s.Requests()) != 1 {
		t.Fatalf("generic voice approved the action: %q", reply)
	}
	if reply := talk("approve request " + remaining.ID); !strings.HasPrefix(reply, "Approved") || len(s.Requests()) != 0 {
		t.Fatalf("described request was not approved: %q", reply)
	}
	if _, err := os.Stat(filepath.Join(dir, remaining.Target)); !os.IsNotExist(err) {
		t.Fatal("voice approval had no effect")
	}
	if _, err := os.Stat(filepath.Join(dir, req[0].Target)); err != nil {
		t.Fatal("denying one request did not leave its file intact")
	}
}

func TestProjectPermissionsQuarantinesLegacySubmitAfterRestart(t *testing.T) {
	s, h, dir := projectFixture(t)
	worker, err := s.StartSession("fake", dir, "previous-release", luiz)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.SendFrom(worker.ID, "legacy message pasted before the upgrade", OriginMain)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	tk := s.findTaskLocked(task.ID)
	tk.Status, tk.SubmitLost = TaskRunning, true
	s.saveLocked()
	s.mu.Unlock()
	h.set(worker.Terminal, "> ")
	restored, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restored.StopVocab)
	tick(restored)
	if got := mustTask(t, restored, task.ID); got.Status != TaskFailed || len(h.keys) != 0 || !h.gone[worker.Terminal] {
		t.Fatalf("legacy submission resumed: %+v, keys=%v, killed=%t", got, h.keys, h.gone[worker.Terminal])
	}
}

func TestProjectPermissionsChannelQueueStaysSerial(t *testing.T) {
	s, _, dir := projectFixture(t)
	a := newAPICaller(t, s)
	ch, err := s.CreateChannel("protected", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	path := "/channels/" + ch.ID + "/tasks"
	for _, name := range []string{"first.md", "second.md"} {
		fixtureFile(t, dir, name, name)
		projectRule(t, s, dir, "remove", name)
		submitProject(t, a, path, ProjectAction{Tool: "remove", Target: name})
	}
	tick(s)
	tick(s)
	r := s.Requests()
	if len(r) != 1 || r[0].Target != "first.md" {
		t.Fatalf("the channel started a later request while its first task waited: %+v", r)
	}
	if _, err := s.AnswerAction(r[0].ID, false, false); err != nil {
		t.Fatal(err)
	}
	tick(s)
	if r = s.Requests(); len(r) != 1 || r[0].Target != "second.md" {
		t.Fatalf("denial did not move the channel queue forward: %+v", r)
	}
}

func TestProjectPermissionsOwnerAutomationCannotBeActivatedByMain(t *testing.T) {
	s, h, dir := projectFixture(t)
	a := newAPICaller(t, s)
	ch, err := s.CreateChannel("owner-automated", dir, "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	schedule, err := s.AddSchedule(ScheduleSpec{Channel: ch.ID, Text: "owner maintenance", Every: "1h"}, luiz)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	p, _ := s.findPlanLocked(schedule.ID)
	past := s.now().Add(-time.Hour)
	p.Trigger.NextRun = &past
	s.mu.Unlock()
	if err := s.ArchiveChannel(ch.ID); err != nil {
		t.Fatal(err)
	}
	if code, msg := a.do(a.main, "POST", "/channels/"+ch.ID+"/unarchive", nil); code != 200 {
		t.Fatalf("Main could not reopen the channel: %d %s", code, msg)
	}
	restarted, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restarted.StopVocab)
	a = newAPICaller(t, restarted)
	tick(restarted)
	got := restarted.Schedules(luiz)[0]
	if !got.Paused || len(h.started) != 0 || got.LastTask != "" {
		t.Fatalf("owner automation resumed after Main unarchived: %+v", got)
	}
	if code, msg := a.do(a.main, "POST", "/schedules/"+schedule.ID+"/pause", nil); code != 200 {
		t.Fatalf("Main pause: %d %s", code, msg)
	}
	if code, msg := a.do(a.main, "POST", "/schedules/"+schedule.ID+"/resume", nil); code == 200 {
		t.Fatalf("Main resumed an owner-created schedule: %s", msg)
	}
	if code, msg := a.do(a.owner, "POST", "/schedules/"+schedule.ID+"/resume", nil); code != 200 {
		t.Fatalf("owner could not explicitly resume: %d %s", code, msg)
	}
	tick(restarted)
	if got = restarted.Schedules(luiz)[0]; got.Paused || got.LastTask == "" || len(h.started) != 1 {
		t.Fatalf("owner automation did not resume: %+v", got)
	}
}

func TestProjectPermissionsOwnerResendsAMessageWithUnknownLegacyOrigin(t *testing.T) {
	s, h, dir := projectFixture(t)
	a := newAPICaller(t, s)
	worker, err := s.StartSession("fake", dir, "owner-worker", luiz)
	if err != nil {
		t.Fatal(err)
	}
	prior, err := s.SendFrom(worker.ID, "old exact reviewed message", "")
	if err != nil {
		t.Fatal(err)
	}
	h.set(worker.Terminal, "> ")
	tick(s)
	if got := mustTask(t, s, prior.ID); got.ErrorCode != legacyOriginUnknown || got.Status != TaskFailed ||
		!strings.Contains(got.Note, "switchboard resend "+prior.ID) || len(h.pasted) != 0 {
		t.Fatalf("ambiguous legacy task: %+v, pasted %v", got, h.pasted)
	}
	path := "/tasks/" + prior.ID + "/resend"
	for _, other := range []string{a.main, a.agent} {
		if code, _ := a.do(other, "POST", path, map[string]string{}); code != 403 {
			t.Fatalf("non-owner resend: %d", code)
		}
	}
	code, msg := a.do(a.owner, "POST", path, map[string]string{})
	var job Task
	if code != 200 || json.Unmarshal([]byte(msg), &job) != nil || job.Text != prior.Text || job.Origin != OriginLuiz {
		t.Fatalf("owner resend: %d %s", code, msg)
	}
	if code, _ := a.do(a.owner, "POST", path, map[string]string{}); code == 200 {
		t.Fatal("legacy message requeued twice")
	}
	tick(s)
	if len(h.pasted) != 1 || !strings.Contains(h.pasted[0], prior.Text) {
		t.Fatalf("reviewed owner resend not delivered: %v", h.pasted)
	}
}

func TestProjectPermissionsStandAloneHoldNeverTouchesHarness(t *testing.T) {
	s, h, dir := projectFixture(t)
	a := newAPICaller(t, s)
	worker, err := s.StartSession("fake", dir, "owner-worker", luiz)
	if err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, dir, "README.md", "unchanged until approval")
	projectRule(t, s, dir, "remove", "README.md")
	task := submitProject(t, a, "/sessions/"+worker.ID+"/messages", ProjectAction{Tool: "remove", Target: "README.md"})
	s.cfg.ResubmitAfter = 0
	h.set(worker.Terminal, "WORKING")
	tick(s)
	req := s.Requests()[0]
	h.set(worker.Terminal, "> ")
	tick(s)
	tick(s)
	if got := mustTask(t, s, task.ID); got.Status != TaskWaiting || len(h.keys) != 0 || len(h.pasted) != 0 {
		t.Fatalf("observer interfered with a holding action: %+v %v %v", got, h.keys, h.pasted)
	}
	if result := s.Requests(); len(result) != 1 || result[0].ID != req.ID {
		t.Fatalf("observer changed the request: %+v", result)
	}
	if _, err := s.AnswerAction(req.ID, true, false); err != nil {
		t.Fatal(err)
	}
	if got := mustTask(t, s, task.ID); got.Status != TaskDone || len(h.keys) != 0 || len(h.pasted) != 0 {
		t.Fatalf("approval touched the harness instead of the file: %+v", got)
	}
}

func TestProjectPermissionsMutationClaimsExactVersion(t *testing.T) {
	s, _, dir := projectFixture(t)
	root, err := openVerifiedProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, op := range []string{"remove", "edit"} {
		fixtureFile(t, dir, "value.md", "approved original")
		_, version, err := readProjectFile(root, "value.md")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.auditProject(projectAudit{Request: "deterministic-test", Actor: "owner", Decision: "approve", Reason: "recorded before file claim"}); err != nil {
			t.Fatal(err)
		}
		// Replace the path after the pre-audit check, before the atomic claim.
		fixtureFile(t, dir, "racer.md", "other owner's replacement")
		if err := root.Rename("racer.md", "value.md"); err != nil {
			t.Fatal(err)
		}
		if op == "remove" {
			err = removeProjectFile(root, "value.md", version)
		} else {
			err = replaceProjectFile(root, "value.md", []byte("edited"), version)
		}
		now, _ := root.ReadFile("value.md")
		if err == nil || string(now) != "other owner's replacement" {
			t.Fatalf("%s touched the replacement: %q with %v", op, now, err)
		}
	}
	_, v, err := readProjectFile(root, "value.md")
	if err != nil {
		t.Fatal(err)
	}
	claim, err := claimProjectFile(root, "value.md", v)
	if err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, dir, "value.md", "new after claim")
	if err := claim.restore("conflict"); err == nil || !strings.Contains(err.Error(), claim.original()) {
		t.Fatalf("recoverable original missing from conflict: %v", err)
	}
	now, _ := root.ReadFile("value.md")
	old, _ := root.ReadFile(claim.original())
	if string(now) != "new after claim" || string(old) != "other owner's replacement" {
		t.Fatalf("publication conflict lost content: new=%q previous=%q", now, old)
	}
}

func TestProjectPermissionsRestoresAConcurrentDirectory(t *testing.T) {
	_, _, dir := projectFixture(t)
	root, err := openVerifiedProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	fixtureFile(t, dir, "target.md", "approved file")
	_, version, err := readProjectFile(root, "target.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Remove("target.md"); err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, dir, "target.md/nested/keep.txt", "nonempty replacement")
	if err := removeProjectFile(root, "target.md", version); err == nil {
		t.Fatal("approved removal accepted a directory replacement")
	}
	got, err := root.ReadFile("target.md/nested/keep.txt")
	if err != nil || string(got) != "nonempty replacement" {
		t.Fatalf("directory was not preserved at its original path: %q, %v", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "target.md" {
		t.Fatalf("directory claim left unexpected staging: %v, %v", entries, err)
	}
}

func TestProjectPermissionsStopWithdrawsHeldActionAndRefusesActiveGo(t *testing.T) {
	s, h, dir := projectFixture(t)
	a := newAPICaller(t, s)
	ch, err := s.CreateChannel("protected", dir, "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendChannel(ch.ID, "start the owner's channel worker", "", "", luiz); err != nil {
		t.Fatal(err)
	}
	tick(s)
	harness := channelSession(t, s, ch.ID)
	h.set(harness.Terminal, "> ")
	tick(s)
	if _, err := s.Speak(harness.ID, "idle now"); err != nil {
		t.Fatal(err)
	}
	tick(s)
	fixtureFile(t, dir, "README.md", "keep it")
	projectRule(t, s, dir, "remove", "README.md")
	path := "/channels/" + ch.ID + "/tasks"
	task := submitProject(t, a, path, ProjectAction{Tool: "remove", Target: "README.md"})
	tick(s)
	r := s.Requests()[0]
	if err := s.StopChannel(ch.ID); err != nil {
		t.Fatal(err)
	}
	if !h.gone[harness.Terminal] {
		t.Fatal("stopping the held project task left the channel terminal open")
	}
	if _, err := s.AnswerAction(r.ID, true, false); err == nil || len(s.Requests()) != 0 {
		t.Fatal("a channel stop left a held action releasable")
	}
	if got := mustTask(t, s, task.ID); got.Status != TaskFailed {
		t.Fatalf("channel stop did not terminate the held job: %+v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "README.md")); string(b) != "keep it" {
		t.Fatalf("the stopped worker removed a file: %q", b)
	}
	goJob := submitProject(t, a, path, ProjectAction{Tool: "go.test", Target: "."})
	s.mu.Lock()
	s.findTaskLocked(goJob.ID).Status = TaskRunning
	s.mu.Unlock()
	if err := s.StopChannel(ch.ID); !errors.Is(err, errProjectRunning) {
		t.Fatalf("channel pretended to stop a running process: %v", err)
	}
	if _, err := s.CancelTask(goJob.ID); !errors.Is(err, errProjectRunning) {
		t.Fatalf("task cancellation pretended to stop a running process: %v", err)
	}
	if got := mustTask(t, s, goJob.ID); got.Status != TaskRunning || got.Ended != nil {
		t.Fatalf("the live isolate lost its status: %+v", got)
	}
}

type capturedProjectTitle chan string

func (c capturedProjectTitle) Title(_ context.Context, _, work string) (string, error) {
	c <- work
	return "Owner work", nil
}

func TestProjectPermissionsResultVisibilityAndProviderContexts(t *testing.T) {
	s, h, dir := projectFixture(t)
	queries := make(capturedProjectTitle, 5)
	s.cfg.Titler = queries
	a := newAPICaller(t, s)
	other, _, err := s.cfg.Auth.Issue("different Main identity", auth.Main)
	if err != nil {
		t.Fatal(err)
	}
	worker, err := s.StartSession("fake", dir, "owner-worker", luiz)
	if err != nil {
		t.Fatal(err)
	}
	content := "only the submitting identity can read these project details"
	fixtureFile(t, dir, "README.md", content)
	projectRule(t, s, dir, "read", "README.md")
	task := submitProject(t, a, "/sessions/"+worker.ID+"/messages", ProjectAction{Tool: "read", Target: "README.md"})
	tick(s)
	tick(s)
	select {
	case work := <-queries:
		t.Fatalf("broker-only results triggered title inference: %q", work)
	default:
	}
	for _, token := range []string{a.main, other} {
		for _, path := range []string{"/tasks", "/tasks/" + task.ID} {
			if code, data := a.do(token, "GET", path, nil); code != 200 || strings.Contains(data, content) {
				t.Fatalf("generic task API exposed broker result at %s: %d", path, code)
			}
		}
	}
	for _, token := range []string{a.main, a.owner} {
		if code, data := a.do(token, "GET", "/project-actions/"+task.ID, nil); code != 200 || !strings.Contains(data, content) {
			t.Fatalf("scoped result was unavailable: %d %s", code, data)
		}
	}
	if code, data := a.do(other, "GET", "/project-actions/"+task.ID, nil); code == 200 || strings.Contains(data, content) {
		t.Fatal("a different Main identity could read the scoped result")
	}
	s.mu.Lock()
	archErr := s.archiveTasksLocked([]*Task{s.findTaskLocked(task.ID)})
	s.mu.Unlock()
	if archErr != nil {
		t.Fatal(archErr)
	}
	if code, data := a.do(other, "GET", "/tasks/archive", nil); code != 200 || strings.Contains(data, content) {
		t.Fatal("archive API exposed the private result")
	}
	for _, e := range eventsOf(t, s, "task.done") {
		if strings.Contains(e.Text, content) {
			t.Fatal("event replay exposed the private result")
		}
	}
	ch, err := s.CreateChannel("private-result", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	submitProject(t, a, "/channels/"+ch.ID+"/tasks", ProjectAction{Tool: "read", Target: "README.md"})
	tick(s)
	if code, data := a.do(other, "GET", "/channels", nil); code != 200 || strings.Contains(data, content) {
		t.Fatal("channel status exposed the private result")
	}

	h.set(worker.Terminal, "> ")
	s.Send(worker.ID, "normal title provider input")
	tick(s)
	s.Speak(worker.ID, "normal title provider response")
	select {
	case work := <-queries:
		if strings.Contains(work, content) || !strings.Contains(work, "normal title provider input") {
			t.Fatalf("title provider context crossed result scope: %q", work)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("direct owner work did not trigger the title provider")
	}
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(time.Millisecond) {
		s.mu.Lock()
		titling := s.titling[worker.ID]
		s.mu.Unlock()
		if !titling {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("title provider did not finish")
		}
	}
}

func TestProjectPermissionsSnapshotIsUnlinkedAndRequiresEveryInput(t *testing.T) {
	_, _, dir := projectFixture(t)
	fixtureFile(t, dir, "kept.txt", "one explicitly allowed file")
	fixtureFile(t, dir, "unruled.txt", "never add this data")
	bundle, err := projectArchive(dir, map[string]string{"kept.txt": "read-rule"})
	if err != nil {
		t.Fatal(err)
	}
	defer bundle.Close()
	if _, err := os.Stat(bundle.Name()); !os.IsNotExist(err) {
		t.Fatal("a readable plaintext snapshot was left on disk")
	}
	r := tar.NewReader(bundle)
	head, err := r.Next()
	if err != nil || head.Name != "kept.txt" {
		t.Fatalf("wrong snapshot entry: %+v, %v", head, err)
	}
	if _, err := r.Next(); err != io.EOF {
		t.Fatalf("snapshot contained an unruled file: %v", err)
	}
	if err := os.Symlink(filepath.Join(dir, "kept.txt"), filepath.Join(dir, "linked.txt")); err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, dir, "changed.txt", "sk-ant-super-private-value")
	for _, missing := range []string{"missing_test.go", "linked.txt", "changed.txt"} {
		if f, err := projectArchive(dir, map[string]string{missing: "read-rule"}); err == nil || !strings.Contains(err.Error(), "input") {
			if f != nil {
				f.Close()
			}
			t.Fatalf("missing, linked or newly protected input did not fail the snapshot: %s, %v", missing, err)
		}
	}
	if sawProjectTest(strings.NewReader(`{"Action":"skip","Package":"example"}
{"Action":"pass","Package":"example"}`)) {
		t.Fatal("a package result without a named test counted as executing a test")
	}
}

func TestProjectPermissionsProtectedDirectoryAlias(t *testing.T) {
	s, _, dir := projectFixture(t)
	alias := filepath.Join(filepath.Dir(dir), "EXAMPLE")
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	alt, err := os.Stat(alias)
	if err != nil || !os.SameFile(info, alt) {
		t.Skip("case variants are distinct on this filesystem")
	}
	s.cfg.ConfigDir = filepath.Join(alias, "missing", "config")
	if _, err := s.configuredProject(dir); err == nil || !strings.Contains(err.Error(), "protected") {
		t.Fatalf("case alias bypassed protected-state ancestry: %v", err)
	}
}

func TestProjectPermissionsMainChannelNeverClones(t *testing.T) {
	s := newChannelServer(t, newFakeHost())
	repo := newRepo(t)
	s.cfg.FolderRoots = []string{filepath.Dir(repo)}
	if _, err := s.SetSettings(Settings{MainStartsWorkers: StartFree}); err != nil {
		t.Fatal(err)
	}
	for _, machine := range []string{"", "remote"} {
		if _, err := s.CreateChannelOn("unsafe-pending", repo, "", "fake", machine, mainCaller); err == nil || !strings.Contains(err.Error(), "verified") {
			t.Fatalf("Main conventional channel admitted on %q: %v", machine, err)
		}
	}
	legacy := &Channel{ID: "legacy-channel", Name: "legacy", Repo: repo, Dir: filepath.Join(s.cfg.channelsDir(), "legacy"),
		Branch: "sb/legacy", Agent: "fake", CreatedBy: OriginMain, Pending: true}
	s.mu.Lock()
	s.reg.Channels = append(s.reg.Channels, legacy)
	s.mu.Unlock()
	if _, err := s.AnswerChannel(legacy.ID, true); err == nil {
		t.Fatal("pending pre-upgrade channel bypassed the new launch boundary")
	}
	if _, err := os.Stat(legacy.Dir); !os.IsNotExist(err) {
		t.Fatal("Main caused a host git clone")
	}
	if _, err := s.CreateChannel("owner-conventional", repo, "", "fake", luiz); err != nil {
		t.Fatalf("the owner could not create a conventional clone: %v", err)
	}
}
