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
   - 3. Retention: terminal logs and `events.jsonl` rotated by size,
     ended sessions removed after 14 days, their tasks archived. Built
     ("Step 3: retention", below).
   - 5. Network reach and request limits: listeners chosen by interface
     class and followed as addresses come and go, a per-request check of
     the client's address, body caps and timeouts. Built ("Step 5:
     network reach and limits", below).
2. **Releases** through dist.thenets.org: signed tarballs, with Build =
   `git rev-list --count HEAD` (`internal/version.Build`). Built ("Step 6:
   releases on dist.thenets.org", below).
3. **A self-updater**: runs the new binary's selftest, swaps a `current`
   symlink, keeps the new build only if `/health` is green within 60 s,
   else rolls back. Built ("Step 7: the self-updater", below).
4. **An iPhone card** fed by `GET /update`, on the access page. Built
   (step 7).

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
| `listeners` | an `--addr` stopped serving, or a listener is on a public address (step 5); the detail lists each listener with its class | the phone can't reach it; the internet could |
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
| Restart | `KeepAlive` true, `RunAtLoad` true, `ThrottleInterval` 10 s (the crash backoff), and a watchdog job (below), since launchd may skip the first two | `Restart=always`, `RestartSec=10`, `WantedBy=default.target` |
| Sessions survive a stop | `AbandonProcessGroup` true: tmux and the docker CLI are not killed with the job | `KillMode=process`: only serve gets the signal |
| Stop | SIGTERM, SIGKILL after `ExitTimeOut` 30 s (serve stops within 15 s) | SIGTERM, `TimeoutStopSec=30` |
| PATH | `/opt/homebrew/bin:/opt/homebrew/sbin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin` (tmux, docker, colima) | Linuxbrew, then the system's |
| stdout, stderr | `~/Library/Logs/Switchboard/crash.log` | the journal (`journalctl --user -u switchboard`) |
| Starts | at login, not at boot | at login; at boot only with lingering on |

**Restarts on macOS: launchd's on-demand-only mode, and the watchdog.**
`KeepAlive` true restarts the job after any exit, a crash or a clean one:
the self-updater exits 0 on purpose and counts on that. But launchd can
put a whole GUI domain in *on-demand-only mode*, and then it starts
nothing by itself. Seen live on this Mac (macOS 26, on AC, no Low Power
Mode): after `install`, the job did not start (`runs = 0`), and after a
`kill -9` it stayed down (`state = not running`, `pended nondemand spawn =
inefficient`) until a manual `launchctl kickstart`. launchd's log says
why, for every such job:

```
[gui/501 [100016]:] pending spawn, domain in on-demand-only mode: org.thenets.switchboard
```

`launchctl print gui/501` shows `on-demand count = 1`; `user/501` shows
none. Other agents in the same domain were held back too (another
`StartInterval` job: `pended nondemand spawn = interval`; Secretive's
agent: `semaphore`). What put the domain in that mode, and when, the logs
no longer say (they keep about a day; the Mac had been up 21 days). In
this mode launchd still starts a job on *demand*: a `launchctl
kickstart`, IPC to its endpoints, an XPC event such as `WatchPaths`. It
does not start a job for `RunAtLoad`, `KeepAlive` or `StartInterval`.

Measured with a test LaunchAgent (a shell loop) in `gui/501`, same keys
as ours, each variant bootstrapped fresh, then SIGKILL, `exit 1` and `exit
0`, waiting 20–25 s each:

| Variant (in `gui/501`) | Started by bootstrap | SIGKILL | exit 1 | exit 0 |
|---|---|---|---|---|
| ours: `KeepAlive` true, `ProcessType` Interactive, `ThrottleInterval` 10 | no | no restart | no restart | no restart |
| `KeepAlive` `{Crashed: true}` | no | no restart | no restart | no restart (as meant) |
| `KeepAlive` `{SuccessfulExit: false}` | no | no restart | no restart | no restart (as meant) |
| `ProcessType` Standard, or Adaptive | no | no restart | no restart | no restart |
| no `ProcessType`, no `ThrottleInterval` | no | no restart | no restart | no restart |
| `launchctl enable` before bootstrap | no | no restart | no restart | no restart |
| ours, in `user/501` (`LimitLoadToSessionType` Background) | yes | 7.2 s | 10.1 s | 10.7 s |
| ours, in `gui/501`, plus the watchdog in `user/501` | (install kickstarts) | 9.6, 10.0 s | 9.4, 10.0 s | 10.1 s |

No plist key fixes it: the mode is the domain's, not the job's. Moving
the server itself to the user domain would, but a job there runs outside
the GUI login session: no `SSH_AUTH_SOCK`, and the login keychain refuses
it ("User interaction is not allowed"), which agents in tmux sessions
started by the server would inherit. So the server stays in `gui/<uid>`,
and install adds a second, tiny job in `user/<uid>`:

- `~/Library/LaunchAgents/org.thenets.switchboard.watchdog.plist`
  (template `launchd-watchdog.plist.tmpl`), `LimitLoadToSessionType`
  Background, `RunAtLoad`, `StartInterval` 10. Its program is four lines
  of `/bin/sh`: `launchctl print gui/<uid>/org.thenets.switchboard`; if
  that job is loaded and not `state = running`, `launchctl kickstart` it
  (a demand, which the mode lets through) and write one line to
  `~/Library/Logs/Switchboard/watchdog.log`. A job that is not loaded
  (booted out by install, uninstall or by hand) is left alone.
- So after a crash, or a clean exit, the server is back within about
  10 s even when launchd's `KeepAlive` does nothing; when launchd does
  restart it, the watchdog finds it running and does nothing. It also
  covers `RunAtLoad` at login: launchd loads the watchdog with the user
  domain, and its first runs kickstart the server once the GUI domain has
  loaded it.
- install also keeps its own `launchctl kickstart` after the bootstrap
  and waits for the port, so the server is up when install returns.
- A server that crashes at once is kickstarted every 10 s, which is
  `ThrottleInterval` anyway.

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
  new files are written (on macOS the watchdog is booted out first, so it
  can't start the old one again), install waits up to 30 s for the port,
  and loads the new one (on macOS: bootstrap, kickstart, wait for the
  port, then bootstrap the watchdog);
- something else holds the port: install refuses and names it (pid and
  command, from `lsof` and `ps`) with the command to stop it, `kill
  -TERM <pid>`. With `--takeover` it sends that SIGTERM itself (only to a
  process whose command line says switchboard), waits for the port and
  loads the service. The stop is serve's graceful one: sessions keep
  running, and the service's serve reattaches them.

`switchboard uninstall` (or `install --uninstall`) unloads the watchdog
(macOS), then stops and unloads the service, and removes both files. It never touches the state folder, the logs,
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
  6. write /Users/luiz/Library/LaunchAgents/org.thenets.switchboard.watchdog.plist
  7. stop the server started by hand, pid <pid> (./bin/switchboard serve --lan), with SIGTERM (graceful; sessions keep running)
  8. wait up to 30s for 127.0.0.1:7317 to be free
  9. load it: launchctl bootstrap gui/501 /Users/luiz/Library/LaunchAgents/org.thenets.switchboard.plist
 10. start it: launchctl kickstart gui/501/org.thenets.switchboard, and wait up to 30s for 127.0.0.1:7317
 11. load the watchdog (restarts it within 10 s if launchd doesn't): launchctl bootstrap user/501 /Users/luiz/Library/LaunchAgents/org.thenets.switchboard.watchdog.plist
```

(Steps 7 and 8 are `--takeover`'s; without it, a server started by hand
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
| `watchdog` (macOS, once the service is installed) | no | its plist missing (fix: `switchboard install --lan`) or not loaded (fix: `launchctl bootstrap user/<uid> <plist>`) |
| `linger` (Linux) | no | lingering off |
| `health` | yes, when something answers | `/health` not ok, or the port is taken by something that is not a working server; a version other than this binary's is a warning |
| `listen` | no | the port is held by a server the service did not start (fix: `switchboard install --lan --takeover`); otherwise it lists, with their class, the addresses `--lan` would listen on now and the ones it never serves (docker-vm, public) |
| `listeners` (a server answers) | no | what the running server listens on, with each class (step 5); a warning if one is on a public address, or on the Docker VM's network (an older build) (fix: `switchboard install --lan`) |
| `version`, `logs` | | shown: this binary's version, the log's path and size |

### Code

- `internal/service`: the templates (embedded), `RenderLaunchd`,
  `RenderWatchdog`, `RenderSystemd`, `PlanInstall`, `PlanUninstall`. A plan is a list of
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
  `launchctl bootstrap gui/501 …`, the watchdog's plist and `launchctl
  bootstrap user/501 …`), an upgrade over a loaded service (in order:
  bootout the watchdog, bootout the service, bootstrap, kickstart,
  bootstrap the watchdog); the watchdog's plist against a golden file,
  and, on macOS, its script run against a fake `launchctl` (not loaded:
  nothing; running: nothing; loaded and stopped: kickstart); `--no-copy`, a busy port (refused with `kill
  -TERM <pid>`; with `--takeover` SIGTERM after the files are written and
  before the load), a stranger on the port (never signalled), a port that
  never frees (30 s, no load), Linux (unit, `systemctl --user enable
  --now`, the linger command shown and not run), uninstall on both (the
  state, the logs kept; `rm -rf` shown, not run), and a version string
  that would escape `versions/`. Every command goes to a fake runner:
  nothing is loaded on the machine running the tests.
- `internal/doctor`: a healthy Mac (no problems), the watchdog missing or
  not loaded, missing tmux (a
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

- `--lan` read the machine's private addresses once, at start. Fixed in
  step 5: the listeners follow the interfaces (every 5 s).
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
installs the new version (it stops and reloads the service itself, and
adds or reloads the watchdog). To check the restart: `kill -9` the
server's pid (`launchctl print gui/$(id -u)/org.thenets.switchboard |
grep pid`); it is back within about 10 s, and
`~/Library/Logs/Switchboard/watchdog.log` says whether the watchdog
started it. To go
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

## Step 3: retention

Disk use stays bounded. Before this, `terminal.log` grew with every byte a
session printed, session folders were never removed, `events.jsonl` was
appended forever, and the registry kept every session and task (30 MB of
state after about a day and a half). Already bounded before: the diag
folder (7 days) and the sb-node journals on machines.

### The policy

| What | Bound | Setting (`GET`/`PUT /settings`) |
|---|---|---|
| A session's `terminal.log` | rotated at the cap to `terminal.log.1` (one kept): at most 2 × cap a session | `terminal_log_mb`, default 5 |
| `events.jsonl` | rotated at the cap to `.1`, `.2`, `.3` (three kept): at most 4 × cap | `events_mb`, default 20 |
| Ended sessions: their folder, their registry entry, their finished tasks | removed 14 days after the session ended | `retention_days`, default 14; 0 keeps everything |
| `tasks-archive.jsonl`, where removed tasks go | rotated at the cap to `.1` (one kept) | `tasks_archive_mb`, default 64 |
| `registry.json` | bounded by the session and task pruning | |

Caps are whole MB, 1 to 1024; `retention_days` is 0 to 3650.

**terminal.log.** Nothing in the server reads it: the screen, the terminal
view and its scrollback come from tmux (`capture-pane`), a structured
session's transcript from its `items.jsonl`. It is a record for a human
(`switchboard show` prints its path). Reading it by hand after a rotation:
`terminal.log.1`, then `terminal.log`.

- Local sessions (host and container): tmux pipes the pane into
  `switchboard pipe-log --max <bytes> <file>`, a hidden subcommand, instead
  of `cat >>`. At the cap it renames the file to `terminal.log.1` and goes
  on in a new one. It never stops reading its input, even when the file
  cannot be written, so tmux never blocks on it.
- Sessions that were live before this build still have the `cat >>` pipe.
  The first server start with this build replaces it: `tmux pipe-pane`
  with the new command closes the old pipe and opens the new one in one
  tmux command, so no output is lost, and a log already over the cap is
  rotated on the first write. The session's `log_pipe` field records it,
  so it happens once.
- Machine sessions: the server writes their log from sb-node's journal
  records, and rotates it itself; `node_log_bytes` restarts at 0 with the
  new file, so the crash repair (cut back to what was stored) still works.

**events.jsonl.** A live record, rotated by size. `GET /events` streams
live events; with `?after=<seq>` it first replays the stored events after
that seq, from the rotated files and the current one, in order, then goes
live with no gap and no repeat. When `after` is older than the oldest
event kept, the stream starts with a `: gap` comment and replays what is
there. Nothing else reads the file: the app resyncs by reading the lists
again (`CallLine.events()`), the main session catches up from `switchboard
channels` after a reconnect (`containers/main/main.mjs`, `resyncChannels`),
and `switchboard diag` reads `diag/`, not this file.

**Ended sessions.** From the watcher loop, at most once an hour (the first
time 10 minutes after the server starts), the server removes every
session that:

- has ended (`exited` or `lost`) at least `retention_days` ago, counted
  from the later of its `active_at` and `updated`;
- is not a pending start, launching, asking to stop, or showing a prompt;
- has no open task (queued, running, waiting);
- is not the target of a pending action request, and none of its tasks is;
- is not the current main session (the live one, else the newest);
- is not the newest session of a channel that is not archived (the
  channel's status line and "continue" read it).

For each, it kills the session's dead tmux terminal if one is still there
(a local session, its program exited), deletes `<state>/sessions/<id>/`
whole (terminal logs, `items.jsonl`, the outbox with `raw.jsonl`, the
secrets folder), and drops the session from the registry. Its finished
tasks are appended to `tasks-archive.jsonl` and dropped from the registry.

Finished tasks with no session left in the registry (a channel task that
failed before it was dispatched, the tasks of a session removed earlier)
are archived once they ended `retention_days` ago, except the newest
finished task of each channel that is not archived and a task a pending
request targets. Folders under `<state>/sessions/` that no session in the
registry names, and that nothing has written to for `retention_days`, are
removed too.

Each pass that removes something logs one line in the server log
(`prune: removed 12 sessions (s1a2b3c, ...), archived 340 tasks, 1 orphan
folders, freed 41.2 MB`); a pass that finds nothing logs nothing. If the
archive cannot be written, nothing is removed and the pass logs why.

**The chat history.** The app reads a conversation from the registry
(`GET /tasks?session=` for the main chat, `?channel=` for a channel and
the Tasks tab). Tasks leave it only with their session, so:

- the main chat is untouched: it shows the current main session's tasks,
  and that session is never removed;
- a channel's conversation and the Tasks tab keep at least the last
  `retention_days` of work, and always the channel's newest session;
- older tasks are not deleted but archived, whole (text, reply, note,
  times, origin, channel), in `tasks-archive.jsonl`, one JSON object a
  line, and read back, newest first, a page at a time, with
  `GET /tasks/archive?session=|channel=&before=<RFC 3339>&limit=N`
  (docs/contract.md). The app does not page into it yet.

**What is never removed:** anything live, anything newer than the period,
`registry.json`/`auth.json`/`machines.json` and their `.prev`, channels,
schedules, profile, settings, the diag folder (its own 7 days), the
channels' clones.

**Dry run.** `switchboard prune --dry-run [--state DIR] [--days N]` reads
the state folder (never writes it) and prints what the next pass would
remove: each session with its age and folder size, the tasks it would
archive, the orphan folders, and the logs over their caps.

`tasks-archive.jsonl` is history like `events.jsonl`: backups (step 2b)
leave it out.

### Code

- `internal/fsutil/rotate.go`: `CappedFile` (an appending writer rotated
  by size, whole writes never split), `Rotate`, `RotatedFiles` (oldest
  first, for readers).
- `cmd/switchboard/retention.go`: `pipe-log` (hidden) and `prune
  --dry-run`.
- `internal/host/tmux.go`: `StartPiped` and `Repipe`; `Start` is
  `StartPiped` with `cat >>`.
- `internal/server/retention.go`: the settings, the terminal pipe, the
  machine-log and events rotation, `replayEvents`, `planPrune` (pure:
  decides, changes nothing; the dry run uses it too), `Prune`, the
  archive and `ArchivedTasks`, `DryRunPrune`.
- `server.go` (`emit`, `launch`, `New`, `Tick`), `machines.go`
  (`MachineRecords`), `api.go` (`GET /tasks/archive`, `GET
  /events?after=`).

### Saving the registry

A normal save uses compact `json.Marshal` output and `fsutil.WriteStateFile`
(temp file, fsync, rename, directory fsync). When a registry contains
unknown fields, the merge step preserves them and indents the result.

`TestRegistrySaveWith10kTasks` checks the compact size and a one-second
average over five saves of 10,000 tasks and 500 sessions. On a Mac the
7.8 MiB fixture took about 26 ms per save (0.32 s under `-race`).
Pruning keeps the registry near
two weeks of work, a few hundred tasks today, so a save stays a few ms.

### Tests

- `internal/fsutil/rotate_test.go`: rotation keeps 3 files under the cap
  and their concatenation is the written tail with no line split; an
  existing file over the cap rotates on the first write; a write bigger
  than the cap goes in whole; no cap never rotates; a removed folder
  makes writes fail without a panic.
- `cmd/switchboard/retention_test.go`: `parseSize`; `pipeLog` rotates at
  the cap, keeps one old file, and `.1` + `terminal.log` is the output's
  unbroken tail (the reader's view); it drains its input even when it
  cannot write; **under real tmux** (a scratch socket, the built binary):
  a terminal piped into `pipe-log` rotates at 256 KB with every line in
  order, and a terminal started with `cat >>` moved by `Repipe` mid-output
  loses no line.
- `internal/server/retention_test.go`:
  - `TestPruneRules`: every "never remove" case (newer than the period,
    live, pending start, stop asked, prompt, open task, request on the
    session, request on its task, the current main session, an active
    channel's newest session, a title being written, a recent orphan
    folder, a recent orphan task) and every remove case (exited, lost, an
    older main session, an archived channel's, an active channel's older
    session, a deleted channel's, an old orphan folder, old orphan tasks);
    the registry on disk and the archive agree; a second pass removes
    nothing.
  - `TestPruneTimeBoundary`: one second either side of 14 days, a session
    active since it ended, `retention_days` 0 and 1.
  - `TestPruneLiveMainIsCurrent`, `TestPruneKillsDeadTerminal`,
    `TestPruneRunsHourlyFromTick` (not at start, at 10 min, not again
    within the hour, again an hour later).
  - `TestArchiveIsReadByTheHistoryRoute`: `GET /tasks/archive` by session
    and channel, newest first, paged by `before` and `limit`, replies
    intact, the main role refused channels and shown its own.
  - `TestRetentionSettings`: defaults in `GET /settings`, `PUT` with
    validation, owner only, saved across a restart.
  - `TestEventsRotateAndReplayBySeq` (four files, each under the cap,
    replay from a rotated file in order with no hole, a gap from before
    the oldest kept, nothing when up to date) and
    `TestEventsRouteReplaysThenGoesLive` (the SSE route over rotated
    files, then a live event, every seq once).
  - `TestMachineLogRotates`: a machine session's log rotates,
    `node_log_bytes` follows, and the crash repair still cuts the new
    file back.
  - `TestTerminalLogGoesThroughPipeLog`: a new session is piped through
    `pipe-log` with the cap; a live session from before is re-piped once
    at the next start, ended ones are left alone.
  - `TestRegistrySaveWith10kTasks`, `TestDryRunChangesNothing` (the state
    folder is byte-for-byte and mtime-for-mtime unchanged).

### Rollout

1. `make build`, then restart the server as it runs now (step 2a's
   service, or by hand).
2. Before or after the restart, see what the first pass will do, from
   the state folder, without touching it:
   `switchboard prune --dry-run` (add `--days N` to try another period).
   The first pass runs 10 minutes after the restart; to keep everything
   meanwhile, run `switchboard settings retention-days 0` first (`PUT
   /settings {"retention_days": 0}`); `switchboard settings` shows the
   values.
3. At the restart, every live local session's `cat >>` pipe is replaced
   by `pipe-log`; its `terminal.log`, if already over 5 MB, becomes
   `terminal.log.1` on its next output. `ps ax | grep pipe-log` shows one
   per live local session.
4. The next hour: `switchboard logs | grep prune` shows what was removed;
   `du -sh <state>` should drop by the dry run's "Freed".
5. Rollback: an older binary reads the registry (no schema change; the
   new fields are kept by its saves). Its new sessions use `cat >>` again
   and `events.jsonl` grows again; the `pipe-log` processes of sessions
   started meanwhile keep running until those sessions end.

## Step 4: CI

`.forgejo/workflows/ci.yml` runs on every push to main (and by hand,
`workflow_dispatch`): `make ci`, which is gofmt (`make fmt-check`, over
the tracked `.go` files), `go vet ./...`, `go test -race ./...` and
`make build` (the server and every sb-node). Run `make ci` before
pushing; it is the same list.

It follows the other repos on this Forgejo (mumble-neo): runner label
`docker`, the Playwright noble image, Go downloaded from go.dev at the
version in `go.mod` (`GO_VERSION` in the workflow: keep the two in step).

- **No `pull_request` trigger**, on purpose, as in mumble-neo: the
  `docker` runner reaches the host's Docker socket, so a pull request from
  a fork could run code on that host. Work lands by pushing to main.
- **The iOS app is not in CI.** It needs Xcode, so macOS, and the runner
  is Linux. `make ios` and `make ios-test` stay local, on this Mac.
- **What skips on the runner:** tests that need tmux (the lifecycle and
  retention tests in `cmd/switchboard`) or docker (the live structured
  test, and `make machines-test`, which CI does not run), and the
  launchd/plutil checks, which run on macOS only. `make ci` on this Mac
  runs them.

## Step 5: network reach and limits

The owner's decision: the server is reachable from **this Mac
(loopback)**, **the home LAN/Wi-Fi** and **the tailnet** (Tailscale/
Headscale), and from nothing else: not **the Docker VM's network**
(Colima's vmnet bridge, `bridge100`, 192.168.64.1/24) and not **the
internet** (a public address, port forwarding, IPv6). Before this step
`serve --lan` listened on 127.0.0.1, 192.168.50.16, 192.168.64.1 and
100.80.0.7, read once at start, and answered anyone who reached them.

### How the containers reach the server

Measured on this Mac before anything was blocked (Colima, VZ, Lima's
user-mode network):

- The Docker VM has one interface, `eth0` 192.168.5.1/24, default route
  via 192.168.5.2, which is `host.docker.internal` (`ip addr`, `ip route`
  and `/etc/hosts` in `colima ssh`). The VM has no address on 192.168.64.0/24.
- 192.168.5.2 is Lima's gvisor network: its host agent, `limactl`, opens
  the connection **on the Mac's 127.0.0.1**. A listener on
  127.0.0.1:7391 only, reached from the VM (`curl
  http://192.168.5.2:7391`) and from a container on the default bridge
  (`docker run … switchboard-main:1 node -e 'http.get(…192.168.5.2:7391…)'`),
  saw the peer `127.0.0.1` each time. On the live server, `lsof
  -iTCP:7317` showed the main session's connection as `limactl
  127.0.0.1:59151->127.0.0.1:7317`.
- So the containers use the loopback listener, never the vmnet bridge.
  Nothing on 192.168.64.0/24 talks to the server; that listener had no
  user. The sandbox firewall (`internal/host/sandbox.go`) is unchanged:
  only the main session's network (`sbc0`) may open 192.168.5.2:7317.

(Since they arrive on loopback, a container on `sbc0` gets `GET /health`
without a token, as `docs/contract.md` already says of proxied loopback:
it holds no secrets. Every other route still needs the main role's
token.)

### Choosing the listeners

`internal/server/netclass.go` classifies each address of each interface
that is up:

| Class | What | Served with `--lan` |
|---|---|---|
| `loopback` | 127/8, ::1 | the `--addr` (default 127.0.0.1:7317), always |
| `lan` | RFC 1918, IPv6 ULA, link-local, on any other interface | private IPv4 and IPv6, excluding link-local |
| `tailnet` | 100.64.0.0/10 or fd7a:115c:a1e0::/48 **on a tunnel** (`utun*`, `tailscale*`, `wg*`, `tun*`) | IPv4 and IPv6 |
| `docker-vm` | any address on a VM/container bridge: `bridge100`+, `vmenet*`, `vmnet*`; Linux `docker*`, `br-*`, `veth*`, `virbr*`, `cni*`, `podman*`, `lxcbr*`, `lxdbr*` | never |
| `public` | anything else, including CGNAT on a non-tunnel interface (a phone hotspot) and IPv6 global addresses | never |

Discovery is the default for `serve` and `install`. Set `--addr 127.0.0.1:7317`
for local access only. A single private `--addr` also keeps loopback on that
port. Use `--lan` with fixed addresses to keep discovery enabled.

`ListenerSet` (`internal/server/listeners.go`) listens on the `--addr`
addresses (fixed: an error there stops serve, as before) and, with
discovery enabled, re-reads the interfaces every 5 s: a new LAN or tailnet address
gets a listener, a gone one's listener is shut (5 s grace), a listen that
fails (the address not ready yet) is logged once and retried. So the
service started at login before Wi-Fi or Tailscale has an address picks
them up when they come. The TLS certificate still names the addresses of
the start; clients pin the key, not the names (`internal/tlsx`), so a
later address needs no new certificate. `POST /pair`'s `urls` are the
listeners now (LAN first, then tailnet).

### The second check, per request

`Guard` (`netclass.go`) wraps the whole API. A request is answered only
if the client's address is loopback, in a tailnet range (100.64.0.0/10,
fd7a:115c:a1e0::/48), or in a private LAN range (RFC 1918, fc00::/7,
link-local) that is **not** one of the Docker VM's subnets. An
IPv4-mapped IPv6 address (`::ffff:a.b.c.d`) counts as its IPv4 address.
Anything else gets **403** and `Connection: close`, and a warning in the
log, at most once a minute per source address. The VM's subnets are the
ones on the `docker-vm` interfaces at the last re-read (192.168.64.0/24
and the bridge's ULA /64 here; link-local prefixes are left out, since
fe80::/64 is on every interface).

This is on top of the listeners: a public address is never listened on,
but a packet from the internet could still reach a LAN listener through
port forwarding, or a VM on the bridge could route to the Wi-Fi address.

### Limits

`internal/server/limits.go`:

- **Bodies.** 256 KiB on every route; `POST /diag` 1 MiB (`diag.MaxBody`).
  A `Content-Length` over the cap gets 413 before the token is looked
  at; a chunked body is cut by `http.MaxBytesReader`, and the JSON
  decoder's error becomes 413. No route takes uploads.
- **Timeouts** (`server.DefaultTimeouts`): `ReadHeaderTimeout` 10 s,
  `ReadTimeout` 60 s (headers and body), `IdleTimeout` 2 min,
  `WriteTimeout` 15 min as a backstop. Per request, a write deadline of
  2 min for a GET and 10 min for the rest (a machine's check waits 90 s;
  a remote git operation up to 5 min).
- **Streaming routes** (`GET /events`, `GET /sessions/{id}/stream`): both
  the read and the write deadline are cleared when they start
  (`http.ResponseController`). The read one matters too: over HTTP/1 the
  server's background read would hit `ReadTimeout` and cancel the
  request's context, ending the stream.
- **`MaxHeaderBytes`** 64 KiB (431 over it).

### Health and doctor

- `GET /health`'s `listeners` check lists every listener with its class
  (`127.0.0.1:7317 (loopback), 192.168.50.16:7317 (lan), 100.80.0.7:7317
  (tailnet)`); its `value` is the list as `{addr, class, fixed, up}`. It
  fails when a fixed listener stopped or one is on a public address.
- `switchboard doctor`'s `listen` line shows what `--lan` would listen on
  now, with classes, and what it never serves (`192.168.64.1:7317
  (docker-vm)`). A new `listeners` line shows what the running server
  listens on; a warning for a public address, or for the Docker VM's
  network (an older build still running).

### Headscale ACL (outside this repo; to add by hand)

The tailnet half of the decision lives in Headscale's policy, not here:
only the owner's own devices should reach this Mac's port. A rule of
this shape, with this Mac tagged (or named by its host entry) and the
owner's user in place of `luiz@`:

```json
{
  "acls": [
    { "action": "accept", "src": ["luiz@"], "dst": ["tag:switchboard-mac:7317"] }
  ]
}
```

with `"tagOwners": {"tag:switchboard-mac": ["luiz@"]}` and the Mac
tagged `tag:switchboard-mac` (or a `hosts` entry for 100.80.0.7 in
`dst`). Since Headscale denies what no rule accepts, no other user or
tagged node then reaches tcp/7317; check that no broader rule (an
`"*:*"` accept) still lets them in. This repo does not change the ACLs.

### Code

- `internal/server/netclass.go`: `NetClass`, `Interfaces`, `ClassifyLocal`,
  `Classify`, `Servable`, `VMNets`, `RemoteAllowed`, `Guard`.
- `internal/server/listeners.go`: `ListenerSet` (start, follow, close),
  `RemoteURLs`, the `listeners` check.
- `internal/server/limits.go`: `Limits`, `Timeouts`, `NewHTTPServer`, the
  per-route wrapper (`api.go`'s `handle` goes through it; `decode` answers
  413).
- `cmd/switchboard/main.go`: serve builds the guard and the set;
  `server.Config.RemoteURLs` is a function now.
- `internal/doctor`: `Env.Addrs` (classified) replaces `LANAddrs`;
  `HealthReport.Listeners`; the `listeners` check.
- Removed: `server.LANAddrs` and cmd's `listenersCheck`.

### Tests

- `netclass_test.go`: the classes of addresses on loopback, Wi-Fi,
  utun, vmnet and Linux bridges (CGNAT off a tunnel is public, IPv6
  global is public); this Mac's snapshot (served: private Wi-Fi and
  tailnet IPv4 and IPv6; the VM nets: 192.168.64.0/24 and the bridge's ULA);
  `RemoteAllowed` as a table (loopback, LAN, tailnet, zones, IPv4-mapped
  for all four classes, the VM subnet refused, internet v4/v6, 0.0.0.0,
  garbage); the guard's 403, one log line per source per minute (fake
  clock), and the VM subnet allowed again once its bridge is gone.
- `listeners_test.go` (fake interfaces, real loopback sockets): start
  with loopback only, Wi-Fi and Tailscale come later, a listen that fails
  is retried, a gone address's listener stops accepting, the guard's VM
  nets follow, the fixed listener stays; an explicit loopback address alone stays local;
  a fixed listener's failure is reported to serve, a LAN one's is
  retried; the check flags public and stopped listeners.
- `limits_test.go`: 413 for a 300 KiB body (with Content-Length and
  chunked, on an owner route and on the public `/pair/claim`), 200 KiB
  passes, `/diag` takes 700 KiB and refuses over 1 MiB; on a real server
  with short timeouts: slow headers are dropped, a stalled body is
  answered or dropped within the read timeout, big headers get 431; the
  per-request write deadline cuts a slow answer (HTTP/1 and HTTP/2);
  `GET /events` survives past the read, write and per-request deadlines
  and still delivers an event (HTTP/1 and HTTP/2). The last two fail with
  the exemption or the deadline taken out.
- `internal/doctor`: the `listen` and `listeners` lines on this Mac's
  shape, the public and docker-vm warnings, no line without a report.

Live, on a test server (`serve --addr 127.0.0.1:7391 --lan --no-sandbox`,
scratch state and tmux socket): listeners 127.0.0.1, 192.168.50.16 and
100.80.0.7, not 192.168.64.1; `/health` 200 on loopback, 401 (token
needed) on the LAN and tailnet addresses; 403 from source 192.168.64.1
(`curl --interface 192.168.64.1`), logged once; 200 from the Colima VM
and from a container through 192.168.5.2; 413 for a 400 KB body.

### Rollout

1. `make build`, then `bin/switchboard install --lan` (it stops and
   reloads the service; no new flag).
2. `bin/switchboard health`: the `listeners` line should read
   `127.0.0.1:7317 (loopback), 192.168.50.16:7317 (lan), 100.80.0.7:7317
   (tailnet)`, without 192.168.64.1. `bin/switchboard doctor`: `listen`
   and `listeners` with their classes, no warning.
3. The main session (a container) keeps working: it sends through
   192.168.5.2:7317, which arrives on loopback. `switchboard logs | grep
   refused` should stay empty in normal use.
4. The iPhone keeps its URLs (192.168.50.16 and 100.80.0.7); no re-pair.
5. Add the Headscale ACL above.
6. Rollback: install the previous build. Nothing on disk changed.

### Encryption, pairing and any-address mode (TN-494)

Every client connection is TLS with the server's own pinned key, and every
route but claiming a pairing code (and `/health` from loopback) needs a
paired device's token; the internal clients (this Mac's CLI, the main
session, host agents) use the same TLS path. `switchboard cert rotate`
gives the server a new key (devices pair again), and `serve/install
--any-address` listens on every address with a loud warning, still with
TLS and pairing only. Secrets are redacted from `server.log` and the diag
files. All of it, with the tests and the manual packet-capture check:
`docs/security.md`.

Rollout: `make build`, then `bin/switchboard install --lan` (a server
reinstall: the rotate route, the redaction and the any-address flag are in
the new binary; nothing on disk changes and no device re-pairs). The
iPhone's "certificate changed" screen needs an app install. Rotating is
the owner's call: it unpairs the iPhone.

## Step 6: releases on dist.thenets.org

GitHub Actions publishes releases of `thenets/switchboard` via
`.github/workflows/release.yml`. By default servers read the signed
schema-1 manifest at
`https://dist.thenets.org/switchboard/stable/manifest.json`. With an explicit
GitHub source, servers read
`https://github.com/thenets/switchboard/releases/latest/download/manifest.json`.
Each signature is at the manifest URL plus `.sig`. Both feeds point to
`https://dist.thenets.org/switchboard/releases/<version>/<file>` without
the tag's leading `v`. dist serves recent files and redirects older ones
to the same filename under GitHub's `v<version>` release. Release notes
stay on GitHub.

The workflow runs `tools/release-manifest` with Switchboard's Ed25519 key
from the GitHub secret `SWITCHBOARD_SIGNING_KEY`. The infra repository holds
a backup encrypted with SOPS. The tool checks the public half against
`update.ReleaseKey` before writing any files. The repository is
`RELEASE_REPO` in the Makefile, stamped into every build
(`version.ReleaseRepo`); a build that names none (the placeholder) has no
feed. dist stays an optional feed (`update.json`: `"source": "dist"`, the
only one with `beta`), described below.

dist syncs Switchboard's GitHub releases and preserves the original
`manifest.json` and `manifest.json.sig` byte for byte. Servers use the same
release key for both feeds. Switchboard is **unlisted** on dist.thenets.org.
The files, the signed manifests and a page at `/switchboard/` are there and
downloadable by URL, but the site's `index.json` and home page never list
the app, and its page says `noindex`. There is no Sparkle appcast
(`appcast = false` in `dist.toml`). Nothing here installs or applies an
update: that is step 7, and only when the owner taps Update.

### Building and publishing

Tag the intended commit on `main` as `vX.Y.Z` and push the tag to GitHub.
For example, if `github` points to `thenets/switchboard`, run

```sh
git tag v0.1.0 main
git push github v0.1.0
```

- `make release` (`tools/release.sh`) refuses a dirty tree and an
  existing output folder, and wants `VERSION` as `X.Y.Z`. `BUILD` is `git
  rev-list --count HEAD` and `COMMIT` the full hash, as for every build
  (step 1a); all three are stamped into every binary. Build it from a
  clean checkout of the commit to release (a fresh `git clone` of this
  repository works; the main checkout often has someone's work in
  progress).
- Targets: `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`;
  each binary static (`CGO_ENABLED=0`), `-trimpath`.
- Actions publishes immutable versioned images and refreshes `latest` for
  `ghcr.io/thenets/switchboard-{main,claude,opencode,codex}`, including
  reused versions. Make each package public after its first push.
- dist syncs via webhook or hourly. It checks all four `latest` manifests
  through its registry proxy before switching. Regular GitHub releases map
  to stable and prereleases to beta. The workflow accepts stable tags only.
  No manual dist publication is needed.
- dist's whole-site commands walk `index.json`, so they skip an unlisted
  app: name it (`dist list --app switchboard`, `dist prune --app
  switchboard`, `dist verify https://dist.thenets.org/switchboard/stable/`).

### The feed (what step 7 reads)

Both feeds use Switchboard's public release key (`update.ReleaseKey`),
encoded as base64 of the raw 32-byte Ed25519 key.

```
5qwAL3M/hXG51lEkH3pl/jr3fP/c+K5ClHgVBJbnDMY=
```

The dist channel defaults to `stable`. Use `beta` for prereleases.

```
https://dist.thenets.org/switchboard/<channel>/manifest.json        the channel manifest
https://dist.thenets.org/switchboard/<channel>/manifest.json.sig    base64 ed25519 signature of its exact bytes, then "\n"

```

A channel with no release answers 404 on `manifest.json` (no update, not
an error). The manifest is dist's schema 1 (dist's `docs/manifest.md` is
the contract); for this app it looks like:

```json
{
  "schema": 1,
  "app": "switchboard",
  "name": "Switchboard",
  "channel": "stable",
  "version": "0.1.0",
  "build": 155,
  "published": "2026-12-12T…Z",
  "commit": "<40 hex>",
  "artifacts": [
    {"platform": "macos", "arch": "arm64",  "kind": "tar.gz", "name": "switchboard-0.1.0-darwin-arm64.tar.gz",
     "url": "https://dist.thenets.org/switchboard/releases/0.1.0/switchboard-0.1.0-darwin-arm64.tar.gz",
     "size": 0, "sha256": "<64 hex>", "signature": "<base64, 64 bytes>"},
    {"platform": "macos", "arch": "x86_64", …}, {"platform": "linux", "arch": "arm64", …}, {"platform": "linux", "arch": "x86_64", …}
  ]
}
```

- `build` is `internal/version.Build` of the release: **compare builds**,
  never versions. A release is newer exactly when its `build` is greater
  than the running server's `version.Build`.
- Artifact names use the manifest's vocabulary: `platform` `macos` or
  `linux` (GOOS `darwin`, `linux`), `arch` `arm64` or `x86_64` (GOARCH
  `arm64`, `amd64`), `kind` `tar.gz`. Exactly one artifact per platform
  and arch.
- Unknown fields are ignored; `schema` other than 1 means no update.

**Verifying, in this order** (dist's `pkg/update` does all of it):

1. Download `manifest.json` as bytes and `manifest.json.sig`; trim the
   signature, base64-decode it (exactly 64 bytes) and verify it with the
   key above over the exact bytes (pure Ed25519). On failure parse
   nothing; retry once after a few seconds (a publish replaces the two
   close together), then report.
2. Parse; `schema` must be 1, `app` `switchboard`, `channel` the one asked.
3. `build` greater than the running build, else no update.
4. Pick the artifact for this machine's platform and arch.
5. Download it; its byte count must equal `size`, its SHA-256 `sha256`,
   and its `signature` (ed25519 over the whole file, same key) must
   verify. Any mismatch: delete it and stop.

In Go, with the same code `dist verify` runs:

```go
import "git.thenets.org/luiz/dist/pkg/update"

pub, _ := update.ParsePublicKey("5qwAL3M/hXG51lEkH3pl/jr3fP/c+K5ClHgVBJbnDMY=")
m, err := update.Fetch(ctx, nil, "https://dist.thenets.org", "switchboard", channel, pub) // 1-2; 404: errors.Is(err, update.ErrNoRelease)
if err == nil && m.Build > version.Build {
	a := update.Pick(m, update.Platform(runtime.GOOS), update.Arch(runtime.GOARCH), "tar.gz") // 4
	path, err := update.Download(ctx, nil, *a, pub, dir)                                      // 5: checked, or nothing left
}
```

The dist repository is private, so a module that imports it needs
`GOPRIVATE=git.thenets.org` and git over SSH to it, here and on the CI
runner. Switchboard does not import it: step 7 uses a copy,
`internal/distupdate` ("Step 7", "dist's code").

**The tarball.** No top-level folder; it unpacks as is into
`~/.local/share/switchboard/versions/<version>/`, the layout `switchboard
install` makes (step 2a, "The binary"):

```
compat.json
bin/switchboard
share/switchboard/sb-node/{linux,darwin,windows}-{amd64,arm64}/sb-node[.exe]
share/switchboard/sb-node/VERSION
share/switchboard/sb-node/SHA256SUMS
```

Owner and group are 0, modes 0755/0644, no extended attributes. An updater
still extracts defensively: regular files and directories only, no
absolute paths, no `..`.

**compat.json**, format 1 (`tools/release-compat`, from the same source
and stamp as the binaries; fields are only ever added):

```json
{
  "format": 1,
  "version": "0.1.0",
  "build": 155,
  "commit": "<40 hex>",
  "api": 1,
  "node_proto": 1,
  "min_node_proto": 0,
  "relay_proto": 1,
  "schema": 1,
  "min_app_build": 0,
  "min_from_version": "0.0.0",
  "min_from_build": 0
}
```

| Field | From | The updater |
|---|---|---|
| `version`, `build`, `commit` | the stamp | must equal the manifest's `version`, `build`, `commit`, else refuse the tarball |
| `api` | `version.API` | a different `api` than the running one means the iPhone app may break: say so on the update card |
| `node_proto`, `min_node_proto` | `version.NodeProto`, `MinNodeProto` | the new server drives sb-node daemons from `min_node_proto` to `node_proto` |
| `relay_proto` | `version.RelayProto` | the agent images' relay label must say this; a change means rebuilding them (`make agent-images`) |
| `schema` | `server.RegistrySchema` | a higher schema migrates the state on first start: take the step 1 snapshot (`backup.Snapshot`) first, and on rollback restore it only when the schema moved |
| `min_app_build` | `version.MinAppBuild` | the oldest iPhone app build (CFBundleVersion) it works with; 0: any. Hold the update while the app is older |
| `min_from_build` (`min_from_version` for people) | `version.MinFromBuild`, `MinFromVersion` | the oldest installed build that may update straight to it; 0: any. Refuse when the running build is lower |

`compat.json` is inside every tarball and is covered by the tarball's
signature; there is no separate copy on the site. The updater downloads and
checks the tarball (step 5 above), unpacks it into a fresh folder, then
reads `compat.json` before it swaps anything.

### Tests

dist's tests cover the site side: a server-shaped app (four `tar.gz`,
unlisted, no appcast) published beside a listed app leaves `index.json`
and `index.html` byte-identical, and `pkg/update` refuses a tampered
manifest, a tampered file, another key, a missing signature, another
app's manifest and schema 2.

## Step 7: the self-updater

`internal/update`, `cmd/switchboard/update.go`, the routes in
`internal/server/update.go`, and the update card on the iPhone's access
page (`ios/Sources/UpdateCard.swift`). The server checks the feed of step 6
and **tells** the app an update exists. It applies one only when Luiz taps
Update (or runs `switchboard update apply`). Builds decide what is newer,
never version strings.

### Owner decisions

- **Policy notify** is the default: check, download, verify and stage, then
  wait for the owner. `auto` exists (it applies what notify would offer,
  but never one that needs a newer app) and is off; `off` checks only on
  demand.
- **Only the owner applies.** `POST /update/apply` is owner-only (the
  `owner` right), and `update.Updater.Apply` checks again that the caller
  is an owner's paired device (role owner and a device id): the main
  session's token, an agent's token, and the token-less test caller are
  refused. The action requests of the main session (`actions.go`) have no
  update kind, so no request card, no `approve --request` and no spoken
  "allow" (`voiceApproval`, which only answers those requests) reaches it.
  `internal/server/update_test.go` checks the route rights, that no kind
  spelled like an update can be filed, that "allow" with a request pending
  applies nothing, and, by parsing the package, that the one call of
  `Updater.Apply` is the route's. The main session may read `GET /update`
  (to say an update exists), without the confirm token.
- **A confirm token.** The owner's `GET /update` carries `confirm`, made per
  offered build; apply must send it back, so a card shown for one build can
  never apply another.

### dist's code

The checking code is dist's `pkg/update` (with the part of `pkg/manifest`
it uses), **copied** into `internal/distupdate` from dist commit `27df771`
(`27df7718fef44551e5534e24dc60dcc669ae181d`), not imported: dist is a
private module, and the CI runner has no credentials for it. Vendoring
(`go mod vendor`) would also have worked, but it puts every dependency in
`vendor/` and still needs dist in `go.mod` and `go.sum`, which every
`go get` then has to fetch. The copy is 2 files, standard library only.
`internal/distupdate/update_test.go` is dist's own test, adapted;
`pin_test.go` pins its behaviour with a fixed throwaway key (a manifest
and a file whose ed25519 signatures are constants; every flipped byte
refused; a file changed, the wrong arch) and checks it imports nothing
outside the standard library. To take a newer dist, copy the two files
again, keep the package line, and run the tests.

### Configuration

`~/.config/switchboard/update.json`, every field optional, read at start:

```json
{"policy": "notify", "source": "github", "repo": "<owner>/<name>", "interval": "6h", "selftest_serve": true}
{"policy": "notify", "source": "dist", "feed": "https://dist.thenets.org", "channel": "beta"}
```

The default source is `dist` at `https://dist.thenets.org` on the `stable`
channel. Set `feed` for a dist mirror or `channel` for `beta`. Explicit GitHub
sources, repositories and mirrors remain supported. GitHub reads its latest
release and supports the `stable` channel. The policy is `notify` by default,
with options `auto` and
`off`; `interval` at least `10m`. `auto` waits while a session is at work. Both
feeds use the compiled-in `update.ReleaseKey`. Configuration cannot override it.

### Checking

First 2 minutes after start, then every 6 h, and on demand (`POST
/update/check`, "Check now", `switchboard update check`):

1. Fetch `<feed>/switchboard/<channel>/manifest.json` and its `.sig`;
   verify the signature over the exact bytes before parsing (a bad one is
   retried once after 5 s). **A 404 is "no release yet"**: `no_release`
   true, no error, logged once at info and then at debug only.
2. `build` not above the running build: up to date.
3. Pick this OS/arch's `tar.gz`; none: blocked ("0.2.0 has no build for
   macos/arm64").
4. Download into `versions/.download-*` and check size, sha256 and its own
   signature (nothing is kept on a mismatch); unpack defensively (regular
   files and folders only, no absolute path, no `..`, modes 0755/0644, at
   most 1 GiB) into `versions/.staging-*`; its `compat.json` must name the
   manifest's version, build and commit; then rename it to
   `versions/<version>/`. A folder of the same version that is not this
   build (a dev install) is moved to `<version>.replaced-<time>`, unless it
   is the running one. A build staged before is reused.
5. Check `compat.json` against the running server (`update.Evaluate`).
   Blocked, with the reason on the card:
   - `min_from_build` above the running build ("0.3.0 needs build 160
     (0.1.5) or newer to update from, and this server is build 155 (…):
     install an intermediate release first");
   - `schema` below the running schema (it could not read the state);
   - the running sb-node protocol outside the new build's
     `min_node_proto`..`node_proto` (the remote machines' daemons);
   - `format` other than 1.

   Warnings, shown but not blocking: a higher `schema` (a migration: the
   snapshot is taken first), a different `api` (the app may need an
   update), a different `relay_proto` (`make agent-images`), and
   `min_app_build`. A release whose `min_app_build` is above the app's
   build is held: apply refuses it, and the card says "Update the app
   first".

Each step goes to the server log (slog, `part=update`) and the diag
timeline (`update.check`, `update.download`, `update.staged`,
`update.blocked`, `update.apply.*`, `update.recover`, `update.healthy`).

### Applying

`POST /update/apply {"confirm", "app_build", "restart_anyway"}` first
refuses with 409 `sessions_busy` and the list while sessions are starting,
busy or waiting, unless `restart_anyway` (TN-493: the app's "Restart
anyway", the CLI's second question or `--restart-anyway`). Then it checks the caller, the token,
that nothing blocks it, the app's build, and that this server can restart
itself: started by launchd as `org.thenets.switchboard` (`XPC_SERVICE_NAME`)
or by systemd (`INVOCATION_ID`), and running from the `current` symlink.
It answers 202 and goes on in the background (`apply.state` in the
status):

1. **selftest**: `<staged>/bin/switchboard version --json` must name the
   release's version, build, commit and schema. Then (unless
   `"selftest_serve": false`) a short `serve` of the staged binary on a
   free `127.0.0.1` port, over a **copy of `registry.json` only** (no
   `auth.json`, no `machines.json`, no TLS key: a new one is made in the
   scratch folder), `--no-sandbox` (Docker untouched), its own tmux socket
   (`sb-selftest-<random>`, killed after), no agents, and
   `XDG_CONFIG_HOME`/`XDG_STATE_HOME`/`XDG_DATA_HOME` in a temporary
   folder (no API key, no `client.json`). Its `/health` must answer as the
   new build with `serving`, `registry`, `state_files` and `tick` green
   within 30 s; then SIGTERM and the folder is removed. This proves it
   starts here and reads (and migrates) the real registry. A failure
   changes nothing: the card says "Update failed: the new build failed its
   selftest, so nothing was changed: …".
2. **backup**: `backup.Snapshot(state, <running version>)` →
   `<state>/backups/pre-<version>/` (step 2b).
3. The journal `<state>/update/apply.json` is written (`prepared`: from
   and to, both folders, the snapshot, this pid).
4. **swapping**: `current` → `versions/<new>` atomically (a new symlink
   renamed over it); the journal says `swapped`.
5. The **guard** is started: `versions/<old>/bin/switchboard update-guard`,
   detached (`setsid`; its output in `<state>/update/guard.log`). It is
   the old build, so the rollback never depends on the new one working.
6. **restarting**: after a second (so the 202 and a last poll get out)
   serve stops gracefully, as on SIGTERM, and exits 0. launchd's
   `KeepAlive` (or the watchdog, within 10 s) starts `current`, the new
   build. The guard also `launchctl kickstart`s it (a demand) once the old
   one is gone, and every 10 s while it waits.

Past the swap, a failure to write the journal or start the guard swaps
back at once and says so; the old server keeps running.

### Commit or roll back

- The new build, starting (`update.Recover`, the first thing serve does,
  before any state is read), finds the journal `swapped` and that it is
  the `to` build: it writes its pid to `<state>/update/serve.pid`, starts a
  guard from the old binary if none is alive, and, once listening, asks
  its own `GET /health` every second. When every check but `docker` is
  green (Docker is the VM's, Colima may still be starting) and the build
  is its own, it writes the **healthy marker**
  `<state>/update/healthy-<build>`. A failing answer is kept in
  `health.txt` for the reason.
- The guard waits up to **60 s** (from the start it asks for) for the
  marker. Seen: `last.json` says `done`, the journal is removed.
- Not seen: it claims `rollback-<build>` (a marker written in the same
  instant wins over it), writes the journal `rollback` with the reason
  ("0.2.0 (build 170) was not healthy within 1m0s: tick: …", or "it never
  started"), swaps `current` back, stops the new server (SIGTERM, SIGKILL
  after 20 s) and kickstarts the service. The old build starts, finds the
  journal `rollback`, **restores the snapshot only if a state file's
  schema moved** (otherwise the newer files are kept, as step 1 says), and
  writes `last.json` `rolled_back` with the reason. The card says "Rolled
  back to 0.1.0: …".

**A crash anywhere** is finished on the next start, by whichever build
starts:

| Journal | Who starts | What happens |
|---|---|---|
| `prepared`, `current` still old | old | `failed`, "interrupted before the switch; nothing changed" |
| `prepared`, `current` swapped | new | taken as `swapped` (below) |
| `swapped` | new | pid written; a guard started from the old binary if none lives (a crash before the guard, or a reboot) |
| `swapped`, `current` back on old | old | the rollback is finished |
| `rollback` | old | snapshot restored if the schema moved; `rolled_back` |
| `rollback`, `current` still new | new | swaps back and exits 1; launchd starts the old one |

If no guard can be started at all (the old folder is gone), the new build
commits itself once healthy, and says so.

### Routes and CLI

`GET /update` (owner, main; the token only for the owner), `POST
/update/check` (owner), `POST /update/apply` (owner) — docs/contract.md,
"Updates". CLI:

```sh
switchboard update              # status: current, available, blocked, staged, last apply
switchboard update check        # ask the feed now
switchboard update apply        # asks y/N; --yes; --app-build N when the release needs one
```

### The iPhone card

On the access page, section "Server": "Server 0.1.0 (build 155)", the
last check ("No release yet", "Check failed: …"), "Update available:
0.2.0 (build 170)" with the blocked reason and the warnings, an Update
button (only with a confirm token, not blocked, app new enough) behind a
confirmation, then progress, "Updated to 0.2.0", "Rolled back to 0.1.0:
<reason>" or "Update failed: <reason>"; "Check now". It polls every 2 s
through the restart (connection errors are expected then), for up to 3
minutes. Separately, "Update the app" when the server's own
`min_app_build` is above the app's build. The card hides when the server
has no `/update` (an older server). Tests: `ios/Tests/UpdateCardTests.swift`
(22: decoding, every state, the model's polling).

### Tests

`go test ./internal/update ./internal/distupdate`, on temp folders only, a
local feed (`httptest`) signed with a throwaway key, and fakes for launchd
and processes (`System`) and the clock:

- `TestNoReleaseIsNotAnError` (404, three checks, no error),
  `TestStagesANewerBuild` (staged, executable, no leftovers, current
  untouched, the token stable, an older build with a "newer" version not
  offered), `TestSignatureFailure`, `TestHashMismatch` (nothing staged,
  nothing left), `TestWrongArch`, `TestCompatMismatchRefused` (a signed
  tarball whose compat.json lies), `TestCompatBlocks` (each rule, and a
  blocked update has no token and can't be applied),
  `TestUnsafeTarballRefused`;
- `TestOnlyTheOwnerApplies` (main, agent, an owner without a device;
  a bad token; not run by the service), `TestAppTooOld`,
  `TestSelftestFailureDoesNotSwap`, `TestSuccessfulApply` (snapshot,
  swap, the guard is the old binary, exit; the new build's Recover and
  healthy marker; the guard commits), `TestFailedHealthRollsBack` (the
  guard rolls back, stops the new server, the old build restores the
  snapshot because the schema moved), `TestRollbackKeepsStateWhenSchemaDidNotMove`,
  `TestCrashMidApplyRecovers` (three crash points),
  `TestGuardSpawnFailureUndoesTheSwap`;
- `TestNotifyNeverAppliesByItself` (30 days of checks on the fake clock:
  offered, never applied), `TestAutoPolicyApplies`, `TestConfig`,
  `TestHealthRule`;
- `TestRealSelftest` runs the real selftest on a real build when
  `SB_SELFTEST_DIR` names a folder with `bin/switchboard` (skipped in CI;
  passed on this Mac with `make build`'s binary, on a scratch state).
- `internal/server/update_test.go`: `TestUpdateRoutesOwnerOnly`,
  `TestMainSessionCannotRequestAnUpdate`, `TestOnlyTheRouteAppliesAnUpdate`.

### Known gaps

- `update.json` is read at start: after changing it, restart the server.
- The selftest's serve sees no remote machines and no Docker; those are
  checked by the new build's `/health` only (docker not at all).
- Old version folders and `backups/pre-*` snapshots are kept, never
  pruned: remove old ones by hand once no session started under them
  lives.
- A new build that crashes before `Recover` while no guard runs (the guard
  died, e.g. a reboot in the 60 s) stays crashing: `switchboard doctor`
  and the crash log show it; swap back by hand (below).
- The card refreshes when the access page opens; there is no push.

### Rollout

The updater lives in the server, so the first step is to install a server
that has it. Nothing on dist.thenets.org is needed until step 4.

1. Install this build as the service (from a clean checkout of main; the
   server restarts, sessions keep running):

   ```sh
   cd ~/projects/switchboard && git pull && make ci
   bin/switchboard install --lan --dry-run      # read it
   bin/switchboard install --lan
   bin/switchboard update                       # "no release on this channel yet" until one is published
   ```

2. Optional, to try releases on beta first:
   `echo '{"source":"dist","channel":"beta"}' > ~/.config/switchboard/update.json`, then
   `launchctl kickstart -k gui/$(id -u)/org.thenets.switchboard`.
3. Install the iPhone app with the card (`make ios-install`); open the
   access page: "Server … (build N)", "No release yet".
4. Publish a release from a later commit on `main` as in step 6. Its build
   must be higher than the installed one. Wait for dist to sync the assets.
5. On the iPhone: Check now → "Update available: 0.1.0 (build N)" → Update
   → confirm. Or `switchboard update check && switchboard update apply`.
   Watch it with `switchboard logs -f` and
   `tail -f ~/.local/state/switchboard/update/guard.log`. Within about a
   minute the card says "Updated to 0.1.0"; `switchboard version` (of
   `~/.local/share/switchboard/current/bin/switchboard`) and `switchboard
   health` agree.
6. Promote to stable when happy (`dist promote … --channel stable`), and
   switch `update.json` back (or delete it).

By hand, if ever needed (server stopped first:
`launchctl bootout gui/$(id -u)/org.thenets.switchboard`):
`ln -sfh versions/<old> ~/.local/share/switchboard/current` (macOS's
`-h`: replace the link, don't follow it),
`switchboard restore` or the `pre-<version>` snapshot if the schema moved,
then `switchboard install --lan` again.
