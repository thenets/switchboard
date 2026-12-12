package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"switchboard/internal/auth"
)

// fakeCleaner answers with a fixed fix list, an error, or blocks.
type fakeCleaner struct {
	mu     sync.Mutex
	answer string
	err    error
	block  time.Duration // sleep this long, ignoring ctx
	got    []CleanupInput
}

func (f *fakeCleaner) Clean(ctx context.Context, in CleanupInput) (string, error) {
	f.mu.Lock()
	f.got = append(f.got, in)
	answer, err, block := f.answer, f.err, f.block
	f.mu.Unlock()
	if block > 0 {
		time.Sleep(block)
	}
	return answer, err
}

func (f *fakeCleaner) calls() []CleanupInput {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]CleanupInput(nil), f.got...)
}

// cleanupServer: a server with a cleaner and one ready session "demo".
func cleanupServer(t *testing.T, c Cleaner) (*Server, *fakeHost, Session) {
	t.Helper()
	h := newFakeHost()
	s := newChannelServer(t, h)
	s.cfg.Cleaner = c
	s.cfg.CleanupTimeout = 200 * time.Millisecond
	sess, err := s.StartSession("fake", mkdir(t, "login-app"), "demo", luiz)
	if err != nil {
		t.Fatal(err)
	}
	h.set(sess.Terminal, "> ")
	s.Tick()
	return s, h, sess
}

func mkdir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func lastPaste(h *fakeHost) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.pasted) == 0 {
		return ""
	}
	p := h.pasted[len(h.pasted)-1]
	if i := strings.LastIndex(p, "[voice] "); i > 0 { // after the standing instruction
		p = p[i:]
	}
	return p
}

func TestSpokenMessageCleaned(t *testing.T) {
	c := &fakeCleaner{answer: "open code => opencode\nstupid agents => subagents"}
	s, h, _ := cleanupServer(t, c)
	raw := "ask the stupid agents to run open code"
	task, err := s.SendSpoken("demo", raw)
	if err != nil {
		t.Fatal(err)
	}
	want := "ask the subagents to run opencode"
	if task.Text != want || task.Raw != raw || !task.Voice {
		t.Fatalf("task %+v", task)
	}
	if got, _ := s.Task(task.ID); got.Text != want || got.Raw != raw {
		t.Fatalf("stored task %+v", got)
	}
	s.Tick()
	if got := lastPaste(h); got != "[voice] "+want+"\n[as heard: "+raw+"]" {
		t.Fatalf("pasted %q", got)
	}
}

func TestSpokenMessageUnchanged(t *testing.T) {
	for name, answer := range map[string]string{
		"none":         "NONE",
		"empty":        "",
		"not in text":  "pie => Pi",
		"same":         "tests => tests",
		"chatter":      "The transcript looks fine to me.",
		"too long":     "run the tests in the folder please => do something else entirely here",
		"empty fixed":  "tests =>",
		"part of word": "test => check",
	} {
		t.Run(name, func(t *testing.T) {
			c := &fakeCleaner{answer: answer}
			s, h, _ := cleanupServer(t, c)
			task, err := s.SendSpoken("demo", "run the tests")
			if err != nil {
				t.Fatal(err)
			}
			if task.Text != "run the tests" || task.Raw != "" || !task.Voice {
				t.Fatalf("task %+v", task)
			}
			s.Tick()
			if got := lastPaste(h); got != "[voice] run the tests" {
				t.Fatalf("pasted %q", got)
			}
		})
	}
}

func TestSpokenMessageFallback(t *testing.T) {
	for name, c := range map[string]*fakeCleaner{
		"timeout": {answer: "tests => specs", block: 2 * time.Second},
		"error":   {err: errors.New("API down")},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := cleanupServer(t, c)
			start := time.Now()
			task, err := s.SendSpoken("demo", "run the tests")
			if err != nil {
				t.Fatal(err)
			}
			if took := time.Since(start); took > time.Second {
				t.Fatalf("waited %v past the %v timeout", took, s.cfg.CleanupTimeout)
			}
			if task.Text != "run the tests" || task.Raw != "" || !task.Voice {
				t.Fatalf("task %+v", task)
			}
		})
	}
}

