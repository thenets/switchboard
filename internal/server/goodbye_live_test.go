//go:build live

package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestLiveFarewell asks the real Haiku for three goodbye lines (a few
// hundred tokens each) and checks each against the same rules the server
// applies. The key is read from SWITCHBOARD_KEY_FILE, or the server's own
// key file, by HaikuFarewell itself; it is never printed.
//
//	go test -tags live -run TestLiveFarewell -v ./internal/server/
func TestLiveFarewell(t *testing.T) {
	keyFile := os.Getenv("SWITCHBOARD_KEY_FILE")
	if keyFile == "" {
		home, _ := os.UserHomeDir()
		keyFile = filepath.Join(home, ".config", "switchboard", "anthropic-api-key")
	}
	f := HaikuFarewell{KeyFile: keyFile}
	s := newTestServer(t, t.TempDir(), newFakeHost())
	for _, g := range []GoodbyeState{
		{CallMe: "Luiz", Language: "English"},
		{CallMe: "Luiz", Language: "English", Working: []WorkItem{{Name: "vita", Task: "run the whole test suite and fix the …"}},
			Closes: []string{"api"}},
		{CallMe: "Luiz", Language: "Portuguese", Working: []WorkItem{{Name: "vita"}, {Name: "docs", Task: "rewrite the README"}},
			DueSoon: []DueItem{{Channel: "nightly", Task: "check the backups", Minutes: 20}}, Lost: []string{"pi5"}},
	} {
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second) // measure, not the 1.5 s cut
		line, err := f.Farewell(ctx, g)
		cancel()
		took := time.Since(start).Round(time.Millisecond)
		if err != nil {
			t.Fatalf("%v after %v", err, took)
		}
		line = cleanLine(line)
		fits := s.lineFits(line, g)
		t.Logf("%v (fits: %v)\n  %s", took, fits, line)
		if fits != nil {
			t.Errorf("the line would not be used: %v", fits)
		}
	}
}
