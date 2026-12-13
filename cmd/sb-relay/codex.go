package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// One app-server thread per session. Requests in opposite directions have
// separate ID spaces. Keep the original JSON ID for approval responses.
type codexRelay struct {
	*relay
	lock          sync.Mutex
	enc           *json.Encoder
	version, turn string
	ask           bool
	pending       map[string]command
	approvals     map[string]json.RawMessage
	ready         chan struct{}
}

func newCodexRelay(r *relay, in io.Writer) *codexRelay {
	return &codexRelay{relay: r, enc: json.NewEncoder(in), pending: make(map[string]command), approvals: make(map[string]json.RawMessage), ready: make(chan struct{})}
}

func codexMain(args []string) {
	fs := flag.NewFlagSet("sb-relay codex", flag.ExitOnError)
	folder := fs.String("io", "/switchboard", "folder shared with the server")
	resume := fs.String("resume", "", "existing harness session id")
	dir := fs.String("dir", "/work", "project folder")
	ask := fs.String("ask", "", "use Codex's untrusted policy when non-empty")
	_ = fs.Parse(args)
	r := &relay{session: *resume, io: *folder, dir: *dir}
	if err := runCodex(r, *ask != ""); err != nil {
		r.write(map[string]any{"kind": "fatal", "error": err.Error()})
		fmt.Fprintln(os.Stderr, "sb-relay:", err)
		os.Exit(1)
	}
}

func runCodex(r *relay, ask bool) error {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	defer cancel()
	cmd := exec.CommandContext(ctx, "codex", "app-server")
	cmd.Dir = r.dir
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	c := newCodexRelay(r, in)
	c.ask = ask
	if v, err := exec.CommandContext(ctx, "codex", "--version").Output(); err == nil {
		c.version = strings.TrimPrefix(strings.TrimSpace(string(v)), "codex-cli ")
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	if err := c.enc.Encode(map[string]any{"id": "init", "method": "initialize", "params": map[string]any{"clientInfo": map[string]string{"name": "switchboard", "version": "1"}}}); err != nil {
		return err
	}
	go r.commands(ctx, c.do)
	timer := time.AfterFunc(90*time.Second, cancel)
	defer timer.Stop()
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 32<<20)
	for sc.Scan() {
		if err := c.receive(sc.Bytes()); err != nil {
			return err
		}
		select {
		case <-c.ready:
			timer.Stop()
		default:
		}
	}
	if sc.Err() != nil {
		return errors.New("Codex stream read failed")
	}
	return errors.New("Codex app-server exited")
}

func (c *codexRelay) reply(cmd command, ok bool) {
	out := map[string]any{"kind": "reply", "id": cmd.ID, "op": cmd.Op, "ok": ok}
	if !ok {
		out["error"] = "Codex could not accept " + cmd.Op
	}
	if cmd.Op == "permission" {
		out["request"], out["decision"] = cmd.Request, cmd.Decision
	}
	c.write(out)
}

func (c *codexRelay) do(line []byte) {
	var cmd command
	if json.Unmarshal(line, &cmd) != nil {
		return
	}
	c.lock.Lock()
	defer c.lock.Unlock()
	params := map[string]any{"threadId": c.session}
	var method string
	switch cmd.Op {
	case "prompt":
		method = "turn/start"
		params["input"] = []any{map[string]any{"type": "text", "text": cmd.Text, "text_elements": []any{}}}
	case "interrupt":
		if c.turn == "" {
			c.reply(cmd, false)
			return
		}
		method = "turn/interrupt"
		params["turnId"] = c.turn
	case "permission":
		id, ok := c.approvals[cmd.Request]
		if !ok {
			c.reply(cmd, false)
			return
		}
		decision := "decline"
		if cmd.Decision == "once" {
			decision = "accept"
		} else {
			cmd.Decision = "reject"
		}
		err := c.enc.Encode(map[string]any{"id": id, "result": map[string]string{"decision": decision}})
		if err == nil {
			delete(c.approvals, cmd.Request)
		}
		c.reply(cmd, err == nil)
		return
	default:
		c.reply(cmd, false)
		return
	}
	id := "sb-" + cmd.ID
	if err := c.enc.Encode(map[string]any{"method": method, "id": id, "params": params}); err != nil {
		c.reply(cmd, false)
		return
	}
	c.pending[id] = cmd
}

