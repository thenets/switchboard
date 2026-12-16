# Voice call with the main session

Goal: in the iPhone app, a hands-free conversation with the main session,
like a phone call. Luiz speaks; the main session works and answers aloud;
the app then listens again by itself, so he can reply without touching
anything. The call goes on until he ends it.

From a channel chat, the call stays in that channel and shows “Talking to
#channel”. Each turn goes to `POST /channels/{id}/tasks` and only replies to
turns from that call are read aloud. If the channel fails, the turn stays in
the channel. A call started from a task page uses that task’s conversation.

The optional [host speech service](host-speech.md) can synthesize replies
on the paired computer. The iPhone plays the stream through the call engine.
The local speech path described below is the default and fallback.

## Talking while a channel worker runs

Channel and Task calls reopen the microphone when the server accepts a turn.
The pending count includes unanswered turns from the call. A reply waits for
a pause in speech, and the phone can play a later turn’s answer first.
The main call keeps its acknowledgment and progress rules.

Switchboard handles owner voice and typed turns in order, even without a
worker. Up to four turns can be outstanding per channel. Each active turn
has a 60-second budget. The host uses its Anthropic key for Haiku and sends
the current turn, worker status, up to twelve recent exchanges from the
same channel and Task, recent MCP request references, and requested tool
results. The assistant can discuss work, check progress, manage drafts and
use enabled MCP connections. It has no shell. If a turn fails, check tool
state before retrying. Switchboard never automatically forwards the turn.

A short reply such as “Please” can answer a current progress question once
within 90 seconds from the same device. “Yes” cannot authorize delegation.
Review the objective, target and constraints on the assignment card and
tap to approve or decline. The card expires after ten minutes. Changes to
the worker, Task or checkout can invalidate the review before delivery.
Each step of an assistant-initiated Task run also needs review.

Routine channel replies speak the answer in up to two sentences and
240 characters, with the full answer in chat. Ask for more detail to hear
a longer explanation. Standalone acknowledgments stay in the channel and
do not trigger a worker or a tool call.

“Please, ask the harness” requests a reviewed question based on the recent
conversation. If its target is unclear, Switchboard asks for details.
Delegation uses local Codex in host mode on macOS. With an idle unrestricted
local Codex session the card offers to close it and start a fresh restricted
one. Declining preserves the old session. You can also use **New session**. The
verified configuration currently requires Codex CLI 0.177.4 or 0.178.0 and a workspace
without nested Git repositories or hard-linked working files. Worker tools
can edit the workspace but cannot use the network or change Git metadata.
Use separate authorized workflows for merges, pushes and deployments.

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
  messages. A tap on the screen opens it to add something. A task the
  server acknowledged aloud doesn't keep it closed ("Pacing", below).
- **Speaking**: every reply of the main session (an answer, or said on its
  own when a worker finishes) is read in order; a turn that ends with no
  reply is said too ("That didn't work: …"). A reply that arrives while the
  microphone waits for words takes the turn at once; while Luiz is talking,
  it waits until his turn is sent. Then a "your turn" tone, and listening
  again.
- **Barge-in**: Luiz can talk over a reply. The phone stops speaking at
  once and what he says is his next turn (below). With barge-in off the
  call is half-duplex as before: the microphone's words go nowhere while
  the phone talks (and for 250 ms after, the room's echo), and only a tap
  cuts a long reply short.

Replies come from the server's event stream (`GET /events`: `speak`,
`task.*`, `session.*`), which pings every 15 s; after each (re)connect the
app reads the task list once, so nothing said while it was offline is lost,
and repeats are dropped by task id.

## Barge-in: talking over a reply

Luiz, on a call: "I cannot interrupt in the middle of the phrase … I want
to be able to, during the response, say something and then just continue
the conversation." So while a reply is read, his voice cuts it.

The microphone level can start recognition. Only recognized words can
change playback. The first qualifying result reduces the reply to 15%
volume. After 100 ms of qualifying words, playback stops. If the recognizer
revises the words into noise or echo, the volume returns to normal. The
recognizer checks speech content and cannot identify the speaker.

**Decision: after a barge-in, only the reply to his new turn is read.**
Luiz: "if I have queued up three messages and then I interrupt … it
continues speaking every single one individually, which doesn't make
sense. It should simply tell me the latest one. And if something is
important, create a new message talking about the old stuff." So a cut
makes every reply to what he said before it stale: queued ones are
dropped, and ones the main session sends later for those earlier
messages are never read aloud (they stay in the chat as text). His new
turn goes with a note saying he interrupted, so the main session's one
spoken answer can mention anything important from the replies he
didn't hear (step 6, below).

