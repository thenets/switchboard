package server

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeLines is the line model with no API: it streams the pieces given,
// after delay, with stall between the first piece and the rest.
type fakeLines struct {
	mu               sync.Mutex
	ack, progress    []string
	ackErr, progErr  error
	delay, stall     time.Duration
	ackCalls, others []string
}

func (f *fakeLines) Stream(ctx context.Context, system, user string, onText func(string)) error {
	f.mu.Lock()
	pieces, err := f.progress, f.progErr
	if system == ackSystem {
		pieces, err = f.ack, f.ackErr
		f.ackCalls = append(f.ackCalls, user)
	} else {
		f.others = append(f.others, user)
	}
	delay, stall := f.delay, f.stall
	f.mu.Unlock()
	wait := func(d time.Duration) error {
		if d <= 0 {
			return nil
		}
		select {
		case <-time.After(d):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := wait(delay); err != nil {
		return err
	}
	if err != nil {
		return err
	}
	for i, p := range pieces {
		if i == 1 {
			if err := wait(stall); err != nil {
				return err
			}
		}
		onText(p)
	}
	return nil
}

func (f *fakeLines) ackPrompts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.ackCalls...)
}

// pacedMain is a server with a live main session, a fake line model and a
// fake clock.
func pacedMain(t *testing.T, f *fakeLines) (*Server, *fakeHost, Session, *time.Time) {
	t.Helper()
	s, h, m, _ := withMain(t)
	s.cfg.Lines = f
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	clock := &now
	var mu sync.Mutex
	s.clock = func() time.Time { mu.Lock(); defer mu.Unlock(); return *clock }
	t.Cleanup(s.WaitVoice)
	return s, h, m, clock
}

func lastOf(t *testing.T, s *Server, typ string) (Event, bool) {
	ev := eventsOf(t, s, typ)
	if len(ev) == 0 {
		return Event{}, false
	}
	return ev[len(ev)-1], true
}

// The acknowledgment runs in parallel with the cleanup and the queueing:
// it is out before a slow cleanup has finished.
func TestAckInParallelWithCleanup(t *testing.T) {
	f := &fakeLines{ack: []string{"Sure, I'll see ", "if the build goes through."}, delay: 20 * time.Millisecond}
	s, h, m, _ := pacedMain(t, f)
	s.clock = nil // real time: this test measures
	s.cfg.Cleaner = &fakeCleaner{answer: "NONE", block: 300 * time.Millisecond}
	vita, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	_ = vita

	events, stop := s.Subscribe()
	defer stop()
	start := time.Now()
	var ackAt time.Duration
	got := make(chan Event, 1)
	go func() {
		for e := range events {
			if e.Type == "voice.ack" {
				ackAt = time.Since(start)
				got <- e
				return
			}
		}
	}()
	tk, err := s.SendConversation(m.ID, "build the app on vita")
	if err != nil {
		t.Fatal(err)
	}
	sent := time.Since(start)
	var ack Event
	select {
	case ack = <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("no acknowledgment")
	}
	if ack.Task != tk.ID || ack.Session != m.ID || ack.Text != "Sure, I'll see if the build goes through." || ack.Status != "model" {
		t.Fatalf("ack: %+v (task %s)", ack, tk.ID)
	}
	if ackAt >= sent {
		t.Fatalf("the acknowledgment (%v) waited for the cleanup and queueing (%v)", ackAt, sent)
	}
	// The time to the line, with a model that answers in 20 ms: the
	// server adds next to nothing (the phone's diag logs the real one).
	t.Logf("acknowledgment after %v; the turn was queued after %v", ackAt, sent)
	if ackAt > 250*time.Millisecond {
		t.Fatalf("acknowledgment took %v", ackAt)
	}
	// It is pasted under his message, so the main session doesn't repeat it.
	h.set(m.Terminal, "> ")
	s.Tick()
	if len(h.pasted) == 0 || !strings.Contains(h.pasted[len(h.pasted)-1], `[acknowledged aloud: "Sure, I'll see if the build goes through."]`) {
		t.Fatalf("pasted: %q", h.pasted)
	}
	// The model got his words, the projects and nothing of the session.
	p := f.ackPrompts()
	if len(p) != 1 || !strings.Contains(p[0], "build the app on vita") || !strings.Contains(p[0], `"vita"`) {
		t.Fatalf("ack prompt: %q", p)
	}
}

