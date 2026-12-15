package native

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The opencode adapter: folds opencode 2.5's event stream (GET /api/event,
// copied line by line into raw.jsonl by sb-relay) into items.
//
// Item ids come from opencode's own ids, so folding needs no memory of its
// own beyond the transcript: a tool call is c-<callID>, a text part
// x-<messageID>-<ordinal>, a helper a-<child sessionID>, a background job
// b-<shellID>, a permission p-<requestID>, a user message u-<inboxID>.
//
// The stream is untrusted (it is written inside the container): nothing in
// it is acted on, only shown, and every string is capped.

// Raw is one line of raw.jsonl, as sb-relay writes it.
type Raw struct {
	N    int64  `json:"n"`
	Kind string `json:"kind"` // event, ready, reply, fatal, log
	// event: one opencode event, as it came.
	Event json.RawMessage `json:"event,omitempty"`
	// ready: the harness's session, its version and the relay's.
	Session string `json:"session,omitempty"`
	Version string `json:"version,omitempty"`
	// reply: the answer to one command of in.jsonl.
	ID    string `json:"id,omitempty"`
	Op    string `json:"op,omitempty"`
	OK    bool   `json:"ok,omitempty"`
	Error string `json:"error,omitempty"`
	Text  string `json:"text,omitempty"`
	// Request and Decision: a permission answer the relay passed on
	// (claude: its stream has no event for it).
	Request  string `json:"request,omitempty"`
	Decision string `json:"decision,omitempty"`
}

// Adapter folds one harness's raw lines into items (opencode.go,
// claude.go). Sent tells it what the server delivered, so the message it
// sees go in is shown as Switchboard's, with its origin.
type Adapter interface {
	Fold(t *Transcript, add func(Op), line []byte) []Signal
	Sent(s Sent)
}

// NewAdapter is the adapter for a harness ("" and unknown: opencode, the
// first one, which older sessions ran).
func NewAdapter(harness string) Adapter {
	if harness == "codex" {
		return &Codex{}
	}
	if harness == "claude" {
		return &Claude{}
	}
	return &OpenCode{}
}

// AdapterVersions are the harness versions each adapter was tested on (a
// prefix); another version runs, with a note.
var AdapterVersions = map[string]string{"opencode": "2.5.", "claude": "2.1.", "codex": "0.177."}

// Command is one line of in.jsonl: what the server asks the relay to do.
type Command struct {
	ID       string `json:"id"`
	Op       string `json:"op"` // prompt, interrupt, permission, stop_shell
	Text     string `json:"text,omitempty"`
	Request  string `json:"request,omitempty"`
	Session  string `json:"session,omitempty"`
	Decision string `json:"decision,omitempty"` // once, always, reject
	Shell    string `json:"shell,omitempty"`
}

// Signal is what the server learns from the stream: the session's status
// and the ends of its turns. The items are already stored by then.
type Signal struct {
	Kind string // ready, busy, idle, waiting, answered, fatal, failed_command
	// ready
	Session, Version string
	// idle: done, interrupted or failed; Final is the turn's last
	// assistant text (exact, not scraped).
	Outcome, Final string
	// waiting: the permission asked.
	Prompt *Prompt
	// fatal, failed_command, or an idle failure with a recognized cause
	Error string
}

// Prompt is a permission request, for the existing approve/deny flow.
type Prompt struct {
	Name    string `json:"name"`              // the permission's action: edit, bash, ...
	Text    string `json:"text"`              // what is asked, with the diff or command
	Request string `json:"request"`           // harness request id
	Session string `json:"session,omitempty"` // the opencode session that asks
}

// Sent tells the adapter what the server delivered, so the user message it
// sees come back is shown as Switchboard's (with its origin), not as
// typed in the terminal.
type Sent struct {
	Text   string // exactly what was sent
	Show   string // what the page shows (the task's text, without the standing instruction)
	Task   string
	Origin string // luiz, main, channel, schedule
}

// Caps on what one item keeps.
const (
	maxOutput = 64 << 10
	maxField  = 8 << 10
	maxText   = 256 << 10
)

// OpenCode folds opencode events. Pending holds deliveries not yet seen
// back on the stream (in memory: after a restart they show as typed).
type OpenCode struct {
	Pending []Sent
}

// Sent records a delivery (Adapter).
func (oc *OpenCode) Sent(s Sent) { oc.Pending = append(oc.Pending, s) }

