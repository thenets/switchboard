# Tasks as living plans (TN-502)

TN-502 is the source of truth for the design and Luiz's decisions. This
document says how the server builds it. The iPhone side is in
`docs/design/tasks.md` (the reference recording) and `ios/Sources/TasksTab.swift`.

A **task** of the Tasks tab is a plan: steps Luiz builds by conversation
with one channel, then runs now, every so often, on a day, or when a task in
another channel ends. In the code it is a `Plan` (`internal/server/plans.go`)
because `Task` was already taken: a `Task` is still one message to a session
and its reply, and a plan's runs and planning conversation are made of them
(`Task.Plan`, `Task.Run`, `Task.Step`).

## The model

```
Plan {
  ID, Channel, Title
  Steps[]        // the current plan, in order
  Revisions[]    // every change ever made, append-only, never pruned
  Trigger        // now | every <duration> | on <time> | event done:<ch>/failed:<ch>
  Runs[]         // recent runs; older ones in plan-history.jsonl (phase 3)
  Log[]          // skipped runs, approvals, notes
  Paused, PausedWhy, Failures, MaxRetries, LimitMin   // as schedules had
  LastRun, LastTask, CreatedBy, Created, Updated
}
Step { ID (s1, s2…), Text, NeedsApproval, DependsOn[], Author (luiz|channel|main), Why, Rev, Replaces }
Revision { N, Time, Author, Why, Op, Step, Before, After, Index, TriggerBefore/After, TitleBefore/After, Undoes, Run }
Run { ID, N, Status (running|waiting|done|failed|cancelled), Origin, Rev, Started, Ended, Note,
      Steps[] {Step, State, Task, Request, Started, Ended, Result, Redos, Attempt, Text},
      Notes[] (for the channel), NotesSent, Session }
```

- **Revisions.** Every change (add, edit, remove, trigger, title, undo) is a
  revision with its author and, for the channel and the main session, a
  reason. A revision says what changed as *before* and *after*, so **undo**
  of any revision puts its *before* back, and is itself a revision (an undo
  can be undone). History is kept forever (decision 3).
- **Dependencies** name other steps of the plan; a loop or a missing step is
  refused, and a step another depends on can't be removed.
- **Locks.** While a run is going, a step it has finished is locked: an edit
  to it becomes a new step right after it (`Replaces` names the old one).
  An undo mid-run applies to the steps the run has not done yet
  (decision 4); a done step stays done in that run.

## Schedules are plans (registry schema 2)

Registry schema 2 folds `schedules` into `plans`
(`migrateSchedulesToPlans`, `internal/server/registry.go`):

- each schedule becomes a plan with **the same id** (`sc…`), channel,
  timer (`every`, `next_run`) or event (`on`), last run and last task,
  failures, pause and its reason, retries and time limit, and creator;
- its text becomes the plan's one step, `s1`, written by whoever made the
  schedule; its title is the text, clipped;
