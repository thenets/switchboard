package server

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"switchboard/internal/auth"
	"switchboard/internal/update"
)

// fakeUpdater records who asked for what.
type fakeUpdater struct {
	mu      sync.Mutex
	checks  int
	applies []auth.Caller
}

func (f *fakeUpdater) Status(owner bool) update.Status {
	st := update.Status{Policy: "notify", Channel: "stable",
		Available: &update.Available{Release: update.Release{Version: "0.2.0", Build: 170}}}
	if owner {
		st.Confirm = "u170-x"
	}
	return st
}

func (f *fakeUpdater) Check(context.Context) (update.Status, error) {
	f.mu.Lock()
	f.checks++
	f.mu.Unlock()
	return f.Status(true), nil
}

func (f *fakeUpdater) Apply(by auth.Caller, confirm string, appBuild int) (update.Status, error) {
	f.mu.Lock()
	f.applies = append(f.applies, by)
	f.mu.Unlock()
	return f.Status(true), nil
}

func (f *fakeUpdater) applied() []auth.Caller {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]auth.Caller(nil), f.applies...)
}

// Only the owner's device applies, through POST /update/apply. The main
// session may see that an update exists, without the confirm token, and
// can neither check nor apply.
func TestUpdateRoutesOwnerOnly(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	fake := &fakeUpdater{}
	s.cfg.Updater = fake
	a := newAPICaller(t, s)
	apply := map[string]any{"confirm": "u170-x", "app_build": 0}

	code, body := a.do(a.main, "GET", "/update", nil)
	if code != 200 || strings.Contains(body, "u170-x") {
		t.Fatalf("main GET /update: %d %s", code, body)
	}
	for _, c := range []struct {
		who, tok, method, path string
	}{
		{"main", a.main, "POST", "/update/apply"},
		{"main", a.main, "POST", "/update/check"},
		{"agent", a.agent, "POST", "/update/apply"},
		{"agent", a.agent, "GET", "/update"},
		{"nobody", "", "POST", "/update/apply"},
	} {
		if code, body := a.do(c.tok, c.method, c.path, apply); code != 403 && code != 401 {
			t.Errorf("%s %s %s: %d %s", c.who, c.method, c.path, code, body)
		}
	}
	if n := len(fake.applied()); n != 0 {
		t.Fatalf("applied %d times without the owner", n)
	}
	code, body = a.do(a.owner, "GET", "/update", nil)
	if code != 200 || !strings.Contains(body, "u170-x") {
		t.Fatalf("owner GET /update: %d %s", code, body)
	}
	if code, body := a.do(a.owner, "POST", "/update/apply", apply); code != 202 {
		t.Fatalf("owner apply: %d %s", code, body)
	}
	got := fake.applied()
	if len(got) != 1 || got[0].Role != auth.Owner || got[0].Device == "" {
		t.Fatalf("apply caller: %+v", got)
	}
	var st update.Status
	_, body = a.do(a.owner, "POST", "/update/check", nil)
	if err := json.Unmarshal([]byte(body), &st); err != nil || st.Available == nil {
		t.Fatalf("check: %s", body)
	}
}