// The cleaner runs without the server lock: the server answers meanwhile.
func TestCleanupDoesNotHoldTheLock(t *testing.T) {
	c := &fakeCleaner{answer: "NONE", block: 150 * time.Millisecond}
	s, _, _ := cleanupServer(t, c)
	done := make(chan struct{})
	go func() {
		_, _ = s.SendSpoken("demo", "run the tests")
		close(done)
	}()
	for len(c.calls()) == 0 {
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	_ = s.Sessions()
	if took := time.Since(start); took > 50*time.Millisecond {
		t.Fatalf("Sessions waited %v on the cleanup", took)
	}
	<-done
}

func TestTypedTextNotCleaned(t *testing.T) {
	c := &fakeCleaner{answer: "tests => specs"}
	s, h, _ := cleanupServer(t, c)
	if _, err := s.CreateChannel("work", t.TempDir(), "", "fake", luiz); err != nil {
		t.Fatal(err)
	}
	task, err := s.Send("demo", "run the tests")
	if err != nil {
		t.Fatal(err)
	}
	ct, err := s.SendChannel("work", "run the tests", "", "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.calls()) != 0 {
		t.Fatalf("typed text went to the cleaner: %+v", c.calls())
	}
	if task.Text != "run the tests" || task.Voice || task.Raw != "" || ct.Text != "run the tests" || ct.Voice {
		t.Fatalf("tasks %+v %+v", task, ct)
	}
	s.Tick()
	if got := lastPaste(h); got != "[voice] run the tests" {
		t.Fatalf("pasted %q", got)
	}
}

func TestCleanupSettingOff(t *testing.T) {
	c := &fakeCleaner{answer: "tests => specs"}
	s, _, _ := cleanupServer(t, c)
	if st := s.Settings(); st.VoiceCleanup == nil || !*st.VoiceCleanup {
		t.Fatalf("voice cleanup should default on: %+v", st)
	}
	off := false
	st, err := s.SetSettings(Settings{VoiceCleanup: &off})
	if err != nil || *st.VoiceCleanup {
		t.Fatalf("settings %+v, %v", st, err)
	}
	// Another setting changed later keeps it off.
	if st, _ := s.SetSettings(Settings{SessionPolicy: PolicyNew}); *st.VoiceCleanup {
		t.Fatal("changing another setting turned it back on")
	}
	task, err := s.SendSpoken("demo", "run the tests")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.calls()) != 0 || task.Text != "run the tests" || task.Raw != "" || !task.Voice {
		t.Fatalf("task %+v, cleaner calls %d", task, len(c.calls()))
	}
}

