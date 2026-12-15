package server

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var (
	errChannelSessionChanged = errors.New("the channel session changed: refresh the channel and try again")
	errChannelSessionActive  = errors.New("the channel session has active work: wait for it to finish or choose Stop Session")
)

// ReplaceChannelSession closes the expected idle session and starts a fresh
// one. An empty expected ID means the channel has no live session.
func (s *Server) ReplaceChannelSession(ref, agentName, expected string) (ChannelView, error) {
	if strings.TrimSpace(agentName) == "" {
		return ChannelView{}, errors.New("choose a harness for the new session")
	}
	s.mu.Lock()
	ch, err := s.findChannelLocked(ref)
	if err == nil {
		_, err = s.channelReplaceableLocked(ch, expected)
	}
	if err != nil {
		s.mu.Unlock()
		return ChannelView{}, err
	}
	id, machine, dir := ch.ID, ch.Machine, ch.Dir
	s.mu.Unlock()

	picked, err := s.pickHarness(agentName, machine)
	if err != nil {
		return ChannelView{}, err
	}
	def := s.cfg.Agents[picked]
	if def == nil || def.IsMain() {
		return ChannelView{}, fmt.Errorf("%q is not a worker harness", agentName)
	}
	if err := s.checkWorker(def, machine, dir); err != nil {
		return ChannelView{}, err
	}
	if err := s.checkHarnessReady(picked, machine, false); err != nil {
		return ChannelView{}, err
	}

	s.mu.Lock()
	ch, err = s.findChannelLocked(id)
	if err != nil {
		s.mu.Unlock()
		return ChannelView{}, err
	}
	if ch.ID != id || ch.Machine != machine || ch.Dir != dir {
		s.mu.Unlock()
		return ChannelView{}, errChannelSessionChanged
	}
	old, err := s.channelReplaceableLocked(ch, expected)
	if err != nil {
		s.mu.Unlock()
		return ChannelView{}, err
	}
	if old != nil {
		if err := s.hostFor(old).Kill(old.Terminal); err != nil {
			s.mu.Unlock()
			return ChannelView{}, fmt.Errorf("could not close the current channel session: %w", err)
		}
		s.endSession(old, SessExited, "", TaskFailed, "replaced by a fresh session")
	}
	sess := s.newChannelSession(ch, picked, s.now())
	s.reg.Sessions = append(s.reg.Sessions, sess)
	s.emitChannelLaunchingLocked(sess)
	s.saveLocked()
	s.mu.Unlock()

	view, err := s.launchChannelSession(sess, ch)
	if err != nil && old != nil {
		return ChannelView{}, fmt.Errorf("the previous session closed and the new session could not start: %w", err)
	}
	return view, err
}

func (s *Server) channelSessionExpectedLocked(id, expected string) (*Session, error) {
	sess := s.channelSessionLocked(id)
	if sess == nil && expected == "" || sess != nil && sess.ID == expected {
		return sess, nil
	}
	return nil, errChannelSessionChanged
}

func (s *Server) channelReplaceableLocked(ch *Channel, expected string) (*Session, error) {
	if ch.Pending {
		return nil, fmt.Errorf("approve channel %s before starting a session", ch.Name)
	}
	if ch.Archived {
		return nil, fmt.Errorf("reopen channel %s before starting a session", ch.Name)
	}
	sess, err := s.channelSessionExpectedLocked(ch.ID, expected)
	if err != nil {
		return nil, err
	}
	if s.channelBusyLocked(ch.ID) || s.channelRunningLocked(ch.ID) != nil || !s.channelSessionIdleLocked(sess) {
		return nil, errChannelSessionActive
	}
	return sess, nil
}

func (s *Server) channelSessionIdleLocked(sess *Session) bool {
	if sess == nil {
		return true
	}
	if sess.Launching || sess.PendingStart || sess.Recovering {
		return false
	}
	if sess.structured() {
		s.pumpLocked(sess)
		if j := s.journals[sess.ID]; j != nil {
			if state := j.State(); state.Busy || state.Running > 0 || state.Status == SessWaiting {
				return false
			}
		}
	}
	return sess.Status == SessIdle && sess.Prompt == "" && sess.StopAsked == nil && len(sess.Permissions) == 0 && len(sess.answering) == 0
}

func (s *Server) newChannelSession(ch *Channel, agentName string, now time.Time) *Session {
	id := newID("s")
	return &Session{
		ChannelRestricted: runtime.GOOS == "darwin" && s.cfg.ChannelAssistant != nil && agentName == "codex" && ch.Machine == "" && s.settingsLocked().Isolation == isolationHost,
		ID:                id, Name: "#" + ch.Name, Agent: agentName, Dir: ch.Dir, Channel: ch.ID, Machine: ch.Machine,
		Terminal: "sb-" + id, Log: filepath.Join(s.cfg.StateDir, "sessions", id, "terminal.log"),
		Status: SessStarting, Launching: true, StartedBy: "channel", Created: now, Updated: now, ActiveAt: now,
	}
}

func (s *Server) emitChannelLaunchingLocked(sess *Session) {
	s.emit(Event{Type: "session.launching", Session: sess.ID, Text: sess.Agent + " in " + sess.Dir})
}
