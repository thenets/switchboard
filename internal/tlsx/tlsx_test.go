package tlsx

import (
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func pinOf(t *testing.T, c *tls.Certificate) string {
	t.Helper()
	x, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	p, err := Pin(x.PublicKey.(*ecdsa.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Rotating makes a new key, serves it at once, and keeps it for the next
// start; the old key is gone from disk (TN-494).
func TestRotateServesANewKey(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir, []string{"192.168.50.16"})
	if err != nil {
		t.Fatal(err)
	}
	old := s.Pin()
	cfg := s.Config()
	c, err := cfg.GetCertificate(&tls.ClientHelloInfo{})
	if err != nil || pinOf(t, c) != old {
		t.Fatalf("served %v before the rotation", err)
	}
	oldKey, _ := os.ReadFile(filepath.Join(dir, "tls-key.pem"))

	pin, err := s.Rotate()
	if err != nil {
		t.Fatal(err)
	}
	if pin == old || s.Pin() != pin {
		t.Fatalf("pin %s after rotating from %s (Pin %s)", pin, old, s.Pin())
	}
	c, err = cfg.GetCertificate(&tls.ClientHelloInfo{})
	if err != nil || pinOf(t, c) != pin {
		t.Fatal("the same config does not serve the new key")
	}
	newKey, _ := os.ReadFile(filepath.Join(dir, "tls-key.pem"))
	if string(newKey) == string(oldKey) {
		t.Fatal("the key file was not replaced")
	}
	if st, _ := os.Stat(filepath.Join(dir, "tls-key.pem")); st.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode %v", st.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("left behind: %v", entries)
	}
	// The next start serves the new key.
	_, again, err := LoadOrCreate(dir, nil)
	if err != nil || again != pin {
		t.Fatalf("after a restart: %s, %v; want %s", again, err, pin)
	}
}

func TestNoRedirect(t *testing.T) {
	for _, target := range []string{"http://example.invalid", "https://other.invalid"} {
		req, _ := http.NewRequest("GET", target, nil)
		if NoRedirect(req, nil) != http.ErrUseLastResponse {
			t.Errorf("followed %s", target)
		}
	}
}