// The main session's action requests have no update kind, however it is
// spelled, so neither a tap on a request card nor a spoken "allow" can
// apply an update.
func TestMainSessionCannotRequestAnUpdate(t *testing.T) {
	s, _, m, _ := withMain(t)
	fake := &fakeUpdater{}
	s.cfg.Updater = fake
	for k := range actionKinds {
		if strings.Contains(k, "update") || strings.Contains(k, "apply") {
			t.Fatalf("action kind %q", k)
		}
	}
	for _, kind := range []string{"update", "update.apply", "apply-update", "update-apply", "server.update", "update.server", "Update.Apply"} {
		if _, _, err := s.RequestAction(kind, "0.2.0", "a new release", mainCaller); err == nil {
			t.Fatalf("the main session filed %q", kind)
		}
	}
	// Something real waits; Luiz says "allow": it is approved, and no
	// update is applied. A longer sentence about updating is not an
	// approval at all.
	s.CreateChannel("old", t.TempDir(), "", "fake", luiz)
	if _, _, err := s.RequestAction(ActArchiveChannel, "old", "", mainCaller); err != nil {
		t.Fatal(err)
	}
	for _, said := range []string{"allow", "yes update the server now please", "allow update"} {
		if _, err := s.SendSpoken(m.ID, said); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(fake.applied()); n != 0 {
		t.Fatalf("a spoken approval applied an update (%d)", n)
	}
}

// Structurally: the one call of Updater.Apply in this package is the
// owner-only route's.
func TestOnlyTheRouteAppliesAnUpdate(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	var calls []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		af, err := parser.ParseFile(token.NewFileSet(), f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(af, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Apply" {
				return true
			}
			if x, ok := sel.X.(*ast.SelectorExpr); ok && x.Sel.Name == "Updater" {
				calls = append(calls, f)
			}
			return true
		})
		if strings.Contains(string(src), "Updater") && f != "update.go" && f != "server.go" {
			t.Errorf("%s mentions the Updater", f)
		}
	}
	if len(calls) != 1 || calls[0] != "update.go" {
		t.Fatalf("Updater.Apply called from %v", calls)
	}
}

// While sessions are busy (TN-493), apply answers 409 with the list and
// applies nothing; the owner's status lists them up front; an apply that
// says restart_anyway goes ahead. Idle, exited and lost sessions don't
// count.
func TestApplyWarnsAboutBusySessions(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	fake := &fakeUpdater{}
	s.cfg.Updater = fake
	a := newAPICaller(t, s)
	s.mu.Lock()
	s.reg.Sessions = append(s.reg.Sessions,
		&Session{ID: "s1", Name: "api", Agent: "claude", Status: SessBusy},
		&Session{ID: "s2", Agent: "opencode", Status: SessWaiting},
		&Session{ID: "s3", Agent: "claude", Status: SessIdle},
		&Session{ID: "s4", Agent: "claude", Status: SessExited},
		&Session{ID: "s5", Agent: "claude", Status: SessLost})
	s.mu.Unlock()

	var st update.Status
	_, body := a.do(a.owner, "GET", "/update", nil)
	if err := json.Unmarshal([]byte(body), &st); err != nil || len(st.BusySessions) != 2 ||
		st.BusySessions[0].ID != "s1" || st.BusySessions[0].Name != "api" || st.BusySessions[1].Status != SessWaiting {
		t.Fatalf("owner status: %s", body)
	}

	code, body := a.do(a.owner, "POST", "/update/apply", map[string]any{"confirm": "u170-x"})
	var refused struct {
		Error        string               `json:"error"`
		Code         string               `json:"code"`
		BusySessions []update.BusySession `json:"busy_sessions"`
	}
	json.Unmarshal([]byte(body), &refused)
	if code != 409 || refused.Code != "sessions_busy" || len(refused.BusySessions) != 2 || !strings.Contains(refused.Error, "api") {
		t.Fatalf("apply with busy sessions: %d %s", code, body)
	}
	if n := len(fake.applied()); n != 0 {
		t.Fatalf("applied with busy sessions and no restart_anyway (%d)", n)
	}
	if code, body := a.do(a.owner, "POST", "/update/apply", map[string]any{"confirm": "u170-x", "restart_anyway": true}); code != 202 {
		t.Fatalf("restart anyway: %d %s", code, body)
	}
	if n := len(fake.applied()); n != 1 {
		t.Fatalf("restart anyway applied %d times", n)
	}
	// Nothing busy: no list, no question.
	s.mu.Lock()
	for _, sess := range s.reg.Sessions {
		if sess.live() {
			sess.Status = SessIdle
		}
	}
	s.mu.Unlock()
	if code, body := a.do(a.owner, "POST", "/update/apply", map[string]any{"confirm": "u170-x"}); code != 202 {
		t.Fatalf("idle sessions: %d %s", code, body)
	}
}
