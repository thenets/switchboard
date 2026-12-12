package server

import (
	"strings"
	"testing"
)

func TestTypingFromThePhone(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	sess, err := s.StartSession("fake", t.TempDir(), "demo", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Input("demo", "ls -la", "Enter"); err != nil {
		t.Fatal(err)
	}
	if err := s.Input("demo", "", "C-c"); err != nil {
		t.Fatal(err)
	}
	if err := s.Scroll("demo", -200); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	typed, keys := strings.Join(h.typed, "|"), h.keys
	h.mu.Unlock()
	if typed != "ls -la|scroll -50" {
		t.Fatalf("typed %q", typed)
	}
	if got := keys[len(keys)-2:]; got[0][0] != "Enter" || got[1][0] != "C-c" {
		t.Fatalf("keys %v", got)
	}
	for _, bad := range []string{"Enter Enter", "C-cc", "send-keys", "M-x"} {
		if err := s.Input("demo", "", bad); err == nil {
			t.Errorf("key %q accepted", bad)
		}
	}
	if err := s.Input("demo", "", ""); err == nil {
		t.Error("empty input accepted")
	}
	if err := s.Input("demo", strings.Repeat("x", 5000), ""); err == nil {
		t.Error("oversized input accepted")
	}
	above, screen, alt, err := s.ScreenAll(sess.ID, 100)
	if err != nil || above != "old line" || alt || screen != "" {
		t.Fatalf("ScreenAll: %q %q %v %v", above, screen, alt, err)
	}
}
