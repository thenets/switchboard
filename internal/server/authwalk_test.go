package server

import (
	"bytes"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"switchboard/internal/auth"
)

// Every route refuses an unpaired device, a wrong token and a revoked
// token (TN-494): walked over the router's own list, so a route added
// later is covered without touching this test. The only routes without a
// token are claiming a pairing code (a wrong code is refused) and GET
// /health from this Mac's loopback; from the network /health needs a
// token too.
func TestEveryRouteRefusesUnpairedCallers(t *testing.T) {
	dir := t.TempDir()
	s := newTestServer(t, dir, newFakeHost())
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	revoked, dev, _ := store.Issue("old phone", auth.Owner)
	if err := store.Revoke(dev.ID); err != nil {
		t.Fatal(err)
	}
	main, _, _ := store.Issue("main", auth.Main)
	sshRoutes := 0
	h := s.Handler()
	routes := s.Routes()
	if len(routes) < 50 {
		t.Fatalf("only %d routes listed: the walk would prove little", len(routes))
	}
	wild := regexp.MustCompile(`\{[^}]+\}`)
	publicRoutes := 0
	for _, rt := range routes {
		method, path, _ := strings.Cut(rt, " ")
		path = strings.ReplaceAll(wild.ReplaceAllString(path, "x"), "...", "")
		if strings.HasPrefix(path, "/ssh/") {
			sshRoutes++
			for role, tok := range map[string]string{"main": main, "agent": store.AgentToken("test")} {
				r := httptest.NewRequest(method, path, nil)
				r.Header.Set("Authorization", "Bearer "+tok)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != 403 {
					t.Errorf("%s: %s got %d", rt, role, w.Code)
				}
			}
		}
		for _, c := range []struct{ who, header string }{
			{"no token", ""},
			{"wrong token", "Bearer sbt_not-a-real-token"},
			{"agent-shaped forgery", "Bearer sba_s1.0000"},
			{"revoked token", "Bearer " + revoked},
			{"not bearer", "Basic dXNlcjpwYXNz"},
		} {
			r := httptest.NewRequest(method, path, bytes.NewBufferString(`{"code":"WRONGWRO"}`))
			r.RemoteAddr = "192.0.2.50:50000" // a device on the LAN
			if c.header != "" {
				r.Header.Set("Authorization", c.header)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			want := 401
			if rt == "POST /pair/claim" {
				want = 403 // no token needed, but the code is wrong
			}
			if w.Code != want {
				t.Errorf("%s, %s: got %d, want %d (%s)", rt, c.who, w.Code, want, strings.TrimSpace(w.Body.String()))
			}
		}
		if rt == "POST /pair/claim" || rt == "GET /health" {
			publicRoutes++
		}
	}
	if sshRoutes != 4 {
		t.Errorf("walked %d SSH routes", sshRoutes)
	}
	if publicRoutes != 2 {
		t.Errorf("the walk missed POST /pair/claim or GET /health (%d of 2)", publicRoutes)
	}
}