func TestCleanupContextFromTheRightConversation(t *testing.T) {
	c := &fakeCleaner{answer: "NONE"}
	s, h, demo := cleanupServer(t, c)
	other, err := s.StartSession("fake", mkdir(t, "mumble-neo"), "other", luiz)
	if err != nil {
		t.Fatal(err)
	}
	h.set(other.Terminal, "> ")
	s.Tick()
	if _, err := s.Rename("demo", "Fixing the login bug"); err != nil {
		t.Fatal(err)
	}
	round := func(ref, sessID, text, reply string) {
		t.Helper()
		if _, err := s.Send(ref, text); err != nil {
			t.Fatal(err)
		}
		s.Tick()
		if _, err := s.Speak(sessID, reply); err != nil {
			t.Fatal(err)
		}
		s.Tick()
	}
	for i := 1; i <= 4; i++ {
		round("demo", demo.ID, "demo message "+string(rune('0'+i)), "demo reply "+string(rune('0'+i)))
	}
	round("other", other.ID, "other message", "other reply")

	if _, err := s.SendSpoken("demo", "and now?"); err != nil {
		t.Fatal(err)
	}
	in := c.calls()[0]
	if in.Text != "and now?" || len(in.Recent) != 3 ||
		in.Recent[0].Asked != "demo message 2" || in.Recent[2].Asked != "demo message 4" || in.Recent[2].Answered != "demo reply 4" {
		t.Fatalf("context for demo: %+v", in.Recent)
	}
	for _, turn := range in.Recent {
		if strings.Contains(turn.Asked, "other") {
			t.Fatalf("another session's message in demo's context: %+v", in.Recent)
		}
	}
	gloss := strings.Join(in.Glossary, "|")
	for _, w := range []string{"Switchboard", "opencode", "Pi", "subagents", "tmux", "Tailscale", "fake", "boxed",
		"Fixing the login bug", "demo", "login-app", "mumble-neo"} {
		if !strings.Contains("|"+gloss+"|", "|"+w+"|") {
			t.Errorf("glossary lacks %q: %s", w, gloss)
		}
	}

	// A channel: its own tasks only, and its name in the glossary.
	if _, err := s.CreateChannel("work", t.TempDir(), "", "fake", luiz); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendChannel("work", "channel message", "", "", luiz); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendChannelSpoken("work", "and the channel?", "", "", luiz); err != nil {
		t.Fatal(err)
	}
	in = c.calls()[1]
	if len(in.Recent) != 1 || in.Recent[0].Asked != "channel message" {
		t.Fatalf("context for the channel: %+v", in.Recent)
	}
	if !strings.Contains("|"+strings.Join(in.Glossary, "|")+"|", "|work|") {
		t.Fatalf("glossary lacks the channel: %v", in.Glossary)
	}
	// A message to the channel's session: the channel's conversation.
	tick(s)
	sess := channelSession(t, s, "work")
	if _, err := s.SendSpoken(sess.ID, "to its session"); err != nil {
		t.Fatal(err)
	}
	in = c.calls()[2]
	if len(in.Recent) != 2 || in.Recent[1].Asked != "and the channel?" {
		t.Fatalf("context for the channel's session: %+v", in.Recent)
	}
}

func TestSpokenChannelTaskCleaned(t *testing.T) {
	c := &fakeCleaner{answer: "pie => Pi"}
	s, _, _ := cleanupServer(t, c)
	if _, err := s.CreateChannel("work", t.TempDir(), "", "fake", luiz); err != nil {
		t.Fatal(err)
	}
	task, err := s.SendChannelSpoken("work", "start a pie worker", "", "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if task.Text != "start a Pi worker" || task.Raw != "start a pie worker" || !task.Voice {
		t.Fatalf("task %+v", task)
	}
	if _, err := s.SendChannelSpoken("work", "x", "sideways", "", luiz); err == nil || len(c.calls()) != 1 {
		t.Fatalf("a bad mode should fail before the cleanup: %v, %d calls", err, len(c.calls()))
	}
}

func TestApplyFixes(t *testing.T) {
	for _, c := range []struct {
		text, answer, want string
		n                  int
	}{
		{"open code is open", "open code => opencode", "opencode is open", 1},
		{"Open  Code and open code", "open code => opencode", "opencode and opencode", 1},
		{"a pie and a pier", "pie => Pi", "a Pi and a pier", 1},
		{"the stupid agents", "- \"stupid agents\" => \"subagents\"", "the subagents", 1},
		{"use t mux", "t mux => tmux\nfoo => bar", "use tmux", 1},
		{"cost (1+2)", "(1+2) => three", "cost three", 1},
		{"leave it", "NONE", "leave it", 0},
		{"leave it", "leave => ", "leave it", 0},
		{"short", "a b c d e f => x", "short", 0},
	} {
		got, n := applyFixes(c.text, parseFixes(c.answer))
		if got != c.want || n != c.n {
			t.Errorf("applyFixes(%q, %q) = %q, %d; want %q, %d", c.text, c.answer, got, n, c.want, c.n)
		}
	}
}

func TestCleanupPrompt(t *testing.T) {
	p := cleanupPrompt(CleanupInput{Text: "hi pie", Glossary: []string{"Pi", "tmux"},
		Recent: []Turn{{Asked: "list files", Answered: "Three."}, {Asked: "and?"}}})
	want := "Glossary: Pi, tmux\n\n<conversation>\nLuiz: list files\nAgent: Three.\nLuiz: and?\n</conversation>\n\n<transcript>\nhi pie\n</transcript>"
	if p != want {
		t.Fatalf("prompt:\n%s", p)
	}
}

