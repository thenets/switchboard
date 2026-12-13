package machines

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"switchboard/internal/node"
)

// Machine states (§7).
const (
	StateUntrusted      = "not trusted"      // no pinned host key yet (W7)
	StateConnecting     = "connecting"       // first connection in progress
	StateOnline         = "online"           // attached, heartbeat fresh
	StateReconnecting   = "reconnecting"     // lost; retrying with backoff
	StateKeyRefused     = "key refused"      // the machine doesn't take our key
	StateHostKeyChanged = "host key changed" // W8: stopped until the new key is trusted
	StateUnsupported    = "unsupported"      // Windows, for now
	StateError          = "error"            // something else, with the reason
)

// Sink is the server side of the records and states a machine sends.
type Sink interface {
	// MachineSeqs: the sessions on machine whose records the server still
	// wants, with the last seq it stored for each (keyed by terminal name).
	MachineSeqs(machine string) map[string]uint64
	// MachineRecords stores records of one session, exactly once, and
	// returns the last seq stored (what sb-node may trim to).
	MachineRecords(machine, session string, recs []node.Record) uint64
	// MachineGone: sessions no daemon on the machine knows any more.
	MachineGone(machine string, sessions []string)
	// MachineEvent: kind "lost" (once per loss), "back" (once, after a
	// resync), or "state" (any other change), with a line to show.
	MachineEvent(machine, kind, text string)
}

var errLost = errors.New("connection lost")

// ErrUnreachable is in every error that only says the machine can't be
// reached right now (not connected, connection lost, no answer). The
// server makes such work wait instead of failing it (§7).
var ErrUnreachable = errLost

// conn keeps one machine connected: it detects, copies sb-node, attaches
// every daemon there and follows their records, and reconnects forever.
type conn struct {
	m    *Manager
	name string

	mu        sync.Mutex
	state     string
	reason    string
	lastHeard time.Time
	lostSent  bool
	tr        Transport
	home      string
	bin       string
	links     []*link
	owner     map[string]*link
	copies    int
	installed string

	poke    chan struct{}
	stop    chan struct{}
	stopped bool
	done    chan struct{}
}

func newConn(m *Manager, name string) *conn {
	return &conn{m: m, name: name, state: StateConnecting, poke: make(chan struct{}, 1),
		stop: make(chan struct{}), done: make(chan struct{}), owner: map[string]*link{}}
}

func (c *conn) kick() {
	select {
	case c.poke <- struct{}{}:
	default:
	}
}

func (c *conn) halt() {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	c.stopped = true
	close(c.stop)
	c.mu.Unlock()
	<-c.done
}

func (c *conn) snapshot() (state, reason string, last time.Time, copies int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state, c.reason, c.lastHeard, c.copies
}

func (c *conn) setState(state, reason string) {
	c.mu.Lock()
	changed := c.state != state || c.reason != reason
	c.state, c.reason = state, reason
	lost := false
	if state == StateReconnecting && !c.lostSent {
		c.lostSent, lost = true, true
	}
	c.mu.Unlock()
	sink := c.m.sinkOf()
	if sink == nil {
		return
	}
	switch {
	case lost:
		sink.MachineEvent(c.name, "lost", c.name+": connection lost")
	case changed:
		text := c.name + ": " + state
		if reason != "" {
			text += " (" + reason + ")"
		}
		sink.MachineEvent(c.name, "state", text)
	}
}

func (c *conn) run() {
	defer close(c.done)
	backoff := c.m.cfg.Retry
	for {
		var changed <-chan struct{}
		if store := c.m.cfg.Credentials; store != nil {
			changed = store.Changed()
		}
		err := c.session(changed)
		select {
		case <-c.stop:
			c.closeLinks()
			return
		default:
		}
		c.closeLinks()
		wait := backoff
		state, _, _, _ := c.snapshot()
		switch state {
		case StateReconnecting:
			backoff = min(backoff*2, c.m.cfg.MaxRetry)
		case StateOnline: // came back after being online: start over
			backoff = c.m.cfg.Retry
		default: // needs the user (trust, a key): try now and then
			wait = c.m.cfg.MaxRetry
		}
		if errors.Is(err, errLost) {
			wait = c.m.cfg.Retry
			backoff = c.m.cfg.Retry
		}
		select {
		case <-c.stop:
			return
		case <-c.poke:
			backoff = c.m.cfg.Retry
		case <-changed:
		case <-time.After(wait):
		}
	}
}

