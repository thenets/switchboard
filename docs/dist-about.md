## What this is

The Switchboard server runs coding agents (Claude Code, opencode) in
terminal sessions on your own Mac or Linux machine, and serves the
Switchboard iPhone app: you talk to a main session, it drives the agents,
and you follow and steer them from the phone. It listens on your private
network only, with an encrypted connection and per-device pairing.

## Install

On the Mac or Linux machine that will run the server, in a terminal:

```sh
curl -fsSL https://github.com/CHANGEME/switchboard/releases/latest/download/install.sh | sh
```

The script picks the build for your system and CPU from the latest
release, checks its checksum (and the checksum file's signature, where
OpenSSL 3 is installed), installs it under `~/.local/share/switchboard`
without sudo, asks once for your Anthropic API key (hidden; saved to
`~/.config/switchboard/anthropic-api-key`, readable only by you), and
starts the server as a service: a LaunchAgent on macOS, a systemd user
unit on Linux. A specific version: `sh -s -- --version 0.1.0`.

## What it needs

- **macOS** (Apple silicon or Intel) or **Linux** (x86_64 or arm64).
- **tmux** and **git**.
- **Docker**: on macOS, Colima and the Docker CLI (`brew install colima
  docker && colima start --cpu 4 --memory 8`); on Linux, Docker Engine,
  with your user in the `docker` group.
- An **Anthropic API key** for the main session and Claude Code agents.

The script checks these first and prints the exact command for anything
missing. The agent images are pulled from the release's registry the
first time Docker is up.

On **Linux** the container sandbox is not built yet: the server, pairing,
updates and remote machines work, but agents in containers and the main
session start only on macOS for now.

## First run and pairing

```sh
switchboard doctor     # checks everything the server needs, with fixes
switchboard pair       # shows a QR code
```

Scan the QR code with the Switchboard iPhone app. The phone must be on
the same network as the server, or on the same Tailscale network. The
pairing link carries the server's key, so the app talks only to this
server.

## Updates

The server checks for new releases every 6 hours, downloads and verifies
them by itself, and shows **Update available** on the app's Server card.
Nothing is installed until you press **Update** there, or run:

```sh
switchboard update apply
```

If sessions are at work, it says which ones and asks before restarting.
The new version is tested first, and if it is not healthy within a minute
the server rolls back to the old one. To turn the checks off, put
`{"policy": "off"}` in `~/.config/switchboard/update.json` and restart
the server.

## Uninstall

```sh
switchboard uninstall           # the service and the installed versions; your state stays
switchboard uninstall --purge   # also sessions, pairings, the API key and the logs
```

## Windows

Windows is not a server platform. A Windows PC is meant to run agents as
a **worker machine** of a Mac or Linux server, over SSH: OpenSSH Server on
the PC, added from the server with `switchboard machines add`. Mac and
Linux worker machines work today; Windows worker machines are designed
(sb-node is built for Windows) but not finished yet.

## Documentation

- [Install, update, uninstall and troubleshooting](https://github.com/CHANGEME/switchboard/blob/main/docs/install.md)
- [Remote machines, Windows included](https://github.com/CHANGEME/switchboard/blob/main/docs/machines.md)
- [Security](https://github.com/CHANGEME/switchboard/blob/main/docs/security.md)
- [Release notes](https://github.com/CHANGEME/switchboard/releases)
