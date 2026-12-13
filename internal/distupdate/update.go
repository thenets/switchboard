// Package distupdate is a copy of dist's pkg/update and the parts of
// pkg/manifest it uses (git.thenets.org/luiz/dist, commit
// 27df7718fef44551e5534e24dc60dcc669ae181d), so that this module does not
// import the private dist module: the Forgejo CI runner has no credentials
// for it, and none are to be added (docs/production.md, "Step 7"). Keep it
// in step with dist by hand; pin_test.go pins its behaviour (a manifest and
// file signed with a fixed test key must verify byte for byte), and
// update_test.go is dist's own test, adapted.
//
// What follows is dist's package comment.
//
// Package update is the Go client of the site's channel manifests
// (docs/manifest.md): fetch a channel's manifest.json and its signature,
// verify the signature over the exact bytes before parsing anything, pick
// the artifact for this machine, and check a downloaded file's size, sha256
// and signature before installing it.
//
// `dist verify` (internal/verify) runs this code, so a Go app that updates
// itself from the site checks exactly what dist checks. It depends on the
// standard library only, and does not install anything: what to do with a
// verified file is the app's.
//
//	pub, _ := update.ParsePublicKey(keys.PublicKey()) // or the app's embedded copy of keys/dist.pub
//	m, err := update.Fetch(ctx, nil, update.DefaultBaseURL, "my-app", "stable", pub)
//	if errors.Is(err, update.ErrNoRelease) { … }      // the channel has no release yet
//	if m.Build <= installedBuild { return }             // compare builds, never versions
//	a := update.Pick(m, update.Platform(runtime.GOOS), update.Arch(runtime.GOARCH), "tar.gz")
//	path, err := update.Download(ctx, nil, *a, pub, dir) // checked, or removed
package distupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultBaseURL is the site.
const DefaultBaseURL = "https://dist.thenets.org"

// MaxManifest caps a manifest or signature download.
const MaxManifest = 8 << 20

// ErrNoRelease is returned (wrapped) when a channel's manifest is not on the
// site: the app or the channel has no release yet.
var ErrNoRelease = errors.New("no release on this channel")

// ErrBadSignature is returned (wrapped) when a manifest's or a file's
// signature does not verify.
var ErrBadSignature = errors.New("bad signature")

// ManifestURL is a channel's manifest URL; its signature is the same URL
// plus ".sig".
func ManifestURL(base, app, channel string) string {
	return strings.TrimRight(base, "/") + "/" + app + "/" + channel + "/manifest.json"
}

// ParsePublicKey decodes the site's public key: base64 of the raw 32-byte
// ed25519 key, as in keys/dist.pub.
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("public key: not base64: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("public key: %d bytes, want %d", len(raw), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(raw), nil
}

// VerifySignature reports whether sig (base64 of 64 bytes; surrounding
// whitespace ignored) is a valid pure-ed25519 signature of b by pub.
func VerifySignature(pub ed25519.PublicKey, b []byte, sig string) bool {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sig))
	if err != nil || len(raw) != ed25519.SignatureSize || len(pub) != ed25519.PublicKeySize {
		return false
	}
	return ed25519.Verify(pub, b, raw)
}

// ParseManifest checks sig over the exact bytes of body, then parses and
// validates the manifest (schema included). Nothing is parsed before the
// signature verifies.
func ParseManifest(pub ed25519.PublicKey, body, sig []byte) (*Manifest, error) {
	if !VerifySignature(pub, body, string(sig)) {
		return nil, fmt.Errorf("manifest.json: %w", ErrBadSignature)
	}
	m := &Manifest{}
	if err := json.Unmarshal(body, m); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	return m, nil
}

func client(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

// open fetches a URL; a 404 is ErrNoRelease.
func open(ctx context.Context, c *http.Client, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := client(c).Do(req)
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return resp.Body, nil
	case http.StatusNotFound:
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %w", url, ErrNoRelease)
	}
	resp.Body.Close()
	return nil, fmt.Errorf("%s: HTTP %s", url, resp.Status)
}

func get(ctx context.Context, c *http.Client, url string) ([]byte, error) {
	rc, err := open(ctx, c, url)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, MaxManifest+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxManifest {
		return nil, fmt.Errorf("%s: larger than %d bytes", url, MaxManifest)
	}
	return b, nil
}

// Fetch downloads a channel's manifest and its signature from base (the
// site root, e.g. DefaultBaseURL), verifies the signature, parses the
// manifest and checks that it is the app and channel asked for. A 404 is
// ErrNoRelease. c nil: a default client.
//
// A publish replaces the manifest and its signature close together, so a
// caller that gets ErrBadSignature may retry once after a few seconds
// before reporting it.
func Fetch(ctx context.Context, c *http.Client, base, app, channel string, pub ed25519.PublicKey) (*Manifest, error) {
	return FetchURL(ctx, c, ManifestURL(base, app, channel), app, channel, pub)
}

