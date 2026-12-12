# Isolating Switchboard from the Mac: plan

Status: plan only, nothing built. Written 2026-12-12.

## 0. The goal and the decision

Luiz could start a worker from the iPhone with all of `~/projects` mounted
read-write, and the folder rule also allowed `~/Documents`, `~/Desktop` and so
on. His words: "This is dangerous. I can accidentally delete my own files… I
would like to have a way to block the access to my real files."

He then chose the shape of the fix (spoken, "sub containers" = per-session
containers):

> "the main goal of this is to have a more powerful set of agents able to use
> whatever the server can use. So maybe you can already drop the sub
> containers. It's not really necessary. So if you're running the server
> itself inside the container, that's all I need."

So the design in this document is:

- **One container runs the server.** It lives in a **dedicated Colima VM**
  (a second profile), not in the VM the rest of his Docker work uses.
- **Every session runs inside that same container**, as a process in the
  server's tmux, with the server's tools, network and harnesses: opencode,
  Claude Code, Pi and the main session.
- **That container, and the VM under it, is the only wall** between the agents
  and his Mac. The VM sees only the folders it is given; nothing else of his
  home exists for it.

The per-session containers and a bare VM are kept in section 7 as
alternatives considered, with their honest trade-offs.

How to read the claims: **[V]** means verified on 2026-12-12, with the command
in brackets; **[A]** means assumed, not tested. Commands were read-only.

---

## 1. What is exposed today

