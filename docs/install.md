# Install, update, uninstall

How to run the Switchboard server from a release (TN-493). To build it from
source instead, see the README ("Try it"); the release machinery itself is
docs/production.md, steps 6 and 7.

The server runs on **macOS** and **Linux**. Windows is not a server
platform: a Windows PC is meant to join a server as a worker machine over
SSH (docs/machines.md; Mac and Linux worker machines work today, Windows
ones are designed but not finished).

## 1. What it needs

| | macOS | Linux |
|---|---|---|
| CPU | Apple silicon or Intel | x86_64 or arm64 |
| Tools | `brew install tmux git jq openssl@3` | `sudo apt-get install -y tmux git jq ca-certificates openssl` (or your distribution's equivalent) |
| Main isolation | `brew install colima docker`, then `colima start --cpu 4 --memory 8`. Run `brew services start colima` to start it at login. | Local rootful Docker Engine, or Bubblewrap with unprivileged user and network namespaces. See below. |
| API key | An Anthropic API key for Main, titles and voice cleanup. Claude Code workers use their own sign-in. | Same |

`switchboard doctor` reports the prerequisites and the running server's
capabilities. Check `switchboard health` for the last selected Main backend
and whether the worker firewall is ready.

### Linux Docker

Install your distribution's Docker Engine, for example
`sudo apt-get install -y docker.io iproute2 iptables sudo` on Debian.
Switchboard uses the local rootful daemon at `/var/run/docker.sock` without
user namespace remapping. Start Docker and give the service user access
using your distribution's Docker group instructions. A group change needs
a new login and a restarted systemd user manager. Docker group membership
grants root-equivalent access to the host. Keep Docker live restore disabled
for container workers so stopping the daemon also stops its workers.

Main uses an isolated Docker network namespace with a pinned connection to
the server and a separate HTTPS bridge to `api.anthropic.com`. Container
workers use a separate IPv4 bridge. Before starting container workers,
install and persist the worker firewall using the host's iptables firewall
backend. Linux administrators can set up the dedicated worker rules once for
this host after installing Switchboard.

1. Load `br_netfilter` and enable `net.bridge.bridge-nf-call-iptables=1`.
   Persist these settings in the distribution's modules-load and sysctl
   configuration.
2. From the service user's account, run `switchboard linux-firewall >
   switchboard-worker-firewall.sh`. Review the generated rules and install
   the script with
   `sudo install -o root -g root -m 0755 switchboard-worker-firewall.sh /usr/local/sbin/switchboard-worker-firewall`.
   Then run `sudo /usr/local/sbin/switchboard-worker-firewall`. It creates the
   dedicated worker bridge before adding the required rules. The rules drop
   access to the host, other containers, private ranges and routes on the host.
3. Use `sudo visudo -f /etc/sudoers.d/switchboard-firewall` to grant the
   service user only this read-only command, replacing `SERVICE_USER` with
   that account: `SERVICE_USER ALL=(root) NOPASSWD: /usr/sbin/iptables -w 5 -S`.
4. Persist the worker script in your existing firewall setup after Docker's
   rules. On a systemd host you can use `sudo systemctl edit docker.service`
   and add `ExecStartPost=/usr/local/sbin/switchboard-worker-firewall` under
   `[Service]`. The first IPv4 INPUT and FORWARD rules need to protect the
   worker bridge. Regenerate the script if you add additional LAN or VPN
   routes. The server checks the firewall every five seconds and stops its
   running Linux container workers when it detects that the boundary is
   unavailable. Workers can recover after the checks pass again. Check
   `switchboard doctor` before starting workers.

### Linux Bubblewrap

Install Bubblewrap with your package manager (for example
`sudo apt-get install -y bubblewrap`). If Docker is unavailable or fails its
Main readiness check, Switchboard tries Bubblewrap using the Main runtime
included in the signed Linux release. Main gets a read-only runtime, private
scratch space, its scoped Switchboard credential and its Anthropic API key.
It connects through the pinned control bridge and the Anthropic HTTPS
bridge. If Linux blocks the required user or network namespace, follow your
distribution's Bubblewrap setup. When both backends fail, `switchboard health`
and `switchboard logs` report why Main is held.

The worker setting belongs to the owner. For a supported local harness with
its own sign-in, use `switchboard machines isolation this host` to run
workers under your account. Choose `switchboard machines isolation this
container` to use Docker and the worker firewall. See
[Harness setup](harnesses.md) for sign-in and available modes.

## 2. Install

On the machine that will run the server:

```sh
curl -fsSL https://dist.thenets.org/switchboard/install.sh | sh
```

What it does, in order:

1. Detects the system (`darwin`, `linux`) and CPU (`arm64`, `amd64`).
   Windows stops here with the worker-machine note.
2. Checks tmux, git and platform prerequisites. Use `--skip-checks` to
   proceed with unavailable session dependencies.
3. Reads the signed [stable manifest](https://dist.thenets.org/switchboard/stable/manifest.json)
   and selects the requested platform and version. The manifest names
   `https://dist.thenets.org/switchboard/releases/<version>/switchboard-<version>-<os>-<arch>.tar.gz`.
   A pinned release uses its versioned metadata, with the locally synced
   stable metadata when the requested version is current. Older versions may
   redirect through dist to their published assets.
4. Checks the tarball's SHA-256 before extraction. When OpenSSL 3 is
   available, both the manifest and the artifact must verify against the
   Switchboard Ed25519 release key. A missing or invalid signature stops
   installation. With no supported verifier, the installer prints a
   checksum-only warning before extraction. Install OpenSSL 3 and rerun to
   verify the signatures.
5. Asks for the Anthropic API key at a hidden prompt (nothing echoes) and
   writes it to `~/.config/switchboard/anthropic-api-key`, mode 0600. If
   the file exists, it is kept and nothing is asked. An empty answer
   skips it. The key is never printed or logged.
6. Runs `switchboard install --lan`: copies the binary, sb-node builds and Linux Main runtime to `~/.local/share/switchboard/versions/<version>/`, points
   `~/.local/share/switchboard/current` at it, writes and starts the
   service (macOS: a LaunchAgent plus its watchdog; Linux: a systemd user
   unit). `--lan` listens on `127.0.0.1:7317` and this machine's private
   LAN and Tailscale addresses, never on a public one.
7. Links `~/.local/bin/switchboard` to the installed binary and says how to
   add `~/.local/bin` to `PATH` if it isn't there.

No step uses sudo. Options go after `sh -s --`:

```sh
curl -fsSL …/install.sh | sh -s -- --version 0.2.0      # that release, not the latest
curl -fsSL …/install.sh | sh -s -- --addr 127.0.0.1:7400 # another port
curl -fsSL …/install.sh | sh -s -- --any-address        # every address, public ones too: RISKY (docs/security.md)
curl -fsSL …/install.sh | sh -s -- --no-key             # don't ask for the API key
curl -fsSL …/install.sh | sh -s -- --dry-run            # check and download, print the install plan, change nothing
```

The server pulls missing versioned images from
`dist.thenets.org/switchboard/{main,claude,opencode,codex}` and applies the
local aliases named in the worker definitions. It uses any image already
available under the requested alias. `switchboard logs` shows the pulls
and `switchboard doctor` prints pull commands for missing images.

An explicit `SWITCHBOARD_RELEASE_URL` points the installer at a mirror's
release folder. Mirrors can serve the signed manifest and tarball or the
legacy signed `SHA256SUMS` files and tarball. Use `SWITCHBOARD_PUBKEY` for
a mirror with its own signing key.

Reinstalling (the same command again) installs the latest release over
the current one; the state, pairings and key are kept.

## 3. Configure

| What | Where | Default |
|---|---|---|
| Listening | `switchboard install --lan` again, or `--addr`, or `--any-address` (RISKY) | `--lan` |
| API key | `~/.config/switchboard/anthropic-api-key` (0600) | asked at install |
| Claude Code worker sign-in | the harness's own login or `claude-api-key` (docs/harnesses.md §4) | |
| Updates | `~/.config/switchboard/update.json` (below) | notify, dist stable, every 6 h |
| Agents' projects | folders under `~/projects` (docs/channels.md) | |
| Remote machines | `switchboard machines add` (docs/machines.md) | none |

`update.json`, every field optional (restart the server after changing it:
`switchboard install --lan` again, or `launchctl kickstart -k
gui/$(id -u)/org.thenets.switchboard`, or `systemctl --user restart
switchboard`):

```json
{"policy": "notify", "source": "dist", "interval": "6h"}
```

- `policy`: `notify` (download and offer, install on request), `off` (no
  checks; `switchboard update check` still asks), `auto` (also installs by
  itself, when no session is at work).
- dist is the default source at `https://dist.thenets.org`. The default
  channel is `stable`. Set `feed` to a private dist-compatible site, or set
  `source` to `github` with an optional `repo` of the form `owner/name`.
  Existing explicit sources, GitHub repository settings and mirrors are
  kept. To move to official dist, set `"source": "dist"` and remove any
  `feed` override. Keep your channel and policy settings.
- Run `switchboard update status` to see the active source and manifest URL.

## 4. Connect a client

```sh
switchboard pair
```

prints a QR code and a link. In the Switchboard iPhone app, add a server
and scan it. The link names every address the server listens on (LAN,
Tailscale), carries the server's TLS key pin and a one-time code; the app
tries them all and keeps the first that answers. The phone must be on the
same network or tailnet. `switchboard devices` lists paired devices,
`switchboard revoke NAME` removes one.

If the iPhone shows **Can’t reach Switchboard**, compare the addresses on
the screen with the listeners in `switchboard health`. For Tailscale, check
that both devices are connected. For local access, check Wi-Fi and the
app’s Local Network permission. Tap **Retry** or leave the app open for
an automatic retry every 15 seconds. If the server now uses entirely new
addresses, run `switchboard pair` and choose **Pair again** on the phone.

## 5. Update

- The server checks the release feed 2 minutes after it starts and every
  6 hours: it downloads the new release, checks its signature and
  checksum against the key compiled into it, unpacks it beside the current
  one and checks it can run against this server's state. It does **not**
  install it.
- The app's Server card (on the access page) says "Update available:
  0.2.0 (build 170)". Press **Update**, or on the server:

  ```sh
  switchboard update            # what is offered, and why it may be blocked
  switchboard update check      # ask now
  switchboard update apply      # asks y/N; --yes
  ```

- **Sessions at work**: if a session is starting, busy or waiting for you,
  the app and the CLI list them and ask "Restart anyway?" before going on.
  Sessions keep running through the restart (tmux and Docker hold them),
  but nothing is delivered to or read from them for up to a minute.
- **Applying**: the new build runs a selftest; the state is backed up;
  `current` is switched; the server restarts. If the new build is not
  healthy within 60 seconds, a guard process (the old binary) switches
  back and restarts the old build: the card says "Rolled back to 0.1.0:
  <why>".
- To turn checks off: `{"policy": "off"}` in `update.json`.

## 6. Uninstall

```sh
switchboard uninstall              # stop and remove the service, the installed versions and ~/.local/bin/switchboard
switchboard uninstall --dry-run    # what it would do
switchboard uninstall --purge      # also the state (sessions, tasks, pairings), the config (the API key) and the logs; asks first
```

Without `--purge` the state stays, so installing again later picks up
where it left off. Sessions still running in tmux or Docker are not
stopped (`switchboard stop` them first, or `tmux -L switchboard
kill-server` and `docker rm -f` the `sb-*` containers). The agent images
stay in Docker: `docker image ls 'switchboard-*'`, `docker image rm …`.
Colima, Docker, tmux and git are yours to keep or remove.

## 7. Troubleshooting

Start with:

```sh
switchboard doctor      # every requirement, with the command that fixes it
switchboard health      # the running server's checks (listeners, tmux, docker, tick, disk…)
switchboard logs -f     # the server log
```

| Symptom | Look at | Usually |
|---|---|---|
| install.sh: "Docker is not answering" | `docker info` | macOS: `colima start`; Linux: `sudo systemctl enable --now docker`, and your user in the `docker` group (log out and in) |
| install.sh: checksum or signature mismatch | | a broken or tampered download: nothing was installed; try again later |
| The service doesn't start | macOS: `~/Library/Logs/Switchboard/crash.log`; Linux: `journalctl --user -u switchboard` | `switchboard doctor` |
| The server stops at logout (Linux) | | `sudo loginctl enable-linger "$USER"` |
| Agents won't start: image not here | `switchboard logs`, `switchboard doctor` | Docker was down at start, or the registry was unreachable: run the pull command doctor prints |
| First container pull is slow | `switchboard logs -f` | Uncached dist image layers can take several minutes. Run the `docker pull dist.thenets.org/switchboard/<image>:<tag>` command from `switchboard doctor` to see progress or retry the pull. |
| Main is held on Linux | `switchboard health`, `switchboard logs` | Verify local Docker or Bubblewrap namespaces, the packaged Main runtime, and HTTPS access to the Anthropic API |
| Container worker is held | `switchboard doctor` | Start Docker and enable and verify the Linux worker firewall (§1) |
| The phone can't connect | `switchboard health` (listeners) | same network or tailnet; installed with `--lan`; pair again with `switchboard pair` |
| "no release feed" in `switchboard update` | | an explicit GitHub feed needs `"repo"`, or migrate to dist (§3) |
| "no release yet" for good, or install.sh "releases are not public" | | check that a published release and its assets are publicly readable (§8, "Private repository") |
| An update rolled back | `~/.local/state/switchboard/update/guard.log`, the card's reason | report it with the log; the old version keeps running |
| Main session says the API key is missing | `ls -l ~/.config/switchboard/anthropic-api-key` | write it: `(umask 077; cat > ~/.config/switchboard/anthropic-api-key)`, paste, Ctrl-D |

### Where things are

| What | macOS | Linux |
|---|---|---|
| Installed versions | `~/.local/share/switchboard/versions/`, `current` | same |
| The command | `~/.local/bin/switchboard` → `current/bin/switchboard` | same |
| State (sessions, tasks, pairings, TLS key) | `~/.local/state/switchboard/` | same |
| Config (API key, update.json, CLI credentials) | `~/.config/switchboard/` | same |
| Server log | `~/Library/Logs/Switchboard/server.log` | `~/.local/state/switchboard/log/server.log` |
| Crash output | `~/Library/Logs/Switchboard/crash.log` | `journalctl --user -u switchboard` |
| Diagnostics timeline (voice, updates) | `~/.local/state/switchboard/diag/`, read with `switchboard diag` (docs/diagnostics.md) | same |
| Update journal and guard log | `~/.local/state/switchboard/update/` | same |
| Backups before an update | `~/.local/state/switchboard/backups/pre-<version>/` | same |
| Service file | `~/Library/LaunchAgents/org.thenets.switchboard.plist` (+ `.watchdog.plist`) | `~/.config/systemd/user/switchboard.service` |

`switchboard backup` makes a tar.gz of the state that can't be rebuilt;
`switchboard restore` puts one back (docs/production.md, "Step 2: backup
and restore").

## 8. For the maintainer: releases

Tag the intended commit on `main` as `vX.Y.Z` and push the tag to the public
GitHub repository `thenets/switchboard`. The build number is
`git rev-list --count HEAD`. Servers offer only builds higher than their own.
For example, with local `main` at the release commit and `github` as the
GitHub remote, run

```sh
git tag v0.1.0 main
git push github v0.1.0
```

GitHub Actions runs `make ci`, publishes the four multi-platform images,
builds the four tarballs and signs the release with `SWITCHBOARD_SIGNING_KEY`.
The workflow needs write access to contents and packages. It uploads
`install.sh`, the tarballs, `compat.json`, `SHA256SUMS`, `manifest.json`
and both detached signatures before publishing the draft as latest.

**Check package visibility after the first push.** Set each of
`switchboard-main`, `switchboard-claude`, `switchboard-opencode` and
`switchboard-codex` to public in GitHub Package settings. Bump an image's
versioned tag whenever its contents change. The workflow reuses existing
tags and points each package's `latest` at the version used by the release.
dist checks all four `latest` tags through its registry proxy before switching.

dist syncs on the GitHub webhook or hourly. Regular releases go to `stable`
and prereleases to `beta`. This workflow publishes stable releases only.
The public installer and default updater use dist. Keep the stable manifest,
its signature, install.sh and all current tarballs available on dist.
Older assets may redirect to their GitHub release.

### Private repository

Installs and updates use anonymous downloads. If a release is private or
still a draft, GitHub can return 404. Check the public release assets and
package visibility before troubleshooting the client.
