package native

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The fixture is a real run of opencode 2.5.1 in switchboard-opencode
// (free model big-pickle) through sb-relay, recorded 2026-12-12: a read, a
// shell command, an edit behind an "ask" permission (approved once), then a
// background shell, a subagent, a failing command, and an interrupted
// `sleep 40`.
func fixture(t *testing.T) [][]byte {
	t.Helper()
	f, err := os.Open("testdata/opencode-session.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines [][]byte
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		lines = append(lines, append([]byte(nil), sc.Bytes()...))
	}
	return lines
}

// foldAll folds lines into a fresh journal, flushing every `every` lines
// (as the server does, a batch at a time), and returns it and the signals.
func foldAll(t *testing.T, path string, lines [][]byte, every int) (*Journal, []Signal) {
	t.Helper()
	j, err := OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	oc := &OpenCode{}
	var sigs []Signal
	tr := j.Lock()
	for i, l := range lines {
		sigs = append(sigs, oc.Fold(tr, j.Add, l)...)
		if every > 0 && (i+1)%every == 0 {
			if err := j.Flush(int64(i + 1)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := j.Flush(int64(len(lines))); err != nil {
		t.Fatal(err)
	}
	j.Unlock()
	return j, sigs
}

func byID(items []Item) map[string]Item {
	m := map[string]Item{}
	for _, it := range items {
		m[it.ID()] = it
	}
	return m
}

func ofType(items []Item, typ string) []Item {
	var out []Item
	for _, it := range items {
		if it.Type() == typ {
			out = append(out, it)
		}
	}
	return out
}

func TestOpenCodeFixtureSignals(t *testing.T) {
	_, sigs := foldAll(t, filepath.Join(t.TempDir(), "items.jsonl"), fixture(t), 0)
	var kinds []string
	for _, s := range sigs {
		kinds = append(kinds, s.Kind)
	}
	want := []string{"ready", "busy", "waiting", "answered", "idle", "busy", "idle", "busy", "idle", "busy", "idle", "busy", "idle"}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("signals %v, want %v", kinds, want)
	}
	if sigs[0].Session != "ses_d960d69c8ffeoHHO3EewMYrHo7" || sigs[0].Version != "2.5.1" {
		t.Errorf("ready: %+v", sigs[0])
	}
	p := sigs[2].Prompt
	if p == nil || p.Name != "edit" || p.Request != "per_269f2ecad0010tmSB534HXhETW" ||
		!strings.HasPrefix(p.Text, "Edit notes.txt") || !strings.Contains(p.Text, "-beta\n+BETA") {
		t.Errorf("permission prompt: %+v", p)
	}
	if sigs[4].Outcome != "done" || sigs[4].Final != "`notes.txt` has 2 lines, and `beta` is now `BETA`." {
		t.Errorf("first turn's end: %+v", sigs[4])
	}
	if last := sigs[len(sigs)-1]; last.Outcome != "interrupted" {
		t.Errorf("last turn: %+v", last)
	}
}

func TestOpenCodeFixtureItems(t *testing.T) {
	j, _ := foldAll(t, filepath.Join(t.TempDir(), "items.jsonl"), fixture(t), 0)
	snap := j.Snapshot(0)
	items := snap.Items
	m := byID(items)

	if got := len(ofType(items, "user_message")); got != 3 {
		t.Errorf("%d user messages, want 3", got)
	}
	// A bash command with its output and exit.
	wc := m["c-call_32875ed46bb34b6cbad67266"]
	if wc.Str("command") != "wc -l notes.txt" || wc.Str("status") != "done" || wc.Int("exit") != 0 {
		t.Errorf("wc call: %v", wc)
	}
	if out, _ := wc["output"].(map[string]any); out["text"] != "2 notes.txt\n" {
		t.Errorf("wc output: %v", wc["output"])
	}
	// The edit: its diff, counted.
	edit := m["c-call_7be5edace1374f9c9a642a08"]
	files, _ := edit["files"].([]any)
	if len(files) != 1 || edit.Int("lines_added") != 1 || edit.Int("lines_removed") != 1 || edit.Str("title") != "notes.txt" {
		t.Fatalf("edit call: %v", edit)
	}
	if f0 := files[0].(map[string]any); !strings.Contains(f0["patch"].(string), "-beta\n+BETA") || f0["path"] != "notes.txt" {
		t.Errorf("edit diff: %v", f0)
	}
	// The permission, answered once.
	perm := m["p-per_269f2ecad0010tmSB534HXhETW"]
	if perm.Str("status") != "done" || perm.Str("answer") != "once" || perm.Str("title") != "Edit notes.txt" || perm.Str("call") != edit.ID() {
		t.Errorf("permission: %v", perm)
	}
	if _, private := perm["_session"]; private {
		t.Error("a private field reached the snapshot")
	}
	// A failed command (exit 1).
	cat := m["c-call_0e66b4aaa0e445f38818fe85"]
	if cat.Str("status") != "failed" || cat["failed"] != true || cat.Int("exit") != 1 {
		t.Errorf("failing call: %v", cat)
	}
	// The background job, with its output from the result opencode sent.
	bg := m["b-sh_269f3b37f001387emrcR0nT38K"]
	if bg.Type() != "background" || bg.Str("status") != "done" || bg.Str("output_tail") != "tick 1\ntick 2\ntick 3" {
		t.Errorf("background: %v", bg)
	}
	// The helper: prompt, steps, its own call nested, its result, its message.
	a := m["a-ses_d960c461fffenmMKXYLzeyFI6N"]
	if a.Type() != "subagent" || a.Str("status") != "done" || a.Str("agent") != "general" ||
		a.Int("steps") != 1 || !strings.Contains(a.Str("prompt"), "wc -c notes.txt") || !strings.Contains(a.Str("result"), "11") {
		t.Errorf("helper: %v", a)
	}
	if now, _ := a["now"].([]any); len(now) != 1 || now[0] != "Ran wc -c notes.txt" {
		t.Errorf("helper's Now: %v", a["now"])
	}
	if sum, _ := a["summary"].(map[string]any); toInt(sum["commands"]) != 1 {
		t.Errorf("helper's summary: %v", a["summary"])
	}
	if inner := m["c-call_b520eeb71c624fa6b4ebbd77"]; inner["parent"] != a.ID() {
		t.Errorf("helper's call not nested: %v", inner)
	}
	msgs := ofType(items, "subagent_message")
	if len(msgs) != 1 || msgs[0].Str("subagent") != a.ID() {
		t.Errorf("helper messages: %v", msgs)
	}
	// Turns the agent started itself are labelled.
	notices := ofType(items, "notice")
	if len(notices) != 2 || !strings.HasPrefix(notices[1].Str("text"), "After *for i in 1 2 3") {
		t.Errorf("notices: %v", notices)
	}
	// The interrupted call and turn.
	sleep := m["c-call_2e0a07b080f74bfea7c42fbb"]
	if sleep.Str("status") != "failed" {
		t.Errorf("interrupted call: %v", sleep)
	}
	turns := ofType(items, "turn")
	if len(turns) != 5 || turns[4].Str("outcome") != "interrupted" {
		t.Errorf("turns: %v", turns)
	}
	// The session at the end: idle, nothing running.
	if snap.State.Busy || snap.State.Status != "idle" || snap.State.Running != 0 || snap.State.HarnessSession == "" {
		t.Errorf("state: %+v", snap.State)
	}
	// Nothing is left running after the last turn.
	for _, it := range items {
		if s := it.Str("status"); s == "running" || s == "waiting" {
			t.Errorf("still %s: %v", s, it)
		}
	}
}

func toInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case float64:
		return int(x)
	}
	return 0
}

