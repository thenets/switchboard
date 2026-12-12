package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"switchboard/internal/auth"
)

// Who may call a route.
type right int

const (
	public right = iota // no token: only claiming a pairing code
	read                // owner, main
	drive               // owner, main: start workers, send, interrupt
	owner               // owner only: prompts, stopping, devices
	speak               // owner, or the agent of that very session
)

var errForbidden = errors.New("forbidden: this client may not do that")

type callerKey struct{}

// Handler is the HTTP API. Every check lives here and in Server, never in
// the CLI, so calling the API directly gets around nothing. Every route but
// claiming a pairing code needs a token (internal/auth), and the server only
// speaks TLS (cmd/switchboard).
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	handle := func(pattern string, need right, fn http.HandlerFunc) {
		m.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if need != public {
				c, err := s.caller(r)
				if err != nil {
					fail(w, http.StatusUnauthorized, err)
					return
				}
				if !allowed(c.Role, need) {
					fail(w, http.StatusForbidden, errForbidden)
					return
				}
				r = r.WithContext(context.WithValue(r.Context(), callerKey{}, c))
			}
			fn(w, r)
		})
	}
	handle("GET /agents", read, func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.agentList(), nil)
	})
	handle("GET /sessions", read, func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.Sessions(), nil)
	})
	handle("POST /sessions", drive, func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Agent, Dir, Name string }
		if !decode(w, r, &in) {
			return
		}
		sess, err := s.StartSession(in.Agent, in.Dir, in.Name, callerOf(r))
		reply(w, sess, err)
	})
	handle("GET /sessions/{id}", read, func(w http.ResponseWriter, r *http.Request) {
		sess, err := s.Session(r.PathValue("id"))
		reply(w, sess, err)
	})
	handle("DELETE /sessions/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok(), s.Stop(r.PathValue("id")))
	})
	handle("GET /sessions/{id}/screen", read, func(w http.ResponseWriter, r *http.Request) {
		// ?history=N also returns up to N lines above the screen, and
		// whether a full-screen app holds it (it scrolls itself then).
		if h, _ := strconv.Atoi(r.URL.Query().Get("history")); h > 0 {
			above, scr, alt, err := s.ScreenAll(r.PathValue("id"), min(h, 5000))
			reply(w, map[string]any{"screen": scr, "history": above, "alt": alt}, err)
			return
		}
		scr, err := s.Screen(r.PathValue("id"))
		reply(w, map[string]string{"screen": scr}, err)
	})
	// Luiz typing into a terminal from the phone (owner only): text is typed
	// as is, key is one named key (Enter, BSpace, Up, C-c...).
	handle("POST /sessions/{id}/input", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Text string `json:"text"`
			Key  string `json:"key"`
		}
		if !decode(w, r, &in) {
			return
		}
		reply(w, ok(), s.Input(r.PathValue("id"), in.Text, in.Key))
	})
	// Scroll a full-screen app (it took the mouse): lines < 0 is older.
	handle("POST /sessions/{id}/scroll", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Lines int `json:"lines"`
		}
		if !decode(w, r, &in) {
			return
		}
		reply(w, ok(), s.Scroll(r.PathValue("id"), in.Lines))
	})
	// The iPhone sizes a worker's terminal to its screen while it shows it
	// (owner only: a narrow terminal is the phone's view, not an agent's).
	handle("POST /sessions/{id}/size", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Cols int `json:"cols"`
			Rows int `json:"rows"`
		}
		if !decode(w, r, &in) {
			return
		}
		cols, rows, err := s.Resize(r.PathValue("id"), in.Cols, in.Rows)
		reply(w, map[string]int{"cols": cols, "rows": rows}, err)
	})
	handle("GET /sessions/{id}/attach", owner, func(w http.ResponseWriter, r *http.Request) {
		argv, err := s.Attach(r.PathValue("id"))
		reply(w, map[string][]string{"command": argv}, err)
	})
	handle("POST /sessions/{id}/messages", drive, func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Text string }
		if !decode(w, r, &in) {
			return
		}
		t, err := s.Send(r.PathValue("id"), in.Text)
		reply(w, t, err)
	})
	answer := func(allow bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			p, err := s.AnswerPrompt(r.PathValue("id"), allow, r.URL.Query().Get("prompt"))
			reply(w, map[string]string{"prompt": p}, err)
		}
	}
	handle("POST /sessions/{id}/approve", owner, answer(true))
	handle("POST /sessions/{id}/deny", owner, answer(false))
	handle("POST /sessions/{id}/interrupt", drive, func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok(), s.Interrupt(r.PathValue("id")))
	})
	handle("GET /tasks", read, func(w http.ResponseWriter, r *http.Request) {
		ts, err := s.Tasks(r.URL.Query().Get("session"))
		reply(w, ts, err)
	})
	handle("GET /tasks/{id}", read, func(w http.ResponseWriter, r *http.Request) {
		t, err := s.Task(r.PathValue("id"))
		reply(w, t, err)
	})
	handle("POST /speak", speak, func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Session, Text string }
		if !decode(w, r, &in) {
			return
		}
		if c := callerOf(r); c.Role == auth.Agent && c.Session != in.Session {
			fail(w, http.StatusForbidden, errors.New("forbidden: an agent may only speak for its own session"))
			return
		}
		task, err := s.Speak(in.Session, in.Text)
		reply(w, map[string]string{"task": task}, err)
	})
	handle("GET /events", read, s.serveEvents)

	// Pairing and devices.
	handle("POST /pair", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name string
			Role auth.Role
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Role == "" {
			in.Role = auth.Owner
		}
		if in.Name == "" {
			in.Name = "device"
		}
		code, exp, err := s.auth().NewCode(in.Name, in.Role, 10*time.Minute)
		reply(w, map[string]any{"code": code, "expires": exp, "urls": s.cfg.RemoteURLs, "pin": s.cfg.Pin}, err)
	})
	handle("POST /pair/claim", public, func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Code, Name string }
		if !decode(w, r, &in) {
			return
		}
		tok, dev, err := s.auth().Claim(in.Code, in.Name)
		if err != nil {
			fail(w, http.StatusForbidden, err)
			return
		}
		reply(w, map[string]any{"token": tok, "device": dev}, nil)
	})
	handle("GET /devices", owner, func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.auth().Devices(), nil)
	})
	handle("DELETE /devices/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok(), s.auth().Revoke(r.PathValue("id")))
	})
	handle("GET /settings", read, func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.Settings(), nil)
	})
	handle("PUT /settings", owner, func(w http.ResponseWriter, r *http.Request) {
		var in Settings
		if !decode(w, r, &in) {
			return
		}
		st, err := s.SetSettings(in)
		reply(w, st, err)
	})
	handle("GET /whoami", read, func(w http.ResponseWriter, r *http.Request) {
		c := callerOf(r)
		reply(w, map[string]string{"role": string(c.Role), "device": c.Device, "name": c.Name}, nil)
	})
	return m
}

func (s *Server) auth() *auth.Store { return s.cfg.Auth }

// caller authenticates r. Without an auth store (tests only) every caller is
// an owner; cmd/switchboard always sets one.
func (s *Server) caller(r *http.Request) (auth.Caller, error) {
	if s.cfg.Auth == nil {
		return auth.Caller{Role: auth.Owner, Name: "test"}, nil
	}
	return s.cfg.Auth.Authenticate(r)
}

func callerOf(r *http.Request) auth.Caller {
	c, _ := r.Context().Value(callerKey{}).(auth.Caller)
	return c
}

func allowed(role auth.Role, need right) bool {
	switch role {
	case auth.Owner:
		return true
	case auth.Main:
		return need == read || need == drive
	case auth.Agent:
		return need == speak
	}
	return false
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
	// A comment now and then, so a quiet stream isn't taken for a dead one.
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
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

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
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
