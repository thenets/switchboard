package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/machines"
	"switchboard/internal/node"
)

// fakeHub is one machine, "lab", whose terminals are a fakeHost.
type fakeHub struct {
	mu      sync.Mutex
	h       *fakeHost
	online  bool
	removed []string
	clones  []string
}

func (f *fakeHub) MachineHost(name string) Host { return f.h }
func (f *fakeHub) Known(name string) bool       { return name == "lab" }
func (f *fakeHub) Online(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return name == "lab" && f.online
}
func (f *fakeHub) setOnline(v bool) { f.mu.Lock(); f.online = v; f.mu.Unlock() }
func (f *fakeHub) State(name string) (string, time.Time) {
	if f.Online(name) {
		return machines.StateOnline, time.Now()
	}
	return machines.StateReconnecting, time.Now().Add(-4 * time.Minute)
}
func (f *fakeHub) Exe(name string) string { return "/home/dev/.switchboard/bin/v1/sb-node" }
func (f *fakeHub) HasAgent(name, agent string) error {
	if agent == "fake" {
		return nil
	}
	return errors.New(agent + " isn't installed for dev on lab")
}
func (f *fakeHub) CheckDir(name, dir, agent string) (string, error) {
	if !strings.HasPrefix(dir, "/home/dev/work/") {
		return "", errors.New("not inside a root")
	}
	return dir, nil
}
func (f *fakeHub) Folders(name string) ([]node.Folder, error) {
	return []node.Folder{{Name: "api", Path: "/home/dev/work/api", Git: true}}, nil
}
func (f *fakeHub) GitClone(name, repo, channel string) (string, string, error) {
	f.clones = append(f.clones, repo)
	return "/home/dev/work/.switchboard-channels/api-" + channel, "sb/" + channel, nil
}
func (f *fakeHub) GitMerge(name, repo, dir, branch string) (string, error)  { return "merged", nil }
func (f *fakeHub) GitRemove(name, repo, dir, branch string) (string, error) { return "", nil }
func (f *fakeHub) List() []machines.View {
	return []machines.View{{Name: "lab", Host: "10.0.0.2", Key: "/k"}}
}
func (f *fakeHub) ListMain() []machines.MainView {
	return []machines.MainView{{Name: "lab", State: "online", Agents: []string{"fake"}, Roots: []string{"~/work"}}}
}
func (f *fakeHub) Get(name string) (machines.View, error)         { return machines.View{Name: name}, nil }
func (f *fakeHub) Add(machines.AddRequest) (machines.View, error) { return machines.View{}, nil }
func (f *fakeHub) Edit(string, machines.EditRequest) (machines.View, error) {
	return machines.View{}, nil
}
func (f *fakeHub) Trust(string, string) (machines.View, error)        { return machines.View{}, nil }
func (f *fakeHub) Check(string, time.Duration) (machines.View, error) { return machines.View{}, nil }
func (f *fakeHub) Ack(string, string) (machines.View, error)          { return machines.View{}, nil }
func (f *fakeHub) Remove(name string, un, del bool) error {
	f.removed = append(f.removed, name)
	return nil
}
func (f *fakeHub) Suggestions() []machines.Suggestion { return nil }

func newMachineServer(t *testing.T, dir string) (*Server, *fakeHost, *fakeHub) {
	t.Helper()
	local := newFakeHost()
	hub := &fakeHub{h: newFakeHost(), online: true}
	s := newTestServer(t, dir, local)
	s.cfg.Machines = hub
	return s, local, hub
}

func TestMachineSessionStartsThroughItsMachine(t *testing.T) {
	s, local, hub := newMachineServer(t, t.TempDir())
	if _, err := s.StartSessionOn("fake", "/etc", "", "lab", luiz); err == nil {
		t.Fatal("a folder outside the machine's roots was accepted")
	}
	if _, err := s.StartSessionOn("boxed", "/home/dev/work/api", "", "lab", luiz); err == nil {
		t.Fatal("an agent the machine doesn't have was accepted")
	}
	if _, err := s.StartSessionOn("fake", "/home/dev/work/api", "", "nowhere", luiz); err == nil {
		t.Fatal("an unknown machine was accepted")
	}
	sess, err := s.StartSessionOn("fake", "/home/dev/work/api", "w", "lab", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Machine != "lab" || len(hub.h.started) != 1 || len(local.started) != 0 {
		t.Fatalf("started where? %+v local %v machine %v", sess, local.started, hub.h.started)
	}
	hub.setOnline(false)
	if _, err := s.StartSessionOn("fake", "/home/dev/work/api", "", "lab", luiz); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("start on a lost machine: %v", err)
	}
	if _, err := s.StartSessionOn("main", "", "", "lab", luiz); err == nil {
		t.Fatal("main session on a machine")
	}
}

