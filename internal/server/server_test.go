package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"switchboard/internal/auth"
	"switchboard/internal/host"
	"sync"
	"testing"
	"time"

	"switchboard/internal/agent"
)

// fakeHost is a terminal whose screen the test sets by hand.
type fakeHost struct {
	mu      sync.Mutex
	screen  map[string]string
	gone    map[string]bool
	pasted  []string
	keys    [][]string
	started []string
	sizes   []string
	typed   []string
	failIO  error // Paste and Keys fail with it, when set
	failKey error // Keys alone fails with it, when set
}

func newFakeHost() *fakeHost {
	return &fakeHost{screen: map[string]string{}, gone: map[string]bool{}}
}

func (h *fakeHost) Start(name, dir string, env map[string]string, argv []string, log string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.started = append(h.started, name)
	return nil
}
func (h *fakeHost) Status(name string) (bool, bool, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.gone[name], false, ""
}
func (h *fakeHost) Resize(name string, cols, rows int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sizes = append(h.sizes, fmt.Sprintf("%s %dx%d", name, cols, rows))
	return nil
}
func (h *fakeHost) Restore(name string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sizes = append(h.sizes, name+" restore")
	return nil
}
func (h *fakeHost) CaptureAll(name string, history int) (string, string, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return "old line", h.screen[name], false, nil
}
func (h *fakeHost) Type(name, text string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.typed = append(h.typed, text)
	return nil
}
func (h *fakeHost) Scroll(name string, lines int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.typed = append(h.typed, fmt.Sprintf("scroll %d", lines))
	return nil
}
func (h *fakeHost) resizes() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.sizes...)
}
func (h *fakeHost) Capture(name string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.screen[name], nil
}
func (h *fakeHost) Paste(name, text string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failIO != nil {
		return h.failIO
	}
	h.pasted = append(h.pasted, text)
	return nil
}
func (h *fakeHost) Keys(name string, keys ...string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failIO != nil {
		return h.failIO
	}
	if h.failKey != nil {
		return h.failKey
	}
	h.keys = append(h.keys, keys)
	return nil
}
func (h *fakeHost) Kill(name string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.gone[name] = true
	return nil
}
func (h *fakeHost) AttachCommand(name string) []string { return []string{"true"} }
func (h *fakeHost) set(name, screen string)            { h.mu.Lock(); h.screen[name] = screen; h.mu.Unlock() }

const testAgent = `
name = "fake"
command = ["fake"]
[keys]
submit = ["Enter"]
interrupt = ["Escape"]
[screen]
busy = "WORKING"
ready = "(?m)^> $"
[[prompts]]
name = "permission"
match = "Allow\\?"
allow = ["y"]
deny = ["n"]
`

