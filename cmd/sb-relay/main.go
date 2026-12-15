// sb-relay runs a coding agent's structured mode inside its container and
// relays it to the Switchboard server through two files on the session's
// /switchboard mount (docs/native-sessions.md §3.1):
//
//	raw.jsonl  relay → server: every harness event, unchanged, one per line
//	in.jsonl   server → relay: commands (prompt, interrupt, permission, …)
//
// The worker's network can't reach the server, on purpose; files are the
// only channel, as for `switchboard speak`. Because they live on the host,
// the stream outlives a server restart.
//
// Three harnesses (docs/harnesses.md):
//
//   - codex: app-server v2 over stdio (codex.go).
//
//   - opencode: `opencode serve` on the container's loopback (password
//     from the relay, never published), its HTTP API for commands and its
//     SSE stream (/api/event) for events. In the foreground, on the
//     session's terminal, it runs opencode's own TUI attached to the same
//     server and session, so "Open in opencode" shows the live session.
//
//   - claude: `claude -p` in stream-json mode on stdio (claude.go). Its
//     terminal shows a readable log of the session.
//
//     sb-relay opencode [--io /switchboard] [--port 4096] [--ask edit,bash] [--no-tui]
//     sb-relay claude [--io /switchboard] [--ask edit,bash] [--model M]
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"switchboard/internal/version"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Printf("sb-relay %s, relay proto %d\n", version.String(), version.RelayProto)
		return
	}
	if len(os.Args) >= 2 && os.Args[1] == "codex" {
		codexMain(os.Args[2:])
		return
	}
	if len(os.Args) >= 2 && os.Args[1] == "claude" {
		claudeMain(os.Args[2:])
		return
	}
	if len(os.Args) < 2 || os.Args[1] != "opencode" {
		fmt.Fprintln(os.Stderr, "usage: sb-relay opencode [--resume ID] [--io DIR] [--port N] [--ask edit,bash] [--no-tui] | sb-relay claude [--resume ID] [--io DIR] [--ask edit,bash] [--model M] | sb-relay codex [--resume ID] [--io DIR] [--ask edit,bash] | sb-relay version")
		os.Exit(2)
	}
	fs := flag.NewFlagSet("sb-relay", flag.ExitOnError)
	ioDir := fs.String("io", "/switchboard", "folder shared with the server")
	port := fs.Int("port", 4096, "opencode serve's port on the container's loopback")
	ask := fs.String("ask", "", "permissions opencode asks about (comma-separated actions: edit, bash, webfetch)")
	noTUI := fs.Bool("no-tui", false, "print a log on the terminal instead of opencode's TUI")
	resume := fs.String("resume", "", "existing harness session id")
	dir := fs.String("dir", "/work", "the project folder")
	_ = fs.Parse(os.Args[2:])

	r := &relay{session: *resume, io: *ioDir, base: fmt.Sprintf("http://127.0.0.1:%d", *port), dir: *dir}
	if err := r.run(*port, splitList(*ask), !*noTUI); err != nil {
		r.write(map[string]any{"kind": "fatal", "error": err.Error()})
		fmt.Fprintln(os.Stderr, "sb-relay:", err)
		os.Exit(1)
	}
}

