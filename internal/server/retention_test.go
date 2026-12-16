package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/node"
)

const day = 24 * time.Hour

// retentionFixture puts a registry together by hand: every case the
// pruning rules name, with a folder for each session.
type retentionFixture struct {
	t   *testing.T
	s   *Server
	dir string
	now time.Time
}

func newRetentionFixture(t *testing.T) *retentionFixture {
	t.Helper()
	dir := t.TempDir()
	s := newTestServer(t, dir, newFakeHost())
	mainDef, err := agent.Parse([]byte(strings.Replace(testAgent, `name = "fake"`, `name = "main"`, 1) +
		"\n[container]\nimage = \"img\"\nrole = \"main\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Agents["main"] = mainDef
	return &retentionFixture{t: t, s: s, dir: dir, now: time.Now()}
}

// session adds a session that ended ago before now (live when ago < 0),
// with a folder holding its logs and journals.
func (f *retentionFixture) session(id, agentName, channel string, ago time.Duration, mod func(*Session)) *Session {
	f.t.Helper()
	ended := f.now.Add(-ago)
	sess := &Session{ID: id, Agent: agentName, Channel: channel, Terminal: "sb-" + id,
		Log: filepath.Join(f.dir, "sessions", id, "terminal.log"), Status: SessExited,
		Created: ended.Add(-time.Hour), Updated: ended, ActiveAt: ended}
	if ago < 0 {
		sess.Status, sess.Updated, sess.ActiveAt = SessIdle, f.now, f.now
		sess.Created = f.now.Add(ago) // live, started long ago
	}
	if mod != nil {
		mod(sess)
	}
	folder := filepath.Dir(sess.Log)
	for name, data := range map[string]string{"terminal.log": "out\n", "terminal.log.1": "older\n",
		"items.jsonl": "{}\n", "outbox/raw.jsonl": "{}\n", "secrets/main.json": "{}"} {
		p := filepath.Join(folder, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			f.t.Fatal(err)
		}
	}
	f.s.mu.Lock()
	f.s.reg.Sessions = append(f.s.reg.Sessions, sess)
	f.s.mu.Unlock()
	return sess
}

func (f *retentionFixture) task(id, session, channel, status string, ago time.Duration) *Task {
	ended := f.now.Add(-ago)
	t := &Task{ID: id, Session: session, Channel: channel, Text: "ask " + id, Status: status,
		Reply: "reply to " + id, Created: ended.Add(-time.Minute), Ended: &ended, Origin: OriginLuiz}
	if t.open() {
		t.Ended = nil
	}
	f.s.mu.Lock()
	f.s.reg.Tasks = append(f.s.reg.Tasks, t)
	f.s.mu.Unlock()
	return t
}

func (f *retentionFixture) exists(id string) bool {
	_, err := os.Stat(filepath.Join(f.dir, "sessions", id))
	return err == nil
}

func (f *retentionFixture) inRegistry(id string) bool {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	for _, sess := range f.s.reg.Sessions {
		if sess.ID == id {
			return true
		}
	}
	for _, t := range f.s.reg.Tasks {
		if t.ID == id {
			return true
		}
	}
	return false
}

func TestPruneRules(t *testing.T) {
	f := newRetentionFixture(t)
	old := 20 * day
	stopAsked := f.now.Add(-old)

	// Removed.
	f.session("sold", "fake", "", old, nil)
	f.task("t-old", "sold", "", TaskDone, old)
	f.task("t-old2", "sold", "", TaskFailed, old)
	f.session("slost", "boxed", "", old, func(s *Session) { s.Status = SessLost })
	f.session("smain1", "main", "", 30*day, nil)                            // an earlier main session
	f.session("sarch", "fake", "c-arch", old, nil)                          // an archived channel's
	f.session("sc1old", "fake", "c-live", old, nil)                         // an active channel's, not its newest
	f.task("t-c1old", "sc1old", "c-live", TaskDone, old)                    // archived with it
	f.task("t-orphan", "", "c-live", TaskFailed, old)                       // never dispatched, long ago
	f.task("t-gone", "sdeleted", "", TaskDone, old)                         // its session left the registry before
	f.session("sdelch", "fake", "c-deleted", old, nil)                      // a deleted channel's
	_ = os.MkdirAll(filepath.Join(f.dir, "sessions", "sorphan-old"), 0o700) // no session names it
	_ = os.WriteFile(filepath.Join(f.dir, "sessions", "sorphan-old", "terminal.log"), []byte("x"), 0o600)
	oldTime := f.now.Add(-old)
	_ = os.Chtimes(filepath.Join(f.dir, "sessions", "sorphan-old", "terminal.log"), oldTime, oldTime)
	_ = os.Chtimes(filepath.Join(f.dir, "sessions", "sorphan-old"), oldTime, oldTime)

	// Kept.
	f.session("srecent", "fake", "", 13*day, nil)                 // newer than the period
	f.session("slive", "fake", "", -40*day, nil)                  // live, started long ago
	f.session("spending", "fake", "", -40*day, func(s *Session) { // a start waiting on Luiz
		s.Status, s.PendingStart, s.Prompt = SessWaiting, true, "start"
	})
	f.session("sstop", "fake", "", old, func(s *Session) { s.StopAsked = &stopAsked }) // a stop request open
	f.session("sprompt", "fake", "", old, func(s *Session) { s.Prompt = "permission" })
	f.session("sopen", "fake", "", old, nil)
	f.task("t-open", "sopen", "", TaskQueued, old) // an open task on it
	f.session("sreq", "fake", "", old, nil)        // a request names it
	f.session("streq", "fake", "", old, nil)
	f.task("t-req", "streq", "", TaskDone, old)     // a request names its task
	f.session("smain2", "main", "", 25*day, nil)    // the current main session (none live): the newest
	f.session("sc1new", "fake", "c-live", old, nil) // the active channel's newest
	f.task("t-c1new", "sc1new", "c-live", TaskDone, old)
	f.session("stitling", "fake", "", old, nil) // a title being written
	f.task("t-recent-orphan", "", "c-live", TaskFailed, 2*day)
	_ = os.MkdirAll(filepath.Join(f.dir, "sessions", "sorphan-new"), 0o700)
	_ = os.WriteFile(filepath.Join(f.dir, "sessions", "sorphan-new", "terminal.log"), []byte("x"), 0o600)

	f.s.mu.Lock()
	f.s.reg.Channels = append(f.s.reg.Channels,
		&Channel{ID: "c-live", Name: "live"}, &Channel{ID: "c-arch", Name: "arch", Archived: true})
	f.s.reg.Requests = append(f.s.reg.Requests,
		&ActionRequest{ID: "r1", Kind: ActStopSession, Target: "sreq"},
		&ActionRequest{ID: "r2", Kind: ActCancelTask, Target: "t-req"})
	f.s.titling["stitling"] = true
	f.s.mu.Unlock()

	res, err := f.s.Prune(f.now)
	if err != nil {
		t.Fatal(err)
	}
	removed := []string{"sold", "slost", "smain1", "sarch", "sc1old", "sdelch"}
	for _, id := range removed {
		if f.inRegistry(id) || f.exists(id) {
			t.Errorf("%s should be gone (registry %v, folder %v)", id, f.inRegistry(id), f.exists(id))
		}
	}
	for _, id := range []string{"t-old", "t-old2", "t-c1old", "t-orphan", "t-gone"} {
		if f.inRegistry(id) {
			t.Errorf("task %s should be archived", id)
		}
	}
	kept := []string{"srecent", "slive", "spending", "sstop", "sprompt", "sopen", "sreq", "streq", "smain2", "sc1new", "stitling"}
	for _, id := range kept {
		if !f.inRegistry(id) || !f.exists(id) {
			t.Errorf("%s should be kept (registry %v, folder %v)", id, f.inRegistry(id), f.exists(id))
		}
	}
	for _, id := range []string{"t-open", "t-req", "t-c1new", "t-recent-orphan"} {
		if !f.inRegistry(id) {
			t.Errorf("task %s should be kept", id)
		}
	}
	if _, err := os.Stat(filepath.Join(f.dir, "sessions", "sorphan-old")); err == nil {
		t.Error("the old orphan folder is still there")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "sessions", "sorphan-new")); err != nil {
		t.Error("the recent orphan folder was removed")
	}
	if len(res.Sessions) != len(removed) || res.Tasks != 5 || res.Orphans != 1 || res.Freed == 0 {
		t.Fatalf("result %+v", res)
	}

	// The registry on disk says the same, and the archive holds the tasks whole.
	reg, err := loadRegistry(filepath.Join(f.dir, "registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Sessions) != len(kept) {
		t.Fatalf("saved registry has %d sessions, want %d", len(reg.Sessions), len(kept))
	}
	b, _ := os.ReadFile(filepath.Join(f.dir, "tasks-archive.jsonl"))
	if n := strings.Count(string(b), "\n"); n != 5 || !strings.Contains(string(b), `"reply":"reply to t-c1old"`) {
		t.Fatalf("archive (%d lines):\n%s", n, b)
	}

	// A second pass finds nothing more.
	if res, _ := f.s.Prune(f.now); len(res.Sessions) != 0 || res.Tasks != 0 || res.Orphans != 0 {
		t.Fatalf("second pass removed %+v", res)
	}
}

func TestPruneTimeBoundary(t *testing.T) {
	f := newRetentionFixture(t)
	f.session("sover", "fake", "", 14*day+time.Second, nil)
	f.session("sunder", "fake", "", 14*day-time.Second, nil)
	f.session("sactive", "fake", "", 20*day, func(s *Session) { s.ActiveAt = f.now.Add(-day) }) // active since
	f.s.Prune(f.now)
	if f.inRegistry("sover") || !f.inRegistry("sunder") || !f.inRegistry("sactive") {
		t.Fatalf("over %v under %v active %v", f.inRegistry("sover"), f.inRegistry("sunder"), f.inRegistry("sactive"))
	}

	// The setting moves the boundary; 0 keeps everything.
	if _, err := f.s.SetSettings(Settings{RetentionDays: intPtr(0)}); err != nil {
		t.Fatal(err)
	}
	f.session("sancient", "fake", "", 900*day, nil)
	if res, _ := f.s.Prune(f.now); len(res.Sessions) != 0 || !f.inRegistry("sancient") {
		t.Fatalf("retention_days 0 pruned %+v", res)
	}
	if _, err := f.s.SetSettings(Settings{RetentionDays: intPtr(1)}); err != nil {
		t.Fatal(err)
	}
	f.s.Prune(f.now)
	if f.inRegistry("sunder") || f.inRegistry("sancient") || !f.inRegistry("sactive") {
		t.Fatal("retention_days 1 did not prune what ended over a day ago")
	}
}

func TestPruneLiveMainIsCurrent(t *testing.T) {
	f := newRetentionFixture(t)
	f.session("smain-old", "main", "", 30*day, nil)
	f.session("smain-live", "main", "", -40*day, nil)
	f.session("smain-newer-ended", "main", "", 20*day, func(s *Session) { s.Created = f.now.Add(-21 * day) })
	f.s.Prune(f.now)
	if !f.inRegistry("smain-live") || f.inRegistry("smain-old") || f.inRegistry("smain-newer-ended") {
		t.Fatal("with a live main session, ended ones go and the live one stays")
	}
}

func TestPruneKillsDeadTerminal(t *testing.T) {
	f := newRetentionFixture(t)
	h := f.s.cfg.Host.(*fakeHost)
	f.session("sdead", "fake", "", 20*day, nil)
	exitedHost := &exitedFakeHost{fakeHost: h}
	f.s.cfg.Host = exitedHost
	f.s.Prune(f.now)
	if !h.gone["sb-sdead"] {
		t.Fatal("the dead pane was not killed")
	}
}

type exitedFakeHost struct{ *fakeHost }

func (h *exitedFakeHost) Status(name string) (bool, bool, string) { return true, true, "0" }

func TestPruneRunsHourlyFromTick(t *testing.T) {
	f := newRetentionFixture(t)
	f.session("sold", "fake", "", 20*day, nil)
	start := f.now
	f.s.maybePrune(start)
	if !f.inRegistry("sold") {
		t.Fatal("pruned at once at start")
	}
	f.s.maybePrune(start.Add(pruneFirst))
	if f.inRegistry("sold") {
		t.Fatal("not pruned 10 minutes after start")
	}
	f.session("sold2", "fake", "", 20*day, nil)
	f.s.maybePrune(start.Add(pruneFirst + 30*time.Minute))
	if !f.inRegistry("sold2") {
		t.Fatal("pruned twice within the hour")
	}
	f.s.maybePrune(start.Add(pruneFirst + pruneEvery))
	if f.inRegistry("sold2") {
		t.Fatal("not pruned an hour later")
	}
}

func TestArchiveIsReadByTheHistoryRoute(t *testing.T) {
	f := newRetentionFixture(t)
	f.session("sw", "fake", "", 20*day, nil)
	for i := 0; i < 5; i++ {
		f.task(fmt.Sprintf("t-w%d", i), "sw", "", TaskDone, 20*day+time.Duration(i)*time.Hour)
	}
	f.session("sch", "fake", "c-arch", 20*day, nil)
	f.task("t-ch", "sch", "c-arch", TaskDone, 20*day)
	f.s.mu.Lock()
	f.s.reg.Channels = append(f.s.reg.Channels, &Channel{ID: "c-arch", Name: "arch", Archived: true})
	f.s.mu.Unlock()
	f.s.Prune(f.now)
	a := newAPICaller(t, f.s)

	tasks := func(tok, q string) (int, []Task) {
		code, body := a.do(tok, "GET", "/tasks/archive"+q, nil)
		var ts []Task
		if code == 200 {
			if err := json.Unmarshal([]byte(body), &ts); err != nil {
				t.Fatalf("%s: %v", body, err)
			}
		}
		return code, ts
	}
	code, ts := tasks(a.owner, "?session=sw")
	if code != 200 || len(ts) != 5 || ts[0].ID != "t-w0" || ts[0].Reply != "reply to t-w0" || ts[0].Text != "ask t-w0" {
		t.Fatalf("session page: %d %+v", code, ts)
	}
	// Newest first, a page at a time.
	_, page := tasks(a.owner, "?session=sw&limit=2")
	if len(page) != 2 || page[0].ID != "t-w0" || page[1].ID != "t-w1" {
		t.Fatalf("first page %+v", page)
	}
	_, page = tasks(a.owner, "?session=sw&limit=2&before="+page[1].Created.Format(time.RFC3339Nano))
	if len(page) != 2 || page[0].ID != "t-w2" || page[1].ID != "t-w3" {
		t.Fatalf("second page %+v", page)
	}
	if _, ts := tasks(a.owner, "?channel=c-arch"); len(ts) != 1 || ts[0].Reply != "reply to t-ch" {
		t.Fatalf("channel page %+v", ts)
	}
	if _, ts := tasks(a.owner, "?channel="); len(ts) != 1 {
		t.Fatalf("all channels %+v", ts)
	}
	// The main session sees no channel's conversation, as in GET /tasks.
	if code, _ := tasks(a.main, "?channel=c-arch"); code != 403 {
		t.Fatalf("main role read a channel's archive: %d", code)
	}
	if _, ts := tasks(a.main, ""); len(ts) != 5 {
		t.Fatalf("main role sees %d archived tasks, want its 5", len(ts))
	}
	if code, _ := tasks(a.owner, "?before=yesterday"); code != 400 {
		t.Fatalf("bad before: %d", code)
	}
}

func TestRetentionSettings(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	st := s.Settings()
	if *st.RetentionDays != 14 || *st.TerminalLogMB != 5 || *st.EventsMB != 20 || *st.TasksArchiveMB != 64 {
		t.Fatalf("defaults %+v", st)
	}
	a := newAPICaller(t, s)
	code, body := a.do(a.owner, "GET", "/settings", nil)
	for _, k := range []string{`"retention_days":14`, `"terminal_log_mb":5`, `"events_mb":20`, `"tasks_archive_mb":64`} {
		if code != 200 || !strings.Contains(body, k) {
			t.Fatalf("GET /settings lacks %s: %s", k, body)
		}
	}
	if code, body := a.do(a.owner, "PUT", "/settings", map[string]any{"retention_days": 30, "events_mb": 8}); code != 200 ||
		!strings.Contains(body, `"retention_days":30`) || !strings.Contains(body, `"events_mb":8`) || !strings.Contains(body, `"terminal_log_mb":5`) {
		t.Fatalf("PUT: %d %s", code, body)
	}
	for _, bad := range []map[string]any{{"retention_days": -1}, {"retention_days": 4000}, {"terminal_log_mb": 0}, {"events_mb": 2000}} {
		if code, _ := a.do(a.owner, "PUT", "/settings", bad); code == 200 {
			t.Fatalf("accepted %v", bad)
		}
	}
	if code, _ := a.do(a.main, "PUT", "/settings", map[string]any{"retention_days": 1}); code != 403 {
		t.Fatalf("main role changed retention: %d", code)
	}
	// Kept across a restart.
	s2 := newTestServer(t, s.cfg.StateDir, newFakeHost())
	if *s2.Settings().RetentionDays != 30 {
		t.Fatal("retention_days not saved")
	}
}

func TestEventsRotateAndReplayBySeq(t *testing.T) {
	dir := t.TempDir()
	s := newTestServer(t, dir, newFakeHost())
	if _, err := s.SetSettings(Settings{EventsMB: intPtr(1)}); err != nil {
		t.Fatal(err)
	}
	pad := strings.Repeat("x", 8*1024)
	s.mu.Lock()
	for i := 0; i < 700; i++ { // ~5.6 MB: more than four files hold
		s.emit(Event{Type: "test", Text: pad})
	}
	last := s.reg.Seq
	s.mu.Unlock()
	path := filepath.Join(dir, "events.jsonl")
	for _, p := range []string{path, path + ".1", path + ".2", path + ".3"} {
		st, err := os.Stat(p)
		if err != nil || st.Size() > 1<<20 {
			t.Fatalf("%s: %v (size %d)", p, err, st.Size())
		}
	}
	if _, err := os.Stat(path + ".4"); err == nil {
		t.Fatal("more than 3 rotated files")
	}

	// Replay from a seq in the oldest kept file: every later one, once, in order.
	oldest := firstSeq(t, path+".3")
	from := oldest + 3
	var got []int64
	end, gap := s.replayEvents(from, func(e Event) bool { got = append(got, e.Seq); return true })
	if gap || end != last || int64(len(got)) != last-from {
		t.Fatalf("replay from %d: %d events up to %d (last %d), gap %v", from, len(got), end, last, gap)
	}
	for i, seq := range got {
		if seq != from+1+int64(i) {
			t.Fatalf("event %d has seq %d, want %d", i, seq, from+1+int64(i))
		}
	}
	// From before the oldest kept: what is there, and a gap.
	got = got[:0]
	_, gap = s.replayEvents(1, func(e Event) bool { got = append(got, e.Seq); return true })
	if !gap || got[0] != oldest {
		t.Fatalf("replay from 1: gap %v, first %d (oldest kept %d)", gap, got[0], oldest)
	}
	// Up to date: nothing, no gap.
	got = got[:0]
	if _, gap = s.replayEvents(last, func(e Event) bool { got = append(got, e.Seq); return true }); gap || len(got) != 0 {
		t.Fatalf("replay from the last: %v %v", got, gap)
	}
}

func firstSeq(t *testing.T, path string) int64 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	sc.Scan()
	var e Event
	if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
		t.Fatal(err)
	}
	return e.Seq
}

