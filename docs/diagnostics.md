# Voice diagnostics

Voice mode has small bugs that are hard to catch in the act: the microphone
stops while the phone waits for Luiz to talk, the voice button does nothing,
a reply stops halfway. The phone and the server both log what the voice path
does, event by event, and the server keeps it, so any of these can be read
back minutes later without the phone attached.

## Private bug reports

On the phone, open **Access → Bug reports** to inspect recent problems.
Swipe a report to delete it. That leaves the original conversation and
diagnostic files intact. With Diagnostics enabled, long-press the microphone
during a call and choose **Report a problem** to mark that moment. This uses
the existing diagnostic upload queue and works through a temporary outage.

Main and the channel assistant can flag a Switchboard problem as part of a
normal reply. The server removes the diagnostic marker and saves its category
without speaking it or creating a chat turn. Separate detectors cover blocked
Main dispatches, uncertain delivery, channel assistant failures, repeated worker
failures and unexpected exits. Phone reports cover lost call connections,
message send failures, audio failures and speech fallback. An ordinary pause
that produces a no-speech result does not count. A report is evidence to
investigate. A permission boundary may be functioning correctly.

In a channel, explicit reports of Switchboard approval problems go to
private Bug reports. Requests for project tasks and tickets stay separate.
For a follow-up such as “If you saved it, we can end the call”, Switchboard
checks the previous voice turn on the same device, channel and plan for a
recent report. Without that evidence it asks for a direct hang-up request.

The server keeps up to 100 reports for seven days. It groups repeats in the
same scope within ten minutes and keeps references to up to six affected
turns per group. Only the owner can open reports. Chat excerpts are read from
retained history on demand with credential redaction. Treat them as private.
Call details show selected event names from 90 seconds before the last
occurrence through 30 seconds after it, without audio or transcripts.
Reports never start an agent, grant permissions or file external tickets.

Use the owner CLI to list reports, inspect one, or capture an existing task
or call by its full ID. Capturing a call scans the retained diagnostics and
does not replay the conversation.

```
switchboard bugs
switchboard bugs REPORT_ID
switchboard bugs capture TASK_ID
switchboard bugs capture-call CONVERSATION_ID
```

## Reading it

On the server's Mac:

```
switchboard diag                          # the last 30 minutes, app and server
switchboard diag --since 10m              # the last 10 minutes
switchboard diag --since 2026-12-12T09:00:00-03:00
switchboard diag --client "Luiz iPhone"   # one device (its paired name), with the server
switchboard diag --client server          # the server's events alone
switchboard diag --conv 3f9a1c2b7d01      # one voice conversation
switchboard diag --follow                 # keep printing as events arrive
switchboard diag --since all --utc        # everything kept, times in UTC
```

One line per event, sorted by time:

```
10:42:07.312 Luiz-iPhon 3f9a call.phase             from=sending ms=412 to=waiting
10:42:07.318 server     -    srv.msg.in             conversation=true interrupted=false ms=380 task=t8k2 text_head="what's the build doing" text_len=22 voice=true
```

