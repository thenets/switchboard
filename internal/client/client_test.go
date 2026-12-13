package client

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func pinnedServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	cert, pin, err := tlsx.LoadOrCreate(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ok":true}`))
	}))
	srv.TLS = tlsx.ServerConfig(cert)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, pin
}

// A pairing link names every address of the server (TN-472): the client
// tries them all at once and takes the first that answers with the pinned
// key; one that is down, or another machine's, is passed over.
func TestPickTakesTheAddressThatAnswersWithThePin(t *testing.T) {
	ours, pin := pinnedServer(t)
	other, _ := pinnedServer(t) // answers, but with another key
	dead := "https://127.0.0.1:9"
	got, err := Pick([]string{dead, other.URL, ours.URL}, pin, 5*time.Second)
	if err != nil || got != ours.URL {
		t.Fatalf("Pick = %q, %v; want %q", got, err, ours.URL)
	}
	if _, err := Pick([]string{dead}, pin, 2*time.Second); err == nil || !strings.Contains(err.Error(), "not reachable") {
		t.Fatalf("all down: %v", err)
	}
	var km *tlsx.KeyMismatch
	if _, err := Pick([]string{dead, other.URL}, pin, 2*time.Second); !errors.As(err, &km) {
		t.Fatalf("only another key answered: %v, want a key mismatch", err)
	}
	if _, err := Pick(nil, pin, time.Second); err == nil {
		t.Fatal("no addresses: no error")
	}
}

func TestPinnedClientsRejectRedirects(t *testing.T) {
	c, err := New(Credentials{URL: "https://example.invalid", Pin: "test"})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []*http.Client{c.HTTP, c.eventHTTP()} {
		req, _ := http.NewRequest("GET", "http://example.invalid", nil)
		if h.CheckRedirect == nil || h.CheckRedirect(req, nil) == nil {
			t.Error("client allows HTTP redirect")
		}
	}
}
