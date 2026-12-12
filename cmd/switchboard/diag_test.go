package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"switchboard/internal/diag"
)

func appendLines(t *testing.T, root, client, day string, lines ...string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Join(root, client), 0o700)
	f, err := os.OpenFile(filepath.Join(root, client, day+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, l := range lines {
		_, _ = f.WriteString(l + "\n")
	}
}

// syncBuf is a buffer the follow loop writes while the test reads.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func TestRunDiagMergesAppAndServer(t *testing.T) {
	root := t.TempDir()
	appendLines(t, root, "iPhone", "2026-12-12",
		`{"t":"2026-12-12T10:00:01.000Z","ev":"conv.start","conv":"abcd1234"}`,
		`{"t":"2026-12-12T10:00:03.000Z","ev":"turn.sent","conv":"abcd1234","task":"t1","len":12}`)
	appendLines(t, root, "server", "2026-12-12",
		`{"t":"2026-12-12T10:00:03.200Z","ev":"srv.msg.in","task":"t1"}`,
		`{"t":"2026-12-12T10:00:02.000Z","ev":"srv.sse.connect","client":"iPhone"}`)
	var out bytes.Buffer
	if err := runDiag(context.Background(), &out, root, diag.Filter{}, false, time.UTC, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"10:00:01.000 iPhone     abcd conv.start",
		"10:00:02.000 server     -    srv.sse.connect        client=iPhone",
		"10:00:03.000 iPhone     abcd turn.sent              len=12 task=t1",
		"10:00:03.200 server     -    srv.msg.in             task=t1",
	}, "\n") + "\n"
	if out.String() != want {
		t.Errorf("timeline:\n%s\nwant:\n%s", out.String(), want)
	}

	out.Reset()
	_ = runDiag(context.Background(), &out, filepath.Join(root, "none"), diag.Filter{}, false, time.UTC, time.Millisecond)
	if !strings.HasPrefix(out.String(), "no diagnostics") {
		t.Errorf("empty: %q", out.String())
	}
}

func TestRunDiagFollow(t *testing.T) {
	root := t.TempDir()
	appendLines(t, root, "iPhone", "2026-12-12", `{"t":"2026-12-12T10:00:01.000Z","ev":"first"}`)
	ctx, cancel := context.WithCancel(context.Background())
	var out syncBuf
	done := make(chan error)
	go func() { done <- runDiag(ctx, &out, root, diag.Filter{}, true, time.UTC, 5*time.Millisecond) }()
	waitFor := func(s string) {
		t.Helper()
		for i := 0; i < 400 && !strings.Contains(out.String(), s); i++ {
			time.Sleep(5 * time.Millisecond)
		}
		if !strings.Contains(out.String(), s) {
			t.Fatalf("never printed %q:\n%s", s, out.String())
		}
	}
	waitFor("first")
	appendLines(t, root, "server", "2026-12-12", `{"t":"2026-12-12T10:00:02.000Z","ev":"second"}`)
	waitFor("second")
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out.String(), "first"); n != 1 {
		t.Errorf("first printed %d times:\n%s", n, out.String())
	}
}

func TestParseSince(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	if got, _ := parseSince("10m", now); !got.Equal(now.Add(-10 * time.Minute)) {
		t.Errorf("10m: %v", got)
	}
	if got, _ := parseSince("all", now); !got.IsZero() {
		t.Errorf("all: %v", got)
	}
	if got, _ := parseSince("2026-12-12T09:00:00Z", now); got.Hour() != 9 {
		t.Errorf("time: %v", got)
	}
	if _, err := parseSince("yesterday", now); err == nil {
		t.Error("yesterday parsed")
	}
}