func TestEventsRouteReplaysThenGoesLive(t *testing.T) {
	dir := t.TempDir()
	s := newTestServer(t, dir, newFakeHost())
	_, _ = s.SetSettings(Settings{EventsMB: intPtr(1)})
	pad := strings.Repeat("y", 8*1024)
	s.mu.Lock()
	for i := 0; i < 300; i++ {
		s.emit(Event{Type: "test", Text: pad})
	}
	from := s.reg.Seq - 200 // in a rotated file
	last := s.reg.Seq
	s.mu.Unlock()
	if _, err := os.Stat(filepath.Join(dir, "events.jsonl.2")); err != nil {
		t.Fatal("not rotated twice:", err)
	}

	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/events?after="+strconv.FormatInt(from, 10), nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var once sync.Once
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(nil, 1<<20)
	want := from + 1
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.HasPrefix(line, []byte("data: ")) {
			continue
		}
		var e Event
		if err := json.Unmarshal(line[6:], &e); err != nil {
			t.Fatal(err)
		}
		if e.Seq != want {
			t.Fatalf("got seq %d, want %d (no gap, no repeat)", e.Seq, want)
		}
		want++
		if e.Seq == last {
			once.Do(func() { // replay done: one live event follows
				s.mu.Lock()
				s.emit(Event{Type: "live"})
				s.mu.Unlock()
			})
		}
		if e.Type == "live" {
			return
		}
	}
	t.Fatalf("stream ended at seq %d: %v", want-1, sc.Err())
}

