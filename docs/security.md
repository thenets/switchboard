# Security: encrypted connections and pairing (TN-494, TN-472)

Every connection between a client and the server is TLS, at home and away,
and only paired devices get past it. This page says how, what is tested,
and what to check by hand.

## Local worker access (TN-506, TN-514)

Workers use containers by default. Only the owner can select
`switchboard machines isolation this host`. This applies to new coding harness workers on this server, including ones
started to do Luiz’s direct work in channels.

**Host workers run as the server user.** The project directory is just
their starting folder. They can access all files available to that user,
including `~/.ssh`, sign-ins and private projects, and reach the Mac,
LAN and internet. There is no Switchboard firewall or container. Only
the harness's own approval prompts stand between a request and an action.
The harness may allow actions without a prompt. Use trusted projects only.

New host workers no longer request blanket confirmation for commands,
edits and web fetches. Parallel routine prompts could stall a worker.
Codex uses workspace-write with network access and on-request escalation
in both isolation modes. Claude Code accepts edits and retains its shell
checks. OpenCode uses its own rules plus prompts for outside directories
and selected destructive shell patterns. These checks can miss dangerous
operations, including changes inside the workspace and network transfers.

For stricter checks set `ask = ["bash", "edit", "webfetch"]` in the
agent's `[structured]` table on this machine (see [harnesses](harnesses.md#6-adapters-the-same-steps-results-and-approvals)).
Codex then uses untrusted approval with a read-only sandbox. Each
permission needs its own decision, including when several arrive at once.

Run `switchboard machines isolation this container` to switch back. Stop
existing host workers separately. The main session stays in its container
because it controls the server with a dedicated token and needs no access
to the user's account. Remote machines are unchanged.

## Main-dispatched project actions (TN-477)

Main can start a local worker with `switchboard start --harness project` or
create a local project channel with `--harness project`. Luiz creates coding
channels and their Git clones directly. Main can also route a verified
action through an existing local channel or worker. The server runs the
action on the configured project, and the existing worker's terminal and
harness receive no message. Project workers have no terminal. Main can also propose a self-contained assignment on
macOS in host mode with structured sessions and the channel assistant enabled.
Review the objective and workspace in **Pending approvals**. The card expires
after ten minutes. A voice reply cannot approve it. An approved assignment
runs in restricted local Codex with workspace access, including file edits.
The relay blocks network access and Git metadata changes. This is a separate
approval from a project rule or permission to start a worker.

For a Claude Code or OpenCode channel, the card offers restricted Codex and
identifies any idle session that approval would close. The configured default
stays in place. A replacement starts without the old history. Use an explicit
self-contained task in auto or fresh mode. Main can also start a standalone
restricted Codex worker in a configured local project. The usual worker start
setting applies. Unreviewed Main text, legacy queued messages and Main
automation remain blocked on ordinary harnesses. Their native approvals provide partial coverage. The
standard containers can also have writable project mounts, sign-in files
and public egress. Direct owner work continues under its existing harness
policy.

In the iPhone app, open **Access → Project permissions**. In the CLI, use
`switchboard project-rules`, `project-rules add PROJECT TOOL TARGET`, and
`project-rules revoke ID`. A rule applies to one configured project, tool
and exact relative target. Supported tools are `read`, `write` (create
one new file), `edit` (replace one exact fragment), `go.test`, `go.build`
and `remove`. A dot selects all Go packages in the project. File access
uses a project directory handle and excludes protected paths, links,
non-regular files and recognized credential contents. Give read rules
only to files whose contents you intend to share with Main.

`remove` always waits for a separate approval. The card identifies the
worker or channel, the project and its file. Use **Pending approvals**,
`switchboard requests`, or `switchboard approve REQUEST --request` and
`deny REQUEST --request`. When the app describes one pending project action
in a voice call, the reply answers that specific request. A generic or batch
voice response cannot release an undescribed action. The server checks the
file version, worker, project, rule and expiration again on approval. A
restart requires a fresh request ID. Protected state access, broad deletes,
credential retrieval, pushes, arbitrary network access and production data
operations have no supported execution boundary and are blocked.

