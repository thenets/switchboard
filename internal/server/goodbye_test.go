package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/machines"
)

var goodbyes = []string{
	"bye", "Bye.", "BYE!", "bye bye", "Bye-bye.", "goodbye", "Good bye!", "ok bye", "Okay, bye.", "OK bye Luiz",
	"bye Switchboard", "bye, Luiz", "that's all", "That's all for now.", "that’s it for now", "that's it for today",
	"see you", "See you later!", "see you tomorrow", "talk later", "talk to you later", "talk soon",
	"good night", "Goodnight!", "take care", "okay thanks, bye", "thank you, bye bye", "alright, see you",
	"um, okay, bye for now", "bye for now", "bye now", "ok that's all, bye", "great, thanks, goodbye Switchboard",
	"tchau", "Tchau!", "tchau tchau", "até mais", "Até logo!", "ate amanha", "valeu, tchau", "valeu tchau Luiz",
	"boa noite", "obrigado, até mais", "beleza, falou", "por hoje é só", "é isso por hoje", "ok bye Lu",
	// Asking to end the call (TN-503).
	"No, that's fine, thank you. Let's finish the call", "No, that's that's fine so thank you. Let's finish the call",
	"end the call", "End call.", "ok, finish the call", "stop the call", "you can hang up", "hang up", "let's finish",
	"Let's stop here.", "let's end here", "we're done", "we're done here, thanks", "I'm done", "no, I'm done, bye",
	"that will be all", "that's fine, that will be all", "that's ok, let's end the call", "thanks, end the call please",
	"encerrar", "pode encerrar", "Não, tudo bem, pode encerrar.", "encerra", "desligar", "pode desligar, valeu",
	"terminar a chamada", "encerrar a chamada", "tudo bem, pode encerrar a chamada", "não, obrigado. Pode desligar",
	"We can finish the call.", "Okay, that's fine, thank you. We can finish the call.",
	"No, it is fine that we can finish the call.", "Okay, that's fine, we can finish the call.",
	"Let's wrap up the call.", "We can end this call now.", "Could you hang up, please?",
	"Podemos terminar a chamada.", "Não, tudo bem. Vamos encerrar a ligação, por favor.",
}

var notGoodbyes = []string{
	"", "   ", "...", "ok", "okay", "thanks", "thank you", "valeu", "allow", "yes", "Luiz",
	"say bye to the vita worker", "close the session and say goodbye to it", "tell vita bye",
	"bye the way", "goodbye world program", "see you in the logs", "good night mode", "that's it",
	"that's all the tests", "that's all for vita", "write a goodbye message", "bye vita", "tchau vita",
	"boa noite pro vita", "see you later alligator", "is that all", "ok bye, and close the session",
	"bye bye bye bye bye bye bye bye bye bye bye bye bye", // thirteen words: too long
	// Not asking to end this call (TN-503).
	"no, don't end the call", "don't hang up", "no end the call", "não encerra a chamada", "não, não desliga",
	"end the call with the vendor tomorrow", "finish the call notes", "stop the call recording",
	"end the call and close vita", "I'm done with the tests", "we're done with vita", "pode encerrar o vita",
	"desligar o servidor", "encerrar a sessão do vita", "terminar a chamada com o cliente", "no", "não",
	"that's fine", "no, that's fine", "tudo bem", "that's ok", "hang up the vita worker", "let's finish the tests",
	"before you go, bye", "goodbye to the old api", "send bye", "byebyebye",
	"Okay, that's fine, thank you.", "we can't finish the call", "No, it is fine that we can’t finish the call.",
	"we can finish the call when the tests pass", "we can finish the call, no", "if we can finish the call",
	"não podemos terminar a chamada", "vamos encerrar a ligação com o cliente",
}

func TestIsVoiceGoodbye(t *testing.T) {
	for _, yes := range goodbyes {
		if !IsVoiceGoodbye(yes, "Luiz", "Lu") {
			t.Errorf("%q should be a goodbye", yes)
		}
	}
	for _, no := range notGoodbyes {
		if IsVoiceGoodbye(no, "Luiz", "Lu") {
			t.Errorf("%q should not be a goodbye", no)
		}
	}
	// Only his own names ride along.
	if IsVoiceGoodbye("bye Luiz") {
		t.Error("a name nobody set was taken")
	}
}

