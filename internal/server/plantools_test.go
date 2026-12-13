package server

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// boxedPlan is a channel "ops" whose agent runs in a container (it has an
// outbox), with a plan, and its session working on the plan's message.
func boxedPlan(t *testing.T, specs ...StepSpec) (*Server, *fakeHost, Plan, Session) {
	t.Helper()
	h := newFakeHost()
	s := newChannelServer(t, h)
	if _, err := s.CreateChannel("ops", t.TempDir(), "", "boxed", luiz); err != nil {
		t.Fatal(err)
	}
	p, err := s.CreatePlan(PlanSpec{Channel: "ops", Title: "Nightly", Steps: specs}, luiz)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendPlanMessage(p.ID, "let's plan the nightly backup", false, false, luiz); err != nil {
		t.Fatal(err)
	}
	tick(s)
	sess := channelSession(t, s, "ops")
	h.set(sess.Terminal, "> ")
	tick(s)
	return s, h, p, sess
}

// tool runs the container's switchboard command against the session's
// outbox while the server ticks, as it would in the container.
func tool(t *testing.T, s *Server, sess Session, args ...string) (string, error) {
	t.Helper()
	script, _ := filepath.Abs(filepath.Join("..", "..", "containers", "claude", "switchboard"))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(), "SWITCHBOARD_OUTBOX="+filepath.Join(sess.Outbox, "outbox.jsonl"))
	var wg sync.WaitGroup
	done := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			case <-time.After(50 * time.Millisecond):
				s.mu.Lock()
				if x, err := s.findLocked(sess.ID); err == nil {
					s.readOutboxLocked(x)
				}
				s.mu.Unlock()
			}
		}
	}()
	out, err := cmd.CombinedOutput()
	close(done)
	wg.Wait()
	return strings.TrimSpace(string(out)), err
}

func TestTheChannelBuildsThePlanWithItsTools(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	s, h, p, sess := boxedPlan(t)
	// The planning message carried the plan and the tools.
	last := h.pasted[len(h.pasted)-1]
	for _, want := range []string{"[task " + p.ID, "planning", "(no steps yet)", "switchboard plan edit add", "let's plan the nightly backup"} {
		if !strings.Contains(last, want) {
			t.Fatalf("planning message lacks %q:\n%s", want, last)
		}
	}
	if out, err := tool(t, s, sess, "plan", "edit", "add", "back up the database", "--why", "Luiz asked for it"); err != nil || !strings.Contains(out, "added step s1") {
		t.Fatalf("add: %v %s", err, out)
	}
	if out, err := tool(t, s, sess, "plan", "edit", "add", "deploy", "--needs-approval", "--depends-on", "s1"); err == nil {
		t.Fatalf("an edit without a reason: %s", out)
	}
	tool(t, s, sess, "plan", "edit", "add", "deploy", "--needs-approval", "--depends-on", "s1", "--why", "it goes live")
	if out, err := tool(t, s, sess, "plan", "edit", "trigger", "every", "6h", "--why", "he said four times a day"); err != nil {
		t.Fatalf("trigger: %v %s", err, out)
	}
	out, err := tool(t, s, sess, "plan")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Nightly"`, "every 6h0m0s", "s1 back up the database", "s2 deploy", "needs Luiz's approval", "after s1", "by the channel: it goes live", "Recent changes:"} {
		if !strings.Contains(out, want) {
			t.Errorf("plan read lacks %q:\n%s", want, out)
		}
	}
	got, _ := s.GetPlan(p.ID)
	if len(got.Steps) != 2 || got.Steps[1].Author != AuthorChannel || !got.Steps[1].NeedsApproval || got.Trigger.Every != "6h0m0s" {
		t.Fatalf("plan %+v", got)
	}
	// Its tools are for its own channel's tasks only.
	s.CreateChannel("other", t.TempDir(), "", "fake", luiz)
	q, _ := s.CreatePlan(PlanSpec{Channel: "other", Title: "x", Steps: []StepSpec{{Text: "y"}}}, luiz)
	if out, err := tool(t, s, sess, "plan", "--task", q.ID); err == nil {
		t.Fatalf("read another channel's task: %s", out)
	}
}