- its history starts with two revisions: created ("made from schedule
  sc…") and the step added;
- nothing else in the file changes: sessions, tasks (their `schedule`
  field now names the plan), channels, requests and fields a newer binary
  wrote stay as they were.

The migration runs once, on load, through the registry's migration chain:
the file as it was is kept first as `registry.json.schema-1`, and a torn
`registry.json` falls back to `registry.json.prev` before migrating
(`fsutil.ReadStateFile`). An older binary refuses a schema-2 file unless
started with `--force-schema`.

### `/schedules` stays

The app builds before the new Tasks tab and the main session still use
`/schedules`. It is now a view: `GET /schedules` lists the plans with a
timer or an event trigger, in the old shape (the text is the plan's steps,
numbered when there are several); `POST /schedules` makes a plan with one
step; pause, resume and delete act on the plan with that id.

## API (owner only)

| Route | What |
|---|---|
| `GET /plans?channel=<id\|name\|all>` | tasks, newest first |
| `POST /plans` | `{channel, title, steps: [{text, needs_approval, depends_on}], trigger, max_retries, limit_min}` |
| `GET /plans/{id}` | one task, with its revisions, runs and log |
| `POST /plans/{id}/edit` | `{op: add\|edit\|remove\|trigger\|title, step, after, text, needs_approval, depends_on, trigger, title, why}` → `{rev, step, new_step, note, plan}` |
| `POST /plans/{id}/undo` | `{rev}` |
| `POST /plans/{id}/pause`, `/resume`, `DELETE /plans/{id}` | as schedules |

Events: `plan.created`, `plan.edited` (status: the op), `plan.run`
(status: the run's), and the `schedule.*` ones for timed plans, as before.

## Runs (phase 2)

`internal/server/planrun.go`. A run starts from the plan's latest revision
(`Run.Rev`) with every step pending; its step states are its own, so locks
reset for the next run.

- **One step at a time** (decision 1). The next step to go is the first, in
  the plan's order, whose dependencies are done. Its message is a channel
  task (`Task.Plan`, `Run`, `Step`; the text is the step's), queued like any
  other. The first step of a timed or event run starts a fresh session; the
  later ones continue the run's session (`Run.Session`), whatever the
  session policy.
- **What the channel is told.** At delivery the message gets a line ahead
  of it: `[task <id> "<title>", run N, step sK (i of n)]` (and, from phase
  3, the notes since the last step and the tools).
- **A step ends** when its message does. Done: the step is done (its
  result is the reply). Failed: it is retried up to the plan's
  `max_retries` with the old backoff and the old "Retry N of a scheduled
  task…" text, then fails; the steps that depend on it are skipped, the
  others go on. Luiz's stop, archive or cancel ends the run `cancelled`.
- **The run ends** when no step is left: `failed` if any step failed, else
  `done`. A failed run counts towards the pause after 3 in a row, as
  schedules did. A run is one task for event triggers: they fire when it
  ends, once, never per step.
- **Overlaps** (decision 5). A trigger that fires while a run is going
  (running or waiting) only adds a `skip` line to the task's log and emits
  `schedule.skipped`; no alert.
- **Approvals.** A step with `needs_approval` waits (`waiting`) with an
  action request of kind `plan.step` (target `plan/run/step`), so the app
  shows it under Needs you and answers it with `POST
  /requests/{id}/approve|deny` (or a spoken "allow"). Only Luiz sees and
  answers it: `GET /requests` leaves it out for the main session. It waits
  with no timeout. The steps that depend on it wait too; the others keep
  going, one at a time. With only waiting steps left, the run is
  `waiting`. Declined, the step and what depends on it are skipped.
- `POST /plans/{id}/run` starts a run now (refused while one is going, or
  with no steps); `POST /plans/{id}/cancel` ends the open run, cancels its
  running message and withdraws its approvals.
- **History.** A plan keeps its last 20 runs and 50 log lines in the
  registry; older ones are appended to `plan-history.jsonl` in the state
  folder (`planhist.go`), never deleted. Revisions all stay in the registry.

## The channel's side (phase 3)

Local workers use the same `switchboard` script for replies and task tools
(`containers/*/switchboard`, `internal/server/plantools.go`). Containers
mount the session folder at `/switchboard`. On the host the server installs
the embedded script first on the worker's PATH and sets
`SWITCHBOARD_OUTBOX` to the session's own `outbox/outbox.jsonl`. The
script needs `python3` on PATH. Host permissions for `speak`, `plan`,
`step`, `notes` and `history` are set by `sb-relay` for each harness.

- The command appends `{"plan_tool": {"id", "op", ...}}` to the outbox.
- The server reads it alongside spoken replies (`readOutboxLocked`) and
  writes `replies/<id>.json` next to the outbox file.
- The command waits up to 30 seconds, prints the answer and removes it.

Deploy the server and `sb-relay` together. On restart, the server retires
host channel workers that predate the shim. It requeues an unfinished
planning message if the plan is still empty and has never run. Other
delivered work finishes first. The next queued message starts a new worker.
Completed messages stay complete.

| Command | Tool | What |
|---|---|---|
| `switchboard plan` | plan_read | the plan: steps with their state in the open run (locked when done), dependencies, approvals, who wrote each and why, the trigger, the last 5 changes |
| `switchboard plan edit add\|edit\|remove\|trigger\|title … --why "…"` | plan_edit | a change as the channel; the reason is required. The server's locks apply: an edit to a step this run finished becomes a new step |
| `switchboard step start [step]` | step_start | with no run going, starts one (when Luiz says go); during a run, takes the step in progress and its new notes |
| `switchboard step done <step> [--result …]` | step_done | the step is done and locked for the run |
| `switchboard step redo <step> --why …` | step_redo | the step in progress (or done) is sent again once the channel replies, with the plan as it is then |
| `switchboard notes [--all]` | notes_since | the changes that came during the run and the channel has not had, each once |
| `switchboard history [--step s2] [--rev 4] [--from D] [--to D]` | history | by step, one revision, or a date range; reads the registry and `plan-history.jsonl`; at most 80 lines |

Every command takes `--task <id>`; by default it is the task of the
message in progress, else the last task the session worked on. A channel
reaches only its own channel's tasks.

**The task's conversation** in its channel: `POST /plans/{id}/messages`
(`{text, voice, conversation, heard}`) sends Luiz's words to the channel
as a message with `Task.Plan` and no run, continuing the channel's
session. `POST /plans` with `text` starts a task that way (its title comes
from the words). `GET /plans/{id}/messages` is the conversation, oldest
first, the runs' step messages included. These messages never fire event
triggers.

**What the channel gets with each message** (never the whole history,
decision 3):

- a planning message: `[task <id> "<title>", planning …]`, the plan as
  `switchboard plan` shows it with the last 3 changes, and the planning
  tools;
- a step: `[task <id> "<title>", run N, step sK (i of n)]`, the notes that
  came since its last step (between steps), and the step tools.

A session on another machine (no outbox) gets the plan and the step, not
the tools: the steps still run, driven by the server.

### Conversation on iOS (TN-518)

The page keeps the order of `GET /plans/{id}/messages`, including run
steps. Each delivery identifies its worker by `session`. For a structured
worker the page reads `/sessions/{id}/items` and follows `/sessions/{id}/stream` from
that snapshot's sequence while work is in progress. A spoken reply can
finish a message before the worker finishes its turn.

Within that worker, a `user_message` whose `task` matches a delivery ID
opens the turn. The next input (even untagged) or a top-level `turn`
closes it. Helper output follows the original helper. The page renders
the selected items with the session transcript views. If the journal
is unavailable, the message's `final` or `reply` can still supply the answer.

A structured permission is actionable when its request ID is waiting
both in the selected items and on that worker. Allow and Deny use the
session approval endpoints with that ID. Terminal workers use the waiting
message and session prompt. Run step approvals remain separate.
