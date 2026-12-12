package distupdate_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	update "switchboard/internal/distupdate"
)

func sig(priv ed25519.PrivateKey, b []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, b))
}

// site serves one app's stable channel with a tarball per OS and arch,
// signed with a throwaway key.
type site struct {
	priv  ed25519.PrivateKey
	pub   ed25519.PublicKey
	files map[string][]byte // path -> body
	srv   *httptest.Server
}

func newSite(t *testing.T) *site {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	s := &site{priv: priv, pub: pub, files: map[string][]byte{}}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := s.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(s.srv.Close)
	m := update.Manifest{Schema: update.Schema, App: "srv", Name: "Server", Channel: "stable", Version: "1.2.0",
		Build: 300, Published: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)}
	for _, t := range []struct{ plat, arch, os string }{
		{"macos", "arm64", "darwin-arm64"}, {"macos", "x86_64", "darwin-amd64"},
		{"linux", "arm64", "linux-arm64"}, {"linux", "x86_64", "linux-amd64"},
	} {
		name := "srv-1.2.0-" + t.os + ".tar.gz"
		body := []byte("tarball for " + t.os)
		sum := sha256.Sum256(body)
		s.files["/srv/releases/1.2.0/"+name] = body
		m.Artifacts = append(m.Artifacts, update.Artifact{Platform: t.plat, Arch: t.arch, Kind: "tar.gz", Name: name,
			URL: s.srv.URL + "/srv/releases/1.2.0/" + name, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:]), Signature: sig(priv, body)})
	}
	s.setManifest(&m)
	return s
}

func (s *site) setManifest(m *update.Manifest) {
	b, _ := json.Marshal(m)
	s.files["/srv/stable/manifest.json"] = b
	s.files["/srv/stable/manifest.json.sig"] = []byte(sig(s.priv, b) + "\n")
}

func TestFetchPickDownload(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	m, err := update.Fetch(ctx, nil, s.srv.URL+"/", "srv", "stable", s.pub)
	if err != nil {
		t.Fatal(err)
	}
	if m.Build != 300 || len(m.Artifacts) != 4 {
		t.Fatalf("%+v", m)
	}
	a := update.Pick(m, update.Platform("linux"), update.Arch("amd64"), "tar.gz")
	if a == nil || a.Name != "srv-1.2.0-linux-amd64.tar.gz" {
		t.Fatalf("pick: %+v", a)
	}
	if update.Pick(m, "windows", "x86_64") != nil || update.Pick(m, "linux", "x86_64", "zip") != nil {
		t.Fatal("picked an artifact that is not there")
	}
	dir := t.TempDir()
	p, err := update.Download(ctx, nil, *a, s.pub, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := update.CheckFile(s.pub, *a, p); err != nil {
		t.Fatal(err)
	}

	// A tampered file is refused and leaves nothing behind.
	s.files["/srv/releases/1.2.0/"+a.Name] = []byte("tarball for linux-amd65")
	os.Remove(p)
	if _, err := update.Download(ctx, nil, *a, s.pub, dir); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("tampered file: %v", err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("left %v behind", ents)
	}
	// Right size and sha256 but another key's signature: refused.
	b := []byte("tarball for linux-amd64")
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	a2 := *a
	a2.Signature = sig(other, b)
	if err := update.CheckBytes(s.pub, a2, b); !errors.Is(err, update.ErrBadSignature) {
		t.Fatalf("foreign signature: %v", err)
	}
	if _, err := update.Download(ctx, nil, update.Artifact{Name: "../x", URL: a.URL}, s.pub, dir); err == nil {
		t.Fatal("a name with a path was accepted")
	}
}

func TestFetchRefuses(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	// No such channel: ErrNoRelease.
	if _, err := update.Fetch(ctx, nil, s.srv.URL, "srv", "beta", s.pub); !errors.Is(err, update.ErrNoRelease) {
		t.Fatalf("missing channel: %v", err)
	}
	// Another key: bad signature.
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := update.Fetch(ctx, nil, s.srv.URL, "srv", "stable", otherPub); !errors.Is(err, update.ErrBadSignature) {
		t.Fatalf("other key: %v", err)
	}
	// One byte changed after signing: bad signature, nothing parsed.
	good := s.files["/srv/stable/manifest.json"]
	s.files["/srv/stable/manifest.json"] = []byte(strings.Replace(string(good), `"build":300`, `"build":301`, 1))
	if _, err := update.Fetch(ctx, nil, s.srv.URL, "srv", "stable", s.pub); !errors.Is(err, update.ErrBadSignature) {
		t.Fatalf("tampered manifest: %v", err)
	}
	s.files["/srv/stable/manifest.json"] = good
	// Signature missing.
	delete(s.files, "/srv/stable/manifest.json.sig")
	if _, err := update.Fetch(ctx, nil, s.srv.URL, "srv", "stable", s.pub); !errors.Is(err, update.ErrBadSignature) {
		t.Fatalf("no signature: %v", err)
	}
	// A validly signed manifest of another app, served at this one's URL.
	var m update.Manifest
	json.Unmarshal(good, &m)
	m.App = "other"
	s.setManifest(&m)
	if _, err := update.Fetch(ctx, nil, s.srv.URL, "srv", "stable", s.pub); err == nil || !strings.Contains(err.Error(), "other/stable") {
		t.Fatalf("another app's manifest: %v", err)
	}
	// An unknown schema.
	m.App, m.Schema = "srv", 2
	s.setManifest(&m)
	if _, err := update.Fetch(ctx, nil, s.srv.URL, "srv", "stable", s.pub); err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("schema 2: %v", err)
	}
}

func TestPickUniversal(t *testing.T) {
	m := &update.Manifest{Artifacts: []update.Artifact{
		{Platform: "macos", Arch: "universal", Kind: "dmg", Name: "a.dmg"},
		{Platform: "macos", Arch: "universal", Kind: "zip", Name: "a.zip"},
	}}
	if a := update.Pick(m, "macos", "arm64", "zip", "dmg"); a == nil || a.Name != "a.zip" {
		t.Fatalf("%+v", a)
	}
	if a := update.Pick(m, "macos", "arm64"); a == nil || a.Name != "a.dmg" {
		t.Fatalf("%+v", a)
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{"darwin": "macos", "linux": "linux", "plan9": ""} {
		if got := update.Platform(in); got != want {
			t.Errorf("Platform(%q) = %q", in, got)
		}
	}
	for in, want := range map[string]string{"arm64": "arm64", "amd64": "x86_64", "386": ""} {
		if got := update.Arch(in); got != want {
			t.Errorf("Arch(%q) = %q", in, got)
		}
	}
}

// siteKey is dist's keys/dist.pub (docs/production.md, "Step 6").
const siteKey = "FG5kMIDC+tiXCxkFTXstDAQJ3dPLgtPej5C5drvM7z8="

// The committed site key parses, and ManifestURL is the documented URL.
func TestSiteKeyAndURL(t *testing.T) {
	if _, err := update.ParsePublicKey(siteKey); err != nil {
		t.Fatal(err)
	}
	if _, err := update.ParsePublicKey("AAAA"); err == nil {
		t.Fatal("a short key parsed")
	}
	if u := update.ManifestURL("https://dist.thenets.org/", "srv", "stable"); u != "https://dist.thenets.org/srv/stable/manifest.json" {
		t.Fatal(u)
	}
	if update.VerifySignature(nil, []byte("x"), "") {
		t.Fatal("verified with no key")
	}
}
