// Package tlsx gives the server its own TLS key, and clients a way to trust
// exactly that key.
//
// There is no CA. The server keeps one P-256 key in its state directory and
// makes a fresh self-signed certificate for it on every start (so the
// certificate names whatever addresses it listens on today). Clients pin the
// key itself: the pin is the SHA-256 of the key's uncompressed point
// (0x04 || X || Y), base64url without padding. That is the same bytes iOS
// gives for the key (SecKeyCopyExternalRepresentation), so both sides compute
// it the same way, and a new certificate for the same key keeps every pairing.
package tlsx

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// keyFile is the server's key, in its state directory.
const keyFile = "tls-key.pem"

// LoadOrCreate returns a certificate for the key in dir/tls-key.pem
// (creating the key the first time) and the key's pin.
func LoadOrCreate(dir string, hosts []string) (tls.Certificate, string, error) {
	keyPath := filepath.Join(dir, keyFile)
	key, err := loadKey(keyPath)
	if errors.Is(err, os.ErrNotExist) {
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err == nil {
			err = saveKey(keyPath, key)
		}
	}
	if err != nil {
		return tls.Certificate{}, "", fmt.Errorf("tls key %s: %w", keyPath, err)
	}
	return certFor(key, hosts)
}

// Served is the server's key and certificate, which Rotate replaces
// while the server runs: Config serves whichever is current.
type Served struct {
	dir   string
	hosts []string

	mu   sync.RWMutex
	cert tls.Certificate
	pin  string
}

// Load is LoadOrCreate, kept for Rotate.
func Load(dir string, hosts []string) (*Served, error) {
	cert, pin, err := LoadOrCreate(dir, hosts)
	if err != nil {
		return nil, err
	}
	return &Served{dir: dir, hosts: hosts, cert: cert, pin: pin}, nil
}

// Pin is the current key's pin.
func (s *Served) Pin() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.pin
}

// Config serves the current certificate (ServerConfig's settings): a
// rotation applies to every new connection at once.
func (s *Served) Config() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			s.mu.RLock()
			defer s.mu.RUnlock()
			c := s.cert
			return &c, nil
		},
	}
}

// Rotate makes a new key, replaces the one on disk (the old one is not
// kept: a rotation is for a key that may have leaked), serves it from
// now on, and returns its pin. Every client pinned to the old key must
// pair again.
func (s *Served) Rotate() (string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	cert, pin, err := certFor(key, s.hosts)
	if err != nil {
		return "", err
	}
	path := filepath.Join(s.dir, keyFile)
	tmp := path + ".new"
	_ = os.Remove(tmp)
	if err := saveKey(tmp, key); err != nil {
		return "", fmt.Errorf("tls key %s: %w", tmp, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("tls key %s: %w", path, err)
	}
	s.cert, s.pin = cert, pin
	return pin, nil
}

// certFor makes a fresh self-signed certificate for key, naming hosts.
func certFor(key *ecdsa.PrivateKey, hosts []string) (tls.Certificate, string, error) {
	pin, err := Pin(&key.PublicKey)
	if err != nil {
		return tls.Certificate{}, "", err
	}

	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "switchboard"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(5, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, h := range append([]string{"localhost"}, hosts...) {
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pin, nil
}

// Pin is the pin of an ECDSA P-256 public key.
func Pin(pub *ecdsa.PublicKey) (string, error) {
	k, err := pub.ECDH()
	if err != nil {
		return "", err
	}
	if k.Curve() != ecdh.P256() {
		return "", errors.New("not a P-256 key")
	}
	sum := sha256.Sum256(k.Bytes()) // uncompressed point
	return base64.RawURLEncoding.EncodeToString(sum[:]), nil
}

// ServerConfig serves cert with modern settings only.
func ServerConfig(cert tls.Certificate) *tls.Config {
	return &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
}

// ClientConfig trusts one server key, by pin, and nothing else: no CA and no
// host name check, since the pin already names the one server we mean.
func ClientConfig(pin string) *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, // replaced by the pin check below
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("server sent no certificate")
			}
			cert, err := x509.ParseCertificate(raw[0])
			if err != nil {
				return err
			}
			pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
			if !ok {
				return errors.New("server key is not ECDSA: not the switchboard server you paired with")
			}
			got, err := Pin(pub)
			if err != nil {
				return err
			}
			if subtle.ConstantTimeCompare([]byte(got), []byte(pin)) != 1 {
				return &KeyMismatch{Got: got, Want: pin}
			}
			return nil
		},
	}
}

// KeyMismatch is a server whose key is not the pinned one: its key was
// rotated (switchboard cert rotate), or it is another server.
type KeyMismatch struct{ Got, Want string }

func (e *KeyMismatch) Error() string {
	return fmt.Sprintf("server key %s does not match the pinned key %s: not the switchboard server you paired with (if its key was rotated with switchboard cert rotate, pair again)", Short(e.Got), Short(e.Want))
}

// Short is a pin cut down for people to compare by eye.
func Short(pin string) string {
	if len(pin) > 12 {
		return pin[:12]
	}
	return pin
}

func loadKey(path string) (*ecdsa.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("not PEM")
	}
	return x509.ParseECPrivateKey(block.Bytes)
}

func saveKey(path string, key *ecdsa.PrivateKey) error {
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := pem.Encode(f, &pem.Block{Type: "EC PRIVATE KEY", Bytes: der}); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// NoRedirect keeps API calls and health probes on the configured TLS endpoint.
func NoRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
