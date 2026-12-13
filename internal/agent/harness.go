package agent

import (
	"regexp"
	"sort"
	"strings"
)

// Harnesses (docs/harnesses.md, TN-488): the coding agents a worker
// session can run. A harness is an agent key file by name ("claude",
// "opencode"); this file knows how people call them, in writing and out
// loud, so "a new session on the MacBook with Claude Code" picks claude.

// HarnessInfo is one supported harness: its key file's name, the name
// people know it by, its official docs page and the words that mean it.
type HarnessInfo struct {
	Name    string
	Display string
	Link    string
	// Says are lowercase spellings and common mishearings, each a whole
	// phrase ("claude code", "cloud code").
	Says []string
}

// Known are the harnesses Switchboard supports equally (TN-488). Later
// ones are added here with their key file.
var Known = []HarnessInfo{
	{Name: "claude", Display: "Claude Code", Link: "https://code.claude.com/docs/en/setup",
		Says: []string{"claude code", "claude-code", "claudecode", "claude", "cloud code", "clod code", "claud code",
			"clawed code", "cloud coat", "claude coat"}},
	{Name: "codex", Display: "Codex CLI", Link: "https://developers.openai.com/codex/cli/",
		Says: []string{"codex", "codex cli", "openai codex", "codecs", "code x", "kodex"}},
	{Name: "opencode", Display: "opencode", Link: "https://opencode.ai/docs",
		Says: []string{"opencode", "open code", "open-code", "open coat", "open cold"}},
}

// DefaultHarness is what a machine runs when nobody set its default: what
// Switchboard ran before harnesses could be chosen.
const DefaultHarness = "opencode"

// Harness returns a known harness by its key file name.
func Harness(name string) (HarnessInfo, bool) {
	for _, h := range Known {
		if h.Name == name {
			return h, true
		}
	}
	return HarnessInfo{}, false
}

// DisplayName is how a harness is named to people ("Claude Code"); an
// agent that isn't a known harness keeps its own name.
func DisplayName(name string) string {
	if h, ok := Harness(name); ok {
		return h.Display
	}
	return name
}

var spaces = regexp.MustCompile(`[\s_]+`)

func normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Trim(s, ".,!?;:\"'“”‘’")
	return spaces.ReplaceAllString(s, " ")
}

// ResolveHarness maps what someone wrote or said ("Claude Code",
// "claude", "Open Code", "cloud code") to a harness name. Names of
// other agents in defs (a key file of Luiz's own) resolve to themselves.
func ResolveHarness(said string, defs map[string]*Def) (string, bool) {
	n := normalize(said)
	if n == "" {
		return "", false
	}
	if d, ok := defs[n]; ok && !d.IsMain() {
		return n, true
	}
	for _, h := range Known {
		for _, s := range h.Says {
			if n == s || strings.ReplaceAll(n, " ", "") == strings.ReplaceAll(s, " ", "") {
				return h.Name, true
			}
		}
	}
	return "", false
}

// ParseHarness finds the harness a spoken or typed request names, such
// as "start a new session on the MacBook with Claude Code". The longest
// phrase wins, so "claude code" beats "claude"; a request that names none
// gives ok false (the machine's default applies).
func ParseHarness(text string) (string, bool) {
	t := " " + regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(text), " ") + " "
	type hit struct{ name, phrase string }
	var hits []hit
	for _, h := range Known {
		for _, s := range h.Says {
			p := regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(s, " ")
			if strings.Contains(t, " "+p+" ") {
				hits = append(hits, hit{h.Name, p})
			}
		}
	}
	if len(hits) == 0 {
		return "", false
	}
	sort.SliceStable(hits, func(i, j int) bool { return len(hits[i].phrase) > len(hits[j].phrase) })
	return hits[0].name, true
}

// Workers lists the agents a worker session can run (not the main
// session), sorted.
func Workers(defs map[string]*Def) []string {
	var out []string
	for _, n := range Names(defs) {
		if !defs[n].IsMain() {
			out = append(out, n)
		}
	}
	return out
}

// Sign-in kinds of a key file's sign_in.
const (
	// SignInHarness (the default): the harness needs its own login on the
	// machine it runs on (claude's `/login`, an API key set up by hand).
	SignInHarness = "harness"
	// SignInNotNeeded: it runs without one (opencode's image is set to
	// free models).
	SignInNotNeeded = "not_needed"
)

// NeedsSignIn says whether the harness needs a login of its own.
func (d *Def) NeedsSignIn() bool { return d.SignIn != SignInNotNeeded }
