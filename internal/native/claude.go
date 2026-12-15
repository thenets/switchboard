package native

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The Claude Code adapter: folds `claude -p --output-format stream-json
// --verbose --include-partial-messages` (copied line by line into
// raw.jsonl by `sb-relay claude`) into the same items as opencode's
// (docs/native-sessions.md §3.3, docs/harnesses.md), so the page, the
// floating card, voice pacing and the main session see one shape.
//
// Item ids come from Claude's own ids, so folding needs nothing but the
// transcript (a restart resumes from the journal):
//
//	text      x-<message id>-<block index>
//	thinking  r-<message id>-<block index>
//	tool call c-<tool_use id>
//	helper    a-<the Agent tool_use id>   (its own items have it as parent)
//	job       b-<task id>
//	approval  p-<request id>
//	message   u-<task id>                 (what Switchboard sent)
//	turn      e-<result uuid>
//
// Claude doesn't echo a sent message, start a turn or confirm an answered
// permission on its stream; the relay says so in its replies (op prompt,
// permission, interrupt), and the adapter reads them as those moments.
//
// The stream is untrusted (it is written inside the container): nothing in
// it is acted on, only shown, and every string is capped.

// Claude folds Claude Code's stream-json events.
type Claude struct {
	// Pending holds deliveries not yet confirmed by the relay.
	Pending []Sent
	// summary is the newest system/task_summary line ("Editing notes.txt").
	summary string
	// interrupting: an interrupt went through; the turn's end is "interrupted".
	interrupting bool
	// postSummary is the turn's post_turn_summary detail, for its turn item.
	postSummary string
}

// Sent records a delivery (Adapter).
func (c *Claude) Sent(s Sent) { c.Pending = append(c.Pending, s) }

func (c *Claude) take(task string) (Sent, bool) {
	for i, s := range c.Pending {
		if s.Task == task {
			c.Pending = append(c.Pending[:i:i], c.Pending[i+1:]...)
			return s, true
		}
	}
	return Sent{}, false
}

// cfold is one pass over one raw line.
type cfold struct {
	fold
	c *Claude
}

// Fold folds one raw line (Adapter).
func (c *Claude) Fold(t *Transcript, add func(Op), line []byte) []Signal {
	var r Raw
	if err := json.Unmarshal(line, &r); err != nil {
		return nil
	}
	f := &cfold{fold: fold{t: t, add: add, at: time.Now().UTC().Format(time.RFC3339Nano)}, c: c}
	switch r.Kind {
	case "ready":
		st := t.State
		st.Harness, st.HarnessSession, st.Online = "claude", r.Session, true
		if st.Status == "" || st.Status == "starting" {
			st.Status = "idle"
		}
		f.setState(st)
		f.sig = append(f.sig, Signal{Kind: "ready", Session: r.Session, Version: r.Version})
	case "fatal":
		f.sig = append(f.sig, Signal{Kind: "fatal", Error: capStr(r.Error, maxField)})
	case "reply":
		f.reply(r)
	case "event":
		f.event(r.Event)
	}
	f.refresh()
	return f.sig
}

func (f *cfold) reply(r Raw) {
	if !r.OK {
		f.addItem(Item{"id": "err-" + r.ID, "type": "error", "status": "done",
			"text": capStr(fmt.Sprintf("Couldn't %s: %s", r.Op, r.Error), maxField)}, "")
		f.sig = append(f.sig, Signal{Kind: "failed_command", Error: r.Error})
		return
	}
	switch r.Op {
	case "prompt":
		id := "u-" + r.ID
		if f.t.Get(id) == nil {
			it := Item{"id": id, "type": "user_message", "status": "done", "started": f.at}
			if s, ok := f.c.take(r.ID); ok {
				it["text"], it["origin"], it["task"] = capStr(s.Show, maxField), s.Origin, s.Task
			} else {
				it["text"], it["origin"] = capStr(r.Text, maxField), "terminal"
			}
			f.addItem(it, "")
		}
		f.beginTurn()
	case "interrupt":
		if f.t.State.Busy {
			f.c.interrupting = true
		}
	case "permission":
		f.permissionAnswered(r.Request, r.Decision)
	}
}

// beginTurn marks the root session busy (a message went in, or the agent
// started a turn of its own after a job or a helper finished).
func (f *cfold) beginTurn() {
	if f.t.State.Busy {
		return
	}
	st := f.t.State
	st.Busy, st.Since = true, f.at
	if st.Status != "waiting" {
		st.Status = "busy"
	}
	f.setState(st)
	f.c.summary, f.c.postSummary = "", ""
	f.sig = append(f.sig, Signal{Kind: "busy"})
}

// ---- Claude's events ----

type ccEvent struct {
	Type      string          `json:"type"`
	Subtype   string          `json:"subtype"`
	UUID      string          `json:"uuid"`
	ParentID  *string         `json:"parent_tool_use_id"`
	MessageID string          `json:"api_message_id"`
	Event     json.RawMessage `json:"event"`
	Message   json.RawMessage `json:"message"`
	Request   json.RawMessage `json:"request"`
	RequestID string          `json:"request_id"`
	// tool_use_result: the rich result of a tool (an edit's patch, a
	// command's stdout and stderr).
	ToolResult json.RawMessage `json:"tool_use_result"`
	// result
	IsError    bool    `json:"is_error"`
	Result     string  `json:"result"`
	Cost       float64 `json:"total_cost_usd"`
	DurationMS int64   `json:"duration_ms"`
	// system
	Status         string          `json:"status"`
	Detail         *string         `json:"detail"`
	TaskID         string          `json:"task_id"`
	TaskType       string          `json:"task_type"`
	ToolUseID      string          `json:"tool_use_id"`
	Description    string          `json:"description"`
	SubagentType   string          `json:"subagent_type"`
	Prompt         string          `json:"prompt"`
	Summary        string          `json:"summary"`
	Patch          json.RawMessage `json:"patch"`
	Usage          json.RawMessage `json:"usage"`
	StatusDetail   string          `json:"status_detail"`
	EstimatedTotal int             `json:"estimated_tokens"`
}

func (f *cfold) event(raw json.RawMessage) {
	var e ccEvent
	if json.Unmarshal(raw, &e) != nil {
		return
	}
	parentTool := ""
	if e.ParentID != nil {
		parentTool = *e.ParentID
	}
	switch e.Type {
	case "stream_event":
		f.streamEvent(e, parentTool)
	case "assistant":
		f.assistant(e, parentTool)
	case "user":
		f.toolResults(e, parentTool)
	case "control_request":
		f.controlRequest(e)
	case "result":
		f.result(e)
	case "system":
		f.system(e, parentTool)
	}
}

// owner is where items of a stream with this parent_tool_use_id go: the
// root ("") or the helper started by that Agent call (made on first sight
// if its task_started hasn't come yet).
func (f *cfold) owner(parentTool string) string {
	if parentTool == "" {
		return ""
	}
	a := "a-" + parentTool
	if f.t.Get(a) == nil {
		grand := ""
		if call := f.t.Get("c-" + parentTool); call != nil {
			grand, _ = call["parent"].(string)
		}
		f.addItem(Item{"id": a, "type": "subagent", "status": "running", "started": f.at,
			"steps": 0, "now": []any{}, "summary": map[string]any{}}, grand)
		if f.t.Get("c-"+parentTool) != nil {
			f.update("c-"+parentTool, map[string]any{"subagent": a})
		}
	}
	return a
}

type ccStream struct {
	Type    string `json:"type"`
	Index   int    `json:"index"`
	Message struct {
		ID string `json:"id"`
	} `json:"message"`
	Block struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"content_block"`
	Delta struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		Thinking string `json:"thinking"`
	} `json:"delta"`
}

func blockID(prefix, msg string, index int) string {
	return fmt.Sprintf("%s-%s-%d", prefix, msg, index)
}

func (f *cfold) streamEvent(e ccEvent, parentTool string) {
	var s ccStream
	if json.Unmarshal(e.Event, &s) != nil {
		return
	}
	parent := f.owner(parentTool)
	switch s.Type {
	case "message_start":
		if parentTool == "" {
			f.beginTurn()
		}
	case "content_block_start":
		switch s.Block.Type {
		case "text":
			f.startPart(blockID("x", e.MessageID, s.Index), "assistant_text", parent, e.MessageID, s.Index)
		case "thinking", "redacted_thinking":
			f.startPart(blockID("r", e.MessageID, s.Index), "thinking", parent, e.MessageID, s.Index)
		case "tool_use", "server_tool_use":
			f.startTool(s.Block.ID, s.Block.Name, parent, e.MessageID, s.Index)
		}
	case "content_block_delta":
		var id, add string
		switch s.Delta.Type {
		case "text_delta":
			id, add = blockID("x", e.MessageID, s.Index), s.Delta.Text
			if f.t.Get(id) == nil {
				f.startPart(id, "assistant_text", parent, e.MessageID, s.Index)
			}
		case "thinking_delta":
			id, add = blockID("r", e.MessageID, s.Index), s.Delta.Thinking
			if f.t.Get(id) == nil {
				f.startPart(id, "thinking", parent, e.MessageID, s.Index)
			}
		default:
			return // input_json_delta, signature_delta: the whole input comes with "assistant"
		}
		if it := f.t.Get(id); it != nil && add != "" && len(it.Str("text"))+len(add) <= maxText {
			f.add(Op{Op: "delta", ID: id, Field: "text", Append: add})
		}
	case "content_block_stop":
		for _, p := range []string{"x", "r"} {
			id := blockID(p, e.MessageID, s.Index)
			if it := f.t.Get(id); it != nil && it.Str("status") == "running" {
				patch := map[string]any{"status": "done", "ended": f.at}
				if p == "r" {
					if d := seconds(it.Str("started"), f.at); d >= 0 {
						patch["duration"] = d
					}
				}
				f.update(id, patch)
			}
		}
	}
}

func (f *cfold) startPart(id, typ, parent, msg string, index int) {
	if f.t.Get(id) != nil {
		return
	}
	f.addItem(Item{"id": id, "type": typ, "status": "running", "started": f.at, "text": "",
		"_msg": msg, "_idx": index}, parent)
}

func (f *cfold) startTool(toolID, name, parent, msg string, index int) {
	id := "c-" + toolID
	if toolID == "" || f.t.Get(id) != nil {
		return
	}
	f.addItem(Item{"id": id, "type": "tool_call", "status": "running", "started": f.at,
		"tool": map[string]any{"name": name, "kind": toolKind(name)}, "_msg": msg, "_idx": index}, parent)
}

type ccBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     map[string]any  `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

type ccMessage struct {
	ID      string          `json:"id"`
	Content json.RawMessage `json:"content"`
}

func (m ccMessage) blocks() []ccBlock {
	var out []ccBlock
	if json.Unmarshal(m.Content, &out) == nil {
		return out
	}
	return nil
}

// assistant is a whole content block. With partial messages its item was
// already made by the stream (same message id, its block's ordinal in the
// message); without them (a helper's messages) it is made here.
func (f *cfold) assistant(e ccEvent, parentTool string) {
	var m ccMessage
	if json.Unmarshal(e.Message, &m) != nil {
		return
	}
	parent := f.owner(parentTool)
	if parentTool == "" {
		f.beginTurn()
	}
	for _, b := range m.blocks() {
		index := f.seen(m.ID)
		switch b.Type {
		case "text":
			id := blockID("x", m.ID, index)
			if f.t.Get(id) == nil {
				f.startPart(id, "assistant_text", parent, m.ID, index)
			}
			f.update(id, map[string]any{"text": capStr(b.Text, maxText), "status": "done", "ended": f.at, "_seen": true})
		case "thinking", "redacted_thinking":
			id := blockID("r", m.ID, index)
			if f.t.Get(id) == nil {
				f.startPart(id, "thinking", parent, m.ID, index)
			}
			patch := map[string]any{"status": "done", "ended": f.at, "_seen": true}
			if b.Thinking != "" {
				patch["text"] = capStr(b.Thinking, maxText)
			}
			f.update(id, patch)
		case "tool_use", "server_tool_use":
			id := "c-" + b.ID
			if f.t.Get(id) == nil {
				f.startTool(b.ID, b.Name, parent, m.ID, index)
			}
			f.toolInput(id, b.Name, b.Input)
		}
	}
}

// seen is the ordinal of the next whole block of message msg: how many of
// its blocks came whole already.
func (f *cfold) seen(msg string) int {
	n := 0
	for _, id := range f.t.Order {
		it := f.t.Items[id]
		if it.Str("_msg") == msg && it["_seen"] == true {
			n++
		}
	}
	return n
}

func (f *cfold) toolInput(id, name string, in map[string]any) {
	it := f.t.Get(id)
	if it == nil || it["_seen"] == true {
		return
	}
	kind := toolKind(name)
	input := capInput(in)
	patch := map[string]any{"input": input, "title": capStr(toolTitle(kind, name, input), 300), "_seen": true}
	if kind == "shell" {
		patch["command"] = capStr(str(input, "command"), maxField)
		if b, _ := input["run_in_background"].(bool); b {
			patch["background"] = true
		}
	}
	f.update(id, patch)
	if parent, _ := it["parent"].(string); parent != "" {
		f.helperStep(parent, "Running "+firstLine(patch["title"].(string)))
	}
}

// toolResults are the user-role messages Claude sends itself: each a
// tool's result, with the rich tool_use_result beside it.
func (f *cfold) toolResults(e ccEvent, parentTool string) {
	var m ccMessage
	if json.Unmarshal(e.Message, &m) != nil {
		return
	}
	var rich map[string]any
	_ = json.Unmarshal(e.ToolResult, &rich)
	for _, b := range m.blocks() {
		if b.Type != "tool_result" {
			continue
		}
		f.toolDone("c-"+b.ToolUseID, resultText(b.Content), b.IsError, rich)
	}
}

func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var out []string
		for _, p := range parts {
			if p.Type == "text" {
				out = append(out, p.Text)
			}
		}
		return strings.Join(out, "\n")
	}
	return ""
}