func TestAPIVoiceFlag(t *testing.T) {
	c := &fakeCleaner{answer: "pie => Pi"}
	s, _, sess := cleanupServer(t, c)
	dir := t.TempDir()
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	if _, err := s.CreateChannel("work", t.TempDir(), "", "fake", luiz); err != nil {
		t.Fatal(err)
	}
	api := s.Handler()
	call := func(tok, method, path string, body any) Task {
		t.Helper()
		var b bytes.Buffer
		_ = json.NewEncoder(&b).Encode(body)
		r := httptest.NewRequest(method, path, &b)
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		var out Task
		_ = json.NewDecoder(w.Body).Decode(&out)
		return out
	}
	msg := "/sessions/" + sess.ID + "/messages"
	if got := call(ownerTok, "POST", msg, map[string]any{"text": "a pie worker", "voice": true}); got.Text != "a Pi worker" || got.Raw != "a pie worker" {
		t.Fatalf("owner voice: %+v", got)
	}
	if got := call(ownerTok, "POST", msg, map[string]any{"text": "a pie worker"}); got.Text != "a pie worker" || got.Voice {
		t.Fatalf("owner typed: %+v", got)
	}
	if got := call(mainTok, "POST", msg, map[string]any{"text": "a pie worker", "voice": true}); got.Text != "a pie worker" || got.Voice {
		t.Fatalf("main's voice flag honoured: %+v", got)
	}
	if got := call(ownerTok, "POST", "/channels/work/tasks", map[string]any{"text": "a pie worker", "voice": true}); got.Text != "a Pi worker" || got.Raw != "a pie worker" {
		t.Fatalf("owner channel voice: %+v", got)
	}
	if n := len(c.calls()); n != 2 {
		t.Fatalf("cleaner called %d times, want 2", n)
	}
	// The setting through the API.
	var b bytes.Buffer
	_ = json.NewEncoder(&b).Encode(map[string]any{"voice_cleanup": false})
	r := httptest.NewRequest("PUT", "/settings", &b)
	r.Header.Set("Authorization", "Bearer "+ownerTok)
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	var st Settings
	_ = json.NewDecoder(w.Body).Decode(&st)
	if w.Code != 200 || st.VoiceCleanup == nil || *st.VoiceCleanup {
		t.Fatalf("PUT /settings: %d %+v", w.Code, st)
	}
}

// A conversation turn Luiz began by talking over the spoken reply
// (barge-in) is marked, through the API, and pasted with a line saying the
// replies to his earlier messages weren't read aloud. Other turns aren't.
func TestInterruptedTurn(t *testing.T) {
	s, h, sess := cleanupServer(t, &fakeCleaner{answer: "NONE"})
	store, err := auth.Open(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	api := s.Handler()
	post := func(body map[string]any) Task {
		t.Helper()
		var b bytes.Buffer
		_ = json.NewEncoder(&b).Encode(body)
		r := httptest.NewRequest("POST", "/sessions/"+sess.ID+"/messages", &b)
		r.Header.Set("Authorization", "Bearer "+ownerTok)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("POST: %d %s", w.Code, w.Body)
		}
		var out Task
		_ = json.NewDecoder(w.Body).Decode(&out)
		return out
	}

	plain := post(map[string]any{"text": "run the tests", "voice": true, "conversation": true})
	if plain.Interrupted {
		t.Fatalf("an ordinary turn marked: %+v", plain)
	}
	s.Tick()
	if got := lastPaste(h); got != "[voice] run the tests" {
		t.Fatalf("pasted %q", got)
	}
	if _, err := s.Speak(sess.ID, "Running."); err != nil {
		t.Fatal(err)
	}

	cut := post(map[string]any{"text": "wait, stop", "voice": true, "conversation": true, "interrupted": true})
	if !cut.Interrupted || cut.Text != "wait, stop" {
		t.Fatalf("interrupted turn: %+v", cut)
	}
	if got, _ := s.Task(cut.ID); !got.Interrupted {
		t.Fatalf("stored: %+v", got)
	}
	s.Tick()
	if got := lastPaste(h); got != "[voice] wait, stop\n"+interruptedLine {
		t.Fatalf("pasted %q", got)
	}
}
