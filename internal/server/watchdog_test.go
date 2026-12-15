package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/node"
)

func watchdogTaskIncidents(t *testing.T, s *Server, id string) []WorkerIncident {
	t.Helper()
	task, err := s.Task(id)
	if err != nil {
		t.Fatal(err)
	}
	return task.Incidents
}

func watchdogReports(s *Server, kind string) (reports []Event) {
	s.replayEvents(0, func(e Event) bool {
		if e.Type == "session.watchdog" && e.Status == kind {
			reports = append(reports, e)
		}
		return true
	})
	return reports
}

func TestWatchdogStructuredPermissionRemindsOnce(t *testing.T) {
	for _, decision := range []string{"approve", "deny", "withdraw"} {
		t.Run(decision, func(t *testing.T) {
			now := time.Now()
			h, dir := newFakeHost(), t.TempDir()
			s := newStructuredServer(t, dir, h, true)
			s.clock = func() time.Time { return now }
			sess, err := s.StartSession("oc", t.TempDir(), "", luiz)
			if err != nil {
				t.Fatal(err)
			}
			task, err := s.Send(sess.ID, "change beta")
			if err != nil {
				t.Fatal(err)
			}
			lines := relayLines(t)
			appendRaw(t, sess, lines[0])
			s.Tick()
			permission, next := upTo(t, lines, 1, `"permission.asked"`)
			appendRaw(t, sess, permission...)
			s.Pump()
			waiting, _ := s.Session(sess.ID)
			request := waiting.PromptReq
			if request == "" {
				t.Fatal("fixture did not open a permission")
			}
			now = now.Add(permissionReminderAfter - time.Nanosecond)
			s.Tick()
			if got := watchdogTaskIncidents(t, s, task.ID); len(got) != 0 {
				t.Fatalf("early reminder: %+v", got)
			}
			// Reattach before crossing the threshold. Only the remaining
			// nanosecond is owed on the original request.
			s = newStructuredServer(t, dir, h, true)
			s.clock = func() time.Time { return now }
			now = now.Add(time.Nanosecond)
			s.Tick()
			got := watchdogTaskIncidents(t, s, task.ID)
			if len(got) != 1 || got[0].Kind != watchPermission || got[0].Request != request || got[0].Session != sess.ID {
				t.Fatalf("wrong reminder: %+v", got)
			}
			id := got[0].ID
			now = now.Add(3 * time.Minute)
			s.Tick()
			s = newStructuredServer(t, dir, h, true)
			s.clock = func() time.Time { return now }
			s.Tick()
			got = watchdogTaskIncidents(t, s, task.ID)
			if reports := watchdogReports(s, watchPermission); len(reports) != 1 || len(got) != 1 || got[0].ID != id {
				t.Fatalf("duplicated reminder: reports=%+v got=%+v", reports, got)
			}
			if n := len(commands(t, sess)); n != 1 {
				t.Fatalf("watchdog wrote a relay command: %d total", n)
			}
			if decision == "withdraw" {
				chunk, _ := upTo(t, lines, next, `"permission.replied"`)
				appendRaw(t, sess, chunk[1:]...) // external reply via the TUI
				s.Pump()
			} else {
				if _, err := s.answerPrompt(sess.ID, decision == "approve", "", request); err != nil {
					t.Fatal(err)
				}
				cmds := commands(t, sess)
				if len(cmds) != 2 || cmds[1].Request != request {
					t.Fatalf("answer went to another request: %+v", cmds)
				}
			}
			if got := watchdogTaskIncidents(t, s, task.ID); len(got) != 0 {
				t.Fatalf("answered permission still visible: %+v", got)
			}
		})
	}
}

