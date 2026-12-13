package client

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/tlsx"
)

// After a key rotation the CLI keeps its URL and token and takes the new
// pin; the environment's overrides are never written into the file.
func TestSetPin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.json")
	if err := SaveCredentials(path, Credentials{URL: "https://127.0.0.1:7317", Pin: "OLD", Token: "sbt_file"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SWITCHBOARD_TOKEN", "sbt_from_env")
	if err := SetPin(path, "NEW"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SWITCHBOARD_TOKEN", "")
	os.Unsetenv("SWITCHBOARD_TOKEN")
	c, err := LoadCredentials(path)
	if err != nil {
		t.Fatal(err)
	}
	if c != (Credentials{URL: "https://127.0.0.1:7317", Pin: "NEW", Token: "sbt_file"}) {
		t.Fatalf("after SetPin: %+v", c)
	}
	if err := SetPin(filepath.Join(t.TempDir(), "none.json"), "NEW"); err == nil {
		t.Fatal("SetPin made a credentials file from nothing")
	}
}

// A server with another key (rotated, or not ours) is not "unreachable":
// the error says to pair again.
func TestKeyMismatchSaysPairAgain(t *testing.T) {
	cert, _, err := tlsx.LoadOrCreate(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, otherPin, _ := tlsx.LoadOrCreate(t.TempDir(), nil)
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.TLS = tlsx.ServerConfig(cert)
	srv.StartTLS()
	defer srv.Close()
	c, err := New(Credentials{URL: srv.URL, Pin: otherPin, Token: "t"})
	if err != nil {
		t.Fatal(err)
	}
	err = c.Do("GET", "/health", nil, nil)
	var km *tlsx.KeyMismatch
	if err == nil || strings.Contains(err.Error(), "not reachable") || !strings.Contains(err.Error(), "pair again") || !errors.As(err, &km) {
		t.Fatalf("got %v", err)
	}
}
