package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/mcpconn"
	"switchboard/internal/native"
)

type testAssistant func(string, func(string, json.RawMessage) (string, error)) (string, error)

func (f testAssistant) Answer(_ context.Context, in string, call func(string, json.RawMessage) (string, error)) (string, error) {
	return f(in, call)
}

func TestChannelAssistantWhileWorkerBusy(t *testing.T) {
	s, _, p, sess := boxedPlan(t)
	original := s.channelRunningLocked(p.Channel)
	if original == nil {
		t.Fatal("worker not running")
	}
	started, release := make(chan struct{}), make(chan struct{})
	s.cfg.ChannelAssistant = testAssistant(func(in string, call func(string, json.RawMessage) (string, error)) (string, error) {
		if strings.Contains(in, "list first") && !strings.Contains(in, "next question") {
			close(started)
			<-release
			if _, err := call("read_task", json.RawMessage(`{"task":"wrong"}`)); err == nil {
				t.Error("accessed unrelated task")
			}
			return call("edit_task", json.RawMessage(`{"edit_op":"add","text":"Check staging","why":"owner requested"}`))
		}
		if !strings.Contains(in, "added step") {
			t.Errorf("missing prior result: %s", in)
		}
		return call("read_task", json.RawMessage("{}"))
	})
	one, err := s.SendPlanMessage(p.ID, "list first", true, true, luiz)
	if err != nil || !one.Assistant || one.Session != "" {
		t.Fatalf("turn %+v %v", one, err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("blocked behind worker")
	}
	two, err := s.SendPlanMessage(p.ID, "next question", true, true, luiz)
	close(release)
	s.WaitVoice()
	if err != nil || !two.Assistant {
		t.Fatalf("second turn %+v %v", two, err)
	}
	if s.channelRunningLocked(p.Channel) != original || original.Status != TaskRunning || s.runningTaskLocked(sess.ID) != original {
		t.Fatal("worker changed")
	}
	if got := s.taskLocked(two.ID); got.Status != TaskDone || !strings.Contains(got.Reply, "Check staging") {
		t.Fatalf("bad answer: %+v", got)
	}
}

func assistantChannel(t *testing.T) *Server {
	t.Helper()
	s := newChannelServer(t, newFakeHost())
	s.reg.Channels = append(s.reg.Channels, &Channel{ID: "ch", Name: "ops", Agent: "codex", Dir: t.TempDir()})
	s.cfg.ChannelAssistant = testAssistant(func(in string, call func(string, json.RawMessage) (string, error)) (string, error) {
		if strings.Contains(in, "unavailable") {
			return "", errors.New("private failure")
		}
		return call("propose_worker", json.RawMessage(`{"objective":"Run the repository tests for the Android sign-in flow"}`))
	})
	return s
}
func assistantSend(t *testing.T, s *Server, text string) *Task {
	t.Helper()
	turn, err := s.SendChannel("ch", text, "", "", luiz)
	if err != nil || !turn.Assistant {
		t.Fatalf("%+v %v", turn, err)
	}
	s.WaitVoice()
	return s.taskLocked(turn.ID)
}

func TestChannelAssistantQueueAndFailure(t *testing.T) {
	s := assistantChannel(t)
	turn := assistantSend(t, s, "run the tests")
	if turn.Status != TaskWaiting || s.nextChannelTaskLocked("ch", s.now()) != nil {
		t.Fatal(turn)
	}
	cards := s.delegationCards()
	if len(cards) != 1 || !strings.Contains(cards[0].Detail, turn.Delegation.Objective) {
		t.Fatal(cards)
	}
	id := cards[0].ID
	if _, err := s.AnswerAction(id, true, true); err == nil {
		t.Fatal("approved by voice")
	}
	if _, err := s.AnswerAction(id, true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AnswerAction(id, true, false); err == nil {
		t.Fatal("approved twice")
	}
	if s.nextChannelTaskLocked("ch", s.now()) != turn || turn.Delegation.State != "queued" || turn.Assistant {
		t.Fatal(turn)
	}
	if got := assistantSend(t, s, "unavailable"); got.Status != TaskFailed || strings.Contains(got.Note, "private") {
		t.Fatal(got)
	}
	if len(s.reg.Tasks) != 2 {
		t.Fatal("duplicated dispatch")
	}
}

func TestChannelAssistantIncidentReplay(t *testing.T) {
	s := assistantChannel(t)
	sess := &Session{ID: "worker", Agent: "codex", Status: SessBusy, Channel: "ch", Dir: s.reg.Channels[0].Dir, ChannelRestricted: true}
	s.reg.Sessions = append(s.reg.Sessions, sess)
	original := &Task{ID: "original", Text: "merge the results into main", Status: TaskRunning, Session: sess.ID, Channel: "ch", Origin: OriginLuiz}
	s.reg.Tasks = append(s.reg.Tasks, original)
	calls := 0
	s.cfg.ChannelAssistant = testAssistant(func(in string, call func(string, json.RawMessage) (string, error)) (string, error) {
		calls++
		if calls == 1 {
			return call("offer_status", nil)
		}
		return call("propose_worker", json.RawMessage(`{"objective":"Publish the branch to main"}`))
	})
	question := assistantSend(t, s, "How is the merge going?")
	if question.Question == nil {
		t.Fatal(question)
	}
	for _, word := range []string{"Please.", "Yes.", "Go ahead", "Yes please", "sim", "Okay, sounds good.", "do both", "pode fazer", "approve", "no"} {
		turn, err := s.sendChannelSpoken("ch", word, "", "", luiz, "", true, false)
		if err != nil {
			t.Fatal(err)
		}
		s.WaitVoice()
		got := s.taskLocked(turn.ID)
		if !got.Assistant || got.Status != TaskDone || got.Delegation != nil || got.Session != "" {
			t.Fatal(got)
		}
		if word == "Please." && (got.AnswerTo != question.ID || !strings.Contains(got.Reply, "busy")) {
			t.Fatal(got)
		}
	}
	sess.Status = SessIdle
	original.Status = TaskDone
	if _, err := s.Send(sess.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	s.WaitVoice()
	if calls != 1 || len(s.delegationCards()) != 0 || s.nextChannelTaskLocked("ch", s.now()) != nil {
		t.Fatal("a confirmation reached the model or worker")
	}
}

func TestChannelAssistantSocialReplies(t *testing.T) {
	s := assistantChannel(t)
	cleaner := &fakeCleaner{answer: "NONE"}
	s.cfg.Cleaner = cleaner
	s.reg.Tasks = append(s.reg.Tasks, &Task{ID: "prior", Assistant: true, Origin: OriginLuiz, Channel: "ch", Status: TaskDone,
		Reply: strings.Repeat("Earlier work remains available in the channel transcript. ", 14)})
	s.cfg.ChannelAssistant = testAssistant(func(_ string, _ func(string, json.RawMessage) (string, error)) (string, error) {
		t.Error("social reply reached the model")
		return "unexpected model reply", nil
	})
	for _, test := range []struct{ text, reply string }{
		{"Okay, that's fine, thank you.", "You're welcome."},
		{"Thank you.", "You're welcome."},
		{"Okay, sounds good.", "Okay."},
		{"Tá bom, muito obrigada!", "De nada."},
		{"Ok, valeu.", "De nada."},
		{"Beleza.", "Tudo bem."},
	} {
		turn, err := s.sendChannelSpoken("ch", test.text, "", "", luiz, "", true, false)
		if err != nil {
			t.Fatal(err)
		}
		s.WaitVoice()
		got := s.taskLocked(turn.ID)
		speak, ok := lastOf(t, s, "speak")
		if got.Status != TaskDone || got.Reply != test.reply || got.Delegation != nil || got.Question != nil || got.HungUp || !ok || speak.Task != got.ID || speak.Text != test.reply {
			t.Errorf("%q produced task %+v and speech %+v", test.text, got, speak)
		}
	}
	if got := cleaner.calls(); len(got) != 0 {
		t.Errorf("social replies reached voice cleanup: %+v", got)
	}
	for _, text := range []string{"Thank you, what happened to the tests?", "Okay, run the tests again.", "Valeu, pode verificar os testes?"} {
		if line, _ := channelAcknowledgment(text); line != "" {
			t.Errorf("request %q was classified as social", text)
		}
	}
}

func TestChannelAssistantVoiceKeepsChatDetails(t *testing.T) {
	s := assistantChannel(t)
	const chat = "The tests passed.\n\n## Test results\n\n" +
		"- Login and logout both passed.\n- The refresh token was accepted.\n- No retries were needed."
	const answer = "**The tests passed.** The refresh token was accepted. No retries were needed."
	s.cfg.ChannelAssistant = testAssistant(func(_ string, _ func(string, json.RawMessage) (string, error)) (string, error) {
		b, err := json.Marshal(Reply{Text: chat, Spoken: answer})
		return "```json\n" + string(b) + "\n```", err
	})
	for _, test := range []struct{ prompt, speech string }{
		{"What happened with the tests?", "The tests passed."},
		{"Give me all the details about the tests.", "The tests passed."},
	} {
		turn, err := s.sendChannelSpoken("ch", test.prompt, "", "", luiz, "", true, false)
		if err != nil {
			t.Fatal(err)
		}
		s.WaitVoice()
		got := s.taskLocked(turn.ID)
		event, ok := lastOf(t, s, "speak")
		if got.Reply != chat || got.Spoken != test.speech || !ok || event.Task != got.ID || event.Text != test.speech {
			t.Errorf("%q produced task %+v and speech %+v", test.prompt, got, event)
		}
	}
}

func TestChannelAssistantVoiceMalformedReply(t *testing.T) {
	s := assistantChannel(t)
	const answer = `{"text":"The tests passed.","spoken":`
	s.cfg.ChannelAssistant = testAssistant(func(_ string, _ func(string, json.RawMessage) (string, error)) (string, error) {
		return answer, nil
	})
	turn, err := s.sendChannelSpoken("ch", "Did the tests pass?", "", "", luiz, "", true, false)
	if err != nil {
		t.Fatal(err)
	}
	s.WaitVoice()
	got := s.taskLocked(turn.ID)
	event, ok := lastOf(t, s, "speak")
	if got.Reply != "I couldn't read the response. Please try again." || got.Spoken != "" || !ok || event.Task != got.ID || event.Text != got.Reply {
		t.Fatalf("malformed reply produced task %+v and speech %+v", got, event)
	}
}

func TestChannelDelegationVoiceKeepsFullReply(t *testing.T) {
	s := assistantChannel(t)
	sess := &Session{ID: "worker", Agent: "codex", Status: SessBusy, Channel: "ch"}
	turn := &Task{ID: "assignment", Delegation: &ChannelDelegation{State: "delivered"}, Status: TaskRunning, sawBusy: true, Session: sess.ID, Channel: "ch"}
	s.reg.Sessions = append(s.reg.Sessions, sess)
	s.reg.Tasks = append(s.reg.Tasks, turn)
	const headline = "The build failed. Production deployment needs review."
	answer := "**The build failed.** Production deployment needs review.\n\n## Build log\n\n" + strings.Repeat("The build report is available in the transcript.\n", 12)
	s.signalLocked(sess, native.Signal{Kind: "idle", Final: answer})
	event, ok := lastOf(t, s, "speak")
	if turn.Status != TaskDone || turn.Final != answer || turn.Reply != answer || turn.Spoken != headline || !ok || event.Task != turn.ID || event.Text != turn.Spoken {
		t.Fatalf("worker completion produced task %+v and speech %+v", turn, event)
	}
}

func TestChannelSpeechPreservesLongAnswersAndCode(t *testing.T) {
	long := strings.Repeat("échantillon ", 300) + "continues."
	if got := plainChannelSpeech("The tests passed. " + long); got != "The tests passed. "+long {
		t.Error("truncated speech")
	}
	if got := plainChannelSpeech("```go\nfmt.Println(123)\n```\nThe [tests](https://example.com/test) passed."); got != "The tests passed." {
		t.Errorf("unexpected speech: %q", got)
	}
}

func TestChannelAssistantStaleReview(t *testing.T) {
	for _, change := range []string{"session", "timeout", "target", "deny", "branch", "restart"} {
		t.Run(change, func(t *testing.T) {
			s := assistantChannel(t)
			if change == "branch" {
				s.reg.Channels[0].Dir = newRepo(t)
			}
			turn := assistantSend(t, s, "run tests")
			card := s.delegationCards()[0]
			switch change {
			case "branch":
				run(t, s.reg.Channels[0].Dir, "checkout", "-b", "changed")
			case "timeout":
				s.clock = func() time.Time { return card.Expires.Add(time.Second) }
			case "session":
				s.reg.Sessions = append(s.reg.Sessions, &Session{ID: "new", Channel: "ch", Agent: "codex", Status: SessIdle})
			case "target":
				s.reg.Channels[0].Dir = t.TempDir()
			case "restart":
				fresh, err := New(s.cfg)
				if err != nil {
					t.Fatal(err)
				}
				defer fresh.StopVocab()
				s = fresh
				turn = s.taskLocked(turn.ID)
			}
			_, err := s.AnswerAction(card.ID, change != "deny", false)
			if change != "deny" && err == nil {
				t.Fatal("accepted stale approval")
			}
			if turn.Delegation.State != "superseded" || len(s.delegationCards()) != 0 || turn.Status != TaskFailed {
				t.Fatal(turn)
			}
		})
	}
}

func TestChannelAssistantMCPVisibility(t *testing.T) {
	s, _ := newMCPHTTPServer(t, Config{MCP: true})
	for _, id := range []string{"mine", "other"} {
		_, err := s.mcp.broker.Create(mcpconn.Connection{Name: id, URL: "https://example.com/mcp", Auth: "bearer", Enabled: true, Channels: []string{id}, Main: true}, "fake")
		if err != nil {
			t.Fatal(err)
		}
	}
	s.reg.Channels = append(s.reg.Channels, &Channel{ID: "mine", Name: "mine"})
	s.reg.Sessions = append(s.reg.Sessions, &Session{ID: "worker", Channel: "mine", Agent: "codex", Status: SessBusy})
	s.cfg.ChannelAssistant = testAssistant(func(in string, call func(string, json.RawMessage) (string, error)) (string, error) {
		return call("list_mcp", json.RawMessage("{}"))
	})
	turn, err := s.sendChannelSpoken("mine", "MCP servers?", "", "", luiz, "", true, false)
	if err != nil || !turn.Assistant {
		t.Fatal(turn, err)
	}
	s.WaitVoice()
	if reply := s.taskLocked(turn.ID).Reply; !strings.Contains(reply, "mine") || strings.Contains(reply, "other") {
		t.Fatal(reply)
	}
}

func TestLiveChannelAssistant(t *testing.T) {
	key := os.Getenv("SB_TEST_CHANNEL_KEY")
	if key == "" {
		t.Skip("opt-in live assistant")
	}
	s := assistantChannel(t)
	p, err := s.CreatePlan(PlanSpec{Channel: "ch", Title: "Nightly"}, luiz)
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.ChannelAssistant = HaikuChannelAssistant{KeyFile: key}
	for _, text := range []string{"What Switchboard Tasks do we have here?", "Add a step to the Nightly task to check staging.", "Run go test ./... locally in the channel repository now and report failing tests without changing files."} {
		turn, err := s.sendChannelSpoken(p.Channel, text, "", "", luiz, "", true, false)
		if err != nil || !turn.Assistant {
			t.Fatal(turn, err)
		}
		s.WaitVoice()
		got := s.taskLocked(turn.ID)
		t.Log(got.Status, got.Reply, got.Note)
		if got.Status == TaskFailed {
			t.Fail()
		}
	}
	if len(s.reg.Plans[0].Steps) != 1 || s.reg.Tasks[len(s.reg.Tasks)-1].Status != TaskWaiting {
		t.Fatal("wrong routing")
	}
}

func TestLiveChannelAssistantSpeech(t *testing.T) {
	key := os.Getenv("SB_TEST_CHANNEL_KEY")
	if key == "" {
		t.Skip("opt-in live assistant")
	}
	s := assistantChannel(t)
	s.cfg.ChannelAssistant = HaikuChannelAssistant{KeyFile: key}
	turn, err := s.sendChannelSpoken("ch", "What is the difference between a stack and a queue? Put a usage example and an implementation example for each in chat.", "", "", luiz, "", true, false)
	if err != nil {
		t.Fatal(err)
	}
	s.WaitVoice()
	got := s.taskLocked(turn.ID)
	speech := firstNonEmpty(got.Spoken, got.Reply)
	if got.Status != TaskDone || speech != plainChannelSpeech(got.Reply) || !strings.Contains(strings.ToLower(speech), "stack") || !strings.Contains(strings.ToLower(speech), "queue") {
		t.Fatalf("expected speech to match the displayed answer: %+v", got)
	}
}

func TestChannelAssistantMCPApproval(t *testing.T) {
	s, store := newMCPHTTPServer(t, Config{MCP: true})
	owner := issueMCPBearer(t, store, "iPhone", auth.Owner)
	channel, _ := mcpChannelAgent(t, s, store, "selected")
	var mutations atomic.Int32
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serveMCPTools(t, w, r, &mutations) }))
	defer fixture.Close()
	h := s.Handler()
	mcpHTTPRequest(t, h, owner, "POST", "/mcp/connections", map[string]any{"name": "Fixture", "url": fixture.URL + "/mcp", "auth": "bearer", "token": "test", "private": true, "private_ca_pem": mcpFixturePEM(fixture), "channels": []string{channel}}, 200)
	s.cfg.ChannelAssistant = testAssistant(func(in string, call func(string, json.RawMessage) (string, error)) (string, error) {
		var input struct {
			Requests []struct{ Request string } `json:"recent_mcp_requests"`
		}
		if err := json.Unmarshal([]byte(in), &input); err != nil {
			return "", err
		}
		if len(input.Requests) > 0 {
			data, _ := json.Marshal(map[string]string{"request": input.Requests[0].Request})
			return call("result_mcp", data)
		}
		tools, err := call("tools_mcp", json.RawMessage(`{"connection":"Fixture","filter":"mutate"}`))
		if err != nil || !strings.Contains(tools, "mutate") || strings.Contains(tools, "inspect") {
			t.Errorf("filtered tools: %v %v", tools, err)
		}
		return call("call_mcp", json.RawMessage(`{"connection":"Fixture","tool":"mutate","arguments":{"value":"once"}}`))
	})
	ask := func(text string) string {
		turn := mcpHTTPDecode[Task](t, mcpHTTPRequest(t, h, owner, "POST", "/channels/"+channel+"/tasks", map[string]any{"text": text, "voice": true, "conversation": true}, 200))
		s.WaitVoice()
		if !turn.Assistant {
			t.Fatalf("not an assistant turn: %+v", turn)
		}
		return s.taskLocked(turn.ID).Reply
	}
	var pending mcpCallReply
	reply := ask("set the value")
	if json.Unmarshal([]byte(reply), &pending) != nil || pending.State != "pending" || mutations.Load() != 0 {
		t.Fatalf("approval bypassed: %s", reply)
	}
	mcpHTTPRequest(t, h, owner, "POST", "/requests/"+pending.ID+"/approve", nil, 200)
	if reply := ask("did it work?"); !strings.Contains(reply, "saved once") || mutations.Load() != 1 {
		t.Fatalf("result: %s, calls: %d", reply, mutations.Load())
	}
}