// fold is one pass over one raw line.
type fold struct {
	oc  *OpenCode
	t   *Transcript
	add func(Op)
	at  string // the event's time, RFC 3339
	sig []Signal
}

// Fold folds one raw line into the transcript, through add (Journal.Add),
// and returns what the server should do about it.
func (oc *OpenCode) Fold(t *Transcript, add func(Op), line []byte) []Signal {
	var r Raw
	if err := json.Unmarshal(line, &r); err != nil {
		return nil
	}
	f := &fold{oc: oc, t: t, add: add, at: time.Now().UTC().Format(time.RFC3339Nano)}
	switch r.Kind {
	case "ready":
		st := t.State
		st.Harness, st.HarnessSession, st.Online = "opencode", r.Session, true
		if st.Status == "" || st.Status == "starting" {
			st.Status = "idle"
		}
		f.setState(st)
		f.sig = append(f.sig, Signal{Kind: "ready", Session: r.Session, Version: r.Version})
	case "fatal":
		f.sig = append(f.sig, Signal{Kind: "fatal", Error: capStr(r.Error, maxField)})
	case "reply":
		if !r.OK {
			f.addItem(Item{"id": "err-" + r.ID, "type": "error", "status": "done",
				"text": capStr(fmt.Sprintf("Couldn't %s: %s", r.Op, r.Error), maxField)}, "")
			f.sig = append(f.sig, Signal{Kind: "failed_command", Error: r.Error})
		}
	case "event":
		f.event(r.Event)
	}
	return f.sig
}

type ocEvent struct {
	ID      string         `json:"id"`
	Created int64          `json:"created"`
	Type    string         `json:"type"`
	Data    map[string]any `json:"data"`
}

func (f *fold) event(raw json.RawMessage) {
	var e ocEvent
	if json.Unmarshal(raw, &e) != nil || e.Data == nil {
		return
	}
	if e.Created > 0 {
		f.at = time.UnixMilli(e.Created).UTC().Format(time.RFC3339Nano)
	}
	d := e.Data
	sid := str(d, "sessionID")
	switch e.Type {
	case "session.created":
		f.sessionCreated(d)
	case "session.inbox.enqueued":
		f.inbox(sid, d)
	case "session.execution.started":
		f.started(sid)
	case "session.execution.succeeded":
		f.ended(sid, "done", e.ID, "")
	case "session.execution.failed":
		failure := obj(d, "error")
		reason := ""
		// Share a fixed message with Main instead of forwarding provider
		// diagnostics, which can contain private account details.
		if str(failure, "type") == "provider.auth" &&
			strings.HasPrefix(str(failure, "message"), "The OpenCode Go subscription for this API key's workspace has ended.") {
			reason = "The OpenCode Go subscription for this workspace has ended."
		}
		f.ended(sid, "failed", e.ID, reason)
	case "session.execution.interrupted":
		f.ended(sid, "interrupted", e.ID, "")
	case "session.reasoning.started":
		f.part(sid, d, "r", "thinking", "")
	case "session.reasoning.delta":
		f.delta(sid, d, "r")
	case "session.reasoning.ended":
		f.partEnded(sid, d, "r")
	case "session.text.started":
		f.part(sid, d, "x", "assistant_text", "")
	case "session.text.delta":
		f.delta(sid, d, "x")
	case "session.text.ended":
		f.partEnded(sid, d, "x")
	case "session.tool.input.started":
		f.toolStarted(sid, d)
	case "session.tool.called":
		f.toolCalled(sid, d)
	case "session.tool.progress":
		f.toolProgress(sid, d)
	case "session.tool.success":
		f.toolDone(sid, d, false)
	case "session.tool.failed":
		f.toolDone(sid, d, true)
	case "session.step.failed":
		if errType := str(obj(d, "error"), "type"); errType != "aborted" {
			if parent, ok := f.owner(sid); ok {
				f.addItem(Item{"id": "err-" + e.ID, "type": "error", "status": "done",
					"text": capStr(str(obj(d, "error"), "message"), maxField)}, parent)
			}
		}
	case "session.retry.scheduled":
		if parent, ok := f.owner(sid); ok {
			f.addItem(Item{"id": "n-" + e.ID, "type": "notice", "level": "info", "status": "done",
				"text": "Retrying…"}, parent)
		}
	case "shell.created":
		f.shellCreated(obj(d, "info"))
	case "shell.exited":
		f.shellExited(str(d, "id"), num(d, "exit"), str(d, "status"))
	case "permission.asked":
		f.permissionAsked(d)
	case "permission.replied":
		f.permissionReplied(d)
	}
	f.refreshState()
}

