# Voice hang-up regression

A spoken request to finish a call got another conversational reply. The existing
`TestIsVoiceGoodbye` table in `internal/server/goodbye_test.go` covered direct
commands but missed the leading “we can”. This retrospective replay used an
isolated archive of Switchboard revision `3826dc9`.

Added “We can finish the call.” to the positive table and “we can't finish the
call” and “we can finish the call when the tests pass” to the negative table.
Predicted that the explicit request would fail the positive assertion. Ran the
same command before and after adding the complete phrase to `goodbyeCores`
in `internal/server/goodbye.go`.

```sh
go test -count=1 -v ./internal/server -run '^TestIsVoiceGoodbye$'
```

Red (exit 1)

```text
goodbye_test.go:60: "We can finish the call." should be a goodbye
--- FAIL: TestIsVoiceGoodbye (0.00s)
```

Green (exit 0)

```text
--- PASS: TestIsVoiceGoodbye (0.00s)
PASS
ok   switchboard/internal/server  0.333s
```

The working checkout already retained all three cases in that table.
`go test -count=1 ./internal/server` passed there in 72.544s.
This verifies transcript classification. Device verification remains separate.
Start a call, say the conditional phrase and confirm the call stays open,
then say the explicit request and confirm one farewell followed by hang-up.