var (
	exitRe        = regexp.MustCompile(`(?i)exit code (-?\d+)`)
	processExitRe = regexp.MustCompile(`(?i)^\s*(?:error:\s*)?exit code -?\d+\b`)
)

func (f *cfold) toolDone(id, text string, isError bool, rich map[string]any) {
	it := f.t.Get(id)
	if it == nil || (it.Str("status") != "running" && it.Str("status") != "waiting") {
		return
	}
	patch := map[string]any{"ended": f.at, "status": "done"}
	out := text
	if rich != nil {
		if so, ok := rich["stdout"].(string); ok {
			out = so
			if se := str(rich, "stderr"); se != "" {
				out = strings.TrimRight(out, "\n") + "\n" + se
			}
		}
	}
	truncated := len(out) > maxOutput
	patch["output"] = map[string]any{"text": capStr(out, maxOutput), "truncated": truncated}
	if isError {
		patch["status"], patch["failed"] = "failed", true
		interrupted, _ := rich["interrupted"].(bool)
		if m := exitRe.FindStringSubmatch(text); m != nil {
			n, err := strconv.Atoi(m[1])
			if err == nil {
				patch["exit"] = n
				patch["_process_completed"] = n != 0 && !interrupted && processExitRe.MatchString(text)
			}
		}
	} else if tool, _ := it["tool"].(map[string]any); tool != nil && toolKind(str(tool, "name")) == "shell" {
		patch["exit"], patch["_process_completed"] = 0, true
	}
	if files, added, removed, created := richFiles(rich); len(files) > 0 {
		patch["files"], patch["lines_added"], patch["lines_removed"] = files, added, removed
		if created {
			patch["created"] = true
		}
	}
	f.update(id, patch)
	if parent, _ := it["parent"].(string); parent != "" {
		f.helperDone(parent, f.t.Get(id))
	}
}

