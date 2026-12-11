package auth

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

func req(tok string) *http.Request {
	r, _ := http.NewRequest("GET", "/", nil)
	if tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	return r
}

func TestTokensCodesAndRevoke(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(req("")); err == nil {
		t.Fatal("no token was accepted")
	}
	if _, err := s.Authenticate(req("sbt_made_up")); err == nil {
		t.Fatal("unknown token was accepted")
	}

	code, _, err := s.NewCode("iPhone", Owner, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	tok, dev, err := s.Claim(code[:4]+"-"+code[4:], "") // dashes are fine
	if err != nil {
		t.Fatal(err)
	}
	if dev.Name != "iPhone" || dev.Role != Owner || dev.Hash != "" {
		t.Fatalf("device %+v", dev)
	}
	if _, _, err := s.Claim(code, ""); err == nil {
		t.Fatal("a code worked twice")
	}

	// Reopened from disk, the token still works; only its hash was stored.
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s2.Authenticate(req(tok))
	if err != nil || c.Role != Owner || c.Device != dev.ID {
		t.Fatalf("caller %+v, %v", c, err)
	}
	if err := s2.Revoke(dev.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.Authenticate(req(tok)); err == nil {
		t.Fatal("revoked token still works")
	}
}

func TestCodesExpireAndGuessingLocksOut(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	s.now = func() time.Time { return now }
	old, _, _ := s.NewCode("a", Owner, time.Minute)
	now = now.Add(2 * time.Minute)
	if _, _, err := s.Claim(old, ""); err == nil {
		t.Fatal("expired code worked")
	}

	good, _, _ := s.NewCode("b", Main, time.Hour)
	for range maxMisses {
		_, _, _ = s.Claim("WRONGWRO", "")
	}
	if _, _, err := s.Claim(good, ""); err == nil {
		t.Fatal("claims were not locked after repeated misses")
	}
	now = now.Add(2 * lockout)
	if _, _, err := s.Claim(good, ""); err == nil {
		t.Fatal("the lockout did not void the open codes")
	}
	fresh, _, _ := s.NewCode("c", Main, time.Hour)
	if _, d, err := s.Claim(fresh, "main session"); err != nil || d.Role != Main || d.Name != "main session" {
		t.Fatalf("device %+v, %v", d, err)
	}
}

func TestAgentTokenIsScopedToItsSession(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(filepath.Join(dir, "auth.json"))
	c, err := s.Authenticate(req(s.AgentToken("s1")))
	if err != nil || c.Role != Agent || c.Session != "s1" {
		t.Fatalf("caller %+v, %v", c, err)
	}
	other, _ := Open(filepath.Join(t.TempDir(), "auth.json")) // another secret
	if _, err := s.Authenticate(req(other.AgentToken("s1"))); err == nil {
		t.Fatal("agent token from another server accepted")
	}
	forged := "sba_s2." + s.AgentToken("s1")[len("sba_s1."):]
	if _, err := s.Authenticate(req(forged)); err == nil {
		t.Fatal("agent token moved to another session was accepted")
	}
	if _, _, err := s.Issue("x", Agent); err == nil {
		t.Fatal("issued a device with the agent role")
	}
}
