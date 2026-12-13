package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"switchboard/internal/fsutil"
	"switchboard/internal/host"
)

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"5242880": 5242880, "5MB": 5 << 20, "512kb": 512 << 10, "1GB": 1 << 30, "10B": 10} {
		if got, err := parseSize(in); err != nil || got != want {
			t.Errorf("parseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "MB", "-1", "5 apples"} {
		if _, err := parseSize(bad); err == nil {
			t.Errorf("parseSize(%q) accepted", bad)
		}
	}
}

// chunky hands out its data in pieces of varying size, as a pipe does.
type chunky struct {
	data []byte
	i    int
}

func (c *chunky) Read(p []byte) (int, error) {
	if len(c.data) == 0 {
		return 0, io.EOF
	}
	n := min(len(p), len(c.data), 1+c.i*7919%40000)
	c.i++
	copy(p, c.data[:n])
	c.data = c.data[n:]
	return n, nil
}

func terminalOutput(n int) []byte {
	var b bytes.Buffer
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, "\x1b[32mline %07d\x1b[0m the agent prints something\r\n", i)
	}
	return b.Bytes()
}

func TestPipeLogRotatesAndKeepsTheTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "terminal.log")
	out := terminalOutput(3 << 20)
	pipeLog(&chunky{data: out}, &fsutil.CappedFile{Path: path, Max: 1 << 20, Keep: 1})
	cur, _ := os.ReadFile(path)
	prev, _ := os.ReadFile(path + ".1")
	if len(cur) > 1<<20 || len(prev) > 1<<20 || len(prev) == 0 {
		t.Fatalf("sizes: .1 %d, current %d", len(prev), len(cur))
	}
	if _, err := os.Stat(path + ".2"); err == nil {
		t.Fatal("kept more than one old file")
	}
	// Read as a person would after a rotation, .1 then the current file:
	// the end of what was printed, unbroken.
	if !bytes.HasSuffix(out, append(prev, cur...)) {
		t.Fatal(".1 followed by terminal.log is not the tail of the output")
	}
}

func TestPipeLogKeepsReadingWhenItCannotWrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "gone")
	done := make(chan struct{})
	go func() {
		pipeLog(&chunky{data: terminalOutput(2 << 20)}, &fsutil.CappedFile{Path: filepath.Join(dir, "terminal.log"), Max: 1 << 20, Keep: 1})
		close(done)
	}()
	select {
	case <-done: // drained to the end though nothing could be written
	case <-time.After(10 * time.Second):
		t.Fatal("pipe-log stopped reading")
	}
}

// TestPipeLogUnderTmux runs the real thing: a terminal in a scratch tmux
// server piped into the built binary's pipe-log, then a terminal from
// before (cat >>) moved to it with Repipe, with no output lost.
func TestPipeLogUnderTmux(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary, runs tmux")
	}
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("no tmux")
	}
	sb := filepath.Join(t.TempDir(), "switchboard")
	if b, err := exec.Command("go", "build", "-o", sb, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
	rnd := make([]byte, 4)
	_, _ = rand.Read(rnd)
	tm := host.Tmux{Socket: "sbtest-ret-" + hex.EncodeToString(rnd)}
	defer exec.Command("tmux", "-L", tm.Socket, "kill-server").Run()

	dir := t.TempDir()
	logA := filepath.Join(dir, "a", "terminal.log")
	_ = os.MkdirAll(filepath.Dir(logA), 0o700)
	// ~1.2 MB of numbered lines, then it waits to be killed.
	script := `i=0; while [ $i -lt 20000 ]; do i=$((i+1)); echo "line $i padding padding padding padding"; done; echo END; sleep 600`
	if err := tm.StartPiped("ret-a", dir, nil, []string{"sh", "-c", script},
		[]string{sb, "pipe-log", "--max", "256KB", logA}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(readBoth(logA), "END") })
	both := readBoth(logA)
	if st, _ := os.Stat(logA); st.Size() > 256<<10 {
		t.Fatalf("terminal.log is %d bytes, over the cap", st.Size())
	}
	if _, err := os.Stat(logA + ".1"); err != nil {
		t.Fatal("never rotated:", err)
	}
	checkConsecutive(t, both, 20000)

	// A session from before: `cat >>`, moved to pipe-log while it prints.
	logB := filepath.Join(dir, "b", "terminal.log")
	_ = os.MkdirAll(filepath.Dir(logB), 0o700)
	slow := `i=0; while [ $i -lt 400 ]; do i=$((i+1)); echo "line $i"; sleep 0.005; done; echo END; sleep 600`
	if err := tm.Start("ret-b", dir, nil, []string{"sh", "-c", slow}, logB); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := tm.Repipe("ret-b", []string{sb, "pipe-log", "--max", "1MB", logB}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(readBoth(logB), "END") })
	checkConsecutive(t, readBoth(logB), 400)
}

func readBoth(path string) string {
	a, _ := os.ReadFile(path + ".1")
	b, _ := os.ReadFile(path)
	return string(a) + string(b)
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out")
}

// checkConsecutive: the numbered lines in out run without a hole up to last.
func checkConsecutive(t *testing.T, out string, last int) {
	t.Helper()
	prev := 0
	for _, l := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		var n int
		if _, err := fmt.Sscanf(l, "line %d", &n); err != nil {
			continue
		}
		if prev != 0 && n != prev+1 {
			t.Fatalf("line %d follows line %d", n, prev)
		}
		prev = n
	}
	if prev != last {
		t.Fatalf("last line %d, want %d", prev, last)
	}
}

func TestPipeLogRedactsAcrossReads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "terminal.log")
	pipeLog(io.MultiReader(strings.NewReader("ok sb"), strings.NewReader("t_hidden1\nsk-ant-hidden2\n-----BEGIN EC PRIVATE KEY-----\nhidden3\n-----END EC PRIVATE KEY-----\nend")), &fsutil.CappedFile{Path: path, Max: 1024, Keep: 1})
	b, err := os.ReadFile(path)
	if err != nil || bytes.Contains(b, []byte("hidden")) || !bytes.Contains(b, []byte("end")) {
		t.Fatalf("terminal log redaction failed: %v", err)
	}
}
