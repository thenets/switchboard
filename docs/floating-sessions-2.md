# Floating sessions, step 2: move, shuffle, tuck, and phone-sized terminals

Luiz recorded the Claude Duet app's floating "Claude needs you" card on his
iPhone (inbox/ScreenRecording_12-12-2026 00-03-24_1.MP4, 31 s) and wants
Switchboard's worker card to behave the same way. He also wants a worker's
terminal to fill the phone at the right size.

## What the recording shows

- The card is small (about a third of the screen wide) and **moves freely**:
  he drags it anywhere: middle, bottom left, top right.
- **‹ ›** on the card: the cards are stacked, and the front one slides aside,
  tilting slightly, while the one behind comes forward. The two swap places
  rather than the content changing in place.
- **Dragged to the far left or right edge**, the card tucks away: only a thin
  strip of its border stays on screen, with a chevron pointing inward and a
  count. A tap (or a pull inward) brings it back.

## 1. The card (iOS only)

- **Size.** 200 pt wide; a header, 8 lines of terminal at 8 pt, and a footer.
  The same content as today.
- **Free dragging.** A `DragGesture(minimumDistance: 6)` on the whole card
  moves it. A tap on the body opens the worker; ‹ › ✕ stay buttons. The
  position is kept as a fraction of the area above the composer (`x`, `y` in
  0…1), so it survives rotation and other screen sizes. It is stored with
  `@AppStorage`, is clamped inside that area, and lands with a spring on
  release.
- **Tuck at an edge.** On release, if the card's predicted end
  (`predictedEndLocation`) has more than 40 % of its width past the left or
  right edge, it tucks. It slides off that edge until only an 18 pt strip
  shows (its touch area is 44 pt), at the same height, with a chevron and the worker count. The strip
  is orange when a worker needs him. Tap the strip, or drag it inward, to
  bring the card out. ✕ now tucks the card into the nearest edge. The pill
  from step 1 goes away: the strip replaces it.
- **The stack and the shuffle.** Up to three cards are drawn: the selected
  one in front, the next two behind it, offset 7 pt down and in, scaled
  0.94 and 0.88, and dimmed. A flip runs in two steps:
  1. The front card slides out toward the arrow's side (about 60 % of its
     width) and tilts ±8°, while still on top. This takes 0.18 s.
  2. The selection changes. The departing card drops behind, and every card
     springs to its new depth, so the one that was behind comes forward.

  Back cards show the last screen fetched for that worker. The front card
  fetches every 1.5 s, and the others every 6 s.
- **Opening.** A tap on the body opens the worker's terminal, through a
  `NavigationLink(value: Route)`: the card is already inside the
  NavigationStack. The drag gesture sits on the card's container, so the
  buttons and the link inside it still take taps.
- **Still hidden** while he types or the mic listens, as in step 1.

Pure, unit-tested helpers in `Floating.swift`:

- `FloatLayout.settle(center:size:area:predicted:) -> (center, tucked: Edge?)`
  does the clamping and the tuck decision.
- `FloatLayout.stack(ids:selected:) -> [(id, depth)]` gives the draw order.

## 2. A terminal sized for the phone

There are two options:

- **(a)** Draw the server's 200-column screen natively. It does not fit: at
  the iPhone's width that is about 2 pt per character, and nothing
  re-renders. The text is already drawn natively today.
- **(b)** Do what herdr does: tell the terminal the client's size, so the
  agent itself re-renders for it.

(b) is the real fix, and it is cheap with tmux: `resize-window -x C -y R`
on the session, and the agent (opencode, Claude Code) reflows. I checked
this on the scratch worker. At 54 columns opencode wraps its transcript and
drops its side panel. The catch: below 66 columns, opencode's footer loses
"ctrl+p commands", which is the server's `ready` pattern. So each agent
declares the narrowest width its patterns survive at, `[screen] min_cols`:
70 for opencode, and 80 for Claude Code and as the default. Claude Code's
busy line ("✻ … esc to interrupt") wraps sooner. The busy patterns also
tolerate wrapping (`esc\s+to\s+interrupt`), and a test checks wrapped busy
lines.

