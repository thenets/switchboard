package server

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"switchboard/internal/agent"
)

func newMainWorkerTestServer(t *testing.T) (*Server, *relayHost, string) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("restricted workers require macOS")
	}
	s, _, _ := newHarnessServer(t)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("CODEX_HOME", "")
	for _, name := range []string{"codex", "sb-relay"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	s.cfg.Exe = filepath.Join(bin, "switchboard")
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
	if _, err := s.StartSession("claude", project, "", mainCaller); err == nil {
		t.Fatal("accepted a Main worker with another harness")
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
