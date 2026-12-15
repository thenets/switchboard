package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/auth"
	"switchboard/internal/machines"
	"switchboard/internal/native"
	"switchboard/internal/node"
)

func hGet(t *testing.T, url string, v any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET %s: %d", url, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}

func hPost(t *testing.T, url string, body, v any) {
	t.Helper()
	data, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		var e map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&e)
		t.Fatalf("POST %s: %d %v", url, resp.StatusCode, e)
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}

// harnessHub is lab with a probe: Claude Code and opencode found, Claude
// Code signed in or not, and a default harness of its own.
type harnessHub struct {
	*fakeHub
	claudeFound, claudeSignedIn bool
	def                         string
	edits                       []machines.EditRequest
}

func (h *harnessHub) view() machines.View {
	now := time.Now()
	logged := node.No
	if h.claudeSignedIn {
		logged = node.Yes
	}
	return machines.View{Name: "lab", OS: "linux", User: "dev", State: machines.StateOnline, Probed: &now, DefaultHarness: h.def,
		Harnesses: []machines.HarnessView{
			{Name: "claude", Display: "Claude Code", Found: h.claudeFound, Version: "2.1.346 (Claude Code)", LoggedIn: logged},
			{Name: "opencode", Display: "opencode", Found: true, Version: "2.5.1", LoggedIn: node.No},
		}}
}
func (h *harnessHub) Get(name string) (machines.View, error) {
	if name != "lab" {
		return machines.View{}, errors.New("no machine " + name)
	}
	return h.view(), nil
}
func (h *harnessHub) List() []machines.View { return []machines.View{h.view()} }
func (h *harnessHub) HasAgent(name, a string) error {
	if a == "opencode" || (a == "claude" && h.claudeFound) {
		return nil
	}
	return errors.New("Claude Code isn't installed for dev on lab (https://code.claude.com/docs/en/setup)")
}
func (h *harnessHub) Edit(name string, req machines.EditRequest) (machines.View, error) {
	h.edits = append(h.edits, req)
	if req.DefaultHarness != nil {
		h.def = *req.DefaultHarness
	}
	return h.view(), nil
}

// newHarnessServer runs the built-in key files in
// the fake sandbox, with lab attached.
func newHarnessServer(t *testing.T) (*Server, *harnessHub, *fakeSandbox) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	defs, err := agent.LoadAll("")
	if err != nil {
		t.Fatal(err)
	}
	sb := &relaySandbox{relay: true}
	s, err := New(Config{
		StateDir: t.TempDir(), URL: "http://x", Exe: "/opt/sb/switchboard",
		Agents: defs, Host: newFakeHost(), Sandbox: sb,
		IdleGrace: time.Millisecond, PasteDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.StopVocab)
	hub := &harnessHub{fakeHub: &fakeHub{h: newFakeHost(), online: true}, claudeFound: true, claudeSignedIn: true}
	s.cfg.Machines = hub
	return s, hub, &sb.fakeSandbox
}

