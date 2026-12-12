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
`session.reattached`, `task.queued`, `task.status`, `speak`, `task.done`,
`task.failed`, `task.lost`.

## Restarts

`<state>/registry.json` holds sessions and tasks. On start the server checks
each live session's terminal: gone → `lost` (its open tasks `lost`), exited →
`exited`, alive → re-read from the screen, so a pending prompt is asked again
from scratch. Queued tasks stay queued and are delivered once the session is
idle.

## Not yet

Push notifications to the phone, other agents' key files.
