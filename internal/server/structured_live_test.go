//go:build live

package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/host"
	"switchboard/internal/native"
)

// TestLiveStructuredOpencode runs a real structured opencode worker: the
// switchboard-opencode image with sb-relay, on its free model, in the real
// sandbox (container, worker network, firewall), against a scratch server
// with its own state folder, its own tmux socket and an HTTP API on a free
// port. Nothing of the live server is touched: not its port, its state or
// its tmux socket. The scratch folders and the container are removed.
//
//	make agent-images   # once: builds switchboard-opencode:2.5.1-relay3
//	go test -tags live -run TestLiveStructuredOpencode -v -timeout 10m ./internal/server/
//
// The task runs a bash command and edits a file behind an "ask" permission,
// which the test approves, then the items are checked.
func TestLiveStructuredOpencode(t *testing.T) {
	defs, err := agent.LoadAll("")
	if err != nil {
		t.Fatal(err)
	}
	def := defs["opencode"]
	if err := exec.Command("docker", "image", "inspect", def.Container.Image).Run(); err != nil {
		t.Skipf("image %s is not built (make agent-images)", def.Container.Image)
	}
	// Ask before edits, so the permission path runs too.
	oc := *def
	st := *def.Structured
	st.Ask = []string{"edit"}
	oc.Structured = &st

	home, _ := os.UserHomeDir()
	// The Docker VM sees only the home folder: the state (its outbox is
	// mounted into the container) and the project must live there.
	state, err := os.MkdirTemp(filepath.Join(home, ".cache"), "sbnative-itest-state-")
	if err != nil {
		t.Fatal(err)
	}
	project, err := os.MkdirTemp(filepath.Join(home, "projects"), "sbnative-itest-")
	if err != nil {
		t.Fatal(err)
	}
	socket := "sbnative-itest-" + filepath.Base(project)
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-L", socket, "kill-server").Run()
		_ = os.RemoveAll(project)
		if os.Getenv("SB_KEEP_STATE") == "" {
			_ = os.RemoveAll(state)
		} else {
			t.Logf("state kept in %s", state)
		}
	})
	_ = os.Chmod(project, 0o777) // the container's user is not this Mac's
	if err := os.WriteFile(filepath.Join(project, "notes.txt"), []byte("alpha\nbeta\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(filepath.Join(project, "notes.txt"), 0o666)

	api := httptest.NewUnstartedServer(nil) // on a free port
	sb := host.DefaultSandbox()
	// No control network: its firewall chain holds the live server's port,
	// and re-applying it with ours would cut the live main session off.
	// The workers' chain is the same for every server, so re-applying it
	// changes nothing.
	sb.ControlNetwork, sb.ControlBridge = "", ""
	s, err := New(Config{
		StateDir: state, URL: "http://unused", Exe: "/usr/bin/false",
		Agents: map[string]*agent.Def{"opencode": &oc}, Host: host.Tmux{Socket: socket}, Sandbox: sb,
	})
	if err != nil {
		t.Fatal(err)
	}
	api.Config.Handler = s.Handler()
	api.Start()
	defer api.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)

	sess, err := s.StartSession("opencode", project, "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop(sess.ID); _ = sb.Remove(sess.Container) })
	if sess.Mode != ModeStructured {
		t.Fatalf("mode %q (%s)", sess.Mode, sess.ModeNote)
	}
	wait := func(what string, limit time.Duration, ok func(Session) bool) Session {
		t.Helper()
		deadline := time.Now().Add(limit)
		for time.Now().Before(deadline) {
			if got, _ := s.Session(sess.ID); ok(got) {
				return got
			}
			time.Sleep(250 * time.Millisecond)
		}
		got, _ := s.Session(sess.ID)
		scr, _ := s.Screen(sess.ID)
		t.Fatalf("timed out waiting for %s: %+v\nscreen:\n%s", what, got, scr)
		return got
	}
	wait("the relay", 2*time.Minute, func(g Session) bool { return g.Status == SessIdle })

	task, err := s.Send(sess.ID, "Run the shell command `wc -l notes.txt` with your shell tool, then use your edit tool to change the line beta to BETA in notes.txt. Then reply with one short sentence.")
	if err != nil {
		t.Fatal(err)
	}
	// Answer every edit it asks about (normally one), until the task ends.
	deadline := time.Now().Add(4 * time.Minute)
	approved := 0
	for {
		if time.Now().After(deadline) {
			t.Fatal("the task did not end")
		}
		got, _ := s.Session(sess.ID)
		if got.Status == SessWaiting {
			if got.Prompt != "edit" {
				t.Fatalf("asked %q: %s", got.Prompt, got.PromptTxt)
			}
			t.Logf("asked: %s", got.PromptTxt)
			if _, err := s.AnswerPrompt(sess.ID, true, "edit"); err != nil {
				t.Fatal(err)
			}
			approved++
		}
		if tk, _ := s.Task(task.ID); !tk.open() {
			if tk.Status != TaskDone {
				t.Fatalf("task: %+v", tk)
			}
			t.Logf("task done: reply %q, final %q, note %q", tk.Reply, tk.Final, tk.Note)
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	// It may have spoken its reply (`switchboard speak`) before its last
	// words: the turn ends when the stream says so.
	wait("the end of the turn", time.Minute, func(g Session) bool { return g.Status == SessIdle })
	if approved == 0 {
		t.Error("no permission was asked for the edit")
	}
	if data, _ := os.ReadFile(filepath.Join(project, "notes.txt")); string(data) != "alpha\nBETA\n" {
		t.Errorf("notes.txt: %q", data)
	}

	// The items, over the API.
	resp, err := http.Get(api.URL + "/sessions/" + sess.ID + "/items")
	if err != nil {
		t.Fatal(err)
	}
	var snap native.Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	var user, shell, edit, perm, text, turn native.Item
	for _, it := range snap.Items {
		tool, _ := it["tool"].(map[string]any)
		switch {
		case it.Type() == "user_message" && user == nil:
			user = it
		case it.Type() == "tool_call" && tool["kind"] == "shell" && strings.Contains(it.Str("command"), "wc -l"):
			shell = it
		case it.Type() == "tool_call" && tool["kind"] == "edit":
			edit = it
		case it.Type() == "permission":
			perm = it
		case it.Type() == "assistant_text":
			text = it
		case it.Type() == "turn":
			turn = it
		}
	}
	if user == nil || user.Str("origin") != "luiz" || !strings.HasPrefix(user.Str("text"), "Run the shell command") {
		t.Errorf("user message: %v", user)
	}
	if shell == nil || shell.Str("status") != "done" || !strings.Contains(fmt.Sprint(shell["output"]), "2 notes.txt") {
		t.Errorf("shell call: %v", shell)
	}
	if edit == nil || !strings.Contains(fmt.Sprint(edit["files"]), "+BETA") || edit.Int("lines_added") != 1 {
		t.Errorf("edit call: %v", edit)
	}
	if perm == nil || perm.Str("answer") != "once" {
		t.Errorf("permission: %v", perm)
	}
	if text == nil || strings.TrimSpace(text.Str("text")) == "" {
		t.Errorf("assistant text: %v", text)
	}
	if turn == nil || turn.Str("outcome") != "done" {
		t.Errorf("turn: %v", turn)
	}
	if snap.State.Busy || snap.State.Status != "idle" {
		t.Errorf("state: %+v", snap.State)
	}

	// The stream replays the same ops from the start.
	sresp, err := http.Get(api.URL + "/sessions/" + sess.ID + "/stream?after=0")
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(sresp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	var last int64
	for last < snap.Seq && sc.Scan() {
		if l := sc.Text(); strings.HasPrefix(l, "data: ") {
			var op native.Op
			_ = json.Unmarshal([]byte(l[6:]), &op)
			last = op.Seq
		}
	}
	sresp.Body.Close()
	if last != snap.Seq {
		t.Errorf("stream ended at seq %d, snapshot at %d", last, snap.Seq)
	}

	// The terminal shows opencode's own TUI on the same session.
	if scr, _ := s.Screen(sess.ID); !strings.Contains(scr, "BETA") && !strings.Contains(scr, "notes.txt") {
		t.Logf("terminal (TUI) screen did not show the session yet:\n%s", scr)
	}
	t.Logf("%d items, seq %d", len(snap.Items), snap.Seq)
	if dst := os.Getenv("SB_SAVE_RAW"); dst != "" {
		data, _ := os.ReadFile(filepath.Join(sess.Outbox, "raw.jsonl"))
		_ = os.WriteFile(dst, data, 0o600)
	}
}
