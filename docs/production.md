# Production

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