// richFiles reads an edit's or a write's tool_use_result into files.
func richFiles(rich map[string]any) (files []any, added, removed int, created bool) {
	path := strings.TrimPrefix(str(rich, "filePath"), "/work/")
	if path == "" {
		return nil, 0, 0, false
	}
	status := "modified"
	if str(rich, "type") == "create" {
		status, created = "added", true
	}
	var patch strings.Builder
	if hunks, ok := rich["structuredPatch"].([]any); ok {
		for _, h := range hunks {
			hm, ok := h.(map[string]any)
			if !ok {
				continue
			}
			fmt.Fprintf(&patch, "@@ -%d,%d +%d,%d @@\n", num(hm, "oldStart"), num(hm, "oldLines"), num(hm, "newStart"), num(hm, "newLines"))
			if lines, ok := hm["lines"].([]any); ok {
				for _, l := range lines {
					s, _ := l.(string)
					switch {
					case strings.HasPrefix(s, "+"):
						added++
					case strings.HasPrefix(s, "-"):
						removed++
					}
					patch.WriteString(s + "\n")
				}
			}
		}
	}
	if created && patch.Len() == 0 {
		content := str(rich, "content")
		for _, l := range strings.Split(strings.TrimSuffix(content, "\n"), "\n") {
			patch.WriteString("+" + l + "\n")
			added++
		}
	}
	if patch.Len() == 0 {
		return nil, 0, 0, false
	}
	return []any{map[string]any{"path": path, "status": status, "additions": added, "deletions": removed,
		"patch": capStr(patch.String(), maxOutput)}}, added, removed, created
}

