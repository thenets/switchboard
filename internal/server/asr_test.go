package server

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/auth"
)

func TestASRRoute(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "worker")
	if err := os.WriteFile(path, []byte(`#!/bin/sh
while read -r line; do echo '{"text":"GitHub"}'; done
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SWITCHBOARD_ASR_WORKER", path)
	s := newTestServer(t, dir, newFakeHost())
	t.Cleanup(s.BeginShutdown)
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	owner, _, err := store.Issue("phone", auth.Owner)
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	// Typical clips exceed the default 256 KiB cap.
	body := `{"locale":"en-US","pcm":"` + strings.Repeat("AAAA", 70000) + `"}`
	check := func(token string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/asr", strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || want == 200 && !strings.Contains(w.Body.String(), "GitHub") {
			t.Fatal(w.Code, w.Body)
		}
	}
	check("", 401)
	check(store.AgentToken("agent"), 403)
	check(owner, 200)
	s.BeginShutdown()
	check(owner, 503)
}