On a standalone verified project worker, choose a project task to review
several file reads together. Each read needs its own standing rule. Pending
approvals shows every file and offers one decision for that list. You can
remember one exact read when approving the list. The same worker and
submitting device can repeat that read during the task as long as the
standing rule and approved file version still match. The permission expires
when the task ends, after thirty minutes, or when the worker or server stops.
Revoke it in **Project permissions → Remembered reads**, or use
`switchboard project-grants list` and `switchboard project-grants revoke ID`.
A read review needs an explicit on-screen or CLI decision. Removals still
have their own individual requests within a project task.

Open a task with `switchboard project-task open WORKER` and use the returned
task ID to queue reads. Give each new action a distinct operation ID and
reuse it if you need to retry a submission with an uncertain outcome.

```sh
switchboard project-action task TASK setup read docs/setup.md
switchboard project-action task TASK usage read docs/usage.md
switchboard requests
switchboard requests approve-group REVIEW FIRST_MEMBER SECOND_MEMBER --remember FIRST_MEMBER
switchboard project-task finish TASK
```

Use the review and member IDs shown by `switchboard requests`, in displayed
order. Use `deny-group` to deny the list, or omit `--remember` to approve the
current requests only.

A blocked file action can offer a typed rewrite. Supported offers are an
exact project-relative spelling of an in-project path with a standing rule,
or an authorized read to inspect the file before editing. Policy and audit
resources, protected contents, links, and ambiguous paths are ineligible.
The action result includes the reason and, when available, the exact tool
and target. Main can submit the offer in a later owner turn on request.

Use `switchboard project-action show BLOCKED_TASK` to see the offer and
`switchboard project-action retry BLOCKED_TASK TOOL TARGET [CONTENT [BEFORE]]`
to submit it from the paired device that requested the original action.
For a path correction, supply the original write or edit text if required.
The broker evaluates each retry as a new action, including current rules and
any removal approval. Two failed rewrites leave a request for owner review
on the task. A pending offer survives reconnect and waits for explicit
submission. After Main is replaced, the originating paired owner device can
recover the offer by task ID and use the CLI. Main's replacement does not
inherit the old Main device's action or result access.

Go tests and builds use a bounded private snapshot streamed into a container
on a local Docker socket. Add a `read` rule for every input that the isolated
build needs, including `go.mod`, source files, test files and any vendored
dependencies. Missing or protected inputs fail the snapshot. A Go test
with zero executed tests reports that result instead of passing. Its root filesystem is read-only and the snapshot
lives in temporary memory. Before start the server checks the container's
image, command, network, mounts, identity and privilege settings. The test
worker has loopback networking, no host or runtime socket bind mounts, no
harness login and no provider credentials. Main's own Claude connection
serves Main only. Project tests and builds run without network dependencies
and return their outcome. The owner can install the trusted test image
with this command.

```sh
docker pull golang@sha256:820153096fda4de6ac1b7194d12e416b7dd8f4e9a33d17e0345b111b945162d8
```

The server stores rules and time-stamped decision records in
`<state>/project-permissions`. Audit records contain IDs and policy reasons.
Requests do not release if the audit cannot be persisted. Rules, credentials
and audit files stay outside the private test worker.

Main can reopen a channel. Schedules owned by Luiz stay paused until he
resumes them. Main can resume a schedule it created and paused. Work
started by a Main schedule or event retains its origin when it is queued.

A queued message from an older server may have no saved sender. Review
the held message in Tasks, then resend it directly or use
`switchboard resend TASK [WORKER]` as the owner. This creates a new task with
the same message and records who resent it.

## What protects a connection

- **TLS only.** Every listener serves TLS (`ListenerSet`'s default
  `Serve` is `ServeTLS`); there is no plain-HTTP listener or route, and no
  flag that makes one. A plain-HTTP request to the port never reaches a
  handler (Go answers 400 and closes). The CLI and app decline HTTP
  redirects, including during a WebSocket handshake. The updater and
  restore health probes also decline redirects.