// ---- approvals ----

type ccRequest struct {
	Subtype     string         `json:"subtype"`
	ToolName    string         `json:"tool_name"`
	Input       map[string]any `json:"input"`
	Description string         `json:"description"`
	Reason      string         `json:"decision_reason"`
	ToolUseID   string         `json:"tool_use_id"`
}

// permissionAction names a Claude tool as the approval's action, the same
// words opencode uses (edit, bash, webfetch).
func permissionAction(tool string) string {
	switch tool {
	case "Bash":
		return "bash"
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		return "edit"
	case "WebFetch", "WebSearch":
		return "webfetch"
	}
	return strings.ToLower(tool)
}

func (f *cfold) controlRequest(e ccEvent) {
	var r ccRequest
	if json.Unmarshal(e.Request, &r) != nil || r.Subtype != "can_use_tool" || e.RequestID == "" {
		return
	}
	id := "p-" + e.RequestID
	if f.t.Get(id) != nil {
		return
	}
	action := permissionAction(r.ToolName)
	call := f.t.Get("c-" + r.ToolUseID)
	if call != nil && call["_seen"] != true {
		f.toolInput(call.ID(), r.ToolName, r.Input)
		call = f.t.Get(call.ID())
	}
	title := permissionTitle(action, nil, call)
	if call == nil || call.Str("title") == "" {
		what := r.Description
		if c := str(r.Input, "command"); c != "" {
			what = firstLine(c)
		} else if p := str(r.Input, "file_path"); p != "" {
			what = strings.TrimPrefix(p, "/work/")
		}
		title = permissionTitle(action, []string{what}, nil)
	}
	parent := ""
	if call != nil {
		parent, _ = call["parent"].(string)
	}
	item := Item{"id": id, "type": "permission", "status": "waiting", "started": f.at,
		"request": e.RequestID, "action": action, "title": capStr(title, 300)}
	if r.Reason != "" {
		item["reason"] = capStr(r.Reason, 300)
	}
	preview := ""
	if call != nil {
		f.update(call.ID(), map[string]any{"status": "waiting"})
		item["call"] = call.ID()
	}
	if c := str(r.Input, "command"); c != "" {
		item["command"] = capStr(c, maxField)
		preview = c
	}
	if files := proposedFiles(r.ToolName, r.Input); len(files) > 0 {
		item["files"] = files
		for _, x := range files {
			preview += "\n" + str(x.(map[string]any), "patch")
		}
	}
	text := capStr(title, maxField)
	if p := strings.TrimSpace(preview); p != "" {
		text += "\n\n" + capStr(p, 4000)
	}
	item["_prompt"] = text
	f.addItem(item, parent)
	st := f.t.State
	st.Status = "waiting"
	f.setState(st)
	f.sig = append(f.sig, Signal{Kind: "waiting", Prompt: &Prompt{Name: action, Text: text, Request: e.RequestID}})
}

