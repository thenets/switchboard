# Floating session windows

Luiz's ask: the main session stays the main screen, and each worker
session (opencode, Claude Code, later Pi) floats on top of it as a small
window showing its live terminal — like the iPhone's floating "Claude needs
you" card. He glances at them, flips between them, and taps one to go into
that session.

## What he sees

On the **main session's screen** (only there), a floating card sits over the
conversation, top right, below the navigation bar:

```
 ┌──────────────────────────────┐╮╮   ← cards behind it when there are more
 │ ● scratch · opencode    2/3 ✕│││
 │  Disk                        │││
 │  - /work: 184G available     │││
 │  - /: 72G available          │││
 │  Build · Big Pickle · 9.4s   │╯╯
 │ ‹            idle          › │
 └──────────────────────────────┘
```

- **Header:** a status dot, the worker's title and agent, "n/m", and ✕.
- **Body:** the last 8 lines of the agent's *output*, monospaced at 9 pt.
  The agent's own furniture is removed first: the side panel (columns 158
  and up), and the input box at the bottom with everything below it
  (opencode's `┃ … ╹▀▀▀`, Claude Code's `╭ > ╰` or `── > ──`). Blank lines
  and the shared indent go too, and long lines are cut, not wrapped. It is
  live, refreshed every 1.5 s while the card is open.
- **Footer:** ‹ and › flip to the previous or next worker, with a
  StatusBadge between them. There is no swipe, so no gesture fights the tap.
- **Stack look:** with two or more workers, one or two card edges show
  behind it. An orange badge counts the workers that need him.
- **Tap the card body** to open that worker's live terminal (below).
- **✕** collapses the card to a small pill (a terminal icon and a count,
  orange when a worker needs him). Tapping the pill opens the card again.
  The choice is remembered (`@AppStorage`).
- **Drag** the card's header (or the pill) sideways to move it to the other
  top corner, which is remembered. Only the top corners: the bottom is the
  composer, the approval cards and the keyboard. The card hides while he
  types or talks.
- **A worker that needs him** (status `waiting`) turns the card's border
  orange. When a worker *starts* waiting, the card flips to it on its own,
  but only if he has not flipped by hand in the last 10 seconds. Pending
  starts (status `waiting`, prompt `start`) have no terminal yet. They stay
  out of the stack, since they already have Approve cards below the
  conversation.
- No workers: no card and no pill.

**The terminal page** (TerminalView) shows the whole live screen at 9 pt
monospaced. It scrolls both ways, text is selectable, and it refreshes every
1.5 s. There is no zoom: scaling 200 columns to fit makes 2 pt text. A
**Chat** button opens the worker's conversation (SessionView). When the
screen cannot be read, the page says why: "Session ended." (and stops),
"Starting…", or the error.

## Data

- The server already has `GET /sessions/{id}/screen` → `{"screen": "..."}`
  (tmux capture, 200×50, plain text, owner/read role). No server change.
- The worker list comes from the `api.sessions()` call SessionView's 1.5 s
  poll already makes on the main screen. Workers are the live sessions
  other than the main one: newest first, the same order as the session list.
- Only the **one visible** card fetches a screen, and only while the card is
  expanded and the main screen is on top. It is a `.task(id:)` loop on the
  expanded card itself, so it is cancelled when he flips, folds or leaves. A collapsed
  pill or a hidden screen polls nothing extra. A fetch error keeps the last
  screen and dims it with a small "can't read the screen" note.
- A pending start has no terminal: no fetch, the request text is shown.

## Code

- `ios/Sources/Floating.swift`:
  - `Route` (id plus terminal) is the only navigation value.
  - `TerminalText` (`trimmed`, `output`, `tail`): pure functions.
  - `FloatingPicker`: a plain value type with time injected. It keeps the
    selection when the list changes and falls back when the shown worker
    ends. It flips to a worker that starts waiting, unless he flipped within
    10 s, and ‹ › wrap around.
  - `FloatingSessions`: the card or the pill.
  - `TerminalView`: the terminal page.
- `API.screen(session:)` calls `GET /sessions/{id}/screen`. No server change.
- `SessionView`: a `workers` list from the existing poll, and the overlay on
  the main session, hidden while the text field is focused or the mic is on.
- `SessionsView`: `path: [Route]`, one destination.
- Test hooks: `SB_FLOAT=<n>` shows the nth worker first. `SB_OPEN` takes a
  path, such as `main-id,worker-id:terminal`.

## Tests

- Unit (`ios/Tests/FloatingTests.swift`, fixture `Fixtures.swift`):
  - `TerminalText` on a real opencode capture: input box, side panel and
    indent removed. Also on Claude Code style boxes (rounded and ruled), and
    on a plain shell.
  - `FloatingPicker`: wrap around, keep the selection on reorder, fall back
    when the shown worker ends, jump to a worker that starts waiting, no
    jump within 10 s of a flip by hand, and an empty list.
- Simulator: open the main session with SB_OPEN against the live server,
  which has the two idle workers scratch and go-sentry-logger. Screenshot
  the card, then SB_FLOAT=1, then the pill (`defaults write …
  floatOpen -bool false` on the simulator), then a terminal page.
- iPhone: install, and launch on the main session if the phone is
  unlocked.

## Not in this step

- Server push of screen changes (polling one screen at 1.5 s is cheap on
  LAN/Tailscale).
- Colours from the terminal: capture is plain text today; `tmux capture -e`
  could add ANSI colours later.
- Typing into a worker's terminal from the card. The worker's page still has
  its composer, and `switchboard attach` on the Mac remains the full
  takeover.
- Floating windows anywhere but the main screen, and Picture in Picture
  outside the app.