**Server.**

- `POST /sessions/{id}/size` takes body `{"cols":C,"rows":R}` (integers)
  and needs the **owner** role. A narrow terminal is the phone's view: the
  main agent must not be able to shrink a worker and blind its detection. It clamps cols to [min_cols, 200] and
  rows to [20, 100]. It resizes the terminal and returns the size it
  applied, `{"cols":..,"rows":..}`. Body `{"cols":"0"}` restores at once.
- The size is a **lease of 10 s**. The app renews it every 3 s while the
  terminal page is open. `Tick` restores the default 200×50 (and unsets
  tmux's `window-size`, so `switchboard attach` behaves as before) when a
  lease runs out.
- At start, the server restores every live session, since leases are not
  persisted.
- One mutex serialises leases with their tmux calls, both in the handler and
  in `Tick`, so a renewal cannot be undone by a restore that was already
  running. A renewal at the same size does not touch tmux, so the agent
  does not redraw every 3 s.
- For 2 s after any resize, `observeLocked` judges nothing: the agent may be
  mid-redraw, and half a footer must not read as idle and finish a task.
- `Restore` is `resize-window -x 200 -y 50` followed by
  `set-option -w -u window-size`. Unsetting alone does not shrink the window
  back; I checked that on tmux 3.8. While someone is attached on the Mac,
  a phone lease also narrows the window they see, and a restore lets
  their client size it again.
- With several phones, the last one wins.
- `Host` gains `Resize(name, cols, rows)` and `Restore(name)`.
- Unit tests use the fake host:
  - clamping;
  - the lease expiring on `Tick`;
  - an explicit restore;
  - an unknown session.

**App.**

- `TerminalView` measures its area with `onGeometryChange`. It asks for
  `cols = floor(width / advance(9 pt))` and rows to match. Then it sets the
  font so the *returned* cols fill the width exactly (the advance of SF Mono
  is measured with `UIFont`, not guessed).
- No horizontal scrolling when the size is applied. If resizing fails (an
  older server), it falls back to step 1's scrolling view.
- It renews every 3 s, releases on disappear, and re-sends when the geometry
  changes.
- The floating card does not resize anything. It shows the tail of whatever
  size the terminal has, which is narrower and easier to read while the
  terminal page holds the lease.

## Tests

- **Go:** the resize API and the lease tests above, and the full `go test`.
- **iOS unit tests:** `FloatLayout.settle` (clamp, tuck left/right, fling,
  no tuck at 30 %), `FloatLayout.stack`, and the existing 22 tests.
- **iOS UI test (new target, simulator, live server):**
  - drag the card to the middle and screenshot;
  - flip with › and check that the worker name changes;
  - drag it to the right edge and check that the strip shows;
  - tap the strip and check that the card is back;
  - tap the card and check that the terminal page opens.

  A `simctl io recordVideo` capture of the run gives frames of the shuffle.
- **Live:** with the terminal page open in the simulator, tmux reports the
  window at the phone's size, and 200×50 about 10 s after leaving the page.
- **iPhone:** install over Wi-Fi.

## Done (review applied)

- Positions are stored as fractions of the free room. Garbage values
  (NaN, out of range) and a zero-size first layout fall back to a spot on
  screen.
- While a shuffle runs, taps and the picker's auto-select wait until it
  finishes. Cards are keyed by worker id, so they move rather than change
  content in place.
- The terminal page releases its lease on disappear. A lapsed lease is
  restored by the server within 10 s anyway (seen live: both workers went
  back to 200×50 after the UI test).
- `make ios-uitest` (the `SwitchboardUI` scheme) runs
  `ios/UITests/FloatingUITests.swift` against the paired simulator and live
  server: drag to the middle, flip and flip back, tuck right, tap the strip,
  tap the card, and the terminal page opens at 70 columns with opencode's
  own footer intact.
