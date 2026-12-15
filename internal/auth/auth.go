// Package auth decides who is calling the switchboard API.
//
// Every request carries a bearer token. There are three kinds of caller:
//
//   - owner: Luiz's devices (this Mac's CLI, the iPhone). Everything.
//   - main:  the main session. Reads everything and drives workers, but
//     never answers a permission prompt, stops a session or manages devices:
//     those stay with Luiz.
//   - agent: one host agent session, which may only speak its own replies.
//
// Device tokens are random and stored only as SHA-256 hashes. A new device
// gets its token by claiming a one-time pairing code that an owner made;
// the code is short-lived, single-use, and claims stop after repeated
// misses. Agent tokens are derived from the session id with a server secret,
// so they need no storage and die with the secret.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"switchboard/internal/fsutil"
)

// Role is what a caller may do.
type Role string

const (
	Owner Role = "owner"
	Main  Role = "main"
	Agent Role = "agent"
)

// Caller is the authenticated identity of one request.
type Caller struct {
	Role             Role
	Device           string // device id (owner, main)
	Name             string
	Session          string // agent: the only session it may speak for
	MainTurn, MainOp string // validated by the server for a Main dispatch

	AssistantChannel string `json:"-"` // set only by the server for internal MCP calls
	AssistantPlan    string `json:"-"`
	AssistantTask    string `json:"-"` // checked when a turn creates an MCP request
}

