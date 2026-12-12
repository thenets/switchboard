# Manual checklist: chat and floating cards

On the iPhone, paired with the real server. Design: `docs/design/chat.md`
(decisions in §7.5).

## Main chat ("Everything")

- [ ] Reply cards hug short text ("Got it, starting…" is not full width);
  long replies wrap at the full column, 16 pt text with roomy 23 pt lines.
- [ ] Your bubbles are deep orange on the right, flush with the cards' right
  edge. Two messages in a row: the corners where they meet are small (6 pt).
- [ ] A message you said in voice mode starts with a small waveform glyph,
  and so does its reply.
- [ ] Work routed to a channel sits under "▣ #name ›" (orange icon, thin
  orange outline, orange hook down into the card). Tap it: that channel opens.
- [ ] A worker asking to start, or main waiting on a prompt: grey hook,
  "◯ title · Needs input", a card with a short summary (at most 200
  characters, not the raw screen), then "↳ Allow / ↳ Deny" chips. Chips grow
  slightly when pressed.
- [ ] A channel main asked to create: "New channel #x? · Needs input", card,
  "Create it / Not yet". Both answers still work.
- [ ] Scroll up: a round glass ↓ appears at the bottom right; tap it to go
  back down. New messages while at the bottom appear at once, no slide.

## Channel chat

- [ ] Bubbles take the channel's colour, deepened (dednets: dark pink).
- [ ] "◁ Sent to opencode · **title** ›": tap it → a Details sheet (×,
  "Details", the session title, the message as sent, folder · agent · time,
  white "Open session"). Open session: the sheet goes, then the session page.
- [ ] A waiting task with no reply yet shows the summary card under its
  needs row.
- [ ] A link to a session in a reply has a speech-bubble icon before it and
  an orange dot after it while that session waits (blue while it works).
  Tapping it opens the session.

## Floating card

- [ ] The card sits under the header at the top right, 16 pt from the edge
  (lower on the main chat than on a channel); switching between them, it
  glides to its new height.
- [ ] Needs-you card: orange frame slowly pulsing (≈2 s), "× Needs you /
  Answer", the session's conversation as tiny prose (bold and code visible),
  last lines at the bottom, chip "<> title".
- [ ] A working session in front: dark card, preview from the top, chip
  "<> title / Working · 4:12" with the time counting, ■ at the chip's right,
  orange "1" badge at the top-right corner when another session needs you.
- [ ] Tap ■: "Stop <title>?" asks first. Stop: a channel's session ends (its
  task fails "stopped by Luiz"); a main worker's turn is interrupted.
- [ ] Two or more sessions: ‹ › discs on the card's sides. Tap ›: the card
  behind slides out to the right, then comes to the front while the other
  drops back; the badge fades out and back in.
- [ ] × tucks the card: it slides right until a 26 pt orange strip with ‹ and
  the count is left (orange face fades in while it slides). Tap the strip: it
  slides back with a small overshoot.
- [ ] Drag the card: it follows the finger, snaps to the nearer side; flung
  past a side it tucks.
- [ ] Hold the card: it lifts slightly, then grows from its own place into a
  large card in the middle over a blurred chat; title and "Answer" (or
  "Working · 4:12" and a Stop button) under it, Close. Close: it shrinks back.
- [ ] Tap the card: the session page opens (not the terminal).

## Channel pill menu (after the top bar wraps its pill, see report)

- [ ] Tap the channel's pill: "Merge into <folder>" (and "Stop" while busy).
  Merge asks first, then shows the server's answer or its error.
