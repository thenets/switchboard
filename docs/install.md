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
| tmux, git | `brew install tmux git` | `sudo apt-get install -y tmux git` (or dnf, pacman…) |
| Containers | Colima and the Docker CLI: `brew install colima docker`, `colima start --cpu 4 --memory 8`, `brew services start colima` (so it comes back after a reboot) | Docker Engine: `sudo apt-get install -y docker.io`, `sudo usermod -aG docker "$USER"`, log out and in |
| API key | an Anthropic API key, for the main session, titles, voice cleanup and Claude Code agents | same |

The install script checks each of these and prints the exact command for
anything missing. `switchboard doctor` checks them again at any time.

**Linux today**: the server, pairing, the app, updates and remote machines
work, but the container sandbox is macOS-only (its firewall lives in
Colima's VM; on Linux it would have to go in the host's own firewall, as
root, which is not built). So on Linux the main session and agents in
containers don't start; host agents can (`serve --allow-host-agents`),
and so can agents on remote machines. The server says so at start
(`container agents are off`).

## 2. Install

On the machine that will run the server:

```sh
curl -fsSL https://github.com/thenets/switchboard/releases/latest/download/install.sh | sh
```

What it does, in order:

1. Detects the system (`darwin`, `linux`) and CPU (`arm64`, `amd64`).
   Windows stops here with the worker-machine note.
2. Checks tmux, git and Docker (on macOS Colima too), and stops with the
   fix for each missing one (`--skip-checks` goes on anyway).
3. Downloads `SHA256SUMS` and `switchboard-<version>-<os>-<arch>.tar.gz`
   from the release, and checks the tarball's SHA-256. Where OpenSSL 3 is
   installed (Linux usually; Homebrew's `openssl@3` on macOS) it also
   checks `SHA256SUMS.sig` against Switchboard's Ed25519 release key; macOS's own
   LibreSSL can't, and then it says so. Any mismatch: nothing is installed.
4. Asks for the Anthropic API key at a hidden prompt (nothing echoes) and
   writes it to `~/.config/switchboard/anthropic-api-key`, mode 0600. If
   the file exists, it is kept and nothing is asked. An empty answer
   skips it. The key is never printed or logged.
5. Runs `switchboard install --lan`: copies the binary and the sb-node
   builds to `~/.local/share/switchboard/versions/<version>/`, points
   `~/.local/share/switchboard/current` at it, writes and starts the
   service (macOS: a LaunchAgent plus its watchdog; Linux: a systemd user
   unit). `--lan` listens on `127.0.0.1:7317` and this machine's private
   LAN and Tailscale addresses, never on a public one.
6. Links `~/.local/bin/switchboard` to the installed binary and says how to
   add `~/.local/bin` to `PATH` if it isn't there.

No step uses sudo. Options go after `sh -s --`:

```sh
curl -fsSL …/install.sh | sh -s -- --version 0.2.0      # that release, not the latest
curl -fsSL …/install.sh | sh -s -- --addr 127.0.0.1:7400 # another port
curl -fsSL …/install.sh | sh -s -- --any-address        # every address, public ones too: RISKY (docs/security.md)
curl -fsSL …/install.sh | sh -s -- --no-key             # don't ask for the API key
curl -fsSL …/install.sh | sh -s -- --dry-run            # check and download, print the install plan, change nothing
```

The agent images (`switchboard-main`, `-claude`, `-opencode`, `-codex`) are not in
the tarball: the server pulls each missing one from the release's registry
(`ghcr.io/thenets/…`) the first time Docker answers, and tags it with the
name the key files use. `switchboard logs` shows the pulls; `switchboard
doctor` prints the pull commands if they failed. Images built from source
(`make agent-images`) are used as they are.

Reinstalling (the same command again) installs the latest release over
the current one; the state, pairings and key are kept.

## 3. Configure

| What | Where | Default |
|---|---|---|
| Listening | `switchboard install --lan` again, or `--addr`, or `--any-address` (RISKY) | `--lan` |
| API key | `~/.config/switchboard/anthropic-api-key` (0600) | asked at install |
| Claude Code's sign-in | the same key file (docs/harnesses.md §4) | |
| Updates | `~/.config/switchboard/update.json` (below) | notify, GitHub, every 6 h |
| Agents' projects | folders under `~/projects` (docs/channels.md) | |
| Remote machines | `switchboard machines add` (docs/machines.md) | none |

`update.json`, every field optional (restart the server after changing it:
`switchboard install --lan` again, or `launchctl kickstart -k
gui/$(id -u)/org.thenets.switchboard`, or `systemctl --user restart
switchboard`):

```json
{"policy": "notify", "source": "github", "interval": "6h"}
```

- `policy`: `notify` (download and offer, install on request), `off` (no
  checks; `switchboard update check` still asks), `auto` (also installs by
  itself, when no session is at work).
- `source`: `github` (the releases of the repository the build names) or
  `dist` (`"feed": "https://dist.thenets.org"`, which also has a `beta`
  `channel`). `repo` overrides the GitHub repository.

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
| Agents won't start on Linux | | expected for now: the sandbox is macOS-only (§1) |
| The phone can't connect | `switchboard health` (listeners) | same network or tailnet; installed with `--lan`; pair again with `switchboard pair` |
| "no release feed" in `switchboard update` | | a build from source names no release repository: install from a release, or set `"repo"` in update.json |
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
The installer downloads directly from GitHub Releases. Both updater sources
download tarballs from the signed dist URLs, so a server that checks GitHub
before sync finishes may need to retry after sync.

### Private repository

Installs and updates use anonymous downloads. If a release is private or
still a draft, GitHub can return 404. Check the public release assets and
package visibility before troubleshooting the client.
