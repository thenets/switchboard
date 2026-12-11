package server

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"switchboard/internal/auth"
)

func TestAPIRights(t *testing.T) {
	h := newFakeHost()
	dir := t.TempDir()
	s := newTestServer(t, dir, h)
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	sess, err := s.StartSession("fake", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	agentTok := store.AgentToken(sess.ID)
	otherAgent := store.AgentToken("s999999")
	api := s.Handler()

	call := func(tok, method, path string, body any) int {
		var b bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&b).Encode(body)
		}
		r := httptest.NewRequest(method, path, &b)
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w.Code
	}
	speak := map[string]string{"session": sess.ID, "text": "hi"}
	for _, c := range []struct {
		who, tok, method, path string
		body                   any
		want                   int
	}{
		{"nobody", "", "GET", "/sessions", nil, 401},
		{"bad token", "sbt_nope", "GET", "/sessions", nil, 401},
		{"owner", ownerTok, "GET", "/sessions", nil, 200},
		{"main", mainTok, "GET", "/sessions", nil, 200},
		{"agent", agentTok, "GET", "/sessions", nil, 403},
		{"main", mainTok, "POST", "/sessions/" + sess.ID + "/approve", nil, 403},
		{"main", mainTok, "POST", "/sessions/" + sess.ID + "/deny", nil, 403},
		{"main", mainTok, "DELETE", "/sessions/" + sess.ID, nil, 403},
		{"main", mainTok, "GET", "/sessions/" + sess.ID + "/attach", nil, 403},
		{"main", mainTok, "POST", "/pair", map[string]string{"name": "x"}, 403},
		{"main", mainTok, "GET", "/devices", nil, 403},
		{"main", mainTok, "POST", "/speak", speak, 403},
		{"other agent", otherAgent, "POST", "/speak", speak, 403},
		{"its agent", agentTok, "POST", "/speak", speak, 200},
		{"owner", ownerTok, "POST", "/pair", map[string]string{"name": "x"}, 200},
		{"nobody", "", "POST", "/pair/claim", map[string]string{"code": "WRONGWRO"}, 403},
	} {
		if got := call(c.tok, c.method, c.path, c.body); got != c.want {
			t.Errorf("%s %s %s: got %d, want %d", c.who, c.method, c.path, got, c.want)
		}
	}

	// Pairing end to end: an owner makes a code, nobody-yet claims it.
	code, _, _ := store.NewCode("phone", auth.Owner, time.Minute)
	r := httptest.NewRequest("POST", "/pair/claim", bytes.NewBufferString(`{"code":"`+code+`"}`))
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	var out struct{ Token string }
	_ = json.NewDecoder(w.Body).Decode(&out)
	if w.Code != 200 || call(out.Token, "GET", "/sessions", nil) != 200 {
		t.Fatalf("claim: %d %q", w.Code, out.Token)
	}
}
