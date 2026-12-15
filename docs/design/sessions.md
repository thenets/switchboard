# Sessions and settings sheets

Measured from the reference recording (1206×2622 at 60 fps, 3×: px ÷ 3 = pt).
All sizes are in pt and all colours are sampled from flat areas, unless the text says
"estimated". The screen is 402 × 874 pt.

Tokens come from [`foundations.md`](foundations.md). They are named in backticks, with
the raw value in parentheses the first time they appear in a section. Motion tokens
(`motion.*`) are specified in [`motion.md`](motion.md). A reading within tolerance of a
token (±3–4 colour levels, ±1 pt size, ±2 pt radius) is that token; the reading is kept
after "read" where it helps. Values that belong to one component only (the `</>` tile,
the session-page status dot, the Customize grid and swatches) stay raw.

The font is the system font (SF Pro). The first draft of this doc took sizes from cap
heights (cap ÷ 0.705). On this face that reads ≈0.7 pt high (foundations §3.2), so the
sizes below were re-measured from x-height and width. Cap heights are kept as evidence.

This doc covers six surfaces:

1. [Sessions sheet](#1-sessions-sheet) (124–128 s)
2. [Session page](#2-session-page) (70 s, 166–175 s)
3. [More sheet](#3-more-sheet) (80–84 s)
4. [Access sheet](#4-access-sheet-logo-tap) (22 s)
5. [Customize sheet](#5-customize-sheet) (144–150 s)
6. [Instructions sheet](#6-instructions-sheet) (156–160 s)

And one sheet Luiz decided on that the video doesn't show: [New channel sheet](#6b-new-channel-sheet-decided-by-luiz-not-in-the-video), derived from Customize.

Then: [Motion summary](#7-motion-summary), [Mapping to Switchboard](#8-mapping-to-switchboard)
and [Open questions](#9-open-questions).

### Values in this area and their tokens

| Reading | Token | Where |
|---|---|---|
| `#0E0E0E` | `bg` | Sessions cover, session page, access page |
| `#151515` | `sheet` | More, Customize, Instructions |
| `#1A191C` | `cardSystem` (UIKit `secondarySystemGroupedBackground`) | Sessions cards and the New session pill |
| `#1B1B1B` | `cardGrouped` | access cards, inline code chip |
| `#1D1D1D` | `sheetCard` | More cards, Customize name field, Instructions text area |
| `#2F2F2F`–`#313033`, "1 pt" | `separator` (#303030, 0.67 pt) | every grouped card |
| `#ECEAE9` … `#F6F6F4`; titles `#FEFEFE` | `textPrimary`; `textOnSheetTitle` | |
| `#B6B5AD` … `#B9B9B5` | `textSecondary` / `iconSecondary` | subtitles, section labels, captions, row icons |
| `#87868B` | `textSystemSecondary` (UIKit `secondaryLabel`) | "Needs input", "Your turn" |
| `#7A7A78` | `iconTertiary` | Sessions chevron |
| `#575757` | `textDisabled` | Save while nothing has changed |
| 44 glass circle, `#282828`→`#2D2D2D`, glyph `#CECEC8` | `sizeSheetButton`, `buttonFill`, `iconPrimary` | × ⟳ ‹ |
| 36–40 glass capsule | `sizeSheetPill` | Cancel, Save |
| `#000600` | `backdrop` | the 8 pt gutters around a floating sheet |

Area-only values, kept raw: the `</>` tile (`#1B2433`, glyph `#5B8ED4`), the
session-page status dot (`#1B661B`), the Customize icon grid and swatch geometry.

---

## 1. Sessions sheet

> **Superseded by TN-499 (2026-12-13).** Sessions is now a tab page, not a
> cover: the top bar (title "Sessions") and the tab bar stay, no × or ⟳
> (pull to refresh). Under "+ New session" come three groups, from the
> server's own state (`ios/Sources/SessionBoard.swift`): **Needs you**
> (a prompt, a structured approval, a question, a pending start, or a close
> the main session asked for; each row names the ask: "Approve a file
> change", "Approve a command", "Trust this folder", "Answer a question",
> "Approve starting this session"), **Open** (busy, starting, or idle), and
> **Finished** (exited or lost), folded by default and grouped by day.
> Every row carries a badge with its channel's name, or Everything for the
> main session's own workers. The measurements below still hold for the
> rows and the New session capsule.

### Purpose
This sheet lists the worker sessions, grouped by what they need from the user. It
opens from the fourth tab-bar button (the laptop icon) at 124.4 s and is closed with ×
at 128.9 s. In the video it covers the whole screen and has no grabber: it is a
full-screen cover (foundations §3.6), not a floating sheet.

### Anatomy

```
┌──────────────────────────────────────────┐ y=0 (sheet top = screen top)
│ 03:12             ●island         ▂▄ ≋ 28│ status bar
│                                          │
│ (×)              Sessions             (⟳)│ header, centre y ≈ 84
│                                          │
│ ( +   New session                       )│ capsule, y 151–203
│                                          │
│   Needs input                            │ section label
│ ┌──────────────────────────────────────┐ │
│ │ [</>] DedForge hosted MCP server   › │ │ strong title, plain subtitle
│ │       sandbox                        │ │
│ │       ─────────────────────────────  │ │ separator, inset to the text
│ │ [</>] DedNets-mono MCP             › │ │ title wraps to 2 lines
│ │       web conversion                 │ │
│ │       sandbox                        │ │
│ └──────────────────────────────────────┘ │
│   Your turn                              │
│ ┌──────────────────────────────────────┐ │
│ │ [</>]• Switchboard server foundation›│ │ • = unread dot, title strong
│ │       Stopped 12 min ago · mymac   │ │
│ │ [</>] Kasm container migration and › │ │ read: regular weight
│ │       storage cleanup                │ │
│ │       Stopped 4 hr ago · sandbox     │ │
│ │ …                                    │ │
│ └──────────────────────────────────────┘ │
└──────────────────────────────────────────┘
```

From top to bottom:

1. **Status bar.** The system status bar, drawn on the cover's `bg` (#0E0E0E).
2. **Close button (×).** A glass circle at the left. Tapping it dismisses the sheet.
3. **Title "Sessions".** Centred.
4. **Refresh button (⟳).** A glass circle at the right.
5. **New session.** A full-width capsule with a "+" and the label.
6. **Section "Needs input".** A grey label, then a grouped card with one row per
   session that is waiting for an answer.
7. **Section "Your turn".** The same layout, for sessions that have stopped.
8. **Row.** A `</>` tile, then a title of 1–2 lines and a subtitle, then a chevron.
   An unread row has an orange dot on the tile's top-right corner and a semibold
   title. A read row has a regular-weight title.

### Layout and measurements

| Part | Measurement |
|---|---|
| Cover | Full screen, 0–874. `bg` (#0E0E0E). No grabber. |
| × and ⟳ buttons | `sizeSheetButton` (44) glass circles (`glassFill`, white ≈0.08; renders #212121 at the top to #2D2D2D at the bottom, with a faint rim). Left edge 16 (×, `marginScreen`, 16), right edge 386 (⟳). Centre y 84.5 (from 63 to 106). Glyph about 15 × 15 (× is 21.7 wide with its stroke), `iconPrimary` (#EDEAE9; read #CECEC8 on the thin stroke), regular weight. |
| Title "Sessions" | `headline` (17 semibold; cap 12.5), `textOnSheetTitle` (#FFFFFF). Centred at x 201, cap top at y 77.7. |
| New session capsule | x 16–386 (370 wide), y 151–203 (52 tall), `capsule`, `cardSystem` (#1A191C). The "+" glyph is 13 pt tall at x 42.7–55.3, `iconSecondary` (#BAB7AF; read #B9B9B1), light weight. "New session" is `bodyLarge` (17 regular), `textPrimary` (#EDEAE9; read #ECECEC), starting at x 73.3. |
| Gap: capsule → first section label | 30 pt (203 → cap top 235). |
| Section label | `bodyLarge` (17 regular; cap 12.0, re-measured by width: 17), `textSystemSecondary` (#87868B). x 37.3, which is 21 pt inside the card edge. From cap top to card top: 26 pt. |
| Gap: card → next label | Card bottom 424.3 → "Your turn" cap top 456: 32 pt. |
| Card | x 16–386 (370 wide). `cardSystem`. `radiusGroup` (26; continuous, fits 26–27). |
| Row (1-line title) | 68.7 tall, plus the separator (pitch ≈ 69.7). |
| Row (2-line title) | 93 tall. |
| `</>` tile | 36 × 36. x 36–72, which is 20 pt from the card edge. Top is 15 pt below the row top, so it aligns with the first title line, not with the row centre. Fill #1B2433 (tile only). `radiusTile` (9; estimated, from the antialiased corner). Glyph `chevron.left.forwardslash.chevron.right`, about 19 × 18.7, #5B8ED4 (tile only). |
| Unread dot | 7.5 pt circle (`sizeBadge`, 7.5 on Sessions rows), `accentDot` (#B05035; read #B24F33). Centre (71, 498): it sits on the tile's top-right corner, inset by 1 pt. It has a 1.5–2 pt ring in the card colour (estimated: the edge is antialiased). |
| Title | `bodyLarge` (17 regular; cap 12.3); `headline` (17 semibold) when the row is unread or needs input. `textPrimary` (read #ECECEC). x 82.7, so the gap after the tile is 10.7. Cap top is 19.7 below the row top. Line pitch 24 pt (≈ the `bodyLarge` 23.6). It wraps to 2 lines and is never truncated in the video. |
| Subtitle | `footnote` (13 regular; cap 9.3, x-height 7.0), `textSecondary` (#BAB7AF; read #B9B9B5). The baseline is 19.3 below the title's last baseline. |
| Subtitle text | Needs input: just the folder ("sandbox"). Your turn: "Stopped 12 min ago · mymac", with a middle dot (·) and spaces around it. |
| Chevron | `chevron.right`, 6 × 11.3, `iconTertiary` (#7D7A75; read #7A7A78). x 352.7–358.7, so its right edge is 27 pt from the card edge. Centred on the row's height. |
| Separator | `separator` (#303030, 0.67 pt; read #313033). From x 82 (the text start) to x 366 (20 pt from the card edge). There is none after the last row. |
| Bottom | The list scrolls. The last card ends at 854 with 20 pt to the screen bottom. |

### States and variants
- **Loading (seen, about 124.6–125.2 s).** The header and the New session capsule are
  drawn at once. A small grey system `ProgressView` (spinner) sits centred at about
  (201, 258) until the list arrives. The list then appears in about 0.8 s. When it
  appears, the whole sheet content jumps up 4 px (1.3 pt) and springs back over about
  250 ms. This is probably a re-layout artifact; do not copy it.
- **Unread vs read.** Unread rows have the dot and a semibold title. Read rows have a
  regular title. Needs-input rows have a semibold title but no dot.
- **Empty section.** Not shown. Assume the section and its label are hidden.
- **Long title.** Wraps to 2 lines (seen). Beyond that, not seen.
- **Pressed row.** Not seen.
- **Scrolled.** Not seen. The header is probably fixed and the list scrolls under it.
- The right-edge orange "needs you" strip (owned by the floating-card agent) stays
  above this sheet.

### Interaction
- **×:** dismisses the cover. The pressed glass button lightens and grows slightly:
  `motion.press` (124.9–129.0 s, frames 32–37; `buttonFillPressed`).
- **⟳:** refreshes. Not tapped in the video.
- **New session:** not tapped in the video. Decided: the New session sheet (§6c).
- **Tap a row:** opens that session's page. **Not in the video.** See Open questions.
- **Pull down:** not seen.

### Motion

#### Present (tab-bar Sessions button → cover)
- **Token:** `motion.cover` = `.spring(duration: 0.5, bounce: 0.15)`, with `scrimCover`.
- **Trigger:** tap on the fourth tab-bar button at 124.38 s.
- **Tracked feature:** the top of the "Sessions" title (px y, full resolution). At rest
  it is 233. The start position assumed is 233 + 2622 (the sheet below the screen).

| t (ms) | 0 | 50 | 100 | 150 | 200 | 250 | 300 | 350 | 400 | 500 | 600 | 700 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0.20 | 0.46 | 0.67 | 0.82 | 0.92 | 0.97 | 0.99 | 1.002 | 1.005 | 1.003 | 1.001 | 1.000 |

(t = 0 is the first frame where the title is visible. The fitted start is 62 ms
earlier.)
- **Duration:** ≈ 400 ms to reach the target, then ≈ 350 ms of settle. That is about
  750 ms in total.
- **Curve:** a spring with a small overshoot. The title passes its rest position by
  13 px (4.3 pt, 0.5 %) at about 420 ms, then settles. The measured fit is
  `.spring(duration: 0.49, bounce: 0.14)` (error 1.5e-4); the refit in motion.md gives
  0.51/0.16 (rms 0.003). Ease-out (0.32 s) fits 20× worse and linear 200× worse.
  **Chosen token: `motion.cover`** (0.5/0.15).
- **Shape:** the cover slides up full width as one piece, with no zoom (re-checked on
  the 124.3–124.9 s frame strips). Its top corners are `radiusDisplay` (62; measured
  62–68, continuous) while it slides. It comes to rest at y = 0 and covers the screen.
- **Background:** **not scaled.** Over about 2 frames (33 ms) it dims to ~76 %:
  `scrimCover` (black 0.24; bubble #212121 → #191919). The chat does not move.

#### Dismiss (×)
- **Trigger:** tap × at 128.9 s. There is a press highlight for about 100 ms before
  the motion starts.
- **Tracked feature:** the offset of the sheet content, found by correlating rows.

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 183 | 200 | 233 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| offset (pt) | 0 | 87 | 150 | 220 | 296 | 374 | 448 | 516 | 578 | 633 | 682 | 725 | 760 | 802 |

- **Duration:** off screen after ≈ 250 ms.
- **Curve:** fast start and decelerating, like a spring whose target lies below the
  screen. Fit: `.spring(duration: 0.48, bounce: 0.17)` toward y = 874 (the overshoot
  is off screen and never seen). Ease-out (0.31 s) fits nearly as well. **Chosen
  token: `motion.cover`**; the cover slides straight down (no zoom, re-checked at
  128.7–129.2 s).
- **Background:** `scrimCover` fades out together with the motion. No scale.

---

## 2. Session page

### Purpose
One worker session's transcript and an input to reply to it. In the first video it
always opens from the floating "needs you" card, never from the Sessions sheet. It opens at
70 s, is dismissed by a swipe at 84.7 s, and opens again at 168 s. The keyboard is up
from 171 to 173 s. It has a grabber, so it is presented (a full-height card), not
pushed.

**Two entrances** (second recording, `video2-motion.md` §6.2–6.3, §6.16): the page
**zooms out of the floating card** when there is a source card (`motion.zoom`, below),
and **slides up from the bottom** when there is none (`motion.slideUp`), e.g. "Open
session" on the message Details sheet. Both are one zoom cover; with no source on
screen iOS falls back to the slide. Dismiss always flies back into the card **or the
strip**, wherever the card is at that moment.

### Anatomy

```
┌──────────────────────────────────────────┐
│ 03:11          ●island           ▂▄ ≋ 29 │
│                  ▬▬▬                     │ grabber, y 66
│ (‹)  DedNets-mono MCP web convers…   (…) │ title line, centre y ≈ 110
│             [⌨•] sandbox                 │ icon + folder
├──────────────────────────────────────────┤ y 140: hard clip, no divider
│ ▔▔▔ (previous line, clipped) ▔▔▔▔▔▔▔▔▔▔▔ │
│ still start a production release without │ continuation of a bullet
│ approval.                                │
│ • **The limited key's reach:** it can …  │ bullet, bold lead-in
│   whatever console build it's handed …   │
│ • **The release runner:** it still …     │
│                                          │
│ **Something I found:** the repo has an   │ paragraph
│ repository-level [DEPLOY_SSH_KEY], set … │ inline code chip
│                                          │
│ Should I delete the old repository-level │
│ [DEPLOY_SSH_KEY] secret from the …       │
│                                          │
│ (+  Message <agent>                  🎙) │ composer, y 781–831
│                                          │ 42 pt to the screen bottom
└──────────────────────────────────────────┘
```

### Layout and measurements

| Part | Measurement |
|---|---|
| Page | Full screen, `bg` (#0E0E0E). It is a presented card. |
| Grabber | `sizeGrabberPage` (36 × 5, `textTertiary` #7D7A75, y 66; measured 35 × 5 at y 66.3–71.3). Centred. |
| Back ‹ and More … | `sizeTopBarButton` (48) glass circles (the edges are blurred; measured 48.7 × 45.7). ‹ spans x 16–64.7 and … spans x 338–386, both with centre y ≈ 110. The ‹ glyph is 15.7 tall and about 8.6 wide, `iconPrimary` (#EDEAE9; read #FEFEFA), medium weight. The … is three dots, each 2.7 pt, 6.7 pt apart, `iconPrimary` (read #EBEBE7). |
| Title | `bodyStrong` (16 semibold; cap 11.0), `textPrimary` (#EDEAE9; read #ECEAE9). One line, truncated at the end with "…". Spans x 73.3–327.7, centred at 201, cap top at y 96. |
| Subtitle row | An SF Symbol like `laptopcomputer` (15.7 tall), `iconSecondary` (#BAB7AF; read #B8B8B1), with a green status dot (#1B661B, about 5 pt; this component only) at its bottom-right. The gap to the text is about 6 pt. "sandbox" is `footnote` (13 regular; x-height 7.0), `textSecondary` (#BAB7AF; read #B9B8B3). Centred as a group, x 164–238. x-height top at y 117. |
| Header area | Opaque `bg` from 0 to 140. The transcript is clipped hard at y 140: no divider, no fade, no blur. |
| Transcript margins | Paragraph text at x 16.7, right edge ≤ 386: `marginScreen` (16) each side. |
| Body text | `bodyLarge` (17 regular, line pitch 23.6; cap 12.3; re-measured: x-height 9.33, width matches SF 17), `textPrimary`. |
| Bold lead-ins | **"The limited key's reach:"** and **"Something I found:"** are `headline` (17 semibold), same colour. |
| Paragraph gap | 41.3 baseline to baseline, so about 17.7 of extra space. |
| Bullet list | A "•" glyph (6.7 wide) at x 26–32.7. Text at x 40.7, a 24 pt indent. Wrapped lines hang at 40.7. Between list items: +3.8 pt (27.4 vs 23.6 pitch). |
| Inline code chip | `mono` (SF Mono ≈15; cap 11.0), `textPrimary`, on `cardGrouped` (#1B1B1B), 16.3 tall, hugging the text (about 3.5 pt side padding). `radiusSmall` (4; estimated). |
| Composer (owned by composer.md) | x 16–386, y 781–831: a 50 pt glass capsule (`sizeComposer` is 52; see composer.md). `glassField` (read #1F1F1D at the top to #282828 at the bottom). "+" at x 34, then the placeholder "Message <agent>" in `bodyLarge`, `textPlaceholder` (#898983; read #8A8882) at x 65. A mic at the right. 42 pt from the bottom of the screen (`bottomInset` 34 + 8). |

The worker's output is rendered as Markdown with no bubble or card. It sits straight
on the page background, full width, in body text. Bold runs, bullets and inline code
chips are the styles seen. The user's own messages are not seen on this page.

### States and variants
- **Keyboard up (171–173 s).** The header, grabber and transcript keep their
  positions. The transcript scrolls so the last line stays just above the composer.
  The composer rises to sit **9 pt above the keyboard**: y 487–538 with the keyboard
  top at 547. It also **widens to 10 pt side margins** (x 10.3–392, 382 wide, vs 16 pt
  at rest). The composer rule is `marginKeyboard` (8) for both; this page measures
  9–10, 1–2 pt more than the main chat (composer.md). Use the token. The keyboard is
  the iOS 26 floating dark keyboard with a "Write with Siri" row. The caret is in the
  field.
- **Long title.** One line, truncated at the end ("DedNets-mono MCP web convers…").
- **Loading, empty and error states.** Not seen.
- **Waiting for an answer.** Not seen on the page; the question is the last paragraph.
- **Pressed ‹ or ….** `motion.press`: the glass circle lightens and grows (seen on …
  at 80 s, just before the More sheet).

### Interaction
- **‹:** closes the page. Not tapped in the video.
- **…:** opens the More sheet (80 s).
- **Swipe down anywhere on the page (84.7 s):** interactive dismiss. The page follows
  the finger, shrinks, and on release flies back into the floating card, or into the
  strip if the card is tucked (second recording).
- **Tap the composer:** keyboard up, as described above.

### Motion

#### Present (floating card → page), a zoom transition
- **Token:** `motion.zoom` (the system zoom transition).
- **Trigger:** tap on the floating "needs you" card (69.8 s).
- **What moves:** the page grows out of the card's frame at the top right. Its right
  edge stays at about x 383 and it scales up toward full screen. Meanwhile the card's
  chrome (the orange "needs you" header and the "<> DedNets-mono…" pill) fades and
  scales along with it. The chat behind stays put, unscaled and undimmed. This is the
  iOS 18+ zoom transition: `matchedTransitionSource` on the card, then
  `.navigationTransition(.zoom(sourceID:in:))` on the page.
- **Tracked feature:** the width of the page's composer capsule (rest 366 pt). The
  start scale is s0 = 0.377.

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 133 | 167 | 200 | 250 | 300 | 350 | 400 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0 | 0.05 | 0.15 | 0.25 | 0.36 | 0.46 | 0.54 | 0.69 | 0.80 | 0.88 | 0.95 | 0.98 | 0.99 | 1.0 |

- **Duration:** ≈ 400 ms.
- **Curve:** a spring with almost no bounce. The best fit is
  `.spring(duration: 0.38, bounce: 0.06)` (error 2.7e-4). Ease-out (0.29 s) fits 20×
  worse. No visible overshoot. **Chosen token: `motion.zoom`** (system; by hand
  `.spring(duration: 0.4, bounce: 0.05)`).
- **Second recording** (`video2-motion.md` §6.16, 67.33 s, the dark working card):
  read `.spring(duration: 0.43, bounce: 0.16)` (rms 0.019, ≈ 300 ms to 99 %), tracked
  by the page's text margin and estimated from frames. The same transition within the
  error; **this section's 0.38/0.06 is kept** (the cleaner track). New detail: the
  card's chip detaches, sliding ≈ 40 pt down and fading over ≈ 120 ms on its own
  (chat.md §6.6); the chat behind dims a little.

#### Present with no source card (slide up from the bottom)
- **Token:** `motion.slideUp` (`.spring(duration: 0.39, bounce: 0.06)`, scrim ≈ 0.33,
  no scale). Second recording, `video2-motion.md` §6.2–6.3.
- **Trigger:** "Open session" on the message Details sheet (a "Sent to" row's sheet,
  5.82 s). There is no card to grow from.
- **Sequence:** the Details sheet dismisses first (5.83–6.20 s, `motion.sheet`), then
  **≈ 230 ms with nothing moving**, then the page starts rising (6.43 s). Tap → page
  moving ≈ 610 ms. Not cross-faded or chained: dismiss, wait for the sheet's
  `onDismiss`, then present.
- **What moves:** the page slides up from below the screen as a full-height card with
  rounded top corners; its grabber settles at y 68.7 (`sizeGrabberPage`). The chat
  behind **dims** (a black scrim ≈ 0.33: chat text 183 → 123) and **does not scale**.
  Content: a spinner for ≈ 300 ms, then the transcript, the composer and the subtitle's
  "· Working" in one frame.
- **Tracked:** the page's ‹ top, 2885 → 263 px; ≈ 400 ms to 99 %; fit
  `.spring(duration: 0.39, bounce: 0.06)` (rms 0.002). No visible overshoot.

| t (ms) | 85 | 102 | 118 | 135 | 152 | 168 | 185 | 202 | 218 | 252 | 285 | 318 | 352 | 402 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | .407 | .503 | .585 | .666 | .727 | .778 | .823 | .862 | .896 | .938 | .965 | .982 | .991 | .997 |

- **Dismiss:** the same interactive dismiss as below; it lands on the floating card or
  the strip, not back at the bottom.

#### Dismiss (swipe down → back into the card), interactive
- **Trigger:** a drag down on the page at 84.73 s.
- **Drag phase (≈ 600 ms, finger-driven):** the page translates with the finger and
  shrinks. Composer width gives the scale: 1.0 → 0.98 → 0.96 → 0.93 over the first
  80 ms. The header title width gives 0.91 at 100 ms, 0.85 at 200 ms, 0.79 at 300 ms,
  0.73 at 400 ms, and 0.70 at 500–600 ms, where it seems to clamp. The page's top-left
  corner moves to about (60, 460). The chat behind is fully visible, not dimmed and not
  scaled.
- **Release phase:** in about 170 ms the page flies up and to the right into the
  floating card's frame (scale about 0.37). Then the card's chrome fades back in over
  about 100 ms, and the card settles with a small spring (≈ 200 ms). From release to
  rest is ≈ 400 ms. This is the system zoom transition's interactive dismiss
  (`motion.zoom`); do not build it by hand.
- **Second recording** (`video2-motion.md` §6.14, 63.27 s and 68.47 s): the clamp is
  confirmed (≈ 0.70). The page lands on the card's **current** place: with the card
  tucked it lands on **the strip**, and the zoom ends as a tuck (the orange face
  fades in at ≈ 230–330 ms, settled by ≈ 370 ms). This also applies to a page that
  entered by sliding up.

#### Push / pop from the Sessions sheet
**Not in the video.** No row was tapped. See Open questions.

---

## 3. More sheet

### Purpose
Actions for the open session. It opens from the page's "…" at 80.05 s and closes at
83.6 s.

### Anatomy

```
          (session page behind, scaled 0.92, dimmed to ~35 %)
 ┌────────────────────────────────────────┐ y 415, x 8–394
 │                 ▬▬▬▬                   │ grabber
 │ (×)            More                    │
 │ ┌────────────────────────────────────┐ │
 │ │ DedNets-mono MCP web conversion    │ │ session card
 │ │ sandbox                            │ │
 │ └────────────────────────────────────┘ │
 │ ┌────────────────────────────────────┐ │
 │ │ ✎  Rename                          │ │
 │ │    ──────────────────────────────  │ │
 │ │ ◇  Background tasks                │ │
 │ │    ──────────────────────────────  │ │
 │ │ ▭  Archive session                 │ │
 │ │    ──────────────────────────────  │ │
 │ │ ↗  Open in <agent>                 │ │
 │ └────────────────────────────────────┘ │
 │                                        │
 └────────────────────────────────────────┘ y 866 (8 pt above the screen bottom)
```

### Layout and measurements

| Part | Measurement |
|---|---|
| Sheet | A floating iOS 26 sheet. x 8–394 (386 wide; `marginSheet`, 8), y 415–866 (451 tall). `sheet` (#151515). Corners `radiusSheetTop` (38) at the top and `radiusSheetBottom` (54) at the bottom, continuous. (The first draft said ≈ 52 on all four corners; that was fitted from the bottom-left arc. The top corners measure 37–39 in navigation.md and tasks.md.) The gutters show `backdrop` (#000000; read #000600). |
| Grabber | `sizeGrabber` (57 × 4, #504F54, 6 pt below the sheet top; read #504F52). Centred, y 420.7. |
| × button | `sizeSheetButton` (44; measured about 42 × 44) glass circle, x 23.7–66.3, centre y ≈ 451. `buttonFill` (#282828), glyph `iconPrimary` (#EDEAE9; read #D4D2C5). |
| Title "More" | `headline` (17 semibold; cap 12.0), `textOnSheetTitle` (#FFFFFF; read #FEFEFE). Centred, cap top at y 445.7. |
| Session card | x 23.3–378.7 (355.3 wide; 15.3 inset in the sheet = `marginInSheet`, 16), y 497.7–562.3 (64.7 tall). `sheetCard` (#1D1D1D), `radiusGroup` (26; measured ≈ 25). |
| Session name | `bodyStrong` (16 semibold; cap 11.0), `textPrimary` (#EDEAE9; read #ECEAE9). x 43.3 (20 pt padding), cap top 515.7. One line in the video; it is the full untruncated title. |
| Folder | `footnote` (13 regular), `textSecondary` (#BAB7AF; read #B9B7B0), top at 535.3. Name to folder baseline: about 19 pt. |
| Gap: session card → actions card | 15.3 pt. |
| Actions card | x 23.3–378.7, y 577.7–774.7 (197 tall: 4 rows of 49.3). `sheetCard`, `radiusGroup`. |
| Action row | 49.3 pitch. The icon is an SF Symbol about 14 × 14, `iconSecondary` (#BAB7AF; read #B8B7B0), at x 45–59. The label is `bodyLarge` (17 regular; cap 12.0), `textPrimary` (read #EBEAE8), at x 70.7. |
| Icons | Rename `pencil`; Background tasks `rhombus`-like (a diamond with an inner chevron, close to `diamond` or `square.on.square.dashed`; estimated); Archive session `archivebox`; Open in <agent> `arrow.up.right`. |
| Separators | `separator` (#303030, 0.67 pt; read #2F2F2F). From x 69.7 (the label start) to x 359 (19.7 from the card edge). At y 626, 675.3, 724.7. |
| Empty space below | About 91 pt of sheet below the actions card. The detent is fixed and taller than the content. |
| Backdrop page | The session page scales to `backdropScale` **0.920** for this 451 pt sheet (system, height-dependent; measured 0.922, x 16–386.7) and moves down: its grabber goes from 66.3 to about 50, consistent with a scale anchored near the top. Its top corners round to `radiusDisplay`. It dims (`dimSheet`) to about 35 % brightness (text #ECEAE9 → #535353; background #0E0E0E → #050505). This is the stacked-sheet look iOS uses when a sheet is presented over a sheet. |

### States and variants
- The session name can be long. One line was seen; allow 2 lines.
- Pressed row: not seen. Disabled actions: not seen.

### Interaction
- Rename, Background tasks, Archive session and Open in <agent> are not tapped in the
  video.
- **Dismiss at 83.6 s:** the × shows no press state, so this was a swipe down on the
  sheet or a tap on the dimmed page (estimated).

### Motion

#### Present (… tap)
- **Token:** `motion.sheet` (the system sheet; by hand `.spring(duration: 0.34, bounce: 0)`).
- **Trigger:** tap "…" at about 80.0 s. The button highlights (`motion.press`) for
  about 50 ms first.
- **Tracked feature:** the grabber's top (rest 420.7 pt). The start is assumed just
  below the screen. (There are repeated frames in the recording at 33/50 ms; those
  duplicates are dropped.)

| t (ms) | 0 | 33 | 50 | 83 | 100 | 117 | 133 | 150 | 167 | 200 | 250 | 300 | 400 | 500 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0.17 | 0.35 | 0.46 | 0.55 | 0.64 | 0.74 | 0.79 | 0.83 | 0.87 | 0.92 | 0.97 | 0.98 | 0.996 | 0.999 |

- **Duration:** ≈ 450 ms to rest.
- **Curve:** no visible overshoot. The fit here is `.spring(duration: 0.45, bounce: 0.11)`;
  the bounce can't be seen in the samples, and it fits ease-out (0.31 s) almost as well.
  The refit in motion.md gives 0.48/0.16 for both More tables, but both depend on the
  assumed start just below the screen. The system sheet is used either way: **chosen
  token `motion.sheet`**. Use `.sheet` with a custom detent rather than a hand-made
  animation.
- **At the same time:** the backdrop page scales 1 → `backdropScale` (0.920), rounds
  its corners and dims (`dimSheet`), on the same timing (the system's stacked-sheet
  effect).

#### Dismiss
- **Trigger:** see Interaction above.
- **Grabber y (pt):** 420.7 → 424 → 452 → 499 → 574 → 622 → 688 → 723 → 754 → 778 →
  809 → 823 → 840 → off screen, over about 350 ms. It accelerates from rest and then
  slows as it leaves the screen. The backdrop page scales back to 1 and un-dims on the
  same timing. Token: `motion.sheet` (system dismiss).

---

## 4. Access sheet (logo tap)

### Purpose
Shows what the assistant can reach (its connectors) and suggests more. It opens with
a tap on the logo in the top bar at 21.9 s and closes with ‹ at 24.85 s.

### Anatomy

```
┌──────────────────────────────────────────┐
│ (‹)          ╭──────╮                    │ back button, big logo
│              │ ~◉~  │                    │ 96 pt glass circle
│              ╰──────╯                    │
│            Switchboard                   │ name
│                                          │
│  What Switchboard has access to          │ section label
│ ┌──────────────────────────────────────┐ │
│ │ Files and docs              (+)   ›  │ │ (+) = dashed circle
│ │ ──────────────────────────────────── │ │
│ │ Mail                        (+)   ›  │ │
│ │ Calendar                    (+)   ›  │ │
│ │ Team chat                   (+)   ›  │ │
│ │ Payments                    (+)   ›  │ │
│ │ Can't make purchases yet             │ │
│ └──────────────────────────────────────┘ │
│  Suggested               🔍 Search plugins│
│ ┌──────────────────────────────────────┐ │
│ │ [▣] Connector name         (Connect) │ │
│ │ [▣] Connector name         (Connect) │ │
│ │ [▣] Connector name         (Connect) │ │ continues below the fold
└──────────────────────────────────────────┘
```

### Layout and measurements

| Part | Measurement |
|---|---|
| Page | Full screen, `bg` (#0E0E0E). No grabber. The status bar stays visible. |
| ‹ button | `sizeSheetButton` (44; measured 42–44) glass circle (`glassFill`; read #232321 → #2C2C2C), x 17.7–58.7, y 71–114 (centre (38, 92.5)). Glyph `iconPrimary` (#EDEAE9). |
| Big logo | `sizeBigLogo` (96) circle, x 153.3–249.3, y 75–169 (centre (201, 122)). Glass (`glassFill`; read #21211F at the top to #2C2C2C at the bottom), with a soft rim. The mark inside is an `accent` (#D46A4D) disc, about 33 pt, with a white wave across it. Use **our** logo here. |
| Name | "Switchboard": `title` (20 semibold; cap 15.0 had given 21–22 medium by the cap method), `textPrimary` (#EDEAE9). Centred, cap top 187. |
| Section label | "What Switchboard has access to": `sectionLabel` (16 regular, `textSecondary` #BAB7AF; re-measured 16, cap 12.0; read #B8B8B2). x 32.7 (16.7 inside the card: `groupPadH`, 16), cap top 239. Gap to the card: 15.7 from the label's baseline. |
| Access card | x 16–386 (`marginScreen`, 16), y 267–633.7. `cardGrouped` (#1B1B1B). `radiusGroup` (26; measured ≈ 24, continuous). |
| Access row | 72.7 pitch (71.7 + the separator). The last row (Payments, 2 lines) is 76 tall. |
| Row label | `body` (16 regular; re-measured 16, cap 11.7), `textPrimary`, at x 33.3 (`groupPadH`; measured 17.3). Vertically centred. |
| Row sub-label | "Can't make purchases yet": `subhead` (14 regular; cap 9.3–9.7), `textSecondary` (read #B9B8B2). 21 pt below the label's cap top (579 → 600). |
| "+" control | A 40 pt circle with a `dashedRing` stroke (1 pt dashed, #6B6B6B on `cardGrouped`; read #90908C, the anti-aliased peak; dash ≈ 3/3). x 302–341.7. Inside, a `plus` glyph 13 × 13 at weight light, `textSecondary` (read #B9B7B2). Vertically centred. |
| Chevron | `chevron.right`, 6 × 11.3, `iconSecondary` (#BAB7AF; read #B6B5AD), x 356.7–362.7. Brighter than the Sessions chevron (`iconTertiary`). The gap after the + circle is 15. |
| Separator | `separator` (#303030, 0.67 pt; read #2F2F2F), x 32–370 (16 pt inset on both sides). |
| "Suggested" header | `sectionLabel` (16 regular, `textSecondary`; cap 11.3; read #B9B8B2), x 32.7, cap top 666.7 (33 below the access card). "Search plugins" is the same style, right-aligned to x 369, with a `magnifyingglass` icon at 14 pt before it. |
| Suggested card | Top at 689.7. `cardGrouped`. Rows 64.7 pitch. It continues past the bottom of the screen. |
| Connector tile | 40 × 40 rounded square, fill ≈ `bg` (darker than the card), radius ≈ 10 (the `radiusTile` family; foundations §3.4). x 31.3–71.7. **Neutral tile:** an SF Symbol or a coloured letter tile, never a third-party mark. |
| Connector name | `body` (16 regular; cap 12.0), `textPrimary`, x 84.7 (13 after the tile). |
| Connect button | An outline pill (`capsule`), x 283.7–370 (86 wide), y 706.7–737 (30.3 tall). The fill is the card colour (`cardGrouped`) and the stroke is 1 pt `chipStroke` (#404040; reads #313131 on `cardGrouped`). "Connect" is `bodyStrong` (16 semibold; cap 11.3), `textPrimary` (read #F6F6F4). |
| Right-edge strip | The orange "needs you" strip (owned by the chat agent) stays above this sheet too. |

### States and variants
- The rows' "+" is an action ("add"). The chevron leads to detail. Neither is tapped.
- Connected state: not seen.
- Scrolled: not seen. The list is taller than the screen, so it scrolls.

### Interaction
- **‹:** closes the page. It shows `motion.press` (lighter and larger) for about 50 ms
  first.
- Tapping a row, "+", Connect or Search plugins: not seen.

### Motion

#### Present (logo → page), a zoom transition
- **Token:** `motion.zoom` (the system zoom transition, with the logo as the source).
- **Trigger:** tap on the top-bar logo at 21.9 s.
- **What moves:** the whole page grows out of the logo at the top centre (x 201). The
  page's corners are rounded while it grows. The top bar's own logo is covered. The
  chat behind does not move or dim.
- **Tracked feature:** the width of the access card (rest 370), plus two visual
  estimates (*) from frame strips. The start scale is s0 ≈ 0.12 (the size of the logo
  button; estimated).

| t (ms) | 0 | 100* | 167* | 233 | 250 | 267 | 283 | 300 | 333 | 367 | 400 | 450 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| scale | 0.12 | 0.37 | 0.69 | 0.876 | 0.903 | 0.924 | 0.941 | 0.957 | 0.976 | 0.989 | 0.995 | 1.0 |

- **Duration:** ≈ 450 ms.
- **Curve:** the fit is `.spring(duration: 0.39, bounce: 0.07)`, with a 37 ms start
  delay. No visible overshoot. This matches the session page's zoom. **Chosen token:
  `motion.zoom`.**

#### Dismiss (‹ → back into the logo)
- **Trigger:** ‹ tap at 24.85 s.
- **What moves:** the reverse zoom. The card width is 0.99 at 17 ms, 0.94 at 33 ms and
  0.86 at 50 ms. The page then shrinks into the logo (about 0.22 at 150 ms). The frame
  differences drop below noise after ≈ 350 ms. The logo in the top bar is restored at
  the end. Token: `motion.zoom` (system dismiss).

---

## 5. Customize sheet

### Purpose
Set a channel's icon, colour and display name. It opens from the long-press menu item
"Customize #dednets" at 146.3 s and is closed by a downward swipe at 149.6–150.3 s.

### Anatomy

```
          (chat behind, scaled 0.906 and dimmed)
 ┌────────────────────────────────────────┐ y ≈ 314, x 8–394
 │ (Cancel)  Customize #dednets   (Save)  │ Save disabled
 │                                        │
 │                ╔═══╗✓                  │ big icon (≈ 70 × 55)
 │                ╚═══╝                   │
 │                                        │
 │ ( dednets                            ) │ name field (capsule)
 │                                        │
 │ [▣]  ▦   ✉   $   ▮▮  ⊕   ⌖   ⌂        │ 8 per row; [ ] = selected ring
 │  ⬡   ▶   ▭   ✎   ⌕   ♥   ⚇   ▤        │
 │  📖  ✈   🚗  ✂   👜  🎁  🌱  ♪        │
 │    🎨  ⚡  📣  ⚕  ⚖  🎥  </>           │ 7, centred
 │                                        │
 │ (●) ●  ●  ●  ●  ●  ●  ●  ●             │ 9 colours; (●) = selected ring
 └────────────────────────────────────────┘ y 866
```

### Layout and measurements

| Part | Measurement |
|---|---|
| Sheet | Floating. x 8–394 (386 wide; `marginSheet`, 8), top ≈ 314, bottom 866 (552 tall). `sheet` (#151515). Corners `radiusSheetTop` (38) at the top and `radiusSheetBottom` (54) at the bottom, like the More sheet. |
| Cancel | `sizeSheetPill` (38; measured about 78 × 40) glass capsule, x ≈ 23.7–101, centre y ≈ 353. `buttonFill` (#282828; read #2B2B2B → #343434). "Cancel" is `bodyLarge` (17 regular; cap 12.3), `textSecondary` (#BAB7AF; read #B9B9B2), with about 16 pt side padding. |
| Title | "Customize #dednets": `headline` (17 semibold), `textOnSheetTitle` (#FFFFFF). Centred (x 120–281), cap top 347. |
| Save (disabled) | `sizeSheetPill` (measured about 67 × 36) glass capsule, x 311.3–378.7. "Save" is `bodyLarge`, `textDisabled` (#555555; read #575757). Enabled colour: not seen; `textPrimary` (foundations §3.8). |
| Big icon | About 70 × 55 at x 166–236 (centred), y 418–473. The current icon in the current colour (`channel1` #E56E9A; read #E56D9A): an outline stroke about 3 pt wide, with a translucent fill of the same hue (`channelTint` at 25 %: #4A2C3A on the sheet). The icons are **duotone**: outline plus a tinted fill. |
| Name field | A capsule, x 23.3–378.7 (355.3; `marginInSheet`, 16), y 537.7–587.3 (50 tall; radius 25, so `capsule`). `sheetCard` (#1D1D1D). Text "dednets" in `bodyLarge` (17 regular; cap 12.3), `textOnSheetTitle` (read #FDFDFD), at x 39.3 (16 padding). |
| Icon grid | 31 icons: rows of 8, 8, 8 and 7, the last row centred, offset by half a pitch. Each glyph is about 24 × 24 in the current colour, duotone. Column pitch 44.3 (first glyph x 34.7, last 343.3; symmetric about 201). Row pitch 44.3. The first row's glyph tops are at y ≈ 611. The top of the grid is 15 pt below the field. |
| Icon order | check-in-square (selected), calendar, envelope, dollar-in-circle, bar chart, globe, map pin, house / cube, play-on-stack, folder, pencil, magnifier, heart, two people, briefcase / open book, airplane, car, fork & knife, shopping bag, gift, sprout, music note / palette, bolt, megaphone, stethoscope, scales, video camera, `</>` window. |
| Selected icon | A rounded-square ring of 42.7 × 42.7 around the glyph. Stroke about 2 pt, #EAEAEA (ring only; ≈ `textPrimary`). Radius ≈ 12. Ring x 25.3–67.3, y 606.3–641.7. |
| Colour row | 9 swatches at a pitch of 38.3. First centre at x ≈ 44.5. Unselected swatches are 27 pt filled circles. Swatch centre y ≈ 814. |
| Colours | `channel1`…`channel9`: #E56E9A #E8C3C6 #E7BFAB #D58700 #4AB645 #31B281 #BCCADA #619BE9 #9589E7 |
| Selected colour | The swatch shrinks to 25.3 pt and gets a 1.7 pt #EDE9E6 ring (≈ `textPrimary`) of 32.7 pt outer diameter. That leaves a gap of about 2 pt of sheet colour between the swatch and the ring. |
| Bottom | The colour row ends 35 pt above the sheet's bottom. |
| Backdrop | The chat scales to `backdropScale` **0.906** for this 552 pt sheet (re-measured; the first draft said ≈ 0.92), rounds its corners to `radiusDisplay` and dims (`dimSheet`): the same stacked look as §3. |

### States and variants
- **Save** is disabled (grey label) until something changes. The enabled look is not
  seen.
- **Selection change:** not in the video. No icon or colour was tapped. See Motion.
- **Name field focused or keyboard up:** not seen.

### Interaction
- Tap an icon: selects it. Tap a colour: recolours the big icon and every icon in the
  grid. Neither is seen.
- **Cancel:** not tapped. The sheet was **swiped down**.

### Motion

#### Present
- **Token:** `motion.sheet` (the system sheet; by hand `.spring(duration: 0.34, bounce: 0)`).
- **Trigger:** "Customize #dednets" in the long-press menu, at 146.25 s.
- **Tracked feature:** the top of the big icon (rest 419 px at 402-scale = pt). The
  start is assumed at 979 (sheet top just below the screen).

| t (ms) | 0 | 33 | 67 | 100 | 133 | 167 | 200 | 233 | 267 | 300 | 333 | 400 | 467 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0.23 | 0.46 | 0.64 | 0.77 | 0.86 | 0.91 | 0.95 | 0.97 | 0.98 | 0.99 | 0.993 | 0.998 | 1.0 |

- **Duration:** ≈ 450 ms.
- **Curve:** critically damped. The best fit is `.spring(duration: 0.34, bounce: 0.0)`
  (error 8e-5), with a fitted start 50 ms before the first frame. No overshoot.
  **Chosen token: `motion.sheet`.**
- **At the same time:** the backdrop chat scales down to `backdropScale` (0.906), rounds
  its corners and dims (`dimSheet`). The long-press menu disappears at once.

#### Dismiss (swipe down)
- **Trigger:** a drag down at 149.55 s.
- **Drag phase:** the icon top moves 419 → 500 pt over about 430 ms, slowly, following
  the finger.
- **Release phase:** 511 → 545 → 600 → 642 → 694 → 740 → 813 → 850 pt, then off screen
  ≈ 330 ms after release. The backdrop returns to scale 1 and un-dims at the same
  time. Token: `motion.sheet` (system interactive dismiss).

#### Icon and colour selection changes
**Not in the video.** Suggested: move the selection ring between cells with
`matchedGeometryEffect` and `motion.morph` (`.spring(duration: 0.2, bounce: 0)`), and
cross-fade the big icon's colour with the same animation. This is a suggestion, not a
measurement.

---

## 6. Instructions sheet

### Purpose
Edit the standing instructions for a channel. It opens from the long-press menu item
"Instructions" at 156.2 s and closes with Cancel at 159.4 s. The text area takes focus
straight away, so the keyboard rises with the sheet.

### Anatomy

```
 ┌──────────────────────────────────────────┐ top ≈ 62 (edge to edge with the keyboard up)
 │ (Cancel)       Instructions      (Save)  │
 │                                          │
 │  #dednets                                │ channel label
 │ ┌──────────────────────────────────────┐ │
 │ │ You work on the DedNets project|     │ │ text area, 184 tall
 │ │                                      │ │
 │ └──────────────────────────────────────┘ │
 │  Switchboard follows these instructions  │ caption, 2 lines
 │  in this channel and its tasks.          │
 │                                          │
 │ ┌─ keyboard ───────────────────────────┐ │
```

### Layout and measurements

| Part | Measurement |
|---|---|
| Sheet (keyboard up) | Top ≈ 62. Full width (0–402), with top corners `radiusDisplay` (62; a full-height sheet). `sheet` (#151515). With the keyboard down (159.3 s) it drops back to a floating detent with its top at ≈ 120 pt (estimated, from the 1 fps still), with `radiusSheetTop` / `radiusSheetBottom` corners. |
| Cancel | `sizeSheetPill` (38; measured about 87 × 36) glass capsule, x 16–102.7 (`marginInSheet`, 16), centre y ≈ 100. `buttonFill` (#282828; read #29282B → #353535). "Cancel" is `bodyLarge` (17 regular; cap 12.3), `textSecondary` (#BAB7AF; read #B9B8B2). Pressed: the capsule lightens to about #5A5A5A (`buttonFillPressed`, seen at 159.3 s). |
| Title | "Instructions": `headline` (17 semibold; cap 12.3), `textOnSheetTitle` (#FFFFFF; read #FEFEFE). Centred (152.7–249), cap top 94. |
| Save (disabled) | `sizeSheetPill` glass capsule, x ≈ 300–386, `buttonFill` (read #2C2C2C). "Save" is `bodyLarge`, `textDisabled` (#555555; read #575757). |
| Channel label | "#dednets": `body` (16 regular; ascender 11.3), `textSecondary` (read #B8B8B2), at x 32.3. Top at y 151.7, which is 23 pt above the text area. |
| Text area | x 16–386 (370 wide), y 175–359 (184 tall). `sheetCard` (#1D1D1D). `radiusGroup` (26; continuous, fit 25.2). The text is `bodyLarge` (17 regular; cap 12.3), `textPrimary` (#EDEAE9; read #ECEBE9), at x 33.3 (`groupPadH`, 16; measured 17.3), cap top 187 (12 pt top padding). The caret is the system caret. |
| Caption | "Switchboard follows these instructions in this channel and its tasks.": `footnote` (13 regular, 18.3 pitch; cap 9.3), `textSecondary` (read #B8B8B2). Two lines at x 32.7. Cap top 370.7, which is 11.7 below the text area. |
| Backdrop | The sidebar behind scales down (`backdropScale`; about 0.92, estimated), rounds and dims (`dimSheet`), as in §3. |

### States and variants
- **Keyboard up:** the default, because focus is automatic.
- **Keyboard down:** seen for one frame while it dismisses.
- **Save enabled:** not seen.
- **Placeholder:** seen on another channel at 164 s, in `textPlaceholder` (#898983).
  Ours reads "How should Switchboard work in this channel?".
- **Long text:** not seen. The area is fixed at 184 tall and presumably scrolls.

### Interaction
- **Cancel:** dismisses the sheet. It is pressed at 159.4 s.
- **Save:** saves and dismisses. Not seen.
- **Typing:** edits the text.

### Motion

#### Present (with the keyboard)
- **Token:** `motion.sheet` (the system sheet), with the keyboard on `motion.keyboard`.
- **Trigger:** "Instructions" in the long-press menu at 156.2 s.
- **Tracked feature:** the top of the "Instructions" title (rest 281 px = 93.7 pt).
  The start is assumed at 2717 px. The recording drops frames here because the keyboard
  is loading, so only the frames that change are used.

| t (ms) | 0 | 33 | 83 | 117 | 150 | 200 | 250 | 300 | 350 | 400 | 467 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0.12 | 0.51 | 0.71 | 0.83 | 0.88 | 0.94 | 0.98 | 0.985 | 0.994 | 0.998 | 0.999 |

- **Duration:** ≈ 450 ms.
- **Curve:** critically damped: `.spring(duration: 0.30, bounce: 0)`. The fit is rough
  because of the dropped frames. **Chosen token: `motion.sheet`.** The keyboard rises
  at the same time, on the system keyboard curve (`motion.keyboard`). The sheet goes
  straight to its keyboard-up position; there is no separate expand step.
- **At the same time:** the backdrop scales down (`backdropScale`) and dims (`dimSheet`).

#### Dismiss (Cancel)
- **Trigger:** Cancel at 159.45 s.
- **Tracked feature:** the title's top. Offset from rest in pt is 0, 15, 76, 209, 290,
  376, 453, 522, 574, 621, 660, 691, 717, 737 and 753 at 17 ms steps.

| t (ms) | 0 | 33 | 50 | 83 | 117 | 150 | 200 | 233 |
|---|---|---|---|---|---|---|---|---|
| progress (to off screen) | 0 | 0.09 | 0.26 | 0.46 | 0.64 | 0.76 | 0.88 | 0.93 |

- **Duration:** off screen after ≈ 270 ms.
- **Curve:** fit `.spring(duration: 0.33, bounce: 0)`. **Chosen token:
  `motion.sheet`.** The keyboard drops at the same time and the backdrop restores.

---

## 6b. New channel sheet (decided by Luiz, not in the video)

**Derived, not measured. On the design-system tokens (README, "New channel sheet").** The reference video never creates a channel. Luiz chose
the shape on 2026-12-12: a bottom sheet from the sidebar's "+ New channel" row with
three fields (name, project folder, agent), medium and large detents, and the folder
picked on a screen pushed inside the sheet. Every value below is borrowed from the
Customize sheet (§5) for the chrome and from the Add to chat sheet's cards
(`composer.md` §3.6) for the rows, so it reads as their sibling. Code:
`ios/Sources/NewChannel.swift` (`NewChannelSheet`, `NewChannelFolderPicker`), presented
by `newChannelRow` in `Sidebar.swift`.

### Purpose
Make a channel: `POST /channels` with `{name, folder, topic, agent}`. Agents come from
`GET /agents` (without the main agent), folders from `GET /folders`.

### Anatomy

```
 medium detent (floating, `marginSheet` insets, page behind at `backdropScale` and dimmed)
 ┌────────────────────────────────────────┐
 │ (Cancel)      New channel     (Create) │ Create dimmed until valid
 │                                        │
 │ ┌────────────────────────────────────┐ │
 │ │ #   Name                     7/32  │ │ card 1: one 54 pt row
 │ └────────────────────────────────────┘ │
 │   Lowercase letters, digits and -, …   │ caption: the rule, or what's wrong
 │ ┌────────────────────────────────────┐ │
 │ │ ▭   Folder            dednets   ›  │ │ card 2: pushes the picker
 │ │     ─────────────────────────────  │ │
 │ │ ▦   Agent            opencode  ⌃⌄  │ │ a menu
 │ └────────────────────────────────────┘ │
 │   (server error about folder / agent)  │
 │ ┌────────────────────────────────────┐ │
 │ │ ≡   Topic (optional)               │ │ card 3: one line
 │ └────────────────────────────────────┘ │
 └────────────────────────────────────────┘

 pushed: Folder (large detent)
 ┌────────────────────────────────────────┐
 │ (‹)             Folder                 │ system back button (iOS 26 glass circle)
 │ ( ⌕  Search, or type a path          ) │ capsule field
 │ ┌────────────────────────────────────┐ │
 │ │ ⑂  dednets                       ✓ │ │ git repo glyph; ✓ = chosen
 │ │    ~/projects/dednets              │ │
 │ │    ────────────────────────────    │ │
 │ │ ▭  notes                           │ │ plain folder glyph
 │ │    ~/projects/notes                │ │
 │ └────────────────────────────────────┘ │
```

### Layout and measurements

| Part | Value | Borrowed from |
|---|---|---|
| Sheet | `.presentationDetents([.medium, .large])`, system iOS 26 floating sheet (`marginSheet` insets, `radiusSheetTop` / `radiusSheetBottom`), fill `sheet`, no drag indicator | Customize, Add to chat |
| Header | Cancel and Create glass capsules, `sizeSheetPill` (38) tall, `space16` side padding, fill `buttonFill`, labels `bodyLarge`. Cancel `textSecondary`; Create `textPrimary`, `textDisabled` while dimmed. Title "New channel", `headline`, `textOnSheetTitle`, centred. Header `space16` below the sheet top | Customize header |
| Cards | `marginInSheet` (16) inside the sheet, so x ≈24…378 on screen; fill `sheetCard`, `radiusGroup` (continuous). `space20` from the header to card 1, `space20` between cards (after a caption, the caption's `space8` + 20) | Add to chat cards |
| Rows | 54 pt. SF Symbol 18 pt `iconSecondary`, centred 32 pt from the card's left edge; label or field text `bodyLarge` `textPrimary` from x 53; trailing value `bodyLarge` `textSecondary`; chevron 6 × 11 `iconTertiary` (as Add to chat), 24 pt from the right edge | Add to chat rows |
| Divider | `separator` (2 px), from x 53 to 20 pt before the right edge | Add to chat |
| Glyphs | Name `number`; Folder `folder`, or `arrow.triangle.branch` once a git repo is chosen; Agent `cpu`; Topic `text.alignleft` | — |
| Name counter | "7/32", `footnote` monospaced digits, `textTertiary` (`destructive` over 32), 20 pt from the right edge; only while there is text | — |
| Caption | `footnote`, `textSecondary`, `space16` in from the card, `space8` under the card. Errors in `destructive` (system red) | Instructions caption |
| Agent menu | the agent's name `textSecondary` and `chevron.up.chevron.down` 12 pt `iconTertiary`; a system menu of the worker agents | — |
| Picker search | capsule 44 tall, fill `sheetCard`, `magnifyingglass` 16 pt `iconTertiary`, text `bodyLarge` (placeholder `textPlaceholder`), `space8` under the navigation bar | Customize name field |
| Picker rows | min 62 pt: name `bodyLarge` `textPrimary`, path `footnote` `textSecondary` (`~` for the home folder, truncated at the head), `space2` apart; ✓ 15 pt semibold `iconPrimary` (a selection, not an accent), 22 pt from the right edge. Card `space16` under the search field | Add to chat rows |
| Picker empty / error | a 26 pt glyph `iconTertiary` over `callout` centred text `textSecondary`, 36 pt under the search field | — |

### States and variants
- **Empty:** Create dimmed (`textDisabled`, not tappable). The caption shows the rule
  "Lowercase letters, digits and -, up to 32." The Folder row reads "Choose".
- **Typing a name:** lowercased as typed; space and `_` become `-`. Checked live
  against the server's rule (`[a-z0-9-]{1,32}`, not `main` or `all`) and the channels
  already listed. **Invalid name:** the caption turns red and says why ("“.” can't be
  in a name: use a–z, 0–9 and -.", "Up to 32 characters: this is 33.", "“main” is
  reserved.", "There's already a #docs."). Create stays dimmed.
- **Valid:** a good name and a folder light Create. Topic is optional (one line).
- **Creating:** Create's label gives way to a small spinner in the same capsule; the
  fields and Cancel are disabled and the sheet can't be swiped away.
- **Error:** the server's message, verbatim, in red. A name error replaces the name
  caption; a folder error (not a directory, outside the sandbox's root, under
  `~/Library`, a clone failure) turns the Folder value red and shows under card 2;
  anything else (an agent that needs the sandbox, an unbuilt image) shows under
  card 2 too. Editing the field clears its error. Create lights again.
- **Pending approval:** when the server answers `pending: true` (a device paired with
  the main role, under "main starts workers: ask"), a caption "Sent for approval:
  approve it in the main chat." shows for 1.6 s, then the sheet closes as on success.
  The phone is an owner device, so this is the rare case.
- **Agents not loaded:** the menu offers "opencode" alone and a grey caption says
  "Couldn't load the agents: opencode is the default."
- **Folder picker:** loading (a spinner); the list; "No folder matches “x”."; no
  folders ("No project folders on the server. Type a folder's full path above.");
  a server older than `GET /folders` (404: "This server can't list folders yet. Type
  a folder's full path above.") or any other failure. In every state, typing a path
  that starts with `/` (or `~/`) offers a "Use ~/path" row with `folder.badge.plus`.
  The search placeholder is "Search, or type a path" (just "Type a path" for a short
  list).
- **Success:** the sheet closes, the sidebar reloads its channels, selects the new
  one and closes ≈ 350 ms later, after the sheet has gone.

### Interaction
- "+ New channel" in the sidebar presents the sheet at the medium detent. The name is
  not focused at first, so the sheet stays medium until Luiz taps a field.
- Focusing Name or Topic, or pushing the folder picker, moves the sheet to large. It
  can always be dragged between the two.
- Folder row (or its ›) pushes the picker in the sheet's own `NavigationStack`;
  choosing a row pops back with the folder set. ‹ or an edge swipe pops without a
  change.
- Agent row opens a system menu.
- Cancel dismisses; a swipe down dismisses unless creating. Return in Name leaves the
  field; Return in Topic too.

### Motion
None is measured; all of it is system motion or a token, chosen to match §5 ([`motion.md`](motion.md)):
- **Present / dismiss:** `motion.sheet` (the system sheet; Customize measured
  `.spring(duration: 0.34, bounce: 0)`); the page behind scales to `backdropScale`
  (height-dependent, not a fixed 0.92) and dims.
- **Medium → large on focus:** `motion.morph` on the detent selection (not `.snappy`); the
  keyboard rises on its own curve at the same time (as Instructions, §6).
- **Picker push / pop:** the system navigation push inside the sheet.
- **Captions and errors:** change at once. A cross-fade was tried: two sentences on top
  of each other read badly.
- **Success:** the sheet's dismissal, then the sidebar's selection highlight moves
  with its `matchedGeometryEffect` (`motion.morph`, not `.snappy(duration: 0.25)`) and the sidebar slides
  away.

## 6c. New session sheet (decided, not in the video)

**Decided by the sessions agent (Phase B), on Luiz's "implement the way you think it's
better".** The reference never taps "+ New session" (§1 Interaction). It is the New
channel sheet's sibling (§6b), so the two forms read as one family: same chrome, same
cards, same folder picker, same motion. Code: `ios/Sources/NewSession.swift`
(`NewSessionSheet`, `NewSessionFolderPicker`), presented by the Sessions cover's
"+ New session" capsule.

### Purpose
Start a worker session from the phone: `POST /sessions` with `{agent, dir, name}`, plus
`machine` **only when a machine other than this server was chosen**. Agents come from
`GET /agents` (workers only), folders from `GET /folders` (`?machine=<name>` for a
machine, docs/machines.md §7), machines from `GET /machines`.

### Anatomy

```
 ┌────────────────────────────────────────┐
 │ (Cancel)      New session      (Start) │ Start dimmed until a folder is set
 │ ┌────────────────────────────────────┐ │
 │ │ ⌘   Name (optional)                │ │ card 1: one 54 pt row
 │ └────────────────────────────────────┘ │
 │   It names itself from its work if …   │ caption
 │ ┌────────────────────────────────────┐ │
 │ │ ▭   Machine      This server  ⌃⌄  │ │ only when GET /machines lists any
 │ │     ─────────────────────────────  │ │
 │ │ ▭   Folder            dednets   ›  │ │ pushes the folder picker
 │ │     ─────────────────────────────  │ │
 │ │ ▦   Agent            opencode  ⌃⌄  │ │ a menu
 │ └────────────────────────────────────┘ │
 │   (server error about folder / agent)  │
 └────────────────────────────────────────┘
```

### Decisions
- **Same values as §6b** for the sheet, header, cards, rows, dividers, captions, the
  agent menu and the picker. Title "New session", confirm label **Start** (a session
  starts; a channel is created).
- **Name is optional.** The server takes any name and only refuses one a live session
  already has. Glyph `character.cursor.ibeam`. Caption: "Optional: without one it
  names itself from its work." A clash with a live session's name is caught as he
  types ("A live session is already named “x”."), like the channel names.
- **No Topic card**: sessions have none.
- **Machine row, only when there are machines.** `GET /machines` answering 404 (a server
  without the machines feature), an error, or an empty list hides the row, and the
  session starts on this server, as today. With machines, the row sits **above Folder**
  (docs/machines.md §7), glyph `desktopcomputer`, value "This server" by default, a
  system menu: "This server", then each machine by name; a machine that isn't online
  shows its state after the name and can't be picked. Changing the machine clears the
  folder (its roots differ) and, when the machine lists its agents, limits the agent
  menu to them.
- **`machine` is sent only when chosen**: "This server" sends no `machine` field, so an
  older server never sees it.
- **Errors** go under the card they belong to: "a live session is already named" under
  Name; folder errors ("dir must be", "project folder", "refusing to mount", "not a
  directory") turn the Folder value red under card 2; anything else (unknown agent,
  a lost machine) under card 2.
- **Success:** the sheet closes, then the new session's page opens from the Sessions
  cover as any row does.
- **Starting:** Start's label gives way to a spinner in its capsule, the fields are
  disabled, the sheet can't be swiped away (as §6b Creating).

### Motion
As §6b: `motion.sheet` (system sheet), medium → large on focus or when the picker is
pushed (`motion.morph`), the system push for the picker, captions change at once.

## 6d. Machines (decided, not in the video)

**Decided by the machines agent (phase 2 of docs/machines.md), approved by Luiz as a
build. Not measured: every value is a token or a sibling's value.** The reference has no
remote machines. These screens are the iPhone face of docs/machines.md §2 and §6–§8,
and they use the same API as `switchboard machines` (§2.4), so the steps, sentences and
commands are the CLI's. Code: `ios/Sources/Machines.swift` (model, rules, sample),
`ios/Sources/MachinesScreen.swift` (list, detail, edit, remove),
`ios/Sources/MachineAdd.swift` (the add flow).

### Purpose
See and manage the machines the server runs sessions on: their state, agents, folders
and warnings; add one; fix what needs him; edit or remove one.

### Where it lives: a row on the access page
- The access page (§4) gets one more row in its first card, after "Coding agents":
  **Machines**, glyph `desktopcomputer`, detail "This server only" when there are
  none, else the names (or "4 machines" past three) and what needs a look ("lab, w2 ·
  w2: connection lost", "4 machines · 3 need a look"), chevron `chevron.right` (`iconSecondary`) and the dashed "+"
  (Add a machine), the Folders row's pattern. Decided: the access page already lists
  what Switchboard reaches; machines are exactly that.
- A server without the machines feature (404, or "this server has no remote machines
  set up") still shows the row, with that sentence as its detail; tapping it opens the
  page with the same sentence and no "+".
- **The Machines page zooms from its row** (`motion.zoom`, the system zoom transition,
  the row as source), as the access page zooms from the logo: it is the row's content
  grown to full screen (motion.md §5.2, "grows from what you tapped"). ‹ shrinks it back.

### Anatomy

```
 Machines page (full screen, `bg`)              Machine page (pushed)
 ┌────────────────────────────────────────┐     ┌────────────────────────────────────────┐
 │ (‹)          Machines              (+) │     │ (‹)            lab                      │ system nav bar
 │ ┌────────────────────────────────────┐ │     │ ┌────────────────────────────────────┐ │
 │ │ [▣]• lab                         › │ │     │ │ ● Online · heard just now          │ │ state card
 │ │      Online · opencode · 2 warn…   │ │     │ │   luiz@192.168.50.20:22            │ │
 │ │      ───────────────────────────── │ │     │ │   Linux arm64 · sb-node 0.9.3      │ │
 │ │ [▣]  w2                          › │ │     │ └────────────────────────────────────┘ │
 │ │      Connection lost · last heard… │ │     │   Needs you                            │ W8 / key refused /
 │ └────────────────────────────────────┘ │     │ ┌────────────────────────────────────┐ │ not trusted / §8.1
 │   Machines run sessions for this       │     │ │ If you don't run this command, …   │ │
 │   server over SSH.  (footnote)         │     │ │ ┌──────────────────────────(Copy)┐ │ │ `codeBlock`
 └────────────────────────────────────────┘     │ │ │ sudo loginctl enable-linger luiz│ │ │
                                                │ │ └────────────────────────────────┘ │ │
                                                │ │ (Check again)                       │ │
                                                │ └────────────────────────────────────┘ │
                                                │   Warnings                             │
                                                │ ┌────────────────────────────────────┐ │
                                                │ │ Agents here can push with …(Got it)│ │
                                                │ └────────────────────────────────────┘ │
                                                │   Agents · Folders · Connection        │
                                                │   (Check again)  (Remove machine)      │
                                                └────────────────────────────────────────┘
```

### Layout (tokens)

| Part | Value |
|---|---|
| Page | `bg`, full screen. Header: ‹ and + are `sizeSheetButton` glass circles (`chromeGlass`), title "Machines" `headline` `textOnSheetTitle`, centred, as the Sessions cover's header. |
| Cards | `cardGrouped`, `radiusGroup`, `marginScreen` from the edges (the access page's cards). Section labels `sectionLabel` `textSecondary`, `groupPadH` inside the card edge, 28 above, 12 below. |
| Machine row | min 72 pt (the access row). A 40 pt tile (`radiusTile` + 1, fill `bg`) with the OS glyph (`apple.logo` for macOS, `server.rack` for Linux, `pc` for Windows, `desktopcomputer` before the first probe) in `iconPrimary`; the name `body` `textPrimary`; the detail `subhead` `textSecondary`, up to 2 lines; `chevron.right` `iconSecondary`. Separator `separator`, inset to the text. |
| State dot | On the tile's top-right corner, as the Sessions unread dot: `sizeBadge`, ringed in the card colour. **Online: `online` green. Needs him** (not trusted, key refused, host key changed, an unacknowledged warning): **`accentDot`**: orange means "needs you" (principle 3). Connecting, reconnecting, unsupported, error: no dot. |
| Stale look | A lost machine (reconnecting) and its sessions are drawn at `staleOpacity` (0.5, new token, foundations §3.1) with "Connection lost · last heard 4 min ago". Nothing turns red: it is waiting, not failed (machines.md §0). |
| Detail sections | State, Needs you, Warnings, Agents, Folders, Connection, then two buttons. Rows 54 pt, text `body`, values `subhead` `textSecondary`. |
| Code block | `codeBlock` fill with a 1 px `codeBlockRim`, `radiusCard`, inset 16 × 12, `monoCode` `textPrimary`, selectable; Copy is a small outline pill (`chip` fill, `chipStroke`, `footnoteEmphasis`) at its top-right. Copied: the label reads "Copied" for 1.5 s. |
| Pills | "Got it", "Check again", "Trust", "Trust the new key": the access page's outline pill (`cardGrouped` fill, `chipStroke`, `bodyStrong` `textPrimary`, 30.3 tall). Remove machine: a full-width row, text `destructive`. |
| Docs links | `link` colour, `subhead`, with `arrow.up.right` 11 pt; open in the browser. No install commands anywhere (machines.md §4). |

### States (what each row and page says)

| Server state | Row detail | Detail page |
|---|---|---|
| online | "Online · opencode, claude · 2 warnings" (warnings only when unacknowledged; "No agents" when none found) | green dot, "heard just now" |
| connecting | "Connecting…" | spinner in the state card |
| not trusted | "Check its fingerprint and trust it" | Needs you: W7's sentence, the fingerprint in a code block, **Trust** |
| reconnecting | "Connection lost · last heard 4 min ago" (dimmed) | "lab: connection lost", the reason in `footnote`, "Sessions keep running there; they come back when it does." |
| key refused | "Key refused: add the key again" | Needs you: the reason, the public key line (code block, Copy, Share), "Add this line to `~/.ssh/authorized_keys` for luiz on 192.168.50.20", **Check again** |
| host key changed | "Host key changed: connection stopped" | **A stop**: W8's sentence, "Trusted" and "Now" fingerprints in two code blocks, **Trust the new key** (asks once more in an alert, it is the one dangerous button) |
| unsupported | "Windows isn't supported yet" | the reason |
| error | the reason, first line | the reason, **Check again** |

### Warnings (§8)
- One sentence each, in a card, with **Got it** (`POST /machines/{name}/ack`). A
  warning he has acknowledged stays listed under the card, dimmed, without the pill,
  so he can still read it. "Can't tell" items show their sentence ("Whether this
  machine also accepts passwords over SSH: can't tell.") and a Got it too.
- **§8.1 fixes** (a warning with a `fix`) go to **Needs you**, not Warnings: the
  sentence (the consequence), the exact command in a code block with Copy, and
  **Check again** (`POST /machines/{name}/check`). Switchboard never runs it. Got it
  hides it from the row's count but the command stays on the page until Check again
  finds it fixed.
- The row's count is the server's `unacked`.
- **W8 is the only stop.** Nothing else on the page can be used to reconnect until the
  new key is trusted or the machine is removed.

### The add flow: a sheet, the CLI's steps
A floating sheet (`motion.sheet`, large detent, fill `sheet`): Cancel / title / Next.
Unlike §6b's hand-drawn pills, the header is the system navigation bar (glass on iOS 26),
because every step is pushed in the sheet's own `NavigationStack` (system push) and ‹
must go back; its buttons are tinted `textPrimary`, never the accent. Steps and titles:

1. **New machine.** "From your server's SSH config" (only when
   `GET /machines/suggestions` lists any): one row per host, "lab — luiz@192.168.50.20",
   tapping fills the form. Then a card: Name (lowercase as typed, the server's rule
   `[a-z0-9-]{1,32}`, not `this`, `local` or `suggestions`), Host, Port (22), User. A
   second card: **Key**, a menu: "Default key" (the server user's own) or "Custom key";
   custom shows a path field ("~/.ssh/lab_ed25519"). The API doesn't list the server's
   key files yet, so the path is typed (a need, docs/machines.md §3). **Next** sends
   `POST /machines` (the server fetches the host key: up to 20 s, a spinner in the
   pill).
2. **Authorize the key.** The public key line in a code block, Copy and Share
   (`ShareLink`), then "Add this line to `~/.ssh/authorized_keys` for luiz on
   192.168.50.20 (if it isn't there already)." (the server's `authorized_keys`
   path). Next.
3. **Trust the host key.** W7's sentence, the fingerprint in a code block, and
   **Trust** in the header's right pill. If the server couldn't fetch the key, the
   page says so with **Try again**.
4. **Check.** `POST /machines/{name}/check` (up to 90 s): "Connecting to lab…" with a
   spinner, then a checklist: ✓ OS and architecture; each harness ✓ found (version,
   "logged in" / "not logged in" / nothing for can't tell) or ✗ with the server's
   sentence and its docs link; ✓/✗ git ("git isn't installed: channels can't use a
   repo here."). Then the warnings, each with Got it, and the §8.1 fixes. Key
   refused: the reason, the key again, and Check again. Next stays available: a
   machine with problems can still be saved (warn, don't block).
5. **Folders.** One field per root ("~/work"), "+ Add a folder", a footnote with the
   rules (strictly inside a root; not the home folder itself: W4) and, for macOS, "Use
   folders outside Documents, Desktop and Downloads: macOS asks there, and nobody can
   answer over SSH." **Save** sends `POST /machines/{name}` with the roots and closes
   the sheet; the new machine is in the list.

Cancel before step 1's Next sends nothing. After it, the machine is already saved on the
server, so Cancel asks: "lab is saved on the server. Keep it to finish later, or remove
it?" **Keep** / **Remove** (configuration only: `DELETE ?uninstall=0`).

### Detail, edit
- **Agents**: a row per harness, as in step 4. **Folders**: the roots, with Edit.
  **Connection**: Host, Port, User, Key (path, "default" marked), Edit.
- **Edit** pushes a form with the same fields as step 1 (no name: it is the
  machine's key) and the roots; Save sends only what changed (`POST /machines/{name}`,
  nil keeps a field). The server reconnects; its sessions stay up, stale for a moment.

### Remove (machines.md §2.2, the four steps)
"Remove machine" asks, in order, with system alerts (as Rename does):
1. (Switchboard stops using it: no question, it is what Remove means.)
2. **"Also stop all sessions on lab and uninstall Switchboard's layer there?"**
   "Yes, stop and uninstall" / "No, leave them running" / Cancel.
3. Only after Yes: **"Keep the session logs on lab, or delete them?"** "Keep logs" /
   "Delete logs" (destructive) / Cancel.
4. Then `DELETE /machines/{name}?uninstall=0|1&logs=keep|delete`; the page pops back to
   the list, where the row leaves on `motion.list`. Its sessions stay in the history,
   marked "machine removed".

**Offline:** when the machine isn't online, or the server answers that it can't reach
it, step 2 is replaced by "Can't reach lab, so nothing there can be stopped or removed
now. Remove only its configuration from this server?" **Remove configuration** /
Cancel.

### Elsewhere
- **New session and New channel sheets**: the Machine row (§6c) in both, above Folder,
  only when `GET /machines` lists any. The folder picker then reads
  `GET /folders?machine=` and is titled "Folder on lab"; the agent menu offers only the
  harnesses found there; a machine probed with none shows "No agents on lab" and
  Start/Create stays dimmed. A machine that isn't online shows its state and can't be
  picked.
- **Session rows** (Sessions cover §1, and anywhere a session's folder shows): the
  folder becomes **"lab · api"** when the session is on a machine. A stale session (its
  machine lost) is drawn at `staleOpacity` and its subtitle reads **"lab: connection
  lost · last heard 4 min ago"**. It stays in its section: it is not failed. A session
  whose machine was removed reads "machine removed · api".

### Motion
- Machines page: `motion.zoom` from its row; Machine page: system push.
- Add flow: `motion.sheet`; steps: system push inside the sheet.
- Warnings acknowledged and rows added or removed: `motion.list`. State changes
  (dot, detail line): `motion.fade`. The page reloads every 5 s while open (states
  change on their own), and at once after every action.
- Copy → "Copied": `motion.fade`.

### Sample data
`SB_SAMPLE_MACHINES=1` (DEBUG): four machines in different states (lab online with
warnings and a §8.1 fix, w2 reconnecting, mini key refused, old-box host key changed),
two sample sessions on them in the Sessions cover, and an add flow that answers
locally. Nothing is sent to the server. `SB_OFFLINE=1` (DEBUG) runs the app against a
dead address instead of the paired server, for screenshots and UI tests that must not
reach a real server.

---

## 7. Motion summary

| Animation | Seen? | Duration | Measured fit | Token | Background |
|---|---|---|---|---|---|
| Sessions cover present | yes, 124.4 s | ≈ 400 ms + settle | `.spring(duration: 0.49, bounce: 0.14)`; refit 0.51/0.16; 4.3 pt overshoot | `motion.cover` | Not scaled; `scrimCover` (black 0.24), fast |
| Sessions cover dismiss (×) | yes, 128.9 s | ≈ 250 ms off screen | `.spring(duration: 0.48, bounce: 0.17)` toward off screen | `motion.cover` | `scrimCover` fades |
| Open a session from the Sessions cover | **no** | — | — | — | — |
| Session page present (from floating card) | yes, 69.8 s / 168 s | ≈ 400 ms | zoom, ≈ `.spring(duration: 0.38, bounce: 0.06)` | `motion.zoom` | Unchanged |
| Session page present (no source card: "Open session" on message Details) | yes, video 2, 6.43 s | ≈ 400 ms, after the sheet's dismiss + ≈ 230 ms | `.spring(duration: 0.39, bounce: 0.06)` | `motion.slideUp` | Not scaled; black scrim ≈ 0.33 |
| Session page dismiss (swipe) | yes, 84.7 s; video 2 63.3 s, 68.5 s | drag + ≈ 400 ms | interactive zoom dismiss, scale clamps at ≈ 0.70; lands on the card or the strip | `motion.zoom` | Unchanged |
| Session page push / pop | **no** (it's a presentation) | — | — | — | — |
| More sheet present | yes, 80.05 s | ≈ 450 ms | `.spring(duration: 0.45, bounce: 0.11)`; refit 0.48/0.16 (assumed start) | `motion.sheet` | `backdropScale` 0.920, `dimSheet` (~35 %) |
| More sheet dismiss | yes, 83.6 s | ≈ 350 ms | system sheet | `motion.sheet` | Page restores |
| Access page present (logo) | yes, 21.9 s | ≈ 450 ms | zoom, `.spring(duration: 0.39, bounce: 0.07)` | `motion.zoom` | Unchanged |
| Access page dismiss (‹) | yes, 24.85 s | ≈ 350 ms | reverse zoom | `motion.zoom` | Unchanged |
| Customize present | yes, 146.25 s | ≈ 450 ms | `.spring(duration: 0.34, bounce: 0)` | `motion.sheet` | `backdropScale` 0.906, `dimSheet` |
| Customize dismiss (swipe) | yes, 149.55 s | drag + ≈ 330 ms | system sheet | `motion.sheet` | Restores |
| Instructions present | yes, 156.2 s | ≈ 450 ms | `.spring(duration: 0.30, bounce: 0)` (rough) | `motion.sheet` (+ `motion.keyboard`) | `backdropScale`, `dimSheet` |
| Instructions dismiss (Cancel) | yes, 159.45 s | ≈ 270 ms | `.spring(duration: 0.33, bounce: 0)` | `motion.sheet` | Restores |
| Icon / colour selection | **no** | — | — | `motion.morph` (suggested) | — |
| Glass button press | yes | ≈ 100 ms | system glass press: grows ≈ 1.13–1.2× and lightens | `motion.press` | — |

Two families:

- **Zoom from a source (`motion.zoom`):** the session page and the access page. Use
  `matchedTransitionSource` together with `.navigationTransition(.zoom)`.
  With no source on screen the session page slides up instead (`motion.slideUp`,
  second recording).
- **From the bottom:**
  - The More, Customize and Instructions sheets are system iOS 26 sheets
    (`motion.sheet`), floating with `marginSheet` insets, and they scale the backdrop
    (`backdropScale`, height-dependent).
  - The Sessions list is a full-screen cover (`motion.cover`) that slides up full width
    with a visible bounce. It does **not** scale the backdrop; it only adds
    `scrimCover`.

---

## 8. Mapping to Switchboard

### Backend
- **Sessions sheet:** `api.sessions()` → `AgentSession`, excluding `agent == "main"`.
  - "Needs input" = `status == "waiting"`. The subtitle is `folder`.
  - "Your turn" = idle, done, exited or lost. The subtitle is "Stopped <relative time> ·
    <folder>". The server has no "stopped at" time today, so "12 min ago" needs a
    timestamp field (an API gap).
  - The unread dot and strong title need a per-session "seen" flag. Today the code uses
    `isLive`, which is not the same thing.
  - "+ New session": `POST /sessions` from the New session sheet (§6c).
- **Session page:** the session's tasks (`AgentTask`), with `reply` rendered as
  Markdown. The subtitle icon's dot = `isLive` (green) or not.
- **More sheet:**
  - Rename → `POST /sessions/<id>/title` (Rename.swift).
  - Archive → no endpoint yet.
  - Background tasks → no data yet.
  - Open in <agent> → the terminal route.
- **Access sheet:** no backend. Static sample data.
- **Customize:** kept locally (`SidebarStore.setLook`, UserDefaults).
- **Instructions:** kept locally (`SidebarStore.setInstructions`). The server's channel
  `topic` is the default text.

### Branding replacements
- The reference's assistant name under the big logo → **Switchboard**; the section
  label → **What Switchboard has access to**. The logo is our `accent` disc with a
  white wave.
- The "Open in …" action → **Open in <agent>** (for example "Open in opencode"). The
  composer placeholder → **Message <agent>**.
- Caption → **Switchboard follows these instructions in this channel and its tasks.**
  Placeholder → "How should Switchboard work in this channel?".
- Connector rows → generic names with a neutral SF Symbol or a coloured letter tile.
  No third-party names or marks.
- The source card's answer button → **Answer** (chat.md).

### Current code
- `ios/Sources/SessionsSheet.swift`: `SessionsSheet`, `SessionPage`, `MoreSheet`,
  `BackgroundTasksSheet`, `SessionMarkdown`.
- `ios/Sources/Sidebar.swift`: `AccessSheet`, `SidebarCustomizeSheet`,
  `SidebarInstructionsSheet`, `SidebarSheetHeader`.
- `ios/Sources/Rename.swift`: the rename alert and `API.rename`.
- `ios/Sources/AppShell.swift` (read-only): presents `SessionsSheet`, `AccessSheet` and
  the session page with `.fullScreenCover`, and pushes `SessionPage` for routes.

### Where the code differs from the video

Priorities: **[P1]** wrong structure, transition family, navigation, missing component,
feature or state, wrong material. **[P2]** visible measurement mismatch (size ≥ 1 pt,
colour ≥ 10 levels, wrong weight, wrong spring). **[P3]** polish (< 1 pt, small tint,
estimated). Each item reads "code does X; design does Y (token), §ref".

**File: `ios/Sources/AppShell.swift`**

1. **[P1]** Session page: code presents it with `.fullScreenCover` (a slide up) from the
   Sessions list and pushes it in a `NavigationStack` for routes; design zooms it out of
   the floating card and back with an interactive swipe-down dismiss (`motion.zoom`),
   §2 Motion. With no source card (e.g. "Open session" on message Details) the same
   zoom cover slides up (`motion.slideUp`), dimming the chat ≈ 0.33 without scaling
   it, after the Details sheet has dismissed; the dismiss lands on the card or the
   strip (`.matchedTransitionSource` on both), §2 Motion (second recording).
2. **[P1]** Access page: code presents it with `.fullScreenCover` (a slide up); design
   zooms it out of the top-bar logo (`motion.zoom`), §4 Motion.
3. **[P2]** Sessions cover: code uses the default `.fullScreenCover` slide, with no
   bounce and no scrim; design slides up full width on `motion.cover` (0.5/0.15, a
   4.3 pt overshoot) over `scrimCover` (black 0.24), no scale, §1 Motion.
4. **[P2]** Session page grabber: code's overlay draws it at `white.opacity(0.35)`,
   36 × 5, top 6; design is `sizeGrabberPage` (36 × 5, `textTertiary` #7D7A75, y 66,
   below the status bar), §2.

Matches: none.

**File: `ios/Sources/SessionsSheet.swift`**

*Sessions list (`SessionsSheet`)*

1. **[P1]** "Your turn" subtitle: code says "Idle · folder" or "Stopped · folder";
   design says "Stopped 12 min ago · folder" (needs a stop timestamp from the server),
   §1, §8 Backend.
2. **[P1]** Loading state: code has no spinner; design shows a centred system
   `ProgressView` at ≈ (201, 258) before the first load, §1 States.
3. **[P2]** Section labels: code uses 17 **medium** #848386; design is `bodyLarge`
   (17 regular) in `textSystemSecondary` (#87868B), §1.
4. **[P2]** `</>` tile: code centres it in the row; design top-aligns it 15 pt below the
   row top, so it lines up with the first title line in 2-line rows, §1.
5. **[P2]** Subtitle: code uses 14.5 pt; design is `footnote` (13), §1.
6. **[P2]** Chevron: code lands it 24 pt from the card edge; design is 27 pt, §1.
7. **[P2]** Unread dot: code uses `Theme.accent` (#D46A4D), 8 pt; design is `accentDot`
   (#B05035), 7.5 pt, §1.
8. **[P3]** Title–subtitle spacing: code uses 1 pt plus the line height; design has a
   19.3 pt baseline gap; check it, §1.
9. **[P3]** Header: code's `.padding(.top, 6)` puts the button centres at y 84.5 only
   if the safe area is 62; check on device, §1.

Matches: the header → New session gap (45); card radius `radiusGroup`; the `</>` tile
size, fill and glyph; the separator inset (82 → 20 from the edge). The extra "Working"
section is not in the video but is fine.

*Session page (`SessionPage`, `SessionMarkdown`)*

10. **[P2]** Header divider: code draws a 0.5 pt `white.opacity(0.05)` line; design has
    none, the transcript is clipped hard at y 140, §2.
11. **[P2]** Title: code uses 17 semibold; design is `bodyStrong` (16 semibold), §2.
12. **[P2]** Subtitle: code uses 15 pt text and a 12 pt laptop glyph; design is
    `footnote` (13) and a glyph ≈ 15.7 tall, §2.
13. **[P2]** Inline code chip: code sets `white.opacity(0.07)` as the text background,
    with no padding or radius; design is a `cardGrouped` chip, 16.3 tall, ≈ 3.5 pt side
    padding, `radiusSmall` (needs a custom text renderer), §2.
14. **[P3]** List-item gap: code uses 5; design is ≈ 3.8, §2.

Matches: ‹ and … at `sizeTopBarButton` (48); the bullet column (bullet at 25, text at
40); the paragraph gap (18 vs 17.7); the keyboard-up composer margin 8 =
`marginKeyboard` (the video reads 9–10 here, §2 States).

*More sheet (`MoreSheet`)*

15. **[P2]** Detent: code uses `.height(437)`; design is 451 tall (y 415–866). iOS 26
    floating detents exclude the 8 pt inset, so use ≈ `.height(451)` and check on
    device, §3.
16. **[P2]** Header → session card gap: code uses 31; design is ≈ 25 (× bottom 473 →
    card top 497.7); check it, §3.
17. **[P2]** Action rows: code is 51 tall; design is 49.3, §3.
18. **[P2]** Row icons: code uses 15 pt at `Theme.text.opacity(0.8)`; design is ≈ 14 pt
    `iconSecondary` (#BAB7AF), §3.
19. **[P3]** Card radius: code uses 24; design is `radiusGroup` (26), §3.
20. **[P3]** Label start: code gives 46 inside the card; design is 47.4, §3.

Matches: × inset (14 vs 15.7); card inset 16 = `marginInSheet`; separators
(`white.opacity(0.09)`, 46 → 19 inside, ≈ `separator`); the system grabber =
`sizeGrabber`; the system sheet = `motion.sheet`.

**File: `ios/Sources/Sidebar.swift`**

*Access page (`AccessSheet`)*

1. **[P1]** Big logo circle: code fills it flat with `Theme.bar`; design is glass
   (`glassFill`, with a rim) at `sizeBigLogo`, §4.
2. **[P2]** Name: code uses 21 medium; design is `title` (20 semibold), §4.
3. **[P2]** Row labels: code uses 16.5 **medium**; design is `body` (16 regular), §4.
4. **[P2]** Connector names: code uses 17 medium; design is `body` (16 regular), §4.
5. **[P2]** Connect: code uses a 16 medium label on a `white 0.08` (#141414) fill;
   design is an outline pill: `bodyStrong` (16 semibold) on the card colour with a 1 pt
   `chipStroke`, §4.
6. **[P2]** "Search plugins": code uses `Theme.text.opacity(0.85)`; design is
   `sectionLabel` (`textSecondary`), §4.
7. **[P2]** Insets: code insets the cards 17 and the row text 15; design is
   `marginScreen` (16) and `groupPadH` (16; measured 17.3), §4.
8. **[P3]** Card radius: code uses 24; design is `radiusGroup` (26), §4.
9. **[P3]** Suggested tiles: code uses `Color(white: 0.08)` (#141414); design is ≈ `bg`
   (#0E0E0E), §4.

Matches: logo size 95 ≈ `sizeBigLogo` (96).

*Customize sheet (`SidebarCustomizeSheet`, `SidebarSheetHeader`)*

10. **[P2]** Detent: code uses `.height(536)`; design is 552 tall, §5.
11. **[P2]** Corners: code sets `presentationCornerRadius(48)`; design is
    `radiusSheetTop` (38) / `radiusSheetBottom` (54), the system floating sheet, §5.
12. **[P2]** Header pills: code makes Cancel and Save 43 tall; design is `sizeSheetPill`
    (38), §5.
13. **[P2]** Cancel label: code uses `Theme.text`; design is `textSecondary`, §5.
14. **[P2]** Big icon: code draws a 74 pt glyph with 37 pt top padding; design is
    ≈ 70 × 55, icon top at 419 (header centre 353), §5.
15. **[P2]** Name field: code uses 19.5 pt text, 51 tall; design is `bodyLarge` (17),
    50 tall, §5.
16. **[P2]** Icon → field gap: code uses 59; design is 64.7, §5.
17. **[P2]** Icon grid: code uses 46 × 45.5 cells; design pitch is 44.3 × 44.3, §5.
18. **[P2]** Icon glyphs: code uses plain SF Symbols at 26; design is ≈ 24 pt
    **duotone** (outline plus a ≈ 25 % `channelTint` fill), §5.
19. **[P2]** Last icon row: code left-aligns it (an `HStack` of 7); design centres it,
    §5.
20. **[P2]** Swatches: code uses 28 pt circles, pitch 40, and a 33.5 ring with a 2 pt
    stroke, the swatch staying 28 when selected; design is 27 pt, pitch 38.3, the
    selected one shrinking to 25.3 inside a 32.7 ring with a 1.7 stroke, §5.
21. **[P3]** Selection ring: code is 42 with a 2.5 stroke; design is 42.7 with ≈ 2, §5.

Matches: disabled Save `Theme.text.opacity(0.35)` (≈ #535251) = `textDisabled`.

*Instructions sheet (`SidebarInstructionsSheet`)*

22. **[P2]** Channel label: code uses 17 pt; design is `body` (16), §6.
23. **[P2]** Text area: code uses a 16 pt TextEditor with a leading inset of
    17 + 11 + ≈ 5; design is `bodyLarge` (17) starting 17.3 inside the area
    (`groupPadH`), §6.
24. **[P2]** Caption: code uses 14 pt `SB.soft`; design is `footnote` (13)
    `textSecondary`, §6.
25. **[P2]** Corners: code sets `presentationCornerRadius(40)`; design's full-height
    sheet has `radiusDisplay` (62) top corners, §6.

Matches: `.large` detent (top ≈ 62 with the keyboard up); label leading 32 (32.3);
area height 183 (184).

**File: `ios/Sources/Rename.swift`**

Matches: nothing to compare. Rename is not shown in the video (§9, question 7); ours
is a system alert.

---

## 9. Open questions

1. **Opening a session from the Sessions sheet** is not in the video: no row was
   tapped. Recommended: dismiss the sheet, then zoom the page from the tapped row
   (`matchedTransitionSource` on the row). Otherwise reuse the page's presentation.
2. **Push and pop of the session page**: the video only shows a presentation (zoom
   from the floating card, with a grabber). If the app also pushes it inside a
   `NavigationStack` (Route), there's no reference for that motion. Use the system
   push and hide the grabber in that case.
3. **Icon and colour selection animations**: not shown; `motion.morph` is suggested.
   The enabled Save state is not shown either.
4. **The Sessions sheet's pull to refresh and the ⟳ spin**: not shown.
5. **Empty sections and the empty sheet** (no sessions): not shown.
6. **Long press on a session row**: not shown.
7. **The More sheet's actions**: none were tapped. What Rename looks like in the
   reference is unknown; ours is a system alert.
8. **The access sheet's row detail (›), "+" and Connect** flows: not shown.
9. **Whether the session page's transcript fades under the header** while scrolling:
   it was never scrolled. At rest the clip is hard.
10. **The Sessions sheet's 4 px jump when the list loads**: probably an artifact of the
    reference app. Don't reproduce it.
11. **The exact dismiss gesture for the More sheet** (swipe vs tap outside) is
    ambiguous.
