package server

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/vocab"
)

// owned is the HTTP API as the owner (no auth store: the test caller is
// the owner).
func owned(t *testing.T, s *Server, method, path string, body any, out any) int {
	t.Helper()
	var b bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&b).Encode(body)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(method, path, &b))
	if out != nil {
		_ = json.Unmarshal(w.Body.Bytes(), out)
	}
	return w.Code
}

func projectDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	os.MkdirAll(filepath.Join(dir, "ios"), 0o755)
	os.WriteFile(filepath.Join(dir, "ios", "CallAudio.swift"), []byte("final class CallAudio {}\nstruct MicEar {}\n"), 0o644)
	return dir
}

// Each project's key: the main session's own, a channel's repo, a
// worker's folder.
func TestVocabProjectKeys(t *testing.T) {
	s, _, m, _ := withMain(t)
	dir := projectDir(t, "vita")
	w, _ := s.StartSession("fake", dir, "vita", luiz)
	repo := projectDir(t, "docs")
	ch, err := s.CreateChannel("docs", repo, "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range []struct{ session, channel, want string }{
		{m.ID, "", vocabMain}, {w.ID, "", filepath.Clean(dir)}, {"", ch.ID, filepath.Clean(repo)}, {"nope", "", ""},
	} {
		if got := s.vocabKeyLocked(c.session, c.channel); got != c.want {
			t.Errorf("key(%q, %q) = %q, want %q", c.session, c.channel, got, c.want)
		}
	}
}

// A project's first list is built on request: its code words (its
// folder's name, declarations), its channel's name; for the main session,
// the channels and the fixed terms.
func TestVocabFirstList(t *testing.T) {
	s, _, m, _ := withMain(t)
	s.cfg.Auth = nil // the test caller is the owner
	repo := projectDir(t, "headscale-admin")
	if _, err := s.CreateChannel("hsadmin", repo, "", "fake", luiz); err != nil {
		t.Fatal(err)
	}
	var l VocabList
	if code := owned(t, s, "GET", "/vocab?project="+repo, nil, &l); code != 200 {
		t.Fatalf("GET /vocab: %d", code)
	}
	for _, w := range []string{"CallAudio", "MicEar", "headscale", "hsadmin"} {
		if !slices.Contains(l.Words, w) {
			t.Errorf("missing %q in %v", w, l.Words)
		}
	}
	if l.Version != 1 || l.Project != repo {
		t.Fatalf("list %+v", l)
	}
	if code := owned(t, s, "GET", "/vocab?session="+m.ID, nil, &l); code != 200 {
		t.Fatal(code)
	}
	for _, w := range []string{"hsadmin", "Tailscale", "opencode", "CallAudio"} {
		if !slices.Contains(l.Words, w) {
			t.Errorf("main list misses %q: %v", w, l.Words)
		}
	}
	if code := owned(t, s, "GET", "/vocab?session=nope", nil, nil); code < 400 {
		t.Fatalf("unknown session: %d", code)
	}
}

// The main session's heard_as (its outbox) saves the pair; the next
// spoken message has it swapped before it is sent, and the task keeps the
// transcript as heard.
func TestVocabHeardAsSwapsTheNextTurn(t *testing.T) {
	s, h, m, _ := withMain(t)
	h.set(m.Terminal, "> ")
	s.Tick()
	sess, _ := s.Session(m.ID)
	os.WriteFile(filepath.Join(sess.Outbox, "outbox.jsonl"),
		[]byte(`{"heard_as":{"heard":"tail scale","meant":"Tailscale"}}`+"\n"+`{"heard_as":{"heard":"code","meant":"Claude"}}`+"\n"), 0o600)
	s.Tick()
	pairs := s.voc.store.Pairs(vocabMain, false)
	if len(pairs) != 1 || pairs[0].Meant != "Tailscale" || pairs[0].Source != vocab.SourceMachine {
		t.Fatalf("pairs %+v (the common-word one must be refused)", pairs)
	}
	tk, err := s.SendSpoken(m.ID, "is Tail Scale up on the box? run `tail scale status`")
	if err != nil {
		t.Fatal(err)
	}
	if tk.Text != "is Tailscale up on the box? run `tail scale status`" || tk.Raw != "is Tail Scale up on the box? run `tail scale status`" {
		t.Fatalf("task %q raw %q", tk.Text, tk.Raw)
	}
	// Typed messages are never swapped: what he types is what he means.
	tk, _ = s.Send(m.ID, "tail scale")
	if tk.Text != "tail scale" {
		t.Fatalf("typed text swapped: %q", tk.Text)
	}
	// Corrected words get the big boost.
	if !strings.EqualFold(topSpeech(s, vocabMain), "Tailscale") {
		t.Fatalf("top word %q", topSpeech(s, vocabMain))
	}
}