// The server can stop between any two batches: reopening the journal and
// folding on from its raw offset ends in the same transcript.
func TestOpenCodeJournalSurvivesRestart(t *testing.T) {
	lines := fixture(t)
	whole, _ := foldAll(t, filepath.Join(t.TempDir(), "items.jsonl"), lines, 7)
	want := whole.Snapshot(0)

	for _, cut := range []int{1, 20, 61, 100, 150} {
		path := filepath.Join(t.TempDir(), "items.jsonl")
		j1, _ := foldAll(t, path, lines[:cut], 7)
		if j1.Snapshot(0).Seq == 0 {
			t.Fatalf("cut %d: nothing stored", cut)
		}
		j2, err := OpenJournal(path)
		if err != nil {
			t.Fatal(err)
		}
		tr := j2.Lock()
		if tr.RawOff != int64(cut) {
			t.Fatalf("cut %d: raw offset %d after reopening", cut, tr.RawOff)
		}
		oc := &OpenCode{}
		for i := int(tr.RawOff); i < len(lines); i++ {
			oc.Fold(tr, j2.Add, lines[i])
		}
		_ = j2.Flush(int64(len(lines)))
		j2.Unlock()
		got := j2.Snapshot(0)
		a, _ := json.Marshal(got.Items)
		b, _ := json.Marshal(want.Items)
		if string(a) != string(b) {
			t.Errorf("cut %d: the transcript differs after a restart", cut)
		}
	}
}