// The time from his turn arriving to the acknowledgment, with a fake model
// whose first sentence takes 40 ms and whose rest never comes in time: the
// first sentence goes out at once, the rest is not waited for.
func TestAckTimeToLine(t *testing.T) {
	f := &fakeLines{ack: []string{"On it, I'll check the tests. ", "And then I will say a lot more."},
		delay: 40 * time.Millisecond, stall: 5 * time.Second}
	s, _, m, _ := pacedMain(t, f)
	s.clock = nil
	start := time.Now()
	if _, err := s.SendConversation(m.ID, "run the tests"); err != nil {
		t.Fatal(err)
	}
	s.WaitVoice()
	took := time.Since(start)
	ack, ok := lastOf(t, s, "voice.ack")
	if !ok || ack.Text != "On it, I'll check the tests." {
		t.Fatalf("ack: %+v", ack)
	}
	t.Logf("time to the acknowledgment: %v (model's first sentence: 40 ms)", took)
	if took > 300*time.Millisecond {
		t.Fatalf("the acknowledgment took %v: it waited for the rest of the stream", took)
	}
}

func TestAckNoneForSmallTalk(t *testing.T) {
	f := &fakeLines{ack: []string{"NONE"}}
	s, h, m, _ := pacedMain(t, f)
	tk, _ := s.SendConversation(m.ID, "thanks, that's great")
	s.WaitVoice()
	if len(eventsOf(t, s, "voice.ack")) != 0 || len(s.jobs) != 0 {
		t.Fatal("small talk was acknowledged")
	}
	if tk.Status != TaskQueued || tk.Ack != "" {
		t.Fatalf("task: %+v", tk)
	}
	h.set(m.Terminal, "> ")
	s.Tick()
	if strings.Contains(strings.Join(h.pasted, "\n"), "acknowledged") {
		t.Fatalf("pasted: %q", h.pasted)
	}
}

// On a timeout, an error or a line that fails the guard, the neutral line:
// it only says he was heard.
func TestAckFallbacks(t *testing.T) {
	for _, c := range []struct {
		why string
		f   *fakeLines
	}{
		{"timeout", &fakeLines{ack: []string{"Sure, I'll check."}, delay: 2 * time.Second}},
		{"stalls mid-sentence", &fakeLines{ack: []string{"Sure, I'll ", "check."}, stall: 2 * time.Second}},
		{"error", &fakeLines{ackErr: errors.New("overloaded")}},
		{"claims a result", &fakeLines{ack: []string{"Yeah, it builds fine."}}},
		{"empty", &fakeLines{ack: []string{"  "}}},
	} {
		t.Run(c.why, func(t *testing.T) {
			s, _, m, _ := pacedMain(t, c.f)
			s.cfg.AckTimeout = 60 * time.Millisecond
			start := time.Now()
			s.SendConversation(m.ID, "is the build working?")
			s.WaitVoice()
			if took := time.Since(start); took > 400*time.Millisecond {
				t.Fatalf("took %v", took)
			}
			ack, ok := lastOf(t, s, "voice.ack")
			if !ok || ack.Text != "Got it, one moment." || ack.Status != "fallback" {
				t.Fatalf("ack: %+v", ack)
			}
			if _, claims := claimsResult(ack.Text); claims {
				t.Fatal("the fallback claims something")
			}
		})
	}
	// In Portuguese.
	if neutralAck("Portuguese") != "Entendi, um momento." {
		t.Fatal(neutralAck("Portuguese"))
	}
}

