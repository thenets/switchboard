package server

// Harnesses (docs/harnesses.md, TN-488): which coding agent a new session
// runs. Each machine (this server and every remote one) has a default
// harness and reports, per harness, whether it is installed and signed in.
// A session names its harness, or gets its machine's default; one that
// can't run there is refused before anything starts, with the reason.
//
// Switchboard never stores, copies or passes a harness's login: readiness
// comes from files that exist (an image), and from the harness's own status
// command where it runs (`claude auth status`, `opencode auth list`), of
// which only yes or no is kept.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/machines"
	"switchboard/internal/node"
)

// Sign-in answers (node's, plus one for a harness that needs none).
const (
	SignedYes       = node.Yes
	SignedNo        = node.No
	SignedCantTell  = node.CantTell
	SignedNotNeeded = "not needed"
)

// ThisServer is how this server is named where machines are listed; the
// machines package reserves the name.
const ThisServer = "this"

// HarnessState is one harness on one machine, as GET /harnesses shows it.
type HarnessState struct {
	Isolation string `json:"isolation,omitempty"`
	Model     string `json:"model,omitempty"`
	Name      string `json:"name"`    // the agent: claude, opencode
	Display   string `json:"display"` // Claude Code, opencode
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
	// SignedIn: yes, no, can't tell, or not needed.
	SignedIn string `json:"signed_in"`
	// Ready: a session can start with it there now (installed, and signed
	// in unless it needs no login). "can't tell" counts as ready.
	Ready   bool `json:"ready"`
	Default bool `json:"default,omitempty"`
	// Message and Link: one line and the official docs page when it isn't
	// ready; never an install command.
	Message string `json:"message,omitempty"`
	Link    string `json:"link,omitempty"`
}

// MachineHarnesses is one machine's harnesses and its default.
type MachineHarnesses struct {
	OS        string         `json:"os,omitempty"`
	Isolation string         `json:"isolation,omitempty"`
	Machine   string         `json:"machine"` // "" for this server
	Name      string         `json:"name"`    // "this" or the machine's name
	State     string         `json:"state"`   // online, reconnecting, …
	Default   string         `json:"default"`
	Harnesses []HarnessState `json:"harnesses"`
}

// resolveHarness maps a name as written or said ("Claude Code") to an
// agent this server can run as a worker.
func (s *Server) resolveHarness(said string) (string, error) {
	name, ok := agent.ResolveHarness(said, s.cfg.Agents)
	if ok {
		if d := s.cfg.Agents[name]; d != nil && !d.IsMain() {
			return name, nil
		}
	}
	var known []string
	for _, n := range agent.Workers(s.cfg.Agents) {
		known = append(known, agent.DisplayName(n))
	}
	if len(known) > 2 {
		known = []string{strings.Join(known[:len(known)-1], ", "), known[len(known)-1]}
	}
	return "", fmt.Errorf("Switchboard has no harness called %q; it has %s", strings.TrimSpace(said), strings.Join(known, " and "))
}

// fallbackHarness is the default of a machine nobody set one for.
func (s *Server) fallbackHarness() string {
	if d := s.cfg.Agents[agent.DefaultHarness]; d != nil && !d.IsMain() {
		return agent.DefaultHarness
	}
	if w := agent.Workers(s.cfg.Agents); len(w) > 0 {
		return w[0]
	}
	return agent.DefaultHarness
}

// isThisServer: "", "this" and "local" all mean this server.
func isThisServer(machine string) bool {
	return machine == "" || machine == ThisServer || machine == "local"
}

// DefaultHarnessFor is the harness a new session on machine runs when
// none is named.
func (s *Server) DefaultHarnessFor(machine string) string {
	if isThisServer(machine) {
		return s.Settings().DefaultHarness
	}
	if s.cfg.Machines != nil {
		if v, err := s.cfg.Machines.Get(machine); err == nil && v.DefaultHarness != "" {
			if d := s.cfg.Agents[v.DefaultHarness]; d != nil && !d.IsMain() {
				return v.DefaultHarness
			}
		}
	}
	return s.fallbackHarness()
}

// pickHarness is the agent a new session runs: the one named (in any
// spelling), else the machine's default.
func (s *Server) pickHarness(said, machine string) (string, error) {
	if strings.TrimSpace(said) == "" {
		return s.DefaultHarnessFor(machine), nil
	}
	if d, ok := s.cfg.Agents[said]; ok && d.IsMain() {
		return said, nil // the main session: its own rules apply
	}
	return s.resolveHarness(said)
}

// ---- readiness ----

func known(name string) bool { _, ok := agent.Harness(name); return ok }