How it was before. Replies are spoken on the phone (`AVSpeechSynthesizer`
renders them, the call's engine plays them; the server sends text, not
audio). The microphone's tap was always on and always measured, but the
gate fed no recognition request while the phone talked, and the audio
session had no echo cancellation (`.playAndRecord`, mode `.default`), so
the phone's own voice reached the microphone almost as loud as his.

**Echo cancellation.** With barge-in on, the call's engine turns on voice
processing on its input node (`setVoiceProcessingEnabled(true)`, before the
engine starts): Apple's echo canceller removes what the engine itself
plays (the reply and the tones) from the microphone's signal. That is why
the reply is played through the engine and not by the synthesizer: only
audio played through the voice-processing unit is cancelled. The session
keeps `.playAndRecord` with mode `.default` (not `.voiceChat`: same
cancellation, but it would lower the volume further). With Bluetooth
earbuds, voice processing needs their HFP microphone, so the session
allows HFP (TN-491; "Audio: where the sound goes"). Other apps' audio is ducked as little as allowed
(`duckingLevel .min`). The cost: voice processing plays a little quieter.
With the iPhone microphone and Bluetooth or wired headphones, the
call can interrupt without echo cancellation. The watcher checks the
current output route and requires echo cancellation on the phone speaker. A reply the synthesizer has to speak itself (it rendered
nothing) isn't cancelled, so it can't be interrupted by voice.

**Detection.** Two stages: a level trigger, then a recognition probe.

The trigger. A detector watches the microphone's level (`AudioLevel`,
-55 dB → 0 … -15 dB → 1, per buffer, unsmoothed) every 25 ms while the
phone speaks, and starts a probe when:

- the level is at or above **0.5** (≈ -35 dB RMS after echo cancellation:
  speech at arm's length; the cancelled echo and a quiet room sit well
  under it),
- for **100 ms**, allowing gaps up to **100 ms** between syllables,
- at least **100 ms** after playback begins.

The probe. A recognition request with the call's own setup (`MicEar`'s
recognizer and language, on-device when it can be, partial results). The
gate feeds it the pre-roll (the last **0.7 s**, so the start of his words
is in) and then the live microphone. The following rules determine which
partial results can reduce volume and then interrupt playback.

- at least **2 words**, or **one word of 4 letters or more**,
- not counting filler ("uh", "um", "hmm", "mhm", "ahn", "é" …, with
  repeated letters collapsed, so "hmmm" is "hm"),
- not counting words of the reply being spoken (`lastReply`): those are
  the phone's own voice leaking past the echo canceller. The whole
  reply's words are used, since the phone doesn't know which word it is
  at. So "wait, stop" over a reply that says "stop" still cuts (on
  "wait"), and so does "no, no",
- not counting a word whose confidence is given and under **0.3** (Speech
  gives confidence only in final results, so in practice rarely).

If nothing qualifies within **1.5 s** of the probe's start, or the level
stays under the threshold for **0.8 s**, the probe is cancelled quietly
and the trigger listens again straight away (no new settle). A probe that
can't get a recognizer hears nothing, so nothing is cut.

Muted, asking for an approval, or between replies it doesn't listen (a
probe running then is cancelled).

**What a barge-in does.**

1. The reply stops (the player node is stopped, the synthesizer's late
   buffers are dropped) and every queued reply is cleared.
2. The phase goes straight from speaking to listening: no "your turn"
   tone (he is already talking) and no 250 ms echo wait.
3. A new recognition request opens at once, and the gate first hands it
   everything the probe heard: the pre-roll from before the trigger and
   all the probe's live audio (while a probe listens, and until the turn's
   request opens, the gate keeps up to **3 s** instead of trimming to
   0.7 s). So his turn's transcript starts with the words that cut the
   reply ("wait, …"). The pre-roll is kept only while no request is open
   and barge-in is on.
4. Until that turn ends, a reply that arrives doesn't take the turn back
   (normally a reply takes a microphone that has heard nothing yet; here
   the first words may not be recognised yet). It is queued and read after
   his turn is sent.
5. His turn ends and is sent like any other; the conversation goes on.
6. Stale replies. Every reply belongs to a task (`speak` and `task.done`
   carry its id; a reply to his message carries the id `line.send`
   returned). At the cut, every task his turns in this call became, and
   every main-session task still open, is marked as not to be read
   (`spokenTasks`): a reply for one is dropped when it comes, before or
   after his new turn, and its `task.done` doesn't produce "No spoken
   answer came back" either. Replies to his new turn and anything newer
   (including the main session speaking on its own) are read as usual.
   The new turn is sent with `interrupted: true` (docs/contract.md,
   "Sending"); the server pastes it with a line `[interrupted: …]`, and the
   main session's prompt says to answer that message and, in the same
   speak, mention in a few words anything that matters from the replies he
   didn't hear. The call still waits (`working`) until those stale tasks
   close, since the main session works through them first.

