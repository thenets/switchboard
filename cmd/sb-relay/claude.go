package main

// sb-relay claude: Claude Code's structured mode (docs/harnesses.md,
// docs/native-sessions.md §2.1). It runs
//
//	claude -p --input-format stream-json --output-format stream-json
//	       --verbose --include-partial-messages --permission-prompt-tool stdio …
//
// owns its stdin and stdout, copies every line Claude prints to raw.jsonl
// (the server's claude adapter folds them into items), and turns the
// server's commands (in.jsonl) into Claude's input:
//
//	prompt      a user message
//	interrupt   control_request interrupt
//	permission  control_response allow (with the tool's input) or deny
//	stop_shell  control_request stop_task (a background job)
//
// Claude doesn't echo a message it was sent or an answer it was given, so
// the relay's replies to those commands are the adapter's "it went in".
//
// Sign-in: the relay passes none. Claude Code uses whatever login it finds
// where it runs; in Switchboard's container there is none unless the
// machine provides one (docs/harnesses.md, "Sign-in").

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

// askTools are the Claude tools behind each approval action, the words
// the key file's ask uses (the same as opencode's).
var askTools = map[string][]string{
	"edit":     {"Edit", "Write", "MultiEdit", "NotebookEdit"},
	"bash":     {"Bash"},
	"webfetch": {"WebFetch", "WebSearch"},
}