// hostProbes caches what a host harness's status command said (it can
// take seconds): executable path → answer, for hostProbeTTL.
type hostProbe struct {
	h  node.Harness
	at time.Time
}

const hostProbeTTL = 30 * time.Second

var (
	hostProbeMu sync.Mutex
	hostProbes  = map[string]hostProbe{}
)

// probeHost runs a host harness's own status check on this machine.
var probeHost = func(name, command string) node.Harness {
	hostProbeMu.Lock()
	if p, ok := hostProbes[command]; ok && time.Since(p.at) < hostProbeTTL {
		hostProbeMu.Unlock()
		return p.h
	}
	hostProbeMu.Unlock()
	h := probeLocalCLI(name, command)
	hostProbeMu.Lock()
	hostProbes[command] = hostProbe{h, time.Now()}
	hostProbeMu.Unlock()
	return h
}

// noContainerSignIn is why a harness that needs a login can't run in this
// server's containers: Switchboard carries no login into them, and the
// API key file it could mount (keyFile, "" if it has none) isn't there.
func noContainerSignIn(display, keyFile string) string {
	msg := display + " isn't signed in on this server: its sessions run in containers, and Switchboard never carries a login into them. "
	if keyFile != "" {
		return msg + "Put an Anthropic API key in " + keyFile + " (0600) to sign them in, or run it on a machine where " +
			display + " is signed in (docs/harnesses.md §4)."
	}
	return msg + "Run it on a machine where " + display + " is signed in, or set up a sign-in for this server (docs/harnesses.md)."
}

// apiKeyFile is where a container agent's [container] api_key_file is on
// this host ("" when it has none): relative paths are in the config dir,
// and mean nothing without one.
func (s *Server) apiKeyFile(def *agent.Def) string {
	if def == nil || def.Container == nil || def.Container.APIKeyFile == "" {
		return ""
	}
	p := def.Container.APIKeyFile
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	}
	if !filepath.IsAbs(p) {
		if s.cfg.ConfigDir == "" {
			return ""
		}
		p = filepath.Join(s.cfg.ConfigDir, p)
	}
	return p
}

// apiKeyMount is the file to mount at /run/anthropic/api-key for def,
// with symlinks resolved: "" when it has no api_key_file, or the file is
// missing or empty. Only its existence and size are looked at, never its
// contents.
func (s *Server) apiKeyMount(def *agent.Def) string {
	p := s.apiKeyFile(def)
	if p == "" {
		return ""
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return ""
	}
	st, err := os.Stat(real)
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return ""
	}
	if mainKey, err := os.Stat(s.cfg.MainKeyFile); err == nil && os.SameFile(st, mainKey) {
		return ""
	}
	return real
}

// localHarness is one harness's readiness on this server.
func (s *Server) localHarness(name string) HarnessState {
	return s.localHarnessFor(name, false)
}

