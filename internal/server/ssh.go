package server

import (
	"errors"
	"net/http"

	"switchboard/internal/sshca"
)

// Device identity always comes from the authenticated caller. Confirmation
// has no HTTP route, even for owners.
func (s *Server) sshRoutes(handle func(string, right, http.HandlerFunc)) {
	route := func(pattern string, fn func(*sshca.Store, string, http.ResponseWriter, *http.Request)) {
		handle(pattern, owner, func(w http.ResponseWriter, r *http.Request) {
			if s.cfg.SSH == nil {
				fail(w, http.StatusServiceUnavailable, errors.New("machine SSH unavailable"))
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			fn(s.cfg.SSH, callerOf(r).Device, w, r)
		})
	}
	route("GET /ssh/status", func(store *sshca.Store, _ string, w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		st, err := store.Status()
		reply(w, st, err)
	})
	route("POST /ssh/enrollments", func(store *sshca.Store, device string, w http.ResponseWriter, r *http.Request) {
		var in struct {
			Point []byte `json:"point"`
		}
		if decode(w, r, &in) {
			b, err := store.Propose(device, in.Point)
			reply(w, b, err)
		}
	})
	route("POST /ssh/renewals", func(store *sshca.Store, device string, w http.ResponseWriter, r *http.Request) {
		req, err := store.Begin(device)
		reply(w, req, err)
	})
	route("POST /ssh/renewals/{id}", func(store *sshca.Store, device string, w http.ResponseWriter, r *http.Request) {
		var in struct {
			Certificate string `json:"certificate"`
		}
		if decode(w, r, &in) {
			st, err := store.Finish(device, r.PathValue("id"), in.Certificate)
			reply(w, st, err)
		}
	})
}
