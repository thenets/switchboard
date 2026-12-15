package server

import (
	"fmt"
	"regexp"
)

// Keys the phone may press by name; anything else goes as typed text.
var inputKey = regexp.MustCompile(`^(Enter|BSpace|Escape|Tab|BTab|Up|Down|Left|Right|PPage|NPage|Home|End|DC|C-[a-z])$`)

// terminalOf finds a live session's terminal and the host it is on.
func (s *Server) terminalOf(ref string, typing bool) (string, Host, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil {
		return "", nil, err
	}
	if !sess.live() || sess.PendingStart || sess.Terminal == "" {
		return "", nil, fmt.Errorf("session %s has no terminal", sess.ID)
	}
	if s.quarantineLegacyMainLocked(sess) {
		s.saveLocked()
		return "", nil, guardedTextError()
	}
	// Reserve the activity before dropping the lock to send the keystroke.
	if typing {
		sess.ActiveAt = s.now()
		s.dirty = true
	}
	return sess.Terminal, s.hostFor(sess), nil
}

// ScreenAll is Screen plus up to history lines above it, and whether a
// full-screen app has the alternate screen (which keeps no history).
func (s *Server) ScreenAll(ref string, history int) (above, screen string, alt bool, err error) {
	term, h, err := s.terminalOf(ref, false)
	if err != nil {
		return "", "", false, err
	}
	return h.CaptureAll(term, history)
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
	term, h, err := s.terminalOf(ref, true)
	if err != nil {
		return err
	}
	if text != "" {
		if err := h.Type(term, text); err != nil {
			return err
		}
	}
	if key != "" {
		if err := h.Keys(term, key); err != nil {
			return err
		}
	}
	s.mu.Lock()
	if sess, err := s.findLocked(ref); err == nil && sess.Terminal == term && sess.live() {
		s.watchdogOwnerInputLocked(sess)
		if s.dirty {
			s.saveLocked()
		}
	}
	s.mu.Unlock()
	return nil
}

// Scroll turns the mouse wheel in a full-screen app (lines < 0: older).
func (s *Server) Scroll(ref string, lines int) error {
	if lines == 0 {
		return nil
	}
	term, h, err := s.terminalOf(ref, false)
	if err != nil {
		return err
	}
	return h.Scroll(term, max(-50, min(lines, 50)))
}
