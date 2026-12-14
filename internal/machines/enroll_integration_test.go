package machines

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"switchboard/internal/sshca"
)

// Build sb-machine:test from test/machines/Dockerfile.machine and the
// matching development sb-node builds (make sb-node VERSION=dev).
// Set SWITCHBOARD_TEST_SSHD_IMAGE and SWITCHBOARD_TEST_NODE_DIR. Only a
// disposable loopback target and temporary credentials are used.
func TestEnrollmentAgainstDisposableSSHD(t *testing.T) {
	image := os.Getenv("SWITCHBOARD_TEST_SSHD_IMAGE")
	if image == "" {
		t.Skip("set SWITCHBOARD_TEST_SSHD_IMAGE to run against disposable sshd")
	}
	nodeDir := os.Getenv("SWITCHBOARD_TEST_NODE_DIR")
	if !filepath.IsAbs(nodeDir) {
		t.Fatal("set SWITCHBOARD_TEST_NODE_DIR to the absolute development sb-node build directory")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	run := func(binary string, args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, binary, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", binary, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	dir := t.TempDir()
	key := filepath.Join(dir, "bootstrap")
	run("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key)
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	id := run("docker", "run", "--detach", "--publish", "127.0.0.1::22", "--env", "SB_USER=dev",
		"--env", "SB_PUBKEY="+strings.TrimSpace(string(pub)), image)
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if t.Failed() {
			if out, err := exec.CommandContext(cleanup, "docker", "logs", "--tail", "25", id).CombinedOutput(); err == nil {
				t.Logf("disposable sshd log:\n%s", out)
			}
		}
		if out, err := exec.CommandContext(cleanup, "docker", "rm", "-f", id).CombinedOutput(); err != nil {
			t.Errorf("remove disposable sshd: %v: %s", err, out)
		}
	})
	addr := run("docker", "port", id, "22/tcp")
	host, ps, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" {
		t.Fatalf("expected a loopback fixture, got %q", addr)
	}
	port, err := strconv.Atoi(ps)
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := Keyscan(ctx, host, port); err == nil {
			break
		}
		if err := ctx.Err(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	now := time.Now().UTC()
	ca, _ := testCA(t, dir, &now)
	status, err := ca.Status()
	if err != nil {
		t.Fatal(err)
	}
	pair, err := ca.Current(status.Server, status.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	run("ssh-keygen", "-L", "-f", pair.Certificate)
	m, err := New(Config{StateDir: dir, Home: dir, NodeDir: nodeDir, Credentials: ca, SetupKey: key,
		OnlyAgents: true, Retry: 100 * time.Millisecond, MaxRetry: 500 * time.Millisecond,
		Heartbeat: 100 * time.Millisecond, Dead: 600 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	m.Start(newSink(t))
	in := AddRequest{Name: "lab", Host: host, User: "dev", Port: port, Roots: []string{"~/work"}}
	e, err := m.PrepareEnrollment(ctx, in, true)
	if err != nil {
		t.Fatal(err)
	}
	e.Actor, e.Deadline = e.Signer, now.Add(EnrollmentWindow)
	if err = m.EnrollApproved(e); err != nil {
		t.Fatal(err)
	}
	mm, ok := m.machineCopy(in.Name)
	if !ok || mm.Key != "" || !mm.OwnRule {
		t.Fatal("certificate enrollment did not register a certificate-only machine")
	}
	tr, err := m.transport(mm)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	file := filepath.Join(dir, "probe")
	if err := os.WriteFile(file, []byte("certificate SFTP probe\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := tr.Upload(ctx, file, "/home/dev/work/probe"); err != nil {
		t.Fatal(err)
	}
	if out, err := tr.Shell(ctx, "cat ~/work/probe"); err != nil || string(out) != "certificate SFTP probe\n" {
		t.Fatalf("certificate login after SFTP: %q, %v", out, err)
	}
	tr.Close()
	waitOnline := func(want bool) {
		t.Helper()
		for m.Online(in.Name) != want {
			select {
			case <-ctx.Done():
				v, _ := m.Get(in.Name)
				t.Fatalf("waiting for online=%t: %s: %s", want, v.State, v.Reason)
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	waitOnline(true) // certificate SFTP installed sb-node and the node answered
	run("docker", "pause", id)
	t.Cleanup(func() { _ = exec.Command("docker", "unpause", id).Run() })
	waitOnline(false)
	run("docker", "unpause", id)
	waitOnline(true)
	if err := m.Remove(in.Name, false, false); err != nil {
		t.Fatal(err)
	}
	if rules := run("docker", "exec", id, "cat", "/home/dev/.ssh/authorized_keys"); rules != strings.TrimSpace(string(pub)) {
		t.Fatal("removal did not leave exactly the bootstrap key")
	}

	// The setup agent supplies the key even when the enrollment process
	// only has the public half. The certificate login never uses this agent.
	agentDir, err := os.MkdirTemp("/tmp", "sb-test-agent-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(agentDir)
	socket := filepath.Join(agentDir, "agent.sock")
	agentCtx, stopAgent := context.WithCancel(ctx)
	agent := exec.CommandContext(agentCtx, "ssh-agent", "-D", "-a", socket)
	if err := agent.Start(); err != nil {
		stopAgent()
		t.Fatal(err)
	}
	defer func() { stopAgent(); _ = agent.Wait() }()
	for {
		if _, err := os.Stat(socket); err == nil {
			break
		}
		if err := ctx.Err(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	add := exec.CommandContext(ctx, "ssh-add", key)
	add.Env = append(sshEnv(), "SSH_AUTH_SOCK="+socket)
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("add disposable key to setup agent: %v: %s", err, out)
	}
	m.Stop()
	withAgent, err := New(Config{StateDir: dir, Home: dir, Credentials: ca, SetupKey: key + ".pub", SetupAgent: socket})
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := withAgent.PrepareEnrollment(ctx, in, true)
	if err != nil {
		t.Fatal(err)
	}
	candidate.Actor, candidate.Deadline = candidate.Signer, now.Add(EnrollmentWindow)
	if err := withAgent.EnrollApproved(candidate); err != nil {
		t.Fatal(err)
	}
	if err := withAgent.Remove(in.Name, false, false); err != nil {
		t.Fatal(err)
	}

	// Enable password setup only inside the disposable container. The
	// Switchboard process itself must use the controlling terminal for it.
	password := rand.Text()
	setPassword := exec.CommandContext(ctx, "docker", "exec", "-i", id, "chpasswd")
	setPassword.Stdin = strings.NewReader("dev:" + password + "\n")
	if err := setPassword.Run(); err != nil {
		t.Fatal(err)
	}
	run("docker", "exec", id, "sh", "-c",
		"printf 'PasswordAuthentication yes\\n' > /etc/ssh/sshd_config.d/00-switchboard-password.conf && kill -HUP 1")
	for {
		if _, err := Keyscan(ctx, host, port); err == nil {
			break
		}
		if err := ctx.Err(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSSHDPasswordEnrollmentChild$", "-test.v")
	child.Env = append(os.Environ(), "SWITCHBOARD_TEST_SSHD_CHILD_DIR="+dir, "SWITCHBOARD_TEST_SSHD_CHILD_PORT="+ps)
	term, err := pty.Start(child)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	stopReading := context.AfterFunc(ctx, func() { _ = term.Close() })
	defer stopReading()
	var output bytes.Buffer
	answered := false
	for {
		var buf [1024]byte
		n, err := term.Read(buf[:])
		output.Write(buf[:n])
		if !answered && bytes.Contains(output.Bytes(), []byte("password:")) {
			answered = true
			if _, err := io.WriteString(term, password+"\n"); err != nil {
				t.Fatal(err)
			}
		}
		if err != nil {
			break
		}
	}
	if err := child.Wait(); err != nil || !answered {
		t.Fatalf("password enrollment: %v\n%s", err, strings.ReplaceAll(output.String(), password, "[fixture password]"))
	}
}

func TestSSHDPasswordEnrollmentChild(t *testing.T) {
	dir := os.Getenv("SWITCHBOARD_TEST_SSHD_CHILD_DIR")
	if dir == "" {
		t.Skip("subprocess for disposable sshd integration")
	}
	port, err := strconv.Atoi(os.Getenv("SWITCHBOARD_TEST_SSHD_CHILD_PORT"))
	if err != nil {
		t.Fatal(err)
	}
	ca, err := sshca.Open(dir, time.Now, func(d string) bool { return d == "phone" })
	if err != nil {
		t.Fatal(err)
	}
	m, err := New(Config{StateDir: dir, Home: dir, Credentials: ca})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	e, err := m.StageOwner(ctx, AddRequest{Name: "lab", Host: "127.0.0.1", User: "dev", Port: port}, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.OwnerDecision(ctx, e.ID, "owner", "confirm", e.Fingerprint, false); err != nil {
		t.Fatal(err)
	}
	err = e.Setup(ctx, "", func() error {
		_, err := m.OwnerDecision(ctx, e.ID, "owner", "apply", "", false)
		return err
	}, func(added bool) error {
		committed, err := m.OwnerDecision(ctx, e.ID, "owner", "commit", "", added)
		if err == nil && !committed {
			return fmt.Errorf("enrollment did not commit")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Remove("lab", false, false); err != nil {
		t.Fatal(err)
	}
}
