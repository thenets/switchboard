# Foundations: design tokens

Every other doc in `docs/design/` cites the tokens defined here, by name in
backticks. Motion tokens are listed here and specified in
[`motion.md`](motion.md). How the system fits together is in
[`README.md`](README.md).

All values were measured from the reference recording (1206×2622 at 60 fps, a
3× phone, so **px ÷ 3 = pt**). The screen is 402 × 874 pt. Colours were
sampled from flat areas. "Estimated" marks a value that could not be
measured, with the reason. §9 logs every conflict between the area docs and
the value that was chosen.

**Rules for using tokens**

- An area doc names the token, with the raw value in parentheses the first
  time it appears in a section: `card` (#202020).
- A measured value that is within the tolerance of a token (±3 colour
  levels, ±1 pt for sizes, ±2 pt for radii) **is** that token. Write the
  token, not the raw reading.
- A value that belongs to one component only (the floating card's × disc,
  the orb's colours) stays raw in its area doc. If a second component needs
  it, promote it to a token here first.
- The whole app is dark-only.

## 1. Purpose

This doc holds the shared vocabulary of the UI: colours, type, spacing,
radii, sizes, materials, icons, controls and the motion token names. The
samples cover the main chat (0–14 s), the access page (22 s), voice
(46–62 s), the session page and the More sheet (70–84 s), Add to chat
(86–98 s), Tasks (104–110 s), the task page (112 s), Make (120 s), Sessions
(124–128 s), the sidebar (130 and 152–154 s), the channel chat (132–142 s),
Customize (144–150 s) and Instructions (156–160 s).

## 2. Anatomy: where the tokens live

```
┌──────────────────────────────────────────┐  bg #0E0E0E
│ 03:09            ●              ▂▄▆ 29   │  status bar, 0–62 pt
│ (≡)        ( logo )        [⊞•  (L)]      │  glass: sizeTopBarButton 48, logo 64, y 72–120
│░░░░░░░░ scrimTop to ≈111, fade to 150 ░░░│
│ ╭──────────────────────────────╮         │  card #202020, radiusCard 20, marginScreen 16
│ │ body 16/23 textPrimary        │ ╭─────╮ │
│ ╰──────────────────────────────╯ │needs│ │  floating card, radiusFloating 18, needs pulse
│             ╭─────────────────╮  │ you │ │
│             │ bubbleUser       │  ╰─────╯ │  channel-tinted, radiusBubble 20
│             ╰─────────────────╯           │
│ ░░░░░ bg → bgBottom (685–720 pt, Chat only) │
│ ( + Message …            🎙  (●) )        │  glass composer, sizeComposer 52, capsule
│ ( (▮chat) tasks  make )   ( ▭ )           │  glass tab bar 302×60 + 60 circle, gap 8
│                                           │  bottomInset 34
└──────────────────────────────────────────┘
```

## 3. Tokens and measurements

### 3.1 Colour

Hex values are the rendered pixel. "Opacity" is the alpha to use when the
token is translucent over the backdrop named in the table.

#### Surfaces

| Token | Hex | Opacity | Where measured | Notes |
|---|---|---|---|---|
| `bg` | `#0E0E0E` | 1 | everywhere (1.5 s, 22 s, 104 s, 127 s, 153 s) | Screen, sidebar, full-screen pages, the Sessions cover, the floating card's preview. Matches `Theme.background`. The 04:19 screenshot reads #0B0B0B (PNG vs video): the same token. |
| `bgBottom` | `#000000` | 1 | 1.5 s, rows 720–874 pt | **Chat tab only**: behind the composer and tab bar. `bg` fades to black linearly from 685–690 to 720 pt. Tasks and Make stay `bg` to the bottom edge. |
| `card` | `#202020` | 1 | assistant messages, 1.5 s, 133 s | Neutral grey, no warm tint (the code uses `#20201E`). |
| `cardGrouped` | `#1B1B1B` | 1 | access page groups (22 s), session-page inline code chip (170 s) | Inset grouped lists on `bg`. |
| `cardSystem` | `#1A191C` | 1 | Sessions cover cards and New session pill (127 s) | Faint cool tint: this is UIKit's `secondarySystemGroupedBackground` (#1C1C1E) as rendered. Use the system colour on the Sessions list only. |
| `sheet` | `#151515` | 1 | More (80 s), Customize (149 s), Instructions (157 s), Add to chat (93 s), task page (112 s) | Every floating sheet. |
| `sheetCard` | `#1D1D1D` | 1 | More cards (80 s), Add to chat cards (93 s), Customize name field (149 s), Instructions field (157 s) | Grouped rows and fields inside a sheet. |
| `glassFill` | `#FFFFFF` | 0.075–0.08 over backdrop | top-bar buttons `#212121`–`#242424` over `bg`; tab bar and laptop circle `#131313` over black | iOS 26 Liquid Glass, regular. See 3.6. |
| `glassField` | `#FFFFFF` | ≈0.105 over backdrop | composer `#1B1B1B` over black (1.5 s); "Add a task…" `#222222` over `bg` (104 s); voice-row pill `#252525` | The same glass on a larger shape. |
| `tabSelected` | `#252525` | white ≈0.07 over `glassFill` | selected tab capsule (1.5 s, measured #242424) | 1 pt lit rim top and bottom (#4A4A4A), dark 1 pt ring outside. |
| `buttonFill` | `#282828` | 1 | sheet header ×, Cancel, Save (80 s, 93 s, 149 s, 157 s) | Glass on `sheet`; renders #282828 at the top to #2D2D2D at the bottom. |
| `buttonFillPressed` | lighter by ≈ +28 levels on `bg` (#232323 → #3F3F3F, ≡ at 152.3 s); ≈ +60 on a sheet (#282828 → #606060, × at 128.8 s) | — | | The native interactive-glass highlight. See `motion.press`. |
| `chip` | `#191919` | 1 | quick replies (133 s), "Conversation ended" row (104 s) | Stroke `chipStroke`. |
| `chipStroke` | `#404040` | 1 | quick replies, outline pills | 1 pt. Outline pills on `cardGrouped` read #313131; on `bg` #262626–#2B2B2A: same token, anti-aliased. |
| `rowPressed` | `#343434` | 1 | sidebar selected/pressed row (153 s) | Capsule-ish highlight, radius `radiusCard`. Fades to #2F2F2F at its right end. |
| `menu` | system | glass | long-press menu (154 s) | Native `UIContextMenu`. |
| `scrimTop` | `#120F10` | opaque to y ≈111, then linear to clear at ≈150 | top bar on every tab (navigation.md §3.4) | Hides content under the top bar. No blur. Grows by 60 pt while the voice row shows. |
| `dimSidebar` | `#080808` | 0.60 | behind the sidebar (153 s) | One dim, not two stacked. |
| `dimMenu` | `#000000` | 0.50 | behind the context menu (154 s) | |
| `dimSheet` | system | ≈0.35–0.70 | behind floating sheets | The system sheet backdrop: the page behind scales down (see `backdropScale`), rounds and dims. Don't hand-roll it. |
| `scrimCover` | `#000000` | 0.24 | behind the Sessions cover (124 s) | No scale. |
| `backdrop` | `#000000` | 1 | the gutters around a scaled page or a floating sheet | Measured #000600 (noise). |
| `onLight` | `#FEFEFE` | 1 | voice/send disc (1.5 s), Tasks mic disc (104 s) | Its glyph is `iconOnLight`. |
| `onLightPressed` | `#B2B2B2` | 1 | voice disc pressed (49.9 s) | White at ≈70 %. |
| `onLightDisabled` | `#6C6C6C` | 1 | send disc while dictation starts (32.5 s) | |
| `cardInbound` | `#161616` | 1 | native transcript, video 2 (session-native.md §3.3) | Inbound message cards (messages sent into the session by the chat agent or the user), max width 329, `radiusCard`. Also the fill of the failed tool row (`failedFill`, same hex, `radiusTile`) and of the running panel's task row (35 tall). One hex, three uses. |
| `panel` | `bg` + 1 px rim `panelRim` `#282828` | 1 | running panel, video 2 (36.8 s) | The background-tasks panel that drops from the session header: x 8–394 (`marginSheet`), top ≈82, bottom corners `radiusSheetTop`. Re-measured: rim at x 8, top ≈82–83 (video2-motion.md's x 10–392 / top 97 was the mid-morph frame). |
| `panelHelpers` | `#1C1C1C` → `#212121` top to bottom, 1 px top rim `#2F2F2F` | 1 | helpers card inside the panel (session-native.md §3.7) | Outside the panel the same card is `sheetCard`. |
| `codeBlock` | `#1D1D1B`, 1 px rim `codeBlockRim` `#3E3E3C` | 1 | tool detail sheet (session-native.md §3.10) | Code and command blocks; `radiusCard`, inset 16 H × 12 V. |
| `codeInline` | `#242424`, 1 px rim slightly lighter | 1 | inline code in the native transcript (video 2, 13.5 s) | Video 1's session page read `cardGrouped` #1B1B1B (170 s); see §9 (open). |
| `segmentTrack` | `#1D1D1D` (= `sheetCard`) | 1 | segmented control on the session/host Details sheet (session-native.md §3.13) | The first segmented control seen; the system `Picker(.segmented)` on a dark sheet. |
| `segmentThumb` | `#434341` | 1 | its selected segment | |
| `rowSession` | `#262528` | 1 | the session row on the host Details sheet | A cool system-grouped grey like `cardSystem`, one step up. |

#### Text

| Token | Hex | Covers these readings | Where (s) |
|---|---|---|---|
| `textPrimary` | `#EDEAE9` | #EBEBE7–#F6F6F4 (#ECEAE9, #EEEBEA, #ECECEA, #EFEFED, #F0EFEC, #F6F6F4) | messages, row titles, typed text, chip labels, icons (1.5, 22, 104, 153) |
| `textOnSheetTitle` | `#FFFFFF` | #FEFEFE, #FDFDFD | sheet titles "More", "Sessions", "Customize #…", "Instructions", "Add to chat"; the Customize field text; floating-card header text |
| `textSecondary` | `#BAB7AF` | #B6B5AD–#C3C2B8 (#B8B8AF, #B9B8B2, #BBB8B0, #B9B9B7, #BCB9B3, #BBBBBB, #C1C1BB) | section headers, subtitles, meta rows, captions, "Cancel", the caret, sidebar subtitles |
| `textSystemSecondary` | `#87868B` | — | Sessions cover section labels "Needs input", "Your turn" (127): UIKit `secondaryLabel` |
| `textTertiary` | `#7D7A75` | #7A7772–#7E7B76 (#7A7A78, #7B7B75, #7E7A75) | "Show 1 more", task times, step notes, chevrons in lists, the channel-tag chevron |
| `textPlaceholder` | `#898983` | #8A8882–#8D8983 | "Message …", "Add a task…", "Add a reply" |
| `textDictating` | `#97948E` | — | words heard while dictating (35 s), before they become `textPrimary` |
| `textDisabled` | `#555555` | #575757 | disabled "Save" (149, 157) |
| `textDimmedSecondary` | `#91918F` | — | subtitle in a pressed sidebar row (153) |
| `textMuted` | `#898983` (= `textPlaceholder`) | #8C8C86 | native transcript meta: timers, "Thought for …", collapsed tool-row counts (session-native.md). Same value as `textPlaceholder` within 3 levels; one hex, its own name for meaning |

#### Separators and lines

| Token | Value | Where |
|---|---|---|
| `separator` | `#303030` (white ≈0.09 over `sheetCard`/`cardGrouped`/`cardSystem`), **0.67 pt** (2 px; draw `2 / displayScale`) | every grouped list: More, Add to chat, access page, Sessions. Readings #2E2E2E–#313131 and #313033. Inset to the label's leading edge, ending 16–20 pt before the card edge (per area doc). |
| `separatorStrong` | `#353535` (white ≈0.15 over `bg`), 1 pt | the sidebar header rule (y 138), the sidebar tree line (#393939), the needs-row hook (#363636), the Tasks thread line (#343434) |
| `dividerWavy` | `#3B3B3B`, 1 pt sine, period 16 pt, 3.7 pt peak to peak | task page sections (112) |
| `dashedRing` | 1 pt dashed (≈3 on / 2–3 off), `#6B6B6B` on `cardGrouped`; the Tasks empty box uses `#3C3C3C` on `bg` | access "+" circles (22), Tasks empty box (screenshot) |

#### Accent and states

| Token | Hex | Where (s) |
|---|---|---|
| `accent` | `#D46A4D` | (was the logo disc and the voice orb, now the Voice Prompt mark, §3.9) channel-tag hook |
| `accentBright` | `#EA754F` | orange glyphs and labels on dark: channel-tag icon (#E9764F), #infra tag glyph (#EB754F) |
| `accentButton` | `#BE5437` | the Make tab's floating + button (121). Unused since the Make tab was removed (TN-501): not in `Theme.swift`. |
| `accentDot` | `#B05035` | every orange dot: the apps badge (#B35034), the Tasks tab badge, the inline link status dot (#B05033), the Sessions unread dot (#B24F33) |
| `accentNeedsLow` | `#893E2A` | needs-you card and strip, low end of the pulse |
| `accentNeedsHigh` | `#B05035` | needs-you card and strip, high end of the pulse (= `accentDot`; the strip's #A14931–#AD4D33 readings are mid-pulse) |
| `accentDeepFill` | `#2F130C` | Make type chip and web-page tile fill (121). Unused since the Make tab was removed (TN-501): not in `Theme.swift`. |
| `bubbleUser` | channel-derived, see below | user bubbles. Main channel ("Everything", #infra): **`#4C1F12`**. #dednets (pink): **`#431325`** |
| `link` | `#619BEA` | inline session links and their underline (at ≈45 %) (1.5, 133). Readings #6298E3–#619BEA. |
| `success` | `#4AB645` | "Ready for review", the ready ring and active step (104, 112); the same as swatch 5 |
| `destructive` | `#FD4B51` | "Delete" in the context menu (154; also read #FF434C). Implement as the system `.red`. |
| `warningSalmon` | `#DE8481` | the × glyph in the voice row (screenshot) |
| `danger` | `#E87174` | failed tool row text and its triangle in the native transcript (video 2). Softer than `destructive`, which stays for destructive buttons |
| `running` | `#4A8BE1` | running helper squares and live status in the running panel (video 2). Distinct from `link` (#619BEA) |
| `diffAdd` | `#2BCE41` | "+N" line counts in tool rows and detail sheets (video 2). Distinct from `success` (#4AB645) |
| `online` | `#008700` | the host-online dot on the session/host Details sheet (video 2) |
| `codeString` | `#90E15B` | string literals in `codeBlock` (video 2) |
| `codeKeyword` | `#F0A057` | keywords in `codeBlock` (video 2) |
| `staleOpacity` | opacity 0.5 | **decided** (sessions.md §6d): a lost machine's row and its sessions' rows, drawn at half opacity while it reconnects. Not red: stale is waiting, not failed |

**The user bubble is tinted per channel.** Same hue as the channel colour,
saturation × ≈1.25 (capped at 1), HSB brightness ≈0.28. `accent` (#D46A4D,
h 13°, s 64 %, b 83 %) gives #4C1F12 (h 14°, s 76 %, b 30 %). Pink #E56E9A
(h 338°, s 52 %, b 90 %) gives #431325 (h 336°, s 72 %, b 26 %). The formula
comes from two samples; check a third channel when one is available.

**Channel palette** (`channel1`…`channel9`, Customize at 149 s, swatch
centres): `#E56E9A` pink, `#E8C3C6` blush, `#E7BFAB` peach, `#D58700` amber,
`#4AB645` green, `#31B281` teal, `#BCCADA` slate, `#619BE9` blue, `#9589E7`
violet. A channel's icon is drawn in its colour; its icon disc or tile is
the colour at ≈12–30 % over the surface (`channelTint`: 12 % in the header
pill, 25 % for the duotone fill in Customize, 30 % for the sidebar tile). The
main channel and infra use `accent`.

#### Icon tints

Icon tokens alias the text tokens; use the icon name for glyphs.

| Token | = | Where |
|---|---|---|
| `iconPrimary` | `textPrimary` (#EDEAE9) | top-bar glyphs (the ≡ reads #C8C8C4 because of its thin stroke), composer + and mic, the selected tab icon, sheet-button glyphs (#CECEC8–#D4D2C5) |
| `iconSecondary` | `textSecondary` (#BAB7AF) | unselected tab icons, laptop glyph, list-row icons in sheets (#B8B7B0), dictation hint ×, ended-row icons |
| `iconTertiary` | `textTertiary` (#7D7A75) | list chevrons, light bulb and clock in Tasks, done checks |
| `iconOnLight` | `#0E0E0E` (`bg`) | the glyph on an `onLight` disc (reads #1B1B1B–#0E0E0E) |

### 3.2 Typography

**The face.** The recording does not use SF Pro: it uses a geometric
grotesque (tail-less `a`, flat-topped `t`, pointed `w`). Its x-height and
ascender match SF Pro at the same size exactly; it is ≈3.5 % narrower.

- Chat body, "watch forge come back." (1.5 s): x-height 8.67 pt, ascender
  12.0 pt, ink width 174.3 pt. SF Pro 16: 8.67 / 12.0 / 180.7. → **16 pt**.
- Session transcript, "will stay queued." (169.5 s): x-height 9.33,
  ascender 12.67, width 130.3. SF Pro 17: 9.0 / 12.33 / 133.9. → **17 pt**.
- Weight: stem 4.4 px at body size vs 4.0 (SF Regular) and 4.9 (Medium):
  Regular. Expanded and Rounded are ruled out.

**Recommendation:** the system font, SF Pro, standard width, default
design. No bundled font. Optional `.tracking(0.1)` at 15–18 pt.

**Method, and why some area docs read 1 pt high.** A size is the SF Pro
size whose x-height, ascender and width (÷ 0.965) match. Sizes derived from
cap height alone (cap ÷ 0.705) read 0.5–1 pt high on this face; where an area
doc's cap-derived size conflicted with an x-height-and-width measurement,
the latter won (§9).

| Token | Size / weight | Line pitch | Where used (seconds) |
|---|---|---|---|
| `title` | 20 semibold | 26.8 | sidebar app name (153), access page name (22), task page title (112), enlarged-modal title (73) |
| `titleMedium` | 20 medium | — | Tasks filter label "All channels" / "switchboard" (104) |
| `pageTitle` | 18 semibold | — | tab titles in the top bar: "Tasks", "Sessions" |
| `rowTitleLarge` | 18 medium | — | sidebar rows "Everything", "dednets", "+ New channel" (153) |
| `headline` | 17 semibold | — | sheet titles ("More", "Sessions", "Customize #…", "Instructions", "Add to chat"), "Conversation ended", unread Sessions rows, bold runs in `bodyLarge` |
| `bodyLarge` | 17 regular | 23.6 | composer text and placeholder, session-page transcript (170), More and Add to chat rows, Sessions row titles and section labels, Customize field, Instructions text, "Cancel"/"Save" |
| `body` | 16 regular | **23** (paragraph gap +12) | chat reply cards and user bubbles (1.5, 133, 135), access rows, "Show 1 more", Instructions channel label |
| `bodyEmphasis` | 16 medium | — | Tasks row titles (104), header channel pill name (133) |
| `bodyStrong` | 16 semibold | — | "Start", "Connect", "Add a task" outline buttons; bold runs in `body`; session page title; More session-card name |
| `sectionLabel` | 16 regular, `textSecondary` | — | "What Switchboard has access to", "Suggested" (22); "Important · 2", "Can wait · 1" (104) |
| `callout` | 15 regular | 20.5–21.3 | task page summary, steps and updates (112); sent row text (133) |
| `calloutEmphasis` | 15 medium | — | quick-reply chips (133); sent-row title is 15 semibold |
| `subhead` | 14 regular | 18.5 | task-row subtitles and times (104), "Can't make purchases yet" (22), floating Close label is 14 medium |
| `footnote` | 13 regular | 18.3 | channel tag, needs row, timestamps "Fri, 19:24", Sessions and More subtitles, captions under fields, "Connecting…", dictation hint, "15s" |
| `footnoteEmphasis` | 13 semibold | — | task page section headers (112), enlarged-modal session title (73) |
| `caption` | 12 regular | 18 | "Last updated …", step notes (112), strip count (12 semibold), enlarged-modal "Answer" |
| `caption2` | 11 regular | — | sidebar subtitles (153), "Today" (11 medium), floating-card title and "Answer" (11 semibold / medium), floating chip label (11 semibold) |
| `micro` | ≈6.3 regular | 8.5 | the floating card's preview prose (the session page at ≈0.36×) |
| `transcript` | 17 regular | **23.9** | the native session transcript's prose (video 2, x-height 9.33): `bodyLarge` at the transcript's pitch |
| `toolLabel` | 16 regular | row pitch 44 (`sizeToolRow`) | tool rows, "Ran N commands", helper rows in the transcript (video 2) |
| `mono` | SF Mono, ≈15 (session page) / 14 (chat) | — | inline code, on `codeInline` (transcript) or `cardGrouped` (chat), radius `radiusSmall` |
| `monoCode` | SF Mono 13 regular | **16.2** | code and command blocks in `codeBlock`, tool detail sheets (video 2) |

The default text colour is `textPrimary`; secondary lines use
`textSecondary`; placeholders `textPlaceholder`.

### 3.3 Spacing

The base grid is **4 pt**. Use the scale steps `space2` (2), `space4` (4),
`space8` (8), `space12` (12), `space16` (16), `space20` (20), `space24`
(24), `space28` (28), `space32` (32). A measured gap that is not a step (7,
11, 21, 31) stays raw in its area doc.

| Token | Value | Evidence |
|---|---|---|
| `marginScreen` | 16 | cards, composer, tab bar and top-bar buttons span x 16–386 |
| `marginSheet` | 8 | floating sheets are inset 8 left, right and bottom (More: x 8–394, bottom 866) |
| `marginInSheet` | 16 | cards inside a sheet start 15.3–16 pt from its edge (More 80 s, Add to chat 93 s) |
| `marginKeyboard` | 8 | the composer's side margins and its gap above the keyboard while focused (30 s; 9–10 on the session page, 171 s) |
| `cardPadH` | 15 | reply cards and user bubbles: text 15 pt from both edges (14.7–15.7 measured) |
| `cardPadV` | 9.5 | a one-line card or bubble is 38 tall with a 19 pt line box |
| `groupPadH` | 16 | grouped list text 16–17.3 pt inside its card |
| `gapRun` | 2 | between bubbles of one run |
| `gapSameReply` | 4 | between cards of one reply (4.3) |
| `gapMessages` | 28 | between separate replies |
| `gapComposerTab` | 12 | composer bottom 768 → tab bar top 780 |
| `gapChips` | 8 | between chips |
| `gapTabBarCircle` | 8 | tab bar ends 318, laptop circle starts 326 |
| `topBarY` | 72 | top-bar buttons span y 72–120 (centre 96); status bar 0–62 |
| `voiceRowShift` | 60 | the top bar and the top inset move down 60 pt while the voice row shows |
| `bottomInset` | 34 | tab bar bottom 840 → screen bottom 874 |
| Row heights | 49.3 More rows · 54 Add to chat rows · 56 sidebar rows · 64.7 access suggested rows · 68.7 / 93 Sessions rows · 69.7 Tasks rows · 72.7 access rows | component-specific, kept raw in area docs |

### 3.4 Radii

All corners are continuous (squircle), accurate to about ±2 pt.

| Token | Radius | Where |
|---|---|---|
| `radiusSmall` | 4 | inline code chip |
| `radiusTile` | 9 | Sessions `</>` tile; connector tiles 10 |
| `radiusThumb` | 11 | Tasks document thumbnail |
| `radiusHint` | 16 | dictation hint pill, Tasks empty box (≈15) |
| `radiusFloating` | 18 | the floating needs-you card and its strip |
| `radiusCard` | 20 | reply cards, user bubbles (capped at height ÷ 2), sidebar row highlight, context-menu preview platter |
| `radiusBubbleJoin` | 6 | the facing trailing corners inside a run of bubbles |
| `radiusGroup` | 26 | grouped cards and fields: access (24), More (25), Sessions (26), Add to chat (26), Instructions field (25), composer panels (26) |
| `radiusSheetTop` | 38 | top corners of a floating sheet (37–39 measured in three docs) |
| `radiusSheetBottom` | 54 | bottom corners of a floating sheet: `radiusDisplay` − `marginSheet` (52–53 measured) |
| `radiusDisplay` | 62 | the device corner: a full-height sheet's top corners, the app card behind a sheet or the sidebar (≈57–59 after scaling) |
| `capsule` | height ÷ 2 | composer, tab bar, chips, top-bar pill, header pill, Connect/Start/Cancel/Save pills, selected tab, voice row |
| `circle` | — | every round button (see 3.5) |

### 3.5 Sizes

| Token | Value | Where |
|---|---|---|
| `sizeTopBarButton` | 48 | ≡, ‹, the apps+account pill height (96 × 48), the header channel pill height, session-page ‹ and … |
| `sizeLogoButton` | 64 | the top-bar logo (centre y 97.5) |
| `sizeBigLogo` | 96 | the access page logo |
| `sizeComposer` | 52 | composer, "Add a task…", reply bars, voice-bar discs, voice row, collapsed tab button |
| `sizeTabBar` | 204 × 60 | two ≈98 pt segments, Chat and Tasks (the video's 302 had a third, Make, removed in TN-501); selected capsule 98 × 48, inset 4 / 6 |
| `sizeLaptopButton` | 60 | the sessions button |
| `sizeSheetButton` | 44 | sheet header × / ⟳ / ‹ (42–44 measured) |
| `sizeSheetPill` | 38 | sheet header Cancel / Save capsules (36–40 measured) |
| `sizeSmallButton` | 36 | send/voice disc, dictation discs, task page … and × (35), enlarged-modal buttons (35), chips (height) |
| `sizeGrabber` | 57 × 4, `#504F54`, 6 pt below the sheet top | every floating sheet |
| `sizeGrabberPage` | 36 × 5, `textTertiary` (#7D7A75), y 66 | full-screen presented pages (session page) |
| `sizeToolRow` | 44 pitch | tool rows and helper rows in the native transcript (video 2) |
| `sizeOpenButton` | capsule 46.7 tall, `onLight` fill | "Open session" on the message Details sheet (video 2) |
| `sizeBadge` | 8 | `accentDot` badges (apps, Tasks tab); 7.5 on Sessions rows; 6.3 inline link dot |

### 3.6 Elevation and materials

- **Liquid Glass (iOS 26, regular, dark)** covers every bar control: the
  top-bar buttons and pills, the composer and its voice-bar discs, the voice
  row, the tab bar, the laptop circle, sheet header buttons and pills, the
  scroll-to-latest button, the reply bars. Each is a white veil of ≈7.5–10 %
  over whatever lies behind (`glassFill`, `glassField`) plus a lit 1 px rim:
  ≈#5B5B5B at the top fading over ≈4 pt, ≈#4C4C4C along the bottom. No outer
  shadow is visible on the near-black background. Implement with
  `.glassEffect(.regular.interactive(), in: .capsule)` (or `.circle`), or
  `.buttonStyle(.glass)`, inside a `GlassEffectContainer` where shapes morph.
- **Not glass:** reply cards, bubbles, grouped cards and sheets are opaque
  fills. The top of the screen is the `scrimTop` gradient (no blur) under
  the glass buttons; the bottom of the Chat tab is the `bg` → `bgBottom`
  fade.
- **Floating sheets** are opaque `sheet` with no visible shadow, inset
  `marginSheet`, corners `radiusSheetTop` / `radiusSheetBottom`. The page
  behind recedes (`backdropScale`), rounds to `radiusDisplay` and dims; the
  gutters show `backdrop`.
- **`backdropScale` is the system's, and it depends on the sheet's
  height.** Measured: 0.920 behind More (451 pt tall) and Add to chat
  (≈456), 0.906 behind Customize (552), 0.893 behind the task page (630). The
  page's top sits at y ≈50 in every case. Use the system `.sheet`, which
  does this; a hand-made fallback is `1 − 0.000151 × (sheetHeight − 451) −
  0.08`, anchored at the top.
- **Full-screen cover** (Sessions): slides up over an unscaled page with
  `scrimCover`.
- **Floating needs-you card**: opaque, a 2 pt pulsing accent frame around a
  `bg` preview, faint shadow (black ≈15–20 %, radius 8, y 3).
- **Sidebar**: the app card slides to x 334, scales to 0.955, rounds to
  `radiusDisplay` and takes `dimSidebar`.

### 3.7 Iconography

- **Style:** SF Symbols, weight `.regular`, stroke ≈1.5 pt. The selected
  tab icon switches to its filled variant; unselected icons are outlines.
- **Glyph sizes:** ≈20 pt in the top bar and tab bar (`.font(.system(size:
  20))`), 17–18 in the composer, 14 in sheet rows, 12–13 inline.
- **Hit areas:** at least 44 pt; see 3.5.
- **Round glass button (`GlassCircle`)**: glass, `iconPrimary` glyph
  centred, `motion.press` feedback.
- **Badge dot:** `accentDot`, `sizeBadge`, at the glyph's top-right.

### 3.8 Controls

| Control | Spec | Seen at |
|---|---|---|
| Primary disc | `sizeSmallButton` circle, `onLight` fill, `iconOnLight` glyph; pressed `onLightPressed`, disabled `onLightDisabled` | send/voice (1.5), Tasks mic (104) |
| Sheet header pill | glass capsule `sizeSheetPill` tall on `sheet` (`buttonFill`), `bodyLarge` label: `textSecondary` for Cancel, `textPrimary` for Save, `textDisabled` when disabled | Cancel / Save (149, 157) |
| Outline pill | capsule ≈31–43 tall, no fill, 1 pt `chipStroke`, `bodyStrong` label in `textPrimary` | "Connect" (22), "Start" (104), "Add a task" (screenshot) |
| Chip | capsule 36 tall, `chip` fill, 1 pt `chipStroke`, `calloutEmphasis` label, leading ↳ | quick replies (133) |
| Round glass button | `sizeTopBarButton` (top bar) or `sizeSheetButton` (sheets) | everywhere |
| Dashed add | 40 circle, `dashedRing`, + glyph `textSecondary` | access rows (22) |
| Composer | glass capsule `sizeComposer`, see composer.md | 1.5 |
| Sheet field | `sheetCard` fill, `radiusGroup` (a capsule when 50 tall), `bodyLarge` text | 149, 157 |
| Tab bar | glass capsule `sizeTabBar` with a sliding `tabSelected` capsule, plus the `sizeLaptopButton` circle | 1.5, 120 |
| Header pill | glass capsule ≈121 × 48: channel icon disc + name `bodyEmphasis` | 133 |
| Context menu | native `.contextMenu`, destructive row `destructive` | 154 |
| Segmented | system `Picker(.segmented)`, `segmentTrack` / `segmentThumb` | session/host Details sheet (video 2) |
| Toggles | none appear in either video | — |

### 3.9 Brand: the Voice Prompt mark

The identity the owner chose ("Voice Prompt"): one mark joins a command
chevron (every request starts as a prompt), three voice bars (his voice, as
a live waveform) and a cursor (an agent, ready for the next instruction). It
is drawn in code (`ios/Sources/Mark.swift`, `VoicePromptMark`) so it can move.

**Geometry** (a 100 × 100 box): chevron `M14 32 L30 50 L14 68`, stroke 9,
round caps and joins; bars at x 40 / 54 / 68, 8 wide, 24 / 52 / 32 tall,
centred on y 50, radius 4; cursor x 82, y 40, 9 × 20, radius 2.

| Token | Hex | Where |
|---|---|---|
| `brandVoid` | `#0D1014` | app icon background; the mark's bars on light |
| `brandPaper` | `#ECEFF3` | the mark's bars; the wordmark |
| `brandMist` | `#A4ADBA` | secondary text beside the mark |
| `brandLime` | `#C5F03C` | chevron and cursor; the bars while listening. Lime is **voice and live** |
| `brandLimeDeep` | `#5F8000` | lime on a light surface (the white talk button) |
| `brandLimeHead` | `#F2FFD2` | the bright head of a working column |

Lime does **not** replace `accent`: `accent` keeps marking "needs you"
(the identity gives that role to its amber, not to lime).

**Type.** The wordmark is "switchboard", lower case, JetBrains Mono Bold,
tracked −0.02 em; the mark's state labels are JetBrains Mono Bold; the
voice row's label is Inter Medium. Both faces are bundled
(`ios/Sources/Fonts`, SIL OFL 1.1, licences beside them); everything else
stays on the system font.

**States** (the identity's Motion board; `MarkMotion`, 30 fps, colour and
opacity changes cross-fade over 0.3 s `ease`):

| State | App state | Motion |
|---|---|---|
| idle | nothing live; a call connecting or muted; a session idle or waiting | cursor blinks (1.1 s, on 56 %); bars breathe 0.8 ↔ 1 over 3.6 s, ease-in-out, a third of a period apart |
| listening | call `listening` / `asking` | bars lime, 0.35 ↔ 1.25 alternating (0.46 / 0.58 / 0.39 s); with the mic level they follow it (silence 0.35, full voice ≈1.25, 35 % of the swing kept as rhythm); chevron leans 3 units over 0.9 s; cursor steady |
| working | call `sending` / `waiting`; a session busy | bars give way to 3 columns of lime characters (JetBrains Mono, 13 units) with a bright head falling every 80 ms and a fading trail (1, 0.9, 0.6, 0.35, 0.15, then 0.06); cursor blinks 0.5 s; chevron at 45 % |
| replying | call `speaking` | white bars 0.55 ↔ 1.05 alternating (0.8 / 1.05 / 0.7 s), following the playback level when there is one; chevron at 45 % |

Reduce Motion holds the mark still; the state still shows (lime bars,
characters, a dimmed chevron). `SB_MARK_STATE=idle|listening|working|replying`
(DEBUG) holds every mark that follows a state in one, for screenshots.

**Where it is.** The app icon (`ios/design/icon.py`, the box at 82/128 of
the icon on Void); the top bar's logo button and the access page (idle);
the sidebar's lockup (mark + wordmark); the composer's talk button (on
light); above the input in a voice conversation, with the state's name
under it; the voice row on other screens; the floating working card's chip.

## 4. States and variants

- **Pressed (glass button)**: grows ≈1.13–1.2× and lightens
  (`buttonFillPressed`), within ≈70 ms; seen on ≡ (152.3 s, 48 → 54 pt), the
  sheet × (128.8 s) and the voice × (64.9 s). See `motion.press`.
- **Pressed (list row)**: `rowPressed` highlight.
- **Selected tab**: `tabSelected` capsule, filled glyph in `iconPrimary`;
  unselected outlines in `iconSecondary`.
- **Disabled**: label `textDisabled` on an unchanged fill.
- **Dimmed**: `dimSidebar`, `dimMenu`, `dimSheet` or `scrimCover`.
- **Needs attention**: `motion.needsPulse` between `accentNeedsLow` and
  `accentNeedsHigh`.

## 5. Interaction

- Every glass control gives the `motion.press` feedback.
- Every floating sheet has a `sizeGrabber` grabber, except sheets whose
  header is Cancel / title / Save, and can be swiped down to dismiss.
- Full-screen presented pages show `sizeGrabberPage` and dismiss by a
  swipe down.

## 6. Motion tokens

The full table of animations, curves and rules is in
[`motion.md`](motion.md). The names:

| Token | Value |
|---|---|
| `motion.sheet` | system `.sheet`; by hand `.spring(duration: 0.34, bounce: 0)` |
| `motion.cover` | `.spring(duration: 0.5, bounce: 0.15)` |
| `motion.panel` | `.spring(duration: 0.42, bounce: 0.1)` |
| `motion.zoom` | system `.navigationTransition(.zoom)`; by hand `.spring(duration: 0.4, bounce: 0.05)` |
| `motion.tab` | system `TabView`; indicator by hand `.spring(duration: 0.5, bounce: 0.15)` |
| `motion.float` | `.spring(duration: 0.4, bounce: 0.2)` |
| `motion.list` | `.spring(duration: 0.33, bounce: 0.1)` |
| `motion.morph` | `.spring(duration: 0.2, bounce: 0)` |
| `motion.press` | native `.interactive()` glass; by hand: down 70 ms to ×1.15 and +white 0.15, up `.spring(duration: 0.35, bounce: 0.3)` |
| `motion.keyboard` | the system keyboard curve (fits `.spring(duration: 0.26, bounce: 0)`) |
| `motion.fade` | `.easeOut(duration: 0.18)` |
| `motion.needsPulse` | `.easeInOut(duration: 1.1).repeatForever(autoreverses: true)` |
| `motion.orbColor` | `.easeOut(duration: 1.6)` |
| `motion.boil` | a redraw every 1/12 s, no interpolation |
| `motion.panelMorph` | open `.spring(duration: 0.43, bounce: 0.34)`; close `.spring(duration: 0.45, bounce: 0)` |
| `motion.shuffle` | out `.spring(duration: 0.35, bounce: 0.27)`; in `.spring(duration: 0.45, bounce: 0.18)` |
| `motion.slideUp` | `.spring(duration: 0.39, bounce: 0.06)`, scrim ≈0.33, no scale |
| `motion.shimmer` | linear sweep ≈150 pt/s, `.linear(duration: 2.2).repeatForever(autoreverses: false)` |
| `motion.instant` | no animation (`withAnimation(nil)`) |

## 7. Mapping to Switchboard

**Implementation:** `ios/Sources/Theme.swift`. It defines `background`,
`card`, `field`, `bar`, `accent`, `accentDeep`, `text`, `secondary` and
`separator`. It should define every token above, with these names.

**Where `Theme.swift` differs from the tokens:**
- `card` #20201E → `card` #202020: neutral.
- `field` #1B1B19 → the composer is glass (`glassField`), not a fill. Grouped
  lists use `cardGrouped`, sheet fields `sheetCard`.
- `bar` #262626 → bars are glass (`glassFill`), not a colour.
- `accent` #D46A4D matches. Dots and badges are `accentDot` (#B05035); the
  needs-you colour pulses `accentNeedsLow` ↔ `accentNeedsHigh`.
- `accentDeep` #8C3F2A is `accentNeedsLow` only; add `accentNeedsHigh` and
  the pulse.
- `text` #EDEAE9 matches `textPrimary`. Sheet titles are `textOnSheetTitle`.
- `secondary` #969491 is too dark: `textSecondary` is #BAB7AF. Add
  `textTertiary`, `textPlaceholder`, `textDisabled`, `textSystemSecondary`.
- `separator` white 0.08 is close to `separator`; add `separatorStrong` and
  draw list separators at 2 px.
- Missing: `bgBottom` and its fade, `scrimTop`, `sheet`, `sheetCard`,
  `cardGrouped`, `cardSystem`, `buttonFill`, `chip`, `chipStroke`, the dims,
  `onLight`, `bubbleUser` (channel-derived), `link`, `success`,
  `destructive`, `accentBright`, `accentButton`, the channel palette, the
  type scale, spacing, radii, sizes and the motion tokens.
- The font is the system font: right. Chat body is **16 pt with a 23 pt
  line pitch**; the session transcript is 17.

**Branding:** no logos or names live in these tokens. The logo-disc orange
is the Switchboard `accent`.

## 8. Open questions

- The user-bubble formula comes from two channels; check it against a third
  (switchboard violet).
- The glass shadow can't be measured on a near-black background.
- Haptics are out of scope. No toggles, light mode or
  Dynamic Type sizes appear; the scale is given at the default size.

## 9. Reconciliation log

Conflicts between the area docs (video 1) and the two video-2 docs
(session-native.md, video2-motion.md), the value chosen, and why. Every doc
was changed to match.

| Topic | Readings | Chosen | Why |
|---|---|---|---|
| Chat body size | foundations 16; chat.md 17 (x-height 9.0) | **16** (`body`) for cards and bubbles; **17** (`bodyLarge`) for the session transcript | Re-measured: chat x-height 8.67, ascender 12.0, width matches SF 16; the session page measures SF 17. Both docs were right about different screens. |
| Cap-derived sizes (sessions, tasks) | 17 for section labels, access rows, Tasks titles | **16** where re-measured ("Scheduled · 1", "What … has access to", "Files and docs", "infra: health check…") | Cap ÷ 0.705 reads ≈0.7 pt high on this face. Sessions labels "Needs input" re-measured 17 and stay `bodyLarge`. |
| Secondary greys | #B6B5AD … #C3C2B8 across docs | `textSecondary` #BAB7AF | All within ±4 levels: max-sampling of anti-aliased text. |
| Tertiary greys | #7A7772 … #7E7B76 | `textTertiary` #7D7A75 | Same reason. |
| Sessions section label | #87868B | separate `textSystemSecondary` | A genuinely different, cooler colour: UIKit's `secondaryLabel`. |
| Sessions "sheetAlt" | foundations: the sheet is #1A191C | sheet bg is `bg`; **cards** are `cardSystem` #1A191C | Re-sampled at 127 s: bg (14,14,14), cards (26,25,28). |
| Bubble colours | consistent (#4C1F12, #431325) | `bubbleUser` | No conflict; the top-scrim reading #4B1F12 is the same. |
| Needs-you high | #AF4F34 / #B05035 | `accentNeedsHigh` #B05035 = `accentDot` | 1 level apart. `accentStrip` dropped: it is the pulse mid-range. |
| Badge and unread dots | #B35034, #B05035, #B24F33 | `accentDot` #B05035 | Within 3 levels. |
| Link | #6298E3 / #619BEA | `link` #619BEA | Matches the blue channel swatch. |
| Destructive | #FD4B51 / #FF434C | `destructive`, system red | |
| Press feedback | foundations: grows 1.15× and brightens; navigation: lightens, no size change | **grows ≈1.13–1.2× and lightens** (`motion.press`) | Re-measured the ≡ tap at 152.3 s: 48 → 54.3 pt wide and lum 35 → 63 in ≈70 ms. Navigation's frames stopped before the swell. The code's shrink to 0.94 is wrong. |
| Sheet springs | 0.33/0 (foundations, More), 0.34/0 (Customize, ×2), 0.33/0 (task page), 0.30/0 (Instructions), 0.45/0.11 (sessions, More), ≈420 ms (Add to chat) | `motion.sheet` = system sheet ≈ `.spring(0.34, 0)` | Refit every table (motion.md §4): Customize, task page and Add to chat fit 0.32–0.37 with bounce ≤0.06. The two More tables fit 0.48/0.16 but depend on an assumed start; the system sheet is used either way. |
| Sessions sheet | navigation: zooms out of the laptop button; sessions: slides up | **slides up full width**, a full-screen cover, `motion.cover` (0.5/0.15), `scrimCover`, no scale; dismiss slides down | Re-checked 124.3–124.9 s and 128.7–129.2 s frame strips: no zoom either way. |
| Sidebar spring | foundations 0.4/0; navigation 0.42/0.1 | `motion.panel` 0.42/0.1 | Both tables fit 0.44/0.1 (rms .004); 0.42/0.1 rms .006–.007, and it also fits tab paging and zoom closes. Scale 0.955 in both. |
| Background scale behind sheets | 0.92 (sessions, More/Customize), 0.905 (navigation, Customize), 0.892 (tasks), 0.92 (Add to chat) | `backdropScale`: system, height-dependent | Re-measured: 0.920 (More), 0.921 (Add to chat), 0.906 (Customize), 0.893 (task page). All right; it varies with sheet height. |
| Sheet radius | 38–40 est.; 37 top / 53 bottom; 52 all; 38.7 top; ≈40 | `radiusSheetTop` 38, `radiusSheetBottom` 54 | Top fits agree; bottom fits agree and equal display − inset. |
| Sheet fill | #151515 everywhere; tasks code #1F1F1E | `sheet` #151515 | No conflict in the video. |
| Grouped card radius | 24, 25, 26, 26–27 | `radiusGroup` 26 | Within ±2 pt; majority. |
| Grouped card inset in a sheet | composer: x 16 (8 inside); sessions 15.3 | `marginInSheet` 16 | Re-measured Add to chat at 93.8 s: cards at x ≈24, 16 inside the sheet. |
| Separators | 1 pt #2F2F2F; 0.5–0.67 pt white 0.10 | `separator` #303030 at 2 px | Re-measured on four lists: 2–3 px, #2F–#31. |
| Tab bar | 302 × 60 at y 780–840 (all); selected capsule 96 × 56.7 (foundations) vs 98 × 48 (navigation) | capsule **98 × 48**, inset 4 / 6 | Re-measured at 1.5 s: 786–834 tall, 20–118 wide. |
| Composer → tab bar gap | 12 / 13 / 13.3 | `gapComposerTab` 12 | 768 → 780. |
| Collapsed tab bar | navigation: Ø48 circle, field x 54–386; tasks/composer: 52, field x 76–386 | **52 circle at x 16–68, field x 76–386** | Re-measured at 104 s. |
| Tab switch | foundations ≈300 ms, 0.3/0.15; navigation 0.5/0.15 indicator, one spring 0.42/0.1; tasks 0.41/0.05 pages, 0.46/0.1 pill | `motion.tab` (system); pages `motion.panel`; indicator 0.5/0.15 | Pages fit 0.38–0.39/0.02–0.04; 0.42/0.1 is within rms .006–.021. |
| Liquid Glass bars | foundations: glass; navigation: solid with a shadow (estimated) | **glass** (3.6), no custom shadow | Fills change with what is behind them (#131313 over black, #212121 over `bg`). |
| Floating-card motion | chat: tuck 0.3/0.05, untuck 0.32/0.12, glide `.smooth(0.25)` | `motion.float` 0.4/0.2 | Refit chat's own tables: 0.4/0.2 rms .009–.011 for all three. |
| Card padding | `cardPadH` 14 vs 15 | 15 | Text 14.7–15.7 from both edges. |
| Voice row | navigation y 70–121 (51); composer 71–120.7 (50) | y 71–121, `sizeComposer`-family shapes, top bar +`voiceRowShift` 60 | ≤1 pt. Shown on every screen except the main chat (README). |
| Grabbers | sheet 57 × 3.7–4 #504F52–#504F54; page 35–36 × 5 #7D7A75 | `sizeGrabber`, `sizeGrabberPage` | Composer's "18.7 pt below the top" used an estimated sheet top; the sheet top is ≈415, so 6 pt. |
| Running panel geometry | session-native: x 8–394, top 82.3; video2-motion: x ≈10–392, top ≈97 | **x 8–394, top ≈82** (`panel`) | Re-measured at 36.8 s: rim at x 8 (lum 40), panel fill from y ≈83. The 97 reading was taken mid-morph. |
| Transcript type | `bodyLarge` 17/23.6 (video 1, 170 s); 17/23.9 (video 2) | `transcript` 17 / 23.9 | Same face; the pitch differs by 0.3 pt. Kept as its own token so the transcript can be tuned without moving sheets. |
| Muted grey | #8C8C86 (video 2) vs `textPlaceholder` #898983 | `textMuted` = #898983 | 3 levels apart; one value, named for meaning. |
| Inbound card vs failed fill | both #161616 | one hex, `cardInbound` | Same reading; the panel's task row too. |
| Inline code fill | #1B1B1B (video 1, 170 s) vs #242424 (video 2) | `codeInline` #242424 in the transcript | **Open**: may be a different background behind the chip; re-check on one frame per video. |
| Red tones | `destructive` #FD4B51, `warningSalmon` #DE8481, `danger` #E87174 | three tokens | Different roles and hues apart by >10 levels; kept. |
| Strip → working card | video 1 ≈250 ms (`motion.float`); video 2 ≈480 ms (fit 0.74/0.26) | `motion.float` | Video 1 is the cleaner take (video2-motion.md §6.15). Noted in motion.md. |
| Card → session page zoom | video 1 0.38/0.06; video 2 0.43/0.16 | `motion.zoom` (system) | Video 1 kept (video2-motion.md §6.16). |
| Session page entrance | sessions.md: zoom from the card; video 2: slides up | **both**: zoom when there is a source card, `motion.slideUp` when there is none ("Open session" from message Details) | They are different entry points, not a conflict. |
| Panel bounce | motion.md rule: ≤0.1 bounce for screen-sized things | `motion.panelMorph` 0.43/0.34 | Measured on the open; stated exception in motion.md §5. |
