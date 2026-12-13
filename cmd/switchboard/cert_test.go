package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/client"
	"switchboard/internal/tlsx"
)

// switchboard cert rotate asks first, says plainly that paired devices
// must pair again, and keeps this CLI working with the new pin.
func TestCertRotate(t *testing.T) {
	cert, pin, err := tlsx.LoadOrCreate(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/tls/rotate" || r.Header.Get("Authorization") != "Bearer sbt_cli" {
			http.Error(w, "no", 400)
			return
		}
		calls++
		w.Write([]byte(`{"pin":"NEWPINNEWPIN0123","unpaired":2,"main_sessions":1}`))
	}))
	srv.TLS = tlsx.ServerConfig(cert)
	srv.StartTLS()
	defer srv.Close()
	cfg := filepath.Join(t.TempDir(), "client.json")
	creds := client.Credentials{URL: srv.URL, Pin: pin, Token: "sbt_cli"}
	if err := client.SaveCredentials(cfg, creds); err != nil {
		t.Fatal(err)
	}
	c, err := client.New(creds)
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := certRotate(c, cfg, strings.NewReader("n\n"), &out, false); err == nil || calls != 0 {
		t.Fatalf("rotated without a yes: %v, %d calls", err, calls)
	}
	if !strings.Contains(out.String(), "pair again") {
		t.Errorf("the question does not say devices must pair again:\n%s", out.String())
	}
	out.Reset()
	if err := certRotate(c, cfg, strings.NewReader("y\n"), &out, false); err != nil || calls != 1 {
		t.Fatalf("rotate: %v, %d calls", err, calls)
	}
	for _, want := range []string{"NEWPINNEWPIN", "2 device(s)", "pair again", "switchboard pair"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if got, _ := client.LoadCredentials(cfg); got.Pin != "NEWPINNEWPIN0123" || got.Token != "sbt_cli" {
		t.Errorf("the CLI's credentials: %+v", got)
	}
}
