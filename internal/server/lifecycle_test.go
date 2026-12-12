package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/auth"
)

// authedServer is a test server that checks tokens, with one token of
// each role.
func authedServer(t *testing.T) (s *Server, tokens map[string]string) {
	t.Helper()
	dir := t.TempDir()
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	def, err := agent.Parse([]byte(testAgent))
	if err != nil {
		t.Fatal(err)
	}
	s, err = New(Config{StateDir: filepath.Join(dir, "state"), URL: "http://x", Exe: "/opt/sb/switchboard",
		Agents: map[string]*agent.Def{"fake": def}, Host: newFakeHost(), AllowHost: true, Auth: store,
		IdleGrace: time.Millisecond, PasteDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	tokens = map[string]string{"agent": store.AgentToken("s1")}
	for _, role := range []auth.Role{auth.Owner, auth.Main} {
		tok, _, err := store.Issue(string(role)+" device", role)
		if err != nil {
			t.Fatal(err)
		}
		tokens[string(role)] = tok
	}
	return s, tokens
}

func get(t *testing.T, h http.Handler, path, remote, token string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("GET", path, nil)
	r.RemoteAddr = remote
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const (
	loopback = "127.0.0.1:50000"
	lan      = "192.168.50.20:50000"
)

func TestVersionRoute(t *testing.T) {
	s, tokens := authedServer(t)
	h := s.Handler()
	for _, role := range []string{"owner", "main", "agent"} {
		w := get(t, h, "/version", lan, tokens[role])
		if w.Code != http.StatusOK {
			t.Fatalf("%s: GET /version %d %s", role, w.Code, w.Body)
		}
		var v map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"version", "build", "commit", "go", "started", "uptime_s", "api",
			"node_proto", "min_node_proto", "relay_proto", "registry_schema", "channel", "update"} {
			if _, ok := v[k]; !ok {
				t.Errorf("%s: /version has no %q: %s", role, k, w.Body)
			}
		}
		if v["api"] != 1.0 || v["registry_schema"] != float64(RegistrySchema) || v["version"] != "dev" ||
			v["channel"] != "" || v["update"] != nil {
			t.Errorf("%s: /version %s", role, w.Body)
		}
	}
	// No token is no answer, even from loopback.
	for _, remote := range []string{loopback, lan} {
		if w := get(t, h, "/version", remote, ""); w.Code != http.StatusUnauthorized {
			t.Errorf("no token from %s: %d, want 401", remote, w.Code)
		}
	}
	if w := get(t, h, "/version", lan, "sbt_wrong"); w.Code != http.StatusUnauthorized {
		t.Errorf("a wrong token: %d, want 401", w.Code)
	}
}

func checkOf(h Health, name string) (Check, bool) {
	for _, c := range h.Checks {
		if c.Name == name {
			return c, true
		}
	}
	return Check{}, false
}

func decodeHealth(t *testing.T, w *httptest.ResponseRecorder) Health {
	t.Helper()
	var h Health
	if err := json.Unmarshal(w.Body.Bytes(), &h); err != nil {
		t.Fatalf("health body %q: %v", w.Body, err)
	}
	return h
}

func TestHealthOKAndStaleTick(t *testing.T) {
	s, tokens := authedServer(t)
	h := s.Handler()

	// Before the watcher loop ever ran: not ok.
	w := get(t, h, "/health", loopback, "")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("health before any tick: %d %s", w.Code, w.Body)
	}
	if c, _ := checkOf(decodeHealth(t, w), "tick"); c.OK {
		t.Fatalf("tick check passed with no tick: %+v", c)
	}

	s.tickedNow()
	w = get(t, h, "/health", loopback, "")
	if w.Code != http.StatusOK {
		t.Fatalf("health after a tick: %d %s", w.Code, w.Body)
	}
	hh := decodeHealth(t, w)
	if !hh.OK || hh.Version == "" {
		t.Fatalf("health %+v", hh)
	}
	for _, name := range []string{"serving", "registry", "tick", "goroutines", "fds", "disk"} {
		if c, ok := checkOf(hh, name); !ok || !c.OK {
			t.Errorf("check %s: %+v (present %v)", name, c, ok)
		}
	}
	if _, ok := checkOf(hh, "docker"); ok {
		t.Errorf("a docker check with no sandbox")
	}

	// Not from loopback: a token of any role, else 401.
	if w := get(t, h, "/health", lan, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("health from the LAN without a token: %d", w.Code)
	}
	for role, tok := range tokens {
		if w := get(t, h, "/health", lan, tok); w.Code != http.StatusOK {
			t.Errorf("health from the LAN as %s: %d %s", role, w.Code, w.Body)
		}
	}

	// A stale tick: 503, and the tick check says why.
	s.life.lastTick.Store(time.Now().Add(-TickMaxAge - time.Second).UnixNano())
	w = get(t, h, "/health", loopback, "")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("health with a stale tick: %d %s", w.Code, w.Body)
	}
	hh = decodeHealth(t, w)
	if c, _ := checkOf(hh, "tick"); hh.OK || c.OK || !strings.Contains(c.Detail, "ago") {
		t.Fatalf("stale tick: %+v", hh)
	}

	// The caller's own check counts too.
	s.tickedNow()
	s.AddCheck(func() Check { return Check{Name: "listeners", Detail: "not serving: 127.0.0.1:1"} })
	if w := get(t, h, "/health", loopback, ""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("health with a listener down: %d %s", w.Code, w.Body)
	}
}

