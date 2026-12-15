//go:build !windows

package node

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/hinshun/vt10x"
)

// Daemon owns the sessions on this machine: each runs in a PTY, its screen
// kept by a terminal emulator, its output and replies in its journal.
type Daemon struct {
	L       Layout
	Version string
	Cap     int64 // journal bytes for the whole machine (DefaultCap)
	Log     *log.Logger
	// Exe is the sb-node binary sessions reply through (default: this one).
	Exe string

	mu       sync.Mutex
	sessions map[string]*dsess
	conns    map[*aconn]struct{}
	retired  bool
	instance string
	boot     string
	ln       net.Listener
	quit     chan struct{}
	quitOnce sync.Once
}

type dsess struct {
	meta      Meta
	dir       string
	j         *Journal
	ptmx      *os.File
	cmd       *exec.Cmd
	term      vt10x.Terminal
	live      bool
	stopping  bool
	bracketed bool
	done      chan struct{}
	once      map[string]time.Time // paste keys already typed (Msg.Once)
}

// aconn is one attached server.
type aconn struct {
	c    net.Conn
	wmu  sync.Mutex
	mu   sync.Mutex
	sent map[string]uint64
	poke chan struct{}
}

func (a *aconn) write(m *Msg) error {
	a.wmu.Lock()
	defer a.wmu.Unlock()
	_ = a.c.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return WriteMsg(a.c, m)
}

func (a *aconn) kick() {
	select {
	case a.poke <- struct{}{}:
	default:
	}
}

func (d *Daemon) logf(format string, args ...any) {
	if d.Log != nil {
		d.Log.Printf(format, args...)
	}
}

// Run serves until the daemon is told to stop, or retires with nothing left.
func (d *Daemon) Run() error {
	if d.Cap <= 0 {
		d.Cap = DefaultCap
	}
	d.sessions = map[string]*dsess{}
	d.conns = map[*aconn]struct{}{}
	d.instance = newInstance()
	d.boot = bootID()
	d.quit = make(chan struct{})
	for _, dir := range []string{d.L.Base, d.L.RunDir(), d.L.SessionsDir(), d.L.LogDir()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	_ = os.Chmod(d.L.Base, 0o700)
	_ = os.Chmod(d.L.RunDir(), 0o700)
	sock := d.L.Socket(d.Version)
	if _, err := Request(sock, &Msg{Op: "ping"}, time.Second); err == nil {
		return fmt.Errorf("an sb-node %s daemon is already running", d.Version)
	}
	_ = os.Remove(sock)
	old := syscall.Umask(0o077)
	ln, err := net.Listen("unix", sock)
	syscall.Umask(old)
	if err != nil {
		return err
	}
	_ = os.Chmod(sock, 0o600)
	d.ln = ln
	d.logf("sb-node %s daemon up (instance %s, pid %d)", d.Version, d.instance, os.Getpid())

	// Older (or newer) daemons take no new sessions from now on: they keep
	// theirs until those end, then exit (§5.3).
	others, _ := filepath.Glob(filepath.Join(d.L.RunDir(), "sb-node-*.sock"))
	for _, p := range others {
		if p != sock {
			_, _ = Request(p, &Msg{Op: "retire"}, 2*time.Second)
		}
	}

	go d.housekeeping()
	go func() {
		<-d.quit
		_ = ln.Close()
	}()
	for {
		c, err := ln.Accept()
		if err != nil {
			select {
			case <-d.quit:
				_ = os.Remove(sock)
				d.logf("sb-node %s daemon down", d.Version)
				return nil
			default:
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return err
		}
		go d.handle(c)
	}
}

func (d *Daemon) stop() { d.quitOnce.Do(func() { close(d.quit) }) }

// housekeeping enforces the journal cap and lets a retired daemon go once
// its sessions ended and the server has everything they wrote.
func (d *Daemon) housekeeping() {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-d.quit:
			return
		case <-t.C:
		}
		d.enforceCap()
		d.mu.Lock()
		done := d.retired
		for _, s := range d.sessions {
			if s.live || s.j.Acked() < s.j.LastSeq() {
				done = false
			}
		}
		d.mu.Unlock()
		if done {
			d.logf("retired and nothing left: exiting")
			d.stop()
		}
	}
}

