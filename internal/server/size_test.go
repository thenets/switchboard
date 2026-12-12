package server

import (
	"strings"
	"testing"
	"time"
)

func TestPhoneSizeIsALease(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	sess, err := s.StartSession("fake", t.TempDir(), "demo", luiz)
	if err != nil {
		t.Fatal(err)
	}
	term := sess.Terminal

	// Clamped to what the agent still reads (min_cols 80 by default).
	if c, r, err := s.Resize("demo", 50, 10); err != nil || c != 80 || r != 20 {
		t.Fatalf("got %dx%d %v, want 80x20", c, r, err)
	}
	// A renewal at the same size does not touch the terminal.
	if _, _, err := s.Resize("demo", 50, 10); err != nil {
		t.Fatal(err)
	}
	if c, r, _ := s.Resize("demo", 500, 500); c != 200 || r != 100 {
		t.Fatalf("got %dx%d, want 200x100", c, r)
	}
	// Given back on request.
	if c, r, _ := s.Resize("demo", 0, 0); c != 200 || r != 50 {
		t.Fatalf("restore reported %dx%d", c, r)
	}
	// Nothing leased: giving back again is a no-op.
	if _, _, err := s.Resize("demo", 0, 0); err != nil {
		t.Fatal(err)
	}
	want := []string{term + " 80x20", term + " 200x100", term + " restore"}
	if got := h.resizes(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("tmux calls %q, want %q", got, want)
	}

	// A lease that is not renewed lapses on the next tick.
	s.cfg.SizeLease = 10 * time.Millisecond
	if _, _, err := s.Resize("demo", 90, 30); err != nil {
		t.Fatal(err)
	}
	s.Tick()
	if got := h.resizes(); got[len(got)-1] != term+" 90x30" {
		t.Fatalf("lapsed too early: %q", got)
	}
	time.Sleep(20 * time.Millisecond)
	s.Tick()
	if got := h.resizes(); got[len(got)-1] != term+" restore" {
		t.Fatalf("lease did not lapse: %q", got)
	}

	if _, _, err := s.Resize("nope", 80, 20); err == nil {
		t.Fatal("resized an unknown session")
	}
}

func TestResizeDoesNotReadAsIdle(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	sess, err := s.StartSession("fake", t.TempDir(), "demo", luiz)
	if err != nil {
		t.Fatal(err)
	}
	h.set(sess.Terminal, "WORKING")
	s.Tick()
	if got, _ := s.Session("demo"); got.Status != SessBusy {
		t.Fatalf("want busy, got %s", got.Status)
	}
	if _, _, err := s.Resize("demo", 80, 40); err != nil {
		t.Fatal(err)
	}
	// Mid-redraw the busy line is gone and the prompt shows: not idle yet.
	h.set(sess.Terminal, "> ")
	s.Tick()
	if got, _ := s.Session("demo"); got.Status != SessBusy {
		t.Fatalf("judged a redraw: %s", got.Status)
	}
	// Once it has settled, the screen counts again.
	s.mu.Lock()
	s.resizedAt[sess.ID] = time.Now().Add(-2 * resizeSettle)
	s.mu.Unlock()
	s.Tick()
	if got, _ := s.Session("demo"); got.Status != SessIdle {
		t.Fatalf("want idle after settling, got %s", got.Status)
	}
}
