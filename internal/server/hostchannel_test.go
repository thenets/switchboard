package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/host"
)

func TestHostChannelPath(t *testing.T) {
	s, _, _ := newHarnessServer(t)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	userBin := filepath.Join(os.Getenv("HOME"), ".local", "bin")
	if err := os.MkdirAll(userBin, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, script string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	// Model a pane whose PATH reverts to the tmux server's minimal PATH.
	// Execute the actual pane argv, including the relay's command lookup.
	write(filepath.Join(bin, "tmux"), `
while [ "$#" -gt 0 ]; do
	case "$1" in
	-e) shift; export "$1" ;;
	--) shift; PATH=/usr/bin:/bin; exec "$@" ;;
	esac
	shift
done
`)
	write(filepath.Join(bin, "sb-relay"), `exec "$1" run`)
	write(filepath.Join(userBin, "claude"), `
case "$1" in
	--version) echo 1 ;;
	auth) echo '{"loggedIn":true}' ;;
	run) echo "$SWITCHBOARD_HOST_WORKER" > "$HOME/ran" ;;
esac
`)
	s.cfg.Exe = filepath.Join(bin, "switchboard")
	s.cfg.Host = host.Tmux{Socket: "test-host-channel"}
	if _, err := s.SetSettings(Settings{Isolation: isolationHost}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateChannel("work", t.TempDir(), "", "claude", luiz); err != nil {
		t.Fatal(err)
	}
	task, err := s.SendChannel("work", "hello", "", "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	tick(s)
	if got, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "ran")); err != nil || strings.TrimSpace(string(got)) != "1" {
		t.Fatalf("host claude did not run: %s", mustTask(t, s, task.ID).Note)
	}
}

func TestHostTerminalEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	h := &relayHost{fakeHost: newFakeHost()}
	s := newTestServer(t, t.TempDir(), h.fakeHost)
	s.cfg.Host = h
	sess, err := s.StartSession("fake", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	want := hostPath() + string(os.PathListSeparator) + filepath.Dir(s.cfg.Exe)
	if sess.Mode != ModeTerminal || h.env["PATH"] != want || h.env["HOME"] != home || h.env["SWITCHBOARD_HOST_WORKER"] != "1" {
		t.Fatal("terminal did not receive host worker environment")
	}
}