func TestMachineRecordsLandExactlyOnce(t *testing.T) {
	dir := t.TempDir()
	s, _, hub := newMachineServer(t, dir)
	sess, err := s.StartSessionOn("fake", "/home/dev/work/api", "", "lab", luiz)
	if err != nil {
		t.Fatal(err)
	}
	hub.h.set(sess.Terminal, "> ")
	s.Tick()
	task, err := s.Send(sess.ID, "do it")
	if err != nil {
		t.Fatal(err)
	}
	s.Tick() // delivered
	if p := hub.h.pasted; len(p) != 1 || !strings.Contains(p[0], "/home/dev/.switchboard/bin/v1/sb-node speak") {
		t.Fatalf("standing instruction should name sb-node on the machine: %q", p)
	}
	recs := []node.Record{{Seq: 1, Kind: node.KindOut, Data: []byte("hello ")}, {Seq: 2, Kind: node.KindOut, Data: []byte("world")},
		{Seq: 3, Kind: node.KindSpeak, Text: "done it"}}
	if got := s.MachineRecords("lab", sess.Terminal, recs); got != 3 {
		t.Fatalf("stored up to %d", got)
	}
	// The resync after a reconnect sends some again: nothing twice.
	if got := s.MachineRecords("lab", sess.Terminal, recs[1:]); got != 3 {
		t.Fatalf("stored up to %d", got)
	}
	log, _ := os.ReadFile(sess.Log)
	if string(log) != "hello world" {
		t.Fatalf("log %q", log)
	}
	tk, _ := s.Task(task.ID)
	if tk.Status != TaskDone || tk.Reply != "done it" {
		t.Fatalf("task %+v", tk)
	}
	speaks := 0
	b, _ := os.ReadFile(filepath.Join(dir, "events.jsonl"))
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, `"type":"speak"`) {
			speaks++
		}
	}
	if speaks != 1 {
		t.Fatalf("%d speak events", speaks)
	}
	if seqs := s.MachineSeqs("lab"); seqs[sess.Terminal] != 3 {
		t.Fatalf("seqs %v", seqs)
	}

	// A crash after writing the log but before saving: the next start
	// cuts the log back, so the resync writes it once.
	f, _ := os.OpenFile(sess.Log, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(" EXTRA")
	f.Close()
	s2, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	log, _ = os.ReadFile(sess.Log)
	if string(log) != "hello world" {
		t.Fatalf("log after restart %q", log)
	}
	if got, _ := s2.Session(sess.ID); !got.live() {
		t.Fatalf("a machine session was ended by a server restart: %+v", got)
	}

	s2.MachineRecords("lab", sess.Terminal, []node.Record{{Seq: 4, Kind: node.KindExit, Reason: node.ReasonRestarted}})
	got, _ := s2.Session(sess.ID)
	if got.Status != SessLost || !got.NodeDone {
		t.Fatalf("after exit record: %+v", got)
	}
	if len(s2.MachineSeqs("lab")) != 0 {
		t.Fatal("a finished session is still wanted")
	}
	b, _ = os.ReadFile(filepath.Join(dir, "events.jsonl"))
	if !strings.Contains(string(b), "ended: lab restarted") {
		t.Fatal("no 'ended: lab restarted'")
	}
	tick(s2)
	lost, _ := s2.Session(sess.ID)
	replacement, err := s2.Session(lost.ReplacedBy)
	if err != nil || lost.ReplacedBy == "" || replacement.Machine != "lab" || replacement.Dir != sess.Dir || !replacement.live() {
		t.Fatal("machine reboot did not restore the worker")
	}
}

