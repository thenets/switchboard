# Server ↔ agent session contract (first cut)

This is what the code does today. It is the starting point for TN-469, not
the finished design.

## Host

Each session runs in a terminal held by a private tmux server
(`tmux -L switchboard`). The switchboard server is not its parent: stopping or
restarting the server leaves every session running. `pipe-pane` appends all
terminal output to `<state>/sessions/<id>/terminal.log` whether the server is
up or not. herdr-core can take tmux's place behind `server.Host`.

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

## Replies

The agent replies by running `<abs path>/switchboard speak "<short line>"`.
It reads `SWITCHBOARD_SESSION`, `SWITCHBOARD_URL`, `SWITCHBOARD_PIN` and
`SWITCHBOARD_TOKEN`, set in the terminal's environment; the token may speak
for that session only. The absolute path is used because agents' shells often rebuild
`PATH` from the user's profile.

`speak` finishes the session's running task with that line as its reply. If
the agent goes idle after working without speaking, the task finishes after a
few seconds with a note instead of a reply.

A container session gets no server address and its network cannot reach
the server: `switchboard speak` in the image appends `{"text": ...}` to
`/switchboard/outbox.jsonl`, a per-session folder the server reads each
tick.

## Events

Every change is an event: appended to `<state>/events.jsonl` and streamed on
`GET /events` (SSE). Types today: `session.started`, `session.status`,
`session.prompt`, `session.answered`, `session.interrupted`,
`session.reattached`, `session.stop_requested`, `session.stop_answered`,
`voice.approved`, `task.queued`, `task.status`, `speak`, `task.done`,
`task.failed`, `task.lost`.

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

When Luiz **speaks** a short yes to the main session, the server answers
what waits for him; the main session's model never decides it. The rule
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
     sessions, close, stop, do, go, ahead*.

   So "allow", "Yes, close them", "approve all", "okay allow it" match;
   "allow me to explain", "close them all" (no approving word), "don't
   allow it", "no", "sure" and anything longer do not.
3. Something must be pending: the main session's stop requests and the
   worker starts it asked for (`pending_start`). Channels waiting for
   approval and terminal prompts are not answered by voice.
4. **A bare "allow" approves everything pending at that moment**, oldest
   first: he answers the batch he just heard about. Each is answered as
   if tapped (`session.stop_answered` "… by voice", or the start's
   `session.answered`).
5. The message is consumed: it is kept as a finished task of the main
   session with `voice: true` and the reply "Approved: closing vita and
   api, and starting docs.", said back like a reply (`speak`), and
   `voice.approved` tells the main session what was approved. It is never
   pasted to the main session.

When nothing is pending, or the words don't match, the message goes to the
main session as usual. The trade-off: a bare "yes" meant for the main
session's own question approves the pending confirmations instead, while
any are pending; the main session's prompt tells it that.

## Restarts

`<state>/registry.json` holds sessions and tasks. On start the server checks
each live session's terminal: gone → `lost` (its open tasks `lost`), exited →
`exited`, alive → re-read from the screen, so a pending prompt is asked again
from scratch. Queued tasks stay queued and are delivered once the session is
idle.

## Not yet

Push notifications to the phone, other agents' key files.