// A recovered terminal launches its command directly. Check the CLI and
// sign-in as usual, but it does not depend on the structured relay.
func (s *Server) localHarnessFor(name string, terminal bool) HarnessState {
	def := s.cfg.Agents[name]
	onHost := s.hostWorker(def)
	st := HarnessState{Name: name, Display: agent.DisplayName(name), SignedIn: SignedCantTell}
	if h, ok := agent.Harness(name); ok {
		st.Link = h.Link
	}
	switch {
	case def.Container != nil && !onHost:
		switch {
		case s.cfg.Sandbox == nil:
			st.Message = fmt.Sprintf("This server runs without its container sandbox, so %s can't start here.", st.Display)
		case s.cfg.Sandbox.CheckImage(def.Container.Image) != nil:
			st.Message = fmt.Sprintf("%s isn't installed on this server yet: its image %s isn't built or pulled yet (the server pulls it once Docker is up; from source: make agent-images).", st.Display, def.Container.Image)
		default:
			st.Installed = true
			if i := strings.LastIndex(def.Container.Image, ":"); i >= 0 {
				st.Version = def.Container.Image[i+1:]
			}
		}
		switch {
		case name == "codex":
			dir := def.CodexDir(s.cfg.ConfigDir)
			st.SignedIn = SignedYes
			if !agent.CodexSignedIn(dir) {
				st.SignedIn = SignedNo
				st.Message = strings.TrimSpace(st.Message + " Codex CLI isn't signed in for containers. Run " + agent.CodexLoginCommand(dir))
			}
		case !def.NeedsSignIn():
			st.SignedIn = SignedNotNeeded
		case !known(name):
			// A key file of Luiz's own: its image may well carry what it needs.
		case s.apiKeyMount(def) != "":
			// An API key file on this host, mounted read-only (option D).
			st.SignedIn = SignedYes
		default:
			st.SignedIn = SignedNo
			if st.Installed {
				st.Message = noContainerSignIn(st.Display, s.apiKeyFile(def))
			}
		}
	case !s.cfg.AllowHost && !onHost:
		st.Message = fmt.Sprintf("%s runs directly on this Mac only when the server is started with --allow-host-agents.", st.Display)
	case !known(name):
		// A key file of Luiz's own: nothing to check it with; starting it
		// says what is wrong, as before.
		st.Installed = true
		if !def.NeedsSignIn() {
			st.SignedIn = SignedNotNeeded
		}
	default:
		cmd := def.Command[0]
		if onHost && !terminal {
			cmd = name
		}
		bin := hostBinary(cmd)
		if bin == "" || strings.Contains(cmd, ExePlaceholder) {
			st.Message = fmt.Sprintf("%s isn't installed on this server.", st.Display)
			break
		}
		h := probeHost(name, bin)
		st.Installed, st.Version = h.Found, h.Version
		if !h.Found {
			st.Message = fmt.Sprintf("%s isn't installed on this server.", st.Display)
		}
		if h.LoggedIn != "" {
			st.SignedIn = h.LoggedIn
		}
		if !def.NeedsSignIn() && !onHost {
			st.SignedIn = SignedNotNeeded
		} else if st.Installed && st.SignedIn == SignedNo && def.NeedsSignIn() {
			if name == "codex" {
				st.Message = "Codex CLI isn't signed in on this server. Run codex login."
			} else {
				st.Message = fmt.Sprintf("%s is installed on this server but not signed in: sign in to it there (run %s, then /login).", st.Display, cmd)
			}
		}
	}
	if onHost && !terminal && st.Message == "" {
		if err := s.checkHostRelay(def); err != nil {
			st.Message = err.Error()
		}
	}
	st.Ready = st.Installed && (st.SignedIn != SignedNo || !def.NeedsSignIn()) && st.Message == ""
	if st.Ready {
		st.Message, st.Link = "", ""
	}
	return st
}

// remoteHarness is one harness's readiness on a machine, from its probe.
func (s *Server) remoteHarness(v machines.View, name string) HarnessState {
	def := s.cfg.Agents[name]
	st := HarnessState{Name: name, Display: agent.DisplayName(name), SignedIn: SignedCantTell}
	if h, ok := agent.Harness(name); ok {
		st.Link = h.Link
	}
	var found *machines.HarnessView
	for i := range v.Harnesses {
		if v.Harnesses[i].Name == name {
			found = &v.Harnesses[i]
		}
	}
	switch {
	case v.Probed == nil:
		st.Message = fmt.Sprintf("%s hasn't been checked yet: what it has shows once it connects.", v.Name)
	case found == nil:
		st.Message = fmt.Sprintf("%s isn't known on %s: check the machine again.", st.Display, v.Name)
	case !found.Found:
		st.Message = fmt.Sprintf("%s isn't installed for %s on %s.", st.Display, v.User, v.Name)
	default:
		st.Installed, st.Version = true, found.Version
		if found.LoggedIn != "" {
			st.SignedIn = found.LoggedIn
		}
		if !def.NeedsSignIn() {
			st.SignedIn = SignedNotNeeded
		} else if st.SignedIn == SignedNo {
			st.Message = fmt.Sprintf("%s is installed on %s but not signed in for %s: sign in to it there, then check the machine again.",
				st.Display, v.Name, v.User)
		}
	}
	st.Ready = st.Installed && st.SignedIn != SignedNo
	if st.Ready {
		st.Message, st.Link = "", ""
	}
	return st
}

// HarnessesOn is one machine's harnesses ("" or "this": this server).
func (s *Server) HarnessesOn(machine string) (MachineHarnesses, error) {
	if isThisServer(machine) {
		st := s.Settings()
		out := MachineHarnesses{OS: runtime.GOOS, Isolation: st.Isolation, Name: ThisServer, State: "online", Default: st.DefaultHarness}
		for _, n := range agent.Workers(s.cfg.Agents) {
			h := s.localHarness(n)
			h.Default = n == out.Default
			out.Harnesses = append(out.Harnesses, h)
		}
		return out, nil
	}
	if s.cfg.Machines == nil {
		return MachineHarnesses{}, errNoMachines
	}
	v, err := s.cfg.Machines.Get(machine)
	if err != nil {
		return MachineHarnesses{}, err
	}
	out := MachineHarnesses{OS: v.OS, Isolation: isolationHost, Machine: v.Name, Name: v.Name, State: v.State, Default: s.DefaultHarnessFor(v.Name)}
	for _, n := range agent.Workers(s.cfg.Agents) {
		h := s.remoteHarness(v, n)
		h.Default = n == out.Default
		out.Harnesses = append(out.Harnesses, h)
	}
	return out, nil
}

