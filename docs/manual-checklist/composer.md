# Manual checklist: composer and voice mode

What to tap on the iPhone and what you should see. Specs:
`docs/design/composer.md` (its "Decisions for the rebuild" section covers
what the video didn't show).

## The bar

- [ ] **Everything, idle.** The bar is Liquid Glass (dark, lit rim along the
      top and bottom, no shadow): + · "Message Switchboard" · mic · white
      voice button. The page is black from just above the bar down.
- [ ] **Tap the field.** The keyboard comes up and the bar rides on it with
      8 pt side margins and 8 pt above the keyboard; the caret is warm grey,
      not orange.
- [ ] **Type one letter.** The bar grows into a 98 pt panel (text on its own
      line, + · mic · ↑ below) in ≈0.2 s with no bounce; ↑ replaces the voice
      button. Delete it: the panel collapses back, the voice button returns.
- [ ] **A channel.** Open a channel from the sidebar: its composer also has
      the white voice button.

## Dictation

- [ ] **Tap the mic.** The keyboard drops, the dictation panel rises; for a
      moment ↑ is dark grey and there is no hint, then (≈0.3 s) the "Say
      “okay send” to send" pill fades in and ↑ turns white.
- [ ] **Speak.** Words appear in a dim grey; the waveform scrolls left
      steadily (about two seconds to cross), quiet moments are dots, loud
      ones white pills that grow in, and the left end tapers.
- [ ] **Tap ■.** × turns into ✳, ↑ greys, the waveform fades, then the
      panel shrinks to the typed-text layout and the words turn white.
- [ ] **Tap × on the hint.** The hint fades out.
- [ ] **Tap × (left disc).** Dictation is cancelled and the field restored.

## Voice conversation (Everything)

- [ ] **Tap the voice button.** It greys for a quarter second. Then the
      × disc buds off the bar's right end and the mic disc a beat later;
      the field shrinks, the + and placeholder don't move.
- [ ] **The orb.** A small dim disc rises from behind the bar, pops to full
      size in two jumps, and a white line draws in left to right;
      "Connecting…" (grey, letter-spaced) fades in under it and out when
      connected. The drawing jitters at a slow, hand-drawn rate, never a
      smooth 60 fps wobble.
- [ ] **Talk.** 15 white pills across the dim orb, the middle ones jumping
      with your voice.
- [ ] **Stop talking.** The line goes flat and the orb starts turning orange
      slowly (≈1.5 s) before the reply is heard.
- [ ] **The reply.** The orb is bright orange and a little larger, with a
      tall looping wave inside it that follows the voice; flat outside.
      After it, the orb fades back to dim over ≈1.7 s.
- [ ] **Mute.** Tap the mic disc: it swells, and the glyph swaps to a
      slashed mic. Tap again to unmute.
- [ ] **End.** Tap ×: the disc swells and lightens, the orb flies up and
      vanishes, the discs merge back into the bar, the voice button fades
      in. Nothing appears above the bar afterwards (no "Conversation
      ended" row, no 👍 / 👎).

## Voice conversation in a channel

- [ ] Open a test channel and start a call. The channel stays selected and
  the composer shows “Talking to #channel”. Speak a short message and check
  that the turn and reply appear in that channel.
- [ ] During the call, open Everything or another channel. The voice row
  returns to the original channel when tapped. Send another turn while
  browsing and check that it also reaches the original channel.
- [ ] Stop the test channel’s worker during a turn. Check that the call
  reports the failure and that Everything and other workers receive no turn.

## Barge-in (talking over a reply)

Only the iPhone can show this: the Simulator has no echo canceller or
working recognition. Spec: `docs/voice-call.md`, "Barge-in". Run each with
the phone's speaker first, then with AirPods. If one goes wrong, the Xcode
console (or Console.app, filter `switchboard`) shows `call: barge-in
("…")` with the words when it cuts, `call: not a barge-in ("…")` when a
probe heard only filler or echo, and `no echo cancellation, so no
barge-in` when the audio refused it. Only recognised words cut a reply,
never noise.

- [ ] **The setting.** In a conversation, long-press the mic disc: a menu
      with "Interrupt by talking", on. A plain tap still mutes.
- [ ] **Loudness.** Ask something with a long answer ("explain what each
      worker is doing"). The reply is clear and not much quieter than
      before (voice processing plays a little lower); the orb's wave
      follows it.
- [ ] **It doesn't cut itself.** Let a long reply play to the end on the
      speaker at full volume, phone on the table, without talking: it is
      never cut, and the "your turn" tone plays after it. Again with the
      phone propped facing a wall a hand away (the strongest echo): the
      phone's own voice never cuts it.
- [ ] **Talk over it.** A few words into a long reply, say "wait, stop"
      at a normal voice. The reply keeps playing at its normal volume for
      a moment, then stops (within about a second); no tone plays. Again
      with a sentence ("wait, use the other branch"): the orb goes from the bright
      wave to the dim pills that follow your voice, fading to dim over
      ≈1.5 s; your words appear in the field, **including the first
      ones** ("wait"), and are sent when you pause.
- [ ] **The conversation goes on.** The main session answers the new turn
      and the answer is read as usual; the rest of the cut reply is not
      read.
- [ ] **Only the latest is read.** Ask three things in a row, each while
      the main session is still working ("check the build", tap, "and the
      tests", tap, "and the docs"). When the first answer starts, say
      "wait, just tell me the latest". The other two answers are never
      read aloud, even when they come later (they are in the chat as
      text); only the answer to your new turn is read, and it may mention
      something important from the ones you missed. In the chat, that turn
      is your words alone, with no note.
- [ ] **Noise never cuts it.** During one long reply, each of these, and
      the reply plays to the end: rub or tap the phone and the table near
      the microphone for a few seconds; cough (once, then several times);
      "mm", "uh", "hmm"; the TV (or a video on another device) talking at
      normal volume a couple of metres away. Nothing about the reply
      changes, not even its volume.
- [ ] **Muted.** Mute, then talk over a reply: it carries on.
- [ ] **Off.** Long-press the mic disc and turn "Interrupt by talking"
      off: talking over the next reply doesn't cut it. End the
      conversation and start a new one: still off, and replies are as
      loud as before barge-in existed. Turn it back on, start a new
      conversation, and talking over a reply cuts it again.
- [ ] **AirPods.** With AirPods in, talk over a reply: it stops and your
      words are heard. Take an AirPod out and put it back mid-reply: the
      conversation keeps going and barge-in still works.
- [ ] **Locked screen.** Lock the phone during a reply and talk over it:
      it stops and your turn is sent.

## Earbuds: where the call's sound goes (TN-491)

Only the iPhone can show this. Spec: `docs/voice-call.md`, "Audio: where
the sound goes". Bluetooth earbuds (the soundcore Liberty 5 Pro, or
AirPods) and, if there is one, a wired headset. After each check, `switchboard
diag` shows an `audio.session` event with `output` (`bluetooth_hfp`,
`bluetooth_a2dp`, `wired`, `speaker`), `why` and `trigger`, and the
`audio.route` events show the route (`… → soundcore Liberty 5 Pro
(BluetoothHFP)`); never `→ Speaker (Speaker)` while earbuds are connected.

- [ ] **Start with earbuds.** Earbuds connected, barge-in on, start a
      conversation: the tones and every reply play in the earbuds, nothing
      from the phone's speaker, from the first tone to the end of the call.
      Talk over a reply: it stops, your words are heard (the earbuds'
      microphone). The sound is a bit narrower than music (a headset call),
      that is expected.
- [ ] **Barge-in off.** Long-press the mic disc, turn "Interrupt by
      talking" off, start a new conversation: replies play in the earbuds
      at full (music) quality; the phone's microphone hears you.
- [ ] **Connect mid-call.** Start a conversation with the earbuds in their
      case (the speaker plays). Take them out and put them in mid-reply:
      within a second or two the sound moves to them, the call goes on (no
      "Connecting", no restart), and your next turn is heard.
- [ ] **Disconnect mid-call.** With the earbuds playing, put them back in
      the case mid-reply: the sound moves to the phone's loudspeaker (not
      the earpiece), the call goes on, your next turn is heard, and barge-in
      still works.
- [ ] **No earbuds.** Bluetooth off: the call plays on the loudspeaker,
      as before, and barge-in works.
- [ ] **Wired** (if a headset is at hand). Plug it in mid-call: the sound
      moves to it and its microphone hears you; unplug: back to the
      loudspeaker.
- [ ] **After the call.** End the call and play music: it plays in the
      earbuds, in full quality.

## Pacing (acknowledgment, updates, results)

Spec: `docs/voice-call.md`, "Pacing". Needs the server and the main
session's image from the same build. `switchboard diag --since 10m`
shows `srv.voice.ack ms=…` (the server's part) and `call.say kind=ack
since_send_ms=…` (send to sound) for each.

- [ ] **Instant.** In a conversation, "check if the vita project is
      working". A short line that names it ("On it, I'll check whether
      the vita project is working.") starts about half a second after the
      "sent" tone, before the main session has done anything, and the
      "your turn" tone follows it. It never says how it went.
- [ ] **Not for small talk.** "Thanks, that's great": no acknowledgment;
      the main session answers as before.
- [ ] **Talk while it works.** Right after the acknowledgment, ask
      something else, or say "how's it going?": the answer is the latest
      step ("Vita is running the tests."), at once.
- [ ] **Updates.** Ask for something that takes a minute or more ("run the
      whole test suite on vita"). Nothing for the first ten seconds; then
      a short line only when something real changes (the worker starts,
      starts running the tests, asks for approval), never two within
      about 25 seconds, never "still working".
- [ ] **Never cut in.** While it works, start a long sentence: the result
      (or an update) never plays over you; it comes at your next pause,
      after your turn is sent. A result that comes while another line
      plays waits for it to end.
- [ ] **The result.** Short: the answer in one or two sentences, then a
      next step only when there is an obvious one ("Want me to fix
      those?"). The logs or errors are in the chat under the reply, not
      read aloud. The main session didn't say "I've asked vita to do it"
      after the acknowledgment.
- [ ] **Off.** `switchboard settings voice-pacing off`: no
      acknowledgment, no updates, "how's it going?" goes to the main
      session; on again restores them.

## Failure situations

Spec: `docs/voice-call.md`, "Failure situations". In each, the
conversation should carry on by itself, with nothing to tap. If one goes
wrong, note the time and run `switchboard diag` for the timeline.

- [ ] **A phone call mid-reply.** Ask something with a long answer and
      have someone call you while it is read. The reply stops at once and
      the orb shows muted. Decline the call (once), and once answer it
      and hang up: the reply is read again from the start, then the "your
      turn" tone, and it hears you.
- [ ] **A phone call mid-listen.** Same, while it waits for you to talk:
      after the call, the tone, and it hears you.
- [ ] **Siri.** Mid-listen, then mid-reply, hold the side button for Siri
      and dismiss it: as for a phone call.
- [ ] **AirPods mid-listen.** While it listens, put AirPods in; talk:
      it hears you through them. Take them out; talk: it hears you through
      the phone. Do it again while you are mid-sentence: your sentence is
      sent whole.
- [ ] **AirPods mid-reply.** Put them in or take them out during a reply:
      the reply carries on (moving to the new output) and ends normally.
- [ ] **A long silence.** Say nothing for over a minute (two or three):
      the orb keeps listening, no tones, no red text; then speak: it hears
      you at once.
- [ ] **Hearing problems are shown.** Turn on Airplane Mode with a
      language that has no on-device recognition (or turn off Siri &
      Dictation): within a few seconds "Can't hear you: …" in red above
      the bar and one low tone; turn it back: the text goes away and it
      hears you.
- [ ] **Double tap.** Double-tap the white voice button quickly: one
      conversation starts (one orb, replies read once, not twice).
- [ ] **Start, end, start.** Start a conversation and end it with × as
      soon as the bar appears; start again at once: it connects and hears
      you.
- [ ] **Dictation, then conversation, then dictation.** Dictate a message
      with the mic and send it; start a conversation and talk; end it;
      dictate again: each works.
- [ ] **Dictation during a conversation.** With a conversation on, open a
      session page: its composer has no white voice button, and tapping its
      mic shows "You're in a voice conversation: just say it there."; back
      on the main chat, the conversation still hears you.
- [ ] **Offline.** Turn on Airplane Mode mid-conversation: "Reconnecting
      to the server…" shows above the bar; turn it off: it goes away.

## Add to chat

- [ ] **Tap +.** A floating sheet at the medium detent: grabber, glass ×
      disc, "Add to chat" in white, "Photos" in grey. The strip shows a
      spinner and "Loading…" briefly, then photos that run off the right
      edge and scroll sideways.
- [ ] Camera / Add files card, then Plugins / Skills / New session with grey
      chevrons; grey icons, hairline dividers that start under the labels.
- [ ] **Drag up**: the sheet goes to full height; **down**: back to medium.
      **×**: it closes.
- [ ] **Plugins / Skills / New session** push sample lists in the same
      style.
