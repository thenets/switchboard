package sshca

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func sign(t *testing.T, k *ecdsa.PrivateKey, r Request, start int64, principal string, transforms ...func([]byte) []byte) string {
	t.Helper()
	point, _ := k.PublicKey.Bytes()
	b := fields([]byte(certType), make([]byte, 32), r.Public)
	b = binary.BigEndian.AppendUint64(b, r.Serial)
	b = binary.BigEndian.AppendUint32(b, 1)
	b = append(b, fields([]byte(keyID(r)), fields([]byte(principal)))...)
	b = binary.BigEndian.AppendUint64(b, uint64(start))
	b = binary.BigEndian.AppendUint64(b, uint64(start+86400))
	b = append(b, fields(nil, nil, nil, caBlob(point))...)
	for _, transform := range transforms {
		b = transform(b)
	}
	h := sha256.Sum256(b)
	x, y, err := ecdsa.Sign(rand.Reader, k, h[:])
	if err != nil {
		t.Fatal(err)
	}
	pad := func(b []byte) []byte {
		if b[0] >= 128 {
			return append([]byte{0}, b...)
		}
		return b
	}
	b = append(b, fields(fields([]byte(caType), fields(pad(x.Bytes()), pad(y.Bytes()))))...)
	return certType + " " + base64.StdEncoding.EncodeToString(b)
}

func TestLifecycle(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1800000000, 0).UTC()
	paired := true
	open := func() *Store {
		s, e := Open(dir, func() time.Time { return now }, func(d string) bool { return paired })
		if e != nil {
			t.Fatal(e)
		}
		return s
	}
	s := open()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	point, _ := k.PublicKey.Bytes()
	p, e := s.Propose("phone", point)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Begin("phone"); e == nil {
		t.Fatal("unconfirmed")
	}
	if e = Confirm(dir, "phone", p.Fingerprint); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Propose("other", point); e == nil {
		t.Fatal("replacement")
	}
	if _, e = s.Begin("other"); e == nil {
		t.Fatal("wrong phone")
	}
	old, e := s.Begin("phone")
	if e != nil {
		t.Fatal(e)
	}
	r, e := s.Begin("phone")
	if e != nil || r.Serial <= old.Serial || string(r.Public) == string(old.Public) {
		t.Fatal(e)
	}
	principal := "sb-" + r.Server
	good := sign(t, k, r, now.Unix(), principal)
	wrong := r
	wrong.Public = old.Public
	for _, bad := range []string{"bad", good + "!", good[:len(good)-8] + "AAAAAAAA", sign(t, other, r, now.Unix(), principal), sign(t, k, wrong, now.Unix(), principal), sign(t, k, r, now.Unix(), "other"), sign(t, k, r, now.Unix()-61, principal), sign(t, k, r, now.Unix()+1, principal)} {
		if _, e = s.Finish("phone", r.ID, bad); e == nil {
			t.Fatal("accepted invalid certificate")
		}
	}
	if _, e = s.Finish("other", r.ID, good); e == nil {
		t.Fatal("wrong device")
	}
	if _, e = s.Finish("phone", old.ID, good); e == nil {
		t.Fatal("superseded")
	}
	if _, e = s.Finish("phone", r.ID, good); e != nil {
		t.Fatal(e)
	}
	s = open()
	if _, e = s.Finish("phone", r.ID, good); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Finish("phone", r.ID, good+"!"); e == nil {
		t.Fatal("changed replay")
	}
	pair, e := s.Current(r.Server, p.Fingerprint)
	if e != nil {
		t.Fatal(e)
	}
	for path, mode := range map[string]os.FileMode{pair.Key: 0600, pair.Certificate: 0600, filepath.Dir(pair.Key): 0700, filepath.Join(dir, "ssh"): 0700} {
		st, e := os.Stat(path)
		if e != nil || st.Mode().Perm() != mode {
			t.Fatal(path, e)
		}
	}
	assertCertificateFile := func() {
		t.Helper()
		if data, err := os.ReadFile(pair.Certificate); err != nil || string(data) != good+"\n" {
			t.Fatalf("certificate file must be newline-terminated: %v", err)
		}
	}
	assertCertificateFile()
	if err := os.WriteFile(pair.Certificate, []byte(good), 0600); err != nil {
		t.Fatal(err)
	}
	s = open()
	assertCertificateFile()
	if _, err := s.Finish("phone", r.ID, good); err != nil {
		t.Fatal("the original upload receipt must still work after migration", err)
	}
	pending, _ := s.Begin("phone")
	now = now.Add(5 * time.Minute)
	if _, e = s.Finish("phone", pending.ID, sign(t, k, pending, now.Unix(), principal)); e == nil {
		t.Fatal("late")
	}
	now = now.Add(24*time.Hour - 5*time.Minute - time.Second)
	if _, e = s.Current(r.Server, p.Fingerprint); e != nil {
		t.Fatal(e)
	}
	now = now.Add(time.Second)
	var expired Expired
	if _, e = s.Current(r.Server, p.Fingerprint); !errors.As(e, &expired) || !expired.At.Equal(now) || expired.Code() != "ssh_cert_expired" {
		t.Fatal("wrong expiry", e)
	}
	if _, e = os.Stat(pair.Key); !os.IsNotExist(e) {
		t.Fatal("key retained")
	}
	paired = false
	if _, e = s.Begin("phone"); e == nil {
		t.Fatal("unpaired")
	}
}