- **The server's own key, no CA.** On first run the server makes a P-256
  key in `<state>/tls-key.pem` (0600) and, on every start, a fresh
  self-signed certificate for it (`internal/tlsx`). No public CA and no
  domain name: clients **pin the key**, the SHA-256 of its public point
  (base64url), not the certificate or the name.
- **Pairing carries the pin.** `switchboard pair` shows a
  `switchboard://pair?url=…&url=…&pin=…&code=…` link as a QR code: every
  address of the server, the key the phone must see and a one-time code
  (8 characters, 10 minutes, one use, 10 misses lock it for a minute). The
  first connection, claiming the code, is already pinned. See "Pairing
  and connecting" below.
- **Who may connect.** The iPhone (`PinCheck`, `ios/Sources/API.swift`)
  and the CLI (`tlsx.ClientConfig`) refuse a server with another key
  before sending anything. The server refuses a request without a paired
  device's token on every route but two: claiming a pairing code (a wrong
  code is refused) and `GET /health` from this Mac's loopback.
- **Where it listens.** By default loopback, the LAN and the tailnet only
  (production.md step 5); anything else gets 403.
- **Internal clients use the same path.** This Mac's CLI, the main session
  (a container, through Lima's 192.168.5.2, which arrives on loopback) and
  host agents' `switchboard speak` all use `https://` with the pin and a
  token. There is no internal plain-HTTP exception. Container workers do
  not reach the server at all (files on their mount).

## Pairing and connecting (TN-472)

**Pairing, once.** `switchboard pair` on the Mac shows the QR code; the
phone scans it (in the app, or the Camera app, which opens the link in it),
shows the key to compare with the Mac's, and trades the code for its own
token over a connection already pinned to that key. The code works once,
for 10 minutes; a new device needs a new `switchboard pair`. Every later
connection is checked against the pinned key (the phone refuses any other)
and the device token (the server refuses any other): no session takes a
command from an unpaired device.

**Which addresses go in the code.**

| How the server runs | It listens on | The code names |
|---|---|---|
| `serve` / `install` (also with `--lan`) | loopback and every private LAN, tailnet and VPN IPv4 or IPv6 address, followed as they come and go | all of those but loopback |
| `serve --addr IP:7317` / `install --addr …` (no `--lan`) | loopback and that one address only | that one address |
| `serve --addr 127.0.0.1:7317` | loopback only | this Mac's loopback (only this Mac can use it; `pair` says to add `--lan`) |
| `serve --any-address` (risky, above) | every address | the machine's LAN, tailnet and public IPv4 addresses |
| any of them, `pair --url URL` | — | that one URL |

Loopback stays in every mode: this Mac's CLI and the main session reach
the server there. A single private `--addr` adds loopback on the same port.
Existing explicit lists still work. Adding `--lan` to fixed addresses also
enables discovery. The link repeats `url=`, the first address first; an
app or a CLI from before TN-472 reads only the first and still pairs.

**Which addresses are skipped** (`internal/server/netclass.go`), only where
that is easy and reliable:

- loopback and link-local (169.254/16, fe80::/10): by range;
- container and VM bridges: by interface name: `docker*`, `br-*`, `veth*`,
  `virbr*`, `cni*`, `podman*`, `lxcbr*`, `lxdbr*`, and on macOS the vmnet
  bridges `bridge100` and up (Colima's Docker VM, 192.168.64.x) and
  `vmenet*`; requests from their subnets get 403 too;
- public addresses and a carrier's CGNAT on a Wi-Fi interface (a phone
  hotspot). Private IPv6 URLs use brackets, e.g. `https://[fd12::3]:7317`.

VPN tunnels are always kept: Tailscale (`utun*` on macOS, `tailscale0`),
WireGuard (`wg*`) and other `tun*` devices, with a private address or a
CGNAT one (100.64.0.0/10). Anything that slips through costs the phone a
moment: it tries every address at once.

**Connecting.** The phone saves every address with the pairing (a
pairing saved before TN-472 has its one). At launch it tries them all at
once (`GET /health`, pinned) and uses the first that answers with the
pinned key; that one is saved and tried first next time. When it stops
answering (another network, the VPN came up or went down), the next
failed request races them all again and moves to the winner; a `GET`, or a
request that never left, is sent once more there. An address that answers
with another key (another device at that address on this network) is
passed over; only when no address answers with the pinned key does the
phone say "Server certificate changed". `switchboard join` does the same
race once, and claims the code at the winner.

**Away from home**: through a private network (Tailscale, WireGuard), never
by opening the server to the internet. The tunnel's address is in the
code like the LAN's, so the same pairing works at home and away.

**Live events.** The app shares one pinned WebSocket across active views
and voice calls. The CLI uses the same authenticated `wss://` upgrade on
`GET /events`. Both reconnect with `?after=<last seq seen>` for replay.
The socket carries events from the server only. Voice turns, approvals
and other commands use authenticated HTTPS. Rotation closes upgraded
connections too. See [the wire contract](contract.md#events).

**Rollout.** Update the server first. Earlier apps can keep requesting
`GET /events` over HTTPS as server-sent events (SSE). Existing pairings
keep their saved addresses, key pin and token. No rotation or new scan
is part of this update.

**Offline**: sessions run on the server whether or not a client is
connected; prompts and the main session's stop requests wait there (saved
with the registry) until a device answers. **Switching devices**: all state
is on the server, so any paired device picks up where another left off.

## Rotating the certificate

```
switchboard cert rotate        # asks first; --yes to skip
```

The server makes a new key, replaces `tls-key.pem` (the old key is not
kept: a rotation is for a key that may have leaked) and serves it to every
new connection at once; about a second later it closes every open
connection, so no stream goes on under the old key. Then:

- every **owner device but the one that asked** is unpaired: the iPhone,
  CLIs joined from other machines. Each pairs again: `switchboard pair`,
  scan the code.
- **this Mac's CLI** gets the new pin (serve rewrites its `client.json`,
  and the command rewrites its own).
