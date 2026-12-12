# Production

The server runs unattended on the Mac and updates itself. This file is
the plan and its record, a section per step: what was built, how it is
tested, how to roll it out.

Pending:

1. **Step 1: make one server safe to run and to replace.**
   - 1a. Version stamping, `GET /version`, `GET /health` and a graceful
     stop. Built (below).
   - State durability and schema. Built ("Step 1: State durability and
     schema", below).
2. **Releases** through dist.thenets.org: signed tarballs, with Build =
   `git rev-list --count HEAD` (`internal/version.Build`). Not built.
3. **A self-updater**: runs the new binary's selftest, swaps a `current`
   symlink, keeps the new build only if `/health` is green within 60 s,
   else rolls back. Not built.
4. **An iPhone card** fed by `GET /version` (and `/health`). Not built.

## Step 1a: Version, health and a graceful stop

### Version stamping

`internal/version` holds the build's identity:

- `Version`: `X.Y.Z` when HEAD is exactly at a clean tag `vX.Y.Z`, or
  `dev-<git describe --always --dirty>` for anything else. It only uses
  `[A-Za-z0-9._+-]`, so it can still name sb-node's folder on a machine
  (`node.SafeVersion`). Unstamped (`go run`, `go test`) it is `dev`.
- `Build`: `git rev-list --count HEAD`. A later commit on main always
  has a larger number, so step 3 can compare builds without parsing
  versions. 0 unstamped.
- `Commit`: the full hash. Unstamped, it is what `go build` recorded
  (with `-dirty`), if anything.
- The compatibility numbers, in one place: `API` (1), `NodeProto` and
  `MinNodeProto` (`internal/node.Proto` and `MinProto` are these),
  `RelayProto` (1: the value the agent image's
  `org.thenets.switchboard.relay` label must have; `structured.go`
  checks it). The registry's schema stays beside its migrations as
  `server.RegistrySchema`, and `/version` reports it.

The Makefile stamps all three into every Go binary it builds, with one
`LDFLAGS`: `make build` (the server), `make sb-node` (6 targets),
`make sb-relay`, and the Linux CLI that `make agent-images` copies into
`containers/main`. `make version` prints what the next build gets.
`internal/node.Version` follows `version.Version` unless it is stamped
itself (`test/machines/run.sh` still stamps `itest-<n>`), so the server
and the sb-node it carries still share one version, and `sb-node
version` prints it.

`switchboard version [--json]` and `sb-relay version` print the
binary's own version, with no server. The JSON is the same shape as
`GET /version`.

### GET /version

Any paired role: owner, main, or an agent's token. See
docs/contract.md "Version and health" for the fields. `channel` and
`update` are there, empty, for steps 2 and 3.

### GET /health

No token from loopback, so step 3's updater (a local process with no
token) can ask; from anywhere else, any paired role's token. 503 when not
ok. The checks, and why each:

| Check | Fails when | Why |
|---|---|---|
| `listeners` | an `--addr` stopped serving | the phone can't reach it |
| `serving` | the server is stopping | an updater must not commit then |
| `registry` | not loaded, or the server's lock is held over 2 s | a deadlock hangs every route |
| `state_files` | never; says which files came back from their last good copy | the registry agent's recovery, made visible |
| `tick` | no finished watcher pass in 30 s (`Run` → `Tick`) | nothing gets delivered or noticed |
| `tmux` | tmux doesn't answer `list-sessions` in 5 s | sessions can't be driven |
| `docker` | (sandbox on) `docker version` fails or hangs | container sessions can't start |
| `goroutines` | 10000 or more | a leak |
| `fds` | 90% of the open-files limit | a leak |
| `disk` | under 256 MiB free on the state folder's volume | saves would start failing |

`tmux` and `docker` run in the background every 15 s, so `/health`
answers at once; a probe that has not answered for 60 s fails.
`switchboard health` prints the checks and exits 0 or 1.

### Graceful stop

On SIGTERM or SIGINT, `serve`:

1. turns `/health` 503 and emits `server.restarting` (into
   `events.jsonl` too); every `GET /events` client gets it as its last
   event and its stream ends; every `GET /sessions/{id}/stream` ends after
   a `: server.restarting` comment. Before this, SSE streams held
   `http.Server.Shutdown` until its timeout.
2. stops the listeners; requests in flight finish.
3. waits for the watcher loop (`Run`) to finish its pass, the stream
   pump and the dispatcher's launches. A message being typed into a
   terminal is typed whole, Enter included. Before, `Run` was not
   awaited and the process could exit between the paste and the Enter.
4. saves the registry one last time, and exits 0.

All within 15 s (it was 2 s); past that, connections are closed hard
and the save still happens. A second signal quits at once. Sessions are
never touched: tmux, Docker and sb-node hold them, and the next start
reattaches them (`server.New`, docs/contract.md "Restarts").

The app needs no change: its event stream (`CallLine.events()`)
reconnects 1 s after a stream ends, doubling to 10 s, and resyncs; the
session page's stream reconnects after 2 s from its last seq.

### Tests

- `internal/version`: unstamped defaults, `node.Version` following it,
  every version shape the Makefile makes passes `node.SafeVersion`.
- `internal/server/lifecycle_test.go`: `/version` for owner, main and
  agent tokens, with every field, and 401 with no token or a wrong one;
  `/health` without a token from loopback, 401 from the LAN without
  one, 200 with any role's; 503 before the first tick, with a stale tick
  and with a caller's failing check; the tmux and docker probes (well,
  failing, gone stale); a graceful stop with a message mid-paste (the
  SSE clients get `server.restarting` and are let go, `Shutdown` waits
  for the paste and the Enter, the registry is saved again, the terminal
  is left alone, nothing listens any more); a late SSE client.
