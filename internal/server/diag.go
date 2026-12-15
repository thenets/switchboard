package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"switchboard/internal/diag"
)

// Voice diagnostics (docs/diagnostics.md): the app posts its events to
// POST /diag, kept per device under <state>/diag/<device>/, and the server
// logs its own voice-path events under <state>/diag/server/.
// `switchboard diag` prints both as one timeline.

// serveDiag stores a batch of the app's events: {"events": [{...}, ...]}.
// Owner devices only; the body and the batch are capped.
func (s *Server) serveDiag(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, diag.MaxBody)
	var in struct {
		Events []json.RawMessage `json:"events"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(w, http.StatusRequestEntityTooLarge, errors.New("diagnostics batch too large"))
			return
		}
		reply(w, nil, err)
		return
	}
	if len(in.Events) > diag.MaxEvents {
		fail(w, http.StatusRequestEntityTooLarge, diag.ErrTooMany)
		return
	}
	c := callerOf(r)
	name := c.Name
	if name == "" {
		name = c.Device
	}
	n, err := s.diag.Append(name, in.Events)
	if err == nil && n > 0 {
		s.phoneBugs(in.Events)
	}
	reply(w, map[string]int{"kept": n}, err)
}

// dlog logs one of the server's own voice-path events.
func (s *Server) dlog(ev string, fields map[string]any) {
	if s.diag != nil {
		s.diag.Log(ev, fields)
	}
}

// isMainLocked says whether a session is the main session. s.mu held.
func (s *Server) isMainLocked(id string) bool {
	if id == "" {
		return false
	}
	for _, sess := range s.reg.Sessions {
		if sess.ID == id {
			def := s.cfg.Agents[sess.Agent]
			return def != nil && def.IsMain()
		}
	}
	return false
}

// diagEventLocked logs the events the voice path turns on: every spoken
// reply, wait_for_result's note, voice.end, and the main session's tasks and status. s.mu held.
func (s *Server) diagEventLocked(e Event) {
	switch {
	case e.Type == "speak":
		s.dlog("srv.speak", diag.With(map[string]any{"session": e.Session, "task": e.Task}, "text", e.Text))
	case e.Type == "voice.later":
		// wait_for_result's note: a status, never said (TN-492).
		s.dlog("srv.voice.later", diag.With(map[string]any{"session": e.Session, "task": e.Task}, "note", e.Text))
	case e.Type == "voice.end":
		s.dlog("srv.voice.end", map[string]any{"session": e.Session, "task": e.Task, "status": e.Status})
	case strings.HasPrefix(e.Type, "task.") || e.Type == "session.status":
		if s.isMainLocked(e.Session) {
			f := map[string]any{"session": e.Session, "task": e.Task, "status": e.Status}
			if e.Type != "task.queued" && e.Text != "" {
				diag.With(f, "text", e.Text)
			}
			s.dlog("srv."+e.Type, f)
		}
	}
}
