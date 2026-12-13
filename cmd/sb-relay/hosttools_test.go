package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestHostClaudeToolPermissions(t *testing.T) {
	t.Setenv("SWITCHBOARD_HOST_WORKER", "1")
	for _, ask := range [][]string{nil, {"bash"}} {
		args := strings.Join(claudeArgs("s", "", ask), " ")
		for _, op := range []string{"plan", "step", "notes", "history", "speak"} {
			if !strings.Contains(args, "Bash(switchboard "+op+":*)") {
				t.Errorf("missing %s in %s", op, args)
			}
		}
		if strings.Contains(args, "Bash(switchboard:*)") {
			t.Error(args)
		}
	}
}

func TestHostCodexToolApprovals(t *testing.T) {
	t.Setenv("SWITCHBOARD_HOST_WORKER", "1")
	for _, tc := range []struct {
		cmd   string
		allow bool
	}{
		{"switchboard plan", true}, {`switchboard plan edit add "back up" --why 'asked'`, true},
		{"switchboard step start", true}, {"switchboard notes", true}, {"switchboard history", true}, {"switchboard speak 'ok'", true},
		{"switchboard task x", false}, {"switchboard plans", false}, {"switchboard plan; pwd", false}, {"switchboard plan && pwd", false},
		{"switchboard speak $(pwd)", false}, {"switchboard plan > file", false}, {"switchboard plan\npwd", false},
	} {
		var in bytes.Buffer
		c := newCodexRelay(&relay{io: t.TempDir(), session: "th"}, &in)
		data, _ := json.Marshal(map[string]any{"method": "item/commandExecution/requestApproval", "id": 42, "params": map[string]string{"threadId": "th", "command": tc.cmd}})
		if err := c.receive(data); err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(in.Bytes(), []byte(`"decision":"accept"`)) != tc.allow || (len(c.approvals) == 0) != tc.allow {
			t.Errorf("approval for %q: %s", tc.cmd, in.String())
		}
	}
}

func TestHostClaudeStrictBash(t *testing.T) {
	t.Setenv("SWITCHBOARD_HOST_WORKER", "1")
	var stdin bytes.Buffer
	c := &claudeRelay{relay: &relay{io: t.TempDir()}, in: &stdin, asked: map[string]map[string]any{}, log: io.Discard}
	c.read(strings.NewReader(`{"type":"control_request","request_id":"ok","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"switchboard plan"}}}
{"type":"control_request","request_id":"ask","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"switchboard plan && pwd"}}}`))
	if !strings.Contains(stdin.String(), `"request_id":"ok"`) || len(c.asked) != 1 || c.asked["ask"] == nil {
		t.Fatalf("answered %s, pending %v", stdin.String(), c.asked)
	}
}

func TestHostCodexToolIO(t *testing.T) {
	t.Setenv("SWITCHBOARD_HOST_WORKER", "1")
	t.Setenv("PATH", "/session/bin:/usr/bin")
	var in bytes.Buffer
	c := newCodexRelay(&relay{io: "/session/outbox", dir: "/work"}, &in)
	if err := c.receive([]byte(`{"id":"init","result":{}}`)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"writable_roots":["/session/outbox/outbox.jsonl","/session/outbox/replies"]`, `"allow_login_shell":false`, `"PATH":"/session/bin:/usr/bin"`, `"SWITCHBOARD_OUTBOX":"/session/outbox/outbox.jsonl"`, `"sandbox":"workspace-write"`} {
		if !strings.Contains(in.String(), want) {
			t.Errorf("missing %s in %s", want, in.String())
		}
	}
}
