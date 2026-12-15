# Switchboard

A self-hosted server that runs coding-agent sessions (Claude Code today, any
terminal agent through a key file), sends them messages and collects their
answers. Luiz talks to it from the iPhone app (voice) or the `switchboard`
CLI, and a main session (Claude) drives the workers for him.

Design and plans live in OpenLinear, project "Switchboard" (TN-468 to TN-479).
How the server talks to sessions: [docs/contract.md](docs/contract.md).
Main working state, history search and memory: [docs/main-state.md](docs/main-state.md).

## Install

From a release, on macOS or Linux (details, update, uninstall and
troubleshooting: [docs/install.md](docs/install.md)):

```sh
curl -fsSL https://dist.thenets.org/switchboard/install.sh | sh
switchboard pair    # scan the QR code with the iPhone app
```

## Try it from source

Needs Go, tmux and Docker (Colima here).

```sh
make build agent-images
bin/switchboard serve &                          # port 7317 on loopback and private networks
                                                 # log: ~/Library/Logs/Switchboard/server.log (bin/switchboard logs -f)

bin/switchboard start opencode --dir ~/projects/foo --name foo
bin/switchboard send foo "what does this repo do?"
# … prints the agent's short spoken reply
```

## Sandboxed agents

Agents whose key file has `[container]` (opencode, on its free models) run
in their own Docker container, so they can run anything, or be attacked,
without touching the Mac:

- only the project folder is mounted (at `/work`), plus an outbox folder
  for replies; no home folder, keychain, SSH keys, credentials or Docker
  socket. Project folders must be inside the home folder (what Colima
  shares) and not in `~/.something` or `~/Library`;
- not root, all capabilities dropped, no-new-privileges, 1 GB memory and
  512 processes at most;
- its own Docker network (`switchboard`, bridge `sb0`, containers isolated
  from each other) whose traffic to private ranges is dropped in the Docker
  VM's firewall: the internet works, the LAN, the Mac (Colima's gateway) and
  the Switchboard server do not;
- the agent replies with `switchboard speak`, which in the image only appends
  to the outbox; the server reads it. No network path back.

The firewall rules are applied when the server starts and again before
every session; a session never starts without them.

A worker also doesn't start unless the Docker VM has 640 MiB of memory free.
An idle opencode worker holds about 250 MiB, and its first start peaks near
600 MiB. Below that the VM's kernel kills it mid-start, and opencode then
shows "No provider selected" or exits with ECONNREFUSED. Colima's default 2
GiB fits the main session and about two workers; `colima start --memory 6`
(a VM restart) fits about a dozen.

Agents without a container (the `claude` key file) are refused unless the
server runs with `--allow-host-agents`.

Not covered: the container shares the Colima VM, which by default mounts the
whole home folder. A container escape into the VM would see it; narrowing
Colima's `mounts` to `~/projects` closes that (it needs a Colima restart).

While a message runs, a prompt that needs you (a permission, a trust dialog)
is printed with the screen around it; answer with `switchboard approve foo`
or `switchboard deny foo` from another terminal. `switchboard attach foo`
opens the real terminal; detach with `C-b d`.

Other commands: `switchboard help`.

## Main session

The main session is Luiz's assistant: he talks to it, it drives workers.
It is `containers/main/main.mjs`, a Claude Agent SDK program (Claude Sonnet
5.5, no built-in tools) run like any agent, from `agents/main.toml`, in a
terminal held by the server.

```sh
make agent-images                  # also builds switchboard-main:1
bin/switchboard chat               # starts it if needed, then talk to it
bin/switchboard settings main-starts-workers ask|free
```

- **Its tools** call the switchboard CLI with a token of the `main` role: list
  sessions and agents, start a worker, send a worker a task, read its tasks or
  screen, interrupt it, and `speak` to Luiz. It can never approve, deny or
  stop anything; the server refuses, whatever the model asks for.
- **Starting workers.** By default (`ask`) a start it asks for is held as a
  session waiting on a `start` prompt, with no terminal, until Luiz approves
  it (phone, `switchboard approve`, or `/approve` in `chat`). With `free` it
  starts them itself. Only Luiz starts the main session, and only one runs.
- **Results come to it.** It follows the server's events; a worker's finished
  task, a prompt waiting on Luiz, a start or an exit is pushed into its
  conversation (one turn at a time) as a `[switchboard event]` message, and it
  tells Luiz when it matters. What it says unasked shows in the conversation
  as a reply with no request.
- **Its container** is like a worker's, with no project folder, on its own
  network (`switchboard-control`, bridge `sbc0`): the internet (the Claude
  API) plus the server's port on the Mac (`192.168.5.2:7317`, Colima's host
  address), nothing else on the LAN or the Mac. Its token (issued when it
  starts, revoked when it ends) and the Anthropic API key
  (`~/.config/switchboard/anthropic-api-key`, 0600) are mounted read-only,
  never put in argv or the environment.

## iPhone app (test build)

