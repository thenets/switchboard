package logx

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDirFor(t *testing.T) {
	cases := []struct{ goos, home, xdg, want string }{
		{"darwin", "/Users/a", "", "/Users/a/Library/Logs/Switchboard"},
		{"darwin", "/Users/a", "/x", "/Users/a/Library/Logs/Switchboard"},
		{"linux", "/home/a", "", "/home/a/.local/state/switchboard/log"},
		{"linux", "/home/a", "/srv/st", "/srv/st/switchboard/log"},
	}
	for _, c := range cases {
		if got := dirFor(c.goos, c.home, c.xdg); got != c.want {
			t.Errorf("dirFor(%s, %s, %q) = %s, want %s", c.goos, c.home, c.xdg, got, c.want)
		}
	}
}

func TestDefaultPathFollowsHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	p := DefaultPath()
	if !strings.HasPrefix(p, home+string(filepath.Separator)) || filepath.Base(p) != "server.log" {
		t.Fatalf("DefaultPath %s not under %s", p, home)
	}
	// Never inside the state directory on macOS.
	if strings.Contains(p, filepath.Join(".local", "state", "switchboard")+string(filepath.Separator)) && filepath.Base(filepath.Dir(p)) != "log" {
		t.Fatalf("log inside the state dir: %s", p)
	}
	if filepath.Dir(CrashPath()) != filepath.Dir(p) {
		t.Fatalf("crash log %s not beside %s", CrashPath(), p)
	}
}

func TestRotatingRotatesAndKeeps(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	path := filepath.Join(dir, "server.log")
	r, err := OpenRotating(path, 100, 3)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("x", 39) + "\n" // 40 bytes: two per file
	for i := 0; i < 11; i++ {
		if _, err := fmt.Fprintf(r, "%02d%s", i, line[2:]); err != nil {
			t.Fatal(err)
		}
	}
	r.Close()
	st, err := os.Stat(dir)
	if err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("log dir mode %v %v", st.Mode(), err)
	}
	// 11 lines, two per file: live has 10; .1 has 08 09; .2 06 07; .3 04 05;
	// 00–03 were dropped (keep 3).
	want := map[string]string{"": "10", ".1": "08", ".2": "06", ".3": "04"}
	for suf, first := range want {
		b, err := os.ReadFile(path + suf)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(b), first) {
			t.Errorf("%s starts %q, want %s", suf, b[:2], first)
		}
		if len(b) > 100 {
			t.Errorf("%s is %d bytes, over the limit", suf, len(b))
		}
		if st, _ := os.Stat(path + suf); st.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v", suf, st.Mode())
		}
	}
	if _, err := os.Stat(path + ".4"); !os.IsNotExist(err) {
		t.Errorf("a 4th copy exists")
	}
}

func TestRotatingAppendsAndCountsExisting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	os.WriteFile(path, bytes.Repeat([]byte("a"), 90), 0o600)
	r, _ := OpenRotating(path, 100, 2)
	r.Write([]byte("0123456789\n")) // 90+11 > 100: rotates first
	r.Close()
	if b, _ := os.ReadFile(path); string(b) != "0123456789\n" {
		t.Fatalf("live %q", b)
	}
	if b, _ := os.ReadFile(path + ".1"); len(b) != 90 {
		t.Fatalf(".1 has %d bytes", len(b))
	}
}

func TestRotatingConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	r, _ := OpenRotating(path, 1000, 50)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				r.Write([]byte("0123456789abcdefghi\n"))
			}
		}()
	}
	wg.Wait()
	r.Close()
	total := 0
	files, _ := filepath.Glob(path + "*")
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, l := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
			if l != "0123456789abcdefghi" {
				t.Fatalf("torn line %q in %s", l, f)
			}
			total++
		}
	}
	if total != 400 {
		t.Fatalf("%d lines, want 400", total)
	}
}

func TestHandlerFormatAndPrefix(t *testing.T) {
	var b bytes.Buffer
	l := New(&b)
	l.Info("switchboard: listening on https://127.0.0.1:7317", "n", 2)
	l.Warn("disk low")
	out := b.String()
	if !strings.Contains(out, `level=INFO msg="listening on https://127.0.0.1:7317" n=2`) {
		t.Fatalf("got %q", out)
	}
	if !strings.Contains(out, "level=WARN msg=\"disk low\"") || !strings.HasPrefix(out, "time=") {
		t.Fatalf("got %q", out)
	}
}

