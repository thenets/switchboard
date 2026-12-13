package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// planServer is a channel "ops" with a plan of the given steps.
func planServer(t *testing.T, specs ...StepSpec) (*Server, *fakeHost, Plan) {
	t.Helper()
	h := newFakeHost()
	s := newChannelServer(t, h)
	if _, err := s.CreateChannel("ops", t.TempDir(), "", "fake", luiz); err != nil {
		t.Fatal(err)
	}
	p, err := s.CreatePlan(PlanSpec{Channel: "ops", Title: "Nightly", Steps: specs}, luiz)
	if err != nil {
		t.Fatal(err)
	}
	return s, h, p
}

// stepMessages are the plan's step messages, oldest first.
func stepMessages(t *testing.T, s *Server, plan string) []Task {
	t.Helper()
	ts, _ := s.ChannelTasks("all")
	var out []Task
	for i := len(ts) - 1; i >= 0; i-- {
		if ts[i].Plan == plan && ts[i].Run != "" {
			out = append(out, ts[i])
		}
	}
	return out
}

// finishStep lets the channel's session take its next message and answer it.
func finishStep(t *testing.T, s *Server, h *fakeHost, reply string) Task {
	t.Helper()
	tick(s)
	sess := channelSession(t, s, "ops")
	h.set(sess.Terminal, "> ")
	tick(s)
	s.mu.Lock()
	run := s.runningTaskLocked(sess.ID)
	s.mu.Unlock()
	if run == nil {
		t.Fatal("no step running")
	}
	if _, err := s.Speak(sess.ID, reply); err != nil {
		t.Fatal(err)
	}
	return mustTask(t, s, run.ID)
}

func runState(t *testing.T, s *Server, plan string) *Run {
	t.Helper()
	p, err := s.GetPlan(plan)
	if err != nil || len(p.Runs) == 0 {
		t.Fatalf("no run: %v", err)
	}
	return p.Runs[len(p.Runs)-1]
}

func stateOf(r *Run, step string) string { return r.stateOf(step) }

func TestPlanStepsRunOneAtATimeInOrder(t *testing.T) {
	s, h, p := planServer(t,
		StepSpec{Text: "back up the database"},
		StepSpec{Text: "check the backup's size"},
		StepSpec{Text: "tell Luiz", DependsOn: []string{"s1"}})
	if _, err := s.RunPlan(p.ID, OriginLuiz); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunPlan(p.ID, OriginLuiz); err == nil {
		t.Fatal("a second run on top of the first")
	}
	if ms := stepMessages(t, s, p.ID); len(ms) != 1 || ms[0].Step != "s1" || ms[0].Text != "back up the database" {
		t.Fatalf("first message %+v", ms)
	}
	first := finishStep(t, s, h, "backed up, 2 GB")
	if first.Status != TaskDone {
		t.Fatalf("step 1 %+v", first)
	}
	// The step's message carried where it is in the plan.
	if !strings.Contains(h.pasted[0], "step s1 (1 of 3)") || !strings.Contains(h.pasted[0], `"Nightly"`) {
		t.Fatalf("paste %q", h.pasted[0])
	}
	r := runState(t, s, p.ID)
	if stateOf(r, "s1") != RSDone || stateOf(r, "s2") != RSRunning || stateOf(r, "s3") != RSPending || r.Steps[0].Result != "backed up, 2 GB" {
		t.Fatalf("after step 1: %+v", r.Steps)
	}
	ms := stepMessages(t, s, p.ID)
	if len(ms) != 2 || ms[1].Step != "s2" || ms[1].Continues == "" || ms[1].Fresh {
		t.Fatalf("second message %+v", ms)
	}
	sess := channelSession(t, s, "ops")
	finishStep(t, s, h, "2 GB is normal")
	finishStep(t, s, h, "told him")
	if again := channelSession(t, s, "ops"); again.ID != sess.ID {
		t.Fatal("a later step started a new session")
	}
	r = runState(t, s, p.ID)
	if r.Status != RunDone || stateOf(r, "s3") != RSDone || r.Ended == nil {
		t.Fatalf("run %+v", r)
	}
}

