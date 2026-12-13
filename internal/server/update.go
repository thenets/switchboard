package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/update"
)

// The self-updater's routes (docs/production.md, "Step 7"; internal/update).
//
// Applying an update is the owner's alone, and only through POST
// /update/apply: the route is owner-only, and update.Updater.Apply checks
// the caller again (an owner's paired device). Nothing else in this
// package calls Apply: an action request's kinds (actions.go) have no
// update among them, so neither the main session's requests nor a spoken
// "allow" (voiceApproval) can reach it. update_test.go checks all three.

// Updater is what the server needs of internal/update.
type Updater interface {
	Status(owner bool) update.Status
	Check(ctx context.Context) (update.Status, error)
	Apply(by auth.Caller, confirm string, appBuild int) (update.Status, error)
}

// DiagLog writes one of the server's own diagnostics events (for the
// updater's steps).
func (s *Server) DiagLog(ev string, fields map[string]any) { s.dlog(ev, fields) }

func (s *Server) updateRoutes(handle func(string, right, http.HandlerFunc)) {
	if s.cfg.Updater == nil {
		return
	}
	// Status: the main session may see that an update exists, but only
	// the owner's copy carries the confirm token.
	handle("GET /update", read, func(w http.ResponseWriter, r *http.Request) {
		owner := callerOf(r).Role == auth.Owner
		st := s.cfg.Updater.Status(owner)
		if owner {
			st.BusySessions = s.BusySessions()
		}
		reply(w, st, nil)
	})
	handle("POST /update/check", owner, func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
		defer cancel()
		st, err := s.cfg.Updater.Check(ctx)
		if err != nil {
			// The status says why (last_error); the check itself answered.
			st.LastError = err.Error()
		}
		reply(w, st, nil)
	})
	handle("POST /update/apply", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Confirm  string `json:"confirm"`
			AppBuild int    `json:"app_build"`
			// RestartAnyway: the owner saw the busy sessions and goes on.
			RestartAnyway bool `json:"restart_anyway"`
		}
		if !decode(w, r, &in) {
			return
		}
		if busy := s.BusySessions(); len(busy) > 0 && !in.RestartAnyway {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": BusyWarning(busy), "code": "sessions_busy", "busy_sessions": busy})
			return
		}
		st, err := s.cfg.Updater.Apply(callerOf(r), in.Confirm, in.AppBuild)
		switch {
		case errors.Is(err, update.ErrNotOwner):
			fail(w, http.StatusForbidden, err)
		case err != nil:
			fail(w, http.StatusConflict, err)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			reply(w, st, nil)
		}
	})
}

// BusySessions are the sessions at work now (starting, busy, or waiting
// on the owner), in registry order: an update restarts the server under
// them. Idle sessions are not listed.
func (s *Server) BusySessions() []update.BusySession {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []update.BusySession
	for _, sess := range s.reg.Sessions {
		if sess.PendingStart {
			continue
		}
		switch sess.Status {
		case SessStarting, SessBusy, SessWaiting:
			name := sess.Name
			if name == "" {
				name = sess.Title
			}
			out = append(out, update.BusySession{ID: sess.ID, Name: name, Agent: sess.Agent, Status: sess.Status})
		}
	}
	return out
}

// BusyWarning is what the owner reads before restarting under busy
// sessions.
func BusyWarning(busy []update.BusySession) string {
	names := make([]string, 0, len(busy))
	for _, b := range busy {
		n := b.Name
		if n == "" {
			n = b.ID
		}
		names = append(names, fmt.Sprintf("%s (%s, %s)", n, b.Agent, b.Status))
	}
	what := "1 session is"
	if len(busy) != 1 {
		what = fmt.Sprintf("%d sessions are", len(busy))
	}
	return what + " at work: " + strings.Join(names, ", ") +
		". The update restarts the server: they keep running, but nothing is delivered to or read from them for up to a minute. Restart anyway?"
}
