package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/agent"
	"switchboard/internal/auth"
	"switchboard/internal/native"
)

// events reads every event the server has recorded.
func recordedEvents(t *testing.T, s *Server) []Event {
	t.Helper()
	f, err := os.Open(s.cfg.eventsPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Event
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

func eventsOf(t *testing.T, s *Server, typ string) []Event {
	var out []Event
	for _, e := range recordedEvents(t, s) {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

func TestStopRequestApproveDeny(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	w1, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	w2, _ := s.StartSession("fake", t.TempDir(), "api", luiz)

	got, filed, err := s.RequestStop("vita", "its work is merged", mainCaller)
	if err != nil || !filed {
		t.Fatalf("request: filed %v, %v", filed, err)
	}
	if got.StopAsked == nil || got.StopWhy != "its work is merged" || !got.live() || h.gone[w1.Terminal] {
		t.Fatalf("a request stopped something or was not kept: %+v", got)
	}
	ev := eventsOf(t, s, "session.stop_requested")
	if len(ev) != 1 || ev[0].Session != w1.ID || ev[0].Text != "The main session wants to close vita: its work is merged" {
		t.Fatalf("request event: %+v", ev)
	}

	// Asking again does not stack.
	if _, filed, err := s.RequestStop(w1.ID, "again", mainCaller); err != nil || filed {
		t.Fatalf("duplicate: filed %v, %v", filed, err)
	}
	if n := len(eventsOf(t, s, "session.stop_requested")); n != 1 {
		t.Fatalf("duplicate emitted: %d request events", n)
	}
	if cur, _ := s.Session(w1.ID); cur.StopWhy != "its work is merged" {
		t.Fatalf("duplicate changed the request: %+v", cur)
	}

	// A bare approve (no prompt) never answers a stop: the session is idle,
	// so nothing waits, and it stays open.
	if _, err := s.AnswerPrompt(w1.ID, true, ""); err == nil {
		t.Fatal("a bare approve answered a stop request")
	}
	if cur, _ := s.Session(w1.ID); !cur.live() || cur.StopAsked == nil {
		t.Fatalf("bare approve changed it: %+v", cur)
	}

	// Approve: stopped like DELETE /sessions/{id}, still listed.
	if p, err := s.AnswerPrompt(w1.ID, true, "stop"); err != nil || p != "stop" {
		t.Fatalf("approve: %q %v", p, err)
	}
	cur, err := s.Session(w1.ID)
	if err != nil || cur.Status != SessExited || cur.StopAsked != nil || !h.gone[w1.Terminal] {
		t.Fatalf("approved stop: %+v %v", cur, err)
	}
	ans := eventsOf(t, s, "session.stop_answered")
	if len(ans) != 1 || ans[0].Status != "allow" || ans[0].Text != "Luiz approved closing vita." {
		t.Fatalf("approve event: %+v", ans)
	}
	if _, _, err := s.RequestStop(w1.ID, "", mainCaller); err == nil {
		t.Fatal("asked to close a session already stopped")
	}

	// Deny: the request goes, the session stays.
	s.RequestStop(w2.ID, "", mainCaller)
	if _, err := s.AnswerPrompt(w2.ID, false, "stop"); err != nil {
		t.Fatal(err)
	}
	cur, _ = s.Session(w2.ID)
	if !cur.live() || cur.StopAsked != nil || h.gone[w2.Terminal] {
		t.Fatalf("denied stop: %+v", cur)
	}
	ans = eventsOf(t, s, "session.stop_answered")
	if len(ans) != 2 || ans[1].Status != "deny" || ans[1].Text != "Luiz declined closing api." {
		t.Fatalf("deny event: %+v", ans)
	}
	if _, err := s.AnswerPrompt(w2.ID, true, "stop"); err == nil {
		t.Fatal("approved a stop nobody asked for")
	}

	// A request ends with its session, whoever ends it.
	s.RequestStop(w2.ID, "", mainCaller)
	if err := s.Stop(w2.ID); err != nil {
		t.Fatal(err)
	}
	if cur, _ := s.Session(w2.ID); cur.StopAsked != nil {
		t.Fatalf("request outlived its session: %+v", cur)
	}

	// The request survives a restart.
	w3, _ := s.StartSession("fake", t.TempDir(), "docs", luiz)
	s.RequestStop(w3.ID, "done", mainCaller)
	reg, err := loadRegistry(s.cfg.registryPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range reg.Sessions {
		if x.ID == w3.ID && (x.StopAsked == nil || x.StopWhy != "done") {
			t.Fatalf("request not saved: %+v", x)
		}
	}
}

func TestStopRequestRefusals(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	w, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	if _, _, err := s.RequestStop(w.ID, "", luiz); err == nil {
		t.Fatal("the owner filed a request (he stops sessions himself)")
	}
	if _, _, err := s.RequestStop(w.ID, "", auth.Caller{Role: auth.Agent, Session: w.ID}); err == nil {
		t.Fatal("a worker filed a request")
	}
	if _, _, err := s.RequestStop("nope", "", mainCaller); err == nil {
		t.Fatal("no such session, yet filed")
	}
	pending, _ := s.StartSession("boxed", t.TempDir(), "later", mainCaller)
	if _, _, err := s.RequestStop(pending.ID, "", mainCaller); err == nil {
		t.Fatal("a pending start got a stop request")
	}
	ch, err := s.CreateChannel("work", t.TempDir(), "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	chSess := &Session{ID: "schan1", Name: "chs", Agent: "fake", Status: SessIdle, Channel: ch.ID, Terminal: "sb-schan1"}
	s.reg.Sessions = append(s.reg.Sessions, chSess)
	s.mu.Unlock()
	if _, _, err := s.RequestStop("schan1", "", mainCaller); err == nil || !strings.HasPrefix(err.Error(), "no session") {
		t.Fatalf("main reached a channel's session: %v", err)
	}
}

func TestFiveStopRequestsAreFiveConfirmations(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	var ids []string
	for i := range 5 {
		w, err := s.StartSession("fake", t.TempDir(), fmt.Sprintf("w%d", i), luiz)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, w.ID)
		if _, filed, err := s.RequestStop(w.ID, "", mainCaller); err != nil || !filed {
			t.Fatal(filed, err)
		}
	}
	pendingStops := func() (n int) {
		for _, x := range s.Sessions() {
			if x.StopAsked != nil {
				n++
			}
		}
		return n
	}
	if n := pendingStops(); n != 5 {
		t.Fatalf("%d pending, want 5", n)
	}
	if n := len(eventsOf(t, s, "session.stop_requested")); n != 5 {
		t.Fatalf("%d request events, want 5", n)
	}
	// Each answered on its own: approving one leaves the other four.
	s.AnswerPrompt(ids[2], true, "stop")
	s.AnswerPrompt(ids[0], false, "stop")
	if n := pendingStops(); n != 3 {
		t.Fatalf("%d pending after two answers, want 3", n)
	}
	for i, id := range ids {
		x, _ := s.Session(id)
		if want := i != 2; x.live() != want {
			t.Fatalf("w%d live=%v", i, x.live())
		}
	}
}

func TestStopRequestAPIRights(t *testing.T) {
	h := newFakeHost()
	dir := t.TempDir()
	s := newTestServer(t, dir, h)
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Auth = store
	w, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	agentTok := store.AgentToken(w.ID)
	api := s.Handler()
	call := func(tok, method, path string, body any) (int, string) {
		var b bytes.Buffer
		_ = json.NewEncoder(&b).Encode(body)
		r := httptest.NewRequest(method, path, &b)
		r.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, r)
		return rec.Code, rec.Body.String()
	}
	req := "/sessions/" + w.ID + "/stop-request"
	why := map[string]string{"why": "done"}
	if code, _ := call(agentTok, "POST", req, why); code != 403 {
		t.Fatalf("a worker's token filed a request: %d", code)
	}
	if code, body := call(ownerTok, "POST", req, why); code != 400 {
		t.Fatalf("owner request: %d %s", code, body)
	}
	if code, body := call(mainTok, "POST", req, why); code != 200 || !strings.Contains(body, `"filed":true`) {
		t.Fatalf("main request: %d %s", code, body)
	}
	if code, body := call(mainTok, "POST", req, why); code != 200 || !strings.Contains(body, `"filed":false`) {
		t.Fatalf("main duplicate: %d %s", code, body)
	}
	for _, verb := range []string{"approve", "deny"} {
		if code, _ := call(mainTok, "POST", "/sessions/"+w.ID+"/"+verb+"?prompt=stop", nil); code != 403 {
			t.Fatalf("main may %s a stop: %d", verb, code)
		}
		if code, _ := call(agentTok, "POST", "/sessions/"+w.ID+"/"+verb+"?prompt=stop", nil); code != 403 {
			t.Fatalf("a worker may %s a stop: %d", verb, code)
		}
	}
	if x, _ := s.Session(w.ID); !x.live() || x.StopAsked == nil {
		t.Fatalf("refused answers changed it: %+v", x)
	}
	if code, body := call(ownerTok, "POST", "/sessions/"+w.ID+"/approve?prompt=stop", nil); code != 200 {
		t.Fatalf("owner approve: %d %s", code, body)
	}
	if x, _ := s.Session(w.ID); x.live() {
		t.Fatalf("approved, still live: %+v", x)
	}
}

func TestIsVoiceApproval(t *testing.T) {
	for _, yes := range []string{
		"allow", "Allow.", "ALLOW!", "approve", "Approved", "yes", "Yes.", "yeah", "yep", "confirm",
		"allow all", "Allow them all.", "approve all", "approve both", "yes, close them", "yes close them",
		"yes close it", "Yes, please.", "okay, allow", "OK allow it", "go ahead", "do it", "yes do it",
		"allow everything", "um, yes", "close them, yes", "sim", "aprovar", "allow, allow",
		"yes, delete them", "allow the channels", "yes remove the schedule", "approve the tasks",
	} {
		if !IsVoiceApproval(yes) {
			t.Errorf("%q should approve", yes)
		}
	}
	for _, no := range []string{
		"", "   ", "...", "allow me to explain", "no", "deny", "not now", "don't allow it", "do not allow",
		"close vita", "close them all", "close all", "stop", "okay", "please", "yes but wait", "yes, and also start api",
		"delete the channel", "cancel it", "yes cancel them", "rename it",
		"approve the pull request", "allow the api one but not vita", "allowing", "yesterday", "approve it later",
		"what did you allow", "allow all of them please now go ahead", "sure", "no, allow none",
		"yes yes yes close them all", // six words: too long for an answer
	} {
		if IsVoiceApproval(no) {
			t.Errorf("%q should not approve", no)
		}
	}
}

// withMain is a test server running a main session (its key, token and
// container are fakes).
func withMain(t *testing.T) (*Server, *fakeHost, Session, *auth.Store) {
	t.Helper()
	h := newFakeHost()
	dir := t.TempDir()
	s := newTestServer(t, dir, h)
	store, _ := auth.Open(filepath.Join(dir, "auth.json"))
	s.cfg.Auth, s.cfg.Pin = store, "PIN"
	def, err := agent.Parse([]byte(strings.Replace(testAgent, `name = "fake"`, "name = \"main\"\nstanding_instruction = false", 1) +
		"\n[container]\nimage = \"main-img\"\nrole = \"main\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Agents["main"] = def
	s.cfg.MainKeyFile = filepath.Join(dir, "key")
	os.WriteFile(s.cfg.MainKeyFile, []byte("k\n"), 0o600)
	m, err := s.StartSession("main", "", "main", luiz)
	if err != nil {
		t.Fatal(err)
	}
	return s, h, m, store
}

func TestVoiceApprovalAnswersEverythingPending(t *testing.T) {
	s, h, m, _ := withMain(t)
	vita, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	api, _ := s.StartSession("fake", t.TempDir(), "api", luiz)
	other, _ := s.StartSession("fake", t.TempDir(), "other", luiz)
	s.RequestStop(vita.ID, "merged", mainCaller)
	s.RequestStop(api.ID, "", mainCaller)
	start, _ := s.StartSession("project", configureTestProject(t, s), "docs", mainCaller)
	started := len(h.started)

	// Not an approval: it goes to the main session, nothing is answered.
	tk, err := s.SendSpoken(m.ID, "allow me to explain")
	if err != nil || tk.Status != TaskQueued {
		t.Fatalf("plain message: %+v %v", tk, err)
	}
	if x, _ := s.Session(vita.ID); x.StopAsked == nil || !x.live() {
		t.Fatalf("a sentence answered a stop: %+v", x)
	}
	// "allow" to a worker is the worker's business.
	if tk, _ := s.SendSpoken(other.ID, "allow"); tk.Status != TaskQueued {
		t.Fatalf("a worker's message was consumed: %+v", tk)
	}
	// A typed "allow" is not his voice.
	if tk, _ := s.Send(m.ID, "allow"); tk.Status != TaskQueued {
		t.Fatalf("a typed allow was consumed: %+v", tk)
	}

	tk, err = s.SendSpoken(m.ID, "Allow.")
	if err != nil {
		t.Fatal(err)
	}
	want := "Approved: closing vita and api, and starting docs."
	if tk.Status != TaskDone || !tk.Voice || tk.Text != "Allow." || tk.Reply != want || tk.Session != m.ID {
		t.Fatalf("approval task: %+v", tk)
	}
	for _, id := range []string{vita.ID, api.ID} {
		if x, _ := s.Session(id); x.live() || x.StopAsked != nil {
			t.Fatalf("not closed: %+v", x)
		}
	}
	if x, _ := s.Session(start.ID); x.PendingStart || x.Status != SessIdle || len(h.started) != started {
		t.Fatalf("start not approved: %+v", x)
	}
	if x, _ := s.Session(other.ID); !x.live() {
		t.Fatal("a session nobody asked to close was closed")
	}
	ev := eventsOf(t, s, "voice.approved")
	if len(ev) != 1 || ev[0].Session != m.ID || !strings.Contains(ev[0].Text, want) {
		t.Fatalf("voice event: %+v", ev)
	}
	ans := eventsOf(t, s, "session.stop_answered")
	if len(ans) != 2 || ans[0].Text != "Luiz approved closing vita by voice." {
		t.Fatalf("stop events: %+v", ans)
	}
	if sp := eventsOf(t, s, "speak"); len(sp) == 0 || sp[len(sp)-1].Task != tk.ID || sp[len(sp)-1].Text != want {
		t.Fatalf("reply not said: %+v", sp)
	}
	// The consumed message never reaches the main session.
	h.set(m.Terminal, "> ")
	s.Tick()
	for _, p := range h.pasted {
		if strings.Contains(p, "Allow.") {
			t.Fatalf("the approval was pasted to main: %q", p)
		}
	}

	// Nothing pending now: "allow" is an ordinary message.
	if tk, _ := s.SendSpoken(m.ID, "allow"); tk.Status != TaskQueued {
		t.Fatalf("allow with nothing pending: %+v", tk)
	}
}

func TestVoiceApprovalOnlyFromTheOwnersVoice(t *testing.T) {
	s, _, m, store := withMain(t)
	w, _ := s.StartSession("fake", t.TempDir(), "vita", luiz)
	s.RequestStop(w.ID, "", mainCaller)
	ownerTok, _, _ := store.Issue("iPhone", auth.Owner)
	mainTok, _, _ := store.Issue("main", auth.Main)
	api := s.Handler()
	send := func(tok string, body map[string]any) Task {
		var b bytes.Buffer
		_ = json.NewEncoder(&b).Encode(body)
		r := httptest.NewRequest("POST", "/sessions/"+m.ID+"/messages", &b)
		r.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, r)
		var out Task
		_ = json.NewDecoder(rec.Body).Decode(&out)
		return out
	}
	if tk := send(mainTok, map[string]any{"text": "allow", "voice": true}); tk.Status != TaskQueued {
		t.Fatalf("main's voice flag approved: %+v", tk)
	}
	if tk := send(ownerTok, map[string]any{"text": "allow"}); tk.Status != TaskQueued {
		t.Fatalf("a typed allow approved: %+v", tk)
	}
	if x, _ := s.Session(w.ID); !x.live() {
		t.Fatal("closed without his voice")
	}
	if tk := send(ownerTok, map[string]any{"text": "allow", "voice": true}); tk.Status != TaskDone {
		t.Fatalf("his voice did not approve: %+v", tk)
	}
	if x, _ := s.Session(w.ID); x.live() {
		t.Fatal("still open after his spoken allow")
	}
}

func waitingWorker(t *testing.T, s *Server, harness, event string) Session {
	t.Helper()
	worker, err := s.StartSession("fake", t.TempDir(), harness, luiz)
	if err != nil {
		t.Fatal(err)
	}
	// Play host relay output without launching a harness.
	dir := t.TempDir()
	s.mu.Lock()
	w, _ := s.findLocked(worker.ID)
	w.Mode, w.Harness, w.Outbox = ModeStructured, harness, dir
	worker = *w
	s.mu.Unlock()
	appendRaw(t, worker, `{"n":1,"kind":"ready","session":"th"}`,
		`{"n":2,"kind":"event","event":`+event+`}`)
	s.Pump()
	got, _ := s.Session(worker.ID)
	if got.Status != SessWaiting || got.PromptReq == "" {
		t.Fatalf("missing %s card: %s %q", harness, got.Status, got.PromptReq)
	}
	return got
}

const codexCommand = `{"id":7,"method":"item/commandExecution/requestApproval","params":{"threadId":"th","itemId":"cmd","command":"pwd"}}`

func TestVoiceWorkerPermission(t *testing.T) {
	for _, tc := range []struct{ harness, event, words, request, decision string }{
		{"codex", codexCommand, "Allow", "7", "once"},
		{"codex", `{"id":8,"method":"item/fileChange/requestApproval","params":{"threadId":"th","itemId":"edit"}}`, "Deny.", "8", "reject"},
		{"claude", `{"type":"control_request","request_id":"r-1","request":{"subtype":"can_use_tool","tool_name":"Edit","input":{"file_path":"notes.txt"},"tool_use_id":"toolu_1"}}`, "Permitido!", "r-1", "once"},
		{"opencode", `{"type":"permission.asked","data":{"sessionID":"th","id":"p1","action":"bash","resources":["pwd"]}}`, "Nego", "p1", "reject"},
	} {
		t.Run(tc.harness+"/"+tc.words, func(t *testing.T) {
			s, _, m, _ := withMain(t)
			w := waitingWorker(t, s, tc.harness, tc.event)
			task, err := s.SendConversation(m.ID, tc.words)
			got, _ := s.Session(w.ID)
			if err != nil || task.Status != TaskDone || got.Status != SessBusy || got.PromptReq != "" {
				t.Fatalf("main task %s, worker %s, err %v", task.Status, got.Status, err)
			}
			if cmds := commands(t, w); len(cmds) != 1 || cmds[0].Op != "permission" || cmds[0].Request != tc.request || cmds[0].Decision != tc.decision || cmds[0].Session != w.PromptSess {
				t.Fatalf("relay commands: %+v", cmds)
			}
		})
	}
}

func TestVoiceWorkerPermissionNeedsClearDecision(t *testing.T) {
	s, _, m, _ := withMain(t)
	w := waitingWorker(t, s, "codex", codexCommand)
	for _, words := range []string{"yes", "sim", "allow me to explain", "don't allow", "yes close them"} {
		if task, err := s.SendConversation(m.ID, words); err != nil || task.Status != TaskQueued {
			t.Fatalf("%q: task %s, err %v", words, task.Status, err)
		}
	}
	if _, _, err := s.RequestStop(w.ID, "", mainCaller); err != nil {
		t.Fatal(err)
	}
	task, err := s.SendConversation(m.ID, "Allow")
	got, _ := s.Session(w.ID)
	if err != nil || task.Status != TaskDone || got.StopAsked == nil || got.PromptReq != "7" || len(commands(t, w)) != 0 {
		t.Fatalf("ambiguous decision: %q, worker %s, err %v", task.Reply, got.Status, err)
	}
}

func TestParallelCodexApprovals(t *testing.T) {
	s, _, m, _ := withMain(t)
	w := waitingWorker(t, s, "codex", codexCommand)
	for i := 8; i <= 11; i++ {
		appendRaw(t, w, fmt.Sprintf(`{"n":%d,"kind":"event","event":{"id":%d,"method":"item/commandExecution/requestApproval","params":{"threadId":"th","itemId":"cmd%d","command":"echo %d"}}}`, i-5, i, i, i))
	}
	s.Pump()
	if _, consumed := s.voiceApproval(m.ID, "allow"); !consumed || len(commands(t, w)) != 0 {
		t.Fatal("ambiguous voice approval dispatched")
	}
	if _, err := s.Answer(w.ID, true); err == nil {
		t.Fatal("untargeted answer accepted")
	}
	// An upgraded server can reattach to a pre-fix journal while the
	// relay is blocked. No new lines will arrive to refresh its activity.
	j, err := s.Journal(w.ID)
	if err != nil {
		t.Fatal(err)
	}
	tr := j.Lock()
	st := tr.State
	st.Activity = "Waiting for you: Run echo 11"
	j.Add(native.Op{Op: "state", Session: &st})
	err = j.Flush(tr.RawOff)
	j.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	live, _ := s.findLocked(w.ID)
	live.setPermissions(nil)
	s.restoreStructuredLocked(live)
	s.mu.Unlock()
	if got := j.Snapshot(0).State.Activity; got != "Waiting for you (5)" {
		t.Fatal(got)
	}
	a := newAPICaller(t, s)
	for i, id := range []string{"9", "7", "11", "10", "8"} {
		got, _ := s.Session(w.ID)
		if got.Status != SessWaiting || len(got.Permissions) != 5-i || s.activity[w.ID] != fmt.Sprintf("Waiting for you (%d)", 5-i) {
			t.Fatalf("step %d: %s, %+v, %s", i, got.Status, got.Permissions, s.activity[w.ID])
		}
		if i == 4 {
			for _, bad := range []string{"request=", "request=%ZZ", "request=8&request=7"} {
				if code, _ := a.do(a.owner, "POST", "/sessions/"+w.ID+"/approve?"+bad, nil); code == 200 {
					t.Fatalf("invalid target accepted: %s", bad)
				}
			}
		}
		path := "/sessions/" + w.ID + "/approve?request=" + id
		if code, msg := a.do(a.owner, "POST", path, nil); code != 200 {
			t.Fatal(code, msg)
		}
		if code, _ := a.do(a.owner, "POST", path, nil); code == 200 {
			t.Fatal("stale tap approved another request")
		}
		if cmds := commands(t, w); len(cmds) != i+1 || cmds[i].Request != id || cmds[i].Decision != "once" {
			t.Fatal(cmds)
		}
		appendRaw(t, w, fmt.Sprintf(`{"n":%d,"kind":"reply","ok":true,"op":"permission","request":"%s","decision":"once"}`, i+7, id))
		s.Pump()
	}
	if got, _ := s.Session(w.ID); got.Status == SessWaiting || got.PromptReq != "" {
		t.Fatal(got.Status)
	}
}