// Harnesses lists this server and every machine, with their harnesses.
func (s *Server) Harnesses() []MachineHarnesses {
	here, _ := s.HarnessesOn("")
	out := []MachineHarnesses{here}
	if s.cfg.Machines != nil {
		for _, v := range s.cfg.Machines.List() {
			if m, err := s.HarnessesOn(v.Name); err == nil {
				out = append(out, m)
			}
		}
	}
	return out
}

// checkHarnessReady refuses a harness that can't run on machine now:
// not installed, or not signed in, with the one line that says so.
func (s *Server) checkHarnessReady(name, machine string, terminal bool) error {
	if d := s.cfg.Agents[name]; d == nil || d.IsMain() {
		return nil
	}
	var h HarnessState
	if isThisServer(machine) {
		h = s.localHarnessFor(name, terminal)
	} else {
		if s.cfg.Machines == nil {
			return errNoMachines
		}
		v, err := s.cfg.Machines.Get(machine)
		if err != nil {
			return err
		}
		h = s.remoteHarness(v, name)
		if !h.Installed {
			return nil // checkMachine's HasAgent says it isn't there, with the docs link
		}
	}
	if h.Ready {
		return nil
	}
	msg := h.Message
	if msg == "" {
		msg = h.Display + " can't start there now."
	}
	if h.Link != "" {
		msg += " (" + h.Link + ")"
	}
	return errors.New(msg)
}

// SetDefaultHarness sets a machine's default harness ("" or "this": this
// server's setting).
func (s *Server) SetDefaultHarness(machine, said string) (string, error) {
	name, err := s.resolveHarness(said)
	if err != nil {
		return "", err
	}
	if isThisServer(machine) {
		st, err := s.SetSettings(Settings{DefaultHarness: name})
		return st.DefaultHarness, err
	}
	if s.cfg.Machines == nil {
		return "", errNoMachines
	}
	if _, err := s.cfg.Machines.Edit(machine, machines.EditRequest{DefaultHarness: &name}); err != nil {
		return "", err
	}
	s.mu.Lock()
	s.emit(Event{Type: "machine.default_harness", Status: machine, Text: name})
	s.saveLocked()
	s.mu.Unlock()
	return name, nil
}

// The channel keeps its worker even when the machine default changes.
// Previews need neither readiness probes nor access to harness files.
type harnessInfo struct {
	Isolation string `json:"isolation,omitempty"`
	Name      string `json:"name"`
	Display   string `json:"display"`
	Model     string `json:"model,omitempty"`
}

func (s *Server) harnessInfo(name, machine string) harnessInfo {
	info := harnessInfo{Name: name, Display: agent.DisplayName(name)}
	def := s.cfg.Agents[name]
	if def == nil {
		return info
	}
	if isThisServer(machine) {
		info.Isolation = isolationContainer
		if def.Container == nil || s.hostWorker(def) {
			info.Isolation = isolationHost
		}
	}
	if def.IsMain() {
		info.Model = def.Container.MainModel
		if info.Model != "" || (len(def.Command) == 2 && def.Command[1] == "/app/main.mjs") {
			info.Display = "Claude Agent SDK"
		}
		return info
	}
	// A local relay can replace the terminal command. Never advertise
	// its terminal flags when that command might not run.
	if isThisServer(machine) && (s.hostWorker(def) || (def.StructuredOn() && *s.Settings().StructuredSessions)) {
		return info
	}
	// A wrapper or custom command may use -m for something unrelated.
	if !known(name) || len(def.Command) == 0 || filepath.Base(def.Command[0]) != name {
		return info
	}
	for i := 1; i < len(def.Command); i++ {
		arg := def.Command[i]
		if arg == "--" {
			break
		}
		if arg == "--model" || arg == "-m" {
			if i+1 < len(def.Command) && !strings.HasPrefix(def.Command[i+1], "-") {
				info.Model = def.Command[i+1]
			}
			break
		}
		if v, ok := strings.CutPrefix(arg, "--model="); ok {
			info.Model = v
			break
		}
	}
	return info
}

func (s *Server) addHarnessModels(m MachineHarnesses) {
	for i, h := range m.Harnesses {
		info := s.harnessInfo(h.Name, m.Machine)
		m.Harnesses[i].Model = info.Model
		m.Harnesses[i].Isolation = info.Isolation
	}
}