// Only journal the thread's display events. Initialization, account
// notifications, RPC results and diagnostic output stay out of raw.jsonl.
func (c *codexRelay) receive(line []byte) error {
	var msg struct {
		ID     json.RawMessage
		Method string
		Error  *json.RawMessage
		Result struct{ Thread, Turn struct{ ID string } }
		Params struct {
			ThreadID               string
			Command                string
			AdditionalPermissions  *json.RawMessage
			NetworkApprovalContext *json.RawMessage
			Turn                   struct{ ID string }
			Item                   struct{ Type string }
		}
	}
	if json.Unmarshal(line, &msg) != nil {
		return nil
	}
	c.lock.Lock()
	defer c.lock.Unlock()
	switch msg.Method {
	case "":
		var id string
		if json.Unmarshal(msg.ID, &id) != nil {
			return nil
		}
		switch id {
		case "init":
			if msg.Error != nil {
				return errors.New("Codex initialization failed")
			}
			if err := c.enc.Encode(map[string]string{"method": "initialized"}); err != nil {
				return err
			}
			params := map[string]any{"cwd": c.dir, "approvalPolicy": "on-request", "sandbox": "workspace-write"}
			method := "thread/start"
			if c.session != "" {
				method = "thread/resume"
				params["threadId"] = c.session
			} else {
				params["ephemeral"] = false
			}
			config := map[string]any{}
			if c.ask {
				params["approvalPolicy"], params["sandbox"] = "untrusted", "read-only"
			} else {
				// ThreadStartParams.config takes Codex config keys (0.177.4).
				workspace := map[string]any{"network_access": true}
				if os.Getenv("SWITCHBOARD_HOST_WORKER") == "1" {
					// Only tool I/O, never the relay's in.jsonl or raw.jsonl.
					workspace["writable_roots"] = []string{filepath.Join(c.io, "outbox.jsonl"), filepath.Join(c.io, "replies")}
				}
				config["sandbox_workspace_write"] = workspace
			}
			if os.Getenv("SWITCHBOARD_HOST_WORKER") == "1" {
				// A login shell can put the real CLI ahead of the shim.
				config["allow_login_shell"] = false
				config["shell_environment_policy"] = map[string]any{"set": map[string]string{
					"PATH": os.Getenv("PATH"), "SWITCHBOARD_OUTBOX": filepath.Join(c.io, "outbox.jsonl")}}
			}
			if len(config) > 0 {
				params["config"] = config
			}
			return c.enc.Encode(map[string]any{"id": "start", "method": method, "params": params})
		case "start":
			if msg.Error != nil || msg.Result.Thread.ID == "" {
				if c.session != "" {
					return errors.New("Codex thread resume failed")
				}
				return errors.New("Codex thread creation failed")
			}
			c.session = msg.Result.Thread.ID
			close(c.ready)
			c.write(map[string]any{"kind": "ready", "session": c.session, "version": c.version})
			fmt.Println("Codex CLI ready. Follow the session on the phone.")
		default:
			if cmd, ok := c.pending[id]; ok {
				delete(c.pending, id)
				if cmd.Op == "prompt" && msg.Error == nil {
					c.turn = msg.Result.Turn.ID
				}
				c.reply(cmd, msg.Error == nil)
			}
		}
		return nil
	case "item/fileChange/requestApproval", "item/commandExecution/requestApproval":
		if len(msg.ID) == 0 {
			return nil
		}
		if msg.Params.ThreadID != c.session {
			return c.enc.Encode(map[string]any{"id": msg.ID, "result": map[string]string{"decision": "decline"}})
		}
		if msg.Method == "item/commandExecution/requestApproval" && msg.Params.AdditionalPermissions == nil &&
			msg.Params.NetworkApprovalContext == nil && hostTool(msg.Params.Command) {
			return c.enc.Encode(map[string]any{"id": msg.ID, "result": map[string]string{"decision": "accept"}})
		}
		// Match the JSON spelling written by relay.write (e.g. & becomes \u0026).
		key, err := json.Marshal(msg.ID)
		if err != nil {
			return err
		}
		c.approvals[string(key)] = msg.ID
		fmt.Println("Codex requests approval. Answer on the phone.")
	case "turn/started", "turn/completed", "item/agentMessage/delta", "item/plan/delta", "item/fileChange/patchUpdated":
	case "item/started", "item/completed":
		switch msg.Params.Item.Type {
		case "agentMessage", "reasoning", "plan", "commandExecution", "fileChange", "webSearch", "mcpToolCall", "dynamicToolCall", "collabAgentToolCall":
		default:
			return nil
		}
	default:
		if len(msg.ID) > 0 {
			return c.enc.Encode(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32601, "message": "unsupported request"}})
		}
		return nil
	}
	if msg.Params.ThreadID != c.session {
		return nil
	}
	switch msg.Method {
	case "turn/started":
		c.turn = msg.Params.Turn.ID
	case "turn/completed":
		clear(c.approvals)
		c.turn = ""
		fmt.Println("Codex turn ended.")
	}
	c.write(map[string]any{"kind": "event", "event": json.RawMessage(line)})
	return nil
}
