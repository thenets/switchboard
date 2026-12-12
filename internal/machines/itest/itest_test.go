//go:build machines

package itest

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"switchboard/internal/client"
	"switchboard/internal/machines"
	"switchboard/internal/server"
)

// The scratch server: its own port, state, config and tmux socket, inside
// the runner container. Never the live one (7317).
const (
	addr    = "127.0.0.1:7417"
	state   = "/tmp/sbstate"
	cfgHome = "/tmp/sbcfg"
	keyA    = "/itest/keys/id_ed25519"
	net     = "sb-machines-net"
)

type srv struct {
	t   *testing.T
	ver string
	cmd *exec.Cmd
	log *bytes.Buffer
}

func bin(ver string) string { return "/itest/v" + ver + "/bin/switchboard" }

func startServer(t *testing.T, ver string) *srv {
	t.Helper()
	s := &srv{t: t, ver: ver, log: &bytes.Buffer{}}
	s.cmd = exec.Command(bin(ver), "serve", "--addr", addr, "--state", state, "--tmux-socket", "sb-itest",
		"--no-sandbox", "--log", "-", "--agents", "/itest/agents")
	s.cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+cfgHome)
	s.cmd.Stdout, s.cmd.Stderr = s.log, s.log
	if err := s.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 30*time.Second, "server up", func() bool {
		c, err := apiClient()
		if err != nil {
			return false
		}
		return c.Do("GET", "/whoami", nil, nil) == nil
	})
	return s
}

func (s *srv) stop() {
	_ = s.cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan struct{})
	go func() { _ = s.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		_ = s.cmd.Process.Kill()
		<-done
	}
	s.t.Logf("server v%s log:\n%s", s.ver, s.log.String())
}

func apiClient() (*client.Client, error) {
	cred, err := client.LoadCredentials(filepath.Join(cfgHome, "switchboard", "client.json"))
	if err != nil {
		return nil, err
	}
	c, err := client.New(cred)
	if err != nil {
		return nil, err
	}
	c.HTTP.Timeout = 3 * time.Minute
	return c, nil
}

