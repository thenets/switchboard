package server

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/native"
)

func TestChannelDelegationRelayReceipt(t *testing.T) {
	for _, mode := range []string{"accepted", "unverified", "intervening work", "changed checkout"} {
		t.Run(mode, func(t *testing.T) {
			s := assistantChannel(t)
			ch := s.reg.Channels[0]
			ch.Dir = newRepo(t)
			logdir := t.TempDir()
			sess := &Session{ID: "restricted", Agent: "codex", Channel: ch.ID, Dir: ch.Dir, Status: SessIdle, Mode: ModeStructured, Harness: "codex", ChannelRestricted: true, Outbox: filepath.Join(logdir, "outbox"), Log: filepath.Join(logdir, "terminal.log")}
			if err := os.Mkdir(sess.Outbox, 0700); err != nil {
				t.Fatal(err)
			}
			if mode != "unverified" {
				real, err := filepath.EvalSymlinks(sess.Dir)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(sess.Outbox, agent.ChannelCodexReady), []byte(real), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s.reg.Sessions = append(s.reg.Sessions, sess)
			turn := assistantSend(t, s, "Check tests for the sign-in flow please")
			if turn.Delegation == nil {
				t.Fatal(turn)
			}
			card := delegationCard(turn)
			if _, err := s.AnswerAction(card.ID, true, false); err != nil {
				t.Fatal(err)
			}
			if mode == "intervening work" {
				s.assignLocked(&Task{Channel: "ch", ID: "different"}, sess)
				s.expireDelegationsLocked(s.now())
				if turn.Delegation.State != "superseded" {
					t.Fatal(turn)
				}
				return
			}
			s.assignLocked(turn, sess)
			if mode == "changed checkout" {
				run(t, sess.Dir, "checkout", "-b", "other")
			}
			s.observeStructuredLocked(sess)
			commandsSent := commands(t, *sess)
			if mode != "accepted" {
				if len(commandsSent) > 0 || turn.Delegation.State != "superseded" {
					t.Fatal(turn, commandsSent)
				}
				return
			}
			if len(commandsSent) != 1 || commandsSent[0].Text != card.Detail || strings.Contains(commandsSent[0].Text, turn.Text) || turn.Delegation.State != "submitting" {
				t.Fatal(turn, commandsSent)
			}
			s.signalLocked(sess, native.Signal{Kind: "busy"})
			if turn.Delegation.State != "submitting" {
				t.Fatal("busy is not a receipt")
			}
			line, _ := json.Marshal(map[string]any{"kind": "reply", "op": "prompt", "ok": true, "id": turn.ID})
			appendRaw(t, *sess, string(line))
			s.pumpLocked(sess)
			if turn.Delegation.State != "delivered" {
				t.Fatalf("missing receipt: %+v", turn.Delegation)
			}
			s.signalLocked(sess, native.Signal{Kind: "idle", Final: "All passed."})
			if turn.Delegation.State != "completed" || turn.Reply != "All passed." {
				t.Fatal(turn)
			}
		})
	}
}

// Opt in with a built relay and local Codex credentials. The disposable
// repository is the only workspace and the assignment is read-only.
func TestChannelDelegationLiveCodex(t *testing.T) {
	for _, mode := range []string{"owner", "main-fallback", "main-worker"} {
		t.Run(mode, func(t *testing.T) { liveRestrictedAssignment(t, mode) })
	}
}

func liveRestrictedAssignment(t *testing.T, mode string) {
	relay := os.Getenv("SB_CHANNEL_TEST_RELAY")
	if relay == "" {
		t.Skip("set SB_CHANNEL_TEST_RELAY to a built sb-relay")
	}
	s := assistantChannel(t)
	ch := s.reg.Channels[0]
	ch.Dir = newRepo(t)
	defs, err := agent.LoadAll("")
	if err != nil {
		t.Fatal(err)
	}
	h := &relayHost{fakeHost: newFakeHost()}
	s.cfg.Host = h
	s.cfg.Agents = defs
	s.cfg.Exe = filepath.Join(filepath.Dir(relay), "switchboard")
	s.reg.Settings.Isolation = isolationHost
	old := &Session{ID: "legacy", Terminal: "sb-legacy", Channel: ch.ID, Dir: ch.Dir, Agent: "codex", Status: SessIdle}
	s.reg.Sessions = append(s.reg.Sessions, old)
	s.cfg.ChannelAssistant = testAssistant(func(in string, call func(string, json.RawMessage) (string, error)) (string, error) {
		return call("propose_worker", json.RawMessage(`{"objective":"Read the file README and reply with only its two-letter contents, without making any changes."}`))
	})
	const objective = "Read the file README and reply with only its two-letter contents, without making any changes."
	var turn *Task
	var sess *Session
	switch mode {
	case "main-worker":
		s.reg.Channels = nil
		s.reg.Sessions = nil
		s.cfg.FolderRoots = []string{filepath.Dir(ch.Dir)}
		worker, err := s.StartSession("codex", ch.Dir, "probe", mainCaller)
		if err != nil {
			t.Fatal(err)
		}
		task, err := s.SendFrom(worker.ID, objective, OriginMain)
		if err != nil {
			t.Fatal(err)
		}
		turn = s.taskLocked(task.ID)
		if worker.PendingStart {
			if _, err := s.AnswerPrompt(worker.ID, true, "start"); err != nil {
				t.Fatal(err)
			}
		}
		sess = s.reg.Sessions[0]
	case "main-fallback":
		ch.Agent, old.Agent = "claude", "claude"
		task, err := s.SendChannel(ch.ID, objective, "auto", "", mainCaller)
		if err != nil {
			t.Fatal(err)
		}
		turn = s.taskLocked(task.ID)
	default:
		turn = assistantSend(t, s, "Please, ask the harness to read README in this test project")
	}
	if turn.Delegation == nil {
		t.Fatal(turn)
	}
	if _, err := s.AnswerAction(delegationCard(turn).ID, true, false); err != nil {
		t.Fatal(err)
	}
	if sess == nil {
		launches := s.dispatchLocked(s.now())
		if len(launches) != 1 {
			t.Fatal(turn)
		}
		sess = launches[0]
		if _, err := s.launchChannelSession(sess, nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.argv) == 0 || h.argv[0] != relay || !sess.ChannelRestricted {
		t.Fatal(h.argv)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, relay, h.argv[1:]...)
	cmd.Dir = h.dir
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Signal(os.Interrupt); _ = cmd.Wait() }()
	wait := func(what string, ready func() bool) {
		t.Helper()
		for !ready() {
			if ctx.Err() != nil || sess.ModeNote != "" {
				t.Fatalf("waiting for %s, session %s, %s", what, sess.Status, sess.ModeNote)
			}
			time.Sleep(150 * time.Millisecond)
			s.Pump()
		}
	}
	wait("ready", func() bool { return sess.Status == SessIdle })
	s.mu.Lock()
	s.observeStructuredLocked(sess)
	s.mu.Unlock()
	wait("result", func() bool { return !turn.open() })
	if turn.Status != TaskDone || !strings.EqualFold(strings.TrimSpace(turn.Reply), "hi") {
		t.Fatalf("status %s, reply %q, note %q", turn.Status, turn.Reply, turn.Note)
	}
}

func TestChannelDelegationLegacyReplacement(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("host isolation requires macOS")
	}
	for _, mode := range []string{"deny", "busy", "approve"} {
		t.Run(mode, func(t *testing.T) {
			s := assistantChannel(t)
			s.reg.Settings.Isolation = isolationHost
			ch := s.reg.Channels[0]
			old := &Session{ID: "old", Terminal: "sb-old", Channel: ch.ID, Agent: "codex", Dir: ch.Dir, Status: SessIdle}
			s.reg.Sessions = append(s.reg.Sessions, old)
			turn := assistantSend(t, s, "Ask the harness to check the tests")
			if turn.Delegation == nil || turn.Delegation.ReplaceSession != "old" || old.Status != SessIdle {
				t.Fatal(turn)
			}
			card := delegationCard(turn)
			if !strings.Contains(card.Detail, "closes idle session old") {
				t.Fatal(card)
			}
			if _, err := s.AnswerAction(card.ID, true, true); err == nil {
				t.Fatal("accepted voice")
			}
			if mode == "busy" {
				old.Status = SessBusy
			}
			_, err := s.AnswerAction(card.ID, mode != "deny", false)
			if (err != nil) != (mode == "busy") {
				t.Fatal(err)
			}
			if mode == "approve" {
				if old.Status != SessExited || turn.Status != TaskQueued || turn.Delegation.Session != "" {
					t.Fatal(turn)
				}
				fresh := s.newChannelSession(ch, "codex", s.now())
				s.reg.Sessions = append(s.reg.Sessions, fresh)
				s.assignLocked(turn, fresh)
				if err := s.delegationValidLocked(turn, true); err != nil || !fresh.ChannelRestricted {
					t.Fatal(err)
				}
			} else if !old.live() || turn.open() {
				t.Fatal(turn)
			}
		})
	}
}

