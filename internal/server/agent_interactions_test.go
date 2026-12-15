package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Exercise the same authenticated routes and asynchronous turns as the phone.
// WaitVoice joins the assistant before inspecting effects or sending the next turn.
func interactionTurn(t *testing.T, a *apiCaller, message string, voice bool) *Task {
	t.Helper()
	code, body := a.do(a.owner, "POST", "/channels/ch/tasks", map[string]any{"text": message, "voice": voice, "conversation": voice})
	var pending Task
	if code != 200 || json.Unmarshal([]byte(body), &pending) != nil || pending.ID == "" {
		t.Fatalf("channel send: %d %s", code, body)
	}
	a.s.WaitVoice()
	turn := a.s.taskLocked(pending.ID)
	if turn == nil {
		t.Fatal("turn missing")
	}
	return turn
}

func TestAgentInteractionFailedDispatchThenPrivateConversation(t *testing.T) {
	s := assistantChannel(t)
	a := newAPICaller(t, s)
	// A previous request from Main failed. A separate owner conversation in
	// the same channel must never appear to be a delayed result for that job.
	prior := &Task{ID: "prior", Origin: OriginMain, Channel: "ch", Text: "Check project status", Status: TaskQueued, Created: time.Now().Add(-time.Minute)}
	s.reg.Tasks = append(s.reg.Tasks, prior)
	s.finishLocked(prior, TaskFailed, "", "Workspace unavailable")
	s.syncChannelStatusLocked()
	s.cfg.ChannelAssistant = testAssistant(func(in string, _ func(string, json.RawMessage) (string, error)) (string, error) {
		var req struct {
			Language string `json:"response_language"`
		}
		if err := json.Unmarshal([]byte(in), &req); err != nil || req.Language != "English" {
			t.Errorf("profile language missing from model request: %q", req.Language)
		}
		return `{"text":"Private channel reply.","spoken":"Private channel reply."}`, nil
	})
	turn := interactionTurn(t, a, "What is the draft called?", true)
	s.syncChannelStatusLocked()
	owner, _ := s.ChannelInfo("ch", luiz)
	main, _ := s.ChannelInfo("ch", mainCaller)
	if owner.Summary != turn.Reply || main.Status != ChanFailed || main.Summary != prior.Note {
		t.Errorf("private reply replaced failed dispatch: owner=%q main=%q", owner.Summary, main.Summary)
	}
	for _, e := range recordedEvents(t, s) {
		if forMain(e) && strings.Contains(e.Text, "Private channel reply") {
			t.Errorf("private reply reached Main via %s", e.Type)
		}
	}
	if hits := s.searchHistory(false, historyQuery{Term: "Private channel reply"}).Hits; len(hits) != 0 {
		t.Error("private reply reached Main history")
	}
	if len(s.searchHistory(true, historyQuery{Term: "Private channel reply"}).Hits) == 0 {
		t.Error("lost owner history")
	}
}

func TestAgentInteractionTalkToHarness(t *testing.T) {
	s := assistantChannel(t)
	a := newAPICaller(t, s)
	s.cfg.ChannelAssistant = testAssistant(func(in string, call func(string, json.RawMessage) (string, error)) (string, error) {
		if _, err := call("worker_status", nil); err == nil {
			t.Error("status lookup substituted for a harness question")
		}
		return "The worker is idle.", nil
	})
	got := interactionTurn(t, a, "Okay, so could you talk to the harness?", true)
	if !strings.Contains(got.Reply, "specific question") || got.Delegation != nil || got.Session != "" {
		t.Fatalf("missing clarification: %q", got.Reply)
	}
}

func TestAgentInteractionBugReceipt(t *testing.T) {
	s := assistantChannel(t)
	a := newAPICaller(t, s)
	calls := 0
	s.cfg.ChannelAssistant = testAssistant(func(_ string, _ func(string, json.RawMessage) (string, error)) (string, error) {
		calls++
		return `{"text":"Local report saved.\n[sb-bug:reply]","spoken":"Local report saved."}`, nil
	})
	report := interactionTurn(t, a, "Report that the last answer was in the wrong language.", true)
	if len(s.reg.Bugs) != 1 || s.reg.Bugs[0].Tasks[0] != report.ID {
		t.Fatal("missing initial diagnostic")
	}
	got := interactionTurn(t, a, "Did you report it?", true)
	if calls != 1 || len(s.reg.Bugs) != 1 || s.reg.Bugs[0].Count != 1 || !strings.Contains(got.Reply, "locally") {
		t.Fatalf("receipt guessed by model or duplicated: calls=%d reply=%q", calls, got.Reply)
	}
}

