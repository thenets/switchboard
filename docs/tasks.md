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
