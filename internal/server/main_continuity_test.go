package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/backup"
	"switchboard/internal/native"
)

type continuityFixture struct {
	t *testing.T
	apiCaller
	terminal *fakeHost
	session  Session
}

func newContinuityFixture(t *testing.T) *continuityFixture {
	t.Helper()
	s, h, main, store := withMain(t)
	owner, _, err := store.Issue("fixture owner", auth.Owner)
	if err != nil {
		t.Fatal(err)
	}
	f := &continuityFixture{t: t, apiCaller: apiCaller{t: t, s: s, owner: owner, agent: store.AgentToken("worker")}, terminal: h}
	f.useMain(main)
	return f
}

func (f *continuityFixture) useMain(main Session) {
	f.t.Helper()
	f.session = main
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(main.Log), "secrets", "client.json"))
	if err != nil {
		f.t.Fatal(err)
	}
	var client struct{ Token string }
	if err := json.Unmarshal(raw, &client); err != nil || client.Token == "" {
		f.t.Fatal("missing Main fixture token")
	}
	f.main = client.Token
}

func (f *continuityFixture) runtime(command mainRuntimeCommand) (string, *mainNotice, bool) {
	f.t.Helper()
	code, body := f.do(f.main, "POST", "/main/runtime", command)
	if code != 200 {
		f.t.Fatalf("runtime %s: %d %s", command.Action, code, body)
	}
	var out struct {
		Block      string
		Notice     *mainNotice
		Reconciled bool
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		f.t.Fatal(err)
	}
	return out.Block, out.Notice, out.Reconciled
}

func (f *continuityFixture) request(tok, method, path string, body, out any) {
	f.t.Helper()
	code, b := f.do(tok, method, path, body)
	if code != 200 {
		f.t.Fatalf("%s %s: %d %s", method, path, code, b)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(b), out); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *continuityFixture) ownerTurn(text string) Task {
	f.t.Helper()
	f.terminal.set(f.session.Terminal, "> ")
	f.s.Tick()
	var turn Task
	f.request(f.owner, "POST", "/sessions/"+f.session.ID+"/messages", map[string]string{"text": text}, &turn)
	f.s.Tick()
	if got := mustTask(f.t, f.s, turn.ID); got.Status != TaskRunning {
		f.t.Fatalf("owner turn not delivered: %+v", got)
	}
	f.runtime(mainRuntimeCommand{Action: "claim", ID: turn.ID})
	return turn
}

func (f *continuityFixture) work(session, channel string) *Task {
	f.t.Helper()
	t := &Task{ID: newID("t"), Origin: OriginMain, Session: session, Channel: channel, Created: time.Now(), Status: TaskRunning}
	f.s.mu.Lock()
	f.s.reg.Tasks = append(f.s.reg.Tasks, t)
	f.s.emit(Event{Type: "task.status", Session: session, Channel: channel, Task: t.ID, Status: t.Status})
	f.s.saveLocked()
	f.s.mu.Unlock()
	return t
}

func (f *continuityFixture) finish(t *Task, status, reply, note string) {
	f.s.mu.Lock()
	f.s.finishLocked(t, status, reply, note)
	f.s.saveLocked()
	f.s.mu.Unlock()
}