func TestMissingAndRotation(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1800000000, 0).UTC()
	paired := true
	s, err := Open(dir, func() time.Time { return now }, func(string) bool { return paired })
	if err != nil {
		t.Fatal(err)
	}
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	point, _ := k.PublicKey.Bytes()
	b, err := s.Propose("phone", point)
	if err != nil {
		t.Fatal(err)
	}
	if Confirm(dir, "other", b.Fingerprint) == nil || Confirm(dir, "phone", "wrong") == nil {
		t.Fatal("unverified binding")
	}
	if err := Confirm(dir, "phone", b.Fingerprint); err != nil {
		t.Fatal(err)
	}
	renew := func() Pair {
		r, e := s.Begin("phone")
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.Finish("phone", r.ID, sign(t, k, r, now.Unix(), "sb-"+b.Server)); e != nil {
			t.Fatal(e)
		}
		p, e := s.Current(b.Server, b.Fingerprint)
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	old := renew()
	p := renew()
	if _, err := os.Stat(old.Key); !os.IsNotExist(err) {
		t.Fatal("retained replaced key")
	}
	now = now.Add(18 * time.Hour)
	if st, _ := s.Status(); st.Needs {
		t.Fatal("six hours left")
	}
	now = now.Add(time.Second)
	if st, _ := s.Status(); !st.Needs {
		t.Fatal("under six hours left")
	}
	if err := os.Remove(p.Certificate); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Status(); st.Expires != nil {
		t.Error("reported missing certificate as active")
	}
	p = renew()
	paired = false
	if _, err := s.Current(b.Server, b.Fingerprint); err == nil {
		t.Fatal("unpaired")
	}
	if _, err := os.Stat(p.Key); !os.IsNotExist(err) {
		t.Fatal("retained suspended key")
	}
}

func TestSignedFields(t *testing.T) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	point, _ := k.PublicKey.Bytes()
	now := time.Unix(1800000000, 0)
	r := Request{Server: uuid(), Serial: 7, Public: make([]byte, 32)}
	principal := "sb-" + r.Server
	if _, err := verify(sign(t, k, r, now.Unix()-60, principal), r, point, now, true); err != nil {
		t.Fatal(err)
	}
	tail := fields(nil, nil, nil, caBlob(point))
	replacements := map[string][2][]byte{
		"id":         {fields([]byte(keyID(r))), fields([]byte("wrong"))},
		"principals": {fields(fields([]byte(principal))), fields(fields([]byte(principal), []byte("extra")))},
		"critical":   {tail, fields(fields([]byte("force-command"), nil), nil, nil, caBlob(point))},
		"extensions": {tail, fields(nil, fields([]byte("permit-pty"), nil), nil, caBlob(point))},
		"reserved":   {tail, fields(nil, nil, []byte("reserved"), caBlob(point))},
		"duration":   {binary.BigEndian.AppendUint64(nil, uint64(now.Unix()+86400)), binary.BigEndian.AppendUint64(nil, uint64(now.Unix()+86401))},
		"serial":     {binary.BigEndian.AppendUint64(nil, 7), binary.BigEndian.AppendUint64(nil, 8)},
	}
	for name, change := range replacements {
		t.Run(name, func(t *testing.T) {
			line := sign(t, k, r, now.Unix(), principal, func(b []byte) []byte { return bytes.Replace(b, change[0], change[1], 1) })
			if _, err := verify(line, r, point, now, true); err == nil {
				t.Fatal("accepted signed change")
			}
		})
	}
	for _, v := range [][]byte{nil, {0}, {0, 1}, {128}, make([]byte, 34)} {
		p := reader{data: fields(v)}
		if p.integer() != nil || p.done() {
			t.Errorf("accepted noncanonical mpint %x", v)
		}
	}
}

func TestRestartOrphanAndUnsafeGeneration(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1800000000, 0)
	open := func() *Store {
		s, err := Open(dir, func() time.Time { return now }, func(string) bool { return true })
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	point, _ := k.PublicKey.Bytes()
	b, err := s.Propose("phone", point)
	if err != nil {
		t.Fatal(err)
	}
	if err := Confirm(dir, b.Device, b.Fingerprint); err != nil {
		t.Fatal(err)
	}
	first, err := s.Begin(b.Device)
	if err != nil {
		t.Fatal(err)
	}
	s = open()
	if _, err = os.Stat(s.paths(first.ID).Key); !os.IsNotExist(err) {
		t.Fatal("orphan retained")
	}
	next, err := s.Begin(b.Device)
	if err != nil || next.Serial <= first.Serial {
		t.Fatal("reservation lost", err)
	}
	line := sign(t, k, next, now.Unix(), "sb-"+b.Server)
	changed := s.Changed()
	if _, err = s.Finish(b.Device, next.ID, line); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	default:
		t.Fatal("no activation notification")
	}
	changed = s.Changed()
	if _, err = s.Finish(b.Device, next.ID, line); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
		t.Fatal("duplicate activation")
	default:
	}
	if _, err = s.Current(uuid(), b.Fingerprint); err == nil {
		t.Fatal("wrong server")
	}
	if _, err = s.Current(b.Server, "other"); err == nil {
		t.Fatal("wrong CA")
	}
	path := s.paths(next.ID).Key
	if err = os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	s = open()
	if _, err = s.Current(b.Server, b.Fingerprint); !errors.Is(err, missing) {
		t.Fatal("unsafe generation", err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unsafe generation retained")
	}
}