// The two rules never claim the same words, so the order never matters
// for these; voice approval is still checked first.
func TestGoodbyeAndApprovalAreDisjoint(t *testing.T) {
	for _, g := range goodbyes {
		if IsVoiceApproval(g) {
			t.Errorf("%q is both a goodbye and an approval", g)
		}
	}
	for _, a := range []string{"allow", "yes", "approve all", "yes close them", "go ahead", "sim", "okay allow it"} {
		if IsVoiceGoodbye(a, "Luiz") {
			t.Errorf("%q is both an approval and a goodbye", a)
		}
	}
}

func TestTemplateGoodbye(t *testing.T) {
	for _, c := range []struct {
		g    GoodbyeState
		want string
	}{
		{GoodbyeState{CallMe: "Luiz", Language: "English"}, "All quiet. Bye Luiz, talk soon."},
		{GoodbyeState{Language: "English"}, "All quiet. Bye, talk soon."},
		{GoodbyeState{CallMe: "Luiz", Language: "English", Working: []WorkItem{{Name: "vita", Task: "run the tests"}}, Closes: []string{"api"}},
			"Okay, bye Luiz. Vita is still working and a close is waiting for you."},
		{GoodbyeState{CallMe: "Luiz", Language: "English",
			Working: []WorkItem{{Name: "vita"}, {Name: "api"}, {Name: "docs"}},
			Closes:  []string{"a", "b"}, Starts: []string{"c"}, Questions: []string{"d"},
			DueSoon: []DueItem{{Channel: "nightly", Minutes: 20}}, Lost: []string{"lab"}},
			"Okay, bye Luiz. 3 sessions are still working, 2 closes, a start and a question are waiting for you, a scheduled task in nightly starts in 20 minutes and the lab machine is out of reach."},
		{GoodbyeState{CallMe: "Luiz", Language: "English", Queued: 2}, "Okay, bye Luiz. 2 tasks are queued."},
		{GoodbyeState{CallMe: "Luiz", Language: "English", Channels: []string{"docs"}}, "Okay, bye Luiz. A new channel is waiting for you."},
		{GoodbyeState{CallMe: "Luiz", Language: "Portuguese"}, "Tudo tranquilo. Tchau, Luiz, até logo."},
		{GoodbyeState{CallMe: "Luiz", Language: "pt-BR", Working: []WorkItem{{Name: "vita"}}, Closes: []string{"api"}},
			"Certo, tchau, Luiz. Vita ainda está trabalhando e um pedido para fechar espera por você."},
	} {
		got := templateGoodbye(c.g)
		if got != c.want {
			t.Errorf("template:\n got  %q\n want %q", got, c.want)
		}
		if n := len([]rune(got)); n > maxGoodbyeLine {
			t.Errorf("%q is %d characters", got, n)
		}
	}
	// Too much to say: the later parts go, the line stays under the cap.
	long := strings.Repeat("x", 60)
	g := GoodbyeState{CallMe: "Luiz", Working: []WorkItem{{Name: long}, {Name: long + "y"}},
		Closes: []string{"a"}, Lost: []string{long + "z"}, Queued: 3}
	if got := templateGoodbye(g); len([]rune(got)) > maxGoodbyeLine || strings.Contains(got, "reach") {
		t.Errorf("not cut: %q (%d)", got, len([]rune(got)))
	}
}

// lostHub is fakeHub with one machine set up and one out of reach.
type lostHub struct{ *fakeHub }

func (l lostHub) ListMain() []machines.MainView {
	return []machines.MainView{{Name: "lab", State: machines.StateOnline}, {Name: "pi5", State: machines.StateReconnecting},
		{Name: "new", State: machines.StateUntrusted}}
}

