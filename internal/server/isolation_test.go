package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type relayHost struct {
	*fakeHost
	argv []string
	env  map[string]string
	dir  string
}

func (h *relayHost) Start(name, dir string, env map[string]string, argv []string, log string) error {
	h.argv, h.env, h.dir = argv, env, dir
	return h.fakeHost.Start(name, dir, env, argv, log)
}

func TestWorkerIsolation(t *testing.T) {
	s, _, _ := newHarnessServer(t)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	s.cfg.Exe = filepath.Join(bin, "switchboard")
	h := &relayHost{fakeHost: newFakeHost()}
	s.cfg.Host = h
	s.cfg.Sandbox = nil
	a := newAPICaller(t, s)
	const path = "/machines/this/isolation"
	host := map[string]string{"isolation": "host"}
	for _, tok := range []string{a.main, a.agent} {
		if code, _ := a.do(tok, "POST", path, host); code != 403 {
			t.Fatalf("non-owner %d", code)
		}
	}
	for _, p := range []string{"/machines/lab/isolation", path} {
		mode := "host"
		if p == path {
			mode = "bad"
		}
		if code, _ := a.do(a.owner, "POST", p, map[string]string{"isolation": mode}); code != 400 {
			t.Fatalf("invalid %d", code)
		}
	}
	if code, body := a.do(a.owner, "GET", "/settings", nil); code != 200 || !strings.Contains(body, `"isolation":"container"`) {
		t.Fatal("container default missing")
	}
	var list []MachineHarnesses
	if code, body := a.do(a.main, "GET", "/harnesses", nil); code != 200 || json.Unmarshal([]byte(body), &list) != nil || len(list) != 2 {
		t.Fatal("main missing machine list")
	}
	if list[0].OS != runtime.GOOS || list[0].Isolation != "container" || list[1].OS != "linux" || list[1].Isolation != "host" {
		t.Errorf("machine facts: %+v", list)
	}
	if code, _ := a.do(a.owner, "POST", path, host); code != 200 {
		t.Fatal(code)
	}
	if _, body := a.do(a.owner, "GET", "/harness-preview", nil); !strings.Contains(body, `"isolation":"host"`) || !strings.Contains(body, `"isolation":"container"`) {
		t.Fatal("worker and main locations missing")
	}
	for _, name := range []string{"sb-relay", "claude", "codex", "opencode"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(`#!/bin/sh
case "${0##*/} $*" in
 *" --version") echo 1.2.3 ;;
 "codex login status") echo 'Logged in using ChatGPT' >&2 ;;
 "claude auth status") echo '{"loggedIn":true}' ;;
 "opencode auth list") echo '1 credential' ;;
 *) exit 2 ;;
esac
`), 0755); err != nil {
			t.Fatal(err)
		}
	}
	var here MachineHarnesses
	if code, body := a.do(a.main, "GET", "/harnesses?machine=this", nil); code != 200 || json.Unmarshal([]byte(body), &here) != nil || here.OS != runtime.GOOS || here.Isolation != "host" || !findHarness(here, "codex").Ready {
		t.Fatal("main missing host facts after isolation change")
	}
	for _, name := range []string{"claude", "codex", "opencode"} {
		st := s.localHarness(name)
		if !st.Ready || st.Version != "1.2.3" || st.SignedIn != SignedYes {
			t.Fatalf("%+v", st)
		}
		dir := t.TempDir()
		sess, err := s.StartSessionOn(name, dir, "", "this", luiz)
		if err != nil {
			t.Fatal(err)
		}
		if !sess.structured() || sess.Container != "" || sess.Outbox == "" || h.dir != dir || h.env["CODEX_HOME"] != "" || !strings.Contains(h.env["PATH"], bin) {
			t.Fatal(name, "bad host launch")
		}
		if name == "claude" {
			appendRaw(t, sess, `{"n":1,"kind":"ready","session":"s-1"}`,
				`{"n":2,"kind":"event","event":{"type":"control_request","request_id":"r-1","request":{"subtype":"can_use_tool","tool_name":"Edit","input":{"file_path":"notes.txt","old_string":"old","new_string":"new"},"tool_use_id":"toolu_1"}}}`)
			s.Pump()
			if got, _ := s.Session(sess.ID); got.Status != SessWaiting || got.Prompt != "edit" {
				t.Fatal("missing approval card")
			}
			if _, err := s.Answer(sess.ID, true); err != nil {
				t.Fatal(err)
			}
			if err := s.Interrupt(sess.ID); err != nil {
				t.Fatal(err)
			}
			if cmds := readCommands(t, sess); len(cmds) != 2 || cmds[0].Op != "permission" || cmds[0].Decision != "once" || cmds[1].Op != "interrupt" {
				t.Fatal("relay did not receive approval and interrupt")
			}
		}
		if strings.Contains(strings.Join(h.argv, " "), "--ask") {
			t.Fatal(h.argv)
		}
		for _, want := range []string{filepath.Join(bin, "sb-relay") + " " + name, "--dir " + dir, "--io " + sess.Outbox} {
			if !strings.Contains(strings.Join(h.argv, " "), want) {
				t.Fatal(h.argv)
			}
		}
	}
	s.cfg.Agents["codex"].Structured.Ask = []string{"bash", "edit"}
	if _, err := s.StartSessionOn("codex", t.TempDir(), "", "this", luiz); err != nil || !strings.Contains(strings.Join(h.argv, " "), "--ask bash,edit") {
		t.Fatalf("strict host launch %v: %v", h.argv, err)
	}
	if _, err := s.StartSessionOn("main", "", "", "", luiz); err == nil || !strings.Contains(err.Error(), "container sandbox") {
		t.Fatal("main must still require a container")
	}
	remote, err := s.StartSessionOn("claude", "/home/dev/work/api", "", "lab", luiz)
	if err != nil || remote.structured() || remote.Machine != "lab" {
		t.Fatal("remote worker changed")
	}
	s.StopVocab()
	again, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer again.StopVocab()
	if !again.localHarness("codex").Ready {
		t.Fatal("lost host setting")
	}
	if code, _ := a.do(a.owner, "POST", path, map[string]string{"isolation": "container"}); code != 200 || s.localHarness("opencode").Ready {
		t.Fatal("did not return to container")
	}
}

