package server

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/machines"
	"switchboard/internal/sshca"
)

func TestEnrollmentCard(t *testing.T) {
	dir := t.TempDir()
	s := newTestServer(t, dir, newFakeHost())
	now := time.Unix(1800000000, 0).UTC()
	a, _ := auth.Open(filepath.Join(dir, "auth.json"))
	s.cfg.Auth = a
	phone, d, _ := a.Issue("phone", auth.Owner)
	other, _, _ := a.Issue("other", auth.Owner)
	main, _, _ := a.Issue("main", auth.Main)
	ca, err := sshca.Open(dir, func() time.Time { return now }, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.SSH = ca
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	point, _ := key.PublicKey.Bytes()
	binding, err := ca.Propose(d.ID, point)
	if err != nil {
		t.Fatal(err)
	}
	if err = sshca.Confirm(dir, d.ID, binding.Fingerprint); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	for name, body := range map[string]string{"ssh-keyscan": "echo '192.0.2.2 ssh-ed25519 YWJj'", "ssh-keygen": "echo 'ssh-ed25519 YWJj'", "ssh": "echo login >> " + filepath.Join(dir, "login")} {
		if err = os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	cfg := machines.Config{SetupKey: filepath.Join(bin, "setup"), StateDir: dir, Credentials: ca}
	mgr, err := machines.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Machines = Hub(mgr)
	h := s.Handler()
	call := func(token, path, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest("POST", path, bytes.NewBufferString(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %s", path, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	body := `{"kind":"machine.enroll","target":"lab","machine":{"name":"lab","host":"192.0.2.2","user":"dev","roots":["~/work"]}}`
	call(phone, "/requests", body, 400)
	call(main, "/requests", strings.Replace(body, `"user"`, `"key":"/bad","user"`, 1), 400)
	for _, answer := range []string{"deny", "approve"} {
		var filed struct {
			Request ActionRequest
			Filed   bool
		}
		json.Unmarshal([]byte(call(main, "/requests", body, 200)), &filed)
		if !filed.Filed || !strings.Contains(filed.Request.Detail, binding.Fingerprint) || !strings.Contains(filed.Request.Detail, "cert-authority,restrict") {
			t.Fatal("incomplete card")
		}
		call(main, "/requests", body, 200)
		if len(s.Requests()) != 1 {
			t.Fatal("duplicate")
		}
		id := filed.Request.ID
		if _, err = s.AnswerAction(id, true, true); err == nil {
			t.Fatal("voice approved")
		}
		if _, err = s.AnswerAction(id, true, false); err == nil {
			t.Fatal("CLI approved")
		}
		path := "/requests/" + id + "/"
		call(main, path+"approve", "", 403)
		call(other, path+"approve", "", 400)
		call(phone, path+answer, "", 200)
		call(phone, path+"approve", "", 404)
		if len(s.Requests()) != 0 {
			t.Fatal("card still pending")
		}
	}
	if len(s.reg.Enrollments) != 1 {
		t.Fatal("approved enrollment did not wait")
	}
	now = now.Add(10*time.Minute - time.Second)
	s.enrollmentsLocked()
	if len(s.reg.Enrollments) != 1 {
		t.Fatal("early timeout")
	}
	now = now.Add(time.Second)
	s.enrollmentsLocked()
	if len(s.reg.Enrollments) != 0 {
		t.Fatal("late timeout")
	}
	if mgr.Known("lab") {
		t.Fatal("early commit")
	}
	if _, err = os.Stat(filepath.Join(dir, "login")); !os.IsNotExist(err) {
		t.Fatal("early login")
	}
}
