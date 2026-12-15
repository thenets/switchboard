package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestBugReportsMainAndBlockedDispatch(t *testing.T) {
	f := newContinuityFixture(t)
	s := f.s
	s.cfg.MainBugHints = true
	f.runtime(mainRuntimeCommand{Action: "start"})
	turn := f.ownerTurn("Check project status")
	work := f.work("", "channel")
	work.MainTurn = turn.ID
	work.Text = "Check branch sbt_superprivate"
	f.finish(work, TaskFailed, "", guardedTextError().Error())
	if len(s.reg.Bugs) != 1 || s.reg.Bugs[0].Kind != "dispatch" {
		t.Fatal(s.reg.Bugs)
	}
	id := s.reg.Bugs[0].ID
	before, seq := len(s.reg.Tasks), s.reg.Seq
	f.request(f.owner, "POST", "/bugs", map[string]string{"task": work.ID}, nil)
	var reports []bugView
	f.request(f.owner, "GET", "/bugs", nil, &reports)
	if len(reports) != 1 || reports[0].Count != 1 || len(reports[0].Timeline) != 0 || len(s.reg.Tasks) != before || s.reg.Seq != seq {
		t.Fatal(reports)
	}
	var detail bugView
	f.request(f.owner, "GET", "/bugs/"+id, nil, &detail)
	if len(detail.Timeline) != 2 || detail.Timeline[0].ID != turn.ID || strings.Contains(detail.Timeline[1].Request, "superprivate") {
		t.Fatal(detail)
	}
	for _, token := range []string{f.agent, f.main} {
		for _, route := range []struct{ verb, path string }{{"GET", "/bugs"}, {"GET", "/bugs/" + id}, {"DELETE", "/bugs/" + id}, {"POST", "/bugs"}} {
			if code, _ := f.do(token, route.verb, route.path, nil); code != 403 {
				t.Fatalf("%s %s: %d", route.verb, route.path, code)
			}
		}
	}
	f.runtime(mainRuntimeCommand{Action: "finish", ID: turn.ID, Text: "I could not reach the worker.", Details: "See the channel.\n[sb-bug:routing]"})
	got := mustTask(t, s, turn.ID)
	if got.Details != "See the channel." || len(s.reg.Bugs) != 2 {
		t.Fatal(got.Details, s.reg.Bugs)
	}
	f.request(f.owner, "DELETE", "/bugs/"+id, nil, nil)
	if len(s.reg.Bugs) != 1 || s.taskLocked(work.ID) == nil {
		t.Fatal("delete changed chat")
	}
}

func TestBugReportsPhoneRetryRetentionAndScope(t *testing.T) {
	f := newContinuityFixture(t)
	s := f.s
	now := time.Now().UTC().Add(-time.Minute)
	const conv = "07f60d85f23e"
	makeEvent := func(name, id string, offset int) map[string]any {
		return map[string]any{"t": now.Add(time.Duration(offset) * time.Second), "ev": name, "conv": id, "code": 57, "head": "secret client data"}
	}
	batch := map[string]any{"events": []any{makeEvent("conv.start", conv, 0), makeEvent("line.error", conv, 1), makeEvent("line.error", conv, 2), makeEvent("asr.error", conv, 3), makeEvent("turn.sent", "ffffffffffff", 4)}}
	for range 2 {
		f.request(f.owner, "POST", "/diag", batch, nil)
	}
	if len(s.reg.Bugs) != 1 || s.reg.Bugs[0].Count != 2 {
		t.Fatal(s.reg.Bugs)
	}
	id := s.reg.Bugs[0].ID
	code, body := f.do(f.owner, "GET", "/bugs/"+id, nil)
	if code != 200 || !strings.Contains(body, "Conversation started") || strings.Contains(body, "secret client data") || strings.Contains(body, "Message sent") {
		t.Fatal(code, body)
	}
	f.request(f.owner, "DELETE", "/bugs/"+id, nil, nil)
	f.request(f.owner, "POST", "/bugs", map[string]string{"conversation": conv}, nil)
	if len(s.reg.Bugs) != 1 || s.reg.Bugs[0].Count != 2 {
		t.Fatal(s.reg.Bugs)
	}
	f.request(f.owner, "POST", "/diag", map[string]any{"events": []any{makeEvent("bug.mark", conv, 6)}}, nil)
	if len(s.reg.Bugs) != 2 {
		t.Fatal(s.reg.Bugs)
	}
	for i := range bugLimit + 10 {
		s.recordBugLocked("voice", "channel", &Task{ID: "t", Session: fmt.Sprint(i)}, "", now, 0)
	}
	if len(s.reg.Bugs) != bugLimit {
		t.Fatal(len(s.reg.Bugs))
	}
	s.pruneBugsLocked(now.Add(bugLifetime + time.Hour))
	if len(s.reg.Bugs) != 0 {
		t.Fatal("expired reports retained")
	}
}

func TestBugReportsChannelSilent(t *testing.T) {
	s := assistantChannel(t)
	s.cfg.ChannelAssistant = testAssistant(func(_ string, _ func(string, json.RawMessage) (string, error)) (string, error) {
		return `{"text":"The lookup failed.\n[sb-bug:tools]","spoken":"The lookup failed."}`, nil
	})
	turn, err := s.sendChannelSpoken("ch", "Check status of my issue", "", "", luiz, "", true, false)
	if err != nil {
		t.Fatal(err)
	}
	s.WaitVoice()
	got := s.taskLocked(turn.ID)
	if got.Reply != "The lookup failed." || got.Delegation != nil || len(s.reg.Tasks) != 1 || len(s.reg.Bugs) != 1 || s.reg.Bugs[0].Kind != "tools" {
		t.Fatal(got, s.reg.Bugs)
	}
	if e, ok := lastOf(t, s, "speak"); !ok || e.Text != got.Reply {
		t.Fatal(e)
	}
	fresh, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.StopVocab()
	if len(fresh.reg.Bugs) != 1 || fresh.reg.Bugs[0].Tasks[0] != turn.ID {
		t.Fatal("lost on restart")
	}
}

func TestBugReportsLegacyMain(t *testing.T) {
	f := newContinuityFixture(t)
	s := f.s
	s.cfg.MainBugHints = true
	f.terminal.set(f.session.Terminal, "> ")
	s.Tick()
	var turn Task
	f.request(f.owner, "POST", "/sessions/"+f.session.ID+"/messages", map[string]string{"text": "Check status"}, &turn)
	s.Tick()
	if len(f.terminal.pasted) == 0 || !strings.Contains(f.terminal.pasted[len(f.terminal.pasted)-1], mainBugInstruction) {
		t.Fatal(f.terminal.pasted)
	}
	if _, err := s.SpeakWith(f.session.ID, "It failed.", "[sb-bug:reply]", false); err != nil {
		t.Fatal(err)
	}
	got := mustTask(t, s, turn.ID)
	if got.Details != "" || got.Reply != "It failed." || len(s.reg.Bugs) != 1 {
		t.Fatal(got, s.reg.Bugs)
	}
}
