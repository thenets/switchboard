# Remote machines over SSH

Status: **design only, waiting for Luiz's review. Nothing here is built.**

## 0. What Luiz decided

These come from his own words on the 2026-12-12 call, and the design is
built around them:

- **Purpose: compute.** One server is the single control point. The phone,
  the main session, the inbox, the task list and the floating cards all stay
  there. Other machines add computing power, or separate places to work in
  ("a hub for additional computing or for other type of environments where
  they would have isolated work").
- **Transport: SSH.** The server connects out to each machine with SSH. A
  machine runs nothing of ours that listens for connections.
- **The user sets it up, never the agent.** Luiz plans, adds and configures
  each machine: host, user, key, folders. The main session and the workers
  get no tool that adds, edits or removes a machine. They may only *use* a
  machine Luiz has already added.
- **Warn, don't block.** Luiz may connect however he wants, as root
  included. Switchboard names the risk in plain words, and if he goes ahead,
  it works. The warnings are in §7.
- **No credentials are exchanged.** Each machine uses whatever harness,
  account and login are already set up there for that SSH user. For
  example, the server may run opencode while a remote runs Claude Code on a
  different Claude account. Switchboard never copies the API key, a harness
  login or any other credential to a machine, and never brings one back.

## 1. The shape in one picture

```
 iPhone ──TLS── server (Mac, later the sb-server container)
                 │  registry, inbox, tasks, main session, the Haiku features
                 │
                 ├── local tmux        sessions "on this server" (today's path)
                 │
                 ├── ssh ── machine "lab"     tmux -L switchboard, sessions sb-<id>
                 │                            the harnesses and logins already there
                 └── ssh ── machine "gpu-box" ...
```

- A **machine** is a record on the server: a name, an SSH target, the key
  to use, the folders sessions may work in, and the agents found there.
- A **session** gains one field, `machine` (empty means this server). Its
  tmux session, harness process and files all live on that machine.
- The server reaches a machine only through one SSH connection per machine,
  shared by every command (OpenSSH `ControlMaster`), so a check or a
  keystroke doesn't pay for a new handshake.

## 2. Adding a machine (the app)

The flow lives in a new **Machines** screen, reached from Settings (and
later from the access sheet). Only the owner token can use it; the main
session's role cannot.

1. **Add machine** opens a sheet with:
   - **Name**: a short label shown on cards ("lab"). Lowercase, like a
     channel name.
   - **Address**: host or IP, and port (default 22).
   - **User**: the SSH user.
   - **Key**: either the server's own key (the default, see §3) or a key
     the user brings.
2. **Show the server's public key.** The sheet shows one line,
   `ssh-ed25519 AAAA… switchboard@<server>`, with **Copy** and **Share**
   buttons, and says: "Add this line to `~/.ssh/authorized_keys` for
   `<user>` on `<host>`." The server never logs in with a password, so it
   never asks for one and never stores one.
3. **Test the connection.** Before logging in, the server fetches the
   machine's host key (`ssh-keyscan`). It records nothing yet and shows the
   fingerprint: "The machine says it is `SHA256:…`. Is that
   right?" On **Trust**, the key is pinned in the server's own
   `known_hosts` for machines (§3). A later change of the key stops the
   connection, with the old and new fingerprints and a **Trust the new
   key** button (§7, W8).
4. **Look around.** With a trusted connection, the server runs one
   read-only probe script (§4) and shows the result as a checklist:
   - the OS and CPU (`uname -sm`), memory, and free disk in the home folder;
   - each tool, found or missing: `tmux`, `git`, `opencode`, `claude`,
     `pi`, `docker`;
   - for each harness found, whether it looks logged in (it reads, never
     prints, the harness's own status command; §5);
   - the risk checks from §7: root, passwordless sudo, the docker group,
     the address being public.
5. **Folders.** The user adds one or more **roots** on that machine (for
   example `~/work`). Sessions may use folders strictly inside a root, with
   the same rule as on the server (`CheckProjectDir`: not the root itself,
   nothing hidden, symlinks resolved on the machine). The default
   suggestion is `~/switchboard-work`, which the guide can create (§4).
6. **Save.** The machine shows in the list with its state (§6) and the
   warnings that apply, each one with a short "why" and a **Got it** that
   hides it for that machine until something changes.

Editing a machine uses the same sheet. **Remove** asks first. It stops
using the machine but never touches anything on it: sessions there keep
running in their tmux until the user stops them. The sheet says so.

## 3. The SSH key and where it lives

- **The server's own key (default).** The server makes one ed25519 key the
  first time a machine is added:
  - today: `~/.local/state/switchboard/ssh/id_ed25519`, mode 0600, with a
    0700 folder;
  - after the isolation move (docs/isolation.md 2.7): `/state/ssh/`, owned
    by the `sb` user, so the `agent` user that runs workers cannot read it.

  Only its public half is ever shown. One key serves every machine, which
  keeps the flow to one line to paste. A per-machine key is open question 3.
- **A key the user brings.** For someone whose machine only takes a
  particular key. The app can't safely carry a private key, so it is added
  from the Mac only:
  `switchboard machines add lab --key ~/.ssh/lab_ed25519`. The server copies
  it into its own folder (0600) and never shows it again. A key with a
  passphrase is refused, with that reason: there is nobody to type it.
- **The Mac's own SSH setup is never used.** The server runs `ssh` with
  `-F /dev/null` (it ignores `~/.ssh/config`), its own `known_hosts` file,
  `-o IdentitiesOnly=yes -i <its key>`, `-o BatchMode=yes` (it never
  prompts), and `-o ForwardAgent=no`. So Luiz's hardware key, his Forgejo
  deploy key and his agent are never offered or forwarded to a machine.
- **Pinned host keys**: `…/ssh/known_hosts`, written only by the **Trust**
  step in §2.

## 4. What a machine needs, and the guide

The server never installs software on a machine. The user installs it,
guided by the probe's checklist. Each missing item has a **How to install**
line for the OS it found, for example `sudo apt install tmux git` or
`brew install tmux`. For a harness, the link is its own install page.

| Needed | Why | Without it |
|---|---|---|
| A POSIX shell, `ssh` login with a key | everything | can't add the machine |
| `tmux` 3.2 or newer | sessions live in tmux, as on the server | can't add the machine |
| at least one harness: `opencode`, `claude` or `pi` | the session's agent | the machine is added, with no agents to offer |
| `git` | channels on a repo, and the git rows in the folder picker | plain folders only |
| `docker` (optional) | running a session in a container there (open question 5) | sessions run directly as the user |

**The one thing Switchboard writes on a machine** is a folder,
`~/.switchboard/`, with:

- `speak`: a small POSIX `sh` script (about 20 lines, shown in full in the
  guide) that does what `switchboard speak` does in a container: it appends
  one JSON line to the session's outbox file. A remote needs no
  `switchboard` binary at all.
- `sessions/<id>/`: each session's outbox, terminal log and (for native
  sessions) `raw.jsonl` / `in.jsonl`.

Writing it is a step the user taps in the guide (**Set up ~/.switchboard**),
with the file list shown first. It is never done silently. The suggested
work root `~/switchboard-work` is the same kind of opt-in step.

## 5. Credentials: none are exchanged

Luiz's decision, in full: each machine uses whatever is set up there for
that SSH user.

- **Harness logins stay where they are.** A session on "lab" runs `claude`
  as lab's user, so it uses lab's Claude account, its plan and its limits.
  A session on the server uses the server's. Two machines on two Claude
  accounts is fine and expected.
- **The Anthropic API key never leaves the server.** The Haiku features
  (titles, voice cleanup) and the main session keep running on the server
  only, with its key. Nothing in a remote session's environment carries the
  key, the owner token or another session's token.
- **The probe never reads secrets.** To say whether a harness looks logged
  in, it runs the harness's own status command (for example
  `claude auth status`) and keeps only "yes", "no" or "can't tell". It never
  reads, prints or copies a token file.
