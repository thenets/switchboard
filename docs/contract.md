# Server ↔ agent session contract (first cut)

This is what the code does today. It is the starting point for TN-469, not
the finished design.

## Host

Each session runs in a terminal held by a private tmux server
(`tmux -L switchboard`). The switchboard server is not its parent: stopping or
restarting the server leaves every session running. `pipe-pane` sends all
terminal output, whether the server is up or not, to `switchboard pipe-log`
(hidden). It filters recognised credentials and appends the output to
`<state>/sessions/<id>/terminal.log`. At the `terminal_log_mb` setting
(5 MB by default) it rotates the log to `terminal.log.1`, keeping one old
file. Screens come from tmux.
Retention (docs/production.md, step 3) removes an ended session's folder
14 days after it ended. herdr-core can take tmux's place behind `server.Host`.

Agents with `[container]` in their key file run inside a sandboxed Docker
container started in that terminal (see the README, "Sandboxed agents").

## Key file (one per agent)

`internal/agent/agents/<name>.toml`, or `~/.config/switchboard/agents/<name>.toml`
to add or override one. It holds:

- `command`: how to start the agent. `{switchboard}` becomes the switchboard
  binary's absolute path (used to pre-allow the reply command).
- `keys.submit`, `keys.interrupt`.
- `screen.busy`, `screen.ready`: regexes over the visible screen.
- `[[prompts]]`: screens that need a human answer, with `match`, `allow` and
  `deny` keys. `switchboard approve|deny` sends them. Nothing answers a prompt
  on its own.

The screen is read once a second, in this order: a prompt (session
`waiting`), then busy, then ready (`idle`). An unrecognised screen keeps the
last status.

## Sending

A message becomes a task (`queued`). When the session reads `idle`, the server
pastes the text as one bracketed paste, marked `[voice] `, and presses submit.
The first message of a session starts with the standing instruction (see
`server.StandingInstruction`).

A message the phone dictated (`"voice": true`, owner only) first goes
through the voice cleanup: Haiku's word-level fixes, at most 1.2 s, raw text
on any failure. When it changed the text, the paste gains the transcript on
a second line, `[as heard: <raw>]` (docs/voice-cleanup.md).

Before the cleanup, the project's known mishearings are swapped in a
dictated text (whole words, any case, never inside code); the task keeps
the transcript as heard in `raw` (docs/vocab.md, "The swap"). An owner
message may carry `"heard"` with `voice`: the dictated draft as recognised,
before Luiz fixed it by hand; the server learns the fixes from it. A typed
owner message (no `voice`) teaches the project's word list its words.

A voice-conversation turn Luiz began by talking over the spoken reply (the
app's barge-in) is sent with `"interrupted": true` as well (owner, with
`voice` and `conversation`; ignored otherwise). The task keeps
`interrupted: true`, and the paste gains a line `[interrupted: Luiz talked
over the spoken reply; your replies to his earlier messages were not read
aloud]`, so the main session can fold anything important from those
replies into its one answer (docs/voice-call.md, "Barge-in").

A voice-conversation turn (owner, `voice` and `conversation`) is kept with
`conversation: true` on its task: the only kind of turn the main session's
`end_call` may end ("Voice goodbye", "end_call").

## Replies

The agent replies by running `<abs path>/switchboard speak "<short line>"
[--spoken "<the same, as said aloud>"]`. The server reads the displayed prose in order.
Headings, tables, lists, fenced code and details stay on screen. It accepts the legacy `--spoken` option for
compatibility and ignores its value. The `speak` event and task replay
use the same derived speech text. The task stores `spoken` only when
formatting or details make it differ from `reply`.
It reads `SWITCHBOARD_SESSION`, `SWITCHBOARD_URL`, `SWITCHBOARD_PIN` and
`SWITCHBOARD_TOKEN`, set in the terminal's environment; the token may speak
for that session only. The absolute path is used because agents' shells often rebuild
`PATH` from the user's profile.

`speak` finishes the session's running task with that line as its reply. If
the agent goes idle after working without speaking, the task finishes after a
few seconds with a note instead of a reply.

A container session gets no server address and its network cannot reach
the server: `switchboard speak` in the image appends `{"text": ...}`
(with `"spoken"` when given) to
`/switchboard/outbox.jsonl`, a per-session folder the server reads each
tick.

