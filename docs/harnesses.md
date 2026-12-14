# Harnesses: Claude Code, Codex CLI and opencode

A *harness* is the coding agent a worker session runs. Switchboard supports
**Codex CLI** (agent `codex`), **Claude Code** (agent `claude`) and **opencode** (agent
`opencode`). This page says how one is chosen, how a machine reports what it
has, how sign-in works (Switchboard never handles it), and how each harness's
output becomes the same steps, results and approvals (TN-488).

## 1. Choosing a harness

Luiz names one, or names none and gets the machine's default.

| Where | Named | Not named |
|---|---|---|
| Voice, to the main session | "new session on the MacBook with Claude Code" → `start_worker` with `harness: "Claude Code"`, `machine: "macbook"` | "new session on the MacBook" → no `harness`: the MacBook's default |
| The app, New session | the Harness row (Claude Code, Codex CLI, opencode) | the row starts on the chosen machine's default |
| CLI | `switchboard start claude …` or `--harness "Claude Code"` | `switchboard start --dir …` |
| API | `POST /sessions {"harness": "Claude Code", …}` (or `agent`) | neither field |

"New session on the MacBook with Codex" selects `codex`. Switchboard also
recognizes "Codex CLI", "OpenAI Codex", "codecs", "code x" and "kodex".
Other names include `claude`, `Claude Code`, `claude-code`, and the usual
mishearings ("cloud code", "clod code"); `opencode`, `open code`
(`internal/agent/harness.go`, `ResolveHarness` and `ParseHarness`). A name
Switchboard doesn't know is refused: *Switchboard has no harness called
"vim"; it has Claude Code, Codex CLI and opencode.* Channels follow the same rule
(`channel new … [--agent H]`, `create_channel` with `harness`).

The main session never picks another harness or machine on its own: if the
one Luiz named can't start, it says the server's one-line reason and stops.

## 2. The default, per machine

- **This server:** the setting `default_harness` (`switchboard settings
  default-harness claude`, or `switchboard machines default this codex`).
