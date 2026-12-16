package server

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"switchboard/internal/agent"
)

func TestMainAssignmentReview(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("restricted macOS relay")
	}
	for _, mode := range []string{"channel", "session", "standalone", "deny", "no proof", "short", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			s := assistantChannel(t)
			s.reg.Settings.Isolation = isolationHost
			ch := s.reg.Channels[0]
			ch.Dir = configureTestProject(t, s)
			dir := t.TempDir()
			sess := &Session{ID: "verified", Agent: "codex", Channel: ch.ID, Dir: ch.Dir, Status: SessIdle, Mode: ModeStructured, Harness: "codex", ChannelRestricted: true, Outbox: filepath.Join(dir, "outbox"), Log: filepath.Join(dir, "terminal.log")}
			if mode == "standalone" {
				sess.Channel = ""
				sess.StartedBy = OriginMain
			}
			if err := os.Mkdir(sess.Outbox, 0700); err != nil {
				t.Fatal(err)
			}
			if mode != "no proof" {
				real, err := filepath.EvalSymlinks(sess.Dir)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(sess.Outbox, agent.ChannelCodexReady), []byte(real), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s.reg.Sessions = append(s.reg.Sessions, sess)
			objective := "Check the repository build status"
			if mode == "short" {
				objective = "yes"
			}
			if mode == "legacy" {
				old := &Task{ID: "old", Origin: OriginMain, Channel: ch.ID, Status: TaskQueued, Text: objective}
				s.queueLocked(old)
				s.dispatchLocked(s.now())
				if old.Status != TaskFailed || old.Delegation != nil {
					t.Fatal("legacy work replayed")
				}
				return
			}
			var task Task
			var err error
			if mode == "session" || mode == "standalone" {
				task, err = s.SendFrom(sess.ID, objective, OriginMain)
			} else {
				task, err = s.SendChannel(ch.ID, objective, "", "", mainCaller)
			}
			if mode == "short" {
				if err == nil && task.Status != TaskFailed {
					t.Fatal("accepted a context-free reply")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			work := s.taskLocked(task.ID)
			s.dispatchLocked(s.now())
			if work.Status != TaskWaiting || work.Delegation == nil || work.Origin != OriginMain {
				t.Fatalf("Main assignment bypassed review: %s %s", work.Status, work.Note)
			}
			if s.quarantineLegacyMainLocked(sess) {
				t.Fatal("session quarantined while waiting")
			}
			s.observeStructuredLocked(sess)
			if len(commands(t, *sess)) != 0 {
				t.Fatal("sent before approval")
			}
			card := delegationCard(work)
			if _, err := s.AnswerAction(card.ID, true, true); err == nil {
				t.Fatal("voice approval accepted")
			}
			if _, err := s.AnswerAction(card.ID, mode != "deny", false); err != nil {
				t.Fatal(err)
			}
			s.dispatchLocked(s.now())
			s.dispatchStandaloneProjectJobsLocked(s.now())
			s.observeStructuredLocked(sess)
			sent := commands(t, *sess)
			if mode == "deny" || mode == "no proof" {
				if len(sent) != 0 || work.Status != TaskFailed {
					t.Fatal("unsafe delivery", work.Status)
				}
				return
			}
			if len(sent) != 1 || sent[0].Text != card.Detail || work.Status != TaskRunning || work.Origin != OriginMain {
				t.Fatalf("reviewed assignment lost: %+v, %v", work, sent)
			}
			if s.quarantineLegacyMainLocked(sess) {
				t.Fatal("reviewed work quarantined")
			}
		})
	}
}

func TestMainFreshAssignmentDoesNotReusePriorConversation(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS host")
	}
	s := assistantChannel(t)
	configureRestrictedCodexFixture(t, s)
	s.reg.Settings.Isolation = isolationHost
	ch := s.reg.Channels[0]
	prior := &Session{ID: "old", Terminal: "sb-old", Agent: "codex", Channel: ch.ID, Dir: ch.Dir, Status: SessIdle, ChannelRestricted: true}
	s.reg.Sessions = append(s.reg.Sessions, prior)
	task, err := s.SendChannel(ch.ID, "Check the repository status", "fresh", "", mainCaller)
	if err != nil {
		t.Fatal(err)
	}
	if task.Delegation == nil || task.Delegation.ReplaceSession != prior.ID || !prior.live() {
		t.Fatal("fresh assignment would reuse prior conversation")
	}
	if _, err := s.AnswerAction(delegationCard(&task).ID, true, false); err != nil || prior.live() {
		t.Fatalf("approved replacement failed: %v", err)
	}
}

func TestMainAssignmentReportsReviewBeforeWork(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS host")
	}
	s := assistantChannel(t)
	configureRestrictedCodexFixture(t, s)
	s.reg.Settings.Isolation = isolationHost
	a := newAPICaller(t, s)
	code, data := a.do(a.main, "POST", "/channels/ch/tasks", map[string]string{"text": "Check the repository build status", "mode": "auto"})
	if code != 200 {
		t.Fatalf("submit %d %s", code, data)
	}
	view, err := s.ChannelInfo("ch", mainCaller)
	if err != nil || view.Status != ChanWaiting {
		t.Fatalf("unapproved work shown as %q, want waiting: %v", view.Status, err)
	}
	for _, client := range []string{a.main, a.owner} {
		code, data = a.do(client, "GET", "/requests", nil)
		if code != 200 || strings.Contains(data, "channel.delegate") != (client == a.owner) {
			t.Fatalf("wrong review visibility for owner=%v, status %d", client == a.owner, code)
		}
	}
}