- **Git on a machine uses that machine's git setup.** If the SSH user can
  push somewhere, so can its agents. This is one of the warnings (§7, W10).
- **The session's reply path carries no credential.** A remote agent
  replies by running `~/.switchboard/speak`, which writes to a file. The
  server reads that file over its SSH connection. Nothing on the machine
  can call the server's API: there is no tunnel back and no token to use.

## 6. Sessions on a machine

**Picking a machine**

- **The New session sheet** gets a **Machine** row above **Folder**. The
  default is "This server". Choosing a machine changes:
  - the folder picker, which lists that machine's roots (via `GET
    /folders?machine=lab`, read over SSH);
  - the agent menu, which lists only the harnesses the probe found there.
- **The New channel sheet** gets the same row. A channel belongs to one
  machine, and its clone is made on that machine
  (`<root>/.switchboard-channels/<name>`). Merge and delete run git there,
  through the same safety flags as on the server.
- **The main session** may pass `machine` when it asks to start a worker,
  naming a machine Luiz already added, and the approval card shows the
  machine ("Start opencode on **lab** in `~/work/api`?"). It has no tool to
  list secrets, add a machine or change one. Whether it may choose a machine
  on its own, or only when Luiz names one, is open question 1.
- **Cards and lists** show the machine as a small label next to the folder
  ("lab · api") when it isn't this server.

**How a session runs there**

- The server runs `tmux -L switchboard new-session -d -s sb-<id> …` over
  the machine's SSH connection: the same `Tmux` code as today, with `ssh
  <machine> --` in front of every tmux command. The `host` interface gets an
  SSH implementation, and the rest of the server stays as it is.
- The harness starts in the chosen folder, as the SSH user, with
  `SWITCHBOARD_SPEAK=~/.switchboard/speak` and the session's outbox path in
  its environment.
- Screens, keys and paste go through the same connection. The outbox and
  native-session files are read by offset over SSH, so a reconnect picks up
  exactly where it stopped.
- Native sessions (docs/native-sessions.md) work the same way: the relay's
  files just live on the machine.

**Offline**

A machine has one of these states, shown on its row and on its sessions'
cards:

| State | Meaning | What the user sees |
|---|---|---|
| online | connection up, last check under 30 s ago | nothing extra |
| connecting | first try, or retrying after a drop | a small spinner on the label |
| offline | no answer (backoff: 5 s, then up to every 60 s) | "lab is offline" on its cards; New session greys it out |
| key refused | the server's key isn't accepted | "lab doesn't accept the key", with the public key to paste again |
| host key changed | the pinned key doesn't match | a stop, with both fingerprints and **Trust the new key** |

- **Sessions keep running while the machine is unreachable.** They live in
  that machine's tmux, so a network drop or a server restart doesn't stop
  them. On reconnect, the server re-reads each session's state, screen and
  outbox from the saved offsets.
- **Tasks sent to a session on an offline machine** wait in its queue, with
  "waiting for lab". They are sent when it comes back, or fail after a
  limit the user can see (open question 6).
- **Starting a session on an offline machine** is refused with the reason.
  It doesn't wait silently.
- **The machine is never woken or changed** by the server: no Wake-on-LAN,
  and no edits to its SSH config.

## 7. Risk warnings

Each is a sentence on the machine's row and in the add flow, with **Got
it**. None of them blocks anything except W8, and the user can clear even
that one with **Trust the new key**.

| # | When | What the warning says |
|---|---|---|
| W1 | user is `root` | "Agents here run as root: they can change or delete anything on this machine. A normal user is safer." |
| W2 | `sudo -n true` succeeds | "This user has sudo without a password, so its agents do too." |
| W3 | user is in the `docker` group | "This user can run Docker, which is as good as root on this machine." |
| W4 | a root is `~`, `/`, or holds the home folder | "Sessions could reach every file in this user's home." |
| W5 | the address is a public IP or name (not private, Tailscale or `.local`) | "This machine is on the public internet. Prefer a LAN or Tailscale address." |
| W6 | the address resolves to this Mac or the server itself | "This is the machine the server runs on: sessions here bypass the server's container." |
| W7 | first connection | "Check that this fingerprint is the machine's before you trust it." |
| W8 | pinned host key changed | "The machine's identity changed. This can be a reinstall, or someone in the middle. Connection stopped." (stops until trusted) |
| W9 | a harness found runs with all permissions by default (its config allows every tool) | "Agents here won't ask before running commands or editing files." |
| W10 | the probe sees git credentials or an SSH key for the user (`~/.ssh/id_*`, a credential helper) | "Agents here can push with this user's git access." |
| W11 | a key the user brought (§3) | "This key now lives on the server too. Use one made for Switchboard, not your everyday key." |
| W12 | port 22 open with password login allowed (`ssh -G` / the probe can tell) | "This machine also takes passwords over SSH. Keys only is safer." |

Each check is read-only, and an unknown result shows "can't tell", never a
false "safe".

## 8. Server API and storage (for when it is built)

- `machines.json` in the state folder: name, host, port, user, key
  ("server" or a file name), roots, pinned host key, agents found, last
  probe, acknowledged warnings. No secrets: the keys are separate files.
- Owner-only routes:
  - `GET /machines`;
  - `POST /machines` (add);
  - `POST /machines/{name}` (edit);
  - `DELETE /machines/{name}`;
  - `POST /machines/{name}/check` (run the probe again);
  - `POST /machines/{name}/trust` (pin the shown host key);
  - `POST /machines/{name}/setup` (create `~/.switchboard`).

  The main session's role may only read a machine's name, state and agents.
- `GET /folders?machine=` and the `machine` field on `POST /sessions` and
  `POST /channels`.
- CLI: `switchboard machines ls | add | rm | check`.

## 9. The test setup (described, not built)

Built only after Luiz has reviewed this doc. No real machine is touched.

- **Two machine containers** on a private Docker network, with no port
  published to the Mac or the LAN:
  - `sb-machine-a`: Debian, `sshd` with keys only, a normal user `dev`,
    `tmux`, `git` and `opencode`, using its free models;
  - `sb-machine-b`: the same image, logged in as `root`, with passwordless
    sudo and a public-looking address alias, to trigger W1, W2 and W5. It
    has no harness, to test the "no agents" state.
- **A scratch server** on `127.0.0.1:7417`, with its own state folder and
  tmux socket, as the New channel agent used. It is never the live server
  on 7317.
- **Scenarios**, each an automated Go or UI test:
  - add both machines and trust the keys;
  - the warnings that should and shouldn't show;
  - start opencode on `sb-machine-a` and see a reply arrive through `speak`;
  - `docker pause` the machine to see offline, a queued task and reconnect,
    with the reply after reconnect still arriving once;
  - rebuild a machine to change its host key, and see W8 stop the
    connection;
  - a channel cloned on the machine, merged and deleted;
  - remove the machine, and check that its sessions keep running there.

## 10. How it fits the isolation plan

- When the server moves into the `sb-server` container, SSH goes out from
  that container. The machines' addresses need to be reachable from it
  (LAN or Tailscale), which the container's network allows by default.
  This doesn't widen what the container can reach on the Mac.
- The server's machine key sits with the rest of its state, out of the
  workers' reach (isolation.md level 2).
- A machine is its own wall. What an agent there can touch is whatever that
  SSH user can touch, which is why §7 exists.

## 11. Open questions for Luiz

1. **Main session and machines:** may the main session pick a machine on
   its own (say, the least busy one), or only when you name it? Either
   way, starting still needs your OK on the card.
2. **Which OSes:** Linux and macOS machines only for now? Windows over SSH
   would need a different shell and no tmux.
3. **One key or one per machine:** one server key for every machine (the
   default here, one line to paste), or a separate key per machine, so
   removing one machine's access never affects the others?
4. **Who can see machines:** only the owner token, or also the main session's
   role (names, states and agents only, never keys)?
5. **Docker on a machine:** should a session on a machine that has Docker
   be able to run in a container there, as opencode does on the server
   today? Or always directly as the user, since you chose power over
   per-session containers?
6. **Tasks for an offline machine:** wait until it's back (how long?), or
   fail right away so the main session can pick another machine?
7. **The Mac as a machine:** once the server runs in its container, should
   the Mac itself be addable as a machine over SSH (with W6 shown)? That
   would bring back direct access to your real files, which the container
   move takes away.
