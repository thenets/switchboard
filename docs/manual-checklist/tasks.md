# Manual checklist: Tasks and Make

What to tap on the iPhone and what you should see. Specs:
`docs/design/tasks.md` (§9 has the decisions the video doesn't show).

## Tasks tab

1. **Open Tasks.** "All channels ⌄" in 20 pt medium. The search and filter
   glyphs are small and light grey. The section headers ("Important · 2 ⌄")
   are grey, 16 pt, with a small chevron.
2. **Rows.** Titles are 16 medium and fade out at the right, with no "…".
   The time ("8h") and the subtitle are 14 pt. "Ready for review" is green.
   The ready ring has a small gap just left of 12 o'clock and does not turn.
3. **Pick one channel** in the "All channels" menu. The label shows the
   channel's own icon in its colour and the bare name, with no "#".
4. **Empty state.** Pick a channel with no tasks. You see a dashed rounded
   box with a sketch of a page with a flag, "No tasks yet", "Tasks
   Switchboard takes on for you will show up here." and an outline "Add a
   task" button, with no section headers. Tap the button: the "Add a task…"
   field gets focus and the keyboard comes up.
5. **Sort menu.** Tap the filter glyph (≡). "Newest first" has a ✓. Tap
   "Oldest first": the rows reorder smoothly. Open the menu again: the ✓ is
   on "Oldest first". "Open all sections" and "Close all sections" work.
6. **Sections.** Tap a header to open or close it: rows fade in place with
   no slide from the top. In Suggested, "Show 1 more" (grey) shows the last
   row.
7. **Schedule menu.** Tap a Scheduled row. You get a menu headed by its
   cadence, with Pause and Delete…
   - Tap **Pause**. The clock becomes a pause icon and the subtitle reads
     "Every … · paused". On the Mac, `switchboard schedules` shows it paused.
   - Tap the row again and tap **Resume**. The clock and "next run …" come
     back.
   - Tap **Delete…**. A confirmation asks "Delete this schedule?". Tap
     "Delete schedule": the row goes. Cancel leaves it as it was.
   - A long press on the row shows the same items.
8. **Dictation.** Tap the white mic disc in "Add a task…". The placeholder
   reads "Listening…", a small waveform moves left of the disc, and the
   disc shows ■. Speak: your words appear in a softer grey. Stop talking (or
   tap ■): the words turn white and stay in the field. With one channel
   chosen, Return sends the task to that channel.
9. **The field is glass.** On iOS 26 the "Add a task…" capsule is Liquid
   Glass, and the rows show through it as you scroll.

## Task page

10. **Open a task.** Tap a row. The page grows out of that row (a zoom, not
    a slide from the right). ‹ shrinks it back into the row. Swiping down
    from the top of the page does the same.
11. **Header.** ‹ (50 pt) and ✓ (52 pt) are glass circles. The pill is glass
    and grows to three lines: the title, the status line, and "N updates".
12. **Transcript.** Grey skeleton bars, then the cards fade in quickly.
13. **Task page sheet.** Tap the pill. The sheet rises to about three
    quarters of the screen, dark #151515, with system corners. The title is
    20 semibold. ⟳ is a bare small glyph; … and × are dark circles. The
    steps have small icons: a grey disc with a check for done, a green ring
    for the current step, and a dashed ring for pending. The heading is
    "What <agent> is doing" (for example "What opencode is doing") for a
    channel task. A wavy grey line divides the steps from the updates. Each
    update has a small grey dot. Drag the sheet up to full height, and down
    to dismiss it.
