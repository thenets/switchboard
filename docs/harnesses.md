# Harnesses: Claude Code and opencode

A *harness* is the coding agent a worker session runs. Switchboard supports
two, equally: **Claude Code** (agent `claude`) and **opencode** (agent
`opencode`). This page says how one is chosen, how a machine reports what it
has, how sign-in works (Switchboard never handles it), and how each harness's
output becomes the same steps, results and approvals (TN-488).

## 1. Choosing a harness

Luiz names one, or names none and gets the machine's default.

| Where | Named | Not named |
|---|---|---|
| Voice, to the main session | "new session on the MacBook with Claude Code" → `start_worker` with `harness: "Claude Code"`, `machine: "macbook"` | "new session on the MacBook" → no `harness`: the MacBook's default |
| The app, New session | the Harness row (Claude Code, opencode) | the row starts on the chosen machine's default |
| CLI | `switchboard start claude …` or `--harness "Claude Code"` | `switchboard start --dir …` |
| API | `POST /sessions {"harness": "Claude Code", …}` (or `agent`) | neither field |

Any spelling works: `claude`, `Claude Code`, `claude-code`, and the usual
mishearings ("cloud code", "clod code"); `opencode`, `open code`
(`internal/agent/harness.go`, `ResolveHarness` and `ParseHarness`). A name
Switchboard doesn't know is refused: *Switchboard has no harness called
"vim"; it has Claude Code and opencode.* Channels follow the same rule
(`channel new … [--agent H]`, `create_channel` with `harness`).

The main session never picks another harness or machine on its own: if the
one Luiz named can't start, it says the server's one-line reason and stops.

## 2. The default, per machine

- **This server:** the setting `default_harness` (`switchboard settings
  default-harness claude`, or `switchboard machines default this claude`).
- **A remote machine:** its record's `default_harness` in `machines.json`
  (`switchboard machines default NAME claude`, `POST
  /machines/{name}/default-harness {"harness": "claude"}`, or Default on the
  machine's page in the app). Changing only the default doesn't reconnect the
  machine.
- **Neither set:** the server's default; and when that is unset, opencode
  (`agent.DefaultHarness`).
- `switchboard machines default NAME -` clears a machine's default.

## 3. Installed and signed in

`GET /harnesses` (`?machine=NAME`, `this` for the server; `switchboard
harnesses`) answers, per machine and harness: `installed` (and the version),
`signed_in` (`yes`, `no`, `can't tell`, `not needed`), `ready`, `default`,
and when not ready a one-line `message` and the harness's docs `link`.
Nothing reads a secret's value:

- **Remote machine:** sb-node's probe (`internal/node/probe.go`) finds the
  binary on the SSH user's PATH and runs its status command, keeping only
  the yes/no: `claude auth status` (its `loggedIn` field) and `opencode auth
  list`. `switchboard machines check NAME` probes again.
- **This server, in a container (the default):** installed means the image is
  built (`make agent-images`). opencode needs no sign-in (it uses free models,
  `sign_in = "not_needed"` in `opencode.toml`); Claude Code's container is
  signed in when this server has its API key file (§4, option D):
  `signed_in: yes` when `~/.config/switchboard/claude-api-key` exists and
  isn't empty (only its existence and size are checked), `no` otherwise.
- **This server, on the host** (`serve --allow-host-agents` and a key file
  without `[container]`): the binary on PATH and the same status command.

A start that can't work is refused before anything is created, with the line
that says why:

- *Claude Code isn't installed for luiz on lab.*
- *Claude Code is installed on lab but not signed in for luiz: sign in to it
  there, then check the machine again.*
- *Claude Code isn't installed on this server: its image
  switchboard-claude:2.1.346-relay2 isn't built (make agent-images).*
- *Claude Code isn't signed in on this server: its sessions run in
  containers, and Switchboard never carries a login into them. Put an
  Anthropic API key in ~/.config/switchboard/claude-api-key (0600)
  to sign them in, …*

## 4. Sign-in: never Switchboard's

Switchboard never stores, copies or passes a credential to a harness. Each
harness uses the login of the machine it runs on, set up there by hand.

- **Remote machines:** the session runs as the SSH user through sb-node, so
  the harness uses that user's own login. Nothing crosses from the server.
- **This server (containers):** a container sees only `/work` and the
  session's outbox. opencode needs no login. Claude Code's login on the Mac
  lives in the macOS Keychain, which a Linux container can't reach, and
  Switchboard never reads or passes it. Claude Code in a container signs in
  with **an Anthropic API key file on this Mac** instead (option D below,
  chosen by Luiz), set up by hand like the main session's key: machine
  setup, not a Switchboard login.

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

D is built; the others stay possible. Each changes the isolation or the
credential rule:

| Option | How | Cost |
|---|---|---|
| A. This Mac as a machine | `switchboard machines add macbook --host 127.0.0.1 --user luiz …`: sessions run through sb-node as luiz, with his Keychain login | No container: the agent has his whole account (W6 warns). Keychain access from an SSH login needs a real test. |
| B. Host agent | `serve --allow-host-agents` and a user key file `~/.config/switchboard/agents/claude.toml` without `[container]` | No container; terminal mode only |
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

Both harnesses run in structured mode in a container on this server: `sb-relay`
inside the container talks to the harness and writes `raw.jsonl`; the server
folds it into the common items (docs/native-sessions.md §3.3) with
`native.NewAdapter(harness)`. On a remote machine both run in the terminal,
as before.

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
its initialize answer never reach `raw.jsonl`. Without `ask` in the key file
Claude runs with `--permission-mode bypassPermissions` (the container is the
boundary, as for opencode).

Tests replay recorded streams with no secrets
(`internal/native/testdata/claude-*.jsonl`, `opencode-*.jsonl`).

## 7. The image

`containers/claude` (`make agent-images`, or `make claude-image`): node 22,
`@anthropic-ai/claude-code@2.1.346` (`CLAUDE_VERSION` in the Makefile),
`sb-relay` and the `switchboard` speak shim, user `node`, auto-update and
non-essential traffic off, onboarding marked done, no credentials; managed
settings with `apiKeyHelper` reading `/run/anthropic/api-key` (§4). Tag:
`switchboard-claude:2.1.346-relay2`. It runs like opencode's: one container
per session, the project at `/work`, the worker network.

## 8. Limits

- A container restart starts a new Claude conversation (no `--resume` yet);
  a server restart doesn't (the journal is re-read).
- Remote sessions are terminal-mode for both harnesses.
- Pi is not a harness yet.
