package server

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"switchboard/internal/agent"
)

func newMainWorkerTestServer(t *testing.T) (*Server, *relayHost, string) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("restricted workers require macOS")
	}
	s, _, _ := newHarnessServer(t)
	configureRestrictedCodexFixture(t, s)
	s.cfg.ChannelAssistant = HaikuChannelAssistant{}
	h := &relayHost{fakeHost: newFakeHost()}
	s.cfg.Host = h
	if _, err := s.SetSettings(Settings{Isolation: isolationHost}); err != nil {
		t.Fatal(err)
	}
	project, err := filepath.EvalSymlinks(configureTestProject(t, s))
	if err != nil {
		t.Fatal(err)
	}
	return s, h, project
}

func configureRestrictedCodexFixture(t *testing.T, s *Server) {
	t.Helper()
	defs, err := agent.LoadAll("")
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Agents["codex"] = defs["codex"]
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("CODEX_HOME", "")
	for _, name := range []string{"codex", "sb-relay"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	s.cfg.Exe = filepath.Join(bin, "switchboard")
}

func TestMainCodexWorkerStartsOnlyAfterApproval(t *testing.T) {
	s, h, project := newMainWorkerTestServer(t)
	req, err := s.StartSessionOn("Codex CLI", project, "worker", "this", mainCaller)
	if err != nil {
		t.Fatalf("restricted Main Codex start was refused: %v", err)
	}
	if !req.PendingStart || req.Status != SessWaiting || req.Prompt != "start" || len(h.started) != 0 {
		t.Fatalf("restricted Main Codex start did not wait for approval: %+v, launches %v", req, h.started)
	}
	s.Tick()
	if _, err := s.AnswerPrompt(req.ID, true, "start"); err != nil {
		t.Fatal(err)
	}
	sess, err := s.Session(req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sess.PendingStart || sess.StartedBy != OriginMain || !sess.ChannelRestricted ||
		sess.Mode != ModeStructured || sess.Harness != "codex" || sess.Channel != "" ||
		sess.Machine != "" || sess.Container != "" || sess.Persistent {
		t.Fatalf("approved session lost its restricted configuration: %+v", sess)
	}
	want := []string{s.hostRelay(), "codex", "--channel-restricted", "--codex-bin", hostBinary("codex"), "--dir", project, "--io", sess.Outbox}
	if len(h.started) != 1 || !slices.Equal(h.argv, want) || h.dir != filepath.Dir(sess.Log) || h.env["SWITCHBOARD_URL"] != "" {
		t.Fatalf("unexpected restricted launch %q in %q", h.argv, h.dir)
	}
	if err := s.channelIsolationErrorLocked(&sess); err == nil {
		t.Fatal("launch accepted without proof from the restricted relay")
	}
	if err := os.WriteFile(filepath.Join(sess.Outbox, agent.ChannelCodexReady), []byte(project), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.channelIsolationErrorLocked(&sess); err != nil {
		t.Fatalf("restricted Main Codex proof was refused: %v", err)
	}
}

func TestMainCodexWorkerRechecksRestrictionsOnApproval(t *testing.T) {
	for _, scenario := range []string{"project removed", "isolation changed", "structured sessions disabled", "denied"} {
		t.Run(scenario, func(t *testing.T) {
			s, h, project := newMainWorkerTestServer(t)
			req, err := s.StartSession("codex", project, "", mainCaller)
			if err != nil {
				t.Fatalf("restricted Main Codex start was refused: %v", err)
			}
			switch scenario {
			case "project removed":
				if err := os.Remove(project); err != nil {
					t.Fatal(err)
				}
			case "isolation changed":
				if _, err := s.SetSettings(Settings{Isolation: isolationContainer}); err != nil {
					t.Fatal(err)
				}
			case "structured sessions disabled":
				on := false
				if _, err := s.SetSettings(Settings{StructuredSessions: &on}); err != nil {
					t.Fatal(err)
				}
			}
			allow := scenario != "denied"
			if _, err := s.AnswerPrompt(req.ID, allow, "start"); (err != nil) != allow {
				t.Fatalf("answering a pending start after %s returned %v", scenario, err)
			}
			sess, err := s.Session(req.ID)
			if err != nil || sess.PendingStart || sess.Status != SessExited || len(h.started) != 0 {
				t.Fatalf("ineligible worker was not retired: %+v, launches %v, error %v", sess, h.started, err)
			}
		})
	}
}

func TestMainCodexWorkerAutomaticStartHasSameRestrictions(t *testing.T) {
	s, h, project := newMainWorkerTestServer(t)
	if _, err := s.SetSettings(Settings{MainStartsWorkers: StartFree}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartSessionOn("codex", project, "", "lab", mainCaller); err == nil {
		t.Fatal("accepted a remote Main Codex worker")
	}
	if _, err := s.StartSession("codex", t.TempDir(), "", mainCaller); err == nil {
		t.Fatal("accepted a project outside the configured roots")
	}
	if _, err := s.StartSession("vim", project, "", mainCaller); err == nil {
		t.Fatal("accepted a Main worker with an unsupported harness")
	}
	if len(h.started) != 0 {
		t.Fatalf("started ineligible workers: %v", h.started)
	}
	req, err := s.StartSession("codex", project, "", mainCaller)
	if err != nil {
		t.Fatalf("restricted Main Codex start was refused: %v", err)
	}
	if req.PendingStart || req.Mode != ModeStructured || req.StartedBy != OriginMain ||
		!req.ChannelRestricted || len(h.started) != 1 || !slices.Contains(h.argv, "--channel-restricted") {
		t.Fatalf("automatic start lost its restrictions: %+v, command %v", req, h.argv)
	}
}

func TestMainCodingHarnessParity(t *testing.T) {
	for _, name := range []string{"codex", "claude", "opencode"} {
		t.Run("channel/"+name, func(t *testing.T) {
			s, h, project := newMainWorkerTestServer(t)
			ch, err := s.CreateChannel("docs", project, "", name, mainCaller)
			if err != nil {
				t.Fatalf("Main coding channel was refused: %v", err)
			}
			if !ch.Pending || ch.Agent != name || ch.Branch != "" || len(h.started) != 0 {
				t.Fatalf("Main coding channel lost its requested harness or approval: %+v", ch)
			}
			objective := "Check the repository build status"
			if _, err := s.SendChannel(ch.ID, objective, "", "", mainCaller); err == nil || !strings.Contains(err.Error(), "approve") {
				t.Fatalf("pending channel did not tell Main to wait for approval: %v", err)
			}
			if _, err := s.AnswerChannel(ch.ID, true); err != nil {
				t.Fatal(err)
			}
			task, err := s.SendChannel(ch.ID, objective, "", "", mainCaller)
			if err != nil || task.Status != TaskWaiting || task.Delegation == nil || task.Delegation.Worker != "codex" {
				t.Fatalf("Main coding channel did not review a restricted assignment: %+v, %v", task, err)
			}
			card := delegationCard(&task)
			if name != "codex" && (!strings.Contains(card.Detail, agent.DisplayName(name)) || !strings.Contains(card.Detail, "restricted Codex")) {
				t.Fatalf("review hid the harness fallback: %+v", card)
			}
			s.Tick()
			if len(h.started) != 0 {
				t.Fatal("started before assignment review")
			}
			if _, err := s.AnswerAction(card.ID, true, false); err != nil {
				t.Fatal(err)
			}
			s.Tick()
			s.WaitLaunches()
			if len(h.started) != 1 || !slices.Contains(h.argv, "--channel-restricted") {
				t.Fatalf("approved assignment did not launch the confined relay: %v", h.argv)
			}
		})
		t.Run("worker/"+name, func(t *testing.T) {
			s, h, project := newMainWorkerTestServer(t)
			if name != "codex" {
				if _, err := s.SetSettings(Settings{MainStartsWorkers: StartFree}); err != nil {
					t.Fatal(err)
				}
			}
			req, err := s.StartSession(name, project, "", mainCaller)
			if err != nil {
				t.Fatalf("Main coding worker was refused: %v", err)
			}
			if !req.PendingStart || req.Agent != "codex" || len(h.started) != 0 {
				t.Fatalf("Main coding worker did not wait for restricted start approval: %+v", req)
			}
			if name != "codex" && (!strings.Contains(req.PromptTxt, agent.DisplayName(name)) || !strings.Contains(req.PromptTxt, "restricted Codex")) {
				t.Fatalf("review hid the harness fallback: %q", req.PromptTxt)
			}
			if _, err := s.AnswerPrompt(req.ID, true, "start"); err != nil || len(h.started) != 1 || !slices.Contains(h.argv, "--channel-restricted") {
				t.Fatalf("approved start did not launch the confined relay: %v, %v", err, h.argv)
			}
		})
	}

	t.Run("unavailable", func(t *testing.T) {
		s, h, project := newMainWorkerTestServer(t)
		if err := os.Remove(s.hostRelay()); err != nil {
			t.Fatal(err)
		}
		if _, err := s.StartSession("opencode", project, "", mainCaller); err == nil || !strings.Contains(err.Error(), "sb-relay") || !strings.Contains(err.Error(), "project harness") {
			t.Fatalf("unavailable Main coding worker did not explain recovery: %v", err)
		}
		if len(h.started) != 0 {
			t.Fatal("unavailable restricted path started a worker")
		}
	})

	t.Run("pending-project-channel", func(t *testing.T) {
		s, h, project := newMainWorkerTestServer(t)
		ch, err := s.CreateChannel("docs", project, "", "project", mainCaller)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.StartSession("codex", project, "", mainCaller); err == nil || !strings.Contains(err.Error(), "#"+ch.Name) || !strings.Contains(err.Error(), "deny") {
			t.Fatalf("pending channel ownership did not explain recovery: %v", err)
		}
		if _, err := s.AnswerChannel(ch.ID, true); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SendChannel(ch.ID, "Check the repository build status", "", "", mainCaller); err == nil || !strings.Contains(err.Error(), "run_project_action") {
			t.Fatalf("project channel did not name its verified action tool: %v", err)
		}
		if len(h.started) != 0 {
			t.Fatal("started a worker in a channel's folder")
		}
	})
}
