package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/agent"
	"switchboard/internal/auth"
	"switchboard/internal/host"
	"switchboard/internal/server"
)

// Replace only the terminal and container. Exercise both real JSONL files,
// including the relay's raw JSON IDs and the owner's HTTP answer route.
type offlineHost struct{ server.Host }

func (offlineHost) Start(string, string, map[string]string, []string, string) error { return nil }

type offlineSandbox struct{ server.Sandbox }

func (offlineSandbox) Prepare() error                     { return nil }
func (offlineSandbox) CheckImage(string) error            { return nil }
func (offlineSandbox) CheckProjectDir(string) error       { return nil }
func (offlineSandbox) CheckRoom() error                   { return nil }
func (offlineSandbox) HasRelay(string) bool               { return true }
func (offlineSandbox) Command(spec host.RunSpec) []string { return spec.Cmd }

func TestCodexParallelRoundTrip(t *testing.T) {
	def := &agent.Def{Name: "offline", Command: []string{"codex"}, Container: &agent.Container{Image: "offline"},
		Structured: &agent.Structured{Adapter: "codex", Command: []string{"sb-relay", "codex"}}}
	s, err := server.New(server.Config{StateDir: t.TempDir(), ConfigDir: t.TempDir(), Host: offlineHost{}, Sandbox: offlineSandbox{}, Agents: map[string]*agent.Def{"offline": def}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.StopVocab()
	w, err := s.StartSession("offline", t.TempDir(), "", auth.Caller{Role: auth.Owner})
	if err != nil {
		t.Fatal(err)
	}
	var input bytes.Buffer
	c := newCodexRelay(&relay{io: w.Outbox, dir: w.Dir}, &input)
	if err := c.receive([]byte(`{"id":"start","result":{"thread":{"id":"th"}}}`)); err != nil {
		t.Fatal(err)
	}
	ids := []string{"1", "2", `"a+b&c"`, "4", "5"}
	for i, id := range ids {
		if err := c.receive(fmt.Appendf(nil, `{"method":"item/commandExecution/requestApproval","id":%s,"params":{"threadId":"th","itemId":"c%d","command":"echo %d"}}`, id, i, i)); err != nil {
			t.Fatal(err)
		}
	}
	s.Pump()
	initial, _ := s.Session(w.ID)
	order := []int{2, 4, 1, 3, 0}
	for i, index := range order {
		got, err := s.Session(w.ID)
		if err != nil || len(got.Permissions) != len(ids)-i || got.Status != server.SessWaiting {
			t.Fatalf("step %d: %+v %v", i, got.Permissions, err)
		}
		path := "/sessions/" + w.ID + "/deny?request=" + url.QueryEscape(initial.Permissions[index].Request)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, nil))
		if rec.Code != 200 {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	data, err := os.ReadFile(filepath.Join(w.Outbox, "in.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for line := range bytes.Lines(data) {
		c.do(line)
	}
	dec := json.NewDecoder(&input)
	for _, index := range order {
		var reply struct {
			ID     json.RawMessage
			Result struct{ Decision string }
		}
		want, _ := json.Marshal(json.RawMessage(ids[index]))
		if err := dec.Decode(&reply); err != nil || !bytes.Equal(reply.ID, want) || reply.Result.Decision != "decline" {
			t.Fatal(reply, err)
		}
	}
	s.Pump()
	if got, _ := s.Session(w.ID); got.Status == server.SessWaiting || len(got.Permissions) != 0 || len(c.approvals) != 0 {
		t.Fatal("approval left waiting")
	}
}

type permissionTransport func(*http.Request) (*http.Response, error)

func (f permissionTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestHostOpenCodePermissions(t *testing.T) {
	t.Setenv("SWITCHBOARD_HOST_WORKER", "1")
	for _, strict := range []bool{false, true} {
		client := &http.Client{Transport: permissionTransport(func(req *http.Request) (*http.Response, error) {
			var body struct {
				Permissions []struct{ Action, Resource, Effect string }
			}
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			allows := map[string]bool{}
			for _, action := range []string{"shell", "bash"} {
				allows[action+":switchboard end_call t??????"] = true
				for _, op := range []string{"plan", "step", "notes", "history", "speak"} {
					allows[action+":switchboard "+op] = true
					allows[action+":switchboard "+op+" *"] = true
				}
			}
			asks := map[string]bool{}
			for _, rule := range body.Permissions {
				if rule.Effect == "allow" {
					key := rule.Action + ":" + rule.Resource
					if !allows[key] {
						t.Fatalf("unexpected allow: %s", key)
					}
					delete(allows, key)
				}
				if rule.Effect == "ask" {
					asks[rule.Action+":"+rule.Resource] = true
				}
			}
			if len(allows) > 0 {
				t.Fatalf("missing allows: %v", allows)
			}
			if !asks["shell:rm *"] || !asks["external_directory:*"] || asks["shell:*"] != strict || asks["edit:*"] != strict || asks["webfetch:*"] != strict {
				t.Fatalf("strict=%v, rules=%v", strict, asks)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":{"id":"worker"}}`))}, nil
		})}
		r := relay{client: client, base: "http://offline", dir: "/work"}
		var actions []string
		if strict {
			actions = []string{"bash", "edit", "webfetch"}
		}
		if err := r.createSession(actions); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOpenCodeResume(t *testing.T) {
	checked := false
	client := &http.Client{Transport: permissionTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.URL.Path != "/api/session/ses_previous/message" {
			t.Fatalf("unexpected %s %s", req.Method, req.URL.Path)
		}
		checked = true
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("[]"))}, nil
	})}
	r := relay{client: client, base: "http://example.com", session: "ses_previous"}
	if err := r.createSession(nil); err != nil || !checked || r.session != "ses_previous" {
		t.Fatalf("resume: %v", err)
	}
}