// The guard on the model's output: an acknowledgment never carries a
// result, a number, a question or a name that isn't in play.
func TestAckNeverClaimsAResult(t *testing.T) {
	s, _, _, _ := pacedMain(t, &fakeLines{})
	s.StartSession("fake", t.TempDir(), "vita", luiz)
	s.StartSession("fake", t.TempDir(), "secret-project", luiz)
	in := AckInput{Text: "check if the vita project is working", Projects: []string{"vita"}, Language: "English"}
	for _, ok := range []string{
		"Sure, I'll see if the build goes through.",
		"On it, I'll check the vita tests.",
		"Sure, I'll check if the project is working.",
		"Okay, checking whether the tests pass on vita.",
		"Got it, one moment.",
	} {
		if err := s.ackFits(ok, in); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"Yeah, it builds fine.",
		"Yes, the project is working.",
		"The tests passed.",
		"Sure, it works.",
		"All good, no errors.",
		"Done, I fixed it.",
		"It failed, let me look.",
		"Looks good to me.",
		"Checking the 3 failing tests.",
		"Should I run the tests?",
		"On it, asking secret-project.",
		"**On it.**",
		"Sure. I'll check. Then report.",
		"Sim, está funcionando.",
		"Deu certo, já vi.",
		strings.Repeat("checking ", 20),
	} {
		if err := s.ackFits(bad, in); err == nil {
			t.Errorf("%q passed the guard", bad)
		}
	}
	// The prompt says the same.
	for _, rule := range []string{"Never answer, guess or hint at a result", "NONE", "the work has not started"} {
		if !strings.Contains(ackSystem, rule) {
			t.Errorf("the prompt lost %q", rule)
		}
	}
}

func TestFirstSentence(t *testing.T) {
	for in, want := range map[string]string{
		"Sure, I'll check. More":  "Sure, I'll check.",
		"Edit main.go now! Then":  "Edit main.go now!",
		"Version 3.5 is":          "",
		"No end yet":              "",
		"Done?\nNext":             "Done?",
		"Sure, I'll check.":       "", // the stream's end decides
		"Ok. ":                    "Ok.",
		"Sure, see if v1.2 works": "",
	} {
		got, ok := firstSentence(in)
		if got != want || ok != (want != "") {
			t.Errorf("%q: got %q %v, want %q", in, got, ok, want)
		}
	}
}

// The update rule: quiet for the first 10 s, at most one per 25 s, only
// when the step changed, never on a final step.
func TestProgressPace(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	p := ProgressPace{Started: t0, Quiet: ProgressQuiet, Gap: ProgressGap}
	hand := JobStep{Who: "vita", Kind: StepHandoff}
	start := JobStep{Who: "vita", Kind: StepStart}
	tests := JobStep{Who: "vita", Kind: StepActivity, What: "Running go test ./..."}
	edit := JobStep{Who: "vita", Kind: StepActivity, What: "Editing main.go"}

	if p.Due(at(0), JobStep{}) {
		t.Fatal("no step yet, but due")
	}
	for _, sec := range []int{0, 5, 9} {
		if p.Due(at(sec), hand) {
			t.Fatalf("due at %d s, inside the quiet time", sec)
		}
	}
	if !p.Due(at(10), hand) {
		t.Fatal("not due at 10 s with a step")
	}
	p.Spoke(at(10), hand)
	if p.Due(at(60), hand) {
		t.Fatal("the same step again")
	}
	for _, sec := range []int{11, 20, 34} {
		if p.Due(at(sec), start) {
			t.Fatalf("a new step at %d s, inside the 25 s gap", sec)
		}
	}
	if !p.Due(at(35), start) {
		t.Fatal("a new step after the gap")
	}
	p.Spoke(at(35), start)
	if p.Due(at(50), tests) || !p.Due(at(60), tests) {
		t.Fatal("gap from the last update")
	}
	p.Spoke(at(60), tests)
	if p.Due(at(200), JobStep{Who: "vita", Kind: StepDone}) || p.Due(at(200), JobStep{Who: "vita", Kind: StepFailed}) {
		t.Fatal("a final step is never an update")
	}
	if !p.Due(at(85), edit) {
		t.Fatal("a changed activity is a step")
	}
}