// ---- sessions and helpers ----

func (f *fold) root() string { return f.t.State.HarnessSession }

// owner is where a session's items go: "" for the root session, the
// helper's item for a child; ok is false for a session that isn't ours.
func (f *fold) owner(sid string) (string, bool) {
	if sid == "" {
		return "", false
	}
	if sid == f.root() {
		return "", true
	}
	if f.t.Get("a-"+sid) != nil {
		return "a-" + sid, true
	}
	return "", false
}

func (f *fold) sessionCreated(d map[string]any) {
	sid, parentSID := str(d, "sessionID"), str(d, "parentID")
	if parentSID == "" || f.t.Get("a-"+sid) != nil {
		return
	}
	parent, ok := f.owner(parentSID)
	if !ok {
		return
	}
	f.addItem(Item{"id": "a-" + sid, "type": "subagent", "status": "running", "started": f.at,
		"agent": str(d, "agent"), "title": capStr(str(d, "title"), 200), "steps": 0,
		"now": []any{}, "summary": map[string]any{}}, parent)
}

func (f *fold) inbox(sid string, d map[string]any) {
	parent, ok := f.owner(sid)
	if !ok {
		return
	}
	item := obj(d, "item")
	payload := obj(item, "payload")
	text := str(payload, "text")
	id := "u-" + str(d, "inboxID")
	if f.t.Get(id) != nil {
		return
	}
	switch str(item, "type") {
	case "user":
		if parent != "" {
			// A helper's first message is the prompt it was given.
			if h := f.t.Get(parent); h != nil && h.Str("prompt") == "" {
				f.update(parent, map[string]any{"prompt": capStr(text, maxField)})
			}
			return
		}
		it := Item{"id": id, "type": "user_message", "status": "done", "started": f.at}
		if s, ok := f.oc.match(text); ok {
			it["text"], it["origin"], it["task"] = capStr(s.Show, maxField), s.Origin, s.Task
		} else {
			it["text"], it["origin"] = capStr(text, maxField), "terminal"
		}
		f.addItem(it, "")
	case "synthetic":
		meta := obj(payload, "metadata")
		kind := str(meta, "source")
		what := str(payload, "description")
		if kind == "shell" {
			if b := "b-" + str(meta, "shellID"); f.t.Get(b) != nil {
				patch := map[string]any{"output_tail": capStr(tail(backgroundBody(text), 40), maxField)}
				if _, has := meta["exit"]; has {
					patch["exit"] = num(meta, "exit")
				}
				f.update(b, patch)
			}
		}
		if what == "" {
			if m := attrRe.FindStringSubmatch(text); m != nil {
				what = m[1]
			}
		}
		if what == "" {
			what = "a background job"
		}
		f.addItem(Item{"id": id, "type": "notice", "level": "info", "status": "done", "started": f.at,
			"origin": "agent", "text": "After *" + capStr(firstLine(what), 120) + "* finished"}, parent)
	}
}

var attrRe = regexp.MustCompile(`(?:command|title)="([^"]*)"`)

// backgroundBody is the output inside <background-result …>…</background-result>.
func backgroundBody(s string) string {
	if i := strings.Index(s, ">"); i >= 0 && strings.HasPrefix(s, "<background-result") {
		s = s[i+1:]
	}
	s = strings.TrimSuffix(strings.TrimSpace(s), "</background-result>")
	return strings.TrimSpace(s)
}

func (oc *OpenCode) match(text string) (Sent, bool) {
	for i, s := range oc.Pending {
		if s.Text == text || strings.TrimSpace(s.Text) == strings.TrimSpace(text) {
			oc.Pending = append(oc.Pending[:i:i], oc.Pending[i+1:]...)
			return s, true
		}
	}
	return Sent{}, false
}

func (f *fold) started(sid string) {
	if sid == f.root() {
		st := f.t.State
		st.Busy, st.Since = true, f.at
		if st.Status != "waiting" {
			st.Status = "busy"
		}
		f.setState(st)
		f.sig = append(f.sig, Signal{Kind: "busy"})
		return
	}
	if a := "a-" + sid; f.t.Get(a) != nil && f.t.Get(a).Str("status") != "running" {
		f.update(a, map[string]any{"status": "running", "ended": nil})
	}
}

