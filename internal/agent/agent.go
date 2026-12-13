// Package agent loads per-agent key files and reads an agent's screen.
//
// The server never assumes which agent runs in a terminal: everything
// agent-specific (start command, keys, what its screens look like) comes from
// a small TOML key file. See agents/claude.toml.
package agent

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

//go:embed agents/*.toml
var builtin embed.FS

// Prompt is a screen that needs a human answer (trust a folder, allow a tool).
type Prompt struct {
	Name  string   `toml:"name"`
	Match string   `toml:"match"`
	Allow []string `toml:"allow"`
	Deny  []string `toml:"deny"`

	re *regexp.Regexp
}

// Container says which image a sandboxed agent runs in.
type Container struct {
	// MainModel selects the model for the main session's Claude Agent SDK.
	MainModel string `toml:"main_model"`
	Image     string `toml:"image"`
	// Role "main" marks the main session: its container may reach the
	// Switchboard server (and only that, on the LAN side) with a token of
	// the main role. Workers ("" ) reach nothing but the internet.
	Role string `toml:"role"`
	// APIKeyFile is a file on the host holding an Anthropic API key, a
	// path relative to the config dir (~/.config/switchboard) or absolute.
	// When it exists and isn't empty the harness is signed in, and the file
	// is mounted read-only at /run/anthropic/api-key, where the image's
	// Claude settings read it (apiKeyHelper). Switchboard never reads it
	// (docs/harnesses.md §4).
	APIKeyFile string `toml:"api_key_file"`
	// CodexHome is the writable directory for container Codex sessions.
	CodexHome string `toml:"codex_home"`
}

// Structured is a key file's [structured] table.
type Structured struct {
	// Adapter folds the harness's events into items: "opencode", "codex" or
	// "claude". An unknown adapter leaves the agent in its terminal.
	Adapter string `toml:"adapter"`
	// Command runs the relay inside the container (it starts the harness).
	Command []string `toml:"command"`
	// Ask: actions the harness asks Luiz about (edit, bash, webfetch);
	// empty: the container is the boundary and nothing is asked.
	Ask []string `toml:"ask"`
	// Enabled = false keeps new sessions in the terminal (default true).
	Enabled *bool `toml:"enabled"`
}

// Adapters the server knows.
var adapters = map[string]bool{"opencode": true, "claude": true, "codex": true}

// StructuredOn says whether new sessions of d run structured: a known
// adapter, a relay command, a container, and not turned off.
func (d *Def) StructuredOn() bool {
	st := d.Structured
	return st != nil && adapters[st.Adapter] && len(st.Command) > 0 && d.Container != nil &&
		(st.Enabled == nil || *st.Enabled)
}

// IsMain says whether d is the main session's agent.
func (d *Def) IsMain() bool { return d.Container != nil && d.Container.Role == "main" }

// WantsStandingInstruction says whether the server should put its spoken-reply
// instruction in front of the first message (agents with their own built-in
// instructions, like the main session, say no).
func (d *Def) WantsStandingInstruction() bool { return d.Standing == nil || *d.Standing }

// Def is one agent's key file.
type Def struct {
	Name    string   `toml:"name"`
	Command []string `toml:"command"`
	Keys    struct {
		Submit    []string `toml:"submit"`
		Interrupt []string `toml:"interrupt"`
	} `toml:"keys"`
	Screen struct {
		Busy  string `toml:"busy"`
		Ready string `toml:"ready"`
		// MinCols is the narrowest terminal (a phone asks for one sized to
		// it) at which busy, ready and prompts are still recognised.
		MinCols int `toml:"min_cols"`
	} `toml:"screen"`
	Prompts []*Prompt `toml:"prompts"`
	// Container, when set, runs Command inside a sandboxed container.
	Container *Container `toml:"container"`
	// Standing is standing_instruction (default true).
	Standing *bool `toml:"standing_instruction"`
	// Structured, when set, runs the agent's structured mode through a
	// relay instead of its terminal UI (docs/native-sessions.md §3.2).
	Structured *Structured `toml:"structured"`
	// SignIn says whether the harness needs a login of its own
	// (SignInHarness, the default) or runs without one (SignInNotNeeded).
	// Switchboard never holds that login: it only reports whether the
	// machine has one (docs/harnesses.md).
	SignIn string `toml:"sign_in"`

	busyRe, readyRe *regexp.Regexp
}

