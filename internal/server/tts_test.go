package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/auth"
)

func TestTTSRouteAuthorizationAndLifecycle(t *testing.T) {
	dir := t.TempDir()
	command := filepath.Join(dir, "tts-worker")
	const worker = `#!/bin/sh
while IFS= read -r line; do
    printf '\000\000\000\002\064\022\000\000\000\000'
done
`
	if err := os.WriteFile(command, []byte(worker), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SWITCHBOARD_TTS_WORKER", command)
	s := newTestServer(t, dir, newFakeHost())
	t.Cleanup(s.BeginShutdown)
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	issue := func(role auth.Role) string {
		t.Helper()
		token, _, err := store.Issue(string(role), role)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	owner := issue(auth.Owner)
	main := issue(auth.Main)
	agent := store.AgentToken("tts-agent")
	h := s.Handler()
	for _, tc := range []struct {
		name, method, token string
		want                int
	}{
		{"anonymous", "POST", "", http.StatusUnauthorized},
		{"main", "POST", main, http.StatusForbidden},
		{"agent", "POST", agent, http.StatusForbidden},
		{"owner GET", "GET", owner, http.StatusMethodNotAllowed},
		{"owner POST", "POST", owner, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := callTTSRoute(h, tc.method, tc.token)
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d: %q", w.Code, tc.want, w.Body.String())
			}
			if tc.want == http.StatusOK && (w.Header().Get("Content-Type") != "application/octet-stream" || w.Body.String() != "\x00\x00\x00\x02\x34\x12\x00\x00\x00\x00") {
				t.Fatalf("got type %q and body %x", w.Header().Get("Content-Type"), w.Body.Bytes())
			}
		})
	}
	s.BeginShutdown()
	if w := callTTSRoute(h, "POST", owner); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("after shutdown got %d, want 503", w.Code)
	}
}

func TestTTSRouteDisabledByDefault(t *testing.T) {
	t.Setenv("SWITCHBOARD_TTS_WORKER", "")
	s := newTestServer(t, t.TempDir(), newFakeHost())
	if w := callTTSRoute(s.Handler(), "POST", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("without worker configuration got %d, want 503", w.Code)
	}
}

func callTTSRoute(h http.Handler, method, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/tts", strings.NewReader(`{"text":"hello","locale":"en-US"}`))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