// Choosing by name, in any spelling: written, spoken or misheard.
func TestHarnessChosenByName(t *testing.T) {
	s, hub, _ := newHarnessServer(t)
	for _, said := range []string{"claude", "Claude Code", "claude-code", "cloud code"} {
		sess, err := s.StartSessionOn(said, "/home/dev/work/api", "", "lab", luiz)
		if err != nil {
			t.Fatalf("%q: %v", said, err)
		}
		if sess.Agent != "claude" || sess.Machine != "lab" {
			t.Errorf("%q started %s on %s", said, sess.Agent, sess.Machine)
		}
	}
	sess, err := s.StartSessionOn("Open Code", t.TempDir(), "", "this", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Agent != "opencode" || sess.Machine != "" || sess.Mode != ModeStructured || sess.Harness != "opencode" {
		t.Errorf("opencode here: %+v", sess)
	}
	if _, err := s.StartSessionOn("vim", t.TempDir(), "", "", luiz); err == nil ||
		!strings.Contains(err.Error(), `no harness called "vim"`) || !strings.Contains(err.Error(), "Claude Code, Codex CLI and opencode") {
		t.Errorf("an unknown harness: %v", err)
	}
	_ = hub
}

// One default per machine: naming only the machine uses it.
func TestHarnessDefaultPerMachine(t *testing.T) {
	s, hub, _ := newHarnessServer(t)
	if got := s.DefaultHarnessFor(""); got != "opencode" {
		t.Fatalf("this server's default before anyone set it: %q", got)
	}
	if got := s.DefaultHarnessFor("lab"); got != "opencode" {
		t.Fatalf("lab's default before anyone set it: %q", got)
	}
	// lab: Claude Code.
	if name, err := s.SetDefaultHarness("lab", "Claude Code"); err != nil || name != "claude" {
		t.Fatalf("set lab's default: %q %v", name, err)
	}
	if len(hub.edits) != 1 || *hub.edits[0].DefaultHarness != "claude" || hub.edits[0].Host != nil {
		t.Errorf("the machine edit must carry only the default: %+v", hub.edits)
	}
	sess, err := s.StartSessionOn("", "/home/dev/work/api", "", "lab", luiz)
	if err != nil || sess.Agent != "claude" {
		t.Fatalf("lab without a harness named: %+v %v", sess, err)
	}
	// Naming one still wins over the default.
	if sess, err := s.StartSessionOn("opencode", "/home/dev/work/api", "", "lab", luiz); err != nil || sess.Agent != "opencode" {
		t.Fatalf("named over the default: %+v %v", sess, err)
	}
	// This server keeps its own default, and it is a setting.
	if sess, err := s.StartSessionOn("", t.TempDir(), "", "", luiz); err != nil || sess.Agent != "opencode" {
		t.Fatalf("this server: %+v %v", sess, err)
	}
	if _, err := s.SetDefaultHarness("this", "gemini"); err == nil {
		t.Error("an unknown default was accepted")
	}
	if _, err := s.SetSettings(Settings{DefaultHarness: "main"}); err == nil {
		t.Error("the main session can't be a default harness")
	}
	if st, err := s.SetSettings(Settings{DefaultHarness: "claude"}); err != nil || st.DefaultHarness != "claude" {
		t.Fatalf("set this server's default: %+v %v", st, err)
	}
	if got := s.DefaultHarnessFor("this"); got != "claude" {
		t.Errorf("this server's default after setting it: %q", got)
	}
	// It survives a restart (the registry).
	s2, err := New(Config{StateDir: s.cfg.StateDir, Agents: s.cfg.Agents, Host: newFakeHost(), Sandbox: s.cfg.Sandbox})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s2.StopVocab)
	if got := s2.Settings().DefaultHarness; got != "claude" {
		t.Errorf("after a restart: %q", got)
	}
}

// Not installed: a clear answer, before anything starts or anyone is asked.
func TestHarnessNotInstalled(t *testing.T) {
	s, hub, sb := newHarnessServer(t)
	sb.noImage = map[string]bool{s.cfg.Agents["opencode"].Container.Image: true}
	_, err := s.StartSessionOn("opencode", t.TempDir(), "", "", luiz)
	if err == nil || !strings.Contains(err.Error(), "isn't built") {
		t.Fatalf("opencode without its image: %v", err)
	}
	here, _ := s.HarnessesOn("")
	oc := findHarness(here, "opencode")
	if oc.Installed || oc.Ready || !strings.Contains(oc.Message, "opencode isn't installed on this server") {
		t.Errorf("opencode's state: %+v", oc)
	}

	hub.claudeFound = false
	_, err = s.StartSessionOn("claude", "/home/dev/work/api", "", "lab", luiz)
	if err == nil || !strings.Contains(err.Error(), "Claude Code isn't installed for dev on lab") {
		t.Fatalf("claude missing on lab: %v", err)
	}
	lab, _ := s.HarnessesOn("lab")
	if c := findHarness(lab, "claude"); c.Installed || c.Ready || c.Link == "" ||
		c.Message != "Claude Code isn't installed for dev on lab." {
		t.Errorf("claude's state on lab: %+v", c)
	}
	if len(s.Sessions()) != 0 {
		t.Error("a refused start left a session behind")
	}
}

