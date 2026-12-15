package server

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/host"
	"switchboard/internal/native"
)

// relaySandbox is the fake sandbox with a relay in its image (or not).
type relaySandbox struct {
	fakeSandbox
	relay bool
}

func (r *relaySandbox) HasRelay(string) bool { return r.relay }

const structuredAgent = `
name = "oc"
command = ["opencode"]
[container]
image = "img-relay"
[structured]
adapter = "opencode"
command = ["sb-relay", "opencode"]
ask = ["edit"]
[keys]
interrupt = ["Escape", "Escape"]
[screen]
busy = "esc interrupt"
ready = "ctrl\\+p commands"
`

func newStructuredServer(t *testing.T, dir string, h *fakeHost, relay bool) *Server {
	t.Helper()
	def, err := agent.Parse([]byte(structuredAgent))
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Config{
		StateDir: dir, URL: "http://x", Exe: "/opt/sb/switchboard",
		Agents: map[string]*agent.Def{"oc": def}, Host: h,
		Sandbox: &relaySandbox{relay: relay}, IdleGrace: time.Millisecond, PasteDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// relayLines is the recorded opencode run (internal/native/testdata).
func relayLines(t *testing.T) []string {
	t.Helper()
	f, err := os.Open("../native/testdata/opencode-session.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	return out
}

// appendRaw plays the relay: lines appended to raw.jsonl.
func appendRaw(t *testing.T, sess Session, lines ...string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(sess.Outbox, "raw.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, l := range lines {
		f.WriteString(l + "\n")
	}
}

// commands reads what the server asked the relay.
func commands(t *testing.T, sess Session) []native.Command {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(sess.Outbox, "in.jsonl"))
	var out []native.Command
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if l == "" {
			continue
		}
		var c native.Command
		if err := json.Unmarshal([]byte(l), &c); err != nil {
			t.Fatalf("in.jsonl line %q: %v", l, err)
		}
		out = append(out, c)
	}
	return out
}

// upTo returns the fixture lines up to and including the first line that
// contains marker, from index from.
func upTo(t *testing.T, lines []string, from int, marker string) ([]string, int) {
	t.Helper()
	for i := from; i < len(lines); i++ {
		if strings.Contains(lines[i], marker) {
			return lines[from : i+1], i + 1
		}
	}
	t.Fatalf("no %q after line %d", marker, from)
	return nil, 0
}

func TestOpenCodeContainerHistoryUsesSeparateDataHome(t *testing.T) {
	h := newFakeHost()
	s := newStructuredServer(t, t.TempDir(), h, true)
	sess, err := s.StartSession("oc", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	spec := s.cfg.Sandbox.(*relaySandbox).last
	history := filepath.Join(filepath.Dir(sess.Log), "history")

	for _, goos := range []string{"darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			sandbox, err := host.SandboxFor(goos)
			if err != nil {
				t.Fatal(err)
			}
			cmd := sandbox.Command(spec)
			if !slices.Contains(cmd, "XDG_DATA_HOME=/run/opencode-data") ||
				!slices.Contains(cmd, history+":/run/opencode-data/opencode") {
				t.Fatalf("OpenCode history must be mounted outside the worker's home: %q", cmd)
			}
		})
	}
}

