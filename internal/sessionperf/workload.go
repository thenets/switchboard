// Package sessionperf generates a deterministic structured session for the Go
// benchmarks and the iOS performance harness.
package sessionperf

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"switchboard/internal/native"
)

const opsPerTurn = 100

// Profile defines the persisted history before the stream delivers live ops.
type Profile struct {
	Name  string
	Count int
}

// Profiles are ordered from the smallest history to the stress history.
var Profiles = [...]Profile{
	{"small", 300},
	{"representative", 3_000},
	{"large", 15_000},
	{"stress", 50_000},
}

// ReplayDistances returns the common suffix sizes that fit this history,
// including zero missed ops and replay from the start.
func ReplayDistances(count int) []int {
	distances := []int{0, 10, 100, 500, 2_000, 10_000}
	for len(distances) > 0 && distances[len(distances)-1] >= count {
		distances = distances[:len(distances)-1]
	}
	return append(distances, count)
}

// Fixture uses the same snapshot and op payloads as the session HTTP API.
type Fixture struct {
	Snapshot native.Snapshot `json:"snapshot"`
	Initial  native.Snapshot `json:"initial"`
	Ops      []native.Op     `json:"ops"`
	Live     []native.Op     `json:"live"`
	Final    native.Snapshot `json:"final"`
}

// Build makes a snapshot, a reconnect snapshot with up to 2,000 ops missing,
// and one more streaming turn.
func Build(profile Profile) Fixture {
	ops := Operations(profile.Count + opsPerTurn)
	initial := profile.Count - min(2_000, profile.Count*2/3)
	transcript := native.NewTranscript()
	fold := func(ops []native.Op) native.Snapshot {
		for _, op := range ops {
			transcript.Apply(op)
		}
		return native.Snapshot{Seq: transcript.Seq, Items: transcript.List(), State: transcript.State}
	}
	return Fixture{
		Initial:  fold(ops[:initial]),
		Snapshot: fold(ops[initial:profile.Count]),
		Ops:      ops[initial:profile.Count],
		Live:     ops[profile.Count:],
		Final:    fold(ops[profile.Count:]),
	}
}

// Operations returns count consecutive public operations starting at seq 1.
func Operations(count int) []native.Op {
	ops := make([]native.Op, 0, count)
	for turn := 1; len(ops) < count; turn++ {
		ops = appendTurn(ops, turn)
	}
	return ops[:count]
}

// OpenJournal seeds a journal from persisted operations. Writing the JSONL
// directly preserves the flush boundaries between consecutive deltas.
func OpenJournal(path string, ops []native.Op) (*native.Journal, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	buffer := bufio.NewWriterSize(file, 64<<10)
	enc := json.NewEncoder(buffer)
	for _, op := range ops {
		if err := enc.Encode(op); err != nil {
			return nil, errors.Join(fmt.Errorf("write op %d: %w", op.Seq, err), file.Close())
		}
	}
	if err := errors.Join(buffer.Flush(), file.Close()); err != nil {
		return nil, err
	}
	return native.OpenJournal(path)
}

var markdown = [...]string{
	"\n\n### Verification\n\n",
	"The replay starts from the last ",
	"acknowledged sequence and ",
	"preserves the original event order. ",
	"Check `go test ./...` for regressions, ",
	"then reconnect while the command is ",
	"still running.\n",
	"\n- Compare the state and visible items.\n",
	"- Reopen the session and repeat.\n",
	"\n```text\nstate: ready\n```\n",
}

