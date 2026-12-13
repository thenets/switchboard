package agent

import "testing"

func TestResolveHarnessByName(t *testing.T) {
	defs, err := LoadAll("")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"claude": "claude", "Claude Code": "claude", "claude-code": "claude", "CLAUDE_CODE": "claude",
		"opencode": "opencode", "Open Code": "opencode", "OpenCode": "opencode", " opencode. ": "opencode",
		// Spoken and misheard forms (the recognizer's usual slips).
		"cloud code": "claude", "Clod Code": "claude", "open coat": "opencode",
	}
	for in, want := range cases {
		if got, ok := ResolveHarness(in, defs); !ok || got != want {
			t.Errorf("ResolveHarness(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "codex", "gemini", "main"} {
		if got, ok := ResolveHarness(in, defs); ok {
			t.Errorf("ResolveHarness(%q) = %q; want not found", in, got)
		}
	}
}

func TestParseHarnessFromSpeech(t *testing.T) {
	cases := map[string]string{
		"start a new session on the MacBook with Claude Code":       "claude",
		"New session on lab with cloud code in the api folder":      "claude",
		"open a session with opencode on the MacBook":               "opencode",
		"use open code for this one":                                "opencode",
		"start it with Claude":                                      "claude",
		"Start a session on the MacBook with Claude Code, please.":  "claude",
		"start Claude Code on lab, not opencode":                    "claude", // the longest phrase wins
		"[voice] new session on the laptop with claude-code please": "claude",
	}
	for in, want := range cases {
		if got, ok := ParseHarness(in); !ok || got != want {
			t.Errorf("ParseHarness(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"start a new session on the MacBook", "open the code folder", "clouds and code"} {
		if got, ok := ParseHarness(in); ok {
			t.Errorf("ParseHarness(%q) = %q; want none (the machine's default)", in, got)
		}
	}
}

func TestBuiltInHarnesses(t *testing.T) {
	defs, err := LoadAll("")
	if err != nil {
		t.Fatal(err)
	}
	if got := Workers(defs); len(got) != 2 || got[0] != "claude" || got[1] != "opencode" {
		t.Fatalf("workers %v, want claude and opencode", got)
	}
	for _, n := range []string{"claude", "opencode"} {
		d := defs[n]
		if d.Container == nil || !d.StructuredOn() {
			t.Errorf("%s: want a container and structured mode, like every harness", n)
		}
	}
	if !defs["claude"].NeedsSignIn() || defs["opencode"].NeedsSignIn() {
		t.Error("claude needs a sign-in, opencode (free models in its image) doesn't")
	}
	if DisplayName("claude") != "Claude Code" || DisplayName("fake") != "fake" {
		t.Error("display names")
	}
	if _, err := Parse([]byte("name = \"x\"\ncommand = [\"x\"]\nsign_in = \"maybe\"\n")); err == nil {
		t.Error("a bad sign_in must be refused")
	}
}