func newTestServer(t *testing.T, dir string, h *fakeHost) *Server {
	t.Helper()
	def, err := agent.Parse([]byte(testAgent))
	if err != nil {
		t.Fatal(err)
	}
	boxed, err := agent.Parse([]byte(strings.Replace(testAgent, `name = "fake"`, `name = "boxed"`, 1) + "\n[container]\nimage = \"img\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Config{
		StateDir: dir, URL: "http://x", Exe: "/opt/sb/switchboard",
		Agents: map[string]*agent.Def{"fake": def, "boxed": boxed}, Host: h,
		Sandbox: &fakeSandbox{}, AllowHost: true,
		IdleGrace: time.Millisecond, PasteDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.StopVocab) // no list rebuild outlives the test (vocab.go)
	return s
}

func TestMessageRoundTrip(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	sess, err := s.StartSession("fake", t.TempDir(), "demo", luiz)
	if err != nil {
		t.Fatal(err)
	}

	// A prompt at startup waits on a human; only approve answers it.
	h.set(sess.Terminal, "Allow?")
	s.Tick()
	if got, _ := s.Session("demo"); got.Status != SessWaiting || got.Prompt != "permission" {
		t.Fatalf("want waiting on permission, got %s/%s", got.Status, got.Prompt)
	}
	if _, err := s.Answer("demo", true); err != nil {
		t.Fatal(err)
	}
	if k := h.keys[len(h.keys)-1]; strings.Join(k, ",") != "y" {
		t.Fatalf("approve sent %v, want [y]", k)
	}

	// Queue a message while the session is still not ready: nothing is typed.
	task, err := s.Send("demo", "list the files")
	if err != nil {
		t.Fatal(err)
	}
	s.Tick()
	if len(h.pasted) != 0 {
		t.Fatalf("typed into a session that was not ready: %q", h.pasted)
	}

	// Ready: the first message carries the standing instruction.
	h.set(sess.Terminal, "> ")
	s.Tick()
	if len(h.pasted) != 1 || !strings.HasPrefix(h.pasted[0], StandingInstruction("/opt/sb/switchboard")) ||
		!strings.HasSuffix(h.pasted[0], "[voice] list the files") {
		t.Fatalf("bad first paste: %q", h.pasted)
	}
	if tk, _ := s.Task(task.ID); tk.Status != TaskRunning {
		t.Fatalf("task %s, want running", tk.Status)
	}

	// The agent replies through speak.
	if _, err := s.Speak(sess.ID, "Three files, all Go."); err != nil {
		t.Fatal(err)
	}
	if tk, _ := s.Task(task.ID); tk.Status != TaskDone || tk.Reply != "Three files, all Go." {
		t.Fatalf("task after speak: %+v", tk)
	}

	// Later messages are only marked [voice].
	if _, err := s.Send("demo", "thanks"); err != nil {
		t.Fatal(err)
	}
	s.Tick()
	if last := h.pasted[len(h.pasted)-1]; last != "[voice] thanks" {
		t.Fatalf("second paste %q", last)
	}
}

func TestFinishedWithoutSpeaking(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	sess, _ := s.StartSession("fake", t.TempDir(), "", luiz)
	h.set(sess.Terminal, "> ")
	s.Tick()
	task, _ := s.Send(sess.ID, "do it")
	s.Tick() // delivered
	h.set(sess.Terminal, "WORKING")
	s.Tick()
	h.set(sess.Terminal, "> ")
	s.Tick() // idle starts
	time.Sleep(5 * time.Millisecond)
	s.Tick() // grace over
	tk, _ := s.Task(task.ID)
	if tk.Status != TaskDone || tk.Note == "" {
		t.Fatalf("want done with a note, got %+v", tk)
	}
}

func TestRestartMarksGoneSessionsLost(t *testing.T) {
	dir := t.TempDir()
	h := newFakeHost()
	s := newTestServer(t, dir, h)
	alive, _ := s.StartSession("fake", t.TempDir(), "alive", luiz)
	dead, _ := s.StartSession("fake", t.TempDir(), "dead", luiz)
	task, _ := s.Send("dead", "hello")

	// The server goes away; one terminal dies meanwhile.
	h.gone[dead.Terminal] = true
	s2 := newTestServer(t, dir, h)

	if got, _ := s2.Session(dead.ID); got.Status != SessLost {
		t.Errorf("dead session: %s, want lost", got.Status)
	}
	if got, _ := s2.Session(alive.ID); got.Status != SessStarting {
		t.Errorf("alive session: %s, want starting (re-read from screen)", got.Status)
	}
	if tk, _ := s2.Task(task.ID); tk.Status != TaskLost {
		t.Errorf("task on dead session: %s, want lost", tk.Status)
	}
}

type fakeSandbox struct {
	last     host.RunSpec
	prepared int
	removed  []string
	failPrep bool
	noRoom   bool
	// noRoomOnce refuses the next start only.
	noRoomOnce bool
	// noImage: images that aren't built.
	noImage map[string]bool
}

func (f *fakeSandbox) Prepare() error {
	if f.failPrep {
		return errors.New("no firewall")
	}
	f.prepared++
	return nil
}
func (f *fakeSandbox) CheckImage(image string) error {
	if f.noImage[image] {
		return errors.New("image " + image + " is not built: run `make agent-images`")
	}
	return nil
}
func (f *fakeSandbox) CheckProjectDir(string) error { return nil }
func (f *fakeSandbox) CheckRoom() error {
	if f.noRoom || f.noRoomOnce {
		f.noRoomOnce = false
		return errors.New("the Docker VM has only 58 MiB of memory free")
	}
	return nil
}
func (f *fakeSandbox) Command(r host.RunSpec) []string {
	f.last = r
	return append([]string{"docker", "run", r.Name, r.Image}, r.Cmd...)
}
func (f *fakeSandbox) ServerURL() string        { return "https://192.168.5.2:7317" }
func (f *fakeSandbox) Remove(name string) error { f.removed = append(f.removed, name); return nil }

func TestContainerSessionRepliesThroughOutbox(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	sess, err := s.StartSession("boxed", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Container == "" || sess.Outbox == "" {
		t.Fatalf("container session without container/outbox: %+v", sess)
	}
	h.set(sess.Terminal, "> ")
	s.Tick()
	task, _ := s.Send(sess.ID, "hi")
	s.Tick()
	if !strings.Contains(h.pasted[0], "  switchboard speak") {
		t.Fatalf("container sessions must be told the in-image command, got %q", h.pasted[0])
	}
	// The agent writes its reply to the outbox; a partial line waits.
	box := filepath.Join(sess.Outbox, "outbox.jsonl")
	os.WriteFile(box, []byte(`{"text":"Done, two files."}`+"\n"+`{"text":"par`), 0o600)
	s.Tick()
	if tk, _ := s.Task(task.ID); tk.Status != TaskDone || tk.Reply != "Done, two files." {
		t.Fatalf("task after outbox reply: %+v", tk)
	}
	s.Tick() // the same line is not read twice
	if got, _ := s.Session(sess.ID); got.OutboxRead != int64(len(`{"text":"Done, two files."}`)+1) {
		t.Fatalf("outbox read position %d", got.OutboxRead)
	}
	if err := s.Stop(sess.ID); err != nil {
		t.Fatal(err)
	}
	if fs := s.cfg.Sandbox.(*fakeSandbox); len(fs.removed) == 0 {
		t.Fatal("stopping a container session must remove its container")
	}
}

func TestSandboxRules(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	s.cfg.AllowHost = false
	if _, err := s.StartSession("fake", t.TempDir(), "", luiz); err == nil {
		t.Error("a host agent started without --allow-host-agents")
	}
	s.cfg.Sandbox.(*fakeSandbox).failPrep = true
	if _, err := s.StartSession("boxed", t.TempDir(), "", luiz); err == nil {
		t.Error("a container session started without its firewall")
	}
}

var luiz = auth.Caller{Role: auth.Owner, Name: "test"}

func TestLostSubmitIsPressedAgain(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	s.cfg.ResubmitAfter = time.Millisecond
	sess, _ := s.StartSession("fake", t.TempDir(), "", luiz)
	h.set(sess.Terminal, "> ")
	s.Tick()
	s.Send(sess.ID, "hi")
	s.Tick()                     // pasted and submitted
	for range maxResubmits + 3 { // still idle, never busy: submit again, a few times
		time.Sleep(5 * time.Millisecond)
		s.Tick()
	}
	enters := 0
	for _, k := range h.keys {
		if len(k) == 1 && k[0] == "Enter" {
			enters++
		}
	}
	if len(h.pasted) != 1 || enters != 1+maxResubmits {
		t.Fatalf("pasted %d times, Enter %d times", len(h.pasted), enters)
	}
}

func TestNoWorkerStartsWhenTheVMIsOutOfMemory(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	s.cfg.Sandbox.(*fakeSandbox).noRoom = true
	_, err := s.StartSession("boxed", t.TempDir(), "", luiz)
	if err == nil || !strings.Contains(err.Error(), "memory") {
		t.Fatalf("start with no memory: %v, want a memory error", err)
	}
	if len(s.Sessions()) != 0 {
		t.Errorf("a session was created anyway: %+v", s.Sessions())
	}
}

func TestResolveTask(t *testing.T) {
	h := newFakeHost()
	dir := t.TempDir()
	s := newTestServer(t, dir, h)
	sess, _ := s.StartSession("fake", t.TempDir(), "demo", luiz)
	task, _ := s.Send("demo", "look at this")
	h.set(sess.Terminal, "> ")
	s.Tick()

	store, _ := auth.Open(filepath.Join(dir, "auth.json"))
	s.cfg.Auth = store
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	call := func(tok, path string) (int, string) {
		r := httptest.NewRequest("POST", path, nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if code, _ := call(mainTok, "/tasks/"+task.ID+"/resolve"); code != 403 {
		t.Errorf("main resolved a task: %d", code)
	}
	if code, _ := call(ownerTok, "/tasks/t000000/resolve"); code != 404 {
		t.Errorf("unknown task: %d", code)
	}
	code, body := call(ownerTok, "/tasks/"+task.ID+"/resolve")
	if code != 200 || !strings.Contains(body, `"resolved":true`) {
		t.Fatalf("resolve: %d %s", code, body)
	}
	// Only the flag: the task still runs, and the flag survives a restart.
	if tk, _ := s.Task(task.ID); !tk.Resolved || tk.Status != TaskRunning {
		t.Fatalf("task %+v", tk)
	}
	s2, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if tk, _ := s2.Task(task.ID); !tk.Resolved {
		t.Fatal("resolved lost on restart")
	}
}

func TestSessionActiveAt(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	sess, _ := s.StartSession("fake", t.TempDir(), "demo", luiz)
	if sess.ActiveAt.IsZero() {
		t.Fatal("a new session has no active_at")
	}
	at := func() time.Time { got, _ := s.Session("demo"); return got.ActiveAt }
	step := func(what string, f func()) {
		t.Helper()
		before := at()
		time.Sleep(2 * time.Millisecond)
		f()
		if !at().After(before) {
			t.Errorf("%s did not move active_at", what)
		}
	}
	h.set(sess.Terminal, "> ")
	step("going idle", s.Tick)
	task, _ := s.Send("demo", "go")
	step("starting a task", s.Tick)
	h.set(sess.Terminal, "Allow?")
	step("waiting on Luiz", s.Tick)
	step("the task ending", func() { s.Speak(sess.ID, "done") })
	if tk, _ := s.Task(task.ID); tk.Status != TaskDone {
		t.Fatalf("task %+v", tk)
	}
	step("stopping", func() { s.Stop("demo") })

	// JSON carries it; an old registry gets it from updated.
	data, _ := json.Marshal(Session{})
	if !strings.Contains(string(data), `"active_at"`) {
		t.Fatalf("no active_at in %s", data)
	}
	dir := t.TempDir()
	old := `{"sessions":[{"id":"s1","agent":"fake","status":"exited","updated":"2026-01-02T03:04:05Z"}]}`
	os.WriteFile(filepath.Join(dir, "registry.json"), []byte(old), 0o600)
	r, err := loadRegistry(filepath.Join(dir, "registry.json"))
	if err != nil || !r.Sessions[0].ActiveAt.Equal(r.Sessions[0].Updated) {
		t.Fatalf("old registry: %+v %v", r.Sessions, err)
	}
}
