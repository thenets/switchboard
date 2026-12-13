package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecoverMain(t *testing.T) {
	s, h, m, _ := withMain(t)
	box := s.cfg.Sandbox.(*fakeSandbox)
	h.gone[m.Terminal] = true
	box.failPrep = true
	next, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer next.StopVocab()
	tick(next)
	if len(h.started) != 1 {
		t.Fatal("started before sandbox ready")
	}
	box.failPrep = false
	tick(next)
	check := func() Session {
		t.Helper()
		current, _ := next.Session("main")
		task, err := next.Send(m.ID, "hello")
		if err != nil || current.ID == m.ID || task.Session != current.ID || !current.live() {
			t.Fatalf("stale main routing: %v %s", err, current.Status)
		}
		return current
	}
	first := check()
	old, _ := next.Session(m.ID)
	if old.ReplacedBy != first.ID || old.Status != SessLost {
		t.Fatal("missing replacement link")
	}
	h.set(first.Terminal, "> ")
	tick(next)
	h.gone[first.Terminal] = true
	tick(next)
	second := check()
	if second.ID == first.ID || len(h.started) != 3 {
		t.Fatal("runtime loss")
	}
	a := newAPICaller(t, next)
	code, body := a.do(a.owner, "POST", "/sessions/"+m.ID+"/messages", map[string]any{"text": "phone", "voice": true})
	if code != 200 || !strings.Contains(body, `"session":"`+second.ID+`"`) {
		t.Fatalf("phone: %d %s", code, body)
	}
}

