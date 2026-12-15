package server

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"switchboard/internal/agent"
)

func TestChannelIsolationHostLaunch(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("restricted workers require macOS")
	}
	s, _, _ := newHarnessServer(t)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	for _, name := range []string{"sb-relay", "codex"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	s.cfg.Exe = filepath.Join(bin, "switchboard")
	h := &relayHost{fakeHost: newFakeHost()}
	s.cfg.Host = h
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sess := &Session{Agent: "codex", Channel: "channel", Mode: ModeStructured, Terminal: "restricted",
		ChannelRestricted: true, Dir: project, Log: filepath.Join(s.cfg.StateDir, "sessions", "restricted", "terminal.log")}
	priorEnv := map[string]string{"SWITCHBOARD_URL": "http://127.0.0.1", "SWITCHBOARD_OUTBOX": "/unrestricted"}
	if err := s.launchHostWorker(sess, s.cfg.Agents["codex"], priorEnv); err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(bin, "sb-relay"), "codex", "--channel-restricted",
		"--codex-bin", filepath.Join(bin, "codex"), "--dir", project, "--io", sess.Outbox}
	if !slices.Equal(h.argv, want) || h.dir != filepath.Dir(sess.Log) || sess.Persistent {
		t.Fatalf("unexpected host launch %q in %q", h.argv, h.dir)
	}
	if h.env["SWITCHBOARD_URL"] != "" || h.env["SWITCHBOARD_OUTBOX"] != "" {
		t.Fatal("restricted relay inherited the worker control environment")
	}
	if _, err := os.Lstat(filepath.Join(h.dir, "bin", "switchboard")); !os.IsNotExist(err) {
		t.Fatal("restricted relay received the normal worker shim")
	}
}

func TestChannelIsolationRequiresRestrictedRelayProof(t *testing.T) {
	root := t.TempDir()
	project, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "session")
	outbox := filepath.Join(dir, "outbox")
	if err := os.MkdirAll(outbox, 0700); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	sess := &Session{
		Agent: "codex", Channel: "channel", Mode: ModeStructured, Status: SessIdle,
		Dir: project, Log: filepath.Join(dir, "terminal.log"), Outbox: outbox,
	}
	if err := s.channelIsolationErrorLocked(sess); err == nil {
		t.Fatal("an existing unconfined relay was accepted")
	}
	sess.ChannelRestricted = true
	if err := s.channelIsolationErrorLocked(sess); err == nil {
		t.Fatal("the registry flag alone was accepted")
	}
	proof := filepath.Join(outbox, agent.ChannelCodexReady)
	if err := os.WriteFile(proof, []byte(project+"-wrong"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.channelIsolationErrorLocked(sess); err == nil {
		t.Fatal("proof from the wrong workspace was accepted")
	}
	if err := os.WriteFile(proof, []byte(project), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.channelIsolationErrorLocked(sess); err != nil {
		t.Fatal(err)
	}
	sess.Machine = "remote"
	if err := s.channelIsolationErrorLocked(sess); err == nil {
		t.Fatal("a proof enabled delivery to a remote worker")
	}
}
