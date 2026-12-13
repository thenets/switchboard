# Manual checklist: encrypted connections (TN-494)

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
