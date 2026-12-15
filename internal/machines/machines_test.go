package machines

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"switchboard/internal/node"
	"switchboard/internal/sshca"
)

// local is a Transport that runs commands on this computer, as a machine
// whose home is a scratch folder.
type local struct{ home string }

func (l local) env() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "HOME=") && !strings.HasPrefix(kv, "SB_NODE_HOME=") && !strings.HasPrefix(kv, "SHELL=") {
			env = append(env, kv)
		}
	}
	return append(env, "HOME="+l.home, "SHELL=/bin/sh")
}

func (l local) Shell(ctx context.Context, script string) ([]byte, error) {
	c := exec.CommandContext(ctx, "/bin/sh", "-c", script)
	c.Env, c.Dir = l.env(), l.home
	out, err := c.Output()
	if err != nil {
		return out, &SSHError{Err: err}
	}
	return out, nil
}

func (l local) Run(ctx context.Context, argv []string) ([]byte, error) {
	c := exec.CommandContext(ctx, argv[0], argv[1:]...)
	c.Env, c.Dir = l.env(), l.home
	out, err := c.Output()
	if err != nil {
		msg := ""
		if ee, ok := err.(*exec.ExitError); ok {
			msg = string(ee.Stderr)
		}
		return out, fmt.Errorf("%s: %v %s", argv[0], err, msg)
	}
	return out, nil
}

type localStream struct {
	c   *exec.Cmd
	in  io.WriteCloser
	out io.ReadCloser
}

func (s *localStream) Read(p []byte) (int, error)  { return s.out.Read(p) }
func (s *localStream) Write(p []byte) (int, error) { return s.in.Write(p) }
func (s *localStream) Close() error {
	s.in.Close()
	_ = s.c.Process.Kill()
	_ = s.c.Wait()
	return nil
}

var streams struct {
	sync.Mutex
	all []*localStream
}

func (l local) Stream(argv []string) (Stream, error) {
	c := exec.Command(argv[0], argv[1:]...)
	c.Env, c.Dir = l.env(), l.home
	in, _ := c.StdinPipe()
	out, _ := c.StdoutPipe()
	if err := c.Start(); err != nil {
		return nil, err
	}
	s := &localStream{c: c, in: in, out: out}
	streams.Lock()
	streams.all = append(streams.all, s)
	streams.Unlock()
	return s, nil
}

// dropAll cuts every attach, as a network drop does.
func dropAll() {
	streams.Lock()
	defer streams.Unlock()
	for _, s := range streams.all {
		_ = s.c.Process.Kill()
	}
	streams.all = nil
}

func (l local) Upload(ctx context.Context, from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, b, 0o600)
}

func (l local) Close() {}

// sink records what the server would store, refusing duplicates.
type sink struct {
	mu     sync.Mutex
	t      *testing.T
	seq    map[string]uint64
	out    map[string]string
	speaks []string
	exits  []node.Record
	events []string
	gone   []string
	dups   int
}

func newSink(t *testing.T) *sink {
	return &sink{t: t, seq: map[string]uint64{}, out: map[string]string{}}
}

func (s *sink) MachineSeqs(machine string) map[string]uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]uint64{}
	for k, v := range s.seq {
		out[k] = v
	}
	return out
}

func (s *sink) MachineRecords(machine, session string, recs []node.Record) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range recs {
		if r.Seq <= s.seq[session] {
			s.dups++
			continue
		}
		switch r.Kind {
		case node.KindOut:
			s.out[session] += string(r.Data)
		case node.KindSpeak:
			s.speaks = append(s.speaks, r.Text)
		case node.KindExit:
			s.exits = append(s.exits, r)
		}
		s.seq[session] = r.Seq
	}
	return s.seq[session]
}

func (s *sink) MachineGone(machine string, sessions []string) {
	s.mu.Lock()
	s.gone = append(s.gone, sessions...)
	s.mu.Unlock()
}

func (s *sink) MachineEvent(machine, kind, text string) {
	s.mu.Lock()
	s.events = append(s.events, kind+": "+text)
	s.mu.Unlock()
}

func (s *sink) has(fn func() bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn()
}