Already done (commit `8196140`, "Workers get one project folder under
~/projects"): a worker's folder must be strictly inside `~/projects`, never
`~/projects` itself; no hidden folder except a channel's clone under
`~/projects/.switchboard-channels`; symlinks are resolved
(`internal/host/sandbox.go`, `CheckProjectDir`); host agents are off unless
`--allow-host-agents`.

What remains:

1. **The server runs as Luiz on the Mac, with all his rights.** [V] (`ps -axo
   pid,user,command`: `luiz … ./bin/switchboard serve --lan`.) Anything that
   gets the server to run a command runs it as him, outside any sandbox.
2. **The server runs git inside agent-written clones, on the Mac.**
   `cloneRemovable` runs `git status` and `git rev-parse` in the channel's
   clone (`internal/server/gitrepo.go`, used by `DeleteChannel`). The clone's
   `.git` is inside the worker's mount, so a worker can write
   `.git/config`. **This is a working path from a container to code execution
   on the Mac.** [V] (in the scratchpad: a clone with `core.fsmonitor =
   "touch PWNED"`, then `git -C clone status` created the file; git 2.54.0.)
   A clean filter (`filter.x.clean` + `.gitattributes`) is a second route for
   `git status` [A]. By contrast `git -C repo fetch <clone> <branch>` followed
   by `git merge`, which is what `mergeChannel` does, did **not** run the
   clone's `core.fsmonitor` or `core.hooksPath` [V] (same scratchpad test).
3. **A worker on a real working copy can plant code that Luiz runs later.**
   `switchboard start opencode --dir ~/projects/foo` mounts the real repo
   read-write, `.git` included [V] (`ps`: a live worker has `-v
   /Users/luiz/projects/switchboard-demo:/work`). The worker can write
   `.git/config` (fsmonitor, hooks path), `.envrc`, a `Makefile`, VS Code
   tasks; the next `git status` or `make` Luiz runs on the Mac executes it,
   by the same mechanism as point 2. `mergeChannel` itself also runs `git
   status` in the real repo, which is safe only while the real repo's config
   is untouched.
4. **`~/projects` holds more than code.** It includes `skills` (symlinked
   into `~/.claude/skills`, so Claude Code on the Mac loads what is there)
   [V] (`ls -la ~/.claude/skills`: `commit -> /Users/luiz/projects/skills/…`),
   and `infra`, `personal`, `cv`, `career`, `atreonova-infra`, `dist`,
   `switchboard` itself [V] (`ls ~/projects`). A worker on any of these can
   delete or change it; a worker on `skills` or `switchboard` can change what
   runs on the Mac next.
5. **Colima shares the whole home folder into the VM, read-write.** [V]
   (`colima ssh -- mount`: `lima-… on /Users/luiz type virtiofs (rw)`;
   `colima.yaml`: `mounts: []`, which means "home"; `colima ssh -- ls -ldn
   /Users/luiz/.ssh` works.) A container escape, or a bad `-v` from the
   server, reaches `~/.ssh`, `~/.config`, `~/Documents`, everything.
6. **That VM is shared with other projects.** [V] (`docker network ls`:
   `atreonova…`, `dedforge-dev_default`, `nc-one-dev_default` beside
   `switchboard` and `switchboard-control`.) Narrowing its mounts may break
   them [A]; a breakout from a Switchboard worker lands next to them.
7. **The main session's container mounts state and the API key.**
   `mainSpec` mounts `<state>/sessions/<id>/secrets` (its `main`-role token,
   URL and pin) and `~/.config/switchboard/anthropic-api-key`, both
   read-only (`internal/server/server.go`). Every worker gets
   `<state>/sessions/<id>/outbox` read-write. All of these live under
   `~/.local/state/switchboard` and `~/.config/switchboard`, beside
   `auth.json`, `tls-key.pem` and the Mac CLI's owner token in `client.json`
   [V] (`ls ~/.config/switchboard ~/.local/state/switchboard`). Through the
   home-wide VM mount, the VM can read all of them.
8. **tmux and git run on the host.** The terminal holder is `tmux -L
   switchboard` on the Mac, running `docker run …` in each pane, and
   `pipe-pane 'cat >> terminal.log'` [V] (`ps`). Channel clones (`git clone
   --local`) and merges run on the Mac (`gitrepo.go`).
9. **Claude Code can run on the Mac** with `--allow-host-agents`
   (`agents/claude.toml` has no `[container]`). The live server runs without
   it [V] (`ps`: `serve --lan`), but a test server does run with it right now
   [V] (`ps`: `serve --addr 127.0.0.1:7417 … --no-sandbox … --allow-host-agents`,
   loopback, scratchpad state).
10. **The server listens on every private address** with `--lan`: loopback,
    the LAN, the VM bridge and Tailscale [V] (`lsof -iTCP:7317`:
    `127.0.0.1`, `192.168.50.16`, `192.168.64.1`, `100.80.0.7`). Anyone on
    the Wi-Fi can reach the TLS port (they still need a token).
    *Since production step 5 (docs/production.md): `--lan` listens on
    loopback, the LAN and the tailnet only, never the VM bridge
    (192.168.64.1) or a public address, follows the interfaces as they
    change, and answers 403 to a client outside those ranges. The
    containers are unaffected: they arrive on loopback through Lima's
    host agent.*

---

## 2. The new design

```
 iPhone (tailnet) ──TLS, pinned──▶ tailnet node "switchboard"
                                        │ (tailscaled, userspace networking,
                                        │  inside the server container)
 Mac: switchboard CLI ──TLS──▶ 127.0.0.1:7317 (Colima port forward)
                                        │
   ┌──────────── Colima profile "switchboard" (its own VM) ───────────────┐
   │  sees ONLY: ~/projects (ro)  ~/sb-work (rw)  ~/sb-inbox (ro)        │
   │                                                                      │
   │  ┌──────────── container "sb-server" (image switchboard-server) ─┐  │
   │  │ switchboard serve (user sb)    state volume /state (sb, 0700) │  │
   │  │ tmux -L switchboard                                            │  │
   │  │   ├─ main.mjs        (user sbmain)                             │  │
   │  │   ├─ opencode / claude / pi workers  (user agent)              │  │
   │  │   └─ …                                                         │  │
   │  │ git (clones, merges) run here, never on the Mac               │  │
   │  └────────────────────────────────────────────────────────────────┘  │
   │  VM firewall: the container may reach the internet, not the LAN or  │
   │  the Mac                                                             │
   └──────────────────────────────────────────────────────────────────────┘
```

### 2.1 The VM: a second Colima profile

- `colima start --profile switchboard --cpu 4 --memory 8 --disk 60
  --vm-type vz --mount-type virtiofs`, with an explicit `mounts:` list in
  `~/.colima/switchboard/colima.yaml`. A non-empty list replaces the home
  share [A] (Colima/Lima documented behaviour; the default profile's empty
  list giving `/Users/luiz` is [V] above).
- The default profile stays as it is for atreonova, dedforge and the rest.
  Once Switchboard has left it, it no longer needs to host Switchboard's
  networks, firewall or images; narrowing its home share is a separate,
  optional job for those projects.
- Its own Docker daemon and socket (`~/.colima/switchboard/docker.sock`,
  docker context `colima-switchboard`) [A]. The server container never gets
  that socket.
- A Colima `provision:` script (runs at every VM boot) installs the egress
  firewall (2.6), so rules no longer need re-applying before each session.

### 2.2 Mounts: exactly what the VM and the container see

Three folders, nothing else from the home folder:

| Mac folder | In the VM | In the container | Why |
|---|---|---|---|
| `~/projects` | read-only (`writable: false`) | `/Users/luiz/projects`, `:ro` | agents can read every project, change none |
| `~/sb-work` (new) | read-write | `/Users/luiz/sb-work` | all writing: clones and scratch projects |
| `~/sb-inbox` (new) | read-only | `/Users/luiz/sb-inbox`, `:ro` | AirDrop files in (2.8) |

- Paths inside the container are the Mac paths, so the registry's absolute
  paths, the main session's prompts (`SWITCHBOARD_MAC_HOME`) and what Luiz
  types on the iPhone all mean the same thing on both sides.
- A Lima mount with `writable: false` is read-only for the whole VM, so even
  a root escape inside the VM cannot write `~/projects` [A].
- **Phase 2 (below) starts with `~/projects` read-write**, the same exposure
  workers have today minus the rest of the home, so that merging keeps
  working while the move is tested. Phase 4 makes it read-only.

**Agents never write Luiz's real working copies (from phase 4).** Every
worker gets a clone in `~/sb-work`:

- a git repo: `git clone --no-hardlinks ~/projects/foo ~/sb-work/foo-<name>`
  on branch `sb/<name>`, made by the server inside the container (hardlinks
  cannot cross the read-only mount, so `--local` falls back to a copy [A]);
- a folder without git: a copy (`cp -a`) in `~/sb-work`, which Luiz copies
  back himself;
- a new project: created directly in `~/sb-work`, moved to `~/projects` by
  Luiz when it is worth keeping.

Channels already work this way for git repos; this extends it to every
worker and moves `.switchboard-channels` into `~/sb-work`.

**Landing work in the real repo.** With `~/projects` read-only the server
cannot merge. Two ways, both offered:

- `switchboard channel land CHANNEL` on the Mac: the CLI runs `git -C
  ~/projects/foo fetch ~/sb-work/foo-<name> sb/<name>` and `git merge
  FETCH_HEAD`, refusing a dirty tree, aborting a conflict. It only ever runs
  git in the real repo, never in the clone (fetching from a tampered clone
  did not run its config [V], see section 1 point 2). It adds `-c
  core.fsmonitor=false -c core.hooksPath=/dev/null` anyway.
- **Per-project write opt-in** for repos he wants merged from the phone: a
  list in `~/.config/switchboard/writable.txt` on the Mac (outside every
  mount, so no agent can edit it); the launcher adds one extra `-v
  ~/projects/foo:/Users/luiz/projects/foo` read-write bind per entry, and the
  VM mount of `~/projects` becomes writable with the container mount still
  `:ro` by default. A change needs a container restart. `skills`,
  `switchboard` and `dist` are refused in that list.

The phone's Merge button: merges when the repo is opted in; otherwise it
shows "Land on the Mac: `switchboard channel land docs`" and the channel
stays done.

### 2.3 The base image `switchboard-server`

`containers/server/Dockerfile`, on `node:22-bookworm-slim` like the two images
today:

- tools: `tmux`, `git`, `ca-certificates`, `curl`, `ripgrep`, `python3`,
  `openssh-client` (for pushes, with a key he chooses to give, see 2.7),
  `tini` as PID 1;
- the server: `switchboard` built with `GOOS=linux GOARCH=arm64
  CGO_ENABLED=0` (the Makefile already does this for `containers/main`) at
  `/usr/local/bin/switchboard`;
- harnesses, pinned to the versions `docs/native-sessions.md` verified:
  opencode `@opencode/cli@2.5.1` with `containers/opencode/opencode.json`;
  Claude Code 2.1.346; Pi 0.82.1 (npm package name [A]);
- the main session: `containers/main/main.mjs` and
  `@anthropic-ai/claude-agent-sdk@0.3.341` under `/app`;
- `tailscale` and `tailscaled` static binaries (2.5);
- users: `sb` (server), `sbmain` (main session), `agent` (workers), see 2.7;
- an entrypoint that starts tailscaled, then `switchboard serve` as `sb`.

Size: about 1.5 to 2 GB [A]. `make server-image` builds it in the
`colima-switchboard` context.

### 2.4 Sessions inside the container

- Every session is a tmux pane in the container's tmux, running the agent's
  command directly: the path `--allow-host-agents` takes today, except "host"
  is now the container. A key file's `[container] image` is ignored in this
  mode; `{switchboard}` becomes `/usr/local/bin/switchboard`.
- The agent replies with `switchboard speak`. Inside the container it can
  reach the server on loopback, so the host-agent path works unchanged: a
  per-session token that may only speak for its own session (`AgentEnv`).
  The outbox file path stays as a fallback; the native-session relay
  (`docs/native-sessions.md` 3.1) writes `raw.jsonl`/`in.jsonl` in the
  session folder the same way, with no `docker run` around it.
- The folder rule (`CheckProjectDir`) stays, with new roots: a worker's
  folder must be strictly inside `~/sb-work` (or an opted-in writable
  project), never the root, no hidden folders, symlinks resolved. Reading
  any other project needs no folder rule: it is mounted read-only.
- Memory: one container limit (`--memory 7g` in an 8 GiB VM) instead of
  1 GiB per worker; `CheckRoom` reads the container's cgroup
  (`/sys/fs/cgroup/memory.max` and `memory.current`) instead of the VM's
  `/proc/meminfo`. The server gets `oom_score_adj -500` so the kernel kills
  an agent first.

### 2.5 How the iPhone reaches it: Tailscale

The Mac is on a Headscale tailnet: `mymac` 100.80.0.7, `iphone`
100.80.0.6, plus `exitnode` as the Mac's active exit node [V] (`/Applications/
Tailscale.app/Contents/MacOS/Tailscale status`). The `tailscale` CLI is not
on the PATH [V] (`which tailscale`).

**Chosen: Tailscale inside the container, as its own node `switchboard`.**

- `tailscaled --tun=userspace-networking --state=/state/tailscale/…`: no TUN
  device, no `NET_ADMIN`, no privileged container. Inbound tailnet TCP to the
  node is delivered to the container's own listeners [A]. Outbound traffic
  does not go into the tailnet unless a process uses tailscaled's SOCKS
  proxy, so agents cannot reach his other machines by accident.
- First login with a Headscale pre-auth key (`tailscale up
  --authkey=… --login-server=… --hostname=switchboard`), read once from a
  file and deleted; the node key then lives in the state volume.
- Headscale ACL: only `iphone` and `mymac` (and later devices he adds) may
  reach `switchboard:7317`.
- The server listens on `127.0.0.1:7317` (and the container's bridge
  address for the Mac, 2.9). It needs a new `--advertise URL` flag, so
  pairing links carry `https://100.64.0.X:7317` (or the MagicDNS name)
  instead of the addresses it listens on (`RemoteURLs` today comes from the
  listen list).
- **TLS and pairing do not change.** Clients trust the key pin, not a name
  or an address (README, "TLS, pinned"). Copying `tls-key.pem` into the
  state volume keeps the same pin; copying `auth.json` keeps every paired
  device's token. The iPhone needs the new URL once: re-pair, or edit the
  server address if the app allows it [A: unchecked].
- Cost: one more node, and tailscaled's memory (about 30 to 50 MiB [A]).
  Direct connections need UDP out to peers; the firewall allows UDP (2.6),
  otherwise it falls back to a DERP relay.

**Fallback: the Mac forwards one port on its tailnet address only.** Colima
forwards a published port to the Mac's `127.0.0.1` [A]; a small launchd job
(`socat TCP-LISTEN:7317,bind=100.80.0.7,fork TCP:127.0.0.1:7317`) exposes it
on the tailnet IP only. This keeps the iPhone's current URL
(`100.80.0.7:7317`), so no re-pair, which makes it the right choice **for the
cut-over day**. Downsides: a process on the Mac, a listener that fails while
the tailnet address is missing (at boot), and the Mac stays in the path.
Either way, the LAN address `192.168.50.16` is dropped: no more listening on
the Wi-Fi.

### 2.6 The network: what the container may reach

Today the firewall in `sandbox.go` drops private ranges per bridge (`sb0`,
`sbc0`). In the new design it moves to the VM's `provision:` script and
applies to the server container's bridge:

- allowed: the internet (model APIs, npm, GitHub), UDP anywhere (for
  tailscaled's direct paths), established return traffic;
- dropped: new TCP to `10/8`, `172.16/12`, `192.168/16`, `169.254/16` and
  `100.64/10` (the LAN, the Mac's Colima gateway, other Docker networks, the
  tailnet outside tailscaled);
- optional allow for single LAN hosts he wants agents to use, for example
  Forgejo at `192.168.50.2:22` (`git.thenets.org`, from his global
  instructions) if agents should push there.

The VM's traffic leaves through the Mac, which currently uses the exit node
`exitnode` [V] (`tailscale status`: "active; exit node"); agents' internet
traffic follows the Mac's routing [A].

### 2.7 Secrets, state and who can read them

The state moves into a Docker volume `sb-state` on the VM's disk, mounted at
`/state`: `registry.json`, `events.jsonl`, `auth.json`, `tls-key.pem`,
sessions' logs, tailscaled's state, and `secrets/anthropic-api-key`.

- **The API key** is put there once by `make server-secrets`, which pipes
  `~/.config/switchboard/anthropic-api-key` into `docker exec -i sb-server
  install -m 0400 -o sb /dev/stdin /state/secrets/anthropic-api-key`. No
  mount of `~/.config` at all. Rotation: run it again.
- **Backups**: `colima delete --profile switchboard` destroys the volume.
  `make server-backup` tars it to `~/sb-backups/` on the Mac.

**Without per-session containers, what can a confused or hostile agent reach
inside the container?** If everything runs as one user: every mounted
writable folder (all of `~/sb-work`, so every other worker's clone), the
server's state, `auth.json` (hashes only), `tls-key.pem` (it could
impersonate the server to a client that already trusts the pin), the API
key, the tailscaled node key, other sessions' processes (it can kill them
or the server), and their per-session speak tokens in `/proc/*/environ`.

Three levels, cheapest first; the plan takes the second:

1. **Accept it.** He chose power. The wall is still the container: none of
   this reaches the Mac's other files, his keychain, his SSH keys or his
   real repos (read-only from phase 4). A key leak costs a rotation.
2. **Separate Unix users inside the container (recommended, phase 3).**
   - `sb` runs the server and tailscaled; owns `/state` (0700) and the API
     key (0400).
   - `agent` runs workers; owns `~/sb-work`. It cannot read `/state`, cannot
     signal `sb`'s processes (different uid) and holds no token but its own.
   - `sbmain` runs `main.mjs`; reads its own `client.json` and a copy of the
     API key the server writes for it (0400, `sbmain`) at start.
   - How: tmux runs as `sb`; each pane starts the agent through `setpriv
     --reuid agent --regid agent --clear-groups --inh-caps=-all`. That needs
     `CAP_SETUID`/`CAP_SETGID` in the container (`--cap-drop ALL --cap-add
     SETUID --cap-add SETGID`). Only the server's process tree uses them;
     `setpriv --inh-caps=-all --bounding-set=-all --no-new-privs` starts each
     agent with none and no way to regain them [A: to test].
   - What it does not stop: agents share the kernel, the network namespace
     and `/tmp` (give each its own `TMPDIR`); they can still call the API on
     loopback, but without a token.
   - Agents get no `sudo`. A tool they need goes into the image.
3. **Keep the key out of the container entirely**: the Haiku features
   (titles, voice cleanup) and the main session call the API through a
   small proxy outside the agents' reach that injects the key. With level 2
   the key already sits outside the agents' reach, so this adds little.

Claude Code and Pi inside the container need their own credentials (a
`claude setup-token` OAuth token or an API key; Pi's login) [A]. Those are
readable by `agent`, by necessity: the harness has to use them. Give them
spend limits, not the Mac's own login.

### 2.8 The AirDrop inbox

Today a launchd agent (`org.thenets.airdrop-inbox`, `tools/airdrop-inbox`)
moves AirDropped files from `~/Downloads` to `switchboard/inbox/` [V]
(`launchctl print gui/501/org.thenets.airdrop-inbox`: program
`…/bin/airdrop-inbox`, state "not running", which is normal between
triggers [A]).

New: the same Mac-side agent, with `@TO@` set to `~/sb-inbox`, mounted
read-only into the container. It stays on the Mac because it needs the
Downloads permission; it is small and trusted, and only moves files in one
direction. An agent that needs to change a file copies it into its clone.

### 2.9 The Mac CLI

- `docker run -p 127.0.0.1:7317:7317` in the VM; Colima forwards it to the
  Mac's `127.0.0.1:7317` [A]. The server listens on the container's bridge
  address for this (a private address, which `CheckListenAddr` accepts).
- `serve` can no longer write the Mac's `client.json` (no mount, on
  purpose). Instead: `switchboard pair --name "this Mac (CLI)"` inside the
  container (`docker exec`) and `switchboard join LINK` on the Mac, once.
  The old "this Mac (CLI)" device migrates with `auth.json`, so even that
  is optional if `client.json` keeps the same pin and only its URL changes.
- `switchboard attach SESSION` today execs the `tmux` command the server
  returns, on the Mac. The server returns a configurable prefix instead:
  `docker --context colima-switchboard exec -it sb-server tmux -L
  switchboard attach -t <name>` (new `--attach-command` flag).
- `switchboard channel land` (2.2) is the one command that works on the
  Mac's files, and it only touches the real repo, never the clone.

### 2.10 What happens to each feature

| Feature | After the move |
|---|---|
| Workers (opencode) | processes in the container, free models as today; faster start (no `docker run` per session) [A] |
| Claude Code, Pi | run in the container like opencode, with their own credentials; `--allow-host-agents` is gone on the Mac |
| Native sessions (relay) | `sb-relay` runs in the pane directly; same files, no container hop |
| Main session | a process as `sbmain`; reaches the server on loopback, no control network |
| Voice | unchanged on the phone; Haiku cleanup runs in the server with the key from `/state` |
| Haiku titles | same |
| Channels | clones in `~/sb-work`; clone, status and delete run git in the container; merge in the container for opted-in repos, `land` on the Mac otherwise |
| Schedules | unchanged |
| AirDrop inbox | `~/sb-inbox`, read-only |
| Pairing, devices, tokens | unchanged (state migrates); one URL change |
| `switchboard` on the Mac | over `127.0.0.1:7317`; `attach` via `docker exec` |
| Test servers (`--no-sandbox`) | run as a second container in the same VM, own volume and port |

### 2.11 What changes in the code

- **`internal/host/sandbox.go`**: the docker sandbox becomes optional, then
  goes. New run mode `serve --in-container`: `Sandbox` is nil, key files'
  `[container]` sections run locally, `CheckProjectDir` keeps its logic with
  `ProjectsRoot = ~/sb-work` plus the writable list, `CheckRoom` reads the
  cgroup. The iptables code (`firewallScript`, `Prepare`) and the two
  Docker networks move to the VM's provision script, then leave the Go code.
- **`internal/server/server.go`**: `launch` gains a "run as" user;
  `mainSpec` stops building mounts and writes the main session's
  `client.json` and key copy owned by `sbmain`; `AllowHost` is implied in
  container mode.
- **`internal/server/gitrepo.go`**: `cloneChannel` clones from the
  read-only mount with `--no-hardlinks`; all git calls get `-c
  core.fsmonitor=false -c core.hooksPath=/dev/null` (defence in depth: inside
  the container an attack only reaches the container, but the `sb` user
  must not run `agent`-written config either). Merge only for writable
  repos.
- **`cmd/switchboard/main.go`**: `--advertise URL`, `--attach-command`,
  `--in-container`, `channel land`; `ensureLocalCLI` skipped in container
  mode.
- **`containers/main/main.mjs`**: the key path from an env var; the worker
  prose ("sandboxed containers", `/work`) rewritten: workers now work in
  their clone's real path.
- **`containers/server/`** (new), **Makefile** targets `server-image`,
  `server-up`, `server-secrets`, `server-backup`, `server-down`.
- **Tests**: `CheckProjectDir` tables for the new roots; the git `-c` flags;
  a test that `cloneRemovable` on a clone with a planted `core.fsmonitor`
  runs nothing.

### 2.12 Sizing on his Mac

The Mac: Apple M5 Pro, 15 cores, 24 GiB [V] (`sysctl hw.memsize hw.ncpu
machdep.cpu.brand_string`). The default Colima VM already takes 2 CPUs and
6 GiB [V] (`colima list`), with about 4 GiB available inside it [V]
(`colima ssh -- free -m`) and five Switchboard containers running [V]
(`docker ps`).

- New VM: 4 CPUs, 8 GiB, 60 GiB disk. The server and tailscaled need well
  under 200 MiB [A]; the main session about 150 MiB [A]; an opencode worker
  about 250 MiB idle and 600 MiB at start (README); Claude Code about 300 to
  500 MiB [A]. 8 GiB fits the main session and 10 or so workers.
- When Switchboard leaves the default VM, that VM can shrink back (for
  example to 4 GiB) if the other projects fit; together the two VMs then
  hold about the same memory as today plus 4 to 6 GiB.
- VZ with virtiofs is the same file path speed as today [A]. Session starts
  get faster: no container start per session.

---

## 3. Phases

Each phase ends with everything working. The old setup stays runnable until
phase 5.

### Phase 0: quick hardening, no move (hours)

Section 6.

### Phase 1: the image and a side-by-side test server (1 to 2 days)

1. `containers/server/Dockerfile`, `--in-container`, `--advertise`,
   `--attach-command`, the git `-c` flags.
2. `colima start --profile switchboard` with the three mounts, `~/projects`
   **read-write** for now (2.2), and the provision firewall.
3. Run it beside the live server: its own volume, port 7417, tailnet node
   `switchboard-test`, a test pairing. The live server keeps serving the
   iPhone.
4. Check: an opencode worker, a Claude Code worker, the main session,
   voice cleanup, a channel with a clone and a merge, `attach`, a schedule.

### Phase 2: cut over (half a day)

1. Let running tasks finish; `switchboard stop` the sessions (their terminals
   are tmux panes on the Mac and cannot move).
2. Stop `bin/switchboard serve --lan` and the Mac's tmux socket
   (`tmux -L switchboard kill-server`).
3. **Copy** (not move) `~/.local/state/switchboard` into `sb-state`, keeping
   `auth.json` and `tls-key.pem`; `make server-secrets`.
4. Copy `~/projects/.switchboard-channels` into `~/sb-work/channels` and
   rewrite each channel's `dir` in the registry (a one-off script; channels
   whose clone has unmerged work are listed first).
