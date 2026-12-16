package server

import (
	"runtime"
	"strings"
	"testing"
)

const fallbackObjective = "Read the repository README and report the test command."

func fallbackTask(s *Server, ch *Channel) *Task {
	task := &Task{ID: newID("t"), Channel: ch.ID, Origin: OriginMain, Text: fallbackObjective, Status: TaskQueued, Created: s.now()}
	s.reg.Tasks = append(s.reg.Tasks, task)
	return task
}

func TestMainFallbackReview(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("host isolation requires macOS")
	}
	for _, tc := range []struct {
		agent, mode string
	}{
		{"claude", "new session"},
		{"claude", "replace idle"},
		{"claude", "deny replacement"},
		{"claude", "agent changed"},
		{"claude", "session changed"},
		{"claude", "session became busy"},
		{"claude", "generation changed"},
		{"claude", "isolation changed"},
		{"claude", "structured disabled"},
		{"claude", "reuse fallback"},
		{"opencode", "new session"},
	} {
		t.Run(tc.agent+"/"+tc.mode, func(t *testing.T) {
			s := assistantChannel(t)
			configureRestrictedCodexFixture(t, s)
			s.reg.Settings.Isolation = isolationHost
			ch := s.reg.Channels[0]
			ch.Agent = tc.agent
			id := ""
			var old *Session
			if tc.mode != "new session" {
				old = &Session{ID: "original", Terminal: "sb-original", Channel: ch.ID, Agent: ch.Agent, Dir: ch.Dir, Status: SessIdle}
				if tc.mode == "reuse fallback" {
					old.Agent, old.ChannelRestricted = "codex", true
				}
				id = old.ID
				s.reg.Sessions = append(s.reg.Sessions, old)
			}
			task := fallbackTask(s, ch)
			if err := s.proposeDelegationLocked(task, task.Text, id, ""); err != nil {
				t.Fatalf("expected fallback review: %v", err)
			}
			if task.Status != TaskWaiting || s.nextChannelTaskLocked(ch.ID, s.now()) != nil || task.Delegation.Worker != "codex" {
				t.Fatalf("fallback queued before review: %+v", task)
			}
			card := delegationCard(task)
			if !strings.Contains(strings.ToLower(card.Title+" "+card.Detail), tc.agent) || !strings.Contains(card.Title, "restricted Codex") || !strings.Contains(card.Detail, task.Text) {
				t.Fatalf("incomplete fallback card: %+v", card)
			}
			if old != nil && !old.ChannelRestricted && (!strings.Contains(card.Detail, old.ID) || !strings.Contains(card.Detail, "history")) {
				t.Fatalf("incomplete replacement card: %+v", card)
			}
			if _, err := s.AnswerAction(card.ID, true, true); err == nil {
				t.Fatal("voice input approved the fallback")
			}
			stale := false
			switch tc.mode {
			case "agent changed":
				ch.Agent = "opencode"
				stale = true
			case "session changed":
				s.reg.Sessions = append(s.reg.Sessions, &Session{ID: "different", Channel: ch.ID, Agent: ch.Agent, Dir: ch.Dir, Status: SessIdle})
				stale = true
			case "session became busy":
				old.Status = SessBusy
				stale = true
			case "generation changed":
				ch.WorkGeneration++
				stale = true
			case "structured disabled":
				off := false
				s.reg.Settings.StructuredSessions = &off
				stale = true
			case "isolation changed":
				s.reg.Settings.Isolation = "sandbox"
				stale = true
			}
			allow := tc.mode != "deny replacement"
			_, err := s.AnswerAction(card.ID, allow, false)
			if (err != nil) != stale {
				t.Fatalf("answer error = %v, stale = %t", err, stale)
			}
			if !allow || stale {
				if task.open() || !old.live() {
					t.Fatalf("declined or stale approval changed session: task %s, session %s", task.Status, old.Status)
				}
				return
			}
			if task.Status != TaskQueued || ch.Agent != tc.agent {
				t.Fatalf("approval left task %s, channel agent %s", task.Status, ch.Agent)
			}
			worker := old
			if tc.mode != "reuse fallback" {
				if old != nil && old.Status != SessExited || task.Delegation.Session != "" {
					t.Fatal("approval did not retire exactly the original session")
				}
				worker = s.newChannelSession(ch, task.Delegation.Worker, s.now())
				s.reg.Sessions = append(s.reg.Sessions, worker)
			}
			s.assignLocked(task, worker)
			if err := s.delegationValidLocked(task, true); err != nil || !worker.ChannelRestricted {
				t.Fatalf("approved session cannot be used: %v, restricted = %t", err, worker.ChannelRestricted)
			}
			worker.Mode, worker.Harness = ModeStructured, "codex"
			if s.validateDeliveryLocked(task, worker) || task.open() {
				t.Fatal("fallback allowed delivery without restricted relay proof")
			}
		})
	}
}

func TestMainFallbackRejectsIneligibleRequests(t *testing.T) {
	for _, mode := range []string{"owner", "plan", "continuation", "dependency", "remote", "no assistant", "sandbox", "mismatched session", "busy session"} {
		t.Run(mode, func(t *testing.T) {
			s := assistantChannel(t)
			s.reg.Settings.Isolation = isolationHost
			ch := s.reg.Channels[0]
			ch.Agent = "claude"
			task := fallbackTask(s, ch)
			session, dependency := "", ""
			switch mode {
			case "owner":
				task.Origin = OriginLuiz
			case "plan":
				task.Plan = "plan"
			case "continuation":
				task.Continues = "original"
			case "dependency":
				dependency = "prior"
			case "remote":
				ch.Machine = "remote"
			case "no assistant":
				s.cfg.ChannelAssistant = nil
			case "sandbox":
				s.reg.Settings.Isolation = "sandbox"
			case "mismatched session", "busy session":
				old := &Session{ID: "original", Terminal: "sb-original", Channel: ch.ID, Agent: ch.Agent, Dir: ch.Dir, Status: SessIdle}
				if mode == "mismatched session" {
					old.Agent = "opencode"
				} else {
					old.Status = SessBusy
				}
				s.reg.Sessions = append(s.reg.Sessions, old)
				session = old.ID
			}
			if err := s.proposeDelegationLocked(task, task.Text, session, dependency); err == nil || task.Delegation != nil {
				t.Fatalf("proposed an ineligible fallback: %v, %+v", err, task.Delegation)
			}
		})
	}
}
