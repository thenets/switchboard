package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"switchboard/internal/auth"
	"switchboard/internal/tlsx"
)

// Rotating the server's TLS key (switchboard cert rotate, docs/security.md).
// The new key is served to every new connection at once (tlsx.Served). A
// client pinned to the old key no longer connects: the iPhone shows "the
// server's certificate changed, pair again". So that a leaked key or token
// is worth nothing afterwards, every owner device but the one that asked
// is unpaired too; the running main session's client file gets the new pin
// (it reads it on every call), so it keeps working.

// Rotated is POST /tls/rotate's answer.
type Rotated struct {
	Pin string `json:"pin"`
	// Unpaired is how many owner devices must pair again.
	Unpaired int `json:"unpaired"`
	// MainSessions is how many running main sessions got the new pin.
	MainSessions int `json:"main_sessions"`
}

// pin is the server's current TLS key pin.
func (s *Server) pin() string {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	return s.cfg.Pin
}

// RotateTLS makes the server a new TLS key, for the owner c.
func (s *Server) RotateTLS(c auth.Caller) (Rotated, error) {
	if s.cfg.RotateTLS == nil {
		return Rotated{}, errors.New("this server cannot rotate its TLS key")
	}
	pin, err := s.cfg.RotateTLS()
	if err != nil {
		return Rotated{}, err
	}
	s.pinMu.Lock()
	s.cfg.Pin = pin
	s.pinMu.Unlock()
	out := Rotated{Pin: pin}
	if s.cfg.Auth != nil {
		for _, d := range s.cfg.Auth.Devices() {
			if d.Role == auth.Owner && d.ID != c.Device {
				if err := s.cfg.Auth.Revoke(d.ID); err == nil {
					out.Unpaired++
				}
			}
		}
	}
	s.mu.Lock()
	var files []string
	for _, sess := range s.reg.Sessions {
		if sess.MainDevice != "" && sess.Log != "" {
			files = append(files, filepath.Join(filepath.Dir(sess.Log), "secrets", "client.json"))
		}
	}
	s.mu.Unlock()
	for _, f := range files {
		if err := repin(f, pin); err != nil {
			slog.Warn("a main session keeps the old TLS pin; restart it", "file", f, "err", err)
			continue
		}
		out.MainSessions++
	}
	slog.Warn("TLS key rotated: clients pinned to the old key must pair again",
		"pin", tlsx.Short(pin), "unpaired", out.Unpaired, "main_sessions", out.MainSessions, "by", c.Name)
	return out, nil
}

// repin writes pin into a main session's client file, keeping the rest.
func repin(path, pin string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var c map[string]any
	if err := json.Unmarshal(data, &c); err != nil {
		return err
	}
	c["pin"] = pin
	data, err = json.Marshal(c)
	if err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Conns keeps the open connections of the servers it tracks, so a key
// rotation can close them all (serve closes them just after
// POST /tls/rotate answers).
type Conns struct {
	mu sync.Mutex
	m  map[net.Conn]struct{}
}

type releaseUpgradeKey struct{}

// Track keeps hijacked connections until their WebSocket handler exits.
// net/http never sends StateClosed for those connections.
func (c *Conns) Track(hs *http.Server) {
	prevContext := hs.ConnContext
	hs.ConnContext = func(ctx context.Context, conn net.Conn) context.Context {
		if prevContext != nil {
			ctx = prevContext(ctx, conn)
		}
		return context.WithValue(ctx, releaseUpgradeKey{}, func() { c.remove(conn) })
	}
	prev := hs.ConnState
	hs.ConnState = func(conn net.Conn, st http.ConnState) {
		c.mu.Lock()
		if c.m == nil {
			c.m = map[net.Conn]struct{}{}
		}
		switch st {
		case http.StateNew:
			c.m[conn] = struct{}{}
		case http.StateClosed:
			delete(c.m, conn)
		}
		c.mu.Unlock()
		if prev != nil {
			prev(conn, st)
		}
	}
}

func (c *Conns) remove(conn net.Conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, conn)
}

// Len is how many connections are open.
func (c *Conns) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.m)
}

// CloseAll closes every open connection.
func (c *Conns) CloseAll() {
	c.mu.Lock()
	all := c.m
	c.m = map[net.Conn]struct{}{}
	c.mu.Unlock()
	for conn := range all {
		_ = conn.Close()
	}
}