// proposedFiles is the diff an edit asks to make, from its input.
func proposedFiles(tool string, in map[string]any) []any {
	path := strings.TrimPrefix(str(in, "file_path"), "/work/")
	if path == "" {
		return nil
	}
	var patch strings.Builder
	added, removed, status := 0, 0, "modified"
	lines := func(prefix, s string) {
		if s == "" {
			return
		}
		for _, l := range strings.Split(strings.TrimSuffix(s, "\n"), "\n") {
			patch.WriteString(prefix + l + "\n")
			if prefix == "+" {
				added++
			} else {
				removed++
			}
		}
	}
	switch tool {
	case "Edit":
		lines("-", str(in, "old_string"))
		lines("+", str(in, "new_string"))
	case "MultiEdit":
		if edits, ok := in["edits"].([]any); ok {
			for _, x := range edits {
				if m, ok := x.(map[string]any); ok {
					lines("-", str(m, "old_string"))
					lines("+", str(m, "new_string"))
				}
			}
		}
	case "Write":
		status = "added"
		lines("+", str(in, "content"))
	default:
		return nil
	}
	return []any{map[string]any{"path": path, "status": status, "additions": added, "deletions": removed,
		"patch": capStr(patch.String(), maxOutput)}}
}

// permissionAnswered: the relay sent Luiz's answer to Claude.
func (f *cfold) permissionAnswered(request, decision string) {
	id := "p-" + request
	it := f.t.Get(id)
	if it == nil || it.Str("status") != "waiting" {
		return
	}
	if decision == "" {
		decision = "once"
	}
	f.update(id, map[string]any{"status": "done", "answer": decision, "ended": f.at})
	if c := it.Str("call"); c != "" && f.t.Get(c) != nil && f.t.Get(c).Str("status") == "waiting" {
		next := "running"
		if decision == "reject" {
			next = "cancelled"
		}
		f.update(c, map[string]any{"status": next})
	}
	for _, x := range f.t.Order {
		if p := f.t.Items[x]; p.Type() == "permission" && p.Str("status") == "waiting" {
			return
		}
	}
	st := f.t.State
	if st.Busy {
		st.Status = "busy"
	} else {
		st.Status = "idle"
	}
	f.setState(st)
	f.sig = append(f.sig, Signal{Kind: "answered"})
}

