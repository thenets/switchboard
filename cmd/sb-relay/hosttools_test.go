package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestHostCodexToolApprovals(t *testing.T) {
	t.Setenv("SWITCHBOARD_HOST_WORKER", "1")
	for _, tc := range []struct {
		cmd   string
		allow bool
	}{
		{"switchboard plan", true}, {`switchboard plan edit add "back up" --why 'asked'`, true},
		{"switchboard step start", true}, {"switchboard notes", true}, {"switchboard history", true}, {"switchboard speak 'ok'", true},
		{"switchboard end_call t123abc", true}, {"switchboard end_call", false},
		{"switchboard end_call t123abc extra", false}, {"switchboard end_call $(pwd)", false},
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

func TestHostClaudeDefersSwitchboardMCPApprovalToBroker(t *testing.T) {
	t.Setenv("SWITCHBOARD_HOST_WORKER", "1")
	var stdin bytes.Buffer
	c := &claudeRelay{relay: &relay{io: t.TempDir()}, in: &stdin, asked: map[string]map[string]any{}, log: io.Discard}
	c.read(strings.NewReader(`{"type":"control_request","request_id":"broker","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"switchboard mcp call OpenLinear get_issue '{\"id\":\"TN-466\"}'"}}}
{"type":"control_request","request_id":"native","request":{"subtype":"can_use_tool","tool_name":"mcp__openlinear__get_issue","input":{"id":"TN-466"}}}
{"type":"control_request","request_id":"chain","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"switchboard mcp list && pwd"}}}
{"type":"control_request","request_id":"substitution","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"switchboard mcp tools \"$(pwd)\""}}}`))
	if c.asked["broker"] != nil || !strings.Contains(stdin.String(), `"request_id":"broker"`) {
		t.Fatal("Switchboard MCP call stopped for a second approval in Claude")
	}
	for _, id := range []string{"native", "chain", "substitution"} {
		if c.asked[id] == nil {
			t.Errorf("%s bypassed Claude's approval", id)
		}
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
	for _, want := range []string{`"allow_login_shell":false`, `"PATH":"/session/bin:/usr/bin"`, `"SWITCHBOARD_OUTBOX":"/session/outbox/outbox.jsonl"`, `"sandbox":"danger-full-access"`, `"approvalPolicy":"never"`} {
		if !strings.Contains(in.String(), want) {
			t.Errorf("missing %s in %s", want, in.String())
		}
	}
}
