// Package machines connects the server to remote machines over SSH
// (docs/machines.md): their registry, the SSH connection with its forced
// options, host-key pinning, copying sb-node, the attach protocol with
// resync on every reconnect, and the risk warnings.
package machines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"switchboard/internal/node"
	"switchboard/internal/sshca"
)

// Config sets up a Manager.
type Config struct {
	SetupKey   string // explicit setup identity, a public key when SetupAgent is set
	SetupAgent string // explicit agent socket for main-session enrollment only
	// Credentials resolves an enrolled machine's pinned server and CA.
	Credentials *sshca.Store
	StateDir    string // machines.json, known_hosts, the ControlMaster sockets
	NodeDir     string // the sb-node builds: <os>-<arch>/sb-node, SHA256SUMS, VERSION
	Home        string // the server user's home (default: $HOME)
	// SSHConfig is read for suggestions only (default ~/.ssh/config).
	SSHConfig string
	// Agents are the agent commands each machine is probed for, by agent
	// name (the supported harnesses are always probed).
	Agents map[string]string
	// OnlyAgents probes only Agents, not the supported harnesses too (tests).
	OnlyAgents bool
	// Transport makes a machine's transport (default: SSH).
	Transport func(m Machine, knownHosts, controlDir string) Transport
	Retry     time.Duration // first reconnect wait (5 s)
	MaxRetry  time.Duration // longest (60 s)
	Heartbeat time.Duration // ping interval (5 s)
	Dead      time.Duration // no news this long: lost (15 s)
	Log       *log.Logger
	// ForceSchema: take a machines.json newer than this binary
	// (serve --force-schema) instead of refusing to start.
	ForceSchema bool
}

// Manager holds the machines and their connections.
type Manager struct {
	enrollmentMu sync.Mutex
	staged       map[string]Enrollment
	applying     map[string]Enrollment // guarded by mu, one edit per target account
	cfg          Config
	st           store
	env          env
	mu           sync.Mutex
	all          map[string]*Machine
	conns        map[string]*conn
	sink         Sink
	ctl          string
}

// New loads machines.json. Nothing connects before Start.
func New(cfg Config) (*Manager, error) {
	if cfg.Home == "" {
		cfg.Home, _ = os.UserHomeDir()
	}
	if cfg.SSHConfig == "" {
		cfg.SSHConfig = filepath.Join(cfg.Home, ".ssh", "config")
	}
	if cfg.Retry == 0 {
		cfg.Retry = 5 * time.Second
	}
	if cfg.MaxRetry == 0 {
		cfg.MaxRetry = 60 * time.Second
	}
	if cfg.Heartbeat == 0 {
		cfg.Heartbeat = 5 * time.Second
	}
	if cfg.Dead == 0 {
		cfg.Dead = 15 * time.Second
	}
	dir := filepath.Join(cfg.StateDir, "machines")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	m := &Manager{cfg: cfg, st: store{path: filepath.Join(cfg.StateDir, "machines.json"), knownHosts: filepath.Join(dir, "known_hosts"), force: cfg.ForceSchema},
		env: defaultEnv(), conns: map[string]*conn{}}
	var err error
	if m.all, err = m.st.load(); err != nil {
		return nil, err
	}
	// ControlMaster sockets: a unix socket path must stay short.
	m.ctl = filepath.Join(dir, "cm")
	if len(m.ctl)+34 > 100 {
		m.ctl = filepath.Join(os.TempDir(), fmt.Sprintf("sb-cm-%d-%x", os.Getuid(), shortHash(cfg.StateDir)))
	}
	if err := os.MkdirAll(m.ctl, 0o700); err != nil {
		return nil, err
	}
	_ = os.Chmod(m.ctl, 0o700)
	if err := m.st.save(m.all); err != nil { // the known_hosts file matches the pins
		return nil, err
	}
	return m, nil
}

func shortHash(s string) uint32 {
	var h uint32 = 2166136261
	for i := 0; i < len(s); i++ {
		h = (h ^ uint32(s[i])) * 16777619
	}
	return h
}

func (m *Manager) logf(format string, args ...any) {
	if m.cfg.Log != nil {
		m.cfg.Log.Printf(format, args...)
	}
}

