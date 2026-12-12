package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestServeLogFile: serve's three kinds of log line (slog, the standard
// log package, and fmt to os.Stderr) all land in the file, readable, and
// stderr is given back afterwards.
func TestServeLogFile(t *testing.T) {
	prev := slog.Default()
	defer slog.SetDefault(prev)
	origStderr := os.Stderr
	path := filepath.Join(t.TempDir(), "logs", "server.log")

	stop, err := startServeLog(path)
	if err != nil {
		t.Fatal(err)
	}
	slog.Info("listening", "url", "https://127.0.0.1:7317")
	log.Printf("switchboard: titling s1: %v", errors.New("boom"))
	fmt.Fprintln(os.Stderr, "switchboard: saving registry: disk full")
	fmt.Fprintln(os.Stderr, "switchboard: warning: docker down")
	stop()
	stop() // twice is harmless
	if os.Stderr != origStderr {
		t.Fatal("stderr not restored")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, want := range []string{
		`level=INFO msg=listening url=https://127.0.0.1:7317`,
		`level=INFO msg="titling s1: boom"`,
		`level=INFO msg="saving registry: disk full"`,
		`level=WARN msg="warning: docker down"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("log mode %v", st.Mode())
	}
}

func TestServeLogPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	want := filepath.Join(home, ".local", "state", "switchboard", "log", "server.log")
	if runtime.GOOS == "darwin" {
		want = filepath.Join(home, "Library", "Logs", "Switchboard", "server.log")
	}
	if got := serveLogPath(""); got != want {
		t.Errorf("default %s, want %s", got, want)
	}
	if serveLogPath("-") != "-" {
		t.Error("- is stderr")
	}
	if got := serveLogPath("rel.log"); !filepath.IsAbs(got) {
		t.Errorf("relative kept: %s", got)
	}
	// Never inside the state directory on macOS (backups and the state's
	// own rules stay clear of it).
	if runtime.GOOS == "darwin" && strings.HasPrefix(serveLogPath(""), defaultStateDir()) {
		t.Errorf("log %s inside the state dir %s", serveLogPath(""), defaultStateDir())
	}
}

func TestPrepareSandboxWaitsForDocker(t *testing.T) {
	prev, prevFirst := slog.Default(), dockerRetryFirst
	defer func() { slog.SetDefault(prev); dockerRetryFirst = prevFirst }()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	dockerRetryFirst = 5 * time.Millisecond

	var calls atomic.Int32
	ready := make(chan struct{})
	prepareSandbox(context.Background(), func() error {
		if calls.Add(1) < 3 {
			return errors.New("Cannot connect to the Docker daemon")
		}
		return nil
	}, func() { close(ready) })
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatalf("never ready after %d tries", calls.Load())
	}
	if calls.Load() != 3 {
		t.Errorf("%d tries", calls.Load())
	}

	// Ready at once: no goroutine, ok called synchronously.
	done := false
	prepareSandbox(context.Background(), func() error { return nil }, func() { done = true })
	if !done {
		t.Error("not ready at once")
	}

	// A stop ends the wait.
	ctx, cancel := context.WithCancel(context.Background())
	var n atomic.Int32
	prepareSandbox(ctx, func() error { n.Add(1); return errors.New("down") }, func() { t.Error("ready?") })
	cancel()
	time.Sleep(50 * time.Millisecond)
	after := n.Load()
	time.Sleep(50 * time.Millisecond)
	if n.Load() != after {
		t.Error("kept trying after the stop")
	}
}

// TestServeDefaultLogAndLogsCommand runs the binary: serve with no --log
// writes to the default place under $HOME (a temporary one), and
// `switchboard logs` reads it back. The serve here fails at once (a
// public address), after its log is open and before it touches any state.
func TestServeDefaultLogAndLogsCommand(t *testing.T) {
	if testing.Short() {
		t.Skip("builds binaries")
	}
	sb, _ := buildStamped(t)
	home := t.TempDir()
	env := []string{"HOME=" + home, "XDG_STATE_HOME=" + filepath.Join(home, "st"), "XDG_CONFIG_HOME=" + filepath.Join(home, "cfg"), "PATH=" + os.Getenv("PATH")}
	cmd := exec.Command(sb, "serve", "--addr", "8.8.8.8:7399")
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("serve on a public address started: %s", out)
	}
	logPath := filepath.Join(home, "st", "switchboard", "log", "server.log")
	if runtime.GOOS == "darwin" {
		logPath = filepath.Join(home, "Library", "Logs", "Switchboard", "server.log")
	}
	if !strings.Contains(string(out), "logging to "+logPath) {
		t.Errorf("stderr doesn't say where the log is: %s", out)
	}
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `level=INFO msg=starting version="1.4.0 (build 812`) || !strings.Contains(string(b), "level=ERROR msg=\"serve stopped\"") {
		t.Errorf("log:\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(home, "st", "switchboard", "registry.json")); err == nil {
		t.Error("touched the state")
	}

	cmd = exec.Command(sb, "logs", "-n", "1")
	cmd.Env = env
	got, err := cmd.Output()
	if err != nil || !strings.Contains(string(got), "serve stopped") || strings.Count(string(got), "\n") != 1 {
		t.Fatalf("logs -n 1: %v %q", err, got)
	}
}
