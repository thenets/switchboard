# Phone-signed SSH for remote machines (TN-504)

Proposed design. Luiz opens Switchboard and approves one signature. For the next
24 hours the server can connect to every enrolled account, including while
the phone is offline. Adding an account is a separate decision.

## What changes

Today `switchboard machines add` saves an identity path, prints a public key
for Luiz to install and leaves the host key pending until `machines trust`.
`internal/machines/manager.go` can pick a default key. `transport.go` can
derive its public half with `ssh-keygen -y` and lets SSH use the agent.

Keep the system SSH and SFTP clients, host pins and [machine checks](machines.md).
Replace the saved login identity with a reference to the enrolled CA and
server. Migrate existing machines individually through the same approved
setup below. Mark unmigrated entries as needing setup. Never silently switch
back to an old key or remove Luiz's independent recovery access.

## Two keys, one signing phone

**The iPhone signs.** Choose one paired owner iPhone per server. During
enrollment Luiz compares the phone's CA fingerprint on the server console
and confirms the pairing device ID and fingerprint together. Store that
binding durably. Other paired devices can see expiry but cannot issue,
replace the CA or approve enrollment. Unpairing the signer suspends access.
Changing phones requires explicit rotation.

Generate a permanent Secure Enclave signing key per server with
`SecKeyCreateRandomKey`, EC prime random, 256 bits, and
`kSecAttrTokenIDSecureEnclave`. Use `WhenUnlockedThisDeviceOnly` with
`.privateKeyUsage` and `.biometryCurrentSet`. Use a fresh authentication
context for each signature, with no reuse or passcode fallback. No passphrase,
export, sync or software fallback. Biometric enrollment changes require
recovery. The [Secure Enclave](https://developer.apple.com/documentation/security/protecting-keys-with-the-secure-enclave)
supports P-256 for this operation, so the SSH CA is `ecdsa-sha2-nistp256`.

**The server logs in.** Generate a fresh Ed25519 pair for each renewal.
Only its public key goes to the phone. Only the CA public key and signed
certificate come back. Neither side handles the other's private key.
Keep the unencrypted OpenSSH private key `id_ed25519` and
`id_ed25519-cert.pub` in `<state>/ssh/<generation>/`. Use server-owned
0700 directories and 0600 files, including the certificate. Keep this
tree outside the backed-up `machines/` tree and exclude it from exports,
diagnostics and worker mounts.

Disk lets a scheduled job survive a server restart without waking the phone.
Memory alone would lose that ability. Disk theft can expose a usable pair.
Stage a generation privately, then atomically switch the active manifest
after verification. Readers take both paths from one generation. Discard
abandoned candidates after five minutes. Retire old connections and delete
old files on replacement or expiry. Revalidate on startup and clean up
orphaned generations. Deleting files cannot revoke copies.

## What the phone signs

Assign a random, stable server UUID at enrollment. Pin it in the app beside
the TLS pin. Use exactly one principal, `sb-<server-uuid>`. The same certificate
works for different Unix usernames. Each target account explicitly accepts
this principal, so adding a machine needs no change to the certificate.

Build an [OpenSSH v01 user certificate](https://github.com/openssh/openssh-portable/blob/master/PROTOCOL.certkeys)
in Swift. Integers are big-endian. Each SSH string is a uint32 byte count
followed by bytes. Encode these fields in order.

| Wire type | Value |
| --- | --- |
| string | `ssh-ed25519-cert-v01@openssh.com` |
| string, string | 32 random nonce bytes from the phone, then the raw 32-byte server public key |
| uint64, uint32 | Unique increasing serial per CA, then 1 (user) |
| string | Key ID `sb/<server-uuid>/<serial>` |
| string | One nested SSH string containing the principal |
| uint64, uint64 | Phone UTC Unix seconds at signing, then that time + 86400, exclusive |
| string, string, string | Empty critical options, empty extensions, empty reserved field |
| string | CA public blob containing SSH strings for `ecdsa-sha2-nistp256`, `nistp256` and the uncompressed 65-byte X9.63 point |

No SSH PTY, forwarding or user startup scripts are needed. SSH carries
commands, SFTP and `sb-node attach`. The node daemon owns the worker terminal.
Omit `force-command` so the same certificate can serve all three operations.

Sign the bytes from the first length through the CA blob inclusive, with
no outer length or signature placeholder. Call `SecKeyCreateSignature` with
`.ecdsaSignatureMessageX962SHA256` once. It hashes the message. Strictly
decode the DER sequence of two positive integers, reject trailing data and
out-of-range values. Encode each as a minimal SSH `mpint` with a leading
zero only when needed to keep it positive. Following [RFC 5656 §3.1.2](https://www.rfc-editor.org/rfc/rfc5656#section-3.1.2),
append `string(string("ecdsa-sha2-nistp256") || string(mpint(r) || mpint(s)))`.
Write the algorithm name, a space and base64 of the complete wire certificate
as one public-key line.

## Opening the app

Use [existing pairing](security.md). The QR code pins the server's TLS
public key through `internal/tlsx` and iOS `PinCheck`. The one-time code
yields a device token. All proposed routes require pinned TLS and that
token. Keep TLS keys separate from SSH keys.

1. On a real foreground open, fetch `GET /ssh/status`. Return CA fingerprint,
   server ID, serial, `expires_at` (UTC or null) and `needs_renewal` (missing,
   expired or under six hours left). Show “SSH access expires at …” in local
   time. Refresh the full 24 hours on every open even if the flag is false.
   Coalesce scene callbacks and biometric UI transitions into one request.
2. Only the designated phone calls `POST /ssh/renewals`. Reserve a serial
   durably and return a single-use request ID, expiry, serial and staged
   public key. Bind them to the device, CA and server. Allow one pending
   request. Reject stale serials, identity mismatches and clock differences
   over one minute. The app constructs all fields locally.
3. Show the server name, key fingerprint, scope and duration in the biometric
   prompt. Sign once in the foreground and post the certificate to
   `POST /ssh/renewals/<id>`. Never sign on push, timer or background fetch.
   Cancellation leaves any valid generation in service. Offer Retry in-app.
4. Verify the signature against the enrolled CA, exact fields, pending key,
   serial and time window before activation. Reject replays and superseded
   requests. A repeated identical upload after a lost reply returns the
   original receipt without waking work twice. Return the new expiry.

## Connecting and expiring

Use the same options for SSH and SFTP in `internal/machines/transport.go`.
Keep `-F /dev/null`, `BatchMode=yes`, `IdentitiesOnly=yes`, strict checking,
`HostKeyAlias=switchboard-<name>`, `UserKnownHostsFile=<state>/machines/known_hosts`,
`GlobalKnownHostsFile=/dev/null`, `UpdateHostKeys=no` and the existing
forwarding, proxy and local-command restrictions. Set `IdentityFile` to the
active private key. OpenSSH loads the adjacent `-cert.pub` file with that key.
Set `IdentityAgent=none`,
`PreferredAuthentications=publickey` and
`PubkeyAcceptedAlgorithms=ssh-ed25519-cert-v01@openssh.com`. Drop agent and
askpass environment variables. Never authorize the bare session key.

Check validity before opening a transport, reusing a link, launching a
worker or dispatching to one. SSH checks expiry at authentication. A cached
ControlMaster or attached stream can outlive it. Scope sockets by generation.
At the deadline block new work, close links and masters, and mark remote
sessions stale. On early rotation reconnect under the new generation.
Never kill the remote daemon. A running worker can continue while detached.

Return typed `ssh_cert_expired` with this exact message in Machines, the
session and the failed attempt, substituting the UTC timestamp.

> SSH certificate expired at <RFC3339 UTC>. Open Switchboard on the signing iPhone and approve renewal to resume.

Give missing credentials a separate “SSH certificate missing. Open Switchboard
on the signing iPhone to renew.” state. Recheck time after authentication
failure. Keep host-key changes, clock skew and other refusals distinct.
Wait for renewal instead of repeatedly starting SSH.

### Scheduled work

A failed attempt must be visible immediately. Keep the containing run
resumable until it has a final outcome.

1. If expiry prevents delivery, fail the task with the typed error and
   record the failed attempt in the plan log. In `stepEndedLocked` in
   `internal/server/planrun.go`, handle it before the ordinary retry branch.
   Persist a new step state `RSNeedsSSH` with task ID and machine. Show
   “Attempt failed · waiting for SSH renewal” under `RunWaiting`.
2. Teach `advanceRunLocked` to hold this run. Calling `endRunLocked` now
   would skip unfinished steps, count a failure and fire failure triggers.
   Do not consume `MaxRetries`, auto-pause the plan or accumulate missed
   ticks while blocked. Apply the same hold to single scheduled tasks in
   `schedules.go`.
3. On activation or restart with a valid pair, wake the manager. Reattach,
   replay the journal from saved sequence numbers and reconcile sessions.
   Once ready, under the server lock check the hold, original task ID,
   approvals and plan state. Queue one replacement for undelivered work
   using the task-copy logic from `retryTaskLocked`, without backoff or
   incrementing the ordinary attempt count. Persist the new task and
   cleared hold together. Preserve `Continues` and completed steps.
4. Leave paused work held until resumed. Cancellation or removal clears
   the hold. An explicit skip uses `skipStepLocked` and normal dependency
   handling. Other failures retain existing retry and failure limits.

For ambiguous delivery keep the original task ID. Use `deliveryLostLocked`
and the node's once-key and submit recovery. Never replay a submitted
command as a new attempt. Drain interactive queues in order after reattach.
Keep the selected [harness](harnesses.md) and machine throughout.

## Adding a machine

Extend `switchboard machines add` with an enrollment mode. Stage the
candidate outside the live manager so its reconnect loop cannot run early.
Require a valid phone certificate before changing the target.

1. Validate the name, user, host, port and roots. Fetch the preferred host
   key with the existing `Keyscan`. Show its SHA256 fingerprint for Luiz to
   compare with the target console or another trusted source. A scan alone
   proves nothing. Pin the confirmed key in a private staging file under the
   final alias. Use strict checking on every connection including setup.
   Stop on a changed pin and require a new decision.
2. **Existing key** — use one owner-selected server identity or its matching
   agent key for setup only. **Password** — let Luiz run the owner CLI
   interactively on the server host. Have its SSH child prompt directly on
   the controlling terminal with public-key authentication disabled. Keep
   the password out of the API, arguments, environment, transcripts and
   storage. Both paths keep a setup connection open for rollback. For
   password setup the CLI owns that connection, applies the server's
   staged rule and waits for the server's independent test and commit
   receipt. If the reply is lost, query the enrollment ID before undoing
   anything.
3. As the target user, add one [authorized_keys entry](https://man.openbsd.org/sshd.8#AUTHORIZED_KEYS_FILE_FORMAT)
   using the enrolled public key. Substitute the UUID, base64 blob and
   unique enrollment ID in this template.

       cert-authority,restrict,principals="sb-<server-uuid>" ecdsa-sha2-nistp256 <base64> switchboard-<enrollment-id>

   This trusts the CA for one account without root or an sshd reload.
   `TrustedUserCAKeys` needs administrator access and system-wide principal
   policy. Leave it untouched. Fail clearly if account-level trust is
   disabled. Check ownership, refuse symlinks, create missing remote
   `.ssh` and `authorized_keys` with modes 0700 and 0600. Lock edits, preserve
   existing entries and permissions, detect concurrent changes and replace
   atomically. Reuse an identical rule without claiming ownership of it.
4. Make a fresh login with the current phone-issued certificate, using
   `ControlMaster=no` and `ControlPath=none`. A reused setup socket would
   prove nothing. Check the remote user and run the normal OS detection.
   Once this succeeds, commit the machine and pin via the manager, clear
   setup identity references and close setup access. Run the usual
   `conn.session` install, probe and attach. Report later node or harness
   problems through Machines independently of SSH trust.
5. If testing or commit fails, use the setup connection to remove only the
   exact marked line created by this attempt. Discard staged state and
   preserve any previous record and pin. Journal the enrollment ID and
   stage before mutation. After interruption or failed cleanup, show
   “SSH trust may remain” with the account, marker and recovery instructions.
   Never silently retry setup credentials.

### From the main session

The main session's request_machine_enrollment tool calls the command
`switchboard machines add lab-sandbox --host lab-sandbox --user luiz --request`.
It files a new `machine.enroll` action through `internal/server/actions.go`.
The main session can request enrollment only. The server performs SSH with
an existing owner-approved identity. Never mount keys in the main container
or accept arbitrary identity paths, SSH options or scripts from it.

Require Luiz's explicit **Needs you** card before login. Granting continuing
account access deserves its own decision even when SSH already works.
Show requester, name, resolved destination, port, account, roots, host and
CA fingerprints, setup identity fingerprint and the exact trust change.
Bind the single-use approval to those values for ten minutes. Only the
signing owner's authenticated card can approve this kind. Exclude generic
voice approval, self-approval and CLI shortcuts. Denial, timeout or changed
details leave the target untouched.

The card can wait for the foreground renewal. Use that fresh certificate
for the independent test. If approval arrives with no usable certificate,
wait for renewal within the approval window. If existing access fails,
return an owner setup instruction. Never ask the main session for a password.
After commit, emit `machine.added` through `MachineEvent`. Refresh
`GET /machines` on that event and on foreground reconnect so the Machines
screen and session picker show the account even after a missed event.
Report the check result back to the requesting session.

## Threats, recovery and audit

- **Stolen phone.** Biometrics protect every signature. Revoke its device
  token, suspend renewal and rotate the CA. A paired token alone cannot
  produce a signature. Keep an independent way into each target.
- **Compromised server.** An attacker can use or copy the live pair across
  all enrolled accounts, request a signature for a key they control, or
  use any remaining setup access. The app fixes scope and duration locally.
  Stop approving, isolate the server and recover from a trusted machine.
  A shell can create persistence. Inspect accounts and terminate existing
  sessions even after expiry.
- **Lost certificate.** The public certificate alone cannot authenticate.
  For a missing file retire the generation and renew. Treat a missing or
  copied private key as exposure. For targeted revocation an administrator
  can distribute an OpenSSH KRL revoking the serial under its CA to every
  sshd configured with `RevokedKeys`. A local denylist cannot stop a copy.
- **Default revocation.** Remove the marked CA rule from each affected
  account using independent access. Verify rejection over a new connection.
  For replacement, enroll a new CA, install and test its rule on each target
  and track outstanding removals. In an incident remove old trust first.
  Machine removal should clean up its rule and flag unreachable targets.

Write an owner-only, append-only audit log under state (0600). Record UTC
time, actor/device ID, request ID, machine/account, fingerprints, serial,
expiry, decision and sanitized outcome for enrollment, renewal, refusal,
expiry, resume, cleanup and revocation. A compromised server can alter local
history. Never log private keys, passwords, tokens, pairing codes, biometric
data, raw certificates, signing payloads, signatures or raw SSH transcripts.

## Delivery and tests

Use temporary state, synthetic identities and isolated clients throughout.
Never use real machines, the user's SSH files or an inherited agent.

1. **Server credentials and transport.** Build generation storage, validation,
   status and renewal routes. With a software P-256 test CA and fake clock,
   test valid and malformed signatures, wrong device/key/principal, replay,
   expiry boundaries, restart, permissions, backup exclusion and SSH/SFTP
   arguments. Assert there is no bare-key fallback.
2. **iOS enrollment and signing.** Exercise the Swift encoder with a test
   signer, including DER sign padding. Export a public test fixture to a
   macOS test that runs `ssh-keygen -L -f` on the temporary certificate and
   asserts type, CA, ID, serial, principal, dates and empty options. Verify
   the signature independently in Go. On a test iPhone check one biometric
   prompt per open, cancellation, backgrounding and enrollment changes.
3. **Machine enrollment and approvals.** Use a disposable sshd container
   with temporary host keys and accounts. Test both setup paths, card
   denial and replay, pin mismatch, independent certificate login, SFTP,
   node probe, duplicate enrollment, rollback and failed cleanup. Verify
   refusal of a bare key, wrong principal, expired cert and removed CA.
   For the key-bootstrap smoke test, build `sb-machine:test` using
   `test/machines/Dockerfile.machine` and run `make sb-node VERSION=dev`.
   Set `SWITCHBOARD_TEST_SSHD_IMAGE=sb-machine:test` and set
   `SWITCHBOARD_TEST_NODE_DIR` to the absolute path to `share/switchboard/sb-node`.
   Run `go test ./internal/machines -run TestEnrollmentAgainstDisposableSSHD`.
4. **Expiry and recovery.** Advance a fake clock with an open master,
   attached worker and scheduled dependency chain. Test restart during
   the hold, duplicate renewal events, approval preservation, pause,
   cancel, skip and uncertain delivery. Assert one resume, no repeated
   side effects and no exhausted retries. Repeat disconnect and journal
   replay against the disposable container.

## Decisions (Luiz, 2026-12-13)

1. The main session asks for a `machine.enroll` approval card on the phone
   before it adds a machine. Yes, as designed.
2. An approved enrollment that hasn't finished expires after ten minutes.
   If setup takes longer, the target is confirmed again.
3. A schedule blocked by an expired certificate resumes only the
   interrupted run after renewal, then follows its normal schedule. Missed
   ticks are not caught up.
4. One owner phone signs. Multiple signing phones, each able to provide a
   valid certificate, are tracked separately in TN-513 and are out of scope
   here; until then, moving to another phone means explicit CA rotation
   using independent recovery access.