// ---- system events: jobs, helpers, summaries ----

func (f *cfold) system(e ccEvent, parentTool string) {
	switch e.Subtype {
	case "status":
		if e.Status == "requesting" && parentTool == "" {
			f.beginTurn()
		}
	case "task_summary":
		if e.Detail == nil {
			f.c.summary = ""
		} else {
			f.c.summary = capStr(firstLine(*e.Detail), 200)
		}
	case "post_turn_summary":
		f.c.postSummary = capStr(e.StatusDetail, 300)
	case "thinking_tokens":
		for i := len(f.t.Order) - 1; i >= 0; i-- {
			it := f.t.Items[f.t.Order[i]]
			if it.Type() == "thinking" {
				if e.EstimatedTotal > it.Int("tokens") {
					f.update(it.ID(), map[string]any{"tokens": e.EstimatedTotal})
				}
				break
			}
		}
	case "task_started":
		f.taskStarted(e)
	case "task_progress":
		if a := "a-" + e.ToolUseID; f.t.Get(a) != nil {
			var u struct {
				ToolUses int `json:"tool_uses"`
			}
			_ = json.Unmarshal(e.Usage, &u)
			if u.ToolUses > f.t.Get(a).Int("steps") {
				f.update(a, map[string]any{"steps": u.ToolUses})
			}
		}
	case "task_updated":
		var p struct {
			Status string `json:"status"`
		}
		_ = json.Unmarshal(e.Patch, &p)
		if p.Status != "" && p.Status != "running" && p.Status != "pending" {
			f.taskEnded(e.TaskID, p.Status, "")
		}
	case "task_notification":
		f.taskEnded(e.TaskID, e.Status, e.Summary)
	case "api_retry":
		f.addItem(Item{"id": "n-" + e.UUID, "type": "notice", "level": "info", "status": "done", "started": f.at,
			"text": "Retrying…"}, f.owner(parentTool))
	case "compact_boundary":
		f.addItem(Item{"id": "n-" + e.UUID, "type": "notice", "level": "info", "status": "done", "started": f.at,
			"text": "Compacted the conversation"}, "")
	}
}

func (f *cfold) taskStarted(e ccEvent) {
	call := f.t.Get("c-" + e.ToolUseID)
	parent := ""
	if call != nil {
		parent, _ = call["parent"].(string)
	}
	switch e.TaskType {
	case "local_bash":
		id := "b-" + e.TaskID
		if f.t.Get(id) != nil {
			return
		}
		cmd := e.Description
		if call != nil && call.Str("command") != "" {
			cmd = call.Str("command")
			f.update(call.ID(), map[string]any{"background": true})
		}
		f.addItem(Item{"id": id, "type": "background", "kind": "shell", "status": "running", "started": f.at,
			"command": capStr(cmd, maxField), "title": capStr(firstLine(cmd), 300), "can_stop": true,
			"_shell": e.TaskID}, parent)
	case "local_agent":
		a := f.owner(e.ToolUseID)
		patch := map[string]any{"_task": e.TaskID, "agent": e.SubagentType, "status": "running"}
		if e.Description != "" {
			patch["title"] = capStr(e.Description, 200)
		}
		if e.Prompt != "" {
			patch["prompt"] = capStr(e.Prompt, maxField)
		}
		f.update(a, patch)
	}
}

