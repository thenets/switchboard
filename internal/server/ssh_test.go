package server

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/sshca"
)

func TestSSHOwnerBinding(t *testing.T) {
	dir := t.TempDir()
	s := newTestServer(t, dir, newFakeHost())
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	phone, d, err := store.Issue("phone", auth.Owner)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := store.Issue("other", auth.Owner)
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.SSH, err = sshca.Open(dir, time.Now, func(id string) bool {
		for _, dev := range store.Devices() {
			if dev.ID == id {
				return true
			}
		}
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	call := func(token, method, path string, in, out any, want int) {
		t.Helper()
		body, _ := json.Marshal(in)
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: status %d, want %d", path, w.Code, want)
		}
		if out != nil {
			if e := json.Unmarshal(w.Body.Bytes(), out); e != nil {
				t.Fatal(e)
			}
		}
	}
	var status sshca.Status
	call(other, "GET", "/ssh/status", nil, &status, 200)
	if status.Device != "" || !status.Needs {
		t.Fatal("unexpected enrollment")
	}
	signer, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	point, _ := signer.PublicKey.Bytes()
	var b sshca.Binding
	call(phone, "POST", "/ssh/enrollments", map[string]any{"device": "forged", "point": point}, &b, 200)
	if b.Device != d.ID {
		t.Fatal("wrong binding")
	}
	if err := sshca.Confirm(dir, d.ID, b.Fingerprint); err != nil {
		t.Fatal(err)
	}
	call(other, "GET", "/ssh/status", nil, &status, 200)
	if status.Server != b.Server || status.Fingerprint != b.Fingerprint {
		t.Fatal("missing status")
	}
	call(other, "POST", "/ssh/renewals", map[string]string{"device": d.ID}, nil, 400)
	var req sshca.Request
	call(phone, "POST", "/ssh/renewals", nil, &req, 200)
	if req.Serial != 1 || len(req.Public) != 32 || req.Server != b.Server {
		t.Fatal("bad request")
	}
	call(phone, "POST", "/ssh/renewals/"+req.ID, map[string]string{"certificate": "invalid"}, nil, 400)
	if err := store.Revoke(d.ID); err != nil {
		t.Fatal(err)
	}
	call(phone, "POST", "/ssh/renewals", nil, nil, 401)
	call(other, "POST", "/ssh/renewals", nil, nil, 400)
}