5. Start `sb-server`. Use the Mac's tailnet forward (2.5 fallback) so the
   iPhone keeps `100.80.0.7:7317` and needs no re-pair. `switchboard join`
   for the Mac CLI, or keep `client.json` as is.
6. Old sessions in the registry find no terminal and show as exited (the
   restart rules in `docs/channels.md`).

After phase 2, the rest of the home folder is out of reach: the VM sees
only `~/projects`, `~/sb-work` and `~/sb-inbox`, and nothing runs on the Mac
but the CLI, the AirDrop mover and the port forward.

### Phase 3: Unix users and Tailscale in the container (1 to 2 days)

1. `sb`, `agent`, `sbmain` (2.7); `setpriv` per pane.
2. tailscaled in the container as node `switchboard`; Headscale ACL;
   re-pair the iPhone once (`switchboard pair`); remove the Mac forward.

### Phase 4: real projects read-only (2 to 3 days)

1. Every worker on a clone or copy in `~/sb-work`; `channel land`; the
   writable opt-in list.
2. Flip `~/projects` to `writable: false` in `colima.yaml` and `:ro` in the
   container (a VM restart: `colima restart --profile switchboard`).
3. The app's Merge button shows "land on the Mac" when the repo is not
   writable.

### Phase 5: clean up (half a day)