func waitFor(t *testing.T, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !fn() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// nodeDir builds sb-node for this computer, as make sb-node lays it out.
func nodeDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	rel := runtime.GOOS + "-" + runtime.GOARCH + "/sb-node"
	bin := filepath.Join(dir, rel)
	if out, err := exec.Command("go", "build", "-o", bin, "switchboard/cmd/sb-node").CombinedOutput(); err != nil {
		t.Fatalf("building sb-node: %v\n%s", err, out)
	}
	b, _ := os.ReadFile(bin)
	sum := sha256.Sum256(b)
	_ = os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(hex.EncodeToString(sum[:])+"  "+rel+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "VERSION"), []byte(node.Version+"\n"), 0o644)
	return dir
}

func shortHome(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "sbm")
	if err != nil {
		t.Fatal(err)
	}
	d, _ = filepath.EvalSymlinks(d)
	t.Cleanup(func() {
		// Stop whatever daemons the test left there.
		l := node.Layout{Base: filepath.Join(d, ".switchboard")}
		socks, _ := filepath.Glob(filepath.Join(l.RunDir(), "*.sock"))
		for _, s := range socks {
			_, _ = node.Request(s, &node.Msg{Op: "shutdown"}, 5*time.Second)
		}
		time.Sleep(300 * time.Millisecond)
		os.RemoveAll(d)
	})
	return d
}

