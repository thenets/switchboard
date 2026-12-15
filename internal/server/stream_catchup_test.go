package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"switchboard/internal/native"
)

func catchupSession(t *testing.T) (*Server, Session) {
	t.Helper()
	s := newStructuredServer(t, t.TempDir(), newFakeHost(), true)
	sess, err := s.StartSession("oc", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	return s, sess
}

func catchupAppend(j *native.Journal, count int, text string) error {
	j.Lock()
	defer j.Unlock()
	for range count {
		j.Add(native.Op{Op: "update", ID: "x", Patch: map[string]any{"text": text, "_hidden": "secret"}})
	}
	return j.Flush(5)
}

type catchupFrame struct {
	native.Op
	From int64       `json:"from"`
	Ops  []native.Op `json:"ops"`
}

func readCatchupFrame(t *testing.T, r *bufio.Reader) (catchupFrame, int) {
	t.Helper()
	for {
		line, err := r.ReadString('\n')
		if err == io.EOF {
			return catchupFrame{}, 0
		}
		if err != nil {
			t.Fatal(err)
		}
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			var out catchupFrame
			if err := json.Unmarshal([]byte(data), &out); err != nil {
				t.Fatalf("invalid stream frame: %v", err)
			}
			if strings.Contains(data, "_hidden") || strings.Contains(data, `"raw":`) {
				t.Fatal("stream exposed a private field")
			}
			return out, len(line) + 1
		}
	}
}

func openCatchupStream(t *testing.T, url string) *bufio.Reader {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("status=%s content-type=%s", resp.Status, resp.Header.Get("Content-Type"))
	}
	return bufio.NewReader(resp.Body)
}

func assertCatchupReplay(t *testing.T, r *bufio.Reader, after, head int64, batched bool) {
	t.Helper()
	for want := after + 1; want <= head; {
		frame, size := readCatchupFrame(t, r)
		ops := frame.Ops
		if batched {
			if frame.Op.Op != "batch" || len(ops) == 0 || len(ops) > 128 || size > 128<<10 || frame.From != want || frame.Seq != ops[len(ops)-1].Seq {
				t.Fatalf("batch %s %d–%d with %d ops and %d bytes, wanted first seq %d", frame.Op.Op, frame.From, frame.Seq, len(ops), size, want)
			}
		} else {
			ops = []native.Op{frame.Op}
		}
		for _, op := range ops {
			if op.Seq != want || op.Op != "update" || want > head {
				t.Fatalf("replay op %d %q, want %d update ending at %d", op.Seq, op.Op, want, head)
			}
			want++
		}
	}
}

func TestStreamCatchupReplayFrames(t *testing.T) {
	for _, tt := range []struct {
		name      string
		head      int
		after     int
		text      string
		query     string
		wantBatch bool
	}{
		{"legacy", 160, 0, "sample", "", false},
		{"small", 160, 128, "sample", "&batch=1", false},
		{"batch-count-cap", 320, 0, "sample", "&batch=1", true},
		{"batch-byte-cap", 130, 0, strings.Repeat("<&\n", 200), "&batch=1", true},
		{"cheap-large", 600, 0, "sample", "&batch=1", true},
		{"partial-large", 20004, 15003, strings.Repeat("a", 64), "&batch=1", true},
		{"forced-large", 600, 0, strings.Repeat("a", 512), "&batch=1&replay=1", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, sess := catchupSession(t)
			j, err := s.Journal(sess.ID)
			if err != nil {
				t.Fatal(err)
			}
			start := j.Snapshot(0).Seq
			if err := catchupAppend(j, tt.head, tt.text); err != nil {
				t.Fatal(err)
			}
			httpServer := httptest.NewServer(s.Handler())
			t.Cleanup(httpServer.Close)
			after, head := start+int64(tt.after), start+int64(tt.head)
			r := openCatchupStream(t, fmt.Sprintf("%s/sessions/%s/stream?after=%d%s", httpServer.URL, sess.ID, after, tt.query))
			assertCatchupReplay(t, r, after, head, tt.wantBatch)
			if err := catchupAppend(j, 1, "live"); err != nil {
				t.Fatal(err)
			}
			live, _ := readCatchupFrame(t, r)
			if live.Seq != head+1 || live.Op.Op != "update" || live.Patch["text"] != "live" {
				t.Fatalf("live op: %+v", live)
			}
		})
	}
}

