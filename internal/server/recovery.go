package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/auth"
	"switchboard/internal/host"
)

var errSandboxUnavailable = errors.New("sandbox not ready, not starting")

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
		old.PendingStart || old.MachineRemoved || old.StartedBy == OriginMain {
		return false
	}
	if s.cfg.RecoveryWindow < 0 || s.now().Sub(lastSessionActivity(old)) > s.cfg.RecoveryWindow {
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

// Only build 227 produced this exact refusal. Clear it on the first
// startup so even a crash before the watcher runs leaves one pending try.
const isolationRefusal = "recovery failed: worker isolation or mode changed"

func (s *Server) migrateIsolationFailuresLocked() {
	for _, old := range s.reg.Sessions {
		if old.RecoveryAttempted && !old.RecoveryRetried && old.ModeNote == isolationRefusal {
			s.queueRetryLocked(old, false)
		}
	}
}

// RetryRecovery re-arms a failed claim. The watcher (or channel dispatcher)
// takes it once the destination is ready, just like the initial recovery.
func (s *Server) RetryRecovery(ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.findLocked(ref)
	if err != nil {
		return err
	}
	if !old.RecoveryAttempted || !strings.HasPrefix(old.ModeNote, "recovery failed") {
		return fmt.Errorf("session %s has no failed recovery to retry", old.ID)
	}
	before := *old
	if !s.queueRetryLocked(old, true) {
		return fmt.Errorf("session %s is no longer eligible for recovery", old.ID)
	}
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		*old = before
		return err
	}
	s.emit(Event{Type: "session.status", Session: old.ID, Status: SessLost, Text: "Recovery queued."})
	s.saveLocked()
	return nil
}

func (s *Server) queueRetryLocked(old *Session, manual bool) bool {
	candidate := *old
	candidate.RecoveryAttempted = false
	candidate.RecoveryRetried = true
	if manual {
		// An explicit owner request opens a new window for this session alone.
		candidate.Updated = s.now()
	}
	if !s.recoverableLocked(&candidate) {
		return false
	}
	if old.Channel != "" {
		ch, err := s.findChannelLocked(old.Channel)
		if err != nil || ch.Archived || ch.Pending || old.Agent != ch.Agent || old.Dir != ch.Dir || old.Machine != ch.Machine {
			return false
		}
	}
	candidate.ModeNote = ""
	*old = candidate
	return true
}

// Readiness belongs to the destination. The source container may have
// disappeared long before Docker is available on this boot.
func (s *Server) recoveryNeedsDockerLocked(old *Session) bool {
	d := s.cfg.Agents[old.Agent]
	if s.linuxMainRecovery(old) {
		return false
	}
	return old.Machine == "" && d != nil && d.Container != nil && !runsOnHost(d, s.reg.Settings.Isolation)
}

func (s *Server) linuxMainRecovery(sess *Session) bool {
	def := s.cfg.Agents[sess.Agent]
	return def != nil && def.IsMain() && s.cfg.MainJail != nil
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
		if s.linuxMainRecovery(old) && s.now().Before(s.mainRecoveryRetryAt) {
			continue
		}
		if !s.recoveryNeedsDockerLocked(old) {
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.linuxMainRecovery(current) {
		if errors.Is(err, errSandboxUnavailable) {
			wait := s.mainRecoveryDelay
			if wait == 0 {
				wait = 5 * time.Second
			}
			s.mainRecoveryRetryAt = s.now().Add(wait)
			s.mainRecoveryDelay = min(wait*2, time.Minute)
			current.RecoveryAttempted = false
			current.ModeNote = "recovery waiting for a Main backend: " + err.Error()
			s.saveLocked()
			return
		}
		s.mainRecoveryRetryAt, s.mainRecoveryDelay = time.Time{}, 0
	}
	if err != nil {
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
	if sess.ChannelRestricted != old.ChannelRestricted && sess.Channel != "" {
		return errors.New("channel isolation changed, start a new session")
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
		if def.Structured != nil && def.Structured.Adapter != sess.Harness {
			return errors.New("structured adapter changed")
		}
		sess.resume = old.HarnessSession
		if sess.resume == "" || !old.Persistent && (old.Harness == "codex" || old.Container != "") {
			sess.resume = ""
			sess.ModeNote = strings.TrimSpace(sess.ModeNote + " Previous conversation unavailable. Started fresh.")
		}
		if old.Container != "" && old.Persistent {
			sess.previousLog = old.Log
		}
	}
	return nil
}

func (sess *Session) plainTerminal() bool {
	return (sess.Mode == "" || sess.Mode == ModeTerminal) && sess.Harness == ""
}

// Retain a terminal command that never had a relay. For relay workers,
// choose the current mode before deciding whether the saved ID is usable.
func (s *Server) chooseLaunchMode(sess *Session, def *agent.Def, onHost bool) {
	oldMode, oldNote := sess.Mode, sess.ModeNote
	plain := sess.Recovering && sess.plainTerminal()
	sess.ModeNote, sess.Harness = "", ""
	switch {
	case plain:
		sess.Mode = ModeTerminal
	case onHost:
		sess.Mode, sess.Harness = ModeStructured, def.Name
	default:
		s.chooseMode(sess, def)
	}
	if !sess.Recovering {
		return
	}
	sess.ModeNote = strings.TrimSpace(oldNote + " " + sess.ModeNote)
	if def.IsMain() {
		return
	}
	container := def.Container != nil && !onHost
	moved := container != sess.wasContainer
	if moved {
		note := "Was in a container. Restarted on the Mac."
		if container {
			note = "Was on the Mac. Restarted in a container."
		}
		sess.ModeNote = strings.TrimSpace(sess.ModeNote + " " + note)
	}
	if oldMode != sess.Mode {
		sess.ModeNote = strings.TrimSpace(sess.ModeNote + " Restarted in " + sess.Mode + " mode.")
	}
	if moved || oldMode != sess.Mode {
		// A container's /work project and CLI home are separate from the
		// user's host profile. Never import a container-writable transcript.
		if sess.resume != "" {
			sess.ModeNote += " Previous conversation unavailable here. Started fresh."
		}
		sess.resume, sess.previousLog = "", ""
	}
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
// The caller rolls the move back if the terminal fails to start.
func (sess *Session) mountHistory(spec *host.RunSpec) (undo func() error, err error) {
	var dest string
	switch sess.Harness {
	case "claude":
		dest = "/home/node/.claude/projects"
	case "opencode":
		// Docker creates missing mount parents as root. Keep OpenCode's
		// history separate from the home directory where it creates state.
		const dataHome = "/run/opencode-data"
		spec.Env["XDG_DATA_HOME"] = dataHome
		dest = dataHome + "/opencode"
	default:
		return nil, nil
	}
	dir := filepath.Join(filepath.Dir(sess.Log), "history")
	if sess.previousLog != "" {
		source := filepath.Join(filepath.Dir(sess.previousLog), "history")
		switch err := os.Rename(source, dir); {
		case err == nil:
			undo = func() error { return os.Rename(dir, source) }
		case os.IsNotExist(err):
			sess.resume = ""
			sess.ModeNote = strings.TrimSpace(sess.ModeNote + " Saved history missing. Started fresh.")
		default:
			return nil, fmt.Errorf("moving harness history: %w", err)
		}
	}
	if undo == nil {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
	}
	spec.Mounts = append(spec.Mounts, host.Mount{Host: dir, Container: dest})
	return undo, nil
}