func testManager(t *testing.T, home string, nd string) *Manager {
	t.Helper()
	m, err := New(Config{StateDir: t.TempDir(), NodeDir: nd, Home: t.TempDir(),
		Agents: map[string]string{"sh": "sh", "ghost": "no-such-harness-here"}, OnlyAgents: true,
		Transport: func(Machine, string, string) Transport { return local{home: home} },
		Retry:     100 * time.Millisecond, MaxRetry: time.Second, Heartbeat: 200 * time.Millisecond, Dead: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	m.env = env{lookup: func(string) ([]string, error) { return []string{"192.168.1.9"}, nil }}
	return m
}

func addTrusted(m *Manager, name, root string) {
	m.mu.Lock()
	m.all[name] = &Machine{Name: name, Host: "lab.lan", Port: 22, User: "dev", Key: "/nonexistent", Roots: []string{root},
		HostKey: "ssh-ed25519 AAAA", Fingerprint: "SHA256:x"}
	m.mu.Unlock()
}

func TestConnectCopyProbeAndSessionRoundTrip(t *testing.T) {
	home := shortHome(t)
	root := filepath.Join(home, "work")
	_ = os.MkdirAll(filepath.Join(root, "api"), 0o755)
	nd := nodeDir(t)
	m := testManager(t, home, nd)
	addTrusted(m, "lab", "~/work")
	sk := newSink(t)
	m.Start(sk)
	defer m.Stop()

	waitFor(t, "online", func() bool { return m.Online("lab") })
	v, _ := m.Get("lab")
	if v.NodeCopies != 1 || v.OS != runtime.GOOS || !strings.Contains(strings.Join(v.Agents, ","), "sh") {
		t.Fatalf("first connect: %+v", v)
	}
	if _, err := os.Stat(filepath.Join(home, ".switchboard", "bin", node.Version, "sb-node")); err != nil {
		t.Fatal("sb-node not in place:", err)
	}
	fs, err := m.Folders("lab")
	if err != nil || len(fs) != 1 || fs[0].Name != "api" {
		t.Fatalf("folders %+v %v", fs, err)
	}
	if _, err := m.CheckDir("lab", "/etc", "ghost"); err == nil {
		t.Fatal("a folder outside the roots passed")
	}
	if err := m.HasAgent("lab", "ghost"); err == nil || !strings.Contains(err.Error(), "isn't installed for dev on lab") {
		t.Fatalf("missing harness: %v", err)
	}

	h := m.Host("lab")
	sk.mu.Lock()
	sk.seq["sb-s1"] = 0
	sk.mu.Unlock()
	script := `printf 'ready> '; read x; echo "got $x"; $SWITCHBOARD_SPEAK "heard $x"; read y`
	if err := h.Start("sb-s1", filepath.Join(root, "api"), nil, []string{"/bin/sh", "-c", script}, ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "prompt", func() bool { return sk.has(func() bool { return strings.Contains(sk.out["sb-s1"], "ready>") }) })
	if err := h.Paste("sb-s1", "hello"); err != nil {
		t.Fatal(err)
	}
	_ = h.Keys("sb-s1", "Enter")
	waitFor(t, "speak", func() bool { return sk.has(func() bool { return len(sk.speaks) == 1 }) })
	if sk.speaks[0] != "heard hello" {
		t.Fatalf("speak %q", sk.speaks)
	}
	scr, err := h.Capture("sb-s1")
	if err != nil || !strings.Contains(scr, "got hello") {
		t.Fatalf("screen %q %v", scr, err)
	}

	// The connection drops: the machine goes stale, comes back, resyncs,
	// and nothing is stored twice.
	dropAll()
	waitFor(t, "lost", func() bool {
		return sk.has(func() bool { return strings.Contains(strings.Join(sk.events, "\n"), "lost: lab: connection lost") })
	})
	waitFor(t, "back", func() bool {
		return sk.has(func() bool { return strings.Contains(strings.Join(sk.events, "\n"), "back: lab: back, resynced") })
	})
	if err := h.Keys("sb-s1", "Enter"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "exit", func() bool { return sk.has(func() bool { return len(sk.exits) == 1 }) })
	if sk.dups != 0 {
		t.Fatalf("%d records stored twice", sk.dups)
	}
	v, _ = m.Get("lab")
	if v.NodeCopies != 1 {
		t.Fatalf("sb-node copied again on reconnect: %d", v.NodeCopies)
	}
}

func TestWarningsAndViews(t *testing.T) {
	e := env{lookup: func(h string) ([]string, error) {
		switch h {
		case "pub.example.com":
			return []string{"8.8.8.8"}, nil
		case "host.docker.internal":
			return []string{"192.168.5.2"}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: h}
	}, inContainer: true}
	m := &Machine{Name: "lab", Host: "pub.example.com", User: "root", Roots: []string{"~"}, KeyDefault: true,
		PendingKey: "k", Probe: &node.Probe{Root: true, SudoNoPass: node.Yes, Docker: node.No, GitAccess: node.CantTell,
			PasswordAuth: node.Yes, KillsAtLogout: node.Yes,
			Harnesses: []node.Harness{{Name: "opencode", Found: false}, {Name: "claude", Found: true, LoggedIn: node.No, AllowAll: node.Yes}}}}
	ws := warnings(m, StateHostKeyChanged, e)
	ids := map[string]Warning{}
	for _, w := range ws {
		ids[w.ID] = w
	}
	for _, want := range []string{"W1", "W2", "W4", "W5", "W7", "W8", "W9", "W10", "W11", "W12", "W13"} {
		if _, ok := ids[want]; !ok {
			t.Errorf("%s missing", want)
		}
	}
	if _, ok := ids["W3"]; ok {
		t.Error("W3 shown though docker is no")
	}
	if !ids["W10"].CantTell {
		t.Error("W10 should say can't tell")
	}
	if ids["W13"].Fix != "sudo loginctl enable-linger root" || !strings.Contains(ids["W13"].Text, "sessions on lab will stop") {
		t.Errorf("W13: %+v", ids["W13"])
	}
	m2 := &Machine{Name: "b", Host: "192.168.5.2", User: "dev", Roots: []string{"~/work"}}
	ws = warnings(m2, StateOnline, e)
	if len(ws) != 1 || ws[0].ID != "W6" {
		t.Errorf("container host: %+v", ws)
	}
	if got := addressPublic("100.101.1.2", e); got != node.No {
		t.Errorf("tailscale address: %s", got)
	}
	hv := harnessViews(m)
	if hv[0].Message != "opencode isn't installed for root on lab." || hv[0].Link != "https://opencode.ai/docs" {
		t.Errorf("missing harness view: %+v", hv[0])
	}
	if hv[1].Message != "Log in to Claude Code on lab as root." {
		t.Errorf("logged out view: %+v", hv[1])
	}
}

func TestSuggestFromConfig(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config")
	_ = os.WriteFile(cfg, []byte(`Host lab
  HostName 192.168.50.20
  User luiz
  IdentityFile ~/.ssh/lab_key
Host *.lan * !nope
  User other
Host box
  HostName box.lan
  Port 2222
`), 0o600)
	got := Suggest(cfg, dir)
	if len(got) != 2 {
		t.Fatalf("suggestions %+v", got)
	}
	if got[0].Name != "lab" || got[0].Host != "192.168.50.20" || got[0].User != "luiz" || got[0].IdentityFile != filepath.Join(dir, ".ssh/lab_key") {
		t.Errorf("lab: %+v", got[0])
	}
	if got[1].Port != 2222 || got[1].IdentityFile != "" {
		t.Errorf("box: %+v", got[1])
	}
	if len(Suggest(filepath.Join(dir, "none"), dir)) != 0 {
		t.Error("suggestions without a config")
	}
}

func TestSSHForcesItsOptions(t *testing.T) {
	a := strings.Join(SSH{Name: "lab", Host: "h", Port: 22, User: "u", Key: "/k", KnownHosts: "/kh", ControlDir: "/cm"}.Args("x"), " ")
	for _, want := range []string{"-F /dev/null", "BatchMode=yes", "ForwardAgent=no", "IdentitiesOnly=yes", "IdentityFile=/k",
		"UserKnownHostsFile=/kh", "StrictHostKeyChecking=yes", "ControlMaster=auto", "ControlPath=/cm/lab", "ProxyCommand=none",
		"HostKeyAlias=switchboard-lab", "-- h x"} {
		if !strings.Contains(a, want) {
			t.Errorf("ssh args lack %q: %s", want, a)
		}
	}
	if ShellJoin([]string{"/a b/sb-node", "it's"}) != `'/a b/sb-node' 'it'\''s'` {
		t.Error(ShellJoin([]string{"/a b/sb-node", "it's"}))
	}
}

func TestKeysAndValidation(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "k")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if err := CheckKey(key); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(dir, "locked")
	_ = exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "secret", "-f", locked).Run()
	t.Setenv("SSH_AUTH_SOCK", "")
	if err := CheckKey(locked); err == nil || !strings.Contains(err.Error(), "passphrase") {
		t.Fatalf("passphrase key: %v", err)
	}
	if pub, err := PublicKey(key); err != nil || !strings.HasPrefix(pub, "ssh-ed25519 ") {
		t.Fatalf("pub %q %v", pub, err)
	}
	m, err := New(Config{StateDir: t.TempDir(), Home: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Add(AddRequest{Name: "lab", Host: "127.0.0.1", Port: 1, User: "dev"}); err == nil || !strings.Contains(err.Error(), "no default SSH key") {
		t.Fatalf("no default key: %v", err)
	}
	for _, bad := range []AddRequest{{Name: "Lab", Host: "h", User: "u", Key: key}, {Name: "a", Host: "-oProxyCommand=x", User: "u", Key: key},
		{Name: "a", Host: "h", User: "u", Key: key, Roots: []string{"rel/dir"}}} {
		if _, err := m.Add(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	v, err := m.Add(AddRequest{Name: "lab", Host: "127.0.0.1", Port: 1, User: "dev", Key: key, Roots: []string{"~/work"}})
	if err != nil {
		t.Fatal(err)
	}
	if v.State != StateUntrusted || !strings.HasPrefix(v.PublicKey, "ssh-ed25519") || v.AuthorizedKeys != "~/.ssh/authorized_keys" {
		t.Fatalf("view %+v", v)
	}
	if _, err := m.Trust("lab", "SHA256:whatever"); err == nil {
		t.Fatal("trusted a key nobody fetched")
	}
	b, _ := os.ReadFile(filepath.Join(m.cfg.StateDir, "machines.json"))
	if strings.Contains(string(b), "PRIVATE KEY") {
		t.Fatal("a secret in machines.json")
	}
	if err := m.Remove("lab", true, false); err != ErrOffline {
		t.Fatalf("remove with uninstall while offline: %v", err)
	}
	if err := m.Remove("lab", false, false); err != nil || m.Known("lab") {
		t.Fatalf("remove config only: %v", err)
	}
}

// A machine's default harness is stored, checked against the harnesses
// Switchboard knows, cleared with "", and changing only it keeps the
// machine as it is (no reconnect, nothing else touched).
func TestEditDefaultHarness(t *testing.T) {
	m, err := New(Config{StateDir: t.TempDir(), Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	addTrusted(m, "lab", "~/work")
	m.mu.Lock()
	m.all["lab"].OS = "linux"
	m.mu.Unlock()
	s := func(v string) *string { return &v }

	v, err := m.Edit("lab", EditRequest{DefaultHarness: s("claude")})
	if err != nil || v.DefaultHarness != "claude" {
		t.Fatalf("set: %+v %v", v, err)
	}
	if c, _ := m.machineCopy("lab"); c.OS != "linux" || c.Host != "lab.lan" {
		t.Fatalf("a default-only edit changed the machine: %+v", c)
	}
	if _, err := m.Edit("lab", EditRequest{DefaultHarness: s("vim")}); err == nil || !strings.Contains(err.Error(), `no harness "vim"`) {
		t.Fatalf("unknown harness: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(m.cfg.StateDir, "machines.json"))
	if !strings.Contains(string(b), `"default_harness": "claude"`) && !strings.Contains(string(b), `"default_harness":"claude"`) {
		t.Fatalf("not stored: %s", b)
	}
	if l := m.ListMain(); len(l) != 1 || l[0].DefaultHarness != "claude" {
		t.Fatalf("main view %+v", l)
	}
	if v, err = m.Edit("lab", EditRequest{DefaultHarness: s("")}); err != nil || v.DefaultHarness != "" {
		t.Fatalf("clear: %+v %v", v, err)
	}
}

func TestCertificateTransport(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "fake")
	t.Setenv("SSH_AGENT_PID", "123")
	t.Setenv("SSH_ASKPASS", "fake")
	for _, v := range sshEnv() {
		if strings.HasPrefix(v, "SSH_AUTH_SOCK=") || strings.HasPrefix(v, "SSH_AGENT_PID=") || strings.HasPrefix(v, "SSH_ASKPASS") {
			t.Error("inherited SSH environment")
		}
	}
	s := SSH{Name: "lab", Host: "example.com", Port: 22, User: "owner", Key: "/g/id_ed25519", Certificate: "/g/id_ed25519-cert.pub", Generation: "one", KnownHosts: "/kh", ControlDir: "/cm"}
	for _, args := range [][]string{s.Args("true"), s.sftpArgs()} {
		a := strings.Join(args, " ")
		for _, v := range []string{"IdentityAgent=none", "PreferredAuthentications=publickey", "PubkeyAcceptedAlgorithms=ssh-ed25519-cert-v01@openssh.com", "IdentityFile=/g/id_ed25519", "StrictHostKeyChecking=yes", "IdentitiesOnly=yes", "HostKeyAlias=switchboard-lab"} {
			if !strings.Contains(" "+a+" ", " "+v+" ") {
				t.Error(v, a)
			}
		}
		if strings.Contains(a, "CertificateFile=") || strings.Count(a, "IdentityFile=") != 1 || strings.Count(a, "PubkeyAcceptedAlgorithms=") != 1 {
			t.Fatal(a)
		}
	}
	first := strings.Join(s.Args("true"), " ")
	s.Generation = "two"
	if first == strings.Join(s.Args("true"), " ") {
		t.Fatal("shared socket")
	}
	s.ControlDir = "/" + strings.Repeat("x", 80)
	if args := strings.Join(s.Args("true"), " "); !strings.Contains(args, "ControlMaster=no -o ControlPath=none") {
		t.Fatal("attempted to use an overlong control socket")
	}
}

func TestNoLegacyIdentityFallback(t *testing.T) {
	dir := t.TempDir()
	store, err := sshca.Open(dir, time.Now, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	m, err := New(Config{Home: dir, StateDir: dir, Credentials: store})
	if err != nil {
		t.Fatal(err)
	}
	mm := Machine{Name: "lab", Host: "example.com", Key: filepath.Join(dir, "legacy")}
	if tr, err := m.transport(mm); err == nil || tr != nil {
		t.Fatal("accepted legacy login")
	}
	if view := m.view(&mm); view.State != StateError || !strings.Contains(view.Reason, "setup") || view.PublicKey != "" {
		t.Fatal(view)
	}
	mm.SSHServer, mm.SSHCA = "server", "fingerprint"
	if tr, err := m.transport(mm); err == nil || tr != nil {
		t.Fatal("fell back after credential failure")
	}
	if err := (SSH{Key: mm.Key}).valid(); err == nil {
		t.Fatal("accepted bare key")
	}
}
