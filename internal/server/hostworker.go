package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"switchboard/containers"
	"switchboard/internal/agent"
	"switchboard/internal/node"
)

const (
	isolationHost      = "host"
	isolationContainer = "container"
)

// Only the three local worker adapters opt out of their container.
// Custom terminal agents still require --allow-host-agents.
func (s *Server) hostWorker(d *agent.Def) bool {
	return runsOnHost(d, s.Settings().Isolation)
}

func runsOnHost(d *agent.Def, isolation string) bool {
	return !d.IsMain() && known(d.Name) && isolation == isolationHost
}

// Use the same absolute directories for probes and the relay, even when
// the LaunchAgent or a long-running terminal has a minimal PATH.
func hostPath() string {
	var dirs []string
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.IsAbs(d) {
			dirs = append(dirs, d)
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local/bin"), filepath.Join(home, ".opencode/bin"))
	}
	dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin")
	return strings.Join(dirs, string(os.PathListSeparator))
}

func hostBinary(name string) string {
	if filepath.IsAbs(name) {
		p, _ := exec.LookPath(name)
		return p
	}
	for _, dir := range filepath.SplitList(hostPath()) {
		if p, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return p
		}
	}
	return ""
}

var credentialCount = regexp.MustCompile(`\b([0-9]+) credentials?\b`)

// Host status never inspects the user's files. Discard all status output
// after reducing it to a tri-state answer.
func probeLocalCLI(name, bin string) node.Harness {
	h := node.Harness{Found: true, LoggedIn: SignedCantTell}
	// All three probes together must fit the CLI's 30-second request timeout.
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	run := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Env = append(os.Environ(), "PATH="+hostPath())
		cmd.WaitDelay = 250 * time.Millisecond
		// Codex reports login status on stderr. Keep diagnostics out of
		// displayed versions and Claude's JSON.
		if args[0] == "login" || name == "opencode" && args[0] == "auth" {
			out, err := cmd.CombinedOutput()
			return strings.TrimSpace(string(out)), err
		}
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	if v, err := run("--version"); err == nil {
		h.Version, _, _ = strings.Cut(v, "\n")
	}
	switch name {
	case "codex":
		out, err := run("login", "status")
		if err == nil {
			h.LoggedIn = SignedYes
		} else if strings.Contains(strings.ToLower(out), "not logged in") {
			h.LoggedIn = SignedNo
		}
	case "claude":
		out, _ := run("auth", "status")
		var status struct {
			LoggedIn *bool `json:"loggedIn"`
		}
		if json.Unmarshal([]byte(out), &status) == nil && status.LoggedIn != nil {
			h.LoggedIn = SignedNo
			if *status.LoggedIn {
				h.LoggedIn = SignedYes
			}
		}
	case "opencode":
		if out, err := run("auth", "list"); err == nil {
			if m := credentialCount.FindStringSubmatch(strings.ToLower(out)); m != nil {
				h.LoggedIn = SignedYes
				if m[1] == "0" {
					h.LoggedIn = SignedNo
				}
			}
		}
	}
	return h
}

func (s *Server) hostRelay() string { return filepath.Join(filepath.Dir(s.cfg.Exe), "sb-relay") }

func (s *Server) checkHostRelay(def *agent.Def) error {
	if !def.StructuredOn() || def.Structured.Adapter != def.Name {
		return errors.New("host workers require a matching structured relay adapter")
	}
	if _, err := exec.LookPath(s.hostRelay()); err != nil {
		return fmt.Errorf("host sb-relay missing beside switchboard: %w", err)
	}
	return nil
}

func (s *Server) setHostEnv(env map[string]string) {
	env["PATH"] = hostPath()
	if filepath.IsAbs(s.cfg.Exe) {
		env["PATH"] += string(os.PathListSeparator) + filepath.Dir(s.cfg.Exe)
	}
	if home, err := os.UserHomeDir(); err == nil {
		env["HOME"] = home
	}
	env["SWITCHBOARD_HOST_WORKER"] = "1"
}

func (s *Server) launchHostWorker(sess *Session, def *agent.Def, env map[string]string) error {
	if err := s.checkHostRelay(def); err != nil {
		return err
	}
	binary := hostBinary(def.Name)
	if binary == "" {
		return fmt.Errorf("%s is missing from PATH", def.Name)
	}
	sess.Outbox = filepath.Join(filepath.Dir(sess.Log), "outbox")
	if err := os.MkdirAll(sess.Outbox, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(sess.Outbox, "in.jsonl"), nil, 0600); err != nil {
		return err
	}
	if sess.ChannelRestricted {
		return s.launchRestrictedChannelWorker(sess, binary)
	}
	// Keep the shim outside the relay's I/O directory. It resolves replies
	// relative to SWITCHBOARD_OUTBOX, just as it does in the images.
	bin := filepath.Join(filepath.Dir(sess.Log), "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(bin, "switchboard"), containers.WorkerTool, 0700); err != nil {
		return err
	}
	env["PATH"] = bin + string(os.PathListSeparator) + env["PATH"]
	env["SWITCHBOARD_OUTBOX"] = filepath.Join(sess.Outbox, "outbox.jsonl")
	// Codex needs the sandbox write targets to exist at thread start.
	if def.Name == "codex" {
		if err := os.WriteFile(env["SWITCHBOARD_OUTBOX"], nil, 0600); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(sess.Outbox, "replies"), 0700); err != nil {
			return err
		}
	}
	argv := []string{s.hostRelay(), def.Name, "--dir", sess.Dir, "--io", sess.Outbox}
	if def.Structured != nil && len(def.Structured.Ask) > 0 {
		argv = append(argv, "--ask", strings.Join(def.Structured.Ask, ","))
	}
	if def.Name == "opencode" {
		argv = append(argv, "--port", "0")
	}
	return s.startTerminal(sess, sess.Dir, env, sess.relayArgs(argv))
}

// upgradeHostChannelLocked returns true if the old session ended. Check
// the actual launch artifacts, since isolation settings can change later.
func (s *Server) upgradeHostChannelLocked(sess *Session) bool {
	if sess.Channel == "" || sess.ChannelRestricted || sess.Container != "" || sess.Outbox == "" || !known(sess.Agent) {
		return false
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(sess.Log), "bin", "switchboard")); !os.IsNotExist(err) {
		return false
	}
	sess.legacyHost = true
	// Honor replies that arrived while the server was away before retrying.
	s.readOutboxLocked(sess)
	s.pumpLocked(sess)
	return s.retireLegacyHostLocked(sess)
}

// A surviving relay cannot inherit a new PATH or permission rules. Retry
// only the planning turn for a still-empty plan. Let other delivered work
// finish before retiring the worker, especially steps with side effects.
func (s *Server) retireLegacyHostLocked(sess *Session) bool {
	t := s.runningTaskLocked(sess.ID)
	if t != nil {
		if t.Plan == "" || t.Run != "" {
			return false
		}
		p, err := s.findPlanLocked(t.Plan)
		if err != nil || len(p.Steps) != 0 || p.RunSeq != 0 {
			return false
		}
	}
	if err := s.cfg.Host.Kill(sess.Terminal); err != nil {
		return false
	}
	if t != nil {
		// endSession returns queued messages to the channel in order.
		t.Status, t.Started, t.sawBusy = TaskQueued, nil, false
	}
	s.endSession(sess, SessExited, "", TaskFailed, "restarting host worker with channel tools")
	return true
}