- **running main sessions** get the new pin in their client file and keep
  working; no restart.
- **host agents** (host isolation or `--allow-host-agents`) started before the rotation keep
  the old pin in their environment until they restart.
- the **iPhone** shows "Server certificate changed" with **Pair again** and
  **Try again** (`KeyChangedView`), not a network error. The same screen
  appears when the phone meets another server at its address (another
  network): then **Try again** at home.

Without a running server: stop it, delete `<state>/tls-key.pem`, start it;
it makes a new key. Devices must pair again the same way.

## Listening on any address (risky)

```
switchboard install --any-address     # or serve --any-address
```

The server listens on `0.0.0.0:<port>` (every address, public ones too)
instead of loopback/LAN/tailnet. It prints a warning, `/health` names the
mode, and `switchboard doctor` warns about it with the way back
(`switchboard install --lan`). TLS and pairing stay required: serve refuses
to start in this mode unless the listeners have a certificate and the
device store is on (`server.CheckAnyAddress`), and a wildcard listener is
refused without the flag. The Docker VM's subnet is still refused (403).
Pairing offers the machine's real addresses, never 0.0.0.0.

## Secrets in logs and diagnostics

Never written: device tokens (`sbt_…`), agent tokens (`sba_…`), bearer
credentials, Anthropic API keys (`sk-ant-…`), pairing links and codes.
The app redacts its diagnostics before sending (`Diag.swift`); the server
redacts again, in `server.log` (every message and attribute, stderr lines
included) and in the diag files (`internal/redact`). `switchboard doctor`
reports the API key file's size and mode, never its contents.
Redaction covers nested fields, device folder names, PEM private keys
and known token formats. Local and remote terminal log writers suppress
the rest of a sensitive line or a PEM block across input chunks. This
filter applies to new output and cannot identify arbitrary unlabelled
secrets or rewrite old logs.
`GET /devices` lists names, roles and dates, never a token or its hash.

## Tests