// A torn last line (the server died mid-write) is dropped on reopen.
func TestJournalDropsATornLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.jsonl")
	j, _ := OpenJournal(path)
	j.Lock()
	j.Add(Op{Op: "add", Item: Item{"id": "i1", "type": "assistant_text", "text": "hi"}})
	_ = j.Flush(10)
	j.Unlock()
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString(`{"seq":2,"op":"add","item":{"id":"i2"`)
	f.Close()
	j2, err := OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	s := j2.Snapshot(0)
	if len(s.Items) != 1 || s.Seq != 1 {
		t.Fatalf("snapshot after a torn line: %+v", s)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "i2") {
		t.Error("the torn line was kept")
	}
}

// Deltas in one batch are stored and sent as one op; a stream reader
// that knows seq N gets everything after it, then the live ops.
func TestJournalCoalescesDeltasAndStreams(t *testing.T) {
	j, _ := OpenJournal(filepath.Join(t.TempDir(), "items.jsonl"))
	j.Lock()
	j.Add(Op{Op: "add", Item: Item{"id": "x1", "type": "assistant_text", "text": ""}})
	for _, s := range []string{"Chan", "ged ", "line 2"} {
		j.Add(Op{Op: "delta", ID: "x1", Field: "text", Append: s})
	}
	_ = j.Flush(3)
	j.Unlock()
	past, live, cancel, ok := j.Since(0)
	defer cancel()
	if !ok || len(past) != 2 || past[1].Op != "delta" || past[1].Append != "Changed line 2" {
		t.Fatalf("ops: %+v", past)
	}
	j.Lock()
	j.Add(Op{Op: "update", ID: "x1", Patch: map[string]any{"status": "done", "_private": 1}})
	_ = j.Flush(4)
	j.Unlock()
	op := <-live
	if op.Op != "update" || op.Patch["status"] != "done" || op.Patch["_private"] != nil {
		t.Errorf("live op: %+v", op)
	}
	if _, _, _, ok := j.Since(99); ok {
		t.Error("a seq ahead of the journal was accepted")
	}
}

// A message the server delivered comes back as Switchboard's (with the
// task's own text and origin); one typed in the terminal says so.
func TestOpenCodeMatchesDeliveries(t *testing.T) {
	lines := fixture(t)
	j, _ := OpenJournal(filepath.Join(t.TempDir(), "items.jsonl"))
	oc := &OpenCode{Pending: []Sent{{Text: "Run the shell command `wc -l notes.txt`, then use your edit tool to change beta to BETA in notes.txt. Reply with one short sentence.",
		Show: "change beta to BETA", Task: "t-1", Origin: "luiz"}}}
	tr := j.Lock()
	for _, l := range lines {
		oc.Fold(tr, j.Add, l)
	}
	_ = j.Flush(int64(len(lines)))
	j.Unlock()
	users := ofType(j.Snapshot(0).Items, "user_message")
	if users[0].Str("origin") != "luiz" || users[0].Str("text") != "change beta to BETA" || users[0].Str("task") != "t-1" {
		t.Errorf("delivered message: %v", users[0])
	}
	if users[1].Str("origin") != "terminal" {
		t.Errorf("typed message: %v", users[1])
	}
	if len(oc.Pending) != 0 {
		t.Error("the delivery was not consumed")
	}
}

// The floating card's snapshot: the last top-level items only.
func TestSnapshotTail(t *testing.T) {
	j, _ := foldAll(t, filepath.Join(t.TempDir(), "items.jsonl"), fixture(t), 0)
	s := j.Snapshot(3)
	if len(s.Items) != 3 {
		t.Fatalf("%d items", len(s.Items))
	}
	for _, it := range s.Items {
		if it["parent"] != nil {
			t.Errorf("a nested item in the tail: %v", it)
		}
	}
	if s.Items[2].Type() != "turn" {
		t.Errorf("last: %v", s.Items[2])
	}
}

// Strict parsing: junk lines and unknown sessions change nothing.
func TestOpenCodeIgnoresJunk(t *testing.T) {
	j, _ := OpenJournal(filepath.Join(t.TempDir(), "items.jsonl"))
	oc := &OpenCode{}
	tr := j.Lock()
	defer j.Unlock()
	for _, l := range []string{
		`not json`,
		`{"kind":"event","event":{"type":"session.text.started","data":{"sessionID":"ses_other","assistantMessageID":"m","ordinal":0}}}`,
		`{"kind":"event","event":"nope"}`,
		`{"kind":"event","event":{"type":"session.tool.called","data":{"sessionID":"ses_other","id":"c","input":{"command":"rm -rf /"}}}}`,
	} {
		if sig := oc.Fold(tr, j.Add, []byte(l)); len(sig) != 0 {
			t.Errorf("%s: signals %v", l, sig)
		}
	}
	if len(tr.Items) != 0 {
		t.Errorf("items from junk: %v", tr.Items)
	}
}