func appendTurn(ops []native.Op, turn int) []native.Op {
	limit := len(ops) + opsPerTurn
	started := time.Date(2025, 3, 10, 12, 0, 0, 0, time.UTC).Add(time.Duration(turn) * time.Minute)
	ended := started.Add(40 * time.Second).Format(time.RFC3339)
	task := fmt.Sprintf("task-%05d", turn)
	emit := func(op native.Op) {
		op.Seq = int64(len(ops) + 1)
		ops = append(ops, op)
	}
	item := func(kind, status string) native.Item {
		return native.Item{
			"id": kind + "-" + task, "type": kind, "task": task,
			"status": status, "started": started.Format(time.RFC3339),
		}
	}
	state := func(status string, running int, activity string) {
		s := &native.State{
			Status: status, Busy: status != "idle", Running: running, Host: "build-mac",
			Activity: activity, Online: true, Harness: "claude", HarnessSession: "perf-session",
		}
		if s.Busy {
			s.Since = started.Format(time.RFC3339)
		}
		emit(native.Op{Op: "state", Session: s})
	}
	add := func(it native.Item) { emit(native.Op{Op: "add", Item: it}) }
	patch := func(it native.Item, p map[string]any) { emit(native.Op{Op: "update", ID: it.ID(), Patch: p}) }
	delta := func(it native.Item, piece string) {
		emit(native.Op{Op: "delta", ID: it.ID(), Field: "text", Append: piece})
	}
	done := func(it native.Item, final map[string]any) {
		whole := make(native.Item, len(it)+len(final)+1)
		for k, v := range it {
			whole[k] = v
		}
		for k, v := range final {
			whole[k] = v
		}
		whole["status"], whole["ended"] = "done", ended
		emit(native.Op{Op: "done", Item: whole})
	}

	user := item("user_message", "done")
	user["text"] = fmt.Sprintf("Review the transcript replay and run the checks for change %d.", turn)
	user["origin"] = "luiz"
	add(user)
	state("busy", 0, "Thinking")
	thinking := item("thinking", "running")
	thinking["text"] = ""
	add(thinking)
	var thoughts strings.Builder
	for i := 0; i < 16; i++ {
		piece := markdown[(turn+i)%len(markdown)]
		thoughts.WriteString(piece)
		delta(thinking, piece)
	}
	done(thinking, native.Item{"text": thoughts.String(), "tokens": 98, "duration": 3})

	command := fmt.Sprintf("go test ./internal/server -run Replay -count=1 # turn %d", turn)
	tool := item("tool_call", "running")
	tool["tool"] = native.Item{"name": "Bash", "kind": "shell", "title": command}
	tool["verb"], tool["title"], tool["command"] = "Ran", command, command
	tool["input"] = native.Item{"command": command}
	add(tool)
	helper := item("subagent", "running")
	helper["agent"], helper["title"] = "explore", "Review replay tests"
	helper["prompt"] = "Inspect the replay tests and summarize uncovered cases."
	add(helper)
	state("busy", 1, "Running Go replay tests")
	childTool := item("tool_call", "running")
	childTool["id"], childTool["parent"] = "read-"+task, helper.ID()
	childTool["tool"] = native.Item{"name": "Read", "kind": "read", "title": "internal/server/structured_test.go"}
	childTool["verb"], childTool["title"] = "Read", "internal/server/structured_test.go"
	add(childTool)
	nested := item("subagent", "running")
	nested["id"], nested["parent"] = "nested-"+task, helper.ID()
	nested["agent"], nested["title"], nested["prompt"] = "explore", "Check session state", "Trace live state updates."
	add(nested)
	state("busy", 2, "Checking the stream cursor")
	childText := item("assistant_text", "running")
	childText["id"], childText["parent"], childText["text"] = "child-text-"+task, nested.ID(), ""
	add(childText)

	var child strings.Builder
	for i := 0; i < 14; i++ {
		piece := markdown[(turn+i)%len(markdown)]
		child.WriteString(piece)
		delta(childText, piece)
		if i%4 == 0 {
			patch(helper, native.Item{"steps": i + 1, "now": []string{"Reading the tests", "Tracing reconnect"}})
		}
	}
	done(childText, native.Item{"text": child.String(), "final": true})
	done(nested, native.Item{"result": "State changes are sequenced with the transcript.", "steps": 1})
	state("busy", 1, "Reading test output")
	done(childTool, native.Item{"output": native.Item{"text": "func TestStreamReplay(t *testing.T) {\n\t// Reconnect after a committed op.\n}\n"}})
	done(helper, native.Item{"result": "Replay preserves ordering and state across reconnects.", "steps": 15, "summary": native.Item{"reads": 1}})
	message := item("subagent_message", "done")
	message["subagent"], message["text"] = helper.ID(), "The replay tests cover the sequence boundary."
	add(message)

	outputLines := 8
	if turn%10 == 1 {
		outputLines = 384
	}
	var output strings.Builder
	for line := 0; line < outputLines; line++ {
		fmt.Fprintf(&output, "--- PASS: TestSessionReplay/turn_%05d_case_%03d (0.00s)\n", turn, line)
	}
	done(tool, native.Item{"output": native.Item{"text": output.String(), "truncated": false}, "exit": 0, "failed": false})
	state("busy", 0, "Summarizing the changes")

	assistant := item("assistant_text", "running")
	assistant["text"] = ""
	add(assistant)
	var answer strings.Builder
	for i := 0; len(ops) < limit-3; i++ {
		piece := markdown[(turn+i)%len(markdown)]
		if i == 0 {
			piece = fmt.Sprintf("Verification report for turn %d.\n", turn)
		}
		answer.WriteString(piece)
		delta(assistant, piece)
	}
	done(assistant, native.Item{"text": answer.String(), "final": true})
	result := item("turn", "done")
	result["ended"], result["outcome"], result["duration"] = ended, "done", 40
	result["usage"] = native.Item{"input": 2795, "output": 536}
	add(result)
	state("idle", 0, "")
	return ops
}
