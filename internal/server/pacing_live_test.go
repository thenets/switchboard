//go:build live

package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestLivePacing asks the real Haiku, streamed, for acknowledgments and a
// progress line, measures the time to the first sentence, and checks each
// against the guards the server applies. The key is read from
// SWITCHBOARD_KEY_FILE, or the server's own key file, by HaikuLines
// itself; it is never printed.
//
//	go test -tags live -run TestLivePacing -v ./internal/server/
func TestLivePacing(t *testing.T) {
	keyFile := os.Getenv("SWITCHBOARD_KEY_FILE")
	if keyFile == "" {
		home, _ := os.UserHomeDir()
		keyFile = filepath.Join(home, ".config", "switchboard", "anthropic-api-key")
	}
	m := HaikuLines{KeyFile: keyFile}
	s := newTestServer(t, t.TempDir(), newFakeHost())
	s.StartSession("fake", t.TempDir(), "vita", luiz)
	for _, c := range []struct {
		in   AckInput
		none bool
	}{
		{AckInput{Text: "check if this project is working", Recent: []string{"open the vita project"}, Projects: []string{"vita"}, CallMe: "Luiz", Language: "English"}, false},
		{AckInput{Text: "build the app", Projects: []string{"vita"}, CallMe: "Luiz", Language: "English"}, false},
		{AckInput{Text: "is the build passing on vita?", Projects: []string{"vita"}, CallMe: "Luiz", Language: "English"}, false},
		{AckInput{Text: "roda os testes do vita", Projects: []string{"vita"}, CallMe: "Luiz", Language: "Portuguese"}, false},
		{AckInput{Text: "thanks, that's great", Projects: []string{"vita"}, CallMe: "Luiz", Language: "English"}, true},
	} {
		start := time.Now()
		line, err := streamFirstSentence(m, ackSystem, ackPrompt(c.in), 5*time.Second) // measure, not the 0.8 s cut
		took := time.Since(start).Round(time.Millisecond)
		if err != nil {
			t.Fatalf("%v after %v", err, took)
		}
		line = cleanLine(line)
		if line == "NONE" {
			t.Logf("%v  %q -> NONE", took, c.in.Text)
			if !c.none {
				t.Errorf("%q: no acknowledgment", c.in.Text)
			}
			continue
		}
		fits := s.ackFits(line, c.in)
		t.Logf("%v  %q -> %s (fits: %v)", took, c.in.Text, line, fits)
		if fits != nil {
			t.Errorf("the line would not be used: %v", fits)
		}
		if took > AckTimeout {
			t.Logf("  over the %v budget: the neutral line would have been said", AckTimeout)
		}
	}
	start := time.Now()
	step := JobStep{Who: "vita", Kind: StepActivity, What: "Running go test ./..."}
	line, err := streamFirstSentence(m, progressSystem, progressPrompt("run the tests on vita", step, "English"), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	line = cleanLine(line)
	t.Logf("%v  progress -> %s (fits: %v)", time.Since(start).Round(time.Millisecond), line, s.progressFits(line, "run the tests on vita", step))
}