- `internal/server/websocket_test.go` checks a CLI upgrade, disconnect,
  replay and legacy SSE. `ios/Tests/AddressesTests.swift` checks one reader
  across views and construction of the authenticated WSS request.
- `cmd/switchboard/pair_test.go` covers default and fixed listeners.
  The CLI and server retention tests exercise split terminal credentials.

- `internal/server/tlswire_test.go`: a real listener behind a tap: the
  captured bytes hold no request line, header, token, body or answer, and
  start with a TLS handshake; plain HTTP never reaches the handler; a
  client pinned to another key sends no request.
- `internal/server/authwalk_test.go`: every route of the router (walked
  from its own list, so new routes are covered) refuses no token, a wrong,
  forged, revoked and non-bearer token, from a LAN address.
- `internal/server/anyaddr_test.go`: `--any-address` only with TLS and
  auth; wildcard refused without it; the guard; remote URLs; the check.
- `internal/server/rotate_test.go`, `internal/tlsx/tlsx_test.go`,
  `cmd/switchboard/cert_test.go`, `internal/client/client_test.go`: the
  rotation end to end, and a key mismatch reads "pair again".
- `internal/redact`, `internal/logx`, `internal/diag`: no secret in the
  log or the diag files.
- Pairing and connecting (TN-472): `cmd/switchboard/pair_test.go` (the
  link names every address; a one-address link still parses; `--url`),
  `internal/client/client_test.go` (`Pick`: the first address to answer
  with the pin wins, another key is passed over, none is "pair again" or
  "not reachable"), `internal/server/netclass_test.go` and
  `listeners_test.go` (what is skipped and kept; `--addr IP` alone;
  every private address in the code), `retention_test.go` (`?after=`
  replay, and a seq ahead of the server), `stop_test.go` (stop requests
  wait and survive a restart), `ios/Tests/AddressesTests.swift` (the
  link, an old saved pairing, remembering, the race, which errors move to
  another address, `?after=`).
- `ios/Tests/ServerTrustTests.swift`: the phone's pin of a Go-made
  certificate equals Go's; a wrong key is "certificate changed", other
  cancellations stay cancellations; no plain-HTTP link or address. With
  `TEST_RUNNER_SB_TLS_URL`/`_PIN` pointing at a test server, a real
  connection: right key works, wrong key is `keyChanged`.

## By hand: a packet capture (needs sudo)

On the Mac, while the iPhone is on the LAN (`en0`; Tailscale is `utun*`):

```
sudo tcpdump -i en0 -s 0 -A 'tcp port 7317' | tee /tmp/sb-capture.txt
```

On the phone: open the app, send a message, speak a turn, answer a card.
Stop tcpdump, then:

```
grep -a -c -E 'HTTP/1|Authorization|Bearer|sbt_|"text"' /tmp/sb-capture.txt   # want 0
```

Only TLS records (unreadable) should show. Delete the capture after.

Also by hand: an unpaired client is refused.

```
curl -sk https://<mac-lan-ip>:7317/sessions                 # 401
curl -s  http://<mac-lan-ip>:7317/sessions                  # 400, not served
curl -sk -H 'Authorization: Bearer sbt_nope' https://<mac-lan-ip>:7317/health   # 401
```

## The ATS exception in the app

`NSAllowsArbitraryLoads` stays on in `ios/project.yml`. The server's
certificate is self-signed and trusted by pin; with only
`NSAllowsLocalNetworking`, a server reached by name (MagicDNS) fails "ATS
failed system trust" before the pin check runs (checked in the simulator).
Plain HTTP is refused in the app's own code: every call and every pairing
link must be `https://` (`ServerTrustTests.testNoPlainHTTP`).

### Local channel diagnostics

An owner can ask for `pwd`, `df` or `df -h` in a verified local Codex
workspace. Switchboard runs a fixed system binary with a clean environment
in the worker directory. This gives the model no new turn or permissions.
The full request and any original voice transcript must agree. Additional
arguments, compound instructions and model-generated commands have no
shortcut through assignment review.