// Host workers retain Claude’s local settings. With nothing to ask in a container,
// the container is the boundary (as for opencode) and Claude asks
// nothing; otherwise only the asked actions stop for Luiz's answer.
func claudeSessionArgs(session, model string, ask []string, resume bool) []string {
	flag := "--session-id"
	if resume {
		flag = "--resume"
	}
	argv := []string{"claude", "-p",
		"--input-format", "stream-json", "--output-format", "stream-json",
		"--verbose", "--include-partial-messages",
		flag, session,
		"--permission-prompt-tool", "stdio"}
	if model != "" {
		argv = append(argv, "--model", model)
	}
	if os.Getenv("SWITCHBOARD_HOST_WORKER") == "1" {
		argv = append(argv, "--allowedTools")
		for _, op := range workerCommands {
			argv = append(argv, "Bash(switchboard "+op+":*)")
		}
		if len(ask) == 0 {
			return append(argv, "--permission-mode", "acceptEdits")
		}
		var rules []string
		for _, a := range ask {
			rules = append(rules, askTools[a]...)
		}
		settings, _ := json.Marshal(map[string]any{"permissions": map[string]any{"ask": rules}})
		return append(argv, "--permission-mode", "manual", "--settings", string(settings))
	}
	argv = append(argv, "--setting-sources", "project")
	if len(ask) == 0 {
		return append(argv, "--permission-mode", "bypassPermissions")
	}
	asked := map[string]bool{}
	for _, a := range ask {
		asked[a] = true
	}
	allowed := []string{"Bash(switchboard speak:*)"}
	for _, a := range []string{"bash", "edit", "webfetch"} {
		if !asked[a] {
			allowed = append(allowed, askTools[a]...)
		}
	}
	return append(argv, "--permission-mode", "default", "--allowedTools", strings.Join(allowed, " "))
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// claudeRelay is one running claude: its stdin, and what it asked.
type claudeRelay struct {
	*relay
	in   io.Writer
	inMu sync.Mutex
	// asked: the input of each permission request, by request id (an
	// allow sends it back as updatedInput).
	asked   map[string]map[string]any
	askedMu sync.Mutex
	inited  chan map[string]any
	log     io.Writer
}

func claudeMain(args []string) {
	fs := flag.NewFlagSet("sb-relay claude", flag.ExitOnError)
	ioDir := fs.String("io", "/switchboard", "folder shared with the server")
	ask := fs.String("ask", "", "actions Claude asks about (comma-separated: edit, bash, webfetch)")
	model := fs.String("model", os.Getenv("SWITCHBOARD_CLAUDE_MODEL"), "the model (default: Claude Code's own)")
	resume := fs.String("resume", "", "existing harness session id")
	dir := fs.String("dir", "/work", "the project folder")
	_ = fs.Parse(args)

	r := &relay{session: *resume, io: *ioDir, dir: *dir}
	if err := runClaude(r, *model, splitList(*ask)); err != nil {
		r.write(map[string]any{"kind": "fatal", "error": err.Error()})
		fmt.Fprintln(os.Stderr, "sb-relay:", err)
		os.Exit(1)
	}
}

func runClaude(r *relay, model string, ask []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	defer stop()
	resume := r.session != ""
	if !resume {
		r.session = newUUID()
	}
	argv := claudeSessionArgs(r.session, model, ask, resume)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = r.dir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if os.Getenv("SWITCHBOARD_HOST_WORKER") != "1" {
		cmd.Stderr, _ = os.Create("/tmp/claude-relay.log")
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting claude: %w", err)
	}
	c := &claudeRelay{relay: r, in: stdin, asked: map[string]map[string]any{}, inited: make(chan map[string]any, 1), log: os.Stdout}
	done := make(chan error, 1)
	go func() {
		c.read(stdout)
		done <- cmd.Wait()
	}()
	if err := c.send(map[string]any{"type": "control_request", "request_id": "init-1",
		"request": map[string]any{"subtype": "initialize"}}); err != nil {
		return fmt.Errorf("starting claude: %w", err)
	}
	var info map[string]any
	select {
	case info = <-c.inited:
	case err := <-done:
		return fmt.Errorf("claude exited at start: %v (see /tmp/claude-relay.log in the container)", err)
	case <-time.After(90 * time.Second):
		return errors.New("claude did not answer within 90 s")
	}
	version, _ := info["claude_code_version"].(string)
	if version == "" {
		if out, err := exec.Command("claude", "--version").Output(); err == nil {
			version = strings.Fields(string(out) + " ")[0]
		}
	}
	r.write(map[string]any{"kind": "ready", "session": r.session, "version": version})
	fmt.Fprintf(c.log, "sb-relay: Claude Code %s, session %s, in %s\n", version, r.session, r.dir)
	fmt.Fprintln(c.log, "This terminal shows a log; the session itself is on the phone.")
	go r.commands(ctx, c.do)
	select {
	case err := <-done:
		return fmt.Errorf("claude exited: %v", err)
	case <-ctx.Done():
		return nil
	}
}

// send writes one JSON line to claude's stdin.
func (c *claudeRelay) send(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.inMu.Lock()
	defer c.inMu.Unlock()
	_, err = c.in.Write(append(data, '\n'))
	return err
}

// read copies claude's output into raw.jsonl. The replies to the relay's
// own control requests stay here: the initialize answer names the account
// and plugins, which the server has no use for.
func (c *claudeRelay) read(out io.Reader) {
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 1<<20), 32<<20)
	for sc.Scan() {
		line := sc.Bytes()
		var head struct {
			Type      string `json:"type"`
			RequestID string `json:"request_id"`
			Response  struct {
				Subtype   string         `json:"subtype"`
				RequestID string         `json:"request_id"`
				Error     string         `json:"error"`
				Response  map[string]any `json:"response"`
			} `json:"response"`
			Request struct {
				Subtype  string         `json:"subtype"`
				ToolName string         `json:"tool_name"`
				Input    map[string]any `json:"input"`
			} `json:"request"`
		}
		if json.Unmarshal(line, &head) != nil {
			fmt.Fprintln(c.log, strings.TrimSpace(string(line)))
			continue
		}
		switch head.Type {
		case "control_response":
			if head.Response.RequestID == "init-1" {
				select {
				case c.inited <- head.Response.Response:
				default:
				}
			} else if head.Response.Subtype == "error" {
				fmt.Fprintln(c.log, "claude:", head.Response.Error)
			}
			continue
		case "control_request":
			if head.Request.Subtype == "can_use_tool" {
				// An explicit ask for all Bash takes precedence over allowedTools.
				cmd, _ := head.Request.Input["command"].(string)
				if head.Request.ToolName == "Bash" && hostTool(cmd) {
					if err := c.answer(head.RequestID, map[string]any{"behavior": "allow", "updatedInput": head.Request.Input}); err == nil {
						continue
					}
				}
				c.askedMu.Lock()
				c.asked[head.RequestID] = head.Request.Input
				c.askedMu.Unlock()
				fmt.Fprintf(c.log, "? %s asks to run %s: answer on the phone\n", "Claude", head.Request.ToolName)
			}
		}
		c.write(map[string]any{"kind": "event", "event": json.RawMessage(append([]byte(nil), line...))})
		c.show(line)
	}
}

