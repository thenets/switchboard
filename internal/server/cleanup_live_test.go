//go:build live

package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestLiveCleanup sends three utterances to the real Haiku (a few hundred
// tokens each). The key is read from SWITCHBOARD_KEY_FILE, or the server's
// own key file, by HaikuCleaner itself; it is never printed.
//
//	go test -tags live -run TestLiveCleanup -v ./internal/server/
func TestLiveCleanup(t *testing.T) {
	keyFile := os.Getenv("SWITCHBOARD_KEY_FILE")
	if keyFile == "" {
		home, _ := os.UserHomeDir()
		keyFile = filepath.Join(home, ".config", "switchboard", "anthropic-api-key")
	}
	c := HaikuCleaner{KeyFile: keyFile}
	gloss := append(append([]string{}, glossaryTerms...), "main", "opencode", "pi", "work", "mumble-neo", "Fixing the login bug")
	for _, in := range []CleanupInput{
		{Text: "ask the stupid agents to run open code on the switch board repo"},
		{Text: "tell the pie worker to run the tests again and push if they pass",
			Recent: []Turn{{Asked: "start a Pi worker in mumble-neo", Answered: "Started a Pi worker in mumble-neo."}}},
		{Text: "check the tail scale status, then add a dark mode toggle to the settings screen and keep the colours as they are"},
	} {
		in.Glossary = gloss
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second) // measure, not the 1.2 s cut
		answer, err := c.Clean(ctx, in)
		cancel()
		took := time.Since(start).Round(time.Millisecond)
		if err != nil {
			t.Fatalf("%q: %v after %v", in.Text, err, took)
		}
		out, n := applyFixes(in.Text, parseFixes(answer))
		t.Logf("%v (%d fixes)\n  heard:  %s\n  answer: %q\n  sent:   %s", took, n, in.Text, answer, out)
	}
}
