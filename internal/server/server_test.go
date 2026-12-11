package server

import (
	"strings"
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
func (h *fakeHost) Capture(name string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.screen[name], nil
}
func (h *fakeHost) Paste(name, text string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pasted = append(h.pasted, text)
	return nil
}
func (h *fakeHost) Keys(name string, keys ...string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.keys = append(h.keys, keys)
	return nil
}
func (h *fakeHost) Kill(name string) error             { h.gone[name] = true; return nil }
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
	s, err := New(Config{
		StateDir: dir, URL: "http://x", Exe: "/opt/sb/switchboard",
		Agents: map[string]*agent.Def{"fake": def}, Host: h,
		IdleGrace: time.Millisecond, PasteDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMessageRoundTrip(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	sess, err := s.StartSession("fake", t.TempDir(), "demo")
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
	sess, _ := s.StartSession("fake", t.TempDir(), "")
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
	alive, _ := s.StartSession("fake", t.TempDir(), "alive")
	dead, _ := s.StartSession("fake", t.TempDir(), "dead")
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