// A job from acknowledgment to result, on a fake clock: its steps come
// from the worker the main session handed the work to, and updates follow
// the rule.
func TestProgressUpdatesFromRealSteps(t *testing.T) {
	f := &fakeLines{ack: []string{"Sure, I'll run the vita tests."}, progErr: errors.New("use the template")}
	s, h, m, clock := pacedMain(t, f)
	vita, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	t0 := *clock
	advance := func(sec int) {
		*clock = t0.Add(time.Duration(sec) * time.Second)
		s.progressTick()
		s.WaitVoice()
	}
	updates := func() []string {
		var out []string
		for _, e := range eventsOf(t, s, "voice.progress") {
			out = append(out, e.Text)
		}
		return out
	}

	tk, _ := s.SendConversation(m.ID, "run the tests on vita")
	s.WaitVoice()
	h.set(m.Terminal, "> ")
	s.Tick() // pasted: the main session works on it
	advance(3)
	s.SendFrom(vita.ID, "run go test ./...", OriginMain) // its send_to_worker
	advance(9)
	if u := updates(); len(u) != 0 {
		t.Fatalf("an update inside the quiet time: %q", u)
	}
	advance(10)
	if u := updates(); len(u) != 1 || u[0] != "I've handed it to vita." {
		t.Fatalf("updates at 10 s: %q", u)
	}
	advance(30) // nothing new happened
	if len(updates()) != 1 {
		t.Fatal("an update with no new step")
	}
	// The worker starts it, then its activity changes twice in a row.
	s.mu.Lock()
	s.emit(Event{Type: "task.status", Session: vita.ID, Task: "tv", Status: TaskRunning})
	s.mu.Unlock()
	advance(34)
	if len(updates()) != 1 {
		t.Fatal("an update inside the 25 s gap")
	}
	advance(35)
	if u := updates(); len(u) != 2 || u[1] != "Vita has started on it." {
		t.Fatalf("updates at 35 s: %q", u)
	}
	s.mu.Lock()
	vs, _ := s.findLocked(vita.ID)
	s.jobActivityLocked(vs, "Thinking…") // vague: not a step
	s.jobActivityLocked(vs, "Running go test ./...")
	s.mu.Unlock()
	advance(50)
	if len(updates()) != 2 {
		t.Fatal("an update inside the gap")
	}
	s.mu.Lock()
	s.jobActivityLocked(vs, "Editing main.go")
	s.mu.Unlock()
	advance(60)
	if u := updates(); len(u) != 3 || u[2] != "Vita is editing main.go." {
		t.Fatalf("only the latest step is said: %q", u)
	}
	// The worker finishes: never an update, the result follows.
	s.mu.Lock()
	s.emit(Event{Type: "task.done", Session: vita.ID, Task: "tv", Status: TaskDone})
	s.mu.Unlock()
	advance(200)
	if len(updates()) != 3 {
		t.Fatal("a final step was an update")
	}
	// Every update is the job's, for the app to tell them apart.
	for _, e := range eventsOf(t, s, "voice.progress") {
		if e.Task != tk.ID || e.Session != m.ID {
			t.Fatalf("update: %+v", e)
		}
	}
	// The result closes the job.
	s.Speak(m.ID, "The tests pass on vita.")
	if end, ok := lastOf(t, s, "voice.job"); !ok || end.Task != tk.ID || end.Status != "done" {
		t.Fatalf("voice.job: %+v", end)
	}
	if len(s.jobs) != 0 {
		t.Fatal("the job is still open")
	}
}