// enforceCap: over the cap, acknowledged history goes first, then the
// oldest unconfirmed terminal output; replies and status records never.
func (d *Daemon) enforceCap() {
	d.mu.Lock()
	var all []*dsess
	for _, s := range d.sessions {
		all = append(all, s)
	}
	d.mu.Unlock()
	total := func() int64 {
		var n int64
		for _, s := range all {
			n += s.j.Size()
		}
		return n
	}
	if total() <= d.Cap {
		return
	}
	for _, s := range all {
		s.j.TrimHistory()
	}
	lost := map[*dsess]int64{}
	for total() > d.Cap {
		var pick *dsess
		var oldest time.Time
		for _, s := range all {
			if t, ok := s.j.OldestUnacked(); ok && (pick == nil || t.Before(oldest)) {
				pick, oldest = s, t
			}
		}
		if pick == nil {
			break
		}
		freed, n := pick.j.DropOldestOutput()
		if freed <= 0 && n == 0 {
			break
		}
		lost[pick] += n
	}
	for s, n := range lost {
		d.logf("journal cap: dropped %d bytes of terminal output of %s", n, s.meta.ID)
		_, _ = s.j.Append(Record{Kind: KindLost, Bytes: n})
	}
	if len(lost) > 0 {
		d.pokeAll()
	}
}

func (d *Daemon) pokeAll() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for a := range d.conns {
		a.kick()
	}
}

func (d *Daemon) handle(c net.Conn) {
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
	first, err := ReadMsg(c)
	if err != nil {
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	switch first.T {
	case THello:
		d.attach(c, first)
	case TReq:
		resp := d.request(nil, first)
		_ = WriteMsg(c, resp)
		if first.Op == "shutdown" && resp.OK {
			d.shutdown()
		}
	}
}

func (d *Daemon) attach(c net.Conn, hello *Msg) {
	a := &aconn{c: c, sent: map[string]uint64{}, poke: make(chan struct{}, 1)}
	d.mu.Lock()
	var infos []SessionInfo
	ids := make([]string, 0, len(hello.Seqs))
	for id := range hello.Seqs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		s := d.sessions[id]
		if s == nil {
			s = d.adoptLocked(id)
		}
		if s == nil {
			continue
		}
		a.sent[id] = hello.Seqs[id]
		infos = append(infos, d.infoLocked(s))
	}
	d.conns[a] = struct{}{}
	retired := d.retired
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.conns, a)
		d.mu.Unlock()
	}()
	if err := a.write(&Msg{T: TWelcome, Proto: Proto, Version: d.Version, Instance: d.instance, Sessions: infos, Retired: retired}); err != nil {
		return
	}
	stop := make(chan struct{})
	defer close(stop)
	go d.feed(a, stop)
	a.kick()
	for {
		m, err := ReadMsg(c)
		if err != nil {
			return
		}
		switch m.T {
		case TReq:
			resp := d.request(a, m)
			if err := a.write(resp); err != nil {
				return
			}
			if m.Op == "shutdown" && resp.OK {
				d.shutdown()
				return
			}
		case TAck:
			d.mu.Lock()
			s := d.sessions[m.Session]
			d.mu.Unlock()
			if s != nil {
				_ = s.j.Ack(m.Seq)
			}
		}
	}
}

// feed sends each followed session's records the server does not have yet.
func (d *Daemon) feed(a *aconn, stop chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case <-a.poke:
		}
		a.mu.Lock()
		want := make(map[string]uint64, len(a.sent))
		for id, seq := range a.sent {
			want[id] = seq
		}
		a.mu.Unlock()
		more := false
		for id, after := range want {
			d.mu.Lock()
			s := d.sessions[id]
			d.mu.Unlock()
			if s == nil {
				continue
			}
			n := 0
			last := after
			err := s.j.ReadAfter(after, 256, func(r Record) error {
				n++
				last = r.Seq
				rec := r
				return a.write(&Msg{T: TRec, Session: id, Rec: &rec})
			})
			if err != nil {
				_ = a.c.Close()
				return
			}
			a.mu.Lock()
			if last > a.sent[id] {
				a.sent[id] = last
			}
			a.mu.Unlock()
			if n == 256 {
				more = true
			}
		}
		if more {
			a.kick()
		}
	}
}

func (d *Daemon) infoLocked(s *dsess) SessionInfo {
	return SessionInfo{ID: s.meta.ID, Live: s.live, Code: s.meta.Code, Reason: s.meta.Reason, LastSeq: s.j.LastSeq()}
}