A false trigger now costs nothing: a loud noise only starts a probe, and
a probe that hears no words is dropped. What can still cut by mistake is
the recognizer turning noise or a mangled echo into a real-looking word
of four letters (a TV saying full sentences, for one); then the call
simply listens, as for any turn.

**The server.** Nothing is sent at the moment of the cut. The reply is
spoken on the phone, so stopping playback stops the whole of it; the
server's `POST /sessions/{id}/interrupt` sends the agent its interrupt
key, which would abort the main session's work, not just its speech, so
it isn't used. The new turn carries `interrupted` (step 6): a message
field (`SendInterrupting`, `Task.Interrupted`) rather than a text prefix,
so the chat shows his words as he said them and the voice cleanup never
sees the note.

**Visuals.** None new. The orb goes from speaking to listening on the
same rules as any turn change: the disc takes the listening size on the
next `motion.boil` drawing, the wave becomes the 15 pills that follow his
voice, and the colour fades bright → dim with `motion.orbColor`. Neither
reference recording shows an interruption (video 1's conversation,
49.9–65.2 s, is listen → think → speak → end; video 2 has no voice at
all), and it is mostly audio anyway.

**The setting.** "Interrupt by talking", on by default
(`UserDefaults` `voiceBargeIn`). A long press on the mic disc during a
conversation shows it; the old session screen has it in its voice menu.
Off: the detector stops at once; on: it takes effect from the next
conversation (echo cancellation is set up when the call's audio starts,
and without it the phone would interrupt itself). Off also gives back the
old audio path (no voice processing) from the next conversation.

**Code.** `BargeIn.swift`: `BargeInDetector` (the level trigger, a pure
value fed levels and times), `BargeInWords` (the word rule, pure),
`BargeInProbe`/`MicProbe` (the probe), `BargeIn` (watches the call's
phase, runs the trigger and the probe, fires `CallController.bargeIn()`),
and the setting. `CallAudio`: voice processing, the pre-roll and the
probe's slot in the gate, `MicEar.recognizer` (shared with the probe).
`CallController.bargeIn()`: the cut and the turn. `VoiceMode` only
creates and stops the watcher.

## Pacing: acknowledgment, progress, results (TN-485)

