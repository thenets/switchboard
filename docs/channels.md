# Channels and tasks (TN-484): build plan

TN-484 is the source of truth for the design. This document says how
Switchboard builds it, and what it settles that the ticket left open:
session choice in Automatic, archiving and deleting, and restarts. The
review decisions below changed parts of the first plan; the sections
after them are written as built.

## Review decisions

1. **Starting sessions from the dispatcher.** `launch` is slow (docker,
   colima ssh), so it never runs inside Tick under the lock. The dispatcher
   adds the session with a `Launching` flag set under the lock; it holds the
   channel's one-session slot, and Tick's live and Status checks skip it.
   The launch runs in a goroutine. On restart, `New()` marks a session still
   Launching as lost, kills its terminal, removes its leftover container,
   and puts its task back in the channel's queue.
2. **Isolation is enforced by the server, by caller role**, not by
   main.mjs. See [Isolation](#isolation).
3. **Direct sends join the queue.** `Send` to a channel session makes a
   channel task (Channel stamped, `Continues` = that session) in the
   channel's queue, and the dispatcher's "channel busy" check is by
   channel. So Luiz's direct sends queue too.
4. **Event triggers.** Tasks started by an event trigger never fire
   triggers, and a trigger on its own channel is refused. Together these
   rule out loops.
5. **Retries.** The dispatcher skips queued tasks whose `RetryAt` is in the
   future and takes the oldest one that is due.
6. **No room or memory.** A start refused because the Docker VM has no
   room leaves the task queued, retried with backoff (1, 2, 4, 8, then
   every 15 minutes); it does not fail it. Channel sessions idle for 30
   minutes are stopped.
7. **Approvals and fresh sessions.** Dispatcher starts do not need the
   `main_starts_workers=ask` approval. Under "ask", main's
   `create_channel` waits for Luiz's approval, like a pending start (no
   clone is made before). A Fresh task waits while the channel's session is
   busy or waiting: a session waiting on a prompt is never killed for one.
8. **Validation.** Channel names match `[a-z0-9-]{1,32}` (and are not
   `main` or `all`). The folder, and for a repo the clone's folder, pass
   `CheckProjectDir`.
