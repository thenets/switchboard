package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/agent"
	"switchboard/internal/auth"
)

// POST /tls/rotate (switchboard cert rotate, TN-494): the owner's CLI
// swaps the server's key; every other owner device is unpaired (it must
// scan a new code: its pin no longer matches anyway), the caller keeps its
// token, the running main session gets the new pin in its client file,
// and pairing hands out the new pin.
func TestRotateCertificate(t *testing.T) {
	h := newFakeHost()
	dir := t.TempDir()
	s := newTestServer(t, dir, h)
	store, _ := auth.Open(filepath.Join(dir, "auth.json"))
	s.cfg.Auth, s.cfg.Pin = store, "OLDPIN"
	rotations := 0
	s.cfg.RotateTLS = func() (string, error) { rotations++; return "NEWPIN", nil }
	def, err := agent.Parse([]byte(strings.Replace(testAgent, `name = "fake"`, "name = \"main\"\nstanding_instruction = false", 1) +
		"\n[container]\nimage = \"main-img\"\nrole = \"main\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Agents["main"] = def
	s.cfg.MainKeyFile = filepath.Join(dir, "key")
	os.WriteFile(s.cfg.MainKeyFile, []byte("k\n"), 0o600)
	if _, err := s.StartSession("main", "", "main", luiz); err != nil {
		t.Fatal(err)
	}
	clientFile := filepath.Join(s.cfg.Sandbox.(*fakeSandbox).last.Mounts[0].Host, "client.json")

	cli, _, _ := store.Issue("this Mac's CLI", auth.Owner)
	phone, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	api := s.Handler()
	call := func(tok, method, path string, body any) (int, map[string]any) {
		var b bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&b).Encode(body)
		}
		r := httptest.NewRequest(method, path, &b)
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}

	if code, _ := call(mainTok, "POST", "/tls/rotate", nil); code != http.StatusForbidden || rotations != 0 {
		t.Fatalf("the main role rotated: %d", code)
	}
	code, out := call(cli, "POST", "/tls/rotate", nil)
	if code != 200 || out["pin"] != "NEWPIN" || rotations != 1 {
		t.Fatalf("rotate: %d %v", code, out)
	}
	if n, _ := out["unpaired"].(float64); n != 1 {
		t.Errorf("unpaired %v, want 1 (the phone)", out["unpaired"])
	}
	if code, _ := call(phone, "GET", "/sessions", nil); code != http.StatusUnauthorized {
		t.Errorf("the phone's old token still works: %d", code)
	}
	if code, _ := call(cli, "GET", "/sessions", nil); code != 200 {
		t.Errorf("the caller lost its token: %d", code)
	}
	if code, _ := call(mainTok, "GET", "/sessions", nil); code != 200 {
		t.Errorf("a main-role token was revoked: %d", code)
	}
	if code, out := call(cli, "POST", "/pair", map[string]string{"name": "x"}); code != 200 || out["pin"] != "NEWPIN" {
		t.Errorf("pairing after the rotation: %d %v", code, out)
	}
	data, _ := os.ReadFile(clientFile)
	if !strings.Contains(string(data), `"pin":"NEWPIN"`) || !strings.Contains(string(data), `"token":"sbt_`) {
		t.Errorf("the main session's client file: %s", data)
	}

	// A server that cannot rotate says so.
	s.cfg.RotateTLS = nil
	if code, _ := call(cli, "POST", "/tls/rotate", nil); code < 400 {
		t.Errorf("rotated without a key to rotate: %d", code)
	}
}

// After a rotation every open connection is closed, so none goes on with
// the old key's session (an open event stream included): each client
// reconnects and meets the new key.
func TestConnsCloseAll(t *testing.T) {
	var conns Conns
	hs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })}
	conns.Track(hs)
	srv := httptest.NewUnstartedServer(hs.Handler)
	srv.Config = hs
	srv.Start()
	defer srv.Close()
	tr := &http.Transport{}
	hc := &http.Client{Transport: tr}
	get := func() error {
		resp, err := hc.Get(srv.URL)
		if err == nil {
			resp.Body.Close()
		}
		return err
	}
	if err := get(); err != nil {
		t.Fatal(err)
	}
	if n := conns.Len(); n != 1 {
		t.Fatalf("%d connections tracked, want 1", n)
	}
	conns.CloseAll()
	if n := conns.Len(); n != 0 {
		t.Fatalf("%d connections left", n)
	}
}