// Start connects every machine and keeps them connected.
func (m *Manager) Start(sink Sink) {
	m.mu.Lock()
	m.sink = sink
	names := make([]string, 0, len(m.all))
	for n := range m.all {
		names = append(names, n)
	}
	m.mu.Unlock()
	m.reportInterrupted()
	for _, n := range names {
		m.connect(n)
	}
}

// Stop disconnects everything (sessions keep running on the machines).
func (m *Manager) Stop() {
	m.mu.Lock()
	var cs []*conn
	for _, c := range m.conns {
		cs = append(cs, c)
	}
	m.conns = map[string]*conn{}
	m.mu.Unlock()
	for _, c := range cs {
		c.halt()
		c.mu.Lock()
		tr := c.tr
		c.mu.Unlock()
		if tr != nil {
			tr.Close()
		}
	}
}

func (m *Manager) connect(name string) {
	m.mu.Lock()
	if m.sink == nil || m.conns[name] != nil {
		m.mu.Unlock()
		return
	}
	c := newConn(m, name)
	m.conns[name] = c
	m.mu.Unlock()
	go c.run()
}

func (m *Manager) sinkOf() Sink {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sink
}

func (m *Manager) conn(name string) *conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.conns[name]
}

func (m *Manager) machineCopy(name string) (Machine, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mm, ok := m.all[name]
	if !ok {
		return Machine{}, false
	}
	return *mm, true
}

func (m *Manager) update(name string, fn func(*Machine)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if mm, ok := m.all[name]; ok {
		fn(mm)
		if err := m.st.save(m.all); err != nil {
			m.logf("saving machines: %v", err)
		}
	}
}

func (m *Manager) seqs(name string) map[string]uint64 {
	if s := m.sinkOf(); s != nil {
		if v := s.MachineSeqs(name); v != nil {
			return v
		}
	}
	return map[string]uint64{}
}

var errNeedsSetup = errors.New("Machine needs phone SSH setup.")

func (mm Machine) needsSetup() bool {
	return mm.SSHServer == "" || mm.SSHCA == ""
}

func (m *Manager) transport(mm Machine) (Transport, error) {
	kh := m.st.knownHosts
	if m.cfg.Transport != nil {
		return m.cfg.Transport(mm, kh, m.ctl), nil
	}
	if mm.needsSetup() || m.cfg.Credentials == nil {
		return nil, errNeedsSetup
	}
	pair, err := m.cfg.Credentials.Current(mm.SSHServer, mm.SSHCA)
	if err != nil {
		return nil, err
	}
	check := func() error {
		current, err := m.cfg.Credentials.Current(mm.SSHServer, mm.SSHCA)
		if err != nil {
			return err
		}
		if current != pair {
			return fmt.Errorf("SSH certificate replaced: %w", errLost)
		}
		return nil
	}
	return SSH{
		Name: mm.Name, Host: mm.Host, Port: mm.Port, User: mm.User,
		Key: pair.Key, Certificate: pair.Certificate, Generation: pair.Generation,
		KnownHosts: kh, ControlDir: m.ctl, check: check,
	}, nil
}