func TestGoodbyeStateFromLiveState(t *testing.T) {
	s, h, m, _ := withMain(t)
	s.SetProfile(ProfileUpdate{Name: ptr("Luiz")})
	s.cfg.Machines = lostHub{&fakeHub{h: newFakeHost(), online: true}}
	vita, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	api, _ := s.StartSession("fake", t.TempDir(), "api", luiz)
	quiet, _ := s.StartSession("fake", t.TempDir(), "quiet", luiz)
	asks, _ := s.StartSession("fake", t.TempDir(), "asks", luiz)
	s.StartSession("project", configureTestProject(t, s), "docs", mainCaller) // a pending start
	h.set(vita.Terminal, "> ")
	h.set(api.Terminal, "> ")
	h.set(quiet.Terminal, "> ")
	s.Tick()
	s.Send(vita.ID, "run the whole test suite and fix the flaky login test please")
	s.Tick() // delivered: running
	h.set(vita.Terminal, "WORKING")
	s.Tick()
	s.RequestStop(api.ID, "merged", mainCaller)
	h.set(asks.Terminal, "Allow? (y/n)")
	s.Tick()
	s.mu.Lock()
	soon, later := time.Now().Add(20*time.Minute), time.Now().Add(3*time.Hour)
	s.reg.Channels = append(s.reg.Channels, &Channel{ID: "c1", Name: "nightly"}, &Channel{ID: "c2", Name: "ideas", Pending: true})
	s.reg.Plans = append(s.reg.Plans,
		&Plan{ID: "sc1", Channel: "c1", Steps: []*Step{{ID: "s1", Text: "check the backups"}}, Trigger: Trigger{Kind: TrigEvery, Every: "1h", NextRun: &soon}},
		&Plan{ID: "sc2", Channel: "c1", Steps: []*Step{{ID: "s1", Text: "much later"}}, Trigger: Trigger{Kind: TrigEvery, Every: "6h", NextRun: &later}},
		&Plan{ID: "sc3", Channel: "c1", Steps: []*Step{{ID: "s1", Text: "paused"}}, Trigger: Trigger{Kind: TrigEvery, Every: "1h", NextRun: &soon}, Paused: true})
	s.reg.Tasks = append(s.reg.Tasks, &Task{ID: "tq", Channel: "c1", Text: "queued work", Status: TaskQueued})
	g := s.goodbyeStateLocked(m.ID, time.Now())
	s.mu.Unlock()

	if g.CallMe != "Luiz" || g.Language != "English" {
		t.Fatalf("profile: %+v", g)
	}
	if len(g.Working) != 1 || g.Working[0].Name != "vita" || g.Working[0].Task != "run the whole test suite and fix the …" {
		t.Fatalf("working: %+v", g.Working)
	}
	if strings.Join(g.Closes, ",") != "api" || strings.Join(g.Starts, ",") != "docs" ||
		strings.Join(g.Channels, ",") != "ideas" || strings.Join(g.Questions, ",") != "asks" {
		t.Fatalf("waiting: %+v", g)
	}
	if g.Queued != 1 || len(g.DueSoon) != 1 || g.DueSoon[0].Channel != "nightly" || g.DueSoon[0].Minutes != 20 {
		t.Fatalf("queued and due: %d %+v", g.Queued, g.DueSoon)
	}
	if strings.Join(g.Lost, ",") != "pi5" {
		t.Fatalf("lost machines: %+v", g.Lost)
	}
	for _, n := range g.names() {
		if n == "quiet" || n == "main" {
			t.Fatalf("%q is mentioned, but nothing goes on there", n)
		}
	}
}

// fakeFarewell answers line after delay, or err.
type fakeFarewell struct {
	mu    sync.Mutex
	line  string
	err   error
	delay time.Duration
	got   []GoodbyeState
}

func (f *fakeFarewell) Farewell(ctx context.Context, g GoodbyeState) (string, error) {
	f.mu.Lock()
	f.got = append(f.got, g)
	f.mu.Unlock()
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return f.line, f.err
}

