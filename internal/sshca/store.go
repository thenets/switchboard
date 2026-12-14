package sshca

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"syscall"
	"time"

	"switchboard/internal/fsutil"
)

type Binding struct {
	Device      string `json:"device"`
	Server      string `json:"server_id"`
	Fingerprint string `json:"ca_fingerprint"`
	Point       []byte `json:"point"`
}

type Request struct {
	ID       string    `json:"id"`
	Server   string    `json:"server_id"`
	Serial   uint64    `json:"serial"`
	Public   []byte    `json:"public_key"`
	Deadline time.Time `json:"deadline"`
}

type Status struct {
	Binding
	Serial  uint64     `json:"serial"`
	Expires *time.Time `json:"expires_at"`
	Needs   bool       `json:"needs_renewal"`
}

type Pair struct{ Key, Certificate, Generation string }

type generation struct {
	Request
	Hash    [32]byte
	Expiry  time.Time
	Receipt [32]byte
}

type manifest struct {
	Serial     uint64
	Active     *generation
	LastExpiry *time.Time
}

type Store struct {
	mu      sync.Mutex
	dir     string
	now     func() time.Time
	paired  func(string) bool
	binding Binding
	state   manifest
	pending *generation
	changed chan struct{}
}

var denied = errors.New("SSH signing phone not authorized")
var missing = errors.New("SSH certificate missing. Open Switchboard on the signing iPhone to renew.")

type Expired struct{ At time.Time }

func (e Expired) Error() string {
	return "SSH certificate expired at " + e.At.UTC().Format(time.RFC3339) + ". Open Switchboard on the signing iPhone and approve renewal to resume."
}

func (e Expired) Code() string { return "ssh_cert_expired" }

func randomID() string { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func write(path string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return fsutil.WriteFileAtomic(path, b)
}

func read(path string, v any) error {
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	if !secure(path, 0600) {
		return errors.New("unsafe SSH metadata")
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}

func secure(path string, mode os.FileMode) bool {
	st, e := os.Lstat(path)
	if e != nil || st.Mode() != mode {
		return false
	}
	info, ok := st.Sys().(*syscall.Stat_t)
	return ok && int(info.Uid) == os.Geteuid()
}

var serverID = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$")
var generationID = regexp.MustCompile("^[a-f0-9]{32}$")

func Open(state string, now func() time.Time, paired func(string) bool) (*Store, error) {
	s := &Store{dir: filepath.Join(state, "ssh"), now: now, paired: paired, changed: make(chan struct{})}
	if e := os.MkdirAll(s.dir, 0700); e != nil {
		return nil, e
	}
	if !secure(s.dir, os.ModeDir|0700) {
		return nil, errors.New("unsafe SSH state directory")
	}
	if e := s.loadBinding(); e != nil {
		return nil, e
	}
	if e := read(filepath.Join(s.dir, "manifest.json"), &s.state); e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	a := s.state.Active
	if a != nil {
		if !generationID.MatchString(a.ID) || a.Serial == 0 || len(a.Public) != 32 || a.Serial > s.state.Serial {
			return nil, invalid
		}
		pair := s.paths(a.ID)
		var line []byte
		if s.intact(a) {
			line, _ = os.ReadFile(pair.Certificate)
		}
		payload := bytes.TrimSuffix(line, []byte("\n"))
		expiry, e := verify(string(payload), a.Request, s.binding.Point, now(), false)
		if e != nil || !expiry.Equal(a.Expiry) || a.Server != s.binding.Server {
			if e := s.retire(); e != nil {
				return nil, e
			}
		} else if len(payload) == len(line) {
			// Existing receipts cover the phone's payload, which did not end in a newline.
			if e := fsutil.WriteFileAtomic(pair.Certificate, append(payload, '\n')); e != nil {
				return nil, e
			}
		}
	}
	s.cleanup()
	entries, e := os.ReadDir(s.dir)
	if e != nil {
		return nil, e
	}
	for _, entry := range entries {
		if generationID.MatchString(entry.Name()) && (s.state.Active == nil || entry.Name() != s.state.Active.ID) {
			if e = os.RemoveAll(filepath.Join(s.dir, entry.Name())); e != nil {
				return nil, e
			}
		}
	}
	return s, nil
}

func (s *Store) loadBinding() error {
	if s.binding.Device != "" {
		return nil
	}
	var b Binding
	if e := read(filepath.Join(s.dir, "binding.json"), &b); e != nil {
		if os.IsNotExist(e) {
			return nil
		}
		return e
	}
	if _, e := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), b.Point); e != nil || b.Device == "" || !serverID.MatchString(b.Server) || b.Fingerprint != fingerprint(caBlob(b.Point)) {
		return invalid
	}
	s.binding = b
	return nil
}

// Proposal is the public snapshot the operator compares with the phone.
func Proposal(state string) (Binding, error) {
	dir := filepath.Join(state, "ssh")
	if !secure(dir, os.ModeDir|0700) {
		return Binding{}, errors.New("unsafe SSH directory")
	}
	var p Binding
	if err := read(filepath.Join(dir, "proposal.json"), &p); err != nil {
		return Binding{}, err
	}
	if _, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), p.Point); err != nil || p.Device == "" || !serverID.MatchString(p.Server) || p.Fingerprint != fingerprint(caBlob(p.Point)) {
		return Binding{}, invalid
	}
	return p, nil
}