9. **A local clone instead of a git worktree.** See
   [The model](#the-model). Merging back is a separate step Luiz approves.
   Delete removes the clone only if it is clean and its branch has nothing
   the repo lacks.
10. **The token budget is a wall-clock limit** per scheduled run (default
    30 minutes, `limit_min` per schedule). Workers run free models, whose
    token counts on screen are not reliable.
11. **Stop kills the channel's session** and fails its running task with
    "stopped by Luiz". The queue then goes on with a new session, so no
    late reply leaks into the next task.
12. **Scheduled runs** use a fresh session that replaces the conversation
    session, under the one-session cap.
13. **Out of scope**, as follow-ups: see [Follow-ups](#follow-ups).
14. **main.mjs resyncs** with `list_channels` whenever its `/events` stream
    reconnects.

## Main coding assignments

Main can create a local channel on a configured project with Codex, Claude
Code or opencode selected as the channel harness. The channel uses the
project folder directly. With `main_starts_workers=ask`, approve the
channel before sending work. Denying a pending channel releases its claim
on the folder.

Main assignments use the confined Codex relay on the local Mac. Review
each assignment before dispatch. For a Claude Code or opencode channel,
the approval shows the switch to restricted Codex and the configured
channel harness stays available for the owner's work. Starting a
standalone worker through Main with either of those harnesses also
requires approval for the Codex fallback, including when ordinary
starts are automatic.

When the confined relay is unavailable, use `run_project_action` for
verified actions on a project worker or channel, or send an assignment
directly as the owner using the desired coding harness.

## The model

**Channel**, in the registry:

```
Channel {
  ID, Name, Topic
  Repo            // project folder on the Mac
  Dir, Branch     // the channel's local clone and branch
                  // (Dir = Repo, Branch = "" when Repo is not a git repo)
  Agent           // worker agent, default opencode
  Pending bool    // main asked for it under "ask"; Luiz has not answered
  Archived bool
  CreatedBy, Created
}
```

- **The main channel** is implicit: id `main`. It is the main session (the
  Sonnet agent) and the workers it starts itself, as today.
- **Sub-channels** sit under main, one level only. Only Luiz and the main
  session create them. Only Luiz archives or deletes them (the main
  session may ask him, one confirmation each, and may rename them, set
  their topic and re-open them; docs/contract.md, "What the main session
  can do").
- **Clone.** If Repo is a git repo (it has a `.git`), creating the channel
  runs `git clone --local <Repo> ~/projects/.switchboard-channels/<repo>-<name>`
  (objects hardlinked, so it is cheap) and checks out a new branch
  `sb/<name>` from the repo's HEAD.
  - The container mounts the clone at `/work`, as today. The clone's `.git`
    is a plain folder inside it, so nothing else is mounted.
  - `~/projects/.switchboard-channels/...` passes `CheckProjectDir`: only a
    hidden folder *right under* the home folder is refused, and this one's
    first component is `projects` (a test pins this).
  - **Merging back** is a separate step Luiz approves (owner only:
    `POST /channels/{id}/merge`, `switchboard channel merge`, or the
    channel's menu in the app): `git -C <Repo> fetch <clone> sb/<name>`,
    then a merge into the repo's current branch. It refuses when the repo
    has uncommitted changes to tracked files, and undoes a merge that
    conflicts.
  - A folder that is not a git repo is used directly, and the channel says
    that it shares the folder.

**Task** gains:

- `Channel` (`""` means main);
- `Origin`: `luiz`, `main`, `schedule` or `event`;
- `Continues` (a session id), `Fresh` (bool);
- `Schedule`, `Attempt`, `RetryAt`, `LimitMin`, `StartTries`;
- `Route`: main's one-line reason when it routed the task.

A channel task is queued **without a session**. The channel's dispatcher
assigns one when it is the task's turn.

**Session** gains `Channel` and `Launching`. A channel session is named
`#<channel>`.

**Schedule**, in the registry:

```
Schedule {
  ID, Channel, Text
  Every           // a duration, at least 5 min; or
  On              // an event: "done:<channel>" or "failed:<channel>"
  NextRun, LastRun, LastTask
  Failures        // consecutive
  Paused, PausedWhy
  MaxRetries      // default 2
  LimitMin        // wall-clock limit per run, default 30
}
```

## The channel queue (Tick)

For each unarchived, approved channel, under the lock:

- a running task over its `LimitMin` gets its session stopped and fails
  "over its time limit (N min)";
- a Launching session holds the slot: nothing else happens;
- with an open task on a session (queued there, running or waiting), the
  channel is busy: nothing else happens;
- otherwise take its oldest queued task that is due (`RetryAt` passed);
  with none, the worker stays available for the next task. The watcher
  closes channel and standalone workers after more than 24 hours idle.
  New work takes priority. The watcher skips the main chat, pending
  approvals, active helpers and unreachable machines. Closed sessions
  remain in history until normal retention removes them.

1. **Pick the session.**
   - If `Continues` names the channel's live session, use it (unless the
     policy is `new`).
   - If the task wants a fresh session (`Fresh`, a schedule or event run, or
     the setting `session_policy` is `new`): an idle live session is
     stopped and a new one started; a busy, starting or waiting one makes
     the task wait.
   - Under `continue`, or `auto` with no hint: use the channel's live
     session if it has one, else start one.
   - **Automatic** works like this:
     - the main session decides for the tasks it routes, passing
       `continue` or `fresh` from how close the task is to the current
       work;
     - Luiz's own messages in a sub-channel continue its conversation,
       which is one topic;
     - schedule runs always start fresh.
   - A channel keeps at most **one live session**, which bounds memory
     (each worker needs 640 MiB).
2. **Hand it over.** Set `task.Session`. The existing session watcher
   delivers it when the session is idle, primes it, finishes it on speak or
   idle, and so on. Nothing new there. A new session is added Launching,
   and started off the lock (decision 1).
3. **Starting fails:** with no room in the Docker VM, the task goes back
   to the queue with a backoff (decision 6); for anything else (image
   missing, bad folder) it fails with the reason. The failed session leaves
   no record (it never had a terminal), and the next task waits for the
   next tick, so a broken setup doesn't spin.

If the worker exits during startup, its assigned task fails with the harness,
machine and exit code when available. This prevents a broken executable from
creating a new session every tick. Other undelivered tasks return to the
channel queue when their session ends. Running tasks end with the reason.

In the iPhone chat, tap the channel name and choose **New session** to pick a
harness on that channel's machine. The server checks the destination before
closing an idle session. It keeps the folder and channel history and saves the
new harness after launch. Use **Close session** to end an idle session without
choosing a replacement. A busy session or one waiting for input requires an
explicit **Stop**. Failed sends keep the draft, and the chat shows the reason
for a failed start or a blocked queue above the composer.

Talking to a channel while a task runs: the message is just another queued
task, also when it is sent straight to the channel's session (decision 3).
The app shows "busy" with the running task's text and elapsed time, and a
**Stop** button. Stop kills the channel's session, marks the running task
failed with "stopped by Luiz", and lets the queue go on with a new session.

## Channel status (read-only)

Each channel exposes a status and a summary:

- **status**, in this order of precedence: `pending` (waits for Luiz's
  approval), `archived`, `waiting` (its session waits on Luiz), `busy` (an
  open task, queued or running), then the last finished task's `done` or
  `failed` (lost counts as failed), else `idle`;
- **summary**: one line, at most 140 characters, the reply or note of the
  last finished task or the text of the running one.

A change emits `channel.status {channel, status, text}` (text is
`<name>: <summary>`), checked at the end of every tick.

## Isolation

- **The main session's tools:**
  - `list_channels` (statuses and summaries only);
  - `create_channel(name, folder, topic, agent?)`;
  - `send_to_channel(channel, text, continue|fresh|auto, why)`, where `why`
    is stored as the task's Route and shown in the app;
  - `add_schedule(channel, text, every|on, limit_min?)`;
  - `pause_schedule`;
  - `stop_worker(session, why?)` asks Luiz to close one of its own workers,
    one confirmation per session (docs/contract.md, "Closing sessions");
    a channel's session is refused like any other route.

  It never gets a sub-channel's conversation.
- **The server enforces this for the main role** (every event carries a
  `channel` field when it is about a channel, its sessions or its tasks):
  - `/events` drops every event about a channel's sessions or tasks; only
    `channel.*` and `schedule.*` summaries (no session, no task) get
    through;
  - `GET /sessions` hides channel sessions, and `GET /sessions/{id}`
    answers 404 for one;
  - the screen route, with or without `?history`, refuses them, and so do
    `GET /tasks?session=`, `GET /tasks/{id}`, `POST
    /sessions/{id}/messages` and `/interrupt` (404, as if they did not
    exist); `GET /tasks` lists no channel task;
  - `GET /tasks?channel=<id|all>` is the owner's only (403);
  - main's `POST /sessions` is refused when its folder is a channel's
    folder (or inside `~/projects/.switchboard-channels`);
  - `GET /channels` hides archived channels from main and leaves out the
    running task and the session id; main's `POST /channels/{id}/tasks`
    gets back only the task id and status.
- **main.mjs** gets no channel `task.*` events (the server drops them). It
  turns `channel.status` done/failed events of the channels it routed work
  to into messages ("channel docs: done — <summary>"), says paused
  schedules and channels waiting for approval, and resyncs with
  `list_channels` when its event stream reconnects.
- **Workers can't reach the server**, as today, so a sub-channel can't
  message anyone.
- **Cross-project work:** the system prompt tells main to split it into
  one task per channel and to track only their statuses.

## Schedules and events

Every tick, for each schedule that is due and not paused:

- **Previous run still open:** skip it, record `schedule.skipped`, and move
  `NextRun` forward.
- **Otherwise:** queue a task (Origin `schedule`, Fresh) and set
  `NextRun = now + Every`. After a restart, an overdue schedule runs once:
  no catch-up.

When a schedule's task ends:

- **Done:** `Failures = 0`.
- **Failed or lost, with `Attempt < MaxRetries`:** queue a retry after a
  backoff of 1, 5 and 15 minutes (a `RetryAt` on the queued task). The
  retry's text starts with: "Retry N of a scheduled task. The last attempt
  failed: <note>. First check what it already did (commits, pushes,
  messages, files) and don't repeat any of it."
- **Retries exhausted:** `Failures++`. At 3, the schedule pauses
  (`PausedWhy`), and `schedule.paused` goes to Luiz (a card in the app) and
  to the main session (which can say it).

A task Luiz ended ("stopped by Luiz", "channel archived") is neither
retried nor counted as a failure.

**Time limit:** each run (schedule or event) carries the schedule's
`LimitMin` (default 30). Once it has run that long, the dispatcher stops
its session and fails it "over its time limit (N min)"; the retry rules
then apply. (This replaces the token budget: the workers run free models
and the token counts on screen are not reliable.)

**Event triggers:** a task in channel X ending done, or failed or lost,
queues the schedule's task in its own channel. These are Origin `event`,
Fresh, with the same skip, retry and time-limit rules. Tasks with Origin
`event` never fire triggers, and a trigger on its own channel is refused,
so triggers cannot loop.

## Permission requests

These cards already wait without a timeout and never block other sessions.
The channel's page shows its session's card (the prompt's screen text, with
Approve and Deny). A summary line on the card is a follow-up.

## Archiving and deleting (settled here)

- **Archive** (owner):
  - stops the channel's session;
  - pauses its schedules (`PausedWhy` "channel archived");
  - fails its queued tasks with "channel archived";
  - hides the channel from the main session.

  The clone and its branch are kept, and **unarchive** brings it back,
  with the schedules archiving paused.
- **Delete** (owner, archived or pending channels only):
  - removes the channel, its schedules (and triggers watching it) and its
    tasks from the registry;
  - removes the clone only if it is clean and `sb/<name>` has no commit
    the repo lacks (not merged, not fetched). Otherwise it refuses and says
    why: the uncommitted files, or the unmerged branch.

  Nothing is ever deleted in the repo itself.

## Restarts (settled here)

Channels, schedules, tasks and their queue order are in `registry.json`,
written atomically as today.

- A channel task that was running when its session was lost ends `lost`.
  If it came from a schedule, the retry rules apply.
- A session still Launching is marked lost, its terminal and container
  removed, and its task goes back to the queue.
- Queued tasks are dispatched again.
- Schedules keep their `NextRun`; an overdue one runs once.

## API (new)

| Call | Role | What it does |
|---|---|---|
| `GET /channels`, `GET /channels/{id}` | read | `[{id, name, topic, repo, dir, branch, agent, pending, archived, status, summary, queued, running?, session?}]` (`running`, `session`: owner only) |
| `POST /channels` | drive | `{name, folder, topic, agent}`; from main under "ask", the channel is pending |
| `GET /folders` | read | `[{name, path, git}]`: the folders one level under the project roots (default `~/projects`), for the app's folder picker. Hidden folders, and with the sandbox the folders it would refuse to mount, are left out. |
| `POST /channels/{id}` | owner | `{instructions?, icon?, color?}`: a missing field keeps its value, `""` clears it. Instructions (up to 4000 characters) go ahead of every task the dispatcher types to the channel's worker, between `[#name channel instructions: …]` and `[end of channel instructions]`; `icon` is an SF Symbol name (or `check`), `color` six hex digits. |
| `POST /channels/{id}/approve`, `/deny` | owner | answer a pending channel |
| `POST /channels/{id}/archive`, `DELETE /channels/{id}` | owner | the main session asks Luiz instead (`POST /requests`, docs/contract.md "What the main session can do") |
| `POST /channels/{id}/unarchive` | drive | re-open an archived channel; main finds them with `GET /channels?archived=1` |
| `POST /channels/{id}/rename` | drive | `{name}`; a pending channel's clone and branch take the new name, an approved one keeps its clone folder and `sb/<old>` branch. `channel.renamed` |
| `POST /channels/{id}/topic` | drive | `{topic}`, one line up to 200 characters. `channel.updated` |
| `POST /channels/{id}/withdraw` | main only | drop a channel it asked for that is still pending. `channel.withdrawn` |
| `POST /channels/{id}/merge` | owner | fetch `sb/<name>` into the repo and merge it |
| `POST /channels/{id}/tasks` | drive | `{text, mode: auto\|continue\|fresh, why, voice}`. Origin is `luiz` for the owner, `main` for the main session. `voice: true` (owner only): dictated, cleaned first (docs/voice-cleanup.md). |
| `POST /channels/{id}/session` | owner | `agent` and expected `session` ID (empty if none), returns the updated channel |
| `POST /channels/{id}/stop` | owner | optional expected `session` ID and `idle` guard, the main session asks (`channel.stop` request) |
| `POST /tasks/{id}/cancel` | owner | end a queued or running task, "cancelled by Luiz" (the main session asks: `task.cancel`) |
| `GET /tasks?channel=<id>\|all` | owner | the channel's tasks, newest first |
| `POST /tasks/{id}/resolve` | owner | sets the task's `resolved` flag (the app's Resolved section); the task itself goes on |
| `GET /schedules` | read | |
| `POST /schedules` | drive | `{channel, text, every \| on, max_retries?, limit_min?}` |
| `POST /schedules/{id}/pause` | drive | |
| `POST /schedules/{id}/resume` | drive | the main session only for a schedule it paused itself |
| `DELETE /schedules/{id}` | owner | the main session asks (`schedule.delete` request) |
| `GET /files/recent?limit=N` | owner | no app caller since the Make tab was removed (TN-501); it was the Make tab's list: files changed lately in the sessions' and channels' git folders (status plus commits on HEAD in the last 14 days, read through `safeGitDir`), newest first: `[{path, rel, name, folder, change, modified, session, session_name, agent, channel}]` (docs/design/tasks.md §9.4) |
| `PUT /settings` | owner | gains `session_policy` (`auto`, `continue`, `new`); an empty field keeps its value |

The CLI gains `channels`, `channel new|send|stop|archive|unarchive|delete|approve|deny|merge|tasks`,
`schedules` and `schedule add|pause|resume|delete`, for the main session's
tools and for Luiz on the Mac. `serve --no-sandbox` runs a test server that
never touches the Docker VM's firewall.

## The app

- **The root list:** Main; Channels (status dot, summary, busy spinner);
  Workers (main's own sessions); Ended.
- **The channel page:**
  - the conversation: the channel's tasks, with Luiz's and main's messages,
    "routed by main: why", and a schedule badge;
  - a composer that queues onto the channel;
  - a busy bar with the running task, elapsed time and Stop;
  - permission cards;
  - the floating cards for the channel's sessions;
  - a menu: Schedules (list, pause and resume), Archive.
- **The main page:** today's conversation, plus a **Tasks** button that
  shows every task across channels, grouped by channel, newest first.
- **A paused schedule** shows as a card on the main page, with Resume; so
  does a channel the main session asked for, with Approve and Deny.

## Tests

- **Go, with the fake host and a real git in temp folders:**
  - channel create (clone path, branch name), the no-git case, names, and
    the clone path against the real `CheckProjectDir`;
  - queue order, one at a time;
  - session choice (continue, fresh, the one-session cap);
  - stop;
  - status precedence;
  - main-role isolation (403s);
  - schedule due, skip, retry with backoff, auto-pause after 3, and no
    catch-up after a restart;
  - event triggers (no loops);
  - time limit;
  - no room (queued, backoff), idle stop, a stop while launching;
  - archive, delete refused while dirty or unmerged, merge, delete;
  - a restart in the middle of a queue, with a session still launching.
- **Swift:** decoding (`ChannelsTests`), and a channel UI test
  (`ChannelsUITests`, `make ios-uitest-channels`) against a test server
  (`serve --no-sandbox` with its own state, port and tmux socket): send,
  see busy and then done, stop, archive, unarchive.
- **Live:**
  - a real channel on `switchboard-demo` with opencode: a task runs in the
    clone, and git works in the container;
  - a 5-minute schedule fires;
  - a server restart keeps the queue.

## Follow-ups

Not done here:

- **Permission-card summaries:** the agent's lines just above a prompt, at
  most 200 characters, on the channel's card and main's.
- **Connector-triggered routing:** tasks queued from outside (mail, Linear,
  webhooks).
- **Task groups:** one request split across channels and tracked as one.
- **A conversation that lives across scheduled runs:** each run starts a
  fresh session today. Keeping one would mean `opencode --continue` with a
  per-channel data folder.