Remove the docker sandbox, the `switchboard-opencode` and `switchboard-main`
images, the `switchboard`/`switchboard-control` networks and the DOCKER-USER
rules from the default VM; drop `--allow-host-agents`; update README and
`docs/native-sessions.md` (the relay no longer wraps `docker run`).

### Rollback

- Phases 1 to 3: `docker --context colima-switchboard stop sb-server`,
  then `bin/switchboard serve --lan` on the Mac again. The Mac state was
  copied, not moved, so it is as it was at the cut-over (devices paired
  after it are missing; re-pair them). Channel clones copied to `~/sb-work`
  keep their branches; merge them by hand or point the registry back.
- Phase 4: flip the mount back to writable and restart the VM.
- `colima stop --profile switchboard` frees its memory; `colima delete
  --profile switchboard` only after a `make server-backup`.

---

## 4. Safety: what an agent can still touch

| | Today | After phase 2 | After phase 4 (with phase 3) |
|---|---|---|---|
| Rest of the home (`~/Documents`, `~/.ssh`, keychain) | via a VM escape, or a host agent | no | no |
| `~/projects` (all of it) | the worker's one folder rw; everything via a VM escape | **all of it rw** | read only; opted-in repos rw |
| Code execution on the Mac | yes, planted git config (section 1 points 2, 3) | via planted files Luiz later runs in `~/projects` | only through repos he opted in, or files he copies |
| Other sessions | no (one container each) | yes (same user) | their clones in `~/sb-work` only; not their processes |
| Server state, tokens, API key | main: its token and the key; workers: none | yes (same user) | no |
| The LAN, the Mac's ports | no | no | no |
| His other tailnet machines | no | no | no (userspace tailscaled) |
| Other projects' containers | via a VM escape | no (other VM) | no |