// Confirm runs only on the server console. Link a verified snapshot with
// no overwrite, even if another proposal or confirmation races this one.
func Confirm(state, device, fp string) error {
	dir := filepath.Join(state, "ssh")
	p, err := Proposal(state)
	if err != nil {
		return err
	}
	if device != p.Device || fp != p.Fingerprint {
		return denied
	}
	tmp := filepath.Join(dir, "confirm-"+randomID())
	if e := write(tmp, p); e != nil {
		return e
	}
	defer os.Remove(tmp)
	if e := os.Link(tmp, filepath.Join(dir, "binding.json")); e != nil {
		return e
	}
	d, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		return err
	}
	audit(dir, time.Now(), p, "enrolled", nil)
	return nil
}

func (s *Store) Propose(device string, point []byte) (Binding, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.loadBinding(); e != nil || s.binding.Device != "" || device == "" || !s.paired(device) {
		return Binding{}, denied
	}
	if _, e := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point); e != nil {
		return Binding{}, invalid
	}
	path := filepath.Join(s.dir, "proposal.json")
	p := Binding{device, uuid(), fingerprint(caBlob(point)), point}
	var old Binding
	if read(path, &old) == nil && p.Device == old.Device && p.Fingerprint == old.Fingerprint {
		return old, nil
	}
	return p, write(path, p)
}

func (s *Store) paths(id string) Pair {
	dir := filepath.Join(s.dir, id)
	return Pair{filepath.Join(dir, "id_ed25519"), filepath.Join(dir, "id_ed25519-cert.pub"), id}
}

func (s *Store) intact(a *generation) bool {
	p := s.paths(a.ID)
	if !secure(s.dir, os.ModeDir|0700) || !secure(filepath.Dir(p.Key), os.ModeDir|0700) || !secure(p.Key, 0600) || !secure(p.Certificate, 0600) {
		return false
	}
	key, e := os.ReadFile(p.Key)
	if e != nil || sha256.Sum256(key) != a.Hash {
		return false
	}
	cert, e := os.ReadFile(p.Certificate)
	return e == nil && sha256.Sum256(bytes.TrimSuffix(cert, []byte("\n"))) == a.Receipt
}

func (s *Store) save(next manifest) error {
	if e := write(filepath.Join(s.dir, "manifest.json"), next); e != nil {
		return e
	}
	if s.state.Active != next.Active {
		close(s.changed)
		s.changed = make(chan struct{})
	}
	s.state = next
	return nil
}

func (s *Store) discard(g *generation) {
	if g != nil {
		if e := os.RemoveAll(filepath.Join(s.dir, g.ID)); e != nil {
			s.audit("cleanup failed", g)
		}
	}
}

func (s *Store) retire() error {
	a := s.state.Active
	next := s.state
	next.Active = nil
	if e := s.save(next); e != nil {
		return e
	}
	event := "retired"
	if !s.now().Before(a.Expiry) {
		event = "expired"
	} else if !s.paired(s.binding.Device) {
		event = "suspended"
	}
	s.audit(event, a)
	s.discard(a)
	return nil
}

func (s *Store) cleanup() {
	now := s.now()
	suspended := s.binding.Device != "" && !s.paired(s.binding.Device)
	if p := s.pending; p != nil && (suspended || !now.Before(p.Deadline)) {
		s.audit("cancelled", p)
		s.discard(p)
		s.pending = nil
	}
	if a := s.state.Active; a != nil && (suspended || !now.Before(a.Expiry)) {
		_ = s.retire()
	}
}

// Changed closes on activation or retirement. Subscribe before resolving a pair.
func (s *Store) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

func (s *Store) Run(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.mu.Lock()
			s.cleanup()
			s.mu.Unlock()
		}
	}
}

func (s *Store) status() Status {
	st := Status{Binding: s.binding, Serial: s.state.Serial, Needs: true}
	if a := s.state.Active; a != nil && s.now().Before(a.Expiry) && s.paired(s.binding.Device) {
		st.Expires = &a.Expiry
		st.Needs = a.Expiry.Sub(s.now()) < 6*time.Hour
	}
	return st
}

func (s *Store) Status() (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.loadBinding(); e != nil {
		return Status{}, e
	}
	s.cleanup()
	if a := s.state.Active; a != nil && !s.intact(a) {
		if err := s.retire(); err != nil {
			return Status{}, err
		}
	}
	return s.status(), nil
}

func (s *Store) authorized(device string) bool {
	return s.loadBinding() == nil && device != "" && device == s.binding.Device && s.paired(device)
}

