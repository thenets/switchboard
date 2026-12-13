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

// The Claude fixtures are real runs of Claude Code 2.1.346 in stream-json
// mode (docs/native-sessions.md §2.1, recorded 2026-12-12 on Haiku), put
// in the relay's raw.jsonl shape: the relay's ready line, its replies to
// prompt and permission commands, and Claude's own lines as events. Paths
// were rewritten to /work, and account, plugin and skill lists, thinking
// signatures and input_json deltas taken out; they hold no secret.
//
//	claude-approvals:  an edit behind an approval (allowed once), then a
//	                   command behind an approval, a read, and a reply.
//	claude-background: a background command, a helper (subagent) and the
//	                   turns Claude starts itself when they finish.
func claudeFixture(t *testing.T, name string) [][]byte {
	t.Helper()
	f, err := os.Open("testdata/" + name + ".jsonl")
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

func foldWith(t *testing.T, ad Adapter, path string, lines [][]byte, every int) (*Journal, []Signal) {
	t.Helper()
	j, err := OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	var sigs []Signal
	tr := j.Lock()
	for i, l := range lines {
		sigs = append(sigs, ad.Fold(tr, j.Add, l)...)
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

func kinds(sigs []Signal) []string {
	var out []string
	for _, s := range sigs {
		out = append(out, s.Kind)
	}
	return out
}

func TestClaudeApprovalsSignals(t *testing.T) {
	ad := &Claude{}
	ad.Sent(Sent{Text: "[voice] change beta", Show: "change beta to BETA", Task: "t-1", Origin: "luiz"})
	_, sigs := foldWith(t, ad, filepath.Join(t.TempDir(), "items.jsonl"), claudeFixture(t, "claude-approvals"), 0)
	want := []string{"ready", "busy", "waiting", "answered", "idle", "busy", "waiting", "answered", "idle"}
	if got := kinds(sigs); !reflect.DeepEqual(got, want) {
		t.Fatalf("signals %v, want %v", got, want)
	}
	if sigs[0].Session != "1f322c8f-7746-4b72-a004-dde8903bbadf" || sigs[0].Version != "2.1.346" {
		t.Errorf("ready: %+v", sigs[0])
	}
	// The same approval opencode gives: the action, the request and the diff.
	p := sigs[2].Prompt
	if p == nil || p.Name != "edit" || p.Request != "8c40f2f2-28b7-4f2f-a3c2-35c64191792a" ||
		!strings.HasPrefix(p.Text, "Edit notes.txt") || !strings.Contains(p.Text, "-beta\n+BETA") {
		t.Errorf("edit approval: %+v", p)
	}
	if p := sigs[6].Prompt; p == nil || p.Name != "bash" || !strings.HasPrefix(p.Text, "Run for i in 1 2 3") {
		t.Errorf("command approval: %+v", p)
	}
	if sigs[4].Outcome != "done" || sigs[4].Final != `I changed "beta" to "BETA" in notes.txt.` {
		t.Errorf("first turn's end: %+v", sigs[4])
	}
}

func TestClaudeApprovalsItems(t *testing.T) {
	ad := &Claude{}
	ad.Sent(Sent{Text: "x", Show: "change beta to BETA", Task: "t-1", Origin: "main"})
	j, _ := foldWith(t, ad, filepath.Join(t.TempDir(), "items.jsonl"), claudeFixture(t, "claude-approvals"), 0)
	snap := j.Snapshot(0)
	items, m := snap.Items, byID(snap.Items)

	users := ofType(items, "user_message")
	if len(users) != 2 || users[0].Str("text") != "change beta to BETA" || users[0].Str("origin") != "main" ||
		users[0].Str("task") != "t-1" || users[1].Str("origin") != "terminal" {
		t.Errorf("user messages: %v", users)
	}
	// The edit: a tool call with its diff, and the approval that held it.
	edit := m["c-toolu_01UGfmzJxQkUvkEZfyh85ath"]
	if edit.Str("status") != "done" || edit.Str("title") != "notes.txt" || edit.Int("lines_added") != 1 || edit.Int("lines_removed") != 1 {
		t.Errorf("edit call: %v", edit)
	}
	files, _ := edit["files"].([]any)
	if len(files) != 1 || !strings.Contains(files[0].(map[string]any)["patch"].(string), "-beta\n+BETA") {
		t.Errorf("edit files: %v", edit["files"])
	}
	perm := m["p-8c40f2f2-28b7-4f2f-a3c2-35c64191792a"]
	if perm.Str("status") != "done" || perm.Str("answer") != "once" || perm.Str("action") != "edit" ||
		perm.Str("call") != "c-toolu_01UGfmzJxQkUvkEZfyh85ath" {
		t.Errorf("edit approval item: %v", perm)
	}
	// The command: its output and exit 0.
	var shell Item
	for _, it := range ofType(items, "tool_call") {
		if strings.HasPrefix(it.Str("command"), "for i in 1 2 3") {
			shell = it
		}
	}
	if shell == nil || shell.Int("exit") != 0 || shell.Str("status") != "done" {
		t.Fatalf("shell call: %v", shell)
	}
	if out, _ := shell["output"].(map[string]any); out["text"] != "tick 1\ntick 2\ntick 3" {
		t.Errorf("shell output: %v", shell["output"])
	}
	// Two turns, both done; texts final, nothing left running.
	turns := ofType(items, "turn")
	if len(turns) != 2 || turns[0].Str("outcome") != "done" || turns[1].Str("outcome") != "done" {
		t.Errorf("turns: %v", turns)
	}
	for _, it := range items {
		if st := it.Str("status"); st == "running" || st == "waiting" {
			t.Errorf("left %s: %v", st, it)
		}
		for k := range it {
			if strings.HasPrefix(k, "_") {
				t.Errorf("private field %s reached the app: %v", k, it.ID())
			}
		}
	}
	if snap.State.Busy || snap.State.Status != "idle" || snap.State.Harness != "claude" {
		t.Errorf("state: %+v", snap.State)
	}
}

func TestClaudeBackgroundAndHelper(t *testing.T) {
	j, sigs := foldWith(t, &Claude{}, filepath.Join(t.TempDir(), "items.jsonl"), claudeFixture(t, "claude-background"), 0)
	// One turn of Luiz's, then the two Claude starts itself (after the
	// helper and after the job): both end idle, with no task of ours.
	var idles int
	for _, s := range sigs {
		if s.Kind == "idle" {
			idles++
		}
	}
	if idles != 3 {
		t.Errorf("%d turn ends, want 3: %v", idles, kinds(sigs))
	}
	snap := j.Snapshot(0)
	m := byID(snap.Items)
	job := m["b-b1b1qsqc5"]
	if job.Str("status") != "done" || job.Int("exit") != 0 || !strings.HasPrefix(job.Str("command"), "for i in 1 2 3 4") ||
		!strings.Contains(job.Str("output_tail"), "completed (exit code 0)") {
		t.Errorf("background job: %v", job)
	}
	helper := m["a-toolu_01A34joW6TMg2jV8YSrxsUwg"]
	if helper.Str("status") != "done" || helper.Str("agent") != "general-purpose" || helper.Str("title") != "Count lines in notes.txt" ||
		!strings.Contains(helper.Str("result"), "**2**") || helper.Int("steps") < 1 {
		t.Errorf("helper: %v", helper)
	}
	// The helper's own command is nested under it.
	var nested bool
	for _, it := range snap.Items {
		if it.Type() == "tool_call" && it["parent"] == "a-toolu_01A34joW6TMg2jV8YSrxsUwg" && strings.Contains(it.Str("command"), "wc -l notes.txt") {
			nested = it.Str("status") == "done"
		}
	}
	if !nested {
		t.Error("the helper's wc call is not nested under it, or not done")
	}
	if len(ofType(snap.Items, "subagent_message")) != 1 {
		t.Error("want the helper's report as one subagent_message")
	}
	if snap.State.Running != 0 || snap.State.Busy {
		t.Errorf("state after everything ended: %+v", snap.State)
	}
}

// A restart mid-stream: the journal is reopened, a fresh adapter goes on
// from the saved offset, and the items come out as in one pass.
func TestClaudeRestartResumes(t *testing.T) {
	lines := claudeFixture(t, "claude-approvals")
	once, _ := foldWith(t, &Claude{}, filepath.Join(t.TempDir(), "items.jsonl"), lines, 0)
	for _, cut := range []int{5, 12, 30, 47, 60} {
		path := filepath.Join(t.TempDir(), "items.jsonl")
		foldWith(t, &Claude{}, path, lines[:cut], 7)
		j, err := OpenJournal(path)
		if err != nil {
			t.Fatal(err)
		}
		ad := &Claude{}
		tr := j.Lock()
		for _, l := range lines[tr.RawOff:] {
			ad.Fold(tr, j.Add, l)
		}
		if err := j.Flush(int64(len(lines))); err != nil {
			t.Fatal(err)
		}
		j.Unlock()
		a, b := once.Snapshot(0), j.Snapshot(0)
		if len(a.Items) != len(b.Items) {
			t.Errorf("cut %d: %d items, want %d", cut, len(b.Items), len(a.Items))
			continue
		}
		for i := range a.Items {
			x, y := a.Items[i], b.Items[i]
			delete(x, "started")
			delete(x, "ended")
			delete(x, "duration")
			delete(y, "started")
			delete(y, "ended")
			delete(y, "duration")
			xj, _ := json.Marshal(normalizeItem(x))
			yj, _ := json.Marshal(normalizeItem(y))
			if string(xj) != string(yj) {
				t.Errorf("cut %d: item %s differs:\n%v\n%v", cut, x.ID(), x, y)
			}
		}
	}
}

// normalizeItem drops what depends on the time a line was folded.
func normalizeItem(it Item) Item {
	out := Item{}
	for k, v := range it {
		if k == "user_message" {
			continue
		}
		out[k] = v
	}
	if out.Type() == "user_message" {
		delete(out, "origin") // a delivery's origin is in memory only
		delete(out, "task")
		delete(out, "text")
	}
	return out
}

// Not signed in: Claude answers the first message with an error result.
// The turn fails with Claude's own words, so the page and the task say why.
func TestClaudeNotSignedInTurnFails(t *testing.T) {
	lines := [][]byte{
		[]byte(`{"n":1,"kind":"ready","session":"s-1","version":"2.1.346"}`),
		[]byte(`{"n":2,"kind":"reply","id":"t-1","op":"prompt","ok":true}`),
		[]byte(`{"n":3,"kind":"event","event":{"type":"result","subtype":"success","is_error":true,"result":"Not logged in · Please run /login","uuid":"u-1","duration_ms":120}}`),
	}
	j, sigs := foldWith(t, &Claude{}, filepath.Join(t.TempDir(), "items.jsonl"), lines, 0)
	if got := kinds(sigs); !reflect.DeepEqual(got, []string{"ready", "busy", "idle"}) {
		t.Fatalf("signals %v", got)
	}
	if sigs[2].Outcome != "failed" || sigs[2].Final != "" {
		t.Errorf("turn end: %+v", sigs[2])
	}
	errs := ofType(j.Snapshot(0).Items, "error")
	if len(errs) != 1 || errs[0].Str("text") != "Not logged in · Please run /login" {
		t.Errorf("error item: %v", errs)
	}
}

// An interrupt the relay passed on ends the turn as interrupted.
func TestClaudeInterrupt(t *testing.T) {
	lines := [][]byte{
		[]byte(`{"n":1,"kind":"ready","session":"s-1","version":"2.1.346"}`),
		[]byte(`{"n":2,"kind":"reply","id":"t-1","op":"prompt","ok":true}`),
		[]byte(`{"n":3,"kind":"reply","id":"c-1","op":"interrupt","ok":true}`),
		[]byte(`{"n":4,"kind":"event","event":{"type":"result","subtype":"error_during_execution","is_error":true,"uuid":"u-2"}}`),
	}
	_, sigs := foldWith(t, &Claude{}, filepath.Join(t.TempDir(), "items.jsonl"), lines, 0)
	if last := sigs[len(sigs)-1]; last.Kind != "idle" || last.Outcome != "interrupted" {
		t.Errorf("want an interrupted turn, got %+v", last)
	}
}

// Junk and torn lines are skipped; a huge text is capped.
func TestClaudeJunk(t *testing.T) {
	big := strings.Repeat("a", maxText+10)
	lines := [][]byte{
		[]byte(`not json`),
		[]byte(`{"n":1,"kind":"event","event":"nope"}`),
		[]byte(`{"n":2,"kind":"event","event":{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"` + big + `"}]}}}`),
		[]byte(`{"n":3,"kind":"event","event":{"type":"control_request","request_id":"r","request":{"subtype":"interrupt"}}}`),
	}
	j, _ := foldWith(t, &Claude{}, filepath.Join(t.TempDir(), "items.jsonl"), lines, 0)
	texts := ofType(j.Snapshot(0).Items, "assistant_text")
	if len(texts) != 1 || len(texts[0].Str("text")) > maxText+4 {
		t.Errorf("texts: %d", len(texts))
	}
}