Luiz: when he asks for something that goes to the machine ("check if this
project is working", "build the app"), there was a long silence while the
prompt was sent and the answer came back. "It feels like a prompt being
sent, not a conversation." Now three kinds of line keep it a conversation:
an instant acknowledgment, sparse progress updates, and the result.

### Who does what

| Piece | Where | Why there |
|---|---|---|
| Decide "is this machine work?", word the acknowledgment | **server** (`internal/server/pacing.go`), Haiku | It already has the key, the profile and his last turns; the phone has no model. It starts the moment his turn arrives, in parallel with the cleanup and the dispatch. |
| Track the job and its steps | **server** | Only the server sees the workers' tasks, prompts and structured activity. |
| The update rate limit (quiet 10 s, one per 25 s, only on a new step) | **server** (`ProgressPace`, a pure value) | It knows the steps and the clock; the phone only has to say what it gets. |
| "How's it going?" | **server**, a word rule like goodbye | Answered from the latest step at once, without waiting for the main session's turn. |
| The result's wording (one or two sentences, a next step only when obvious, details on screen) | **main session** (`containers/main/main.mjs`) | It has the result; its prompt and its `speak` tool's new `details` field. |
| Never cutting in: the queue | **app** (`CallController`) | Only the phone knows when Luiz or the phone is talking. |

### The acknowledgment

1. His conversation turn reaches `POST /sessions/{main}/messages` (owner,
   `voice` and `conversation`). Voice approval, then goodbye, then the
   status question ("How's it going?" below) come first, as before; any of
   them consumes the turn and there is no acknowledgment.
2. Otherwise the server picks the turn's task id at once and, **in
   parallel** with the voice cleanup and the queueing, asks Haiku for the
   line. Haiku gets only his words, his last three turns to the main
   session, the names of the live workers and channels (the projects), his
   name and the language: never the whole session, so the first token comes
   fast.
3. Haiku either answers `NONE` (small talk, thanks, a question the main
   session answers from what it knows: no acknowledgment, the turn goes on
   as before) or one short sentence that names the task: "Sure, I'll see if
   the build goes through." The call is **streamed**; the line is taken at
   its first sentence end and the stream is cancelled, so nothing waits for
   the end of the message.
4. **Hard timeout 0.8 s** (`AckTimeout`). On a timeout, an error, no key, or
   a line that fails the guard, the server says a **neutral line** that only
   says it heard him: "Got it, one moment." (Portuguese: "Entendi, um
   momento."). It never claims anything.
5. **The guard** (`ackFits`): at most 120 characters and two sentences, no
   question, no markup, **no digits**, no session, channel or machine name
   that is neither in his words nor live, and **no result**: no "passed",
   "failed", "works fine", "builds fine", "no errors", "looks good", "it's
   done", "fixed", "green"… (and the Portuguese), unless an "if"/"whether"/
   "se" before it makes it a question to check ("I'll see if it builds
   fine"). The prompt says the same: it knows nothing about the result.
6. The server emits `voice.ack` (session: main, task: the turn's task,
   text: the line, status `model` or `fallback`), keeps the line on the task
   (`ack`) and pastes it under his message as `[acknowledged aloud: "…"]`
   when it was there in time, so the main session doesn't say it again. If
   the main session answered before the line was ready, nothing is said.
   `srv.voice.ack` in diag has `ms` (from his turn arriving to the line) and
   `source`; the phone logs `call.ack` with `since_send_ms`.

Budget, end of speech to sound: the phone's 1.2 s pause ends his turn; the
POST, then ≤ 0.8 s of model (Haiku's first sentence is typically 0.4–0.6 s),
then the event and the phone's speech render. The test
`TestAckTimeToLine` measures the server's part with a fake model.

### Progress updates

A **job** opens with an acknowledgment (a `NONE` turn opens none) and is
the work that turn set off. Its **steps** are the machine's real steps, as
the server sees them:

- the main session hands work to a worker (`send_to_worker`, a task with
  origin `main`) or to a channel (`send_to_channel`): `handoff`;
- that task starts running: `start`;
- a structured worker's activity line changes ("Running go test ./...",
  "Editing main.go"; the vague "Working…", "Thinking…" and "Writing…" are
  not steps): `activity`;
- the worker waits for Luiz (a permission prompt): `prompt`;
- the worker's task ends: `done` or `failed`.

The rule (`ProgressPace`, tested with a fake clock):

- **quiet for the first 10 s** of the job: a quick task gets no update;
- after that, an update only when the latest step **differs from the last
  one spoken**;
- **at most one every 25 s**;
- never on `done`/`failed` (the result follows; an update would only delay
  it), never after the job ended.

The line is worded by Haiku from the step alone (one sentence, no filler
like "still working", no result the step doesn't say), streamed, with a
1.5 s budget, or by a template from the step ("Vita is running go test.").
It is emitted as `voice.progress` (task: the job's task).

The job ends when its result is spoken: the main session's `speak` for that
turn, or, when the main session said the result follows (`wait_for_result`,
below), its next spoken line on its own (the job whose worker just finished
first, else the oldest); after 30 minutes; or when the main session ends.
The server emits `voice.job` (status `done`) then.

Before, the main session had to call `speak` once per voice message, so for
delegated work it said "I've asked vita to do it" right after the
acknowledgment, which was the same thing twice. Now it has
`wait_for_result`: for a message that was acknowledged aloud whose work it
handed on, it ends its turn with that instead of speaking (nothing is read;
the task closes with the note "result follows"; the server emits
`voice.later` first), and speaks the result when the worker's event comes.

### "How's it going?"

While a job is open, a short status question in a conversation is answered
by the server at once, like goodbye: decided from his words (`IsStatusQuestion`:
"how's it going", "any update", "is it done yet", "what's it doing now",
"como está indo", "já terminou"…, with filler and his name, at most 8
words), never pasted to the main session. The answer is the latest step,
worded like a progress update (or "It's only just started, nothing to report
yet."), as a finished task with a `speak`. It counts as the update for the
rate limit. With no job open, the words go to the main session as usual.

### Results and the queue (the app)

- Every line, whatever its kind, goes through the call's one queue, and the
  queue is only read at a pause: a line never cuts the one playing, and
  while Luiz talks it waits until his turn is sent (the existing rules,
  now also for acknowledgments and updates). A line that arrives while the
  microphone has heard nothing yet takes the turn.
- His turn's POST no longer holds the loop: the server returns it only
  after the voice cleanup (up to 1.2 s), and the acknowledgment usually
  comes before that, so it is said at once while the POST is in flight.
  Until a line or the response comes, the call waits as before.
- An **acknowledgment** is dropped if that task's reply already came, or the
  task is stale (barge-in; a turn still in flight across a barge-in is
  stale too).
- An **update** replaces any update still queued, is dropped once any reply
  is queued after it or its job has ended, and is dropped for a stale task.
- **After an acknowledgment the microphone opens again**: the acknowledged
  task no longer keeps the call in "waiting" (an unacknowledged turn still
  does, as before). So he can say "how's it going?" or ask something else
  while the machine works, and the result plays at the next pause. While a
  job is open the call doesn't hang up on the idle limit.
- A task the main session closed with `wait_for_result` gets no "No spoken
  answer came back".
- Barge-in is unchanged: a cut makes acknowledgments and updates of earlier
  tasks stale like their replies; replies to his new turn still play.
- The result's **details** (logs, diffs, lists) go to the screen: the main
  session's `speak` has a `details` field, kept on the task (`details`) and
  shown under the reply in the chat only.

### Written and spoken, and what the chat shows (TN-492)

On the 08:15 call of 2026-12-13 the chat showed more than Luiz heard, and
twice: the main session's notes to itself ("waiting on vita and
atreonova", "atreonova commit info") were spoken and shown as replies,
each channel's full answer sat under its tag, then main's summary repeated
it, and the channel answers read "twenty-six-d-c-e-eight-a".

The notes were `wait_for_result` calls with no acknowledged task running:
a second call in the same voice turn (the first had closed the task) and a
call on a `[switchboard event]` turn. The server used to say such a note
like a reply. Now:

- **A note is never said or shown.** `wait_for_result` with no task of his
  running does nothing but log `voice.later`; on a running task nobody
  acknowledged he hears "I'll tell you when it's done.", never the note.
  The main session also writes nothing for `wait_for_result` on an event
  turn, and its prompt says to end such a turn with no tool call.
- **A status line, not replies.** While channels main sent work to are
  still working, their tags don't show yet; one line at the end of the
  main chat says "Waiting on #vita and #atreonova" and goes as each
  answer arrives.
- **One answer.** Each channel's answer is a card under its tag: open
  while it is the latest item in the chat, folded to one line as soon as
  a newer bubble is below it; a tap opens a folded card. Main's own bubble
  is exactly what was spoken.
- **One message for display and speech.** The server derives speech from
  the visible prose, including inline identifiers and later paragraphs.
  Headings, tables, lists, fenced code, logs and explicit details stay on
  screen. A data-only reply gets a brief cue pointing to the chat.
  The live event and task replay use the same words. Older producers may supply a separate spoken summary. The server
  ignores it. Technical pronunciation happens during synthesis.

The setting `voice_pacing` (on by default; `switchboard settings
voice-pacing on|off`) turns the acknowledgment, the updates and the status
answers off; the main session's tools stay.

### Tests

- Go (`internal/server/pacing_test.go`): the acknowledgment in parallel with
  a slow cleanup and its time with a fake model; `NONE`; the timeout and
  error fallbacks; the guard (no result, no digits, no invented names, the
  conditional exemption) on the fake model's output, and the prompt's rule;
  `ProgressPace` (quiet 10 s, 25 s gap, only on a new step, never on done);
  the job's steps from workers and the updates on a fake clock; the status
  question's words and its answer from the latest step; `wait_for_result`
  and `details` from the outbox.
- iOS (`ios/Tests/PacingTests.swift`): an acknowledgment spoken at once
  (also while his turn's POST is still in flight) and the microphone
  opening after it; a result waiting while Luiz talks and
  while a line plays, then played at the pause; updates replacing each
  other and dropped by a result; stale acknowledgments after a barge-in; no
  "No spoken answer came back" after `wait_for_result`; no idle hang-up
  while a job is open.
- Live, against the real Haiku (`go test -tags live -run TestLivePacing -v
  ./internal/server/`, reads the key file at run time, never prints it):
  on 2026-12-13 the first sentence came in 0.43–0.56 s for four requests
  (one in Portuguese), all passing the guard, and `NONE` for "thanks,
  that's great"; a progress line in 0.46 s.
- On the phone: the real time to the acknowledgment and how the lines feel
  (`docs/manual-checklist/composer.md`, "Pacing").

## Failure situations

Luiz: "my microphone stopped working but it was expecting me to talk, or
I press the button it does not start the recording, or when it is
answering, it stops answering midway through." Each case below is a
test in `ios/Tests/CallFailureTests.swift` (fakes for the microphone,
speaker and server; MicEar's decision and the engine's retries as pure
functions), and a step to try on the phone in
`docs/manual-checklist/composer.md`, "Failure situations".

**The microphone or the recognizer fails.** A listen now ends one of
four ways: words, a quiet room (`silence`), stopped (`cancelled`), or
`failed` with a reason. MicEar reports a failure when the recognizer
isn't available, when it ends with an error that isn't just "nothing
said" (1110 no speech, 216/301 cancelled, 203 retry are quiet), or when
the microphone has delivered no buffer at all for 2 s (the engine or its
tap is dead: it also reactivates the session and restarts the engine).
The first failure displays a message above the bar. The call retries after
one second and plays a single problem tone on the second consecutive failure.
The next successful listen clears the error. If recognition stops mid-sentence,
the words so far are kept.

**Silent Bluetooth microphone.** At startup, a headset can deliver buffers
whose levels never rise above the meter floor (−55 dB). After three seconds
without a signal or words, the call tries the iPhone microphone once and
asks you to repeat. No buffers at all trigger the switch after two seconds.
An initial quiet pause can also trigger this switch. The call requests A2DP
playback on the earbuds. Voice interruption stays available on that route. The next call tries the normal route again.
Diagnostics include `asr.mic_fallback`, `asr.mic_fallback_failed`,
`asr.no_signal` and `asr.no_words`.

**AirPods in or out, a configuration change.** The engine restart now
tells the call (`audioRestarted`): a listen that has heard nothing yet is
replaced by a fresh recognition request (the old one was opened on the
old input format and may never hear again), with no new tone; a listen
with words in it ends on its own pause, so nothing he said is lost; a
reply plays on. When the input has no format yet (mid-switch) or the
engine won't start, the restart is tried again after 0.25, 0.5, 1, 2, 2,
2 s, then given up.

**A phone call, Siri, another app.** Decision: **an interruption pauses
the call, separately from his own mute.** It begins: a reply being read
is cut and put back at the front of the queue, to be **read again from
the start** when the interruption ends (a reply resumed mid-word after a
phone call would make no sense); a listen is closed; nothing is read or
heard while it lasts (the orb shows muted), and replies that arrive wait.
It ends: the session is reactivated, the engine restarted, and the call
goes on (a "your turn" tone if it was listening). iOS doesn't always send
the end (a call answered and hung up, Siri dismissed with the app
behind), so the app coming back to the front counts as the end. The end
of an interruption never unmutes him if he had muted himself, and an end
with no begin changes nothing.

**A reply never reported as finished.** The engine reports a reply's
end when its last buffer has played. If the engine stalls for good, that
never came and the call sat on "speaking": now the call goes on once the
reply should have finished, plus 5 s.

**A reply whose task end never comes.** `speak` finishes its task on the
server, so a reply now closes its task in the call too. Before, if the
event stream dropped after the reply (the resync brings the reply, not
`task.done`), the task stayed open and the call waited with the
microphone closed for good.

**Starting.** Decision: **a tap while a conversation is starting does
nothing; a stop while it is starting cancels it; a start right after one
ended starts a fresh one.** Before, a second start during the permission
prompts or the audio start built a second call with a second engine on
the same microphone (the first one orphaned, never stopped), and a call
that had ended but wasn't cleared yet made the button do nothing. The
call's own problems ("Reconnecting to the server…", "Can't hear you")
are now shown above the bar, not only the start's.

**Dictation during a conversation.** Decision: **while a conversation
is on, dictation is refused** ("You're in a voice conversation: just say
it there.") and the other screens' composers don't show the voice button
(the voice row is the way back). Dictation sets its own audio mode and,
when done, switches the audio session off: under a running conversation,
that left its microphone dead while it showed listening. Dictation before
and after a conversation works as always.

**Ruled out (by reading the code, and tests that pass as they are).** A
listen that never returns: MicEar polls every 100 ms and always ends at
its 45 s window. A new reply cutting the one playing: it is queued. The
stale-reply rule dropping the reply to his newest turn: it isn't, even
when that reply arrives before his turn has been sent. The 4 s render
watchdog: it fires only when nothing at all was rendered, and then the
synthesizer reads the reply itself. A tap on the field while a reply is
read still cuts it, on purpose.

## Approving starts by voice

A worker start the main session asks for waits for Luiz (the setting
`main_starts_workers = ask`). In a call the app says "The main session
wants to start opencode for <name>, in <folder>. Say allow or deny." and
takes only the exact words allow / approve / permitir / aprovar or deny /
negar ("allow" is the word the main session tells him too; bare "yes" is
too easy to pick up from the room). Anything else he says there is his
turn: it is sent to the main session like any other (TN-495; a task he gave
with the start used to be dropped), and the server still takes a short
"allow" there as approval. The start stays on the screen. `start_worker`
takes the task too, sent to the new worker as its first message and queued
until the start is approved (a denied start fails it). The answer goes through the owner API with
`?prompt=start`: the server refuses it if the session now waits on another
prompt, so a late "approve" can never answer a worker's own permission
question. The main session itself still cannot approve anything. A tap on Allow or
Deny while the call asks ends the question at once: its listen stops and
nothing more is said about it (TN-497). A reply that came in while a start
waited and talks about approving ("tap Allow or say allow") is dropped from
the queue once that start is answered, by tap or by voice: it would be read
after the fact (TN-496). It stays in the chat.

The main session's screen also shows these pending starts with Approve /
Deny (before, they only showed on the new worker's own screen).

## Answering worker permissions by voice

Codex, Claude Code and opencode publish permission cards on the worker.
The owner's call reads each pending request in turn, including after
reconnecting. Say "allow" or "deny" to answer the specific request just
read. A tap on another card leaves the current question open. Task calls
only include workers in the task's channel. Outside a spoken question,
a short decision sent to main can answer a single unambiguous non-channel
worker request. Bare "yes" and "sim" cannot grant worker permissions.

## Ending the call

Say “end the call”, “we can finish the call”, “hang up” or “podemos
encerrar a chamada”. The phone checks the whole utterance before sending
a turn or answering a permission request. These phrases also work after
interrupting a spoken reply. Ending the call leaves work and approvals
untouched. You can also tap the red button.

A short ambiguous transcript like “we can’t finish the call” prompts you
to say “end the call” explicitly. Saying “thank you” on its own earns a
brief acknowledgment and leaves the call open. Neither case should produce
a project recap.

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
profile. Ending the conversation never stops work. "Let's finish the
call", "you can hang up" and "pode encerrar" count as goodbyes too. When
he asks to end it in words the rule misses, the main session's `end_call`
tool has the server do the same for the conversation that turn came from
(TN-503). The rule, the line's rules and the events are in
docs/contract.md, "Voice goodbye".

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
  volume), `.defaultToSpeaker`, `.allowBluetoothA2DP`, and with barge-in on
  `.allowBluetoothHFP` too; where the sound goes is below. With barge-in
  on, the engine's input node has voice processing (echo cancellation) on;
  see Barge-in. The input tap is installed once; a lock-guarded
  gate decides which recognition request gets the buffers. Restarting
  input between turns fails in the background, so it isn't done.
- The tones are synthesized and played by a player node on the same engine
  (system sounds follow the ringer switch).
- AirPods in or out (`AVAudioEngineConfigurationChange`, and the route
  change below) reinstall the tap and give the listen a fresh request; an
  interruption (a phone call, Siri) pauses the call until it ends (see
  Failure situations), and its end applies the whole configuration again.
- Background audio (`UIBackgroundModes: audio`) keeps the call going with
  the screen locked; the screen doesn't dim while the call screen is shown.
- Apple handles live recognition on-device when supported. With **Access →
  Use host recognition** enabled, the iPhone also sends completed clips to
  the paired host for [final transcription](host-recognition.md).
- Each listen's request carries the project's word list as
  `contextualStrings`, from the phone's cache, never waited for; a new
  list counts from the next listen (docs/vocab.md).

### Audio: where the sound goes (TN-491)

Choose **Access → Microphone** for calls and dictation. During a call,
hold the mute button and choose **Microphone**. An empty listen restarts
on the new input. A reply or a turn with recognized words finishes first.
Dictation picks up the choice on the next recording.

The preference selects a type of input. iOS supplies the first matching
device. Choices include Automatic, iPhone, Bluetooth, wired headset and USB.
If a preferred external mic is missing, the app requests the phone mic
and retains the preference. Bluetooth input can be selected even with
barge-in off. Choosing the phone mic with Bluetooth playback disables
barge-in while the two routes are separate.

The original bug: with Bluetooth earbuds connected, the call played on the phone's
speaker. The session allowed Bluetooth only as A2DP (output only, no
microphone). Turning on voice processing (barge-in's echo cancellation)
needs input and output on one device, which A2DP can't give, so iOS
reconfigured the route (`audio.route` `config_change`, then
`category_change`) to the built-in microphone and, because of
`.defaultToSpeaker`, the loudspeaker, for the rest of the call.

**Automatic.** The configuration is a pure function of the ports there are
(`AudioRoute.plan`, `AudioRoute.swift`), applied by `AudioRouter`:

- Always `.playAndRecord`, mode `.default`, and never
  `overrideOutputAudioPort(.speaker)`. `.defaultToSpeaker` stays: it only
  chooses the loudspeaker over the earpiece when nothing is connected; a
  headset still wins.
- **Barge-in on, Bluetooth earbuds with a microphone:** the category also
  allows Bluetooth HFP, and the earbuds' HFP microphone is the preferred
  input, so the output follows to them. Echo cancellation keeps working
  on the earbuds and so does barge-in. The price is HFP's narrower sound
  (wide-band on current earbuds), accepted: speech, not music, and the
  call's recognizer runs at 16 kHz anyway.
- **Barge-in off:** no HFP. The earbuds play in A2DP (full quality) and the
  phone's microphone listens; nothing needs the earbuds' microphone.
- **Bluetooth output with no microphone (A2DP only), barge-in on:** voice
  processing stays off for that call, or it would move the sound to the
  speaker the same way. The recognition probe stays available on A2DP.
- **Wired headset:** its microphone; wired headphones without one: the
  phone's microphone. Voice processing as the setting says.
- **Nothing connected:** the loudspeaker and the phone's microphone.

**Mid-call.** `AVAudioSession.routeChangeNotification`: for
`newDeviceAvailable` and `oldDeviceUnavailable` the router decides again
for the new ports, sets the preferred input, and restarts the engine
(`restartEngine`: tap back on with the new format, players playing again).
The session stays active and the call isn't restarted. Any other reason
(the category, voice processing reconfiguring the route, our own changes)
only puts back a preferred input that drifted from the plan; an unchanged
route touches nothing, so the router's own changes can't loop. When a device
change requires different voice processing, the app stops the engine, applies
the new setting, and restarts capture with the new format. If a reply was
playing, the synthesizer replays it on the new route. Barge-in is available
whenever the active route supports echo cancellation.
`restartEngine` (the "Connecting" fix) never touches the session, so it
can't lose the route; `recover` (after an interruption) applies the whole
configuration again instead of only reactivating the session.

**Diagnostics.** Every decision is an `audio.session` event: the session
(category, mode, route) plus `output` (`bluetooth_hfp`, `bluetooth_a2dp`,
`wired`, `speaker`), `why`, `preferred_input`, `voice_processing`, the
options, and `trigger` (`start`, `recover`, or the route change's reason).
The `audio.route` events show each route the system actually took.

## Code

- `Call.swift`: `CallController`, the loop above, behind three small
  interfaces: `Ear` (listen for one utterance), `Mouth` (say, tones) and
  `Line` (the server's events, send, answer a start).
- `CallAudio.swift`: the engine and gate, `MicEar`, `SpeechMouth`, and
  `ScriptEar` (tests).
- `CallLine.swift`: `ServerLine`, the event stream turned into call events.
- `CallView.swift`: the call screen (phone button on the main session).
- `BargeIn.swift`: talking over a reply (see Barge-in).
- `AudioRoute.swift`: the audio session's configuration (`AudioRoute.plan`)
  and its route-change handling (`AudioRouter`), behind
  `AudioSessionControl`; `ios/Tests/AudioRouteTests.swift` tests both with
  a fake session.
- `Vocab.swift`: the recognizer's word list, cached per target
  (docs/vocab.md); `MicEar.hints` reads it at each listen.
- `internal/server/pacing.go`: the acknowledgment, the jobs and their
  updates, "how's it going?" (see Pacing); `ios/Tests/PacingTests.swift`
  and `internal/server/pacing_test.go`.
- `ios/Tests/CallTests.swift`: the controller with fakes (`make ios-test`),
  goodbye included (`GoodbyeCallTests`).
- `ios/Tests/CallFailureTests.swift`: failure situations (see above).
- `ios/Tests/BargeInTests.swift`: the detector, the word rule and the
  barge-in turn, with made-up levels, a fake probe's words and a fake
  clock.

## Testing

- `make ios-test`: two-turn conversation; an unprompted reply taking a quiet
  microphone; a reply waiting while Luiz talks; no double reading; a turn
  with no reply; a busy main session keeping the mic closed; approving by
  voice; only exact words approving; "end call"; silence until the idle
  limit; a failed send. Barge-in: loudness alone, filler and the reply's
  own words never cut; two real words do, and cut the queue and open the
  microphone with no tone, handing the probe's audio to the turn; a probe
  times out or ends on quiet and re-arms; shorter bursts, quiet levels,
  the first 300 ms of a reply, a muted call and the setting off don't
  start one; a reply arriving mid-barge-in waits; with three replies
  pending, a cut drops the queued ones and the late ones, reads only the
  reply to his new turn, and sends that turn with `interrupted`.
- `AudioRouteTests`: the configuration for earbuds (HFP with barge-in,
  A2DP without), A2DP-only headphones, wired, nothing; earbuds connected
  and disconnected mid-call; a configuration change putting back only what
  drifted.
- Echo cancellation and earbuds can only be checked on the iPhone:
  `docs/manual-checklist/composer.md`, "Barge-in" and "Earbuds".
- `SB_CALL_SAY="first|second|end call"`: the composer starts a silent test
  call with scripted turns against the paired server. The test uses neither
  the microphone nor audio playback.
- `SB_CALL_FILES=tmp/q1.aiff,…`: recorded questions fed through the real
  gate and recognizer at real-time pace (on the iPhone; copy them with
  `xcrun devicectl device copy to --domain-type appDataContainer`).

## Not in this step

CallKit (the system call UI on the
lock screen), notifications outside a call, replies read sentence by
sentence as they stream.