func topSpeech(s *Server, key string) string {
	l := vocab.Rank(s.voc.store.Speech(key), nil, 1, 0)
	if len(l) == 0 {
		return ""
	}
	return l[0]
}

// Typing: a word not on the list gets the big boost; a short typed fix of
// a word just misheard saves a guessed pair, swapped once seen twice.
func TestVocabTyped(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	dir := projectDir(t, "infra")
	w, _ := s.StartSession("fake", dir, "infra", luiz)
	key := filepath.Clean(dir)
	s.VocabFor(w.ID, "", "")

	send := func(text string, voice bool) {
		t.Helper()
		body := map[string]any{"text": text, "voice": voice}
		if code := owned(t, s, "POST", "/sessions/"+w.ID+"/messages", body, nil); code != 200 {
			t.Fatalf("send %q: %d", text, code)
		}
	}
	send("bring up Headscale on the router", false)
	if sc := scoreOf(s, key, "Headscale"); sc < vocab.Said+vocab.TypedBoost-0.001 {
		t.Fatalf("typed word score %v", sc)
	}
	if sc := scoreOf(s, key, "CallAudio"); sc != 0 {
		t.Fatalf("a word never said has speech score %v", sc)
	}

	send("restart head scale on the router", true)
	send("Headscale", false)
	p := s.voc.store.Pairs(key, true)
	if len(p) != 1 || p[0].Heard != "head scale" || p[0].Source != vocab.SourceTyped || p[0].Active() {
		t.Fatalf("after one typed fix: %+v", p)
	}
	send("check head scale logs", true)
	send("*Headscale", false)
	if p := s.voc.store.Pairs(key, false); len(p) != 1 {
		t.Fatalf("not active after two: %+v", p)
	}
	tk, _ := s.SendSpoken(w.ID, "and head scale again")
	if tk.Text != "and Headscale again" {
		t.Fatalf("swap: %q", tk.Text)
	}
	// The main role's messages teach nothing.
	before := scoreOf(s, key, "Kubernetes")
	s.SendFrom(w.ID, "use Kubernetes", OriginMain)
	if scoreOf(s, key, "Kubernetes") != before {
		t.Fatal("a main-session message was learnt")
	}
}

func scoreOf(s *Server, key, word string) float64 {
	for _, w := range s.voc.store.Speech(key) {
		if strings.EqualFold(w.Text, word) {
			return w.Score
		}
	}
	return 0
}

