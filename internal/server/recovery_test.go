package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"switchboard/internal/host"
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

type testLinuxMain struct {
	selects int
	ready   bool
}

func (j *testLinuxMain) Select(string, string) (string, error) {
	j.selects++
	if !j.ready {
		return "", errors.New("Docker and Bubblewrap are still unavailable")
	}
	return host.MainBubblewrap, nil
}

func (j *testLinuxMain) Command(string, string, host.RunSpec) []string {
	return []string{"isolated-main"}
}

func TestLinuxMainRecoveryWaitsForBackend(t *testing.T) {
	s, h, m, _ := withMain(t)
	h.gone[m.Terminal] = true
	jail := &testLinuxMain{}
	s.cfg.MainJail = jail
	s.cfg.Sandbox = nil
	next, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer next.StopVocab()
	now := time.Now()
	next.clock = func() time.Time { return now }
	tick(next)
	old, _ := next.Session(m.ID)
	if old.RecoveryAttempted || old.ReplacedBy != "" || jail.selects != 1 {
		t.Fatalf("backend outage spent a recovery attempt: %+v (%d)", old, jail.selects)
	}
	jail.ready = true
	tick(next)
	if jail.selects != 1 {
		t.Fatal("recovery retried before its backoff elapsed")
	}
	now = now.Add(5 * time.Second)
	tick(next)
	old, _ = next.Session(m.ID)
	current, err := next.Session(old.ReplacedBy)
	if err != nil || current.MainBackend != host.MainBubblewrap || current.Container != "" || strings.Contains(current.ModeNote, "Mac") {
		t.Fatalf("replacement did not use Bubblewrap: %+v, %v", current, err)
	}
	if got := len(h.started); got != 2 {
		t.Fatalf("%d terminals started, want 2", got)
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

func TestRecoverChannelWaitsForSandboxAfterStartup(t *testing.T) {
	h := newFakeHost()
	s := newStructuredServer(t, t.TempDir(), h, true)
	s.cfg.ChannelsDir = t.TempDir()
	imagesChecked := make(chan struct{})
	close(imagesChecked)
	s.cfg.ImagesChecked = imagesChecked
	now := time.Now()
	s.clock = func() time.Time { return now }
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
	box := s.cfg.Sandbox.(*relaySandbox)
	box.failPrep = true
	h.gone[old.Terminal] = true
	tick(s)
	queued, err := s.SendChannelSpoken("work", "next turn", "continue", "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	checkPending := func() {
		t.Helper()
		prior, _ := s.Session(old.ID)
		task := mustTask(t, s, queued.ID)
		if prior.RecoveryAttempted || prior.ReplacedBy != "" || task.Status != TaskQueued || task.Session != "" {
			t.Fatalf("sandbox outage consumed recovery or queued turn: attempted=%t replacement=%q task=%s session=%q",
				prior.RecoveryAttempted, prior.ReplacedBy, task.Status, task.Session)
		}
	}
	tick(s)
	checkPending()
	box.failPrep = false
	tick(s)
	checkPending()
	now = now.Add(5 * time.Second)
	tick(s)
	prior, _ := s.Session(old.ID)
	got := channelSession(t, s, "work")
	task := mustTask(t, s, queued.ID)
	if prior.ReplacedBy != got.ID || len(h.started) != 2 || task.Session != got.ID ||
		!strings.Contains(strings.Join(box.last.Cmd, " "), "--resume saved") {
		t.Fatalf("did not recover the channel and its queued turn: replacement=%q session=%q launches=%d task session=%q cmd=%v",
			prior.ReplacedBy, got.ID, len(h.started), task.Session, box.last.Cmd)
	}

	// A ready sandbox with a missing image is a failed attempt. It must not
	// restart the channel again after the image returns.
	appendRaw(t, got, `{"kind":"ready","session":"saved"}`)
	tick(s)
	h.gone[got.Terminal] = true
	box.noImage = map[string]bool{s.cfg.Agents[got.Agent].Container.Image: true}
	tick(s)
	tick(s)
	lost, _ := s.Session(got.ID)
	failed, _ := s.Session(lost.ReplacedBy)
	if failed.Status != SessLost || !failed.RecoveryAttempted || !strings.Contains(failed.ModeNote, "not built") {
		t.Fatalf("expected one failed replacement for missing image: %+v", failed)
	}
	box.noImage = nil
	now = now.Add(time.Minute)
	tick(s)
	if len(h.started) != 2 {
		t.Fatalf("retried a failed replacement after the image returned: %d launches", len(h.started))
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

const oldIsolationFailure = "recovery failed: worker isolation or mode changed"

func TestRecoverIsolationMigration(t *testing.T) {
	for _, mode := range []string{ModeTerminal, ModeStructured} {
		t.Run(mode, func(t *testing.T) {
			s, _, _ := newHarnessServer(t)
			h := &relayHost{fakeHost: newFakeHost()}
			s.cfg.Host = h
			s.cfg.Sandbox = nil // The old container must not gate a host launch.
			bin := t.TempDir()
			t.Setenv("PATH", bin)
			s.cfg.Exe = filepath.Join(bin, "switchboard")
			files := []string{"claude"}
			if mode == ModeStructured {
				files = append(files, "sb-relay")
			}
			for _, f := range files {
				if err := os.WriteFile(filepath.Join(bin, f), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.SetSettings(Settings{Isolation: isolationHost}); err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			old := &Session{ID: "sold", Agent: "claude", Name: "work", Dir: t.TempDir(), Mode: mode, Container: "old", Status: SessLost, Updated: now, RecoveryAttempted: true, ModeNote: oldIsolationFailure}
			if mode == ModeStructured {
				old.Harness, old.HarnessSession, old.Persistent = "claude", "old-thread", true
				old.Log = filepath.Join(t.TempDir(), "terminal.log")
				if err := os.Mkdir(filepath.Join(filepath.Dir(old.Log), "history"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			unrelated := *old
			unrelated.ID, unrelated.Name, unrelated.ModeNote = "sother", "other", oldIsolationFailure+" (unrelated)"
			s.reg.Sessions = append(s.reg.Sessions, old, &unrelated)
			s.saveLocked()
			next, err := New(s.cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer next.StopVocab()
			next.clock = func() time.Time { return now.Add(time.Hour) }
			tick(next)
			got, _ := next.Session(old.Name)
			prior, _ := next.Session(old.ID)
			if len(h.started) != 1 || got.ID == old.ID || got.Container != "" || got.Mode != mode || got.Harness != old.Harness || got.Dir != old.Dir || h.dir != old.Dir || prior.ReplacedBy != got.ID {
				t.Fatalf("missing host replacement: %q %q %v", got.ID, got.ModeNote, h.argv)
			}
			if !strings.Contains(got.ModeNote, "container") || !strings.Contains(got.ModeNote, "Mac") {
				t.Fatalf("missing move note: %q", got.ModeNote)
			}
			if mode == ModeStructured {
				if h.argv[0] != s.hostRelay() || strings.Contains(strings.Join(h.argv, " "), "--resume") || !strings.Contains(got.ModeNote, "unavailable") {
					t.Fatalf("unsafe resume: %v %q", h.argv, got.ModeNote)
				}
			} else if strings.Join(h.argv, " ") != strings.ReplaceAll(strings.Join(s.cfg.Agents[old.Agent].Command, " "), ExePlaceholder, s.cfg.Exe) {
				t.Fatalf("terminal command changed: %v", h.argv)
			}
			again, err := New(next.cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer again.StopVocab()
			tick(again)
			if len(h.started) != 1 {
				t.Fatal("migration ran twice")
			}
		})
	}
}

func TestRecoverChangedMode(t *testing.T) {
	h := newFakeHost()
	s := newStructuredServer(t, t.TempDir(), h, true)
	old, err := s.StartSession("oc", t.TempDir(), "work", luiz)
	if err != nil {
		t.Fatal(err)
	}
	appendRaw(t, old, `{"kind":"ready","session":"saved"}`)
	tick(s)
	off := false
	if _, err := s.SetSettings(Settings{StructuredSessions: &off}); err != nil {
		t.Fatal(err)
	}
	h.gone[old.Terminal] = true
	tick(s)
	got, _ := s.Session(old.Name)
	cmd := s.cfg.Sandbox.(*relaySandbox).last.Cmd
	if got.ID == old.ID || got.Mode != ModeTerminal || got.Harness != "" || strings.Join(cmd, " ") != "opencode" || !strings.Contains(got.ModeNote, "terminal") {
		t.Fatalf("mode %q note %q command %v", got.Mode, got.ModeNote, cmd)
	}
}

func TestRecoverRetry(t *testing.T) {
	h := &brokenStart{fakeHost: newFakeHost()}
	s := newTestServer(t, t.TempDir(), h.fakeHost)
	s.cfg.Host = h
	now := time.Now()
	s.clock = func() time.Time { return now }
	old := &Session{ID: "sold", Agent: "fake", Name: "work", Dir: t.TempDir(), Mode: ModeTerminal, Status: SessLost, Updated: now, RecoveryAttempted: true, ModeNote: "recovery failed: fixture failure"}
	s.reg.Sessions = append(s.reg.Sessions, old)
	a := newAPICaller(t, s)
	post := func(token, ref string) int {
		code, _ := a.do(token, "POST", "/sessions/"+ref+"/recover", nil)
		return code
	}
	for _, tok := range []string{a.agent, a.main} {
		if code := post(tok, old.ID); code != 403 {
			t.Fatalf("non-owner got %d", code)
		}
	}
	if code := post(a.owner, "work"); code != 200 {
		t.Fatalf("owner got %d", code)
	}
	if post(a.owner, old.ID) == 200 {
		t.Fatal("duplicate retry accepted")
	}
	tick(s)
	tick(s)
	if h.calls != 1 || !old.RecoveryAttempted || !strings.Contains(old.ModeNote, "fixture failure") {
		t.Fatalf("failed retry: %d %s", h.calls, old.ModeNote)
	}
	next, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer next.StopVocab()
	tick(next)
	if h.calls != 1 {
		t.Fatal("retried again on reboot")
	}
	next.cfg.Host = h.fakeHost
	a.s = next
	if post(a.owner, old.ID) != 200 {
		t.Fatal("owner retry rejected")
	}
	tick(next)
	got, _ := next.Session("work")
	if got.ID == old.ID || !got.live() || post(a.owner, old.ID) == 200 || post(a.owner, got.ID) == 200 {
		t.Fatal("bad replacement or accepted duplicate")
	}
	if err := next.Stop(got.ID); err != nil {
		t.Fatal(err)
	}
	if post(a.owner, got.ID) == 200 {
		t.Fatal("recovered stopped session")
	}
}

func TestRecoverHostToContainer(t *testing.T) {
	h := newFakeHost()
	s := newStructuredServer(t, t.TempDir(), h, true)
	now := time.Now()
	s.clock = func() time.Time { return now }
	old := &Session{ID: "sold", Name: "worker", Agent: "oc", Mode: ModeStructured, Harness: "opencode", HarnessSession: "host-id", Persistent: true, Status: SessLost, Updated: now, Dir: t.TempDir()}
	s.reg.Sessions = append(s.reg.Sessions, old)
	box := s.cfg.Sandbox.(*relaySandbox)
	box.failPrep = true
	tick(s)
	if old.RecoveryAttempted {
		t.Fatal("used attempt before destination ready")
	}
	box.failPrep = false
	tick(s)
	got, _ := s.Session(old.Name)
	if got.ID == old.ID || got.Container == "" || !got.structured() || got.Dir != old.Dir || strings.Contains(strings.Join(box.last.Cmd, " "), "--resume") || !strings.Contains(got.ModeNote, "unavailable") {
		t.Fatalf("bad cross-isolation launch: %v %s", box.last.Cmd, got.ModeNote)
	}
}

func TestRecoverMigrationFailureOnce(t *testing.T) {
	h := &brokenStart{fakeHost: newFakeHost()}
	s := newTestServer(t, t.TempDir(), h.fakeHost)
	s.cfg.Host = h
	now := time.Now()
	old := &Session{ID: "sold", Name: "worker", Agent: "fake", Dir: t.TempDir(), Mode: ModeTerminal, Container: "old", Status: SessLost, Updated: now, RecoveryAttempted: true, ModeNote: oldIsolationFailure}
	s.reg.Sessions = append(s.reg.Sessions, old)
	s.saveLocked()
	for range 2 {
		next, err := New(s.cfg)
		if err != nil {
			t.Fatal(err)
		}
		next.clock = func() time.Time { return now.Add(time.Hour) }
		tick(next)
		got, _ := next.Session(old.ID)
		if h.calls != 1 || !got.RecoveryAttempted || !strings.Contains(got.ModeNote, "fixture failure") {
			t.Fatalf("migration attempted %d times: %s", h.calls, got.ModeNote)
		}
		next.StopVocab()
	}
}

func TestRecoverRetryContainerHistory(t *testing.T) {
	h := newFakeHost()
	s := newStructuredServer(t, t.TempDir(), h, true)
	old, err := s.StartSession("oc", t.TempDir(), "work", luiz)
	if err != nil {
		t.Fatal(err)
	}
	appendRaw(t, old, `{"kind":"ready","session":"saved"}`)
	tick(s)
	h.gone[old.Terminal] = true
	s.cfg.Host = &brokenStart{fakeHost: h}
	tick(s)
	s.cfg.Host = h
	if err := s.RetryRecovery(old.ID); err != nil {
		t.Fatal(err)
	}
	tick(s)
	got, _ := s.Session(old.Name)
	box := s.cfg.Sandbox.(*relaySandbox)
	if got.ID == old.ID || !strings.Contains(strings.Join(box.last.Cmd, " "), "--resume saved") {
		t.Fatalf("retry lost the history: %s", got.ModeNote)
	}
}