func TestMainContinuityReplayRestoreAndReplacement(t *testing.T) {
	f := newContinuityFixture(t)
	f.s.mu.Lock()
	ch := &Channel{ID: "cdocs", Name: "docs", Repo: "/project/docs"}
	f.s.reg.Channels = append(f.s.reg.Channels, ch)
	f.s.mu.Unlock()
	a := f.work("sworker", "")
	b := f.work("sowner-only", ch.ID)
	f.request(f.owner, "POST", "/main/memory", MainMemory{Scope: "global", Topic: "report-style", Text: "Keep reports concise."}, nil)
	block, _, _ := f.runtime(mainRuntimeCommand{Action: "start"})
	for _, want := range []string{a.ID, b.ID, ch.ID, "Keep reports concise."} {
		if !strings.Contains(block, want) {
			t.Fatalf("bootstrap lacks %s: %s", want, block)
		}
	}
	if strings.Contains(block, "sowner-only") {
		t.Fatal("Main received a private channel worker ID")
	}

	// Finish one during compaction and lose the optional cursor and summary.
	f.finish(a, TaskDone, "build operation complete", "")
	f.s.mu.Lock()
	m := f.s.mainStateLocked()
	m.Cursor = json.RawMessage(`{"seq":"bad"}`)
	delete(m.Notices, "result:"+a.ID)
	f.s.mu.Unlock()
	block, _, gap := f.runtime(mainRuntimeCommand{Action: "refresh"})
	if !gap || !strings.Contains(block, "build operation complete") || strings.Contains(block, `"task":"`+a.ID+`","session":"sworker","status":"running"`) {
		t.Fatalf("refresh did not rebuild current state: gap=%v %s", gap, block)
	}
	_, next, _ := f.runtime(mainRuntimeCommand{Action: "next"})
	if next == nil || next.Task != a.ID {
		t.Fatalf("first completion = %+v", next)
	}
	if err := f.s.Stop(f.session.ID); err != nil {
		t.Fatal(err)
	}
	f.finish(b, TaskFailed, "", "tests failed while Main was away")

	// Restore the normal backup without events or terminal folders.
	paths := backup.Paths{State: f.s.cfg.StateDir, Config: t.TempDir(), Channels: t.TempDir()}
	archive, err := backup.Create(backup.Options{Paths: paths, Out: filepath.Join(t.TempDir(), "switchboard.tar.gz")})
	if err != nil {
		t.Fatal(err)
	}
	dest := backup.Paths{State: t.TempDir(), Config: t.TempDir(), Channels: t.TempDir()}
	if _, err := backup.Restore(backup.RestoreOptions{Paths: dest, Archive: archive.Path, Schemas: map[string]int{"registry.json": RegistrySchema, "auth.json": 1, "machines.json": 1}}); err != nil {
		t.Fatal(err)
	}
	cfg := f.s.cfg
	cfg.StateDir = dest.State
	cfg.Auth, err = auth.Open(filepath.Join(dest.State, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Host = newFakeHost()
	restored, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restored.StopVocab)
	f.s, f.terminal = restored, cfg.Host.(*fakeHost)
	replacement, err := f.s.StartSession("main", "", "main", luiz)
	if err != nil {
		t.Fatal(err)
	}
	f.useMain(replacement)
	block, _, gap = f.runtime(mainRuntimeCommand{Action: "start"})
	if !gap || !strings.Contains(block, "Keep reports concise.") || strings.Contains(block, "sowner-only") {
		t.Fatalf("replacement bootstrap after gap: %s", block)
	}
	for _, task := range []*Task{a, b} {
		_, notice, _ := f.runtime(mainRuntimeCommand{Action: "next"})
		if notice == nil || notice.Task != task.ID {
			t.Fatalf("pending completion for %s = %+v", task.ID, notice)
		}
		cmd := mainRuntimeCommand{Action: "handled", ID: notice.ID, Text: notice.Status + " " + task.ID}
		f.runtime(cmd)
		f.runtime(cmd)
	}
	f.s.mu.Lock()
	f.s.mainStateLocked().Cursor = nil
	f.s.mu.Unlock()
	f.runtime(mainRuntimeCommand{Action: "refresh"})
	if _, notice, _ := f.runtime(mainRuntimeCommand{Action: "next"}); notice != nil {
		t.Fatalf("duplicate replay: %+v", notice)
	}
	count := 0
	for _, task := range f.s.reg.Tasks {
		if strings.HasPrefix(task.MainReplyTo, "result:") {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("%d result bubbles, want 2", count)
	}
}

func TestMainContinuityClaimsAndReconcilesDispatch(t *testing.T) {
	f := newContinuityFixture(t)
	worker, err := f.s.StartSession("fake", t.TempDir(), "worker", luiz)
	if err != nil {
		t.Fatal(err)
	}
	turn := f.ownerTurn("please run the worker check")
	send := func(op, path string, raw string) (int, string) {
		r := httptest.NewRequest("POST", path, strings.NewReader(raw))
		r.Header.Set("Authorization", "Bearer "+f.main)
		r.Header.Set(mainTurnHeader, turn.ID)
		r.Header.Set(mainOpHeader, op)
		resp := httptest.NewRecorder()
		f.s.Handler().ServeHTTP(resp, r)
		return resp.Code, resp.Body.String()
	}
	path := "/sessions/" + worker.ID + "/messages"
	code, body := send("stable-send", path, `{"text":"check fixture"}`)
	var work Task
	if code != 200 || json.Unmarshal([]byte(body), &work) != nil || work.MainTurn != turn.ID {
		t.Fatalf("dispatch %d %s", code, body)
	}
	code, body = send("stable-send", path, `{"text":"check fixture"}`)
	if code != 409 || !strings.Contains(body, work.ID) {
		t.Fatalf("repeated dispatch %d %s", code, body)
	}

	// Checkpoint the intent, then simulate interruption before its outcome.
	req := httptest.NewRequest("POST", "/sessions/"+worker.ID+"/interrupt", nil)
	req.Header.Set(mainTurnHeader, turn.ID)
	req.Header.Set(mainOpHeader, "in-flight")
	c := auth.Caller{Role: auth.Main, Device: f.session.MainDevice}
	if _, err := f.s.bindMainDispatch(c, req); err != nil {
		t.Fatal(err)
	}
	if code, _ := f.do(f.main, "POST", "/main/runtime", mainRuntimeCommand{Action: "finish", ID: turn.ID, Text: "success"}); code == 200 {
		t.Fatal("an unresolved mutation was reported as success")
	}
	f.runtime(mainRuntimeCommand{Action: "start"})
	_, notice, _ := f.runtime(mainRuntimeCommand{Action: "next"})
	if notice == nil || notice.ID != "turn:"+turn.ID || !strings.Contains(notice.Summary, work.ID) ||
		!strings.Contains(notice.Summary, "uncertain") || !strings.Contains(notice.Summary, "before retrying") {
		t.Fatalf("interrupted turn = %+v", notice)
	}
	f.runtime(mainRuntimeCommand{Action: "handled", ID: notice.ID})
	f.runtime(mainRuntimeCommand{Action: "start"})
	if code, _ := send("in-flight", req.URL.Path, `{}`); code != 409 {
		t.Fatalf("old turn retried: %d", code)
	}
	tasks, _ := f.s.Tasks(worker.ID)
	if len(tasks) != 1 || tasks[0].ID != work.ID {
		t.Fatalf("unexpected dispatch replay: %+v", tasks)
	}
}

func TestMainHistoryScopeBoundsRetentionAndMemoryDeletion(t *testing.T) {
	f := newContinuityFixture(t)
	turn := f.ownerTurn("I prefer concise summaries")
	var inferred MainMemory
	pref := map[string]string{"turn": turn.ID, "scope": "global", "topic": "report-style", "text": "I prefer concise summaries"}
	f.request(f.main, "POST", "/main/memory/inferred", pref, &inferred)
	if inferred.Kind != "inferred" || inferred.Source != "turn:"+turn.ID {
		t.Fatalf("inference: %+v", inferred)
	}
	if code, _ := f.do(f.main, "POST", "/main/memory", MainMemory{Scope: "global", Topic: "report-style", Text: "forged"}); code != 403 {
		t.Fatalf("forged owner decision: %d", code)
	}
	f.request(f.owner, "POST", "/main/memory", MainMemory{Scope: "global", Topic: "report-style", Text: "Send a detailed summary."}, nil)
	var visible []MainMemory
	f.request(f.owner, "GET", "/main/memory", nil, &visible)
	if len(visible) != 2 || !visible[1].SourceRetained || visible[1].Excerpt == "" {
		t.Fatalf("owner review: %+v", visible)
	}
	block, _, _ := f.runtime(mainRuntimeCommand{Action: "refresh"})
	if !strings.Contains(block, "Send a detailed summary.") || strings.Contains(block, "I prefer concise summaries") {
		t.Fatalf("preference precedence: %s", block)
	}
	f.request(f.owner, "DELETE", "/main/memory/"+inferred.ID, nil, nil)
	pref["topic"] = "different-topic"
	if code, body := f.do(f.main, "POST", "/main/memory/inferred", pref); code == 200 || !strings.Contains(body, "deleted") {
		t.Fatalf("deleted evidence was inferred again: %d %s", code, body)
	}
	f.runtime(mainRuntimeCommand{Action: "refresh"})

	now := time.Now()
	f.s.mu.Lock()
	ch := &Channel{ID: "cprivate", Name: "private", Repo: "/project/private"}
	sess := &Session{ID: "sprivate", Agent: "fake", Channel: ch.ID, Mode: ModeStructured, Status: SessExited, Log: filepath.Join(f.s.cfg.StateDir, "sessions", "sprivate", "terminal.log"), Created: now, Updated: now}
	f.s.reg.Channels = append(f.s.reg.Channels, ch)
	f.s.reg.Sessions = append(f.s.reg.Sessions, sess)
	if err := os.MkdirAll(filepath.Dir(sess.Log), 0o700); err != nil {
		t.Fatal(err)
	}
	j, err := f.s.journalLocked(sess)
	if err != nil {
		t.Fatal(err)
	}
	j.Lock()
	j.Add(native.Op{Op: "add", Item: native.Item{"id": "x1", "type": "assistant_text", "text": "Internal ERR_PRIVATE alongside sk-ant-test-secret", "started": now.Format(time.RFC3339Nano)}})
	if err := j.Flush(0); err != nil {
		t.Fatal(err)
	}
	j.Unlock()
	for i := 0; i < 22; i++ {
		f.s.reg.Tasks = append(f.s.reg.Tasks, &Task{ID: fmt.Sprintf("tquery%02d", i), Session: f.session.ID, Status: TaskDone,
			Created: now.Add(time.Duration(i) * time.Second), Text: "ERR_PUBLIC sk-ant-test-secret"})
	}
	f.s.reg.Tasks = append(f.s.reg.Tasks, &Task{ID: "tnear", Session: f.session.ID, Status: TaskDone, Created: now, Text: "ERR_PUBLIC_EXTRA"})
	f.s.saveLocked()
	f.s.mu.Unlock()
	query := func(token, term, filters string) historyPage {
		t.Helper()
		var page historyPage
		f.request(token, "GET", "/history/search?q="+url.QueryEscape(term)+filters, nil, &page)
		return page
	}
	q := "&exact=true&session=" + f.session.ID
	page := query(f.main, "ERR_PUBLIC", q)
	if len(page.Hits) != 20 || page.Next == "" || page.Hits[0].Task != "tquery21" ||
		strings.Contains(page.Hits[0].Excerpt, "test-secret") {
		t.Fatalf("first search page: %+v", page)
	}
	if page2 := query(f.main, "ERR_PUBLIC", q+"&after="+page.Next); len(page2.Hits) != 2 || page2.Next != "" || page2.Hits[0].Task != "tquery01" {
		t.Fatalf("second page: %+v", page2)
	}
	if page := query(f.main, "ERR_PRIVATE", "&channel="+ch.ID); len(page.Hits) != 0 {
		t.Fatal("private channel result leaked to Main")
	}
	ownerHits := query(f.owner, "ERR_PRIVATE", "&channel="+ch.ID+"&project="+url.QueryEscape(ch.Repo)+"&from="+url.QueryEscape(now.Add(-time.Second).Format(time.RFC3339Nano)))
	if len(ownerHits.Hits) != 1 || strings.Contains(ownerHits.Hits[0].Excerpt, "test-secret") {
		t.Fatalf("owner transcript search: %+v", ownerHits)
	}
	source := "/history/source?id=" + url.QueryEscape(ownerHits.Hits[0].ID)
	if code, _ := f.do(f.main, "GET", source, nil); code == 200 {
		t.Fatal("Main resolved the private source ID")
	}
	var hit historyEntry
	f.request(f.owner, "GET", source, nil, &hit)
	if hit.ID != ownerHits.Hits[0].ID || !strings.Contains(hit.Excerpt, "[redacted]") {
		t.Fatalf("owner source: %+v", hit)
	}
	if code, _ := f.do(f.main, "GET", "/history/search?q=sk-ant-test-secret", nil); code == 200 {
		t.Fatal("protected search term accepted")
	}

	// Loading an older snapshot that still contains the expired journal must
	// apply the current retention before candidates or references are exposed.
	f.s.mu.Lock()
	sess.Updated = now.Add(-15 * 24 * time.Hour)
	f.s.saveLocked()
	f.s.mu.Unlock()
	restarted, err := New(f.s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restarted.StopVocab)
	f.s = restarted
	if code, _ := f.do(f.owner, "GET", source, nil); code == 200 {
		t.Fatal("expired source returned after restart")
	}
	if page := query(f.owner, "ERR_PRIVATE", ""); len(page.Hits) != 0 {
		t.Fatal("expired transcript returned after restart")
	}
	if code, body := f.do(f.main, "POST", "/main/memory/inferred", pref); code == 200 || !strings.Contains(body, "deleted") {
		t.Fatalf("tombstone lost after restart: %d %s", code, body)
	}
}

func TestMainBootstrapIsBoundedAndOverflowIsAddressable(t *testing.T) {
	f := newContinuityFixture(t)
	f.s.mu.Lock()
	for i := 0; i < 180; i++ {
		f.s.reg.Tasks = append(f.s.reg.Tasks, &Task{ID: fmt.Sprintf("t%04d", i), Origin: OriginMain, Session: "sworker", Status: TaskRunning, Created: time.Now()})
	}
	f.s.mu.Unlock()
	block, _, _ := f.runtime(mainRuntimeCommand{Action: "start"})
	if len([]byte(block)) > mainBootstrapLimit || !strings.Contains(block, "work:t0000") || strings.Contains(block, "work:t0179") {
		t.Fatalf("bootstrap has %d bytes", len(block))
	}
	var found mainWork
	f.request(f.main, "GET", "/history/source?id=work:t0179", nil, &found)
	if found.ID != "work:t0179" || found.Status != TaskRunning {
		t.Fatalf("overflow ref: %+v", found)
	}
	var page struct {
		Entries []mainWork
		Next    string
	}
	f.request(f.main, "GET", "/main/work", nil, &page)
	if len(page.Entries) != 20 || page.Next == "" {
		t.Fatalf("working page: %+v", page)
	}
}

func TestMainResultSurvivesRetentionWithoutExposingExpiredSource(t *testing.T) {
	f := newContinuityFixture(t)
	f.runtime(mainRuntimeCommand{Action: "start"})
	work := f.work("sgone", "")
	f.finish(work, TaskDone, "unhandled retained summary", "")
	f.s.mu.Lock()
	old := time.Now().Add(-15 * 24 * time.Hour)
	work.Ended = &old
	f.s.mu.Unlock()
	if _, err := f.s.Prune(time.Now()); err != nil {
		t.Fatal(err)
	}
	_, pending, _ := f.runtime(mainRuntimeCommand{Action: "next"})
	if pending == nil || pending.Task != work.ID || pending.Source != "" || pending.Summary != "" {
		t.Fatalf("expired result metadata: %+v", pending)
	}
	f.runtime(mainRuntimeCommand{Action: "handled", ID: pending.ID})
	if data, err := os.ReadFile(f.s.cfg.registryPath()); err != nil || bytes.Contains(data, []byte("unhandled retained summary")) {
		t.Fatal("expired result content reappeared in the registry")
	}
}

func TestMainContinuityLegacyUpgradeNegotiatesBeforeOwnerMarkers(t *testing.T) {
	f := newContinuityFixture(t)
	restarted, err := New(f.s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restarted.StopVocab)
	f.s = restarted
	f.terminal.set(f.session.Terminal, "> ")
	f.s.Tick()
	var legacy Task
	f.request(f.owner, "POST", "/sessions/"+f.session.ID+"/messages", map[string]string{"text": "legacy turn"}, &legacy)
	f.s.Tick()
	if got := f.terminal.pasted[len(f.terminal.pasted)-1]; got != "[voice] legacy turn" {
		t.Fatalf("legacy Main received %q", got)
	}
	if _, err := f.s.Speak(f.session.ID, "legacy reply"); err != nil {
		t.Fatal(err)
	}
	f.runtime(mainRuntimeCommand{Action: "start"})
	next := f.ownerTurn("negotiated turn")
	if got := f.terminal.pasted[len(f.terminal.pasted)-1]; !strings.HasPrefix(got, "[switchboard owner turn "+next.ID+"]\n") {
		t.Fatalf("negotiated Main received %q", got)
	}
}

func TestMainContinuityPublishedVoiceRepliesRemainInReplayOrder(t *testing.T) {
	f := newContinuityFixture(t)
	turn := f.ownerTurn("Run the check")
	f.s.mu.Lock()
	f.s.jobs = append(f.s.jobs, &voiceJob{Task: turn.ID, Main: f.session.ID})
	after := f.s.reg.Seq
	f.s.mu.Unlock()
	events, cancel := f.s.Subscribe()
	defer cancel()
	f.runtime(mainRuntimeCommand{Action: "finish", ID: turn.ID, Text: "It's done."})
	var live, replay []Event
	for len(events) > 0 {
		live = append(live, <-events)
	}
	_, gap := f.s.replayEvents(after, func(e Event) bool { replay = append(replay, e); return true })
	if gap || len(replay) != 3 || len(live) != 3 {
		t.Fatalf("voice live=%+v replay=%+v gap=%v", live, replay, gap)
	}
	for i, kind := range []string{"speak", "task.done", "voice.job"} {
		if replay[i].Type != kind || replay[i].Seq != after+int64(i)+1 || live[i].Seq != replay[i].Seq {
			t.Fatalf("event %d live=%+v replay=%+v", i, live[i], replay[i])
		}
	}
}

func TestMainHistoryProjectResultPreservesActorAndChannelFinalPrivacy(t *testing.T) {
	f := newContinuityFixture(t)
	c := &Channel{ID: "cprivate", Name: "private"}
	now := time.Now()
	f.s.mu.Lock()
	f.s.reg.Channels = append(f.s.reg.Channels, c)
	f.s.reg.Tasks = append(f.s.reg.Tasks,
		&Task{ID: "tproject", Origin: OriginMain, Channel: c.ID, Status: TaskDone, Created: now, Ended: &now, Reply: "RAW_PROJECT_SECRET_123",
			MainTurn: "towner", ProjectJob: &projectJob{Actor: f.session.MainDevice, Action: ProjectAction{Tool: "read", Target: "filename"}}},
		&Task{ID: "tprivate", Origin: OriginMain, Channel: c.ID, Status: TaskDone, Created: now, Ended: &now, Final: "PRIVATE_CHANNEL_FINAL_123"},
	)
	f.s.saveLocked()
	f.s.mu.Unlock()
	path := "/history/source?id=project-result:tproject"
	if code, body := f.do(f.main, "GET", path, nil); code != 200 || !strings.Contains(body, "RAW_PROJECT_SECRET_123") {
		t.Fatalf("original actor has no raw lookup: %d %s", code, body)
	}
	if code, body := f.do(f.owner, "GET", path, nil); code != 200 || !strings.Contains(body, "RAW_PROJECT_SECRET_123") {
		t.Fatalf("owner has no raw lookup: %d %s", code, body)
	}
	if err := f.s.Stop(f.session.ID); err != nil {
		t.Fatal(err)
	}
	next, err := f.s.StartSession("main", "", "main", luiz)
	if err != nil {
		t.Fatal(err)
	}
	f.useMain(next)
	if code, body := f.do(f.main, "GET", path, nil); code == 200 || strings.Contains(body, "RAW_PROJECT_SECRET_123") {
		t.Fatalf("replacement gained raw lookup: %d %s", code, body)
	}
	for _, secret := range []string{"RAW_PROJECT_SECRET_123", "PRIVATE_CHANNEL_FINAL_123"} {
		var page historyPage
		f.request(f.main, "GET", "/history/search?q="+secret, nil, &page)
		if len(page.Hits) != 0 {
			t.Fatalf("Main search leaked %s", secret)
		}
		f.request(f.owner, "GET", "/history/search?q="+secret, nil, &page)
		if len(page.Hits) == 0 {
			t.Fatalf("owner could not search for %s", secret)
		}
	}
	_, body := f.do(f.main, "GET", "/history/source?id=summary:tprivate", nil)
	if strings.Contains(body, "PRIVATE_CHANNEL_FINAL_123") {
		t.Fatal("channel Final leaked through a summary source")
	}
}

func TestMainContinuityRebuildAtEqualCursorAndStableReplyID(t *testing.T) {
	f := newContinuityFixture(t)
	f.runtime(mainRuntimeCommand{Action: "start"})
	work := f.work("sworker", "")
	f.finish(work, TaskDone, "build succeeded", "")
	f.runtime(mainRuntimeCommand{Action: "refresh"})
	f.s.mu.Lock()
	f.s.mainStateLocked().Notices = nil
	f.s.mu.Unlock()
	_, notice, reconciled := f.runtime(mainRuntimeCommand{Action: "next"})
	if !reconciled || notice == nil || notice.Task != work.ID {
		t.Fatalf("equal cursor hid an unhandled task: %+v %v", notice, reconciled)
	}
	preAck, err := os.ReadFile(f.s.cfg.registryPath())
	if err != nil {
		t.Fatal(err)
	}
	cmd := mainRuntimeCommand{Action: "handled", ID: notice.ID, Text: "Recorded result"}
	f.runtime(cmd)
	replyID := mainReplyTaskID(notice.ID)
	if reply := f.s.findTaskLocked(replyID); reply == nil || reply.MainReplyTo != notice.ID {
		t.Fatalf("reply ID is not stable: %s", replyID)
	}
	if err := os.WriteFile(f.s.cfg.registryPath(), preAck, 0o600); err != nil {
		t.Fatal(err)
	}
	restored, err := New(f.s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restored.StopVocab)
	f.s = restored
	live, cancel := f.s.Subscribe()
	defer cancel()
	f.runtime(mainRuntimeCommand{Action: "start"})
	if _, pending, _ := f.runtime(mainRuntimeCommand{Action: "next"}); pending != nil {
		t.Fatalf("retained receipt did not prevent redelivery: %+v", pending)
	}
	f.runtime(cmd)
	for len(live) > 0 {
		if e := <-live; e.Type == "speak" && e.Task == replyID {
			t.Fatal("restore announced the retained result twice")
		}
	}
	if reply := f.s.findTaskLocked(replyID); reply == nil || reply.MainReplyTo != notice.ID {
		t.Fatalf("restore regenerated the reply ID: %s", replyID)
	}
	f.s.mu.Lock()
	var replies int
	for _, task := range f.s.reg.Tasks {
		if task.MainReplyTo == notice.ID {
			replies++
		}
	}
	f.s.mu.Unlock()
	if replies != 1 {
		t.Fatalf("restored replies = %d", replies)
	}
	journal, err := os.ReadFile(f.s.cfg.eventsPath())
	if err != nil {
		t.Fatal(err)
	}
	var announcements int
	for _, line := range bytes.Split(journal, []byte{'\n'}) {
		var event Event
		if json.Unmarshal(line, &event) == nil && event.Type == "speak" && event.Task == replyID {
			announcements++
		}
	}
	if announcements != 1 {
		t.Fatalf("retained result announcements = %d", announcements)
	}
}

func TestMainProjectDispatchDeduplicatesCanonicalTargetAfterLostReply(t *testing.T) {
	for _, dest := range []string{"worker", "channel"} {
		t.Run(dest, func(t *testing.T) {
			f := newContinuityFixture(t)
			dir := configureTestProject(t, f.s)
			var id, path string
			if dest == "worker" {
				w, err := f.s.StartSession("project", dir, "alias", luiz)
				if err != nil {
					t.Fatal(err)
				}
				id, path = w.ID, "/sessions/%s/messages"
			} else {
				ch, err := f.s.CreateChannel("alias", dir, "", "project", luiz)
				if err != nil {
					t.Fatal(err)
				}
				id, path = ch.ID, "/channels/%s/tasks"
			}
			turn := f.ownerTurn("Create a new notes file")
			do := func(ref, op string) *httptest.ResponseRecorder {
				req := httptest.NewRequest("POST", fmt.Sprintf(path, ref), strings.NewReader(`{"action":{"tool":"write","target":"notes.txt","content":"fixture"}}`))
				req.Header.Set("Authorization", "Bearer "+f.main)
				req.Header.Set(mainTurnHeader, turn.ID)
				req.Header.Set(mainOpHeader, op)
				response := httptest.NewRecorder()
				f.s.Handler().ServeHTTP(response, req)
				return response
			}
			lost := do("alias", "name-intent")
			if lost.Code != 200 {
				t.Fatalf("first dispatch: %d %s", lost.Code, lost.Body)
			}
			retry := do(id, "id-intent")
			if retry.Code != 200 {
				t.Fatalf("retry: %d %s", retry.Code, retry.Body)
			}
			var first, second Task
			if json.Unmarshal(lost.Body.Bytes(), &first) != nil || json.Unmarshal(retry.Body.Bytes(), &second) != nil ||
				first.ID == "" || first.ID != second.ID {
				t.Fatalf("retry produced another task: %s %s", lost.Body, retry.Body)
			}
			f.s.mu.Lock()
			defer f.s.mu.Unlock()
			var jobs int
			for _, task := range f.s.reg.Tasks {
				if task.ProjectJob != nil && task.MainTurn == turn.ID {
					jobs++
				}
			}
			if jobs != 1 {
				t.Fatalf("got %d jobs after retry, want one", jobs)
			}
		})
	}
}
