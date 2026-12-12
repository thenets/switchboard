package server

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/auth"
)

// apiCaller calls the API with a token, as the app, the main session or a
// worker would.
type apiCaller struct {
	t     *testing.T
	s     *Server
	owner string
	main  string
	agent string
}

func newAPICaller(t *testing.T, s *Server) *apiCaller {
	t.Helper()
	store, err := auth.Open(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	return &apiCaller{t: t, s: s, owner: ownerTok, main: mainTok, agent: store.AgentToken("s-worker")}
}

func (a *apiCaller) do(tok, method, path string, body any) (int, string) {
	var b bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&b).Encode(body)
	}
	r := httptest.NewRequest(method, path, &b)
	r.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	a.s.Handler().ServeHTTP(rec, r)
	return rec.Code, rec.Body.String()
}

func requestID(t *testing.T, body string) string {
	t.Helper()
	var out struct {
		Request ActionRequest
		Filed   bool
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.Request.ID == "" {
		t.Fatalf("no request in %s (%v)", body, err)
	}
	return out.Request.ID
}

// runningChannel is a channel with a live session working on a task.
func runningChannel(t *testing.T, s *Server, h *fakeHost, name string) (Channel, Session, Task) {
	t.Helper()
	ch, err := s.CreateChannel(name, t.TempDir(), "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	tk, _ := s.SendChannel(name, "work on it", "", "", mainCaller)
	tick(s)
	sess := channelSession(t, s, name)
	h.set(sess.Terminal, "> ")
	tick(s)
	if got := mustTask(t, s, tk.ID); got.Status != TaskRunning {
		t.Fatalf("task not running: %+v", got)
	}
	return ch, sess, tk
}

// Every request kind: main files it, the owner may not, a worker gets
// 403; only the owner answers; approving does it, declining leaves it.
func TestActionRequestRights(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	a := newAPICaller(t, s)
	docs, _, _ := runningChannel(t, s, h, "docs")
	s.CreateChannel("ops", t.TempDir(), "", "fake", luiz)
	sch, err := s.AddSchedule(ScheduleSpec{Channel: "ops", Text: "check", Every: "1h"}, mainCaller)
	if err != nil {
		t.Fatal(err)
	}
	queued, _ := s.SendChannel("ops", "later", "", "", mainCaller)

	cases := []struct{ kind, target string }{
		{ActStopChannel, "docs"},
		{ActArchiveChannel, "docs"},
		{ActDeleteSchedule, sch.ID},
		{ActCancelTask, queued.ID},
		{ActDeleteChannel, "ops"},
	}
	for _, c := range cases {
		body := map[string]string{"kind": c.kind, "target": c.target, "why": "done with it"}
		if code, _ := a.do(a.agent, "POST", "/requests", body); code != 403 {
			t.Fatalf("%s: a worker's token filed a request: %d", c.kind, code)
		}
		if code, b := a.do(a.owner, "POST", "/requests", body); code != 400 {
			t.Fatalf("%s: the owner filed a request: %d %s", c.kind, code, b)
		}
		code, b := a.do(a.main, "POST", "/requests", body)
		if code != 200 || !strings.Contains(b, `"filed":true`) {
			t.Fatalf("%s: main request: %d %s", c.kind, code, b)
		}
		id := requestID(t, b)
		if code, b := a.do(a.main, "POST", "/requests", body); code != 200 || !strings.Contains(b, `"filed":false`) || requestID(t, b) != id {
			t.Fatalf("%s: duplicate: %d %s", c.kind, code, b)
		}
		for _, verb := range []string{"approve", "deny"} {
			if code, _ := a.do(a.main, "POST", "/requests/"+id+"/"+verb, nil); code != 403 {
				t.Fatalf("%s: main may %s its own request: %d", c.kind, verb, code)
			}
			if code, _ := a.do(a.agent, "POST", "/requests/"+id+"/"+verb, nil); code != 403 {
				t.Fatalf("%s: a worker may %s: %d", c.kind, verb, code)
			}
		}
	}
	if n := len(eventsOf(t, s, "request.filed")); n != len(cases) {
		t.Fatalf("%d request.filed events, want %d", n, len(cases))
	}
	// Nothing happened yet.
	if c, _ := s.ChannelInfo("docs", luiz); c.Archived || c.Session == "" {
		t.Fatalf("a request acted before Luiz answered: %+v", c)
	}
	if mustTask(t, s, queued.ID).Status != TaskQueued {
		t.Fatal("a cancel request cancelled before Luiz answered")
	}

	// Both roles list them, oldest first.
	code, b := a.do(a.main, "GET", "/requests", nil)
	var list []ActionRequest
	json.Unmarshal([]byte(b), &list)
	if code != 200 || len(list) != len(cases) || list[0].Kind != ActStopChannel || list[0].Title != "Stop #docs's session?" {
		t.Fatalf("list: %d %+v", code, list)
	}
	if code, _ := a.do(a.agent, "GET", "/requests", nil); code != 403 {
		t.Fatal("a worker listed requests")
	}

	// Declined: nothing happens, the request goes.
	if code, b := a.do(a.owner, "POST", "/requests/"+list[0].ID+"/deny", nil); code != 200 {
		t.Fatalf("deny: %d %s", code, b)
	}
	if c, _ := s.ChannelInfo("docs", luiz); c.Session == "" {
		t.Fatal("denied stop stopped it")
	}
	ans := eventsOf(t, s, "request.answered")
	if len(ans) != 1 || ans[0].Status != "deny" || ans[0].Text != "Luiz declined stopping #docs." || ans[0].Request != list[0].ID {
		t.Fatalf("deny event: %+v", ans)
	}

	// Approved, one by one.
	for _, r := range list[1:] {
		if code, b := a.do(a.owner, "POST", "/requests/"+r.ID+"/approve", nil); code != 200 {
			t.Fatalf("approve %s: %d %s", r.Kind, code, b)
		}
	}
	if c, _ := s.ChannelInfo("docs", luiz); !c.Archived || c.Session != "" {
		t.Fatalf("docs not closed: %+v", c)
	}
	if _, err := s.ChannelInfo("ops", luiz); err == nil {
		t.Fatal("ops not deleted")
	}
	if len(s.Schedules(luiz)) != 0 {
		t.Fatal("schedule not removed")
	}
	ans = eventsOf(t, s, "request.answered")
	if len(ans) != len(cases) || ans[1].Text != "Luiz approved closing #docs. It is done." {
		t.Fatalf("approve events: %+v", ans)
	}
	if rs := s.Requests(); len(rs) != 0 {
		t.Fatalf("requests left: %+v", rs)
	}
	if code, _ := a.do(a.owner, "POST", "/requests/"+list[1].ID+"/approve", nil); code != 404 {
		t.Fatalf("answered twice: %d", code)
	}
	_ = docs
}

func TestActionRequestRefusals(t *testing.T) {
	h := newFakeHost()
	s, _, m, _ := withMain(t)
	_ = h
	s.cfg.ChannelsDir = filepath.Join(t.TempDir(), "channels")
	idle, _ := s.CreateChannel("idle", t.TempDir(), "", "fake", luiz)
	if _, _, err := s.RequestAction(ActStopChannel, "idle", "", mainCaller); err == nil {
		t.Fatal("stop asked for a channel with no session")
	}
	if _, _, err := s.RequestAction("channel.explode", "idle", "", mainCaller); err == nil {
		t.Fatal("unknown kind accepted")
	}
	if _, _, err := s.RequestAction(ActArchiveChannel, "nope", "", mainCaller); err == nil {
		t.Fatal("no such channel, yet filed")
	}
	// Its own pending channel: withdraw it instead.
	s.CreateChannel("playstation", t.TempDir(), "", "fake", mainCaller)
	for _, k := range []string{ActArchiveChannel, ActDeleteChannel} {
		if _, _, err := s.RequestAction(k, "playstation", "", mainCaller); err == nil || !strings.Contains(err.Error(), "withdraw") {
			t.Fatalf("%s on a pending channel: %v", k, err)
		}
	}
	// Tasks: never the main session's own, never a channel task Luiz sent.
	own, _ := s.Send(m.ID, "hello")
	if _, _, err := s.RequestAction(ActCancelTask, own.ID, "", mainCaller); err == nil {
		t.Fatal("main asked to cancel its own conversation")
	}
	luizTask, _ := s.SendChannel("idle", "his", "", "", luiz)
	if _, _, err := s.RequestAction(ActCancelTask, luizTask.ID, "", mainCaller); err == nil || !strings.HasPrefix(err.Error(), "no task") {
		t.Fatalf("main reached Luiz's channel task: %v", err)
	}
	// Aliases.
	if r, filed, err := s.RequestAction("archive-channel", idle.ID, "", mainCaller); err != nil || !filed || r.Kind != ActArchiveChannel {
		t.Fatalf("alias: %+v %v %v", r, filed, err)
	}
	// A request that no longer applies is dropped: Luiz archived it himself.
	if err := s.ArchiveChannel("idle"); err != nil {
		t.Fatal(err)
	}
	if rs := s.Requests(); len(rs) != 0 {
		t.Fatalf("stale request kept: %+v", rs)
	}
	if ev := eventsOf(t, s, "request.dropped"); len(ev) != 1 {
		t.Fatalf("dropped events: %+v", ev)
	}
	// Withdraw: main only, its own.
	r, _, err := s.RequestAction(ActDeleteChannel, "idle", "", mainCaller)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.WithdrawAction(r.ID, luiz); err == nil {
		t.Fatal("the owner withdrew (he declines)")
	}
	if _, err := s.WithdrawAction(r.ID, mainCaller); err != nil {
		t.Fatal(err)
	}
	if len(s.Requests()) != 0 || len(eventsOf(t, s, "request.withdrawn")) != 1 {
		t.Fatal("withdraw did not drop it")
	}
}

// Deleting a channel never removes the project folder or its files: a
// plain folder is shared and stays whole; a repo's clone goes only when it
// holds nothing the repo lacks.
func TestDeleteRequestKeepsFilesOnDisk(t *testing.T) {
	s := newChannelServer(t, newFakeHost())
	plain := t.TempDir()
	os.WriteFile(filepath.Join(plain, "notes.md"), []byte("mine\n"), 0o644)
	s.CreateChannel("plain", plain, "", "fake", luiz)
	repo := newRepo(t)
	ch, _ := s.CreateChannel("docs", repo, "", "fake", luiz)
	os.WriteFile(filepath.Join(ch.Dir, "draft.md"), []byte("unsaved\n"), 0o644)

	for _, name := range []string{"plain", "docs"} {
		r, _, err := s.RequestAction(ActDeleteChannel, name, "", mainCaller)
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.AnswerAction(r.ID, true, false)
		if name == "plain" && err != nil {
			t.Fatal(err)
		}
		if name == "docs" && (err == nil || !strings.Contains(err.Error(), "draft.md")) {
			t.Fatalf("a dirty clone was deleted: %v", err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(plain, "notes.md")); err != nil || string(b) != "mine\n" {
		t.Fatal("the plain folder's files were touched", err)
	}
	if _, err := s.ChannelInfo("plain", luiz); err == nil {
		t.Fatal("plain not deleted")
	}
	// The dirty clone: archived, kept, and the event says why.
	if c, err := s.ChannelInfo("docs", luiz); err != nil || !c.Archived {
		t.Fatalf("docs: %+v %v", c, err)
	}
	if _, err := os.Stat(filepath.Join(ch.Dir, "draft.md")); err != nil {
		t.Fatal("the clone's uncommitted file went", err)
	}
	ans := eventsOf(t, s, "request.answered")
	if last := ans[len(ans)-1]; last.Status != "failed" || !strings.Contains(last.Text, "it is archived, but") {
		t.Fatalf("failed delete event: %+v", last)
	}
	// Clean now: the clone goes, the repo stays whole.
	os.Remove(filepath.Join(ch.Dir, "draft.md"))
	r, _, err := s.RequestAction(ActDeleteChannel, "docs", "", mainCaller)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AnswerAction(r.ID, true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "README")); err != nil {
		t.Fatal("the repo lost a file", err)
	}
	if _, err := os.Stat(ch.Dir); !os.IsNotExist(err) {
		t.Fatal("the clean clone was kept", err)
	}
}

func TestCancelTask(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	_, sess, running := runningChannel(t, s, h, "docs")
	next, _ := s.SendChannel("docs", "next", "", "", mainCaller)

	// A running channel task: its session stops, the queue goes on.
	if _, err := s.CancelTask(running.ID); err != nil {
		t.Fatal(err)
	}
	if got := mustTask(t, s, running.ID); got.Status != TaskFailed || got.Note != noteCancelled {
		t.Fatalf("cancelled task: %+v", got)
	}
	if !h.gone[sess.Terminal] {
		t.Fatal("its session was not stopped")
	}
	tick(s)
	if mustTask(t, s, next.ID).Session == "" {
		t.Fatal("the queue did not go on")
	}
	// A queued one never runs.
	later, _ := s.SendChannel("docs", "later", "", "", mainCaller)
	if _, err := s.CancelTask(later.ID); err != nil || mustTask(t, s, later.ID).Status != TaskFailed {
		t.Fatal("queued not cancelled", err)
	}
	if _, err := s.CancelTask(later.ID); err == nil {
		t.Fatal("cancelled twice")
	}
	// A worker's running task: the agent is interrupted.
	w, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	tk, _ := s.Send(w.ID, "go")
	h.set(w.Terminal, "> ")
	tick(s)
	keys := len(h.keys)
	r, _, err := s.RequestAction(ActCancelTask, tk.ID, "wrong task", mainCaller)
	if err != nil || r.Title != "Cancel a task on vita?" {
		t.Fatalf("request: %+v %v", r, err)
	}
	if _, err := s.AnswerAction(r.ID, true, false); err != nil {
		t.Fatal(err)
	}
	if got := mustTask(t, s, tk.ID); got.Status != TaskFailed || got.Note != noteCancelled {
		t.Fatalf("worker task: %+v", got)
	}
	if len(h.keys) != keys+1 {
		t.Fatal("the worker was not interrupted")
	}
	if x, _ := s.Session(w.ID); !x.live() {
		t.Fatal("cancelling a task closed the worker")
	}
}

// A spoken "allow" approves every request pending, of every kind, with the
// stops and starts.
func TestVoiceApprovalAnswersActionRequests(t *testing.T) {
	s, _, m, _ := withMain(t)
	s.cfg.ChannelsDir = filepath.Join(t.TempDir(), "channels")
	vita, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	s.RequestStop(vita.ID, "", mainCaller)
	s.CreateChannel("playstation", t.TempDir(), "", "fake", luiz)
	s.CreateChannel("old", t.TempDir(), "", "fake", luiz)
	sch, _ := s.AddSchedule(ScheduleSpec{Channel: "old", Text: "x", Every: "1h"}, mainCaller)
	for _, k := range [][2]string{{ActArchiveChannel, "playstation"}, {ActDeleteSchedule, sch.ID}, {ActDeleteChannel, "old"}} {
		if _, _, err := s.RequestAction(k[0], k[1], "", mainCaller); err != nil {
			t.Fatal(err)
		}
	}
	tk, err := s.SendSpoken(m.ID, "yes, delete them")
	if err != nil {
		t.Fatal(err)
	}
	want := "Approved: closing vita and #playstation, and deleting #old, and removing the schedule on #old."
	if tk.Status != TaskDone || tk.Reply != want {
		t.Fatalf("approval: %+v", tk)
	}
	if c, _ := s.ChannelInfo("playstation", luiz); !c.Archived {
		t.Fatal("playstation not closed")
	}
	if _, err := s.ChannelInfo("old", luiz); err == nil {
		t.Fatal("old not deleted")
	}
	if len(s.Requests()) != 0 {
		t.Fatalf("left: %+v", s.Requests())
	}
	ans := eventsOf(t, s, "request.answered")
	if len(ans) != 3 || !strings.HasSuffix(ans[0].Text, "by voice. It is done.") {
		t.Fatalf("events: %+v", ans)
	}
}

// What the main session does directly: rename a channel, set its topic,
// withdraw its own pending channel or start, re-open an archived channel,
// name a worker, resume a schedule it paused.
func TestMainDirectActions(t *testing.T) {
	gitEnv(t)
	h := newFakeHost()
	s := newChannelServer(t, h)
	a := newAPICaller(t, s)
	repo := newRepo(t)

	// Rename a pending channel: its clone and branch follow the name.
	ps, _ := s.CreateChannel("playstation", repo, "", "fake", mainCaller)
	if code, _ := a.do(a.agent, "POST", "/channels/playstation/rename", map[string]string{"name": "vita"}); code != 403 {
		t.Fatal("a worker renamed a channel")
	}
	code, b := a.do(a.main, "POST", "/channels/playstation/rename", map[string]string{"name": "vita"})
	var ch Channel
	json.Unmarshal([]byte(b), &ch)
	if code != 200 || ch.Name != "vita" || ch.Branch != "sb/vita" || ch.Dir != filepath.Join(s.cfg.ChannelsDir, "demo-vita") || ch.ID != ps.ID {
		t.Fatalf("rename pending: %d %s", code, b)
	}
	ev := eventsOf(t, s, "channel.renamed")
	if len(ev) != 1 || ev[0].Text != "The main session renamed channel playstation to vita." || ev[0].Status != "playstation" {
		t.Fatalf("rename event: %+v", ev)
	}
	if !forMain(ev[0]) {
		t.Fatal("the main session would not hear of its rename")
	}
	if code, _ := a.do(a.main, "POST", "/channels/vita/rename", map[string]string{"name": "Bad Name"}); code != 400 {
		t.Fatal("a bad name accepted")
	}
	s.CreateChannel("taken", t.TempDir(), "", "fake", luiz)
	if code, _ := a.do(a.main, "POST", "/channels/vita/rename", map[string]string{"name": "taken"}); code != 400 {
		t.Fatal("a taken name accepted")
	}
	// Approved: the clone is where the new name says.
	if _, err := s.AnswerChannel("vita", true); err != nil {
		t.Fatal(err)
	}
	if b := run(t, ch.Dir, "branch", "--show-current"); b != "sb/vita" {
		t.Fatalf("clone on %q", b)
	}
	// Renaming an approved channel keeps its clone and branch.
	if code, b := a.do(a.owner, "POST", "/channels/vita/rename", map[string]string{"name": "handheld"}); code != 200 ||
		!strings.Contains(b, `"branch":"sb/vita"`) || !strings.Contains(b, `"dir":"`+ch.Dir+`"`) {
		t.Fatalf("rename approved: %d %s", code, b)
	}

	// Topic.
	if code, b := a.do(a.main, "POST", "/channels/handheld/topic", map[string]string{"topic": "  the  handheld port "}); code != 200 || !strings.Contains(b, `"topic":"the handheld port"`) {
		t.Fatalf("topic: %d %s", code, b)
	}
	if code, _ := a.do(a.agent, "POST", "/channels/handheld/topic", map[string]string{"topic": "x"}); code != 403 {
		t.Fatal("a worker set a topic")
	}

	// Withdraw its own pending channel: gone, nothing on disk.
	p2, _ := s.CreateChannel("psx", repo, "", "fake", mainCaller)
	if code, _ := a.do(a.owner, "POST", "/channels/psx/withdraw", nil); code != 400 {
		t.Fatal("the owner withdrew (he denies)")
	}
	if code, _ := a.do(a.main, "POST", "/channels/taken/withdraw", nil); code != 400 {
		t.Fatal("main withdrew a channel that is not its pending request")
	}
	if code, b := a.do(a.main, "POST", "/channels/psx/withdraw", nil); code != 200 {
		t.Fatalf("withdraw: %d %s", code, b)
	}
	if _, err := s.ChannelInfo("psx", luiz); err == nil {
		t.Fatal("withdrawn channel still there")
	}
	if _, err := os.Stat(p2.Dir); !os.IsNotExist(err) {
		t.Fatal("a withdrawn channel left a clone")
	}
	if ev := eventsOf(t, s, "channel.withdrawn"); len(ev) != 1 || !forMain(ev[0]) {
		t.Fatalf("withdraw event: %+v", ev)
	}

	// Withdraw its own pending start.
	start, _ := s.StartSession("boxed", t.TempDir(), "docs", mainCaller)
	mine, _ := s.StartSession("fake", t.TempDir(), "mine", luiz)
	if code, _ := a.do(a.main, "POST", "/sessions/"+mine.ID+"/withdraw", nil); code != 400 {
		t.Fatal("main withdrew a running session")
	}
	if code, b := a.do(a.main, "POST", "/sessions/"+start.ID+"/withdraw", nil); code != 200 {
		t.Fatalf("withdraw start: %d %s", code, b)
	}
	if x, _ := s.Session(start.ID); x.live() || x.PendingStart {
		t.Fatalf("start not withdrawn: %+v", x)
	}
	if len(eventsOf(t, s, "session.withdrawn")) != 1 {
		t.Fatal("no session.withdrawn event")
	}

	// Name a worker; never a channel's session.
	if code, b := a.do(a.main, "POST", "/sessions/"+mine.ID+"/title", map[string]string{"title": "Vita port"}); code != 200 || !strings.Contains(b, "Vita port") {
		t.Fatalf("rename session: %d %s", code, b)
	}
	if code, _ := a.do(a.agent, "POST", "/sessions/"+mine.ID+"/title", map[string]string{"title": "x"}); code != 403 {
		t.Fatal("a worker renamed a session")
	}
	s.SendChannel("taken", "work", "", "", luiz)
	tick(s)
	cs := channelSession(t, s, "taken")
	if code, _ := a.do(a.main, "POST", "/sessions/"+cs.ID+"/title", map[string]string{"title": "x"}); code != 404 {
		t.Fatal("main renamed a channel's session")
	}

	// Re-open an archived channel: main sees it with ?archived=1.
	s.ArchiveChannel("handheld")
	if _, b := a.do(a.main, "GET", "/channels", nil); strings.Contains(b, "handheld") {
		t.Fatal("main sees an archived channel by default")
	}
	if _, b := a.do(a.main, "GET", "/channels?archived=1", nil); !strings.Contains(b, `"handheld"`) {
		t.Fatal("main cannot list archived channels")
	}
	if code, b := a.do(a.main, "POST", "/channels/handheld/unarchive", nil); code != 200 {
		t.Fatalf("unarchive: %d %s", code, b)
	}
	if code, _ := a.do(a.main, "POST", "/channels/handheld/unarchive", nil); code != 400 {
		t.Fatal("unarchived a channel that is not archived")
	}
	if code, _ := a.do(a.agent, "POST", "/channels/handheld/unarchive", nil); code != 403 {
		t.Fatal("a worker unarchived")
	}

	// Resume only what it paused itself.
	sc1, _ := s.AddSchedule(ScheduleSpec{Channel: "taken", Text: "a", Every: "1h"}, mainCaller)
	sc2, _ := s.AddSchedule(ScheduleSpec{Channel: "taken", Text: "b", Every: "1h"}, mainCaller)
	a.do(a.main, "POST", "/schedules/"+sc1.ID+"/pause", nil)
	a.do(a.owner, "POST", "/schedules/"+sc2.ID+"/pause", nil)
	if code, b := a.do(a.main, "POST", "/schedules/"+sc1.ID+"/resume", nil); code != 200 {
		t.Fatalf("resume own pause: %d %s", code, b)
	}
	if code, _ := a.do(a.main, "POST", "/schedules/"+sc2.ID+"/resume", nil); code != 400 {
		t.Fatal("main resumed Luiz's pause")
	}
	if code, _ := a.do(a.owner, "POST", "/schedules/"+sc2.ID+"/resume", nil); code != 200 {
		t.Fatal("owner resume")
	}

	// Still owner only.
	for _, p := range [][2]string{
		{"POST", "/channels/taken/archive"}, {"DELETE", "/channels/taken"}, {"POST", "/channels/taken/stop"},
		{"DELETE", "/schedules/" + sc1.ID}, {"POST", "/tasks/x/cancel"}, {"POST", "/channels/taken/merge"},
		{"POST", "/channels/taken/approve"}, {"PUT", "/settings"}, {"POST", "/profile"}, {"POST", "/pair"},
	} {
		if code, _ := a.do(a.main, p[0], p[1], map[string]string{}); code != 403 {
			t.Errorf("main may %s %s: %d", p[0], p[1], code)
		}
	}
}
