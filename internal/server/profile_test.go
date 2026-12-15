package server

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/auth"
)

func TestProfileDefaultsAndUpdates(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	if p := s.Profile(); p.Name != "" || p.CallMe != "" || p.Language != "English" {
		t.Fatalf("defaults: %+v", p)
	}
	str := func(v string) *string { return &v }
	p, err := s.SetProfile(ProfileUpdate{Name: str("  Luiz  ")})
	if err != nil || p.Name != "Luiz" || p.CallMe != "Luiz" || p.Language != "English" {
		t.Fatalf("name only: %+v %v", p, err)
	}
	p, _ = s.SetProfile(ProfileUpdate{CallMe: str("Lu"), Pronunciation: str("LOO-eez"), Language: str("Portuguese")})
	if p.Name != "Luiz" || p.CallMe != "Lu" || p.Pronunciation != "LOO-eez" || p.Language != "Portuguese" {
		t.Fatalf("fields: %+v", p)
	}
	// An empty string clears a field back to its default.
	p, _ = s.SetProfile(ProfileUpdate{CallMe: str(""), Language: str("")})
	if p.CallMe != "Luiz" || p.Language != "English" || p.Pronunciation != "LOO-eez" {
		t.Fatalf("cleared: %+v", p)
	}
	if _, err := s.SetProfile(ProfileUpdate{Name: str(strings.Repeat("x", 61))}); err == nil {
		t.Fatal("a 61-character name was taken")
	}
	if _, err := s.SetProfile(ProfileUpdate{Name: str("Lu\x07iz")}); err == nil {
		t.Fatal("a control character was taken")
	}
	if s.Profile().Name != "Luiz" {
		t.Fatal("a refused update changed the profile")
	}
	ev := eventsOf(t, s, "profile")
	if len(ev) != 3 || ev[2].Text != "Name: Luiz. Preferred name: Luiz. His name sounds like LOO-eez. Spoken lines are in English." {
		t.Fatalf("profile events: %+v", ev)
	}
	// Kept in the registry: defaults are not written back.
	reg, err := loadRegistry(s.cfg.registryPath())
	if err != nil || reg.Profile.Name != "Luiz" || reg.Profile.CallMe != "" || reg.Profile.Language != "" {
		t.Fatalf("stored: %+v %v", reg.Profile, err)
	}
}

func TestProfileAPIRights(t *testing.T) {
	h := newFakeHost()
	dir := t.TempDir()
	s := newTestServer(t, dir, h)
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	w, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	agentTok := store.AgentToken(w.ID)
	api := s.Handler()
	call := func(tok, method string, body any) (int, Profile) {
		var b bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&b).Encode(body)
		}
		r := httptest.NewRequest(method, "/profile", &b)
		r.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, r)
		var p Profile
		_ = json.NewDecoder(rec.Body).Decode(&p)
		return rec.Code, p
	}
	set := map[string]string{"name": "Luiz", "call_me": "Luiz"}
	if code, _ := call(mainTok, "POST", set); code != 403 {
		t.Fatalf("main changed the profile: %d", code)
	}
	if code, _ := call(agentTok, "POST", set); code != 403 {
		t.Fatalf("a worker changed the profile: %d", code)
	}
	if code, _ := call(agentTok, "GET", nil); code != 403 {
		t.Fatalf("a worker read the profile: %d", code)
	}
	if code, p := call(ownerTok, "POST", set); code != 200 || p.Name != "Luiz" {
		t.Fatalf("owner set: %d %+v", code, p)
	}
	// A field left out keeps its value.
	if code, p := call(ownerTok, "POST", map[string]string{"language": "Portuguese"}); code != 200 || p.Name != "Luiz" || p.Language != "Portuguese" {
		t.Fatalf("owner partial: %d %+v", code, p)
	}
	if code, p := call(mainTok, "GET", nil); code != 200 || p.CallMe != "Luiz" || p.Language != "Portuguese" {
		t.Fatalf("main read: %d %+v", code, p)
	}
	if code, _ := call(ownerTok, "POST", map[string]string{"name": strings.Repeat("x", 80)}); code != 400 {
		t.Fatalf("too long: %d", code)
	}
}
