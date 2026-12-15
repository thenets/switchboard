package server

import (
	"strings"
	"testing"

	"switchboard/internal/node"
)

func TestRemoteHarnessExitsBeforeDelivery(t *testing.T) {
	s, _, _ := newMachineServer(t, t.TempDir())
	ch, err := s.CreateChannelOn("api", "/home/dev/work/api", "", "fake", "lab", luiz)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.SendChannel(ch.ID, "first", "", "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	tick(s)
	sess := channelSession(t, s, ch.ID)
	s.MachineRecords("lab", sess.Terminal, []node.Record{{Seq: 1, Kind: node.KindExit, Code: "127"}})
	tick(s)
	updated, _ := s.Session(sess.ID)
	if !strings.Contains(updated.StartError, "127") {
		t.Fatalf("startup error missing: %s", updated.StartError)
	}
	got := mustTask(t, s, task.ID)
	if got.Status != TaskFailed || got.Session != sess.ID || !strings.Contains(got.Note, "lab") || !strings.Contains(got.Note, "127") {
		t.Fatalf("expected a visible failure without another launch: %+v", got)
	}
}