func TestGoodbyeLineModelAndFallback(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	s.StartSession("fake", t.TempDir(), "vita", luiz)
	s.StartSession("fake", t.TempDir(), "secret-project", luiz)
	s.cfg.GoodbyeTimeout = 50 * time.Millisecond
	busy := GoodbyeState{CallMe: "Luiz", Language: "English", Working: []WorkItem{{Name: "vita", Task: "run the tests"}}}
	quiet := GoodbyeState{CallMe: "Luiz", Language: "English"}
	tmplBusy, tmplQuiet := templateGoodbye(busy), templateGoodbye(quiet)

	for _, c := range []struct {
		why  string
		f    *fakeFarewell
		g    GoodbyeState
		want string
	}{
		{"the model's line", &fakeFarewell{line: "Okay, bye Luiz. Vita is still on the tests."}, busy, "Okay, bye Luiz. Vita is still on the tests."},
		{"quotes and spaces trimmed", &fakeFarewell{line: "  \"All quiet. Bye Luiz,\n talk soon.\"  "}, quiet, "All quiet. Bye Luiz, talk soon."},
		{"an error", &fakeFarewell{err: errors.New("boom")}, busy, tmplBusy},
		{"too slow", &fakeFarewell{line: "Bye Luiz.", delay: time.Second}, busy, tmplBusy},
		{"empty", &fakeFarewell{line: "  "}, quiet, tmplQuiet},
		{"too long", &fakeFarewell{line: "Bye Luiz. " + strings.Repeat("Vita is working. ", 0) + strings.Repeat("word ", 50)}, busy, tmplBusy},
		{"three sentences", &fakeFarewell{line: "Bye Luiz. Vita works. Sleep well."}, busy, tmplBusy},
		{"invents a session", &fakeFarewell{line: "Bye Luiz. Vita and secret-project are still working."}, busy, tmplBusy},
		{"invents work when quiet", &fakeFarewell{line: "Bye Luiz, vita is still running."}, quiet, tmplQuiet},
		{"busy words when quiet", &fakeFarewell{line: "Bye Luiz, something is still running."}, quiet, tmplQuiet},
		{"markup", &fakeFarewell{line: "**Bye Luiz.**"}, quiet, tmplQuiet},
	} {
		s.cfg.Farewell = c.f
		start := time.Now()
		got := s.goodbyeLine(c.g)
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.why, got, c.want)
		}
		if took := time.Since(start); took > 500*time.Millisecond {
			t.Errorf("%s: took %v", c.why, took)
		}
	}
	// No model at all: the template.
	s.cfg.Farewell = nil
	if got := s.goodbyeLine(busy); got != tmplBusy {
		t.Fatalf("no model: %q", got)
	}
}

func TestVoiceGoodbyeEndsTheConversation(t *testing.T) {
	s, h, m, _ := withMain(t)
	s.SetProfile(ProfileUpdate{Name: ptr("Luiz")})
	vita, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	other, _ := s.StartSession("fake", t.TempDir(), "other", luiz)
	f := &fakeFarewell{line: "Okay, bye Luiz. Vita is still working on the tests."}
	s.cfg.Farewell = f
	h.set(vita.Terminal, "> ")
	s.Tick()
	s.Send(vita.ID, "run the tests")
	s.Tick()

	// Outside a conversation, "bye" is an ordinary message: typed,
	// dictated, or said to a worker.
	if tk, _ := s.Send(m.ID, "bye"); tk.Status != TaskQueued {
		t.Fatalf("typed bye consumed: %+v", tk)
	}
	if tk, _ := s.SendSpoken(m.ID, "bye"); tk.Status != TaskQueued {
		t.Fatalf("dictated bye consumed: %+v", tk)
	}
	if tk, _ := s.SendConversation(other.ID, "bye"); tk.Status != TaskQueued {
		t.Fatalf("a worker's bye consumed: %+v", tk)
	}
	// A longer sentence with bye in it goes to the main session.
	if tk, _ := s.SendConversation(m.ID, "say bye to the vita worker"); tk.Status != TaskQueued {
		t.Fatalf("a request was consumed: %+v", tk)
	}
	if len(eventsOf(t, s, "voice.end")) != 0 || len(f.got) != 0 {
		t.Fatal("something ended the conversation early")
	}

	tk, err := s.SendConversation(m.ID, "Okay, bye Luiz.")
	if err != nil {
		t.Fatal(err)
	}
	line := "Okay, bye Luiz. Vita is still working on the tests."
	if tk.Status != TaskDone || !tk.Voice || tk.Text != "Okay, bye Luiz." || tk.Reply != line || tk.Session != m.ID {
		t.Fatalf("goodbye task: %+v", tk)
	}
	if len(f.got) != 1 || len(f.got[0].Working) != 1 || f.got[0].Working[0].Name != "vita" || f.got[0].CallMe != "Luiz" {
		t.Fatalf("the model got: %+v", f.got)
	}
	// speak, task.done, then voice.end, in that order.
	var order []string
	for _, e := range recordedEvents(t, s) {
		if e.Task == tk.ID {
			order = append(order, e.Type)
		}
	}
	if strings.Join(order, " ") != "speak task.done voice.end" {
		t.Fatalf("events: %v", order)
	}
	end := eventsOf(t, s, "voice.end")
	if len(end) != 1 || end[0].Session != m.ID || end[0].Status != "goodbye" || !strings.Contains(end[0].Text, line) {
		t.Fatalf("voice.end: %+v", end)
	}
	if !forMain(end[0]) {
		t.Fatal("the main session can't see voice.end")
	}
	// Never pasted to the main session.
	h.set(m.Terminal, "> ")
	for range 3 {
		s.Tick()
	}
	for _, p := range h.pasted {
		if strings.Contains(p, "Okay, bye Luiz.") {
			t.Fatalf("the goodbye was pasted to main: %q", p)
		}
	}
	// The worker keeps running: goodbye ends the talk, not the work.
	if x, _ := s.Session(vita.ID); !x.live() {
		t.Fatal("goodbye stopped a worker")
	}
}