// The notice queue is independent of the channel status stream. Reconnect
// after an unrelated local reply must preserve the failed job's identity.
func TestAgentInteractionMainReconnect(t *testing.T) {
	f := newContinuityFixture(t)
	f.runtime(mainRuntimeCommand{Action: "start"})
	s := f.s
	s.reg.Channels = append(s.reg.Channels, &Channel{ID: "ch", Name: "test", Agent: "codex", Dir: t.TempDir()})
	s.cfg.ChannelAssistant = testAssistant(func(_ string, _ func(string, json.RawMessage) (string, error)) (string, error) {
		return "Independent draft discussion.", nil
	})
	job := f.work("worker", "ch")
	f.finish(job, TaskFailed, "", "No verified workspace")
	interactionTurn(t, &f.apiCaller, "Describe the latest draft.", false)
	block, _, _ := f.runtime(mainRuntimeCommand{Action: "refresh"})
	if strings.Contains(block, "Independent draft discussion") {
		t.Fatal("private assistant reply reached Main bootstrap")
	}
	_, notice, _ := f.runtime(mainRuntimeCommand{Action: "next"})
	if notice == nil || notice.Task != job.ID || notice.Status != TaskFailed || notice.Summary != job.Note {
		t.Fatalf("wrong completion after reconnect: %+v", notice)
	}
	f.runtime(mainRuntimeCommand{Action: "handled", ID: notice.ID})
	f.runtime(mainRuntimeCommand{Action: "start"})
	if _, next, _ := f.runtime(mainRuntimeCommand{Action: "next"}); next != nil {
		t.Fatalf("unexpected second result: %+v", next)
	}
}

func TestAgentInteractionReceiptScope(t *testing.T) {
	for _, scope := range []string{"other device", "different channel", "different task", "deleted", "intervening turn"} {
		t.Run(scope, func(t *testing.T) {
			s := assistantChannel(t)
			a := newAPICaller(t, s)
			calls := 0
			s.cfg.ChannelAssistant = testAssistant(func(_ string, _ func(string, json.RawMessage) (string, error)) (string, error) {
				calls++
				if calls == 1 {
					return "Recorded.\n[sb-bug:reply]", nil
				}
				return "Which report?", nil
			})
			prior := interactionTurn(t, a, "Please report the unexpected reply.", false)
			if len(s.reg.Bugs) != 1 {
				t.Fatal("missing report")
			}
			switch scope {
			case "other device":
				prior.OwnerDevice = "other"
			case "different channel":
				prior.Channel = "elsewhere"
			case "different task":
				prior.Plan = "other"
			case "deleted":
				s.reg.Bugs = nil
			case "intervening turn":
				interactionTurn(t, a, "Thanks.", false)
			}
			if got := interactionTurn(t, a, "Did you report it?", false); got.Reply != "Which report?" || calls != 2 {
				t.Fatalf("unrelated report acknowledged: %q", got.Reply)
			}
		})
	}
}

func TestAgentInteractionMainSpeechMatchesMessage(t *testing.T) {
	for _, mode := range []string{"runtime", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			f := newContinuityFixture(t)
			const message = "The build failed. Nothing was deployed."
			const detail = "HTTP 503"
			const wrong = "Deployment succeeded."
			var id string
			if mode == "runtime" {
				f.runtime(mainRuntimeCommand{Action: "start"})
				turn := f.ownerTurn("How did the build go?")
				f.runtime(mainRuntimeCommand{Action: "finish", ID: turn.ID, Text: message, Spoken: wrong, Details: detail})
				id = turn.ID
			} else {
				var err error
				id, err = f.s.SpeakReply(f.session.ID, Reply{Text: message, Spoken: wrong, Details: detail})
				if err != nil {
					t.Fatal(err)
				}
			}
			got := mustTask(t, f.s, id)
			e, ok := lastOf(t, f.s, "speak")
			if !ok || got.Reply != message || got.Details != detail || e.Task != id || e.Text != message || firstNonEmpty(got.Spoken, got.Reply) != e.Text {
				t.Fatalf("audio diverged from message: %q replay %q", e.Text, got.Spoken)
			}
		})
	}
}

func TestAgentInteractionConditionalGoodbyeNeedsEvidence(t *testing.T) {
	s := assistantChannel(t)
	a := newAPICaller(t, s)
	s.cfg.ChannelAssistant = testAssistant(func(_ string, _ func(string, json.RawMessage) (string, error)) (string, error) {
		return "I saved a report.", nil
	})
	interactionTurn(t, a, "What did you do?", true)
	got := interactionTurn(t, a, "If you created it, we can finish this call.", true)
	if got.HungUp || !strings.Contains(got.Reply, "couldn’t verify") {
		t.Fatalf("missing receipt clarification: %q", got.Reply)
	}
}

func TestAgentInteractionReportScope(t *testing.T) {
	s := assistantChannel(t)
	a := newAPICaller(t, s)
	s.cfg.ChannelAssistant = testAssistant(func(_ string, _ func(string, json.RawMessage) (string, error)) (string, error) {
		return "Project discussion.", nil
	})
	for _, text := range []string{"Don't create a bug report about approval prompts.", "Create a draft task for a bug report in the checkout approval flow.", "If we finish this call, can we still test it?", "If you already created it, we can't finish this call."} {
		if got := interactionTurn(t, a, text, true); got.HungUp || got.Reply != "Project discussion." || len(s.reg.Bugs) != 0 {
			t.Fatalf("misrouted %q: %s", text, got.Reply)
		}
	}
}