func (m *Manager) harnessNames() []string {
	set := map[string]bool{}
	for _, h := range Harnesses {
		if !m.cfg.OnlyAgents {
			set[h.Name] = true
		}
	}
	for n := range m.cfg.Agents {
		set[n] = true
	}
	var out []string
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func (m *Manager) harnessCommand(name string) string {
	if c := m.cfg.Agents[name]; c != "" {
		return c
	}
	return name
}

// ---- views ----

// View is a machine as the owner's clients see it.
type View struct {
	ErrorCode          string        `json:"error_code,omitempty"`
	Name               string        `json:"name"`
	Host               string        `json:"host"`
	Port               int           `json:"port"`
	User               string        `json:"user"`
	Key                string        `json:"key"`
	Roots              []string      `json:"roots"`
	State              string        `json:"state"`
	Reason             string        `json:"reason,omitempty"`
	LastHeard          *time.Time    `json:"last_heard,omitempty"`
	Fingerprint        string        `json:"fingerprint,omitempty"`
	PendingFingerprint string        `json:"pending_fingerprint,omitempty"`
	OS                 string        `json:"os,omitempty"`
	Arch               string        `json:"arch,omitempty"`
	NodeVersion        string        `json:"node_version,omitempty"`
	NodeCopies         int           `json:"node_copies"`
	Agents             []string      `json:"agents"`
	Harnesses          []HarnessView `json:"harnesses,omitempty"`
	DefaultHarness     string        `json:"default_harness,omitempty"`
	Git                bool          `json:"git"`
	Warnings           []Warning     `json:"warnings"`
	Unacked            int           `json:"unacked"`
	PublicKey          string        `json:"public_key,omitempty"`
	AuthorizedKeys     string        `json:"authorized_keys,omitempty"` // the file to add it to
	Probed             *time.Time    `json:"probed,omitempty"`
}

// MainView is what the main session's role may read (§2.4).
type MainView struct {
	Name           string   `json:"name"`
	State          string   `json:"state"`
	Agents         []string `json:"agents"`
	Roots          []string `json:"roots"`
	DefaultHarness string   `json:"default_harness,omitempty"`
}

func (m *Manager) view(mm *Machine) View {
	v := View{Name: mm.Name, Host: mm.Host, Port: mm.Port, User: mm.User, Key: mm.Key, Roots: mm.Roots,
		Fingerprint: mm.Fingerprint, PendingFingerprint: mm.PendingFingerprint, OS: mm.OS, Arch: mm.Arch,
		Agents: []string{}, Harnesses: harnessViews(mm), DefaultHarness: mm.DefaultHarness}
	if v.Roots == nil {
		v.Roots = []string{}
	}
	v.State = StateUntrusted
	if mm.HostKey != "" {
		v.State = StateConnecting
	}
	if c := m.conns[mm.Name]; c != nil {
		st, reason, last, copies := c.snapshot()
		v.State, v.Reason, v.NodeCopies = st, reason, copies
		if !last.IsZero() {
			v.LastHeard = &last
		}
		c.mu.Lock()
		v.NodeVersion = c.installed
		c.mu.Unlock()
	}
	if mm.Probe != nil {
		v.Git = mm.Probe.Git
		t := mm.Probe.Time
		v.Probed = &t
		for _, h := range mm.Probe.Harnesses {
			if h.Found {
				v.Agents = append(v.Agents, h.Name)
			}
		}
	}
	v.Warnings = warnings(mm, v.State, m.env)
	if v.Warnings == nil {
		v.Warnings = []Warning{}
	}
	for _, w := range v.Warnings {
		if !w.Acked && !w.CantTell {
			v.Unacked++
		}
	}
	if m.cfg.Credentials != nil {
		if err := m.credentialError(*mm); err != nil {
			v.State, v.Reason = StateError, err.Error()
			var exp sshca.Expired
			if errors.As(err, &exp) {
				v.ErrorCode = exp.Code()
			}
		}
		return v
	}
	if mm.Key != "" && mm.SSHServer == "" {
		v.PublicKey, _ = PublicKey(mm.Key)
	}
	v.AuthorizedKeys = "~/.ssh/authorized_keys"
	if mm.User == "root" {
		v.AuthorizedKeys = "/root/.ssh/authorized_keys"
	}
	return v
}

// List is every machine, by name.
func (m *Manager) List() []View {
	m.mu.Lock()
	defer m.mu.Unlock()
	names := make([]string, 0, len(m.all))
	for n := range m.all {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]View, 0, len(names))
	for _, n := range names {
		out = append(out, m.view(m.all[n]))
	}
	return out
}

// ListMain is the main session's read-only list.
func (m *Manager) ListMain() []MainView {
	out := []MainView{}
	for _, v := range m.List() {
		out = append(out, MainView{Name: v.Name, State: v.State, Agents: v.Agents, Roots: v.Roots, DefaultHarness: v.DefaultHarness})
	}
	return out
}

// Get is one machine.
func (m *Manager) Get(name string) (View, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mm, ok := m.all[name]
	if !ok {
		return View{}, fmt.Errorf("no machine %q", name)
	}
	return m.view(mm), nil
}

// Known says whether a machine of that name exists.
func (m *Manager) Known(name string) bool {
	_, ok := m.machineCopy(name)
	return ok
}

// ---- add, edit, trust, check, ack, remove ----