func TestVoiceApprovalComesBeforeGoodbye(t *testing.T) {
	s, _, m, _ := withMain(t)
	s.cfg.Farewell = &fakeFarewell{err: errors.New("no model")}
	w, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	s.RequestStop(w.ID, "", mainCaller)

	tk, _ := s.SendConversation(m.ID, "allow")
	if tk.Status != TaskDone || !strings.HasPrefix(tk.Reply, "Approved") {
		t.Fatalf("approval in a conversation: %+v", tk)
	}
	if len(eventsOf(t, s, "voice.approved")) != 1 || len(eventsOf(t, s, "voice.end")) != 0 {
		t.Fatal("an approval ended the conversation")
	}
	// With the close answered, nothing is left: a quiet goodbye.
	tk, _ = s.SendConversation(m.ID, "ok bye")
	if tk.Status != TaskDone || tk.Reply != "All quiet. Bye, talk soon." {
		t.Fatalf("goodbye after approval: %+v", tk)
	}
}

func TestVoiceCallEndClarificationLeavesMainApprovalPending(t *testing.T) {
	s, h, m, _ := withMain(t)
	w, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	s.RequestStop(w.ID, "", mainCaller)

	words := "No, it is fine that we can’t finish the call."
	task, err := s.SendConversation(m.ID, words)
	if err != nil || task.Status != TaskDone || task.HungUp || !strings.Contains(task.Reply, "Did you mean to end the call?") {
		t.Fatalf("call clarification: %+v %v", task, err)
	}
	if len(eventsOf(t, s, "voice.end")) != 0 || len(eventsOf(t, s, "voice.approved")) != 0 {
		t.Fatal("the clarification affected the call or approval")
	}
	h.set(m.Terminal, "> ")
	for range 3 {
		s.Tick()
	}
	for _, paste := range h.pasted {
		if strings.Contains(paste, words) {
			t.Fatalf("the ambiguous words were pasted to main: %q", paste)
		}
	}
	if approval, err := s.SendConversation(m.ID, "allow"); err != nil || !strings.HasPrefix(approval.Reply, "Approved") {
		t.Fatalf("the approval did not stay pending: %+v %v", approval, err)
	}
	if end, err := s.SendConversation(m.ID, "We can finish the call."); err != nil || !end.HungUp {
		t.Fatalf("the explicit request did not end the call: %+v %v", end, err)
	}
}

func TestVoiceCallEndClarificationOnlyMatchesShortAmbiguity(t *testing.T) {
	for _, phrase := range []string{"Okay, we can't end the call, thank you.", "Não podemos encerrar a ligação."} {
		if line := voiceCallEndClarification(phrase); line == "" {
			t.Errorf("%q was not clarified", phrase)
		}
	}
	for _, phrase := range []string{"don't end the call", "we can't finish the call until tomorrow", "can't finish the call notes", "end the call", "thank you", "allow"} {
		if line := voiceCallEndClarification(phrase); line != "" {
			t.Errorf("%q was clarified: %q", phrase, line)
		}
	}
}