func (f *fold) ended(sid, outcome, evt, reason string) {
	parent, ok := f.owner(sid)
	if !ok {
		return
	}
	f.closeRunning(parent, outcome)
	if parent != "" {
		// A helper finished: its last words are its message to the parent.
		status := map[string]string{"done": "done", "failed": "failed", "interrupted": "cancelled"}[outcome]
		result := f.lastText(parent)
		f.update(parent, map[string]any{"status": status, "ended": f.at, "result": capStr(result, maxField)})
		if result != "" {
			h := f.t.Get(parent)
			grand, _ := h["parent"].(string)
			f.addItem(Item{"id": "m-" + sid + "-" + evt, "type": "subagent_message", "status": "done",
				"subagent": parent, "text": capStr(result, maxField), "started": f.at}, grand)
		}
		return
	}
	final := f.lastText("")
	st := f.t.State
	since := st.Since
	st.Busy, st.Since, st.Status = false, "", "idle"
	f.setState(st)
	turn := Item{"id": "e-" + evt, "type": "turn", "status": "done", "outcome": outcome, "started": since, "ended": f.at}
	if d := seconds(since, f.at); d >= 0 {
		turn["duration"] = d
	}
	f.addItem(turn, "")
	f.sig = append(f.sig, Signal{Kind: "idle", Outcome: outcome, Final: final, Error: reason})
}

// closeRunning settles what a finished turn left open: streamed parts are
// done, unfinished tool calls cancelled, a pending permission void.
func (f *fold) closeRunning(parent, outcome string) {
	for _, id := range f.t.Order {
		it := f.t.Items[id]
		p, _ := it["parent"].(string)
		if p != parent {
			continue
		}
		st := it.Str("status")
		if st != "running" && st != "waiting" {
			continue
		}
		switch it.Type() {
		case "assistant_text", "thinking":
			f.update(id, map[string]any{"status": "done", "ended": f.at})
		case "tool_call", "permission":
			next := "cancelled"
			if outcome == "failed" {
				next = "failed"
			}
			f.update(id, map[string]any{"status": next, "ended": f.at})
		}
	}
}

// lastText is the newest assistant text under parent in the current turn.
func (f *fold) lastText(parent string) string {
	for i := len(f.t.Order) - 1; i >= 0; i-- {
		it := f.t.Items[f.t.Order[i]]
		p, _ := it["parent"].(string)
		if p != parent {
			continue
		}
		switch it.Type() {
		case "user_message", "turn":
			if parent == "" {
				return ""
			}
		case "assistant_text":
			if s := strings.TrimSpace(it.Str("text")); s != "" {
				return s
			}
		}
	}
	return ""
}

// ---- text and thinking ----

func partID(prefix string, d map[string]any) string {
	return fmt.Sprintf("%s-%s-%d", prefix, str(d, "assistantMessageID"), num(d, "ordinal"))
}

func (f *fold) part(sid string, d map[string]any, prefix, typ, text string) {
	parent, ok := f.owner(sid)
	if !ok {
		return
	}
	id := partID(prefix, d)
	if f.t.Get(id) != nil {
		return
	}
	f.addItem(Item{"id": id, "type": typ, "status": "running", "started": f.at, "text": text}, parent)
}

func (f *fold) delta(sid string, d map[string]any, prefix string) {
	id := partID(prefix, d)
	it := f.t.Get(id)
	if it == nil {
		typ := map[string]string{"x": "assistant_text", "r": "thinking"}[prefix]
		f.part(sid, d, prefix, typ, "")
		if it = f.t.Get(id); it == nil {
			return
		}
	}
	add := str(d, "delta")
	if len(it.Str("text"))+len(add) > maxText {
		return
	}
	f.add(Op{Op: "delta", ID: id, Field: "text", Append: add})
}

func (f *fold) partEnded(sid string, d map[string]any, prefix string) {
	id := partID(prefix, d)
	if f.t.Get(id) == nil {
		typ := map[string]string{"x": "assistant_text", "r": "thinking"}[prefix]
		f.part(sid, d, prefix, typ, "")
		if f.t.Get(id) == nil {
			return
		}
	}
	patch := map[string]any{"status": "done", "ended": f.at, "text": capStr(str(d, "text"), maxText)}
	if prefix == "r" {
		if s := seconds(f.t.Get(id).Str("started"), f.at); s >= 0 {
			patch["duration"] = s
		}
	}
	f.update(id, patch)
}