// Device is one paired client.
type Device struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Role     Role      `json:"role"`
	Hash     string    `json:"hash,omitempty"` // sha256 of the token, hex
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"last_seen,omitzero"`
}

// ErrUnauthorized is returned for a missing, unknown or revoked token.
var ErrUnauthorized = errors.New("not authorized: pair this client first (switchboard pair on the server's Mac)")

const (
	codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // no 0/O, 1/I
	codeLen      = 8                                  // 40 bits
	maxMisses    = 10
	lockout      = time.Minute
)

// Store holds the devices and the pairing codes.
type Store struct {
	path string
	now  func() time.Time

	mu      sync.Mutex
	secret  []byte
	devices []*Device
	codes   map[string]pending
	misses  int
	locked  time.Time
	schema  int            // written in auth.json (0: Schema)
	extras  *fsutil.Extras // fields a newer binary wrote, kept on save
}

type pending struct {
	name    string
	role    Role
	expires time.Time
}

type file struct {
	// Schema is the shape of auth.json (Schema).
	Schema  int       `json:"schema"`
	Secret  string    `json:"secret"`
	Devices []*Device `json:"devices"`
}

// Schema is the schema of auth.json this binary writes. 0 is the shape
// from before schema numbers, the same fields; a newer one is refused
// unless forced (OpenForce).
const Schema = 1

// Open loads the store at path (auth.json), creating it on first use.
func Open(path string) (*Store, error) { return OpenForce(path, false) }

// OpenForce is Open that, when force, also takes an auth.json written by
// a newer binary (schema above Schema). A missing or corrupt auth.json
// falls back to auth.json.prev (fsutil.ReadStateFile); when both are bad
// it fails rather than make a new secret, which would unpair every device.
func OpenForce(path string, force bool) (*Store, error) {
	s := &Store{path: path, now: time.Now, codes: map[string]pending{}}
	data, err := fsutil.ReadStateFile(path, func(b []byte) error {
		if err := fsutil.ParseObject(b); err != nil {
			return err
		}
		var f file
		if err := json.Unmarshal(b, &f); err != nil {
			return err
		}
		if sec, err := base64.RawURLEncoding.DecodeString(f.Secret); err != nil || len(sec) < 32 {
			return errors.New("bad secret")
		}
		return nil
	})
	switch {
	case errors.Is(err, fs.ErrNotExist):
		s.secret = random(32)
		return s, s.save()
	case err != nil:
		return nil, err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.Schema > Schema && !force {
		return nil, fmt.Errorf("%s has schema %d, newer than this binary's %d: it was written by a newer switchboard. Run that one, or start with --force-schema to use it anyway",
			path, f.Schema, Schema)
	}
	s.schema = max(f.Schema, Schema) // a forced newer file keeps its number
	s.extras = fsutil.CollectExtras(data, &f)
	if s.secret, err = base64.RawURLEncoding.DecodeString(f.Secret); err != nil || len(s.secret) < 32 {
		return nil, fmt.Errorf("%s: bad secret", path)
	}
	s.devices = f.Devices
	if f.Schema < Schema {
		return s, s.save() // stamp the schema; nothing else changed
	}
	return s, nil
}

// Authenticate reads the bearer token of r.
func (s *Store) Authenticate(r *http.Request) (Caller, error) {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || tok == "" {
		return Caller{}, ErrUnauthorized
	}
	if rest, ok := strings.CutPrefix(tok, "sba_"); ok {
		session, mac, ok := strings.Cut(rest, ".")
		if ok && hmac.Equal([]byte(mac), []byte(s.agentMAC(session))) {
			return Caller{Role: Agent, Name: "agent " + session, Session: session}, nil
		}
		return Caller{}, ErrUnauthorized
	}
	h := hash(tok)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.devices {
		if subtle.ConstantTimeCompare([]byte(d.Hash), []byte(h)) == 1 {
			if now := s.now(); now.Sub(d.LastSeen) > 5*time.Minute {
				d.LastSeen = now
				_ = s.save()
			}
			return Caller{Role: d.Role, Device: d.ID, Name: d.Name}, nil
		}
	}
	return Caller{}, ErrUnauthorized
}

// AgentToken is the token a host agent session uses to speak its replies.
func (s *Store) AgentToken(session string) string {
	return "sba_" + session + "." + s.agentMAC(session)
}

func (s *Store) agentMAC(session string) string {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte("agent:" + session))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Issue makes a new device and returns its token (shown once, never stored).
func (s *Store) Issue(name string, role Role) (string, Device, error) {
	if role != Owner && role != Main {
		return "", Device{}, fmt.Errorf("role must be %s or %s", Owner, Main)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.issueLocked(name, role)
}

func (s *Store) issueLocked(name string, role Role) (string, Device, error) {
	tok := "sbt_" + base64.RawURLEncoding.EncodeToString(random(32))
	d := &Device{ID: "d" + hex.EncodeToString(random(3)), Name: name, Role: role, Hash: hash(tok), Created: s.now()}
	s.devices = append(s.devices, d)
	if err := s.save(); err != nil {
		s.devices = s.devices[:len(s.devices)-1]
		return "", Device{}, err
	}
	return tok, public(d), nil
}

// NewCode makes a one-time pairing code for a device named name.
func (s *Store) NewCode(name string, role Role, ttl time.Duration) (string, time.Time, error) {
	if role != Owner && role != Main {
		return "", time.Time{}, fmt.Errorf("role must be %s or %s", Owner, Main)
	}
	b := random(codeLen)
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)] // 256 % 32 == 0: unbiased
	}
	code := string(b)
	exp := s.now().Add(ttl)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropExpired()
	s.codes[code] = pending{name: name, role: role, expires: exp}
	return code, exp, nil
}

// Claim trades a pairing code for a device token. name, if set, replaces
// the name the code was made with.
func (s *Store) Claim(code, name string) (string, Device, error) {
	code = NormalizeCode(code)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if now.Before(s.locked) {
		return "", Device{}, errors.New("too many wrong pairing codes: wait a minute, then make a new one")
	}
	s.dropExpired()
	p, ok := s.codes[code]
	if !ok {
		s.misses++
		if s.misses >= maxMisses {
			// Someone may be guessing: void every open code.
			s.codes = map[string]pending{}
			s.misses = 0
			s.locked = now.Add(lockout)
		}
		return "", Device{}, errors.New("unknown or expired pairing code")
	}
	delete(s.codes, code)
	s.misses = 0
	if name = strings.TrimSpace(name); name == "" {
		name = p.name
	}
	return s.issueLocked(name, p.role)
}

// NormalizeCode accepts codes typed with spaces, dashes or lower case.
func NormalizeCode(code string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		if r >= 'a' && r <= 'z' {
			return r - 'a' + 'A'
		}
		return r
	}, code)
}

// Devices lists the paired devices, without token hashes.
func (s *Store) Devices() []Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Device, 0, len(s.devices))
	for _, d := range s.devices {
		out = append(out, public(d))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

// Revoke removes a device; its token stops working at once.
func (s *Store) Revoke(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, d := range s.devices {
		if d.ID == id {
			s.devices = append(s.devices[:i], s.devices[i+1:]...)
			return s.save()
		}
	}
	return fmt.Errorf("no device %s", id)
}

func (s *Store) dropExpired() {
	now := s.now()
	for c, p := range s.codes {
		if now.After(p.expires) {
			delete(s.codes, c)
		}
	}
}

func (s *Store) save() error {
	schema := s.schema
	if schema == 0 {
		schema = Schema
	}
	data, err := json.MarshalIndent(file{Schema: schema, Secret: base64.RawURLEncoding.EncodeToString(s.secret), Devices: s.devices}, "", "  ")
	if err != nil {
		return err
	}
	if data, err = s.extras.Merge(data); err != nil {
		return err
	}
	return fsutil.WriteStateFile(s.path, data)
}

func public(d *Device) Device {
	c := *d
	c.Hash = ""
	return c
}

func hash(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

func random(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}