func TestRecoverHost(t *testing.T) {
	for _, name := range []string{"claude", "codex", "opencode"} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := newHarnessServer(t)
			h := &relayHost{fakeHost: newFakeHost()}
			s.cfg.Host = h
			bin := t.TempDir()
			t.Setenv("PATH", bin)
			s.cfg.Exe = filepath.Join(bin, "switchboard")
			for _, f := range []string{name, "sb-relay"} {
				if err := os.WriteFile(filepath.Join(bin, f), []byte("#!/bin/sh\nexit 0"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.SetSettings(Settings{Isolation: isolationHost}); err != nil {
				t.Fatal(err)
			}
			old, err := s.StartSession(name, t.TempDir(), "work", luiz)
			if err != nil {
				t.Fatal(err)
			}
			appendRaw(t, old, `{"kind":"ready","session":"prior"}`)
			task, err := s.Send(old.ID, "edit")
			if err != nil {
				t.Fatal(err)
			}
			tick(s)
			s.mu.Lock()
			prior, _ := s.findLocked(old.ID)
			prior.Status, prior.Prompt = SessWaiting, "edit"
			s.findTaskLocked(task.ID).Status = TaskWaiting
			s.saveLocked()
			s.mu.Unlock()
			h.gone[old.Terminal] = true
			s, err = New(s.cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer s.StopVocab()
			tick(s)
			if mustTask(t, s, task.ID).Status != TaskLost {
				t.Fatal("old task should remain lost")
			}
			got, _ := s.Session("work")
			if got.ID == old.ID || got.Dir != old.Dir || got.Mode != old.Mode || got.Prompt != "" || !strings.Contains(got.ModeNote, "permission") || !strings.Contains(strings.Join(h.argv, " "), "--resume prior") {
				t.Fatalf("recovery: %v %s", h.argv, got.ModeNote)
			}
			appendRaw(t, got, `{"kind":"ready","session":"prior"}`)
			tick(s)
			got, _ = s.Session("work")
			data, err := os.ReadFile(filepath.Join(got.Outbox, "in.jsonl"))
			if err != nil || len(data) != 0 || got.Status != SessIdle {
				t.Fatalf("expected idle without replay: %v %s", err, got.Status)
			}
		})
	}
}

type brokenStart struct {
	*fakeHost
	calls int
}

func (h *brokenStart) Start(string, string, map[string]string, []string, string) error {
	h.calls++
	return errors.New("fixture failure")
}

func TestRecoverOnce(t *testing.T) {
	h := &brokenStart{fakeHost: newFakeHost()}
	s := newTestServer(t, t.TempDir(), h.fakeHost)
	now := time.Now()
	s.clock = func() time.Time { return now }
	stopped, _ := s.StartSession("fake", t.TempDir(), "stopped", luiz)
	if err := s.Stop(stopped.ID); err != nil {
		t.Fatal(err)
	}
	s.cfg.Host = h
	s.reg.Sessions = append(s.reg.Sessions, &Session{ID: "finished", Agent: "fake", Dir: t.TempDir(), Status: SessExited, ExitCode: "0", Updated: now})
	for i, age := range []time.Duration{time.Hour, 25 * time.Hour} {
		id := []string{"recent", "expired"}[i]
		s.reg.Sessions = append(s.reg.Sessions, &Session{ID: id, Name: id, Agent: "fake", Dir: t.TempDir(), Status: SessLost, Updated: now.Add(-age), ActiveAt: now.Add(-age)})
	}
	tick(s)
	tick(s)
	next, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer next.StopVocab()
	tick(next)
	got, _ := next.Session("recent")
	if h.calls != 1 || got.Status != SessLost || !strings.Contains(got.ModeNote, "fixture failure") {
		t.Fatalf("attempts %d: %s", h.calls, got.ModeNote)
	}
}

func TestRecoverRemote(t *testing.T) {
	s, hub, _ := newHarnessServer(t)
	old, err := s.StartSessionOn("claude", "/home/dev/work/api", "remote", "lab", luiz)
	if err != nil {
		t.Fatal(err)
	}
	hub.setOnline(false)
	s.MachineGone("lab", []string{old.Terminal})
	tick(s)
	if len(hub.h.started) != 1 {
		t.Fatal("offline launch")
	}
	hub.setOnline(true)
	tick(s)
	got, _ := s.Session("remote")
	if got.ID == old.ID || got.Dir != old.Dir || got.Machine != "lab" || !got.live() {
		t.Fatal("remote not replaced")
	}
}

func TestRecoverContainer(t *testing.T) {
	h := newFakeHost()
	s := newStructuredServer(t, t.TempDir(), h, true)
	old, err := s.StartSession("oc", t.TempDir(), "work", luiz)
	if err != nil {
		t.Fatal(err)
	}
	box := s.cfg.Sandbox.(*relaySandbox)
	if len(box.last.Mounts) != 1 {
		t.Fatal("missing history mount")
	}
	if err := os.WriteFile(filepath.Join(box.last.Mounts[0].Host, "fixture"), []byte("history"), 0600); err != nil {
		t.Fatal(err)
	}
	appendRaw(t, old, `{"kind":"ready","session":"saved"}`)
	tick(s)
	h.gone[old.Terminal] = true
	next, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer next.StopVocab()
	tick(next)
	got, _ := next.Session(old.Name)
	if got.ID == old.ID || got.Container == "" || got.Mode != ModeStructured || !strings.Contains(strings.Join(box.last.Cmd, " "), "--resume saved") {
		t.Fatalf("missing resume: %v", box.last.Cmd)
	}
	if data, err := os.ReadFile(filepath.Join(box.last.Mounts[0].Host, "fixture")); err != nil || string(data) != "history" {
		t.Fatal("lost history")
	}
	// A process which disappears before ready must not be restarted again.
	appendRaw(t, got, `{"kind":"fatal","error":"resume rejected"}`)
	h.gone[got.Terminal] = true
	tick(next)
	tick(next)
	failed, _ := next.Session(got.ID)
	if len(h.started) != 2 || failed.Status != SessLost || !strings.Contains(failed.ModeNote, "resume rejected") {
		t.Fatal("restart loop or missing failure reason")
	}
}

func TestRecoverChannel(t *testing.T) {
	h := newFakeHost()
	s := newStructuredServer(t, t.TempDir(), h, true)
	s.cfg.ChannelsDir = t.TempDir()
	if _, err := s.CreateChannel("work", t.TempDir(), "", "oc", luiz); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendChannel("work", "first", "", "", luiz); err != nil {
		t.Fatal(err)
	}
	tick(s)
	old := channelSession(t, s, "work")
	appendRaw(t, old, `{"kind":"ready","session":"saved"}`)
	tick(s)
	h.gone[old.Terminal] = true
	tick(s)
	tick(s)
	prior, _ := s.Session(old.ID)
	if prior.ReplacedBy == "" || len(h.started) != 2 {
		t.Fatalf("expected one channel replacement: %s", prior.ReplacedBy)
	}
	got, _ := s.Session(prior.ReplacedBy)
	box := s.cfg.Sandbox.(*relaySandbox)
	if got.Channel != old.Channel || !strings.Contains(strings.Join(box.last.Cmd, " "), "--resume saved") || len(commands(t, got)) != 0 {
		t.Fatalf("channel recovery: %v", box.last.Cmd)
	}
}

func TestRecoverLegacyCodex(t *testing.T) {
	s, _, _ := newHarnessServer(t)
	old := Session{Agent: "codex", Mode: ModeStructured, Harness: "codex", HarnessSession: "ephemeral"}
	fresh := Session{Agent: old.Agent}
	if err := restoreLaunch(&fresh, &old, s.cfg.Agents["codex"]); err != nil {
		t.Fatal(err)
	}
	if fresh.resume != "" || !strings.Contains(fresh.ModeNote, "fresh") {
		t.Fatal("cannot resume an ephemeral thread")
	}
}

func TestRecoverWindowAndCancellation(t *testing.T) {
	s, h, m, _ := withMain(t)
	now := time.Now()
	s.clock = func() time.Time { return now }
	s.cfg.RecoveryWindow = time.Minute
	ready := make(chan struct{})
	s.cfg.ImagesChecked = ready
	h.gone[m.Terminal] = true
	tick(s)
	if err := s.Stop(m.ID); err != nil {
		t.Fatal(err)
	}
	close(ready)
	tick(s)
	if len(h.started) != 1 {
		t.Fatal("stop during Docker startup was ignored")
	}
	old, err := s.StartSession("boxed", t.TempDir(), "worker", luiz)
	if err != nil {
		t.Fatal(err)
	}
	box := s.cfg.Sandbox.(*fakeSandbox)
	box.failPrep = true
	h.gone[old.Terminal] = true
	tick(s)
	now = now.Add(2 * time.Minute)
	box.failPrep = false
	tick(s)
	if len(h.started) != 2 {
		t.Fatal("expired loss was retried")
	}
}

func TestRecoverManualMain(t *testing.T) {
	s, h, old, _ := withMain(t)
	h.gone[old.Terminal] = true
	next, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer next.StopVocab()
	manual, err := next.StartSession("main", "", "main", luiz)
	if err != nil {
		t.Fatal(err)
	}
	tick(next)
	prior, _ := next.Session(old.ID)
	if prior.ReplacedBy != manual.ID || len(h.started) != 2 {
		t.Fatal("manual main superseded or missing link")
	}
	if err := next.Stop(manual.ID); err != nil {
		t.Fatal(err)
	}
	tick(next)
	if len(h.started) != 2 {
		t.Fatal("restarted a stopped main")
	}
}
