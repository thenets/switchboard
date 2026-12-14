## Install the Switchboard server

Install on the Mac or Linux machine that will run Main and the workers.
The server listens on private addresses and pairs with the iPhone app
using a one-time code and a pinned TLS key.

```sh
curl -fsSL https://dist.thenets.org/switchboard/install.sh | sh
```

The installer selects the stable tarball for your operating system and CPU
using the [release manifest](https://dist.thenets.org/switchboard/stable/manifest.json).
To pin a version, pipe the same script to `sh -s -- --version X.Y.Z`. It
checks the SHA-256 and, with OpenSSL 3, verifies the Switchboard release
signatures before extracting. The installer prints a checksum-only warning
if OpenSSL 3 is unavailable. The user service and files install without sudo.

- **macOS on Apple silicon or Intel** needs tmux, git, jq, the Docker CLI
  and a running Colima daemon. Install with
  `brew install tmux git jq openssl@3 colima docker`, then run
  `colima start --cpu 4 --memory 8` and `brew services start colima`.
- **Linux on arm64 or x86_64** needs tmux, git, jq and either local Docker
  Engine or Bubblewrap. Install the distribution's packages, including
  OpenSSL 3 to verify the release. Main prefers Docker and uses the packaged
  Bubblewrap runtime when Docker is unavailable or fails its readiness
  check. Bubblewrap needs unprivileged user and network namespaces.
- **Main** uses your Anthropic API key. The installer can save it privately
  at `~/.config/switchboard/anthropic-api-key`. Workers use their own
  harness sign-in.

Docker images are pulled by tag from `dist.thenets.org/switchboard/main`,
`dist.thenets.org/switchboard/claude`, `dist.thenets.org/switchboard/opencode`
and `dist.thenets.org/switchboard/codex`. Linux Docker workers need the
[worker firewall setup](https://github.com/thenets/switchboard/blob/main/docs/install.md#linux-docker).
With Bubblewrap for Main, choose `switchboard machines isolation this host`
to run supported local workers with their own sign-in.

## First pairing

```sh
switchboard doctor
switchboard pair
```

Add a server in the Switchboard iPhone app and scan the QR code. Use the
same LAN or Tailscale network. Start Main from the app or with
`switchboard chat`.

## Updates and uninstall

Switchboard stages signed updates from dist. Choose **Update** on the
iPhone's Server card or run `switchboard update apply`. When sessions are
working, confirm the restart first. The previous version is restored if
the new service fails its health check. See the active feed with
`switchboard update status`, and set `{"policy":"off"}` in
`~/.config/switchboard/update.json` to turn scheduled checks off.

Run `switchboard uninstall` to remove the service and installed versions
while keeping settings and pairings. Add `--purge` to delete them too.

## Troubleshooting

Run `switchboard doctor`, `switchboard health` and `switchboard logs -f`.
On macOS, start Colima if Docker is unavailable. On Linux, health shows
the selected Main backend and the worker firewall status. If both Main
backends fail, check Docker or Bubblewrap namespace availability, the
packaged runtime and access to the Anthropic API.

- [Install options, Linux firewall and troubleshooting](https://github.com/thenets/switchboard/blob/main/docs/install.md)
- [Harness sign-in](https://github.com/thenets/switchboard/blob/main/docs/harnesses.md)
- [Remote machines](https://github.com/thenets/switchboard/blob/main/docs/machines.md)
