# Manual checklist: sessions

What to tap on the iPhone and what you should see. Sample flags (set in the
Xcode scheme or with `SIMCTL_CHILD_…` on a simulator): `SB_SAMPLE_SESSIONS=1`
fills the Sessions cover, `SB_SAMPLE_NATIVE=1` shows the native transcript
on every session page, `SB_OPEN=sample-3` opens a session at launch.

## Sessions cover
- [ ] Tap the laptop button in the tab bar. The cover shows ×, "Sessions", ⟳ as
      glass circles, then the "+ New session" capsule.
- [ ] Before the list arrives a small grey spinner sits under the capsule.
- [ ] Section labels ("Needs input", "Your turn") are regular-weight grey, not bold.
- [ ] Each row: the blue `</>` tile lines up with the first title line (also on
      2-line titles); unread rows have a small dark-orange dot on the tile's
      corner and a bold title; the subtitle is small ("Stopped 12 min ago · folder").
- [ ] The chevrons are grey and sit a little in from the card's right edge.
- [ ] Tap ⟳: it spins once and the list reloads.
- [ ] Tap ×: the cover goes away.
- [ ] (Once AppShell uses `sessionsCover`) the cover slides up with a slight
      settle and the chat behind dims a little but doesn't shrink.

## New session sheet
- [ ] Tap "+ New session". A sheet with Cancel / New session / Start comes up at
      half height. Start is grey.
- [ ] Tap the Name field: the sheet grows to full height. Type the name of a
      session that is already running: the caption turns red and says so.
- [ ] Tap Folder: a folder list is pushed inside the sheet. Pick one: back to the
      form, the folder's name shows, and Start lights up.
- [ ] Agent opens a menu of the server's worker agents.
- [ ] With no machines set up on the server there is **no Machine row**.
      With machines, a Machine row sits above Folder ("This server"); picking a
      machine clears the folder and the folder list shows that machine's folders.
- [ ] Tap Start: a spinner in the Start pill, then the sheet closes and the new
      session's page opens.

## Session page (any session)
- [ ] Header: ‹ and … are glass circles; the title is a little smaller (16)
      than before; under it the laptop glyph with a green dot and the folder;
      a thin line under the header, nothing else.
- [ ] While the agent works the subtitle adds " · Working" and the composer
      shows a ■ on the right. Tap ■: the agent stops (its terminal gets the
      interrupt keys).
- [ ] What you sent shows as a dark card on the left (not an orange bubble).
      No "Working…" line under it.
- [ ] Composer: tap + → the Add to chat sheet. Tap the mic → it turns into a
      moving waveform and what you say lands in the field; tap again to stop;
      ↑ sends it (as voice).
- [ ] Type something: a white ↑ disc appears on the right (the ■ hides while
      there is text).
- [ ] Scroll up: a round ↓ button appears above the composer; tap it to go back
      to the end.
- [ ] … → More (a little taller sheet). Background tasks → the panel opens full
      height: "× Background tasks", "Nothing running in the background" on a
      terminal session. × closes it.

## Native session (SB_SAMPLE_NATIVE=1, SB_OPEN=sample-3)
- [ ] The subtitle reads "2 running ⌄". Inbound card at the top with
      "Switchboard #switchboard" above it, 7 lines then "Show more".
- [ ] Rows: "Used ReadNotifications ›", "general-purpose helper sent a message ›",
      ">_ Ran git merge …", a "1 helper / Running 4m 50s / ■" card whose timer
      ticks, "Ran 2 commands ›", a dark red "Failed · Ran python3 …" pill,
      "Running go test ./internal/…" shimmering.
- [ ] Tap a "helper sent a message" row: the message opens under it; tap again closes.
- [ ] Tap "Ran git merge …": the Bash sheet at half height, Command with the
      string in green and `echo` in orange, Output; ⧉ copies. Drag it up to full
      height, then down to close.
- [ ] Tap "Ran 2 commands": a list of the two commands; each opens its sheet.
- [ ] Tap "2 running ⌄": the panel grows out of the subtitle with a visible
      bounce: title, "2 running ⌃", "mymac · Working" (mymac underlined),
      a card per helper with its row, and "npm run dev · Done".
- [ ] Tap "Build New channel sheet · Running": the panel grows to full height
      with ‹ Details ×, Now (top line shimmering), Steps 49 with "+860" in green,
      Prompt with Show more. ‹ goes back to the list.
- [ ] Pull the panel down a little and let go: it springs back. Pull it far
      (past ~120 pt): it opens as Background tasks.
- [ ] Tap "2 running ⌃" (or swipe the panel up): it shrinks back into the
      subtitle without bouncing.
- [ ] Tap "mymac": the Details sheet with the laptop, "mymac", "● On",
      the two segments and the working sessions.