func api(t *testing.T) *client.Client {
	t.Helper()
	c, err := apiClient()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// cli runs the switchboard CLI of version ver, with stdin.
func cli(t *testing.T, ver, stdin string, args ...string) (string, error) {
	t.Helper()
	c := exec.Command(bin(ver), args...)
	c.Env = append(os.Environ(), "XDG_CONFIG_HOME="+cfgHome)
	c.Stdin = strings.NewReader(stdin)
	out, err := c.CombinedOutput()
	t.Logf("$ switchboard %s\n%s", strings.Join(args, " "), out)
	return string(out), err
}

func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// on runs a shell command on a machine container as user.
func on(t *testing.T, container, user, script string) string {
	t.Helper()
	return docker(t, "exec", "-u", user, container, "sh", "-c", script)
}

func waitFor(t *testing.T, d time.Duration, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !fn() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out (%s) waiting for %s", d, what)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func machine(t *testing.T, name string) machines.View {
	t.Helper()
	var v machines.View
	if err := api(t).Do("GET", "/machines/"+name, nil, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func session(t *testing.T, id string) server.Session {
	t.Helper()
	var s server.Session
	if err := api(t).Do("GET", "/sessions/"+id, nil, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func task(t *testing.T, id string) server.Task {
	t.Helper()
	var tk server.Task
	if err := api(t).Do("GET", "/tasks/"+id, nil, &tk); err != nil {
		t.Fatal(err)
	}
	return tk
}

func send(t *testing.T, sess, text string) server.Task {
	t.Helper()
	var tk server.Task
	if err := api(t).Do("POST", "/sessions/"+sess+"/messages", map[string]string{"text": text}, &tk); err != nil {
		t.Fatal(err)
	}
	return tk
}

func waitDone(t *testing.T, id string, d time.Duration) server.Task {
	t.Helper()
	var tk server.Task
	deadline := time.Now().Add(d)
	for {
		tk = task(t, id)
		if tk.Status == server.TaskDone {
			return tk
		}
		if tk.Status == server.TaskFailed || tk.Status == server.TaskLost || time.Now().After(deadline) {
			sess := session(t, tk.Session)
			ev := events(t)
			if len(ev) > 6000 {
				ev = ev[len(ev)-6000:]
			}
			var screen struct{ Screen string }
			_ = api(t).Do("GET", "/sessions/"+tk.Session+"/screen", nil, &screen)
			t.Fatalf("task %s not done after %s: %+v\nsession: %+v\nscreen:\n%s\nevents (tail):\n%s", id, d, tk, sess, screen.Screen, ev)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func startOn(t *testing.T, m, dir string) server.Session {
	t.Helper()
	var s server.Session
	if err := api(t).Do("POST", "/sessions", map[string]string{"agent": "fake", "dir": dir, "machine": m}, &s); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 60*time.Second, "session ready", func() bool { return session(t, s.ID).Status == server.SessIdle })
	return s
}

func events(t *testing.T) string {
	b, _ := os.ReadFile(filepath.Join(state, "events.jsonl"))
	return string(b)
}

func count(hay, needle string) int { return strings.Count(hay, needle) }

func daemons(t *testing.T, container, user, home, ver string) string {
	return on(t, container, user, home+"/.switchboard/bin/"+ver+"/sb-node daemons")
}

// TestMachines runs the scenarios in order: they build on each other the
// way a person would use the feature.
func TestMachines(t *testing.T) {
	_ = os.RemoveAll(state)
	_ = os.RemoveAll(cfgHome)
	s := startServer(t, "1")
	defer func() { s.stop() }()
	defer func() {
		if t.Failed() { // what the daemons on a said
			out, _ := exec.Command("docker", "exec", "-u", "dev", "sb-machine-a", "sh", "-c",
				"tail -n 80 ~/.switchboard/log/*; ls -la ~/.switchboard/run ~/.switchboard/bin").CombinedOutput()
			t.Logf("sb-node on a:\n%s", out)
		}
	}()

	// ---- suggestions from the SSH config ----
	out, err := cli(t, "1", "", "machines", "suggest")
	if err != nil || !strings.Contains(out, "sb-a") || !strings.Contains(out, "dev@sb-machine-a:22") || strings.Contains(out, "example") {
		t.Fatalf("suggest: %v\n%s", err, out)
	}
	var sugg []machines.Suggestion
	if err := api(t).Do("GET", "/machines/suggestions", nil, &sugg); err != nil || len(sugg) != 1 || sugg[0].IdentityFile != keyA {
		t.Fatalf("suggestions API: %+v %v", sugg, err)
	}

	// ---- add a from the CLI, b from the API ----
	out, err = cli(t, "1", "", "machines", "add", "a", "--host", "sb-machine-a", "--user", "dev", "--key", keyA, "--root", "~/work")
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := os.ReadFile(keyA + ".pub")
	for _, want := range []string{"W7 Check that this fingerprint", strings.TrimSpace(string(pub)), "~/.ssh/authorized_keys for dev on sb-machine-a", "SHA256:", "switchboard machines trust a"} {
		if !strings.Contains(out, want) {
			t.Errorf("add output lacks %q", want)
		}
	}
	if strings.Contains(out, "W11") {
		t.Error("W11 for a key made for Switchboard")
	}
	var vb machines.View
	if err := api(t).Do("POST", "/machines", machines.AddRequest{Name: "b", Host: "sb-machine-b", User: "root", Roots: []string{"/root/work"}}, &vb); err != nil {
		t.Fatal(err)
	}
	if vb.Key != "/root/.ssh/id_ed25519" || !hasWarning(vb, "W11") || vb.AuthorizedKeys != "/root/.ssh/authorized_keys" {
		t.Fatalf("b with the default key: %+v", vb)
	}

	// ---- trust: a from the CLI (y), b through the API ----
	if _, err := cli(t, "1", "n\n", "machines", "trust", "a"); err == nil {
		t.Fatal("trust went ahead on N")
	}
	out, err = cli(t, "1", "y\n", "machines", "trust", "a")
	if err != nil || !strings.Contains(out, "trusted") {
		t.Fatalf("trust a: %v", err)
	}
	if err := api(t).Do("POST", "/machines/b/trust", map[string]string{"fingerprint": "SHA256:wrong"}, nil); err == nil {
		t.Fatal("trusted a fingerprint that isn't the machine's")
	}
	if err := api(t).Do("POST", "/machines/b/trust", map[string]string{"fingerprint": vb.PendingFingerprint}, &vb); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 90*time.Second, "a and b online", func() bool {
		return machine(t, "a").State == machines.StateOnline && machine(t, "b").State == machines.StateOnline &&
			machine(t, "b").Probed != nil
	})

	// ---- what the probe found, and the warnings that should and shouldn't show ----
	va := machine(t, "a")
	if va.NodeCopies != 1 || va.NodeVersion != "itest-1" || va.OS != "linux" || !contains(va.Agents, "fake") || !va.Git {
		t.Fatalf("a after connect: %+v", va)
	}
	for _, id := range []string{"W1", "W2", "W3", "W5", "W10", "W11", "W12", "W13"} {
		if hasWarning(va, id) {
			t.Errorf("a shows %s: %+v", id, va.Warnings)
		}
	}
	vb = machine(t, "b")
	for _, id := range []string{"W1", "W2", "W11"} {
		if !hasWarning(vb, id) {
			t.Errorf("b lacks %s: %+v", id, vb.Warnings)
		}
	}
	if len(vb.Agents) != 0 {
		t.Errorf("b has agents: %v", vb.Agents)
	}
	links := map[string]string{}
	for _, h := range vb.Harnesses {
		links[h.Name] = h.Message + " " + h.Link
	}
	if links["opencode"] != "opencode isn't installed for root on b. https://opencode.ai/docs" ||
		!strings.Contains(links["claude"], "https://code.claude.com/docs/en/setup") || !strings.Contains(links["pi"], "https://github.com/earendil-works/pi") {
		t.Errorf("b's harness lines: %v", links)
	}
	out, _ = cli(t, "1", "", "machines", "ls")
	if !strings.Contains(out, "a ") || !strings.Contains(out, "!") {
		t.Errorf("ls: %s", out)
	}

	// ---- the main session's view: read-only, names/states/agents/roots ----
	mainTok := pairMain(t)
	mainC := api(t)
	mainC.Token = mainTok
	var mv []map[string]any
	if err := mainC.Do("GET", "/machines", nil, &mv); err != nil || len(mv) != 2 {
		t.Fatalf("main's machines: %v %v", mv, err)
	}
	if _, ok := mv[0]["host"]; ok {
		t.Errorf("main sees a machine's address: %v", mv[0])
	}
	if err := mainC.Do("POST", "/machines/a/check", nil, nil); err == nil || !strings.Contains(err.Error(), "forbidden") {
		t.Errorf("main changed a machine: %v", err)
	}
	var folders []map[string]any
	if err := api(t).Do("GET", "/folders?machine=a", nil, &folders); err != nil || len(folders) != 2 {
		t.Fatalf("a's folders: %v %v", folders, err)
	}

	// ---- start on a: a spoken reply arrives ----
	s1 := startOn(t, "a", "/home/dev/work/notes")
	if s1.Machine != "a" {
		t.Fatalf("session %+v", s1)
	}
	if err := api(t).Do("POST", "/sessions", map[string]string{"agent": "fake", "dir": "/home/dev", "machine": "a"}, nil); err == nil {
		t.Fatal("started in a root itself")
	}
	if err := api(t).Do("POST", "/sessions", map[string]string{"agent": "fake", "dir": "/root/work", "machine": "b"}, nil); err == nil {
		t.Fatal("started an agent b doesn't have")
	}
	if tk := waitDone(t, send(t, s1.ID, "hello").ID, 60*time.Second); tk.Reply != "done: hello" {
		t.Fatalf("reply %+v", tk)
	}

	// ---- sb-node skipped on the second connect (a restarted server) ----
	s.stop()
	s = startServer(t, "1")
	waitFor(t, 60*time.Second, "a back", func() bool { return machine(t, "a").State == machines.StateOnline })
	if va = machine(t, "a"); va.NodeCopies != 0 {
		t.Fatalf("sb-node copied again: %+v", va)
	}
	if tk := waitDone(t, send(t, s1.ID, "after restart").ID, 60*time.Second); tk.Reply != "done: after restart" {
		t.Fatalf("reply %+v", tk)
	}

	// ---- network cut during output: stale, a task waits, then exactly once ----
	slow := send(t, s1.ID, "slow")
	waitFor(t, 30*time.Second, "slow running", func() bool { return task(t, slow.ID).Status == server.TaskRunning })
	time.Sleep(2 * time.Second)
	lostBefore := count(events(t), `"text":"a: connection lost"`)
	docker(t, "network", "disconnect", net, "sb-machine-a")
	waitFor(t, 60*time.Second, "a stale", func() bool {
		return machine(t, "a").State == machines.StateReconnecting && session(t, s1.ID).Stale
	})
	waiting := send(t, s1.ID, "while away")
	waitFor(t, 20*time.Second, "waiting note", func() bool { return task(t, waiting.ID).Note == "waiting for a" })
	if st := session(t, s1.ID); !st.Stale || st.Status == server.SessExited || st.Status == server.SessLost {
		t.Fatalf("a lost machine's session: %+v", st)
	}
	time.Sleep(8 * time.Second) // the agent keeps printing while we're away
	docker(t, "network", "connect", net, "sb-machine-a")
	waitFor(t, 120*time.Second, "a back", func() bool { return machine(t, "a").State == machines.StateOnline })
	waitDone(t, slow.ID, 60*time.Second)
	if tk := waitDone(t, waiting.ID, 60*time.Second); tk.Reply != "done: while away" {
		t.Fatalf("the waiting task: %+v", tk)
	}
	log, _ := os.ReadFile(session(t, s1.ID).Log)
	for i := 1; i <= 40; i++ {
		if n := count(string(log), fmt.Sprintf("output line %d\r\n", i)); n != 1 {
			t.Fatalf("output line %d is in the log %d times", i, n)
		}
	}
	ev := events(t)
	if count(ev, `"text":"a: connection lost"`) != lostBefore+1 || count(ev, `"text":"a: back, resynced"`) < 1 {
		t.Fatalf("lost/back events: lost %d back %d", count(ev, `"text":"a: connection lost"`), count(ev, `"text":"a: back, resynced"`))
	}
	if count(ev, `"done: slow"`) != 2 { // task.done and speak, once each
		t.Fatalf("the slow reply is in the events %d times", count(ev, `"done: slow"`))
	}

	// ---- a channel cloned, merged and deleted on a ----
	var ch server.Channel
	if err := api(t).Do("POST", "/channels", map[string]string{"name": "api", "folder": "/home/dev/work/api", "agent": "fake", "machine": "a"}, &ch); err != nil {
		t.Fatal(err)
	}
	if ch.Dir != "/home/dev/work/.switchboard-channels/api-api" || ch.Branch != "sb/api" {
		t.Fatalf("channel %+v", ch)
	}
	var ct server.Task
	if err := api(t).Do("POST", "/channels/api/tasks", map[string]string{"text": "commit please"}, &ct); err != nil {
		t.Fatal(err)
	}
	waitDone(t, ct.ID, 90*time.Second)
	var merged map[string]string
	if err := api(t).Do("POST", "/channels/api/merge", nil, &merged); err != nil {
		t.Fatal(err)
	}
	if log := on(t, "sb-machine-a", "dev", "git -C ~/work/api log --oneline"); !strings.Contains(log, "fake work") {
		t.Fatalf("not merged: %s", log)
	}
	if err := api(t).Do("POST", "/channels/api/archive", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := api(t).Do("DELETE", "/channels/api", nil, nil); err != nil {
		t.Fatal(err)
	}
	if ls := on(t, "sb-machine-a", "dev", "ls ~/work/.switchboard-channels"); strings.Contains(ls, "api-api") {
		t.Fatalf("clone left: %s", ls)
	}

	// ---- a version bump: the old daemon keeps its session, the new one takes new ones ----
	s.stop()
	s = startServer(t, "2")
	waitFor(t, 90*time.Second, "a on v2", func() bool {
		v := machine(t, "a")
		return v.State == machines.StateOnline && v.NodeVersion == "itest-2"
	})
	if va = machine(t, "a"); va.NodeCopies != 1 {
		t.Fatalf("v2 sb-node not copied: %+v", va)
	}
	ds := daemons(t, "sb-machine-a", "dev", "/home/dev", "itest-2")
	if !strings.Contains(ds, `"version":"itest-1"`) || !strings.Contains(ds, `"version":"itest-2"`) {
		t.Fatalf("daemons: %s", ds)
	}
	if tk := waitDone(t, send(t, s1.ID, "old daemon").ID, 60*time.Second); tk.Reply != "done: old daemon" {
		t.Fatalf("the old daemon's session: %+v", tk)
	}
	s2 := startOn(t, "a", "/home/dev/work/api")
	meta := on(t, "sb-machine-a", "dev", "cat ~/.switchboard/sessions/"+s2.Terminal+"/meta.json")
	if !strings.Contains(meta, `"version": "itest-2"`) {
		t.Fatalf("new session not on the new daemon: %s", meta)
	}
	if err := api(t).Do("DELETE", "/sessions/"+s1.ID, nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 60*time.Second, "old daemon gone", func() bool {
		return !strings.Contains(daemons(t, "sb-machine-a", "dev", "/home/dev", "itest-2"), `"version":"itest-1"`)
	})

	// ---- the journal cap: output dropped while away, and said so ----
	cap := int64(1 << 20)
	if err := api(t).Do("POST", "/machines/a", map[string]any{"journal_cap": cap}, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 60*time.Second, "a online", func() bool { return machine(t, "a").State == machines.StateOnline })
	// The cap is the daemon's: a fresh daemon (machine restart) takes it.
	// ---- restart the machine: "ended: a restarted", the journal pulled back ----
	docker(t, "restart", "sb-machine-a")
	waitFor(t, 120*time.Second, "s2 ended by the restart", func() bool {
		return session(t, s2.ID).Status == server.SessExited
	})
	if !strings.Contains(events(t), "ended: a restarted") {
		t.Fatal("no 'ended: a restarted'")
	}
	if log, _ := os.ReadFile(session(t, s2.ID).Log); !strings.Contains(string(log), "fake agent ready") {
		t.Fatalf("s2's journal not pulled: %q", log)
	}
	waitFor(t, 60*time.Second, "a online", func() bool { return machine(t, "a").State == machines.StateOnline })
	s3 := startOn(t, "a", "/home/dev/work/api")
	flood := send(t, s3.ID, "flood")
	// Cut once the agent is at work (BUSY on its screen), not while the
	// message is being typed, so the output is made while a is away.
	waitFor(t, 30*time.Second, "flood started", func() bool {
		var scr struct{ Screen string }
		return api(t).Do("GET", "/sessions/"+s3.ID+"/screen", nil, &scr) == nil && strings.Contains(scr.Screen, "BUSY...")
	})
	docker(t, "network", "disconnect", net, "sb-machine-a")
	time.Sleep(25 * time.Second) // 3 s, then ~4 MB against a 1 MiB cap
	docker(t, "network", "connect", net, "sb-machine-a")
	if tk := waitDone(t, flood.ID, 120*time.Second); tk.Reply != "done: flood" {
		t.Fatalf("flood's reply (never dropped): %+v", tk)
	}
	if !strings.Contains(events(t), "some terminal history from a was lost while it was away") {
		t.Fatal("no 'history lost' notice")
	}

	// ---- W8: b's host key changes ----
	on(t, "sb-machine-b", "root", "rm -f /etc/ssh/ssh_host_* && ssh-keygen -q -A && kill -HUP 1")
	out, _ = cli(t, "2", "", "machines", "check", "b")
	waitFor(t, 60*time.Second, "b: host key changed", func() bool {
		v := machine(t, "b")
		return v.State == machines.StateHostKeyChanged && hasWarning(v, "W8") && v.PendingFingerprint != "" && v.PendingFingerprint != v.Fingerprint
	})
	if out, err := cli(t, "2", "y\n", "machines", "trust", "b"); err != nil || !strings.Contains(out, "identity changed") {
		t.Fatalf("trusting b's new key: %v", err)
	}
	waitFor(t, 60*time.Second, "b online", func() bool { return machine(t, "b").State == machines.StateOnline })

	// ---- remove with No: the sessions keep running there ----
	pid := strings.TrimSpace(on(t, "sb-machine-a", "dev", "pgrep -f [f]ake-agent | head -1"))
	if pid == "" {
		t.Fatal("no agent running on a")
	}
	if out, err := cli(t, "2", "n\n", "machines", "rm", "a"); err != nil || !strings.Contains(out, "left running") {
		t.Fatalf("rm a (no): %v", err)
	}
	if st := session(t, s3.ID); st.Status != server.SessExited || !st.MachineRemoved {
		t.Fatalf("s3 after remove: %+v", st)
	}
	if got := strings.TrimSpace(on(t, "sb-machine-a", "dev", "kill -0 "+pid+" && echo alive")); got != "alive" {
		t.Fatal("the agent on a was stopped by a No")
	}
	if err := api(t).Do("GET", "/machines/a", nil, nil); err == nil {
		t.Fatal("a's config is still there")
	}

	// ---- remove with Yes and Delete: the folder is gone, and the config ----
	if _, err := cli(t, "2", "", "machines", "add", "a", "--host", "sb-machine-a", "--user", "dev", "--key", keyA, "--root", "~/work"); err != nil {
		t.Fatal(err)
	}
	if _, err := cli(t, "2", "", "machines", "trust", "a", "--yes"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 60*time.Second, "a online", func() bool { return machine(t, "a").State == machines.StateOnline })
	if out, err := cli(t, "2", "y\ndelete\n", "machines", "rm", "a"); err != nil || !strings.Contains(out, "deleted") {
		t.Fatalf("rm a (yes, delete): %v", err)
	}
	if got := on(t, "sb-machine-a", "dev", "ls -a ~ ; pgrep -f [f]ake-agent || echo no-agent"); strings.Contains(got, ".switchboard") || !strings.Contains(got, "no-agent") {
		t.Fatalf("a after uninstall: %s", got)
	}
	// b: Yes and Keep: the layer goes, the logs stay.
	if _, err := cli(t, "2", "", "machines", "rm", "b", "--uninstall", "--keep-logs"); err != nil {
		t.Fatal(err)
	}
	if got := on(t, "sb-machine-b", "root", "ls ~/.switchboard"); strings.Contains(got, "bin") || strings.Contains(got, "run") {
		t.Fatalf("b after uninstall: %s", got)
	}
	var left []machines.View
	if err := api(t).Do("GET", "/machines", nil, &left); err != nil || len(left) != 0 {
		t.Fatalf("machines left: %+v %v", left, err)
	}
	kh, _ := os.ReadFile(filepath.Join(state, "machines", "known_hosts"))
	if strings.TrimSpace(string(kh)) != "" {
		t.Fatalf("pinned keys left: %s", kh)
	}
}

func hasWarning(v machines.View, id string) bool {
	for _, w := range v.Warnings {
		if w.ID == id && !w.CantTell {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// pairMain makes a main-role token, as pairing the main session does.
func pairMain(t *testing.T) string {
	t.Helper()
	var code struct{ Code string }
	if err := api(t).Do("POST", "/pair", map[string]string{"name": "main", "role": "main"}, &code); err != nil {
		t.Fatal(err)
	}
	var claimed struct{ Token string }
	if err := api(t).Do("POST", "/pair/claim", map[string]string{"code": code.Code, "name": "main"}, &claimed); err != nil {
		t.Fatal(err)
	}
	return claimed.Token
}
