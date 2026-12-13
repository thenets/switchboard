package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TN-492: what the main session says, what it shows, and its notes to
// itself (docs/voice-call.md, "Written and spoken").

// The 08:15 call: the main session reacted to a channel's result (an event
// turn, no task of Luiz's running) by speaking the result and calling
// wait_for_result with a note. The note must stay a silent status: no
// reply, nothing spoken.
func TestWaitForResultOnAnEventTurnSaysNothing(t *testing.T) {
	s, h, m, _ := pacedMain(t, &fakeLines{ack: []string{"Sure, I'll check both."}})
	h.set(m.Terminal, "> ")
	s.Tick()
	sess, _ := s.Session(m.ID)
	box := filepath.Join(sess.Outbox, "outbox.jsonl")
	os.WriteFile(box, []byte(`{"text":"Vita's latest commit is 26dce8a."}`+"\n"+
		`{"later":true,"text":"atreonova commit info"}`+"\n"), 0o600)
	s.Tick()
	for _, e := range eventsOf(t, s, "speak") {
		if strings.Contains(e.Text, "atreonova commit info") {
			t.Fatalf("the note was spoken: %+v", e)
		}
	}
	tasks, _ := s.Tasks(m.ID)
	for _, x := range tasks {
		if strings.Contains(x.Reply, "atreonova commit info") {
			t.Fatalf("the note became a reply: %+v", x)
		}
	}
	if len(eventsOf(t, s, "speak")) != 1 {
		t.Fatalf("speak events: %+v", eventsOf(t, s, "speak"))
	}
	// It is still a status the log can show.
	if l, ok := lastOf(t, s, "voice.later"); !ok || l.Text != "atreonova commit info" || l.Task != "" {
		t.Fatalf("voice.later: %+v", l)
	}
}

// A second wait_for_result in the same acknowledged turn (the first one
// already closed the turn's task) is silent too: "waiting on vita and
// atreonova" was said that way.
func TestSecondWaitForResultIsSilent(t *testing.T) {
	s, h, m, _ := pacedMain(t, &fakeLines{ack: []string{"Sure, I'll check the latest commit on both."}})
	tk, _ := s.SendConversation(m.ID, "what's the latest commit on vita and atreonova")
	s.WaitVoice()
	h.set(m.Terminal, "> ")
	s.Tick()
	s.SpeakWith(m.ID, "both channels reporting", "", true)
	s.SpeakWith(m.ID, "waiting on vita and atreonova", "", true)
	if sp := eventsOf(t, s, "speak"); len(sp) != 0 {
		t.Fatalf("a note was spoken: %+v", sp)
	}
	got, _ := s.Task(tk.ID)
	if got.Reply != "" || !strings.Contains(got.Note, "result follows") {
		t.Fatalf("the turn: %+v", got)
	}
	tasks, _ := s.Tasks(m.ID)
	if len(tasks) != 1 {
		t.Fatalf("a note made a task of its own: %+v", tasks)
	}
}

// wait_for_result on a turn nobody acknowledged: Luiz must hear something,
// but a fixed line, never the note.
func TestWaitForResultWithoutAckNeverSaysTheNote(t *testing.T) {
	s, h, m, _ := pacedMain(t, &fakeLines{ack: []string{"NONE"}})
	s.SendConversation(m.ID, "build it")
	s.WaitVoice()
	h.set(m.Terminal, "> ")
	s.Tick()
	s.SpeakWith(m.ID, "vita is building", "", true)
	sp, ok := lastOf(t, s, "speak")
	if !ok || sp.Text != laterLine {
		t.Fatalf("speak: %+v", sp)
	}
}

// A reply carries a written form (the screen) and a spoken form (speech):
// the task's reply is the written one, the speak event the spoken one.
func TestSpeakWrittenAndSpokenForms(t *testing.T) {
	s, h, m, _ := withMain(t)
	h.set(m.Terminal, "> ")
	s.Tick()
	tk, _ := s.Send(m.ID, "latest commit on vita?")
	s.Tick()
	id, err := s.SpeakReply(m.ID, Reply{
		Text:    "Vita's latest commit is 26dce8a on sb/vita.",
		Spoken:  "Vita's latest commit is two six d c e eight a, on sb slash vita.",
		Details: "26dce8a Vita Videos: startForeground first",
	})
	if err != nil || id != tk.ID {
		t.Fatalf("speak: %q %v", id, err)
	}
	got, _ := s.Task(tk.ID)
	if got.Reply != "Vita's latest commit is 26dce8a on sb/vita." ||
		got.Spoken != "Vita's latest commit is two six d c e eight a, on sb slash vita." ||
		got.Details != "26dce8a Vita Videos: startForeground first" {
		t.Fatalf("task: %+v", got)
	}
	sp, _ := lastOf(t, s, "speak")
	if sp.Text != got.Spoken {
		t.Fatalf("spoken: %q", sp.Text)
	}
	// Without a spoken form, what is shown is what is said.
	tk2, _ := s.Send(m.ID, "and atreonova?")
	s.Tick()
	h.set(m.Terminal, "> ")
	s.Tick()
	s.SpeakReply(m.ID, Reply{Text: "Nothing new there."})
	got, _ = s.Task(tk2.ID)
	if sp, _ := lastOf(t, s, "speak"); sp.Text != "Nothing new there." || got.Reply != "Nothing new there." || got.Spoken != "" {
		t.Fatalf("plain reply: %+v / %+v", sp, got)
	}
}

// Agents in containers write both forms to their outbox.
func TestOutboxCarriesTheSpokenForm(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	sess, _ := s.StartSession("boxed", t.TempDir(), "", luiz)
	h.set(sess.Terminal, "> ")
	s.Tick()
	task, _ := s.Send(sess.ID, "latest commit?")
	s.Tick()
	box := filepath.Join(sess.Outbox, "outbox.jsonl")
	os.WriteFile(box, []byte(`{"text":"On sb/atreonova, the latest commit is 6cf97dd.","spoken":"On sb slash atreonova, the latest commit is six c f nine seven d d."}`+"\n"), 0o600)
	s.Tick()
	tk, _ := s.Task(task.ID)
	if tk.Reply != "On sb/atreonova, the latest commit is 6cf97dd." || !strings.HasPrefix(tk.Spoken, "On sb slash atreonova") {
		t.Fatalf("task: %+v", tk)
	}
	if sp, _ := lastOf(t, s, "speak"); sp.Text != tk.Spoken {
		t.Fatalf("spoken: %q", sp.Text)
	}
}

// Agents are told to write for the screen and give a spoken form apart.
func TestStandingInstructionAsksForBothForms(t *testing.T) {
	in := StandingInstruction("/x/switchboard")
	for _, want := range []string{"--spoken", "26dce8a", "sb/vita"} {
		if !strings.Contains(in, want) {
			t.Errorf("instruction lacks %q:\n%s", want, in)
		}
	}
}