// AddRequest is POST /machines.
type AddRequest struct {
	Name  string   `json:"name"`
	Host  string   `json:"host"`
	Port  int      `json:"port"`
	User  string   `json:"user"`
	Key   string   `json:"key"` // "" = the server user's default key
	Roots []string `json:"roots"`
	// JournalCap in bytes (0: 500 MiB).
	JournalCap int64 `json:"journal_cap"`
}

func (m *Manager) resolveKey(key string) (string, bool, error) {
	// The legacy add/edit form cannot authorize an account for the phone CA.
	if m.cfg.Credentials != nil {
		return "", false, errors.New("machine needs phone SSH enrollment")
	}
	def := DefaultKey(m.cfg.Home)
	if key == "" {
		if def == "" {
			return "", false, errors.New("the server's user has no default SSH key (~/.ssh/id_ed25519, id_ecdsa or id_rsa): give a custom key with --key")
		}
		key = def
	}
	if strings.HasPrefix(key, "~/") {
		key = filepath.Join(m.cfg.Home, key[2:])
	}
	if !filepath.IsAbs(key) {
		return "", false, fmt.Errorf("a key is an absolute path on the server: %q", key)
	}
	if err := CheckKey(key); err != nil {
		return "", false, err
	}
	isDefault := false
	for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
		if key == filepath.Join(m.cfg.Home, ".ssh", n) {
			isDefault = true
		}
	}
	return key, isDefault, nil
}

// Add saves a new machine and fetches its host key for the user to check
// (W7). Nothing connects until the key is trusted.
func (m *Manager) Add(req AddRequest) (View, error) {
	mm := &Machine{Name: req.Name, Host: strings.TrimSpace(req.Host), Port: req.Port, User: req.User,
		Roots: req.Roots, JournalCap: req.JournalCap, Added: time.Now()}
	if err := validate(mm); err != nil {
		return View{}, err
	}
	key, isDef, err := m.resolveKey(req.Key)
	if err != nil {
		return View{}, err
	}
	mm.Key, mm.KeyDefault = key, isDef
	m.mu.Lock()
	if _, ok := m.all[mm.Name]; ok {
		m.mu.Unlock()
		return View{}, fmt.Errorf("a machine is already named %q", mm.Name)
	}
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if k, err := Keyscan(ctx, mm.Host, mm.Port); err == nil {
		mm.PendingKey, mm.PendingFingerprint = k.String(), k.Fingerprint()
	} else {
		m.logf("machine %s: %v", mm.Name, err)
	}
	m.mu.Lock()
	if _, ok := m.all[mm.Name]; ok {
		m.mu.Unlock()
		return View{}, fmt.Errorf("a machine is already named %q", mm.Name)
	}
	m.all[mm.Name] = mm
	err = m.st.save(m.all)
	v := m.view(mm)
	m.mu.Unlock()
	if err != nil {
		return View{}, err
	}
	m.connect(mm.Name)
	return v, nil
}

// EditRequest is POST /machines/{name}: a nil field keeps its value.
type EditRequest struct {
	Host       *string   `json:"host"`
	Port       *int      `json:"port"`
	User       *string   `json:"user"`
	Key        *string   `json:"key"`
	Roots      *[]string `json:"roots"`
	JournalCap *int64    `json:"journal_cap"`
	// DefaultHarness: the agent sessions here run when none is named; ""
	// clears it. Changing only this doesn't reconnect the machine.
	DefaultHarness *string `json:"default_harness"`
}

