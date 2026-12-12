# Native session view: transcript components

Measured from the **second** reference recording,
`inbox/ScreenRecording_12-12-2026 04-30-56_1.MP4` (78 s, 1206×2622, 60 fps, a 3×
iPhone: px ÷ 3 = pt). It shows another app rendering a coding-agent session natively:
a transcript with tool calls, helpers (subagents), detail sheets and a live panel of
running work. This doc maps those transcript components for Switchboard's native
session view. The harness plan is `docs/native-sessions.md`.

All sizes are in pt and all colours are sampled from flat areas, unless the text says
"estimated". The screen is 402 × 874 pt. Fonts are SF Pro (see `foundations.md` §3.2);
sizes come from cap heights (SF cap height 0.705 em, x-height ≈ 0.53 em).

**Tokens used.** Every shared value is a token from [`foundations.md`](foundations.md)
(colour §3.1, type §3.2, spacing §3.3, radii §3.4, sizes §3.5, motion §6 and
[`motion.md`](motion.md)), named in backticks with the measured value in parentheses
where it helps. Readings within ±4 grey levels of a token use that token. Tokens added
for this doc: `cardInbound`, `panel`/`panelRim`, `panelHelpers`, `codeBlock`/`codeBlockRim`,
`codeInline`, `segmentTrack`, `segmentThumb`, `rowSession`, `textMuted`, `danger`,
`running`, `diffAdd`, `online`, `codeString`, `codeKeyword`, type `transcript`,
`toolLabel`, `monoCode`, `mono`, sizes `sizeToolRow`, `sizeOpenButton`, and motion
`motion.panelMorph`, `motion.slideUp`, `motion.shimmer`. Values with no token that
belong to one component stay raw, marked "(no token, one-off)".

**Related docs, not repeated here:**
- `sessions.md` §2: the session page as seen in the first video (header geometry,
  zoom present, swipe dismiss). This doc supersedes its transcript part.
- `composer.md` §3.7: the session-page composer. This doc only adds the stop ■ button.
- `chat.md`: the chat, the "Sent to <agent> · <title> ›" row and the floating card.
- `docs/design/video2-motion.md` (written by another agent): this video's navigation,
  meaning the session page opening from "Open session" (6.4–7.0 s, `motion.slideUp`: no
  source card, so no zoom), the return to chat (63.3–65.3 s), the floating card morph
  and the card → session zoom (`motion.zoom`, only when opening from a card). Those
  transitions are **not** measured here.

Scratch frames and scripts: `/private/tmp/claude-501/-Users-luiz-projects/caeadea1-437c-5c52-8b59-e9de5c9416c9/scratchpad/design/v2-session/`.

---

## 1. Purpose

The session page shows one agent session as a native transcript instead of a terminal.
The user reads what the agent wrote, sees every tool call as a one-line row, follows the
helpers (subagents) the agent started, opens any row for its full detail, and can type
to the agent or stop it.

Timeline of the video, by what is in this doc:

| Time (s) | What happens |
|---|---|
| 0–1.4 | Chat. "Sent to <agent> · Switchboard server founda… ›" rows (chat.md §3.6). |
| 1.6–5.8 | Tap on a "Sent to" row → **message Details sheet** (§3.12). Dismissed at 5.8. |
| 6.4–7.0 | "Open session" → session page slides up (`motion.slideUp`; no source card, so no zoom; video2-motion.md). **Loading state** 6.6–7.0. |
| 7.0–7.8 | Transcript appears. Header subtitle is "mymac · Working", then swaps to "1 running ⌄". |
| 8–11 | Scrolling: inbound cards with "Show more", tool rows, a helpers card, a Failed row, ↓ button, composer with stop ■. |
| 11.9–14.0 | A "general-purpose helper sent a message" row is expanded, then collapsed. |
| 15.2–19.7 | Tap "Ran git merge…" → **Bash sheet** (§3.10). Dragged to large, back to medium, dismissed. |
| 21.3–25.2 | Tap "Used ReadNotifications" → **tool sheet** with Output only, dragged to large, scrolled, closed with ×. |
| 25.7–28.5 | Live: new text arrives, the transcript scrolls; the header becomes "2 running". |
| 29.3–31.5 | "Show more" on an inbound card → "Show less". |
| 32.6–37 | Tap "2 running ⌄" → **running panel** drops from the header (§3.8). New task rows arrive in it at 34.6 and 36.0. |
| 38.0–53 | Tap "Build New channel sheet · Running" → **helper Details** (§3.9): live "Now" lines, Steps, Prompt with "Show more". |
| 53.9–58.4 | Tap "mymac" in the panel → **session Details sheet** "mymac · On" (§3.13). |
| 59.8–60.2 | The panel is pulled down: it reveals its own header "× Background tasks". |
| 60.9–61.1 | Panel collapses. The stop ■ is gone by now: the agent's turn ended. |
| 63.3–78 | Back to chat (video2-motion.md). |

---

## 2. Anatomy

### 2.1 Session page, collapsed header (9.5 s)

```
┌──────────────────────────────────────────┐
│ 04:31            ●island          ▂▄ ≋ 80│ status bar
│                   ▬▬▬                    │ page grabber, y 66–71
│ (‹)   Switchboard server foundation  (…) │ A header: title
│              1 running ⌄                 │   subtitle (tap = panel)
├──────────────────────────────────────────┤ hairline, y 139.7
│ ◇ general-purpose helper sent a message ›│ E helper-message row
│ ┌──────────────────────────────────────┐ │
│ │ 1 helper                             │ │ F helpers card
│ │ Running   4m 50s                     │ │   status + live timer
│ │ ■                                    │ │   one square per helper
│ └──────────────────────────────────────┘ │
│ 1 running                                │   caption
│ ◇ general-purpose helper sent a message ›│
│ >_ Ran git merge --no-ff -q fn-app -m "…›│ D tool row (one command)
│ ◇ general-purpose helper sent a message ›│
│ Resolving the merge conflict in the Tas… │ C agent text
│ ⋮☰ Ran 2 commands ›                      │ D grouped commands
│ ┌──────────────────────────────────────┐ │
│ │⚠ Failed · Ran python3 - <<'EOF'…    ›│ │ D failed row (red)
│ └──────────────────────────────────────┘ │
│ ⋮☰ Ran 2 commands ›                      │
│ The test still assumed the sample tasks… │
│ >_ Ran sed -i '' '/XCTAssertTrue(board…  │
│ Unit tests pass. Next: run the Go te…(↓) │ G scroll-to-bottom
│ (+  Message <agent>            🎙  (■) ) │ H composer, stop while running
└──────────────────────────────────────────┘
```

### 2.2 Inbound message (12.5 s)

```
│ Is that the New channel form you want?   │ C agent text (plain, full width)
│                                          │
│ (◉) Switchboard  #switchboard            │ B attribution line
│ ┌────────────────────────────────┐       │
│ │ This answers your question     │       │ B inbound card (max 329 wide)
│ │ about the New channel form. …  │       │   7 full lines
│ │ entire screen. Then, after h…  │       │   8th line fades out
│ │ Show more                      │       │   toggle
│ └────────────────────────────────┘       │
│ 🔧 Used ReadNotifications ›               │ D generic tool row
```

### 2.3 Running panel, expanded header (36.5 s)

```
│                   ▬▬▬                    │ page grabber
│ ╭──────────────────────────────────────╮ │ panel, x 8–394, from y 82
│ │      Switchboard server foundation   │ │ title (‹ and … faded out)
│ │             2 running ⌃              │ │
│ │        [⌨•] mymac · Working        │ │ host link (underlined)
│ │ ┌──────────────────────────────────┐ │ │
│ │ │ 1 helper                         │ │ │ F helpers card
│ │ │ Running   5m 17s                 │ │ │
│ │ │ ■                                │ │ │
│ │ └──────────────────────────────────┘ │ │
│ │ 1 running                            │ │
│ │ ( ◌ Build New channel sheet · Running ›)│ I task row (tap = §3.9)
│ │ ┌──────────────────────────────────┐ │ │
│ │ │ 1 helper / Running 20s / ■       │ │ │
│ │ └──────────────────────────────────┘ │ │
│ │ 1 running                            │ │
│ │ ( ◌ Reconcile design docs · Running ›)│ │
│ │                 ▬▬▬                  │ │ panel grabber, y 477
│ ╰──────────────────────────────────────╯ │
│  expands, since the keyboard can …       │ transcript stays in place
```

Pulled further down (59.9 s) the panel shows its own header: "(×)  Background tasks".

### 2.4 Helper Details (45.5 s), inside the panel at full height

```
│ (‹)            Details              (×)  │ y 62–106
│ ┌──────────────────────────────────────┐ │
│ │ ◌ Build New channel sheet            │ │ status card
│ │   Running · 5 min                    │ │
│ └──────────────────────────────────────┘ │
│  Now                                     │
│ ┌──────────────────────────────────────┐ │
│ │ Running N=/private/tmp/claude-50…    │ │ in progress (shimmer)
│ │ Ran SP=/private/tmp/claude-501/-U…   │ │ latest done
│ │ Ran cd /private/tmp/claude-501/-…    │ │ older, dimmer
│ └──────────────────────────────────────┘ │
│  Steps 49                                │
│ ┌──────────────────────────────────────┐ │
│ │ ⋮☰ Ran 43 commands, read a file, +860›│ │ step summary
│ │    created 4 files                   │ │
│ └──────────────────────────────────────┘ │
│  Prompt                                  │
│ ┌──────────────────────────────────────┐ │
│ │ You work in the git worktree /Use…   │ │ the helper's prompt, Markdown
│ │ What Luiz decided:                   │ │
│ │  • A bottom sheet, opened from the…  │ │
│ │ Show more                            │ │
│ └──────────────────────────────────────┘ │
│                  ▬▬▬                     │ panel grabber, y 824
```