// classify turns a failed SSH step into the machine's state.
func (c *conn) fail(err error) error {
	msg := err.Error()
	var se *SSHError
	if errors.As(err, &se) {
		msg = se.Error()
	}
	switch {
	case strings.Contains(msg, "REMOTE HOST IDENTIFICATION HAS CHANGED") || strings.Contains(msg, "Host key verification failed"):
		c.hostKeyChanged()
		c.setState(StateHostKeyChanged, "the machine's host key is not the one you trusted")
	case strings.Contains(msg, "Permission denied"):
		c.setState(StateKeyRefused, "the machine doesn't accept the chosen key")
	case errors.As(err, &se) || errors.Is(err, errLost) || errors.Is(err, context.DeadlineExceeded):
		c.setState(StateReconnecting, firstLine(msg))
	default:
		c.setState(StateError, firstLine(msg))
	}
	return err
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// hostKeyChanged scans the key the machine offers now, to show beside the
// pinned one and trust if the user says so (W8).
func (c *conn) hostKeyChanged() {
	m, ok := c.m.machineCopy(c.name)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	k, err := Keyscan(ctx, m.Host, m.Port)
	if err != nil {
		return
	}
	c.m.update(c.name, func(mm *Machine) {
		if k.String() != mm.HostKey {
			mm.PendingKey, mm.PendingFingerprint = k.String(), k.Fingerprint()
		}
	})
}

// session connects once and serves until the connection is lost.
func (c *conn) session(changed <-chan struct{}) error {
	m, ok := c.m.machineCopy(c.name)
	if !ok {
		return errors.New("removed")
	}
	if c.m.cfg.Credentials != nil && m.needsSetup() {
		return c.fail(errNeedsSetup)
	}
	if m.HostKey == "" {
		c.setState(StateUntrusted, "trust its host key first (switchboard machines trust "+m.Name+")")
		return errors.New("not trusted")
	}
	tr, err := c.m.transport(m)
	if err != nil {
		return c.fail(err)
	}
	if st, _, _, _ := c.snapshot(); st != StateReconnecting {
		c.setState(StateConnecting, "")
	}
	c.mu.Lock()
	c.tr = tr
	c.mu.Unlock()
	if c.m.cfg.Credentials != nil {
		defer tr.Close()
		defer c.closeLinks()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	out, err := tr.Shell(ctx, `uname -sm && printf '%s\n' "$HOME"`)
	cancel()
	if err != nil {
		var se *SSHError
		if errors.As(err, &se) && se.Err != nil && !strings.Contains(se.Stderr, "Permission denied") &&
			!strings.Contains(se.Stderr, "Host key") && !strings.Contains(se.Stderr, "IDENTIFICATION") &&
			!strings.Contains(se.Stderr, "onnect") && !strings.Contains(se.Stderr, "resolve") && !strings.Contains(se.Stderr, "timed out") {
			// Maybe Windows: its shell is cmd.exe (§5.3 step 1).
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			w, werr := tr.Shell(ctx, `cmd /c echo %PROCESSOR_ARCHITECTURE%`)
			cancel()
			if werr == nil && (strings.Contains(string(w), "AMD64") || strings.Contains(string(w), "ARM64")) {
				c.setState(StateUnsupported, "Windows machines come in a later phase")
				return errors.New("windows")
			}
		}
		return c.fail(err)
	}
	osName, arch, home, err := parseUname(string(out))
	if err != nil {
		c.setState(StateUnsupported, err.Error())
		return err
	}
	c.m.update(c.name, func(mm *Machine) { mm.OS, mm.Arch = osName, arch })

	bin, err := c.install(tr, osName, arch, home)
	if err != nil {
		return c.fail(err)
	}
	c.mu.Lock()
	c.home, c.bin = home, bin
	c.mu.Unlock()
	capArg := fmt.Sprintf("--cap=%d", m.JournalCap)
	if m.JournalCap <= 0 {
		capArg = fmt.Sprintf("--cap=%d", int64(node.DefaultCap))
	}
	ctx, cancel = context.WithTimeout(context.Background(), 30*time.Second)
	_, err = tr.Run(ctx, []string{bin, "start", capArg})
	cancel()
	if err != nil {
		return c.fail(fmt.Errorf("starting sb-node on %s: %w", m.Name, err))
	}
	if err := c.probe(tr, bin, m); err != nil {
		return c.fail(err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 15*time.Second)
	out, err = tr.Run(ctx, []string{bin, "daemons"})
	cancel()
	if err != nil {
		return c.fail(err)
	}
	var daemons []node.DaemonInfo
	_ = json.Unmarshal(out, &daemons)

	seqs := c.m.seqs(c.name)
	cur, err := c.attach(tr, bin, seqs, true)
	if err != nil {
		return c.fail(err)
	}
	for _, d := range daemons {
		if d.Version == node.Version || !node.SafeVersion(d.Version) {
			continue
		}
		old := path.Join(home, ".switchboard", "bin", d.Version, "sb-node")
		if _, err := c.attach(tr, old, seqs, false); err != nil {
			return c.fail(fmt.Errorf("attaching sb-node %s: %w", d.Version, err))
		}
	}
	select {
	case <-changed:
		return c.fail(errLost)
	default:
	}
	c.reportGone(seqs)

	c.mu.Lock()
	c.lastHeard = time.Now()
	back := c.lostSent
	c.lostSent = false
	c.mu.Unlock()
	c.setState(StateOnline, "")
	if back {
		if s := c.m.sinkOf(); s != nil {
			s.MachineEvent(c.name, "back", c.name+": back, resynced")
		}
	}
	return c.follow(cur, tr, bin, seqs, changed)
}

func parseUname(out string) (osName, arch, home string, err error) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 2 {
		return "", "", "", fmt.Errorf("unexpected answer to uname: %q", out)
	}
	f := strings.Fields(lines[0])
	if len(f) < 2 {
		return "", "", "", fmt.Errorf("unexpected answer to uname: %q", lines[0])
	}
	switch f[0] {
	case "Linux":
		osName = "linux"
	case "Darwin":
		osName = "darwin"
	default:
		return "", "", "", fmt.Errorf("%s machines are not supported", f[0])
	}
	switch f[1] {
	case "x86_64", "amd64":
		arch = "amd64"
	case "aarch64", "arm64":
		arch = "arm64"
	default:
		return "", "", "", fmt.Errorf("%s on %s is not supported", f[0], f[1])
	}
	home = strings.TrimSpace(lines[len(lines)-1])
	if !strings.HasPrefix(home, "/") {
		return "", "", "", fmt.Errorf("unexpected home folder %q", home)
	}
	return osName, arch, home, nil
}

// install puts this server's sb-node on the machine if it's missing or a
// different version: copied to a temporary name, its SHA-256 checked
// there, then renamed into place (§5.3).
func (c *conn) install(tr Transport, osName, arch, home string) (string, error) {
	want := node.Version
	if !node.SafeVersion(want) {
		return "", fmt.Errorf("the server's version %q can't name a folder", want)
	}
	base := path.Join(home, ".switchboard")
	bin := path.Join(base, "bin", want, "sb-node")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	out, err := tr.Run(ctx, []string{bin, "version"})
	cancel()
	if err == nil && strings.TrimSpace(string(out)) == want {
		c.mu.Lock()
		c.installed = want
		c.mu.Unlock()
		return bin, nil
	}
	local, sum, err := c.m.localBuild(osName, arch)
	if err != nil {
		return "", err
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	tmp := bin + ".tmp-" + hex.EncodeToString(b)
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if _, err := tr.Run(ctx, []string{"mkdir", "-p", path.Dir(bin)}); err != nil {
		return "", err
	}
	_, _ = tr.Run(ctx, []string{"chmod", "700", base})
	if err := tr.Upload(ctx, local, tmp); err != nil {
		return "", fmt.Errorf("copying sb-node: %w", err)
	}
	got, err := tr.Shell(ctx, fmt.Sprintf("(sha256sum %[1]s 2>/dev/null || shasum -a 256 %[1]s) | cut -d' ' -f1", ShellQuote(tmp)))
	if err != nil || strings.TrimSpace(string(got)) != sum {
		_, _ = tr.Run(ctx, []string{"rm", "-f", tmp})
		return "", fmt.Errorf("the copy of sb-node on %s doesn't match its SHA-256: not using it", c.name)
	}
	if _, err := tr.Run(ctx, []string{"chmod", "755", tmp}); err != nil {
		return "", err
	}
	if _, err := tr.Run(ctx, []string{"mv", "-f", tmp, bin}); err != nil {
		return "", err
	}
	c.mu.Lock()
	c.copies++
	c.installed = want
	c.mu.Unlock()
	c.m.logf("machine %s: copied sb-node %s (%s-%s)", c.name, want, osName, arch)
	if s := c.m.sinkOf(); s != nil {
		s.MachineEvent(c.name, "state", fmt.Sprintf("%s: copied sb-node %s", c.name, want))
	}
	return bin, nil
}

func (c *conn) probe(tr Transport, bin string, m Machine) error {
	args := []string{bin, "probe"}
	for _, n := range c.m.harnessNames() {
		args = append(args, "--harness", n+"="+c.m.harnessCommand(n))
	}
	for _, r := range m.Roots {
		args = append(args, "--root", r)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	out, err := tr.Run(ctx, args)
	if err != nil {
		return fmt.Errorf("probing %s: %w", m.Name, err)
	}
	var p node.Probe
	if err := json.Unmarshal(out, &p); err != nil {
		return fmt.Errorf("probing %s: %w", m.Name, err)
	}
	c.m.update(c.name, func(mm *Machine) { mm.Probe = &p })
	return nil
}

// reportGone tells the server about sessions no daemon serves any more.
func (c *conn) reportGone(seqs map[string]uint64) {
	c.mu.Lock()
	var gone []string
	for id := range seqs {
		if c.owner[id] == nil {
			gone = append(gone, id)
		}
	}
	c.mu.Unlock()
	if len(gone) > 0 {
		if s := c.m.sinkOf(); s != nil {
			s.MachineGone(c.name, gone)
		}
	}
}

// follow keeps the heartbeat until the current daemon's link drops. An
// older daemon that exits hands its ended sessions to the current one.
func (c *conn) follow(cur *link, tr Transport, bin string, seqs map[string]uint64, changed <-chan struct{}) error {
	beat := time.NewTicker(c.m.cfg.Heartbeat)
	defer beat.Stop()
	for {
		select {
		case <-c.stop:
			return nil
		case <-changed:
			return c.fail(errLost)
		case <-cur.dead:
			return c.fail(errLost)
		case <-c.poke:
			// Check again: re-probe in place.
			if m, ok := c.m.machineCopy(c.name); ok {
				_ = c.probe(tr, bin, m)
			}
		case <-beat.C:
			go func() { _, _ = cur.request(&node.Msg{Op: "ping"}, c.m.cfg.Dead) }()
			if time.Since(cur.lastFrame()) > c.m.cfg.Dead {
				return c.fail(errLost)
			}
			c.mu.Lock()
			c.lastHeard = cur.lastFrame()
			var orphans map[string]uint64
			var keep []*link
			for _, l := range c.links {
				select {
				case <-l.dead:
					for id, o := range c.owner {
						if o == l {
							delete(c.owner, id)
							if orphans == nil {
								orphans = map[string]uint64{}
							}
							orphans[id] = 0
						}
					}
					continue
				default:
				}
				keep = append(keep, l)
			}
			c.links = keep
			c.mu.Unlock()
			if orphans != nil {
				all := c.m.seqs(c.name)
				for id := range orphans {
					if seq, wanted := all[id]; wanted {
						orphans[id] = seq
					} else {
						delete(orphans, id) // the server has all of it
					}
				}
				if len(orphans) > 0 {
					if _, err := c.attach(tr, bin, orphans, true); err == nil {
						c.reportGone(orphans)
					}
				}
			}
		}
	}
}

func (c *conn) closeLinks() {
	c.mu.Lock()
	links := c.links
	c.links, c.owner = nil, map[string]*link{}
	c.mu.Unlock()
	for _, l := range links {
		l.close()
	}
}

// linkFor is the link that serves a session; "" or an unknown session
// gets the current daemon's.
func (c *conn) linkFor(session string) (*link, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if tr, ok := c.tr.(SSH); ok {
		if err := tr.valid(); err != nil {
			return nil, err
		}
	}
	if c.state != StateOnline {
		return nil, fmt.Errorf("%s is not connected (%s): %w", c.name, c.state, errLost)
	}
	if l := c.owner[session]; l != nil && session != "" {
		return l, nil
	}
	for _, l := range c.links {
		if l.current {
			return l, nil
		}
	}
	return nil, fmt.Errorf("%s is not connected: %w", c.name, errLost)
}

// ---- one attached daemon ----

type link struct {
	c        *conn
	st       Stream
	version  string
	proto    int
	current  bool
	readOnly bool

	wmu    sync.Mutex
	mu     sync.Mutex
	nextID int64
	waits  map[int64]chan *node.Msg
	last   time.Time
	dead   chan struct{}
	once   sync.Once
	ingest chan ingestBatch
}

type ingestBatch struct {
	session string
	recs    []node.Record
}

func (c *conn) attach(tr Transport, bin string, seqs map[string]uint64, current bool) (*link, error) {
	// Rotation or expiry also invalidates streams still waiting for a
	// welcome or journal catch-up, before follow has taken over.
	var changed <-chan struct{}
	if store := c.m.cfg.Credentials; store != nil {
		changed = store.Changed()
	}
	st, err := tr.Stream([]string{bin, "attach"})
	if err != nil {
		return nil, err
	}
	l := &link{c: c, st: st, current: current, waits: map[int64]chan *node.Msg{}, dead: make(chan struct{}),
		last: time.Now(), ingest: make(chan ingestBatch, 256)}
	if seqs == nil {
		seqs = map[string]uint64{}
	}
	if err := node.WriteMsg(st, &node.Msg{T: node.THello, Proto: node.Proto, Version: node.Version, Seqs: seqs}); err != nil {
		st.Close()
		return nil, err
	}
	type result struct {
		m   *node.Msg
		err error
	}
	br := bufio.NewReaderSize(st, 256<<10)
	got := make(chan result, 1)
	go func() {
		m, err := node.ReadMsg(br)
		got <- result{m, err}
	}()
	var w *node.Msg
	select {
	case r := <-got:
		if r.err != nil {
			st.Close()
			return nil, fmt.Errorf("attaching to sb-node: %w", r.err)
		}
		w = r.m
	case <-changed:
		st.Close()
		return nil, errLost
	case <-c.stop:
		st.Close()
		return nil, errLost
	case <-time.After(30 * time.Second):
		st.Close()
		return nil, errors.New("attaching to sb-node: no answer")
	}
	if w.T != node.TWelcome {
		st.Close()
		return nil, fmt.Errorf("attaching to sb-node: unexpected %q", w.T)
	}
	l.version, l.proto = w.Version, w.Proto
	l.readOnly = w.Proto < node.MinProto || w.Proto > node.Proto
	c.mu.Lock()
	c.links = append(c.links, l)
	for _, s := range w.Sessions {
		c.owner[s.ID] = l
	}
	c.mu.Unlock()
	pending := map[string]uint64{}
	for _, info := range w.Sessions {
		if info.LastSeq > seqs[info.ID] {
			pending[info.ID] = info.LastSeq
		}
	}
	ready := make(chan struct{})
	go l.ingestLoop(pending, ready)
	go l.readLoop(br)
	select {
	case <-ready:
		return l, nil
	case <-l.dead:
		return nil, errLost
	case <-c.stop:
	case <-changed:
	case <-time.After(60 * time.Second):
	}
	l.close()
	return nil, errLost
}

func (l *link) lastFrame() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.last
}

func (l *link) close() {
	l.once.Do(func() {
		_ = l.st.Close()
	})
}

func (l *link) readLoop(br *bufio.Reader) {
	defer func() {
		l.close()
		close(l.ingest)
		l.mu.Lock()
		for id, ch := range l.waits {
			close(ch)
			delete(l.waits, id)
		}
		l.mu.Unlock()
		close(l.dead)
	}()
	var batch []node.Record
	var batchSess string
	flush := func() {
		if len(batch) > 0 {
			l.ingest <- ingestBatch{batchSess, batch}
			batch, batchSess = nil, ""
		}
	}
	for {
		m, err := node.ReadMsg(br)
		if err != nil {
			flush()
			return
		}
		l.mu.Lock()
		l.last = time.Now()
		l.mu.Unlock()
		switch m.T {
		case node.TResp:
			l.mu.Lock()
			ch := l.waits[m.ID]
			delete(l.waits, m.ID)
			l.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		case node.TRec:
			if m.Rec == nil {
				continue
			}
			if batchSess != m.Session || len(batch) >= 512 {
				flush()
			}
			batchSess = m.Session
			batch = append(batch, *m.Rec)
		}
		if br.Buffered() == 0 {
			flush()
		}
	}
}

// ingestLoop hands records to the server off the read loop, so answers
// keep flowing while the server is busy, then acknowledges them.
func (l *link) ingestLoop(pending map[string]uint64, ready chan struct{}) {
	if len(pending) == 0 {
		close(ready)
	}
	for b := range l.ingest {
		sink := l.c.m.sinkOf()
		if sink == nil {
			continue
		}
		seq := sink.MachineRecords(l.c.name, b.session, b.recs)
		if target, ok := pending[b.session]; ok && seq >= target {
			delete(pending, b.session)
			if len(pending) == 0 {
				close(ready)
			}
		}
		if seq > 0 {
			l.wmu.Lock()
			_ = node.WriteMsg(l.st, &node.Msg{T: node.TAck, Session: b.session, Seq: seq})
			l.wmu.Unlock()
		}
	}
}

var readOnlyOps = map[string]bool{"ping": true, "status": true, "capture": true, "capture_all": true, "kill": true, "list": true}

func (l *link) request(m *node.Msg, timeout time.Duration) (*node.Msg, error) {
	if l.readOnly && !readOnlyOps[m.Op] {
		return nil, fmt.Errorf("sb-node %s on %s is too old to drive: only resync and stop", l.version, l.c.name)
	}
	ch := make(chan *node.Msg, 1)
	l.mu.Lock()
	l.nextID++
	id := l.nextID
	l.waits[id] = ch
	l.mu.Unlock()
	m.T, m.ID = node.TReq, id
	l.wmu.Lock()
	err := node.WriteMsg(l.st, m)
	l.wmu.Unlock()
	if err != nil {
		l.mu.Lock()
		delete(l.waits, id)
		l.mu.Unlock()
		return nil, fmt.Errorf("%s: %w", l.c.name, errLost)
	}
	select {
	case r, ok := <-ch:
		if !ok {
			return nil, fmt.Errorf("%s: %w", l.c.name, errLost)
		}
		if !r.OK {
			return r, errors.New(r.Error)
		}
		return r, nil
	case <-time.After(timeout):
		l.mu.Lock()
		delete(l.waits, id)
		l.mu.Unlock()
		return nil, fmt.Errorf("%s: no answer from sb-node (%w)", l.c.name, errLost)
	}
}

// ---- the local builds ----

// localBuild finds this server's sb-node for osName-arch and its SHA-256,
// checked against the SHA256SUMS list the build wrote.
func (m *Manager) localBuild(osName, arch string) (string, string, error) {
	dir := m.cfg.NodeDir
	if dir == "" {
		return "", "", errors.New("this server carries no sb-node builds (run make sb-node)")
	}
	if v, err := os.ReadFile(filepath.Join(dir, "VERSION")); err != nil || strings.TrimSpace(string(v)) != node.Version {
		return "", "", fmt.Errorf("the sb-node builds in %s are not version %s: rebuild them with make sb-node", dir, node.Version)
	}
	rel := osName + "-" + arch + "/sb-node"
	p := filepath.Join(dir, filepath.FromSlash(rel))
	f, err := os.Open(p)
	if err != nil {
		return "", "", fmt.Errorf("no sb-node build for %s-%s in %s", osName, arch, dir)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if list, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS")); err == nil {
		want := ""
		for _, l := range strings.Split(string(list), "\n") {
			if f := strings.Fields(l); len(f) == 2 && strings.TrimPrefix(f[1], "*") == rel {
				want = f[0]
			}
		}
		if want != sum {
			return "", "", fmt.Errorf("%s doesn't match SHA256SUMS: rebuild with make sb-node", p)
		}
	}
	return p, sum, nil
}
