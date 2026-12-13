package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func claudeArgs(session, model string, ask []string) []string {
	return claudeSessionArgs(session, model, ask, false)
}

func TestClaudeArgs(t *testing.T) {
	all := strings.Join(claudeArgs("s-1", "", nil), " ")
	for _, want := range []string{"claude -p", "--input-format stream-json", "--output-format stream-json",
		"--include-partial-messages", "--session-id s-1", "--setting-sources project",
		"--permission-prompt-tool stdio", "--permission-mode bypassPermissions"} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in %s", want, all)
		}
	}
	if strings.Contains(all, "--model") || strings.Contains(all, "--bare") {
		t.Errorf("unexpected flag in %s", all)
	}
	// ask = ["edit"]: edits stop for Luiz, the rest doesn't.
	args := claudeArgs("s-1", "claude-sonnet-5-5", []string{"edit"})
	got := strings.Join(args, " ")
	if !strings.Contains(got, "--permission-mode default") || !strings.Contains(got, "--model claude-sonnet-5-5") {
		t.Fatalf("args %s", got)
	}
	allowed := args[len(args)-1]
	if strings.Contains(allowed, "Edit") || strings.Contains(allowed, "Write") ||
		!strings.Contains(allowed, "Bash") || !strings.Contains(allowed, "WebFetch") {
		t.Errorf("allowed tools %q", allowed)
	}
}

// The relay's side of a session, with a pipe for claude's stdin and a
// fake claude's stdout: what goes in, what reaches raw.jsonl.
func TestClaudeRelayCommands(t *testing.T) {
	dir := t.TempDir()
	pr, pw := io.Pipe()
	var stdin bytes.Buffer
	c := &claudeRelay{relay: &relay{io: dir}, in: &stdin, asked: map[string]map[string]any{},
		inited: make(chan map[string]any, 1), log: io.Discard}
	done := make(chan struct{})
	go func() { c.read(pr); close(done) }()
	io.WriteString(pw, `{"type":"control_response","response":{"subtype":"success","request_id":"init-1","response":{"claude_code_version":"2.1.346","account":{"email":"x"}}}}`+"\n")
	io.WriteString(pw, `{"type":"control_request","request_id":"req-1","request":{"subtype":"can_use_tool","tool_name":"Edit","input":{"file_path":"/work/a","old_string":"x","new_string":"y"},"tool_use_id":"toolu_1"}}`+"\n")
	io.WriteString(pw, `{"type":"result","subtype":"success","result":"ok"}`+"\n")
	pw.Close()
	<-done
	if info := <-c.inited; info["claude_code_version"] != "2.1.346" {
		t.Errorf("initialize answer: %v", info)
	}

	c.do([]byte(`{"id":"t-1","op":"prompt","text":"hello"}`))
	c.do([]byte(`{"id":"c-1","op":"permission","request":"req-1","decision":"once"}`))
	c.do([]byte(`{"id":"c-2","op":"permission","request":"req-1","decision":"once"}`)) // answered already
	c.do([]byte(`{"id":"c-3","op":"interrupt"}`))
	c.do([]byte(`{"id":"c-4","op":"stop_shell","shell":"b123"}`))

	var sent []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(stdin.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatal(err)
		}
		sent = append(sent, m)
	}
	if len(sent) != 4 {
		t.Fatalf("claude got %d lines: %s", len(sent), stdin.String())
	}
	if msg := sent[0]["message"].(map[string]any); sent[0]["type"] != "user" || msg["content"] != "hello" {
		t.Errorf("prompt: %v", sent[0])
	}
	resp := sent[1]["response"].(map[string]any)["response"].(map[string]any)
	if resp["behavior"] != "allow" || resp["updatedInput"].(map[string]any)["new_string"] != "y" {
		t.Errorf("allow must send the tool's input back: %v", sent[1])
	}
	if req := sent[2]["request"].(map[string]any); req["subtype"] != "interrupt" {
		t.Errorf("interrupt: %v", sent[2])
	}
	if req := sent[3]["request"].(map[string]any); req["subtype"] != "stop_task" || req["task_id"] != "b123" {
		t.Errorf("stop: %v", sent[3])
	}

	raw := readRaw(t, filepath.Join(dir, "raw.jsonl"))
	var events, replies []map[string]any
	for _, r := range raw {
		switch r["kind"] {
		case "event":
			events = append(events, r)
		case "reply":
			replies = append(replies, r)
		}
	}
	if len(events) != 2 {
		t.Errorf("want the request and the result as events (not the initialize answer): %v", events)
	}
	for _, r := range raw {
		if b, _ := json.Marshal(r); bytes.Contains(b, []byte("email")) {
			t.Error("the initialize answer (account) reached raw.jsonl")
		}
	}
	if len(replies) != 5 || replies[1]["request"] != "req-1" || replies[1]["decision"] != "once" ||
		replies[2]["ok"] != false || replies[0]["ok"] != true {
		t.Errorf("replies: %v", replies)
	}
}

func TestClaudeRelayDeny(t *testing.T) {
	var stdin bytes.Buffer
	c := &claudeRelay{relay: &relay{io: t.TempDir()}, in: &stdin,
		asked: map[string]map[string]any{"r": {"command": "rm -rf x"}}, log: io.Discard}
	c.do([]byte(`{"id":"c","op":"permission","request":"r","decision":"reject"}`))
	if !strings.Contains(stdin.String(), `"behavior":"deny"`) || strings.Contains(stdin.String(), "rm -rf") {
		t.Errorf("deny: %s", stdin.String())
	}
}

func readRaw(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var m map[string]any
		if json.Unmarshal(sc.Bytes(), &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

func TestClaudeHostArgs(t *testing.T) {
	t.Setenv("SWITCHBOARD_HOST_WORKER", "1")
	strict := strings.Join(claudeArgs("s", "", []string{"bash", "edit", "webfetch"}), " ")
	for _, want := range []string{"--permission-mode manual", `"Bash"`, `"Edit"`, `"WebFetch"`} {
		if !strings.Contains(strict, want) {
			t.Errorf("missing %s in %s", want, strict)
		}
	}
	args := strings.Join(claudeArgs("s", "", nil), " ")
	if strings.Contains(args, "setting-sources") || strings.Contains(args, "bypassPermissions") || !strings.Contains(args, "--permission-mode acceptEdits") {
		t.Fatal(args)
	}
}

func TestClaudeResume(t *testing.T) {
	args := strings.Join(claudeSessionArgs("previous", "", nil, true), " ")
	if !strings.Contains(args, "--resume previous") || strings.Contains(args, "--session-id") {
		t.Fatal(args)
	}
}