func TestVoiceGoodbyeAPI(t *testing.T) {
	s, _, m, store := withMain(t)
	s.SetProfile(ProfileUpdate{Name: ptr("Luiz")})
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	api := s.Handler()
	send := func(tok string, body map[string]any) Task {
		var b bytes.Buffer
		_ = json.NewEncoder(&b).Encode(body)
		r := httptest.NewRequest("POST", "/sessions/"+m.ID+"/messages", &b)
		r.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, r)
		var out Task
		_ = json.NewDecoder(rec.Body).Decode(&out)
		return out
	}
	if tk := send(mainTok, map[string]any{"text": "bye", "voice": true, "conversation": true}); tk.Status != TaskQueued {
		t.Fatalf("main's flags ended a conversation: %+v", tk)
	}
	if tk := send(ownerTok, map[string]any{"text": "bye", "conversation": true}); tk.Status != TaskQueued {
		t.Fatalf("typed text ended a conversation: %+v", tk)
	}
	if tk := send(ownerTok, map[string]any{"text": "bye", "voice": true}); tk.Status != TaskQueued {
		t.Fatalf("dictation ended a conversation: %+v", tk)
	}
	if tk := send(ownerTok, map[string]any{"text": "bye", "voice": true, "conversation": true}); tk.Status != TaskDone || tk.Reply != "All quiet. Bye Luiz, talk soon." {
		t.Fatalf("his goodbye: %+v", tk)
	}
}