Phase 2 is a step down on two rows (other sessions, server secrets) and a
step up on all the others; phase 3 takes those two back. Phase 2 also makes
all of `~/projects` writable to every agent, the exact risk Luiz named;
phase 4 is what ends it, and it should follow soon after.

---

## 5. Effort and speed at a glance

| | Effort | Speed for him |
|---|---|---|
| Phase 0 | hours | no change |
| Phases 1 + 2 | 2 to 3 days | session start faster; one more VM in memory |
| Phase 3 | 1 to 2 days | no change |
| Phase 4 | 2 to 3 days | one extra step to land work he did not opt in |

---

## 6. Quick hardening now, without the move

In order of value:

1. **Stop running git inside clones on the Mac** (the verified code-execution
   path). In `cloneRemovable`, check "uncommitted changes" in a throw-away
   container (`docker run --rm --network none -v clone:/work:ro
   switchboard-opencode:2.5.1 git -C /work status --porcelain`), and run the
   rest from the real repo's side only (`fetch`, `cat-file`). Add `-c
   core.fsmonitor=false -c core.hooksPath=/dev/null` to every git call in
   `gitrepo.go`. A test with a planted fsmonitor.
2. **Every worker on a git repo works in a clone**, as channels do: `start
   --dir ~/projects/foo` clones to `.switchboard-channels/foo-<id>` instead
   of mounting the real working copy and its `.git`.
3. **Refuse sensitive projects as worker folders** unless confirmed by the
   owner (never the main role): `switchboard`, `skills` (loaded by Claude
   Code on the Mac), `dist`, and a list in the settings for the rest
   (`infra`, `personal`, `career`, `cv`…). Simplest form: a denylist in
   `CheckProjectDir`; "confirm" can come with phase 4.
4. **Stop listening on the Wi-Fi.** (Not taken: the owner kept the LAN;
   production step 5 drops the VM bridge and public addresses instead.)
   Replace `--lan` with `--addr
   127.0.0.1:7317 --addr 100.80.0.7:7317`: the iPhone uses the tailnet
   address; nothing listens on `192.168.50.16` or `192.168.64.1` (section 1
   point 10).
5. **Narrow what the Docker VM sees of the state.** Move the outboxes and
   the main session's secrets out of `~/.local/state/switchboard` into
   `~/.local/state/switchboard-mounts/`, and the API key into its own
   folder, so that a narrowed mount list (item 6) never includes
   `auth.json`, `tls-key.pem` or `~/.config/switchboard/client.json` (an
   owner token).
6. **Narrow the default Colima profile's mounts** (only if the other
   projects allow it, [A] that they live under `~/projects`): `~/projects`
   rw, `~/.local/state/switchboard-mounts` rw, the key's folder ro. What
   breaks without item 5: every outbox (replies stop), the main session's
   token and key, and any other project that bind-mounts a path outside
   `~/projects`. A `-v` of a path the VM does not see makes an empty folder
   in the VM instead of failing [A], so `Prepare` should check each mount
   source exists in the VM. Needs `colima restart`. If the other projects
   are not sure, skip this and let phase 2 do it with a VM of its own.
7. **Read-only where possible**: the main session's mounts already are; the
   outbox cannot be. Not much more to gain before phase 4.
8. **Keep host agents off.** The live server runs without
   `--allow-host-agents` [V]; stop the test server on port 7417 that runs
   with it when its test is done.
9. **Headscale ACL** so only his own devices reach port 7317 on `mymac`.

---

## 7. Alternatives considered

**(a) A dedicated VM, server and sessions directly in it, no container.**
Same wall as the chosen design (the VM's mount list), same Tailscale choice
(tailscaled in the VM with a real TUN is simpler there). What it loses: the
image as the one reproducible definition of the toolchain, and the easy
side-by-side test server and rollback (another container vs another VM).
What it gains: nothing to tune about container capabilities. The chosen
design is this one with a container on top; dropping the container later
is cheap.

**(b) Server in a container, each session in its own container.**

- *Server talks to the VM's Docker socket*: the socket is root in the VM. A
  bug in the server, or an agent that tricks it, gets root in the VM and
  every folder the VM mounts. It keeps today's isolation between sessions
  and from the secrets, at that cost.
- *Docker-in-docker*: needs `--privileged`, which is also root in the VM,
  and a second image store (slower starts, double disk).
- Either way, agents keep today's limits (1 GiB, no network to the LAN or
  the server, one folder), which is exactly what Luiz said he does not need:
  he wants agents that "use whatever the server can use". Dropped by him.

**(c) Keep the server on the Mac, narrow Colima's mounts.** Least effort,
but the server, tmux and git keep running as Luiz on the Mac (section 1
points 1, 2, 8), and any future host agent is back to full rights. It is
the quick hardening of section 6, not an end state.

---

## 8. Open questions for Luiz

- Which projects should the phone be able to merge into directly (the
  writable list)? Default: none.
- Should agents push to Forgejo (`git.thenets.org`) from the container? Then
  a deploy key goes into `agent`'s reach, and `192.168.50.2:22` is allowed.
- Claude Code in the container: an API key with a spend limit, or his
  subscription's `setup-token`?
- Does the iPhone app let him change the server address without re-pairing?