// ---- tool calls ----

// toolKind maps opencode's tool names onto the page's kinds.
func toolKind(name string) string {
	switch strings.ToLower(name) {
	case "shell", "bash":
		return "shell"
	case "read", "view":
		return "read"
	case "edit", "multiedit", "patch", "apply_patch", "notebookedit":
		return "edit"
	case "write":
		return "write"
	case "grep", "glob", "list", "ls", "codesearch", "search":
		return "search"
	case "webfetch", "websearch", "fetch":
		return "web"
	case "subagent", "task", "agent":
		return "subagent"
	case "todowrite", "todoread", "todo":
		return "todo"
	}
	return "other"
}

func (f *fold) toolStarted(sid string, d map[string]any) {
	parent, ok := f.owner(sid)
	if !ok {
		return
	}
	id := "c-" + str(d, "id")
	if f.t.Get(id) != nil {
		return
	}
	name := str(d, "name")
	f.addItem(Item{"id": id, "type": "tool_call", "status": "running", "started": f.at,
		"tool": map[string]any{"name": name, "kind": toolKind(name)}}, parent)
}

func (f *fold) toolCalled(sid string, d map[string]any) {
	parent, ok := f.owner(sid)
	if !ok {
		return
	}
	id := "c-" + str(d, "id")
	if f.t.Get(id) == nil {
		f.toolStarted(sid, map[string]any{"id": str(d, "id"), "name": str(d, "name")})
		if f.t.Get(id) == nil {
			return
		}
	}
	it := f.t.Get(id)
	tool, _ := it["tool"].(map[string]any)
	name, _ := tool["name"].(string)
	kind := toolKind(name)
	input := capInput(obj(d, "input"))
	patch := map[string]any{"input": input, "title": capStr(toolTitle(kind, name, input), 300)}
	if kind == "shell" {
		patch["command"] = capStr(str(input, "command"), maxField)
		if b, _ := input["background"].(bool); b {
			patch["background"] = true
		}
	}
	f.update(id, patch)
	if parent != "" {
		f.helperStep(parent, "Running "+firstLine(patch["title"].(string)))
	}
}

func toolTitle(kind, name string, in map[string]any) string {
	path := func() string {
		for _, k := range []string{"path", "filePath", "file_path", "file"} {
			if s := str(in, k); s != "" {
				return strings.TrimPrefix(s, "/work/")
			}
		}
		return ""
	}
	switch kind {
	case "shell":
		return firstLine(str(in, "command"))
	case "read", "edit", "write":
		if p := path(); p != "" {
			return p
		}
	case "search":
		for _, k := range []string{"pattern", "query", "path"} {
			if s := str(in, k); s != "" {
				return s
			}
		}
	case "web":
		if s := str(in, "url"); s != "" {
			return s
		}
		return str(in, "query")
	case "subagent":
		return str(in, "description")
	}
	return name
}

func (f *fold) toolProgress(sid string, d map[string]any) {
	id := "c-" + str(d, "id")
	it := f.t.Get(id)
	if it == nil {
		return
	}
	meta := obj(d, "metadata")
	if child := str(meta, "sessionID"); child != "" {
		// The subagent tool's child session: the helper gets its prompt.
		in, _ := it["input"].(map[string]any)
		a := "a-" + child
		if f.t.Get(a) == nil {
			parent, _ := it["parent"].(string)
			f.addItem(Item{"id": a, "type": "subagent", "status": "running", "started": f.at,
				"agent": str(in, "agent"), "steps": 0, "now": []any{}, "summary": map[string]any{}}, parent)
		}
		patch := map[string]any{"_call": it.ID()}
		h := f.t.Get(a)
		if s := str(in, "prompt"); s != "" {
			patch["prompt"] = capStr(s, maxField)
		}
		if h.Str("title") == "" {
			patch["title"] = capStr(str(in, "description"), 200)
		}
		if h.Str("agent") == "" {
			patch["agent"] = str(in, "agent")
		}
		f.update(a, patch)
		f.update(id, map[string]any{"subagent": a})
	}
}

