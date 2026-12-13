package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/distupdate"
)

const testCommit = "0123456789abcdef0123456789abcdef01234567"

// release makes a release folder as tools/release.sh leaves it.
func release(t *testing.T, ver string, targets ...string) string {
	dir := t.TempDir()
	for _, tg := range targets {
		os.WriteFile(filepath.Join(dir, "switchboard-"+ver+"-"+tg+".tar.gz"), []byte("tarball "+tg), 0o644)
	}
	os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte("sums\n"), 0o644)
	return dir
}

func key(t *testing.T) (ed25519.PublicKey, string) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	return pub, base64.StdEncoding.EncodeToString(priv.Seed())
}

var all = []string{"darwin-arm64", "darwin-amd64", "linux-amd64", "linux-arm64"}

func TestWritesASignedManifest(t *testing.T) {
	dir := release(t, "0.1.0", all...)
	pub, seed := key(t)
	env := func(k string) string {
		if k == "SWITCHBOARD_SIGNING_KEY" {
			return seed
		}
		return ""
	}
	var out bytes.Buffer
	err := run([]string{"-dir", dir, "-version", "0.1.0", "-build", "155", "-commit", testCommit,
		"-url-base", "https://dist.thenets.org/switchboard/releases/0.1.0",
		"-expect-key", base64.StdEncoding.EncodeToString(pub)}, env, &out)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(filepath.Join(dir, "manifest.json"))
	sig, _ := os.ReadFile(filepath.Join(dir, "manifest.json.sig"))
	m, err := distupdate.ParseManifest(pub, body, sig)
	if err != nil {
		t.Fatal(err)
	}
	if m.App != "switchboard" || m.Channel != "stable" || m.Version != "0.1.0" || m.Build != 155 || m.Commit != testCommit || len(m.Artifacts) != 4 {
		t.Fatalf("%+v", m)
	}
	a := distupdate.Pick(m, "macos", "arm64", "tar.gz")
	if a == nil || a.URL != "https://dist.thenets.org/switchboard/releases/0.1.0/switchboard-0.1.0-darwin-arm64.tar.gz" {
		t.Fatalf("darwin/arm64: %+v", a)
	}
	for _, a := range m.Artifacts {
		if a.URL != "https://dist.thenets.org/switchboard/releases/0.1.0/"+a.Name {
			t.Fatalf("%s: unexpected URL %s", a.Name, a.URL)
		}
		if err := distupdate.CheckFile(pub, a, filepath.Join(dir, a.Name)); err != nil {
			t.Fatalf("%s: %v", a.Name, err)
		}
	}
	// SHA256SUMS is signed too (install.sh checks it when it can).
	sums, _ := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	ssig, _ := os.ReadFile(filepath.Join(dir, "SHA256SUMS.sig"))
	if !distupdate.VerifySignature(pub, sums, string(ssig)) {
		t.Fatal("SHA256SUMS.sig does not verify")
	}
	// The key never reaches the output.
	if strings.Contains(out.String(), seed) {
		t.Fatal("printed the key")
	}
	var raw map[string]any
	if json.Unmarshal(body, &raw) != nil {
		t.Fatal("manifest is not JSON")
	}
}

// A key that is not the one installed servers trust is refused before
// anything is written: such a release could never be installed by an update.
func TestRefusesAnotherKey(t *testing.T) {
	const releaseKey = "5qwAL3M/hXG51lEkH3pl/jr3fP/c+K5ClHgVBJbnDMY="
	dir := release(t, "0.1.0", all...)
	_, seed := key(t)
	env := func(k string) string {
		if k == "SWITCHBOARD_SIGNING_KEY" {
			return seed
		}
		return ""
	}
	err := run([]string{"-dir", dir, "-version", "0.1.0", "-build", "155", "-commit", testCommit, "-url-base", "https://x/y"}, env, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "not the key installed servers trust ("+releaseKey+")") {
		t.Fatalf("want a refusal of another key: %v", err)
	}
	for _, name := range []string{"manifest.json", "manifest.json.sig", "SHA256SUMS.sig"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("expected no %s after refusal, got %v", name, err)
		}
	}
}

func TestRefusesBadInput(t *testing.T) {
	pub, seed := key(t)
	env := func(k string) string {
		if k == "SWITCHBOARD_SIGNING_KEY" {
			return seed
		}
		return ""
	}
	exp := base64.StdEncoding.EncodeToString(pub)
	base := []string{"-version", "0.1.0", "-build", "155", "-commit", testCommit, "-url-base", "https://x/y", "-expect-key", exp}
	// A target missing.
	if err := run(append([]string{"-dir", release(t, "0.1.0", all[:3]...)}, base...), env, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "linux-arm64") {
		t.Fatalf("missing target: %v", err)
	}
	// No key.
	if err := run(append([]string{"-dir", release(t, "0.1.0", all...)}, base...), func(string) string { return "" }, &bytes.Buffer{}); err == nil {
		t.Fatal("no key accepted")
	}
	// A bad commit, a bad version.
	for _, bad := range [][]string{{"-commit", "abc"}, {"-version", "v0.1.0"}, {"-build", "0"}} {
		args := append([]string{"-dir", release(t, "0.1.0", all...)}, base...)
		args = append(args, bad...)
		if err := run(args, env, &bytes.Buffer{}); err == nil {
			t.Fatalf("%v accepted", bad)
		}
	}
}
