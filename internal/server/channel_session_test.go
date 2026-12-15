package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/auth"
)

func TestChannelSessionReplacementAPI(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	store, err := auth.Open(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	owner, _, err := store.Issue("phone", auth.Owner)
	if err != nil {
		t.Fatal(err)
	}
	main, _, err := store.Issue("main", auth.Main)
	if err != nil {
		t.Fatal(err)
	}
	ch, err := s.CreateChannel("work", t.TempDir(), "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	handler := s.Handler()
	call := func(token, action, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/channels/"+ch.ID+"/"+action, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s got %d, want %d: %s", action, w.Code, status, w.Body)
		}
		return w
	}

	call(main, "session", `{"agent":"fake","session":""}`, http.StatusForbidden)
	call(owner, "session", `{"agent":"fake"}`, http.StatusBadRequest)
	first := call(owner, "session", `{"agent":"fake","session":""}`, http.StatusOK)
	var initial ChannelView
	if err := json.NewDecoder(first.Body).Decode(&initial); err != nil || initial.Session == "" {
		t.Fatalf("new session response: %+v, %v", initial, err)
	}
	h.set("sb-"+initial.Session, "> ")
	tick(s)
	call(owner, "session", `{"agent":"boxed","session":""}`, http.StatusConflict)
	call(owner, "stop", `{"session":""}`, http.StatusConflict)

	task, err := s.SendChannel(ch.ID, "queued work", "", "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	next := call(owner, "session", `{"agent":"boxed","session":"`+initial.Session+`"}`, http.StatusOK)
	var replaced ChannelView
	if err := json.NewDecoder(next.Body).Decode(&replaced); err != nil {
		t.Fatal(err)
	}
	old, _ := s.Session(initial.Session)
	fresh := channelSession(t, s, ch.ID)
	if old.Status != SessExited || !h.gone[old.Terminal] || fresh.ID == old.ID ||
		fresh.ID != replaced.Session || fresh.Agent != "boxed" || fresh.Dir != ch.Dir ||
		fresh.Machine != ch.Machine || replaced.Agent != "boxed" || replaced.Queued != 1 {
		t.Fatalf("old: %+v, fresh: %+v, channel: %+v", old, fresh, replaced)
	}
	if got := mustTask(t, s, task.ID); got.Status != TaskQueued || got.Session != "" {
		t.Fatalf("replacement changed queued task: %+v", got)
	}
	call(owner, "stop", `{"session":"`+initial.Session+`"}`, http.StatusConflict)
	call(owner, "stop", `{"session":"`+fresh.ID+`","idle":true}`, http.StatusConflict)
	call(owner, "stop", `{"session":"`+fresh.ID+`"}`, http.StatusOK)
	if current, _ := s.ChannelInfo(ch.ID, luiz); current.Session != "" || current.Agent != "boxed" {
		t.Fatalf("channel after stop: %+v", current)
	}
}

func TestChannelSessionReplacementChecksRemoteHarness(t *testing.T) {
	s, hub, _ := newHarnessServer(t)
	const dir = "/home/dev/work/api"
	ch, err := s.CreateChannelOn("work", dir, "", "opencode", "lab", luiz)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.ReplaceChannelSession(ch.ID, "opencode", "")
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.channelSessionLocked(ch.ID).Status = SessIdle
	s.mu.Unlock()

	hub.claudeSignedIn = false
	if _, err := s.ReplaceChannelSession(ch.ID, "Claude Code", first.Session); err == nil {
		t.Fatal("replacement accepted a signed-out harness")
	}
	hub.setOnline(false)
	if _, err := s.ReplaceChannelSession(ch.ID, "opencode", first.Session); err == nil {
		t.Fatal("replacement accepted an offline machine")
	}
	if old := channelSession(t, s, ch.ID); old.ID != first.Session || hub.h.gone[old.Terminal] {
		t.Fatalf("preflight stopped the old session: %+v", old)
	}
	hub.setOnline(true)
	hub.claudeSignedIn = true
	next, err := s.ReplaceChannelSession(ch.ID, "Claude Code", first.Session)
	if err != nil {
		t.Fatal(err)
	}
	got := channelSession(t, s, ch.ID)
	if got.ID != next.Session || got.Agent != "claude" || got.Machine != ch.Machine || got.Dir != ch.Dir {
		t.Fatalf("replacement started elsewhere: %+v", got)
	}
}

type blockingChannelSessionSandbox struct {
	*fakeSandbox
	checking chan struct{}
	ready    chan struct{}
}

func (b blockingChannelSessionSandbox) CheckRoom() error {
	close(b.checking)
	<-b.ready
	return b.fakeSandbox.CheckRoom()
}

func TestChannelSessionReplacementRechecksAfterPreflight(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	ch, err := s.CreateChannel("work", t.TempDir(), "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.ReplaceChannelSession(ch.ID, "fake", "")
	if err != nil {
		t.Fatal(err)
	}
	h.set("sb-"+old.Session, "> ")
	tick(s)
	b := blockingChannelSessionSandbox{fakeSandbox: &fakeSandbox{}, checking: make(chan struct{}), ready: make(chan struct{})}
	s.cfg.Sandbox = b

	result := make(chan error, 1)
	go func() {
		_, err := s.ReplaceChannelSession(ch.ID, "boxed", old.Session)
		result <- err
	}()
	select {
	case <-b.checking:
	case err := <-result:
		t.Fatalf("replacement did not reach preflight: %v", err)
	}
	task, err := s.Send(old.Session, "active work")
	tick(s)
	close(b.ready)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, errChannelSessionActive) {
		t.Fatalf("replacement error: %v", err)
	}
	if current := channelSession(t, s, ch.ID); current.ID != old.Session || h.gone[current.Terminal] {
		t.Fatalf("replacement stopped session: %+v", current)
	}
	if got := mustTask(t, s, task.ID); got.Session != old.Session || got.Status != TaskRunning {
		t.Fatalf("replacement changed active work: %+v", got)
	}
}

func TestChannelSessionReplacementLaunchFailure(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	ch, err := s.CreateChannel("work", t.TempDir(), "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.ReplaceChannelSession(ch.ID, "fake", "")
	if err != nil {
		t.Fatal(err)
	}
	h.set("sb-"+first.Session, "> ")
	tick(s)
	s.cfg.Sandbox.(*fakeSandbox).failPrep = true
	if _, err := s.ReplaceChannelSession(ch.ID, "boxed", first.Session); !errors.Is(err, errSandboxUnavailable) ||
		!strings.Contains(err.Error(), "previous session closed") {
		t.Fatalf("launch error: %v", err)
	}
	got, err := s.ChannelInfo(ch.ID, luiz)
	if err != nil || got.Session != "" || got.Agent != ch.Agent {
		t.Fatalf("failed launch changed channel: %+v, %v", got, err)
	}
}
