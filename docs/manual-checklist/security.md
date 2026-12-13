# Manual checklist: encrypted connections and pairing (TN-494, TN-472)

Details and commands: `docs/security.md`.

- [ ] Packet capture on the Mac (`sudo tcpdump -i en0 -s 0 -A 'tcp port
      7317'`) while the iPhone sends a message, speaks a turn and answers a
      card: no `HTTP/1`, `Authorization`, `Bearer`, `sbt_` or message text
      in it.
- [ ] From another machine on the LAN: `curl -sk https://<mac>:7317/sessions`
      is 401; `curl -s http://<mac>:7317/sessions` is not served; a wrong
      token is 401.
- [ ] `switchboard cert rotate`: it asks first and says devices must pair
      again. The iPhone then shows "Server certificate changed" with Pair
      again / Try again. Pair again with a new `switchboard pair`: it works.
      The main session keeps answering without a restart.
- [ ] `switchboard health` and `switchboard doctor` after the rotation: no
      warning.
- [ ] (Only if you want it) `switchboard install --any-address` prints the
      warning, `doctor` warns, the iPhone still needs pairing; `switchboard
      install --lan` goes back.

## Pairing and addresses (TN-472)

- [ ] `switchboard pair` (server installed with `--lan`): the text under the
      QR code lists every LAN and tailnet address, no 127.0.0.1, no
      192.168.64.x (Colima's bridge), no 169.254.x. The phone's "Pair with
      this server?" lists the same addresses.
- [ ] Pair a phone with that code: it pairs. Scanning the same code again
      fails (used once). A code older than 10 minutes fails.
- [ ] The iPhone paired before TN-472 keeps working after the app update,
      without pairing again (it knows one address until it pairs again).
- [ ] Phone on Wi-Fi: the app connects. Wi-Fi off, Tailscale on: the app
      reconnects within a few seconds (the tailnet address) without
      pairing again; Wi-Fi back: still connected.
- [ ] A voice call: turn Wi-Fi off for 20 s mid-turn, then on: the reply
      that came in meanwhile is still read out, once.
- [ ] With the phone away (airplane mode), have the main session ask to
      close a session: back online, the card is there.
- [ ] `switchboard serve` on a test port with `--addr 127.0.0.1:PORT --addr
      <LAN-IP>:PORT` (no `--lan`, a temp `--state`, `--tmux-socket`):
      `switchboard pair` names only `<LAN-IP>:PORT`.