func (f *fold) toolDone(sid string, d map[string]any, failed bool) {
	id := "c-" + str(d, "id")
	it := f.t.Get(id)
	if it == nil {
		return
	}
	patch := map[string]any{"ended": f.at}
	meta := obj(d, "metadata")
	if failed {
		msg := str(obj(d, "error"), "message")
		// The recorded executed flag can be false even for a local shell
		// result with a verified exit. A bare unexecuted failure is not
		// a completed command. The adapter reports interruptions as errors.
		executed, _ := d["executed"].(bool)
		if exit := meta["exit"]; exit != nil {
			patch["exit"] = num(meta, "exit")
			executed = true
		}
		interrupted, _ := meta["interrupted"].(bool)
		lower := strings.ToLower(msg)
		patch["_process_completed"] = executed && !interrupted && !strings.Contains(lower, "command interrupted") &&
			!strings.Contains(lower, "rejected permission") && !strings.Contains(lower, "permission request denied")
		patch["status"], patch["failed"] = "failed", true
		patch["output"] = map[string]any{"text": capStr(msg, maxOutput)}
	} else {
		var parts []string
		if content, ok := d["content"].([]any); ok {
			for _, c := range content {
				if m, ok := c.(map[string]any); ok && str(m, "type") == "text" {
					parts = append(parts, str(m, "text"))
				}
			}
		}
		out := strings.Join(parts, "\n")
		truncated := len(out) > maxOutput
		if b, _ := meta["truncated"].(bool); b {
			truncated = true
		}
		patch["output"] = map[string]any{"text": capStr(out, maxOutput), "truncated": truncated}
		interrupted, _ := meta["interrupted"].(bool)
		patch["status"], patch["_process_completed"] = "done", !interrupted
		if _, has := meta["exit"]; has {
			exit := num(meta, "exit")
			patch["exit"] = exit
			if exit != 0 {
				patch["failed"], patch["status"] = true, "failed"
			}
		}
	}
	if files, ok := meta["files"].([]any); ok {
		var out []any
		added, removed, created := 0, 0, false
		for _, x := range files {
			m, ok := x.(map[string]any)
			if !ok {
				continue
			}
			st := str(m, "status")
			a, r := num(m, "additions"), num(m, "deletions")
			added, removed = added+a, removed+r
			if st == "added" {
				created = true
			}
			out = append(out, map[string]any{"path": strings.TrimPrefix(str(m, "file"), "/work/"), "status": st,
				"additions": a, "deletions": r, "patch": capStr(str(m, "patch"), maxOutput)})
		}
		if len(out) > 0 {
			patch["files"], patch["lines_added"], patch["lines_removed"] = out, added, removed
			if created {
				patch["created"] = true
			}
		}
	}
	f.update(id, patch)
	if parent, _ := it["parent"].(string); parent != "" {
		f.helperDone(parent, f.t.Get(id))
	}
}

// helperStep notes a helper's new tool call: Steps and Now.
func (f *fold) helperStep(a, line string) {
	h := f.t.Get(a)
	if h == nil || h.Type() != "subagent" {
		return
	}
	now := []any{line}
	if old, ok := h["now"].([]any); ok {
		for _, x := range old {
			if len(now) == 3 {
				break
			}
			now = append(now, x)
		}
	}
	f.update(a, map[string]any{"steps": h.Int("steps") + 1, "now": now})
}

// helperDone counts a helper's finished call into its summary, and turns
// its Now line from "Running …" to "Ran …".
func (f *fold) helperDone(a string, call Item) {
	h := f.t.Get(a)
	if h == nil || h.Type() != "subagent" || call == nil {
		return
	}
	sum := map[string]any{}
	if old, ok := h["summary"].(map[string]any); ok {
		for k, v := range old {
			sum[k] = v
		}
	}
	inc := func(k string, by int) {
		if by == 0 {
			return
		}
		n, _ := sum[k].(float64)
		if i, ok := sum[k].(int); ok {
			n = float64(i)
		}
		sum[k] = int(n) + by
	}
	tool, _ := call["tool"].(map[string]any)
	name, _ := tool["name"].(string)
	switch toolKind(name) {
	case "shell":
		inc("commands", 1)
	case "read":
		inc("reads", 1)
	case "edit":
		inc("edits", 1)
	case "write":
		if b, _ := call["created"].(bool); b {
			inc("created", 1)
		} else {
			inc("edits", 1)
		}
	case "search":
		inc("searches", 1)
	case "subagent":
	default:
		other, _ := sum["other"].(map[string]any)
		o := map[string]any{}
		for k, v := range other {
			o[k] = v
		}
		n, _ := o[name].(int)
		if fl, ok := o[name].(float64); ok {
			n = int(fl)
		}
		o[name] = n + 1
		sum["other"] = o
	}
	inc("lines_added", call.Int("lines_added"))
	inc("lines_removed", call.Int("lines_removed"))
	patch := map[string]any{"summary": sum}
	if now, ok := h["now"].([]any); ok && len(now) > 0 {
		running := "Running " + firstLine(call.Str("title"))
		out := make([]any, len(now))
		copy(out, now)
		for i, x := range out {
			if s, _ := x.(string); s == running {
				out[i] = "Ran " + strings.TrimPrefix(s, "Running ")
				break
			}
		}
		patch["now"] = out
	}
	f.update(a, patch)
}