- `cmd/switchboard/lifecycle_test.go`: builds the binaries with the
  Makefile's flags (`version --json`, `version`, `sb-node version`);
  runs a scratch server (its own `--state`, port, `--tmux-socket` and
  config), starts a session in its tmux, checks `switchboard health`,
  `/version` and an SSE client, sends SIGTERM: exit 0, the SSE client got
  `server.restarting`, the terminal still runs, and a second server
  reattaches it.

### Rollout

1. `make build` (stamps it; `make version` shows what).
2. Restart the live server however it runs now. Its stop is now
   graceful, so a `kill -TERM` is safe mid-task.
3. `switchboard version` and `switchboard health` on the Mac.
4. `make agent-images` when the main image is rebuilt anyway: its CLI
   gets stamped too. Nothing in it depends on that.

Remote machines get a new sb-node folder (`bin/dev-<describe>/`) the
first time, as on every version change: the version now starts with
`dev-`.

## Step 1: State durability and schema

The server's state lives in the state directory (default
`~/.local/state/switchboard`). Three files in it cannot be rebuilt:

| File | Holds | Schema constant |
|---|---|---|
| `registry.json` | sessions, tasks, channels, schedules, settings, profile, action requests, the event sequence | `server.RegistrySchema` (1) |
| `auth.json` | the server secret and the paired devices (token hashes) | `auth.Schema` (1) |
| `machines.json` | remote machines and their pinned host keys | `machines.Schema` (1) |

Losing `auth.json` unpairs every device; losing `registry.json` loses every
session and task.

### Writing

Every state file is written by `fsutil.WriteStateFile`
(`internal/fsutil/atomic.go`):

1. If the current file parses as JSON, it is kept as `<name>.prev` (a hard
   link, so it costs no copy). A corrupt current file never replaces the
   last good copy.
2. The new bytes go to a temporary file in the same directory, mode 0600,
   which is fsynced.
3. The temporary file is renamed over the target, and the directory is
   fsynced.

A crash or power loss at any point leaves either the old file or the new
one, never a torn one, and `<name>.prev` is one save behind. Derived files
(`machines/known_hosts`) use `fsutil.WriteFileAtomic`: the same steps
without `.prev`.

### Loading, and recovering from the last good copy

`fsutil.ReadStateFile` reads each file at startup:

| Main file | `.prev` | Result |
|---|---|---|
| parses | any | used |
| missing | missing | a fresh start (a first run) |
| missing or corrupt | parses | **recovered**: the corrupt file is moved to `<name>.corrupt-<UTC timestamp>`, the main file is restored from `.prev`, and the server starts |
| corrupt | missing or corrupt | **refused**: the server exits with an error naming both files, and nothing on disk is touched |
| unreadable (permissions, I/O) | any | refused, with that error |

The server never starts empty over a file that exists but cannot be used:
starting empty would make a new secret and lose every pairing.

A recovery is loud:

- a log line `switchboard: STATE RECOVERED: ...` on stderr;
- an event `state.recovered` in `events.jsonl` and the event stream, with
  `data.file`, `data.from`, `data.corrupt` and `data.reason`;
- `server.Recovered() []string`, one line per recovered file, for the
  health route ("recovered from last-good").

After a recovery, look at the `.corrupt-*` file, then delete it. The last
save or so before the corruption may be lost.

"Parses" means valid JSON of the right outer shape (an object; for
`machines.json` an object or a schema-0 array), plus a usable secret for
`auth.json`. Fields that do not fit this binary's types are not corruption:
a newer binary's file is judged by its schema, below.

### Schema and migrations

Each file carries `"schema": N`. A file without one is schema 0, the shape
from before schema numbers.

- **Older file**: the binary migrates it on load. `registry.json` runs the
  numbered list `registryMigrations` in `internal/server/registry.go`, in
  order, each once; entry *i* takes schema *i* to *i+1*. Before writing the
  migrated file, the file as it was is kept as `<name>.schema-<old>`.
  - registry 0 → 1: adds `schema`, and folds in the old per-load fix that
    gave sessions without `active_at` their `updated` time.
  - auth 0 → 1: adds `schema`; nothing else changes. Older binaries read
    it fine.
  - machines 0 → 1: the bare array becomes `{"schema": 1, "machines": [...]}`,
    snapshot `machines.json.schema-0`. **A binary from before schema numbers
    cannot read schema 1**: rolling back to one needs that snapshot copied
    back over `machines.json`.
- **Newer file** (written by a newer switchboard): the server refuses to
  start, naming the file and both schemas. `switchboard serve
  --force-schema` starts anyway; the file keeps its newer schema number, so
  the next start without the flag refuses again, and the newer binary never
  takes it for an older file.
- **Fields this binary does not know** are kept: on load, every unknown
  field, at the top level, in nested objects and in list elements with an
  `id` (or `name`), is collected (`fsutil.Extras`), and every save writes it
  back. Rolling back one version and forward again therefore loses nothing,
  even for a field added without a schema bump. Adding a field does not need
  a schema bump; renaming, retyping or removing one does, with a migration.

### For the self-updater

Before swapping binaries, snapshot `registry.json`, `auth.json` and
`machines.json` (and their `.prev`). On rollback, compare the schema in each
file with the old binary's (`/version` reports `server.RegistrySchema`);
restore the snapshot only when the schema moved. Within one schema, unknown
fields survive the old binary's saves, so the live files are newer than the
snapshot and better.

### State directory permissions

The server makes the state directory mode 0700 at start when it is looser,
and says so on stderr. State files are written 0600.
