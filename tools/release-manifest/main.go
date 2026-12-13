// release-manifest signs a server release for GitHub Releases
// (docs/production.md, "Step 6"; .github/workflows/release.yml): given the
// folder tools/release.sh made, it writes
//
//	manifest.json      dist's schema-1 channel manifest (channel stable):
//	                   one tar.gz per OS/CPU, its size, sha256 and ed25519
//	                   signature, at <url-base>/<name>
//	manifest.json.sig  the signature of manifest.json's exact bytes
//	SHA256SUMS.sig     the signature of SHA256SUMS (install.sh checks it)
//
// with the site key, the same scheme dist uses, so the self-updater checks
// a release from GitHub exactly as one from dist.thenets.org. The key is
// read from $SWITCHBOARD_SIGNING_KEY (base64 of the 32-byte seed, the
// format of ~/.config/dist/signing.key) or -key-file; it is never printed.
// A key whose public half is not the one installed servers trust
// (update.SiteKey, or -expect-key) is refused before anything is written.
//
//	go run ./tools/release-manifest -dir bin/release/0.1.0 -version 0.1.0 \
//	    -build 155 -commit <40 hex> \
//	    -url-base https://github.com/OWNER/REPO/releases/download/v0.1.0
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"switchboard/internal/distupdate"
	"switchboard/internal/update"
)

// Targets are the release's OS-CPU pairs (tools/release.sh).
var Targets = []string{"darwin-arm64", "darwin-amd64", "linux-amd64", "linux-arm64"}

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "release-manifest:", err)
		os.Exit(1)
	}
}

func run(args []string, getenv func(string) string, stdout io.Writer) error {
	fs := flag.NewFlagSet("release-manifest", flag.ContinueOnError)
	dir := fs.String("dir", "", "the release folder (tools/release.sh's output)")
	ver := fs.String("version", "", "the release's version, X.Y.Z")
	build := fs.Int64("build", 0, "its build number")
	commit := fs.String("commit", "", "its full commit hash")
	urlBase := fs.String("url-base", "", "where the tarballs are downloaded from, e.g. https://github.com/OWNER/REPO/releases/download/vX.Y.Z")
	keyFile := fs.String("key-file", "", "the signing key file (default: $SWITCHBOARD_SIGNING_KEY)")
	expect := fs.String("expect-key", update.SiteKey, "the public key installed servers trust")
	published := fs.String("published", "", "the publish time, RFC 3339 (default now)")
	notesURL := fs.String("notes-url", "", "the release notes' URL (optional)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	switch {
	case *dir == "" || *urlBase == "":
		return errors.New("-dir and -url-base are required")
	case !distupdate.ValidVersion(*ver) || !strings.ContainsAny((*ver)[:1], "0123456789"):
		return fmt.Errorf("-version %q: want X.Y.Z", *ver)
	case *build <= 0:
		return fmt.Errorf("-build %d: want the release's build number", *build)
	case !distupdate.ValidCommit(*commit):
		return fmt.Errorf("-commit %q: want the full hash", *commit)
	}
	when := time.Now().UTC().Truncate(time.Second)
	if *published != "" {
		t, err := time.Parse(time.RFC3339, *published)
		if err != nil {
			return fmt.Errorf("-published: %w", err)
		}
		when = t.UTC()
	}

	priv, err := loadKey(*keyFile, getenv)
	if err != nil {
		return err
	}
	want, err := distupdate.ParsePublicKey(*expect)
	if err != nil {
		return fmt.Errorf("-expect-key: %w", err)
	}
	pub := priv.Public().(ed25519.PublicKey)
	if !pub.Equal(want) {
		return fmt.Errorf("the signing key is not the key installed servers trust (%s): its public key is %s",
			*expect, base64.StdEncoding.EncodeToString(pub))
	}

	m := distupdate.Manifest{Schema: distupdate.Schema, App: update.App, Name: "Switchboard", Channel: update.DefaultChannel,
		Version: *ver, Build: *build, Published: when, NotesURL: *notesURL, Commit: *commit}
	for _, t := range Targets {
		name := "switchboard-" + *ver + "-" + t + ".tar.gz"
		b, err := os.ReadFile(filepath.Join(*dir, name))
		if err != nil {
			return fmt.Errorf("%s: %w (a release has every target: %s)", t, err, strings.Join(Targets, ", "))
		}
		goos, goarch, _ := strings.Cut(t, "-")
		sum := sha256.Sum256(b)
		m.Artifacts = append(m.Artifacts, distupdate.Artifact{
			Platform: distupdate.Platform(goos), Arch: distupdate.Arch(goarch), Kind: "tar.gz", Name: name,
			URL:  strings.TrimRight(*urlBase, "/") + "/" + name,
			Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:]), Signature: sign(priv, b),
		})
	}
	if err := m.Validate(); err != nil {
		return err
	}
	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	sig := []byte(sign(priv, body) + "\n")
	// Check what is about to be written as an updater would read it.
	if _, err := distupdate.ParseManifest(want, body, sig); err != nil {
		return fmt.Errorf("self-check: %w", err)
	}
	sums, err := os.ReadFile(filepath.Join(*dir, "SHA256SUMS"))
	if err != nil {
		return err
	}
	for name, data := range map[string][]byte{
		"manifest.json": body, "manifest.json.sig": sig, "SHA256SUMS.sig": []byte(sign(priv, sums) + "\n"),
	} {
		if err := os.WriteFile(filepath.Join(*dir, name), data, 0o644); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "manifest.json for %s (build %d): %d artifacts, signed by %s\n", *ver, *build, len(m.Artifacts), *expect)
	return nil
}

func sign(k ed25519.PrivateKey, b []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(k, b))
}

// loadKey reads the private key: base64 of the 32-byte seed (dist's
// signing.key), or of a 64-byte Go key.
func loadKey(file string, getenv func(string) string) (ed25519.PrivateKey, error) {
	s := getenv("SWITCHBOARD_SIGNING_KEY")
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		s = string(b)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("no signing key: set SWITCHBOARD_SIGNING_KEY or -key-file")
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, errors.New("the signing key is not base64")
	}
	switch len(raw) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(raw), nil
	}
	return nil, fmt.Errorf("the signing key is %d bytes; want a 32-byte seed or a 64-byte key", len(raw))
}