func TestLostMachineSessionsAreStaleAndTasksWait(t *testing.T) {
	s, _, hub := newMachineServer(t, t.TempDir())
	sess, _ := s.StartSessionOn("fake", "/home/dev/work/api", "", "lab", luiz)
	hub.h.set(sess.Terminal, "> ")
	s.Tick()
	hub.setOnline(false)
	hub.h.mu.Lock()
	hub.h.gone[sess.Terminal] = true // even if its status read "gone", nothing ends it
	hub.h.mu.Unlock()
	task, _ := s.Send(sess.ID, "later")
	for i := 0; i < 3; i++ {
		s.Tick()
	}
	got, _ := s.Session(sess.ID)
	if !got.live() || !got.Stale || got.LastHeard == nil {
		t.Fatalf("lost machine's session: %+v", got)
	}
	tk, _ := s.Task(task.ID)
	if tk.Status != TaskQueued || tk.Note != "waiting for lab" {
		t.Fatalf("task while lost: %+v", tk)
	}
	if scr, err := s.Screen(sess.ID); err != nil || scr != "> " {
		t.Fatalf("stale screen %q %v", scr, err)
	}
	hub.setOnline(true)
	s.Tick()
	tk, _ = s.Task(task.ID)
	if tk.Status != TaskRunning || tk.Note != "" || len(hub.h.pasted) != 1 {
		t.Fatalf("task after reconnect: %+v pasted %v", tk, hub.h.pasted)
	}
	if got, _ := s.Session(sess.ID); got.Stale {
		t.Fatal("still stale")
	}
}

func TestMachineChannelAndRemove(t *testing.T) {
	s, _, hub := newMachineServer(t, t.TempDir())
	ch, err := s.CreateChannelOn("api", "/home/dev/work/api", "", "fake", "lab", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if ch.Machine != "lab" || ch.Branch != "sb/api" || !strings.Contains(ch.Dir, ".switchboard-channels") || len(hub.clones) != 1 {
		t.Fatalf("channel %+v", ch)
	}
	hub.setOnline(false)
	task, _ := s.SendChannel("api", "work", "", "", luiz)
	s.Tick()
	s.WaitLaunches()
	tk, _ := s.Task(task.ID)
	if tk.Status != TaskQueued || tk.Note != "waiting for lab" || tk.Session != "" {
		t.Fatalf("channel task while lost: %+v", tk)
	}
	hub.setOnline(true)
	s.Tick()
	s.WaitLaunches()
	tk, _ = s.Task(task.ID)
	sess, _ := s.Session(tk.Session)
	if sess.Machine != "lab" || sess.Dir != ch.Dir {
		t.Fatalf("channel session %+v", sess)
	}
	if out, err := s.MergeChannel("api"); err != nil || out != "merged" {
		t.Fatalf("merge %q %v", out, err)
	}
	if err := s.RemoveMachine("lab", false, false); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Session(sess.ID)
	if got.live() || !got.MachineRemoved {
		t.Fatalf("after remove: %+v", got)
	}
	c, _ := s.ChannelInfo("api", luiz)
	if !c.Archived {
		t.Fatal("its channel was not archived")
	}
}

func TestMachinesAPIRights(t *testing.T) {
	dir := t.TempDir()
	s, _, _ := newMachineServer(t, dir)
	store, _ := auth.Open(filepath.Join(dir, "auth.json"))
	s.cfg.Auth = store
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	api := s.Handler()
	call := func(tok, method, path string, body any) (int, string) {
		var b bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&b).Encode(body)
		}
		r := httptest.NewRequest(method, path, &b)
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	for _, c := range []struct {
		tok, method, path string
		want              int
	}{
		{mainTok, "POST", "/machines", 403},
		{mainTok, "POST", "/machines/lab", 403},
		{mainTok, "DELETE", "/machines/lab?uninstall=0", 403},
		{mainTok, "POST", "/machines/lab/trust", 403},
		{mainTok, "POST", "/machines/lab/check", 403},
		{mainTok, "POST", "/machines/lab/ack", 403},
		{mainTok, "GET", "/machines/suggestions", 403},
		{mainTok, "GET", "/machines/lab", 403},
		{mainTok, "GET", "/machines", 200},
		{ownerTok, "GET", "/machines", 200},
		{ownerTok, "GET", "/folders?machine=lab", 200},
		{ownerTok, "DELETE", "/machines/lab?uninstall=0&logs=delete", 400},
	} {
		if got, body := call(c.tok, c.method, c.path, map[string]string{}); got != c.want {
			t.Errorf("%s %s: %d, want %d (%s)", c.method, c.path, got, c.want, body)
		}
	}
	_, body := call(mainTok, "GET", "/machines", nil)
	if strings.Contains(body, "10.0.0.2") || strings.Contains(body, `"key"`) || !strings.Contains(body, `"roots"`) {
		t.Fatalf("the main role sees more than name, state, agents and roots: %s", body)
	}
}