// pingHost is a fakeHost with a tmux check that answers err.
type pingHost struct {
	*fakeHost
	err error
}

func (p pingHost) Ping(time.Duration) (int, error) { return 3, p.err }

// pingSandbox is a fakeSandbox with a docker check that answers err.
type pingSandbox struct {
	*fakeSandbox
	err error
}

func (p pingSandbox) Ping(time.Duration) (string, error) { return "29.1", p.err }

func TestHealthProbes(t *testing.T) {
	for _, tc := range []struct {
		name               string
		tmuxErr, dockerErr error
		failing            string
	}{
		{name: "both well"},
		{name: "tmux hung", tmuxErr: errors.New("tmux did not answer in 5s"), failing: "tmux"},
		{name: "docker down", dockerErr: errors.New("docker version: exit status 1"), failing: "docker"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			def, _ := agent.Parse([]byte(testAgent))
			s, err := New(Config{StateDir: t.TempDir(), URL: "http://x", Agents: map[string]*agent.Def{"fake": def},
				Host: pingHost{newFakeHost(), tc.tmuxErr}, Sandbox: pingSandbox{&fakeSandbox{}, tc.dockerErr}})
			if err != nil {
				t.Fatal(err)
			}
			s.tickedNow()
			if c, _ := checkOf(s.Health(), "tmux"); c.OK || c.Detail != "not checked yet" {
				t.Fatalf("tmux before a probe: %+v", c)
			}
			s.probeOnce()
			deadline := time.Now().Add(2 * time.Second)
			for {
				s.life.mu.Lock()
				done := len(s.life.probes) == 2
				s.life.mu.Unlock()
				if done || time.Now().After(deadline) {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			hh := s.Health()
			for _, name := range []string{"tmux", "docker"} {
				c, ok := checkOf(hh, name)
				if !ok || c.OK != (name != tc.failing) {
					t.Errorf("%s: %+v", name, c)
				}
			}
			if hh.OK != (tc.failing == "") {
				t.Errorf("overall ok %v", hh.OK)
			}
			// A probe that stopped answering goes stale.
			s.life.mu.Lock()
			p := s.life.probes["tmux"]
			p.at = time.Now().Add(-probeStale - time.Second)
			s.life.probes["tmux"] = p
			s.life.mu.Unlock()
			if c, _ := checkOf(s.Health(), "tmux"); c.OK || !strings.Contains(c.Detail, "no answer for") {
				t.Errorf("stale tmux probe: %+v", c)
			}
		})
	}
}

// slowPasteHost holds a paste until released: a message mid-delivery.
type slowPasteHost struct {
	*fakeHost
	entered chan string
	release chan struct{}
}

func (h *slowPasteHost) Paste(name, text string) error {
	h.entered <- text
	<-h.release
	return h.fakeHost.Paste(name, text)
}

// sseClient reads an SSE stream's data lines until it ends.
func sseClient(t *testing.T, url string) (lines <-chan string, ended <-chan struct{}) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("GET %s: %s", url, resp.Status)
	}
	out, end := make(chan string, 100), make(chan struct{})
	go func() {
		defer close(end)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if l, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				out <- l
			}
		}
	}()
	return out, end
}

