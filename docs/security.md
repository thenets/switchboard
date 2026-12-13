# Security: encrypted connections and pairing (TN-494)

Every connection between a client and the server is TLS, at home and away,
and only paired devices get past it. This page says how, what is tested,
and what to check by hand.

## What protects a connection

- **TLS only.** Every listener serves TLS (`ListenerSet`'s default
  `Serve` is `ServeTLS`); there is no plain-HTTP listener or route, and no
  flag that makes one. A plain-HTTP request to the port never reaches a
  handler (Go answers 400 and closes).
- **The server's own key, no CA.** On first run the server makes a P-256
  key in `<state>/tls-key.pem` (0600) and, on every start, a fresh
  self-signed certificate for it (`internal/tlsx`). No public CA and no
  domain name: clients **pin the key**, the SHA-256 of its public point
  (base64url), not the certificate or the name.
- **Pairing carries the pin.** `switchboard pair` shows a
  `switchboard://pair?url=…&pin=…&code=…` link as a QR code: the key the
  phone must see and a one-time code (8 characters, 10 minutes, one use,
  10 misses lock it for a minute). The first connection, claiming the
  code, is already pinned. (The fingerprint is in the QR code today;
  TN-472 reworks pairing.)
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
- **host agents** (`--allow-host-agents`) started before the rotation keep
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
reports the API key file's size and mode, never its contents. `GET
/devices` lists names, roles and dates, never a token or its hash.

## Tests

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