func TestStreamCatchupSnapshotHint(t *testing.T) {
	s, sess := catchupSession(t)
	j, err := s.Journal(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	after := j.Snapshot(0).Seq
	if err := catchupAppend(j, 600, strings.Repeat("a", 512)); err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(s.Handler())
	t.Cleanup(httpServer.Close)
	url := httpServer.URL + "/sessions/" + sess.ID
	r := openCatchupStream(t, fmt.Sprintf("%s/stream?after=%d&batch=1", url, after))
	hint, _ := readCatchupFrame(t, r)
	if hint.Op.Op != "snapshot" || hint.Seq != after+600 {
		t.Fatalf("expected snapshot hint, got %+v", hint)
	}
	if frame, size := readCatchupFrame(t, r); size != 0 {
		t.Fatalf("data after snapshot hint: %+v", frame)
	}
	if err := catchupAppend(j, 1, "before snapshot"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(url + "/items")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var snapshot native.Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&snapshot); err != nil || snapshot.Seq != hint.Seq+1 {
		t.Fatalf("snapshot seq=%d, error=%v", snapshot.Seq, err)
	}
	r = openCatchupStream(t, fmt.Sprintf("%s/stream?after=%d&batch=1", url, snapshot.Seq))
	if err := catchupAppend(j, 1, "after snapshot"); err != nil {
		t.Fatal(err)
	}
	assertCatchupReplay(t, r, snapshot.Seq, snapshot.Seq+1, false)
}

func TestStreamCatchupOversizedFrame(t *testing.T) {
	s, sess := catchupSession(t)
	j, err := s.Journal(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	after := j.Snapshot(0).Seq
	for _, block := range []struct {
		count int
		text  string
	}{{32, "small"}, {1, strings.Repeat("<", 25<<10)}, {32, "small"}} {
		if err := catchupAppend(j, block.count, block.text); err != nil {
			t.Fatal(err)
		}
	}
	httpServer := httptest.NewServer(s.Handler())
	t.Cleanup(httpServer.Close)
	url := fmt.Sprintf("%s/sessions/%s/stream?after=%d&batch=1", httpServer.URL, sess.ID, after)
	r := openCatchupStream(t, url)
	hint, _ := readCatchupFrame(t, r)
	if hint.Op.Op != "snapshot" || hint.Seq != after+65 {
		t.Fatalf("expected snapshot hint, got %+v", hint)
	}
	r = openCatchupStream(t, url+"&replay=1")
	assertCatchupReplay(t, r, after, after+32, true)
	large, size := readCatchupFrame(t, r)
	if large.Op.Op != "update" || large.Seq != after+33 || size <= 128<<10 {
		t.Fatalf("oversized op %q seq=%d bytes=%d", large.Op.Op, large.Seq, size)
	}
	assertCatchupReplay(t, r, after+33, after+65, true)
}

func TestStreamCatchupResetsInvalidCursors(t *testing.T) {
	s, sess := catchupSession(t)
	data := `{"seq":1,"op":"state"}` + "\n" + `{"seq":3,"op":"state"}` + "\n"
	if err := os.WriteFile(s.itemsPath(&sess), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	delete(s.journals, sess.ID)
	s.mu.Unlock()
	httpServer := httptest.NewServer(s.Handler())
	t.Cleanup(httpServer.Close)
	for _, after := range []int64{1, 4} {
		r := openCatchupStream(t, fmt.Sprintf("%s/sessions/%s/stream?after=%d&batch=1&replay=1", httpServer.URL, sess.ID, after))
		reset, _ := readCatchupFrame(t, r)
		if reset.Op.Op != "reset" || reset.Seq != 0 {
			t.Fatalf("cursor %d: expected reset, got %+v", after, reset)
		}
		if frame, size := readCatchupFrame(t, r); size != 0 {
			t.Fatalf("data after reset: %+v", frame)
		}
	}
}

type catchupBlockedWriter struct {
	*httptest.ResponseRecorder
	started chan struct{}
	release chan struct{}
}

func (w *catchupBlockedWriter) Flush() {
	if !w.Flushed {
		close(w.started)
		<-w.release
	}
	w.ResponseRecorder.Flush()
}

func TestStreamCatchupSlowReaderDrainsClosedChannel(t *testing.T) {
	s, sess := catchupSession(t)
	j, err := s.Journal(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	after := j.Snapshot(0).Seq
	if err := catchupAppend(j, 40, "replay"); err != nil {
		t.Fatal(err)
	}
	w := &catchupBlockedWriter{httptest.NewRecorder(), make(chan struct{}), make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("/sessions/%s/stream?after=%d&batch=1", sess.ID, after), nil)
	done := make(chan struct{})
	h := s.Handler()
	go func() {
		h.ServeHTTP(w, r)
		close(done)
	}()
	select {
	case <-w.started:
	case <-ctx.Done():
		close(w.release)
		t.Fatal("initial replay flush did not start")
	}
	// Writes proceed while the replay is blocked. The subscriber keeps the
	// queued prefix and is removed when its bounded queue overflows.
	appended := make(chan error, 1)
	go func() { appended <- catchupAppend(j, 300, "live") }()
	select {
	case err := <-appended:
		close(w.release)
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		close(w.release)
		t.Fatal("journal append blocked on the writer")
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("stream did not exit after draining the closed channel")
	}
	reader := bufio.NewReader(w.Body)
	assertCatchupReplay(t, reader, after, after+40, true)
	assertCatchupReplay(t, reader, after+40, after+40+256, false)
	if frame, size := readCatchupFrame(t, reader); size != 0 {
		t.Fatalf("data after live queue drained: %+v", frame)
	}
}
