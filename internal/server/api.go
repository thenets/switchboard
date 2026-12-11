package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Handler is the HTTP API. Every check lives here and in Server, never in
// the CLI, so calling the API directly gets around nothing.
//
// No auth yet: the server listens on private addresses only (netaddr.go).
// Tokens (main-session rights vs Luiz's rights) come with the permissions gate.
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /agents", func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.agentList(), nil)
	})
	m.HandleFunc("GET /sessions", func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.Sessions(), nil)
	})
	m.HandleFunc("POST /sessions", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Agent, Dir, Name string }
		if !decode(w, r, &in) {
			return
		}
		sess, err := s.StartSession(in.Agent, in.Dir, in.Name)
		reply(w, sess, err)
	})
	m.HandleFunc("GET /sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		sess, err := s.Session(r.PathValue("id"))
		reply(w, sess, err)
	})
	m.HandleFunc("DELETE /sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok(), s.Stop(r.PathValue("id")))
	})
	m.HandleFunc("GET /sessions/{id}/screen", func(w http.ResponseWriter, r *http.Request) {
		scr, err := s.Screen(r.PathValue("id"))
		reply(w, map[string]string{"screen": scr}, err)
	})
	m.HandleFunc("GET /sessions/{id}/attach", func(w http.ResponseWriter, r *http.Request) {
		argv, err := s.Attach(r.PathValue("id"))
		reply(w, map[string][]string{"command": argv}, err)
	})
	m.HandleFunc("POST /sessions/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Text string }
		if !decode(w, r, &in) {
			return
		}
		t, err := s.Send(r.PathValue("id"), in.Text)
		reply(w, t, err)
	})
	answer := func(allow bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			p, err := s.Answer(r.PathValue("id"), allow)
			reply(w, map[string]string{"prompt": p}, err)
		}
	}
	m.HandleFunc("POST /sessions/{id}/approve", answer(true))
	m.HandleFunc("POST /sessions/{id}/deny", answer(false))
	m.HandleFunc("POST /sessions/{id}/interrupt", func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok(), s.Interrupt(r.PathValue("id")))
	})
	m.HandleFunc("GET /tasks", func(w http.ResponseWriter, r *http.Request) {
		ts, err := s.Tasks(r.URL.Query().Get("session"))
		reply(w, ts, err)
	})
	m.HandleFunc("GET /tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		t, err := s.Task(r.PathValue("id"))
		reply(w, t, err)
	})
	m.HandleFunc("POST /speak", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Session, Text string }
		if !decode(w, r, &in) {
			return
		}
		task, err := s.Speak(in.Session, in.Text)
		reply(w, map[string]string{"task": task}, err)
	})
	m.HandleFunc("GET /events", s.serveEvents)
	return m
}

// serveEvents streams events as Server-Sent Events, one JSON object each.
func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	fl, okf := w.(http.Flusher)
	if !okf {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	session := r.URL.Query().Get("session")
	ch, cancel := s.Subscribe()
	defer cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	fmt.Fprint(w, ": connected\n\n")
	fl.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case e := <-ch:
			if session != "" && e.Session != session {
				continue
			}
			data, _ := json.Marshal(e)
			fmt.Fprintf(w, "data: %s\n\n", data)
			fl.Flush()
		}
	}
}

func ok() map[string]bool { return map[string]bool{"ok": true} }

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		reply(w, nil, fmt.Errorf("bad request body: %w", err))
		return false
	}
	return true
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		code := http.StatusBadRequest
		if strings.HasPrefix(err.Error(), "no session") || strings.HasPrefix(err.Error(), "no task") {
			code = http.StatusNotFound
		}
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}