// adoptLocked takes on a session whose daemon is gone (a reboot, a crash,
// a retired daemon that exited): its journal is still here to be pulled.
// A session another live daemon owns is left alone.
func (d *Daemon) adoptLocked(id string) *dsess {
	if !sessionIDRe.MatchString(id) {
		return nil
	}
	dir := d.L.SessionDir(id)
	meta, err := readMeta(filepath.Join(dir, "meta.json"))
	if err != nil {
		return nil
	}
	// Only one daemon of a version runs, so one of ours is gone already.
	if !meta.Ended && meta.Instance != d.instance && meta.Version != d.Version {
		if r, err := Request(d.L.Socket(meta.Version), &Msg{Op: "ping"}, time.Second); err == nil && r.Instance == meta.Instance {
			return nil // its daemon is alive: it serves it
		}
	}
	j, err := OpenJournal(filepath.Join(dir, "journal"))
	if err != nil {
		return nil
	}
	if !meta.Ended {
		reason := ReasonDaemon
		if meta.Boot != "" && meta.Boot != d.boot {
			reason = ReasonRestarted
		}
		meta.Ended, meta.Reason = true, reason
		_, _ = j.Append(Record{Kind: KindExit, Reason: reason})
		d.logf("adopted %s: ended (%s)", id, reason)
	}
	meta.Instance, meta.Version = d.instance, d.Version
	_ = writeMeta(dir, meta)
	s := &dsess{meta: meta, dir: dir, j: j, done: make(chan struct{})}
	close(s.done)
	d.sessions[id] = s
	return s
}

func fail(m *Msg, err error) *Msg {
	return &Msg{T: TResp, ID: m.ID, Error: err.Error()}
}

func (d *Daemon) request(a *aconn, m *Msg) *Msg {
	ok := &Msg{T: TResp, ID: m.ID, OK: true}
	switch m.Op {
	case "ping":
		d.mu.Lock()
		live := 0
		for _, s := range d.sessions {
			if s.live {
				live++
			}
		}
		ok.Version, ok.Proto, ok.Instance, ok.Retired, ok.Lines = d.Version, Proto, d.instance, d.retired, live
		d.mu.Unlock()
		return ok
	case "retire":
		d.mu.Lock()
		d.retired = true
		d.mu.Unlock()
		d.logf("retired: a newer sb-node takes new sessions")
		return ok
	case "shutdown":
		return ok
	case "checkdir":
		dir, err := CheckDirExists(m.Roots, m.Dir)
		if err != nil {
			return fail(m, err)
		}
		if h := m.Harness; h != nil && h.Command != "" {
			// Recheck in the login shell used for the actual session. A
			// package upgrade can remove the executable after connection.
			cmd := shQuote(h.Command)
			check := "command -v " + cmd
			switch h.Name {
			case "codex", "claude", "opencode":
				check += " >/dev/null && " + cmd + " --version"
			}
			_, err := inLogin(5*time.Second, check)
			ok.Harness = &Harness{Name: h.Name, Found: err == nil}
		}
		ok.Dir = dir
		return ok
	case "folders":
		ok.Folders = ListFolders(m.Roots)
		return ok
	case "list":
		d.mu.Lock()
		for _, s := range d.sessions {
			ok.Sessions = append(ok.Sessions, d.infoLocked(s))
		}
		d.mu.Unlock()
		return ok
	case "start":
		if err := d.start(m.Session, m.Start); err != nil {
			return fail(m, err)
		}
		if a != nil {
			a.mu.Lock()
			if _, ok := a.sent[m.Session]; !ok {
				a.sent[m.Session] = 0
			}
			a.mu.Unlock()
			a.kick()
		}
		return ok
	}

	d.mu.Lock()
	s := d.sessions[m.Session]
	d.mu.Unlock()
	if s == nil {
		if m.Op == "status" {
			return ok // exists=false
		}
		return fail(m, fmt.Errorf("no session %q on this machine", m.Session))
	}
	switch m.Op {
	case "status":
		d.mu.Lock()
		ok.Exists, ok.Exited, ok.Code = true, !s.live, s.meta.Code
		d.mu.Unlock()
		return ok
	case "speak":
		if strings.TrimSpace(m.Text) == "" {
			return fail(m, errors.New("empty reply"))
		}
		if _, err := s.j.Append(Record{Kind: KindSpeak, Text: strings.TrimSpace(m.Text)}); err != nil {
			return fail(m, err)
		}
		d.pokeAll()
		return ok
	case "capture", "capture_all":
		if s.term == nil {
			return fail(m, errors.New("this session's screen is gone (its daemon restarted)"))
		}
		ok.Screen, ok.Alt = screenText(s.term)
		return ok
	case "kill":
		d.kill(s)
		return ok
	}
	if !s.live {
		return fail(m, fmt.Errorf("session %s has ended", m.Session))
	}
	var err error
	switch m.Op {
	case "type":
		err = s.input(m.Text)
	case "paste":
		text := m.Text
		d.mu.Lock()
		br := s.bracketed
		if m.Once != "" {
			if _, done := s.once[m.Once]; done {
				d.mu.Unlock()
				return ok // typed already; the answer was lost on the way
			}
			if s.once == nil {
				s.once = map[string]time.Time{}
			}
			for k, at := range s.once {
				if time.Since(at) > time.Hour {
					delete(s.once, k)
				}
			}
		}
		d.mu.Unlock()
		if br {
			text = "\x1b[200~" + text + "\x1b[201~"
		}
		if err = s.input(text); err == nil && m.Once != "" {
			d.mu.Lock()
			s.once[m.Once] = time.Now()
			d.mu.Unlock()
		}
	case "keys":
		var b strings.Builder
		for _, k := range m.Keys {
			b.WriteString(KeyBytes(k))
		}
		err = s.input(b.String())
	case "resize":
		err = s.resize(m.Cols, m.Rows)
	case "restore":
		err = s.resize(DefaultCols, DefaultRows)
	case "scroll":
		err = s.scroll(m.Lines)
	default:
		err = fmt.Errorf("unknown request %q", m.Op)
	}
	if err != nil {
		return fail(m, err)
	}
	return ok
}

