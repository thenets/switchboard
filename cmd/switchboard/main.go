// Command switchboard is both the server and a thin CLI client of its API.
//
//	switchboard serve                 run the server
//	switchboard start claude --dir .  start an agent session
//	switchboard send <session> "..." send a message and wait for the reply
//	switchboard speak "..." [--spoken "..."] (run by the agent) reply to Luiz
//
// Run `switchboard help` for everything.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/auth"
	"switchboard/internal/client"
	"switchboard/internal/host"
	"switchboard/internal/logx"
	"switchboard/internal/machines"
	"switchboard/internal/server"
	"switchboard/internal/service"
	"switchboard/internal/sshca"
	"switchboard/internal/tlsx"
	"switchboard/internal/version"
)

const defaultAddr = "127.0.0.1:7317"

const usage = `switchboard: run coding-agent sessions and talk to them.

Server:
  serve [--addr HOST:PORT]... [--lan] [--state DIR]
                                           run the server (sessions outlive it);
                                           by default, follow this machine's
                                           LAN and Tailscale addresses, as they
                                           come and go (never the Docker VM's
                                           bridge or a public address). Clients
                                           from elsewhere get 403. TLS only, and
                                           every call needs a paired client's token.
        [--any-address]                    RISKY: listen on every address, public
                                           ones too (port of the first --addr);
                                           still TLS and pairing only
        [--recovery-window DUR]            recover sessions lost within DUR (default 24h)
        [--no-sandbox] [--tmux-socket NAME] [--client-config FILE]
                                           a test server: no container agents,
                                           and the Docker VM's firewall left alone
                                           SIGTERM/SIGINT stop it gracefully (15 s)
        [--log FILE]                       its log, rotated at 10 MB x 5 (default
                                           ~/Library/Logs/Switchboard/server.log on
                                           macOS, $XDG_STATE_HOME/switchboard/log/
                                           server.log elsewhere; - for stderr)
  version [--json]                         this binary's version, build, commit
                                           and protocol numbers
  health [--json]                          ask the server how it is (GET /health);
                                           exit 0 if well, 1 if not
  prune --dry-run [--state DIR] [--days N] what the server's hourly pruning would
                                           remove (it reads the state, never writes)

Clients:
  pair [--name NAME] [--role owner|main] [--url URL]
                                           make a one-time pairing code (10 min)
                                           and show it as a QR code for the iPhone
  join PAIRING-LINK [--name NAME]          pair this CLI with a server elsewhere
  devices                                  list paired clients
  revoke DEVICE                            unpair a client; its token stops working
  ssh-confirm [DEVICE SHA256:FINGERPRINT]  show or confirm the signing phone here
  cert rotate [--yes]                      give the server a new TLS key now; every
                                           paired device must pair again

Service (docs/production.md, step 2):
  install [--lan | --any-address] [--addr A]... [--binary PATH] [--no-copy] [--log FILE]
          [--dry-run] [--takeover] [-- SERVE-FLAGS...]
                                           run serve as a LaunchAgent (macOS) or a
                                           systemd user unit (Linux), from a copy
                                           under ~/.local/share/switchboard/current;
                                           --takeover stops a server started by hand
  uninstall [--dry-run] [--keep-binaries] [--purge [--yes]]
                                           unload and remove it and the installed
                                           versions (state, config, logs and
                                           sessions are kept; --purge deletes them)
  doctor                                   check what the server needs; print the
                                           fixes to copy; exit 1 if a must-have is
                                           missing
  linux-firewall                           print Linux container worker firewall rules
  logs [-f] [-n N] [--log FILE]            the server log (serve --log; default
                                           ~/Library/Logs/Switchboard/server.log)

Sessions:
  agents                                   list known agents (key files)
  start [HARNESS] [--dir DIR] [--name NAME] [--no-wait]
                                           start a session; waits until it is ready
                                           or a prompt needs an answer. HARNESS:
                                           claude, codex, opencode, "Claude Code" or any
                                           agent; none: the machine's default
  ls                                       list sessions
  show SESSION                             one session, with any pending prompt
  screen SESSION                           print what its terminal shows now
  attach SESSION                           take over its terminal (tmux; detach: C-b d)
  approve SESSION | deny SESSION           answer the prompt it waits on
  approve|deny SESSION --stop              answer the main session's request
                                           to close it
  interrupt SESSION                        send the agent's interrupt key
  stop SESSION                             kill the session
  recover SESSION                          retry a failed recovery once (owner)
  request-stop SESSION [--why W]           (main session) ask Luiz to close it;
                                           nothing stops until he approves
  rename SESSION TITLE...                  name a session (no title: the model
                                           names it again)
  withdraw SESSION                         (main session) drop a worker start
                                           it asked for, before Luiz answers

Requests (the main session asks, Luiz answers; docs/contract.md):
  request KIND TARGET [--why W]            (main session) ask Luiz to: close a
                                           channel (channel.archive), delete one
                                           (channel.delete), stop its session
                                           (channel.stop), cancel a task
                                           (task.cancel), remove a schedule
                                           (schedule.delete)
  request withdraw REQUEST                 (main session) drop one of its requests
  requests                                 what waits for Luiz, oldest first
  approve|deny REQUEST --request           answer one (also: requests approve|deny ID)
  requests approve-group|deny-group REVIEW MEMBER... [--remember MEMBER]
                                            answer the displayed list of read requests
  project-grants [list | revoke ID]         review or revoke remembered read permissions
  project-task open WORKER | finish TASK    open or finish a verified project task
  project-action task TASK OPERATION read|remove TARGET
                                            queue an action within a project task
  project-rules [list]                     list your standing project permissions
  project-rules add PROJECT TOOL TARGET    allow an exact target in one project
  project-rules revoke ID                  revoke a standing rule
  project-action channel|worker ID TOOL TARGET [CONTENT [BEFORE]]
                                            queue a verified project action
  project-action retry BLOCKED_TASK TOOL TARGET [CONTENT [BEFORE]]
                                            submit the offered project rewrite
  project-action show ID                   show a verified project's action result
  resend TASK [WORKER]                     resend a reviewed legacy message as the owner

Main session:
  chat                                     talk to the main session (starts it if
                                           needed); /approve ID, /deny ID, /quit
  settings [main-starts-workers ask|free]  show or change: may the main session
                                           start workers on its own, or ask first
  settings session-policy auto|continue|new
                                           which session a channel task gets
  settings default-harness claude|codex|opencode the harness a session on this server
                                           runs when none is named
  settings voice-cleanup on|off            fix misheard words in spoken messages
                                           with Haiku before they reach an agent
  vocab [--session S|--channel C|--project P]
                                           the iPhone recognizer's word list for a
                                           project (default main) and its known
                                           mishearings (docs/vocab.md)
  vocab fix [...] HEARD => MEANT           swap a mishearing from now on
  vocab forget [...] HEARD                 stop swapping it
  profile [--name N] [--call-me N] [--pronunciation P] [--language L]
                                           show or change your profile: your name,
                                           what spoken lines call you, how it
                                           sounds, their language (default English);
                                           an empty value clears a field

  history search [FILTERS] -- KEYWORD      look up retained local conversation text
  history source ID                        open an authorized retained source
  memory list                              review confirmed decisions and inferred preferences
  memory delete ID                         delete an inferred preference
  memory confirm SCOPE TOPIC TEXT           record a confirmed owner decision

Work:
  send SESSION TEXT... [--no-wait] [--timeout DUR]
                                           send a message, print the spoken reply
  tasks [SESSION]                          list tasks
  task TASK                                one task
  cancel TASK                              end a queued or running task
  events [SESSION]                         follow events as JSON lines
  bugs [ID | capture TASK]                 private Switchboard bug reports (owner)
  diag [--client NAME] [--since 10m] [--conv ID] [--follow] [--utc]
                                           the voice diagnostics timeline: the
                                           iPhone's events and the server's,
                                           merged by time (docs/diagnostics.md)

Channels (docs/channels.md):
  channels [--archived]                    list channels: status and summary
  channel new NAME --folder DIR [--topic T] [--agent A]
                                           a channel on a folder (a git repo
                                           gets a clone on branch sb/NAME)
  channel send CHANNEL TEXT... [--mode auto|continue|fresh] [--why W] [--wait]
                                           queue a task on a channel
  channel tasks [CHANNEL]                  its tasks (all channels without one)
  channel stop CHANNEL                     kill its session, fail the running task
  channel approve|deny CHANNEL             answer a channel the main session asked for
  channel archive|unarchive|delete CHANNEL
  channel rename CHANNEL NEW-NAME          rename it (an approved channel keeps
                                           its clone folder and branch)
  channel topic CHANNEL TEXT...            set what it is for
  channel withdraw CHANNEL                 (main session) drop a channel it asked
                                           for, before Luiz answers
  channel merge CHANNEL                    fetch its branch into the repo and merge it
  schedules                                list schedules
  schedule add CHANNEL TEXT... (--every DUR | --on done:CH|failed:CH)
           [--limit MIN] [--retries N]     a recurring or event-triggered task
  schedule pause|resume|delete SCHEDULE

Remote machines (docs/machines.md):
  machines suggest                         hosts from this server's SSH config
  machines add NAME --host HOST --user USER [--port 22] [--root DIR]... (--request | --enroll (--key FILE | --password))
  machines trust NAME                      check and pin its host key, then connect
  machines ls | check NAME | ack NAME W1   state, agents and warnings; probe again
  machines rm NAME [--stop-sessions --uninstall [--delete-logs]]
  machines isolation this host|container  set where local workers run
  machines default NAME|this [HARNESS|-]  show or set the harness a session there
                                           runs when none is named ("this": this
                                           server; "-" clears it)
  start [HARNESS] --machine NAME --dir DIR a session there (DIR is on the machine)

Harnesses (docs/harnesses.md):
  harnesses [--machine NAME|this] [--json] per machine: Claude Code, Codex CLI and opencode,
                                           installed, signed in, ready, the default

Updates (docs/production.md "Step 7"):
  update [status] [--json]                 the running build, what the feed offers,
                                           why it is blocked, the last apply
  update check                             ask the release feed now
  update apply [--yes] [--restart-anyway] [--app-build N]
                                           (owner) apply the offered update:
                                           selftest, snapshot, swap, restart;
                                           rolls back if not healthy in 60 s;
                                           asks again while sessions are busy
                                           (~/.config/switchboard/update.json:
                                           policy notify|auto|off, source
                                           github|dist, repo, channel)

Backups (docs/production.md "Step 2: backup and restore"):
  backup [--out FILE] [--include-clones] [--include-secrets]
                                           a tar.gz of the state that cannot be
                                           rebuilt (default: a new file in
                                           ~/.local/share/switchboard/backups,
                                           which keeps the last 10)
  restore FILE [--dry-run] [--force]       put a backup back, with the server
                                           stopped; the replaced files go to
                                           <state>/restore-backup-<time>/

Agent side:
  speak TEXT...                            reply to the current message
                                           (uses $SWITCHBOARD_SESSION)
  mcp list | tools CONNECTION              list permitted web MCP connections or tools
  mcp call CONNECTION TOOL JSON            request a tool call
  mcp result REQUEST                       check a tool call's outcome

SESSION is a session id or name. The CLI reads the server address, its
key pin and its token from ~/.config/switchboard/client.json, which serve
writes for the CLI on its own Mac and join writes elsewhere;
$SWITCHBOARD_URL, $SWITCHBOARD_PIN and $SWITCHBOARD_TOKEN override it.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "mcp":
		err = cmdMCP(args)
	case "serve":
		err = serve(args)
	case "linux-firewall":
		if runtime.GOOS != "linux" || len(args) != 0 {
			err = errors.New("usage on Linux: switchboard linux-firewall")
		} else {
			var script string
			script, err = host.LinuxWorkerFirewall()
			fmt.Print(script)
		}
	case "_main-jail", "_main-inside":
		if len(args) != 1 {
			err = errors.New("missing Main sandbox launch configuration")
		} else if cmd == "_main-jail" {
			err = host.RunMainJail(args[0])
		} else {
			err = host.RunMainInside(args[0])
		}
	case "install":
		err = cmdInstall(args)
	case "uninstall":
		err = cmdUninstall(args)
	case "doctor":
		err = cmdDoctor(args)
	case "logs":
		err = cmdLogs(args)
	case "agents":
		err = cmdAgents()
	case "harnesses":
		err = cmdHarnesses(args)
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
	case "recover":
		err = cmdRecover(args)
	case "stop":
		err = cmdSimple(args, "DELETE", "", "stopped")
	case "request-stop":
		err = cmdRequestStop(args)
	case "request":
		err = cmdRequest(args)
	case "requests":
		err = cmdRequests(args)
	case "project-rules":
		err = cmdProjectRules(args)
	case "project-task":
		err = cmdProjectTask(args)
	case "project-grants":
		err = cmdProjectGrants(args)
	case "project-action":
		err = cmdProjectAction(args)
	case "resend":
		err = cmdResend(args)
	case "rename":
		err = cmdRename(args)
	case "withdraw":
		err = cmdWithdraw(args)
	case "cancel":
		err = cmdCancel(args)
	case "send":
		err = cmdSend(args)
	case "tasks":
		err = cmdTasks(args)
	case "task":
		err = cmdTask(args)
	case "events":
		err = cmdEvents(args)
	case "bugs":
		err = cmdBugs(args)
	case "diag":
		err = cmdDiag(args)
	case "speak":
		err = cmdSpeak(args)
	case "pair":
		err = cmdPair(args)
	case "join":
		err = cmdJoin(args)
	case "devices":
		err = cmdDevices()
	case "revoke":
		err = cmdRevoke(args)
	case "ssh-confirm":
		fs := flag.NewFlagSet("ssh-confirm", flag.ContinueOnError)
		state := fs.String("state", defaultStateDir(), "server state directory")
		if err = fs.Parse(args); err == nil {
			if fs.NArg() == 0 {
				var proposal sshca.Binding
				proposal, err = sshca.Proposal(*state)
				if err == nil {
					fmt.Printf("Compare with the signing iPhone before confirming.\nDevice %s\nCA %s\n", proposal.Device, proposal.Fingerprint)
				}
			} else if fs.NArg() != 2 {
				err = errors.New("usage: switchboard ssh-confirm [--state DIR] DEVICE SHA256:FINGERPRINT")
			} else {
				err = sshca.Confirm(*state, fs.Arg(0), fs.Arg(1))
			}
		}
	case "cert":
		err = cmdCert(args)
	case "vocab":
		err = cmdVocab(args)
	case "profile":
		err = cmdProfile(args)
	case "history":
		err = cmdHistory(args)
	case "memory":
		err = cmdMainMemory(args)
	case "main-project-path":
		err = cmdMainProjectPath(args)
	case "main-runtime":
		err = cmdMainRuntime(args)
	case "settings":
		err = cmdSettings(args)
	case "chat":
		err = cmdChat(args)
	case "channels":
		err = cmdChannels(args)
	case "channel":
		err = cmdChannel(args)
	case "schedules":
		err = cmdSchedules()
	case "schedule":
		err = cmdSchedule(args)
	case "machines", "machine":
		err = cmdMachines(args)
	case "backup":
		err = cmdBackup(args)
	case "restore":
		err = cmdRestore(args)
	case "update":
		err = cmdUpdate(args)
	case "update-guard": // hidden: an apply starts it from the old binary (update.go)
		err = cmdUpdateGuard(args)
	case "version", "--version":
		err = cmdVersion(args)
	case "health":
		err = cmdHealth(args)
	case "prune":
		err = cmdPrune(args)
	case "pipe-log": // hidden: tmux pipes each terminal into it (retention.go)
		err = cmdPipeLog(args)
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

// With no fixed address follow all private interfaces. A single remote
// address still needs a local endpoint for the CLI and agents.
func privateListeners(addrs []string) ([]string, bool) {
	if len(addrs) == 0 {
		return []string{defaultAddr}, true
	}
	if len(addrs) == 1 {
		host, port, err := net.SplitHostPort(addrs[0])
		if err == nil && host != "localhost" && !net.ParseIP(host).IsLoopback() {
			return []string{net.JoinHostPort("127.0.0.1", port), addrs[0]}, false
		}
	}
	return addrs, false
}

func serve(args []string) (err error) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	var addrs []string
	fs.Func("addr", "fixed private address, repeatable (default: loopback and all private interfaces)", func(v string) error {
		addrs = append(addrs, v)
		return nil
	})
	lan := fs.Bool("lan", false, "also listen on this machine's LAN and Tailscale addresses, followed as they change (same port)")
	anyAddr := fs.Bool("any-address", false, "RISKY: listen on every address, public ones too (the port of the first --addr); TLS and pairing stay required (docs/security.md)")
	state := fs.String("state", defaultStateDir(), "state directory")
	agentsDir := fs.String("agents", filepath.Join(configDir(), "agents"), "extra agent key files")
	socket := fs.String("tmux-socket", "switchboard", "tmux socket name holding the sessions")
	recoveryWindow := fs.Duration("recovery-window", 24*time.Hour, "maximum age of a lost session to recover (negative disables recovery)")
	allowHost := fs.Bool("allow-host-agents", false, "also run agents without a container (e.g. claude) directly on this Mac")
	clientCfg := fs.String("client-config", clientConfigPath(), "where to write this Mac's CLI credentials")
	noSandbox := fs.Bool("no-sandbox", false, "disable local sandboxes (for a test server beside the real one)")
	channelsDir := fs.String("channels-dir", "", "where channels' clones go (default ~/projects/.switchboard-channels)")
	setupKey := fs.String("ssh-setup-key", "", "absolute owner-selected key for approved machine setup only (public key with --ssh-setup-agent)")
	setupAgent := fs.String("ssh-setup-agent", "", "absolute SSH agent socket for the selected setup public key")
	mcpOAuthRedirect := fs.String("mcp-oauth-redirect", "", "registered HTTPS /mcp/oauth/callback URL (default: Switchboard iPhone callback)")
	mcpOAuthMetadata := fs.String("mcp-oauth-client-metadata", "", "public HTTPS URL of the MCP OAuth client metadata document")
	mcpWorkerURL := fs.String("mcp-worker-url", "", "pinned Switchboard HTTPS base URL reachable from opted-in SSH workers")
	var mcpPrivateHosts []string
	fs.Func("mcp-private-host", "allow a specific private MCP or OAuth hostname or IP (repeatable)", func(v string) error {
		mcpPrivateHosts = append(mcpPrivateHosts, v)
		return nil
	})
	nodeDir := fs.String("sb-node-dir", "", "the sb-node builds for remote machines (default: share/switchboard/sb-node beside the binary)")
	forceSchema := fs.Bool("force-schema", false, "start even if registry.json, auth.json or machines.json was written by a newer switchboard (newer schema)")
	logPath := fs.String("log", "", "the server log, rotated (default "+logx.DefaultPath()+"; - for stderr)")
	_ = fs.Parse(args)
	if *mcpWorkerURL != "" {
		u, err := url.Parse(*mcpWorkerURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("MCP worker URL must be a Switchboard HTTPS base URL")
		}
	}

	stopLog, err := startServeLog(serveLogPath(*logPath))
	if err != nil {
		return err
	}
	defer stopLog()
	defer func() {
		if err != nil {
			slog.Error("serve stopped", "err", err)
		}
	}()
	slog.Info("starting", "version", version.String(), "pid", os.Getpid())

	addrs, follow := privateListeners(addrs)
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "lan" {
			follow = false
		} // respect an explicit --lan=false
	})
	if follow && !*anyAddr {
		*lan = true
	}
	_, port, err := net.SplitHostPort(addrs[0])
	if err != nil {
		return err
	}
	// The certificate names the addresses of today; clients pin the key,
	// not the names, so an address that comes later needs no new one.
	hosts := []string{}
	if *anyAddr {
		if *lan {
			return errors.New("--any-address already listens on every address: drop --lan")
		}
		warnAnyAddress(os.Stderr)
		slog.Warn("--any-address: listening on EVERY address, public ones too; only TLS and pairing guard the server (docs/security.md)")
		for _, a := range server.Classify(server.Interfaces()) {
			if a.Class != server.ClassDockerVM && a.Class != server.ClassLoopback {
				hosts = append(hosts, a.IP.String())
			}
		}
		hosts = append(hosts, "127.0.0.1")
		addrs = []string{net.JoinHostPort("0.0.0.0", port)}
	}
	if *lan {
		for _, a := range server.Classify(server.Interfaces()) {
			if a.Servable() {
				hosts = append(hosts, a.IP.String())
			}
		}
	}
	local := "" // the address agents on this machine use
	if *anyAddr {
		local = net.JoinHostPort("127.0.0.1", port) // the wildcard listener answers there too
	}
	for _, a := range addrs {
		if *anyAddr {
			break
		}
		if err := server.CheckListenAddr(a); err != nil {
			return err
		}
		host, _, _ := net.SplitHostPort(a)
		hosts = append(hosts, host)
		if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
			if local == "" {
				local = a
			}
		}
	}
	if local == "" {
		return fmt.Errorf("listen on a loopback address too (e.g. --addr %s): the agents reach the server there", defaultAddr)
	}

	if err := os.MkdirAll(*state, 0o700); err != nil {
		return err
	}
	// Finish an update that was in flight, before anything reads the state
	// (docs/production.md, "Step 7").
	selfExe, _ := os.Executable()
	selfExe, _ = filepath.EvalSymlinks(selfExe)
	upd, err := newServeUpdater(*state, selfExe)
	if err != nil {
		return err
	}
	served, err := tlsx.Load(*state, hosts)
	if err != nil {
		return err
	}
	pin := served.Pin()
	store, err := auth.OpenForce(filepath.Join(*state, "auth.json"), *forceSchema)
	if err != nil {
		return err
	}
	if *anyAddr {
		if err := server.CheckAnyAddress(served.Config(), store); err != nil {
			return err
		}
	}
	localURL := "https://" + local
	if err := ensureLocalCLI(store, *clientCfg, localURL, pin); err != nil {
		return fmt.Errorf("credentials for this Mac's CLI: %w", err)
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
	var sandbox server.Sandbox
	var mainJail server.MainJail
	imagesChecked := make(chan struct{})
	sandboxCtx, endSandboxWait := context.WithCancel(context.Background())
	defer endSandboxWait()
	sb, sbErr := host.SandboxFor(runtime.GOOS)
	switch {
	case *noSandbox:
		// The firewall rules name one server port: a second server must not
		// rewrite them under the real one.
		slog.Info("--no-sandbox: container agents are off")
	case sbErr != nil:
		slog.Warn("container agents are off", "why", sbErr)
	default:
		if _, port, err := net.SplitHostPort(local); err == nil {
			fmt.Sscan(port, &sb.ServerPort) // the main session's one way in
		}
		// The release's agent images, pulled when missing (TN-493).
		sb.Registry = host.ImageRegistry(version.ReleaseRepo)
		var images []string
		for _, d := range defs {
			if d.Container != nil && d.Container.Image != "" {
				images = append(images, d.Container.Image)
			}
		}
		sort.Strings(images)
		ready := sb.Prepare
		if sb.Linux {
			mainJail = host.MainJail{
				Exe: exe, Runtime: service.MainRuntimeFor(exe),
				LocalAddr: local, Docker: sb,
			}
			// Pull the isolated Main image even if the optional workers'
			// firewall has not been configured.
			ready = func() error { _, err := sb.Ping(5 * time.Second); return err }
		}
		go prepareSandbox(sandboxCtx, ready, func() {
			defer close(imagesChecked)
			if err := sb.PullMissing(images, slog.Info); err != nil {
				slog.Warn("agent images", "err", err)
			}
		})
		sandbox = sb
	}
	agentCmds := map[string]string{}
	for name, d := range defs {
		if !d.IsMain() && len(d.Command) > 0 && !strings.Contains(d.Command[0], server.ExePlaceholder) {
			agentCmds[name] = d.Command[0]
		}
	}
	if *nodeDir == "" {
		*nodeDir = defaultNodeDir(exe)
	}
	credentials, err := sshca.Open(*state, time.Now, func(id string) bool {
		for _, d := range store.Devices() {
			if d.ID == id && d.Role == auth.Owner {
				return true
			}
		}
		return false
	})
	if err != nil {
		slog.Error("machine SSH disabled", "err", err)
		credentials = nil
	}
	mgr, err := machines.New(machines.Config{SetupKey: *setupKey, SetupAgent: *setupAgent, Credentials: credentials, StateDir: *state, NodeDir: *nodeDir, Agents: agentCmds,
		Log:         slog.NewLogLogger(slog.Default().Handler().WithAttrs([]slog.Attr{slog.String("part", "machines")}), slog.LevelInfo),
		ForceSchema: *forceSchema})
	if err != nil {
		return fmt.Errorf("machines: %w", err)
	}
	// The listeners (docs/production.md, step 5): --addr always, and with
	// --lan the LAN and tailnet addresses as they come and go; never the
	// Docker VM's network or a public address. Guard answers 403 to a
	// request from anywhere else.
	guard := &server.Guard{AnyAddress: *anyAddr}
	var handler http.Handler
	var conns server.Conns // closed after a key rotation
	listeners := &server.ListenerSet{
		Port: port, Fixed: addrs, Follow: *lan, AnyAddress: *anyAddr, Guard: guard,
		NewServer: func(a string) *http.Server {
			hs := server.NewHTTPServer(a, handler, served.Config(), server.DefaultTimeouts())
			conns.Track(hs)
			return hs
		},
	}
	// switchboard cert rotate (docs/security.md): the new key serves every
	// new connection; this Mac's CLI gets its pin; the open connections are
	// closed once the answer is out, so none goes on under the old key.
	rotateTLS := func() (string, error) {
		p, err := served.Rotate()
		if err != nil {
			return "", err
		}
		if err := client.SetPin(*clientCfg, p); err != nil {
			slog.Warn("this Mac's CLI keeps the old TLS pin", "file", *clientCfg, "err", err)
		}
		time.AfterFunc(time.Second, conns.CloseAll)
		return p, nil
	}
	srv, err := server.New(server.Config{
		RecoveryWindow: *recoveryWindow,
		ImagesChecked:  imagesChecked,

		Machines:            server.Hub(mgr),
		StateDir:            *state,
		ForceSchema:         *forceSchema,
		URL:                 localURL,
		Exe:                 exe,
		Agents:              defs,
		Host:                host.Tmux{Socket: *socket},
		Sandbox:             sandbox,
		Updater:             updaterOf(upd),
		ChannelsDir:         *channelsDir,
		AllowHost:           *allowHost,
		Auth:                store,
		SSH:                 credentials,
		MCP:                 true,
		MCPOAuthRedirect:    *mcpOAuthRedirect,
		MCPOAuthMetadataURL: *mcpOAuthMetadata,
		MCPWorkerURL:        *mcpWorkerURL,
		MCPPrivateHosts:     mcpPrivateHosts,
		Pin:                 pin,
		RotateTLS:           rotateTLS,
		RemoteURLs:          listeners.RemoteURLs,
		MainKeyFile:         filepath.Join(configDir(), "anthropic-api-key"),
		MainBugHints:        true,
		ChannelAssistant:    server.HaikuChannelAssistant{KeyFile: filepath.Join(configDir(), "anthropic-api-key")},
		ConfigDir:           configDir(),
		Titler:              server.HaikuTitler{KeyFile: filepath.Join(configDir(), "anthropic-api-key")},
		Cleaner:             server.HaikuCleaner{KeyFile: filepath.Join(configDir(), "anthropic-api-key")},
		Farewell:            server.HaikuFarewell{KeyFile: filepath.Join(configDir(), "anthropic-api-key")},
		Lines:               server.HaikuLines{KeyFile: filepath.Join(configDir(), "anthropic-api-key")},
		MainJail:            mainJail,
		ProjectRisk:         server.HaikuProjectRisk{KeyFile: filepath.Join(configDir(), "anthropic-api-key")},
		AgentEnv: func(session string) map[string]string {
			// A host agent's `switchboard speak` may speak for its own
			// session and nothing else.
			return map[string]string{"SWITCHBOARD_PIN": served.Pin(), "SWITCHBOARD_TOKEN": store.AgentToken(session)}
		},
	})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if credentials != nil {
		go credentials.Run(ctx)
	}
	mgr.Start(srv)
	defer mgr.Stop()
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		srv.Run(ctx)
	}()

	handler = guard.Wrap(srv.Handler())
	if err := listeners.Start(); err != nil {
		return err
	}
	go listeners.Run(ctx)
	srv.AddCheck(listeners.Check)
	startUpdater(ctx, upd, srv, stop, localURL, pin)
	slog.Info("ready; sessions keep running when the server stops", "state", *state, "agents", strings.Join(agent.Names(defs), ","))
	slog.Info("pair another client with: switchboard pair", "tls_pin", tlsx.Short(pin), "paired", len(store.Devices()))
	var failed error
	select {
	case <-ctx.Done():
	case err := <-listeners.Errors():
		if !errors.Is(err, http.ErrServerClosed) {
			failed = err
		}
	}
	return gracefulStop(srv, stop, listeners.Close(), runDone, failed)
}

// warnAnyAddress is the warning serve and install --any-address print.
func warnAnyAddress(w io.Writer) {
	fmt.Fprint(w, `
  WARNING: --any-address listens on EVERY address of this machine, public
  ones too. Any network that reaches it, the internet included, can try to
  connect. TLS (the server's own key) and pairing (a device token) are then
  the only things between them and your sessions. Without it, the server
  listens on loopback, the LAN and the tailnet only, and refuses the rest.
  Use it only when you know why (docs/security.md).

`)
}

// defaultNodeDir is where the sb-node builds ship: share/switchboard/sb-node
// beside the binary's bin/ folder (make sb-node puts them there).
func defaultNodeDir(exe string) string {
	for _, d := range []string{
		filepath.Join(filepath.Dir(filepath.Dir(exe)), "share", "switchboard", "sb-node"),
		filepath.Join(filepath.Dir(exe), "share", "switchboard", "sb-node"),
	} {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
	}
	return filepath.Join(filepath.Dir(filepath.Dir(exe)), "share", "switchboard", "sb-node")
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

func clientConfigPath() string { return filepath.Join(configDir(), "client.json") }

// localCLIName names the device the server issues for its own Mac's CLI.
const localCLIName = "this Mac (CLI)"

// ensureLocalCLI gives the CLI on the server's own Mac an owner token, once.
// Whoever can read the state directory owns the server anyway, so this
// trusts nobody new. A stale file (other key, unknown token) is replaced.
func ensureLocalCLI(store *auth.Store, path, url, pin string) error {
	cur, err := client.LoadCredentials(path)
	if err != nil {
		return err
	}
	if cur.Pin == pin && cur.Token != "" {
		r, _ := http.NewRequest("GET", "/", nil)
		r.Header.Set("Authorization", "Bearer "+cur.Token)
		if c, err := store.Authenticate(r); err == nil && c.Role == auth.Owner {
			if cur.URL != url {
				cur.URL = url
				return client.SaveCredentials(path, cur)
			}
			return nil
		}
	}
	for _, d := range store.Devices() {
		if d.Name == localCLIName {
			_ = store.Revoke(d.ID)
		}
	}
	tok, _, err := store.Issue(localCLIName, auth.Owner)
	if err != nil {
		return err
	}
	return client.SaveCredentials(path, client.Credentials{URL: url, Pin: pin, Token: tok})
}

var apiClient *client.Client

func api() *client.Client {
	if apiClient != nil {
		return apiClient
	}
	cred, err := client.LoadCredentials(clientConfigPath())
	if err == nil {
		if cred.URL == "" {
			cred.URL = "https://" + defaultAddr
		}
		apiClient, err = client.New(cred)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "switchboard:", err)
		os.Exit(1)
	}
	return apiClient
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
		Display string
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
		label := a.Name
		if a.Display != "" && a.Display != a.Name {
			label += " (" + a.Display + ")"
		}
		fmt.Printf("%-22s %s  [%s]\n", label, strings.Join(a.Command, " "), where)
	}
	return nil
}

func cmdStart(args []string) error {
	fs := flag.NewFlagSet("start", flag.ExitOnError)
	dir := fs.String("dir", ".", "working directory")
	name := fs.String("name", "", "optional name to address the session by")
	machine := fs.String("machine", "", "run it on this remote machine (DIR is a path there)")
	harness := fs.String("harness", "", "the harness (claude, codex, opencode, project); default: the machine's")
	noWait := fs.Bool("no-wait", false, "return right away")
	pos := parse(fs, args)
	abs := *dir
	if *machine == "" {
		var err error
		if abs, err = filepath.Abs(*dir); err != nil {
			return err
		}
	}
	body, err := startBody(pos, *harness, abs, *name, *machine)
	if err != nil {
		return err
	}
	var s server.Session
	c := api()
	if body["agent"] == "main" {
		c.HTTP.Timeout = mainStartRequestTimeout
	}
	if err := c.Do("POST", "/sessions", body, &s); err != nil {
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
	fmt.Fprintln(tw, "ID\tNAME\tAGENT\tSTATUS\tMACHINE\tISOLATION\tDIR")
	for _, s := range ss {
		st := s.Status
		if s.ReplacedBy != "" {
			st += " -> " + s.ReplacedBy
		} else if s.Status == server.SessLost && s.ModeNote != "" {
			st += " (" + s.ModeNote + ")"
		}
		if s.Prompt != "" {
			st += " (" + s.Prompt + ")"
		}
		if s.StopAsked != nil {
			st += " (close asked)"
		}
		isolation := "host"
		if s.Mode == server.ModeProject {
			isolation = "verified project actions"
		} else if s.Container != "" {
			isolation = "container"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", s.ID, dash(s.Name), s.Agent, st, machineName(s.Machine), isolation, s.Dir)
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
	if s.ReplacedBy != "" {
		fmt.Println("Replaced by", s.ReplacedBy)
	} else if s.ModeNote != "" {
		fmt.Println(s.ModeNote)
	}
	if s.Status == server.SessWaiting {
		printPrompt(s)
	}
	if s.StopAsked != nil {
		fmt.Printf("the main session asks to close it: %s\nanswer with: switchboard approve %s --stop | switchboard deny %s --stop\n",
			dash(s.StopWhy), s.ID, s.ID)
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
	fs := flag.NewFlagSet(verb, flag.ExitOnError)
	stop := fs.Bool("stop", false, "answer the main session's request to close it")
	request := fs.Bool("request", false, "answer one of the main session's requests (switchboard requests)")
	pos := parse(fs, args)
	if err := need(pos, 1, verb+" SESSION [--stop] | "+verb+" REQUEST --request"); err != nil {
		return err
	}
	if *request {
		return answerRequest(verb, pos[0])
	}
	path := "/sessions/" + pos[0] + "/" + verb
	if *stop {
		path += "?prompt=stop"
	}
	var out struct{ Prompt string }
	if err := api().Do("POST", path, nil, &out); err != nil {
		return err
	}
	fmt.Printf("%s: %s prompt\n", verb, out.Prompt)
	return nil
}

// cmdRequestStop asks Luiz to close a session (the main session's
// stop_worker tool). It returns at once: the answer comes as an event.
func cmdRequestStop(args []string) error {
	fs := flag.NewFlagSet("request-stop", flag.ExitOnError)
	why := fs.String("why", "", "one line: why close it (Luiz sees it)")
	pos := parse(fs, args)
	if err := need(pos, 1, "request-stop SESSION [--why W]"); err != nil {
		return err
	}
	var out struct {
		Session server.Session
		Filed   bool
	}
	if err := api().Do("POST", "/sessions/"+pos[0]+"/stop-request", map[string]string{"why": *why}, &out); err != nil {
		return err
	}
	name := out.Session.Name
	if name == "" {
		name = out.Session.ID
	}
	if out.Filed {
		fmt.Printf("asked Luiz to close %s (%s); it stays open until he approves\n", name, out.Session.ID)
	} else {
		fmt.Printf("a request to close %s (%s) already waits for Luiz; nothing new was filed\n", name, out.Session.ID)
	}
	return nil
}

func cmdRecover(args []string) error {
	if len(args) != 1 || args[0] == "" {
		return errors.New("usage: switchboard recover SESSION")
	}
	if err := api().Do("POST", "/sessions/"+url.PathEscape(args[0])+"/recover", nil, nil); err != nil {
		return err
	}
	fmt.Println("Recovery queued. Check switchboard ls for the replacement.")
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
	if session == "--main-live" {
		return api().LiveMainEvents(ctx, func(b []byte) { fmt.Println(string(b)) })
	}
	return api().Events(ctx, session, func(b []byte) { fmt.Println(string(b)) })
}

const speakUsage = `usage: switchboard speak "<reply as shown>" [--spoken "<the same, as said aloud>"]`

// speakArgs splits `speak`'s arguments into the reply as shown (written:
// 26dce8a, sb/vita) and, with --spoken, as read aloud (TN-492). After
// "--" everything is text.
func speakArgs(args []string) (text, spoken string, err error) {
	var words []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			words = append(words, args[i+1:]...)
			i = len(args)
		case a == "--spoken":
			if i+1 >= len(args) {
				return "", "", errors.New(speakUsage)
			}
			spoken = args[i+1]
			i++
		case strings.HasPrefix(a, "--spoken="):
			spoken = strings.TrimPrefix(a, "--spoken=")
		default:
			words = append(words, a)
		}
	}
	text = strings.TrimSpace(strings.Join(words, " "))
	if text == "" {
		return "", "", errors.New(speakUsage)
	}
	return text, strings.TrimSpace(spoken), nil
}

func cmdSpeak(args []string) error {
	text, spoken, err := speakArgs(args)
	if err != nil {
		return err
	}
	session := os.Getenv("SWITCHBOARD_SESSION")
	if session == "" {
		return errors.New("SWITCHBOARD_SESSION is not set: speak only works inside a switchboard session")
	}
	in := map[string]string{"session": session, "text": text}
	if spoken != "" {
		in["spoken"] = spoken
	}
	if err := api().Do("POST", "/speak", in, nil); err != nil {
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
