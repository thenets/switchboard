# Native worker sessions: plan

Luiz's ask (voice, 2026-12-12):

> "Can we hook into some harnesses like Claude Code, Open Code, Pi, and then
> present all the text instead of showing the terminal emulator? something
> native inside the iPhone?"
>
> "create a plan for this. and add a fallback. So for example, if in the
> future I added some harnesses that does not support a way to stream the data
> like a JSON, uh, then we can just use the terminal emulator. Uh, otherwise,
> just render stuff the way it is right now. So let's adapt all the content to
> use the the the known terminal stuff, just showing the text directly."
>
> "also consider things like running processes in background, and running
> [sub]agents. So try to also integrate this type of data."

This is a plan only. It changes no code. Facts about the harnesses are marked
**[run]** (seen in a real run on this Mac, 2026-12-12) or **[help]** (from
`--help`, OpenAPI or the tool's own docs, not exercised).

## 0. Decisions so far

- **Exactly three harnesses:** Claude Code, opencode and Pi. Anything else
  added later uses the terminal, as today.
- **Native look = the reference video (decided by Luiz).** "As much as possible
  the way it is in the video. So try to replicate that view." The native
  session page looks like the session page in the recording (about 70 s and
  166–175 s), styled from `docs/design/sessions.md`, `chat.md` and
  `foundations.md`. It is not terminal-like plain text. The terminal page stays
  only as the fallback for harnesses that can't stream structured data.
- **"Stupid agents" means subagents (confirmed by Luiz).** The speech
  recogniser misheard "subagents". Both background processes and subagents are
  in scope.
- **Visual reference for the native session parts: the second recording**,
  `inbox/ScreenRecording_12-12-2026 04-30-56_1.MP4` (78 s; 1 fps stills in
  `…/scratchpad/ref2/full/tNNN.jpg`). It shows another app rendering a
  coding-agent session natively:
  - tool rows ("Used ReadNotifications ›", "Ran git merge … ›", "Ran 2
    commands ›", "Failed · Ran python3 - <<'EOF'… ›");
  - helper (subagent) rows ("general-purpose helper sent a message ›") and
    "1 helper · Running 4m 50s" cards;
  - a "2 running ⌄" header that opens a running-helpers panel ("Build New
    channel sheet · Running ›");
  - a helper Details sheet (Now, Steps 49, "Ran 44 commands, read a file,
    +860, created 4 files ›", Prompt);
  - a Bash sheet (Command and Output blocks, each with copy);
  - message and session Details sheets;
  - a stop ■ button in the composer while the agent works.

  The components are being mapped into `docs/design/session-native.md` and
  the transitions into `docs/design/video2-motion.md`. Neither existed when
  this plan was written. §7.1 maps every component to the harness events that
  feed it. The first recording still sets the page frame and the prose style
  (`sessions.md`).

---

## 1. How it works today

### 1.1 Starting a worker

- `Server.StartSession` (`internal/server/server.go`) makes a `Session` with
  `Terminal = "sb-<id>"` and `Log = <state>/sessions/<id>/terminal.log`, then
  `launch` opens it.
- `launch` builds the argv from the agent's key file
  (`internal/agent/agents/<name>.toml`, `command`) and asks `Host.Start` to run
  it in a tmux session on the private server `tmux -L switchboard`
  (`internal/host/tmux.go`). `pipe-pane` appends everything to
  `terminal.log`. The server isn't the parent, so a server restart leaves the
  session running.
- **Container agents** (`[container]` in the key file): `Sandbox.Command`
  (`internal/host/sandbox.go`) wraps the command in
  `docker run --rm -it --name sb-<id> --network switchboard --cap-drop ALL
  --security-opt no-new-privileges --memory … --pids-limit …
  -v <session>/outbox:/switchboard -v <project>:/work -w /work <image> <cmd>`,
  and that `docker run` is what tmux runs. The worker network reaches the
  internet but not the LAN, the Mac or the server.
- **opencode** runs in `switchboard-opencode:2.5.1` (`containers/opencode`):
  node 22, `@opencode/cli@2.5.1`, a config that allows every tool
  (`permission: edit/bash/webfetch = allow`) and uses `opencode/big-pickle`
  (free). The container is the security boundary.
- **Claude Code** has **no container**. `claude.toml` runs
  `claude --allowedTools "Bash({switchboard} speak:*)"` on the Mac, and only
  when the server runs with `--allow-host-agents`. (Since TN-488 it runs in
  `switchboard-claude:2.1.346-relay2`, in structured mode: §12.)
- **Pi** has no key file and no image yet.
- **main** is a Claude Agent SDK program (`containers/main/main.mjs`) on the
  control network. It drives workers through tools such as `send_to_worker`,
  `worker_tasks`, `worker_screen` and `interrupt_worker`.

### 1.2 Status, tasks and replies

The brief assumed the server scrapes the reply off the terminal. It doesn't:

- **Status is scraped.** `Tick` captures every live screen once a second.
  `agent.Def.Classify` matches the key file's regexes, in this order: a
  `[[prompts]]` match (`waiting`), then `screen.busy`, then `screen.ready`
  (`idle`).
- **Delivery is typed.** A queued task is sent when the screen reads idle: a
  bracketed paste of `[voice] <text>` (with `StandingInstruction` before the
  first one), then the submit key. Resubmits cover a lost Enter.
- **The reply is self-reported, not scraped.** The standing instruction tells
  the agent to run `switchboard speak "<one or two sentences>"`. On the host
  that calls `POST /speak`. In a container, the image's `switchboard` script
  appends `{"text":…}` to `/switchboard/outbox.jsonl`, which `readOutboxLocked`
  tails. `speakLocked` ends the running task with that line as `Task.Reply`.
- **The fallback is a guess.** If the agent goes idle after working and never
  speaks, then after `IdleGrace` the task ends with the note "finished without
  a spoken reply; see the screen". The full answer only exists on screen.
- **Prompts are scraped.** `Session.PromptTxt = agent.Tail(screen, 15)`.
  `Answer` sends the key file's `allow`/`deny` keys (`Down Enter`, `Escape`, …).

### 1.3 Events and API

- Every change is an `Event{seq,time,type,session,task,status,text,channel}`.
  It is appended to `<state>/events.jsonl` and pushed on `GET /events` (SSE,
  optional `?session=`). There is no replay: a reconnecting client re-reads
  `/sessions` and `/tasks`. The main role only sees non-channel events
  (`forMain`).
- Terminal endpoints: `GET /sessions/{id}/screen[?history=n]`, `POST …/input`,
  `…/scroll`, `…/size` (a phone's size lease), `…/attach`.

### 1.4 The app

- **Floating card** (`Floating.swift`, `FloatingSessions`/`NeedsYouCard`):
  polls `api.screen` every 1.5 s for the front card and every 6 s for the
  others. `TerminalText.tail` strips the side panel (columns ≥ 158) and the
  agent's input box, then shows the last lines in a tiny monospace font.
- **Terminal page** (`TerminalView`): the captured screen (`screenAll`),
  polled, drawn as monospace text sized to the leased columns, with a key bar
  and `KeyCatcher` for typing. It isn't a real terminal emulator (no
  VT parsing on the phone); tmux does the emulation and the phone draws
  tmux's text.
- **Session page** (`SessionsSheet.swift`, `SessionPage`): the session's
  tasks. Each `TranscriptTurn` is a user bubble plus `task.reply` rendered by
  `SessionMarkdown`, or "Working…". `PromptCard` answers a waiting session.
  More → "Open in <agent>" goes to the terminal. `BackgroundTasksSheet` exists
  but is always empty ("Commands the worker leaves running show up here.").
- **Chat** (`ChatScreen.swift`): main and channel threads built from
  `ChatTask`s (`text`, `reply`, `note`), with quick-reply chips for waiting
  sessions.

---

## 2. Verified harness facts

The raw samples are in
`/private/tmp/claude-501/-Users-luiz-projects/caeadea1-437c-5c52-8b59-e9de5c9416c9/scratchpad/native/samples/`
(`cc-stream*.jsonl`, `oc-events*.sse`, `oc-openapi.json`, `oc-messages.json`,
`pi-rpc*.jsonl`). The scripts that drove them are in `…/native/scripts/`. All
runs used throwaway folders under `…/native/`. Every process and container
started was stopped. The samples were checked for `sk-ant`: 0 matches.

| | Claude Code | opencode | Pi |
|---|---|---|---|
| Version | 2.1.346 (Mac, `~/.local/bin/claude`) | 2.5.1 in `switchboard-opencode:2.5.1` (the Mac has v2.4.3) | 0.82.1 (Mac, `@earendil-works/pi-coding-agent`) |
| Structured mode | `claude -p --input-format stream-json --output-format stream-json --verbose [--include-partial-messages]`, JSONL on stdio | `opencode serve`: HTTP API under `/api/*` plus SSE at `GET /api/event` | `pi --mode rpc`: JSONL commands on stdin, events and responses on stdout |
| Run with a model | yes, Haiku `claude-haiku-5-5`, about $0.007 in total | yes, `opencode/big-pickle` (free) | protocol only; no model call succeeded (§2.3) |

### 2.1 Claude Code 2.1.346

**Command used [run]:**
`ANTHROPIC_API_KEY=… claude -p --safe-mode --setting-sources project
--strict-mcp-config --tools Bash,Edit,Read,Agent --input-format stream-json
--output-format stream-json --verbose --include-partial-messages --model
claude-haiku-5-5 --permission-mode default --permission-prompt-tool stdio
--max-budget-usd 0.30`, run in a scratch folder.

- **Input [run].** One JSON object per line on stdin. First
  `{"type":"control_request","request_id":"init-1","request":{"subtype":"initialize"}}`,
  then each message as
  `{"type":"user","message":{"role":"user","content":"…"},"parent_tool_use_id":null,"session_id":""}`.
  Several user messages in one process are fine. Each ends in a `result`.
- **Output types seen [run]:**
  - `system/init`: `session_id`, `tools`, `model`, `permissionMode`,
    `claude_code_version`, `cwd`. It is sent again at the start of every turn.
  - `system/status`: `{"status":"requesting"}`.
  - `stream_event`: raw API stream events (`message_start`,
    `content_block_start` with `text`, `thinking` or `tool_use`, then
    `content_block_delta` with `text_delta`, `thinking_delta`,
    `input_json_delta` or `signature_delta`, then `content_block_stop`,
    `message_delta` and `message_stop`). Each carries `parent_tool_use_id`.
  - `assistant`: a complete content block (text, thinking or tool_use).
  - `user`: a `tool_result`, plus a rich `tool_use_result`. For Edit:
    `{"filePath":…,"oldString":"beta","newString":"BETA","originalFile":"alpha\nbeta\n","structuredPatch":[{"oldStart":1,"oldLines":2,"newStart":1,"newLines":2,"lines":[" alpha","-beta","+BETA"]}]}`.
    For Bash: `{"stdout","stderr","interrupted"}`.
  - `system/task_summary`: `{"detail":"Editing notes.txt"}`, a ready-made
    one-line activity for the card, or `null` once the turn ends.
  - `system/post_turn_summary`:
    `{"status_category":"completed"|"review_ready","status_detail":"changed beta to BETA in notes.txt","needs_action":""}`.
  - `system/thinking_tokens`. Haiku's thinking arrives **empty**
    (`"thinking":""` with an `estimated_tokens` count): only "thought for N
    tokens" can be shown, not the text.
  - `result/success`: `session_id`, `duration_api_ms`, `total_cost_usd`,
    `usage`, `stop_reason`. This marks the end of a turn.
- **Permission requests [run].** With `--permission-prompt-tool stdio`, a tool
  that needs approval sends
  `{"type":"control_request","request_id":"8c40…","request":{"subtype":"can_use_tool","tool_name":"Edit","display_name":"Edit","input":{…},"description":"notes.txt","permission_suggestions":[{"type":"setMode","mode":"acceptEdits","destination":"session"}],"tool_use_id":"toolu_…"}}`
  and the turn blocks until stdin gets
  `{"type":"control_response","response":{"subtype":"success","request_id":"8c40…","response":{"behavior":"allow","updatedInput":{…}}}}`.
  A Bash request carried
  `"decision_reason":"A variable in this command can't be checked before it runs"`.
  Deny is `{"behavior":"deny","message":…}` **[help/SDK types]**.
  `--permission-prompt-tool` is hidden from `--help`, but `--help` names it
  under `--permission-prompts host|none`.
- **Permission modes [help]:** `acceptEdits`, `auto`, `bypassPermissions`,
  `manual`, `dontAsk`, `plan`, plus `--permission-prompts none` (anything that
  would prompt is denied).
- **Resume [run].** A second process with `--resume 1f322c8f-…` continued the
  same conversation with the same `session_id`. Also `-c/--continue`,
  `--session-id <uuid>` and `--fork-session` **[help]**.
- **Background processes [run].** Bash with `run_in_background: true`:
  - `system/background_tasks_changed` lists
    `{"task_id":"b1b1qsqc5","task_type":"local_bash","description":…,"start_time":…}`.
  - `system/task_started` carries `tool_use_id` and `is_backgrounded:true`.
  - The `tool_result` says "Command running in background with ID: b1b1qsqc5.
    Output is being written to: …/tasks/b1b1qsqc5.output".
  - At the end: `system/task_updated {"patch":{"status":"completed","end_time":…}}`,
    then `system/task_notification {"status":"completed","output_file":…,"summary":"Background command … completed (exit code 0)","duration_ms":12039}`.
  - **The agent then starts a new turn on its own** ("The background tick loop
    finished with exit code 0.") with its own `result`. Nobody sent a message.
  - Live output exists only as the `output_file`. Stop is
    `control_request {"subtype":"stop_task","task_id":…}` **[SDK types,
    `@anthropic-ai/claude-agent-sdk` 0.3.245 `sdk.d.ts`]**.
- **Subagents [run].** The Agent tool (`subagent_type:"general-purpose"`):
  - `task_started` has `task_type:"local_agent"`, `subagent_type`,
    `spawn_depth:1`, `prompt`, `tool_use_id` and `is_backgrounded:true`.
  - The subagent's own messages stream with
    `parent_tool_use_id:"toolu_01A34…"` and `agent_id`.
  - `task_progress` reports `{"usage":{"total_tokens","tool_uses","duration_ms"},"last_tool_name":"Bash"}`.
  - `task_notification` carries `summary` (its final report) and `output_file`.
  - The parent's `tool_result` is "Async agent launched successfully…", so the
    parent's turn ends **before** the subagent's. A follow-up turn reports the
    result.
  - `--forward-subagent-text` forwards the subagent's text and thinking too
    **[help]**.
- **Interrupt [SDK types]:**
  `control_request {"subtype":"interrupt"}` (optionally
  `cancel_queued:true`). Also `set_permission_mode`, `set_model` and
  `rename_session`.
- **Gotchas [run]:**
  - `--bare` limits the tools to Bash, Edit and Read, even with
    `--tools default`, so there is no Agent tool.
  - `--safe-mode --setting-sources project` still reported 5 plugins, so
    worker settings must be pinned explicitly (§9).
  - Shared terminal: a running `-p` process can't be attached to from the
    TUI. `claude --resume <id>` in tmux works only after the `-p` process stops
    (§4.3). `claude --bg` / `claude attach` exist **[help]** but serve TUI
    background sessions, not stream-json.

### 2.2 opencode 2.5.1 (the worker image)

**Command used [run]:** `docker run -d --rm --name sbnative-oc -p
127.0.0.1:47096:4096 --tmpfs /work:uid=1000,gid=1000
switchboard-opencode:2.5.1 opencode serve --hostname 0.0.0.0 --port 4096`.
The scratch folder under `/private/tmp` doesn't exist inside the Colima VM, so
a bind mount came up empty and the second run used a tmpfs. Real workers mount
projects from the home folder, which Colima does share.

- **Auth [run].** On start it logs `server password <random>`. Every `/api/*`
  call needs HTTP basic auth `opencode:<password>`: 401 without it, 200 with
  it. `/doc` is the web UI, not the spec. The OpenAPI document is at
  `GET /openapi.json` (authenticated); its `info.title` is "opencode HttpApi",
  version "0.0.1", described as "Experimental HttpApi surface".
- **`opencode serve --stdio` [run]** prints `{"url":"http://127.0.0.1:4096"}`
  and keeps serving HTTP: a handshake for a parent process, not a stdio
  protocol.
- **Endpoints used [run]:**
  - `POST /api/session` takes `{location:{directory}, permissions:[{action,resource,effect:"allow"|"deny"|"ask"}], parentID?, title?, agent?, model?}`.
  - `POST /api/session/{id}/prompt` takes `{text, files?, agents?, skills?}`
    and returns the queued inbox item (`"delivery":"steer"`).
  - `POST /api/session/{id}/interrupt` returns `{"interrupted":true}`.
  - `GET /api/permission/request` lists pending requests.
  - `POST /api/session/{id}/permission/{requestID}/reply` takes
    `{decision:"once"|"always"|"reject", message?}`.
  - `GET /api/session/{id}/message` is the history, used for replay.
- **More endpoints [help, OpenAPI]:**
  - `GET /api/session/{id}/diff`, `…/fork`, `…/background` ("Background
    blocking session tools"), `…/shell`.
  - `GET|DELETE /api/shell/{id}` and `GET /api/shell/{id}/output`.
  - `GET /api/experimental/job` and `POST /api/experimental/job/{id}/cancel`.
  - `GET /api/session/{id}/form` (questions the agent asks), `/api/pty*`,
    `/api/vcs/diff`.
- **Event stream [run].** `GET /api/event` (optional `?types=`). Each SSE
  record is `data: {"id":"evt_…","created":…,"type":…,"location":{…},"data":{…}}`.
  There are no SSE `id:` lines and no documented resume, so a reconnect
  re-reads `/message`. Heartbeats are `: heartbeat`. Types seen, in order:
  - `session.created` (with `parentID` for a child session).
  - `session.inbox.enqueued` and `session.inbox.delivered`.
  - `session.execution.started`.
  - `session.step.started {agent, model, assistantMessageID}` and
    `session.step.first-token`.
  - `session.reasoning.started`, `.delta` and `.ended {text}`. Reasoning
    **text is visible** with big-pickle.
  - `session.text.started`, `.delta {delta}` and `.ended {text}`.
  - `session.tool.input.started {id,name}` and `session.tool.input.ended {text}`.
  - `session.tool.called {id, input}`.
  - `session.tool.progress {metadata:{shellID}}`.
  - `session.tool.success {content:[{type:"text",text}], metadata}` or
    `session.tool.failed {error:{type,message}}`.
  - `session.step.ended {finish:"tool-calls"|"stop", tokens, cost, snapshot, files}`.
  - `session.usage.updated`.
  - `session.execution.succeeded`, or `session.step.failed {error:{type:"aborted"}}`
    then `session.execution.interrupted {reason:"user"}`.
  - `session.renamed {title:"Capitalize beta in notes.txt"}`: opencode names
    its own sessions.
  - `shell.created {info:{id,status:"running",command,cwd,file,metadata:{sessionID,callID}}}`
    and `shell.exited {id,exit,status}`.
  - `experimental.job.updated {info:{kind:"shell",id,status,title,time}}`.
  - Also `permission.asked` and `permission.replied` (below).
- **Permission and diff [run].** A session created with
  `permissions:[{"action":"edit","resource":"*","effect":"ask"}]` sent:

  ```
  permission.asked {"id":"per_26923efed…","sessionID":…,"action":"edit",
    "resources":["notes.txt"],"save":["*"],
    "metadata":{"files":[{"file":"notes.txt","patch":"…@@ -1,2 +1,2 @@\n alpha\n-beta\n+BETA\n",
    "status":"modified","additions":1,"deletions":1}]},
    "source":{"type":"tool","messageID":…,"id":"call_59b3…"}}
  ```

  Reply `once` → `permission.replied {"reply":"once"}` → `session.tool.success`
  with the same `metadata.files[].patch`. The diff comes **before** approval,
  so the phone can show what it approves.
- **Background processes [run].** The model called `shell` with
  `{"command":…,"background":true}`:
  - `shell.created` arrives, and the tool result says "Command moved to the
    background (shell ID: sh_…). PID: 81. Output is streaming to: …".
  - At the end: `shell.exited`, then a synthetic inbox item
    `<background-result kind="shell" id="sh_…" state="completed" command="…">tick 1 … tick 5</background-result>`
    wakes the session for **a new turn on its own**.
  - Live output: `GET /api/shell/{id}/output`. Stop: `DELETE /api/shell/{id}`
    or the job cancel **[OpenAPI]**.
- **Subagents [run].** The `subagent` tool,
  `{"agent":"explore","description":"Count lines in notes.txt","prompt":…}`:
  - It makes a **child session**: `session.created {sessionID:"ses_d96db…", parentID:"ses_d96dc…", agent:"explore", title:…}`.
  - The parent's tool succeeds at once ("The subagent is working in the
    background (sessionID: …)").
  - The child streams its own `session.*` events under its own `sessionID`
    and ends with its own `session.execution.succeeded`.
  - Then `<background-result kind="subagent" sessionID=… state="completed">2 …</background-result>`
    wakes the parent for a new turn.
- **TUI on the same server [help].** 2.5.1 has no `attach` subcommand. The TUI
  takes `--server <url>` ("Connect to a server URL instead of the background
  service") and `-s/--session <id>`. So
  `opencode --server http://127.0.0.1:4096 --session <id>` should show the
  same session that the API drives. Not run interactively.

### 2.3 Pi 0.82.1

- **RPC mode [help + run]:** `pi --mode rpc [--provider p --model m]
  [--session-dir d | --no-session] [--session <path|id>] [-c]`. The docs are
  installed at `/opt/homebrew/lib/node_modules/@earendil-works/pi-coding-agent/docs/rpc.md`.
  Frames are strict LF-separated JSONL. The docs warn that Node `readline` is
  not compliant (it splits on U+2028/9).
- **Commands [help]:** `prompt` (with `streamingBehavior:"steer"|"followUp"`
  while busy), `steer`, `follow_up`, `abort`, `get_state`, `get_messages`,
  `bash`, `abort_bash`, `switch_session`, `fork`, `set_model`, `compact`.
  - `get_state` [run] returns `sessionId`, `sessionFile`, `isStreaming` and
    `model`.
  - `bash` [run] gives `bash_execution_update {id, delta}` chunks, then
    `response {output, exitCode}`. It is a command the **client** runs,
    recorded in the session (`role:"bashExecution"` in `get_messages` [run]).
- **Events [help, run for the error path]:**
  - `agent_start`, `agent_end {messages, willRetry}` and `agent_settled`
    (the real "done").
  - `turn_start` and `turn_end`.
  - `message_start`, `message_update {assistantMessageEvent:{type:"text_delta"|"thinking_delta"|"toolcall_delta"|…, delta}}`
    and `message_end`.
  - `tool_execution_start {toolCallId, toolName, args}`,
    `tool_execution_update {partialResult}` (accumulated output) and
    `tool_execution_end {result, isError}`.
  - `auto_retry_start` and `auto_retry_end`, and `compaction_*`.
  - Seen [run]: `response`, `agent_start`, `turn_start`,
    `message_start/end` (user and an errored assistant), `turn_end`,
    `agent_end {willRetry:true}`, `auto_retry_start {attempt,maxAttempts,delayMs,errorMessage}`
    ×3, `auto_retry_end {success:false}` and `agent_settled`.
- **Diffs [help]:** the edit tool's `details` (`dist/core/tools/edit.d.ts`) are
  `{diff (display), patch (unified), firstChangedLine}`.
- **Permissions, subagents and background bash: none built in [docs].**
  `docs/usage.md`: "It intentionally does not include built-in MCP,
  sub-agents, permission popups, plan mode, to-dos, or background bash."
  Extensions can add them. An extension's dialogs arrive as
  `extension_ui_request {id, method:"confirm"|"select"|…}` and are answered
  with `extension_ui_response`. `examples/extensions/permission-gate.ts` and
  `subagent/` exist.
- **No model run succeeded [run]:**
  - Pi's built-in `opencode` catalogue is stale: the provider answered
    "400 … Model is unavailable" for `deepseek-v4-flash-free`,
    `north-mini-code-free`, `nemotron-3-ultra-free` and `mimo-v2.5-free`.
  - A scratch provider aimed at `https://opencode.ai/zen/v1` with the anonymous
    key got
    `429 FreeUsageLimitError: "Free usage limit reached. Free models work in OpenCode"`.
    Zen's free models are for the opencode client only.
  - Luiz's own Pi config points at a local `lumo` proxy (`127.0.0.1:3003`),
    which wasn't running.
  - A Haiku run through the Anthropic key was refused by this session's
    permission check, so it wasn't run.
  - **To verify Pi's tool, edit and thinking events for real, one of these is
    needed:** approval to run Pi once on Haiku (about $0.001), the lumo proxy
    running, or another free OpenAI-compatible endpoint. Nothing needs
    installing: Pi is already on the Mac.

---

## 3. Architecture

### 3.1 Overview

```
 iPhone ──HTTPS──▶ switchboard server ──files──▶ <state>/sessions/<id>/io/
   ▲  /sessions/{id}/stream (SSE)    │              in.jsonl   (server → relay)
   │  /events (summaries)            │              raw.jsonl  (relay → server)
   │                                 ▼
   │                        adapter (per harness, in the server):
   │                        raw harness JSON ──▶ normalized items
   │
 tmux sb-<id> ── docker run … <image> sb-relay <harness>      (inside the container)
                                   │
                                   ├─ claude -p --input-format stream-json …   (stdio)
                                   ├─ pi --mode rpc …                          (stdio)
                                   └─ opencode serve --hostname 127.0.0.1      (HTTP+SSE on loopback)
```

Two layers, split so the hard part can be tested with the recorded samples:

1. **`sb-relay` (in the container, under tmux).** This is a small, dumb
   process. It starts the harness and owns its stdio, or for opencode its
   loopback HTTP and SSE. It copies every harness output line, unchanged, to
   `/switchboard/raw.jsonl` with a relay sequence number. It reads commands the
   server appends to `/switchboard/in.jsonl` and passes them on. It also prints
   a readable log to its terminal, so the tmux pane is never blank.
   - Why files on the existing `/switchboard` mount: the worker network can't
     reach the server, and that's on purpose. The outbox already uses this
     path. Because the files live on the host, the stream survives a server
     restart, and the server catches up by reading from its saved offset, as
     `OutboxRead` does today.
   - For a host session (Claude without a container), the same relay runs on
     the Mac in the tmux pane, with the same files.
2. **The adapter (in the server, Go, one per harness).** It turns raw lines
   into normalized items (§3.3), keeps task and session state, and turns
   server intents (send, approve, interrupt…) into harness commands written to
   `in.jsonl`.

### 3.2 The adapter interface

In words, not code:

- **Start(session, def) → handshake.** Writes the launch spec. Waits for the
  relay's `ready` line with the harness version and the harness's own session
  id (Claude's `system/init`, opencode's `POST /api/session` reply, Pi's
  `get_state`). Records `Session.Harness`, `Session.HarnessSession` and
  `Session.HarnessVersion`. If no handshake comes within a timeout (say 30 s),
  start fails and the fallback rule applies (§4).
- **Send(task, text, how).** `how` is `queue` (the default, as today: wait for
  idle) or, later, `steer`.
  - Claude: a `user` line on stdin.
  - opencode: `POST /api/session/{id}/prompt`.
  - Pi: a `prompt` command (`streamingBehavior:"followUp"` if it's busy).
- **Events.** Raw → normalized items, plus status changes (`busy`, `idle`,
  `waiting`) worked out from the stream, not from regexes:
  - Claude: busy from the user message to `result`.
  - opencode: from `session.execution.started` to `.succeeded`, `.failed` or
    `.interrupted` of the root session.
  - Pi: from `agent_start` to `agent_settled`.
- **Approve(request, decision, scope).** `decision` is allow or deny. `scope`
  is `once` or `always` where the harness supports it.
  - Claude: a `control_response` `allow`/`deny` (`always` sends the
    `permission_suggestions` back as `updatedPermissions`).
  - opencode: `reply {decision: once|always|reject}`.
  - Pi: an `extension_ui_response`, only if a permission-gate extension is
    loaded.
- **Interrupt().** Claude: `control_request interrupt`. opencode:
  `POST …/interrupt`. Pi: `abort`.
- **StopBackground(id).** Claude: `stop_task`. opencode: `DELETE /api/shell/{id}`
  or the job cancel. Pi: none.
- **Resume(harnessSession).** After the container restarts:
  - Claude uses `--resume <id>` and its saved `~/.claude/projects`.
  - OpenCode reopens the saved session in `~/.local/share/opencode`.
  - Codex resumes the thread in its existing persistent Codex home.

  Claude and OpenCode container launches bind their data directory to
  `<state>/sessions/<id>/history`. Recovery moves it into the replacement's
  folder so pruning the old session preserves the conversation. Host relays
  use each CLI's own storage. Update the host relay and rebuild worker images
  alongside the server to deploy the new `--resume` option. Older disposable
  containers without stored history start fresh.

  - Pi: `--session <id>` with `--session-dir` on the mount.
- **Snapshot().** Rebuilds items from the harness's own history: opencode
  `GET …/message`, Pi `get_messages`, Claude's transcript file. Used to repair
  a gap in `raw.jsonl` (truncation or corruption) and to import a session that
  was in terminal mode.

The agent key file gets an optional table:

```toml
[structured]
adapter = "opencode"          # claude | opencode | pi
command = ["opencode", "serve", "--hostname", "127.0.0.1", "--port", "4096"]
# permissions the harness should ask about (else the container is the boundary)
ask = ["edit"]
```

`command` stays as the terminal command, for the fallback and for "Open in
terminal".

### 3.3 The normalized model

The app renders **items**. An item is one thing on the page. It is made, may
stream, may change, and ends.

| `type` | Fields (beyond `id`, `parent`, `task`, `status`, `started`, `ended`) | Claude source | opencode source | Pi source |
|---|---|---|---|---|
| `user_message` | `text`, `origin` (`luiz` \| `main` \| `channel` \| `agent`) | our own send | `session.inbox.delivered` | `message_start` role user |
| `assistant_text` | `text` (grows by deltas), `final` | `text_delta`, `assistant` text | `session.text.*` | `text_delta`, `message_end` |
| `thinking` | `text` (may be empty), `tokens`, `duration` | `thinking_delta`, `thinking_tokens` | `session.reasoning.*` | `thinking_delta` |
| `tool_call` | `tool` {`name`, `kind`: shell/edit/write/read/search/web/subagent/todo/other, `title`}, `input`, `output` {`text`, `truncated`}, `exit`, `files[]` | `tool_use` + `tool_result` + `tool_use_result` | `session.tool.*` | `tool_execution_*` |
| `file_change` | `path`, `status` (added/modified/deleted), `additions`, `deletions`, `patch` (unified) | `structuredPatch` | `metadata.files[]` | `details.patch` |
| `permission` | `request` (the harness id), `tool`, `title`, `reason`, `preview` (a command or a `file_change`), `scopes` (once/always), `answer` | `can_use_tool` | `permission.asked` / `.replied` | extension `confirm`/`select` |
| `background` | `kind` (shell), `command`, `title`, `output_tail`, `exit`, `can_stop` | `task_started` local_bash, `task_updated`, `task_notification` | `shell.created/exited`, `job.updated` | — |
| `subagent` | `agent`, `title`, `prompt`, `result` (Markdown), `usage`; its own items have `parent` = this id | `task_*` local_agent, `parent_tool_use_id` | a child session (`parentID`) and its `session.*` events | — (extension-defined) |
| `notice` | `text`, `level` (info/warn) | `api_retry`, compaction | `session.retry.scheduled`, compaction | `auto_retry_*`, `compaction_*` |
| `error` | `text`, `retryable` | `result` error subtypes | `session.tool.failed`, `step.failed` | `message_end` `errorMessage`, `auto_retry_end` |
| `turn` | `outcome` (done/interrupted/failed), `usage`, `cost`, `duration`, `summary` | `result`, `post_turn_summary` | `execution.succeeded` / `.interrupted`, `step.ended` | `agent_settled` |

Status values are `running`, `waiting`, `done`, `failed` and `cancelled`.
Session-level activity, `{text:"Editing notes.txt", since}`, comes from
Claude's `task_summary` or from the newest running `tool_call` title.

**Fields the second recording needs.** The adapter computes these, so every
harness's events fill the same shape and the app does no counting:

- **`tool_call`:**
  - `verb`: `Ran` (shell), `Read`, `Edited`, `Created`, `Searched` or `Used`
    (anything else, named by its tool: "Used ReadNotifications").
  - `title`: the command's first line, or the path or the tool name.
  - `failed`: true on a tool error or a non-zero exit. The row then reads
    "Failed · Ran …".
  - For shell calls, `command` (full) and `output` (stdout and stderr, in
    order, capped) for the Bash sheet.
  - `lines_added`, `lines_removed`, and `created` (bool) from its
    `file_change`.
- **`group`:** a run of consecutive `tool_call`s with no text between them is
  sent as one `group` item:
  `{"members":[ids…], "summary":{"commands":2,"reads":1,"edits":0,"created":0,"lines_added":0,"lines_removed":0,"other":{"ReadNotifications":1}}, "failed":1}`.
  The app writes "Ran 2 commands" or "Ran 42 commands, read a file, +860,
  created 4 files" from it.
- **`subagent`:**
  - `agent` (such as `general-purpose` or `explore`), `title`, `prompt`,
    `status`.
  - `started` and `ended`. The app counts the elapsed time from `started`,
    so there's no tick traffic.
  - `steps`: the number of tool calls or model steps the subagent has made.
  - `now`: its last three activity lines, newest first ("Running
    N=/private/…", "Ran SP=…").
  - `summary`: the same counters as `group`, over all of the subagent's tool
    calls.
  - `result`.
- **`subagent_message`:** a subagent's message to the parent ("helper sent a
  message"), with `subagent` (its id) and `text`.
- **Session state:**
  - `running`: the count of running subagents and background jobs, for
    "2 running ⌄".
  - `busy`: shows the stop ■ button and the "Working" subtitle.
  - `host`: the machine name, for "mymac".
- **`user_message`:**
  - `origin`: `luiz`, `main`, `channel` or `agent`.
  - `sender`: who sent it, such as "Claude in Duet #switchboard", shown as
    the message's source line.

### 3.4 How it reaches the app

**A new per-session stream, plus summaries on `/events`.** Streaming deltas
from every worker on `/events` would flood the floating card and the main
session.

- `GET /sessions/{id}/items` returns the folded snapshot with `seq`, `items`,
  and `state`. Finished items are whole, and running items contain their
  current fields. `?tail=N` limits the response to the last N top-level items
  for the floating card.
- `GET /sessions/{id}/stream?after=<seq>` (SSE) sends everything after that
  seq, then live:

  ```
  data: {"seq":513,"op":"add","item":{"id":"i12","type":"tool_call","task":"t-9","status":"running",
         "tool":{"name":"shell","kind":"shell","title":"wc -l notes.txt"},"input":{"command":"wc -l notes.txt"}}}
  data: {"seq":514,"op":"delta","id":"i13","field":"text","append":"Changed line 2 in `notes.txt`"}
  data: {"seq":515,"op":"update","id":"i12","patch":{"status":"done","exit":0,"output":{"text":"2 notes.txt\n"}}}
  data: {"seq":516,"op":"state","session":{"status":"idle","activity":null}}
  ```

- **Storage.** `<state>/sessions/<id>/items.jsonl` holds the normalized ops,
  with a per-session seq. Deltas are coalesced (at most 10 per second per
  item), and when an item finishes, a `done` op carries the whole item. The
  snapshot folds the file. A long session can be compacted by rewriting it as
  folded items.
- **Replay on reconnect.** The app keeps the last applied seq per session and
  calls `stream?after=<seq>&batch=1`. Replay of up to 32 ops uses individual
  frames. Replay of 33 through 512 ops uses batch frames. Longer replay uses
  batches if it covers at most a quarter of the stored history, or if it has
  at most 4,096 ops totaling at most 256 KiB of encoded ops. Each batch has
  at most 128 ops and fits in a 128 KiB SSE frame. `from` and `seq` are the
  first and last op sequences in the batch. Live ops use individual frames.

  ```
  data: {"op":"batch","from":513,"seq":514,"ops":[{"seq":513,"op":"noop"},{"seq":514,"op":"delta","id":"i13","field":"text","append":"Changed line 2"}]}
  ```

  If catch-up exceeds the replay limits or a batched op cannot fit, the
  server sends `{"op":"snapshot","seq":N}` and closes the stream. The client
  fetches `/items` and reconnects with the seq in that response. A retry with
  `batch=1&replay=1` requests replay regardless of backlog size and gets any
  oversized op as an individual frame. A cursor ahead of the journal or a
  gap in required history gets `{"op":"reset","seq":0}` and closes the stream
  so the client can reload `/items`. Historical and live ops share sequence
  order. Clients omitting `batch=1` receive individual op frames and reset
  notices.

  `/items` uses the same JSON response for old and new clients. The server
  encodes one item at a time. The app downloads the snapshot to its sandbox,
  unlinks the temporary file before decoding, then reads 64 KiB at a time
  and publishes once the complete snapshot is validated. Snapshot items of
  1 MiB or more use a separate unlinked temporary file during decoding. The
  app retains the folded transcript for scrolling through history.
- **`/events` gains**:
  - `session.mode`, sent when a session's mode is chosen or changes.
  - `session.activity`: at most one per second per session, `{text}`, for the
    card and the Sessions list.
  - `session.prompt` with a structured `data` field (`tool`, `title`,
    `preview`, `scopes`).
  - `session.background`: a count change, for a badge.

  `Event` gets an optional `data` object. Old clients ignore it. Main-role
  filtering (`forMain`) applies unchanged. The per-session stream needs the
  `read` right, and a channel session's stream is owner-only, like its events.
- **Size limits.** Tool output is capped per item (for example 64 KiB kept
  and 4 KiB sent inline). The full text is at
  `GET /sessions/{id}/items/{item}/output`. Patches are capped per file too.

### 3.5 Trust

`raw.jsonl` is written inside the container, so it's untrusted, like the
outbox today. A compromised agent could forge lines.

- The adapter never acts on what the stream says. It only shows it. A forged
  `permission` can only produce a card that Luiz answers.
- A forged "done" only ends a task early.
- Parsing is strict and sizes are capped.
- `user_message` items with `origin:luiz` come only from the server's own
  sends, never from the stream.

---

## 4. The fallback rule

### 4.1 The rule

A session runs **structured** only if all of these hold:

1. its agent has a `[structured]` table with a known adapter;
2. the adapter's version check accepts the harness version (each adapter
   lists the ranges it was tested on, such as Claude 2.1.x and opencode 2.5.x);
3. the handshake arrives in time.

Anything else runs **exactly as today**: tmux, key-file regexes, paste and
submit, `speak`, and the terminal page. That covers a harness without an
adapter, a failed start, a version the adapter doesn't know, or
`--structured=off` on the server.

If an adapter fails **mid-session** (the relay is gone, or the stream can't be
parsed for N lines):

1. The session gets `mode_error` and an event.
2. Its open task fails with "lost the structured stream".
3. The page offers **Continue in terminal**: the same harness, resumed in TUI
   mode in the same tmux pane (Claude `--resume`, Pi `--session`, opencode
   `--session`), so the conversation isn't lost.

### 4.2 Recording the mode

`Session` gains these fields:

- `Mode`: `terminal` or `structured`.
- `Harness`: `claude`, `opencode` or `pi`.
- `HarnessSession`: the harness's own id.
- `HarnessVersion`.
- `ModeNote`: why it fell back, for example "opencode 2.6.0 not tested".
- `IO`: the io folder.
- `RawRead`: the offset read so far in `raw.jsonl`, saved like `OutboxRead`.

The API returns `mode`. The app picks the page from it: `structured` shows
the native page, `terminal` shows the terminal page. "Open in <agent>" is
always there.

### 4.3 Opening a structured session in a terminal

- **opencode: shared, live.** `docker exec -it sb-<id> opencode --server
  http://127.0.0.1:4096 --session <id>` in a second tmux window of the
  session. Both views drive one session (from `--help`; to be tried in phase
  1). The terminal page shows that window.
- **Claude Code and Pi: a hand-off, not shared.** Their structured processes
  own the conversation, and two writers would corrupt it. "Open in terminal"
  works like this:
  1. Wait for idle, or ask "interrupt and open?".
  2. Stop the structured process.
  3. Start the TUI with `--resume`/`--session` in the tmux pane.
  4. Set `Mode=terminal` with `ModeNote="opened in terminal"`.

  "Back to native" reverses it once the TUI is idle, and the adapter's
  Snapshot imports the turns made in the terminal.

---

## 5. What changes for existing features

**Task and reply capture.**
- Done becomes exact: Claude's `result`, opencode's root
  `execution.succeeded` and Pi's `agent_settled`. `IdleGrace`, resubmits and
  regex status go away in structured mode.
- New `Task.Final`: the last `assistant_text` of the turn, exact. The full
  transcript is the items.
- **Keep `speak`** for the short spoken line, which is written for listening
  (the standing instruction stays). If an agent forgets to speak, the voice
  line falls back to a Haiku condensation of `Final` instead of "see the
  screen".
- **Turns the agent starts itself** (after a background job or a subagent
  finishes; seen in both Claude and opencode) aren't Luiz's tasks. They become
  agent-originated entries, the same as a `speak` with no running task today
  (`speakLocked`'s "said on its own" path), and are shown in the transcript
  under a small "after <background job> finished" label.
- **Sending while busy** stays queued until idle, as today. Steering (opencode
  inbox `steer`, Pi `steer`) is a later option.

**Floating card preview.**
- The card shows the latest `assistant_text`, rendered as small Markdown as
  `chat.md` §7.1 asks ("Today it is the terminal. Keep the terminal text only
  as a fallback."). While no text has streamed yet, it shows the activity line
  ("Editing notes.txt", "Running wc -l notes.txt", "Waiting for you: edit
  notes.txt").
- It comes from `session.activity` and the item stream, not from polling
  `/screen`. Terminal-mode sessions keep `TerminalText.tail`.

**"Needs input" approvals.**
- `waiting` comes from a `permission` item, not a regex. `PromptTxt` becomes
  a structured prompt: tool, title, reason, and the command or the diff, which
  opencode sends before approval and Claude has in `input`.
- `Answer`/`AnswerPrompt` route to `adapter.Approve` instead of keys. The
  `expect` guard stays: the prompt name is the permission kind, such as `edit`
  or `bash`.
- The phone gets **Allow once / Always / Deny** where the harness supports
  scopes. Voice "approve" maps to "allow once".
- Pending starts (`prompt == "start"`) are unchanged.

**Haiku titles.**
- The same `Titler`, with better input: the exact `Final` text and the list of
  files changed, instead of spoken replies only.
- opencode's own `session.renamed` and Claude's `post_turn_summary` can be
  passed in as hints, but Switchboard keeps one titling rule for all agents.

**The main session's tools.**
- `worker_tasks` returns exact `Final` replies.
- `worker_screen` keeps working: in structured mode it returns a plain-text
  rendering of the last items (the server renders it) instead of a screen.
- New: `worker_transcript(session, last_n)` returns condensed items (tool
  titles, results and diffs summarised), and `worker_background(session)`.
- `interrupt_worker` goes through the adapter.
- Approvals stay owner-only. Main still can't approve.

**Channels.**
- Structured workers use the same 24-hour idle timeout as terminal
  workers. A helper running after the main turn finishes keeps the session
  open. The idle clock restarts when the last helper finishes.
- The channel dispatcher's `launchChannel` uses the same mode choice.
- "Continue" reuses `HarnessSession`. After an idle stop, resuming needs the
  harness data persisted (§3.2 Resume). Until then, a stopped channel session
  starts fresh, as today.
- Channel sessions' streams follow the channel's visibility rules.

**Docker isolation.**
- The harness runs **inside the same container**, started by `sb-relay`, on
  the same network, mounts, caps and limits.
- No new network path: the server and the relay talk only through files on
  `/switchboard`, and opencode's HTTP server binds `127.0.0.1` inside the
  container and isn't published.
- New images, or new layers on the existing ones:
  - `switchboard-opencode` adds `sb-relay` (a static linux/arm64 Go binary,
    built from this repo).
  - A new `switchboard-claude` (node + `@anthropic-ai/claude-code` + `sb-relay`),
    with the API key mounted read-only, as `main` does.
  - A new `switchboard-pi`. See the open questions.

---

## 6. Background processes and subagents

| | Claude Code | opencode | Pi |
|---|---|---|---|
| Start | `task_started` (local_bash), `background_tasks_changed` [run] | `shell.created`, tool input `background:true` [run] | none built in [docs] |
| Live output | the `output_file` path only (the relay tails it in the container) | `GET /api/shell/{id}/output` [OpenAPI] | — |
| Status and exit | `task_updated` `completed`, `task_notification` with duration [run] | `shell.exited {exit}`, `job.updated` [run] | — |
| Stop | `stop_task` [SDK types] | `DELETE /api/shell/{id}`, job cancel [OpenAPI] | — |
| Subagent start | `task_started` local_agent, `subagent_type`, `prompt` [run] | child session, `session.created {parentID, agent, title}` [run] | none built in; `subagent/` example extension |
| Subagent stream | messages with `parent_tool_use_id` [run]; text needs `--forward-subagent-text` [help] | the child's own `session.*` events [run] | — |
| Subagent result | `task_notification.summary` [run] | `<background-result kind="subagent">` and the child's last text [run] | — |
| After either ends | the agent starts a turn by itself [run] | the agent starts a turn by itself [run] | — |

- **Pi, and any harness that lacks these:** nothing is invented. A Pi agent
  that runs `cmd &` through its bash tool shows up as an ordinary `tool_call`.
  Its long-running children are only visible in the terminal page.
- **Pi's own docs suggest tmux for these** ("No background bash. Use tmux."),
  so the fallback for Pi is the terminal page.
- **Pi extension subagents.** If Luiz later adds an extension (the
  `subagent/` example), its `extension_ui_request` notifications can map to
  `subagent` items. That's for later.

The adapter keeps a per-session list of running background items and
subagents. `GET /sessions/{id}/background` returns it, and `session.background`
events update the badge.

---

## 7. App rendering

**Goal (decided):** the session page as in the reference video. That is
`sessions.md` §2: a presented card on `bg #0E0E0E`, a grabber, ‹ and …, the
title and the folder line, a transcript clipped hard at y 140, Markdown
straight on the page (17 pt body, 16 pt margins, bold lead-ins, bullets at
24 pt indent, inline code chips in SF Mono 15 on `#1B1B1B`), and the composer
capsule.

The first video only shows the agent's prose. **The second video (§0) is
the reference for everything else**: tool rows, helpers, the running panel,
the Details sheets and the stop button. Measure those from
`docs/design/session-native.md` and `video2-motion.md` once they exist, and
use the `foundations.md` tokens. Diffs and thinking aren't in either video, so
their views extend the same language, reusing the task page's checklist marks
from `tasks.md` §2.3 (done disc, active green ring, pending dashed ring).
Nothing below adds a new colour or size scale.

`SessionPage` keeps its frame (header, PromptCard, composer, More sheet).
Only the transcript changes: a `LazyVStack` of item views, keyed by item id,
fed by the stream. Terminal-mode sessions keep today's task-based transcript.

- **User message.** The user bubble from `chat.md` §3.4: right-aligned,
  `bubbleUser`, radius 20, `body` 16. The video's session page doesn't show
  user messages, but the current code and the chat do, and they're needed to
  follow a turn. Agent-originated turns get a `footnote` label instead
  ("After *tick loop* finished").
- **Assistant text.** `SessionMarkdown`, extended:
  - It covers fenced code blocks, tables (shown as monospace blocks) and links.
  - While streaming, only the last Markdown block is re-parsed per update,
    with display updates throttled to about 10 Hz. A caret-free fade-in at the
    end of the text.
  - **Code blocks** (not in the video): a `sheetCard #1D1D1D` block, radius
    12, SF Mono 13, `textPrimary`, scrolling sideways with no wrap. A small
    language label and a copy button in `textSecondary`, top-right.
- **Thinking.** One collapsed line in `callout` 15, `textSecondary`: a chevron,
  then "Thinking…" (live) or "Thought for 6 s". Expanded, the text is
  `callout` in `textTertiary`. For Claude, where the text is empty, it shows
  "Thought · ~500 tokens" and can't expand.
- **Tool calls (video 2).** One quiet row per call, with no card:
  - An icon, then the verb and the title, then ›. The icons: `>_` for a
    shell, a list icon for a group, a wrench for "Used X". Rows read "Ran git
    merge --no-ff -q fn-server -m "Mer… ›" and "Used ReadNotifications ›".
  - **Consecutive calls fold into one group row** ("Ran 2 commands ›",
    "Ran 42 commands, read a file, +860, created 4 files ›") from the `group`
    item, so the page reads like prose with small receipts between the
    paragraphs.
  - **A failed call** is a row on a dark red tint with a warning icon:
    "Failed · Ran python3 - <<'EOF'… ›".
  - **Tapping a row opens a sheet**, not an inline expansion. A shell call
    gets the **Bash sheet**: a **Command** block (mono, syntax-tinted strings
    and keywords, copy) and an **Output** block (mono, copy, scrolls).
    Another tool gets its name as the title and an **Output** block
    ("ReadNotifications"). A group opens a list of its member rows.
- **Diffs.** Inside an edit tool call, or as its own `file_change` row:
  - A header with the path in `calloutEmphasis` and `+N` in `success` and `−M`
    in `destructive`.
  - Unified hunks in SF Mono 12–13: added lines on `success` at about 12 %
    opacity, removed lines on `destructive` at about 12 %, context in
    `textSecondary`. Hunk headers are dim.
  - Collapsed past 20 lines. Tapping opens a full-screen diff sheet that
    scrolls sideways.
- **Permission request.** Inline in the transcript where it happened: the
  title ("Edit notes.txt", "Run `rm -rf build`"), the reason in `subhead`
  `textSecondary`, and the diff or command preview. The bottom `PromptCard`
  gains the scopes (**Allow once**, **Always**, **Deny**). The floating
  needs-you card and the chat's quick-reply chips (`chat.md` §3.8) use the
  same answers. Once answered, the inline card shrinks to one line ("Allowed
  once · 19:24").
- **Background processes.**
  - Inline: one row when a job starts ("Started in background: `npm run dev`")
    whose status mark updates live.
  - The More sheet's **Background tasks** (`BackgroundTasksSheet`, today a
    placeholder) lists the running and finished jobs, styled like the task
    page's checklist rows: the mark, the command as the title, and "running
    3 m · last line of output" as the note.
  - Tapping a job opens a live output view (mono, follows the tail, pinned to
    the bottom) with **Stop** (destructive capsule) where the harness allows
    it.
  - A count badge on the … button while any job runs.
- **Subagents ("helpers", video 2).**
  - **In the transcript:**
    - A "1 helper / Running 4m 50s" card while one runs, captioned
      "1 running".
    - A "◇ *general-purpose* helper sent a message ›" row for each
      `subagent_message`. Tapping it expands the message inline as Markdown.
  - **In the header:** "N running ⌄" under the title. Tapping it opens the
    running panel: one card per helper or job, then a row "◌ Build New
    channel sheet · Running ›".
  - **The helper Details sheet** (‹ Details ×):
    - The title with a spinner and "Running · 5 min".
    - **Now**: the last three activity lines, the newest brightest.
    - **Steps N.**
    - The summary row ("Ran 44 commands, read a file, +860, created 4 files
      ›", with "+860" in `success`) and a spinner while running.
    - **Prompt**: Markdown, with "Show more".
    - Tapping the summary row lists the helper's own tool rows, which open
      the same Bash sheets.
  - **On finish:** the card's status mark settles, and the result arrives as
    a "helper sent a message" row.
- **Message and session Details sheets (video 2).**
  - **Message Details:** the full text Luiz sent, "<machine> · Sent 4:28",
    the context that went with it, and "Open session".
  - **Session Details:** the machine with an On dot, "Work here · N", and
    the working sessions.

  Both are made from Switchboard's own data (`Task`, `Session`, host), not
  from the harness. They're listed here so the page matches the video.
- **Stop ■.** The composer's right button becomes a stop square while
  `busy`. It calls Interrupt (§3.2).
- **Errors and notices.** Errors are an `exclamationmark.triangle` row in
  `destructive`, with the message in `callout`. Retries and compaction are a
  one-line `footnote` in `textTertiary` ("Retrying (2/3) in 4 s").
- **Turn end.** A quiet `footnote` line in `textTertiary`: "Done · 12 s"
  (cost only on a long-press, for Claude). No line for interrupted turns
  beyond "Stopped".
- **Plans.** Claude's TodoWrite and opencode's `todo` tool feed the task
  page's "What <agent> is doing" checklist (`tasks.md` §2.3) instead of a tool
  row. That's a later phase.

### 7.1 Components of the second video → harness events

[run] = seen in the 2026-12-12 runs (§2). [help] = from help, OpenAPI or
docs. "derived" = the adapter computes it from the events named.

| Component | Claude Code 2.1.346 | opencode 2.5.1 | Pi 0.82.1 |
|---|---|---|---|
| Assistant prose ("Show more" on long text) | `text_delta` stream events, then `assistant` text blocks [run] | `session.text.delta` / `.ended {text}` [run] | `message_update` `text_delta`, `message_end` [help] |
| "Ran <command> ›" | `tool_use` name `Bash`, `input.command` [run] | `session.tool.called` name `shell`, `input.command` [run] | `tool_execution_start` toolName `bash`, `args.command` [help] |
| Bash sheet: Command and Output | `input.command` + `tool_use_result.stdout/stderr` [run] | `input.command` + `session.tool.success.content[].text`; live via `shell.created.file` / `GET /api/shell/{id}/output` [run; output endpoint help] | `args.command` + `tool_execution_update.partialResult` / `_end.result.content` [help] |
| "Used <Tool> ›" + Output sheet | any other `tool_use` name + its `tool_result` content [run for Edit/Read/Agent] | any other tool name (`read`, `edit`, `subagent`) + `tool.success` content [run] | any other `toolName` + `result` [help] |
| "Ran 2 commands ›" (group) | derived: consecutive `tool_use` blocks without text between them [run: Bash+Read pair in one message] | derived: consecutive `session.tool.called` in one step [run: read+shell in one step] | derived: consecutive `tool_execution_*` [help] |
| "Failed · Ran … ›" | `tool_result.is_error` (the field is there [run]; a failing call wasn't run) | `session.tool.failed {error}` [run: "File not found"]; non-zero `metadata.exit` [run: exit 1 shown as a success] | `tool_execution_end.isError` [help]; `message_end.errorMessage` [run] |
| "+860" / "created 4 files" / "read a file" | derived from `tool_use_result.structuredPatch` line counts [run for Edit]; Write's "create" result [help, not run]; Read count | derived from `metadata.files[] {additions, deletions, status}` [run, "modified"]; `step.ended.files` [run] | derived from edit `details.patch` [help]; write tool calls |
| Helper card "Running 4m 50s" | `task_started` local_agent (`start_time` in `background_tasks_changed`) → `task_updated {status, end_time}` [run] | child `session.created {parentID}` → child `session.execution.started` / `.succeeded` [run] | none (terminal only) |
| "N running ⌄" | `background_tasks_changed.tasks` length (bash and agents) [run] | derived: running children + `shell.created` without `shell.exited` [run] | none |
| Running panel row "<title> · Running ›" | `task_started.description` [run] | child `session.created.title` [run] | none |
| Helper Details: Now | `task_progress.description` ("Running Count lines…"), `last_tool_name` [run]; the child's `tool_use` with `parent_tool_use_id` [run] | the child session's `session.tool.called` inputs [run] | none |
| Helper Details: Steps N | `task_progress.usage.tool_uses` [run] | derived: the child's `session.tool.called` (or `step.started`) count [run] | none |
| Helper Details: summary row | derived from the child's tool calls (`parent_tool_use_id`) [run] | derived from the child session's tool events [run] | none |
| Helper Details: Prompt | `task_started.prompt` [run] | `subagent` tool `input.prompt`; the child's first inbox item [run] | none |
| "helper sent a message ›" | `task_notification.summary`; the subagent's text with `parent_tool_use_id` [run] (more with `--forward-subagent-text` [help]) | `<background-result kind="subagent">` inbox item; the child's `session.text.ended` [run] | none |
| Background job row / sheet | `task_started` local_bash, `task_notification {output_file, duration_ms}` [run] | `shell.created` / `shell.exited {exit}`, `experimental.job.updated` [run] | none (RPC `bash` is client-run only [run]) |
| Stop ■ (visible while busy) | busy from the user message to `result` [run]; `control_request interrupt` [SDK types] | `execution.started` → `.succeeded` [run]; `POST …/interrupt` → `execution.interrupted` [run] | `agent_start` → `agent_settled` [run]; `abort` [help] |
| Header "Working" | as Stop | as Stop | as Stop |
| Source line "Claude in Duet #switchboard" | Switchboard's own (`user_message.origin/sender`) | same | same |
| Message / session Details sheets | Switchboard's own (`Task`, `Session`, host) | same | same |

Where a harness has "none", the component isn't drawn, and the work it would
show is only in the terminal page (§6).

---

## 8. Phases

Each phase is shippable on its own. Terminal mode keeps working throughout.

### Phase 1: opencode, read-only native transcript

opencode goes first because it's already containerised, runs on a free model,
has the richest API (diffs before approval, child sessions, shell jobs), and
its TUI can share the session, so nothing is lost if the native view falls
short.

- `sb-relay` (stdio and loopback-HTTP transports), the `raw.jsonl` and
  `in.jsonl` files, the opencode adapter, items storage, `/items`,
  `/stream`, `Session.Mode` and the fallback rule.
- The image gains `sb-relay`. Its CMD stays `opencode`, and the server passes
  the relay command.
- App: `SessionPage` renders items: user, assistant text with "Show more",
  thinking, the video 2 tool rows and groups including "Failed · …", the
  Bash/Output sheets, and diffs. Send goes through the adapter.
- **Acceptance:**
  - A message sent from the phone streams into the page token by token.
  - A task ends exactly at `execution.succeeded`, with `Final` set.
  - Killing and restarting the server mid-turn loses no item.
  - A worker image without `sb-relay` starts in terminal mode with
    `ModeNote`.
  - "Open in opencode" shows the TUI on the same session.
- **Risks:**
  - opencode's API calls itself experimental and changed between 2.4 and 2.5.
    Pin the image and test the adapter against recorded samples on each bump.
  - File tailing over the Colima bind mount: polling at 100–200 ms might add
    latency, and fsnotify across virtiofs isn't proven.
  - opencode's data folder must be mounted to resume after a container
    restart.

### Phase 2: approvals, interrupt, card preview, main tools

- Permission items, `Approve` with scopes, `Interrupt` (the composer's stop ■
  from video 2), `session.activity`,
  the floating card preview from items, `worker_transcript`, and the
  `worker_screen` text rendering. Haiku titles fed from `Final`.
- Workers keep "allow all" by default (the container boundary). `ask =
  ["edit"]` in a key file turns approvals on per agent.
- **Acceptance:**
  - An `ask` edit shows its diff on the phone and on the needs-you card, and
    Allow once applies it.
  - Voice "approve" from main still works and can't approve a different
    prompt.
  - Interrupt ends the turn as `interrupted`.
- **Risk:** the two answer paths (keys vs adapter) diverge. Keep one
  `AnswerPrompt` entry point.

### Phase 3: background processes and subagents (opencode)

- `background`, `subagent` and `subagent_message` items with `steps`, `now`
  and `summary`; `/background`.
- App, following video 2: the helper cards, the "N running ⌄" header and its
  panel, the helper Details sheet, the "helper sent a message" rows, and the
  Background tasks sheet with live output and Stop.
- Agent-originated turns.
- **Acceptance:**
  - A `background:true` shell shows up within a second, streams output, and
    can be stopped from the phone.
  - A subagent shows nested, with its result.
  - The follow-up turn after a job ends is labelled and not counted as Luiz's
    task.
- **Risk:** opencode's job and shell endpoints are partly `experimental`.

### Phase 4: Claude Code

- The Claude adapter (stream-json and `can_use_tool`). A `switchboard-claude`
  image, unless Luiz keeps Claude on the host (open question).
  `--forward-subagent-text` for subagent text. `stop_task` for jobs.
  Hand-off to the TUI for "Open in terminal".
- Worker flags are pinned: `--setting-sources`, an explicit `--tools` list
  that includes Agent, `--permission-prompt-tool stdio`, and no `--bare`
  (it drops the Agent tool).
- **Acceptance:**
  - The same scenarios as phases 1–3.
  - Edit approvals show the `structuredPatch`.
  - A restart resumes with `--resume` on the same `session_id`.
- **Risks:**
  - The control protocol is the SDK's, and some of it is undocumented in
    `--help`.
  - Background output is only a file path.
  - The costs are real (API key), so budget flags are needed.

### Phase 5: Pi

- The Pi adapter (RPC), a `switchboard-pi` image, and a provider decision.
  No permissions, background jobs or subagents: those stay terminal-only, as
  §6 says.
- **Acceptance:**
  - Text, thinking and tool calls stream, and edit diffs come from
    `details.patch`.
  - `abort` interrupts.
  - `--session` resumes.
- **Risk:** no free model reachable from Pi today (§2.3).

### Phase 6: polish

- Plans to checklists, steering while busy, items compaction, the
  full-screen diff viewer, "Back to native" after a terminal hand-off,
  and push notifications for permission items.

---

## 9. Open questions

1. **Claude in a container or on the host?**
   - In a container (new image, API key mounted read-only, API billing) keeps
     the "development happens in containers" rule.
   - On the host keeps Luiz's subscription login, but needs
     `--allow-host-agents` and the relay on the Mac.
2. **Pi's model.** Zen's free models refuse non-opencode clients (verified).
   - Use Haiku or another paid key?
   - Run the lumo proxy for Pi workers?
   - Or Pi only through a provider Luiz picks?
3. **Default approvals per agent.** Keep "allow all inside the container"
   (today's opencode policy), or ask for edits and commands now that approving
   from the phone shows a real diff?
4. **Spoken replies.** Keep `speak` (recommended), or drop it and always
   condense `Final` with Haiku? Keeping it costs a tool call per task. Dropping
   it changes the agent's prompt.
5. **Where does the transcript live long-term?** `items.jsonl` per session
   grows. Compact on session end, or cap and refer to the harness's own
   history?
6. **Steering.** Should a message sent while the agent works interrupt-steer
   (opencode and Pi support it), or keep queueing (today)?
7. **Claude worker settings.** Even `--safe-mode --setting-sources project`
   loaded 5 plugins. Should workers get a dedicated `CLAUDE_CONFIG_DIR` in the
   image so that nothing from Luiz's Mac leaks in?

## 10. To confirm with Luiz

**How to read "So let's adapt all the content to use the known terminal stuff,
just showing the text directly."**

- **Reading A (this plan follows it).** Harnesses with a structured stream
  show their content natively. Everything else keeps the terminal exactly as
  it is today. "Adapt all the content … showing the text directly" describes
  the native side: show the agent's text itself rather than a picture of a
  terminal.
- **Reading B.** Even the fallback should stop looking like a terminal: for
  harnesses without a stream, extract the text from the captured screen
  (strip the TUI chrome, as `TerminalText.output` already does for the card)
  and show it as plain readable text, keeping the real terminal only behind
  "Open in terminal".

Luiz's later answer, "as much as possible the way it is in the video", settles
the native view. It doesn't settle B for the fallback. If he wants B, it's a
small extra phase: a "readable" toggle on the terminal page that uses
`TerminalText.output` with proportional type.

(Settled, no longer to confirm: the native look follows the video, and
"stupid agents" means subagents. See §0.)

---

## 11. What is built (phase 1, opencode)

Built on 2026-12-12 (commits 7e662a6, 13ec0d2, 850abca). Phase 1 and most of
phases 2 and 3 for opencode; Claude Code and Pi stay in the terminal.

**Server**
- `cmd/sb-relay` runs inside the opencode container: it starts
  `opencode serve` on 127.0.0.1:4096 with a random password, creates the
  session (with `ask` permissions from the key file), writes every opencode
  SSE event to `/switchboard/raw.jsonl` and carries out the commands the
  server appends to `/switchboard/in.jsonl` (prompt, interrupt, permission,
  stop_shell). In the foreground of the tmux pane it runs opencode's own TUI
  attached to the same session (`opencode --server … --session …`), restarted
  if closed: **that is the structured session's terminal** (More → Open
  terminal on the phone, `tmux attach` on the Mac), live on the same session.
- `internal/native` folds the events into the §3.3 items (`Fold`), with
  deterministic ids from opencode's ids, and journals the ops in
  `<state>/sessions/<id>/items.jsonl` with the raw offset, so a restart
  resumes where it left off (tested at five cut points). Fields with a
  leading `_` stay on the server.
- `internal/server/structured.go`: mode choice at launch, the 150 ms pump,
  signals → session status, tasks, prompts. Tasks go in as `prompt`
  commands; a task ends at the turn's end (`execution.succeeded`), with
  `Final` as its reply when it is short (≤ 400 chars) and the agent didn't
  `speak`. Interrupt → opencode's interrupt; Approve/Deny → permission
  reply `once`/`reject`.
- Routes: `GET /sessions/{id}/items[?tail=N]`, `GET /sessions/{id}/stream
  [?after=seq]` (SSE), `POST /sessions/{id}/background/{item}/stop`;
  `mode`/`mode_note` on sessions; the `session.mode` event
  (docs/contract.md).
- Default on: new opencode sessions start structured. Off with the
  `structured_sessions: false` setting, or `[structured] enabled = false` in
  the key file. An image without the `org.thenets.switchboard.relay` label
  starts in terminal mode with a `mode_note`. Sessions started before stay
  terminal.

**App**
- `SessionPage` and `TaskPage` use `NativeTranscriptSync` for structured
  workers. A complete cached transcript can resume directly. A tail needs a
  full snapshot first. The metadata poll leaves transcript updates to the
  stream reader. It validates each complete event, folds it off the main
  actor and waits for publication before consuming another. A disconnect
  retries from the accepted cursor with backoff up to two seconds. See the
  [performance suite](performance/README.md) for fixtures and budgets.
- The floating card of a structured session shows the rendered work and the
  live activity line, never the terminal (session-native.md §10).
- Edits show `+N −N` and their diffs; approvals have a row and an Approval
  sheet; a subagent's tool call is drawn by the helpers card.

**What changed from the plan**
- Transport: files only (raw.jsonl / in.jsonl on the existing outbox mount),
  no stdio or loopback-HTTP transport. The relay owns opencode's server.
- No `group` items: the app groups shell calls itself.
- Permission items name the request in `action` (edit, bash), not `tool`.
- Not built yet: `worker_transcript`/`worker_screen` tools for main, scoped
  "always" approvals from the phone, Stop for a background job in the app
  (the server route exists), background output streaming while it runs
  (the tail arrives when it ends), Haiku titles fed from `Final`, opencode's
  data folder mounted for resume after a container restart.

**Tests**: `internal/native` (folding a recorded real session, journal
restart, torn lines, deltas, junk), `internal/server/structured_test.go`
(round trip, fallback, old sessions, the items and stream API),
`structured_live_test.go` (build tag `live`: a real container on a free
model, a bash command and an approved edit), and the iOS
`NativeRecordedTests` on recorded snapshots and ops.

## Appendix: the exact commands used

```
claude --version                         # 2.1.346 (Claude Code)
opencode --version                       # opencode v2.4.3 (Mac)
docker run --rm switchboard-opencode:2.5.1 opencode --version   # opencode v2.5.1
pi --version                             # 0.82.1
claude --help ; opencode --help ; opencode serve --help ; opencode run --help ; pi --help

# Claude, run 3 (tools, background job, subagent, permission prompts)
ANTHROPIC_API_KEY="$(< ~/.config/switchboard/anthropic-api-key)" \
  claude -p --safe-mode --setting-sources project --strict-mcp-config \
  --tools Bash,Edit,Read,Agent --input-format stream-json --output-format stream-json \
  --verbose --include-partial-messages --model claude-haiku-5-5 \
  --permission-mode default --permission-prompt-tool stdio --max-budget-usd 0.30
# resume check: the same flags plus --resume <session_id>

# opencode (container, free model from the image config)
docker run -d --rm --name sbnative-oc -p 127.0.0.1:47096:4096 \
  --tmpfs /work:uid=1000,gid=1000 switchboard-opencode:2.5.1 \
  opencode serve --hostname 0.0.0.0 --port 4096
curl -u opencode:<password> http://127.0.0.1:47096/openapi.json
curl -N -u opencode:<password> http://127.0.0.1:47096/api/event
POST /api/session  {"location":{"directory":"/work"},"permissions":[{"action":"edit","resource":"*","effect":"ask"}]}
POST /api/session/<id>/prompt  {"text":"…"}
POST /api/session/<id>/permission/<per_id>/reply  {"decision":"once"}
POST /api/session/<id>/interrupt
docker run -i --rm switchboard-opencode:2.5.1 opencode serve --stdio   # prints {"url":…}

# Pi (protocol only)
pi --mode rpc --provider opencode --model <free> --session-dir <scratch> \
  --no-extensions --no-skills --no-context-files      # → 400 Model is unavailable
PI_CODING_AGENT_DIR=<scratch> pi --mode rpc --provider zen --model big-pickle …   # → 429 FreeUsageLimitError
{"id":"b1","type":"bash","command":"echo one; sleep 1; echo two"}   # bash_execution_update ×2, response
{"type":"get_state"} ; {"type":"get_messages"}
```

## 12. What is built (phase 4, Claude Code; TN-488)

Built on 2026-12-13. Claude Code is a structured harness like opencode;
choosing between them, the defaults, readiness and sign-in are in
docs/harnesses.md.

- `containers/claude`: `switchboard-claude:2.1.346-relay2`, one container per
  session on the worker network, the project at `/work`, no credentials but
  the read-only API key file (docs/harnesses.md §4).
- `sb-relay claude` (`cmd/sb-relay/claude.go`) runs `claude -p` with
  stream-json in and out, `--permission-prompt-tool stdio`, `--setting-sources
  project` and `--session-id`; sends `initialize`, then turns the server's
  commands into user messages, `interrupt`, `can_use_tool` answers and
  `stop_task`. It drops `control_response` lines (the initialize answer holds
  account details).
- `internal/native/claude.go`, the adapter: text and thinking from
  `stream_event` deltas, `tool_use`/`tool_result` as tool calls with
  `structuredPatch` diffs, `can_use_tool` as permission items (Edit approvals
  show the proposed diff), `task_*` system events as background jobs, the
  Agent tool as subagents, `result` as the turn end (an error result fails the
  task with Claude's text, e.g. "Not logged in · Please run /login").
- Not done from phase 4: `--resume` after a container restart,
  `--forward-subagent-text`, the hand-off to the TUI, budget flags.