// A delivery cut short because the machine went away doesn't fail the
// task: it goes back to the queue and is delivered once the machine is back.
func TestMachineDeliveryCutShortWaits(t *testing.T) {
	s, _, hub := newMachineServer(t, t.TempDir())
	sess, err := s.StartSessionOn("fake", "/home/dev/work/api", "", "lab", luiz)
	if err != nil {
		t.Fatal(err)
	}
	hub.h.set(sess.Terminal, "> ")
	s.Tick()
	task, err := s.Send(sess.ID, "do it")
	if err != nil {
		t.Fatal(err)
	}
	hub.h.mu.Lock()
	hub.h.failIO = fmt.Errorf("lab: no answer from sb-node (%w)", machines.ErrUnreachable)
	hub.h.mu.Unlock()
	s.Tick()
	s.mu.Lock()
	tk := s.findTaskLocked(task.ID)
	status, note, primed := tk.Status, tk.Note, sess.Primed
	s.mu.Unlock()
	if status != TaskQueued || note != "waiting for lab" || primed {
		t.Fatalf("after a cut-short delivery: %s %q primed=%v", status, note, primed)
	}
	hub.h.mu.Lock()
	hub.h.failIO = nil
	hub.h.mu.Unlock()
	s.Tick()
	s.mu.Lock()
	status = s.findTaskLocked(task.ID).Status
	s.mu.Unlock()
	if status != TaskRunning || len(hub.h.pasted) != 1 || !strings.Contains(hub.h.pasted[0], "sb-node speak") {
		t.Fatalf("not delivered once back: %s %q", status, hub.h.pasted)
	}

	// The text got there but the submit key didn't: it stays running, and
	// the key is pressed once the machine answers, unless the agent is
	// already working.
	s.MachineRecords("lab", sess.Terminal, []node.Record{{Seq: 1, Kind: node.KindSpeak, Text: "done"}})
	hub.h.set(sess.Terminal, "> ")
	s.Tick()
	half, _ := s.Send(sess.ID, "half")
	hub.h.mu.Lock()
	hub.h.failKey = fmt.Errorf("lab: no answer from sb-node (%w)", machines.ErrUnreachable)
	hub.h.mu.Unlock()
	s.Tick()
	hub.h.mu.Lock()
	hub.h.failKey = nil
	keysBefore := len(hub.h.keys)
	hub.h.mu.Unlock()
	hub.h.set(sess.Terminal, "> half") // typed, not submitted: no pattern matches
	s.Tick()
	s.mu.Lock()
	status = s.findTaskLocked(half.ID).Status
	s.mu.Unlock()
	hub.h.mu.Lock()
	pressed := len(hub.h.keys) - keysBefore
	hub.h.mu.Unlock()
	if status != TaskRunning || pressed != 1 {
		t.Fatalf("submit after a lost key: %s, pressed %d", status, pressed)
	}
	s.Tick()
	hub.h.mu.Lock()
	pressed = len(hub.h.keys) - keysBefore
	hub.h.mu.Unlock()
	if pressed != 1 {
		t.Fatalf("submit pressed %d times", pressed)
	}
	s.MachineRecords("lab", sess.Terminal, []node.Record{{Seq: 2, Kind: node.KindSpeak, Text: "done"}})
	hub.h.set(sess.Terminal, "> ")
	s.Tick()

	// Any other error still fails it.
	task2, _ := s.Send(sess.ID, "next")
	hub.h.mu.Lock()
	hub.h.failIO = errors.New("bad terminal")
	hub.h.mu.Unlock()
	s.MachineRecords("lab", sess.Terminal, []node.Record{{Seq: 3, Kind: node.KindSpeak, Text: "done"}})
	s.Tick()
	s.mu.Lock()
	status = s.findTaskLocked(task2.ID).Status
	s.mu.Unlock()
	if status != TaskFailed {
		t.Fatalf("a real typing error: %s", status)
	}
}
