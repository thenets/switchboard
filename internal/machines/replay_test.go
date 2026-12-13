package machines

import (
	"bufio"
	"net"
	"testing"
	"time"

	"switchboard/internal/node"
)

type replayTransport struct {
	Transport
	st Stream
}

func (t replayTransport) Stream([]string) (Stream, error) { return t.st, nil }

func TestReplayBeforeAttach(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	s := newSink(t)
	s.seq["worker"] = 4
	c := newConn(&Manager{sink: s}, "lab")
	done := make(chan error, 1)
	go func() { _, err := c.attach(replayTransport{st: a}, "bin", s.MachineSeqs("lab"), true); done <- err }()
	br := bufio.NewReader(b)
	hello, err := node.ReadMsg(br)
	if err != nil || hello.Seqs["worker"] != 4 {
		t.Fatal(err)
	}
	node.WriteMsg(b, &node.Msg{T: node.TWelcome, Proto: node.Proto, Sessions: []node.SessionInfo{{ID: "worker", LastSeq: 5}}})
	select {
	case <-done:
		t.Fatal("ready before replay")
	case <-time.After(40 * time.Millisecond):
	}
	node.WriteMsg(b, &node.Msg{T: node.TRec, Session: "worker", Rec: &node.Record{Seq: 5, Kind: node.KindSpeak, Text: "done"}})
	select {
	case err := <-done:
		if err != nil || s.MachineSeqs("lab")["worker"] != 5 {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("replay stuck")
	}
}

func TestSSHExpiryDuringReplay(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	ca, _ := testCA(t, t.TempDir(), &now)
	sink := newSink(t)
	sink.seq["worker"] = 1
	c := newConn(&Manager{sink: sink, cfg: Config{Credentials: ca}}, "lab")
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	done := make(chan error, 1)
	go func() { _, err := c.attach(replayTransport{st: a}, "bin", sink.MachineSeqs("lab"), true); done <- err }()
	if _, err := node.ReadMsg(bufio.NewReader(b)); err != nil {
		t.Fatal(err)
	}
	if err := node.WriteMsg(b, &node.Msg{T: node.TWelcome, Proto: node.Proto, Sessions: []node.SessionInfo{{ID: "worker", LastSeq: 2}}}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(24 * time.Hour)
	if _, err := ca.Status(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("published expired attachment")
		}
	case <-time.After(time.Second):
		t.Fatal("expired attachment still replaying")
	}
}