func TestLineWriter(t *testing.T) {
	var b bytes.Buffer
	w := &LineWriter{Log: New(&b), Level: slog.LevelInfo}
	fmt.Fprint(w, "switchboard: one\nswitchboard: warning: two\n\npart")
	fmt.Fprint(w, "ial")
	w.Flush()
	out := b.String()
	for _, want := range []string{`level=INFO msg=one`, `level=WARN msg="warning: two"`, `level=INFO msg=partial`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
	if strings.Count(out, "\n") != 3 {
		t.Errorf("want 3 records: %q", out)
	}
}

func TestTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	var b strings.Builder
	for i := 0; i < 5000; i++ {
		fmt.Fprintf(&b, "line %d %s\n", i, strings.Repeat("y", 30))
	}
	os.WriteFile(path, []byte(b.String()), 0o600)
	got, err := Tail(path, 3)
	if err != nil || len(got) != 3 || !strings.HasPrefix(got[0], "line 4997 ") || !strings.HasPrefix(got[2], "line 4999 ") {
		t.Fatalf("%v %v", got, err)
	}
	if got, _ := Tail(path, 10000); len(got) != 5000 {
		t.Fatalf("all: %d", len(got))
	}
	os.WriteFile(path, []byte("a\nb"), 0o600) // no final newline
	if got, _ := Tail(path, 1); len(got) != 1 || got[0] != "b" {
		t.Fatalf("%q", got)
	}
	os.WriteFile(path, nil, 0o600)
	if got, _ := Tail(path, 5); len(got) != 0 {
		t.Fatalf("empty: %q", got)
	}
	if _, err := Tail(filepath.Join(t.TempDir(), "none"), 5); !os.IsNotExist(err) {
		t.Fatalf("missing file: %v", err)
	}
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func TestFollowAcrossRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	r, _ := OpenRotating(path, 30, 2)
	r.Write([]byte("old\n"))
	st, _ := os.Stat(path)
	ctx, cancel := context.WithCancel(context.Background())
	var out syncBuf
	done := make(chan error)
	go func() { done <- Follow(ctx, path, st.Size(), &out, 5*time.Millisecond) }()
	for i := 0; i < 10; i++ { // 10 × 8 bytes: rotates several times
		fmt.Fprintf(r, "line %02d\n", i)
		time.Sleep(15 * time.Millisecond) // slower than the poll: one rotation per pass at most
	}
	r.Close()
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(out.String(), "line 09") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if strings.Contains(got, "old") {
		t.Errorf("printed what was there before: %q", got)
	}
	for i := 0; i < 10; i++ {
		if !strings.Contains(got, fmt.Sprintf("line %02d\n", i)) {
			t.Errorf("missing line %02d in %q", i, got)
		}
	}
}

// Secrets never reach the server log: an attribute named like one, or a
// token, key or pairing link inside any message or value (TN-494).
func TestHandlerRedactsSecrets(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf)
	log.Info("claim from switchboard://pair?url=x&pin=y&code=ABCD2345", "token", "plain-but-named", "err", "Bearer sbt_SeCrEt0123456789 refused")
	log.Info("details", "sbt_hiddenfield", "abc", "fields", map[string]any{"api_key": "namednested", "message": "sba_secret.test"})
	log.With("api_key", "sk-ant-api03-xyzXYZ").Warn("key set")
	lw := &LineWriter{Log: log, Level: slog.LevelInfo}
	fmt.Fprintln(lw, "stderr: SWITCHBOARD_TOKEN=sba_s1.deadbeefcafe")
	lw.Flush()
	out := buf.String()
	for _, secret := range []string{"sbt_hiddenfield", "namednested", "sba_secret.test", "ABCD2345", "plain-but-named", "sbt_SeCrEt0123456789", "sk-ant-api03-xyzXYZ", "sba_s1.deadbeefcafe"} {
		if strings.Contains(out, secret) {
			t.Errorf("log has %q:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, "[redacted]") || !strings.Contains(out, "key set") {
		t.Fatalf("log lost its lines:\n%s", out)
	}
}
