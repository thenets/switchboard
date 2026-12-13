# Remote machines over SSH

Status: **phase 1 built** (server, sb-node, CLI, API, test setup), and
**phase 2's iPhone screens** (docs/design/sessions.md §6d,
docs/manual-checklist/machines.md). Not built yet: Windows machines. §13
lists what changed from this design while building it, and why.

## 0. What Luiz decided

All of these come from his own words on the 2026-12-12 call:

- **Purpose: compute.** One server is the single control point: the phone,
  the main session, the inbox, tasks and floating cards stay there. Other
  machines are "a hub for additional computing or for other type of
  environments where they would have isolated work".
- **Transport: SSH.** The server connects out to each machine with SSH.
- **The user sets each machine up.** He plans and configures each
  connection (host, user, key, folders). The main session and the workers
  get no tool that adds, edits or removes a machine.
- **Both ways in.** Machines can be added from a server CLI command and
  through the API, so the iPhone app or any future client can do it too.
  Clients offer suggestions from the SSH config file.
- **Warn, don't block.** The user may connect however he wants, as root
  included. Switchboard names the risk, in the CLI and in the app, then
  goes ahead.
- **No credentials are exchanged.** Each machine uses the harness, account
  and login already set up there for that SSH user. Switchboard never copies
  the API key or a login to a machine.
- **Missing harnesses: guide, don't install.** If a supported harness is
  missing, Switchboard says so and links to its official docs page. It shows
  no install commands and installs nothing.
- **A lost machine is stale, not failed.** A clear signal that the
  connection was lost, then wait. Sessions are never killed or failed for
  it. On every reconnect, resync.
- **A thin layer of our own on each machine.** It is a custom Switchboard
  binary, not tmux and not anything else the user installs. It owns the
  sessions there and keeps their output in small local storage while the
  connection is down, so the server can pull it back.
- **Picking a machine** (§7): a machine selector on the start card. The
  main session may pre-select a machine; that pick needs no extra
  confirmation from Luiz, and he can always switch it to another machine.
- **Keys** (§3): by default, the default SSH key of the user the server
  runs as, as a plain `ssh` would use; a custom key per machine is allowed.
- **The machine list is part of the main session's setup** (§7): it sees
  the machines, their state and agents, and uses that to decide where work
  goes.
- **No containers on machines**: sessions run directly on the machine as
  its SSH user. Containers appear only in the test setup (§10).
- **Where the server runs is the deployer's choice**: in a container (the
  isolation plan) or directly on the host. Either is fine, and so is adding
  the server's own host as a machine (W6 only informs).
- **The layer is copied automatically.** The server carries prebuilt
  binaries for Linux, macOS and Windows on x86_64 and ARM64. Each time the
  SSH connection is made, it copies the right one if it's missing or a
  different version. Where it lives was left to us (§5.4).

## 1. The shape

```
 iPhone ──TLS── server (Mac; later the sb-server container)
                 │  registry, inbox, tasks, main session, Haiku features
                 │  carries sb-node for 6 OS/arch pairs
                 │
                 ├── local sessions (today's path, tmux)
                 │
                 ├── ssh ─ machine "lab"     sb-node daemon ── sessions + journal
                 │         (stdio of `sb-node attach`, no port opened)
                 └── ssh ─ machine "win-box" sb-node daemon ── sessions + journal
```

- A **machine** is a record on the server: a name, an SSH target, the key,
  the folders sessions may use, what was found there, and its state.
- A **session** gains one field, `machine` (empty means this server).
- **sb-node** is the thin layer: a small Go binary from this repo, built
  with the server, one per OS/arch. On a machine it runs as a background
  daemon of the SSH user and owns that machine's sessions.
- The server talks to sb-node only through SSH. It runs
  `sb-node attach`, which connects to the daemon's local socket and relays
  a framed protocol over SSH's stdin and stdout. Nothing listens on a
  network port, and nothing on the machine can reach the server.

## 2. Adding a machine

The flow is the same in every client. The server does the work behind one
API, and the CLI and the app are two faces of it.

### 2.1 Suggestions from the SSH config

The server reads the **Host** entries of the SSH config it can see. Only
real hosts are offered, not wildcards like `*` or `*.lan`. For each one it
offers `HostName`, `User` and `Port` (from `ssh -G <host>`), plus whether
an `IdentityFile` is named. Clients show these as ready-to-add choices: "lab
— luiz192.168.50.20". Choosing one fills the form, and the user can still
edit everything.

