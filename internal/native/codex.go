package native

import (
	"encoding/json"
	"strings"
	"time"
)

// Codex folds app-server v2 notifications and server requests. The relay
// confirms turn/start with the Switchboard task ID, so ignore userMessage
// echoes (which include the standing instruction).
type Codex struct{ pending map[string]Sent }

func (c *Codex) Sent(s Sent) {
	if c.pending == nil {
		c.pending = make(map[string]Sent)
	}
	c.pending[s.Task] = s
}

func (c *Codex) Fold(t *Transcript, add func(Op), line []byte) []Signal {
	var r Raw
	if json.Unmarshal(line, &r) != nil {
		return nil
	}
	f := &fold{t: t, add: add, at: time.Now().UTC().Format(time.RFC3339Nano)}
	switch r.Kind {
	case "ready":
		st := t.State
		st.Harness, st.HarnessSession, st.Online, st.Status = "codex", r.Session, true, "idle"
		f.setState(st)
		return []Signal{{Kind: "ready", Session: r.Session, Version: r.Version}}
	case "fatal":
		return []Signal{{Kind: "fatal", Error: capStr(r.Error, maxField)}}
	case "reply":
		s := c.pending[r.ID]
		delete(c.pending, r.ID)
		if !r.OK {
			msg := capStr(r.Error, maxField)
			f.addItem(Item{"id": "err-" + r.ID, "type": "error", "status": "done", "text": msg}, "")
			return []Signal{{Kind: "failed_command", Error: msg}}
		}
		switch r.Op {
		case "prompt":
			f.addItem(Item{"id": "u-" + r.ID, "type": "user_message", "status": "done", "started": f.at, "text": capStr(s.Show, maxField), "origin": s.Origin, "task": r.ID}, "")
			if !t.State.Busy {
				f.started(f.root())
			}
		case "permission":
			f.permissionReplied(map[string]any{"requestID": r.Request, "reply": r.Decision})
		}
	case "event":
		f.codexEvent(r.Event)
	}
	f.refreshState()
	return f.sig
}

func (f *fold) codexEvent(data []byte) {
	var e struct {
		Method string
		ID     json.RawMessage
		Params struct {
			ThreadID, ItemID, Command, Reason, Delta string
			Changes                                  []any
			Item                                     map[string]any
			Turn                                     struct {
				ID, Status string
				Error      struct{ Message string }
			}
		}
	}
	if json.Unmarshal(data, &e) != nil || e.Params.ThreadID != f.root() {
		return
	}
	p := e.Params
	switch e.Method {
	case "turn/started":
		if !f.t.State.Busy {
			f.started(f.root())
		}
	case "turn/completed":
		outcome := "done"
		switch p.Turn.Status {
		case "interrupted":
			outcome = "interrupted"
		case "failed":
			outcome = "failed"
			msg := p.Turn.Error.Message
			if msg == "" {
				msg = "Codex turn failed"
			}
			f.addItem(Item{"id": "err-" + p.Turn.ID, "type": "error", "text": capStr(msg, maxField), "status": "done", "started": f.at}, "")
		case "completed":
		default:
			return
		}
		f.ended(f.root(), outcome, p.Turn.ID, "")
		if outcome != "done" && len(f.sig) > 0 {
			f.sig[len(f.sig)-1].Final = ""
		}
	case "item/fileChange/patchUpdated":
		f.codexItem(map[string]any{"type": "fileChange", "id": p.ItemID, "changes": p.Changes}, false)
	case "item/started", "item/completed":
		f.codexItem(p.Item, e.Method == "item/completed")
	case "item/agentMessage/delta", "item/plan/delta":
		id := "x-" + p.ItemID
		if e.Method == "item/plan/delta" {
			id = "r-" + p.ItemID
		}
		if it := f.t.Get(id); it != nil && len(it.Str("text")) < maxText {
			f.add(Op{Op: "delta", ID: id, Field: "text", Append: capStr(p.Delta, maxText-len(it.Str("text")))})
		}
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		if len(e.ID) == 0 {
			return
		}
		action := "bash"
		if e.Method == "item/fileChange/requestApproval" {
			action = "edit"
		}
		call := f.t.Get("c-" + p.ItemID)
		var files []any
		if call != nil {
			files, _ = call["files"].([]any)
		}
		f.permissionAsked(map[string]any{"sessionID": f.root(), "id": string(e.ID), "action": action,
			"resources": []any{strings.TrimSpace(p.Command + " " + p.Reason)}, "source": map[string]any{"id": p.ItemID}, "metadata": map[string]any{"files": files}})
	}
}