// Edit changes a machine and reconnects it.
func (m *Manager) Edit(name string, req EditRequest) (View, error) {
	cur, ok := m.machineCopy(name)
	if !ok {
		return View{}, fmt.Errorf("no machine %q", name)
	}
	next := cur
	if !cur.needsSetup() && ((req.Host != nil && *req.Host != cur.Host) || (req.User != nil && *req.User != cur.User) || (req.Port != nil && *req.Port != cur.Port)) {
		return View{}, errors.New("a different SSH account requires new enrollment")
	}
	if req.Host != nil {
		next.Host = strings.TrimSpace(*req.Host)
	}
	if req.Port != nil {
		next.Port = *req.Port
	}
	if req.User != nil {
		next.User = *req.User
	}
	if req.Roots != nil {
		next.Roots = *req.Roots
	}
	if req.JournalCap != nil {
		next.JournalCap = *req.JournalCap
	}
	onlyDefault := req.DefaultHarness != nil && req.Host == nil && req.Port == nil && req.User == nil &&
		req.Key == nil && req.Roots == nil && req.JournalCap == nil
	if req.DefaultHarness != nil {
		h := strings.TrimSpace(*req.DefaultHarness)
		if h != "" && !m.knownHarness(h) {
			return View{}, fmt.Errorf("no harness %q (have: %s)", h, strings.Join(m.harnessNames(), ", "))
		}
		next.DefaultHarness = h
	}
	if err := validate(&next); err != nil {
		return View{}, err
	}
	if req.Key != nil {
		if next.SSHServer != "" {
			return View{}, errors.New("enrolled machine uses phone SSH")
		}
		key, isDef, err := m.resolveKey(*req.Key)
		if err != nil {
			return View{}, err
		}
		next.Key, next.KeyDefault = key, isDef
	}
	m.mu.Lock()
	if onlyDefault {
		// Keep what the connection learnt meanwhile (the probe); only
		// the default changes.
		if cur := m.all[name]; cur != nil {
			cur.DefaultHarness = next.DefaultHarness
			next = *cur
		}
	}
	m.all[name] = &next
	err := m.st.save(m.all)
	m.mu.Unlock()
	if err != nil {
		return View{}, err
	}
	if !onlyDefault {
		m.reconnect(name)
	}
	return m.Get(name)
}

func (m *Manager) knownHarness(name string) bool {
	for _, n := range m.harnessNames() {
		if n == name {
			return true
		}
	}
	return false
}

// reconnect drops the machine's connection (its ControlMaster too, so
// the next one checks the host key again) and makes a new one. Sessions
// there keep running; they are stale for the moment it takes.
func (m *Manager) reconnect(name string) {
	m.mu.Lock()
	c := m.conns[name]
	delete(m.conns, name)
	m.mu.Unlock()
	copies := 0
	if c != nil {
		c.halt()
		c.mu.Lock()
		tr := c.tr
		copies = c.copies
		c.mu.Unlock()
		if tr != nil {
			tr.Close()
		}
	}
	m.connect(name)
	if n := m.conn(name); n != nil { // the count is per server run, not per connection
		n.mu.Lock()
		n.copies += copies
		n.mu.Unlock()
	}
}

// Trust pins the host key the user checked (W7), or the new one after a
// change (W8). fingerprint must be the one the user was shown.
func (m *Manager) Trust(name, fingerprint string) (View, error) {
	mm, ok := m.machineCopy(name)
	if !ok {
		return View{}, fmt.Errorf("no machine %q", name)
	}
	if mm.PendingKey == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		k, err := Keyscan(ctx, mm.Host, mm.Port)
		cancel()
		if err != nil {
			return View{}, err
		}
		if k.String() == mm.HostKey {
			return m.Get(name) // already trusted
		}
		m.update(name, func(x *Machine) { x.PendingKey, x.PendingFingerprint = k.String(), k.Fingerprint() })
		return View{}, fmt.Errorf("the host key of %s is %s: check it, then trust that fingerprint", name, k.Fingerprint())
	}
	if strings.TrimSpace(fingerprint) != mm.PendingFingerprint {
		return View{}, fmt.Errorf("the fingerprint to trust is %s, not %q", mm.PendingFingerprint, fingerprint)
	}
	m.update(name, func(x *Machine) {
		x.HostKey, x.Fingerprint = x.PendingKey, x.PendingFingerprint
		x.PendingKey, x.PendingFingerprint = "", ""
	})
	if c := m.conn(name); c != nil {
		c.kick()
	}
	m.connect(name)
	return m.Get(name)
}

// Check connects (if it isn't), updates sb-node and probes again, then
// returns the machine. It waits up to timeout for the result.
func (m *Manager) Check(name string, timeout time.Duration) (View, error) {
	if !m.Known(name) {
		return View{}, fmt.Errorf("no machine %q", name)
	}
	before := time.Now()
	m.reconnect(name)
	c := m.conn(name)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
		mm, _ := m.machineCopy(name)
		st := StateConnecting
		if c != nil {
			st, _, _, _ = c.snapshot()
		}
		switch st {
		case StateOnline:
			if mm.Probe != nil && mm.Probe.Time.After(before) {
				return m.Get(name)
			}
			if time.Since(before) > 2*time.Minute {
				return m.Get(name)
			}
		case StateConnecting:
		default:
			if time.Since(before) > 2*time.Second {
				return m.Get(name)
			}
		}
	}
	return m.Get(name)
}