`ios/` is a minimal SwiftUI client: the list of sessions, each session's
messages and spoken replies, a box to send, and Approve / Deny when a prompt
waits on you. Voice: tap the mic and speak; a pause of about 1.5 seconds sends the
request (or hold the button and let go to send, or tap again to send now).
Speech framework,
on-device recognition when the language supports it, so audio stays on the
phone), and replies that arrive while a session is open are read aloud
(AVSpeechSynthesizer, a voice in the reply's language, the best installed
one: Premium, then Enhanced, then the default; download them in Settings →
Accessibility → Spoken Content → Voices; the speaker menu turns
it off and picks English or Português). It talks to the server over the local network, over TLS, after
pairing once (below); the gear menu shows the pairing and unpairs.

**Voice call** (the round voice button in chat): a hands-free conversation
with Everything, a channel, or a task. A pause sends your turn to the chat
where you started the call. Switchboard reads the reply aloud, then listens
again until you say “end call” or tap ×. Say “approve” or “deny” to answer a
permission prompt. The call keeps going with the screen locked. See
`docs/voice-call.md` for details and run `make ios-test` for the unit tests.

Speech recognition does not work in the simulator (it cannot load a
recognizer); test voice on a device. `SB_VOICE_FILE=<audio file>` in the
launch environment sends a recording through the same path as the mic.

```sh
bin/switchboard serve --lan        # loopback + this Mac's LAN/Tailscale IPs (never the Docker VM bridge)
make ios-install IOS_TEAM_ID=<team> IOS_DEVICE=<iPhone name or id>
```

## Running it for real

Started by hand, nothing restarts the server after a crash or a reboot.
Run it as a service instead (a LaunchAgent; a systemd user unit on Linux),
which also leaves the sessions running whenever it stops:

```sh
bin/switchboard doctor                  # what's missing, with the commands to fix it
bin/switchboard install --lan --dry-run # what install would do
bin/switchboard install --lan           # --takeover if a server started by hand holds the port
bin/switchboard logs -f
```

Details: [docs/production.md](docs/production.md) "Step 2: service, install, logs".

## Authentication and encryption

Every connection is TLS and every call carries a token; nothing works
without both, loopback included.

- **TLS, pinned.** `serve` keeps one P-256 key in the state directory
  (`tls-key.pem`, 0600) and makes a self-signed certificate for it on each
  start. There is no CA: clients trust the key itself, by its pin (SHA-256
  of the public point, base64url), which `serve` prints. Plain HTTP is
  refused.
- **Tokens per device.** `auth.json` holds each paired client's token as a
  SHA-256 hash only. `switchboard devices` lists them, `switchboard revoke
  DEVICE` cuts one off at once.
- **Pairing.** `switchboard pair` makes a one-time code (10 minutes, single
  use; ten wrong codes void every open code and pause claims for a minute)
  and shows a `switchboard://pair?url=…&url=…&pin=…&code=…` link as a QR
  code. The link names every address the server listens on for devices
  (LAN, tailnet, VPN; the client tries them all at once and keeps the first
  that answers) and carries the pin, so the very first connection is
  already to the right server (docs/security.md, "Pairing and connecting"). On the iPhone, scan it in the app or with the Camera app
  (the app asks before pairing, and shows the key to compare with the Mac's),
  or paste it. Another CLI: `switchboard join LINK`. The token lives in the
  iPhone's keychain (this device only) or in `~/.config/switchboard/client.json`
  (0600).
- **This Mac's CLI** needs no pairing: `serve` writes an owner token for it
  into `client.json`, since anyone who can read the state directory owns the
  server anyway.
- **Roles.** `owner` (Luiz's devices) may do everything. `main` (for the main
  session, `pair --role main`) reads everything, starts workers, sends and
  interrupts, but never approves or denies a prompt, stops a session, or
  manages devices. A host agent session gets a token derived from its session
  id that may only `speak` for that session. Container agents have no network
  path to the server at all; they reply through their outbox file.

The default includes loopback and private LAN and tunnel addresses.
Use `--addr 127.0.0.1:7317` for local access only. See
[security and pairing](docs/security.md) for address selection and the
risks of `--any-address`.

## Layout

- `cmd/switchboard`: the server (`serve`) and the CLI, in one binary.
- `internal/server`: registry, screen watcher, HTTP API.
- `internal/agent`: key files (`agents/*.toml`) and screen reading.
- `internal/host`: the terminal holder (tmux).
- `internal/client`: HTTPS client used by the CLI (pinned key, token).
- `internal/auth`: devices, tokens, pairing codes, roles.
- `internal/tlsx`: the server's TLS key and certificate, and pinning.
- `internal/host/sandbox.go`: the container sandbox; `containers/opencode`
  the worker image, `containers/main` the main session.
- `ios`: the iPhone app (`project.yml` for xcodegen, `Sources`).

`make test` runs the unit tests; they need neither tmux nor an agent.

Run `make interaction-test` to replay multi-turn agent conversations offline.
The [interaction testing plan](docs/agent-interactions.md) covers adding
sanitized incidents and checking routing, approvals, voice and recovery.