// Installed but not signed in: not ready, with the reason; opencode, which
// needs no login, stays ready.
func TestHarnessNotSignedIn(t *testing.T) {
	s, hub, _ := newHarnessServer(t)
	hub.claudeSignedIn = false
	_, err := s.StartSessionOn("Claude Code", "/home/dev/work/api", "", "lab", luiz)
	if err == nil || !strings.Contains(err.Error(), "Claude Code is installed on lab but not signed in for dev") {
		t.Fatalf("claude not signed in on lab: %v", err)
	}
	lab, _ := s.HarnessesOn("lab")
	if c := findHarness(lab, "claude"); !c.Installed || c.Ready || c.SignedIn != "no" {
		t.Errorf("claude on lab: %+v", c)
	}
	if o := findHarness(lab, "opencode"); !o.Ready || o.SignedIn != SignedNotNeeded {
		t.Errorf("opencode on lab (free models, no login needed): %+v", o)
	}

	// This server: Claude Code runs in a container, and with no API key
	// file on this server it isn't signed in.
	_, err = s.StartSessionOn("claude", t.TempDir(), "", "", luiz)
	if err == nil || !strings.Contains(err.Error(), "Claude Code isn't signed in on this server") {
		t.Fatalf("claude here: %v", err)
	}
	here, _ := s.HarnessesOn("")
	_, claudeTag, _ := strings.Cut(s.cfg.Agents["claude"].Container.Image, ":")
	if c := findHarness(here, "claude"); !c.Installed || c.Ready || c.SignedIn != "no" || c.Version != claudeTag {
		t.Errorf("claude here: %+v", c)
	}
	// The main session asking gets the same answer, and Luiz no card.
	main := auth.Caller{Role: auth.Main, Name: "main"}
	if _, err := s.StartSessionOn("claude", "/home/dev/work/api", "", "lab", main); err == nil {
		t.Error("the main session's start of a harness that isn't signed in was accepted")
	}
	for _, sess := range s.Sessions() {
		t.Errorf("left a session: %+v", sess)
	}
}