func TestAgentInteractionLocalDiagnostics(t *testing.T) {
	s := assistantChannel(t)
	ch := s.reg.Channels[0]
	dir := t.TempDir()
	project, err := filepath.EvalSymlinks(ch.Dir)
	if err != nil {
		t.Fatal(err)
	}
	sess := &Session{ID: "worker", Agent: "codex", Channel: ch.ID, Dir: ch.Dir, Status: SessIdle, Mode: ModeStructured, Harness: "codex", ChannelRestricted: true, Outbox: filepath.Join(dir, "outbox"), Log: filepath.Join(dir, "terminal.log")}
	if err := os.Mkdir(sess.Outbox, 0700); err != nil {
		t.Fatal(err)
	}
	proof := filepath.Join(sess.Outbox, agent.ChannelCodexReady)
	if err := os.WriteFile(proof, []byte(project), 0600); err != nil {
		t.Fatal(err)
	}
	s.reg.Sessions = append(s.reg.Sessions, sess)
	a := newAPICaller(t, s)
	for _, tc := range []struct{ request, want string }{
		{"Ask the harness to run pwd.", project},
		{"Okay, send to the worker that you want want to run the pwd command and see what will be returned.", project},
		{"Okay, nice. Now, ask it to run the df command. I want to see the amount of data available. df.", "Filesystem"},
		{"Run `df -h`", "Filesystem"},
	} {
		turn := interactionTurn(t, a, tc.request, true)
		if turn.Status != TaskDone || turn.Delegation != nil || !strings.Contains(turn.Reply, tc.want) || len(s.delegationCards()) != 0 {
			t.Errorf("diagnostic required approval or missing output: %q status=%s", tc.request, turn.Status)
			if turn.Status == TaskWaiting {
				_, _ = s.AnswerAction(delegationCard(turn).ID, false, false)
			}
		}
	}
	// Voice cleanup can change a repeated filler. The operation itself
	// must be identical in both transcripts.
	for _, tc := range []struct{ raw, want string }{
		{"Send to Codex that you want wanted to run pwd.", TaskDone},
		{"Send to Codex that you want to run df.", TaskWaiting},
		{"Send to Codex that you want to run pwd and edit files.", TaskWaiting},
	} {
		pending, err := s.sendChannel("ch", "Send to Codex that you want to run pwd.", "", "", luiz, &spoken{raw: tc.raw, conversation: true}, "")
		if err != nil {
			t.Fatal(err)
		}
		s.WaitVoice()
		got := s.taskLocked(pending.ID)
		if got.Status != tc.want {
			t.Errorf("cleanup diagnostic status %s, want %s", got.Status, tc.want)
		}
		if got.Status == TaskWaiting {
			_, _ = s.AnswerAction(delegationCard(got).ID, false, false)
		}
	}
	for _, request := range []string{"Run pwd && edit files", "Run df -h /private", "Don't run pwd", "Run pwd\nthen push", "Run df > output", "Ask the worker to edit files"} {
		turn := interactionTurn(t, a, request, true)
		if turn.Status != TaskWaiting || turn.Delegation == nil {
			t.Fatalf("unreviewed assignment: %s", request)
		}
		if _, err := s.AnswerAction(delegationCard(turn).ID, false, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(proof); err != nil {
		t.Fatal(err)
	}
	if turn := interactionTurn(t, a, "Run pwd", true); turn.Status != TaskWaiting {
		t.Fatal("unverified worker bypassed review")
	}
}
