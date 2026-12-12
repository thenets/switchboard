package server

import (
	"context"
	"errors"
	"net/http"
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
		reply(w, s.cfg.Updater.Status(callerOf(r).Role == auth.Owner), nil)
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
		}
		if !decode(w, r, &in) {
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
