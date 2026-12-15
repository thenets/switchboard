package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"switchboard/internal/auth"
)

func projectRewriteRequest(handler http.Handler, token, turn, operation, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set(mainTurnHeader, turn)
	r.Header.Set(mainOpHeader, operation)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func projectRewriteTask(t *testing.T, response *httptest.ResponseRecorder) Task {
	t.Helper()
	var task Task
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &task) != nil || task.ID == "" || task.ProjectJob == nil {
		t.Fatalf("project action response: %d %s", response.Code, response.Body)
	}
	return task
}

func TestProjectRewritesRequireAFreshOwnerTurnAndEscalateOnSecondFailure(t *testing.T) {
	f := newContinuityFixture(t)
	f.runtime(mainRuntimeCommand{Action: "start"})
	dir := configureTestProject(t, f.s)
	ch, err := f.s.CreateChannel("docs", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	const filename = "routine-notes.md"
	fixtureFile(t, dir, filename, "our current notes")
	projectRule(t, f.s, dir, "edit", filename)
	readRule := projectRule(t, f.s, dir, "read", filename)
	post := func(turn, op, path, body string) *httptest.ResponseRecorder {
		return projectRewriteRequest(f.s.Handler(), f.main, turn, op, path, body)
	}
	actionPath := "/channels/" + ch.ID + "/tasks"
	turn := f.ownerTurn("Edit the notes")
	const wrongFragment = `{"tool":"edit","target":"routine-notes.md","before":"missing fragment","content":"replacement"}`
	initial := `{"action":` + strings.Replace(wrongFragment, filename, "./"+filename, 1) + `}`
	orig := projectRewriteTask(t, post(turn.ID, "initial", actionPath, initial))
	if orig.Status != TaskFailed || orig.ProjectJob.Rewrite == nil || orig.ProjectJob.Rewrite.Pattern == nil ||
		*orig.ProjectJob.Rewrite.Pattern != (ProjectAction{Tool: "edit", Target: filename}) {
		t.Fatalf("initial rewrite offer: %+v", orig)
	}
	origPath := "/project-actions/" + orig.ID + "/rewrite"
	if got := post(turn.ID, "same-owner-turn", origPath, wrongFragment); got.Code != http.StatusBadRequest {
		t.Fatalf("same owner turn could retry: %d %s", got.Code, got.Body)
	}
	f.runtime(mainRuntimeCommand{Action: "finish", ID: turn.ID, Text: "The path is blocked"})
	_, notice, _ := f.runtime(mainRuntimeCommand{Action: "next"})
	if notice == nil || notice.Task != orig.ID || !notice.RewriteAvailable || strings.Contains(notice.Summary, filename) {
		t.Fatalf("read-only offer notice: %+v", notice)
	}
	f.runtime(mainRuntimeCommand{Action: "handled", ID: notice.ID})
	turn = f.ownerTurn("Please retry the edit with the relative path")
	for _, body := range []string{
		strings.Replace(wrongFragment, "replacement", "changed content", 1),
		strings.Replace(wrongFragment, filename, "../"+filename, 1),
		strings.Replace(wrongFragment, `"tool":"edit"`, `"tool":"read","tool":"edit"`, 1),
		strings.Replace(wrongFragment, `"tool":"edit"`, `"tool":"edit","command":"echo fixture"`, 1),
		wrongFragment + ` {}`,
	} {
		if got := post(turn.ID, "bad-input", origPath, body); got.Code != http.StatusBadRequest {
			t.Fatalf("invalid retry reached queue: %d %s", got.Code, got.Body)
		}
	}
	if code, body := f.do(f.main, "POST", origPath, json.RawMessage(wrongFragment)); code != http.StatusForbidden {
		t.Fatalf("retry without a current owner turn: %d %s", code, body)
	}

	// A caller that lost the first response, or submits concurrently, gets
	// the already queued child. Invalid requests above did not consume it.
	handler := f.s.Handler()
	var responses [8]*httptest.ResponseRecorder
	var sends sync.WaitGroup
	for i := range responses {
		sends.Go(func() {
			responses[i] = projectRewriteRequest(handler, f.main, turn.ID, "rewrite-one", origPath, wrongFragment)
		})
	}
	sends.Wait()
	first := projectRewriteTask(t, responses[0])
	for _, w := range responses[1:] {
		if next := projectRewriteTask(t, w); next.ID != first.ID {
			t.Fatalf("concurrent submissions branched into %s and %s", first.ID, next.ID)
		}
	}
	if rw := first.ProjectJob.Rewrite; rw == nil || rw.Attempt != 1 || rw.Parent != orig.ID || first.Status != TaskQueued {
		t.Fatalf("first rewrite: %+v", first)
	}
	f.s.Tick()
	var firstResult Task
	f.request(f.main, "GET", "/project-actions/"+first.ID, nil, &firstResult)
	if rw := firstResult.ProjectJob.Rewrite; firstResult.Status != TaskFailed || rw.Pattern == nil || rw.Pattern.Tool != "read" {
		t.Fatalf("retry did not get its own decision: %+v", firstResult)
	}
	f.runtime(mainRuntimeCommand{Action: "finish", ID: turn.ID, Text: "The edit did not match"})
	_, notice, _ = f.runtime(mainRuntimeCommand{Action: "next"})
	if notice == nil || notice.Task != first.ID || !notice.RewriteAvailable {
		t.Fatalf("first retry notice: %+v", notice)
	}
	f.runtime(mainRuntimeCommand{Action: "handled", ID: notice.ID})

	turn = f.ownerTurn("Please inspect the file as offered")
	const read = `{"tool":"read","target":"routine-notes.md"}`
	second := projectRewriteTask(t, post(turn.ID, "rewrite-two", "/project-actions/"+first.ID+"/rewrite", read))
	if _, err := f.s.SetProjectRule(ProjectRule{ID: readRule.ID}, true, luiz); err != nil {
		t.Fatal(err)
	}
	f.s.Tick()
	f.runtime(mainRuntimeCommand{Action: "finish", ID: turn.ID, Text: "Check the action result"})
	_, notice, _ = f.runtime(mainRuntimeCommand{Action: "next"})
	if notice == nil || notice.Task != second.ID || notice.Channel != ch.ID || notice.RewriteAvailable ||
		!strings.Contains(notice.Summary, "Two project action rewrites failed") {
		t.Fatalf("exhaustion must be owner-visible without a third retry: %+v", notice)
	}
	var result Task
	f.request(f.main, "GET", "/project-actions/"+second.ID, nil, &result)
	if result.Status != TaskFailed || result.Reply != "" || !strings.Contains(result.Note, "no standing rule") ||
		result.ProjectJob.Rewrite.Attempt != maxProjectRewrites || result.ProjectJob.Rewrite.Pattern != nil {
		t.Fatalf("second rewrite inherited the old read permission: %+v", result)
	}
	if got := projectRewriteRequest(handler, f.owner, "", "", "/project-actions/"+second.ID+"/rewrite", read); got.Code != http.StatusBadRequest {
		t.Fatalf("third rewrite request: %d %s", got.Code, got.Body)
	}
	if data, err := os.ReadFile(filepath.Join(dir, filename)); err != nil || string(data) != "our current notes" {
		t.Fatalf("rewrite changed the blocked source file: %q %v", data, err)
	}
}

func TestProjectRewriteSurvivesRestartAndOwnerRetryNeedsFreshRemovalApproval(t *testing.T) {
	f := newContinuityFixture(t)
	f.runtime(mainRuntimeCommand{Action: "start"})
	dir := configureTestProject(t, f.s)
	ch, err := f.s.CreateChannel("docs", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	const filename = "delete-me.md"
	fixtureFile(t, dir, filename, "ordinary file")
	projectRule(t, f.s, dir, "remove", filename)
	turn := f.ownerTurn("Remove the file")
	initial := `{"action":{"tool":"remove","target":"./delete-me.md"}}`
	orig := projectRewriteTask(t, projectRewriteRequest(f.s.Handler(), f.main, turn.ID, "initial", "/channels/"+ch.ID+"/tasks", initial))
	f.runtime(mainRuntimeCommand{Action: "finish", ID: turn.ID, Text: "The path is blocked"})
	oldToken := f.main
	if err := f.s.Stop(f.session.ID); err != nil {
		t.Fatal(err)
	}
	otherOwner, _, err := f.s.cfg.Auth.Issue("different device", auth.Owner)
	if err != nil {
		t.Fatal(err)
	}
	cfg := f.s.cfg
	cfg.Host = newFakeHost()
	cfg.Auth, err = auth.Open(filepath.Join(cfg.StateDir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	f.s, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.s.StopVocab)
	f.terminal = cfg.Host.(*fakeHost)
	replacement, err := f.s.StartSession("main", "", "main", luiz)
	if err != nil {
		t.Fatal(err)
	}
	f.useMain(replacement)
	f.runtime(mainRuntimeCommand{Action: "start"})
	f.s.Tick()
	_, notice, _ := f.runtime(mainRuntimeCommand{Action: "next"})
	if notice == nil || notice.Task != orig.ID || !notice.RewriteAvailable || strings.Contains(notice.Summary, filename) {
		t.Fatalf("offer was lost or no longer scoped after restart: %+v", notice)
	}
	f.s.mu.Lock()
	approvals := len(f.s.projectApprovals)
	f.s.mu.Unlock()
	if approvals != 0 {
		t.Fatal("a restart submitted the pending offer")
	}
	path := "/project-actions/" + orig.ID
	for _, token := range []string{f.main, oldToken} {
		if status, body := f.do(token, "GET", path, nil); status == http.StatusOK || strings.Contains(body, filename) {
			t.Fatalf("a different Main actor read the offer: %d %s", status, body)
		}
	}
	if status, body := f.do(f.main, "GET", "/history/source?id="+notice.ID, nil); status != http.StatusOK || strings.Contains(body, filename) {
		t.Fatalf("replacement learned the scoped offer through history: %d %s", status, body)
	}
	turn = f.ownerTurn("Retry the offered removal")
	const retry = `{"tool":"remove","target":"delete-me.md"}`
	handler := f.s.Handler()
	if w := projectRewriteRequest(handler, f.main, turn.ID, "replace", path+"/rewrite", retry); w.Code != http.StatusForbidden {
		t.Fatalf("the replacement Main actor submitted the old offer: %d %s", w.Code, w.Body)
	}
	if w := projectRewriteRequest(handler, otherOwner, "", "", path+"/rewrite", retry); w.Code != http.StatusForbidden {
		t.Fatalf("a different owner device submitted the offer: %d %s", w.Code, w.Body)
	}
	if w := projectRewriteRequest(handler, f.agent, "", "", path+"/rewrite", retry); w.Code != http.StatusForbidden {
		t.Fatalf("a worker token submitted the offer: %d %s", w.Code, w.Body)
	}
	var recovered Task
	f.request(f.owner, "GET", path, nil, &recovered)
	if !recovered.pendingProjectRewrite() || recovered.ProjectJob.Rewrite.Pattern.Target != filename {
		t.Fatalf("owner cannot recover the persisted rewrite: %+v", recovered)
	}
	child := projectRewriteTask(t, projectRewriteRequest(handler, f.owner, "", "", path+"/rewrite", retry))
	if child.Origin != OriginLuiz {
		t.Fatalf("an owner's direct retry was attributed to %q", child.Origin)
	}
	f.s.Tick()
	if got := mustTask(t, f.s, child.ID); got.Status != TaskWaiting {
		t.Fatalf("removal did not require fresh approval: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, filename)); err != nil {
		t.Fatalf("file changed before explicit removal approval: %v", err)
	}
	f.s.mu.Lock()
	for _, p := range f.s.projectApprovals {
		if p.task.ID == child.ID {
			_, err = f.s.answerProjectLocked(p, false, false, child.ProjectJob.Actor)
			break
		}
	}
	f.s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	var denied Task
	f.request(f.owner, "GET", "/project-actions/"+child.ID, nil, &denied)
	if denied.Status != TaskFailed || denied.pendingProjectRewrite() || !strings.Contains(denied.Note, "declined") {
		t.Fatalf("owner denial offered a workaround: %+v", denied)
	}
}

func TestProjectRewriteRejectsProtectedAndAmbiguousInputs(t *testing.T) {
	s, _, dir := projectFixture(t)
	a := newAPICaller(t, s)
	ch, err := s.CreateChannel("docs", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	path := "/channels/" + ch.ID + "/tasks"
	for _, name := range []string{"pRoJeCt.PeRmIsSiOnS/rows", "Audit_-Log.json", "PoLiCy_Rules.md", "api-key.go", "confidential.md"} {
		contents := "an ordinary example"
		if name == "confidential.md" {
			contents = `{"password":"fixture-private-value"}`
		}
		fixtureFile(t, dir, name, contents)
		projectRule(t, s, dir, "read", name)
	}
	fixtureFile(t, dir, "README.md", "ordinary file")
	projectRule(t, s, dir, "read", "README.md")
	projectRule(t, s, dir, "read", "linked.md")
	if err := os.Symlink("README.md", filepath.Join(dir, "linked.md")); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{
		"./pRoJeCt.PeRmIsSiOnS/rows", "./Audit_-Log.json", "./PoLiCy_Rules.md", "./api-key.go", "./confidential.md",
		"./linked.md", "./missing.md", "./.git/config", "./%2e%2e/README.md", "./a/../README.md", "./a//README.md",
		"././README.md", "../README.md", "./README.md ", "/README.md", dir + "/../README.md",
	} {
		code, body := a.do(a.owner, "POST", path, map[string]any{"action": ProjectAction{Tool: "read", Target: target}})
		if code != http.StatusBadRequest || !strings.Contains(body, errProjectInput.Error()) || strings.Contains(body, target) {
			t.Fatalf("ineligible input %q returned %d %s", target, code, body)
		}
	}
	if code, body := a.do(a.owner, "POST", path, map[string]any{"action": ProjectAction{Tool: "read", Target: "./README.md"}, "heard": "text"}); code != http.StatusBadRequest {
		t.Fatalf("ambiguous action wrapper: %d %s", code, body)
	}
	if tasks, err := s.ChannelTasks(ch.ID); err != nil || len(tasks) != 0 {
		t.Fatalf("ineligible action persisted a candidate: %+v %v", tasks, err)
	}
}

func TestProjectRewritePinsTheOpenedWorkspace(t *testing.T) {
	s, _, dir := projectFixture(t)
	a := newAPICaller(t, s)
	ch, err := s.CreateChannel("docs", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	projectRule(t, s, dir, "write", "new.md")
	handler := s.Handler()
	const initial = `{"action":{"tool":"write","target":"./new.md","content":"expected file contents"}}`
	orig := projectRewriteTask(t, projectRewriteRequest(handler, a.owner, "", "", "/channels/"+ch.ID+"/tasks", initial))
	if !orig.pendingProjectRewrite() {
		t.Fatalf("missing write offer: %+v", orig)
	}
	const retry = `{"tool":"write","target":"new.md","content":"expected file contents"}`
	child := projectRewriteTask(t, projectRewriteRequest(handler, a.owner, "", "", "/project-actions/"+orig.ID+"/rewrite", retry))
	s.mu.Lock()
	stored := s.findTaskLocked(child.ID)
	where, err := s.projectWhereLocked(stored)
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A replacement after the projectWhereLocked check has to be caught
	// when the broker opens the directory, before it accesses a file.
	s.mu.Lock()
	root, err := stored.openProjectWorkspace(where)
	s.mu.Unlock()
	if err == nil {
		root.Close()
		t.Fatal("the broker opened a replacement checkout for the rewritten write")
	}
	s.Tick()
	if ret := mustTask(t, s, child.ID); ret.Status != TaskFailed || !strings.Contains(ret.Note, "workspace changed") {
		t.Fatalf("replacement checkout was not rejected: %+v", ret)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.md")); !os.IsNotExist(err) {
		t.Fatalf("replacement workspace received a write: %v", err)
	}
}

func TestProjectRewriteDoesNotOfferAnotherActionAfterWriteFailure(t *testing.T) {
	s, _, dir := projectFixture(t)
	a := newAPICaller(t, s)
	ch, err := s.CreateChannel("docs", dir, "", "project", luiz)
	if err != nil {
		t.Fatal(err)
	}
	projectRule(t, s, dir, "write", "new.md")
	handler := s.Handler()
	const initial = `{"action":{"tool":"write","target":"./new.md","content":"new notes"}}`
	orig := projectRewriteTask(t, projectRewriteRequest(handler, a.owner, "", "", "/channels/"+ch.ID+"/tasks", initial))
	if !orig.pendingProjectRewrite() {
		t.Fatalf("missing write offer: %+v", orig)
	}
	const retry = `{"tool":"write","target":"new.md","content":"new notes"}`
	child := projectRewriteTask(t, projectRewriteRequest(handler, a.owner, "", "", "/project-actions/"+orig.ID+"/rewrite", retry))
	fixtureFile(t, dir, "new.md", "concurrent creation")
	s.Tick()
	var failed Task
	code, body := a.do(a.owner, http.MethodGet, "/project-actions/"+child.ID, nil)
	if code != http.StatusOK || json.Unmarshal([]byte(body), &failed) != nil || failed.pendingProjectRewrite() ||
		failed.Status != TaskFailed || !strings.Contains(failed.Note, "without replacing") {
		t.Fatalf("execution failure was treated as an eligible rewrite: %d %s", code, body)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "new.md")); err != nil || string(data) != "concurrent creation" {
		t.Fatalf("rewrite replaced a file created after the offer: %q %v", data, err)
	}
}