time (local, ms) · client (the device's folder, `server` for the server) ·
the conversation's first 4 characters (`-` outside one) · the event · its
fields, sorted. `--conv` takes the id `conv.start` shows (any unique
prefix is not enough: give the whole id); with it the server's events about
that conversation's tasks, and those during it, are shown too.

The phone posts its events every ~10 seconds, at once when a conversation
ends, and when the app goes to the background, so a bug just hit is there
within seconds. A post that fails is tried again later (the phone keeps up
to 5000 events waiting, and keeps them across a restart).

The phone's clock and the Mac's can be off by a little: app lines carry
`recv`, the server's time the batch arrived, in the files (not printed).
`mono` (seconds since the app launched) orders the phone's own events
exactly.

## Where it lives

- Phone: `Library/Caches/diag/diag.jsonl`, rotated at 2 MB, 3 files kept;
  `outbox.jsonl` holds what wasn't posted when the app went away.
- Server: `<state>/diag/<device>/YYYY-MM-DD.jsonl` (`POST /diag`, owner
  devices only, docs/contract.md "Diagnostics") and
  `<state>/diag/server/YYYY-MM-DD.jsonl`. Kept 7 days.
- The setting: the mic disc's long press in a conversation (and the old
  session screen's voice menu) → **Diagnostics**, on by default. Off, the
  phone logs and posts nothing, and drops what was waiting.

Never logged: audio samples, tokens, keys, the pairing link (a field named
like one, or a value that looks like one, is written `[redacted]`). The app
redacts before it sends (Diag.swift), and the server redacts again before it
writes, both these files and its own `server.log` (internal/redact: device
and agent tokens, `Bearer …`, Anthropic keys, `switchboard://` links, and
any field named `token`, `key`, `secret`, `password`, `authorization`,
`link`, `pairing`, `pair_code` or ending in `_` and one of those). A text —
what he said, a reply — is its length (`len`) and first 40 characters
(`head`), the same words the chat already stores. Barge-in's probe logs the
words it heard (his own speech) to show why it cut or didn't.

## The events

Phone (`conv` set inside a voice conversation):

| event | when | fields |
|---|---|---|
| `app.launch`, `app.configured` | launch; paired server known | `paired`, `version` |
| `app.background`, `app.foreground`, `app.terminate` | the app's lifecycle | `conversation` |
| `conv.start` | the voice button started a conversation | `language`, `barge_in` |
| `voice.started` | its audio, ear and mouth are up | `mic`, `echo_cancelled`, `barge_in_watch` |
| `conv.end` | it ended | `reason`: `goodbye`, `end_phrase`, `idle_limit`, `tap.end` (the ×), `start_failed` (+ `problem`), `stop` (anything else: the view went away); `lasted_s`, `phase` |
| `call.end` | the controller decided to end | `reason` |
| `call.phase` | every phase change | `to`, `from`, `ms` (time spent in `from`) |
| `call.muted` | mute on or off (also by an audio interruption) | `on`, `phase` |
| `call.interrupt` | a tap on the field (cuts a reply, or opens the mic while it works) | `phase`, `queued` |
| `call.heard` | a listen ended | `result` (`said`, `silence`, `cancelled`, `failed(...)`), `partials`, `first_ms`, `ms`, `working`, `queued`, `idle_s`, `len`/`head` |
| `call.reply` | a reply reached the controller | `task`, `skipped` (already read, or stale after a barge-in), `queued`, `phase`, `len`/`head` |
| `call.say` | the loop starts reading one | `left`, `kind` (`reply`, `ack`, `progress`, `note`), `since_send_ms` (an acknowledgment: from his turn's send starting to its sound starting, the real time to the acknowledgment), `len`/`head` |
| `call.ack`, `call.progress` | an acknowledgment or a progress update reached the controller | `task`, `skipped`, `queued`, `phase`, `since_send_ms` (ack), `len`/`head` |
| `call.barge_in` | the controller took a barge-in | `dropped`, `open` |
| `call.send_failed` | a turn couldn't be sent | `domain`, `code`, `error` |
| `turn.sent` / `turn.send_failed` | `POST /sessions/<main>/messages` | `task`, `interrupted`, `ms`, `len`/`head` |
| `line.connect`, `line.disconnected`, `line.error` | the event stream | `retry_in`; `domain`, `code` |
| `line.resync` / `line.resync_failed` | the task list read after a (re)connect | `tasks`, `open`, `main_status` |
| `line.event` | a main-session event arrived | `type`, `task`, `status`, `seq`, `since_send_ms` (from `turn.sent`), `len` |
| `audio.session` | the call's audio session is active | `category`, `mode`, `route`, `rate`, `input_available` |
| `audio.voice_processing` | echo cancellation (barge-in) | `on`; on failure `domain`, `code` |
| `mic.tap`, `mic.unavailable` | the microphone tap | `rate`, `channels` |
| `audio.engine.start`, `audio.stop` | the call's engine | `echo_cancelled`, `mic`; `running` |
| `audio.engine.config_change` | any engine's configuration changed | `running` |
| `audio.engine.restart` | the call's engine put back after a change or interruption | `running`, `speech`, `rate` |
| `audio.route` | a route change | `reason`, `old`, `new` (inputs → outputs) |
| `audio.interruption.began` / `.ended` | a phone call, Siri, another app | `should_resume`, `reason` |
| `audio.media_reset`, `audio.media_lost`, `audio.restarted_after_reset`, `audio.restart_failed` | the media server died | |
| `gate.open` / `gate.close` | the mic's buffers start/stop going to a recognizer | `kind`: `turn` or `probe` |
| `mic.level` | every second while the gate is open | `gate`, `n` (buffers), `min`, `max`, `avg` (0…1: −55 dB → 0, −15 dB → 1) |
| `mic.stall` | the gate is open but no buffer came for 1.5 s | `gate`, `ms` |
| `asr.start` | a recognition request for a turn | `on_device`, `language`, `pause`, `window` |
| `asr.first_partial` | the first words | `ms` |
| `asr.final`, `asr.error`, `asr.unavailable` | the recognizer | `len`; `domain`, `code`, `error` |
| `tts.start`, `tts.end`, `tts.stop` | a reply read aloud; `stop` cuts it | `len`/`head`; `cut`, `ms`; `waiting`, `playing` |
| `tts.fallback`, `tts.render_timeout` | speech couldn't go through the engine; the synthesizer speaks it | `ms` |
| `cue.done`, `cue.timeout`, `cue.skipped` | a tone (`yourTurn`, `sent`, `problem`) | `cue`, `ms`, `engine`, `player`, `reason` |
| `barge.trigger` | loud enough, long enough over a reply | `level` |
| `barge.probe_start`, `barge.probe_unavailable` | the short recognition that checks it is words | |
| `barge.cut` / `barge.no_cut` | the decision | `words`, `heard`, `ms`; `reason` (`window`, `quiet`) |
| `tap.voice`, `tap.mic`, `tap.mute`, `tap.end`, `tap.field`, `tap.send`, `tap.dict_stop`, `tap.dict_cancel` | composer buttons | the state then: `phase`, `active`, `muted`, `dictation`, `pressed` (the voice button still held), `main` (the main session known), `here` |
| `voice.refused`, `voice.start_ignored` | a voice tap that did nothing | `reason` (`no_main_session`, `already_running`), `phase` |
| `auth` | permissions asked | `speech`, `mic` |
| `dict.*` | dictation (the mic button): `tap`, `ignored`, `refused`, `start`, `start_failed`, `pause`, `stop`, `stop_ignored`, `result`, `error`, `asr_error` | `state`, `problem`, `session`, `len`/`head`, `domain`, `code` |

Server (`client` = `server`):

| event | when | fields |
|---|---|---|
| `srv.msg.in` | a spoken message arrived (after any cleanup or goodbye) | `session`, `task`, `voice`, `conversation`, `interrupted`, `client`, `ms` (time to queue it), `text_len`/`text_head`, `err` |
| `srv.voice.approval` | a spoken "allow" answered what waited | `task` |
| `srv.voice.goodbye` | every conversation turn: was it a goodbye? | `goodbye`, `task` |
| `srv.cleanup` | the voice cleanup | `result` (`changed`, `unchanged`, `fallback`), `fixes`, `ms`, `err` |
| `srv.pasted`, `srv.paste.fail` | the text typed into the terminal | `terminal`, `task`, `machine`, `len`, `err` |
| `srv.speak` | any spoken reply | `session`, `task`, `text_len`/`text_head` |
| `srv.voice.end` | the goodbye ended the conversation | `task`, `status` |
| `srv.voice.endcall` | the main session's `end_call`: accepted, or refused and why | `session`, `task`, `ended`, `why` |
| `srv.voice.ack` | the acknowledgment of a conversation turn (docs/voice-call.md, "Pacing") | `task`, `source` (`model`, `fallback`, `none`), `ms` (his turn arriving to the line), `skipped` (`answered`), `err` |
| `srv.voice.progress` | a progress update said | `task`, `kind`, `source` (`model`, `template`), `ms`, `job_s` |
| `srv.voice.status` | "how's it going?" answered from the latest step | `task`, `job`, `kind`, `source`, `ms` |
| `srv.task.*`, `srv.session.status` | the main session's tasks and busy/idle | `task`, `status`, `text_len`/`text_head` |
| `srv.sse.connect` / `srv.sse.disconnect` | an event-stream client | `client`, `role`, `session`, `secs` |
| `srv.sse.drop` | an event not delivered to a slow client | `type`, `session`, `task` |

## Three symptoms, and what to look for

Start with `switchboard diag --since 15m --client "<the iPhone>"` and find
the moment (`conv.start` begins each conversation; take its id for
`--conv`).

### The microphone stopped, but it was waiting for him to talk

The phone is in `call.phase to=listening` with `gate.open kind=turn`. Then:

- **`mic.stall`**: no audio reaches the gate at all. Look just before it
  for `audio.route` (AirPods in or out: `reason=new_device` /
  `old_device_gone`), `audio.engine.config_change` without a following
  `audio.engine.restart running=true`, `audio.interruption.began` without
  `.ended`, `audio.media_reset`, or `app.background`. The engine stopped
  and wasn't put back.
- **`mic.level` with a low `max`** (under ~0.3 while he talks): buffers
  come, but quiet. `audio.route` / `audio.session` show the input in use
  (a Bluetooth headset's mic, or `input_available=false`).
- **`mic.level` looks like speech but no `asr.first_partial`**: the
  recognizer isn't hearing. `asr.error` gives `domain`/`code`
  (`kAFAssistantErrorDomain` 1110 is "no speech", 1101/1107 the on-device
  service; 203/216/301 are cancels), `asr.unavailable` a recognizer that
  isn't available. `call.heard result=silence ms≈45000 partials=0` is the
  45 s window running out with nothing heard.
- **`call.muted on=true`** with no `on=false` after: an interruption (or a
  tap on the mic disc) muted it and nothing unmuted it.
- **The phase isn't `listening`** (`waiting`, `speaking`): the phone thinks
  it isn't his turn. `waiting` with `line.event` / `srv.session.status`
  showing the main session busy, or an open task with no `srv.task.done`.

### He pressed the button and it didn't start

- **No `tap.voice` (or `tap.mic`) at all**: the tap never reached the
  button: it was disabled (the previous press still `pressed`), hidden, or
  another view took it.
- **`tap.voice` then `voice.refused reason=no_main_session`**: the
  composer doesn't know the main session (check `main=false` in the tap).
- **`tap.voice` then `voice.start_ignored reason=already_running`**: a
  conversation object was still there (`phase` says in which state); the
  previous one never fully ended. The `conv.end` before it (or its absence)
  tells why.
- **`conv.start` then `auth speech=false` / `mic=false`**: permissions.
  `conv.end reason=start_failed problem=...` gives the message shown.
- **`conv.start` then `mic.unavailable`, or `conv.end reason=start_failed`
  with "Couldn't start the audio"**: the audio session or engine refused;
  `audio.session` shows what it had.
- **It started (`voice.started`) but nothing happened after**:
  `call.phase` stuck at `connecting` or `sending`, `cue.timeout` (a tone
  that never played: the engine is stopped), or `line.connect` without
  `line.resync` (no server).
- Dictation: `tap.mic` → `dict.ignored state=...` (not idle),
  `dict.refused`, `dict.start_failed` (with the error), or `dict.start`
  followed by `dict.error`.

### The answer stopped midway

Find the `tts.start` of that reply (`head` shows which), then what ended it:

- **`tts.end cut=false` with a short `ms`** for a long `len`: playback
  ended early by itself; look for `audio.engine.config_change`,
  `audio.route`, `audio.interruption.began` or `app.background` in between.
- **`tts.stop` then `tts.end cut=true`**: something cut it. Right before
  `tts.stop`: `barge.cut` (with the `heard` words: real speech, or noise or
  the reply's echo recognised as words: a false barge-in), `call.interrupt`
  (a tap on the field), `call.end` / `conv.end` (the conversation ended:
  `reason`), `call.muted on=true` (an audio interruption).
- **`tts.fallback` / `tts.render_timeout`**: the reply couldn't be played
  through the engine and the synthesizer spoke it instead; a cut then may
  not show in the levels.
- **The reply never fully arrived**: compare `srv.speak text_len` with the
  phone's `line.event len` and `call.reply len`. `call.reply skipped=true`
  is a reply dropped on purpose (already read, or stale after a barge-in);
  `srv.sse.drop` an event the server couldn't deliver; `line.disconnected`
  a dropped stream (the `line.resync` after it should recover it).
