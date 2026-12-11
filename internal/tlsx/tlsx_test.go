package tlsx

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPinnedClient(t *testing.T) {
	dir := t.TempDir()
	cert, pin, err := LoadOrCreate(dir, []string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "tls-key.pem")); fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode %v", fi.Mode().Perm())
	}
	// Same key on the next start, so the same pin.
	if _, pin2, _ := LoadOrCreate(dir, []string{"10.0.0.9"}); pin2 != pin {
		t.Fatal("pin changed between starts")
	}

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.TLS = ServerConfig(cert)
	srv.StartTLS()
	defer srv.Close()

	get := func(pin string) error {
		c := &http.Client{Transport: &http.Transport{TLSClientConfig: ClientConfig(pin)}}
		resp, err := c.Get(srv.URL)
		if err == nil {
			resp.Body.Close()
		}
		return err
	}
	if err := get(pin); err != nil {
		t.Fatalf("pinned key refused: %v", err)
	}
	_, otherPin, _ := LoadOrCreate(t.TempDir(), nil)
	if err := get(otherPin); err == nil {
		t.Fatal("a server with another key was trusted")
	}
}