// Each run starts from the latest plan, and steps lock per run.
func TestRunsStartFromTheLatestPlanAndLockPerRun(t *testing.T) {
	s, h, p := planServer(t, StepSpec{Text: "one"}, StepSpec{Text: "two"})
	s.RunPlan(p.ID, OriginLuiz)
	finishStep(t, s, h, "did one")

	// s1 is done in this run: an edit becomes a new step after it.
	text := "one, but faster"
	res, err := s.EditPlan(p.ID, PlanEdit{Op: RevEdit, Step: "s1", Text: &text}, luiz)
	if err != nil {
		t.Fatal(err)
	}
	if !res.NewStep || res.Step != "s3" || res.Plan.Steps[1].ID != "s3" || res.Plan.Steps[1].Replaces != "s1" || res.Plan.Steps[0].Text != "one" {
		t.Fatalf("edit of a done step: %+v", res)
	}
	// A change to a step not yet done is a note for the channel.
	two := "two, carefully"
	if _, err := s.EditPlan(p.ID, PlanEdit{Op: RevEdit, Step: "s2", Text: &two}, luiz); err != nil {
		t.Fatal(err)
	}
	r := runState(t, s, p.ID)
	if len(r.Notes) != 2 || !strings.Contains(r.Notes[1].Text, "two, carefully") || r.Notes[1].Step != "s2" {
		t.Fatalf("notes %+v", r.Notes)
	}
	finishStep(t, s, h, "did two")
	finishStep(t, s, h, "did one again, faster")
	if r := runState(t, s, p.ID); r.Status != RunDone || len(r.Steps) != 3 {
		t.Fatalf("run 1 %+v", r)
	}
	// The next run has them all, unlocked.
	s.RunPlan(p.ID, OriginLuiz)
	r = runState(t, s, p.ID)
	if r.N != 2 || len(r.Steps) != 3 || stateOf(r, "s1") != RSRunning || stateOf(r, "s3") != RSPending {
		t.Fatalf("run 2 %+v", r.Steps)
	}
	if ms := stepMessages(t, s, p.ID); ms[len(ms)-1].Text != "one" {
		t.Fatalf("run 2's first message %+v", ms[len(ms)-1])
	}
}

// Undo of the channel's change mid-run applies to the run's pending steps.
func TestUndoMidRunAppliesToPendingSteps(t *testing.T) {
	s, h, p := planServer(t, StepSpec{Text: "one"}, StepSpec{Text: "two"})
	s.RunPlan(p.ID, OriginLuiz)
	add := "drop the cache"
	s.mu.Lock()
	res, err := s.editPlanLocked(p.ID, PlanEdit{Op: RevAdd, Text: &add, Why: "the cache is stale"}, AuthorChannel)
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if stateOf(runState(t, s, p.ID), res.Step) != RSPending {
		t.Fatal("the channel's new step is not in the run")
	}
	if _, err := s.UndoPlan(p.ID, res.Rev, luiz); err != nil {
		t.Fatal(err)
	}
	if stateOf(runState(t, s, p.ID), res.Step) != "" {
		t.Fatal("undone step still in the run")
	}
	finishStep(t, s, h, "one")
	finishStep(t, s, h, "two")
	if r := runState(t, s, p.ID); r.Status != RunDone || len(stepMessages(t, s, p.ID)) != 2 {
		t.Fatalf("run %+v", r)
	}
}

func TestApprovalsWaitAndIndependentStepsGoOn(t *testing.T) {
	s, h, p := planServer(t,
		StepSpec{Text: "deploy to production", NeedsApproval: true},
		StepSpec{Text: "announce it", DependsOn: []string{"s1"}},
		StepSpec{Text: "tidy the branch"})
	a := newAPICaller(t, s)
	every := Trigger{Kind: TrigEvery, Every: "10m"}
	s.EditPlan(p.ID, PlanEdit{Op: RevTrigger, Trigger: &every}, luiz)
	s.RunPlan(p.ID, OriginLuiz)

	r := runState(t, s, p.ID)
	if stateOf(r, "s1") != RSWaiting || stateOf(r, "s2") != RSPending || stateOf(r, "s3") != RSRunning {
		t.Fatalf("states %+v", r.Steps)
	}
	// The approval is a request, so it shows under Needs you; the main
	// session never sees it.
	_, b := a.do(a.owner, "GET", "/requests", nil)
	var reqs []ActionRequest
	json.Unmarshal([]byte(b), &reqs)
	if len(reqs) != 1 || reqs[0].Kind != ActApproveStep || reqs[0].ID != r.Steps[0].Request || !strings.Contains(reqs[0].Detail, "deploy to production") {
		t.Fatalf("requests %s", b)
	}
	if _, b := a.do(a.main, "GET", "/requests", nil); strings.Contains(b, ActApproveStep) {
		t.Fatalf("main sees a step approval: %s", b)
	}
	if code, _ := a.do(a.main, "POST", "/requests/"+reqs[0].ID+"/approve", nil); code != 403 {
		t.Fatal("main approved a step")
	}

	finishStep(t, s, h, "tidied")
	r = runState(t, s, p.ID)
	if r.Status != RunWaiting || stateOf(r, "s3") != RSDone {
		t.Fatalf("after the independent step: %s %+v", r.Status, r.Steps)
	}
	// It waits with no timeout, and the timer firing meanwhile is a
	// skip, noted on the task.
	s.mu.Lock()
	past := time.Now().Add(-time.Second)
	pl, _ := s.findPlanLocked(p.ID)
	pl.Trigger.NextRun = &past
	s.mu.Unlock()
	tick(s)
	got, _ := s.GetPlan(p.ID)
	if len(got.Runs) != 1 || got.Log[len(got.Log)-1].Kind != "skip" || !strings.Contains(got.Log[len(got.Log)-1].Text, "waiting") {
		t.Fatalf("not skipped: %d runs, log %+v", len(got.Runs), got.Log[len(got.Log)-1])
	}

	if code, b := a.do(a.owner, "POST", "/requests/"+reqs[0].ID+"/approve", nil); code != 200 {
		t.Fatalf("approve %d %s", code, b)
	}
	if r := runState(t, s, p.ID); stateOf(r, "s1") != RSRunning || r.Status != RunRunning {
		t.Fatalf("after approval %+v", r.Steps)
	}
	finishStep(t, s, h, "deployed")
	finishStep(t, s, h, "announced")
	if r := runState(t, s, p.ID); r.Status != RunDone {
		t.Fatalf("run %+v", r)
	}
	if _, b := a.do(a.owner, "GET", "/requests", nil); b != "[]\n" {
		t.Fatalf("requests left %s", b)
	}
}