- **A remote machine:** its record's `default_harness` in `machines.json`
  (`switchboard machines default NAME claude`, `POST
  /machines/{name}/default-harness {"harness": "claude"}`, or Default on the
  machine's page in the app). Changing only the default doesn't reconnect the
  machine.
- **No default on that machine:** opencode (`agent.DefaultHarness`) when
  available, otherwise the first configured worker. A channel with no
  attached machine uses this server's setting.
- `switchboard machines default NAME -` clears a machine's default.

### Where local workers run

New installs use `container`. To run new workers directly on this Mac,
install a build that includes `bin/sb-relay` beside `bin/switchboard`
(`make build` builds both). As the owner, run

```sh
switchboard machines isolation this host
switchboard machines
switchboard harnesses --machine this
```

**Use host mode only for trusted work.** The worker and commands it runs
have the server user's access to all files, including `~/.ssh`, sign-ins,
and the network. There is no Switchboard container or firewall. Only the
harness's own approval prompts stand in the way, and it can allow actions
without asking.

Switch back with `switchboard machines isolation this container`. The
owner-only `POST /machines/this/isolation` accepts `{"isolation":"host"}`
or `{"isolation":"container"}`. The setting persists alongside the local
default harness and applies to new workers without a server restart.
Existing sessions keep running where they started. Stop any host sessions
you no longer want, including workers a channel could reuse. Remote
machines keep their own setup.

Host workers start in the session's project folder as the server user.
They use the CLI's normal home, configuration and sign-in. There is no
Switchboard `CODEX_HOME` override or API key helper mount. The separate
Codex login below is only for containers. No `--allow-host-agents` flag
is needed. That flag still enables custom terminal agents without a
`[container]` section.

The main session stays in its container. It is the server's control agent
with a dedicated token, network and API key. It needs no project folder
or access to your Mac account. For machine questions it calls
`list_harnesses` (`switchboard harnesses --json`) to read the current OS,
isolation, default and harness readiness from `GET /harnesses`. It asks a
worker on the target machine to check, preferring an existing session or
channel there. Remote workers run directly on their machine.

### Before sending on iPhone

Chat shows the main session's harness and the default for new work on
this server. A channel and its New task sheet show the channel's worker.
If the current machine default differs, it appears alongside the worker,
for example **Claude Code · Default: Codex CLI**. Changing a default keeps
existing channels on their original worker. New session starts on the
selected machine's default and shows the selected harness as you change it.

The owner-only `GET /harness-preview` returns `worker` and `default` for
Chat. Add `?channel=ID` for a channel. Each has `name`, `display` and,
when known, `model`. Local entries include `isolation`, shown as **on this Mac** or **in a container**. The owner's `GET /harnesses` also includes known
models for the New session picker.

The bundled main agent sets `[container].main_model` to the Claude Agent
SDK program's existing default, `claude-sonnet-5-5`. Switchboard passes it
as `SWITCHBOARD_MAIN_MODEL` at launch. A custom main key file without that
setting leaves model selection to the image and the preview omits it.
For workers the preview uses an explicit `--model` or `-m` in a direct
harness command. It omits the model when a local structured relay may
replace that command or the harness chooses its own model.

## 3. Installed and signed in

`GET /harnesses` (`?machine=NAME`, `this` for the server; `switchboard
harnesses`) answers, per machine and harness: `installed` (and the version),
`signed_in` (`yes`, `no`, `can't tell`, `not needed`), `ready`, `default`,
and when not ready a one-line `message` and the harness's docs `link`.
Nothing reads a secret's value:

- **Remote machine:** sb-node's probe (`internal/node/probe.go`) finds the
  binary on the SSH user's PATH and runs its status command, keeping only
  the yes/no: `claude auth status` (its `loggedIn` field) and `opencode auth
  list`. For Codex it checks for a regular file at `~/.codex/auth.json`
  in the machine user's home. It never runs a Codex login command.
  `switchboard machines check NAME` probes again.
- **This server, in a container (the default):** installed means the image is
  built (`make agent-images`). opencode needs no sign-in (it uses free models,
  `sign_in = "not_needed"` in `opencode.toml`); Claude Code's container is
  signed in when this server has its API key file (§4, option D):
  `signed_in: yes` when `~/.config/switchboard/claude-api-key` exists and
  isn't empty (only its existence and size are checked), `no` otherwise.
  Codex reports signed in when `auth.json` is a regular file in the dedicated
  container home (§4). This check cannot detect expired tokens.
- **This server, on the host** uses the executable on the server's PATH
  and its `--version`. For a LaunchAgent with a short PATH, probes and
  workers also search `~/.local/bin`, `~/.opencode/bin`, `/opt/homebrew/bin`,
  `/usr/local/bin`, `/usr/bin` and `/bin` in that order. Put other install
  directories on the service PATH. Switchboard runs
  [`codex login status`](https://developers.openai.com/codex/cli/reference/),
  [`claude auth status`](https://code.claude.com/docs/en/cli-reference)
  or `opencode auth list`. It keeps only the sign-in result for 30 seconds.
  Unrecognized status is **can't tell**. opencode can use free models
  even with zero credentials. Switchboard never opens host credential files.

A start that can't work is refused before anything is created, with the line
that says why:

- *Claude Code isn't installed for luiz on lab.*
- *Claude Code is installed on lab but not signed in for luiz: sign in to it
  there, then check the machine again.*
- *Claude Code isn't installed on this server: its image
  switchboard-claude:2.1.346-relay3 isn't built (make agent-images).*
- *Claude Code isn't signed in on this server: its sessions run in
  containers, and Switchboard never carries a login into them. Put an
  Anthropic API key in ~/.config/switchboard/claude-api-key (0600)
  to sign them in, …*

## 4. Sign-in: never Switchboard's

Set up each harness by hand where it runs. Switchboard never runs a login
or reads the contents of a harness credential.

- **Remote machines:** the session runs as the SSH user through sb-node, so
  the harness uses that user's own login. Nothing crosses from the server.
- **This server (containers):** a worker sees `/work`, the session's
  outbox and its harness-specific mount below. opencode needs no login. Claude Code's login on the Mac
  lives in the macOS Keychain, which a Linux container can't reach, and
  Switchboard never reads or passes it. Claude Code in a container signs in
  with **an Anthropic API key file on this Mac** instead (option D below,
  chosen by Luiz), set up by hand like the main session's key: machine
  setup, not a Switchboard login.

### Codex CLI in a container on this server

Give Switchboard containers a separate ChatGPT login. Run this once by
hand on the server host and follow the device-code prompt.

```sh
mkdir -m 700 -p ~/.config/switchboard/codex && CODEX_HOME=~/.config/switchboard/codex codex login --device-auth
```

In `codex.toml`, `[container] codex_home = "codex"` selects a directory
relative to the Switchboard config directory. An absolute path also works.
Keep the directory private (mode `0700`). For a custom path, use it in
both places in the command. If `auth.json` is missing, `switchboard harnesses`
and `switchboard doctor` show the command for the configured directory.

Switchboard mounts that directory read-write at `/home/node/.codex`, the
image's `CODEX_HOME`. Codex can replace `auth.json` there during refresh.
The Mac's own Codex home stays untouched. Never copy its login into the
container home because both copies would compete for the same rotating
refresh token.

Use only trusted projects. Codex workers and the commands they run can
read and change the shared login and any worker state Codex writes in
this directory. Keep unrelated files out of it. Remote machines use
their own login directly and require no mount setup.

After building the images and deploying the updated server, check that
Codex is ready before changing the Mac default.

```sh
switchboard harnesses --machine this
switchboard machines default this codex
switchboard start --dir "$PWD"
```

### Claude Code on this server: the API key file (option D, built)

`claude.toml` names the file: `[container] api_key_file = "claude-api-key"`,
a path relative to `~/.config/switchboard` (or absolute). When it exists and
isn't empty, every Claude Code container gets it mounted **read-only** at
`/run/anthropic/api-key` (symlinks resolved first), and the image's managed
settings (`/etc/claude-code/managed-settings.json`) have Claude Code read it
with `apiKeyHelper: cat /run/anthropic/api-key`, in the terminal and in
`sb-relay claude` alike. The key is never in argv, the environment, a log or
`raw.jsonl`; Switchboard only checks that the file is there. Without it
nothing changes: `signed_in: no`, and starts are refused with the line in §3,
which names the file.

Setting it up (on the Mac, once; the key typed at a hidden prompt):

```sh
( umask 077; read -rs -p "Anthropic API key: " k; printf '%s' "$k" > ~/.config/switchboard/claude-api-key; unset k; echo )
switchboard harnesses   # this: Claude Code, signed in yes, ready yes
```

No restart is needed: readiness and the mount are checked at each start.
The agent, and anything it runs, can read the key (`cat
/run/anthropic/api-key`), as with any API key a harness uses; it bills per
token. Removing the file signs new sessions out.

### Options for Claude Code on this server

Host mode and the container key file are both supported.

| Option | How | Cost |
|---|---|---|
| A. This Mac as a machine | `switchboard machines add macbook --host 127.0.0.1 --user luiz …`: sessions run through sb-node as luiz, with his Keychain login | No container: the agent has his whole account (W6 warns). Keychain access from an SSH login needs a real test. |
| B. Host worker | `switchboard machines isolation this host` | Structured mode with full account access |
| C. A login volume | Luiz runs `claude /login` by hand inside a throwaway container on a named Docker volume; the claude image mounts that volume | The agent (and anything it runs) can read the token; Switchboard would be passing a credential into containers |
| D. An API key file (**built**, above) | `~/.config/switchboard/claude-api-key`, mounted read-only at `/run/anthropic/api-key`, like the main session's `anthropic-api-key` | The agent (and anything it runs) can read the key; it bills per token |

## 5. A test machine signed in with an API key (by hand)

On the test machine, as the SSH user Switchboard connects as. The key is
typed once, never echoed, and stays in one file only that user can read.
Nothing here goes through Switchboard.

```sh
# 1. Claude Code, the pinned version (skip if `claude --version` says 2.1.346).
npm install -g @anthropic-ai/claude-code@2.1.346

# 2. The key, typed at a hidden prompt, into a 0600 file.
mkdir -p ~/.config/anthropic && chmod 700 ~/.config/anthropic
( umask 077; read -rs -p "Anthropic API key: " k; printf '%s' "$k" > ~/.config/anthropic/api-key; unset k; echo )

# 3. Claude Code reads it through apiKeyHelper. If ~/.claude/settings.json
#    already exists, add the "apiKeyHelper" line to it by hand instead.
mkdir -p ~/.claude
[ -e ~/.claude/settings.json ] || printf '{\n  "apiKeyHelper": "cat ~/.config/anthropic/api-key"\n}\n' > ~/.claude/settings.json

# 4. Run claude once, by hand, in a project folder: finish its first-run
#    questions (theme, trust this folder), then /exit.
claude

# 5. Signed in? (prints the state, not the key)
claude auth status | grep -i loggedin
```

Then, from the Mac:

```sh
switchboard machines check <test-machine>
switchboard harnesses --machine <test-machine>   # Claude Code: signed in yes, ready yes
switchboard machines default <test-machine> claude
```

## 6. Adapters: the same steps, results and approvals

All three local harnesses use structured mode by default. Host workers
always use the native relay. The default avoids stopping a whole turn
for a batch of routine commands (TN-514).

- **Codex**, on the host and in a container, starts with `on-request`,
  `workspace-write` and network access. It can work in the project and
  request escalation when it needs more access.
- **Claude Code** on the host uses `acceptEdits` with local settings.
  Claude decides which shell commands need approval. Its classifier-based
  [auto mode](https://code.claude.com/docs/en/permission-modes) can deny
  an action itself. Using `acceptEdits` keeps prompts available over stdio.
- **OpenCode** on the host keeps its own [permission rules](https://opencode.ai/docs/permissions/).
  The relay adds prompts for outside directories and common destructive
  shell patterns including `rm`, `sudo`, hard resets, cleans and force pushes.
  These patterns cannot detect every dangerous command.

For stricter review on one server, copy the full agent definition to
`~/.config/switchboard/agents/<name>.toml` and set
`ask = ["bash", "edit", "webfetch"]` under `[structured]`. Restart the
server and start a new worker. Host Claude uses manual mode with explicit
ask rules for the selected tools. OpenCode asks for the selected actions.
Codex treats any nonempty list as strict mode for the entire thread.

Each pending permission appears in the session and in Needs you. The
owner's call asks about each request individually. Clients send the
URL-encoded `permissions[].request` as `?request=...` on approve or deny.
A stale ID or an untargeted answer with several requests waiting fails.

Both the native and
container versions of `sb-relay` write `raw.jsonl`. The server
folds it into the common items (docs/native-sessions.md §3.3) with
`native.NewAdapter(harness)`. On a remote machine all run in the terminal,
as before.

**Codex CLI** uses `sb-relay codex` and the
[Codex app-server](https://developers.openai.com/codex/app-server/)
stdio protocol. One persistent thread handles successive `turn/start`
requests. On recovery the relay uses `thread/resume` with the saved
`threadId` and the replacement worker's sandbox and tool paths. Older
ephemeral threads have no saved conversation and restart fresh. Item events provide assistant text, reasoning summaries, plans,
commands with output and exit status, and file changes with diffs.
`turn/completed` supplies success, failure or interruption. Stop sends
`turn/interrupt`. Account notifications and initialization replies are
excluded from the journal.

With the built-in `ask = []`, the relay enables network access through
`thread/start` using `config.sandbox_workspace_write.network_access`.
A nonempty `ask` selects the CLI's untrusted policy with a read-only
sandbox for the whole thread. Codex decides which actions require review.
Command and file approval requests become the same approval cards as the
other harnesses. Answers return `accept` once or `decline` with the
original RPC ID.

| | opencode | Claude Code |
|---|---|---|
| Relay | `sb-relay opencode`: `opencode serve` and its SSE | `sb-relay claude`: `claude -p --input-format stream-json --output-format stream-json --verbose --include-partial-messages --permission-prompt-tool stdio --setting-sources project` |
| Text, thinking | message parts | `stream_event` deltas, then `assistant` |
| Tool calls | `tool` parts | `tool_use` blocks and their `tool_result`; Edit/Write/MultiEdit diffs from `structuredPatch` |
| Approvals | `permission.asked` → reply | `control_request can_use_tool` → `control_response` allow (with the input) or deny; Edit approvals show the proposed diff |
| Background jobs, subagents | job and child-session events | `task_started`/`task_progress`/`task_notification`, the Agent tool (`stop_task` stops a job) |
| Turn end | `session.idle` | `result` (an error result becomes an error item and fails the task) |
| Interrupt | abort | `control_request interrupt` |

The relay drops Claude's `control_response` lines, so the account details in
its initialize answer never reach `raw.jsonl`. In a container with an empty `ask`,
Claude runs with `--permission-mode bypassPermissions` (the container is the
boundary, as for opencode).

Tests replay recorded streams with no secrets
(`internal/native/testdata/claude-*.jsonl`, `opencode-*.jsonl`).

## 7. Images

`make agent-images` builds `switchboard-codex:0.177.4-relay1` from
`containers/codex` with Node 22, pinned `@openai/codex@0.177.4`, the same
`sb-relay` and identical `switchboard` script (speak, plan, step, notes,
history). `make agent-images-push` publishes both architectures. Recreate
the main session with `switchboard-main:3` for the updated voice instructions.


`containers/claude` (`make agent-images`, or `make claude-image`): node 22,
`@anthropic-ai/claude-code@2.1.346` (`CLAUDE_VERSION` in the Makefile),
`sb-relay` and the `switchboard` speak shim, user `node`, auto-update and
non-essential traffic off, onboarding marked done, no credentials; managed
settings with `apiKeyHelper` reading `/run/anthropic/api-key` (§4). Tag:
`switchboard-claude:2.1.346-relay3`. It runs like opencode's: one container
per session, the project at `/work`, the worker network.

## 8. Limits

- Structured workers resume saved conversations within the same isolation.
  Switching between the Mac and a container starts fresh because the
  harnesses use separate profiles and project paths. A terminal without a
  relay restarts its command in the same folder.
- Remote sessions use terminal mode for all three harnesses.
- Pi is not a harness yet.