### 2.5 Bash sheet, medium detent (16.5 s)

```
│ (page pushed back: scale 0.92, dimmed)   │
│ ╭──────────────────────────────────────╮ │ floating sheet, x 8–394
│ │                ▬▬▬                   │ │
│ │               Bash               (×) │ │ tool name
│ │  Command                          ⧉  │ │ label + copy
│ │ ┌──────────────────────────────────┐ │ │
│ │ │ git merge --no-ff -q fn-server   │ │ │ monospace, highlighted
│ │ │ -m "Merge fn-server: …"  && echo │ │ │
│ │ └──────────────────────────────────┘ │ │
│ │  Output                           ⧉  │ │
│ │ ┌──────────────────────────────────┐ │ │
│ │ │ 8dd4439 Merge fn-server: …       │ │ │ monospace, plain
```

The message Details sheet (§3.12) and the session Details sheet (§3.13) are sketched in
their sections.

---

## 3. Layout and measurements

### 3.1 Page

| Part | Measurement |
|---|---|
| Page | Full screen, `bg` (#0E0E0E). It is a presented card with a grabber (sessions.md §2). |
| Page grabber | `sizeGrabberPage` (36 × 5 capsule, `textTertiary` #7D7A75). Centred, y 66.3–71.3. |
| Transcript column | x 16–386 (`marginScreen` 16). |
| Scroll indicator | System, right edge (x 396–399), #787878 (system, no token). |
| Bottom | Content scrolls under the composer; `bg` fades to black from y ≈ 776 (13→8 by 832), as in `foundations.md` `bgBottom`. |

### 3.2 A. Header (collapsed)

| Part | Measurement |
|---|---|
| ‹ Back, … More | Glass circles `sizeTopBarButton` (48 × 48). ‹ at x 16–64 (`marginScreen`), … at x 338–386, both y 86–134 (centre 110). Fill #212121 at the top to #282828 (`glassFill`). ‹ glyph `iconPrimary` (#EBEBE7), medium. … three 2.7 pt dots, `iconPrimary` (#EBEBE9). Same as sessions.md §2. |
| Title | `bodyStrong` (16 semibold, cap 11.3), `textPrimary` (#EDEAEA). One line, centred at x 201, cap top y 96.3. Truncates at the end. |
| Subtitle, helpers running | "1 running" / "2 running", `footnote` (13 regular, digit cap 9.3), `textSecondary` (#BAB8B2), then `chevron.down` 9.4 × 5.3 pt at a 7.7 pt gap (no token, one-off), same colour. Centred as a group (x 163.7–235.7), cap top y 115. |
| Subtitle, nothing running | `laptopcomputer` glyph (≈ 13 × 10, `iconSecondary` #B7B7B0) with an `online` dot (#008700, ≈ 5 pt) at its bottom-right, then "mymac" **underlined**, then " · Working", `footnote` `textSecondary` (#BBBBB5). Group x 134–268, y 114–129 (7.4 s). |
| Hairline | `separator` (#303030), 1 px (0.33 pt; the list separator is 2 px), full width, at y 139.7. Content is clipped under it. |
| Header background | Opaque `bg` from 0 to 140. |

Which subtitle shows: "N running ⌄" whenever at least one helper or background task
runs; otherwise the host line "mymac · Working" (or "· Idle", estimated). The
expanded header shows both (§3.8).

### 3.3 B. Inbound message (user role) and its attribution line

Everything sent **to** the agent (by the user, by the chat agent, by a channel) is a
card. Everything the agent writes is plain text (§3.4).

| Part | Measurement |
|---|---|
| Attribution line | Avatar + sender + channel. Baseline y ≈ 252 for a card starting at 264.7 (12.7 pt gap below the line). |
| Avatar | 20 pt circle (x 18–38) with a hairline #3A3A3A edge (no token, one-off) on `sheet` (#151515), holding a 14.3 pt disc (x 20.7–35) in `accent` (#D46A4D) with a white glyph. Sizes: no token, one-off. **Branding:** our mark or the sender's initial, never the reference app's logo. |
| Sender | The reference app's name in the video → **"Switchboard"** (or the sending agent's name). `subhead` size, semibold (14, cap 9.7), `textSecondary` (#BBB8B9), x 48. |
| Channel | "#switchboard", `subhead` (14 regular), `textSecondary` (#B9B9B8), ≈ 6 pt after the sender. |
| Card | x 16–345: **max width 329**, left aligned, 41 pt short of the right margin. Fill `cardInbound` (#161616). `radiusCard` (≈ 20, continuous; estimated: the corner is antialiased). No border. |
| Card padding | Text at x 30.7 (`cardPadH` 15; 14.7 measured), first cap top 15.3 pt below the card top, "Show more" baseline 11 pt above the bottom. |
| Text | `transcript` (17 regular, cap 12.3, line pitch 23.9), `textPrimary` (#EDEBEA). Markdown as in §3.4. |
| Truncation | 7 full lines; the 8th fades from `textPrimary` to `cardInbound` (measured #868684 mid-line), then "Show more". |
| Show more / Show less | `subhead` (14 regular, cap 9.7), `textSecondary` (#B9B8B3), x 30.7, 8 pt below the faded line's baseline. |
| Gap after a card | ≈ 26 pt to the next row's text (501 → cap 527, 12.5 s; no token, one-off). |

The helper's message, when its row is expanded (§3.6), uses this same card
(x 16–345, `cardInbound`), starting 13 pt under the row, with no attribution line.

### 3.4 C. Agent text

| Part | Measurement |
|---|---|
| Body | `transcript` (17 regular, cap 12.3, x-height 9.5, line pitch 23.9), `textPrimary` (#EDEBEB), x 16–386 (`marginScreen`). No bubble or card. |
| Paragraph gap | ≈ 17 pt extra (sessions.md §2: 41.3 baseline to baseline; no token, one-off). |
| Bold | Semibold, same colour ("**Rebuilding the rest from the video:**", 27 s). |
| Lists | "•" at x 26, text at x 40.7 (sessions.md §2). Numbered lists "1." the same, with a bold item (13.5 s). |
| Inline code | `mono` (SF Mono ≈ 15), `textPrimary` (#ECEBEA) on `codeInline` (#242424, 1 px rim slightly lighter), `radiusSmall` (≈ 4, estimated), hugging the text; it wraps by itself across lines (13.5 s). Video 1 read `cardGrouped` here; open in foundations §9. |

### 3.5 D. Tool-call rows

All rows share one layout: a 24 pt icon column centred at x 28, then the label at
x 49.3, then a chevron that **follows the text** (not pinned right) unless the label is
truncated. Row pitch `sizeToolRow` (**44 pt**, a full tap target).

| Part | Measurement |
|---|---|
| Row height | `sizeToolRow` 44 (text tops 315 → 359 → 403 at 9.5 s). |
| Label | `toolLabel` (16 regular, cap 11.0, x-height 8.7). One line, truncated in the middle of the command with "…" at the end. |
| Verb colour | "Ran", "Used" in `textSecondary` (#BAB8B5). |
| Object colour | The command or tool name in `textPrimary` (#EDEAEA): "Ran **git merge --no-ff …**". |
| Grouped label | "Ran 2 commands" is **all** `textSecondary` (#BAB8B2). |
| Chevron | `chevron.right` ≈ 6 × 11, `iconSecondary` (#B8B8B1) after a "Ran N commands" label (gap 11.7 pt, no token, one-off), `iconTertiary` (#7B7A75) on helper rows; pinned at x 367–373 when the label truncates. |
| Icons (all `iconSecondary`, #B8B8B2) | `>_` terminal (`apple.terminal`-like), 16 × 14, x 20–36: one shell command. `⋮☰` list (`list.bullet`), 18 × 17, x 19–37: a group of commands. Wrench (`wrench.and.screwdriver`-like), ≈ 16 × 16: any other tool ("Used ReadNotifications"). |
| Failed row | A pill x 16–386, 28.3 tall (y 511.7–540; no token, one-off), fill `cardInbound` (#161616), `radiusTile` (≈ 10, estimated). `exclamationmark.triangle` 13 × 12 at x 25.3. Text `footnote` (13 regular, cap 9.3) at x 45.3, **all** in `danger` (#E87174): "Failed · Ran python3 - <<'EOF'…". Chevron `iconTertiary` (#7A7A77) pinned at x 367–373. 3.7 pt above and ≈ 4 pt below the neighbouring rows. |

**Grouping rules (inferred from 9.5 s, 12.5 s, 27 s):**
- One shell command alone: `>_ Ran <command>`.
- Two or more shell commands in a row, with no agent text between them:
  `⋮☰ Ran N commands`. The video never opens one (see Open questions).
- A failed command is **never** folded into a group. It breaks the run, so
  "Ran 2 commands / Failed · Ran … / Ran 2 commands" can appear.
- Any other tool: `🔧 Used <ToolName>` (MCP tools by their short name).
- Agent text between tool calls ends the group ("Resolving the merge conflict…").

### 3.6 E. Helper-message row

"◇ **general-purpose** helper sent a message ›"

| Part | Measurement |
|---|---|
| Icon | `diamond` outline, 10.3 × 10.3 (x 23–33.3), `iconSecondary` (#B8B8B2), on a 22 pt `cardGrouped` circle (#1A1A1A, estimated, faint; size no token, one-off). |
| Label | `toolLabel` (16). The helper type (**general-purpose**) is semibold `textPrimary` (#ECEBEA); "helper" is regular `textSecondary`; "sent a message" is regular `textPrimary`. |
| Chevron | `chevron.right`, `iconTertiary` (#7B7A75), x 337–343, 4.7 pt after the text. Turns to `chevron.down` when expanded. |
| Expanded | The helper's message appears below as an inbound-style card (§3.3), 13 pt under the row text. |

### 3.7 F. Helpers card (inline in the transcript and in the panel)

Marks the point where the agent started helpers. One card per launch batch.

| Part | Measurement |
|---|---|
| Card | x 16–386 (`marginScreen`), 91.3 tall (y 182.7–274 at 9.5 s; no token, one-off), fill `sheetCard` (#1D1D1D); in the panel `panelHelpers` (#1C1C1C → #212121, top to bottom, 1 px #2F2F2F top rim). `radiusCard` (≈ 20, estimated). |
| "1 helper" | `body` size (16 regular, digit cap 11.0), `textMuted` (#8C8C86), x 31.3, cap top 20 pt below the card top. "N helpers" when several (estimated plural). |
| "Running" | `subhead` (14 regular, cap 9.4, estimated 13–14), `textPrimary` (#F6F6F5), x 32, 26 pt below "1 helper". |
| Timer | "4m 50s", "5m", "17s", same size, `textMuted` (#8A8886), x 98.3. Format: "17s" under a minute, "4m 50s", and "5m" at an exact minute (20.5 s). Ticks every second. |
| Helper squares | One 8 × 8 rounded square (radius ≈ 2; no token, one-off) per helper, at x 32–40, 11 pt below "Running". `running` (#4A8BE1) while running. Other states are not seen (estimated: `success` done, `danger` failed, `textTertiary` stopped). |
| Caption | "1 running", `footnote` (13 regular) `textSecondary` (#BAB8B2), x 16.7, cap top 7.7 pt under the card. |

### 3.8 G. Running panel (header expanded) and "Background tasks"

| Part | Measurement |
|---|---|
| Panel | `panel`: drops from the header, x 8–394 (`marginSheet` 8), top y ≈ 82 (82.3; re-measured, see foundations §9), bottom ≈ 489 with two batches (grows with content). Fill `bg` (#0E0E0E), 1 px rim `panelRim` (#282828), bottom corners `radiusSheetTop` (≈ 38, estimated). The page behind darkens slightly (#0E0E0E → #0D0D0D; no token, one-off). |
| Header in the panel | ‹ and … are gone. Title as collapsed. "2 running ⌃" (chevron up). Third line: the host line of §3.2, with "mymac" underlined: it is a link to §3.13. |
| Batch cards | §3.7 (`panelHelpers`), at x 16–386 (`marginScreen`). First card top 152 (10 pt under the host line). |
| Task row | One per helper, under its batch caption: a capsule x 16–386, 35 tall (no token, one-off), fill `cardInbound` (#161616). Spinner (`ProgressView`-like arc, 13 × 13, `iconSecondary` #BBBBB8) at x 25. Label "Build New channel sheet · Running", `bodyLarge` (17 regular, cap 11.7), `textPrimary` (#F4F4F3), x 46. Chevron `iconTertiary` (#7E7E7E) at x 365–372. |
| Spacing | Card → caption 7.7; caption → task row ≈ 14 (caption 253 → row 267.7); task row → next card ≈ 8 (`space8`). 7.7 and 14 are off-grid: no token, one-off. |
| Panel grabber | `sizeGrabberPage` (36 × 5 capsule, `textTertiary` #7D7A75), 7 pt above the panel bottom (y 477.3 with two batches). |
| Pulled down (59.9 s) | The panel slides down past its rest and shows a header: × glass circle `sizeSheetButton` (44, x 16–60, y 77–121) and "Background tasks", `headline` (17 semibold) `textOnSheetTitle`, centred at y 98. The batch list follows. |

### 3.9 H. Helper Details (pushed inside the panel, full height)

| Part | Measurement |
|---|---|
| Container | The panel grows to the full screen: fill `sheet` (#151515), top corners concentric with the screen (`radiusDisplay`), panel grabber at the **bottom** (`sizeGrabberPage`, 36 × 5 at y 823.7). |
| Bar | ‹ glass circle `sizeSheetButton` (44, x 16–60, y 62–106), "Details" `headline` (17 semibold) `textOnSheetTitle` (#FFFFFF) centred at y 84, × glass circle `sizeSheetButton` (x 341–385). Fill `buttonFill` (#282828), glyph `textOnSheetTitle` (#FDFDFD). |
| Cards | x 16–386 (`marginInSheet` 16), fill `sheetCard` (#1D1D1D), `radiusCard` (≈ 20, estimated). Content inset 21 pt (text at x 37.3; no token, one-off). |
| Status card | y 144–187.3 (43.3). Spinner 13 × 13 at x 37 + title "Build New channel sheet", `bodyStrong` (16 semibold, cap 11.0) `textPrimary` (#EDECEB) at x 56. Subtitle "Running" → "Running · 5 min", `footnote` (13 regular) `textSecondary` (#BAB9B3) at x 57, 9 pt under. |
| Section label | "Now", "Steps", "Prompt": `callout` (15 regular, cap 11.0), `textSecondary` (#B9B9B4), x 37.3, 42 pt below the previous card, 26 pt above the next card (both no token, one-off). "Steps **47**": the count in `textTertiary` (#7C7B76), 6 pt after. |
| Now card | y 266.3–339.7 (73.4), three lines, pitch ≈ 24: **line 1**, the step in progress, `bodyLarge` (17, cap 12.3), base `textSecondary` (#B8B8AE) with `motion.shimmer` (§6.12): "Running N=/private/tmp/…". **Line 2**, the last finished step, `toolLabel` (16, cap 11.0) `textSecondary` (#BBB8B7): "Ran SP=…". **Line 3**, the one before, `toolLabel` `textTertiary` (#7D7C78). Each truncates at the end. |
| Steps card | y 418.7–479.7 (61). `list.bullet` icon at x 38 + "Ran 43 commands, read a file," / "created 4 files", `toolLabel` (16 regular) `textSecondary` (#B8B8B8) at x 68, wrapping, with "**+860**" in `diffAdd` (#2BCE41) and a chevron `iconSecondary` (#B9B9B3). While steps are still loading, a small system spinner is centred under it (38–40 s). |
| Prompt card | From y 558.3. The helper's prompt as Markdown: `transcript` (17 regular, line pitch 23.9) `textPrimary` (#EDECEB), bold runs and headings ("**What Luiz decided:**"), bullets, inline code chips (`mono` on `codeInline`). Clamped to 8 lines + fade + "Show more" (`subhead` 14, `textSecondary` #B9B8B3), like §3.3. Expanded, the page scrolls (48 s). |

### 3.10 I. Tool detail sheet (Bash and generic)

| Part | Measurement |
|---|---|
| Sheet, medium | Floating: x 8–394, top ≈ 415, bottom 866 (`marginSheet` 8). Fill `sheet` (#151515), corners `radiusSheetTop` / `radiusSheetBottom`. Grabber `sizeGrabber` (57 × 4, #504F54) at y 420.7. |
| Sheet, large | Full width x 0–402, top y 62. A header band (62–132) of system glass blurs the content scrolling under it, with a 1 px `separator` line (#333333) at y 131.7 (the iOS 26 scroll-edge effect; system). |
| Page behind (medium) | Pushed back: `backdropScale` (≈ 0.92, x 16–386), top at y 56 over `backdrop` (#000600), dimmed by `dimSheet` (`bg` 14 → 10, #0A0A0A). |
| Title | The tool name: "Bash", "ReadNotifications". `headline` (17 semibold, cap 12.3), `textOnSheetTitle` (#FEFEFE), centred, cap top 15 pt under the grabber. |
| × | `sizeSheetButton` circle (42.4, x 336.3–378.7), `buttonFill` (#282828), glyph `iconPrimary` (#D2D2C8). Centred on the title line. |
| Section label | "Command", "Output": `callout` (15 regular, cap 10.7), `textSecondary` (#BAB8B3), x 39 (aligned with the block text). 20 pt (`space20`) above its block. |
| Copy button | `square.on.square`, ≈ 17 × 14, `iconSecondary` (#B9B9B7), right-aligned at x 345–362, on the label line. Copies the block. |
| Code block | x 23.3–378.7 (medium) or 16–386 (large). Fill `codeBlock` (#1D1D1B), 1 px rim `codeBlockRim` (#3E3E3C), `radiusCard` (≈ 20, estimated). Inset 16 H, 12 V (`space16`, `space12`). Height hugs the text (Command 166 pt for 8 lines). |
| Monospace | `monoCode` (SF Mono 13, x-height 6.7, ascender 9.3, line pitch 16.2), wraps at any character. Plain #E6E6EA (no token: 7 levels cooler than `textPrimary`; one-off for code text). |
| Shell highlighting | Command only: strings `codeString` (#90E15B), builtins ("echo") `codeKeyword` (#F0A057), the rest plain. Output is not highlighted. |
| Block spacing | Command block bottom → "Output" label cap: 36 pt (no token, one-off). |
| Generic tool | "ReadNotifications" has only an **Output** block (no input shown), same style. |

### 3.11 J. Scroll-to-bottom and composer while running

| Part | Measurement |
|---|---|
| ↓ button | 40 pt glass circle (no size token, one-off), x 346–386, y 724–764 (16 pt above the composer). Liquid Glass (`glassFill`, #232323–#2D2D2D; lit rim #5B5B5B top, foundations §3.6). `arrow.down` 17.3 tall, `iconPrimary` (#F6F6F4). Shown whenever the view is not at the bottom (9–60 s). No unread badge in the session view. |
| Composer | As composer.md §3.7: glass capsule (`glassField`) x 16–386, y 780–832 (`sizeComposer` 52). "+" `iconPrimary` (#ECEAE9) at x 33.7; placeholder "Message <agent>" `bodyLarge` (17) `textPlaceholder` (#8A8986) at x 66.3 (the reference app's agent name → **"Message opencode"** etc.); mic `iconPrimary` (#EDEAEA) at x 307–325. |
| Stop ■ | **While the agent's turn runs**: a `sizeSmallButton` circle (36) `bg` (#0F0F0F) at x 342–378 (inset 8 from the capsule's right end), holding a 12 × 12 rounded square (radius ≈ 2; no token, one-off) `textPrimary` (#F6F6F4). When the turn ends (by 59 s) the stop button is gone and the mic moves to the trailing slot (x ≈ 351–369). |

### 3.12 K. Message Details sheet (1.6–5.8 s)

Opened from a "Sent to <agent> · <title> ›" row in the chat.

```
╭──────────────────────────────────────╮ floating, x 8–394
│                ▬▬▬                   │
│ (×)           Details                │
│ Switchboard server foundation        │ session title
│ ┌──────────────────────────────────┐ │
│ │ New backend feature. Luiz asked  │ │ the full text sent
│ │ for it on the call, and his …    │ │
│ └──────────────────────────────────┘ │
│ mymac · Sent 4:28                  │ meta
│ ──────────────────────────────────── │
│ Context shared with <agent> · 2 mes⌄ │ disclosure
│ (          Open session            ) │ primary, white
│ (       Ask before messaging       ) │ secondary, outline
╰──────────────────────────────────────╯
```

| Part | Measurement |
|---|---|
| Sheet | Floating x 8–394 (`marginSheet`), bottom 866, height fits the content (top ≈ 97 at 4.5 s). Fill `sheet` (#151515), corners `radiusSheetTop` / `radiusSheetBottom`. Grabber `sizeGrabber` (57 × 3.7), 6 pt below the top. |
| × | `sizeSheetButton` circle (42), x 24–65 (`marginInSheet` 16 in the sheet), y 118–160, `buttonFill` (#282828), glyph `iconPrimary` (#CECFC3). |
| "Details" | `headline` (17 semibold), `textOnSheetTitle` (#FFFFFF), centred, cap top 128. |
| Session title | `title` (20 semibold, cap 14.3), `textPrimary` (#EFEFEE), x 24, cap top 185. |
| Text card | x 23.7–378.7 (`marginInSheet`), from y 216.3, fill `sheetCard` (#1E1E1E), `radiusThumb` (≈ 12, estimated). Text `callout` (15 regular, x-height 8.3), `textPrimary` (#EEEEED), line pitch 20.3 (`callout`'s 20.5–21.3 range), inset 8 H × 10 V (no token, one-off). Not truncated (21 lines shown). |
| Meta | "mymac · Sent 4:28": `footnote` (13 regular) `textSecondary` (#BCBCB6), x 24, 11 pt below the card. Host · send time. |
| Divider | 1 px #262626, y 672.7 (no token, one-off: 10 levels darker than `separator`). |
| Context row | "Context shared with **<agent>**" `body` (16 regular) `textPrimary` (#EEEEEE) + " · 2 messages" `textSecondary` (#BBBBB5); `chevron.down` 9 × 5 `iconTertiary` (#7B7B76) at x 366–375. Expands to list the shared messages (not tapped in the video). |
| Open session | Capsule x 23–379, y 725.3–772 (`sizeOpenButton` 46.7), fill `onLight` (#F6F6F4), label `bodyLarge` size, medium (17), #191917 (≈ `iconOnLight`; reads like the glyph on an `onLight` disc). |
| Ask before messaging | Capsule y 779–826 (47), no fill, 1 pt border #2B2B2B (`chipStroke` on a sheet; anti-aliased, as foundations §3.1 notes for outline pills), label `bodyLarge` size, medium (17), `textOnSheetTitle` (#FAFAFA). 7 pt gap between the two buttons; 40 pt to the sheet bottom (no token, one-off). |

### 3.13 L. Session Details sheet (host) (53.9–58.4 s)

```
│ (×)           Details        (⟳ │ Edit)│
│                 [⌨]                   │
│               mymac                 │
│                ● On                   │
│ ( Work here · 1 │ Switchboard's access )│ segmented
│  Working                              │
│ ( ◌  Switchboard server foundation   )│ one row per session here
```

| Part | Measurement |
|---|---|
| Sheet | Large detent: full width, top y 62, fill `sheet` (#151515). |
| × | `sizeSheetButton` glass circle (44), x 16.7–60.7, y 78–122, `buttonFill` (#282828). |
| "Details" | `headline` (17 semibold) `textOnSheetTitle`, centred, y ≈ 100. |
| ⟳ · Edit | One glass capsule x 283.3–386, `sizeSheetButton` 44 tall, `buttonFill` (#282828): `arrow.clockwise` (≈ 17, `iconSecondary` #B8B8B4) at x 298, "Edit" `bodyLarge` (17 regular) `textSecondary` (#B8B8B8) at x 347. |
| Host icon | `laptopcomputer`, 21 × 21, `iconSecondary` (#B8B8AF), centred, y 187–209. |
| Host name | "mymac", `title` (20 semibold; x-height 11.3, weight estimated), `textPrimary` (#ECEAEA), centred, top 227. |
| Status | `sizeBadge` dot (8) `online` (#008700) + "On" `subhead` (14 regular) `textPrimary` (#EDEAE9), centred, y 254.7–264.3. |
| Segmented control | Track x 16–386 (`marginScreen`), y 294.3–337.3 (43), `segmentTrack` (#1D1D1D), capsule. Thumb x 18–189, 39 tall, `segmentThumb` (#434341) with a 1 px #575755 rim (no token, one-off). Labels `body` (16 regular, cap 11.3) `textSecondary` (#B9B8B6): "Work here · 1", the reference app's own "… access" → **"Switchboard's access"**. |
| Section label | "Working", `bodyLarge` (17 regular, cap 12.0), `textSystemSecondary` (#8A898F), x 37, cap top 369.3. |
| Session row | Capsule x 16–386, y 398–444 (46; no token, one-off), fill `rowSession` (#262528, faint cool tint). An arc spinner in `accentNeedsHigh` (#AF4F34, ≈ 18 pt) at x 45, label `bodyLarge` (17 regular) `textPrimary` (#ECEAEB) at x 82. |

---

## 4. States and variants

**Page**
- **Loading (6.6–7.0 s).** Header with title and the host line only; a small system
  spinner centred at (201, 169.7) where the transcript will be. The transcript replaces
  it in one frame.
- **Agent running.** Composer shows stop ■; header subtitle "N running" if helpers run.
- **Agent idle, helpers still running (59–62 s).** No stop ■; header still "2 running".
- **Scrolled up.** ↓ button visible. New content does not move the view (25–28 s, the
  user is reading).
- **Empty / error.** Not seen.

**Inbound card**: truncated (Show more) or expanded (Show less). Short messages: no
toggle (estimated). With or without an attribution line: the line appears when the
message came from another agent or a channel; a message typed in this session's own
composer is not seen (see Open questions).

**Tool row**: done (neutral), failed (red pill), pressed (dimmed), grouped. **Running
tool row is not seen**: in the Now list a running step reads "Running <command>" with a
shimmer, so the transcript row presumably reads "Running <command>" with the same
shimmer until its result arrives (estimated).

**Helper-message row**: collapsed (›) or expanded (⌄, with the card below).

**Helpers card**: running (blue squares, ticking timer). Finished and failed batches are
not seen.

**Panel**: collapsed (header subtitle), expanded (list), pulled down ("Background tasks"
header), pushed (helper Details at full height).

**Helper Details**: status "Running" → "Running · 5 min" once the duration is known
(appears at 41.7 s); Steps card with a loading spinner (38–40 s) then without; Prompt
truncated or expanded.

**Tool sheet**: medium or large detent; generic (Output only) or Bash (Command + Output).

**Session Details**: tab "Work here · N" selected; "Switchboard's access" not opened.

---

## 5. Interaction

| Element | Gesture | Result (seconds) |
|---|---|---|
| ‹ | tap | Closes the session page (not tapped; sessions.md §2). |
| … | tap | More sheet (sessions.md §3). Not tapped here. |
| "N running ⌄" | tap | Expands the running panel (32.6; `motion.panelMorph` open). |
| "N running ⌃" | tap, or swipe the panel up | Collapses it (60.9; `motion.panelMorph` close). |
| Panel | drag down | Pulls it further, revealing "× Background tasks"; on release it springs back (59.8–60.2). |
| "mymac" (host link) | tap | Session Details sheet (53.9). |
| Task row in the panel | tap | Helper Details, pushed inside the panel (38.0). |
| Helper Details ‹ / × | tap | Back to the panel list (51.6; × was tapped and returned to the list). |
| Tool row ("Ran …", "Used …") | tap | Row dims to ≈ 0.65 opacity on touch-down, then the tool sheet presents (15.2, 21.3). |
| "Ran N commands" | tap | Not seen. Proposed: a sheet listing each command, each opening §3.10. |
| Failed row | tap | Not seen. Proposed: the same tool sheet, with the error output. |
| Helper-message row | tap | Expands / collapses the helper's message inline (11.9, 14.0). |
| Show more / Show less | tap | Expands / clamps the card (29.3). |
| Tool sheet | drag the grabber | Medium ↔ large (17.2, 18.1, 22.1); drag down to dismiss (19.3). |
| Copy ⧉ | tap | Copies the block (not tapped). |
| × on a sheet | tap | Dismisses (24.9). |
| ↓ | tap | Scrolls to the end (not tapped). |
| Stop ■ | tap | Interrupts the agent's turn (not tapped). |
| Open session | tap | The session page slides up over the sheet (6.4; `motion.slideUp`, scrim ≈ 0.33, no scale; video2-motion.md). No zoom: there is no source card. `motion.zoom` is only for opening from a card. |
| Ask before messaging | tap | Not tapped. Proposed: the chat agent asks the user before it sends anything more to this session. |
| Context shared ⌄ | tap | Not tapped. Proposed: expands the list of the 2 shared messages. |
| ⟳ / Edit (host) | tap | Not tapped: refresh the host's state / edit the host. |

---

## 6. Motion

All tracks use 60 fps frames scaled to 402 × 874 (1 px = 1 pt). The recording drops
or repeats frames now and then; such samples are marked or skipped. Curves were fitted
against SwiftUI `.spring(duration:bounce:)`, smoothstep ease-in-out and linear.

### 6.1 Sheet present (message Details, Bash, ReadNotifications)
- **Trigger:** tap on a "Sent to" row (1.6 s), "Ran git merge…" (15.2 s), "Used
  ReadNotifications" (21.3 s).
- **Tracked:** the sheet grabber's y, from off-screen (≈ 880) to rest.
- **Duration:** ≈ 380 ms to within 1 pt.
- **Curve:** `motion.sheet` (system `.sheet`; fitted `.spring(duration: 0.33, bounce: 0)`,
  error 1e-5 for all three). Ease-in-out fits 100× worse. No overshoot.
- **Also:** the page behind scales to `backdropScale` (0.92) and dims (`dimSheet`, `bg`
  14 → 10) over the same time (medium detent only).

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 133 | 167 | 200 | 250 | 300 | 350 | 400 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| Details | 0.02 | 0.11 | 0.22 | 0.34 | 0.45 | 0.54 | 0.63 | 0.76 | 0.85 | 0.91 | 0.95 | 0.98 | 0.99 | 1.00 |
| Bash | 0 | 0.07 | 0.19 | 0.31 | 0.42 | 0.52 | 0.61 | 0.75 | 0.84 | 0.90 | 0.95 | 0.98 | 0.99 | 1.00 |

### 6.2 Sheet dismiss
- **Trigger:** swipe down on the message Details sheet (5.8 s), × on ReadNotifications
  at the large detent (24.9 s), drag down on Bash (19.3 s).
- **Duration:** ≈ 350 ms off-screen.
- **Curve:** `motion.sheet` (fitted `.spring(duration: 0.34–0.35, bounce: 0)`).

| t (ms) | 0 | 33 | 67 | 100 | 133 | 167 | 200 | 250 | 300 | 350 |
|---|---|---|---|---|---|---|---|---|---|---|
| × at large (24.9 s) | 0 | 0.09 | 0.30 | 0.51 | 0.67 | 0.79 | 0.87 | 0.94 | 0.97 | 1.00 |
| swipe (5.8 s) | 0 | 0.12 | 0.34 | 0.54 | 0.69 | 0.81 | 0.88 | 0.94 | 0.97 | 1.00 |

### 6.3 Detent change (medium ↔ large), interactive
- **Trigger:** drag on the grabber (17.2 s Bash, 22.1 s ReadNotifications).
- **What moves:** the sheet follows the finger; on release it settles at y 68 (large)
  or 421 (medium). At the large detent the sheet widens from x 8–394 to the full width
  and the header band turns to glass.
- **ReadNotifications fling (22.1 s), grabber 421 → 68:** overshoots by 9 pt (2.6 %)
  and settles in ≈ 450 ms. Best fit of the whole move `.spring(duration: 0.52,
  bounce: 0.26)`, but the first half is finger-driven. Use the system detents
  (`motion.sheet`); do not build this by hand.

| t (ms) | 0 | 50 | 100 | 150 | 200 | 233 | 267 | 300 | 317 | 367 | 433 | 500 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0 | 0.23 | 0.46 | 0.69 | 0.88 | 0.97 | 1.00 | 1.02 | 1.03 | 1.02 | 1.01 | 1.00 |

### 6.4 Row press
- **Trigger:** touch-down on a tool row (15.0 s).
- **What happens:** the row's text drops to ≈ 0.65 opacity in one frame and stays there
  until the sheet presents (≈ 200 ms later). No background highlight (not `rowPressed`,
  not `motion.press`: these rows are not glass). Use a `ButtonStyle` with
  `opacity(configuration.isPressed ? 0.65 : 1)` (no token, one-off).

### 6.5 Expand / collapse a helper-message row
- **Trigger:** tap on the row (11.9 s), tap again (14.0 s).
- **What happens:** the card below appears **in one frame** (no height animation, no
  fade) and the rows under it jump down. The chevron then rotates › → ⌄ over
  ≈ 130 ms, starting ≈ 70 ms after the tap (frames 25–33 of the burst). Collapse is
  also a single frame.
- **Recommendation for Switchboard:** keep it fast but not a jump: `motion.morph`
  (`.spring(duration: 0.2, bounce: 0)`) on the height and the chevron rotation
  together. (Earlier draft: `.snappy(duration: 0.25)`; the token is within 50 ms and
  nothing measured argues for a separate curve.)

### 6.6 Show more / Show less
- **Trigger:** tap "Show more" (29.3 s).
- **What happens:** the label swaps to "Show less" in one frame; the card grows. The
  label's y: 637 → 650 → 674 → 674 → 696 → off-screen under the composer, over
  frames 9–14 (≈ 90 ms, with a repeated frame). The growth accelerates and leaves the
  view before it ends, so its curve and duration can't be measured. Estimated
  ≈ 150–250 ms. Recommendation: `motion.list` (`.spring(duration: 0.33, bounce: 0.1)`)
  on the height, as for every expand in motion.md; the fade mask slides away with it.
  (Earlier draft: `.smooth(duration: 0.3)`; the curve can't be measured, so the token
  wins.)

### 6.7 Running panel expand
- **Trigger:** tap on "2 running ⌄" (32.6 s).
- **What moves:** the panel's bottom edge drops from the header (≈ y 140) to y 398,
  overshooting to 417 (+19 pt, 7 %) and settling back.
- **Duration:** ≈ 500 ms to rest (≈ 170 ms to reach the target the first time).
- **Curve:** `motion.panelMorph` open (`.spring(duration: 0.43, bounce: 0.34)`); this
  fit `.spring(duration: 0.43, bounce: 0.36)` (error 2e-5; start position 140 ± 20
  gives the same fit). Clearly bouncy, unlike the sheets: the stated exception to the
  ≤ 0.1 bounce rule (foundations §9).
- **Also:** ‹ and … fade out within ≈ 150 ms (`motion.fade`); the host line fades in
  under "2 running"; the chevron flips ⌄ → ⌃; the page behind darkens one level. The
  transcript does not move: the panel covers it.

| t (ms) | 83 | 100 | 117 | 133 | 150 | 167 | 183 | 200 | 233 | 267 | 300 | 350 | 400 | 450 | 500 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0.60 | 0.71 | 0.80 | 0.87 | 0.94 | 0.98 | 1.02 | 1.05 | 1.07 | 1.07 | 1.06 | 1.04 | 1.02 | 1.01 | 1.00 |

(t = 0 is the first moving frame; the bottom edge is hidden behind the header for the
first 80 ms.)

### 6.8 Running panel collapse
- **Trigger:** 60.9 s (tap on the header or swipe up on the panel).
- **Tracked:** the panel grabber, 478 → hidden behind the header after 250 ms.
- **Curve:** `motion.panelMorph` close (`.spring(duration: 0.45, bounce: 0)`). This
  doc first estimated `.spring(duration: 0.45, bounce: 0.15)`; the end is hidden, so it
  can't be fitted well, and no overshoot is seen, hence bounce 0.

| t (ms) | 0 | 33 | 50 | 67 | 83 | 117 | 150 | 183 | 217 | 250 |
|---|---|---|---|---|---|---|---|---|---|---|
| y (pt) | 478 | 469 | 450 | 425 | 397 | 337 | 283 | 238 | 202 | 175 |

### 6.9 Panel → helper Details, and back
- **Trigger:** tap a task row (38.0 s); × or ‹ (51.6 s).
- **What moves:** the panel's bottom edge (grabber) goes from 478 to 824 (full
  height); its content cross-fades from the list to Details (both visible for
  ≈ 100 ms, frames 13–18). The header ("Switchboard server foundation / 2 running")
  is replaced by the Details bar.
- **Push curve:** `motion.panelMorph` open (fit `.spring(duration: 0.42, bounce: 0.34)`),
  overshoot +22 pt (6 %), ≈ 480 ms to rest. The same bouncy family as §6.7. The
  content cross-fade is `motion.fade`.
- **Back curve:** 824 → 476 with an undershoot of ≈ 3 pt; fit
  `.spring(duration: 0.53, bounce: 0.14)`, but six frames are missing in the middle.
  Use `motion.panelMorph` close.

| t (ms) push | 0 | 17 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 200 | 250 | 300 | 350 | 400 | 450 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0.05 | 0.13 | 0.36 | 0.47 | 0.58 | 0.68 | 0.78 | 0.86 | 0.92 | 0.97 | 1.03 | 1.06 | 1.06 | 1.03 | 1.01 | 1.00 |

### 6.10 Session Details sheet present / dismiss
- **Trigger:** tap "mymac" in the panel (53.9 s); × (57.8 s).
- **Tracked:** the "Details" title's y, from below the screen to 94 (this capture
  repeats every other frame here).
- **Curve:** `motion.sheet` both ways (fit `.spring(duration: 0.33, bounce: 0)`;
  present error 7e-4, dismiss 1.5e-3, noisy because of the repeated frames).
- **Also:** the content lays out at a narrow width first and widens while the sheet
  rises (the segmented control wraps "Work here · 1" onto two lines at 15–18 frames,
  full width by ≈ 200 ms). That is a zoom-from-source artifact; a plain sheet (`motion.sheet`) is fine.

| t (ms) | 0 | 17 | 50 | 83 | 100 | 150 | 167 | 200 | 233 | 267 | 300 | 350 | 400 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| present | 0 | 0.17 | 0.38 | 0.58 | 0.72 | 0.78 | 0.86 | 0.92 | 0.95 | 0.97 | 0.98 | 0.99 | 1.00 |

### 6.11 A new row arrives (live)
- **Trigger:** a helper starts: "Reconcile design docs · Running" appears at 34.6 s and
  "Build New channel sheet · Running" at 36.0 s in the open panel.
- **What moves:** space opens for the 35 pt row and everything below slides down
  (tracked: the panel grabber, 400 → 441); the new row fades in, reaching full opacity
  at ≈ 180 ms.
- **Duration:** ≈ 230 ms, overshoot ≈ 2 % (1 pt).
- **Curve:** use `motion.list` (`.spring(duration: 0.33, bounce: 0.1)`) with
  `.transition(.opacity)` on the row. Measured fit `.spring(duration: 0.38, bounce:
  0.24)` (error 1.2e-4); ease-in-out 0.23 s fits 4× worse. The 1 pt overshoot is not
  worth a separate token.

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 183 | 200 | 250 | 317 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0 | 0.03 | 0.12 | 0.23 | 0.33 | 0.45 | 0.55 | 0.65 | 0.75 | 0.82 | 0.88 | 0.93 | 0.97 | 1.02 | 1.00 |

In the transcript, new text and rows are appended at the end. The video only shows
this while the user is scrolled up, and then the view does not move (25–28 s). When
the view is at the bottom, follow the new content (estimated: the standard
`defaultScrollAnchor(.bottom)` behaviour).

### 6.12 The "Now" lines: shimmer and step changes
- **Shimmer (line 1, the step in progress):** `motion.shimmer`. A brightness gradient
  sweeps left → right across the text, continuously. Darkest ≈ #3F3F3F-equivalent,
  brightest `textSecondary` (#B8B8B0), the bright peak ≈ 160 pt to the right of the
  dark trough. Speed ≈ 150 pt/s (the trough moved 133 pt in 883 ms), so one sweep of
  the 330 pt line takes ≈ 2.2 s. Implement as a moving `LinearGradient` mask (opacity
  0.35 → 1.0) over the text, repeating forever (`.linear(duration:
  2.2).repeatForever(autoreverses: false)`).
- **Step change (42.4 s, 43.2 s):** when a new step starts, each of the three lines
  cross-fades **in place** to its new text (the old line 1 becomes line 2, and so on);
  nothing slides. The change is 47 % done after one frame and complete after
  ≈ 200 ms: an ease-out. Use `.contentTransition(.opacity)` with `motion.fade`
  (`.easeOut(duration: 0.18)`; measured ≈ 0.2).

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 133 | 167 | 200 |
|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0 | 0.47 | 0.56 | 0.70 | 0.80 | 0.82 | 0.87 | 0.90 | 0.96 | 1.00 |

- **Counters** ("Steps 47 → 49", "Ran 42 → 44 commands"): swap in one frame.

### 6.13 Timers
- "4m 50s" → "4m 51s": the text swaps in **one frame**, once a second; no numeric
  roll. Keep it a plain `Text(timerInterval:)` or a 1 s `TimelineView`, monospaced
  digits so the row does not jitter.

### 6.14 Header subtitle swap
- **Trigger:** the first helper becomes known (7.8 s): "mymac · Working" → "1 running ⌄".
- **What happens:** the old subtitle fades to ≈ 55 % over 100 ms, the new one replaces
  it at ≈ 55 % and eases to full opacity over ≈ 280 ms. Total ≈ 400 ms.
- **Recommendation:** `.contentTransition(.opacity)` with `.smooth(duration: 0.35)`
  (no token, one-off: ≈ 400 ms is twice `motion.fade`).

---

## 7. Mapping to Switchboard

### 7.1 Components and the harness events that feed them

Event names: **Claude Code** = `claude -p --output-format stream-json` messages
(`assistant` / `user` content blocks, `parent_tool_use_id`, `system`, `result`,
`control_request`); **opencode** = the server's SSE `/event` stream (`session.*`,
`message.updated`, `message.part.updated` with part types `text`, `tool`, `subtask`,
`step-start`/`step-finish`, `permission.*`); **Pi** = `pi --mode rpc|json` events
(`agent_start/end`, `message_start/update/end`, `tool_execution_start/update/end`). The
plan in `docs/native-sessions.md` owns the exact normalisation; this table says which
normalised event each component needs.

| # | Component | Normalised event | Claude Code | opencode | Pi |
|---|---|---|---|---|---|
| A | Header title | session title | our server's `AgentSession.title` (cheap-model title) | `session.updated` `info.title`, or ours | ours |
| A | "N running ⌄" | count of running helpers + background processes | open `Task`/`Agent` tool_uses without a tool_result, plus live `run_in_background` shells | child sessions (`parentID` = this) whose `session.status` is busy | none built in (count 0, show the host line) |
| A | Host line "mymac · Working" | host name, host online, session busy/idle | our server (host) + busy between `system/init`… and `result` | `session.status` busy/idle, `session.idle` | `agent_start` / `agent_end` |
| B | Inbound card + attribution | user message, with our sender metadata | `user` message, text blocks (not tool_result) | `message.updated` role `user` + its `text` parts | `message_start/end`, role `user` |
| B | Attribution "Switchboard #channel" | who sent it (main agent, channel, the user) | **Switchboard only**: the server knows it routed the text (`AgentTask.origin`, `channel`) | same | same |
| C | Agent text | assistant text, streamed | `assistant` `text` blocks (or `stream_event` deltas with partial messages) | `message.part.updated` type `text` (delta) | `message_update` text deltas |
| D | "Ran <command>" | tool call start + result, tool = shell | `tool_use` name `Bash` (`input.command`, `input.description`) + its `tool_result` | part `tool`, tool `bash`, `state.status` pending → running → completed | `tool_execution_start/end`, toolName `bash` |
| D | "Ran N commands" | ≥ 2 consecutive shell tool calls, no text between | consecutive `Bash` tool_uses | consecutive `bash` parts | consecutive `bash` executions |
| D | "Used <Tool>" | any other tool call | any other `tool_use` (MCP: `mcp__server__ReadNotifications` → "ReadNotifications") | part `tool`, other tool names | other toolNames (`read`, `edit`, `write`, extensions) |
| D | Failed row | tool result with error | `tool_result.is_error: true` | `state.status: "error"` (`state.error`) | `tool_execution_end.isError: true` |
| D | Running row (proposed) | tool call without result yet | tool_use seen, tool_result pending | `state.status: "running"` | between `tool_execution_start` and `_end` |
| E | "<type> helper sent a message" | a helper's result or message reached the parent | `tool_result` of a `Task`/`Agent` tool_use (`input.subagent_type` = "general-purpose"), or a background agent's completion notice | `subtask` / `task` tool part completed (its output), or the child session's last assistant message when it goes idle | n/a |
| F | Helpers card | helpers launched together | the `Task`/`Agent` tool_uses in one `assistant` message; timer from that message's time; a square per tool_use, coloured by its tool_result (none = running) | `task` tool parts in one step; child sessions via `session.created` with `parentID` | n/a |
| G | Panel task row "<description> · Running" | one helper, its description and state | `Task` `input.description`, state from its tool_result | child session `title` / task part `state.title`, `session.status` | n/a |
| G | Background process row | a background process | `Bash` with `input.run_in_background: true`; `BashOutput` reads, `KillShell` ends it | none (a long `bash` part stays "running") | none |
| H | Helper Details "Now" | the helper's last 3 tool calls, live | messages with `parent_tool_use_id` = the Task's tool_use id: their `tool_use` (running) and `tool_result` (ran) | the child session's `tool` parts | n/a |
| H | "Steps N", step summary | count and kinds of the helper's tool calls, lines added | the same child messages: count `tool_use`; Bash → "ran N commands", Read → "read a file", Write (new path) → "created N files", Edit/Write → "+lines" | child `tool` parts; `step-finish`; `session.diff` / `patch` parts for "+860" | n/a |
| H | Prompt | the helper's prompt | `Task` `input.prompt` | the `task` tool part `state.input.prompt` | n/a |
| H | Status "Running · 5 min" | helper start time, state | Task tool_use time → its tool_result | child `session.time.created`, `session.status` | n/a |
| I | Bash sheet Command | the call's input | `tool_use.input.command` | `state.input.command` | `tool_execution_start.args.command` |
| I | Output | the call's result | `tool_result.content` (text) | `state.output` | `tool_execution_end.result` |
| J | Stop ■ visible | session busy | between the turn's start and its `result` message | `session.status` busy | between `agent_start` and `agent_end` |
| J | Stop ■ action | interrupt | `control_request` subtype `interrupt` (stream-json input), or SIGINT | `POST /session/:id/abort` | RPC `abort` |
| K | Message Details | a message the chat agent sent to a session | **Switchboard only**: the channel → session send record (text, time, host, shared context) | same | same |
| L | Session Details "Working" list | sessions on this host and their state | **Switchboard only**: our server's session list filtered by host | same | same |
| — | Approval (not in this video) | permission request + reply | `control_request` subtype `can_use_tool` (via `--permission-prompt-tool stdio`) → `control_response` allow/deny | `permission.updated` / `permission.asked` → `POST /session/:id/permissions/:permissionID` | none built in |

Notes:
- **Grouping is client-side.** The harness sends single calls; the view folds
  consecutive shell calls into "Ran N commands" and splits on errors and text.
- **The tool name in the sheet title is the harness's own** ("Bash", "ReadNotifications").
  For opencode and Pi, capitalise the tool id ("bash" → "Bash").
- **Live updates** need the stream, not polling: timers tick on the client from a start
  time; rows and Now lines arrive as events.

### 7.2 Backend gaps (today's `ios/Sources/API.swift`)
- `AgentTask` has only `text`, `status`, `reply`, `note`: no content blocks, tool calls,
  tool results, helpers or timestamps per item. The native view needs an item stream
  (`docs/native-sessions.md`).
- No host model (name, online, "Working" list) for §3.13.
- No record of what the chat agent sent to a session, with its shared context, for
  §3.12. `AgentTask.origin`/`channel` are the start of it.
- No interrupt endpoint for the stop ■.

### 7.3 Branding replacements
- "Claude in Duet #switchboard" → **"Switchboard #switchboard"** (or the sending agent's
  name). The avatar is our accent disc with our own glyph, never the reference logo.
- "Message Claude Code" → **"Message <agent>"**, e.g. "Message opencode".
- "Sent to Claude · …" → "Sent to <agent> · …" (chat.md owns that row).
- "Context shared with Claude · 2 messages" → **"Context shared with <agent> · 2 messages"**.
- "Claude's access" → **"Switchboard's access"**.
- "general-purpose helper": keep the harness's agent type as given (opencode: the
  subagent name, e.g. "general"); "helper" stays our word for a subagent.
- Content inside messages and outputs (e.g. "Co-Authored-By: Claude …") is data and
  is shown as is.

### 7.4 Current code
- `ios/Sources/SessionsSheet.swift`: `SessionPage` (header, transcript, composer),
  `TranscriptTurn`, `SessionMarkdown`, `BackgroundTasksSheet`, `MoreSheet`.
- `ios/Sources/SessionView.swift`: the older `SessionView`, `Exchange`, `PromptCard`
  (approval card), `MicButton`.
- `ios/Sources/API.swift`: `AgentSession`, `AgentTask`, `ServerEvent`.
- `ios/Sources/Composer.swift`: the shared composer.

### 7.5 Where the current code differs from the video

Priorities: **[P1]** wrong structure, transition family, navigation, missing
component or feature, or wrong material. **[P2]** a visible measurement
mismatch (size ≥1 pt, colour ≥10 levels, wrong weight, wrong spring). **[P3]**
polish (<1 pt, a small tint, estimated values). "Needs native backend" marks items
that can't ship until the item stream of `docs/native-sessions.md` exists.

- **[P1] Transcript model** (needs native backend). `TranscriptTurn` shows one user
  bubble + one Markdown reply per task. The video has an item stream: inbound cards,
  agent text, tool rows, helper rows, helpers cards. Nothing of §3.5–§3.7 exists.
- **[P1] Inbound messages.** The code draws the user's text as a right-aligned
  `Theme.accentDeep` bubble (radius 20). The video draws inbound messages as
  **left-aligned `cardInbound` (#161616) cards**, max 329 wide, `radiusCard`, `transcript`
  type, with an attribution line and a 7-line clamp with "Show more". The attribution
  line needs native backend (sender metadata per message).
- **[P1] Header subtitle** (needs native backend for the helper count and host state).
  The code always shows the laptop icon + folder at 15 pt. The video shows **"N running
  ⌄"** (`footnote`, 13) when helpers run, else "host · Working" (`footnote`), and the
  subtitle is a button that opens the panel.
- **[P2] Header size.** The code's title is 17 pt; measured `bodyStrong` (**16 pt**
  semibold). The code's divider is white 0.05 at 0.5 pt; measured `separator` (#303030)
  at 1 px (≈ white 0.09).
- **[P1] Background tasks** (needs native backend). `BackgroundTasksSheet` is a bottom
  sheet (height 437) with an empty state, opened from More. The video's background
  tasks are a **`panel` dropping from the header** (x 8–394, top ≈ 82), listing helpers
  batches and task rows, with `motion.panelMorph` (§6.7) and helper Details pushed
  inside it.
- **[P1] Missing sheets.** **No tool sheet** (§3.10, needs native backend), **no helper
  Details** (§3.9, needs native backend), **no message Details** (§3.12; its "Open
  session" uses `motion.slideUp`), **no session/host Details** (§3.13, needs the host
  model of §7.2).
- **[P1] Status line.** The code shows "Working…" with a `ProgressView` per running task;
  the video has no such line: the stop ■ in the composer and the header carry the state.
- **[P1] Composer.** No stop ■ while running (needs native backend: busy state and an
  interrupt endpoint); the placeholder must read "Message <agent>" in `textPlaceholder`.
- **[P1] No scroll-to-bottom ↓ button** in `SessionPage`.
- **[P2] Code.** `SessionMarkdown` renders fenced code but has no `codeBlock` style
  (`codeBlockRim`, `monoCode` 13/16.2), no shell highlighting (`codeString`,
  `codeKeyword`) and no copy button. Inline code should be `mono` on `codeInline`.

---

## 8. Open questions

- **"Ran N commands" and the Failed row are never tapped.** What opens: a list of the
  commands, or one sheet with each command and output in turn?
- **A running tool row is never seen in the transcript.** Proposed: "Running <command>"
  with the §6.12 shimmer, turning into "Ran <command>" when the result arrives.
- **Finished and failed helpers** (squares, caption "1 running", panel rows) are not seen,
  nor what a batch card looks like when all its helpers are done.
- **Other tool categories** in the transcript (Read, Edit, Write, Grep, TodoWrite, web
  fetch) are not seen; only Bash and one MCP tool. The helper summary suggests verbs
  ("read a file", "created 4 files", "+860"). A diff sheet for edits is not seen.
- **Approvals** (permission requests) don't appear in this video. `PromptCard` in
  `SessionView.swift` is today's version; its native design is still open.
- **The user's own message typed in this session** (from the composer) is not seen:
  probably the same inbound card without an attribution line.
- **Thinking/reasoning blocks**, **compaction** and **errors from the harness** are not
  seen.
- **"Ask before messaging"**, **"Context shared with … ⌄"**, **⟳ / Edit** on the host
  sheet and the **"Switchboard's access"** tab are not tapped.
- **The stop ■'s disappearance** happened while a sheet covered the page; its motion is
  not measured.
- **Show more's height animation** leaves the screen before it ends (§6.6).
- **Radii** of the cards and code blocks are estimates (≈ 20, taken as `radiusCard`): the corners are soft on a
  near-black background.
- **Monospace face.** The video's mono looks like SF Mono / JetBrains Mono; SF Mono
  (`.monospaced()`) is assumed.

---

## 9. Decisions for the build (before the native backend)

**Decided by the sessions agent (Phase B), on Luiz's "implement the way you think it's
better"**, where the video is silent. Code: `ios/Sources/NativeSession.swift` (model),
`NativeSessionView.swift` (transcript, panel, sheets).

- **Data model.** The app decodes the normalized items of `docs/native-sessions.md`
  §3.3 (`user_message`, `assistant_text`, `thinking`, `tool_call`, `group`,
  `subagent`, `subagent_message`, `background`, `notice`, `error`, `turn`) and folds
  the §3.4 stream ops (`add`, `delta`, `update`, `state`) into one transcript. Unknown
  item types and unknown fields are skipped, never fatal.
- **When the native view shows.** A session whose `mode` is `structured` and whose
  `GET /sessions/{id}/items` answers. Anything else (no `mode`, `terminal`, a 404, an
  error) keeps today's task transcript: **the terminal is the fallback**. Until the
  backend exists, `SB_SAMPLE_NATIVE=1` renders the fixture (`NativeSample`) on every
  session page.
- **Grouping is done by the app too.** If the server sends single `tool_call` items,
  the app folds two or more consecutive shell calls (no text between, none failed)
  into "Ran N commands"; a `group` item from the server is used as sent.
- **"Ran N commands" opens a list sheet** of its member rows (the same row look, at
  medium/large detents); each opens the tool sheet. **A failed row** opens the tool
  sheet with its output (the error) under "Output".
- **A running tool row** reads "Running <command>" with `motion.shimmer`, then turns
  into "Ran …" when its result arrives.
- **The user's own message** (origin `luiz`) is the inbound card with no attribution
  line; messages from the main agent or a channel get the line ("Switchboard
  #channel", our disc avatar). This replaces the right-aligned bubble that
  `native-sessions.md` §7 suggested: everything sent *to* the agent is one card style.
- **Thinking, notices, errors, turn end** follow `native-sessions.md` §7: a one-line
  "Thought for 6 s" (`callout`, `textSecondary`), notices `footnote` `textTertiary`,
  errors `exclamationmark.triangle` in `danger` with `callout` text, "Done · 12 s"
  `footnote` `textTertiary`.
- **Stop ■.** Shown while the session is busy: the native `state.busy`, or on a
  terminal session `status == "busy"` (inferred). It calls the existing
  `POST /sessions/{id}/interrupt`. It enters and leaves with `motion.morph`, the mic
  sliding to the trailing slot.
- **Header subtitle without the native backend:** the host line "<folder> · Working"
  (busy) or "<folder>" (otherwise), with the `online` dot from `isLive`. "N running ⌄"
  needs the native state.
- **Background tasks** live in the running panel only: pulled down past 120 pt and
  released, the panel opens at full height as "× Background tasks" (every helper
  batch and background job, finished ones too); a shorter pull springs back
  (`motion.panel`). The More sheet's "Background tasks" opens that state instead of
  the old empty sheet. With nothing there it says "Nothing running in the background".
  Each helper batch keeps its own card in the panel, as in the transcript.
- **Screenshots:** `SB_SESSION_DEMO` (debug builds, with `SB_SAMPLE_NATIVE=1`) opens
  `panel`, `details`, `background`, `tool`, `failed`, `commands`, `host`, `sessions`
  or `new` on launch.
- **Session (host) Details** opens from the host link with the segmented control;
  until the machines feature lands, "Work here" lists this server's live sessions in
  the same folder's host (this server), and "Switchboard's access" shows a short note.

---

## 10. Decisions with the opencode backend (structured sessions)

Taken when the first real backend landed (`docs/native-sessions.md` §10), where the
video is silent. Code: `NativeSession.swift`, `NativeSessionView.swift`,
`Floating.swift` (`CardPreview`), `SessionsSheet.swift` (`SessionPage`).

- **When the native view shows.** `AgentSession.mode == "structured"` (the session
  list carries it now, so no extra `GET /sessions/{id}` per poll). A structured
  session never falls back to the terminal on the page or on the floating card;
  its terminal (opencode's own TUI, attached to the same session) stays one tap away
  under More → Open terminal.
- **Live updates.** The page reads `GET /sessions/{id}/items` once, then follows
  `GET /sessions/{id}/stream?after=<seq>` (SSE, one op per `data:` line). A
  `reset` op, or a dropped stream, refetches the snapshot and resubscribes after
  2 s; while no stream is connected the page keeps its 2 s poll. The stream is the
  only source of the transcript while it is up; the poll still refreshes the
  session (status, prompt) and its tasks.
- **Edits.** A finished edit or write reads "Edited notes.txt" with its line counts
  after it, `+1` in `diffAdd` and `−1` in `danger` (`toolLabel`, the same row as
  §3.5; the pencil icon). Its sheet's title is the tool's name ("Edit"); under the
  title, one **Changes** block per file: the file's path as the section label
  (`callout`, `textSecondary`), then the unified diff in the §3.10 code block, added
  lines `diffAdd`, removed lines `danger`, `@@` hunk lines `textTertiary`, the
  `Index:`/`===`/`---`/`+++` header dropped. The tool's Output follows.
- **Reads, searches, other tools** keep the §3.5 row ("Read notes.txt", "Searched …",
  "Used <tool>") and open the generic sheet (Output only).
- **Approvals (permission requests).** The bottom `PromptCard` stays the place to
  answer (the server's prompt/approve flow, now backed by opencode's permission
  reply). In the transcript the request is one row with the hand icon
  (`hand.raised`, `iconSecondary`): "Waiting for you · Edit notes.txt" under
  `motion.shimmer` while open, then "Allowed · Edit notes.txt" (answered once or
  always) or "Denied · Edit notes.txt" in `textSecondary`. Tapping it opens the tool
  sheet titled "Approval" with the command (for a shell request) or the Changes
  block (for an edit).
- **A subagent's tool call is not a row:** the helpers card (§3.7) stands for it.
- **Agent notices** ("After *for i in 1 2 3…* finished", when a background job's
  result reaches the agent) are the §9 notice line, `footnote` `textTertiary`.
- **Floating card preview (chat.md §3.12).** For a structured session the card shows
  the rendered session, never the terminal, at the card's `micro` scale: Luiz's last
  message as the small bubble, then what followed it in order (the agent's prose,
  and each tool call as one line "Ran wc -l notes.txt", "Edited notes.txt",
  "Helper: Run wc -c notes.txt", in `textSecondary`), then **the live status line**
  from the session state's `activity` ("Running wc -l notes.txt", "Thinking…",
  "Waiting for you: Edit notes.txt") under `motion.shimmer` while the session works.
  It reads `GET /sessions/{id}/items?tail=24` on the card's existing refresh. A
  terminal session's card is unchanged (its tasks, else the terminal).

## 11. Opening and following without flicker (the card and the page)

Luiz saw a floating card that stayed black while its session worked, and a session
page that, once opened, flickered, scrolled around and showed rows out of order. Both
were reproduced on the simulator against a scratch server with a live opencode
session. What they do now:

- **The card is never blank.** Its preview is the latest lines of the session,
  bottom-aligned at their full height (the top is cut off, nothing scrolls), and
  under them the status line: the transcript state's `activity`, else "Working…" or
  "Waiting for you" from the session list's status, which can run ahead of the
  transcript's own state. When the tail of 24 items holds nothing the card draws
  (thinking, turn lines), the status line alone shows, "Idle" included. Before the
  first read it shows that status line, not "…".
- **A failed read keeps what the card shows.** A `?tail=` request that fails (the
  phone's network dropping, a slow machine) no longer swaps the preview for an empty
  one; the next 1.5 s refresh tries again. The preview is replaced only when it
  changed.
- **The page opens on what the app already has.** The card's tail (and the full
  transcript of an earlier visit) is kept in memory (`NativeCache`); the page opens
  on it, so the zoom out of the card shows the same latest rows, already at the
  bottom. It then reads the full `/items` and follows `/stream`. With nothing cached
  it shows nothing until the first load (a spinner only after 0.8 s), never the
  spinner and then the transcript's top.
- **It is drawn only once at its bottom.** The first content is scrolled to its end,
  given a frame for the lazy rows to measure, scrolled there again, and only then
  shown. Before, it appeared at its top and jumped down.
- **Pinned means pinned, without animation.** While at the bottom, any change of the
  content's or the view's height (a row arriving, text streaming in, a lazy row
  measuring) scrolls to the end in the same frame, with no animated `scrollTo` and
  no `withAnimation` on stream ops: a new row appears at the bottom in one frame.
  "At the bottom" is measured above the composer (the composer is a bottom inset;
  measuring with `visibleRect`, which reaches behind it, let new rows land hidden
  under it). Only his own scroll unpins it, and the ↓ button brings it back.
- **Order and identity.** Ops at or below the transcript's seq are dropped, so a
  stream replayed after a reconnect, or a late op, changes nothing; an `add` or `done`
  for a known item updates it in place. A polled snapshot older than what the stream
  has folded in is dropped (it used to roll the page back, so rows vanished and came
  back); after a `reset` the server's snapshot wins whatever its seq. A run of
  commands keeps the first command's id as the row's id as it grows from one row
  into "Ran N commands", so rows don't re-insert.