// The model's progress line goes through its own guard.
func TestProgressLineModelAndGuard(t *testing.T) {
	s, _, _, _ := pacedMain(t, &fakeLines{})
	s.StartSession("fake", t.TempDir(), "vita", luiz)
	s.StartSession("fake", t.TempDir(), "secret-project", luiz)
	step := JobStep{Who: "vita", Kind: StepActivity, What: "Running go test ./internal/..."}
	tmpl := templateProgress(step, "English")
	if tmpl != "Vita is running go test." {
		t.Fatalf("template: %q", tmpl)
	}
	for _, c := range []struct {
		line, want string
	}{
		{"The vita tests are running now.", "The vita tests are running now."},
		{"Still working on it.", tmpl},                                                  // filler, not the step
		{"The tests passed on vita.", tmpl},                                             // a result the step doesn't say
		{"Vita and secret-project are running.", tmpl},                                  // a name not in play
		{"**Running** go test.", tmpl},                                                  // markup
		{"The vita tests are running" + strings.Repeat(" and running", 12) + ".", tmpl}, // too long
	} {
		s.cfg.Lines = &fakeLines{progress: []string{c.line}}
		got, _ := s.progressLine("run the tests", step, "English", 100*time.Millisecond)
		if got != c.want {
			t.Errorf("%q: got %q, want %q", c.line, got, c.want)
		}
	}
	for _, c := range []struct {
		step JobStep
		want string
	}{
		{JobStep{}, "It's only just started, nothing to report yet."},
		{JobStep{Who: "docs", Kind: StepHandoff}, "I've handed it to docs."},
		{JobStep{Who: "vita", Kind: StepPrompt, What: "bash"}, "Vita is waiting for your approval."},
		{JobStep{Who: "vita", Kind: StepActivity, What: "Editing internal/server/pacing.go"}, "Vita is editing pacing.go."},
		{JobStep{Who: "vita", Kind: StepDone}, "Vita has finished, the answer is on its way."},
	} {
		if got := templateProgress(c.step, "English"); got != c.want {
			t.Errorf("%+v: %q, want %q", c.step, got, c.want)
		}
	}
}

func TestIsStatusQuestion(t *testing.T) {
	for _, yes := range []string{"how's it going?", "How is it going now", "any update?", "Any updates so far?",
		"is it done yet?", "status", "what's it doing now", "ok, how's that going", "hey Luiz, any news?",
		"como está indo?", "e aí, já terminou?", "alguma novidade", "how far along"} {
		if !IsStatusQuestion(yes, "Luiz") {
			t.Errorf("%q should be a status question", yes)
		}
	}
	for _, no := range []string{"", "how's it going with the new api design and the docs", "status of vita",
		"run the tests", "bye", "allow", "how is the weather", "what's the status of the deploy on vita"} {
		if IsStatusQuestion(no, "Luiz") {
			t.Errorf("%q should not be a status question", no)
		}
	}
	for _, g := range goodbyes {
		if IsStatusQuestion(g, "Luiz", "Lu") {
			t.Errorf("%q is both a goodbye and a status question", g)
		}
	}
}

// "How's it going?" while a job is open is answered at once from the
// latest step and never reaches the main session; with nothing open it
// goes to the main session as usual.
func TestStatusAnswerFromLatestStep(t *testing.T) {
	f := &fakeLines{ack: []string{"NONE"}, progErr: errors.New("template")}
	s, h, m, clock := pacedMain(t, f)
	vita, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)

	// Nothing open: an ordinary message for the main session.
	if tk, _ := s.SendConversation(m.ID, "how's it going?"); tk.Status != TaskQueued {
		t.Fatalf("with no job: %+v", tk)
	}
	s.WaitVoice()
	f.mu.Lock()
	f.ack = []string{"Sure, I'll run the vita tests."}
	f.mu.Unlock()

	s.SendConversation(m.ID, "run the tests on vita")
	s.WaitVoice()
	s.SendFrom(vita.ID, "run go test ./...", OriginMain)
	s.mu.Lock()
	vs, _ := s.findLocked(vita.ID)
	s.jobActivityLocked(vs, "Running go test ./...")
	s.mu.Unlock()
	*clock = clock.Add(4 * time.Second)

	start := time.Now()
	tk, err := s.SendConversation(m.ID, "how's it going?")
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 300*time.Millisecond {
		t.Fatalf("the answer took %v", took)
	}
	if tk.Status != TaskDone || tk.Reply != "Vita is running go test." || !tk.Voice {
		t.Fatalf("status answer: %+v", tk)
	}
	if sp, _ := lastOf(t, s, "speak"); sp.Task != tk.ID || sp.Text != tk.Reply {
		t.Fatalf("speak: %+v", sp)
	}
	h.set(m.Terminal, "> ")
	for range 3 {
		s.Tick()
	}
	for _, p := range h.pasted {
		if strings.Contains(p, "how's it going") && strings.Contains(p, "acknowledged") {
			t.Fatalf("pasted the status question: %q", p)
		}
	}
	// It counts as the update: the same step isn't said again at 10 s.
	*clock = clock.Add(20 * time.Second)
	s.progressTick()
	s.WaitVoice()
	if len(eventsOf(t, s, "voice.progress")) != 0 {
		t.Fatal("the step answered was said again")
	}
}