func (s *Store) Begin(device string) (Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanup()
	if !s.authorized(device) || s.state.Serial == ^uint64(0) {
		audit(s.dir, s.now(), Binding{Device: device}, "reservation refused", nil)
		return Request{}, denied
	}
	next := s.state
	next.Serial++
	if e := s.save(next); e != nil {
		return Request{}, e
	}
	s.discard(s.pending)
	s.pending = nil
	public, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		return Request{}, e
	}
	r := Request{randomID(), s.binding.Server, next.Serial, public, s.now().UTC().Truncate(time.Second).Add(5 * time.Minute)}
	data := identity(key)
	p := &generation{Request: r, Hash: sha256.Sum256(data)}
	if e = os.Mkdir(filepath.Join(s.dir, r.ID), 0700); e != nil {
		return Request{}, e
	}
	if e = fsutil.WriteFileAtomic(s.paths(r.ID).Key, data); e != nil {
		s.discard(p)
		return Request{}, e
	}
	s.pending = p
	s.audit("reserved", p)
	return r, nil
}

func (s *Store) Finish(device, id, line string) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanup()
	if !s.authorized(device) {
		audit(s.dir, s.now(), Binding{Device: device}, "upload refused", nil)
		return Status{}, denied
	}
	hash := sha256.Sum256([]byte(line))
	old := s.state.Active
	if old != nil && id == old.ID && hash == old.Receipt && s.intact(old) {
		st := s.status()
		st.Serial = old.Serial
		st.Needs = false // the activation receipt, even if renewal is now due
		return st, nil
	}
	p := s.pending
	if p == nil || p.ID != id || p.Serial != s.state.Serial {
		s.audit("stale upload", nil)
		return Status{}, denied
	}
	expiry, e := verify(line, p.Request, s.binding.Point, s.now(), true)
	if e != nil {
		s.audit("refused", p)
		return Status{}, e
	}
	if !secure(filepath.Join(s.dir, id), os.ModeDir|0700) {
		return Status{}, invalid
	}
	// OpenSSH reads public certificates as newline-terminated records.
	if e = fsutil.WriteFileAtomic(s.paths(id).Certificate, []byte(line+"\n")); e != nil {
		return Status{}, e
	}
	p.Expiry = expiry
	p.Receipt = hash
	if !s.intact(p) {
		return Status{}, invalid
	}
	next := s.state
	next.Active = p
	next.LastExpiry = &expiry
	if e = s.save(next); e != nil {
		return Status{}, e
	}
	s.pending = nil
	s.audit("activated", p)
	s.discard(old)
	return s.status(), nil
}

func (s *Store) Current(server, fp string) (Pair, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanup()
	if err := s.loadBinding(); err != nil {
		return Pair{}, err
	}
	if server == "" || server != s.binding.Server || fp != s.binding.Fingerprint || !s.paired(s.binding.Device) {
		return Pair{}, denied
	}
	if exp := s.state.LastExpiry; exp != nil && !s.now().Before(*exp) {
		return Pair{}, Expired{*exp}
	}
	a := s.state.Active
	if a == nil {
		return Pair{}, missing
	}
	if !s.now().Before(a.Expiry) {
		return Pair{}, Expired{a.Expiry}
	}
	if s.now().Before(a.Expiry.Add(-24 * time.Hour)) {
		return Pair{}, errors.New("SSH certificate not yet valid")
	}
	if !s.intact(a) {
		_ = s.retire()
		return Pair{}, missing
	}
	return s.paths(a.ID), nil
}

func (s *Store) audit(event string, g *generation) {
	audit(s.dir, s.now(), s.binding, event, g)
}

// Only structured identifiers and outcomes enter the audit stream.
func audit(dir string, now time.Time, b Binding, event string, g *generation) {
	path := filepath.Join(dir, "audit.jsonl")
	if _, err := os.Lstat(path); !os.IsNotExist(err) && !secure(path, 0600) {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	entry := map[string]any{"time": now.UTC(), "device": b.Device, "ca": b.Fingerprint, "server": b.Server, "decision": event}
	if g != nil {
		entry["request"] = g.ID
		entry["serial"] = g.Serial
		entry["expiry"] = g.Expiry
		entry["key"] = fingerprint(fields([]byte("ssh-ed25519"), g.Public))
	}
	_ = json.NewEncoder(f).Encode(entry)
}

// Now uses the same clock for enrollment deadlines and certificate validity.
func (s *Store) Now() time.Time { return s.now().UTC() }

func (s *Store) Signer(device string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.authorized(device)
}

// RecordMachine records identifiers only. Callers supply fixed decisions,
// never command output, errors or signing material.
func (s *Store) RecordMachine(decision, actor, id, name, account, hostFP, setupFP string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.dir, "audit.jsonl")
	if _, err := os.Lstat(path); !os.IsNotExist(err) && !secure(path, 0600) {
		return errors.New("unsafe SSH audit log")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	entry := map[string]any{"time": s.Now(), "decision": decision, "device": actor, "request": id, "machine": name, "account": account, "host_key": hostFP, "setup_key": setupFP, "ca": s.binding.Fingerprint, "server": s.binding.Server}
	if g := s.state.Active; g != nil {
		entry["serial"] = g.Serial
		entry["expiry"] = g.Expiry
	}
	if err = json.NewEncoder(f).Encode(entry); err != nil {
		return err
	}
	return f.Sync()
}
