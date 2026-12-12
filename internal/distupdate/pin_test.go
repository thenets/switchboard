package distupdate

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// The copy's behaviour, pinned: a fixed throwaway key (a seed of 32 bytes
// of 7, never a real key) signs a fixed manifest and file. ed25519 is
// deterministic, so the signatures below are constants; if a change here
// (or a resync from dist) alters what verifies, these fail.
var pinKey = ed25519.NewKeyFromSeed([]byte(strings.Repeat("\x07", 32)))

const pinManifest = `{"schema":1,"app":"switchboard","name":"Switchboard","channel":"stable","version":"0.2.0","build":170,` +
	`"published":"2026-12-12T00:00:00Z","commit":"0123456789abcdef0123456789abcdef01234567","artifacts":[` +
	`{"platform":"macos","arch":"arm64","kind":"tar.gz","name":"switchboard-0.2.0-darwin-arm64.tar.gz",` +
	`"url":"https://example.invalid/switchboard-0.2.0-darwin-arm64.tar.gz","size":5,` +
	`"sha256":"2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824","signature":"PINFILESIG"}],"future_field":true}`

func TestPinnedBehaviour(t *testing.T) {
	pub := pinKey.Public().(ed25519.PublicKey)
	if got := base64.StdEncoding.EncodeToString(pub); got != "6kpsY+KcUgq+9VB7Ey7F+ZVHdq6+vnuSQh7qaRRG0iw=" {
		t.Fatalf("pin key changed: %s", got)
	}
	fileSig := base64.StdEncoding.EncodeToString(ed25519.Sign(pinKey, []byte("hello")))
	if fileSig != pinFileSig {
		t.Fatalf("file signature: %s", fileSig)
	}
	body := []byte(strings.Replace(pinManifest, "PINFILESIG", pinFileSig, 1))
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(pinKey, body))
	if sig != pinManifestSig {
		t.Fatalf("manifest signature: %s", sig)
	}
	pk, err := ParsePublicKey("6kpsY+KcUgq+9VB7Ey7F+ZVHdq6+vnuSQh7qaRRG0iw=\n")
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseManifest(pk, body, []byte(pinManifestSig+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Build != 170 || m.Version != "0.2.0" || len(m.Artifacts) != 1 {
		t.Fatalf("%+v", m)
	}
	a := Pick(m, Platform("darwin"), Arch("arm64"), "tar.gz")
	if a == nil {
		t.Fatal("no artifact")
	}
	if err := CheckBytes(pk, *a, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := CheckBytes(pk, *a, []byte("hellp")); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("changed file: %v", err)
	}
	if Pick(m, Platform("darwin"), Arch("amd64"), "tar.gz") != nil || Pick(m, Platform("linux"), Arch("arm64")) != nil {
		t.Fatal("picked another arch")
	}
	// Any byte of the manifest changed: refused before parsing.
	for i := 0; i < len(body); i += 37 {
		b := append([]byte(nil), body...)
		b[i] ^= 1
		if _, err := ParseManifest(pk, b, []byte(pinManifestSig)); err == nil {
			t.Fatalf("byte %d changed and it verified", i)
		}
	}
	sum := sha256.Sum256([]byte("hello"))
	if hex.EncodeToString(sum[:]) != a.SHA256 {
		t.Fatal("fixture")
	}
}

// The copy stays standard-library only, as dist's is: nothing private.
func TestStdlibOnly(t *testing.T) {
	for _, f := range []string{"update.go", "manifest.go"} {
		af, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range af.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			if strings.Contains(strings.SplitN(p, "/", 2)[0], ".") {
				t.Errorf("%s imports %s", f, p)
			}
		}
	}
}

const (
	pinFileSig     = "NZoxWSDZVBw8wqHdGDnz5AvyM1ih2TpuvYMDwDEM61Al5nkiKrAWtNgixQAeeH4AwM6qasPG6AJIqUS9RxBPDA=="
	pinManifestSig = "fDiQz9iDPt0CnZhUdJuKSyxIZ92TChZMfmHAomNUDnoZzucFIeoQBnZI41O3OA3cZyUBlkQS/+s1uuXGpDkICQ=="
)