// show prints a readable line for the terminal.
func (c *claudeRelay) show(line []byte) {
	var e struct {
		Type    string `json:"type"`
		Subtype string `json:"subtype"`
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
		Message struct {
			Content []struct {
				Type  string         `json:"type"`
				Text  string         `json:"text"`
				Name  string         `json:"name"`
				Input map[string]any `json:"input"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil {
		return
	}
	switch e.Type {
	case "assistant":
		for _, b := range e.Message.Content {
			switch b.Type {
			case "text":
				fmt.Fprintln(c.log, b.Text)
			case "tool_use":
				what, _ := b.Input["command"].(string)
				if what == "" {
					what, _ = b.Input["file_path"].(string)
				}
				fmt.Fprintf(c.log, "● %s %s\n", b.Name, firstLineOf(what))
			}
		}
	case "result":
		if e.IsError {
			fmt.Fprintln(c.log, "✗ turn failed:", e.Result)
		} else {
			fmt.Fprintln(c.log, "✓ turn done")
		}
	}
}

func firstLineOf(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " …"
	}
	return s
}

// do carries out one command of in.jsonl and says how it went.
func (c *claudeRelay) do(line []byte) {
	var cmd command
	if json.Unmarshal(line, &cmd) != nil {
		return
	}
	out := map[string]any{"kind": "reply", "id": cmd.ID, "op": cmd.Op}
	var err error
	switch cmd.Op {
	case "prompt":
		err = c.send(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": cmd.Text},
			"parent_tool_use_id": nil, "session_id": ""})
		if err == nil {
			fmt.Fprintf(c.log, "› %s\n", firstLineOf(cmd.Text))
		}
	case "interrupt":
		err = c.send(map[string]any{"type": "control_request", "request_id": "sb-" + cmd.ID,
			"request": map[string]any{"subtype": "interrupt"}})
	case "permission":
		c.askedMu.Lock()
		input, ok := c.asked[cmd.Request]
		delete(c.asked, cmd.Request)
		c.askedMu.Unlock()
		if !ok {
			err = fmt.Errorf("no open request %q", cmd.Request)
			break
		}
		answer := map[string]any{"behavior": "allow", "updatedInput": input}
		decision := "once"
		if cmd.Decision == "reject" {
			answer = map[string]any{"behavior": "deny", "message": "Luiz said no to this."}
			decision = "reject"
		}
		err = c.answer(cmd.Request, answer)
		out["request"], out["decision"] = cmd.Request, decision
	case "stop_shell":
		err = c.send(map[string]any{"type": "control_request", "request_id": "sb-" + cmd.ID,
			"request": map[string]any{"subtype": "stop_task", "task_id": cmd.Shell}})
	default:
		err = fmt.Errorf("unknown command %q", cmd.Op)
	}
	out["ok"] = err == nil
	if err != nil {
		out["error"] = err.Error()
	}
	c.write(out)
}

func (c *claudeRelay) answer(id string, answer map[string]any) error {
	return c.send(map[string]any{"type": "control_response", "response": map[string]any{
		"subtype": "success", "request_id": id, "response": answer}})
}