// endCallOutbox writes the main session's end_call (TN-503) to a
// session's outbox, as the tool does.
func endCallOutbox(t *testing.T, s *Server, id string, lines ...string) {
	t.Helper()
	sess, _ := s.Session(id)
	if sess.Outbox == "" {
		t.Fatalf("%s has no outbox", id)
	}
	f, err := os.OpenFile(filepath.Join(sess.Outbox, "outbox.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, l := range lines {
		f.WriteString(l + "\n")
	}
}

// taskOf reads a task back.
func taskOf(t *testing.T, s *Server, id string) Task {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, tk := range s.reg.Tasks {
		if tk.ID == id {
			return *tk
		}
	}
	t.Fatalf("no task %s", id)
	return Task{}
}

// The main session's end_call (TN-503): on a turn of a voice
// conversation, the server says the goodbye line as that turn's reply and
// ends the conversation, exactly as for a spoken goodbye.
func TestEndCallEndsTheConversationItCameFrom(t *testing.T) {
	s, h, m, _ := withMain(t)
	s.SetProfile(ProfileUpdate{Name: ptr("Luiz")})
	vita, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	f := &fakeFarewell{line: "Okay, bye Luiz. Vita is still working on the tests."}
	s.cfg.Farewell = f
	h.set(vita.Terminal, "> ")
	s.Tick()
	s.Send(vita.ID, "run the tests")
	s.Tick()

	// Words the rule doesn't catch reach the main session as a turn.
	tk, err := s.SendConversation(m.ID, "alright, I think we can wrap this up now")
	if err != nil || tk.Status != TaskQueued || !tk.Conversation {
		t.Fatalf("turn: %+v %v", tk, err)
	}
	h.set(m.Terminal, "> ")
	s.Tick() // delivered
	h.set(m.Terminal, "WORKING")
	s.Tick()
	if len(eventsOf(t, s, "voice.end")) != 0 {
		t.Fatal("ended before end_call")
	}

	// It calls end_call and its turn ends at once.
	endCallOutbox(t, s, m.ID, `{"end_call":true,"time":1}`)
	h.set(m.Terminal, "> ")
	s.Tick()
	s.Tick()

	line := "Okay, bye Luiz. Vita is still working on the tests."
	got := taskOf(t, s, tk.ID)
	if got.Status != TaskDone || got.Reply != line {
		t.Fatalf("the turn: %+v", got)
	}
	var order []string
	for _, e := range recordedEvents(t, s) {
		if e.Task == tk.ID && (e.Type == "speak" || e.Type == "task.done" || e.Type == "voice.end") {
			order = append(order, e.Type)
		}
	}
	if strings.Join(order, " ") != "speak task.done voice.end" {
		t.Fatalf("events: %v", order)
	}
	end := eventsOf(t, s, "voice.end")
	if len(end) != 1 || end[0].Session != m.ID || end[0].Status != "goodbye" || !strings.Contains(end[0].Text, line) ||
		!strings.Contains(end[0].Text, "end_call") {
		t.Fatalf("voice.end: %+v", end)
	}
	if len(f.got) != 1 || len(f.got[0].Working) != 1 {
		t.Fatalf("the model got: %+v", f.got)
	}
	// A second end_call has no conversation left to end.
	endCallOutbox(t, s, m.ID, `{"end_call":true,"time":2}`)
	s.Tick()
	if n := len(eventsOf(t, s, "voice.end")); n != 1 {
		t.Fatalf("%d voice.end", n)
	}
	if x, _ := s.Session(vita.ID); !x.live() {
		t.Fatal("end_call stopped a worker")
	}
}

// It said its reply first, then end_call: the line follows as its own
// entry and the conversation still ends.
func TestEndCallAfterSpeak(t *testing.T) {
	s, h, m, _ := withMain(t)
	s.cfg.Farewell = &fakeFarewell{err: errors.New("no model")}
	tk, _ := s.SendConversation(m.ID, "ok I think that's everything for today then")
	h.set(m.Terminal, "> ")
	s.Tick()
	h.set(m.Terminal, "WORKING")
	s.Tick()
	endCallOutbox(t, s, m.ID, `{"text":"Sure, Luiz."}`, `{"end_call":true}`)
	s.Tick()
	if got := taskOf(t, s, tk.ID); got.Reply != "Sure, Luiz." {
		t.Fatalf("the turn: %+v", got)
	}
	end := eventsOf(t, s, "voice.end")
	if len(end) != 1 || end[0].Task == tk.ID {
		t.Fatalf("voice.end: %+v", end)
	}
	if got := taskOf(t, s, end[0].Task); got.Reply != "All quiet. Bye, talk soon." || got.Session != m.ID {
		t.Fatalf("the goodbye: %+v", got)
	}
}

// end_call ends only a voice conversation, from the turn it came from:
// never on a typed or dictated turn, and never from a worker.
func TestEndCallOnlyInAConversation(t *testing.T) {
	s, h, m, _ := withMain(t)
	s.cfg.Farewell = &fakeFarewell{err: errors.New("no model")}

	// No turn at all.
	h.set(m.Terminal, "> ")
	s.Tick()
	endCallOutbox(t, s, m.ID, `{"end_call":true}`)
	s.Tick()
	// A typed turn, then a dictated one.
	for _, send := range []func(string, string) (Task, error){s.Send, s.SendSpoken} {
		tk, _ := send(m.ID, "we can wrap this up")
		h.set(m.Terminal, "> ")
		s.Tick()
		h.set(m.Terminal, "WORKING")
		s.Tick()
		endCallOutbox(t, s, m.ID, `{"end_call":true}`)
		h.set(m.Terminal, "> ")
		s.Tick()
		s.Tick()
		if got := taskOf(t, s, tk.ID); got.Reply != "" {
			t.Fatalf("a goodbye on a turn outside a conversation: %+v", got)
		}
	}
	// A worker's outbox.
	w, _ := s.StartSession("boxed", t.TempDir(), "vita", luiz)
	h.set(w.Terminal, "> ")
	s.Tick()
	s.SendConversation(w.ID, "we can wrap this up")
	s.Tick()
	endCallOutbox(t, s, w.ID, `{"end_call":true}`)
	s.Tick()
	if n := len(eventsOf(t, s, "voice.end")); n != 0 {
		t.Fatalf("%d voice.end", n)
	}
}

func TestSpokenGoodbyeClosesOnlyItsChannelConversation(t *testing.T) {
	s, _, p, _ := boxedPlan(t)
	if _, err := s.CreateChannel("follow-up", t.TempDir(), "", "boxed", luiz); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSchedule(ScheduleSpec{Channel: "follow-up", Text: "follow up", On: "done:ops"}, luiz); err != nil {
		t.Fatal(err)
	}
	words := "No, that's fine, thank you. We can finish the call"
	if dictated, err := s.SendChannelSpoken(p.Channel, words, "", "", luiz); err != nil || dictated.Status != TaskQueued {
		t.Fatalf("dictation: %+v %v", dictated, err)
	}
	a := newAPICaller(t, s)
	for plan, path := range map[string]string{"": "/channels/" + p.Channel + "/tasks", p.ID: "/plans/" + p.ID + "/messages"} {
		code, body := a.do(a.owner, "POST", path, map[string]any{"text": words, "voice": true, "conversation": true})
		var result Task
		if err := json.Unmarshal([]byte(body), &result); err != nil || code != 200 {
			t.Fatalf("voice turn: %d %s", code, body)
		}
		if result.Status != TaskDone || result.Reply == "" || result.Channel != p.Channel || result.Plan != plan || !result.HungUp {
			t.Fatalf("goodbye was queued as work: %+v", result)
		}
		var order []string
		for _, e := range recordedEvents(t, s) {
			if e.Task == result.ID {
				if e.Channel != p.Channel || e.Plan != plan {
					t.Fatalf("unscoped goodbye event: %+v", e)
				}
				order = append(order, e.Type)
			}
		}
		if strings.Join(order, " ") != "speak task.done voice.end" {
			t.Fatalf("goodbye event order: %v", order)
		}
	}
	for _, task := range s.reg.Tasks {
		if task.Text == "follow up" {
			t.Fatal("goodbye triggered scheduled work")
		}
	}
}

func TestChannelCallEndClarificationStaysInTheConversation(t *testing.T) {
	s, h, p, _ := boxedPlan(t)
	words := "No, it is fine that we can’t finish the call."
	a := newAPICaller(t, s)
	for plan, path := range map[string]string{"": "/channels/" + p.Channel + "/tasks", p.ID: "/plans/" + p.ID + "/messages"} {
		code, body := a.do(a.owner, "POST", path, map[string]any{"text": words, "voice": true, "conversation": true})
		var task Task
		if err := json.Unmarshal([]byte(body), &task); err != nil || code != 200 {
			t.Fatalf("voice turn: %d %s", code, body)
		}
		if task.Status != TaskDone || task.HungUp || task.Channel != p.Channel || task.Plan != plan ||
			!strings.Contains(task.Reply, "Did you mean to end the call?") {
			t.Fatalf("call clarification: %+v", task)
		}
		var order []string
		for _, e := range recordedEvents(t, s) {
			if e.Task == task.ID {
				if e.Channel != p.Channel || e.Plan != plan {
					t.Fatalf("unscoped clarification event: %+v", e)
				}
				order = append(order, e.Type)
			}
		}
		if strings.Join(order, " ") != "speak task.done" {
			t.Fatalf("clarification event order: %v", order)
		}
	}
	s.Tick()
	for _, paste := range h.pasted {
		if strings.Contains(paste, words) {
			t.Fatalf("the ambiguous words were pasted to a worker: %q", paste)
		}
	}
}

func TestWorkerEndCallIsScopedToItsActiveVoiceTurn(t *testing.T) {
	s, h, p, sess := boxedPlan(t)
	s.Speak(sess.ID, "planning")
	h.set(sess.Terminal, "> ")
	turn, err := s.SendPlanMessage(p.ID, "okay I think we can wrap this up now", true, true, luiz)
	if err != nil {
		t.Fatal(err)
	}
	tick(s)
	if got := taskOf(t, s, turn.ID); got.Status != TaskRunning || got.Session != sess.ID {
		t.Fatalf("voice turn did not run: %+v", got)
	}
	if !strings.Contains(h.pasted[len(h.pasted)-1], "switchboard end_call "+turn.ID) {
		t.Fatal("the voice turn did not tell the worker how to end it")
	}
	for _, id := range []string{"", "other-task"} {
		endCallOutbox(t, s, sess.ID, `{"end_call":true,"task":`+strconv.Quote(id)+`}`)
		tick(s)
	}
	if len(eventsOf(t, s, "voice.end")) != 0 {
		t.Fatal("an unscoped end_call ended the turn")
	}
	if _, err := exec.LookPath("python3"); err == nil {
		if out, err := tool(t, s, sess, "end_call", turn.ID); err != nil || out != "end_call requested." {
			t.Fatalf("worker command: %q %v", out, err)
		}
	} else {
		endCallOutbox(t, s, sess.ID, `{"end_call":true,"task":`+strconv.Quote(turn.ID)+`}`)
	}
	tick(s)
	endCallOutbox(t, s, sess.ID, `{"end_call":true,"task":`+strconv.Quote(turn.ID)+`}`)
	tick(s)
	end := eventsOf(t, s, "voice.end")
	if len(end) != 1 || end[0].Task != turn.ID || end[0].Channel != p.Channel || end[0].Plan != p.ID {
		t.Fatalf("the worker did not end exactly its own voice turn: %+v", end)
	}
}