type relay struct {
	io, base, dir string
	password      string
	session       string
	client        *http.Client
	mu            sync.Mutex // raw.jsonl
	n             int64
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (r *relay) run(port int, ask []string, tui bool) error {
	// Host sessions share loopback. Give each child its own port.
	if port == 0 {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return err
		}
		port = listener.Addr().(*net.TCPAddr).Port
		r.base = "http://" + listener.Addr().String()
		listener.Close()
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	r.password = hex.EncodeToString(b)
	r.client = &http.Client{Timeout: 30 * time.Second}
	// Children (serve and the TUI) read the server password from here.
	os.Setenv("OPENCODE_SERVER_PASSWORD", r.password)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	defer stop()

	serve := exec.CommandContext(ctx, "opencode", "serve", "--hostname", "127.0.0.1", "--port", fmt.Sprint(port))
	serve.Dir = r.dir
	if os.Getenv("SWITCHBOARD_HOST_WORKER") != "1" {
		logf, _ := os.Create("/tmp/opencode-serve.log")
		serve.Stdout, serve.Stderr = logf, logf
	}
	if err := serve.Start(); err != nil {
		return fmt.Errorf("starting opencode serve: %w", err)
	}
	served := make(chan error, 1)
	go func() { served <- serve.Wait() }()

	if err := r.waitUp(ctx, served); err != nil {
		return err
	}
	version := r.version()
	connected := make(chan struct{})
	go r.events(ctx, connected)
	select {
	case <-connected:
	case <-time.After(20 * time.Second):
		return errors.New("opencode's event stream did not open")
	}
	if err := r.createSession(ask); err != nil {
		return err
	}
	r.write(map[string]any{"kind": "ready", "session": r.session, "version": version})
	go r.commands(ctx, r.do)

	go func() {
		err := <-served
		r.write(map[string]any{"kind": "fatal", "error": fmt.Sprintf("opencode serve exited: %v", err)})
		fmt.Fprintln(os.Stderr, "sb-relay: opencode serve exited:", err)
		os.Exit(1)
	}()

	if !tui {
		fmt.Printf("sb-relay: opencode %s, session %s\n", version, r.session)
		<-ctx.Done()
		return nil
	}
	// The terminal: opencode's TUI on the same server and session. Closing
	// it doesn't end the session; it comes back.
	for ctx.Err() == nil {
		cmd := exec.CommandContext(ctx, "opencode", "--server", r.base, "--session", r.session)
		cmd.Dir = r.dir
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		_ = cmd.Run()
		if ctx.Err() != nil {
			break
		}
		fmt.Print("\x1b[0m\x1b[2J\x1b[H")
		fmt.Println("opencode's terminal view closed; the session goes on. Reopening…")
		time.Sleep(2 * time.Second)
	}
	return nil
}

// waitUp waits for opencode serve to answer.
func (r *relay) waitUp(ctx context.Context, served <-chan error) error {
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-served:
			return fmt.Errorf("opencode serve exited at start: %v", err)
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if code, _, err := r.call("GET", "/api/session", nil); err == nil && code == 200 {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return errors.New("opencode serve did not answer within 90 s")
}

func (r *relay) version() string {
	out, err := exec.Command("opencode", "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(string(out)), "opencode v")
}

func (r *relay) createSession(ask []string) error {
	if r.session != "" {
		code, _, err := r.call("GET", "/api/session/"+url.PathEscape(r.session)+"/message", nil)
		if err != nil || code != http.StatusOK {
			return fmt.Errorf("opening the opencode session: %v (HTTP %d)", err, code)
		}
		return nil
	}
	perms := []map[string]string{}
	askFor := func(action, resource string) {
		perms = append(perms, map[string]string{"action": action, "resource": resource, "effect": "ask"})
		// The agent TOML uses bash. OpenCode v2 calls the action shell.
		if action == "bash" {
			perms = append(perms, map[string]string{"action": "shell", "resource": resource, "effect": "ask"})
		}
	}
	if os.Getenv("SWITCHBOARD_HOST_WORKER") == "1" {
		askFor("external_directory", "*")
		for _, pattern := range []string{"rm *", "sudo *", "git reset --hard*", "git clean *", "git push *--force*", "git push -f *"} {
			askFor("bash", pattern)
		}
	}
	for _, a := range ask {
		askFor(a, "*")
	}
	// Specific rules follow the general asks, including strict mode.
	if os.Getenv("SWITCHBOARD_HOST_WORKER") == "1" {
		for _, action := range []string{"bash", "shell"} {
			for _, op := range workerCommands {
				for _, suffix := range []string{"", " *"} {
					perms = append(perms, map[string]string{"action": action, "resource": "switchboard " + op + suffix, "effect": "allow"})
				}
			}
			perms = append(perms, map[string]string{"action": action, "resource": "switchboard end_call t??????", "effect": "allow"})
		}
	}
	code, body, err := r.call("POST", "/api/session", map[string]any{
		"location": map[string]string{"directory": r.dir}, "permissions": perms})
	if err != nil || code >= 300 {
		return fmt.Errorf("creating the opencode session: %v %d %s", err, code, trim(body))
	}
	var out struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &out) != nil || out.Data.ID == "" {
		return fmt.Errorf("creating the opencode session: unexpected answer %s", trim(body))
	}
	r.session = out.Data.ID
	return nil
}

// noise: opencode's catalogue refreshes, nothing a transcript shows.
var noise = map[string]bool{
	"integration.updated": true, "provider.updated": true, "model.updated": true, "agent.updated": true,
	"command.updated": true, "skill.updated": true, "artifact.updated": true, "websearch.updated": true,
	"reference.updated": true, "plugin.updated": true, "models-dev.refreshed": true,
	"session.instructions.updated": true, "session.step.first-token": true, "session.step.streamed": true,
	"project.updated": true, "vcs.branch.updated": true, "worktree.resolved": true,
}

// events copies opencode's event stream into raw.jsonl, reconnecting.
func (r *relay) events(ctx context.Context, connected chan struct{}) {
	once := sync.Once{}
	for ctx.Err() == nil {
		req, _ := http.NewRequestWithContext(ctx, "GET", r.base+"/api/event", nil)
		req.SetBasicAuth("opencode", r.password)
		resp, err := (&http.Client{}).Do(req)
		if err != nil {
			time.Sleep(time.Second)
			continue
		}
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			line := sc.Bytes()
			if !bytes.HasPrefix(line, []byte("data: ")) {
				continue
			}
			data := bytes.TrimPrefix(line, []byte("data: "))
			var head struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(data, &head) != nil {
				continue
			}
			if head.Type == "server.connected" {
				once.Do(func() { close(connected) })
				continue
			}
			if noise[head.Type] {
				continue
			}
			r.write(map[string]any{"kind": "event", "event": json.RawMessage(append([]byte(nil), data...))})
		}
		resp.Body.Close()
		time.Sleep(500 * time.Millisecond)
	}
}

// commands reads in.jsonl (from its end at start: nothing old is replayed)
// and carries each command out with do.
func (r *relay) commands(ctx context.Context, do func([]byte)) {
	path := filepath.Join(r.io, "in.jsonl")
	var off int64
	if st, err := os.Stat(path); err == nil {
		off = st.Size()
	}
	var partial []byte
	for ctx.Err() == nil {
		f, err := os.Open(path)
		if err == nil {
			_, _ = f.Seek(off, io.SeekStart)
			data, _ := io.ReadAll(io.LimitReader(f, 4<<20))
			f.Close()
			off += int64(len(data))
			partial = append(partial, data...)
			for {
				i := bytes.IndexByte(partial, '\n')
				if i < 0 {
					break
				}
				line := partial[:i]
				partial = partial[i+1:]
				do(line)
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
}

type command struct {
	ID       string `json:"id"`
	Op       string `json:"op"`
	Text     string `json:"text"`
	Request  string `json:"request"`
	Session  string `json:"session"`
	Decision string `json:"decision"`
	Shell    string `json:"shell"`
}

func (r *relay) do(line []byte) {
	var c command
	if json.Unmarshal(line, &c) != nil {
		return
	}
	var code int
	var body []byte
	var err error
	switch c.Op {
	case "prompt":
		code, body, err = r.call("POST", "/api/session/"+r.session+"/prompt", map[string]any{"text": c.Text})
	case "interrupt":
		code, body, err = r.call("POST", "/api/session/"+r.session+"/interrupt", map[string]any{})
	case "permission":
		sid := c.Session
		if sid == "" {
			sid = r.session
		}
		code, body, err = r.call("POST", "/api/session/"+sid+"/permission/"+c.Request+"/reply",
			map[string]any{"decision": c.Decision})
	case "stop_shell":
		code, body, err = r.call("DELETE", "/api/shell/"+c.Shell, nil)
	default:
		err = fmt.Errorf("unknown command %q", c.Op)
	}
	out := map[string]any{"kind": "reply", "id": c.ID, "op": c.Op, "ok": err == nil && code < 300}
	if err != nil {
		out["error"] = err.Error()
	} else if code >= 300 {
		out["error"] = fmt.Sprintf("opencode answered %d: %s", code, trim(body))
	}
	r.write(out)
}

func (r *relay) call(method, path string, body any) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, r.base+path, rd)
	if err != nil {
		return 0, nil, err
	}
	req.SetBasicAuth("opencode", r.password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, data, nil
}

// write appends one line to raw.jsonl.
func (r *relay) write(v map[string]any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.n++
	v["n"] = r.n
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(r.io, "raw.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sb-relay: raw.jsonl:", err)
		return
	}
	_, _ = f.Write(append(data, '\n'))
	_ = f.Close()
}

func trim(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}
