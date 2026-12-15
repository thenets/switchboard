package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJournalCatchupGap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.jsonl")
	data := `{"seq":1,"op":"state"}
damaged record
{"seq":3,"op":"add","item":{"id":"x","type":"assistant_text","_private":true},"raw":20}
{"seq":4,"op":"delta","id":"x","field":"_private","append":"secret"}
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	j, err := OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, seq := range []int64{0, 1, 5} {
		if _, _, cancel, ok := j.Subscribe(seq); ok {
			cancel()
			t.Fatalf("subscribed from unknown cursor %d", seq)
		}
	}
	past, _, cancel, ok := j.Subscribe(2)
	defer cancel()
	if !ok || past.Seq != 4 || past.Total != 3 || past.Len() != 2 {
		t.Fatalf("replay head=%d total=%d count=%d ok=%v", past.Seq, past.Total, past.Len(), ok)
	}
	add, private := past.At(0), past.At(1)
	if add.Seq != 3 || add.Raw != 0 || add.Item["_private"] != nil || private.Seq != 4 || private.Op != "noop" || strings.Contains(private.Append, "secret") {
		t.Fatalf("unexpected public operations: %+v %+v", add, private)
	}
}

func TestJournalCatchupRetainsReplayDuringAppend(t *testing.T) {
	j, err := OpenJournal(filepath.Join(t.TempDir(), "items.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	add := func(n int) error {
		j.Lock()
		defer j.Unlock()
		for range n {
			j.Add(Op{Op: "update", ID: "x", Patch: map[string]any{"_private": true}})
		}
		return j.Flush(0)
	}
	if err := add(600); err != nil {
		t.Fatal(err)
	}
	past, live, cancel, ok := j.Subscribe(100)
	defer cancel()
	if !ok || past.Seq != 600 || past.Len() != 500 {
		t.Fatalf("replay head=%d count=%d ok=%v", past.Seq, past.Len(), ok)
	}
	added := make(chan error, 1)
	go func() { added <- add(250) }()
	for i := range past.Len() {
		if op := past.At(i); op.Seq != int64(101+i) || op.Op != "noop" || op.Patch != nil {
			t.Fatalf("replay op %d: %+v", i, op)
		}
	}
	if err := <-added; err != nil {
		t.Fatal(err)
	}
	if len(live) != 250 {
		t.Fatalf("live queue has %d ops", len(live))
	}
	for i := range 250 {
		if op := <-live; op.Seq != int64(601+i) || op.Op != "noop" {
			t.Fatalf("live op %d: %+v", i, op)
		}
	}
}

func TestJournalCatchupSnapshotCursorWithPendingOp(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	j, err := OpenJournal(filepath.Join(dir, "items.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	j.Lock()
	j.Add(Op{Op: "state"})
	err = j.Flush(0)
	j.Unlock()
	if err == nil {
		t.Fatal("flush to a missing directory succeeded")
	}
	past, live, cancel, ok := j.Subscribe(j.Snapshot(0).Seq)
	defer cancel()
	if !ok || past.Seq != 1 || past.Len() != 0 {
		t.Fatalf("replay head=%d count=%d ok=%v", past.Seq, past.Len(), ok)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	j.Lock()
	j.Add(Op{Op: "state"})
	err = j.Flush(0)
	j.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(live) != 1 {
		t.Fatalf("live queue has %d ops", len(live))
	}
	if op := <-live; op.Seq != 2 {
		t.Fatalf("live op: %+v", op)
	}
}
