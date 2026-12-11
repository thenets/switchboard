package agent

import (
	"os"
	"testing"
)

func TestClaudeScreens(t *testing.T) {
	defs, err := LoadAll("")
	if err != nil {
		t.Fatal(err)
	}
	claude := defs["claude"]
	if claude == nil {
		t.Fatal("no built-in claude key file")
	}
	cases := []struct {
		file   string
		state  State
		prompt string
	}{
		{"claude-trust.txt", Waiting, "trust"},
		{"claude-ready.txt", Idle, ""},
		{"claude-permission.txt", Waiting, "permission"},
		{"claude-busy.txt", Busy, ""},
	}
	for _, c := range cases {
		data, err := os.ReadFile("testdata/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		r := claude.Classify(string(data))
		got := ""
		if r.Prompt != nil {
			got = r.Prompt.Name
		}
		if r.State != c.state || got != c.prompt {
			t.Errorf("%s: got %s/%q, want %s/%q", c.file, r.State, got, c.state, c.prompt)
		}
	}
	if r := claude.Classify(""); r.State != Starting {
		t.Errorf("blank screen: got %s, want starting", r.State)
	}
}

func TestParseRejectsBadFiles(t *testing.T) {
	if _, err := Parse([]byte(`name = "x"`)); err == nil {
		t.Error("missing command accepted")
	}
	if _, err := Parse([]byte("name = \"x\"\ncommand = [\"x\"]\n[[prompts]]\nname = \"p\"\n")); err == nil {
		t.Error("prompt without match accepted")
	}
}