// State is what an agent's screen says it is doing.
type State string

const (
	Starting State = "starting" // nothing recognisable yet
	Idle     State = "idle"     // input box ready
	Busy     State = "busy"     // working on something
	Waiting  State = "waiting"  // a prompt needs a human answer
)

// Reading is the result of classifying one screen.
type Reading struct {
	State  State
	Prompt *Prompt // set when State == Waiting
}

// Parse reads and validates one key file.
func Parse(data []byte) (*Def, error) {
	var d Def
	if err := toml.Unmarshal(data, &d); err != nil {
		return nil, err
	}
	if d.Name == "" || len(d.Command) == 0 {
		return nil, fmt.Errorf("key file needs name and command")
	}
	if d.Container != nil && d.Container.Image == "" {
		return nil, fmt.Errorf("[container] needs an image")
	}
	switch d.SignIn {
	case "":
		d.SignIn = SignInHarness
	case SignInHarness, SignInNotNeeded:
	default:
		return nil, fmt.Errorf("sign_in must be %q or %q", SignInHarness, SignInNotNeeded)
	}
	if d.Screen.MinCols == 0 {
		d.Screen.MinCols = 80
	}
	if len(d.Keys.Submit) == 0 {
		d.Keys.Submit = []string{"Enter"}
	}
	var err error
	if d.busyRe, err = compile(d.Screen.Busy); err != nil {
		return nil, fmt.Errorf("screen.busy: %w", err)
	}
	if d.readyRe, err = compile(d.Screen.Ready); err != nil {
		return nil, fmt.Errorf("screen.ready: %w", err)
	}
	for _, p := range d.Prompts {
		if p.re, err = compile(p.Match); err != nil || p.re == nil {
			return nil, fmt.Errorf("prompt %q: bad or empty match: %v", p.Name, err)
		}
	}
	return &d, nil
}

func compile(expr string) (*regexp.Regexp, error) {
	if expr == "" {
		return nil, nil
	}
	return regexp.Compile(expr)
}

// Classify reads a captured screen: a prompt first, then busy, then ready.
func (d *Def) Classify(screen string) Reading {
	for _, p := range d.Prompts {
		if p.re.MatchString(screen) {
			return Reading{State: Waiting, Prompt: p}
		}
	}
	if d.busyRe != nil && d.busyRe.MatchString(screen) {
		return Reading{State: Busy}
	}
	if d.readyRe != nil && d.readyRe.MatchString(screen) {
		return Reading{State: Idle}
	}
	return Reading{State: Starting}
}

// PromptByName finds a prompt definition.
func (d *Def) PromptByName(name string) *Prompt {
	for _, p := range d.Prompts {
		if p.Name == name {
			return p
		}
	}
	return nil
}

// LoadAll returns the built-in key files, overridden or extended by
// *.toml files in dir (skipped when dir is empty or missing).
func LoadAll(dir string) (map[string]*Def, error) {
	defs := map[string]*Def{}
	entries, _ := builtin.ReadDir("agents")
	for _, e := range entries {
		data, err := builtin.ReadFile("agents/" + e.Name())
		if err != nil {
			return nil, err
		}
		d, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("built-in %s: %w", e.Name(), err)
		}
		defs[d.Name] = d
	}
	if dir == "" {
		return defs, nil
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.toml"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		d, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		defs[d.Name] = d
	}
	return defs, nil
}

// Names lists agent names, sorted.
func Names(defs map[string]*Def) []string {
	var out []string
	for n := range defs {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Tail returns the last n non-empty lines of a screen, for showing a prompt.
func Tail(screen string, n int) string {
	var lines []string
	for _, l := range strings.Split(screen, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimRight(l, " "))
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
