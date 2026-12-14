package machines

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"switchboard/internal/sshca"
)

// Build the phone's wire certificate independently of the verifier.
func testCA(t *testing.T, dir string, now *time.Time) (*sshca.Store, func()) {
	t.Helper()
	ca, err := sshca.Open(dir, func() time.Time { return *now }, func(d string) bool { return d == "phone" })
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	point, _ := key.PublicKey.Bytes()
	b, err := ca.Propose("phone", point)
	if err != nil {
		t.Fatal(err)
	}
	if err = sshca.Confirm(dir, "phone", b.Fingerprint); err != nil {
		t.Fatal(err)
	}
	field := func(parts ...string) string {
		var buf []byte
		for _, v := range parts {
			buf = binary.BigEndian.AppendUint32(buf, uint32(len(v)))
			buf = append(buf, v...)
		}
		return string(buf)
	}
	pad := func(v []byte) string {
		if v[0] >= 128 {
			return "\x00" + string(v)
		}
		return string(v)
	}
	renew := func() {
		r, err := ca.Begin("phone")
		if err != nil {
			t.Fatal(err)
		}
		const cert = "ssh-ed25519-cert-v01@openssh.com"
		const alg = "ecdsa-sha2-nistp256"
		wire := []byte(field(cert, string(make([]byte, 32)), string(r.Public)))
		wire = binary.BigEndian.AppendUint64(wire, r.Serial)
		wire = binary.BigEndian.AppendUint32(wire, 1)
		wire = append(wire, field(fmt.Sprintf("sb/%s/%d", r.Server, r.Serial), field("sb-"+r.Server))...)
		wire = binary.BigEndian.AppendUint64(wire, uint64(now.Unix()))
		wire = binary.BigEndian.AppendUint64(wire, uint64(now.Unix()+86400))
		wire = append(wire, field("", "", "", field(alg, "nistp256", string(point)))...)
		digest := sha256.Sum256(wire)
		x, y, err := ecdsa.Sign(rand.Reader, key, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		wire = append(wire, field(field(alg, field(pad(x.Bytes()), pad(y.Bytes()))))...)
		if _, err = ca.Finish("phone", r.ID, cert+" "+base64.StdEncoding.EncodeToString(wire)); err != nil {
			t.Fatal(err)
		}
	}
	renew()
	return ca, renew
}

func TestManagerEnrollment(t *testing.T) {
	for _, mode := range []string{"key", "password", "refused", "late", "changed", "commit-error"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Unix(1800000000, 0).UTC()
			state, home, bin := t.TempDir(), t.TempDir(), t.TempDir()
			ca, renew := testCA(t, state, &now)
			t.Setenv("HOME", home)
			t.Setenv("PATH", bin+":/usr/bin:/bin")
			t.Setenv("MODE", mode)
			write := func(name, script string) {
				if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nset -eu\n"+script+"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			write("ssh-keygen", "echo 'ssh-ed25519 ZmFrZQ=='")
			write("ssh-keyscan", "echo '192.0.2.2 ssh-ed25519 YWJj'")
			write("ssh", `
[ -z "${SSH_AUTH_SOCK:-}" ]
case "$*" in *StrictHostKeyChecking=yes*HostKeyAlias=switchboard-lab* ) ;; *) exit 2;; esac
case "$*" in
 *PubkeyAcceptedAlgorithms=ssh-ed25519-cert-v01@openssh.com*)
  case "$*" in *"switchboard-"*" remove") for arg do last=$arg;done;exec /bin/sh -c "$last";; esac
  case "$*" in *PubkeyAcceptedAlgorithms=ssh-ed25519-cert-v01@openssh.com*ControlMaster=no*ControlPath=none*) ;; *) exit 3;; esac
  [ "$MODE" != refused ] || exit 4
  printf 'dev\nLinux x86_64\n/home/dev\n';;
 *)
  case "$MODE:$*" in password:*PubkeyAuthentication=no*PreferredAuthentications=password*) ;; password:*) exit 5;; *" -i "*) ;; *) exit 6;; esac
  for arg do last=$arg;done
  exec /bin/sh -c "$last";;
esac`)
			cfg := Config{StateDir: state, Credentials: ca, Home: home, SetupKey: filepath.Join(bin, "synthetic")}
			m, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			old := Machine{Name: "lab", User: "dev", Host: "192.0.2.2", Port: 22, HostKey: "ssh-ed25519 YWJj", Key: cfg.SetupKey, Roots: []string{"~/work"}, DefaultHarness: "fake"}
			m.all["lab"] = &old
			if err = m.st.save(m.all); err != nil {
				t.Fatal(err)
			}
			before := snapshot(&old)
			in := AddRequest{Name: old.Name, User: old.User, Host: old.Host}
			ctx := context.Background()
			e, err := m.PrepareEnrollment(ctx, in, true)
			if err != nil {
				t.Fatal(err)
			}
			e.Actor = "phone"
			e.Deadline = now.Add(EnrollmentWindow)
			if mode == "changed" {
				write("ssh-keyscan", "echo '192.0.2.2 ssh-ed25519 ZmFrZQ=='")
			}
			if mode == "commit-error" {
				m.st.path = state
			}
			if mode == "password" || mode == "late" {
				e, err = m.StageOwner(ctx, in, "owner")
				if err != nil {
					t.Fatal(err)
				}
				if _, err = m.OwnerDecision(ctx, e.ID, "owner", "confirm", e.Fingerprint, false); err != nil {
					t.Fatal(err)
				}
				key := cfg.SetupKey
				if mode == "password" {
					key = ""
				}
				err = e.Setup(ctx, key, func() error { _, err := m.OwnerDecision(ctx, e.ID, "owner", "apply", "", false); return err }, func(added bool) error {
					if mode == "late" {
						now = now.Add(EnrollmentWindow)
					}
					_, err := m.OwnerDecision(ctx, e.ID, "owner", "commit", "", added)
					return err
				})
			} else {
				err = m.EnrollApproved(e)
			}
			file := filepath.Join(home, ".ssh", "authorized_keys")
			rules, _ := os.ReadFile(file)
			if mode != "key" && mode != "password" {
				if err == nil || len(rules) > 0 || snapshot(m.all["lab"]) != before {
					t.Fatalf("failed rollback %v %q", err, rules)
				}
				if mode == "changed" {
					if _, err = os.Stat(file); !os.IsNotExist(err) {
						t.Fatal("changed pin touched target")
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(rules) != e.Rule+" switchboard-"+e.ID+"\n" {
				t.Fatal("wrong trust")
			}
			m, err = New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			mm := m.all["lab"]
			if mm.Key != "" || mm.needsSetup() || mm.DefaultHarness != "fake" || mm.Roots[0] != "~/work" || !mm.OwnRule {
				t.Fatal("migration lost settings or kept old key")
			}
			if _, err = m.StageOwner(ctx, in, "owner"); err == nil {
				t.Fatal("duplicate")
			}
			if ok, err := m.OwnerDecision(ctx, e.ID, "owner", "resolve", "", false); !ok || err != nil {
				t.Fatal("lost commit receipt")
			}
			tr, err := m.transport(*mm)
			if err != nil {
				t.Fatal(err)
			}
			c := newConn(m, "lab")
			c.state = StateOnline
			c.tr = tr
			m.conns["lab"] = c
			now = now.Add(24 * time.Hour)
			var expired sshca.Expired
			if _, err = m.link("lab", "worker"); !errors.As(err, &expired) || m.Online("lab") {
				t.Fatal("reused expired generation")
			}
			if v, _ := m.Get("lab"); v.ErrorCode != expired.Code() || v.Reason != expired.Error() {
				t.Fatal("wrong machine state")
			}
			renew()
			if m.Online("lab") {
				t.Fatal("reused replaced generation")
			}
			delete(m.conns, "lab")
			if err = m.Remove("lab", false, false); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(file); err != nil || len(data) != 0 {
				t.Fatal("owned trust survived removal")
			}
		})
	}
}