// FetchURL is Fetch for a manifest at any URL u (its signature at u+".sig"),
// such as a GitHub release asset. Switchboard's addition: not in dist's
// pkg/update.
func FetchURL(ctx context.Context, c *http.Client, u, app, channel string, pub ed25519.PublicKey) (*Manifest, error) {
	body, err := get(ctx, c, u)
	if err != nil {
		return nil, err
	}
	sig, err := get(ctx, c, u+".sig")
	if err != nil {
		if errors.Is(err, ErrNoRelease) {
			return nil, fmt.Errorf("%s.sig: missing: %w", u, ErrBadSignature)
		}
		return nil, err
	}
	m, err := ParseManifest(pub, body, sig)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", u, err)
	}
	if m.App != app || m.Channel != channel {
		return nil, fmt.Errorf("%s: is the manifest of %s/%s", u, m.App, m.Channel)
	}
	return m, nil
}

// Platform maps a GOOS to the manifest's platform name ("" if none).
func Platform(goos string) string {
	switch goos {
	case "darwin":
		return "macos"
	case "linux", "windows", "android":
		return goos
	}
	return ""
}

// Arch maps a GOARCH to the manifest's arch name ("" if none).
func Arch(goarch string) string {
	switch goarch {
	case "arm64":
		return "arm64"
	case "amd64":
		return "x86_64"
	}
	return ""
}

// Pick chooses the artifact for a platform and arch (the manifest's names:
// see Platform and Arch): the exact arch, else "universal"; among those,
// the first whose kind is in kinds (in the order of kinds), or the first of
// any kind when kinds is empty. Nil when there is none.
func Pick(m *Manifest, platform, arch string, kinds ...string) *Artifact {
	for _, want := range []string{arch, "universal"} {
		if want == "" {
			continue
		}
		var cands []*Artifact
		for i := range m.Artifacts {
			a := &m.Artifacts[i]
			if a.Platform == platform && a.Arch == want {
				cands = append(cands, a)
			}
		}
		if len(cands) == 0 {
			continue
		}
		if len(kinds) == 0 {
			return cands[0]
		}
		for _, k := range kinds {
			for _, a := range cands {
				if a.Kind == k {
					return a
				}
			}
		}
	}
	return nil
}

// CheckBytes checks a downloaded file against its manifest entry: its size,
// its sha256, and its own ed25519 signature by pub.
func CheckBytes(pub ed25519.PublicKey, a Artifact, b []byte) error {
	if int64(len(b)) != a.Size {
		return fmt.Errorf("%s: size %d, manifest says %d", a.Name, len(b), a.Size)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != a.SHA256 {
		return fmt.Errorf("%s: sha256 %s, manifest says %s", a.Name, got, a.SHA256)
	}
	if !VerifySignature(pub, b, a.Signature) {
		return fmt.Errorf("%s: %w", a.Name, ErrBadSignature)
	}
	return nil
}

// CheckReader reads at most a.Size+1 bytes from r and checks them
// (CheckBytes). ed25519 signs the whole message, so the file is held in
// memory; release files are tens of MB.
func CheckReader(pub ed25519.PublicKey, a Artifact, r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, a.Size+1))
	if err != nil {
		return nil, err
	}
	return b, CheckBytes(pub, a, b)
}

// CheckFile checks a file on disk (CheckBytes).
func CheckFile(pub ed25519.PublicKey, a Artifact, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = CheckReader(pub, a, f)
	return err
}

// Download fetches an artifact into dir as a.Name, checked: the file
// appears only once its size, sha256 and signature are right; on any
// failure nothing is left behind. It returns the file's path.
func Download(ctx context.Context, c *http.Client, a Artifact, pub ed25519.PublicKey, dir string) (string, error) {
	if a.Name == "" || a.Name != filepath.Base(a.Name) || a.Name == "." || a.Name == ".." {
		return "", fmt.Errorf("artifact name %q: not a plain file name", a.Name)
	}
	rc, err := open(ctx, c, a.URL)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	b, err := CheckReader(pub, a, rc)
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, "."+a.Name+".*")
	if err != nil {
		return "", err
	}
	_, werr := tmp.Write(b)
	if err := tmp.Sync(); werr == nil {
		werr = err
	}
	if err := tmp.Close(); werr == nil {
		werr = err
	}
	dst := filepath.Join(dir, a.Name)
	if werr == nil {
		werr = os.Rename(tmp.Name(), dst)
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return "", werr
	}
	return dst, nil
}