func (f *fold) codexItem(m map[string]any, done bool) {
	id, kind := str(m, "id"), str(m, "type")
	if id == "" {
		return
	}
	it := Item{"status": "running", "started": f.at}
	if done {
		it["status"], it["ended"] = "done", f.at
	}
	switch kind {
	case "agentMessage":
		it["id"], it["type"], it["text"] = "x-"+id, "assistant_text", capStr(str(m, "text"), maxText)
	case "reasoning", "plan":
		text := str(m, "text")
		if summary, ok := m["summary"].([]any); ok {
			var parts []string
			for _, v := range summary {
				if s, ok := v.(string); ok {
					parts = append(parts, s)
				}
			}
			text = strings.Join(parts, "\n")
		}
		it["id"], it["type"], it["text"] = "r-"+id, "thinking", capStr(text, maxText)
	case "commandExecution", "fileChange", "mcpToolCall", "webSearch", "collabAgentToolCall", "dynamicToolCall":
		it["id"], it["type"] = "c-"+id, "tool_call"
		tool, title := "other", str(m, "tool")
		switch kind {
		case "commandExecution":
			tool = "shell"
			cmd := capStr(str(m, "command"), maxField)
			title = firstLine(cmd)
			it["command"] = cmd
			if done {
				output := str(m, "aggregatedOutput")
				it["output"] = map[string]any{"text": capStr(output, maxOutput), "truncated": len(output) > maxOutput}
				status := str(m, "status")
				it["_process_completed"] = status == "completed" || status == "failed" && m["exitCode"] != nil
				if m["exitCode"] != nil {
					it["exit"] = num(m, "exitCode")
				}
			}
		case "fileChange":
			tool = "edit"
			var files []any
			added, removed := 0, 0
			changes, _ := m["changes"].([]any)
			for _, v := range changes {
				change, _ := v.(map[string]any)
				path := capStr(strings.TrimPrefix(str(change, "path"), "/work/"), maxField)
				if title == "" {
					title = path
				}
				status := "modified"
				switch str(obj(change, "kind"), "type") {
				case "add":
					status = "added"
					it["created"] = true
				case "delete":
					status = "deleted"
				}
				diff := str(change, "diff")
				a, r := 0, 0
				for line := range strings.Lines(diff) {
					switch {
					case status == "added":
						a++
					case status == "deleted":
						r++
					case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++ "):
						a++
					case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "--- "):
						r++
					}
				}
				added += a
				removed += r
				files = append(files, map[string]any{"file": path, "path": path, "status": status, "patch": capStr(diff, maxOutput), "additions": a, "deletions": r})
			}
			it["files"], it["lines_added"], it["lines_removed"] = files, added, removed
		case "webSearch":
			tool, title = "search", str(m, "query")
		}
		if title == "" {
			title = kind
		}
		it["tool"] = map[string]any{"name": kind, "kind": tool}
		it["title"] = capStr(title, 300)
		if str(m, "status") == "failed" || str(m, "status") == "declined" || num(m, "exitCode") != 0 {
			it["status"], it["failed"] = "failed", true
		}
	default:
		return
	}
	if old := f.t.Get(it.ID()); old != nil {
		delete(it, "started")
		f.update(it.ID(), it)
	} else {
		f.addItem(it, "")
	}
}