Two optional fields (the main session's `speak` and `wait_for_result`
tools; also on `POST /speak`): `"details"` is kept on the task
(`details`) and shown under the reply on screen only.
`{"later": true, "text": note}` ends the running task with nothing said
(note `result follows: <note>`, event `voice.later` first) when that task
was acknowledged aloud, and the result is spoken later as a line of its
own. The note is the main session's note to itself and is never said or
shown (TN-492): on a task nobody acknowledged he hears the fixed line
"I'll tell you when it's done."; with no task of his running (a
`[switchboard event]` turn, or a second `wait_for_result` in one turn)
nothing happens but a `voice.later` event without a task, for the log
(`srv.voice.later` in `switchboard diag`) ("Voice pacing" below). A line `{"heard_as": {"heard": "tail scale", "meant":
"Tailscale"}}` (the main session's `heard_as` tool) says nothing and
touches no task: it saves a mishearing for the main session's project,
swapped from its next spoken message on (docs/vocab.md). A line
`{"end_call": true, "why": "..."}` (the main session's `end_call` tool)
ends the voice conversation its turn came from ("Voice goodbye", "end_call"
below).

## Connection and pairing

By default `serve` and `install` follow private LAN and tunnel addresses
(IPv4 and IPv6). `--addr IP:PORT` selects a single device address plus
local loopback on that port. The pairing QR repeats `url=` for each active
device address, with one `pin=` and one single-use `code=`. The phone
races pinned probes and claims once. Clients decline redirects. The
[security guide](security.md) describes the existing public-key fingerprint,
the explicit `--any-address` mode and rotation.

## Events

The CLI and phone upgrade `GET /events` over TLS with the device bearer
token in the Authorization header. All app views share one WebSocket.
Each text frame contains one JSON event or a control message beginning
with `:` (`: connected`, `: ping` every 15 seconds, `: gap`, `: reset` or
`: bad after`). A reset clears a cursor ahead of the server. Client data
frames close the socket. Commands and voice turns use separate HTTPS
requests. The session-specific structured op stream remains SSE.
Older apps can omit the upgrade and receive the same events as SSE
with `data: ` before each JSON object. Both transports use the same
authorization, optional `session` filter, and replay rules.

Every change is an event: appended to `<state>/events.jsonl` (rotated at
the `events_mb` setting, 20 MB, to `.1`, `.2`, `.3`) and streamed on
`GET /events`. `GET /events?after=<seq>` first replays the stored
events after that seq, oldest first and across the rotated files, then
streams live ones, none twice; when some after it were already rotated
away it sends a `: gap` control before the first. Past
`server.restarting` events are not replayed. Types today: `session.started`, `session.status`,
`session.replaced`, `session.prompt`, `session.answered`, `session.interrupted`,
`session.reattached`, `session.stop_requested`, `session.stop_answered`,
`session.withdrawn`, `session.title`, `request.filed`, `request.answered`,
`request.withdrawn`, `request.dropped`, `voice.approved`, `voice.decision`, `voice.end`,
`profile`, `task.queued`, `task.status`, `speak`, `task.done`,
`task.failed`, `task.lost`, and the channel and schedule events of
docs/channels.md (now with `channel.renamed` and `channel.withdrawn`).
The `request.*` events carry the request's id in `request`, and no
channel, so the main session gets them.

- `server.restarting` (no session, no channel; every client gets it,
  whatever its `?session=` filter or role): the server is stopping
  gracefully (SIGTERM or SIGINT) and will be back soon. It is the last
  event on the stream, which then ends. Clients reconnect with their
  usual backoff; the app does (`CallLine.events()`: 1 s, doubling to
  10 s) and needs nothing new for it. It is in `events.jsonl` too.
  `GET /sessions/{id}/stream` is ended the same way, with a
  `: server.restarting` comment instead of an op, so no op decoder trips
  on it; the app reconnects from its last seq.

- `voice.end` (session: the main session, task: the goodbye's task, status
  `goodbye`): Luiz said goodbye in a voice conversation and the server
  answered it ("Voice goodbye" below). Text: `Luiz said goodbye by voice
  ("ok bye") and the voice conversation ended. He heard: "<line>"`, or,
  after the main session's `end_call`, `Luiz asked to end the voice
  conversation ("<his words>") and you ended it with end_call. He heard:
  "<line>"`. The app ends the conversation; the main session takes it as a
  note, not a turn.
- `voice.ack`, `voice.progress`, `voice.later`, `voice.job` (session: the
  main session, task: the acknowledged turn's task): "Voice pacing" below.
- `profile` (no session): Luiz changed his profile; text is the profile in
  one line ("Name: Luiz. Preferred name: Luiz. Spoken lines are in English.").
- `vocab` (text: a project, `main` or a folder; session: the main session
  for `main`; channel: the channel on that folder; `data.version`,
  `data.words`): that project's word list for the phone's recognizer
  changed. The phone downloads it with `GET /vocab` for its next listen.
  Never sent to the main role (docs/vocab.md, "The push").

## Word lists (docs/vocab.md)

Owner only:

- `GET /vocab?session=ID|channel=ID|project=KEY`: `{project, version,
  words, built, pairs}`. The words (at most 100) go on the recognition
  request as hints; `pairs` are the known mishearings (`heard`, `meant`,
  `source` machine|typed|edit|spoken|luiz, `count`, `at`), swapped on the
  server. A project's first list is built during the request.
- `POST /vocab/fixes {session|channel|project, heard, meant}`: a pair by
  hand; `DELETE /vocab/fixes?session=…|channel=…|project=…&heard=…` drops
  one. CLI: `switchboard vocab [fix|forget]`.

## Structured sessions (docs/native-sessions.md §11)

An agent whose key file has a `[structured]` table (opencode today) and whose
image carries `sb-relay` starts with `mode: "structured"`: the server drives
the harness's own API through `sb-relay` instead of the terminal's keys and
screen. Every other session has `mode: "terminal"` (with `mode_note` saying
why, when structured was asked for). The setting `structured_sessions`
(default true) or `[structured] enabled = false` turns it off for new
sessions.

- Sending: a task becomes a `prompt` command (first one with the standing
  instruction); it ends at the end of the agent's turn, with the turn's last
  text as the reply when short and nothing was spoken.
- Status comes from the stream: busy, idle, waiting (a permission request:
  `prompt` is its action, `prompt_text` its title and diff, plus
  `prompt_request`). Approve/deny reply to that request; interrupt aborts the
  turn.
- `GET /sessions/{id}/items[?tail=N]`: `{seq, items, state}`, the folded
  items (`tail`: the last N top-level items).
- `GET /sessions/{id}/stream?after=<seq>`: SSE, one op per `data:` line
  (`add`, `delta`, `update`, `done`, `state`, `noop`); `{"op":"reset"}` when
  the server can't replay from that seq (re-read `/items`). Pings every 15 s.
- `POST /sessions/{id}/background/{item}/stop` (owner): stops a background
  shell job.
- Event `session.mode` when a session starts (with its mode); `session.prompt`
  carries `data: {tool, request}` for a structured permission.

## Closing sessions (the main session asks, Luiz confirms)

The main session never stops a session. Its `stop_worker(session, why?)`
tool (`switchboard request-stop SESSION --why W`) files a request, and the
session waits for Luiz's answer (`internal/server/stop.go`):

| Call | Role | What it does |
|---|---|---|
| `POST /sessions/{id}/stop-request` `{why}` | main only (the route is `drive`; the owner is refused, he stops sessions himself; a worker's token gets 403) | Sets the session's `stop_asked` (time) and `stop_why` (up to 200 characters) and emits `session.stop_requested` ("The main session wants to close vita: <why>"). Answers `{session, filed}`. **One request per session:** asking again while one waits changes nothing (`filed: false`, no event). Refused for a channel's session (404, as if it did not exist), the main session itself, a session already ended, and a pending start (Luiz denies that instead). |
| `POST /sessions/{id}/approve?prompt=stop` | owner | Does what `DELETE /sessions/{id}` (`switchboard stop`, Archive in the app) does: the terminal and container go, a running task fails "closed by Luiz at the main session's request", and the session stays listed as `exited`. Emits `session.stop_answered` (status `allow`, "Luiz approved closing vita."), then `session.status` exited. |
| `POST /sessions/{id}/deny?prompt=stop` | owner | Drops the request; the session runs on. `session.stop_answered` (status `deny`, "Luiz declined closing vita."). |

Only `?prompt=stop` answers a stop: a bare approve (no `prompt`) answers a
terminal prompt as before, never a stop, so a tap meant for a permission
prompt can't close a session. The CLI: `switchboard approve|deny SESSION
--stop`. A session that ends any other way loses its request. Requests are
in `registry.json` and survive a restart. Five requests are five pending
sessions, five events and five cards in the app (docs/design/chat.md §7.5
item 10).

## Voice approval

The server handles the owner's spoken decisions addressed to the main
session before cleanup or model delivery. A single structured worker
permission (`session.prompt` with a request ID, outside channels) accepts
the exact decision words from iOS `Call.decision`, including "allow" and
"deny". The server sends the same one-time grant or rejection as a tap.
If another eligible request also waits, the server asks Luiz to tap and
leaves both pending. It reports approval through `voice.approved` and
denial, ambiguity or delivery failure through `voice.decision`.

For starts, stops and action requests the batch rule is as follows
(`IsVoiceApproval` and `voiceApproval` in `internal/server/stop.go`):

1. It applies only to a message to the **main session** sent with
   `"voice": true` by an **owner** token (`POST /sessions/{id}/messages`).
   The main role's voice flag is ignored, workers can't send messages, and
   typed text never counts. It is checked on the words as heard, before the
   voice cleanup.
2. The message must be a short affirmative: lower-cased, every character
   that is not a–z read as a space, the filler words *please, ok, okay, um,
   uh, oh, well, so, just, now, then* dropped, then **at most 5 words**, all
   from these lists, at least one of them approving:
   - approving: *allow, approve, approved, yes, yeah, yep, confirm,
     confirmed*, the Portuguese *sim, aprovar, aprova, aprovado, aprovo*,
     and the phrases *go ahead* and *do it*;
   - allowed with them: *all, them, it, both, everything, these, those, the,
     sessions, close, stop, do, go, ahead*, and for the other requests
     *channel, channels, archive, delete, remove, task, tasks, schedule,
     schedules*. ("cancel" is not on it: "cancel that" may mean no.)

   So "allow", "Yes, close them", "approve all", "okay allow it" match;
   "allow me to explain", "close them all" (no approving word), "don't
   allow it", "no", "sure" and anything longer do not.
3. Something must be pending: the main session's stop requests, its
   other action requests ("What the main session can do") and the worker
   starts it asked for (`pending_start`). Channels waiting for approval and
   terminal prompts are not answered by voice.
4. **Without a worker permission, a bare "allow" approves the pending batch**, oldest
   first: he answers the batch he just heard about. Each is answered as
   if tapped (`session.stop_answered` "… by voice", `request.answered`
   "… by voice. It is done.", or the start's `session.answered`).
5. The message is consumed: it is kept as a finished task of the main
   session with `voice: true` and the reply "Approved: closing vita and
   api, and starting docs." (grouped as closing, deleting, stopping,
   cancelling, removing, starting; "Could not finish deleting #old." when
   one failed), said back like a reply (`speak`), and
   `voice.approved` tells the main session what was approved. It is never
   pasted to the main session.

When nothing is pending, or the words don't match, the message goes to the
main session as usual. The trade-off: a bare "yes" meant for the main
session's own question approves the pending confirmations instead, while
any are pending; the main session's prompt tells it that.

## What the main session can do

An audit of every action Luiz has (API routes, the CLI, the app) against
the main session's tools (`containers/main/main.mjs`), and the rule for
each. Three answers:

- **main can**: it does it at once, through its own token. These touch only
  its own pending requests, or are harmless and reversible. Each emits an
  event, so the app updates and the main session says so.
- **main can, Luiz confirms**: it files a request (one per action and
  target), the app shows one card for it (Allow / Not now), and the server
  does it only when Luiz answers it: a tap, `switchboard approve REQUEST
  --request`, or a spoken "allow" (see "Voice approval"). These close,
  remove or stop something.
- **owner only**: the main role gets 403. These are Luiz's own powers or
  decisions.

During a claimed owner turn, Main can use `check_local_path` to check
whether a specific file or directory exists on the Switchboard server.
`POST /main/project-path` takes `{turn,path}` with an absolute path and returns
`{exists,kind}`. The kind, when present, is `file` or `directory`. This
covers missing project folders directly below a configured local project
root as well as paths within existing projects. The check returns only
metadata and creates no worker, channel, approval, or task. Paths outside
the configured roots, protected paths, and links below the roots are
rejected. An error means Main could not verify the path.

Main can send a single verified action to a local
`POST /sessions/{id}/messages` or `POST /channels/{id}/tasks` endpoint with
`{"action":{"tool":"read","target":"README.md"}}`. An action can also carry
`content` for `write` or `edit`, and an exact `before` fragment for
`edit`. The server stores Main's origin with the queued task. The submitting device
can read its outcome at `GET /project-actions/{id}`.

Main-created channels use the configured project folder without cloning it.
They default to project mode. For a named coding harness, Main requests
a [reviewed assignment](channels.md#main-coding-assignments) through
restricted local Codex. A standalone Claude Code or opencode request
also needs explicit approval to use Codex, even with automatic starts.

A blocked action may include a `project_job.rewrite.pattern` with one
specific safe tool and target. Submit that action directly as the JSON body
of `POST /project-actions/{id}/rewrite`, using the blocked task's ID.
Main needs a later claimed owner turn and the original Main device. The
originating paired owner device can submit the rewrite directly. Replaying
an accepted rewrite returns its existing task. The task's
`project_job.rewrite.next` links to the accepted rewrite for outcome lookup
when a response was lost. A rewrite has a new task ID and independent
permission checks, with a maximum of two attempts in the chain.

`GET /project-permissions/rules`, `POST /project-permissions/rules` with
`{project,tool,target}`, and `DELETE /project-permissions/rules/{id}`
are owner-only. Single-file removal uses the existing `/requests` surface
with kind `worker.permission`. See [project actions](security.md#main-dispatched-project-actions-tn-477).

Main or the owner can open a project task on an approved standalone
verified worker using `POST /sessions/{id}/project-tasks`. The submitting
device queues individual reads and removals at
`POST /project-tasks/{id}/actions` with an `operation` ID and an `action`
object. The operation ID identifies one submission in that task. The
submitting device can end the task at `POST /project-tasks/{id}/finish`.
The owner can also cancel the parent task with the usual task action.

The owner receives `worker.permission.review` cards in `GET /requests`.
Each card lists its members in the order required by
`POST /project-permissions/reviews/{id}/approve` or `.../deny`.
The body carries the displayed request IDs in `members` and may name one
approved member in `remember`. The server rejects an out-of-date list and
checks the standing rules, file snapshots and task scope before releasing
results. Active grants are shown by `GET /project-permissions/grants`.
The owner revokes one using `DELETE /project-permissions/grants/{id}`.

The owner can resend legacy work held because its sender is ambiguous with
`POST /tasks/{id}/resend` and an optional `{"session":"worker"}` field. It
copies the stored message to one new direct owner task.

The server enforces every row (`internal/server/api.go`, the `drive` and
`owner` rights, and the checks in `actions.go`); main.mjs only offers the
tools. The main session never answers a request, and the owner never files
one: he does these things himself.

| Action | Luiz (route / CLI / app) | Main session | Why |
|---|---|---|---|
| List sessions, agents, tasks, channels, schedules, settings, profile, machines | `GET` routes / `ls`, `channels`… / app | main can (`list_*`, `get_*`) | Reading. Channel conversations stay hidden from it (docs/channels.md). |
| Start a worker | `POST /sessions` / `start` / New session | Main can start a local `project` worker or restricted Codex on macOS host isolation; under `ask` Luiz approves the start | Main needs a verified pre-execution boundary. See [project actions](security.md#main-dispatched-project-actions-tn-477). |
| Read harnesses | `GET /harnesses` / `harnesses` / New session, a machine's page | main can (`list_harnesses`) | Reading: per machine, installed, signed in, ready, default. |
| Set a machine's default harness | `POST /machines/{name}/default-harness` (`this`: the server) / `machines default` / a machine's page | no | Machines and settings are his. |
| **Cancel its own pending start** | (deny it) | **main can** (`cancel_worker_start`, `POST /sessions/{id}/withdraw`, `switchboard withdraw S`) | Only its own request; there is no terminal yet. Emits `session.withdrawn`. |
| Send to a worker, interrupt it, read its screen | `POST …/messages`, `/interrupt`, `GET …/screen` | main can | Unchanged. |
| **Rename a session** | `POST /sessions/{id}/title` / `rename S T` / Rename… | **main can** (`rename_worker`) | A name is reversible. Never a channel's session (404). Emits `session.title`. |
| Close (stop) a worker | `DELETE /sessions/{id}` / `stop` / Archive | main can, Luiz confirms (`stop_worker`, `POST /sessions/{id}/stop-request`) | Ends its work ("Closing sessions"). |
| Answer a prompt, type into a terminal, scroll, size, attach | `approve|deny`, `/input`, `/scroll`, `/size`, `/attach` | owner only | Main never approves its own requests or a worker's prompt. |
| Create a channel | `POST /channels` / `channel new` / New channel | main can; under `ask` Luiz approves it | Unchanged. |
| **Cancel its own pending channel request** | (deny it) | **main can** (`cancel_channel_request`, `POST /channels/{id}/withdraw`, `channel withdraw C`) | Only its own request; nothing is on disk yet. Emits `channel.withdrawn`. |
| **Rename a channel** | `POST /channels/{id}/rename` / `channel rename C N` | **main can** (`rename_channel`) | Reversible. A pending channel's clone and branch take the new name; an approved one keeps its clone folder and branch (`sb/<old>`), so no git or folder move happens. Emits `channel.renamed` (status: the old name). |
| **Set a channel's topic** | `POST /channels/{id}/topic` / `channel topic C T` | **main can** (`set_channel_topic`) | Reversible. Emits `channel.updated` (status `topic`). |
| Instructions, icon, colour | `POST /channels/{id}` / Instructions, Customize | owner only | His standing instructions for the worker and his look. |
| Send a task to a channel | `POST /channels/{id}/tasks` / `channel send` | main can | Unchanged. |
| **Close (archive) a channel** | `POST /channels/{id}/archive` / `channel archive` / Archive | **main can, Luiz confirms** (`close_channel`, kind `channel.archive`) | Stops its session, fails its queue, pauses its schedules. |
| **Re-open an archived channel** | `POST /channels/{id}/unarchive` / `channel unarchive` | **main can** (`reopen_channel`; `channels --archived` lists them) | Main can reopen the channel. Luiz’s schedules stay paused until he resumes them. Emits `channel.unarchived`. |
| **Delete a channel** | `DELETE /channels/{id}` (archived only) / Delete (archives first) | **main can, Luiz confirms** (`delete_channel`, kind `channel.delete`) | Removes it for good. Approved, it archives first, then deletes, as the app does. |
| **Stop a channel's session** | `POST /channels/{id}/stop` / `channel stop` / Stop | **main can, Luiz confirms** (`stop_channel_session`, kind `channel.stop`) | Fails the running task. |
| Merge a channel's branch | `POST /channels/{id}/merge` / `channel merge` | owner only | It is his approval of the channel's work, written into his repo. |
| Approve or deny a pending channel | `/approve`, `/deny` | owner only | Main never approves its own requests. |
| **Cancel a queued or running task** | `POST /tasks/{id}/cancel` / `cancel TASK` (new) | **main can, Luiz confirms** (`cancel_task`, kind `task.cancel`): its workers' tasks and channel tasks it queued; never its own conversation, never Luiz's channel tasks | Stops work. Queued: it never runs. Running on a channel: its session stops and the queue goes on. Running on a worker: the agent is interrupted. Note "cancelled by Luiz"; a scheduled run is not retried. |
| Edit a queued task | none | none | Nobody has it; cancel and send again. |
| Mark a task resolved | `POST /tasks/{id}/resolve` | owner only | His Tasks tab. |
| Add a schedule, pause one | `POST /schedules`, `/pause` | main can | Unchanged. |
| **Resume a schedule** | `POST /schedules/{id}/resume` | **main can resume a schedule it created and paused** | Luiz can resume any paused schedule in an open channel. |
| **Remove a schedule** | `DELETE /schedules/{id}` / `schedule delete` | **main can, Luiz confirms** (`remove_schedule`, kind `schedule.delete`) | Removes it for good (pausing does not need him). |
| **Withdraw one of its requests** | (deny it) | **main can** (`withdraw_request`, `POST /requests/{id}/withdraw`) | Only its own; a stop request can't be withdrawn. Emits `request.withdrawn`. |
| Restart a worker | none | none | Nobody has it: stop and start again. |
| Pairing, devices, revoke | `/pair`, `/devices` | owner only | Security. |
| Rotating the TLS key | `POST /tls/rotate` | owner only | Unpairs every other owner device (docs/security.md). |
| Settings (`main_starts_workers`, session policy, voice cleanup, retention) | `PUT /settings` | owner only | Main must not widen its own rights. |
| Profile | `POST /profile` | owner only (main reads it) | His. |
| Machines: add, change, trust, remove, check, ack | `/machines…` | Main can request `machine.enroll`. Only the signing phone can approve it. | Main reads names and states. |
| Recent files (was the Make tab's, removed in TN-501; no app caller now) | `GET /files/recent` | owner only | Paths of his files. |
| **End the voice conversation** | none | **main can, only the conversation its turn came from** (`end_call`, an outbox line, no route) | When Luiz asks to end the call in words the goodbye rule misses ("Voice goodbye", "end_call"). |
| **Teach a mishearing** | `POST /vocab/fixes` / `vocab fix` | **main can, its own project only** (`heard_as`, an outbox line, no route) | A pair (heard, meant) swapped in his later spoken messages to it; he can see and drop them (`vocab`, `vocab forget`). Read or drop a list: owner only (docs/vocab.md). |

### Action requests

`internal/server/actions.go`. Kinds: `channel.archive`, `channel.delete`,
`channel.stop`, `task.cancel`, `schedule.delete` (the CLI also takes
`archive-channel` and `channel-archive`).

| Call | Role | What it does |
|---|---|---|
| `POST /requests` `{kind, target, why}` | main only (`drive`; the owner gets 400, a worker 403) | Checks the target as the main session sees it and files the request: `{request: {id, kind, target, label, title, detail, why, asked}, filed}`. `title` is the card's question ("Close #docs?", "Delete #old?", "Stop #docs's session?", "Cancel a task on vita?", "Remove a schedule on #ops?"), `detail` what approving does. **One per action and target**: asking again changes nothing (`filed: false`, no event). Emits `request.filed`. Refused for a channel still pending (its own: "withdraw it instead"), an archive of an archived channel, a stop with no session running, a task that is closed or not its to see. |
| `GET /requests` | owner, main | Everything waiting for Luiz, oldest first: these requests and the stop requests (kind `session.stop`, id `stop-<session id>`). A request whose target is gone or already in that state is dropped first (`request.dropped`); the server also checks every second. |
| `POST /requests/{id}/approve` | owner | Does it through Luiz's own code (`ArchiveChannel`, archive then `DeleteChannel`, `StopChannel`, `CancelTask`, `DeleteSchedule`) and emits `request.answered` (status `allow`, "Luiz approved closing #docs. It is done."). If it fails, the request is still gone, the answer is the error, and `request.answered` has status `failed` and says why. `stop-<id>` answers a stop request. |
| `POST /requests/{id}/deny` | owner | Drops it; `request.answered` (status `deny`, "Luiz declined closing #docs."). |
| `POST /requests/{id}/withdraw` | main only | Drops one of its own (not a stop request); `request.withdrawn`. |

Requests are in `registry.json` (`requests`) and survive a restart. The
app shows one card per request in the main chat (`ActionRequests` in
`ios/Sources/StopRequests.swift`), the same needs row, card and Allow /
Not now as a stop request. The CLI: `switchboard request KIND TARGET
[--why W]`, `request withdraw ID`, `requests`, `approve|deny ID --request`
(or `requests approve|deny ID`).

#### Machine enrollment

`switchboard machines add lab --host 192.0.2.2 --user dev --request`
uses `POST /requests` with `kind` set to `machine.enroll`, `target` set to
`lab` and a `machine` object with `name`, `host`, `user`, optional `port` and
`roots`. The server owner selects the setup identity with
`serve --ssh-setup-key FILE`. For an agent-backed identity, the owner supplies
its public key and `--ssh-setup-agent SOCKET`. Main cannot select a key or
supply a password.

The signing iPhone answers through the usual approve and deny routes.
Voice and CLI approvals are excluded. An approval lasts ten minutes,
including any wait for renewal and the independent certificate login.
`request.answered` with `allow` records approval. Watch for `machine.added`
on success or `request.answered` with `failed` if setup fails or expires.

For owner setup, use `machines add` with `--enroll --key /absolute/path`
or `--enroll --password` on the server host. Use the same name, account,
host and port to migrate a legacy record. Verify the host fingerprint
independently. The CLI stages the account at `POST /machine-enrollments`.
The owner-only `POST /machine-enrollments/{id}/{operation}` supports
`confirm`, `apply`, `commit`, `resolve` and `rollback`. Resolve checks for a
commit and fences any late commit before the CLI undoes its marked rule.
A recovery notice under `<state>/ssh/enrollments/` identifies the account
and marker if cleanup cannot be confirmed. See [SSH](ssh.md).

#### Scheduled work waiting for SSH

An undelivered attempt fails with `error_code` set to `ssh_cert_expired`.
The run remains `waiting` with the step in `needs_ssh`. `GET /schedules`
includes the failed task ID in `ssh_hold` while blocked. After renewal and
journal replay only the interrupted work resumes. The owner can skip that
step with `POST /plans/{id}/skip-ssh/{task}`, which returns the updated
plan. Dependent steps follow normal skip rules.

**Deleting never touches the project folder.** What `DELETE
/channels/{id}` does, checked for this: it removes the channel, its tasks
and its schedules from the registry; a channel on a plain folder works in
that folder itself and nothing on disk is removed; a channel on a git repo
has its own clone under `~/projects/.switchboard-channels/`, which is
removed only when it is clean and `sb/<name>` has no commit the repo lacks,
otherwise the delete is refused and says why (the uncommitted files or the
unmerged branch). The repo itself is never written. Through a request, a
refused delete leaves the channel archived. `TestDeleteRequestKeepsFilesOnDisk`
checks all three.

## Profile

The owner's profile (`internal/server/profile.go`), kept in
`registry.json`:

| Field | Meaning | Default |
|---|---|---|
| `name` | His name | "" (not set) |
| `call_me` | What spoken lines call him | the name |
| `pronunciation` | Optional hint for how the name sounds ("LOO-eez"); never written into a line, given to the main session | "" |
| `language` | The language of spoken lines, as a name ("English", "Portuguese") | English |

| Call | Role | What it does |
|---|---|---|
| `GET /profile` | owner, main | The profile, defaults filled in (`call_me` is the name when not set). A worker's token gets 403. |
| `POST /profile` `{name?, call_me?, pronunciation?, language?}` | owner | Changes the fields given: a field left out keeps its value, `""` clears it back to its default. Spaces are collapsed; names and `call_me` are at most 60 characters, the pronunciation 100, the language 40, all printable. Emits `profile`. The main role gets 403. |

The CLI: `switchboard profile [--name N] [--call-me N] [--pronunciation P]
[--language L] [--json]` (no flag: show it). The main session reads it at
the start of each of its conversations and when a `profile` event comes, and
its system prompt gives the preferred name and language. The server uses
the name in the goodbye. Routine replies omit it unless requested or
relevant to the task (`containers/main/main.mjs`, tool `get_profile`).

## Voice goodbye

When Luiz says a short **goodbye** in a voice conversation, the server ends
the conversation with a closing line about what is still going on; the main
session's model never sees the goodbye. Like voice approval, it is decided
from his words as heard (`IsVoiceGoodbye` and `voiceGoodbye` in
`internal/server/goodbye.go`):

1. It applies only to a message to the **main session** sent with
   `"voice": true` **and** `"conversation": true` by an **owner** token
   (`POST /sessions/{id}/messages`). The app's voice mode sets
   `conversation`; dictation in the composer and typed text don't, so a
   typed or dictated "bye" goes to the main session as usual. The main
   role's flags are ignored.
2. **Voice approval comes first**: when its rule matches and something is
   pending, the message is an approval. (The two word lists never overlap,
   and a test checks that.)
3. The words: lower-cased, accents and apostrophes dropped ("até" is
   *ate*, "that's" is *thats*), split on everything that isn't a letter or
   digit, **at most 12 words**. Read from the left, the longest phrase
   wins at each word; every word must be part of a goodbye, an extra, filler,
   a negation or a name, and at least one goodbye must be there. A word
   said twice in a row ("that's that's fine") counts once. A negation
   (*no, não*) may not share its clause (the words between punctuation)
   with a goodbye: "No, that's fine. Let's finish the call" matches, "não
   encerra a chamada" and "no end the call" do not:
   - goodbyes: *bye, bye bye, byebye, goodbye, good bye, bye now, see you,
     see ya, cya, see you later / soon / tomorrow / around, talk later, talk
     soon, talk tomorrow, talk to you later / soon / tomorrow, speak soon,
     speak later, catch you later, later then, good night, goodnight, night
     night, have a good night, have a good one, take care, that's all,
     that's it for now / today / tonight, that's enough for today, I'm done
     for now / today, signing off, over and out*; Portuguese *tchau, tchau
     tchau, até mais, até logo, até amanhã, até depois, até a próxima, boa
     noite, falou, fui, adeus, por hoje é só, por hoje é isso, é isso por
     hoje, só isso por hoje*; asking to end the call (TN-503): *end the call,
     finish the call, stop the call, end call, end / finish the
     conversation, hang up, you can hang up, you can end the call, let's hang
     up, let's finish (the call / here), let's end (the call / here), let's
     stop (the call / here), we're done (here), I'm done (here), that will
     be all, that'll be all*; Portuguese *encerrar, encerra, pode encerrar,
     desligar, pode desligar, terminar a chamada, encerrar a chamada, encerra
     a chamada, pode encerrar / terminar / desligar a chamada*;
   - extras: *for now, for today, for tonight, now, then, again, everyone,
     everybody, por hoje, por enquanto, então*;
   - filler: *ok, okay, um, uh, oh, ah, hm, hmm, well, so, alright, all
     right, right, yeah, hey, thanks, thank you, thanks a lot, thank you so
     much, cheers, great, cool, perfect, nice, valeu, obrigado/a, muito
     obrigado/a, beleza, bom, tá, certo, pronto, please, that's fine,
     that's ok / okay, por favor, tudo bem, tudo certo*;
   - negations: *no, não* (see above);
   - names: his `name` and `call_me` (each word), and *Switchboard*.

   So "bye", "ok bye Luiz", "bye Switchboard", "that's all for now",
   "thanks, see you", "valeu, tchau" and "até mais" match; "say bye to the
   vita worker", "close the session and say goodbye to it", "bye vita",
   "that's it" (bare), "that's all the tests", "thanks" and "ok" do not; nor
   do "no, don't end the call", "end the call with the vendor tomorrow",
   "finish the call notes", "I'm done with the tests" or "pode encerrar o
   vita".
4. The message is **consumed**: it is never pasted to the main session. It
   is kept as a finished task of the main session (`voice: true`, the words
   as heard, the line as its reply), and the server emits, in this order,
   `speak` (the line), `task.done`, and `voice.end`. Nothing is stopped:
   workers, channels and schedules go on.
5. If the target isn't the live main session or the words don't match, the
   message goes on as usual (cleanup, then the main session).

### end_call

Words the rule misses ("ok, I think we can wrap up the call now") reach
the main session as a turn. Its `end_call` tool, for when Luiz clearly asks
to end the call, writes `{"end_call": true, "why": "<his words>"}` to its
outbox (only on a `[voice]` turn). The server ends the conversation as for
a spoken goodbye, with the same line from the same state and the same
`speak`, `task.done`, `voice.end` (status `goodbye`, the note saying he
asked and `end_call` ended it), but only the one that turn came from:

- the turn must be a voice-conversation turn (`conversation: true` on the
  task: the app's voice mode), either still running, or the main session's
  newest task answered less than 2 minutes ago and not already ended by a
  goodbye;
- running, the turn gets the line as its reply; already answered (it
  called `speak` first), the line is its own entry;
- anything else (a typed or dictated turn, no turn, a worker or channel
  session, a second `end_call`) is refused, logged as
  `srv.voice.endcall ended=false` with why.

The line is worded outside the lock, at the end of the poll that read the
outbox line.

### The goodbye line

Built from the state at that moment (`goodbyeStateLocked`), never from the
conversation:

- **still working**: live workers and channel sessions that are busy or
  have a running task, each with its task's first 8 words (or its title);
- **waiting for Luiz**: the main session's close requests and other
  action requests (counted as closes), the worker starts
  and channels it asked for (`pending_start`, pending channels), and
  workers whose screen asks him something (`waiting`);
- **due soon**: tasks queued anywhere but the main session, and schedules
  not paused that run within the hour (soonest first);
- **out of reach**: remote machines in the state reconnecting, error, key
  refused or host key changed (not the ones never trusted yet).

The main session itself is never mentioned. The rules for the line:

1. One or two short spoken sentences, at most **220 characters**. The first
   is a goodbye with `call_me` ("Okay, bye Luiz."); the rest go, in this
   order, into the second: what is still working, what waits for him, what
   is due soon, the machines out of reach.
2. With nothing in the state: a warm goodbye only ("All quiet. Bye Luiz,
   talk soon.").
3. Only what the state shows: no other sessions, numbers or advice. In the
   profile's language.
4. **Haiku** (`claude-haiku-5-5`, low effort, thinking off, 120 max
   tokens) words it, with at most **1.5 s**. Its line is used only when it
   is non-empty, ≤ 220 characters, at most two sentences, has no markup,
   names no session, channel or machine the state doesn't mention, and, for
   a quiet state, has none of *still, working, running, waiting, queued,
   pending, busy, unreachable, offline, scheduled* (or their Portuguese).
   Otherwise, and on a timeout, an error or no key, the **template** says
   it: "Okay, bye Luiz. Vita is still working and a close is waiting for
   you." (one or two workers by name, three or more counted; waiting items
   by kind, "a close, a start and a question"; the soonest schedule, or the
   queued count; the machines), dropping its last parts to fit 220
   characters. The template speaks English, or Portuguese when the
   language starts with "pt" or "Portug".

## Voice pacing

docs/voice-call.md, "Pacing" (TN-485); `internal/server/pacing.go`. All of
it applies to a message to the **live main session** with `voice` and
`conversation` from an **owner** token, after voice approval and goodbye,
while the setting `voice_pacing` is on (default; `PUT /settings
{"voice_pacing": false}`, `switchboard settings voice-pacing on|off`) and
the server has a line model (Haiku, the key file the cleanup uses).

1. **"How's it going?"** While the main session has an open job (below), a
   message that is only a status question (`IsStatusQuestion`: *how's it
   going, how is that going, any update(s), any news, any progress, what's
   the status, status, is it done (yet), done yet, are you done, what's it
   doing, where are we, how far along*; *como está indo, como tá indo,
   alguma novidade, e aí, já terminou, já acabou, qual o status*; with
   filler, *now, yet, so far, then, agora, isso*, his names; at most 8
   words) is consumed like a goodbye: a finished task with the answer as
   its reply, `speak` then `task.done`, never pasted. The answer is the
   job's latest step, worded like a progress update within 0.8 s.
2. **The acknowledgment.** Otherwise the server picks the task's id and,
   in parallel with the cleanup and the queueing, streams Haiku
   (`claude-haiku-5-5`, thinking off, low effort, 80 max tokens) with his
   words, his last 3 turns to the main session, the live workers' and
   channels' names and the language. `NONE` means no
   acknowledgment. Otherwise the first sentence is taken as soon as it is
   complete, within **0.8 s**, and must pass the guard (≤ 120 characters,
   ≤ 2 sentences, no `?`, markup, path or digit, no name not in play, no
   result words unless after *if/whether/se*); else, and on a timeout or an
   error, the neutral line "Got it, one moment." / "Entendi, um momento.".
   Unless the task already finished, it is emitted as **`voice.ack`**
   (status `model` or `fallback`, text the line, `data.ms`), kept on the
   task (`ack`), and pasted as `[acknowledged aloud: "…"]` under the
   message when it came before the paste. It opens a **job**.
3. **Steps.** A job follows every worker and channel the main session
   hands work to while it is open (a worker task with origin `main`, a
   channel task the main role sent). Its latest step is one of: `handoff`,
   `start` (that task running), `activity` (a structured session's
   activity line changed, not "Working…", "Thinking…" or "Writing…"),
   `prompt` (waiting for Luiz), `done`, `failed`.
4. **Updates** (`voice.progress`, status the step's kind, text the line,
   `data.who`): checked every tick; due when the job is at least **10 s**
   old, the step differs from the last one said, the last update was at
   least **25 s** ago, and the step is not `done`/`failed`. Worded by
   Haiku from the request and the step alone (≤ 140 characters, about the
   step, no result unless the step is final, no name not in play) within
   1.5 s, or by a template ("Vita is running go test.").
5. **The end.** The job ends (`voice.job`, status `done`) when its result
   is spoken: the main session's `speak` while that task runs; or, after
   `voice.later`, its next line said on its own (the job whose worker just
   finished first, else the oldest). Also when the task ends without a
   reply and without `later`, after 30 minutes, and never survives a
   restart (jobs live in memory).

## Diagnostics

Voice diagnostics, so a small voice bug can be read back from logs
(docs/diagnostics.md).

- `POST /diag` (owner devices only): `{"events": [{...}, ...]}`, a batch of
  the app's events, each a JSON object with `t` (ISO 8601, ms), `mono`
  (seconds since the app launched), `conv` (the voice conversation, if any),
  `ev` and fields. At most 1 MB a body (413 above) and 5000 events a batch
  (413); events that aren't objects or are over 16 KB are skipped. Answers
  `{"kept": N}`. Stored, each with `recv` (the server's time it arrived),
  in `<state>/diag/<device name>/YYYY-MM-DD.jsonl` (UTC day, the name made
  safe for a folder).
- The server logs its own voice path in `<state>/diag/server/`: spoken
  messages in (`srv.msg.in`), voice approvals and goodbye decisions, the
  voice cleanup's result and time, pastes, `speak` and `voice.end`, the
  main session's task and status events, event clients connecting and
  leaving, and events dropped for a slow event client.
- Day files older than 7 days are removed (checked at most once an hour,
  when something is written).
- `switchboard diag [--client NAME] [--since 10m] [--conv ID] [--follow]`
  prints both, merged and sorted by time, one line per event. It reads the
  state folder directly, so it runs on the server's Mac.
- Never logged: audio, tokens, keys, the pairing link. Texts are logged as
  their length and first 40 characters. Redaction applies to nested
  diagnostic fields, event names and device directory names. Server and
  terminal logs also filter PEM private keys and recognised credentials.

## Retention and the task archive

docs/production.md, step 3. Settings (`GET /settings`, owner `PUT
/settings`; `switchboard settings retention-days N` and so on):
`retention_days` (14; 0 keeps everything; at most 3650),
`terminal_log_mb` (5), `events_mb` (20), `tasks_archive_mb` (64); caps 1
to 1024. Always all four in what `GET /settings` returns.

Once an hour the server removes ended sessions older than
`retention_days` (never a live one, one with a pending start, stop,
prompt, open task or action request, the current main session, or an
active channel's newest session): their folder, their registry entry,
and their tasks, which are archived first. `GET /sessions/{id}` and
`GET /tasks?session=` then say "no session"; their tasks are in the
archive.

- `GET /tasks/archive[?session=ID | ?channel=ID | ?channel=][&before=<RFC 3339>][&limit=N]`:
  archived tasks, newest first by `created`, the same objects as `GET
  /tasks`; `limit` 50 by default, at most 500; `before` pages back
  (pass the last one's `created`). `?channel=` alone is every channel's.
  The main role: no `channel` (403), and only tasks with no channel, as
  in `GET /tasks`.

## Restarts

`<state>/registry.json` holds sessions and tasks. On start the server checks
each live session's terminal. A surviving terminal reattaches and keeps its
queue. A normal exit or explicit stop stays `exited`. A missing terminal
becomes `lost`, including when it disappears while the server is running.

The watcher recovers a lost main or worker once within
`switchboard serve --recovery-window` (default `24h`, negative disables).
Container sessions wait for Docker and the startup image check. Remote
sessions wait for the machine to reconnect. A later manual start with the
same name supersedes a loss. The channel dispatcher owns channel replacements
and still honors tasks that request a fresh session.

The old session keeps its history and gains `replaced_by`. The
`session.replaced` event carries the old ID in `session` and the new one in
`text`. `switchboard ls` shows the link. Posting a message to a lost main
routes it to the live main and returns the actual session ID on the task.
Approvals and terminal input remain tied to the requested ID.

Recovery never resends a delivered task or answers a pending permission.
The old session's open tasks become lost, except undelivered channel work
which returns to the queue. The replacement starts with an empty input
queue and records a cancelled permission in `mode_note`. Failed recovery
leaves a lost session with the reason in `mode_note`.

Recovery uses the current worker isolation and mode. A terminal with no
relay restarts its command in the original folder. Moving between the Mac
and a container starts a fresh conversation and leaves the original
history in place. The new session explains the change in `mode_note`.

An owner can run `switchboard recover SESSION` or send
`POST /sessions/{id}/recover` to queue one more attempt after a failure.
The request opens a new recovery window for that loss. The watcher waits
for the destination to be ready. Use `switchboard ls` to see the replacement
or the failure reason. Stopped, superseded and already queued sessions
cannot be retried.

Stopping (SIGTERM or SIGINT; docs/production.md, step 1a) is graceful, within
15 s: `GET /health` turns 503, event clients get `server.restarting` and
are let go, the listeners stop taking connections and the requests in
flight finish, the watcher loop finishes its pass (a message being typed
is typed whole, Enter included), the registry is saved one last time,
and the process exits 0. No session is touched: tmux, Docker and the
machines' sb-node keep them, and the next start reattaches them as
above. A second signal quits at once.

## Version and health

- `GET /version` (any paired role: owner, main, an agent's token):
  `{"version", "build", "commit", "go", "os", "arch", "started",
  "uptime_s", "api", "node_proto", "min_node_proto", "relay_proto",
  "registry_schema", "channel", "update"}`. `version` is `X.Y.Z` for a
  release or `dev-<git describe>`; `build` is `git rev-list --count
  HEAD` (0 unstamped); `started` is the process's start. The protocol
  numbers live in `internal/version` (`api` is this API's version, bumped
  on a breaking change), `registry_schema` is
  `internal/server.RegistrySchema`. `channel` (`""`) and `update`
  (`null`) are for the release channel and the self-updater, later.
- `GET /health`: no token from this machine's loopback (a local updater
  or monitor has none; Docker Desktop may proxy a container's
  connection from loopback too, so treat the answer as public: it holds
  no secrets); from anywhere else, any paired role's token, else 401.
  `200` with `{"ok": true, ...}` when every check passes, `503` with
  `"ok": false` otherwise. Body: `{"ok", "version", "build", "uptime_s",
  "checks": [{"name", "ok", "detail", "value"}]}`. Checks: `listeners`
  (every `--addr` still serves and none is on a public address; the
  detail and `value` list each listener with its class: loopback, lan,
  tailnet), `serving` (false while stopping),
  `registry` (loaded, and the server's lock free within 2 s),
  `state_files` (any loaded from their last good copy; informative),
  `tick` (the watcher loop finished a pass in the last 30 s), `tmux`
  (the tmux server answers, or none is running yet), `docker` (only with
  the sandbox on), `goroutines` (under 10000), `fds` (under 90% of the
  open-files limit) and `disk` (256 MiB free on the state folder's
  volume). `tmux` and `docker` are probed in the background every 15 s
  (5 s timeout), so the route never waits on them; a probe with no
  answer for 60 s fails.
- CLI: `switchboard version [--json]` (this binary, no server needed),
  `switchboard health [--json]` (exit 0 well, 1 not or unreachable).

## Updates

docs/production.md, "Step 7" (internal/update).

- `GET /update` (owner, main): `{"policy", "channel", "source", "feed", "current":
  {"version", "build", "commit"}, "min_app_build", "checking",
  "last_check", "last_error", "no_release", "available": {"version",
  "build", "commit", "published", "notes", "min_app_build", "api",
  "schema"}, "blocked", "warnings", "staged", "confirm", "apply":
  {"state", "detail", "from", "to", "from_build", "to_build", "at"},
  "busy_sessions": [{"id", "name", "agent", "status"}]}`. `source` is
  `github` or `dist`, `feed` the manifest's URL (empty: this build names
  no release repository). `busy_sessions` (owner only, omitted when
  none) are the sessions starting, busy or waiting: an apply restarts the
  server under them.
  `available` is a newer **build** on the channel, staged and checked;
  `blocked` says why it can't be applied; `min_app_build` (top level) is
  the running server's oldest supported app build. `confirm` is only in
  the owner's copy, and only when an apply is possible. `apply.state` is
  `selftest`, `backup`, `swapping`, `restarting`, then `done`,
  `rolled_back` or `failed` with the reason in `detail`.
- `POST /update/check` (owner): checks the feed now and answers the
  status (a failed check is `last_error`, still 200).
- `POST /update/apply` (owner only; `{"confirm", "app_build",
  "restart_anyway"}`): `202` with the status once the apply has started;
  `403` for anyone else; `409` with `{"error", "code": "sessions_busy",
  "busy_sessions"}` while sessions are at work and `restart_anyway` is
  not true (the app asks "Restart anyway" and sends it again); `409` with
  `{"error"}` when the token is stale, the update is blocked,
  the app is older than the release's `min_app_build`, an apply is
  already running, or the server was not started by the service. The
  server then restarts; the app polls `GET /update`. There is no action
  request kind for it, so the main session can't ask for it and a spoken
  "allow" can't approve it.
- CLI: `switchboard update [status|check|apply] [--json] [--yes]
  [--restart-anyway] [--app-build N]`. With sessions at work, `apply`
  lists them and asks again (`--yes` does not answer that; without a
  terminal it refuses unless `--restart-anyway`).

## Not yet

Push notifications to the phone, other agents' key files.