func TestDecliningAStepSkipsWhatDependsOnIt(t *testing.T) {
	s, h, p := planServer(t,
		StepSpec{Text: "deploy", NeedsApproval: true},
		StepSpec{Text: "announce it", DependsOn: []string{"s1"}},
		StepSpec{Text: "tidy"})
	s.RunPlan(p.ID, OriginLuiz)
	req := runState(t, s, p.ID).Steps[0].Request
	if _, err := s.AnswerAction(req, false, false); err != nil {
		t.Fatal(err)
	}
	r := runState(t, s, p.ID)
	if stateOf(r, "s1") != RSSkipped || stateOf(r, "s2") != RSSkipped || stateOf(r, "s3") != RSRunning {
		t.Fatalf("after decline %s", dumpSteps(r))
	}
	finishStep(t, s, h, "tidied")
	if r := runState(t, s, p.ID); r.Status != RunDone {
		t.Fatalf("run %+v", r)
	}
}

// A run is one task for event triggers: they fire when it ends, once.
func TestARunFiresEventTriggersOnce(t *testing.T) {
	s, h, p := planServer(t, StepSpec{Text: "build"}, StepSpec{Text: "test"})
	s.CreateChannel("deploy", t.TempDir(), "", "fake", luiz)
	s.AddSchedule(ScheduleSpec{Channel: "deploy", Text: "ship it", On: "done:ops"}, luiz)
	s.RunPlan(p.ID, OriginLuiz)
	finishStep(t, s, h, "built")
	if ts, _ := s.ChannelTasks("deploy"); len(ts) != 0 {
		t.Fatal("a step fired the trigger")
	}
	finishStep(t, s, h, "tested")
	if ts, _ := s.ChannelTasks("deploy"); len(ts) != 1 || ts[0].Text != "ship it" {
		t.Fatalf("deploy %+v", ts)
	}
}

func TestRunAndCancelAPI(t *testing.T) {
	s, _, p := planServer(t, StepSpec{Text: "one", NeedsApproval: true})
	a := newAPICaller(t, s)
	if code, b := a.do(a.owner, "POST", "/plans/"+p.ID+"/run", nil); code != 200 || !strings.Contains(b, `"status":"waiting"`) {
		t.Fatalf("run %d %s", code, b)
	}
	if code, _ := a.do(a.main, "POST", "/plans/"+p.ID+"/run", nil); code != 403 {
		t.Fatal("main ran a task")
	}
	if code, b := a.do(a.owner, "POST", "/plans/"+p.ID+"/cancel", nil); code != 200 || !strings.Contains(b, `"status":"cancelled"`) {
		t.Fatalf("cancel %d %s", code, b)
	}
	if reqs := s.Requests(); len(reqs) != 0 {
		t.Fatalf("approval left after cancel: %+v", reqs)
	}
}

func dumpSteps(r *Run) string {
	var b strings.Builder
	for _, st := range r.Steps {
		b.WriteString(st.Step + "=" + st.State + " ")
	}
	return b.String()
}

// History is kept forever: what leaves the registry goes to the history file.
func TestOldRunsAndLogGoToTheHistoryFile(t *testing.T) {
	s, _, p := planServer(t, StepSpec{Text: "one", NeedsApproval: true})
	s.RunPlan(p.ID, OriginLuiz)
	s.mu.Lock()
	pl, _ := s.findPlanLocked(p.ID)
	for i := range logKept + 5 {
		s.planLogLocked(pl, "skip", "", "", "skipped "+string(rune('a'+i%26)))
	}
	n := len(pl.Log)
	s.mu.Unlock()
	if n != logKept {
		t.Fatalf("log kept %d", n)
	}
	for range runsKept + 3 {
		s.CancelRun(p.ID)
		s.RunPlan(p.ID, OriginLuiz)
	}
	got, _ := s.GetPlan(p.ID)
	if len(got.Runs) > runsKept+1 || got.Runs[len(got.Runs)-1].N != runsKept+4 {
		t.Fatalf("%d runs kept, last %d", len(got.Runs), got.Runs[len(got.Runs)-1].N)
	}
	data := string(readFile(t, s.planHistPath()))
	if strings.Count(data, `"kind":"run"`) < 3 || strings.Count(data, `"kind":"log"`) < 5 || !strings.Contains(data, `"plan":"`+p.ID+`"`) {
		t.Fatalf("history file %s", data)
	}
}