func TestStepToolsLocksNotesAndRedo(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	s, h, p, sess := boxedPlan(t, StepSpec{Text: "write the report"}, StepSpec{Text: "send it"})
	// Luiz says go: the channel starts the run.
	if out, err := tool(t, s, sess, "step", "start"); err != nil || !strings.Contains(out, "Started run 1") {
		t.Fatalf("start: %v %s", err, out)
	}
	s.Speak(sess.ID, "starting it")
	tick(s)
	tick(s)
	first := h.pasted[len(h.pasted)-1]
	if !strings.Contains(first, "step s1 (1 of 2)") || !strings.Contains(first, "switchboard step done") {
		t.Fatalf("step message %q", first)
	}
	// Luiz changes the step in progress: a note, read mid-step; the
	// channel redoes the step.
	text := "write the report, in Portuguese"
	if _, err := s.EditPlan(p.ID, PlanEdit{Op: RevEdit, Step: "s1", Text: &text}, luiz); err != nil {
		t.Fatal(err)
	}
	out, err := tool(t, s, sess, "notes")
	if err != nil || !strings.Contains(out, "in Portuguese") || !strings.Contains(out, "while step s1 was in progress") {
		t.Fatalf("notes: %v %s", err, out)
	}
	if out, _ := tool(t, s, sess, "notes"); out != "No new notes." {
		t.Fatalf("notes twice: %s", out)
	}
	if out, err := tool(t, s, sess, "step", "redo", "s1", "--why", "the language changed"); err != nil {
		t.Fatalf("redo: %v %s", err, out)
	}
	s.Speak(sess.ID, "wrote it in English")
	tick(s)
	tick(s)
	if again := h.pasted[len(h.pasted)-1]; !strings.Contains(again, "step s1") || !strings.Contains(again, "in Portuguese") {
		t.Fatalf("redo message %q", again)
	}
	if out, err := tool(t, s, sess, "step", "done", "s1", "--result", "report in Portuguese"); err != nil {
		t.Fatalf("done: %v %s", err, out)
	}
	s.Speak(sess.ID, "done")
	tick(s)
	tick(s)
	r := runState(t, s, p.ID)
	if r.Steps[0].State != RSDone || r.Steps[0].Redos != 1 || r.Steps[0].Result != "report in Portuguese" || r.Steps[1].State != RSRunning {
		t.Fatalf("run %s %+v", dumpSteps(r), r.Steps[0])
	}
	// s1 is locked: the channel's edit to it becomes a new step.
	out, err = tool(t, s, sess, "plan", "edit", "edit", "s1", "write a shorter report", "--why", "too long")
	if err != nil || !strings.Contains(out, "new step, s3") {
		t.Fatalf("edit of a done step: %v %s", err, out)
	}
	// History, by step and by revision.
	out, err = tool(t, s, sess, "history", "--step", "s1")
	if err != nil || !strings.Contains(out, "in Portuguese") || !strings.Contains(out, "run 1") {
		t.Fatalf("history by step: %v %s", err, out)
	}
	if out, err := tool(t, s, sess, "history", "--rev", "1"); err != nil || !strings.Contains(out, "created the task") {
		t.Fatalf("history by rev: %v %s", err, out)
	}
	today := time.Now().Format("2006-01-02")
	if out, err := tool(t, s, sess, "history", "--from", today, "--to", today); err != nil || !strings.Contains(out, "change #1") {
		t.Fatalf("history by date: %v %s", err, out)
	}
	if out, _ := tool(t, s, sess, "history", "--from", "2020-01-01", "--to", "2020-01-02"); out != "Nothing in that range." {
		t.Fatalf("empty range: %s", out)
	}
}

// Notes that came while the channel was not looking reach it with the
// next step.
func TestNotesReachTheChannelBetweenSteps(t *testing.T) {
	s, h, p := planServer(t, StepSpec{Text: "one"}, StepSpec{Text: "two"})
	s.RunPlan(p.ID, OriginLuiz)
	tick(s)
	sess := channelSession(t, s, "ops")
	h.set(sess.Terminal, "> ")
	tick(s)
	two := "two, but check the logs first"
	s.EditPlan(p.ID, PlanEdit{Op: RevEdit, Step: "s2", Text: &two}, luiz)
	s.Speak(sess.ID, "one done")
	tick(s)
	tick(s)
	next := h.pasted[len(h.pasted)-1]
	if !strings.Contains(next, "changes to the plan since your last step") || !strings.Contains(next, "check the logs first") || !strings.HasSuffix(next, "[voice] two, but check the logs first") {
		t.Fatalf("next step %q", next)
	}
	r := runState(t, s, p.ID)
	if !r.Notes[0].Sent {
		t.Fatal("note not marked sent")
	}
}

func TestPlanConversationAPI(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	a := newAPICaller(t, s)
	s.CreateChannel("ops", t.TempDir(), "", "fake", luiz)
	code, b := a.do(a.owner, "POST", "/plans", map[string]any{"channel": "ops", "text": "back up the database every night and tell me the size"})
	if code != 200 {
		t.Fatalf("create %d %s", code, b)
	}
	var p Plan
	json.Unmarshal([]byte(b), &p)
	if p.Title != "back up the database every night and tell me the size" || len(p.Steps) != 0 {
		t.Fatalf("plan %s", b)
	}
	a.do(a.owner, "POST", "/plans/"+p.ID+"/messages", map[string]any{"text": "and keep a week of them"})
	code, b = a.do(a.owner, "GET", "/plans/"+p.ID+"/messages", nil)
	var ms []Task
	json.Unmarshal([]byte(b), &ms)
	if code != 200 || len(ms) != 2 || ms[0].Plan != p.ID || ms[1].Text != "and keep a week of them" || ms[1].Run != "" {
		t.Fatalf("messages %d %s", code, b)
	}
	if code, _ := a.do(a.main, "POST", "/plans/"+p.ID+"/messages", map[string]any{"text": "x"}); code != 403 {
		t.Fatal("main joined a task's conversation")
	}
	// Planning messages never fire event triggers.
	s.CreateChannel("deploy", t.TempDir(), "", "fake", luiz)
	s.AddSchedule(ScheduleSpec{Channel: "deploy", Text: "ship", On: "done:ops"}, luiz)
	tick(s)
	sess := channelSession(t, s, "ops")
	h.set(sess.Terminal, "> ")
	tick(s)
	s.Speak(sess.ID, "noted")
	if ts, _ := s.ChannelTasks("deploy"); len(ts) != 0 {
		t.Fatal("a planning message fired a trigger")
	}
}

func TestWorkerImagesShareTheCommand(t *testing.T) {
	a, _ := os.ReadFile(filepath.Join("..", "..", "containers", "claude", "switchboard"))
	b, _ := os.ReadFile(filepath.Join("..", "..", "containers", "opencode", "switchboard"))
	c, _ := os.ReadFile(filepath.Join("..", "..", "containers", "codex", "switchboard"))
	if len(a) == 0 || string(a) != string(b) || string(a) != string(c) {
		t.Fatal("worker switchboard scripts differ")
	}
}