Whose config: the phone has none, so it's the server's: `~/.ssh/config` of
the user the server runs as, where SSH itself would look. Luiz: the server
"must never know if it is running inside the container or in the host". So
there is no special case: if there is no config there, there are simply no
suggestions, and the user types the target.

Reading the config is for **suggestions only**. The connection itself still
uses the server's own options (§3), so a `ProxyCommand`, `Match exec` or an
agent forward in the config never runs from the server.

### 2.2 The steps

1. **Pick or type the target**: name (a short lowercase label), host, port
   and user.
2. **Key**: the server user's default key (the default), or a custom key
   for this machine (§3).
3. **Authorize the key**: the public half of the chosen key is shown on
   one line, with Copy and Share, and "Add this line to
   `~/.ssh/authorized_keys` for `<user>` on `<host>`" (if it isn't there
   already). Windows machines get the path their OpenSSH reads
   (§9).
4. **Trust the host key**: the server fetches the machine's host key
   (`ssh-keyscan`) and shows its fingerprint. On **Trust**, it is pinned
   (W7). If it later changes, the connection stops (W8).
5. **Connect and probe**: the first connection copies sb-node (§5.3), then
   runs its read-only probe:
   - OS, CPU architecture, memory, free disk;
   - each harness, found or missing, and whether it looks logged in (§4);
   - `git`;
   - the risk checks (§8).
6. **Folders**: one or more roots on that machine (for example `~/work`).
   Sessions may use folders strictly inside a root, under the same rules as
   on the server, which sb-node enforces on the machine: not the root
   itself, nothing hidden, symlinks and Windows junctions resolved.
7. **Save**: the machine is listed with its state (§7) and its warnings.