// Ack acknowledges a warning.
func (m *Manager) Ack(name, id string) (View, error) {
	if !m.Known(name) {
		return View{}, fmt.Errorf("no machine %q", name)
	}
	m.update(name, func(x *Machine) {
		if !x.acked(id) {
			x.Acked = append(x.Acked, id)
		}
	})
	return m.Get(name)
}

// ErrOffline: the machine can't be reached, so nothing there can be
// stopped or removed now (§2.2).
var ErrOffline = errors.New("can't reach the machine, so nothing there can be stopped or removed now; remove only its configuration with uninstall=0")

// Remove takes a machine off the server (§2.2): it stops using it; with
// uninstall, sb-node stops its sessions and removes its layer (and with
// deleteLogs the whole folder); then its configuration goes.
func (m *Manager) Remove(name string, uninstall, deleteLogs bool) error {
	mm, ok := m.machineCopy(name)
	if !ok {
		return fmt.Errorf("no machine %q", name)
	}
	c := m.conn(name)
	if uninstall {
		if c == nil {
			return ErrOffline
		}
		c.mu.Lock()
		online, tr, bin := c.state == StateOnline, c.tr, c.bin
		c.mu.Unlock()
		if !online || tr == nil || bin == "" {
			return ErrOffline
		}
		args := []string{bin, "uninstall"}
		if deleteLogs {
			args = append(args, "--delete-logs")
		}
		c.closeLinks()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		_, err := tr.Run(ctx, args)
		cancel()
		if err != nil {
			return fmt.Errorf("uninstalling on %s: %w", name, err)
		}
	}
	if c != nil {
		c.halt()
		c.mu.Lock()
		tr := c.tr
		c.mu.Unlock()
		if tr != nil {
			tr.Close()
		}
	}
	m.mu.Lock()
	delete(m.conns, name)
	delete(m.all, name)
	err := m.st.save(m.all)
	if err != nil {
		m.all[name] = &mm
	}
	m.mu.Unlock()
	if err != nil {
		m.connect(name)
		return err
	}
	if mm.OwnRule && mm.EnrollmentID != "" {
		m.removeTrust(mm)
	}
	return nil
}

// Suggestions are the server's SSH config hosts (§2.1).
func (m *Manager) Suggestions() []Suggestion { return Suggest(m.cfg.SSHConfig, m.cfg.Home) }

// ---- what the server's sessions need ----

func (m *Manager) credentialError(mm Machine) error {
	if m.cfg.Credentials == nil {
		return nil
	}
	if mm.needsSetup() {
		return errNeedsSetup
	}
	_, err := m.cfg.Credentials.Current(mm.SSHServer, mm.SSHCA)
	return err
}
func (m *Manager) CredentialError(name string) error {
	mm, ok := m.machineCopy(name)
	if !ok {
		return nil
	}
	return m.credentialError(mm)
}

// Online says whether the machine is attached now.
func (m *Manager) Online(name string) bool {
	c := m.conn(name)
	if c == nil {
		return false
	}
	c.mu.Lock()
	st, tr := c.state, c.tr
	c.mu.Unlock()
	if ssh, ok := tr.(SSH); ok && ssh.valid() != nil {
		return false
	}
	return st == StateOnline
}

// State is the machine's state and when it was last heard from.
func (m *Manager) State(name string) (string, time.Time) {
	c := m.conn(name)
	if c == nil {
		if m.Known(name) {
			return StateUntrusted, time.Time{}
		}
		return "", time.Time{}
	}
	st, _, last, _ := c.snapshot()
	return st, last
}

// Roots are the machine's folder roots.
func (m *Manager) Roots(name string) []string {
	mm, _ := m.machineCopy(name)
	return mm.Roots
}