// A dictated draft fixed by hand (heard set) and a spoken "no, I said X"
// both save pairs; a channel's messages learn under its repo.
func TestVocabEditsAndSpokenFixes(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	repo := projectDir(t, "site")
	ch, err := s.CreateChannel("site", repo, "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Clean(repo)
	body := map[string]any{"text": "deploy with Forgejo actions", "voice": true, "heard": "deploy with for jail actions"}
	if code := owned(t, s, "POST", "/channels/"+ch.ID+"/tasks", body, nil); code != 200 {
		t.Fatalf("channel task: %d", code)
	}
	if p := s.voc.store.Pairs(key, false); len(p) != 1 || p[0].Heard != "for jail" || p[0].Source != vocab.SourceEdit {
		t.Fatalf("edit pair: %+v", p)
	}
	s.SendChannelSpoken(ch.ID, "ask pie to review", "", "", luiz)
	s.SendChannelSpoken(ch.ID, "No, I said Pi.", "", "", luiz)
	p := s.voc.store.Pairs(key, false)
	if len(p) != 2 || p[0].Heard != "pie" || p[0].Meant != "Pi" || p[0].Source != vocab.SourceSpoken {
		t.Fatalf("spoken pair: %+v", p)
	}
	tk, _ := s.SendChannelSpoken(ch.ID, "pie, check for jail too", "", "", luiz)
	if tk.Text != "Pi, check Forgejo too" {
		t.Fatalf("swap on a channel: %q", tk.Text)
	}
	// Hand-made pairs, and taking one back.
	if code := owned(t, s, "POST", "/vocab/fixes", map[string]string{"channel": ch.ID, "heard": "sweet you eye", "meant": "SwiftUI"}, nil); code != 200 {
		t.Fatalf("add fix: %d", code)
	}
	if code := owned(t, s, "DELETE", "/vocab/fixes?channel="+ch.ID+"&heard=pie", nil, nil); code != 200 {
		t.Fatalf("forget: %d", code)
	}
	var l VocabList
	owned(t, s, "GET", "/vocab?channel="+ch.ID, nil, &l)
	if len(l.Pairs) != 2 || !slices.Contains(l.Words, "SwiftUI") {
		t.Fatalf("list after: %+v", l)
	}
}

// The push: changes are debounced into one rebuild and one "vocab" event;
// an unchanged list sends nothing; the main role never sees the events.
func TestVocabPushDebounced(t *testing.T) {
	s, _, m, _ := withMain(t)
	s.voc.deb.Delay = 30 * time.Millisecond
	waitEvents := func(n int) []Event {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if ev := eventsOf(t, s, "vocab"); len(ev) >= n {
				time.Sleep(80 * time.Millisecond) // and no more come
				return eventsOf(t, s, "vocab")
			}
			time.Sleep(10 * time.Millisecond)
		}
		return eventsOf(t, s, "vocab")
	}
	// A burst: a channel created, turns finished.
	if _, err := s.CreateChannel("vita", projectDir(t, "vita"), "", "fake", luiz); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		s.Send(m.ID, "hello")
		s.mu.Lock()
		s.vocabTriggerLocked(vocabMain)
		s.mu.Unlock()
	}
	ev := waitEvents(2)
	var mains int
	for _, e := range ev {
		if e.Text == vocabMain {
			mains++
			if e.Session != m.ID {
				t.Errorf("main's event without its session: %+v", e)
			}
		}
	}
	if mains != 1 || len(ev) != 2 {
		t.Fatalf("want one event per project, got %+v", ev)
	}
	// Nothing changed: no event.
	s.mu.Lock()
	s.vocabTriggerLocked(vocabMain)
	s.mu.Unlock()
	if ev := waitEvents(3); len(ev) != 2 {
		t.Fatalf("an unchanged list was pushed: %+v", ev)
	}
	// A new word: version 2.
	s.voc.store.Boost(vocabMain, "Kubernetes", vocab.FixBoost)
	s.mu.Lock()
	s.vocabTriggerLocked(vocabMain)
	s.mu.Unlock()
	ev = waitEvents(3)
	if len(ev) != 3 || ev[2].Data["version"] != float64(2) {
		t.Fatalf("after a change: %+v", ev)
	}
	if forMain(ev[2]) {
		t.Fatal("the main role sees vocab events")
	}
}

// The history survives a restart, in the state dir.
func TestVocabSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	h := newFakeHost()
	s := newTestServer(t, dir, h)
	w, _ := s.StartSession("fake", projectDir(t, "vita"), "vita", luiz)
	if _, err := s.SendSpoken(w.ID, "check Tailscale"); err != nil {
		t.Fatal(err)
	}
	s.StopVocab()
	s2 := newTestServer(t, dir, h)
	if len(s2.voc.store.Projects()) != 1 {
		t.Fatalf("projects after restart: %v", s2.voc.store.Projects())
	}
	if fi, err := os.Stat(filepath.Join(dir, "vocab.json")); err != nil || fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("vocab.json: %v %v", fi, err)
	}
}

// Only the owner reads or edits the lists.
func TestVocabOwnerOnly(t *testing.T) {
	s, _, m, store := withMain(t)
	mainTok, _, _ := store.Issue("main", auth.Main)
	for _, c := range []struct{ method, path string }{
		{"GET", "/vocab?session=" + m.ID}, {"POST", "/vocab/fixes"}, {"DELETE", "/vocab/fixes?project=main&heard=x"},
	} {
		r := httptest.NewRequest(c.method, c.path, strings.NewReader(`{}`))
		r.Header.Set("Authorization", "Bearer "+mainTok)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != 403 {
			t.Errorf("%s %s as main: %d", c.method, c.path, w.Code)
		}
	}
}

// A project key from a request must be a known one: no walking any folder.
func TestVocabUnknownProject(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	if code := owned(t, s, "GET", "/vocab?project=/etc", nil, nil); code < 400 {
		t.Fatalf("an unknown folder: %d", code)
	}
	if code := owned(t, s, "POST", "/vocab/fixes", map[string]string{"project": "/etc", "heard": "tail scale", "meant": "Tailscale"}, nil); code < 400 {
		t.Fatalf("a fix for an unknown folder: %d", code)
	}
	if code := owned(t, s, "GET", "/vocab?project=main", nil, nil); code != 200 {
		t.Fatalf("main: %d", code)
	}
}