func TestWatchdogNativeOnlyCountsDistinctFailedCompletions(t *testing.T) {
	now := time.Now()
	h, dir := newFakeHost(), t.TempDir()
	s := newStructuredServer(t, dir, h, true)
	s.clock = func() time.Time { return now }
	sess, err := s.StartSession("oc", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.Send(sess.ID, "run tests")
	if err != nil {
		t.Fatal(err)
	}
	lines := relayLines(t)
	appendRaw(t, sess, lines[0])
	s.Tick()
	ready, _ := s.Session(sess.ID)
	sid := ready.HarnessSession
	execution := func(id, failure string) {
		appendRaw(t, sess, fmt.Sprintf(`{"kind":"event","event":{"id":"call-%s","type":"session.tool.called","data":{"sessionID":%q,"id":%q,"name":"bash","input":{"command":"go test ./..."}}}}`, id, sid, id))
		if failure == "" {
			appendRaw(t, sess, fmt.Sprintf(`{"kind":"event","event":{"id":"done-%s","type":"session.tool.success","data":{"sessionID":%q,"id":%q,"metadata":{"exit":0},"content":[{"type":"text","text":"ok"}]}}}`, id, sid, id))
		} else {
			appendRaw(t, sess, fmt.Sprintf(`{"kind":"event","event":{"id":"done-%s","type":"session.tool.failed","data":{"sessionID":%q,"id":%q,"error":{"message":%q},"executed":true}}}`, id, sid, id, failure))
		}
		s.Pump()
	}
	checkNone := func() {
		t.Helper()
		if got := watchdogTaskIncidents(t, s, task.ID); len(got) != 0 {
			t.Fatalf("unexpected loop: %+v", got)
		}
	}

	fail := "test failed; secret=fixture-only-password"
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("not-run-%d", i)
		appendRaw(t, sess, fmt.Sprintf(`{"kind":"event","event":{"id":"called-%s","type":"session.tool.called","data":{"sessionID":%q,"id":%q,"name":"bash","input":{"command":"go test ./..."}}}}`, id, sid, id))
		appendRaw(t, sess, fmt.Sprintf(`{"kind":"event","event":{"id":"done-%s","type":"session.tool.failed","data":{"sessionID":%q,"id":%q,"error":{"message":%q},"executed":false}}}`, id, sid, id, fail))
	}
	for i := 0; i < 3; i++ {
		execution(fmt.Sprintf("interrupted-%d", i), "Command interrupted by the user")
	}
	s.Pump()
	checkNone()
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("marked-interrupted-%d", i)
		appendRaw(t, sess, fmt.Sprintf(`{"kind":"event","event":{"id":"called-%s","type":"session.tool.called","data":{"sessionID":%q,"id":%q,"name":"bash","input":{"command":"go test ./..."}}}}`, id, sid, id))
		appendRaw(t, sess, fmt.Sprintf(`{"kind":"event","event":{"id":"done-%s","type":"session.tool.failed","data":{"sessionID":%q,"id":%q,"error":{"message":"cancelado"},"executed":true,"metadata":{"exit":130,"interrupted":true}}}}`, id, sid, id))
	}
	s.Pump()
	checkNone()
	execution("one", fail)
	execution("one", fail)
	execution("two", fail)
	checkNone()
	now = now.Add(time.Hour) // quiet build
	s.Tick()
	checkNone()
	execution("changed", "different rejection")
	execution("three", fail)
	execution("four", fail)
	checkNone()
	execution("success", "")
	execution("five", fail)
	execution("six", fail)
	checkNone()
	s = newStructuredServer(t, dir, h, true)
	s.clock = func() time.Time { return now }
	execution("six", fail) // old harness item replay after reattach
	checkNone()
	execution("seven", fail)
	got := watchdogTaskIncidents(t, s, task.ID)
	if len(got) != 1 || got[0].Kind != watchRepeat || !strings.Contains(got[0].Summary, "three times") {
		t.Fatalf("missing loop: %+v", got)
	}
	before := got[0].ID
	execution("eight", fail)
	s = newStructuredServer(t, dir, h, true)
	s.clock = func() time.Time { return now }
	s.Tick()
	got = watchdogTaskIncidents(t, s, task.ID)
	if reports := watchdogReports(s, watchRepeat); len(reports) != 1 || len(got) != 1 || got[0].ID != before {
		t.Fatalf("watchdog replayed an incident: reports=%+v got=%+v", reports, got)
	}
	body, err := os.ReadFile(s.cfg.registryPath())
	if err != nil || strings.Contains(string(body), fail) || strings.Contains(string(body), "go test ./...") {
		t.Fatalf("raw evidence in registry or read error: %v", err)
	}
	if n := len(commands(t, sess)); n != 1 {
		t.Fatalf("watchdog wrote a relay command: %d total", n)
	}
	execution("fixed", "")
	checkNone()
}