func (s *dsess) input(text string) error {
	_, err := io.WriteString(s.ptmx, text)
	return err
}

func (s *dsess) resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return errors.New("bad size")
	}
	s.term.Resize(cols, rows)
	return pty.Setsize(s.ptmx, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

// scroll turns the mouse wheel, as tmux's Scroll does on the server.
func (s *dsess) scroll(lines int) error {
	s.term.Lock()
	mode := s.term.Mode()
	w, h := s.term.Size()
	s.term.Unlock()
	if mode&vt10x.ModeMouseMask == 0 {
		return errors.New("the program in this terminal does not take the mouse")
	}
	button, n := 64, -lines
	if lines > 0 {
		button, n = 65, lines
	}
	x, y := w/2+1, h/3+1
	var seq strings.Builder
	for range min(n, 50) {
		if mode&vt10x.ModeMouseSgr != 0 {
			fmt.Fprintf(&seq, "\x1b[<%d;%d;%dM", button, x, y)
		} else {
			seq.WriteString("\x1b[M" + string(rune(32+button)) + string(rune(32+min(x, 223))) + string(rune(32+min(y, 223))))
		}
	}
	return s.input(seq.String())
}

// screenText is the visible screen as plain text, lines right-trimmed (as
// tmux capture-pane prints it), and whether the alternate screen is up.
func screenText(t vt10x.Terminal) (string, bool) {
	t.Lock()
	defer t.Unlock()
	cols, rows := t.Size()
	var b strings.Builder
	line := make([]rune, 0, cols)
	for y := 0; y < rows; y++ {
		line = line[:0]
		for x := 0; x < cols; x++ {
			c := t.Cell(x, y).Char
			if c == 0 {
				c = ' '
			}
			line = append(line, c)
		}
		b.WriteString(strings.TrimRight(string(line), " "))
		b.WriteByte('\n')
	}
	return b.String(), t.Mode()&vt10x.ModeAltScreen != 0
}

// ptyWriter lets the emulator answer the program's queries (cursor
// position) once the PTY exists.
type ptyWriter struct {
	mu sync.Mutex
	f  *os.File
}

func (w *ptyWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	f := w.f
	w.mu.Unlock()
	if f == nil {
		return len(p), nil
	}
	return f.Write(p)
}

// loginShell wraps argv in the user's login shell, so the session gets the
// PATH a login gives (where the harnesses are found, §4).
func loginShell(argv []string) []string {
	sh := os.Getenv("SHELL")
	switch filepath.Base(sh) {
	case "bash", "zsh", "sh", "dash", "ksh":
	default:
		sh = "/bin/sh"
	}
	return append([]string{sh, "-lc", `exec "$@"`, "sb-session"}, argv...)
}

func (d *Daemon) start(id string, spec *StartSpec) error {
	if spec == nil || len(spec.Argv) == 0 {
		return errors.New("nothing to start")
	}
	if !sessionIDRe.MatchString(id) {
		return fmt.Errorf("bad session id %q", id)
	}
	dir, err := CheckDirExists(spec.Roots, spec.Dir)
	if err != nil {
		return err
	}
	d.mu.Lock()
	if d.retired {
		d.mu.Unlock()
		return errors.New("this sb-node is retiring: a newer one takes new sessions")
	}
	if _, ok := d.sessions[id]; ok {
		d.mu.Unlock()
		return fmt.Errorf("session %s already exists", id)
	}
	if _, err := os.Stat(d.L.SessionDir(id)); err == nil {
		d.mu.Unlock()
		return fmt.Errorf("session %s already exists on this machine", id)
	}
	s := &dsess{dir: d.L.SessionDir(id), done: make(chan struct{})}
	d.sessions[id] = s // reserve the id
	d.mu.Unlock()
	fail := func(err error) error {
		d.mu.Lock()
		delete(d.sessions, id)
		d.mu.Unlock()
		_ = os.RemoveAll(s.dir)
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fail(err)
	}
	if s.j, err = OpenJournal(filepath.Join(s.dir, "journal")); err != nil {
		return fail(err)
	}
	cols, rows := spec.Cols, spec.Rows
	if cols <= 0 || rows <= 0 {
		cols, rows = DefaultCols, DefaultRows
	}
	argv := loginShell(spec.Argv)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	env := os.Environ()
	exe := d.Exe
	if exe == "" {
		exe, _ = os.Executable()
	}
	extra := map[string]string{
		"TERM":                  "xterm-256color",
		"SWITCHBOARD_SESSION":   id,
		"SWITCHBOARD_NODE_SOCK": d.L.Socket(d.Version),
		"SWITCHBOARD_SPEAK":     exe + " speak",
	}
	for k, v := range spec.Env {
		if _, ours := extra[k]; !ours { // the daemon's own names win
			extra[k] = v
		}
	}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	pw := &ptyWriter{}
	s.term = vt10x.New(vt10x.WithSize(cols, rows), vt10x.WithWriter(pw))
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return fail(fmt.Errorf("could not start %s: %w", spec.Argv[0], err))
	}
	pw.mu.Lock()
	pw.f = ptmx
	pw.mu.Unlock()
	s.ptmx, s.cmd, s.live = ptmx, cmd, true
	s.meta = Meta{ID: id, Argv: spec.Argv, Dir: dir, Started: time.Now(), Version: d.Version,
		Instance: d.instance, Boot: d.boot, PID: cmd.Process.Pid}
	_ = writeMeta(s.dir, s.meta)
	d.logf("started %s: %s in %s (pid %d)", id, strings.Join(spec.Argv, " "), dir, cmd.Process.Pid)

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 32<<10)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				chunk := append([]byte(nil), buf[:n]...)
				_, _ = s.term.Write(chunk)
				if i, j := bytes.LastIndex(chunk, []byte("\x1b[?2004h")), bytes.LastIndex(chunk, []byte("\x1b[?2004l")); i >= 0 || j >= 0 {
					d.mu.Lock()
					s.bracketed = i > j
					d.mu.Unlock()
				}
				_, _ = s.j.Append(Record{Kind: KindOut, Data: chunk})
				d.pokeAll()
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		err := cmd.Wait()
		select { // what it printed last, if its children let go of the PTY
		case <-readDone:
		case <-time.After(time.Second):
		}
		code := "0"
		if err != nil {
			code = "1"
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				if st, ok := ee.Sys().(syscall.WaitStatus); ok && st.Signaled() {
					code = "signal " + strconv.Itoa(int(st.Signal()))
				} else {
					code = strconv.Itoa(ee.ExitCode())
				}
			}
		}
		d.mu.Lock()
		reason := ReasonExited
		if s.stopping {
			reason = ReasonStopped
		}
		s.live = false
		s.meta.Ended, s.meta.Code, s.meta.Reason = true, code, reason
		meta := s.meta
		d.mu.Unlock()
		_, _ = s.j.Append(Record{Kind: KindExit, Code: code, Reason: reason})
		_ = writeMeta(s.dir, meta)
		_ = ptmx.Close()
		close(s.done)
		d.logf("session %s ended (code %s %s)", id, code, reason)
		d.pokeAll()
	}()
	return nil
}

// kill ends a session's program: a hangup to its process group, as
// closing a terminal does, then SIGKILL if it lingers.
func (d *Daemon) kill(s *dsess) {
	d.mu.Lock()
	if !s.live || s.cmd == nil {
		d.mu.Unlock()
		return
	}
	s.stopping = true
	pid := s.cmd.Process.Pid
	d.mu.Unlock()
	_ = syscall.Kill(-pid, syscall.SIGHUP)
	select {
	case <-s.done:
		return
	case <-time.After(3 * time.Second):
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	select {
	case <-s.done:
	case <-time.After(3 * time.Second):
	}
}

// shutdown stops every session and the daemon (uninstall).
func (d *Daemon) shutdown() {
	d.mu.Lock()
	var all []*dsess
	for _, s := range d.sessions {
		all = append(all, s)
	}
	d.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range all {
		wg.Add(1)
		go func() { defer wg.Done(); d.kill(s) }()
	}
	wg.Wait()
	d.stop()
}