// wait_for_result: the turn closes with nothing said, the job stays open,
// and the main session's next line on its own is the result; its details
// stay on the task, never in the spoken text.
func TestWaitForResultAndDetails(t *testing.T) {
	f := &fakeLines{ack: []string{"Sure, I'll see if the build goes through."}}
	s, h, m, _ := pacedMain(t, f)
	vita, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	tk, _ := s.SendConversation(m.ID, "build the app on vita")
	s.WaitVoice()
	h.set(m.Terminal, "> ")
	s.Tick() // pasted, running
	s.SendFrom(vita.ID, "make build", OriginMain)
	if _, err := s.SpeakWith(m.ID, "vita is building it", "", true); err != nil {
		t.Fatal(err)
	}
	later, ok := lastOf(t, s, "voice.later")
	if !ok || later.Task != tk.ID {
		t.Fatalf("voice.later: %+v", later)
	}
	got, _ := s.Tasks(m.ID)
	var closed Task
	for _, x := range got {
		if x.ID == tk.ID {
			closed = x
		}
	}
	if closed.Status != TaskDone || closed.Reply != "" || !strings.Contains(closed.Note, "result follows") {
		t.Fatalf("the turn: %+v", closed)
	}
	if len(eventsOf(t, s, "voice.job")) != 0 || len(s.jobs) != 1 {
		t.Fatal("the job closed at wait_for_result")
	}
	if len(eventsOf(t, s, "speak")) != 0 {
		t.Fatal("wait_for_result said something")
	}
	// The worker finishes; the main session says the result on its own.
	s.mu.Lock()
	s.emit(Event{Type: "task.done", Session: vita.ID, Task: "tb", Status: TaskDone})
	s.mu.Unlock()
	id, _ := s.SpeakWith(m.ID, "The build went through. Want me to install it?", "make build\nok  140 files", false)
	if end, ok := lastOf(t, s, "voice.job"); !ok || end.Task != tk.ID {
		t.Fatalf("voice.job: %+v", end)
	}
	sp, _ := lastOf(t, s, "speak")
	if sp.Text != "The build went through. Want me to install it?" || strings.Contains(sp.Text, "140") {
		t.Fatalf("spoken: %q", sp.Text)
	}
	got, _ = s.Tasks(m.ID)
	for _, x := range got {
		if x.ID == id && x.Details != "make build\nok  140 files" {
			t.Fatalf("details: %+v", x)
		}
	}
}

// Pacing off: no acknowledgment, no status answer.
func TestPacingSetting(t *testing.T) {
	s, _, m, _ := pacedMain(t, &fakeLines{ack: []string{"Sure, on it."}})
	off := false
	if _, err := s.SetSettings(Settings{VoicePacing: &off}); err != nil {
		t.Fatal(err)
	}
	s.SendConversation(m.ID, "build it")
	s.WaitVoice()
	if len(eventsOf(t, s, "voice.ack")) != 0 {
		t.Fatal("acknowledged with pacing off")
	}
	if st := s.Settings(); st.VoicePacing == nil || *st.VoicePacing {
		t.Fatalf("setting: %+v", st.VoicePacing)
	}
}

func TestAckPromptOmitsProfileName(t *testing.T) {
	s, _, m, _ := pacedMain(t, &fakeLines{})
	name, language := "Sam", "Portuguese"
	if _, err := s.SetProfile(ProfileUpdate{Name: &name, Language: &language}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	in := s.ackInputLocked(m.ID, "roda os testes")
	s.mu.Unlock()
	if prompt := ackPrompt(in); strings.Contains(prompt, name) || !strings.Contains(prompt, language) {
		t.Fatalf("ack prompt should include only the language from the profile: %s", prompt)
	}
}
