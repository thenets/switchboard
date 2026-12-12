# Voice call with the main session

Goal: in the iPhone app, a hands-free conversation with the main session,
like a phone call. Luiz speaks; the main session works and answers aloud;
the app then listens again by itself, so he can reply without touching
anything. The call goes on until he ends it.

## What exists today

- `Voice.swift`: on-device speech recognition (`SFSpeechRecognizer`) with
  pause-to-send (1.5 s of quiet after speech), and `AVSpeechSynthesizer`
  replies (Premium/Enhanced voice per language). One turn per mic tap.
- `SessionView.swift`: polls `/sessions` and `/sessions/{id}/tasks` every
  1.5 s, reads aloud each new reply (done task with `reply`), including
  replies the main session sends on its own (a worker finished).
- Each `speak` from the main session is its own task with a reply, so every
  spoken sentence shows up once in the task list.
- Starting a worker in "ask" mode creates a pending session (`status
  waiting`, prompt `start`) that only the owner (this iPhone) can approve.

## The call, as a loop

```
 ┌─► LISTENING ── pause after speech ──► SENDING ──► WAITING (mic closed)
 │                                                        │
 └──── "your turn" tone ◄── SPEAKING ◄── reply arrives ◄──┘
```

- **Listening**: the microphone's buffers go to a recognition request; a
  pause of 1.2 s after speech ends the turn (the words recognised so far are
  sent at once, without waiting for the recognizer's final pass). With
  nothing said, the request is replaced every 45 s and the call stays open.
- **Sending**: `POST /sessions/{main}/messages` (the server adds `[voice] `),
  with a short tone and a light haptic.
- **Waiting**: while the main session has an open task or its screen is
  busy, the microphone stays closed, so the room's noise doesn't become
  messages. A tap on the screen opens it to add something.
- **Speaking**: every reply of the main session (an answer, or said on its
  own when a worker finishes) is read in order; a turn that ends with no
  reply is said too ("That didn't work: …"). A reply that arrives while the
  microphone waits for words takes the turn at once; while Luiz is talking,
  it waits until his turn is sent. Then a "your turn" tone, and listening
  again.
- Half-duplex: the microphone gets nothing while the phone talks (and for
  250 ms after, the room's echo). A tap cuts a long reply short. Voice
  barge-in (echo cancellation) would need the speech routed through the
  engine's voice-processing unit; not in this step.

Replies come from the server's event stream (`GET /events`: `speak`,
`task.*`, `session.*`), which pings every 15 s; after each (re)connect the
app reads the task list once, so nothing said while it was offline is lost,
and repeats are dropped by task id.

## Approving starts by voice

A worker start the main session asks for waits for Luiz (the setting
`main_starts_workers = ask`). In a call the app says "The main session
wants to start opencode for <name>, in <folder>. Say approve or deny." and
takes only the exact words approve / aprovar or deny / negar (bare "yes" is
too easy to pick up from the room); anything else is asked once more, then
left on the screen. The answer goes through the owner API with
`?prompt=start`: the server refuses it if the session now waits on another
prompt, so a late "approve" can never answer a worker's own permission
question. The main session itself still cannot approve anything.

The main session's screen also shows these pending starts with Approve /
Deny (before, they only showed on the new worker's own screen).

## Ending the call

The red button, the words "end call" / "hang up" / "encerrar" /
"desligar" (the whole utterance; never sent), a spoken goodbye ("ok bye":
the server's closing line is heard first, see "Ending with goodbye"),
leaving the screen, or five minutes with nothing said and nothing in
flight.

## Ending with goodbye

Decision: **Luiz ends the conversation the way he would end a call with a
person: he says bye, and Switchboard says a short goodbye back that tells
him what is still going on, then hangs up.** The server decides it, not a
model: a short goodbye in a voice conversation is recognised from his own
words as heard (the same way as a spoken "allow"), so "say bye to the vita
worker" is still a request, and the goodbye never reaches the main session
as a message. The line is built from live state only (busy workers with
their task, what waits for him, work due soon, machines out of reach) and
worded by Haiku within 1.5 s, or by a template; it uses the name from his
profile. Ending the conversation never stops work. The rule, the line's
rules and the events are in docs/contract.md, "Voice goodbye".

What the app does:

1. Voice mode sends each turn with `voice` and `conversation` set
   (`ServerLine.send`). Dictation and typed messages never set
   `conversation`, so a typed "bye" is an ordinary message.
2. The server answers a goodbye with `speak` (the line), `task.done`, then
   `voice.end`. `ServerLine` maps `voice.end` to `LineEvent.goodbye`.
3. `CallController` marks the call as closing; if the microphone is open
   with nothing said yet, it closes it at once (if Luiz is mid-sentence, he
   finishes first). Everything queued to say is said, the goodbye line
   last; then, instead of the "your turn" tone, the call ends: no "Ending
   the call.", no new turn.
4. The end is exactly the ×: `CallController.onEnd` calls
   `VoiceMode.stop()`, on whatever screen is showing, so the audio stops and
   the main chat shows "Conversation ended · Ns".
5. The main session gets `voice.end` as a note added in front of its next
   message, never as a turn of its own, so it doesn't answer it.

## Audio

- One audio session and one `AVAudioEngine` for the whole call:
  `.playAndRecord`, mode `.default` (`.voiceChat` would lower the speech
  volume and force Bluetooth to narrow-band), `.defaultToSpeaker`,
  `.allowBluetoothA2DP`. The input tap is installed once; a lock-guarded
  gate decides which recognition request gets the buffers. Restarting
  input between turns fails in the background, so it isn't done.
- The tones are synthesized and played by a player node on the same engine
  (system sounds follow the ringer switch).
- AirPods in or out (`AVAudioEngineConfigurationChange`) reinstall the tap;
  an interruption (a phone call, Siri) mutes the call until it ends.
- Background audio (`UIBackgroundModes: audio`) keeps the call going with
  the screen locked; the screen doesn't dim while the call screen is shown.
- On the iPhone, recognition is on-device whenever the language supports
  it, so the audio stays on the phone.

## Code

- `Call.swift`: `CallController`, the loop above, behind three small
  interfaces: `Ear` (listen for one utterance), `Mouth` (say, tones) and
  `Line` (the server's events, send, answer a start).
- `CallAudio.swift`: the engine and gate, `MicEar`, `SpeechMouth`, and
  `ScriptEar` (tests).
- `CallLine.swift`: `ServerLine`, the event stream turned into call events.
- `CallView.swift`: the call screen (phone button on the main session).
- `ios/Tests/CallTests.swift`: the controller with fakes (`make ios-test`),
  goodbye included (`GoodbyeCallTests`).

## Testing

- `make ios-test`: two-turn conversation; an unprompted reply taking a quiet
  microphone; a reply waiting while Luiz talks; no double reading; a turn
  with no reply; a busy main session keeping the mic closed; approving by
  voice; only exact words approving; "end call"; silence until the idle
  limit; a failed send.
- `SB_OPEN=<main> SB_CALL=1 SB_CALL_SAY="first|second|End call."`: a real
  call against the server and the main session, with scripted turns instead
  of recognition (speech recognition doesn't work in the iOS 27 Simulator).
- `SB_CALL_FILES=tmp/q1.aiff,…`: recorded questions fed through the real
  gate and recognizer at real-time pace (on the iPhone; copy them with
  `xcrun devicectl device copy to --domain-type appDataContainer`).

## Not in this step

Voice barge-in while the phone talks, CallKit (the system call UI on the
lock screen), notifications outside a call, replies read sentence by
sentence as they stream.
