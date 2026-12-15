package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/host"
)

// gitEnv keeps the user's git config (signing keys, hooks) out of tests.
func gitEnv(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

// newRepo is a git repo with one commit.
func newRepo(t *testing.T) string {
	t.Helper()
	gitEnv(t)
	dir := filepath.Join(t.TempDir(), "demo")
	os.MkdirAll(dir, 0o755)
	run(t, dir, "init", "--quiet", "-b", "main")
	os.WriteFile(filepath.Join(dir, "README"), []byte("hi\n"), 0o644)
	run(t, dir, "add", ".")
	run(t, dir, "commit", "--quiet", "-m", "first")
	return dir
}

func newChannelServer(t *testing.T, h *fakeHost) *Server {
	t.Helper()
	s := newTestServer(t, t.TempDir(), h)
	s.cfg.ChannelsDir = filepath.Join(t.TempDir(), "channels")
	return s
}

// tick runs the watcher once and waits for the launches it started.
func tick(s *Server) {
	s.Tick()
	s.WaitLaunches()
}

func channelSession(t *testing.T, s *Server, ch string) Session {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.findChannelLocked(ch)
	if err != nil {
		t.Fatal(err)
	}
	sess := s.channelSessionLocked(c.ID)
	if sess == nil {
		t.Fatalf("channel %s has no live session", ch)
	}
	return *sess
}

func liveChannelSessions(s *Server, ch string) int {
	n := 0
	for _, sess := range s.Sessions() {
		if sess.Channel != "" && sess.live() {
			if c, _ := s.ChannelInfo(ch, luiz); c.ID == sess.Channel {
				n++
			}
		}
	}
	return n
}

func mustTask(t *testing.T, s *Server, id string) Task {
	t.Helper()
	tk, err := s.Task(id)
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

func TestChannelOnARepoGetsAClone(t *testing.T) {
	repo := newRepo(t)
	s := newChannelServer(t, newFakeHost())
	ch, err := s.CreateChannel("docs", repo, "the docs", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(s.cfg.ChannelsDir, "demo-docs")
	if ch.Dir != want || ch.Branch != "sb/docs" || ch.Repo != repo {
		t.Fatalf("channel %+v, want dir %s on sb/docs", ch, want)
	}
	if b := run(t, ch.Dir, "branch", "--show-current"); b != "sb/docs" {
		t.Fatalf("clone on branch %q", b)
	}
	if _, err := os.Stat(filepath.Join(ch.Dir, ".git")); err != nil {
		t.Fatal("the clone needs its own .git folder:", err)
	}

	for _, bad := range []string{"Docs", "a b", "", strings.Repeat("x", 33), "main", "../x"} {
		if _, err := s.CreateChannel(bad, repo, "", "fake", luiz); err == nil {
			t.Errorf("name %q accepted", bad)
		}
	}
	if _, err := s.CreateChannel("docs", repo, "", "fake", luiz); err == nil {
		t.Error("a second channel named docs")
	}
	if _, err := s.CreateChannel("x", "/nope/nothing", "", "fake", luiz); err == nil {
		t.Error("a channel on a folder that does not exist")
	}
	if _, err := s.CreateChannel("x", repo, "", "main", luiz); err == nil {
		t.Error("a channel running the main agent")
	}

	// Not a git repo: the folder itself, shared.
	plain := t.TempDir()
	ch2, err := s.CreateChannel("notes", plain, "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if ch2.Dir != plain || ch2.Branch != "" {
		t.Fatalf("plain folder channel %+v", ch2)
	}
}

// The clone folder must pass the real sandbox's folder check: a hidden
// folder under ~/projects is fine, only hidden folders right under the home
// folder are refused.
func TestCloneFolderPassesTheSandboxCheck(t *testing.T) {
	sb := host.Sandbox{SharedRoot: "/Users/luiz", ProjectsRoot: "/Users/luiz/projects"}
	if err := sb.CheckProjectDir("/Users/luiz/projects/.switchboard-channels/switchboard-docs"); err != nil {
		t.Fatal(err)
	}
	s := newChannelServer(t, newFakeHost())
	s.cfg.ChannelsDir = ""
	home, _ := os.UserHomeDir()
	if got := s.cfg.channelsDir(); got != filepath.Join(home, "projects", ".switchboard-channels") {
		t.Fatalf("default channels dir %s", got)
	}
}

func TestChannelQueueRunsOneTaskAtATime(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	if _, err := s.CreateChannel("work", t.TempDir(), "", "fake", luiz); err != nil {
		t.Fatal(err)
	}
	t1, _ := s.SendChannel("work", "first", "", "", luiz)
	t2, _ := s.SendChannel("work", "second", "", "", luiz)
	if t1.Session != "" || t1.Origin != OriginLuiz {
		t.Fatalf("a channel task waits without a session: %+v", t1)
	}
	tick(s) // a session is launched for the first task
	sess := channelSession(t, s, "work")
	if sess.Name != "#work" || len(h.started) != 1 {
		t.Fatalf("session %+v, started %v", sess, h.started)
	}
	if got := mustTask(t, s, t1.ID); got.Session != sess.ID {
		t.Fatalf("first task not given the session: %+v", got)
	}
	if got := mustTask(t, s, t2.ID); got.Session != "" {
		t.Fatalf("second task assigned while the first is open: %+v", got)
	}
	h.set(sess.Terminal, "> ")
	tick(s)
	if len(h.pasted) != 1 || !strings.HasSuffix(h.pasted[0], "[voice] first") {
		t.Fatalf("pasted %q", h.pasted)
	}
	if _, err := s.Speak(sess.ID, "did it"); err != nil {
		t.Fatal(err)
	}
	tick(s) // the next task goes to the same session (auto: continue)
	if got := mustTask(t, s, t2.ID); got.Session != sess.ID || got.Status != TaskRunning {
		t.Fatalf("second task: %+v", got)
	}
	if len(h.started) != 1 {
		t.Fatalf("a second session started: %v", h.started)
	}
}

func TestChannelVoiceTurnStaysInItsChannel(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	store, err := auth.Open(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	token, _, err := store.Issue("iPhone", auth.Owner)
	if err != nil {
		t.Fatal(err)
	}
	destination, err := s.CreateChannel("destination", t.TempDir(), "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateChannel("other-project", t.TempDir(), "", "fake", luiz); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartSession("fake", t.TempDir(), "other-worker", luiz); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/channels/"+destination.ID+"/tasks",
		strings.NewReader(`{"text":"build this application","voice":true,"conversation":true,"interrupted":true}`))
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	s.Handler().ServeHTTP(response, request)
	var queued Task
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &queued) != nil {
		t.Fatalf("send: %d %s", response.Code, response.Body.String())
	}
	if queued.Channel != destination.ID || !queued.Voice || !queued.Conversation || !queued.Interrupted || queued.Session != "" {
		t.Fatalf("queued turn: %+v", queued)
	}
	tick(s)
	worker := channelSession(t, s, destination.ID)
	h.set(worker.Terminal, "> ")
	tick(s)
	if got := mustTask(t, s, queued.ID); got.Session != worker.ID || got.Status != TaskRunning {
		t.Fatalf("turn is not running on %q: %+v", worker.ID, got)
	}
	if err := s.StopChannel(destination.ID); err != nil {
		t.Fatal(err)
	}
	tick(s)
	tasks, err := s.Tasks("")
	if err != nil || len(tasks) != 1 || tasks[0].Session != worker.ID || tasks[0].Status != TaskFailed {
		t.Fatalf("stopped channel turn: %+v, %v", tasks, err)
	}
}

func TestFreshTaskReplacesAnIdleSessionButWaitsForABusyOne(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	s.CreateChannel("work", t.TempDir(), "", "fake", luiz)
	t1, _ := s.SendChannel("work", "one", "", "", luiz)
	tick(s)
	first := channelSession(t, s, "work")
	h.set(first.Terminal, "> ")
	tick(s)
	s.Speak(first.ID, "ok")

	// The session waits on a prompt: a fresh task must not kill it.
	h.set(first.Terminal, "Allow?")
	tick(s)
	t2, _ := s.SendChannel("work", "two", "fresh", "unrelated work", luiz)
	tick(s)
	if got := mustTask(t, s, t2.ID); got.Session != "" || got.Origin != OriginLuiz || got.Route != "unrelated work" {
		t.Fatalf("fresh task while the session waits on Luiz: %+v", got)
	}
	if got, _ := s.Session(first.ID); !got.live() {
		t.Fatal("killed a session that waits on a prompt")
	}

	// Idle: replaced by a new one, never two at once.
	h.set(first.Terminal, "> ")
	tick(s)
	tick(s)
	if got, _ := s.Session(first.ID); got.live() {
		t.Fatal("old session still live")
	}
	second := channelSession(t, s, "work")
	if second.ID == first.ID || mustTask(t, s, t2.ID).Session != second.ID {
		t.Fatalf("fresh task not on a new session")
	}
	if n := liveChannelSessions(s, "work"); n != 1 {
		t.Fatalf("%d live sessions in the channel", n)
	}
	if got := mustTask(t, s, t1.ID); got.Status != TaskDone {
		t.Fatalf("first task %+v", got)
	}
}

func TestSessionPolicyNewAlwaysStartsFresh(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	if _, err := s.SetSettings(Settings{SessionPolicy: PolicyNew}); err != nil {
		t.Fatal(err)
	}
	if st := s.Settings(); st.MainStartsWorkers != StartAsk || st.SessionPolicy != PolicyNew {
		t.Fatalf("settings %+v", st)
	}
	s.CreateChannel("work", t.TempDir(), "", "fake", luiz)
	s.SendChannel("work", "one", "", "", luiz)
	tick(s)
	first := channelSession(t, s, "work")
	h.set(first.Terminal, "> ")
	tick(s)
	s.Speak(first.ID, "ok")
	s.SendChannel("work", "two", "continue", "", luiz)
	tick(s) // the screen reads idle again
	tick(s)
	if channelSession(t, s, "work").ID == first.ID {
		t.Fatal("policy new kept the old session")
	}
}

func TestDirectSendToAChannelSessionJoinsTheQueue(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	s.CreateChannel("work", t.TempDir(), "", "fake", luiz)
	t1, _ := s.SendChannel("work", "one", "", "", luiz)
	tick(s)
	sess := channelSession(t, s, "work")
	h.set(sess.Terminal, "> ")
	tick(s) // t1 running
	direct, err := s.Send(sess.ID, "and this")
	if err != nil {
		t.Fatal(err)
	}
	if direct.Channel == "" || direct.Session != "" || direct.Continues != sess.ID {
		t.Fatalf("direct send %+v", direct)
	}
	h.set(sess.Terminal, "> ")
	tick(s)
	if len(h.pasted) != 1 {
		t.Fatalf("a direct send went on top of the running task: %q", h.pasted)
	}
	s.Speak(sess.ID, "one done")
	tick(s)
	if got := mustTask(t, s, direct.ID); got.Status != TaskRunning || got.Session != sess.ID {
		t.Fatalf("direct send after t1: %+v", got)
	}
	_ = t1
}

func TestStopFailsTheRunningTaskAndTheQueueGoesOn(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	s.CreateChannel("work", t.TempDir(), "", "fake", luiz)
	t1, _ := s.SendChannel("work", "one", "", "", luiz)
	t2, _ := s.SendChannel("work", "two", "", "", luiz)
	tick(s)
	sess := channelSession(t, s, "work")
	h.set(sess.Terminal, "> ")
	tick(s)
	if err := s.StopChannel("work"); err != nil {
		t.Fatal(err)
	}
	if got := mustTask(t, s, t1.ID); got.Status != TaskFailed || got.Note != noteStopped {
		t.Fatalf("stopped task %+v", got)
	}
	if !h.gone[sess.Terminal] {
		t.Fatal("stop did not kill the session")
	}
	tick(s)
	next := channelSession(t, s, "work")
	if next.ID == sess.ID || mustTask(t, s, t2.ID).Session != next.ID {
		t.Fatal("the queue did not go on with a new session")
	}
}

func TestChannelStatusPrecedence(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	s.CreateChannel("work", t.TempDir(), "", "fake", luiz)
	status := func() (string, string) {
		c, err := s.ChannelInfo("work", luiz)
		if err != nil {
			t.Fatal(err)
		}
		return c.Status, c.Summary
	}
	if st, _ := status(); st != ChanIdle {
		t.Fatalf("new channel %s", st)
	}
	s.SendChannel("work", "write the docs", "", "", luiz)
	if st, sum := status(); st != ChanBusy || sum != "write the docs" {
		t.Fatalf("queued: %s %q", st, sum)
	}
	tick(s)
	sess := channelSession(t, s, "work")
	h.set(sess.Terminal, "Allow?")
	tick(s)
	if st, _ := status(); st != ChanWaiting {
		t.Fatalf("waiting on a prompt: %s", st)
	}
	h.set(sess.Terminal, "> ")
	tick(s)
	s.Speak(sess.ID, strings.Repeat("long reply ", 30))
	st, sum := status()
	if st != ChanDone || len([]rune(sum)) > summaryMax {
		t.Fatalf("done: %s %q", st, sum)
	}

	// A channel.status event says each change.
	ch, cancel := s.Subscribe()
	defer cancel()
	s.SendChannel("work", "break it", "", "", luiz)
	tick(s)
	s.StopChannel("work")
	tick(s)
	var seen []string
	for len(ch) > 0 {
		if e := <-ch; e.Type == "channel.status" {
			seen = append(seen, e.Status)
		}
	}
	if strings.Join(seen, ",") != "busy,failed" {
		t.Fatalf("channel.status events %v", seen)
	}
}

func TestNoRoomLeavesTheTaskQueued(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	s.CreateChannel("box", t.TempDir(), "", "boxed", luiz)
	s.cfg.Sandbox.(*fakeSandbox).noRoom = true
	t1, _ := s.SendChannel("box", "go", "", "", luiz)
	tick(s)
	got := mustTask(t, s, t1.ID)
	if got.Status != TaskQueued || got.Session != "" || got.RetryAt == nil || got.StartTries != 1 {
		t.Fatalf("no room: %+v", got)
	}
	if n := len(s.Sessions()); n != 0 {
		t.Fatalf("a failed start left %d sessions", n)
	}
	tick(s) // not due yet: nothing happens
	if len(h.started) != 0 {
		t.Fatal("started before the backoff")
	}
	s.cfg.Sandbox.(*fakeSandbox).noRoom = false
	past := time.Now().Add(-time.Second)
	s.mu.Lock()
	s.findTaskLocked(t1.ID).RetryAt = &past
	s.mu.Unlock()
	tick(s)
	if got := mustTask(t, s, t1.ID); got.Session == "" || len(h.started) != 1 {
		t.Fatalf("after the backoff: %+v %v", got, h.started)
	}
}

func TestChannelSessionIdleStop(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	s.CreateChannel("work", t.TempDir(), "", "fake", luiz)
	s.SendChannel("work", "one", "", "", luiz)
	tick(s)
	sess := channelSession(t, s, "work")
	h.set(sess.Terminal, "> ")
	tick(s)
	s.Speak(sess.ID, "ok")
	tick(s)
	if got, _ := s.Session(sess.ID); !got.live() {
		t.Fatal("stopped right away")
	}
	s.mu.Lock()
	last := lastSessionActivity(s.reg.Sessions[0])
	s.clock = func() time.Time { return last.Add(24 * time.Hour) }
	s.mu.Unlock()
	tick(s)
	if got, _ := s.Session(sess.ID); !got.live() {
		t.Fatal("stopped before more than 24 hours idle")
	}
	s.mu.Lock()
	s.clock = func() time.Time { return last.Add(24*time.Hour + time.Second) }
	s.mu.Unlock()
	tick(s)
	if got, _ := s.Session(sess.ID); got.live() {
		t.Fatal("idle channel session still live after 24 hours")
	}
}

// ---- isolation ----

func TestMainRoleCannotSeeChannelConversations(t *testing.T) {
	h := newFakeHost()
	dir := t.TempDir()
	s := newChannelServer(t, h)
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	s.SetSettings(Settings{MainStartsWorkers: StartFree})
	folder := t.TempDir()
	s.CreateChannel("work", folder, "", "fake", luiz)
	t1, _ := s.SendChannel("work", "secret", "", "", luiz)
	tick(s)
	sess := channelSession(t, s, "work")
	own, err := s.StartSession("fake", t.TempDir(), "mine", luiz)
	if err != nil {
		t.Fatal(err)
	}
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	api := s.Handler()
	call := func(tok, method, path string, body any) (int, string) {
		var b bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&b).Encode(body)
		}
		r := httptest.NewRequest(method, path, &b)
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	for _, c := range []struct {
		method, path string
		body         any
		want         int
	}{
		{"GET", "/sessions/" + sess.ID, nil, 404},
		{"GET", "/sessions/" + sess.ID + "/screen", nil, 404},
		{"GET", "/sessions/" + sess.ID + "/screen?history=100", nil, 404},
		{"GET", "/tasks?session=" + sess.ID, nil, 404},
		{"GET", "/tasks/" + t1.ID, nil, 404},
		{"GET", "/tasks?channel=work", nil, 403},
		{"GET", "/tasks?channel=", nil, 403},
		{"POST", "/sessions/" + sess.ID + "/messages", map[string]string{"text": "hi"}, 404},
		{"POST", "/sessions/" + sess.ID + "/interrupt", nil, 404},
		{"POST", "/channels/work/stop", nil, 403},
		{"POST", "/channels/work/archive", nil, 403},
		{"DELETE", "/channels/work", nil, 403},
		{"POST", "/sessions", map[string]string{"agent": "fake", "dir": folder}, 400},
		{"GET", "/sessions/" + own.ID + "/screen", nil, 200},
		{"POST", "/channels/work/tasks", map[string]string{"text": "more", "mode": "fresh", "why": "docs work"}, 200},
		{"GET", "/channels", nil, 200},
	} {
		if got, body := call(mainTok, c.method, c.path, c.body); got != c.want {
			t.Errorf("main %s %s: %d %s, want %d", c.method, c.path, got, body, c.want)
		}
	}
	_, list := call(mainTok, "GET", "/sessions", nil)
	if strings.Contains(list, sess.ID) || !strings.Contains(list, own.ID) {
		t.Errorf("main's session list: %s", list)
	}
	_, tasks := call(mainTok, "GET", "/tasks", nil)
	if strings.Contains(tasks, "secret") {
		t.Errorf("main's task list has a channel task: %s", tasks)
	}
	_, chans := call(mainTok, "GET", "/channels", nil)
	if strings.Contains(chans, `"running"`) || strings.Contains(chans, sess.ID) {
		t.Errorf("main's channel list shows the conversation: %s", chans)
	}
	if code, body := call(ownerTok, "GET", "/tasks?channel=all", nil); code != 200 || !strings.Contains(body, "secret") {
		t.Errorf("owner's tasks across channels: %d %s", code, body)
	}
	if code, _ := call(ownerTok, "GET", "/sessions/"+sess.ID+"/screen", nil); code != 200 {
		t.Errorf("owner screen: %d", code)
	}

	// The event stream: main gets channel summaries only.
	srv := httptest.NewServer(api)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/events", nil)
	req.Header.Set("Authorization", "Bearer "+mainTok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	time.Sleep(50 * time.Millisecond) // subscribed
	h.set(sess.Terminal, "> ")
	tick(s)
	s.Speak(sess.ID, "the secret reply")
	tick(s)
	s.Speak(own.ID, "own worker reply")
	var got []string
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		line, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var e Event
		json.Unmarshal([]byte(line), &e)
		got = append(got, e.Type)
		if e.Channel != "" && (e.Session != "" || e.Task != "") {
			t.Errorf("main got a channel's event: %s", line)
		}
		if e.Session == own.ID && e.Type == "speak" {
			break
		}
	}
	if !strings.Contains(strings.Join(got, ","), "channel.status") {
		t.Errorf("main never got channel.status: %v", got)
	}
}

func TestMainCreatesChannelsOnlyWithLuizsApproval(t *testing.T) {
	s := newChannelServer(t, newFakeHost())
	dir := configureTestProject(t, s)
	ch, err := s.CreateChannel("docs", dir, "", "project", mainCaller)
	if err != nil {
		t.Fatal(err)
	}
	if !ch.Pending || ch.CreatedBy != OriginMain || ch.Branch != "" {
		t.Fatalf("not waiting on a compatible worker: %+v", ch)
	}
	fixtureFile(t, dir, "README.md", "hello")
	projectRule(t, s, dir, "read", "README.md")
	t1, err := s.queueProjectJob(ch.ID, true, ProjectAction{Tool: "read", Target: "README.md"}, mainCaller)
	if err != nil {
		t.Fatal(err)
	}
	tick(s)
	if got := mustTask(t, s, t1.ID); got.Status != TaskQueued {
		t.Fatal("dispatched on a pending channel")
	}
	if _, err := s.AnswerChannel("docs", true); err != nil {
		t.Fatal(err)
	}
	tick(s)
	if got := mustTask(t, s, t1.ID); got.Status != TaskDone || got.Reply != "hello" {
		t.Fatalf("approved project channel did not execute the verified action: %+v", got)
	}

	// Denied: gone, its task failed. Free: created at once.
	ch2, _ := s.CreateChannel("other", dir, "", "project", mainCaller)
	t2, _ := s.SendChannel("other", "x", "", "", mainCaller)
	s.AnswerChannel(ch2.ID, false)
	if _, err := s.ChannelInfo("other", luiz); err == nil {
		t.Error("denied channel still there")
	}
	if _, err := s.Task(t2.ID); err == nil {
		t.Error("denied channel's tasks kept")
	}
	s.SetSettings(Settings{MainStartsWorkers: StartFree})
	if ch3, err := s.CreateChannel("third", dir, "", "", mainCaller); err != nil || ch3.Pending || ch3.Agent != "project" {
		t.Errorf("protected channel did not open under free: %+v, %v", ch3, err)
	}
}

// ---- schedules ----

func TestScheduleRunsSkipsRetriesAndPauses(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	s.CreateChannel("ops", t.TempDir(), "", "fake", luiz)
	if _, err := s.AddSchedule(ScheduleSpec{Channel: "ops", Text: "check", Every: "1m"}, luiz); err == nil {
		t.Fatal("a schedule under 5 minutes")
	}
	sch, err := s.AddSchedule(ScheduleSpec{Channel: "ops", Text: "check the backups", Every: "30m"}, luiz)
	if err != nil {
		t.Fatal(err)
	}
	if sch.MaxRetries != 2 || sch.LimitMin != 30 {
		t.Fatalf("defaults %+v", sch)
	}
	due := func() {
		s.mu.Lock()
		past := time.Now().Add(-time.Second)
		s.reg.Plans[0].Trigger.NextRun = &past
		s.mu.Unlock()
	}
	due()
	tick(s)
	run1 := scheduleState(s).LastTask
	got := mustTask(t, s, run1)
	if got.Origin != OriginSchedule || !got.Fresh || got.LimitMin != 30 || got.Session == "" {
		t.Fatalf("scheduled run %+v", got)
	}

	// Due again while the run is open: skipped.
	due()
	tick(s)
	if scheduleState(s).LastTask != run1 || scheduleState(s).NextRun.Before(time.Now()) {
		t.Fatal("ran on top of an open run")
	}

	// It fails: a retry, after a backoff.
	s.StopChannel("ops") // stopped by Luiz: not a failure
	if st := scheduleState(s); st.LastTask != run1 || st.Failures != 0 {
		t.Fatalf("Luiz's stop counted: %+v", st)
	}
	due()
	tick(s)
	run2 := scheduleState(s).LastTask
	fail := func(id string) {
		s.mu.Lock()
		s.finishLocked(s.findTaskLocked(id), TaskFailed, "", "agent exited")
		s.mu.Unlock()
	}
	fail(run2)
	retry := mustTask(t, s, scheduleState(s).LastTask)
	if retry.Attempt != 1 || retry.RetryAt == nil || time.Until(*retry.RetryAt) < 50*time.Second ||
		!strings.HasPrefix(retry.Text, "Retry 1 of a scheduled task. The last attempt failed: agent exited.") {
		t.Fatalf("retry %+v", retry)
	}
	tick(s)
	if mustTask(t, s, retry.ID).Session != "" {
		t.Fatal("retry dispatched before its backoff")
	}
	fail(retry.ID)
	retry2 := mustTask(t, s, scheduleState(s).LastTask)
	if retry2.Attempt != 2 || time.Until(*retry2.RetryAt) < 4*time.Minute {
		t.Fatalf("second retry %+v", retry2)
	}
	fail(retry2.ID)
	if st := scheduleState(s); st.Failures != 1 || st.Paused {
		t.Fatalf("after retries: %+v", st)
	}
	// Two more failed runs: paused, and Luiz hears of it.
	ev, cancel := s.Subscribe()
	defer cancel()
	for range 2 {
		s.mu.Lock()
		s.reg.Plans[0].MaxRetries = 0
		s.mu.Unlock()
		due()
		tick(s)
		fail(scheduleState(s).LastTask)
	}
	if st := scheduleState(s); !st.Paused || st.Failures != 3 || !strings.Contains(st.PausedWhy, "3 times") {
		t.Fatalf("not paused after 3: %+v", st)
	}
	paused := false
	for len(ev) > 0 {
		if e := <-ev; e.Type == "schedule.paused" && e.Task == "" && e.Session == "" {
			paused = true
		}
	}
	if !paused {
		t.Error("no schedule.paused event")
	}
	due()
	before := scheduleState(s).LastTask
	tick(s)
	if scheduleState(s).LastTask != before {
		t.Fatal("a paused schedule ran")
	}
	if _, err := s.ResumeSchedule(sch.ID); err != nil || scheduleState(s).Failures != 0 {
		t.Fatal("resume", err)
	}
}

func scheduleState(s *Server) Schedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reg.Plans[0].schedule()
}

func TestScheduleHasNoCatchUpAfterARestart(t *testing.T) {
	h := newFakeHost()
	dir := t.TempDir()
	s := newTestServer(t, dir, h)
	s.cfg.ChannelsDir = t.TempDir()
	s.CreateChannel("ops", t.TempDir(), "", "fake", luiz)
	s.AddSchedule(ScheduleSpec{Channel: "ops", Text: "tidy", Every: "10m"}, luiz)
	s.mu.Lock()
	long := time.Now().Add(-5 * time.Hour) // 30 runs missed
	s.reg.Plans[0].Trigger.NextRun = &long
	s.saveLocked()
	s.mu.Unlock()

	s2 := newTestServer(t, dir, h)
	tick(s2)
	tick(s2)
	runs := 0
	ts, _ := s2.ChannelTasks("all")
	for _, tk := range ts {
		if tk.Schedule != "" {
			runs++
		}
	}
	if runs != 1 {
		t.Fatalf("%d runs after the restart, want 1", runs)
	}
	if next := scheduleState(s2).NextRun; time.Until(*next) < 9*time.Minute {
		t.Fatalf("next run %v", next)
	}
}

func TestEventTriggers(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	s.CreateChannel("build", t.TempDir(), "", "fake", luiz)
	s.CreateChannel("deploy", t.TempDir(), "", "fake", luiz)
	if _, err := s.AddSchedule(ScheduleSpec{Channel: "build", Text: "x", On: "done:build"}, luiz); err == nil {
		t.Fatal("a trigger on its own channel")
	}
	if _, err := s.AddSchedule(ScheduleSpec{Channel: "build", Text: "x", On: "later:deploy"}, luiz); err == nil {
		t.Fatal("a bad trigger kind")
	}
	if _, err := s.AddSchedule(ScheduleSpec{Channel: "deploy", Text: "ship it", On: "done:build"}, luiz); err != nil {
		t.Fatal(err)
	}
	// deploy failing would trigger build: but deploy's runs come from an event.
	if _, err := s.AddSchedule(ScheduleSpec{Channel: "build", Text: "fix the deploy", On: "failed:deploy"}, luiz); err != nil {
		t.Fatal(err)
	}
	b, _ := s.SendChannel("build", "build it", "", "", luiz)
	tick(s)
	bs := channelSession(t, s, "build")
	h.set(bs.Terminal, "> ")
	tick(s)
	s.Speak(bs.ID, "built")
	ts, _ := s.ChannelTasks("deploy")
	if len(ts) != 1 || ts[0].Origin != OriginEvent || ts[0].Text != "ship it" || !ts[0].Fresh {
		t.Fatalf("deploy tasks %+v", ts)
	}
	tick(s)
	ds := channelSession(t, s, "deploy")
	h.set(ds.Terminal, "> ")
	tick(s)
	s.mu.Lock()
	s.finishLocked(s.findTaskLocked(ts[0].ID), TaskFailed, "", "boom")
	s.mu.Unlock()
	bt, _ := s.ChannelTasks("build")
	for _, tk := range bt {
		if tk.ID != b.ID && tk.Origin == OriginEvent {
			t.Fatalf("an event task's failure fired a trigger: %+v", tk)
		}
	}
}

func TestScheduledRunOverItsTimeLimitIsStopped(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	s.CreateChannel("ops", t.TempDir(), "", "fake", luiz)
	zero := 0
	s.AddSchedule(ScheduleSpec{Channel: "ops", Text: "long job", Every: "1h", LimitMin: 5, MaxRetries: &zero}, luiz)
	s.mu.Lock()
	past := time.Now().Add(-time.Second)
	s.reg.Plans[0].Trigger.NextRun = &past
	s.mu.Unlock()
	tick(s)
	sess := channelSession(t, s, "ops")
	h.set(sess.Terminal, "> ")
	tick(s)
	h.set(sess.Terminal, "WORKING")
	tick(s)
	id := scheduleState(s).LastTask
	s.mu.Lock()
	long := time.Now().Add(-6 * time.Minute)
	s.findTaskLocked(id).Started = &long
	s.mu.Unlock()
	tick(s)
	got := mustTask(t, s, id)
	if got.Status != TaskFailed || got.Note != "over its time limit (5 min)" {
		t.Fatalf("over the limit: %+v", got)
	}
	if !h.gone[sess.Terminal] {
		t.Fatal("session not stopped")
	}
}

// ---- archive, delete, merge ----

func TestArchiveDeleteAndMerge(t *testing.T) {
	repo := newRepo(t)
	h := newFakeHost()
	s := newChannelServer(t, h)
	ch, _ := s.CreateChannel("docs", repo, "", "fake", luiz)
	s.AddSchedule(ScheduleSpec{Channel: "docs", Text: "x", Every: "1h"}, luiz)
	t1, _ := s.SendChannel("docs", "one", "", "", luiz)
	t2, _ := s.SendChannel("docs", "two", "", "", luiz)
	tick(s)
	sess := channelSession(t, s, "docs")

	if err := s.DeleteChannel("docs"); err == nil {
		t.Fatal("deleted a live channel")
	}
	if err := s.ArchiveChannel("docs"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Session(sess.ID); got.live() {
		t.Error("archive left the session running")
	}
	for _, id := range []string{t1.ID, t2.ID} {
		if got := mustTask(t, s, id); got.Status != TaskFailed || got.Note != noteArchived {
			t.Errorf("task after archive %+v", got)
		}
	}
	if st := scheduleState(s); !st.Paused {
		t.Error("schedule not paused by archive")
	}
	if cs := s.Channels(mainCaller); len(cs) != 0 {
		t.Error("main still sees an archived channel")
	}
	if _, err := s.SendChannel("docs", "x", "", "", luiz); err == nil {
		t.Error("sent to an archived channel")
	}

	// Dirty clone: refused, saying which files.
	os.WriteFile(filepath.Join(ch.Dir, "draft.md"), []byte("x"), 0o644)
	if err := s.DeleteChannel("docs"); err == nil || !strings.Contains(err.Error(), "draft.md") {
		t.Fatalf("delete with uncommitted files: %v", err)
	}
	// Committed but not in the repo: refused.
	run(t, ch.Dir, "add", ".")
	run(t, ch.Dir, "commit", "--quiet", "-m", "draft")
	if err := s.DeleteChannel("docs"); err == nil || !strings.Contains(err.Error(), "does not have") {
		t.Fatalf("delete with unmerged commits: %v", err)
	}
	// Merged back into the repo: delete goes through.
	if _, err := s.MergeChannel("docs"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "draft.md")); err != nil {
		t.Fatal("merge did not bring the commit in")
	}
	if err := s.UnarchiveChannel("docs"); err != nil || scheduleState(s).Paused {
		t.Fatal("unarchive", err)
	}
	s.ArchiveChannel("docs")
	if err := s.DeleteChannel("docs"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ch.Dir); !os.IsNotExist(err) {
		t.Error("clone still there")
	}
	if len(s.Schedules(luiz)) != 0 {
		t.Error("schedules kept")
	}
	if _, err := s.Task(t1.ID); err == nil {
		t.Error("tasks kept")
	}
	if b := run(t, repo, "branch", "--list", "sb/docs"); b != "" {
		t.Errorf("a branch was created in the repo: %q", b)
	}
}

// ---- restarts ----

func TestRestartInTheMiddleOfAQueue(t *testing.T) {
	h := newFakeHost()
	dir := t.TempDir()
	s := newTestServer(t, dir, h)
	s.cfg.ChannelsDir = t.TempDir()
	s.CreateChannel("a", t.TempDir(), "", "fake", luiz)
	s.CreateChannel("b", t.TempDir(), "", "fake", luiz)
	zero := 0
	s.AddSchedule(ScheduleSpec{Channel: "a", Text: "scheduled", Every: "1h", MaxRetries: &zero}, luiz)
	ta1, _ := s.SendChannel("a", "a1", "", "", luiz)
	ta2, _ := s.SendChannel("a", "a2", "", "", luiz)
	tick(s)
	as := channelSession(t, s, "a")
	h.set(as.Terminal, "> ")
	tick(s) // a1 running

	// Channel b's session was still launching when the server died.
	tb, _ := s.SendChannel("b", "b1", "", "", luiz)
	s.mu.Lock()
	bc, _ := s.findChannelLocked("b")
	half := &Session{ID: "shalf1", Agent: "fake", Dir: bc.Dir, Channel: bc.ID, Terminal: "sb-shalf1",
		Status: SessStarting, Launching: true, Created: time.Now(), Updated: time.Now()}
	s.reg.Sessions = append(s.reg.Sessions, half)
	s.findTaskLocked(tb.ID).Session = half.ID
	s.saveLocked()
	s.mu.Unlock()

	h.gone[as.Terminal] = true // a's terminal dies too
	s2 := newTestServer(t, dir, h)
	s2.cfg.ChannelsDir = s.cfg.ChannelsDir
	if got, _ := s2.Session(half.ID); got.Status != SessLost || got.Launching {
		t.Fatalf("half-launched session %+v", got)
	}
	if !h.gone["sb-shalf1"] {
		t.Error("its terminal was not killed")
	}
	if got := mustTask(t, s2, tb.ID); got.Status != TaskQueued || got.Session != "" {
		t.Fatalf("its task should be back in the queue: %+v", got)
	}
	if got := mustTask(t, s2, ta1.ID); got.Status != TaskLost {
		t.Fatalf("running task on a lost session: %+v", got)
	}
	if got := mustTask(t, s2, ta2.ID); got.Status != TaskQueued {
		t.Fatalf("queued task: %+v", got)
	}
	tick(s2)
	if mustTask(t, s2, ta2.ID).Session == "" || mustTask(t, s2, tb.ID).Session == "" {
		t.Fatal("queues not dispatched again after the restart")
	}
}

func TestStoppingALaunchingSessionUndoesIt(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	s.CreateChannel("work", t.TempDir(), "", "fake", luiz)
	t1, _ := s.SendChannel("work", "one", "", "", luiz)
	s.mu.Lock()
	launches := s.dispatchLocked(time.Now())
	s.mu.Unlock()
	if len(launches) != 1 {
		t.Fatalf("%d launches", len(launches))
	}
	tick(s) // the launching session holds the slot: no second launch
	if len(s.Sessions()) != 1 {
		t.Fatalf("one-session cap broken while launching: %d", len(s.Sessions()))
	}
	s.StopChannel("work")
	s.launchChannel(launches[0])
	if !h.gone[launches[0].Terminal] {
		t.Fatal("a session stopped while launching kept its terminal")
	}
	if got := mustTask(t, s, t1.ID); got.Status != TaskQueued || got.Session != "" {
		t.Fatalf("task of a session stopped before delivery: %+v", got)
	}
}

func TestChannelInstructionsGoAheadOfEachTask(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	if _, err := s.CreateChannel("work", t.TempDir(), "", "fake", luiz); err != nil {
		t.Fatal(err)
	}
	text, icon, color := "  Answer in Portuguese.\nNever push.  ", "chart.bar", "9589e7"
	ch, err := s.UpdateChannel("work", ChannelUpdate{Instructions: &text, Icon: &icon, Color: &color})
	if err != nil {
		t.Fatal(err)
	}
	if ch.Instructions != "Answer in Portuguese.\nNever push." || ch.Icon != "chart.bar" || ch.Color != "9589E7" {
		t.Fatalf("updated channel %+v", ch)
	}
	// A nil field keeps its value; GET /channels shows them.
	if _, err := s.UpdateChannel("work", ChannelUpdate{}); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.ChannelInfo("work", luiz); v.Instructions != ch.Instructions || v.Icon != icon || v.Color != "9589E7" {
		t.Fatalf("channel view %+v", v)
	}

	s.SendChannel("work", "first", "", "", luiz)
	s.SendChannel("work", "second", "", "", luiz)
	tick(s)
	sess := channelSession(t, s, "work")
	h.set(sess.Terminal, "> ")
	tick(s)
	want := "[#work channel instructions: follow them for this task]\nAnswer in Portuguese.\nNever push.\n[end of channel instructions]\n\n[voice] first"
	if len(h.pasted) != 1 || !strings.HasSuffix(h.pasted[0], want) {
		t.Fatalf("first paste %q, want it to end with %q", h.pasted, want)
	}
	s.Speak(sess.ID, "done")
	tick(s)
	if got := h.pasted[len(h.pasted)-1]; !strings.HasPrefix(got, "[#work channel instructions") || !strings.HasSuffix(got, "[voice] second") {
		t.Fatalf("second paste %q", got)
	}
	if tk, _ := s.ChannelTasks("work"); tk[0].Text != "second" {
		t.Fatalf("the task's own text changed: %q", tk[0].Text)
	}

	// Cleared: tasks go as before.
	empty := ""
	s.UpdateChannel("work", ChannelUpdate{Instructions: &empty})
	s.Speak(sess.ID, "done")
	s.SendChannel("work", "third", "", "", luiz)
	tick(s)
	tick(s)
	if got := h.pasted[len(h.pasted)-1]; got != "[voice] third" {
		t.Fatalf("paste without instructions %q", got)
	}
}

func TestUpdateChannelValidates(t *testing.T) {
	s := newChannelServer(t, newFakeHost())
	s.CreateChannel("work", t.TempDir(), "", "fake", luiz)
	long := strings.Repeat("x", instructionsMax+1)
	for _, c := range []struct {
		name string
		in   ChannelUpdate
	}{
		{"long instructions", ChannelUpdate{Instructions: &long}},
		{"bad icon", ChannelUpdate{Icon: ptr("../etc")}},
		{"icon with spaces", ChannelUpdate{Icon: ptr("a b")}},
		{"short colour", ChannelUpdate{Color: ptr("FFF")}},
		{"named colour", ChannelUpdate{Color: ptr("orange")}},
	} {
		if _, err := s.UpdateChannel("work", c.in); err == nil {
			t.Errorf("%s accepted", c.name)
		}
	}
	if _, err := s.UpdateChannel("nope", ChannelUpdate{}); err == nil {
		t.Error("updated a channel that does not exist")
	}
	// Empty clears; "check" is the app's own glyph.
	if ch, err := s.UpdateChannel("work", ChannelUpdate{Icon: ptr("check"), Color: ptr("")}); err != nil || ch.Icon != "check" {
		t.Fatalf("%+v %v", ch, err)
	}

	// The route: owner only, and it answers 400 on bad input.
	dir := t.TempDir()
	store, _ := auth.Open(filepath.Join(dir, "auth.json"))
	s.cfg.Auth = store
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	call := func(tok string, body string) (int, string) {
		r := httptest.NewRequest("POST", "/channels/work", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if code, _ := call(mainTok, `{"instructions":"x"}`); code != 403 {
		t.Errorf("main updated a channel: %d", code)
	}
	if code, body := call(ownerTok, `{"color":"zz"}`); code != 400 {
		t.Errorf("bad colour: %d %s", code, body)
	}
	if code, body := call(ownerTok, `{"instructions":"Be brief.","color":"4AB645"}`); code != 200 ||
		!strings.Contains(body, `"instructions":"Be brief."`) || !strings.Contains(body, `"color":"4AB645"`) || !strings.Contains(body, `"icon":"check"`) {
		t.Errorf("owner update: %d %s", code, body)
	}
}

func ptr(s string) *string { return &s }