func TestStructuredSessionRoundTrip(t *testing.T) {
	h := newFakeHost()
	dir := t.TempDir()
	s := newStructuredServer(t, dir, h, true)
	sess, err := s.StartSession("oc", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Mode != ModeStructured || sess.Harness != "opencode" {
		t.Fatalf("mode %q harness %q", sess.Mode, sess.Harness)
	}
	// The container runs the relay, not the TUI; the sandbox rules stay.
	spec := s.cfg.Sandbox.(*relaySandbox).last
	if strings.Join(spec.Cmd, " ") != "sb-relay opencode --ask edit" || spec.ProjectDir == "" || spec.OutboxDir != sess.Outbox {
		t.Fatalf("run spec %+v", spec)
	}

	// Nothing is delivered before the relay is ready; the screen is never read.
	task, _ := s.Send(sess.ID, "change beta to BETA")
	h.set(sess.Terminal, "ctrl+p commands") // a TUI that looks idle must not matter
	s.Tick()
	if got := commands(t, sess); len(got) != 0 {
		t.Fatalf("delivered before ready: %+v", got)
	}
	lines := relayLines(t)
	appendRaw(t, sess, lines[0]) // ready
	s.Tick()                     // ready → idle, then the task goes in as a prompt
	cmds := commands(t, sess)
	if len(cmds) != 1 || cmds[0].Op != "prompt" || cmds[0].ID != task.ID ||
		!strings.HasPrefix(cmds[0].Text, "[voice] You are being driven by voice") ||
		!strings.HasSuffix(cmds[0].Text, "[voice] change beta to BETA") {
		t.Fatalf("prompt command: %+v", cmds)
	}
	if len(h.pasted) != 0 {
		t.Fatalf("keystrokes typed into a structured session: %v", h.pasted)
	}
	got, _ := s.Session(sess.ID)
	if got.Status != SessBusy || got.HarnessSession != "ses_d960d69c8ffeoHHO3EewMYrHo7" || got.HarnessVersion != "2.5.1" {
		t.Fatalf("session after delivery: %+v", got)
	}

	// The harness asks to edit: the session waits on Luiz, with the diff.
	chunk, next := upTo(t, lines, 1, `"permission.asked"`)
	appendRaw(t, sess, chunk...)
	s.Pump()
	got, _ = s.Session(sess.ID)
	if got.Status != SessWaiting || got.Prompt != "edit" || !strings.Contains(got.PromptTxt, "+BETA") || got.PromptReq == "" {
		t.Fatalf("waiting: %+v", got)
	}
	if tk, _ := s.Task(task.ID); tk.Status != TaskWaiting {
		t.Fatalf("task while waiting: %s", tk.Status)
	}
	if _, err := s.AnswerPrompt(sess.ID, true, "start"); err == nil {
		t.Fatal("an answer meant for a start answered the edit")
	}
	if p, err := s.AnswerPrompt(sess.ID, true, "edit"); err != nil || p != "edit" {
		t.Fatalf("approve: %q %v", p, err)
	}
	cmds = commands(t, sess)
	if c := cmds[len(cmds)-1]; c.Op != "permission" || c.Decision != "once" || c.Request != "per_269f2ecad0010tmSB534HXhETW" {
		t.Fatalf("permission command: %+v", c)
	}

	// The turn ends: the task is done exactly then, with the exact answer.
	chunk, next = upTo(t, lines, next, `"session.execution.succeeded"`)
	appendRaw(t, sess, chunk...)
	s.Pump()
	tk, _ := s.Task(task.ID)
	if tk.Status != TaskDone || tk.Reply != "`notes.txt` has 2 lines, and `beta` is now `BETA`." || tk.Final != tk.Reply {
		t.Fatalf("task at the turn's end: %+v", tk)
	}
	if got, _ = s.Session(sess.ID); got.Status != SessIdle {
		t.Fatalf("status after the turn: %s", got.Status)
	}

	// Interrupt is the harness's abort, not keys.
	if err := s.Interrupt(sess.ID); err != nil {
		t.Fatal(err)
	}
	cmds = commands(t, sess)
	if cmds[len(cmds)-1].Op != "interrupt" || len(h.keys) != 0 {
		t.Fatalf("interrupt: %+v, keys %v", cmds[len(cmds)-1], h.keys)
	}

	// The rest of the run, then a restart: nothing is lost, and the
	// session's status comes from its journal.
	appendRaw(t, sess, lines[next:]...)
	s.Pump()
	j, _ := s.Journal(sess.ID)
	before := j.Snapshot(0)

	s2 := newStructuredServer(t, dir, h, true)
	got, _ = s2.Session(sess.ID)
	if got.Status != SessIdle || got.Mode != ModeStructured {
		t.Fatalf("after a restart: %s %s", got.Status, got.Mode)
	}
	j2, err := s2.Journal(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	after := j2.Snapshot(0)
	if after.Seq != before.Seq || len(after.Items) != len(before.Items) {
		t.Fatalf("after a restart: seq %d→%d, %d→%d items", before.Seq, after.Seq, len(before.Items), len(after.Items))
	}
	s2.Pump() // nothing new: nothing added
	if j2.Snapshot(0).Seq != after.Seq {
		t.Fatal("a restart folded the stream twice")
	}
}

func TestChannelReportsExpiredOpenCodeSubscription(t *testing.T) {
	s := newStructuredServer(t, t.TempDir(), newFakeHost(), true)
	if _, err := s.CreateChannel("work", t.TempDir(), "", "oc", luiz); err != nil {
		t.Fatal(err)
	}
	task, err := s.SendChannel("work", "check the project", "fresh", "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	tick(s)
	sess := channelSession(t, s, "work")
	appendRaw(t, sess, `{"kind":"ready","session":"root","version":"2.5.1"}`)
	tick(s)
	if got := commands(t, sess); len(got) != 1 || got[0].ID != task.ID || got[0].Op != "prompt" {
		t.Fatalf("channel prompt: %+v", got)
	}

	events, cancel := s.Subscribe()
	defer cancel()
	appendRaw(t, sess,
		`{"kind":"event","event":{"id":"start","type":"session.execution.started","data":{"sessionID":"root"}}}`,
		`{"kind":"event","event":{"id":"step","type":"session.step.failed","data":{"sessionID":"root","error":{"type":"provider.auth","message":"The OpenCode Go subscription for this API key's workspace has ended. An owner or admin can get it back at https://example.test/private-workspace."}}}}`,
		`{"kind":"event","event":{"id":"end","type":"session.execution.failed","data":{"sessionID":"root","error":{"type":"provider.auth","message":"The OpenCode Go subscription for this API key's workspace has ended. An owner or admin can get it back at https://example.test/private-workspace."}}}}`,
	)
	const reason = "The OpenCode Go subscription for this workspace has ended."
	tick(s)
	for len(events) > 0 {
		e := <-events
		if e.Type == "channel.status" && e.Status == ChanFailed {
			if e.Text != "work: "+reason {
				t.Fatalf("Main's channel failure = %q, want %q", e.Text, "work: "+reason)
			}
			return
		}
	}
	t.Fatal("Main did not receive a channel failure")
}

func TestStructuredFallsBackToTheTerminal(t *testing.T) {
	h := newFakeHost()
	s := newStructuredServer(t, t.TempDir(), h, false) // an image without sb-relay
	sess, err := s.StartSession("oc", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Mode != ModeTerminal || !strings.Contains(sess.ModeNote, "no sb-relay") {
		t.Fatalf("mode %q note %q", sess.Mode, sess.ModeNote)
	}
	if cmd := s.cfg.Sandbox.(*relaySandbox).last.Cmd; strings.Join(cmd, " ") != "opencode" {
		t.Fatalf("terminal sessions run the TUI: %v", cmd)
	}
	if _, err := s.Journal(sess.ID); err == nil {
		t.Fatal("a terminal session has a transcript")
	}

	// The setting turns structured mode off for new sessions.
	s2 := newStructuredServer(t, t.TempDir(), newFakeHost(), true)
	off := false
	if _, err := s2.SetSettings(Settings{StructuredSessions: &off}); err != nil {
		t.Fatal(err)
	}
	sess2, _ := s2.StartSession("oc", t.TempDir(), "", luiz)
	if sess2.Mode != ModeTerminal || !strings.Contains(sess2.ModeNote, "settings") {
		t.Fatalf("with the setting off: %q %q", sess2.Mode, sess2.ModeNote)
	}
	if st := s2.Settings(); *st.StructuredSessions {
		t.Fatal("the setting didn't stick")
	}
}

// Sessions from before modes existed read as terminal sessions.
func TestOldSessionsAreTerminal(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	sess, _ := s.StartSession("fake", t.TempDir(), "", luiz)
	if got, _ := s.Session(sess.ID); got.Mode != ModeTerminal {
		t.Fatalf("mode %q", got.Mode)
	}
}

func TestStructuredItemsAndStreamAPI(t *testing.T) {
	h := newFakeHost()
	s := newStructuredServer(t, t.TempDir(), h, true)
	sess, _ := s.StartSession("oc", t.TempDir(), "", luiz)
	lines := relayLines(t)
	chunk, _ := upTo(t, lines, 0, `"session.execution.succeeded"`)
	appendRaw(t, sess, chunk...)
	s.Pump()

	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	get := func(path string, v any) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d", path, resp.StatusCode)
		}
		if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
			t.Fatal(err)
		}
	}
	var snap native.Snapshot
	get("/sessions/"+sess.ID+"/items", &snap)
	if snap.Seq == 0 || len(snap.Items) < 6 || snap.State.Status != "idle" {
		t.Fatalf("items: seq %d, %d items, %+v", snap.Seq, len(snap.Items), snap.State)
	}
	var tail native.Snapshot
	get("/sessions/"+sess.ID+"/items?tail=2", &tail)
	if len(tail.Items) != 2 || tail.Items[1].Type() != "turn" {
		t.Fatalf("tail: %+v", tail.Items)
	}
	var sessJSON map[string]any
	get("/sessions/"+sess.ID, &sessJSON)
	if sessJSON["mode"] != "structured" {
		t.Fatalf("mode in GET /sessions/{id}: %v", sessJSON["mode"])
	}

	// The stream: everything after a seq, then live ops.
	resp, err := http.Get(srv.URL + "/sessions/" + sess.ID + "/stream?after=" + itoa(snap.Seq-3))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	ops := make(chan native.Op, 64)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		for sc.Scan() {
			if l := sc.Text(); strings.HasPrefix(l, "data: ") {
				var op native.Op
				if json.Unmarshal([]byte(l[6:]), &op) == nil {
					ops <- op
				}
			}
		}
		close(ops)
	}()
	for want := snap.Seq - 2; want <= snap.Seq; want++ {
		op := <-ops
		if op.Seq != want {
			t.Fatalf("replayed op seq %d, want %d", op.Seq, want)
		}
	}
	// A new message arrives live.
	task, _ := s.Send(sess.ID, "next")
	s.Tick()
	_ = task
	appendRaw(t, sess, lines[len(chunk):len(chunk)+4]...)
	s.Pump()
	select {
	case op := <-ops:
		if op.Seq <= snap.Seq {
			t.Fatalf("live op seq %d", op.Seq)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no live op")
	}

	// A terminal session has no items.
	resp2, _ := http.Get(srv.URL + "/sessions/nope/items")
	if resp2.StatusCode == 200 {
		t.Fatal("items for an unknown session")
	}
	resp2.Body.Close()
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }
