package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/diag"
)

func TestDiagRoute(t *testing.T) {
	dir := t.TempDir()
	s := newTestServer(t, dir, newFakeHost())
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	sess, err := s.StartSession("fake", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	ownerTok, _, _ := store.Issue("Luiz iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	agentTok := store.AgentToken(sess.ID)
	api := s.Handler()
	post := func(tok string, body []byte) (int, string) {
		r := httptest.NewRequest("POST", "/diag", bytes.NewReader(body))
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	batch := func(n int) []byte {
		var evs []string
		for i := range n {
			evs = append(evs, fmt.Sprintf(`{"t":"%s","ev":"e%d","conv":"c1"}`, time.Now().UTC().Format(time.RFC3339Nano), i))
		}
		return []byte(`{"events":[` + strings.Join(evs, ",") + `]}`)
	}

	for _, c := range []struct {
		who, tok string
		want     int
	}{{"nobody", "", 401}, {"main", mainTok, 403}, {"agent", agentTok, 403}} {
		if code, _ := post(c.tok, batch(1)); code != c.want {
			t.Errorf("%s: %d, want %d", c.who, code, c.want)
		}
	}
	if code, body := post(ownerTok, batch(3)); code != 200 || !strings.Contains(body, `"kept":3`) {
		t.Fatalf("owner: %d %s", code, body)
	}
	if code, _ := post(ownerTok, batch(diag.MaxEvents+1)); code != 413 {
		t.Errorf("too many events: %d, want 413", code)
	}
	big := []byte(`{"events":[{"ev":"x","pad":"` + strings.Repeat("a", diag.MaxBody) + `"}]}`)
	if code, _ := post(ownerTok, big); code != 413 {
		t.Errorf("too big a body: %d, want 413", code)
	}
	if code, _ := post(ownerTok, []byte(`not json`)); code != 400 {
		t.Errorf("bad body: %d, want 400", code)
	}

	// Stored under the device's name, today's file, one line per event.
	day := time.Now().UTC().Format("2006-01-02")
	data, err := os.ReadFile(filepath.Join(dir, "diag", "Luiz-iPhone", day+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), "\n"); n != 3 {
		t.Errorf("stored %d lines, want 3:\n%s", n, data)
	}
	// Nothing from the refused callers.
	entries, _ := os.ReadDir(filepath.Join(dir, "diag"))
	for _, e := range entries {
		if e.Name() != "Luiz-iPhone" && e.Name() != diag.ServerClient {
			t.Errorf("unexpected folder %s", e.Name())
		}
	}

	// Retention: an old day file goes on a prune.
	old := filepath.Join(dir, "diag", "Luiz-iPhone", "2000-01-01.jsonl")
	_ = os.WriteFile(old, []byte("{}\n"), 0o600)
	s.diag.Prune()
	if _, err := os.Stat(old); err == nil {
		t.Error("an old diagnostics file survived")
	}
}

// The server logs its own voice path: the message in, its SSE clients,
// the spoken reply.
func TestDiagServerEvents(t *testing.T) {
	dir := t.TempDir()
	h := newFakeHost()
	s := newTestServer(t, dir, h)
	sess, err := s.StartSession("fake", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	api := s.Handler()
	r := httptest.NewRequest("POST", "/sessions/"+sess.ID+"/messages",
		strings.NewReader(`{"text":"what is the status of the build please","voice":true,"conversation":true}`))
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("send: %d %s", w.Code, w.Body)
	}
	var task Task
	_ = json.Unmarshal(w.Body.Bytes(), &task)
	if _, err := s.Speak(sess.ID, "All green."); err != nil {
		t.Fatal(err)
	}
	evs, err := diag.NewReader(filepath.Join(dir, "diag")).Poll(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]map[string]any{}
	for _, e := range diag.Merge(evs, diag.Filter{}) {
		seen[e.Fields["ev"].(string)] = e.Fields
	}
	in := seen["srv.msg.in"]
	if in == nil || in["task"] != task.ID || in["conversation"] != true || in["interrupted"] != false ||
		in["text_len"] != float64(len("what is the status of the build please")) || in["text_head"] != "what is the status of the build please" {
		t.Errorf("srv.msg.in = %v", in)
	}
	sp := seen["srv.speak"]
	if sp == nil || sp["text_len"] != float64(10) || sp["session"] != sess.ID {
		t.Errorf("srv.speak = %v", sp)
	}
}