**Removing a machine** (Luiz's flow):

1. Switchboard stops using it: no new sessions, no more syncing.
2. It asks: "Also stop all sessions on lab and uninstall Switchboard's
   layer there?" On **No**, everything on the machine is left running and in
   place. On **Yes**, sb-node stops each session (as **Stop** does), then
   removes its binaries and socket from the machine.
3. Only after a Yes, it asks: "Keep the session logs on lab, or delete
   them?" Keep leaves `sessions/` in the folder; Delete removes the whole
   Switchboard folder (and, on Windows, its scheduled task, §9).
4. The machine's configuration is removed from the server entirely: its
   record, pinned host key, acknowledged warnings and the sessions' machine
   entries. Sessions already pulled into the server's history stay there,
   marked "machine removed".

If the machine is offline at step 2, the server says it can't reach it,
so nothing there can be stopped or removed now, and offers to remove only
the configuration.

### 2.3 The CLI

```
switchboard machines suggest              # hosts from the SSH config
switchboard machines add lab --host 192.168.50.20 --user luiz [--port 22] [--key FILE] [--root ~/work]
switchboard machines trust lab            # shows the fingerprint, asks y/N
switchboard machines ls                   # name, address, state, agents, warnings
switchboard machines check lab            # connect, update sb-node, probe again
switchboard machines default lab claude   # the harness a session there runs when none is named
switchboard machines rm lab [--stop-sessions --uninstall [--delete-logs]]   # asks when flags are missing
```

`add` prints the same warnings as the app, each one once, then the public
key to authorize. `ls` shows a `!` with the count of warnings that haven't
been acknowledged.

### 2.4 The API (owner token only)

- `GET /machines/suggestions`
- `GET /machines`
- `POST /machines` (add)
- `POST /machines/{name}` (edit)
- `DELETE /machines/{name}?uninstall=0|1&logs=keep|delete`
- `POST /machines/{name}/trust` (sends the fingerprint it is trusting)
- `POST /machines/{name}/check`
- `POST /machines/{name}/ack` (acknowledge a warning)
- `POST /machines/{name}/default-harness` `{harness}` (its default harness;
  `this` is the server; docs/harnesses.md)

The main session's role may read a machine's name, state, agents and roots
(Luiz: the list is part of the main session's setup). It cannot call any of
the routes that change a machine.

## 3. The SSH key

Luiz: "use the default one … but allow the user to provide a custom one as
well."

- **Default: the server user's default key.** The key a plain `ssh` would
  offer for the user the server runs as: `~/.ssh/id_ed25519`, then
  `id_ecdsa`, then `id_rsa`, the first that exists. If the SSH config names
  an `IdentityFile` for a suggested host, that file is used instead. Its
  public half (`.pub`) is what step 3 shows.
- **Custom key per machine**: a path to a private key on the server, given
  in the CLI (`--key ~/.ssh/lab_ed25519`) or picked in the app from the key
  files the server lists in `~/.ssh` (names only, never contents). It's
  stored as a path, not copied.
- **Keys the server can't use unattended**: a key with a passphrase and no
  running agent, or a hardware key that needs a touch (`*_sk`), fails the
  connection test with that reason and a hint to choose a custom key. On
  Luiz's Mac this matters: its SSH config offers a hardware key by default.
- **No default key found**: then the add flow asks for a custom key. The
  server doesn't care why there is none (a fresh user, a container): it
  only looks where SSH would.
- **Connection options the server always sets**, whatever the config says:
  - `BatchMode=yes`, so it never prompts;
  - `ForwardAgent=no`, so the server's agent never reaches a machine;
  - `IdentitiesOnly=yes -i <key>`;
  - its own `known_hosts` for pinned machines (§2.2 step 4);
  - `ControlMaster`, one connection per machine shared by every command.

  The rest of the SSH config is not read at connect time: the suggestion
  step (§2.1) turns a host's settings into the machine's own saved fields.

## 4. Harnesses: found, missing, and the docs links

The probe checks each supported harness by name on the user's `PATH`, in a
login shell. On Windows it uses `where`. For each one it reports found with
the version, or missing. For a found harness, it also says whether it looks
logged in: sb-node runs the harness's own status command and keeps only
"yes", "no" or "can't tell". It never reads or copies a token.

A missing harness shows one line and a link, in the app and the CLI, with
no install commands:

| Harness | Shown when missing | Link |
|---|---|---|
| opencode | "opencode isn't installed for `<user>` on `<machine>`." | https://opencode.ai/docs |
| Claude Code | "Claude Code isn't installed for `<user>` on `<machine>`." | https://code.claude.com/docs/en/setup |
| Pi | "Pi isn't installed for `<user>` on `<machine>`." | https://github.com/earendil-works/pi |

A harness that is installed but not logged in gets "Log in to `<harness>`
on `<machine>` as `<user>`" and the same link. **Check again** re-runs the
probe. The links get checked when this is built, and live in one table in
the code.

`git` missing only removes the git features: channels on a repo, and the
git marker in the folder picker. A machine with no harness at all can still
be added; it just has no agents to offer.

Each machine also has a **default harness** (`default_harness` in its
record): the one a session there runs when Luiz names none. Choosing a
harness, the defaults and the not-installed and not-signed-in refusals are
in docs/harnesses.md.

## 5. sb-node, the thin layer

### 5.1 What it does

- **Owns the sessions on its machine.** It starts each harness in a
  pseudo-terminal (a PTY on Linux and macOS, ConPTY on Windows), keeps the
  screen state, takes keystrokes, resizes, interrupts and stops. This is
  the work tmux does on the server today, so a machine needs no tmux.
- **Keeps a journal per session.** It is an append-only local log of
  everything the server needs, each record with a sequence number:
  - terminal output;
  - native-session events (docs/native-sessions.md: the opencode SSE
    stream, Claude Code's stream-json, Pi's RPC lines), because the relay
    for structured streams runs inside sb-node;
  - `speak` replies;
  - status changes: busy, waiting on a prompt, exited with its code.
- **Takes replies from the agent.** Agents run `sb-node speak "…"`, the
  same binary under the `speak` command, through `SWITCHBOARD_SPEAK` in
  their environment. It writes the reply into the session's journal over
  the daemon's local socket, which only that user can open.
- **Survives the connection.** The daemon runs detached from SSH, so a
  dropped connection, a server restart or the phone going away changes
  nothing for the sessions.
- **Answers the probe** (§2.2) and checks folders against the roots.

It does not call the network, hold any credential of ours, or listen on a
port.

### 5.2 Resync, every time

- The server keeps, per session, the last sequence number it has stored.
- On every connect, it runs `sb-node attach`. It sends "sessions and their
  last seq", and gets back each session's state plus every record after
  that seq. Then it follows the live stream.
- Records reach the server's own logs and event stream exactly once: a
  record already stored, with a seq at or below the stored one, is skipped.
- The journal keeps records until the server has confirmed them. After
  that, sb-node trims them, keeping the last 2 MiB per session for screen
  history. There is a cap per machine (default 500 MiB) for a server that
  stays away a long time. When it is reached, the oldest unconfirmed
  terminal output goes first, never replies or status records, and the
  server shows "some terminal history from lab was lost while it was away".

### 5.3 Copying it to the machine, and versions

- **Automatic, on every connect**, as Luiz decided. The server:
  1. detects the OS and architecture: `uname -sm` for Linux and macOS. If
     that fails, it tries Windows (`cmd /c echo %PROCESSOR_ARCHITECTURE%`);
  2. runs `<dir>/bin/<version>/sb-node version`;
  3. if that's missing or a different version, copies its own build for
     that OS and architecture over SFTP to a temporary name, checks its
     SHA-256 on the machine (`sha256sum`, `shasum -a 256` or
     `certutil -hashfile`), and only then renames it into place;
  4. starts the daemon if it isn't running.
- **Versions**: sb-node's version is the server's build version, so the
  pair always matches the server's own binaries. The protocol carries a
  version number, and the server accepts the current one and the one
  before it.
- **Upgrades never kill sessions.** A daemon of an older version keeps
  running and keeps its sessions until they end. New sessions start on the
  new daemon. An old daemon with no sessions left exits by itself. If an old
  daemon's protocol is too old, the server still attaches it read-only
  (resync and stop), so its sessions can finish. The machine keeps the
  current version and the one before it; older folders are removed once no
  daemon uses them.
- **Where the binaries come from**: the server's build makes all six
  (`GOOS` linux, darwin, windows × `GOARCH` amd64, arm64; `CGO_ENABLED=0`),
  with a SHA-256 list. They ship with the server in
  `share/switchboard/sb-node/<os>-<arch>/`, and with the image after the
  isolation move. About 8 MiB each. The darwin builds are ad-hoc signed,
  which Go does by default for arm64 and which Apple Silicon requires.

### 5.4 Where it lives on the machine

Not a temp folder: `/tmp` and `%TEMP%` can be wiped by a reboot or a
cleaner, and the journal has to survive until the server pulls it. A
per-user folder:

| OS | Folder |
|---|---|
| Linux | `~/.switchboard/` |
| macOS | `~/.switchboard/` |
| Windows | `%LOCALAPPDATA%\Switchboard\` |

Inside it:

```
bin/<version>/sb-node[.exe]      the binaries (current and previous)
run/sb-node.sock                 the daemon's socket, 0600 (Windows: a named pipe with the user's ACL)
sessions/<id>/journal/           the session's journal segments
sessions/<id>/meta.json          agent, folder, start time
log/sb-node.log                  the daemon's own log, rotated
```

This is everything Switchboard writes on a machine, apart from what the
sessions themselves do in their folders.

## 6. Credentials: none are exchanged

- **Harness logins stay where they are.** A session on "lab" runs `claude`
  as lab's user, with lab's account, plan and limits. Two machines on two
  Claude accounts is fine.
- **The API key never leaves the server.** The Haiku features and the main
  session run on the server only. A remote session's environment carries no
  API key, no owner token and no session token. Its only path back is its
  journal.
- **Git on a machine uses that machine's git setup.** If the SSH user can
  push, so can its agents (W10).

## 7. Sessions on a machine

**Picking a machine**

- **New session and New channel sheets** get a **Machine** row above
  **Folder**. The default is "This server". Choosing a machine switches the
  folder picker to that machine's roots (`GET /folders?machine=lab`,
  answered by sb-node). It also switches the agent menu to the harnesses
  found there.
- A **channel** belongs to one machine, and its clone is made there.
  sb-node runs merge and delete with the same git safety flags as the
  server (c6d28fb).
- **The main session knows the machines.** Its setup (the standing
  instructions and a read-only machines list in its tools) carries each
  machine's name, state, agents and roots, kept current as they change.
  It uses that to decide where work goes.
- **The machine selector.** When the main session asks to start a worker,
  it may pre-select a machine. The start card shows a **Machine** selector
  with that pick ("opencode on **lab** in `~/work/api`"). Luiz's words: the
  pick "doesn't need my input", so the machine choice adds no confirmation
  of its own; he can switch it to another machine on the card. Whether the
  worker start itself still needs his OK stays as it is today.
- Cards and lists show the machine next to the folder ("lab · api") when it
  isn't this server.

**When a machine is lost** (Luiz: stale, then resync)

| State | Meaning | Shown |
|---|---|---|
| online | attached, heartbeat under 15 s old | nothing extra |
| reconnecting | lost; retrying every 5 s, backing off to 60 s | "lab: connection lost" on the machine and on each of its sessions' cards, which dim |
| key refused | the machine doesn't accept the chosen key | the reason, and the public key to paste again |
| host key changed | W8 | a stop, both fingerprints, **Trust the new key** |

- **Sessions are never killed or failed** because a machine was lost. They
  keep running under sb-node, and their cards show **stale**, with the
  time of the last news ("last heard 4 min ago").
- **Tasks sent to them wait** in the server's queue with "waiting for lab",
  however long it takes, and go out on reconnect, in order. The user can
  still cancel one.
- **The main session sees it too.** It is told "lab: connection lost" once,
  and "lab: back, resynced" once, so it can say so or choose another
  machine for new work. It is never told that a session failed when it
  didn't.
- **Starting a new session** on a lost machine is refused with the reason,
  because the server can't start a process it can't reach.
- **On reconnect**: copy sb-node if needed, attach, resync every session
  (§5.2), send waiting tasks, clear the stale marks.
- If the **machine itself rebooted**, the daemon and its sessions are gone,
  but the journal survives. The server reads the saved output and marks the
  old sessions lost. A daemon loss or a missing session record also counts
  as a loss. The watcher can restart the same terminal command in the same
  folder on that machine under the [recovery rules](contract.md#restarts).
  Remote terminals have no structured relay session ID to resume.

## 8. Risk warnings (CLI and app)

Each is one sentence, shown in the add flow, on the machine's row, and in
`switchboard machines add/ls`, with an acknowledge action. None blocks,
except W8 until the new key is trusted.

| # | When | Warning |
|---|---|---|
| W1 | user is `root` (Windows: an Administrators member) | "Agents here run as root: they can change or delete anything on this machine. A normal user is safer." |
| W2 | `sudo -n true` succeeds | "This user has sudo without a password, so its agents do too." |
| W3 | user is in the `docker` group | "This user can run Docker, which is as good as root on this machine." |
| W4 | a root is `~`, `/`, a drive root, or holds the home folder | "Sessions could reach every file in this user's home." |
| W5 | the address is public (not private, Tailscale or `.local`) | "This machine is on the public internet. Prefer a LAN or Tailscale address." |
| W6 | the address is the server's own host and the server runs in a container | "This is the host the server's container runs on: sessions here work outside the container, on your real files." (Informs only; the deployer chose this.) |
| W7 | first connection | "Check that this fingerprint is the machine's before you trust it." |
| W8 | the pinned host key changed | "The machine's identity changed: a reinstall, or someone in the middle. Connection stopped." |
| W9 | a found harness is set to allow every tool | "Agents here won't ask before running commands or editing files." |
| W10 | the user has git credentials or an SSH key (`~/.ssh/id_*`, a credential helper) | "Agents here can push with this user's git access." |
| W11 | the key is the server user's everyday key | "This is the key you use yourself: any machine you add can be reached with it by the server. A key made for Switchboard is easier to revoke." |
| W12 | the SSH server also takes passwords | "This machine also accepts passwords over SSH. Keys only is safer." |
| W13 | Linux: processes are killed at logout (`KillUserProcesses=yes`, no linger) | "If you don't run this command, sessions on lab will stop whenever the connection drops." Fix: `sudo loginctl enable-linger <user>` (§8.1) |
| W14 | Windows: neither the scheduled task nor the detached start worked | "Sessions here will stop if the SSH connection drops." |

A check that can't tell says "can't tell", never "safe".

### 8.1 Fixes that need the user

Some problems Switchboard finds it can't fix itself, because the fix needs
sudo or changes the machine beyond its own folder. Lingering off on Linux
(W13) is the first. For every such case, the same pattern (Luiz's
decision):

- **Explain it plainly, with the consequence**: what happens if the user
  doesn't act. For example: "If you don't run this command, sessions on lab
  will stop whenever the connection drops."
- **Show the exact command, ready to copy**, filled in for that machine and
  user: `sudo loginctl enable-linger luiz`. In the app it's a code block
  with a Copy button. In the CLI it is printed on its own line, with no
  prompt characters, so it pastes cleanly.
- **Never run it.** Switchboard doesn't run the command, doesn't ask for a
  sudo password, and doesn't try a workaround in its place.
- **Check again**: after the user runs it, **Check again** (`switchboard
  machines check lab`) probes once more and clears the item when it's
  fixed. Until then the item stays on the machine's row, like a warning.

Installing a harness is not a fix in this sense: missing harnesses keep
their docs link and no commands (§4).

## 9. Windows notes

- **The SSH server** is an optional Windows feature (OpenSSH Server), off
  by default. The guide links to Microsoft's page for it, with no commands
  (Luiz's rule). For a user in Administrators, sshd reads
  `C:\ProgramData\ssh\administrators_authorized_keys` instead of the
  user's own file. Step 3 of §2.2 says which one applies.
- **The default shell** is `cmd.exe`, or PowerShell if it was changed, so
  the server sends no POSIX shell to Windows. After detection, every
  command is `sb-node.exe <subcommand>`, and copying uses SFTP, which
  Windows' sshd enables by default.
- **Keeping the daemon alive (decided; Luiz left the choice to us).**
  Windows' OpenSSH puts everything a connection starts into a job that is
  closed when the connection ends, so a plain background process dies with
  the SSH connection. The decision:
  1. **A per-user scheduled task**, `Switchboard sb-node`, registered by
     sb-node for the SSH user on first connect. It is set to run "whether
     the user is logged on or not" without storing a password (the S4U
     logon type), with no trigger of its own. The server starts it on
     demand (`schtasks /run`) whenever the daemon isn't running. The Task
     Scheduler starts it outside the SSH connection's job, so it survives
     disconnects, logoffs and server restarts. It needs no admin rights
     and no password. It reaches the network normally; only Windows file
     shares, which need the user's password, are out of its reach.
  2. **Fallback**: if the task can't be registered (a policy forbids it, or
     the account lacks the "log on as a batch job" right), sb-node starts
     detached and asks to break away from the job. Where Windows allows
     that, it survives; where it doesn't, the machine shows W14.
  - **Why**: the task is the documented way to run a per-user background
    program on Windows that outlives a login. It needs no service install
    (which requires admin) and no password stored anywhere.
  - Removing the machine with **Yes** deletes the task too (§2.2).
  - [To verify in the manual check: S4U registration as a standard user on
    Windows 10 and 11.]
- **ConPTY** needs Windows 10 1809 or newer, or Server 2019. Older
  versions get "too old for Switchboard sessions".
- **Paths**: drive letters, `\` separators and case-insensitive names. Root
  checks resolve junctions and symlinks. Hidden means a leading `.` or the
  Hidden attribute. Folders are shown with `\` but stored as given.
- **Harnesses**: Claude Code, opencode and Pi all run on Windows. The probe
  uses `where`, and their status commands are the same.

macOS needs Remote Login on (System Settings > Sharing). Folders under
Documents, Desktop or Downloads may hit macOS privacy prompts that nobody
can answer over SSH. The guide says to use other roots.

## 10. The test setup

`make machines-test` (test/machines/run.sh, Go tests under the `machines`
build tag in internal/machines/itest). No real machine is touched.

- **Two machine containers** on a private Docker network, with nothing
  published to the Mac or the LAN:
  - `sb-machine-a`: Debian arm64, sshd with keys only, user `dev`, `git`,
    opencode on free models;
  - `sb-machine-b`: the same image as `root` with passwordless sudo and no
    harness (W1, W2, the no-agents state, the docs links).
- **A scratch server** on `127.0.0.1:7417`, with its own state and socket.
  It never touches the live server on 7317.
- **Scenarios**, as Go and UI tests:
  - add from the CLI and from the API, including suggestions from a test
    SSH config;
  - trust the host key;
  - the warnings that should and shouldn't show;
  - sb-node copied on first connect and skipped on the second;
  - a version bump: the old daemon keeps its session and the new one takes
    new sessions;
  - start opencode on a; a `speak` reply arrives;
  - `docker network disconnect` during output: the sessions show stale, a
    task waits, then reconnect, with every record exactly once and the task
    delivered;
  - restart the machine container: "ended: lab restarted", with the journal
    pulled back;
  - the journal cap;
  - a channel cloned, merged and deleted on a;
  - remove with No: the sessions keep running; remove with Yes and
    Delete: the folder is gone and the config too.
- The containers stand in for machines only in tests: real sessions never
  run in a container on a machine.
- Windows and macOS remotes can't be containers. They get a manual check
  (docs/manual-checklist.md) on a real machine Luiz chooses.

## 11. How it fits the isolation plan

- Where the server runs is up to whoever deploys it: in the `sb-server`
  container (docs/isolation.md) or directly on the host. Machines work the
  same either way.
- In the container, SSH goes out to LAN or Tailscale addresses, the six
  sb-node binaries ship in its image, and the key is a custom one given by
  the deployer (§3).
- Each machine is its own wall. An agent there can touch whatever its SSH
  user can, which is what §8 is for.

## 12. Open questions for Luiz

None: every question is answered. Answered and folded in:
- purpose and transport;
- credentials;
- adding a machine (CLI and API, SSH config suggestions where SSH looks,
  nothing special for containers);
- harness guidance;
- offline behaviour;
- the thin layer and how it's copied;
- which OSes (Linux, macOS, Windows);
- the machine selector;
- keys;
- the main session seeing machines;
- no containers on machines;
- where the server runs;
- removing a machine;
- keeping sb-node alive on Windows;
- fixes that need the user (§8.1).

## 13. What changed while building phase 1

Each is the closest behaviour to the design above, with the reason.

- **One socket per daemon version**: `run/sb-node-<version>.sock`, not a
  single `run/sb-node.sock`. §5.3 has an old and a new daemon running side
  by side during an upgrade, and two daemons can't listen on one path. A
  new daemon asks older ones to retire; a retired daemon exits once it has
  no live sessions and every journal record is confirmed.
- **Busy and waiting are read from the screen on the server**, as for
  local sessions (the agent's busy/ready patterns), not from status records
  in the journal. sb-node has no agent definitions, and the screen it keeps
  is what the server reads. The journal carries output, replies, the exit
  (with its code and reason) and lost-history notes. Native-session events
  are not in the journal yet (phase 2, with native sessions).
- **Channel clones on a machine** live in
  `<root>/.switchboard-channels/<repo>-<name>`, inside the root the repo is
  in, so folder checks keep the "inside a root" rule. sb-node runs clone,
  merge and remove with the same git safety flags (the code moved to
  internal/gitsafe, shared by both).
- **Remote sessions have no "attach in a terminal"** and their scrollback
  history (beyond the live screen and the log) is empty. The log of
  everything the session printed is kept on the server as for local ones.
- **The main session's machine list** is the read-only `GET /machines`
  with its own token (name, state, agents, roots, no addresses or keys),
  plus `machine.lost` / `machine.back` events in its stream. The main
  container image was not rebuilt, so no new tool was added to it yet.
- **Machine restarts are detected by boot identity**: Linux's boot_id plus
  the start time of PID 1 (so a restarted container counts as a restarted
  machine), macOS's boot time. A daemon gone without a reboot marks its
  sessions "ended: Switchboard's layer on lab stopped".
- **The probe runs on every connect**, not only when adding, so the
  warnings and the agent list stay current. `switchboard machines check`
  forces a fresh connection and probe.
- **Keys the server can't use unattended are refused at add**: a
  hardware-backed key (`*_sk`) or one with a passphrase and no agent
  holding it, with the reason. SSH runs with `BatchMode=yes`, so such a key
  could never connect.
- **W13** (sessions killed at logout) is read from `loginctl show-user`
  (Linger), logind's KillUserProcesses (busctl, then logind.conf). If none
  answers, it is listed as "can't tell".
- **The test machines run a fake harness**, a small script that prints a
  prompt, works for a while and answers with `$SWITCHBOARD_SPEAK`, instead
  of opencode: no network and no model account are needed in the test
  containers, and every scenario is deterministic. The scratch server and
  the tests run in a third container on the same internal network, so
  nothing listens on this computer at all.
- **A delivery cut short by a lost machine waits, and is never typed
  twice.** A paste to a machine carries the task's ID as a once-key:
  sb-node acknowledges a repeat without typing it again, so a task put back
  in the queue after an unanswered paste (the text may or may not have got
  there) is safe to deliver again. Text that got there without its submit
  key gets the key once the machine answers again, unless the agent is
  already working. Older daemons ignore the key (no protocol bump: the
  field is optional).
- **Windows**: sb-node builds for Windows, but its daemon answers "Windows
  machines are not supported yet"; the server shows such a machine as
  "unsupported". ConPTY, the scheduled task and W14 are phase 2.