func TestGracefulShutdown(t *testing.T) {
	dir := t.TempDir()
	h := &slowPasteHost{fakeHost: newFakeHost(), entered: make(chan string, 1), release: make(chan struct{})}
	def, _ := agent.Parse([]byte(testAgent))
	s, err := New(Config{StateDir: dir, URL: "http://x", Exe: "/opt/sb/switchboard",
		Agents: map[string]*agent.Def{"fake": def}, Host: h, AllowHost: true,
		Poll: 10 * time.Millisecond, IdleGrace: time.Millisecond, PasteDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	sess, err := s.StartSession("fake", t.TempDir(), "demo", luiz)
	if err != nil {
		t.Fatal(err)
	}
	h.set(sess.Terminal, "> ")

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: s.Handler()}
	go hs.Serve(ln)
	base := "http://" + ln.Addr().String()
	all, allEnd := sseClient(t, base+"/events")
	other, otherEnd := sseClient(t, base+"/events?session=nobody") // filtered: still told

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() { defer close(runDone); s.Run(ctx) }()

	task, err := s.Send("demo", "hello")
	if err != nil {
		t.Fatal(err)
	}
	select { // the dispatcher is now typing it
	case <-h.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the message was never pasted")
	}

	// SIGTERM, as serve does it: the loop's context ends, then Shutdown.
	cancel()
	_ = os.Remove(filepath.Join(dir, "registry.json")) // the final save must write it again
	sctx, scancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer scancel()
	done := make(chan error, 1)
	go func() { done <- s.Shutdown(sctx, []*http.Server{hs}, runDone) }()

	// Every SSE client gets server.restarting, then its stream ends.
	for name, c := range map[string]struct {
		lines <-chan string
		end   <-chan struct{}
	}{"all": {all, allEnd}, "filtered": {other, otherEnd}} {
		got := false
		timeout := time.After(3 * time.Second)
	read:
		for {
			select {
			case l := <-c.lines:
				var e Event
				_ = json.Unmarshal([]byte(l), &e)
				if e.Type == EventRestarting {
					got = e.Seq > 0
				}
			case <-c.end:
				// Lines read before the end may still be queued.
				for len(c.lines) > 0 {
					var e Event
					_ = json.Unmarshal([]byte(<-c.lines), &e)
					if e.Type == EventRestarting {
						got = e.Seq > 0
					}
				}
				break read
			case <-timeout:
				t.Fatalf("%s: the SSE stream did not end", name)
			}
		}
		if !got {
			t.Errorf("%s: no server.restarting event before the stream ended", name)
		}
	}
	if c, _ := checkOf(s.Health(), "serving"); c.OK || c.Detail != "shutting down" {
		t.Errorf("health while shutting down: %+v", c)
	}

	// The message being typed holds the stop until it is typed whole.
	select {
	case err := <-done:
		t.Fatalf("Shutdown returned (%v) with a paste in flight", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(h.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Shutdown did not return")
	}
	h.mu.Lock()
	pasted, keys := h.pasted, h.keys
	h.mu.Unlock()
	if len(pasted) != 1 || !strings.HasSuffix(pasted[0], "hello") || len(keys) == 0 || strings.Join(keys[len(keys)-1], ",") != "Enter" {
		t.Fatalf("the delivery was cut: pasted %q, keys %v", pasted, keys)
	}

	// The final save: registry.json is back, with the task delivered.
	data, err := os.ReadFile(filepath.Join(dir, "registry.json"))
	if err != nil {
		t.Fatalf("no final save: %v", err)
	}
	if !strings.Contains(string(data), task.ID) {
		t.Fatalf("registry.json lacks the task: %s", data)
	}
	if tk, _ := s.Task(task.ID); tk.Status != TaskRunning {
		t.Fatalf("task %s, want running", tk.Status)
	}
	// The session was left alone, and nothing is listening any more.
	h.mu.Lock()
	gone := h.gone[sess.Terminal]
	h.mu.Unlock()
	if gone {
		t.Fatal("shutdown killed the session's terminal")
	}
	if _, err := http.Get(base + "/sessions"); err == nil {
		t.Fatal("still serving after Shutdown")
	}
	// The event is in the log, for clients that catch up later.
	evs, _ := os.ReadFile(filepath.Join(dir, "events.jsonl"))
	if !strings.Contains(string(evs), EventRestarting) {
		t.Fatal("server.restarting not in events.jsonl")
	}
}

// A second BeginShutdown, or a client connecting while it stops, gets
// the event at once and no hang.
func TestBeginShutdownTwiceAndLateClient(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	s.BeginShutdown()
	s.BeginShutdown()
	lines, end := sseClient(t, ts.URL+"/events")
	select {
	case <-end:
	case <-time.After(3 * time.Second):
		t.Fatal("a late SSE client was not let go")
	}
	n := 0
	for len(lines) > 0 {
		if strings.Contains(<-lines, EventRestarting) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("late client got %d restart events, want 1", n)
	}
}
