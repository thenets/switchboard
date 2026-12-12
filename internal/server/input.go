package server

import (
	"fmt"
	"regexp"
)

// Keys the phone may press by name; anything else goes as typed text.
var inputKey = regexp.MustCompile(`^(Enter|BSpace|Escape|Tab|BTab|Up|Down|Left|Right|PPage|NPage|Home|End|DC|C-[a-z])$`)

// terminalOf finds a live session's terminal.
func (s *Server) terminalOf(ref string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil {
		return "", err
	}
	if !sess.live() || sess.PendingStart {
		return "", fmt.Errorf("session %s has no terminal", sess.ID)
	}
	return sess.Terminal, nil
}

// ScreenAll is Screen plus up to history lines above it, and whether a
// full-screen app has the alternate screen (which keeps no history).
func (s *Server) ScreenAll(ref string, history int) (above, screen string, alt bool, err error) {
	term, err := s.terminalOf(ref)
	if err != nil {
		return "", "", false, err
	}
	return s.cfg.Host.CaptureAll(term, history)
}

// Input types text and/or presses one named key in a session's terminal:
// Luiz at the keyboard, from the phone.
func (s *Server) Input(ref, text, key string) error {
	if text == "" && key == "" {
		return fmt.Errorf("nothing to type")
	}
	if len(text) > 4096 {
		return fmt.Errorf("too much text at once (%d bytes, at most 4096)", len(text))
	}
	if key != "" && !inputKey.MatchString(key) {
		return fmt.Errorf("unknown key %q", key)
	}
	term, err := s.terminalOf(ref)
	if err != nil {
		return err
	}
	if text != "" {
		if err := s.cfg.Host.Type(term, text); err != nil {
			return err
		}
	}
	if key != "" {
		return s.cfg.Host.Keys(term, key)
	}
	return nil
}

// Scroll turns the mouse wheel in a full-screen app (lines < 0: older).
func (s *Server) Scroll(ref string, lines int) error {
	if lines == 0 {
		return nil
	}
	term, err := s.terminalOf(ref)
	if err != nil {
		return err
	}
	return s.cfg.Host.Scroll(term, max(-50, min(lines, 50)))
}
