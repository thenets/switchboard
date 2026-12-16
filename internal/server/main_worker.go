package server

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"

	"switchboard/internal/agent"
)

func (sess *Session) restrictedMainWorker() bool {
	return sess != nil && sess.StartedBy == OriginMain && sess.ChannelRestricted &&
		sess.Channel == "" && sess.Machine == "" && sess.Container == "" &&
		sess.Agent == "codex" && sess.Harness == "codex" && sess.structured() &&
		!sess.Recovering && !sess.Persistent && sess.resume == ""
}

func (s *Server) auditBlockedMainWorkerLocked(device string) error {
	return s.auditProject(projectAudit{Request: newID("p"), Decision: "block",
		Reason: "worker launch has no verified boundary", Actor: OriginMain, Device: device})
}

func (s *Server) mainRestrictedCodexLocked() error {
	def := s.cfg.Agents["codex"]
	switch {
	case runtime.GOOS != "darwin":
		return fmt.Errorf("Main coding assignments require restricted Codex on the local Mac. %s", brokerHint)
	case s.settingsLocked().Isolation != isolationHost || !s.structuredOnLocked():
		return fmt.Errorf("Enable host isolation mode and structured worker sessions for restricted Codex. %s", brokerHint)
	case s.cfg.ChannelAssistant == nil:
		return fmt.Errorf("Enable channel assignment review to use restricted Codex. %s", brokerHint)
	case def == nil || def.IsMain() || def.Name != "codex" || !filepath.IsAbs(s.hostRelay()):
		return fmt.Errorf("Configure the local structured Codex relay. %s", brokerHint)
	}
	if err := s.checkHostRelay(def); err != nil {
		return fmt.Errorf("%w. Install the matching Switchboard and sb-relay build. %s", err, brokerHint)
	}
	if hostBinary("codex") == "" {
		return fmt.Errorf("Install a compatible Codex CLI on the local Mac and make it executable on the server's PATH. %s", brokerHint)
	}
	return nil
}

func (s *Server) restrictedMainProjectLocked(dir string, def *agent.Def) (string, error) {
	project, err := s.configuredProject(dir)
	if err != nil {
		return "", err
	}
	if err := s.mainChannelFolderErrorLocked(project); err != nil {
		return "", err
	}
	if err := s.mainRestrictedCodexLocked(); err != nil {
		return "", err
	}
	if def == nil || def.IsMain() || def.Name != "codex" {
		return "", guardedTextError()
	}
	return project, nil
}

func (s *Server) requestMainWorkerStartLocked(sess *Session, requested string) (Session, error) {
	sess.PendingStart = true
	sess.Status, sess.Prompt = SessWaiting, "start"
	sess.PromptTxt = "The main session wants to start a restricted Codex worker for " + projectLabel(sess.Dir) + "."
	if requested != sess.Agent {
		sess.PromptTxt = agent.DisplayName(requested) + " was requested for " + projectLabel(sess.Dir) + ". Approve to start a restricted Codex worker for this project."
	}
	s.reg.Sessions = append(s.reg.Sessions, sess)
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		s.reg.Sessions = s.reg.Sessions[:len(s.reg.Sessions)-1]
		return Session{}, errors.New("the restricted worker could not be registered")
	}
	s.emit(Event{Type: "session.prompt", Session: sess.ID, Status: "start", Text: sess.PromptTxt})
	s.emit(Event{Type: "session.status", Session: sess.ID, Status: SessWaiting})
	s.saveLocked()
	return *sess, nil
}

func (s *Server) launchRestrictedMainWorker(sess *Session, def *agent.Def) error {
	if !sess.restrictedMainWorker() || sess.PendingStart || sess.HarnessSession != "" {
		return guardedTextError()
	}
	s.mu.Lock()
	project, err := s.restrictedMainProjectLocked(sess.Dir, def)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if project != sess.Dir {
		return errors.New("the configured project changed before launch")
	}
	if err := ensureDir(sess.Log); err != nil {
		return err
	}
	return s.launchHostWorker(sess, def, nil)
}

// Called with s.mu held. Release it while starting the terminal.
func (s *Server) approveMainWorkerStartLocked(sess *Session) error {
	sess.Launching = true
	work := *sess
	s.saveLocked()
	s.mu.Unlock()

	err := s.launch(&work, s.cfg.Agents[work.Agent])

	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.saveLocked()
	sess.Launching = false
	if !sess.live() {
		if err == nil {
			_ = s.cfg.Host.Kill(work.Terminal)
		}
		return errors.New("the restricted worker was stopped while it was starting")
	}
	if err != nil {
		s.endSession(sess, SessExited, "", TaskFailed, "could not start: "+err.Error())
		return err
	}
	sess.Outbox, sess.LogPipe = work.Outbox, work.LogPipe
	s.started(sess)
	return nil
}