func TestMachineLogRotates(t *testing.T) {
	dir := t.TempDir()
	s, _, _ := newMachineServer(t, dir)
	_, _ = s.SetSettings(Settings{TerminalLogMB: intPtr(1)})
	sess, err := s.StartSessionOn("fake", "/home/dev/work/api", "", "lab", luiz)
	if err != nil {
		t.Fatal(err)
	}
	chunk := func(c byte) []byte { return bytes.Repeat([]byte{c}, 400*1024) }
	var recs []node.Record
	for i, c := range []byte("abcd") { // 1.6 MB: rotates once, before "c"
		recs = append(recs, node.Record{Seq: uint64(i + 1), Kind: node.KindOut, Data: chunk(c)})
	}
	if got := s.MachineRecords("lab", sess.Terminal, recs); got != 4 {
		t.Fatalf("stored up to %d", got)
	}
	cur, _ := os.ReadFile(sess.Log)
	prev, _ := os.ReadFile(sess.Log + ".1")
	if !bytes.Equal(prev, append(chunk('a'), chunk('b')...)) || !bytes.Equal(cur, append(chunk('c'), chunk('d')...)) {
		t.Fatalf("rotation: .1 %d bytes, current %d bytes", len(prev), len(cur))
	}
	got, _ := s.Session(sess.ID)
	if got.NodeLogBytes != int64(len(cur)) {
		t.Fatalf("node_log_bytes %d, file %d", got.NodeLogBytes, len(cur))
	}
	// The crash repair still cuts the new file back to what was stored.
	f, _ := os.OpenFile(sess.Log, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.Write([]byte("written, never stored"))
	_ = f.Close()
	s2, _, _ := newMachineServer(t, dir)
	_ = s2
	if b, _ := os.ReadFile(sess.Log); !bytes.Equal(b, cur) {
		t.Fatalf("not cut back: %d bytes", len(b))
	}
}

// pipingHost is a fake host that can pipe a terminal (host.Tmux can).
type pipingHost struct {
	*fakeHost
	mu      sync.Mutex
	piped   map[string][]string
	repiped map[string][]string
}

func (h *pipingHost) StartPiped(name, dir string, env map[string]string, argv []string, pipe []string) error {
	h.mu.Lock()
	h.piped[name] = pipe
	h.mu.Unlock()
	return h.fakeHost.Start(name, dir, env, argv, "")
}

func (h *pipingHost) Repipe(name string, pipe []string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.repiped[name] = pipe
	return nil
}

func TestTerminalLogGoesThroughPipeLog(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(t.TempDir(), "switchboard")
	_ = os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755)
	h := &pipingHost{fakeHost: newFakeHost(), piped: map[string][]string{}, repiped: map[string][]string{}}
	s := newTestServer(t, dir, h.fakeHost)
	s.cfg.Host, s.cfg.Exe = h, exe
	_, _ = s.SetSettings(Settings{TerminalLogMB: intPtr(3)})
	sess, err := s.StartSession("fake", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{exe, "pipe-log", "--max", strconv.Itoa(3 << 20), sess.Log}
	if strings.Join(h.piped[sess.Terminal], " ") != strings.Join(want, " ") || sess.LogPipe != LogPipeCapped {
		t.Fatalf("piped %v (log_pipe %q), want %v", h.piped[sess.Terminal], sess.LogPipe, want)
	}

	// A session from before (`cat >>`) is moved to pipe-log at the next
	// start, once; ended ones and machine ones are left alone.
	s.mu.Lock()
	old := &Session{ID: "sprev", Agent: "fake", Terminal: "sb-sprev", Log: filepath.Join(dir, "sessions", "sprev", "terminal.log"),
		Status: SessIdle, Created: time.Now(), Updated: time.Now(), ActiveAt: time.Now()}
	ended := &Session{ID: "sended", Agent: "fake", Terminal: "sb-sended", Status: SessExited, Created: time.Now()}
	s.reg.Sessions = append(s.reg.Sessions, old, ended)
	s.saveLocked()
	s.mu.Unlock()
	s2, err := New(Config{StateDir: dir, URL: "http://x", Exe: exe, Agents: s.cfg.Agents, Host: h, Sandbox: &fakeSandbox{}, AllowHost: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.repiped) != 1 || h.repiped["sb-sprev"] == nil || h.repiped["sb-sprev"][4] != old.Log {
		t.Fatalf("repiped %v", h.repiped)
	}
	if got, _ := s2.Session("sprev"); got.LogPipe != LogPipeCapped {
		t.Fatal("log_pipe not recorded")
	}
	h.repiped = map[string][]string{}
	if _, err := New(Config{StateDir: dir, URL: "http://x", Exe: exe, Agents: s.cfg.Agents, Host: h, Sandbox: &fakeSandbox{}, AllowHost: true}); err != nil {
		t.Fatal(err)
	}
	if len(h.repiped) != 0 {
		t.Fatalf("repiped again: %v", h.repiped)
	}
}

// TestRegistrySaveWith10kTasks measures a save with 10,000 tasks, the size
// a busy month would reach without pruning.
func TestRegistrySaveWith10kTasks(t *testing.T) {
	dir := t.TempDir()
	s := newTestServer(t, dir, newFakeHost())
	text := strings.Repeat("please look at the build and fix what fails ", 6)    // ~260 bytes
	reply := strings.Repeat("done: the tests pass and the branch is pushed ", 8) // ~370 bytes
	s.mu.Lock()
	now := time.Now()
	for i := 0; i < 10000; i++ {
		end := now.Add(-time.Duration(i) * time.Minute)
		s.reg.Tasks = append(s.reg.Tasks, &Task{ID: fmt.Sprintf("t%06d", i), Session: fmt.Sprintf("s%04d", i/20),
			Text: text, Reply: reply, Status: TaskDone, Created: end.Add(-time.Minute), Ended: &end, Origin: OriginLuiz})
	}
	for i := 0; i < 500; i++ {
		s.reg.Sessions = append(s.reg.Sessions, &Session{ID: fmt.Sprintf("s%04d", i), Agent: "fake", Status: SessExited,
			Created: now, Updated: now, ActiveAt: now})
	}
	const n = 5
	start := time.Now()
	for i := 0; i < n; i++ {
		s.saveLocked()
	}
	per := time.Since(start) / n
	// Check the byte cost of formatting independently of machine load.
	// This fixture has no unknown fields to merge.
	compact, err := json.Marshal(s.reg)
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, "registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("registry.json with 10000 tasks and 500 sessions: %.1f MB, %v a save", float64(st.Size())/(1<<20), per)
	if st.Size() != int64(len(compact)) {
		t.Fatalf("registry.json has %d bytes, want %d for compact JSON", st.Size(), len(compact))
	}
	if per > time.Second {
		t.Fatalf("a save takes %v", per)
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	f := newRetentionFixture(t)
	f.session("sold", "fake", "", 20*day, nil)
	f.task("t-old", "sold", "", TaskDone, 20*day)
	f.session("slive", "fake", "", -day, nil)
	_ = os.WriteFile(filepath.Join(f.dir, "sessions", "slive", "terminal.log"), bytes.Repeat([]byte("z"), 6<<20), 0o600)
	f.s.mu.Lock()
	f.s.saveLocked()
	f.s.mu.Unlock()
	before := snapshotDir(t, f.dir)
	rep, err := DryRunPrune(f.dir, f.s.cfg.Agents, -1, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Days != 14 || len(rep.Sessions) != 1 || rep.Sessions[0].ID != "sold" || rep.Sessions[0].Tasks != 1 ||
		rep.Tasks != 1 || rep.Freed == 0 || len(rep.OverCap) != 1 || !strings.HasSuffix(rep.OverCap[0].Path, "slive/terminal.log") {
		t.Fatalf("report %+v", rep)
	}
	if after := snapshotDir(t, f.dir); after != before {
		t.Fatalf("the dry run changed the state folder:\n%s\n---\n%s", before, after)
	}
	if rep, _ := DryRunPrune(f.dir, f.s.cfg.Agents, 30, f.now); len(rep.Sessions) != 0 {
		t.Fatalf("--days 30 would remove %+v", rep.Sessions)
	}
}

func snapshotDir(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			fmt.Fprintf(&b, "%s %d %d\n", p, info.Size(), info.ModTime().UnixNano())
		}
		return nil
	})
	return b.String()
}

// ?after= ahead of the server's own seq (a client that remembers another
// server, or a state restored from an older backup) must not mute the live
// events below it: the stream says "reset" and goes on from now (TN-472).
func TestEventsAfterAheadOfTheServerStillGoesLive(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	s.mu.Lock()
	s.emit(Event{Type: "test"})
	ahead := s.reg.Seq + 1000
	s.mu.Unlock()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/events?after="+strconv.FormatInt(ahead, 10), nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	var reset bool
	for sc.Scan() {
		line := sc.Text()
		if line == ": reset" {
			reset = true
			s.mu.Lock()
			s.emit(Event{Type: "live"})
			s.mu.Unlock()
		}
		if strings.HasPrefix(line, "data: ") && strings.Contains(line, `"live"`) {
			if !reset {
				t.Fatal("live event before the reset")
			}
			return
		}
	}
	t.Fatalf("no reset or no live event: %v", sc.Err())
}

func TestMachineLogRedactsSecrets(t *testing.T) {
	s, _, _ := newMachineServer(t, t.TempDir())
	sess, err := s.StartSessionOn("fake", "/home/dev/work/api", "", "lab", luiz)
	if err != nil {
		t.Fatal(err)
	}
	for i, data := range []string{"ok sb", "a_hidden.example\n"} {
		s.MachineRecords("lab", sess.Terminal, []node.Record{{Seq: uint64(i + 1), Kind: node.KindOut, Data: []byte(data)}})
	}
	b, err := os.ReadFile(sess.Log)
	if err != nil || bytes.Contains(b, []byte("hidden")) || !bytes.Contains(b, []byte("ok")) {
		t.Fatalf("machine log redaction failed: %v", err)
	}
}
