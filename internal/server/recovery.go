package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"switchboard/internal/agent"
	"switchboard/internal/auth"
	"switchboard/internal/host"
)

// Link a manually started main to the preceding loss too. Leave previous
// links intact so an older client can walk the entire replacement chain.
func (s *Server) linkMainLocked(main *Session) {
	for i := len(s.reg.Sessions) - 1; i >= 0; i-- {
		old := s.reg.Sessions[i]
		if old.Agent != main.Agent || old.ID == main.ID {
			continue
		}
		if old.Status == SessLost && old.ReplacedBy == "" {
			old.ReplacedBy = main.ID
			s.emit(Event{Type: "session.replaced", Session: old.ID, Text: main.ID})
		}
		return
	}
}

// Only message delivery follows a lost main. History, approvals, stop and
// terminal input must continue to refer to the exact session requested.
func (s *Server) messageTargetLocked(ref string) (*Session, error) {
	sess, err := s.findLocked(ref)
	if err == nil && sess.Status == SessLost && s.isMainLocked(sess.ID) {
		for _, m := range s.reg.Sessions {
			if m.live() && m.Agent == sess.Agent {
				return m, nil
			}
		}
	}
	return sess, err
}

// The registry is append-only between retention passes. A subsequent manual
// start (even one since stopped) supersedes a loss with the same identity.
func (s *Server) recoverableLocked(old *Session) bool {
	if old.Status != SessLost || old.RecoveryAttempted || old.ReplacedBy != "" ||
		old.PendingStart || old.MachineRemoved {
		return false
	}
	if s.cfg.RecoveryWindow < 0 || s.now().Sub(endedAt(old)) > s.cfg.RecoveryWindow {
		return false
	}
	def := s.cfg.Agents[old.Agent]
	main := def != nil && def.IsMain()
	for i := len(s.reg.Sessions) - 1; i >= 0; i-- {
		other := s.reg.Sessions[i]
		if other.ID == old.ID {
			return true
		}
		if (main && other.Agent == old.Agent) || (old.Name != "" && old.Name == other.Name) {
			return false
		}
	}
	return false
}

// Channel launches reserve their slot through dispatchLocked, including
// when there is no queued task. Never revive an older conversation.
func (s *Server) lostChannelLocked(ch *Channel) *Session {
	for i := len(s.reg.Sessions) - 1; i >= 0; i-- {
		old := s.reg.Sessions[i]
		if old.Channel != ch.ID {
			continue
		}
		if old.Dir == ch.Dir && old.Agent == ch.Agent && old.Machine == ch.Machine && s.recoverableLocked(old) {
			return old
		}
		break
	}
	return nil
}

func (s *Server) imagesReady() bool {
	if s.cfg.Sandbox == nil {
		return false
	}
	if s.cfg.ImagesChecked == nil {
		return true
	}
	select {
	case <-s.cfg.ImagesChecked:
		return true
	default:
		return false
	}
}

// Run off the watcher and registry lock. Docker may still be booting during
// login. Readiness checks consume no attempt and don't hold up host sessions.
func (s *Server) scheduleRecovery() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recovering || s.life.begun.Load() {
		return
	}
	var candidates, containers []Session
	for _, old := range s.reg.Sessions {
		if old.Channel != "" || !s.recoverableLocked(old) || !s.machineOnline(old.Machine) {
			continue
		}
		if old.Container == "" {
			candidates = append(candidates, *old)
		} else if s.imagesReady() {
			containers = append(containers, *old)
		}
	}
	if len(candidates)+len(containers) == 0 {
		return
	}
	s.recovering = true
	s.launches.Add(1)
	go func() {
		defer s.launches.Done()
		defer func() { s.mu.Lock(); s.recovering = false; s.mu.Unlock() }()
		for i := range candidates {
			s.recoverSession(&candidates[i])
		}
		if len(containers) > 0 && s.cfg.Sandbox.Prepare() == nil {
			for i := range containers {
				s.recoverSession(&containers[i])
			}
		}
	}()
}

func (s *Server) recoverSession(old *Session) {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	s.mu.Lock()
	current, err := s.findLocked(old.ID)
	if err != nil || s.life.begun.Load() || !s.recoverableLocked(current) || !s.machineOnline(current.Machine) {
		s.mu.Unlock()
		return
	}
	// Persist the claim before creating a process. A crash during launch must
	// never turn a failed replacement into an unbounded chain of new starts.
	current.RecoveryAttempted = true
	current.ModeNote = "recovery interrupted before startup completed"
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		current.RecoveryAttempted = false
		current.ModeNote = old.ModeNote
		fmt.Fprintln(os.Stderr, "switchboard: saving recovery attempt:", err)
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	_, err = s.startSessionOn(old.Agent, old.Dir, old.Name, old.Machine, auth.Caller{Role: auth.Owner}, old)
	if err != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.failRecoveryLocked(current, err)
		s.saveLocked()
	}
}

func (s *Server) failRecoveryLocked(sess *Session, err error) {
	sess.RecoveryAttempted, sess.Recovering, sess.Status = true, false, SessLost
	sess.ModeNote = "recovery failed: " + err.Error()
	s.emit(Event{Type: "session.status", Session: sess.ID, Status: SessLost, Text: sess.ModeNote})
}

func restoreLaunch(sess, old *Session, def *agent.Def) error {
	if sess.Agent != old.Agent || sess.Machine != old.Machine {
		return errors.New("harness or machine changed")
	}
	sess.wasContainer = old.Container != ""
	sess.Mode, sess.Harness = old.Mode, old.Harness
	if sess.Mode == "" {
		sess.Mode = ModeTerminal
	}
	sess.Title, sess.TitleSet, sess.StartedBy = old.Title, old.TitleSet, old.StartedBy
	sess.Recovering = true
	if old.LostPrompt {
		sess.ModeNote = "The previous permission request was cancelled. No action was replayed."
	}
	if sess.structured() {
		if def.Structured == nil || def.Structured.Adapter != sess.Harness {
			return errors.New("structured adapter changed")
		}
		sess.resume = old.HarnessSession
		if !old.Persistent && (old.Harness == "codex" || old.Container != "") {
			sess.resume = ""
			sess.ModeNote = strings.TrimSpace(sess.ModeNote + " Previous conversation was not stored. Started fresh.")
		}
		if old.Container != "" && old.Persistent {
			sess.previousLog = old.Log
		}
	}
	return nil
}

func (sess *Session) relayArgs(argv []string) []string {
	if sess.resume != "" {
		argv = append(argv, "--resume", sess.resume)
	}
	sess.Persistent = true
	return argv
}

// Docker --rm discards the writable layer. Move just the harness data
// directory to the successor so pruning the previous session remains safe.
// Codex already has its persistent home mounted.
func (sess *Session) mountHistory(spec *host.RunSpec) error {
	var dest string
	switch sess.Harness {
	case "claude":
		dest = "/home/node/.claude/projects"
	case "opencode":
		dest = "/home/node/.local/share/opencode"
	default:
		return nil
	}
	dir := filepath.Join(filepath.Dir(sess.Log), "history")
	if sess.previousLog != "" {
		if err := os.Rename(filepath.Join(filepath.Dir(sess.previousLog), "history"), dir); err != nil {
			return fmt.Errorf("moving harness history: %w", err)
		}
	} else if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	spec.Mounts = append(spec.Mounts, host.Mount{Host: dir, Container: dest})
	return nil
}