// Exe is sb-node's path on the machine, for the agents' `speak`.
func (m *Manager) Exe(name string) string {
	c := m.conn(name)
	if c == nil {
		return "sb-node"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.bin == "" {
		return "sb-node"
	}
	return c.bin
}

// HasAgent says whether the agent's command was found on the machine.
func (m *Manager) HasAgent(name, agent string) error {
	mm, ok := m.machineCopy(name)
	if !ok {
		return fmt.Errorf("no machine %q", name)
	}
	if mm.Probe == nil {
		return fmt.Errorf("%s hasn't been probed yet", name)
	}
	for _, h := range mm.Probe.Harnesses {
		if h.Name == agent {
			if h.Found {
				return nil
			}
			if doc, ok := harnessDoc(agent); ok {
				return fmt.Errorf("%s isn't installed for %s on %s (%s)", doc.Display, mm.User, mm.Name, doc.Link)
			}
			return fmt.Errorf("%s isn't installed for %s on %s", agent, mm.User, mm.Name)
		}
	}
	return fmt.Errorf("%s isn't known on %s: check the machine again", agent, mm.Name)
}

// CheckDir asks sb-node whether dir may hold a session, and returns it cleaned.
func (m *Manager) CheckDir(name, dir, agent string) (string, error) {
	l, err := m.link(name, "")
	if err != nil {
		return "", err
	}
	r, err := l.request(&node.Msg{Op: "checkdir", Dir: dir, Roots: m.Roots(name),
		Harness: &node.Harness{Name: agent, Command: m.harnessCommand(agent)}}, 15*time.Second)
	if err != nil {
		return "", err
	}
	if r.Harness != nil && !r.Harness.Found {
		return "", fmt.Errorf("%s could not run on %s. Check its installation and PATH, then check the machine again", agent, name)
	}
	return r.Dir, nil
}

// Folders lists a machine's candidate folders (GET /folders?machine=).
func (m *Manager) Folders(name string) ([]node.Folder, error) {
	if !m.Known(name) {
		return nil, fmt.Errorf("no machine %q", name)
	}
	l, err := m.link(name, "")
	if err != nil {
		return nil, err
	}
	r, err := l.request(&node.Msg{Op: "folders", Roots: m.Roots(name)}, 30*time.Second)
	if err != nil {
		return nil, err
	}
	if r.Folders == nil {
		return []node.Folder{}, nil
	}
	return r.Folders, nil
}

func (m *Manager) link(name, session string) (*link, error) {
	c := m.conn(name)
	if c == nil {
		if !m.Known(name) {
			return nil, fmt.Errorf("no machine %q", name)
		}
		return nil, fmt.Errorf("%s is not connected: %w", name, errLost)
	}
	return c.linkFor(session)
}

// git runs `sb-node git ...` on the machine.
func (m *Manager) git(name string, args []string, out any) error {
	c := m.conn(name)
	if c == nil {
		return fmt.Errorf("%s is not connected", name)
	}
	c.mu.Lock()
	online, tr, bin := c.state == StateOnline, c.tr, c.bin
	c.mu.Unlock()
	if !online {
		return fmt.Errorf("%s is not connected", name)
	}
	full := []string{bin, "git", args[0]}
	for _, r := range m.Roots(name) {
		full = append(full, "--root", r)
	}
	full = append(full, args[1:]...)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	b, err := tr.Run(ctx, full)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// GitClone makes a channel's clone of repo on the machine: dir and branch,
// or repo itself and "" when it isn't a git repo.
func (m *Manager) GitClone(name, repo, channel string) (dir, branch string, err error) {
	var r struct{ Dir, Branch string }
	if err := m.git(name, []string{"clone", repo, channel}, &r); err != nil {
		return "", "", err
	}
	return r.Dir, r.Branch, nil
}

// GitMerge merges a channel's branch into its repo on the machine.
func (m *Manager) GitMerge(name, repo, dir, branch string) (string, error) {
	var r struct{ Result string }
	err := m.git(name, []string{"merge", repo, dir, branch}, &r)
	return r.Result, err
}

// GitRemove deletes a channel's clone on the machine unless something
// would be lost; then it says why.
func (m *Manager) GitRemove(name, repo, dir, branch string) (string, error) {
	var r struct{ Why string }
	err := m.git(name, []string{"remove", repo, dir, branch}, &r)
	return r.Why, err
}
