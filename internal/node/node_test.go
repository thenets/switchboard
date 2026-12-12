package node

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// shortDir is a temp dir with a short path: unix sockets have a ~104 byte
// path limit on macOS.
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "sbn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	d, _ = filepath.EvalSymlinks(d)
	return d
}

var sbNode string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "sbnode-bin")
	if err != nil {
		panic(err)
	}
	sbNode = filepath.Join(dir, "sb-node")
	if out, err := exec.Command("go", "build", "-o", sbNode, "switchboard/cmd/sb-node").CombinedOutput(); err != nil {
		panic(fmt.Sprintf("building sb-node: %v\n%s", err, out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestFramesRoundTrip(t *testing.T) {
	var b bytes.Buffer
	in := &Msg{T: TRec, Session: "s1", Rec: &Record{Seq: 7, Kind: KindOut, Data: []byte("hi\x1b[0m")}}
	if err := WriteMsg(&b, in); err != nil {
		t.Fatal(err)
	}
	out, err := ReadMsg(&b)
	if err != nil || out.Rec.Seq != 7 || string(out.Rec.Data) != "hi\x1b[0m" {
		t.Fatalf("got %+v %v", out, err)
	}
	b.Write([]byte{0xff, 0xff, 0xff, 0xff})
	if _, err := ReadMsg(&b); err == nil {
		t.Fatal("a giant frame was accepted")
	}
}

func TestKeyBytes(t *testing.T) {
	for in, want := range map[string]string{"Enter": "\r", "C-c": "\x03", "Escape": "\x1b", "Up": "\x1b[A", "y": "y", "M-x": "\x1bx"} {
		if got := KeyBytes(in); got != want {
			t.Errorf("KeyBytes(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestJournalSeqTrimAndReopen(t *testing.T) {
	dir := t.TempDir()
	j, err := OpenJournal(dir)
	if err != nil {
		t.Fatal(err)
	}
	j.SetLimits(200, 300)
	for i := 0; i < 40; i++ {
		if _, err := j.Append(Record{Kind: KindOut, Data: []byte(fmt.Sprintf("line %02d\n", i))}); err != nil {
			t.Fatal(err)
		}
	}
	if j.LastSeq() != 40 {
		t.Fatalf("last seq %d", j.LastSeq())
	}
	var got []uint64
	_ = j.ReadAfter(35, 0, func(r Record) error { got = append(got, r.Seq); return nil })
	if fmt.Sprint(got) != "[36 37 38 39 40]" {
		t.Fatalf("read after 35: %v", got)
	}
	before := j.Size()
	if err := j.Ack(38); err != nil {
		t.Fatal(err)
	}
	if j.Size() >= before {
		t.Fatalf("ack trimmed nothing: %d -> %d", before, j.Size())
	}
	if j.Size() < 300 {
		t.Fatalf("trimmed below the history kept: %d", j.Size())
	}
	j.Close()

	j2, err := OpenJournal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if j2.LastSeq() != 40 || j2.Acked() != 38 {
		t.Fatalf("reopened: last %d acked %d", j2.LastSeq(), j2.Acked())
	}
	r, _ := j2.Append(Record{Kind: KindSpeak, Text: "done"})
	if r.Seq != 41 {
		t.Fatalf("seq after reopen %d", r.Seq)
	}
}

func TestJournalDropsOutputButKeepsReplies(t *testing.T) {
	j, _ := OpenJournal(t.TempDir())
	j.SetLimits(1<<20, 0)
	_, _ = j.Append(Record{Kind: KindOut, Data: bytes.Repeat([]byte("x"), 1000)})
	_, _ = j.Append(Record{Kind: KindSpeak, Text: "the answer"})
	_, _ = j.Append(Record{Kind: KindExit, Code: "0"})
	freed, lost := j.DropOldestOutput()
	if freed <= 0 || lost != 1000 {
		t.Fatalf("freed %d lost %d", freed, lost)
	}
	var kinds []string
	_ = j.ReadAfter(0, 0, func(r Record) error { kinds = append(kinds, r.Kind); return nil })
	if strings.Join(kinds, ",") != "speak,exit" {
		t.Fatalf("left: %v", kinds)
	}
	if r, _ := j.Append(Record{Kind: KindOut, Data: []byte("more")}); r.Seq != 4 {
		t.Fatalf("seq after drop %d", r.Seq)
	}
}

func TestCheckDir(t *testing.T) {
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	for _, d := range []string{"api", ".secret", "api/.git", ChannelsDirName + "/api-x"} {
		_ = os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	outside := t.TempDir()
	_ = os.Symlink(outside, filepath.Join(root, "escape"))
	roots := []string{root}
	ok := []string{"api", ChannelsDirName + "/api-x"}
	bad := []string{"", ".secret", "api/.git", "escape", "../x", ChannelsDirName}
	for _, d := range ok {
		if _, err := CheckDir(roots, filepath.Join(root, d)); err != nil {
			t.Errorf("%s refused: %v", d, err)
		}
	}
	for _, d := range bad {
		if _, err := CheckDir(roots, filepath.Join(root, d)); err == nil {
			t.Errorf("%q allowed", d)
		}
	}
	if _, err := CheckDir(nil, filepath.Join(root, "api")); err == nil {
		t.Error("allowed with no roots")
	}
	fs := ListFolders(roots)
	if len(fs) != 1 || fs[0].Name != "api" || !fs[0].Git {
		t.Fatalf("folders: %+v", fs)
	}
}

// daemon starts an in-process daemon under a short base dir.
func daemon(t *testing.T, base, version string) *Daemon {
	t.Helper()
	d := &Daemon{L: Layout{Base: base}, Version: version, Exe: sbNode}
	errc := make(chan error, 1)
	go func() { errc <- d.Run() }()
	sock := d.L.Socket(version)
	for i := 0; i < 100; i++ {
		if _, err := Request(sock, &Msg{Op: "ping"}, time.Second); err == nil {
			t.Cleanup(func() { d.shutdown(); <-errc })
			return d
		}
		select {
		case err := <-errc:
			t.Fatal(err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatal("daemon did not come up")
	return nil
}

type client struct {
	t   *testing.T
	c   net.Conn
	id  int64
	rec chan *Msg
	rsp chan *Msg
}

func attach(t *testing.T, sock string, seqs map[string]uint64) (*client, *Msg) {
	t.Helper()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if err := WriteMsg(c, &Msg{T: THello, Proto: Proto, Seqs: seqs}); err != nil {
		t.Fatal(err)
	}
	w, err := ReadMsg(c)
	if err != nil || w.T != TWelcome {
		t.Fatalf("welcome: %+v %v", w, err)
	}
	cl := &client{t: t, c: c, rec: make(chan *Msg, 1000), rsp: make(chan *Msg, 10)}
	go func() {
		for {
			m, err := ReadMsg(c)
			if err != nil {
				close(cl.rec)
				return
			}
			if m.T == TRec {
				cl.rec <- m
			} else {
				cl.rsp <- m
			}
		}
	}()
	return cl, w
}

func (c *client) do(m *Msg) *Msg {
	c.id++
	m.T, m.ID = TReq, c.id
	if err := WriteMsg(c.c, m); err != nil {
		c.t.Fatal(err)
	}
	select {
	case r := <-c.rsp:
		return r
	case <-time.After(10 * time.Second):
		c.t.Fatalf("no answer to %s", m.Op)
	}
	return nil
}

// until reads records until one satisfies ok.
func (c *client) until(ok func(*Record) bool) []*Record {
	var got []*Record
	deadline := time.After(10 * time.Second)
	for {
		select {
		case m, open := <-c.rec:
			if !open {
				c.t.Fatal("connection closed")
			}
			got = append(got, m.Rec)
			if ok(m.Rec) {
				return got
			}
		case <-deadline:
			c.t.Fatalf("not seen; got %d records", len(got))
		}
	}
}

func TestDaemonSessionLifecycle(t *testing.T) {
	base := shortDir(t)
	root := filepath.Join(base, "work")
	_ = os.MkdirAll(filepath.Join(root, "proj"), 0o755)
	d := daemon(t, base, "v1")
	cl, _ := attach(t, d.L.Socket("v1"), map[string]uint64{})
	script := `printf 'ready> '; read x; echo "got $x"; $SWITCHBOARD_SPEAK "heard $x"; printf 'ready> '; read y; exit 3`
	r := cl.do(&Msg{Op: "start", Session: "s1", Start: &StartSpec{Argv: []string{"/bin/sh", "-c", script},
		Dir: filepath.Join(root, "proj"), Roots: []string{root}, Cols: 80, Rows: 24}})
	if !r.OK {
		t.Fatal(r.Error)
	}
	if r := cl.do(&Msg{Op: "start", Session: "s2", Start: &StartSpec{Argv: []string{"true"}, Dir: base, Roots: []string{root}}}); r.OK {
		t.Fatal("started outside the roots")
	}
	cl.until(func(r *Record) bool { return r.Kind == KindOut && strings.Contains(string(r.Data), "ready>") })
	// A paste retried with the same once-key (its answer was lost) is
	// typed once.
	for i := 0; i < 2; i++ {
		if r := cl.do(&Msg{Op: "paste", Session: "s1", Text: "hello", Once: "t1"}); !r.OK {
			t.Fatal(r.Error)
		}
	}
	cl.do(&Msg{Op: "keys", Session: "s1", Keys: []string{"Enter"}})
	recs := cl.until(func(r *Record) bool { return r.Kind == KindSpeak })
	if last := recs[len(recs)-1]; last.Text != "heard hello" {
		t.Fatalf("speak: %+v", last)
	}
	time.Sleep(200 * time.Millisecond)
	scr := cl.do(&Msg{Op: "capture", Session: "s1"})
	if !strings.Contains(scr.Screen, "got hello") {
		t.Fatalf("screen:\n%s", scr.Screen)
	}
	cl.do(&Msg{Op: "keys", Session: "s1", Keys: []string{"Enter"}})
	recs = cl.until(func(r *Record) bool { return r.Kind == KindExit })
	if e := recs[len(recs)-1]; e.Code != "3" || e.Reason != ReasonExited {
		t.Fatalf("exit: %+v", e)
	}
	st := cl.do(&Msg{Op: "status", Session: "s1"})
	if !st.Exists || !st.Exited || st.Code != "3" {
		t.Fatalf("status %+v", st)
	}

	// A second attach that has everything up to seq 2 gets the rest, once.
	cl2, w := attach(t, d.L.Socket("v1"), map[string]uint64{"s1": 2})
	if len(w.Sessions) != 1 || w.Sessions[0].Live {
		t.Fatalf("welcome sessions: %+v", w.Sessions)
	}
	got := cl2.until(func(r *Record) bool { return r.Kind == KindExit })
	if got[0].Seq != 3 {
		t.Fatalf("resync started at %d", got[0].Seq)
	}
	seen := map[uint64]bool{}
	for _, r := range got {
		if seen[r.Seq] {
			t.Fatalf("seq %d twice", r.Seq)
		}
		seen[r.Seq] = true
	}
}

func TestDaemonKillAndAdoptAfterRestart(t *testing.T) {
	base := shortDir(t)
	root := filepath.Join(base, "w")
	_ = os.MkdirAll(filepath.Join(root, "p"), 0o755)
	d := daemon(t, base, "v1")
	cl, _ := attach(t, d.L.Socket("v1"), map[string]uint64{})
	if r := cl.do(&Msg{Op: "start", Session: "s1", Start: &StartSpec{Argv: []string{"sleep", "60"}, Dir: filepath.Join(root, "p"), Roots: []string{root}}}); !r.OK {
		t.Fatal(r.Error)
	}
	if r := cl.do(&Msg{Op: "kill", Session: "s1"}); !r.OK {
		t.Fatal(r.Error)
	}
	recs := cl.until(func(r *Record) bool { return r.Kind == KindExit })
	if recs[len(recs)-1].Reason != ReasonStopped {
		t.Fatalf("kill: %+v", recs[len(recs)-1])
	}

	// A session whose daemon vanished (meta not ended, another boot):
	// the next daemon adopts it, ends it "restarted", and serves its journal.
	dir := d.L.SessionDir("s9")
	j, _ := OpenJournal(filepath.Join(dir, "journal"))
	_, _ = j.Append(Record{Kind: KindOut, Data: []byte("saved output")})
	j.Close()
	_ = writeMeta(dir, Meta{ID: "s9", Version: "v0", Instance: "gone", Boot: "an-earlier-boot"})
	cl2, w := attach(t, d.L.Socket("v1"), map[string]uint64{"s9": 0})
	if len(w.Sessions) != 1 || w.Sessions[0].Live {
		t.Fatalf("not adopted: %+v", w.Sessions)
	}
	got := cl2.until(func(r *Record) bool { return r.Kind == KindExit })
	if string(got[0].Data) != "saved output" || got[len(got)-1].Reason != ReasonRestarted {
		t.Fatalf("adopted records: %+v", got)
	}
}

func TestDaemonCapDropsOutputAndSaysSo(t *testing.T) {
	base := shortDir(t)
	root := filepath.Join(base, "w")
	_ = os.MkdirAll(filepath.Join(root, "p"), 0o755)
	d := &Daemon{L: Layout{Base: base}, Version: "v1", Cap: 64 << 10}
	go func() { _ = d.Run() }()
	t.Cleanup(d.shutdown)
	for i := 0; i < 100; i++ {
		if _, err := Request(d.L.Socket("v1"), &Msg{Op: "ping"}, time.Second); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Nobody attached: nothing is acknowledged, so output piles up.
	r, err := Request(d.L.Socket("v1"), &Msg{Op: "start", Session: "s1", Start: &StartSpec{
		Argv: []string{"/bin/sh", "-c", "head -c 400000 /dev/zero | tr '\\0' x; sleep 30"}, Dir: filepath.Join(root, "p"), Roots: []string{root}}}, 5*time.Second)
	if err != nil || !r.OK {
		t.Fatalf("%v %+v", err, r)
	}
	if r, _ := Request(d.L.Socket("v1"), &Msg{Op: "speak", Session: "s1", Text: "kept"}, 5*time.Second); !r.OK {
		t.Fatal(r.Error)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		d.mu.Lock()
		s := d.sessions["s1"]
		d.mu.Unlock()
		lost, speak := false, false
		_ = s.j.ReadAfter(0, 0, func(r Record) error {
			lost = lost || r.Kind == KindLost
			speak = speak || r.Kind == KindSpeak
			return nil
		})
		if lost && speak && s.j.Size() <= 2*d.Cap {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("cap not enforced: size %d lost %v speak %v", s.j.Size(), lost, speak)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
