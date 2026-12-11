// Command switchboard is both the server and a thin CLI client of its API.
//
//	switchboard serve                 run the server
//	switchboard start claude --dir .  start an agent session
//	switchboard send <session> "..." send a message and wait for the reply
//	switchboard speak "..."           (run by the agent) reply to Luiz
//
// Run `switchboard help` for everything.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/client"
	"switchboard/internal/host"
	"switchboard/internal/server"
)

const defaultAddr = "127.0.0.1:7317"

const usage = `switchboard: run coding-agent sessions and talk to them.

Server:
  serve [--addr HOST:PORT]... [--lan] [--state DIR]
                                           run the server (sessions outlive it);
                                           --lan also listens on this machine's
                                           LAN/Tailscale addresses. Private
                                           addresses only, and no auth yet.

Sessions:
  agents                                   list known agents (key files)
  start AGENT [--dir DIR] [--name NAME] [--no-wait]
                                           start a session; waits until it is ready
                                           or a prompt needs an answer
  ls                                       list sessions
  show SESSION                             one session, with any pending prompt
  screen SESSION                           print what its terminal shows now
  attach SESSION                           take over its terminal (tmux; detach: C-b d)
  approve SESSION | deny SESSION           answer the prompt it waits on
  interrupt SESSION                        send the agent's interrupt key
  stop SESSION                             kill the session

Work:
  send SESSION TEXT... [--no-wait] [--timeout DUR]
                                           send a message, print the spoken reply
  tasks [SESSION]                          list tasks
  task TASK                                one task
  events [SESSION]                         follow events as JSON lines

Agent side:
  speak TEXT...                            reply to the current message
                                           (uses $SWITCHBOARD_SESSION)

SESSION is a session id or name. The server address comes from
$SWITCHBOARD_URL (default http://` + defaultAddr + `).
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "serve":
		err = serve(args)
	case "agents":
		err = cmdAgents()
	case "start":
		err = cmdStart(args)
	case "ls", "list":
		err = cmdList()
	case "show":
		err = cmdShow(args)
	case "screen":
		err = cmdScreen(args)
	case "attach":
		err = cmdAttach(args)
	case "approve", "deny":
		err = cmdAnswer(cmd, args)
	case "interrupt":
		err = cmdSimple(args, "POST", "/interrupt", "interrupted")
	case "stop":
		err = cmdSimple(args, "DELETE", "", "stopped")
	case "send":
		err = cmdSend(args)
	case "tasks":
		err = cmdTasks(args)
	case "task":
		err = cmdTask(args)
	case "events":
		err = cmdEvents(args)
	case "speak":
		err = cmdSpeak(args)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "switchboard:", err)
		os.Exit(1)
	}
}

// ---- server ----

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	var addrs []string
	fs.Func("addr", "listen address, repeatable; private IPs only (default "+defaultAddr+")", func(v string) error {
		addrs = append(addrs, v)
		return nil
	})
	lan := fs.Bool("lan", false, "also listen on this machine's private LAN/Tailscale addresses (same port)")
	state := fs.String("state", defaultStateDir(), "state directory")
	agentsDir := fs.String("agents", filepath.Join(configDir(), "agents"), "extra agent key files")
	socket := fs.String("tmux-socket", "switchboard", "tmux socket name holding the sessions")
	allowHost := fs.Bool("allow-host-agents", false, "also run agents without a container (e.g. claude) directly on this Mac")
	_ = fs.Parse(args)

	if len(addrs) == 0 {
		addrs = []string{defaultAddr}
	}
	if *lan {
		_, port, err := net.SplitHostPort(addrs[0])
		if err != nil {
			return err
		}
		for _, ip := range server.LANAddrs() {
			addrs = append(addrs, net.JoinHostPort(ip, port))
		}
	}
	local := "" // the address agents on this machine use
	var remote []string
	for _, a := range addrs {
		if err := server.CheckListenAddr(a); err != nil {
			return err
		}
		host, _, _ := net.SplitHostPort(a)
		if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
			if local == "" {
				local = a
			}
		} else {
			remote = append(remote, "http://"+a)
		}
	}
	if local == "" {
		return fmt.Errorf("listen on a loopback address too (e.g. --addr %s): the agents reach the server there", defaultAddr)
	}

	defs, err := agent.LoadAll(*agentsDir)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	sandbox := host.DefaultSandbox()
	if err := sandbox.Prepare(); err != nil {
		// Not fatal: container sessions retry it and refuse to start without it.
		fmt.Fprintln(os.Stderr, "switchboard: warning:", err)
	} else {
		fmt.Fprintf(os.Stderr, "switchboard: sandbox ready (docker network %s, LAN and Mac firewalled off)\n", sandbox.Network)
	}
	srv, err := server.New(server.Config{
		StateDir:  *state,
		URL:       "http://" + local,
		Exe:       exe,
		Agents:    defs,
		Host:      host.Tmux{Socket: *socket},
		Sandbox:   sandbox,
		AllowHost: *allowHost,
	})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go srv.Run(ctx)

	handler := srv.Handler()
	errs := make(chan error, len(addrs))
	var servers []*http.Server
	for _, a := range addrs {
		ln, err := net.Listen("tcp", a)
		if err != nil {
			return err
		}
		hs := &http.Server{Handler: handler}
		servers = append(servers, hs)
		go func() { errs <- hs.Serve(ln) }()
		fmt.Fprintf(os.Stderr, "switchboard: listening on http://%s\n", a)
	}
	fmt.Fprintf(os.Stderr, "switchboard: state %s, agents: %s\n", *state, strings.Join(agent.Names(defs), ", "))
	fmt.Fprintln(os.Stderr, "switchboard: sessions keep running when the server stops")
	if len(remote) > 0 {
		fmt.Fprintln(os.Stderr, "switchboard: no authentication: anyone on these networks can drive the sessions")
	}
	select {
	case <-ctx.Done():
	case err := <-errs:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, hs := range servers {
		_ = hs.Shutdown(sctx)
	}
	return nil
}

func defaultStateDir() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "switchboard")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "switchboard")
}

func configDir() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "switchboard")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "switchboard")
}

// ---- client commands ----

func api() *client.Client {
	base := os.Getenv("SWITCHBOARD_URL")
	if base == "" {
		base = "http://" + defaultAddr
	}
	return client.New(base)
}

// parse splits flags from positional args wherever they appear.
func parse(fs *flag.FlagSet, args []string) []string {
	var pos []string
	for {
		_ = fs.Parse(args)
		rest := fs.Args()
		if n := len(args) - len(rest); n > 0 && args[n-1] == "--" {
			return append(pos, rest...) // everything after -- is literal
		}
		args = rest
		if len(args) == 0 {
			return pos
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func need(pos []string, n int, what string) error {
	if len(pos) < n {
		return fmt.Errorf("usage: switchboard %s", what)
	}
	return nil
}

func cmdAgents() error {
	var out []struct {
		Name    string
		Command []string
		Image   string
	}
	if err := api().Do("GET", "/agents", nil, &out); err != nil {
		return err
	}
	for _, a := range out {
		where := "on this Mac (needs serve --allow-host-agents)"
		if a.Image != "" {
			where = "in container " + a.Image
		}
		fmt.Printf("%-10s %s  [%s]\n", a.Name, strings.Join(a.Command, " "), where)
	}
	return nil
}

func cmdStart(args []string) error {
	fs := flag.NewFlagSet("start", flag.ExitOnError)
	dir := fs.String("dir", ".", "working directory")
	name := fs.String("name", "", "optional name to address the session by")
	noWait := fs.Bool("no-wait", false, "return right away")
	pos := parse(fs, args)
	if err := need(pos, 1, "start AGENT [--dir DIR] [--name NAME]"); err != nil {
		return err
	}
	abs, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	var s server.Session
	c := api()
	if err := c.Do("POST", "/sessions", map[string]string{"agent": pos[0], "dir": abs, "name": *name}, &s); err != nil {
		return err
	}
	fmt.Printf("started %s (%s in %s)\n", s.ID, s.Agent, s.Dir)
	if *noWait {
		return nil
	}
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		if err := c.Do("GET", "/sessions/"+s.ID, nil, &s); err != nil {
			return err
		}
		switch s.Status {
		case server.SessIdle:
			fmt.Println("ready")
			return nil
		case server.SessWaiting:
			printPrompt(s)
			return nil
		case server.SessExited, server.SessLost:
			return fmt.Errorf("session %s %s before it was ready", s.ID, s.Status)
		}
	}
	return fmt.Errorf("session %s not ready after 60s (status %s); try: switchboard screen %s", s.ID, s.Status, s.ID)
}

func printPrompt(s server.Session) {
	fmt.Printf("waiting on you: %s prompt\n%s\n", s.Prompt, indent(s.PromptTxt))
	fmt.Printf("answer with: switchboard approve %s | switchboard deny %s\n", s.ID, s.ID)
}

func cmdList() error {
	var ss []server.Session
	if err := api().Do("GET", "/sessions", nil, &ss); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tAGENT\tSTATUS\tDIR")
	for _, s := range ss {
		st := s.Status
		if s.Prompt != "" {
			st += " (" + s.Prompt + ")"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", s.ID, dash(s.Name), s.Agent, st, s.Dir)
	}
	return tw.Flush()
}

func cmdShow(args []string) error {
	if err := need(args, 1, "show SESSION"); err != nil {
		return err
	}
	var s server.Session
	if err := api().Do("GET", "/sessions/"+args[0], nil, &s); err != nil {
		return err
	}
	fmt.Printf("%s  %s  %s\ndir: %s\nlog: %s\n", s.ID, s.Agent, s.Status, s.Dir, s.Log)
	if s.Status == server.SessWaiting {
		printPrompt(s)
	}
	return nil
}

func cmdScreen(args []string) error {
	if err := need(args, 1, "screen SESSION"); err != nil {
		return err
	}
	var out struct{ Screen string }
	if err := api().Do("GET", "/sessions/"+args[0]+"/screen", nil, &out); err != nil {
		return err
	}
	fmt.Print(strings.TrimRight(out.Screen, "\n") + "\n")
	return nil
}

func cmdAttach(args []string) error {
	if err := need(args, 1, "attach SESSION"); err != nil {
		return err
	}
	var out struct{ Command []string }
	if err := api().Do("GET", "/sessions/"+args[0]+"/attach", nil, &out); err != nil {
		return err
	}
	bin, err := exec.LookPath(out.Command[0])
	if err != nil {
		return err
	}
	return syscall.Exec(bin, out.Command, os.Environ())
}

func cmdAnswer(verb string, args []string) error {
	if err := need(args, 1, verb+" SESSION"); err != nil {
		return err
	}
	var out struct{ Prompt string }
	if err := api().Do("POST", "/sessions/"+args[0]+"/"+verb, nil, &out); err != nil {
		return err
	}
	fmt.Printf("%s: %s prompt\n", verb, out.Prompt)
	return nil
}

func cmdSimple(args []string, method, suffix, done string) error {
	if err := need(args, 1, "<command> SESSION"); err != nil {
		return err
	}
	if err := api().Do(method, "/sessions/"+args[0]+suffix, nil, nil); err != nil {
		return err
	}
	fmt.Println(done)
	return nil
}

func cmdSend(args []string) error {
	fs := flag.NewFlagSet("send", flag.ExitOnError)
	noWait := fs.Bool("no-wait", false, "queue and return the task id")
	timeout := fs.Duration("timeout", 30*time.Minute, "how long to wait for the reply")
	pos := parse(fs, args)
	if err := need(pos, 2, "send SESSION TEXT..."); err != nil {
		return err
	}
	c := api()
	var t server.Task
	if err := c.Do("POST", "/sessions/"+pos[0]+"/messages", map[string]string{"text": strings.Join(pos[1:], " ")}, &t); err != nil {
		return err
	}
	if *noWait {
		fmt.Println(t.ID)
		return nil
	}
	fmt.Fprintf(os.Stderr, "task %s queued\n", t.ID)
	return waitTask(c, t, *timeout)
}

func waitTask(c *client.Client, t server.Task, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	last := t.Status
	for time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		if err := c.Do("GET", "/tasks/"+t.ID, nil, &t); err != nil {
			return err
		}
		if t.Status != last {
			last = t.Status
			switch t.Status {
			case server.TaskRunning:
				fmt.Fprintln(os.Stderr, "running…")
			case server.TaskWaiting:
				var s server.Session
				if err := c.Do("GET", "/sessions/"+t.Session, nil, &s); err == nil {
					printPrompt(s)
				}
			}
		}
		switch t.Status {
		case server.TaskDone:
			if t.Reply != "" {
				fmt.Println(t.Reply)
			} else {
				fmt.Printf("(%s)\n", t.Note)
			}
			return nil
		case server.TaskFailed, server.TaskLost:
			return fmt.Errorf("task %s %s: %s", t.ID, t.Status, t.Note)
		}
	}
	return fmt.Errorf("no reply after %s; task %s is %s (switchboard task %s)", timeout, t.ID, t.Status, t.ID)
}

func cmdTasks(args []string) error {
	path := "/tasks"
	if len(args) > 0 {
		path += "?session=" + args[0]
	}
	var ts []server.Task
	if err := api().Do("GET", path, nil, &ts); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TASK\tSESSION\tSTATUS\tTEXT\tREPLY")
	for _, t := range ts {
		r := t.Reply
		if r == "" {
			r = t.Note
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", t.ID, t.Session, t.Status, clip(t.Text, 40), clip(r, 60))
	}
	return tw.Flush()
}

func cmdTask(args []string) error {
	if err := need(args, 1, "task TASK"); err != nil {
		return err
	}
	var t server.Task
	if err := api().Do("GET", "/tasks/"+args[0], nil, &t); err != nil {
		return err
	}
	out, _ := json.MarshalIndent(t, "", "  ")
	fmt.Println(string(out))
	return nil
}

func cmdEvents(args []string) error {
	session := ""
	if len(args) > 0 {
		session = args[0]
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return api().Events(ctx, session, func(b []byte) { fmt.Println(string(b)) })
}

func cmdSpeak(args []string) error {
	text := strings.TrimSpace(strings.Join(args, " "))
	if text == "" {
		return errors.New(`usage: switchboard speak "short spoken reply"`)
	}
	session := os.Getenv("SWITCHBOARD_SESSION")
	if session == "" {
		return errors.New("SWITCHBOARD_SESSION is not set: speak only works inside a switchboard session")
	}
	if err := api().Do("POST", "/speak", map[string]string{"session": session, "text": text}, nil); err != nil {
		return err
	}
	fmt.Println("said.")
	return nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func clip(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(s, "\n", "\n  ")
}
