// Package sshca manages the single phone signing authority for machine SSH.
package sshca

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

const certType = "ssh-ed25519-cert-v01@openssh.com"
const caType = "ecdsa-sha2-nistp256"

var invalid = errors.New("invalid SSH certificate")

func fields(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = binary.BigEndian.AppendUint32(out, uint32(len(p)))
		out = append(out, p...)
	}
	return out
}
func caBlob(point []byte) []byte { return fields([]byte(caType), []byte("nistp256"), point) }
func fingerprint(blob []byte) string {
	h := sha256.Sum256(blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(h[:])
}
func keyID(r Request) string { return fmt.Sprintf("sb/%s/%d", r.Server, r.Serial) }

// openssh-key-v1, one unencrypted Ed25519 identity with an empty comment.
func identity(key ed25519.PrivateKey) []byte {
	pub := key.Public().(ed25519.PublicKey)
	alg := []byte("ssh-ed25519")
	check := make([]byte, 4)
	rand.Read(check)
	inner := append(check, check...)
	inner = append(inner, fields(alg, pub, key, nil)...)
	for i := byte(1); len(inner)%8 != 0; i++ {
		inner = append(inner, i)
	}
	none := []byte("none")
	b := append([]byte("openssh-key-v1\x00"), fields(none, none, nil)...)
	b = binary.BigEndian.AppendUint32(b, 1)
	b = append(b, fields(fields(alg, pub), inner)...)
	return pem.EncodeToMemory(&pem.Block{Type: "OPENSSH PRIVATE KEY", Bytes: b})
}

type reader struct {
	data []byte
	bad  bool
}

func (r *reader) take(n int) []byte {
	if n < 0 || n > len(r.data) {
		r.bad = true
		return nil
	}
	b := r.data[:n]
	r.data = r.data[n:]
	return b
}
func (r *reader) str() []byte {
	b := r.take(4)
	if b == nil {
		return nil
	}
	return r.take(int(binary.BigEndian.Uint32(b)))
}
func (r *reader) done() bool { return !r.bad && len(r.data) == 0 }
func (r *reader) integer() *big.Int {
	b := r.str()
	if len(b) == 0 || len(b) > 33 || b[0] >= 128 || (b[0] == 0 && (len(b) == 1 || b[1] < 128)) {
		r.bad = true
		return nil
	}
	return new(big.Int).SetBytes(b)
}

// Compare the fixed fields as canonical encodings, including all nested
// lengths. Only the nonce, signing time and signature are variable.
func verify(line string, req Request, point []byte, now time.Time, fresh bool) (time.Time, error) {
	zero := time.Time{}
	encoded, ok := strings.CutPrefix(line, certType+" ")
	if !ok || len(encoded) > 2048 || strings.ContainsAny(encoded, "\r\n") {
		return zero, invalid
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(encoded)
	if e != nil {
		return zero, invalid
	}
	r := reader{data: raw}
	if string(r.str()) != certType || len(r.str()) != 32 {
		return zero, invalid
	}
	expected := fields(req.Public)
	expected = binary.BigEndian.AppendUint64(expected, req.Serial)
	expected = binary.BigEndian.AppendUint32(expected, 1)
	expected = append(expected, fields([]byte(keyID(req)), fields([]byte("sb-"+req.Server)))...)
	if !bytes.Equal(r.take(len(expected)), expected) {
		return zero, invalid
	}
	dates := r.take(16)
	if dates == nil {
		return zero, invalid
	}
	start, end := int64(binary.BigEndian.Uint64(dates)), int64(binary.BigEndian.Uint64(dates[8:]))
	if start < 0 || end <= start || end-start != 86400 || start > now.Unix() || now.Unix() >= end || (fresh && now.Unix()-start > 60) {
		return zero, errors.New("invalid SSH validity window or clock skew")
	}
	tail := fields(nil, nil, nil, caBlob(point))
	if !bytes.Equal(r.take(len(tail)), tail) {
		return zero, invalid
	}
	digest := sha256.Sum256(raw[:len(raw)-len(r.data)])
	sig := reader{data: r.str()}
	if !r.done() || string(sig.str()) != caType {
		return zero, invalid
	}
	pair := reader{data: sig.str()}
	x, y := pair.integer(), pair.integer()
	ca, e := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	if e != nil || !sig.done() || !pair.done() || !ecdsa.Verify(ca, digest[:], x, y) {
		return zero, invalid
	}
	return time.Unix(end, 0).UTC(), nil
}

// AccountRule grants this server principal access only as the target account.
func (b Binding) AccountRule() string {
	return fmt.Sprintf(`cert-authority,restrict,principals="sb-%s" %s %s`, b.Server, caType, base64.StdEncoding.EncodeToString(caBlob(b.Point)))
}
