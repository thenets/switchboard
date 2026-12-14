package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/agent"
	"switchboard/internal/auth"
)

var mainCaller = auth.Caller{Role: auth.Main, Name: "main session"}

func TestMainSessionStartsWaitForLuiz(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)

	// Default: ask. Nothing starts until Luiz answers.
	dir := configureTestProject(t, s)
	req, err := s.StartSession("project", dir, "w1", mainCaller)
	if err != nil {
		t.Fatal(err)
	}
	if req.Status != SessWaiting || req.Prompt != "start" || !req.PendingStart || len(h.started) != 0 {
		t.Fatalf("not held for approval: %+v, started %v", req, h.started)
	}
	s.Tick() // a pending start has no terminal: the watcher must leave it alone
	if got, _ := s.Session(req.ID); got.Status != SessWaiting {
		t.Fatalf("pending start touched by the watcher: %+v", got)
	}
	if _, err := s.Answer(req.ID, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Session(req.ID); got.Status != SessIdle || got.Mode != ModeProject || got.PendingStart || len(h.started) != 0 {
		t.Fatalf("approved start did not launch: %+v %v", got, h.started)
	}

	denied, _ := s.StartSession("project", dir, "w2", mainCaller)
	if _, err := s.Answer(denied.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Session(denied.ID); got.Status != SessExited || len(h.started) != 0 {
		t.Fatalf("denied start: %+v %v", got, h.started)
	}

	// Free: the main session starts workers itself.
	if _, err := s.SetSettings(Settings{MainStartsWorkers: StartFree}); err != nil {
		t.Fatal(err)
	}
	free, _ := s.StartSession("project", dir, "w3", mainCaller)
	if free.PendingStart || free.Status != SessIdle || len(h.started) != 0 || free.StartedBy != "main" {
		t.Fatalf("free start: %+v %v", free, h.started)
	}
	if _, err := s.SetSettings(Settings{MainStartsWorkers: "whatever"}); err == nil {
		t.Fatal("bad setting accepted")
	}
}

func TestMainSessionGetsItsOwnTokenAndNetwork(t *testing.T) {
	h := newFakeHost()
	dir := t.TempDir()
	s := newTestServer(t, dir, h)
	store, _ := auth.Open(filepath.Join(dir, "auth.json"))
	s.cfg.Auth, s.cfg.Pin = store, "PIN"
	def, err := agent.Parse([]byte(strings.Replace(testAgent, `name = "fake"`, "name = \"main\"\nstanding_instruction = false", 1) +
		"\n[container]\nmain_model = \"test-model\"\nimage = \"main-img\"\nrole = \"main\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Agents["main"] = def
	s.cfg.MainKeyFile = filepath.Join(dir, "key")

	if _, err := s.StartSession("main", "", "", mainCaller); err == nil {
		t.Fatal("the main session started the main session")
	}
	if _, err := s.StartSession("main", "", "", luiz); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("started without an API key: %v", err)
	}
	os.WriteFile(s.cfg.MainKeyFile, []byte("k\n"), 0o600)
	m, err := s.StartSession("main", "", "main", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartSession("main", "", "", luiz); err == nil {
		t.Fatal("two main sessions")
	}
	spec := s.cfg.Sandbox.(*fakeSandbox).last
	if spec.Env["SWITCHBOARD_MAIN_MODEL"] != "test-model" {
		t.Error("missing configured main model")
	}
	if !spec.Control || spec.ProjectDir != "" || len(spec.Mounts) != 2 || !spec.Mounts[0].ReadOnly || !spec.Mounts[1].ReadOnly {
		t.Fatalf("main spec %+v", spec)
	}
	for _, v := range spec.Env {
		if strings.Contains(v, "sbt_") {
			t.Fatal("token in the container's environment")
		}
	}
	data, _ := os.ReadFile(filepath.Join(spec.Mounts[0].Host, "client.json"))
	tok := between(string(data), `"token":"`, `"`)
	r, _ := http.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	if c, err := store.Authenticate(r); err != nil || c.Role != auth.Main {
		t.Fatalf("main token: %+v %v", c, err)
	}

	// No standing instruction for the main session: it has its own.
	h.set(m.Terminal, "> ")
	s.Tick()
	s.Send(m.ID, "hello")
	s.Tick()
	if h.pasted[len(h.pasted)-1] != "[voice] hello" {
		t.Fatalf("pasted %q", h.pasted[len(h.pasted)-1])
	}

	if err := s.Stop(m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Authenticate(r); err == nil {
		t.Fatal("main token still works after its session ended")
	}
}

func TestSpeakingUnpromptedIsKept(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	sess, _ := s.StartSession("fake", t.TempDir(), "", luiz)
	if _, err := s.Speak(sess.ID, "worker box finished"); err != nil {
		t.Fatal(err)
	}
	ts, _ := s.Tasks(sess.ID)
	if len(ts) != 1 || ts[0].Reply != "worker box finished" || ts[0].Text != "" || ts[0].Status != TaskDone {
		t.Fatalf("tasks %+v", ts)
	}
}

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	return s[:strings.Index(s, b)]
}

func TestAnsweringChecksWhichPrompt(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	dir := configureTestProject(t, s)
	req, err := s.StartSession("project", dir, "w1", mainCaller)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AnswerPrompt(req.ID, true, "trust"); err == nil {
		t.Fatal("a start was approved as a trust prompt")
	}
	if got, _ := s.Session(req.ID); !got.PendingStart || len(h.started) != 0 {
		t.Fatalf("refused answer changed the session: %+v", got)
	}
	if _, err := s.AnswerPrompt(req.ID, true, "start"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Session(req.ID); got.Status != SessIdle || len(h.started) != 0 {
		t.Fatalf("approved start did not ready the verified worker: %+v", got)
	}
}

// TN-495: start_worker's task is sent to the new session at once; it waits
// in the queue while the start waits for Luiz, and a denied start fails it.
func TestATaskSentToAPendingStartWaitsForTheAnswer(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	dir := configureTestProject(t, s)
	req, err := s.StartSession("project", dir, "w1", mainCaller)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.queueProjectJob(req.ID, false, ProjectAction{Tool: "read", Target: "README"}, mainCaller)
	if err != nil {
		t.Fatalf("a pending start refused its first task: %v", err)
	}
	s.Tick()
	if got, _ := s.Task(task.ID); got.Status != TaskQueued {
		t.Fatalf("delivered before the start was approved: %+v", got)
	}
	if _, err := s.Answer(req.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Task(task.ID); got.Status != TaskFailed {
		t.Fatalf("a denied start left its task %s", got.Status)
	}
}
