package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"switchboard/internal/agent"
)

var errChannelIsolation = errors.New("a fresh restricted local Codex worker is required for channel delegation")

func (s *Server) launchRestrictedChannelWorker(sess *Session, binary string) error {
	if runtime.GOOS != "darwin" || sess.Agent != "codex" || (sess.Channel == "" && !sess.restrictedMainWorker()) ||
		sess.Machine != "" || sess.Container != "" || !sess.structured() || sess.resume != "" {
		return errChannelIsolation
	}
	project, err := filepath.EvalSymlinks(sess.Dir)
	if err != nil {
		return fmt.Errorf("resolve the restricted channel workspace: %w", err)
	}
	home, _ := os.UserHomeDir()
	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" && home != "" {
		codexHome = filepath.Join(home, ".codex")
	}
	for _, protected := range []string{s.cfg.StateDir, s.cfg.ConfigDir, codexHome} {
		if protected != "" && (existsWithin(project, protected) || existsWithin(protected, project)) {
			return errors.New("the channel workspace overlaps private Switchboard or Codex state")
		}
	}
	for _, exe := range []string{s.cfg.Exe, s.hostRelay(), binary} {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil && existsWithin(project, resolved) {
			return errors.New("the channel workspace contains a running Switchboard or Codex executable")
		}
	}
	env := map[string]string{}
	for _, key := range []string{"HOME", "CODEX_HOME"} {
		if value := os.Getenv(key); value != "" {
			env[key] = value
		}
	}
	argv := []string{s.hostRelay(), "codex", "--channel-restricted", "--codex-bin", binary, "--dir", project, "--io", sess.Outbox}
	// The relay's marker and control files live here. The model has access
	// only to the workspace selected and verified by the relay.
	return s.startTerminal(sess, filepath.Dir(sess.Log), env, argv)
}

// Called under s.mu before a delegated task is delivered. The
// registry flag alone cannot establish that a running relay was confined.
func (s *Server) channelIsolationErrorLocked(sess *Session) error {
	if sess == nil || !sess.ChannelRestricted || (sess.Channel == "" && !sess.restrictedMainWorker()) || sess.Agent != "codex" ||
		sess.Machine != "" || sess.Container != "" || !sess.structured() || !sess.live() ||
		sess.Outbox == "" || sess.Outbox != filepath.Join(filepath.Dir(sess.Log), "outbox") {
		return errChannelIsolation
	}
	project, err := filepath.EvalSymlinks(sess.Dir)
	if err != nil {
		return errChannelIsolation
	}
	proof := filepath.Join(sess.Outbox, agent.ChannelCodexReady)
	info, err := os.Lstat(proof)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(project)) {
		return errChannelIsolation
	}
	data, err := os.ReadFile(proof)
	if err != nil || string(data) != project {
		return errChannelIsolation
	}
	return nil
}