func TestHostProbeAnswers(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	bin := filepath.Join(os.Getenv("HOME"), ".local", "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, script, want string }{
		{"codex", "echo 'Not logged in' >&2; exit 1", SignedNo},
		{"codex", "echo 'unknown command' >&2; exit 2", SignedCantTell},
		{"claude", `echo '{"loggedIn":false}'; exit 1`, SignedNo},
		{"claude", "echo invalid", SignedCantTell},
		{"opencode", "echo '0 credentials'", SignedNo},
		{"opencode", "exit 2", SignedCantTell},
	} {
		exe := filepath.Join(bin, tc.name)
		if err := os.WriteFile(exe, []byte("#!/bin/sh\nif [ \"$1\" = --version ];then echo 2;exit;fi\n"+tc.script), 0700); err != nil {
			t.Fatal(err)
		}
		if hostBinary(tc.name) != exe {
			t.Fatal("missed user bin")
		}
		if got := probeLocalCLI(tc.name, exe); got.LoggedIn != tc.want || got.Version != "2" {
			t.Errorf("%s got %q, want %q", tc.name, got.LoggedIn, tc.want)
		}
	}
}

func TestLiveChannelIsolation(t *testing.T) {
	s, _, _ := newHarnessServer(t)
	a := newAPICaller(t, s)
	s.reg.Channels = []*Channel{{ID: "c1", Agent: "opencode"}}
	s.reg.Sessions = []*Session{{ID: "s1", Channel: "c1", Agent: "opencode", Status: SessIdle, Mode: ModeStructured}}
	code, body := a.do(a.owner, "GET", "/harness-preview?channel=c1", nil)
	if code != 200 || !strings.Contains(body, `"isolation":"host"`) || !strings.Contains(body, `"isolation":"container"`) {
		t.Fatal("live host worker should retain location after switching back")
	}
}

func TestContainLinuxWorkersKeepsMainHostAndRemote(t *testing.T) {
	s, _, main, _ := withMain(t)
	now := time.Now()
	agentName := ""
	for name, d := range s.cfg.Agents {
		if !d.IsMain() {
			agentName = name
			break
		}
	}
	if agentName == "" {
		t.Fatal("worker definition required")
	}
	type sample struct {
		id, terminal, machine string
	}
	for _, w := range []sample{{"local", "docker-worker", ""}, {"host", "", ""}, {"remote", "remote-worker", "lab"}} {
		s.reg.Sessions = append(s.reg.Sessions, &Session{ID: w.id, Agent: agentName, Status: SessIdle,
			Terminal: w.id, Container: w.terminal, Machine: w.machine, Updated: now, Created: now,
			Log: filepath.Join(s.cfg.StateDir, "sessions", w.id, "terminal.log")})
	}
	var removed []string
	s.containLinuxWorkers(func(name string) error {
		removed = append(removed, name)
		return nil
	})
	if len(removed) != 1 || removed[0] != "docker-worker" {
		t.Fatalf("worker containment targeted %v", removed)
	}
	worker, _ := s.Session("local")
	if worker.Status != SessLost || worker.Container != "docker-worker" || worker.RecoveryAttempted {
		t.Fatalf("worker was not held for recovery: %+v", worker)
	}
	for _, id := range []string{"host", "remote", main.ID} {
		if got, _ := s.Session(id); !got.live() {
			t.Errorf("containment changed %s: %s", id, got.Status)
		}
	}
}