func TestWatchdogTerminalQuestionCredentialAndDisconnect(t *testing.T) {
	now := time.Now()
	dir := t.TempDir()
	s, local, hub := newMachineServer(t, dir)
	s.clock = func() time.Time { return now }
	sess, err := s.StartSessionOn("fake", "/home/dev/work/api", "", "lab", luiz)
	if err != nil {
		t.Fatal(err)
	}
	h := hub.h
	h.set(sess.Terminal, "> ")
	task, err := s.Send(sess.ID, "check tests")
	if err != nil {
		t.Fatal(err)
	}
	s.Tick()
	pasted, keys := len(h.pasted), len(h.keys)
	observe := func(screen string) {
		h.set(sess.Terminal, screen)
		s.Tick()
	}
	observe("WORKING\nLogs ask whether input changed?")
	now = now.Add(time.Hour)
	s.Tick()
	if got := watchdogTaskIncidents(t, s, task.ID); len(got) != 0 {
		t.Fatalf("log question treated as owner input: %+v", got)
	}
	observe("WORKING\nQuestion: Use the old interface?\n⠋ Thinking…")
	now = now.Add(terminalQuestionAfter - time.Second)
	observe("WORKING\nQuestion: Use the old interface?\n⠙ Thinking…")
	if got := watchdogTaskIncidents(t, s, task.ID); len(got) != 0 {
		t.Fatalf("early terminal reminder: %+v", got)
	}
	// Meaningful output postpones the reminder even if the question stays.
	now = now.Add(time.Second)
	observe("WORKING\nChecked the interface\nQuestion: Use the old interface?")
	if got := watchdogTaskIncidents(t, s, task.ID); len(got) != 0 {
		t.Fatalf("progress did not restart the threshold: %+v", got)
	}
	now = now.Add(terminalQuestionAfter)
	s.Tick()
	got := watchdogTaskIncidents(t, s, task.ID)
	if len(got) != 1 || got[0].Kind != watchTerminal || !got[0].ManualInput {
		t.Fatalf("terminal question missing: %+v", got)
	}
	id := got[0].ID
	hub.setOnline(false)
	s.Tick()
	stale, _ := s.Session(sess.ID)
	if !stale.Stale || len(stale.Incidents) != 0 || len(watchdogReports(s, watchExit)) != 0 {
		t.Fatalf("offline became an incident: %+v", stale)
	}
	// Restart with a disconnected machine. The original reminder becomes
	// visible again only when the same question is observed.
	s = newTestServer(t, dir, local)
	s.cfg.Machines, s.clock = hub, func() time.Time { return now }
	s.Tick()
	hub.setOnline(true)
	s.Tick()
	got = watchdogTaskIncidents(t, s, task.ID)
	if len(got) != 1 || got[0].ID != id || len(watchdogReports(s, watchTerminal)) != 1 {
		t.Fatalf("reconnect duplicated the incident: %+v", got)
	}
	secret := "Enter passphrase for fixture-sensitive-account:"
	observe("WORKING\n" + secret)
	if got := watchdogTaskIncidents(t, s, task.ID); len(got) != 0 {
		t.Fatalf("prior question not cleared: %+v", got)
	}
	now = now.Add(terminalQuestionAfter)
	s.Tick()
	got = watchdogTaskIncidents(t, s, task.ID)
	if len(got) != 1 || got[0].ID == id || got[0].Summary != "The worker needs manual input in its terminal." {
		t.Fatalf("credential prompt not generic: %+v", got)
	}
	for _, path := range []string{s.cfg.registryPath(), s.cfg.eventsPath()} {
		body, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(body), secret) {
			t.Fatalf("credential prompt copied to state or event: %v", err)
		}
	}
	if len(h.pasted) != pasted || len(h.keys) != keys || len(h.typed) != 0 {
		t.Fatal("watchdog typed into the terminal")
	}
	observe("WORKING")
	if got := watchdogTaskIncidents(t, s, task.ID); len(got) != 0 {
		t.Fatalf("answered question still visible: %+v", got)
	}
}