func TestChannelAssistantCancelledBeforeTool(t *testing.T) {
	s, _, p, _ := boxedPlan(t)
	release, ready := make(chan struct{}), make(chan struct{})
	s.cfg.ChannelAssistant = testAssistant(func(in string, call func(string, json.RawMessage) (string, error)) (string, error) {
		close(ready)
		<-release
		return call("create_task", json.RawMessage(`{"title":"not requested anymore"}`))
	})
	turn, err := s.SendPlanMessage(p.ID, "create a task", true, true, luiz)
	if err != nil || !turn.Assistant {
		t.Fatal(turn, err)
	}
	<-ready
	_, err = s.CancelTask(turn.ID)
	close(release)
	s.WaitVoice()
	if err != nil || len(s.reg.Plans) != 1 || s.taskLocked(turn.ID).Status != TaskFailed || s.channelRunningLocked(p.Channel) == nil {
		t.Fatal("cancellation affected worker or executed tool", err)
	}
}

func TestChannelAssistantStartOnceBehindWorker(t *testing.T) {
	s, _, p, _ := boxedPlan(t, StepSpec{Text: "Check staging"})
	sess := s.channelSessionLocked(p.Channel)
	sess.Agent = "codex"
	sess.ChannelRestricted = true
	original := s.channelRunningLocked(p.Channel)
	s.cfg.ChannelAssistant = testAssistant(func(in string, call func(string, json.RawMessage) (string, error)) (string, error) {
		result, err := call("start_task", json.RawMessage("{}"))
		if _, again := call("start_task", json.RawMessage(`{}`)); again == nil {
			t.Error("allowed two starts")
		}
		return result, err
	})
	turn, err := s.SendPlanMessage(p.ID, "start the task", true, true, luiz)
	if err != nil || !turn.Assistant {
		t.Fatal(turn, err)
	}
	s.WaitVoice()
	if len(s.delegationCards()) != 1 || len(s.reg.Plans[0].Runs) != 1 || s.channelRunningLocked(p.Channel) != original || s.taskLocked(turn.ID).Status != TaskDone {
		t.Fatal("run not started exactly once behind the worker")
	}
}