// ---- background shells ----

func (f *fold) shellCreated(info map[string]any) {
	meta := obj(info, "metadata")
	call := f.t.Get("c-" + str(meta, "callID"))
	if call == nil {
		return
	}
	if b, _ := call["background"].(bool); !b {
		return
	}
	id := "b-" + str(info, "id")
	if f.t.Get(id) != nil {
		return
	}
	parent, _ := call["parent"].(string)
	cmd := str(info, "command")
	f.addItem(Item{"id": id, "type": "background", "kind": "shell", "status": "running", "started": f.at,
		"command": capStr(cmd, maxField), "title": capStr(firstLine(cmd), 300), "can_stop": true,
		"_shell": str(info, "id")}, parent)
}

func (f *fold) shellExited(shell string, exit int, status string) {
	id := "b-" + shell
	if f.t.Get(id) == nil {
		return
	}
	st := "done"
	if exit != 0 || status == "killed" {
		st = "failed"
	}
	f.update(id, map[string]any{"status": st, "exit": exit, "ended": f.at, "can_stop": false})
}

// ---- permissions ----

func (f *fold) permissionAsked(d map[string]any) {
	sid := str(d, "sessionID")
	parent, ok := f.owner(sid)
	if !ok {
		return
	}
	req := str(d, "id")
	action := str(d, "action")
	var resources []string
	if rs, ok := d["resources"].([]any); ok {
		for _, r := range rs {
			if s, ok := r.(string); ok {
				resources = append(resources, s)
			}
		}
	}
	call := f.t.Get("c-" + str(obj(d, "source"), "id"))
	title := permissionTitle(action, resources, call)
	item := Item{"id": "p-" + req, "type": "permission", "status": "waiting", "started": f.at,
		"request": req, "action": action, "title": capStr(title, 300), "_session": sid}
	preview := ""
	if call != nil {
		f.update(call.ID(), map[string]any{"status": "waiting"})
		item["call"] = call.ID()
		if c := call.Str("command"); c != "" {
			item["command"] = c
			preview = c
		}
	}
	if files, ok := obj(d, "metadata")["files"].([]any); ok {
		var out []any
		for _, x := range files {
			if m, ok := x.(map[string]any); ok {
				p := capStr(str(m, "patch"), maxOutput)
				out = append(out, map[string]any{"path": strings.TrimPrefix(str(m, "file"), "/work/"), "status": str(m, "status"),
					"additions": num(m, "additions"), "deletions": num(m, "deletions"), "patch": p})
				preview += "\n" + p
			}
		}
		item["files"] = out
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
	f.sig = append(f.sig, Signal{Kind: "waiting", Prompt: &Prompt{Name: action, Text: text, Request: req, Session: sid}})
}

func permissionTitle(action string, resources []string, call Item) string {
	what := strings.Join(resources, ", ")
	if call != nil && call.Str("title") != "" {
		what = call.Str("title")
	}
	switch action {
	case "edit":
		return "Edit " + what
	case "bash", "shell":
		return "Run " + what
	case "webfetch":
		return "Fetch " + what
	}
	if what == "" {
		return "Allow " + action
	}
	return "Allow " + action + ": " + what
}

func (f *fold) permissionReplied(d map[string]any) {
	id := "p-" + str(d, "requestID")
	it := f.t.Get(id)
	if it == nil {
		return
	}
	reply := str(d, "reply")
	f.update(id, map[string]any{"status": "done", "answer": reply, "ended": f.at})
	if c := it.Str("call"); c != "" && f.t.Get(c) != nil && f.t.Get(c).Str("status") == "waiting" {
		f.update(c, map[string]any{"status": "running", "_permission_rejected": reply == "reject"})
	}
	waiting := false
	for _, x := range f.t.Order {
		if p := f.t.Items[x]; p.Type() == "permission" && p.Str("status") == "waiting" {
			waiting = true
		}
	}
	if !waiting {
		st := f.t.State
		if st.Busy {
			st.Status = "busy"
		} else {
			st.Status = "idle"
		}
		f.setState(st)
		f.sig = append(f.sig, Signal{Kind: "answered"})
	}
}

// ---- state ----

// WaitingActivity is also used when reopening a journal from an older server.
func WaitingActivity(count int) string { return fmt.Sprintf("Waiting for you (%d)", count) }

// refreshState recounts the running helpers and jobs and the activity line.
func (f *fold) refreshState() {
	st := f.t.State
	running, waiting := 0, 0
	activity := ""
	for _, id := range f.t.Order {
		it := f.t.Items[id]
		top := it["parent"] == nil
		switch it.Type() {
		case "subagent", "background":
			if top && it.Str("status") == "running" {
				running++
			}
		case "tool_call":
			if it.Str("status") == "running" && st.Busy {
				if t := it.Str("title"); t != "" {
					activity = activityLine(it)
				}
			}
		case "permission":
			if it.Str("status") == "waiting" {
				waiting++
			}
		}
	}
	if waiting > 0 {
		st.Status = "waiting"
		activity = WaitingActivity(waiting)
	}
	if activity == "" && st.Busy {
		activity = "Working…"
		if n := len(f.t.Order); n > 0 {
			last := f.t.Items[f.t.Order[n-1]]
			if last.Str("status") == "running" {
				switch last.Type() {
				case "thinking":
					activity = "Thinking…"
				case "assistant_text":
					activity = "Writing…"
				}
			}
		}
	}
	if !st.Busy && st.Status != "waiting" {
		activity = ""
	}
	st.Running, st.Activity = running, capStr(activity, 200)
	f.setState(st)
}

func activityLine(it Item) string {
	tool, _ := it["tool"].(map[string]any)
	name, _ := tool["name"].(string)
	title := firstLine(it.Str("title"))
	switch toolKind(name) {
	case "shell":
		return "Running " + title
	case "read":
		return "Reading " + title
	case "edit", "write":
		return "Editing " + title
	case "search":
		return "Searching " + title
	case "web":
		return "Fetching " + title
	case "subagent":
		return "Starting a helper: " + title
	}
	return "Using " + name
}

func (f *fold) setState(st State) {
	if st == f.t.State {
		return
	}
	s := st
	f.add(Op{Op: "state", Session: &s})
}

// ---- small helpers ----

func (f *fold) addItem(it Item, parent string) {
	if parent != "" {
		it["parent"] = parent
	}
	f.add(Op{Op: "add", Item: it})
}

func (f *fold) update(id string, patch map[string]any) {
	f.add(Op{Op: "update", ID: id, Patch: patch})
}

func str(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	s, _ := m[k].(string)
	return s
}

func num(m map[string]any, k string) int {
	if m == nil {
		return 0
	}
	switch v := m[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return 0
}

func obj(m map[string]any, k string) map[string]any {
	if m == nil {
		return nil
	}
	o, _ := m[k].(map[string]any)
	return o
}

func capStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && cut < len(s) && (s[cut]&0xC0) == 0x80 { // don't split a UTF-8 rune
		cut--
	}
	return s[:cut] + "…"
}

// capInput keeps a tool's input readable and small: strings capped.
func capInput(in map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range in {
		switch x := v.(type) {
		case string:
			out[k] = capStr(x, maxField)
		case map[string]any, []any:
			if data, err := json.Marshal(x); err == nil && len(data) <= maxField {
				out[k] = x
			}
		default:
			out[k] = x
		}
	}
	return out
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func tail(s string, lines int) string {
	parts := strings.Split(s, "\n")
	if len(parts) > lines {
		parts = parts[len(parts)-lines:]
	}
	return strings.Join(parts, "\n")
}

func seconds(from, to string) float64 {
	a, err1 := time.Parse(time.RFC3339Nano, from)
	b, err2 := time.Parse(time.RFC3339Nano, to)
	if err1 != nil || err2 != nil {
		return -1
	}
	return b.Sub(a).Round(100 * time.Millisecond).Seconds()
}
