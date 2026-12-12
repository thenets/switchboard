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
   - 2a. Running as a service (`switchboard install`, `uninstall`),
     `switchboard doctor`, and the server log outside the state folder,
     rotated, with `switchboard logs`. Built ("Step 2: service, install,
     logs", below).
   - 2b. `switchboard backup` and `switchboard restore`, and the
     pre-update snapshot for the updater. Built ("Step 2: backup and
     restore", below).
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

## Step 2: service, install, logs

Before this the server was started by hand, `nohup ./bin/switchboard
serve --lan >> ~/.local/state/switchboard/serve.log`: nothing restarted
it after a crash or a reboot, and its log grew forever inside the state
folder. Now a service manager runs it, and it keeps its own log.

### The service

`switchboard install` renders a service file from the templates in
`internal/service/templates/`, writes it and loads it.

| | macOS | Linux |
|---|---|---|
| Kind | LaunchAgent (per user, in the GUI session) | systemd user unit |
| File | `~/Library/LaunchAgents/org.thenets.switchboard.plist` | `~/.config/systemd/user/switchboard.service` |
| Loaded with | `launchctl bootstrap gui/<uid> <plist>` | `systemctl --user daemon-reload`, `systemctl --user enable --now switchboard.service` |
| Restart | `KeepAlive` true, `RunAtLoad` true, `ThrottleInterval` 10 s (the crash backoff) | `Restart=always`, `RestartSec=10`, `WantedBy=default.target` |
| Sessions survive a stop | `AbandonProcessGroup` true: tmux and the docker CLI are not killed with the job | `KillMode=process`: only serve gets the signal |
| Stop | SIGTERM, SIGKILL after `ExitTimeOut` 30 s (serve stops within 15 s) | SIGTERM, `TimeoutStopSec=30` |
| PATH | `/opt/homebrew/bin:/opt/homebrew/sbin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin` (tmux, docker, colima) | Linuxbrew, then the system's |
| stdout, stderr | `~/Library/Logs/Switchboard/crash.log` | the journal (`journalctl --user -u switchboard`) |
| Starts | at login, not at boot | at login; at boot only with lingering on |

`XDG_CONFIG_HOME`, `XDG_STATE_HOME` and `XDG_DATA_HOME` are copied into
the service's environment when they are set in the shell that runs
install, so the service finds the same state.

**The binary.** By default install copies the binary (this one, or
`--binary PATH`) to `~/.local/share/switchboard/versions/<version>/bin/switchboard`,
with the sb-node builds that ship beside it
(`share/switchboard/sb-node`, which `make build` makes) under
`versions/<version>/share/switchboard/sb-node`, and points the symlink
`~/.local/share/switchboard/current` at `versions/<version>`. The
service file names `~/.local/share/switchboard/current/bin/switchboard`,
so step 3's updater swaps the symlink and restarts the job, and never
rewrites the service file. The copy is written to a new file and renamed,
so a running copy of the same version is not disturbed. `--no-copy` runs
`--binary` where it is instead. serve resolves its own path through the
symlink, so host agents' `switchboard speak` names the version folder:
keep an old version's folder while sessions started under it live.

**A server started by hand.** Install checks the loopback port (7317,
or the first `--addr`) before it changes anything:

- the service is already loaded (a reinstall or an upgrade): it is
  stopped with `launchctl bootout` / `systemctl --user stop` after the
  new files are written, install waits up to 30 s for the port, and
  loads the new one;
- something else holds the port: install refuses and names it (pid and
  command, from `lsof` and `ps`) with the command to stop it, `kill
  -TERM <pid>`. With `--takeover` it sends that SIGTERM itself (only to a
  process whose command line says switchboard), waits for the port and
  loads the service. The stop is serve's graceful one: sessions keep
  running, and the service's serve reattaches them.

`switchboard uninstall` (or `install --uninstall`) stops and unloads the
service and removes its file. It never touches the state folder, the logs,
the installed versions or the sessions; it prints the `rm -rf` for the
versions folder, and does not run it.

Both take `--dry-run`: the checks run (they only look), and the steps are
printed instead of done:

```
$ switchboard install --lan --dry-run
switchboard would:
  1. copy /Users/luiz/projects/switchboard/bin/switchboard to /Users/luiz/.local/share/switchboard/versions/<version>/bin/switchboard
  2. copy the sb-node builds /Users/luiz/projects/switchboard/share/switchboard/sb-node to /Users/luiz/.local/share/switchboard/versions/<version>/share/switchboard/sb-node
  3. point /Users/luiz/.local/share/switchboard/current at versions/<version>
  4. make the log folder /Users/luiz/Library/Logs/Switchboard
  5. write /Users/luiz/Library/LaunchAgents/org.thenets.switchboard.plist
  6. stop the server started by hand, pid <pid> (./bin/switchboard serve --lan), with SIGTERM (graceful; sessions keep running)
  7. wait up to 30s for 127.0.0.1:7317 to be free
  8. load it: launchctl bootstrap gui/501 /Users/luiz/Library/LaunchAgents/org.thenets.switchboard.plist
```

(Steps 6 and 7 are `--takeover`'s; without it, a server started by hand
makes install stop before doing anything, with the command to run. A dry
run shows both: the refusal, then the plan as `--takeover` would run it.)

**Colima.** On the Mac, Docker runs in Colima's VM, which is not up yet
when the LaunchAgent starts at login. serve does not wait to start: it
tries the sandbox (the Docker networks and the VM's firewall) at once,
and, if Docker does not answer, again in the background after 5 s,
doubling to once a minute, until it works. Meanwhile it serves, `/health`'s
`docker` check fails with the reason, and container sessions refuse to
start with it (they try the sandbox again themselves). Colima itself
starts at login only through its own LaunchAgent: `brew services start
colima` (doctor checks it). Neither starts at boot: a LaunchAgent runs in
the user's login session, so after a reboot nothing runs until Luiz logs
in.

**Linux: lingering.** A user unit stops at logout and starts at login.
To keep it running and start it at boot, lingering must be on. Install
and doctor print the command (docs/machines.md §8.1) and never run it:

```
sudo loginctl enable-linger luiz
```

### The log

serve writes its own log, outside the state folder:

- macOS: `~/Library/Logs/Switchboard/server.log` (Console.app lists it);
- Linux: `$XDG_STATE_HOME/switchboard/log/server.log`
  (`~/.local/state/switchboard/log/server.log`). This one is a folder
  inside the state folder; backups take named files only, so it is never
  in one.
- `serve --log FILE` for another file, `--log -` for stderr (the tests
  use it).

It rotates by size: 10 MiB, then `server.log.1` … `server.log.5`, the
oldest dropped (60 MiB at most). Files are 0600, the folder 0700. A
manual `serve` prints one line on the terminal, where the log is.

Lines are log/slog's text format, one record per line:

```
time=2026-12-12T10:48:04.380-03:00 level=INFO msg=listening url=https://127.0.0.1:7317
time=2026-12-12T10:48:04.391-03:00 level=WARN msg="sandbox not ready; waiting for Docker (container sessions can't start until then)" err="..."
```

serve's own lines (start, listening, ready, the sandbox, the stop, the
machines manager) are slog records with fields. The rest of the server
still writes lines its older way, and they reach the same file as
`level=INFO msg="..."` records (WARN when the line says warning or
recovered): the `log.Printf` lines (titles, voice cleanup, goodbyes, the
state recovery, machine deliveries) through slog's default logger, and the
`fmt.Fprintf(os.Stderr, …)` lines (registry migrations and saves, the
state folder's mode, structured items) through a pipe that serve puts in
place of `os.Stderr`. Converting those to fields is left for later.

What bypasses `os.Stderr` (a Go panic, a fatal runtime error, written to
fd 2) goes to the service's stdout and stderr: `crash.log` on macOS, the
journal on Linux. It is small, and is where to look when the service
keeps restarting.

`switchboard logs` prints the last 50 lines; `-n N` another count, `-f`
follows (through rotations) until Ctrl-C, `--log FILE` another file.

### switchboard doctor

Checks what the server needs, and prints each problem with its
consequence and, on a line of its own, the command that fixes it
(docs/machines.md §8.1: ready to copy, never run). It only looks: it
never reads the API key (only whether the file exists, its size and
mode), never opens the TLS key, and asks `/health` on loopback without a
token. Exit 1 when a must-have is missing.

| Check | Must-have | Problem when |
|---|---|---|
| `tmux`, `git`, `docker` (the CLI), `colima` (macOS) | yes | not in PATH, or does not run |
| `docker-daemon` | no | `docker version` gets no server (fix: `colima start`) |
| `colima-login` (macOS) | no | Colima has no LaunchAgent (fix: `brew services start colima`) |
| `images` | no | a container agent's image is not built (fix: `make -C <repo> agent-images`) |
| `api-key` | no | `~/.config/switchboard/anthropic-api-key` missing, empty, or readable by others |
| `tls-key` | yes, when it exists | `tls-key.pem` readable by others |
| `state-dir` | yes, when it exists | not a folder (looser than 0700 is a warning: serve tightens it) |
| `disk` | yes | under 256 MiB free on the state folder's volume (under 2 GiB: a warning) |
| `service` | no | not installed (fix: `switchboard install --lan --dry-run`), not loaded, or not running (fix: `launchctl kickstart -k gui/<uid>/org.thenets.switchboard`) |
| `linger` (Linux) | no | lingering off |
| `health` | yes, when something answers | `/health` not ok, or the port is taken by something that is not a working server; a version other than this binary's is a warning |
| `listen` | no | the port is held by a server the service did not start (fix: `switchboard install --lan --takeover`); otherwise it lists the addresses `--lan` would add |
| `version`, `logs` | | shown: this binary's version, the log's path and size |

### Code

- `internal/service`: the templates (embedded), `RenderLaunchd`,
  `RenderSystemd`, `PlanInstall`, `PlanUninstall`. A plan is a list of
  steps, printed (`--dry-run`) or executed; every command goes through a
  `Runner` and every probe through `System`, so tests run none.
- `internal/logx`: the log's path, the rotating file, the slog handler,
  the stderr line bridge, `Tail` and `Follow`.
- `internal/doctor`: the checks, over an `Env` of functions.
- `cmd/switchboard/service.go`: the commands, serve's log set-up and the
  wait for Docker.

### Tests

- `internal/service`: both service files against golden files
  (`testdata/*.golden`; `go test ./internal/service -update` rewrites
  them), with XML and systemd escaping, and `plutil -lint` on the plist on
  macOS; the `--dry-run` output for macOS and Linux against golden files,
  and that a dry run runs no load/unload command and writes nothing;
  install on macOS into a temporary home (the copy, the sb-node builds,
  the `current` symlink, the plist, the log folder 0700,
  `launchctl bootstrap gui/501 …`), an upgrade over a loaded service
  (bootout, then bootstrap), `--no-copy`, a busy port (refused with `kill
  -TERM <pid>`; with `--takeover` SIGTERM after the files are written and
  before the load), a stranger on the port (never signalled), a port that
  never frees (30 s, no load), Linux (unit, `systemctl --user enable
  --now`, the linger command shown and not run), uninstall on both (the
  state, the logs kept; `rm -rf` shown, not run), and a version string
  that would escape `versions/`. Every command goes to a fake runner:
  nothing is loaded on the machine running the tests.
- `internal/doctor`: a healthy Mac (no problems), missing tmux (a
  must-have, exit 1, the fix on its own line), Linux fixes and lingering,
  a server started by hand (install `--takeover` suggested), a stranger on
  the port, the service loaded but stopped, unhealthy and stale-version
  servers, Docker down and Colima not at login, missing images, the API
  key missing or readable by others (never opened), loose state folder and
  TLS key modes, low disk. All on fakes.
- `internal/logx`: the paths per OS, rotation (which lines end up in which
  file, sizes, 0600/0700, a write that does not fit an existing file),
  concurrent writers (no torn lines), the text format and the dropped
  prefix, the stderr line bridge, `Tail` on large, empty and unterminated
  files, `Follow` across rotations.
- `cmd/switchboard/service_test.go`: serve's slog, `log.Printf` and
  `fmt.Fprintln(os.Stderr)` lines all reach the file, and stderr is given
  back; the default path under a temporary `$HOME`; the wait for Docker
  (ready on the third try; a stop ends it); the stamped binary's `serve`
  writes its default log under a temporary home and `switchboard logs -n
  1` reads it back.
- The scratch servers of `cmd/switchboard/lifecycle_test.go` and the
  machines itest run with `--log -`, so their output stays in the test.

### Known gaps

- `--lan` reads the machine's private addresses once, at start. If the
  service starts at login before Wi-Fi or Tailscale has an address, it
  listens on loopback (and whatever was up) until it is restarted:
  `launchctl kickstart -k gui/$(id -u)/org.thenets.switchboard`. doctor's
  `listen` line shows what `--lan` would listen on now; `switchboard
  health`'s `listeners` line shows what it does.
- The older `fmt.Fprintf(os.Stderr, …)` lines in internal/server are
  bridged into the log as plain messages, not yet slog records with
  fields.

### Rollout on this Mac

Nothing was installed by the build. In order:

1. `make build`.
2. `bin/switchboard doctor`: fix what it says is missing (it says which
   commands).
3. `bin/switchboard install --lan --dry-run`: read the plan. With the
   server running by hand it first names it (pid and command) and the
   `kill -TERM` that would stop it, then shows the plan as `--takeover`
   would run it.
4. `bin/switchboard install --lan --takeover`: copies the binary and the
   sb-node builds under `~/.local/share/switchboard`, writes the
   LaunchAgent, stops the hand-started server with SIGTERM (graceful;
   sessions keep running), and loads the service, which reattaches them.
5. `bin/switchboard health`, `bin/switchboard doctor`, `bin/switchboard
   logs`.
6. If Colima has no LaunchAgent yet: `brew services start colima`.
7. The old log, `~/.local/state/switchboard/serve.log`, is no longer
   written: read it or delete it.

After the next `make build`, `bin/switchboard install --lan` again
installs the new version (it stops and reloads the service itself). To go
back to running by hand: `bin/switchboard uninstall`, then start it as
before.

## Step 2: backup and restore

`switchboard backup` and `switchboard restore` (`internal/backup`,
`cmd/switchboard/backup.go`). The `.prev` copies of step 1 survive a bad
write; a backup survives a lost disk, a bad update or a mistake.

### What a backup holds

| In the archive | From | Default |
|---|---|---|
| `state/registry.json`, `state/auth.json`, `state/machines.json` | the state directory | yes |
| `state/tls-key.pem` (the key every client pins) | the state directory | yes |
| `state/machines/known_hosts` (every regular file in `machines/`; the `cm/` sockets are not files) | the state directory | yes |
| `config/agents/...` (agent key files) | `~/.config/switchboard/agents` | yes |
| `config/client.json`, `config/anthropic-api-key`, the rest of the config folder | `~/.config/switchboard` | only with `--include-secrets` |
| `clones/<channel>/...` (each channel's clone, `.git` and uncommitted work included, a plain tar) | `~/projects/.switchboard-channels` | only with `--include-clones` |
| `manifest.json`, the last entry | | always |

Never in a backup: `events.jsonl`, `sessions/` (terminal logs, item
journals, outboxes), `diag/`, the `.prev`, `.corrupt-*` and `.schema-*`
copies, and `backups/`. Losing them loses history, not the server.

`auth.json` (the server secret and the device token hashes) and
`tls-key.pem` are in every backup: without them every device must pair
again. So every archive is a secret: it is written mode 0600 into a 0700
folder. Without `--include-secrets` the output names each config file
it left out and why (by name only: secrets are never read or printed,
only streamed into the archive when asked for). Without
`--include-clones` it names the clones folder, how many clones and their
size. On this Mac the clones are 2 folders, about 380 MiB; their pushed
`sb/*` branches also live in the source repos, so they are optional.

The manifest holds the format (1), the binary's version, build and
commit, the creation time, each state file's schema and the schemas the
binary reads, `include_secrets`, `include_clones`, the left-out list, and
every file's path, type, size, mode and sha256.

### Consistency, with the server running

Every state file is replaced by a rename (`fsutil.WriteStateFile`), so a
read sees one whole version of a file, never a torn one. `backup` reads
the three JSON files and `tls-key.pem`, reads them again, and retries
(up to 10 times, 50 ms apart) while any changed in between, so the set is
one the server had on disk at one moment (`"consistent": true` in the
manifest). It takes no lock and sends the server nothing, so it never
blocks it. A JSON file that does not parse is archived from its `.prev`,
read only, with a note: recovering it is the server's job.

The registry on disk is the server's last save, which follows every
change.

### Retention

By default the archive is
`~/.local/share/switchboard/backups/switchboard-backup-<UTC time>.tar.gz`
(`$XDG_DATA_HOME` moves it), and that folder keeps the newest 10
(`--keep N`). Retention only ever removes files named
`switchboard-backup-*.tar.gz` there. `--out FILE` writes elsewhere, with
no retention; an existing file is never overwritten.

### Restore

`switchboard restore FILE [--dry-run] [--force]`:

1. Refuses while the server runs: anything answering on
   `https://127.0.0.1:7317/health`, or listening there at all (`--addr`
   for another port). Stop it first: as a service, `launchctl bootout
   gui/$(id -u)/org.thenets.switchboard`; otherwise Ctrl-C or `kill
   -TERM` its `switchboard serve`. `--dry-run` is allowed while it runs,
   with a warning.
2. Unpacks into a staging folder and checks every file against the
   manifest: the same set, sizes and sha256s. A truncated, edited,
   incomplete or padded archive, or one with an unsafe path, is refused
   as corrupt, and nothing on disk changes.
3. Reads each state file's schema from the file itself: newer than this
   binary's is refused unless `--force` (and then `serve` needs
   `--force-schema`, as for any newer file).
4. Plans: each file is `create`, `replace` or `same`; a file of a kind
   the backup keeps that the backup does not hold (a new agent file, a
   newer `machines/` file; the config folder's other files only when the
   backup has secrets) is `remove`; a channel clone that exists is `skip`
   (never touched: move it away to restore the backup's). `--dry-run`
   prints this and stops.
5. Moves every replaced or removed file to
   `<state>/restore-backup-<UTC time>/` (mode 0700), with a replaced state
   file's `.prev`, which belongs to the old state and must never be
   recovered over the restored one.
6. Writes the backup's files: the JSON state files with
   `fsutil.WriteStateFile`, the rest with `fsutil.WriteFileAtomic` (0600;
   agent files keep their mode); clones are renamed into place.

Logs, events and sessions' folders are left as they are.

### For the self-updater (step 7)

`backup.Snapshot(stateDir, version)` copies `registry.json`, `auth.json`,
`machines.json` and their `.prev` to `<state>/backups/pre-<version>/`
(0700, files 0600), with `snapshot.json` (version, time, each file's
schema; a file absent there was absent). `version` is the build being
replaced; a second snapshot for it replaces the first.
`backup.RestoreSnapshot(stateDir, snapDir)`, with the server stopped,
puts each file and its `.prev` back, and moves a file the newer build
created as `<name>.rolledback-<time>`. When to use it is in "For the
self-updater" under step 1: only when the schema moved.

### Tests

`internal/backup/backup_test.go`, on scratch folders only:
`TestRoundTrip` (secrets and clones: backup, change, delete and add
files, restore, the trees are equal; the replaced files and the old
`.prev` are aside; modes kept; a second run changes nothing),
`TestDefaultContents` (secrets, logs, events, diag, journals, clones,
sockets and `.prev` left out and named, no secret value printed),
`TestIncludeSecrets`, `TestCorruptRefused` (7 cases: truncated, not gzip,
a changed file, a missing file, no manifest, an extra file, a path
escape; the state is untouched), `TestNewerSchemaRefusedUnlessForced`,
`TestRefusesWhileServerRuns` (a fake TLS health endpoint; a dry run
warns), `TestServerAnswersPlainListener`, `TestDryRunChangesNothing`,
`TestRetention` (12 backups keep the newest 10, a foreign file stays,
`--out` prunes nothing and never overwrites), `TestModes` (archive 0600,
folder 0700, restored state 0600, aside 0700, no staging left),
`TestCorruptStateFileUsesPrev`, `TestSnapshotAndRestore`.

### The first backup on this Mac

The server can stay up for all of it:

```sh
cd ~/projects/switchboard
make build
bin/switchboard backup
ls -l ~/.local/share/switchboard/backups/
bin/switchboard restore "$(ls -t ~/.local/share/switchboard/backups/switchboard-backup-*.tar.gz | head -1)" --dry-run
```

`backup` with no flags keeps the state and the agents. Add
`--include-secrets` for a copy that also restores the CLI's `client.json`
and the API key (keep that file somewhere safe, it is a credential), and
`--include-clones` for the channels' unmerged work. The restore dry run
reads the archive back, checks every sum and lists what a restore would
change (here: nothing); with the server running it says so, and the real
restore waits for the server to stop.