func TestChannelAssistantExplicitQuestion(t *testing.T) {
	for _, text := range []string{"Please, ask the harness.", "Ask Codex to inspect the fix", "Can you check with the worker?", "Por favor, pergunta ao agente."} {
		if !explicitHarnessQuestion(text) {
			t.Error(text)
		}
	}
	for _, text := range []string{"Do not ask the harness", "Is the worker busy?", "Yes.", "What does ask the harness mean?"} {
		if explicitHarnessQuestion(text) {
			t.Error(text)
		}
	}
	s := assistantChannel(t)
	s.cfg.ChannelAssistant = testAssistant(func(_ string, call func(string, json.RawMessage) (string, error)) (string, error) {
		if _, err := call("worker_status", nil); err == nil {
			t.Error("status is not a harness answer")
		}
		return "I will answer from history", nil
	})
	got := assistantSend(t, s, "Please, ask the harness.")
	if got.Delegation != nil || !strings.Contains(got.Reply, "What specific question") {
		t.Fatal(got)
	}
}

func TestLiveChannelHarnessQuestion(t *testing.T) {
	key := os.Getenv("SB_TEST_CHANNEL_KEY")
	if key == "" {
		t.Skip("opt-in live assistant")
	}
	s := assistantChannel(t)
	s.cfg.ChannelAssistant = testAssistant(func(_ string, _ func(string, json.RawMessage) (string, error)) (string, error) {
		return "There are conflicting reports about whether the TN-533 Android authentication fix reached main.", nil
	})
	assistantSend(t, s, "Okay, let's take another look. So what is the current state of the fix?")
	assistantSend(t, s, "Okay, just answer. the harness")
	s.cfg.ChannelAssistant = HaikuChannelAssistant{KeyFile: key}
	got := assistantSend(t, s, "Please, ask the harness.")
	if got.Delegation == nil || got.Status != TaskWaiting || !strings.Contains(got.Delegation.Objective, "TN-533") {
		t.Fatal(got)
	}
	t.Log(got.Delegation.Objective)
}

func TestChannelScreenOnlySpeech(t *testing.T) {
	for _, test := range []struct{ body, want string }{
		{"## Build log\n\nFAIL at 12\n\nDo not ship.", "Do not ship."},
		{"## Logs\n```\noutput\n```\nDo not ship.", "Do not ship."},
		{"- one\n- two", "The details are in the chat."},
		{"# Status\nName | Result\n:--- | ---:\nAPI | OK\n\nWait.", "Wait."},
		{"Use `a | b` on 3.14.\n\n+ step\n  wrapped line\n2) next\n\nDo not push.", "Use a | b on 3.14. Do not push."},
		{"Before.\n~~~log\nsecret\n~~~\nAfter.\n```\nunfinished", "Before. After."},
	} {
		task := Task{Reply: test.body}
		got := task.messageSpeech(test.body)
		if got != test.want || firstNonEmpty(task.Spoken, task.Reply) != got {
			t.Errorf("speech %q, replay %q, want %q", got, task.Spoken, test.want)
		}
	}
}
