package server

import (
	"fmt"
	"time"

	"switchboard/internal/host"
)

// A phone showing a worker's terminal asks for it at the phone's size, so
// the agent re-renders to fit (as herdr does), instead of the phone shrinking
// a 200-column screen. The size is a lease: the phone renews it while the
// terminal is on screen, and the terminal goes back to 200×50 when it lapses.

// resizeSettle is how long after a resize the screen is not judged: the
// agent may be mid-redraw, and half a footer must not read as idle.
const resizeSettle = 2 * time.Second

type termSize struct {
	cols, rows int
	until      time.Time
}

// Resize leases cols×rows for a session's terminal, clamped to what its
// agent still reads correctly; cols <= 0 gives the terminal back. It
// returns the size the terminal has now.
func (s *Server) Resize(ref string, cols, rows int) (int, int, error) {
	s.mu.Lock()
	sess, err := s.findLocked(ref)
	if err != nil {
		s.mu.Unlock()
		return 0, 0, err
	}
	if !sess.live() || sess.PendingStart || sess.Terminal == "" {
		s.mu.Unlock()
		return 0, 0, fmt.Errorf("session %s has no terminal", sess.ID)
	}
	id, term, minCols, h := sess.ID, sess.Terminal, 80, s.hostFor(sess)
	if def := s.cfg.Agents[sess.Agent]; def != nil {
		minCols = def.Screen.MinCols
	}
	s.mu.Unlock()

	s.resizeMu.Lock()
	defer s.resizeMu.Unlock()
	if cols <= 0 {
		if _, leased := s.sizes[id]; leased {
			delete(s.sizes, id)
			s.markResized(id)
			if err := h.Restore(term); err != nil {
				return 0, 0, err
			}
		}
		return host.DefaultCols, host.DefaultRows, nil
	}
	cols = clamp(cols, minCols, host.DefaultCols)
	rows = clamp(rows, 20, 100)
	if cur := s.sizes[id]; cur == nil || cur.cols != cols || cur.rows != rows {
		// Only a change of size touches tmux: a renewal must not redraw.
		if err := h.Resize(term, cols, rows); err != nil {
			return 0, 0, err
		}
		s.markResized(id)
	}
	s.sizes[id] = &termSize{cols: cols, rows: rows, until: time.Now().Add(s.cfg.SizeLease)}
	return cols, rows, nil
}

// expireSizes gives back the terminals whose lease lapsed (on every Tick).
func (s *Server) expireSizes() {
	s.resizeMu.Lock()
	defer s.resizeMu.Unlock()
	now := time.Now()
	for id, sz := range s.sizes {
		if now.Before(sz.until) {
			continue
		}
		delete(s.sizes, id)
		s.mu.Lock()
		term := ""
		var h Host
		if sess, err := s.findLocked(id); err == nil && sess.live() {
			term, h = sess.Terminal, s.hostFor(sess)
		}
		s.mu.Unlock()
		if term != "" {
			_ = h.Restore(term)
			s.markResized(id)
		}
	}
}

func (s *Server) markResized(id string) {
	s.mu.Lock()
	s.resizedAt[id] = time.Now()
	s.mu.Unlock()
}

func clamp(v, lo, hi int) int {
	return max(lo, min(v, hi))
}