func TestWatchdogTerminalCountsOnlyAppendedResults(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	sess, err := s.StartSession("fake", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	h.set(sess.Terminal, "> ")
	task, _ := s.Send(sess.ID, "run the test")
	s.Tick()
	sample := func(results string) []WorkerIncident {
		h.set(sess.Terminal, "WORKING\n"+results)
		s.Tick()
		return watchdogTaskIncidents(t, s, task.ID)
	}
	block := "$ go test ./...\nfixture failure\nExit code: 1\n"
	for _, n := range []int{1, 1, 2, 2} {
		if got := sample(strings.Repeat(block, n)); len(got) != 0 {
			t.Fatalf("repeat poll became another completion: %+v", got)
		}
	}
	if got := sample(strings.Repeat(block, 3)); len(got) != 1 || got[0].Kind != watchRepeat {
		t.Fatalf("three terminal results did not alert: %+v", got)
	}
	if got := sample(strings.Repeat(block, 3) + "$ go test ./...\nok\nExit code: 0"); len(got) != 0 {
		t.Fatalf("terminal success did not clear the loop: %+v", got)
	}
}

func TestWatchdogExitVisibilityRecoveryAndExplicitVoiceStatus(t *testing.T) {
	dir := t.TempDir()
	s, local, hub := newMachineServer(t, dir)
	s.cfg.RecoveryWindow = -1
	old := &Session{ID: "s-work", Agent: "fake", Channel: "c-work", Machine: "lab", Terminal: "term-work", Status: SessBusy}
	other := &Session{ID: "s-other", Agent: "fake", Channel: "c-other", Machine: "lab", Terminal: "term-other", Status: SessBusy}
	stopped := &Session{ID: "s-stopped", Agent: "fake", Machine: "lab", Terminal: "term-stopped", Status: SessBusy}
	now := time.Now()
	task := &Task{ID: "t-work", Text: "same work", Channel: old.Channel, Session: old.ID, Status: TaskRunning, Started: &now}
	s.reg.Sessions = append(s.reg.Sessions, old, other, stopped)
	s.reg.Channels = append(s.reg.Channels, &Channel{ID: old.Channel}, &Channel{ID: other.Channel})
	s.reg.Tasks = append(s.reg.Tasks, task, &Task{ID: "t-other", Text: task.Text, Channel: other.Channel, Session: other.ID, Status: TaskRunning})
	s.MachineRecords("lab", old.Terminal, []node.Record{{Seq: 1, Kind: node.KindExit, Code: "17"}})
	s.MachineRecords("lab", old.Terminal, []node.Record{{Seq: 1, Kind: node.KindExit, Code: "17"}})
	s.MachineRecords("lab", stopped.Terminal, []node.Record{{Seq: 1, Kind: node.KindExit, Code: "143", Reason: node.ReasonStopped}})
	got := watchdogTaskIncidents(t, s, task.ID)
	if len(got) != 1 || got[0].Kind != watchExit || !strings.Contains(got[0].Summary, "code 17") {
		t.Fatalf("unexpected exit not reported: %+v", got)
	}
	report := got[0]
	if reports := watchdogReports(s, watchExit); len(reports) != 1 || reports[0].Channel != old.Channel || forMain(reports[0]) {
		t.Fatalf("unexpected exit exposed or duplicated: %+v", reports)
	}
	if ts, _ := s.ChannelTasks(other.Channel); len(ts) != 1 || len(ts[0].Incidents) != 0 {
		t.Fatalf("incident leaked to another conversation: %+v", ts)
	}
	if state, _ := s.Session(stopped.ID); len(state.Incidents) != 0 {
		t.Fatalf("owner stop treated as crash: %+v", state)
	}
	loadEvents := func() []Event {
		var all []Event
		s.replayEvents(0, func(e Event) bool { all = append(all, e); return true })
		return all
	}
	for _, event := range loadEvents() {
		if event.Type == "speak" {
			t.Fatal("incident caused an unprompted voice announcement")
		}
	}
	heard, err := s.sendChannelSpoken(old.Channel, "How's it going?", "", "", luiz, "", true, false)
	if err != nil || heard.Status != TaskDone || heard.Reply != report.Summary || heard.Channel != old.Channel {
		t.Fatalf("scoped status answer: %+v %v", heard, err)
	}
	if commands := len(hub.h.keys); commands != 0 {
		t.Fatalf("status reached the worker: %d keystrokes", commands)
	}
	// Replay after restart keeps the same incident id. Recovery is the
	// existing session replacement state, not a new alert.
	s = newTestServer(t, dir, local)
	s.cfg.Machines = hub
	sess, _ := s.findLocked(old.ID)
	next := &Session{ID: "s-replacement", Agent: "fake", Channel: old.Channel, Machine: "lab", Recovering: true, Status: SessStarting}
	s.reg.Sessions = append(s.reg.Sessions, next)
	sess.ReplacedBy = next.ID
	got = watchdogTaskIncidents(t, s, task.ID)
	if len(got) != 1 || got[0].ID != report.ID || got[0].Recovery != "recovering" || got[0].Replacement != next.ID {
		t.Fatalf("missing recovery state: %+v", got)
	}
	next.Status, next.Recovering = SessIdle, false
	got = watchdogTaskIncidents(t, s, task.ID)
	if len(got) != 1 || got[0].Recovery != "recovered" || got[0].ID != report.ID {
		t.Fatalf("stale crash after recovery: %+v", got)
	}
	payload, _ := json.Marshal(got)
	if strings.Contains(string(payload), "watchdog") || !strings.Contains(string(payload), next.ID) {
		t.Fatalf("invalid public summary: %s", payload)
	}
}

func TestWatchdogAcceptsVerifiedSignalAndPreservesOwnerStop(t *testing.T) {
	s, _, _ := newMachineServer(t, t.TempDir())
	exited := &Session{ID: "s-signaled", Machine: "lab", Agent: "fake", Status: SessBusy, Terminal: "signals"}
	stopped := &Session{ID: "s-owner", Machine: "lab", Agent: "fake", Status: SessBusy, Terminal: "owner-stop"}
	s.reg.Sessions = append(s.reg.Sessions, exited, stopped)
	s.MachineRecords("lab", exited.Terminal, []node.Record{{Seq: 1, Kind: node.KindExit, Code: "signal 9", Reason: node.ReasonExited}})
	s.MachineRecords("lab", stopped.Terminal, []node.Record{{Seq: 1, Kind: node.KindExit, Code: "signal 9", Reason: node.ReasonStopped}})
	if got, _ := s.Session(exited.ID); len(got.Incidents) != 1 || !strings.Contains(got.Incidents[0].Summary, "signal 9") {
		t.Fatalf("verified signal did not alert: %+v", got.Incidents)
	}
	if got, _ := s.Session(stopped.ID); len(got.Incidents) != 0 {
		t.Fatalf("explicit stop became a crash: %+v", got.Incidents)
	}
}

func TestWatchdogTerminalContinuityAcrossUnchangedReconnect(t *testing.T) {
	s, _, hub := newMachineServer(t, t.TempDir())
	sess, err := s.StartSessionOn("fake", "/home/dev/work/api", "", "lab", luiz)
	if err != nil {
		t.Fatal(err)
	}
	hub.h.set(sess.Terminal, "> ")
	task, err := s.Send(sess.ID, "run the same tests")
	if err != nil {
		t.Fatal(err)
	}
	s.Tick()
	block := "$ go test ./...\nfixture failure\nExit code: 1\n"
	capture := func(n int) {
		hub.h.set(sess.Terminal, "WORKING\n"+strings.Repeat(block, n))
		s.Tick()
	}
	reconnect := func() {
		hub.setOnline(false)
		s.Tick()
		hub.setOnline(true)
		s.Tick()
	}
	capture(1)
	capture(2)
	reconnect()
	if got := watchdogTaskIncidents(t, s, task.ID); len(got) != 0 {
		t.Fatalf("unchanged reconnect was counted as an attempt: %+v", got)
	}
	capture(3)
	got := watchdogTaskIncidents(t, s, task.ID)
	if len(got) != 1 || got[0].Kind != watchRepeat {
		t.Fatalf("reconnect lost the verified failure streak: %+v", got)
	}
	previous := got[0].ID
	reconnect()
	if got := watchdogTaskIncidents(t, s, task.ID); len(got) != 1 || got[0].ID != previous {
		t.Fatalf("unchanged reconnect did not restore the active loop: %+v", got)
	}
}

func TestWatchdogHistoricalPasswordDoesNotSuppressClassifiedPermission(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	now := time.Now()
	s.clock = func() time.Time { return now }
	sess, err := s.StartSession("fake", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	h.set(sess.Terminal, "> ")
	task, err := s.Send(sess.ID, "continue")
	if err != nil {
		t.Fatal(err)
	}
	s.Tick()
	h.set(sess.Terminal, "Enter password for historical-fixture:\nAuthenticated\nAllow?")
	s.Tick()
	now = now.Add(terminalQuestionAfter)
	s.Tick()
	got := watchdogTaskIncidents(t, s, task.ID)
	if len(got) != 1 || got[0].Kind != watchTerminal || got[0].ManualInput {
		t.Fatalf("classified permission replaced by the historical credential: %+v", got)
	}
	ready, _ := s.Session(sess.ID)
	if ready.Prompt != "permission" || strings.Contains(ready.PromptTxt, "historical-fixture") {
		t.Fatalf("approval missing or credential copied: %+v", ready)
	}
}

func TestWatchdogPrivateChannelStatusStaysOwnerScoped(t *testing.T) {
	s, _, _ := newMachineServer(t, t.TempDir())
	store, err := auth.Open(filepath.Join(s.cfg.StateDir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	ownerToken, _, _ := store.Issue("owner", auth.Owner)
	mainToken, _, _ := store.Issue("main", auth.Main)
	ch := &Channel{ID: "c-private", Name: "private"}
	worker := &Session{ID: "s-private", Agent: "fake", Channel: ch.ID, Status: SessBusy, Machine: "lab", Terminal: "private"}
	now := time.Now()
	work := &Task{ID: "t-private", Session: worker.ID, Channel: ch.ID, Status: TaskRunning, Started: &now}
	s.reg.Channels = append(s.reg.Channels, ch)
	s.reg.Sessions = append(s.reg.Sessions, worker)
	s.reg.Tasks = append(s.reg.Tasks, work)
	s.MachineRecords("lab", worker.Terminal, []node.Record{{Seq: 1, Kind: node.KindExit, Code: "97", Reason: node.ReasonExited}})
	s.mu.Lock()
	mainLine := s.watchdogMainStatusLocked(&voiceJob{Targets: map[string]string{ch.ID: ch.Name}})
	s.mu.Unlock()
	if mainLine != "" {
		t.Fatalf("Main status saw private evidence: %q", mainLine)
	}
	status, err := s.sendChannelSpoken(ch.ID, "What's the status?", "", "", luiz, "", true, false)
	if err != nil || !strings.Contains(status.Reply, "code 97") {
		t.Fatalf("owner's scoped voice reply missing: %+v %v", status, err)
	}
	api := s.Handler()
	call := func(token, path string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		r := httptest.NewRequest("GET", path, nil).WithContext(ctx)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w.Body.String()
	}
	for _, path := range []string{"/tasks/" + work.ID, "/tasks/" + status.ID, "/tasks", "/sessions", "/events?after=0"} {
		if body := call(mainToken, path); strings.Contains(body, "code 97") {
			t.Fatalf("Main learned the private incident through %s: %s", path, body)
		}
	}
	for _, path := range []string{"/tasks/" + work.ID, "/tasks/" + status.ID, "/events?after=0"} {
		if body := call(ownerToken, path); !strings.Contains(body, "code 97") {
			t.Fatalf("owner could not read the private incident through %s: %s", path, body)
		}
	}
}