// taskEnded settles a job or a helper: completed, failed or killed. A
// notification's summary is the helper's report or the job's last line.
func (f *cfold) taskEnded(taskID, status, summary string) {
	state := map[string]string{"completed": "done", "failed": "failed", "killed": "cancelled", "stopped": "cancelled"}[status]
	if state == "" {
		state = "done"
	}
	if b := f.t.Get("b-" + taskID); b != nil {
		patch := map[string]any{"can_stop": false}
		if b.Str("status") == "running" {
			patch["status"], patch["ended"] = state, f.at
			if state == "cancelled" {
				patch["status"] = "failed"
			}
		}
		if summary != "" {
			patch["output_tail"] = capStr(summary, maxField)
			if m := exitRe.FindStringSubmatch(summary); m != nil {
				n, _ := strconv.Atoi(m[1])
				patch["exit"] = n
				if n != 0 {
					patch["status"] = "failed"
				}
			}
		}
		f.update(b.ID(), patch)
		return
	}
	for _, id := range f.t.Order {
		a := f.t.Items[id]
		if a.Type() != "subagent" || a.Str("_task") != taskID {
			continue
		}
		patch := map[string]any{}
		if a.Str("status") == "running" {
			patch["status"], patch["ended"] = state, f.at
		}
		f.closeRunning(id, map[string]string{"done": "done", "failed": "failed"}[state])
		if summary != "" && a.Str("result") == "" {
			patch["result"] = capStr(summary, maxField)
			grand, _ := a["parent"].(string)
			f.addItem(Item{"id": "m-" + strings.TrimPrefix(id, "a-"), "type": "subagent_message", "status": "done",
				"subagent": id, "text": capStr(summary, maxField), "started": f.at}, grand)
		}
		if len(patch) > 0 {
			f.update(id, patch)
		}
		return
	}
}

// ---- the end of a turn ----

func (f *cfold) result(e ccEvent) {
	outcome := "done"
	failed := e.IsError || strings.HasPrefix(e.Subtype, "error")
	if f.c.interrupting {
		outcome = "interrupted"
	} else if failed {
		outcome = "failed"
	}
	f.c.interrupting = false
	if outcome == "failed" && strings.TrimSpace(e.Result) != "" {
		// Claude's own words, e.g. "Not logged in · Please run /login".
		f.addItem(Item{"id": "err-" + e.UUID, "type": "error", "status": "done", "started": f.at,
			"text": capStr(e.Result, maxField)}, "")
	}
	f.closeRunning("", outcome)
	final := strings.TrimSpace(e.Result)
	if outcome != "done" || final == "" {
		final = f.lastText("")
	}
	if outcome == "failed" {
		final = ""
	}
	st := f.t.State
	since := st.Since
	st.Busy, st.Since, st.Status = false, "", "idle"
	f.setState(st)
	id := "e-" + e.UUID
	if e.UUID == "" {
		id = fmt.Sprintf("e-%d", f.t.Seq+1)
	}
	turn := Item{"id": id, "type": "turn", "status": "done", "outcome": outcome, "started": since, "ended": f.at}
	if e.DurationMS > 0 {
		turn["duration"] = float64(e.DurationMS/100) / 10
	} else if d := seconds(since, f.at); d >= 0 {
		turn["duration"] = d
	}
	if e.Cost > 0 {
		turn["cost"] = e.Cost
	}
	if f.c.postSummary != "" {
		turn["summary"] = f.c.postSummary
	}
	f.addItem(turn, "")
	f.c.summary, f.c.postSummary = "", ""
	f.sig = append(f.sig, Signal{Kind: "idle", Outcome: outcome, Final: final})
}

// refresh recounts the state, with Claude's own one-line summary as the
// activity when it has one and nothing asks Luiz.
func (f *cfold) refresh() {
	f.refreshState()
	st := f.t.State
	if st.Busy && st.Status != "waiting" && f.c.summary != "" && !strings.HasPrefix(st.Activity, "Running ") {
		st.Activity = f.c.summary
		f.setState(st)
	}
}
