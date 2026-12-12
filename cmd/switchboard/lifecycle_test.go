package main

import (
	"bufio"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"switchboard/internal/client"
)

// buildStamped builds this command (and sb-node) with the Makefile's
// version flags, as `make build` does.
func buildStamped(t *testing.T) (sb, sbNode string) {
	t.Helper()
	dir := t.TempDir()
	ld := "-X switchboard/internal/version.Version=1.4.0 -X switchboard/internal/version.build=812 " +
		"-X switchboard/internal/version.Commit=0123456789abcdef0123456789abcdef01234567"
	sb, sbNode = filepath.Join(dir, "switchboard"), filepath.Join(dir, "sb-node")
	for out, pkg := range map[string]string{sb: ".", sbNode: "../sb-node"} {
		if b, err := exec.Command("go", "build", "-ldflags", ld, "-o", out, pkg).CombinedOutput(); err != nil {
			t.Fatalf("go build %s: %v\n%s", pkg, err, b)
		}
	}
	return sb, sbNode
}

func TestVersionStamped(t *testing.T) {
	if testing.Short() {
		t.Skip("builds binaries")
	}
	sb, sbNode := buildStamped(t)
	out, err := exec.Command(sb, "version", "--json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	if v["version"] != "1.4.0" || v["build"] != 812.0 || v["commit"] != "0123456789abcdef0123456789abcdef01234567" ||
		v["api"] != 1.0 || v["node_proto"] != 1.0 || v["registry_schema"] == nil {
		t.Fatalf("version --json: %s", out)
	}
	out, _ = exec.Command(sb, "version").Output()
	if !strings.HasPrefix(string(out), "switchboard 1.4.0 (build 812, 0123456789ab) ") {
		t.Fatalf("version: %q", out)
	}
	// sb-node carries the same version (it names its folder).
	out, _ = exec.Command(sbNode, "version").Output()
	if strings.TrimSpace(string(out)) != "1.4.0" {
		t.Fatalf("sb-node version %q", out)
	}
}

const sleeperAgent = `
name = "sleeper"
command = ["sh", "-c", "echo sleeper-ready; exec sleep 3600"]
[keys]
submit = ["Enter"]
interrupt = ["Escape"]
[screen]
busy = "WORKING"
ready = "sleeper-ready"
`

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// scratch is a test server: its own state, port and tmux socket.
type scratch struct {
	t                     *testing.T
	sb, addr, sock, state string
	env                   []string
	cmd                   *exec.Cmd
	log                   *syncBuf // written by the child's output copier
}

func (s *scratch) start() {
	s.t.Helper()
	s.cmd = exec.Command(s.sb, "serve", "--addr", s.addr, "--state", s.state, "--tmux-socket", s.sock,
		"--no-sandbox", "--allow-host-agents", "--log", "-", "--agents", filepath.Join(s.state, "..", "agents"),
		"--channels-dir", filepath.Join(s.state, "..", "channels"), "--sb-node-dir", filepath.Join(s.state, "..", "sb-node"))
	s.log = &syncBuf{}
	s.cmd.Env, s.cmd.Stdout, s.cmd.Stderr = s.env, s.log, s.log
	if err := s.cmd.Start(); err != nil {
		s.t.Fatal(err)
	}
	// Health from loopback needs no token.
	hc := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	deadline := time.Now().Add(20 * time.Second)
	for {
		resp, err := hc.Get("https://" + s.addr + "/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return
			}
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("scratch server not healthy (last: %v)\n%s", err, s.log.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (s *scratch) run(args ...string) (string, error) {
	c := exec.Command(s.sb, args...)
	c.Env = s.env
	out, err := c.CombinedOutput()
	return string(out), err
}

// stop sends SIGTERM and waits for a clean exit.
func (s *scratch) stop() time.Duration {
	s.t.Helper()
	start := time.Now()
	_ = s.cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan error, 1)
	go func() { done <- s.cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			s.t.Fatalf("serve exited with %v\n%s", err, s.log.String())
		}
	case <-time.After(20 * time.Second):
		_ = s.cmd.Process.Kill()
		s.t.Fatalf("serve did not stop on SIGTERM\n%s", s.log.String())
	}
	return time.Since(start)
}

// TestServeStopsGracefully runs a scratch server, starts a session in its
// tmux, and stops it with SIGTERM: the SSE client is told and let go, the
// exit is 0 and quick, and the session's terminal outlives the server and
// is reattached by the next one.
func TestServeStopsGracefully(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a server")
	}
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("no tmux")
	}
	sb, _ := buildStamped(t)
	root := t.TempDir()
	for _, d := range []string{"agents", "cfg", "state", "work", "sb-node"} {
		_ = os.MkdirAll(filepath.Join(root, d), 0o700)
	}
	if err := os.WriteFile(filepath.Join(root, "agents", "sleeper.toml"), []byte(sleeperAgent), 0o600); err != nil {
		t.Fatal(err)
	}
	rnd := make([]byte, 4)
	_, _ = rand.Read(rnd)
	s := &scratch{t: t, sb: sb, addr: freeAddr(t), sock: "sbtest-" + hex.EncodeToString(rnd), state: filepath.Join(root, "state")}
	// Its own config (the CLI's credentials) and state: never the live ones.
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "SWITCHBOARD_") && !strings.HasPrefix(e, "XDG_") {
			s.env = append(s.env, e)
		}
	}
	s.env = append(s.env, "XDG_CONFIG_HOME="+filepath.Join(root, "cfg"), "XDG_STATE_HOME="+filepath.Join(root, "xdg-state"))
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-L", s.sock, "kill-server").Run()
		tmp := os.Getenv("TMUX_TMPDIR")
		if tmp == "" {
			tmp = "/tmp"
		}
		_ = os.Remove(filepath.Join(tmp, "tmux-"+strconv.Itoa(os.Getuid()), s.sock))
	})

	s.start()
	if out, err := s.run("health"); err != nil || !strings.HasPrefix(out, "ok: switchboard 1.4.0 (build 812)") {
		t.Fatalf("switchboard health: %v\n%s", err, out)
	}
	if out, err := s.run("start", "sleeper", "--dir", filepath.Join(root, "work"), "--name", "nap", "--no-wait"); err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, out, s.log.String())
	}
	cred, err := client.LoadCredentials(filepath.Join(root, "cfg", "switchboard", "client.json"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.New(cred)
	if err != nil {
		t.Fatal(err)
	}
	var sess struct{ ID, Terminal, Status string }
	deadline := time.Now().Add(10 * time.Second)
	for sess.Terminal == "" || sess.Status == "starting" {
		if err := c.Do("GET", "/sessions/nap", nil, &sess); err != nil || time.Now().After(deadline) {
			t.Fatalf("session nap: %v %+v\n%s", err, sess, s.log.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := exec.Command("tmux", "-L", s.sock, "has-session", "-t", sess.Terminal).Run(); err != nil {
		t.Fatalf("the session's terminal is not in tmux: %v", err)
	}
	var v struct{ Version string }
	if err := c.Do("GET", "/version", nil, &v); err != nil || v.Version != "1.4.0" {
		t.Fatalf("GET /version: %v %+v", err, v)
	}

	// An SSE client, with the CLI's own token.
	req, _ := http.NewRequest("GET", cred.URL+"/events", nil)
	req.Header.Set("Authorization", "Bearer "+cred.Token)
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	resp, err := hc.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("GET /events: %v", err)
	}
	restarting := make(chan bool, 1)
	go func() {
		defer resp.Body.Close()
		got := false
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), "data: ") && strings.Contains(sc.Text(), `"type":"server.restarting"`) {
				got = true
			}
		}
		restarting <- got // the stream ended
	}()
	time.Sleep(200 * time.Millisecond)

	took := s.stop()
	select {
	case got := <-restarting:
		if !got {
			t.Fatal("the SSE stream ended without server.restarting")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the SSE stream did not end")
	}
	if took > 10*time.Second {
		t.Errorf("SIGTERM took %s", took)
	}
	if !strings.Contains(s.log.String(), "stopped cleanly") {
		t.Errorf("no clean stop in the log:\n%s", s.log.String())
	}
	// The session outlived the server.
	if err := exec.Command("tmux", "-L", s.sock, "has-session", "-t", sess.Terminal).Run(); err != nil {
		t.Fatalf("shutdown killed the session's terminal: %v", err)
	}
	if _, _, err := c.Get("/health"); err == nil {
		t.Fatal("still answering after SIGTERM")
	}

	// The next server reattaches it.
	s.start()
	var again struct{ Status string }
	if err := c.Do("GET", "/sessions/nap", nil, &again); err != nil || again.Status == "lost" || again.Status == "exited" {
		t.Fatalf("after a restart: %v %+v\n%s", err, again, s.log.String())
	}
	s.stop()
	var x *exec.ExitError
	if err := exec.Command("tmux", "-L", s.sock, "has-session", "-t", sess.Terminal).Run(); errors.As(err, &x) {
		t.Fatalf("second shutdown killed the session: %v", err)
	}
}