// Claude Code on this server signs in with an API key file on the host
// (docs/harnesses.md §4, option D): [container] api_key_file, relative to
// the config dir. Present and not empty: signed in, and mounted read-only
// at /run/anthropic/api-key (symlinks resolved). Absent or empty: not
// signed in, and the refusal names the file to create.
func TestHarnessAPIKeyFile(t *testing.T) {
	s, _, sb := newHarnessServer(t)
	cfg := t.TempDir()
	s.cfg.ConfigDir = cfg
	keyPath := filepath.Join(cfg, "claude-api-key")
	if got := s.cfg.Agents["claude"].Container.APIKeyFile; got != "claude-api-key" {
		t.Fatalf("claude's api_key_file %q", got)
	}

	refused := func(why string) {
		t.Helper()
		_, err := s.StartSessionOn("claude", t.TempDir(), "", "", luiz)
		if err == nil || !strings.Contains(err.Error(), "Claude Code isn't signed in on this server") ||
			!strings.Contains(err.Error(), keyPath) {
			t.Fatalf("%s: start %v", why, err)
		}
		here, _ := s.HarnessesOn("")
		if c := findHarness(here, "claude"); c.Ready || c.SignedIn != SignedNo || !strings.Contains(c.Message, keyPath) {
			t.Fatalf("%s: %+v", why, c)
		}
	}
	refused("no key file")
	if err := os.WriteFile(keyPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	refused("an empty key file")
	os.Remove(keyPath)

	// A symlink to the real file: the mount is the file itself.
	real := filepath.Join(t.TempDir(), "real-key")
	if err := os.WriteFile(real, []byte("sk-ant-fake-for-tests\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, keyPath); err != nil {
		t.Fatal(err)
	}
	here, _ := s.HarnessesOn("")
	if c := findHarness(here, "claude"); !c.Ready || c.SignedIn != SignedYes || c.Message != "" {
		t.Fatalf("with the key file: %+v", c)
	}
	if _, err := s.StartSessionOn("claude", t.TempDir(), "", "", luiz); err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(real)
	var mounted bool
	for _, m := range sb.last.Mounts {
		if m.Container == "/run/anthropic/api-key" {
			if m.Host != want || !m.ReadOnly {
				t.Fatalf("key mount %+v, want %s read-only", m, want)
			}
			mounted = true
		}
	}
	if !mounted {
		t.Fatalf("no key mount: %+v", sb.last.Mounts)
	}
	for k, v := range sb.last.Env {
		if strings.Contains(v, "sk-ant") || strings.Contains(k, "ANTHROPIC") {
			t.Fatalf("key in the container's environment: %s", k)
		}
	}
	for _, a := range sb.last.Cmd {
		if strings.Contains(a, "sk-ant") {
			t.Fatal("key in argv")
		}
	}

	// opencode has no api_key_file: nothing mounted.
	if _, err := s.StartSessionOn("opencode", t.TempDir(), "", "", luiz); err != nil {
		t.Fatal(err)
	}
	for _, m := range sb.last.Mounts {
		if m.Container == "/run/anthropic/api-key" {
			t.Fatalf("opencode got the key: %+v", m)
		}
	}

	// An absolute api_key_file is used as it is.
	def := *s.cfg.Agents["claude"]
	c := *def.Container
	c.APIKeyFile = real
	def.Container = &c
	s.cfg.Agents["claude"] = &def
	os.Remove(keyPath)
	if c := findHarness(func() MachineHarnesses { h, _ := s.HarnessesOn(""); return h }(), "claude"); !c.Ready {
		t.Fatalf("absolute key file: %+v", c)
	}
}

// GET /harnesses: every machine, its default, each harness's state; the
// main role reads it too. POST /machines/{name}/default-harness is Luiz's.
func TestHarnessesAPI(t *testing.T) {
	s, _, _ := newHarnessServer(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	var list []MachineHarnesses
	hGet(t, srv.URL+"/harnesses", &list)
	if len(list) != 2 || list[0].Name != "this" || list[0].Machine != "" || list[1].Name != "lab" {
		t.Fatalf("machines: %+v", list)
	}
	if list[0].Default != "opencode" || !findHarness(list[0], "opencode").Default {
		t.Errorf("this server's default: %+v", list[0])
	}
	if c := findHarness(list[1], "claude"); !c.Ready || c.Display != "Claude Code" || c.SignedIn != "yes" {
		t.Errorf("claude on lab: %+v", c)
	}
	var out map[string]string
	hPost(t, srv.URL+"/machines/lab/default-harness", map[string]string{"harness": "claude code"}, &out)
	if out["default"] != "claude" {
		t.Errorf("set default: %v", out)
	}
	var one MachineHarnesses
	hGet(t, srv.URL+"/harnesses?machine=lab", &one)
	if one.Default != "claude" || !findHarness(one, "claude").Default {
		t.Errorf("lab after: %+v", one)
	}
	// A session named by harness through the API.
	var sess Session
	hPost(t, srv.URL+"/sessions", map[string]string{"harness": "Claude Code", "dir": "/home/dev/work/api", "machine": "lab"}, &sess)
	if sess.Agent != "claude" {
		t.Errorf("POST /sessions with harness: %+v", sess)
	}
}

func findHarness(m MachineHarnesses, name string) HarnessState {
	for _, h := range m.Harnesses {
		if h.Name == name {
			return h
		}
	}
	return HarnessState{}
}

// A structured Claude Code session (a signed-in machine of the future, or
// a key file that runs it here): it runs the relay's claude mode, and its
// stream goes through the claude adapter into the same items, statuses and
// task ends as opencode's.
func TestStructuredClaudeRoundTrip(t *testing.T) {
	s, _, sb := newHarnessServer(t)
	// This server's claude, as if it were signed in: a key file of Luiz's
	// own that says so (sign_in = not_needed), the same image and relay.
	def := *s.cfg.Agents["claude"]
	def.SignIn = agent.SignInNotNeeded
	s.cfg.Agents["claude"] = &def
	sess, err := s.StartSessionOn("claude", t.TempDir(), "", "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Mode != ModeStructured || sess.Harness != "claude" {
		t.Fatalf("mode %s harness %s (%s)", sess.Mode, sess.Harness, sess.ModeNote)
	}
	if got := strings.Join(sb.last.Cmd, " "); got != "sb-relay claude" {
		t.Errorf("container command %q", got)
	}
	appendRaw(t, sess, `{"n":1,"kind":"ready","session":"s-1","version":"2.1.346"}`)
	s.Pump()
	task, err := s.Send(sess.ID, "change beta to BETA")
	if err != nil {
		t.Fatal(err)
	}
	s.Tick()
	cmds := readCommands(t, sess)
	if len(cmds) != 1 || cmds[0].Op != "prompt" || cmds[0].ID != task.ID {
		t.Fatalf("commands %+v", cmds)
	}
	appendRaw(t, sess,
		`{"n":2,"kind":"reply","id":"`+task.ID+`","op":"prompt","ok":true}`,
		`{"n":3,"kind":"event","event":{"type":"control_request","request_id":"r-1","request":{"subtype":"can_use_tool","tool_name":"Edit","input":{"file_path":"/work/notes.txt","old_string":"beta","new_string":"BETA"},"tool_use_id":"toolu_1"}}}`)
	s.Pump()
	got, _ := s.Session(sess.ID)
	if got.Status != SessWaiting || got.Prompt != "edit" || !strings.Contains(got.PromptTxt, "+BETA") {
		t.Fatalf("waiting on the edit: %s %q %q", got.Status, got.Prompt, got.PromptTxt)
	}
	if _, err := s.Answer(sess.ID, true); err != nil {
		t.Fatal(err)
	}
	cmds = readCommands(t, sess)
	if last := cmds[len(cmds)-1]; last.Op != "permission" || last.Request != "r-1" || last.Decision != "once" {
		t.Errorf("approval command %+v", last)
	}
	appendRaw(t, sess,
		`{"n":4,"kind":"reply","id":"c","op":"permission","ok":true,"request":"r-1","decision":"once"}`,
		`{"n":5,"kind":"event","event":{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"Changed beta to BETA."}]},"parent_tool_use_id":null}}`,
		`{"n":6,"kind":"event","event":{"type":"result","subtype":"success","is_error":false,"result":"Changed beta to BETA.","uuid":"u-1"}}`)
	s.Pump()
	tk, _ := s.Task(task.ID)
	if tk.Status != TaskDone || tk.Reply != "Changed beta to BETA." {
		t.Errorf("task after the turn: %+v", tk)
	}
	j, _ := s.Journal(sess.ID)
	snap := j.Snapshot(0)
	var user native.Item
	for _, it := range snap.Items {
		if it.Type() == "user_message" {
			user = it
		}
	}
	if user == nil || user.Str("text") != "change beta to BETA" || user.Str("origin") != "luiz" {
		t.Errorf("the message as shown: %v", user)
	}
}

func readCommands(t *testing.T, sess Session) []struct{ ID, Op, Text, Request, Decision string } {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(sess.Outbox, "in.jsonl"))
	var out []struct{ ID, Op, Text, Request, Decision string }
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if l == "" {
			continue
		}
		var c struct{ ID, Op, Text, Request, Decision string }
		if err := json.Unmarshal([]byte(l), &c); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

func TestCodexDefaultAndApproval(t *testing.T) {
	s, _, sb := newHarnessServer(t)
	home := os.Getenv("HOME")
	s.cfg.ConfigDir = filepath.Join(home, ".config", "switchboard")
	dir := filepath.Join(s.cfg.ConfigDir, "codex")
	state := func() HarnessState { m, _ := s.HarnessesOn(""); return findHarness(m, "codex") }
	const login = "mkdir -m 700 -p ~/.config/switchboard/codex && CODEX_HOME=~/.config/switchboard/codex codex login --device-auth"
	if h := state(); !h.Installed || h.SignedIn != SignedNo || h.Ready || !strings.Contains(h.Message, login) {
		t.Fatalf("missing login %+v", h)
	}
	authPath := filepath.Join(dir, "auth.json")
	if err := os.MkdirAll(authPath, 0700); err != nil {
		t.Fatal(err)
	}
	if h := state(); h.SignedIn != SignedNo || h.Ready {
		t.Fatalf("directory counted as login %+v", h)
	}
	if err := os.Remove(authPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, nil, 0000); err != nil {
		t.Fatal(err)
	}
	if h := state(); !h.Ready || h.SignedIn != SignedYes {
		t.Fatalf("ready %+v", h)
	}
	if _, err := s.SetDefaultHarness("this", "codex"); err != nil {
		t.Fatal(err)
	}
	sess, err := s.StartSessionOn("", t.TempDir(), "", "this", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Harness != "codex" || sess.Mode != ModeStructured || strings.Join(sb.last.Cmd, " ") != "sb-relay codex" {
		t.Fatalf("start %s %v", sess.Harness, sb.last.Cmd)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(sb.last.Mounts) != 1 || sb.last.Mounts[0].Host != real || sb.last.Mounts[0].ReadOnly || sb.last.Mounts[0].Container != "/home/node/.codex" {
		t.Fatalf("mounts %+v", sb.last.Mounts)
	}
	appendRaw(t, sess, `{"n":1,"kind":"ready","session":"th","version":"0.177.4"}`)
	s.Pump()
	task, err := s.Send(sess.ID, "edit")
	if err != nil {
		t.Fatal(err)
	}
	s.Tick()
	appendRaw(t, sess, `{"n":2,"kind":"reply","op":"prompt","id":"`+task.ID+`","ok":true}`,
		`{"n":3,"kind":"event","event":{"method":"item/started","params":{"threadId":"th","item":{"type":"fileChange","id":"f","changes":[{"path":"/work/a","kind":{"type":"update"},"diff":"-old\n+new"}]}}}}`,
		`{"n":4,"kind":"event","event":{"id":7,"method":"item/fileChange/requestApproval","params":{"threadId":"th","itemId":"f"}}}`)
	s.Pump()
	if got, _ := s.Session(sess.ID); got.Status != SessWaiting || got.Prompt != "edit" || !strings.Contains(got.PromptTxt, "+new") {
		t.Fatalf("approval %s %q", got.Status, got.PromptTxt)
	}
	if _, err := s.Answer(sess.ID, true); err != nil {
		t.Fatal(err)
	}
	appendRaw(t, sess, `{"n":5,"kind":"reply","op":"permission","ok":true,"request":"7","decision":"once"}`,
		`{"n":6,"kind":"event","event":{"method":"item/completed","params":{"threadId":"th","item":{"type":"agentMessage","id":"m","text":"Edited."}}}}`,
		`{"n":7,"kind":"event","event":{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"t","status":"completed"}}}}`)
	s.Pump()
	if tk, _ := s.Task(task.ID); tk.Status != TaskDone || tk.Reply != "Edited." {
		t.Fatalf("task %+v", tk)
	}
}

func TestCodexCustomHomeRefresh(t *testing.T) {
	s, _, sb := newHarnessServer(t)
	s.cfg.ConfigDir = t.TempDir()
	keys := t.TempDir()
	key := "name='codex'\ncommand=['codex']\nsign_in='harness'\n[container]\nimage='test'\ncodex_home='worker login'\n"
	if err := os.WriteFile(filepath.Join(keys, "codex.toml"), []byte(key), 0600); err != nil {
		t.Fatal(err)
	}
	defs, err := agent.LoadAll(keys)
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Agents = defs
	dir := filepath.Join(s.cfg.ConfigDir, "worker login")
	if h := s.localHarness("codex"); !strings.Contains(h.Message, dir) {
		t.Fatalf("custom login %+v", h)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		tmp := filepath.Join(dir, "replacement")
		if err := os.WriteFile(tmp, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, filepath.Join(dir, "auth.json")); err != nil {
			t.Fatal(err)
		}
		if _, err := s.StartSessionOn("codex", t.TempDir(), "", "this", luiz); err != nil {
			t.Fatal(err)
		}
		if len(sb.last.Mounts) != 1 || sb.last.Mounts[0].Host != real || sb.last.Mounts[0].ReadOnly {
			t.Fatalf("mounts %+v", sb.last.Mounts)
		}
	}
}

func TestHarnessPreview(t *testing.T) {
	s, hub, _ := newHarnessServer(t)
	a := newAPICaller(t, s)
	hub.def = "codex"
	s.cfg.Agents["codex"].Command = []string{"codex", "--model", "gpt-test"}
	s.reg.Channels = []*Channel{{ID: "c1", Agent: "claude", Machine: "lab"}, {ID: "c2", Agent: "opencode"}}
	for _, tok := range []string{a.main, a.agent} {
		if code, _ := a.do(tok, "GET", "/harness-preview", nil); code != 403 {
			t.Errorf("non-owner got %d", code)
		}
	}
	check := func(path, name, display, model, worker string) {
		t.Helper()
		code, body := a.do(a.owner, "GET", "/harness-preview"+path, nil)
		var p struct{ Default, Worker map[string]string }
		if code != 200 || json.Unmarshal([]byte(body), &p) != nil {
			t.Fatalf("preview status %d", code)
		}
		_, hasModel := p.Default["model"]
		if p.Default["name"] != name || p.Default["display"] != display || p.Default["model"] != model || hasModel != (model != "") || p.Worker["name"] != worker {
			t.Errorf("preview %+v", p)
		}
		if path == "" && (p.Worker["display"] != "Claude Agent SDK" || p.Worker["model"] != "claude-sonnet-5-5") {
			t.Errorf("main %+v", p.Worker)
		}
	}
	for _, path := range []string{"/harnesses", "/harnesses?machine=lab"} {
		for _, tok := range []string{a.owner, a.main} {
			code, body := a.do(tok, "GET", path, nil)
			if code != 200 || strings.Contains(body, `"model":"gpt-test"`) != (tok == a.owner) {
				t.Errorf("wrong model visibility on %s, status %d", path, code)
			}
		}
	}
	check("", "opencode", "opencode", "", "main")
	check("?channel=c1", "codex", "Codex CLI", "gpt-test", "claude")
	if _, err := s.SetDefaultHarness("", "codex"); err != nil {
		t.Fatal(err)
	}
	check("?channel=c2", "codex", "Codex CLI", "", "opencode")
	hub.def = "claude"
	check("?channel=c1", "claude", "Claude Code", "", "claude")
}
