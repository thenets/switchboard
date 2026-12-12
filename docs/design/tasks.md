# Tasks and Make

Measured from the reference recording (1206×2622 at 60 fps, 3×: **px ÷ 3 = pt**).
Screen width is 402 pt. Every size is in pt unless it says px. Colours are
sampled from flat areas of full-resolution frames. Where a value is a
judgement rather than a measurement, it says **estimated**.

Colours, type, spacing, radii, sizes and motion are named by the tokens in
[`foundations.md`](foundations.md), in backticks, with the raw value in
parentheses the first time a token appears in a section. A reading within a
token's tolerance is that token. Values that belong to one component only
(the ring, the thumbnail, the Make tiles and hero card, the skeleton) stay
raw. Motion tokens are specified in `motion.md`.

All the times below are seconds into the video.

---

## 1. Purpose

| Screen | What it is for | When in the video |
|---|---|---|
| **Tasks tab** | Everything the agents are doing or propose to do, sorted by how much it needs Luiz: Important, Suggested, Can wait, Scheduled, Resolved. Adding a task by text or voice. | Enters at 101.03; scrolled 102.5–106.4; tapped at 107.18 |
| **Tasks tab, empty** | The same tab filtered to one channel that has no tasks: an empty state that invites adding one. | Not in the video: Luiz's screenshot `inbox/Screenshot 2026-12-12 at 04.19.59.png` |
| **Task thread page** | The task's own conversation, opened by tapping a row. The header pill opens the task page. | 107.2–117.8 |
| **Task page (detail sheet)** | A summary of one task: what the agent is doing (a checklist), and its decisions and updates (a timeline). Opened from the thread page's header pill. | 110.08–116.35 |
| **Make tab** | Things the agents made (docs, patches, designs, web pages), with a "make something new" hero card at the top. | Enters at 120.35; loads 120.97–121.8; typing demo 121.3–122.9 |

---

## 2. Anatomy

### 2.1 Tasks tab (top of the list, 101.9 s)

```
 ┌───────────────────────────────────────────────┐
 │ (≡)            Tasks            [⊞• | L]      │  A  top bar (chat agent's, shared)
 │                                               │
 │ All channels ⌄                      🔍   ≡    │  B  channel filter, search, filter
 │                                               │
 │ Important · 2 ⌄                               │  C  section header (open)
 │ ◔  Build a hosted web version of the DedFo 8h │  D  task row: ring, title (fades), time
 │    Ready for review · Forge is back up, and…  │     green status · grey detail
 │ ◔  Prepare the Stalwart old store cleanup  17h│
 │ │  Ready for review · TN-445 shows the old S… │
 │ │  ┌──────────────┐                           │
 │ └──│ doc preview  │                           │  E  thread line + document thumbnail
 │    └──────────────┘                           │
 │ Suggested · 4 ⌄                               │
 │ 💡 Get the stopped backups running…  (Start)  │  F  suggestion row + Start button
 │ 💡 Renew the Synology certificate…   (Start)  │
 │ 💡 Prepare the YubiKey secret rota…  (Start)  │
 │    Show 1 more                                │  G  "Show N more"
 │ Can wait · 1 ›                                │  H  section header (closed)
 │ Scheduled · 1 ⌄                               │
 │ 🕒 infra: health check every 6 hours          │  I  scheduled row
 │    Every 6 hours · next run today at 06:38 ✉#infra
 │ Resolved · 2 ›                                │
 │ ╭───────────────────────────────────────(🎤)╮ │  J  "Add a task…" field + mic
 │ ╰───────────────────────────────────────────╯ │
 │ ╭ 💬 [☑︎=] ✎ ╮ ( ▭ )                           │  K  tab bar (chat agent's)
 └───────────────────────────────────────────────┘
```

Scrolled down (102.9 s on), the tab bar minimises: the field drops into the
tab bar's row and a 52 pt round button with the Tasks glyph sits to its left.

```
 │ (☑︎=)  ╭ Add a task…                      (🎤) ╮ │
```

The orange strip on the right edge (‹ 1) and the "Conversation ended" row that
float over this screen in the video belong to the chat and composer areas, not
to this one.

Parts, top to bottom:

- **A. Title "Tasks"**, centred in the shared top bar: `pageTitle` (18
  semibold), `textPrimary` (#EDEAE9).
- **B. Filter row.** "All channels" with a ⌄; a magnifying glass; a filter glyph
  (three lines of decreasing length). The row scrolls with the list (it is not
  pinned).
- **C. Section header.** "Important · 2" then ⌄ when the section is open, › when
  it is closed. Order: Important, Suggested, Can wait, Scheduled, Resolved.
  Open at first: Important, Suggested, Scheduled. Closed: Can wait, Resolved.
  `sectionLabel` (16 regular, `textSecondary` #BAB7AF).
- **D. Task row.**
  - left: a status mark, 19.3 pt across (see the marks list below);
  - title: one line, `bodyEmphasis` (16 medium), `textPrimary`, cut by a
    **fade** (not an ellipsis);
  - time at the trailing edge ("8h", "17h", "now"), `subhead` (14),
    `textTertiary` (#7D7A75);
  - subtitle: one line, `subhead`; a coloured status ("Ready for review",
    `success` #4AB645), then " · " and the detail in `textSecondary`. It runs
    to the screen edge and is clipped (no fade of its own in the recording, the
    orange strip covers its end).
- **E. Thread line and thumbnail.** When a task produced a document, a 160×90 pt
  white preview of it hangs under the row, joined to the status mark by a
  `separatorStrong` line (1 pt, #353535) that drops from the mark and turns
  right into the preview's middle with a rounded corner.
- **F. Suggestion row.** A light-bulb outline, a title and a subtitle (both cut by
  a fade before the button), and a **Start** outline pill on the right.
- **G. "Show 1 more"**: the Suggested section shows three rows, then this link.
- **H.** Closed headers ("Can wait · 1 ›", "Resolved · 2 ›") show no rows.
- **I. Scheduled row.** A clock outline; title "infra: health check every 6 hours";
  subtitle "Every 6 hours · next run today at 06:38"; on the right a channel tag:
  a small ✉-like glyph in `accentBright` (#EA754F) and "#infra" in
  `textSecondary`.
- **J. Add a task field** with an `onLight` (#FEFEFE) mic disc at its trailing
  end.

Status marks seen in the recording:

| Mark | Look | Used for |
|---|---|---|
| Ready ring | `success` arc, 2 pt stroke, ~19 pt outer; the arc runs clockwise from 12 o'clock for ≈310°, leaving a ≈50° gap between about 10:20 and 12 o'clock. Static: it does not turn. | "Ready for review" |
| Light bulb | outline, 15×20 pt glyph, `iconTertiary` (#7D7A75) | Suggested |
| Clock | outline, 20 pt, `iconTertiary` | Scheduled |

The "orange states" asked about (needs-you rows with an accent ring) do not
appear in the Tasks list in this recording. The only orange in the tab is the
#infra tag glyph (`accentBright`) and the floating strip, which belongs to the
chat area.

### 2.1b Tasks tab, one channel and empty (screenshot)

Source: Luiz's screenshot `inbox/Screenshot 2026-12-12 at 04.19.59.png`
(1206×2622, 3×), not the video. It shows the filter set to one channel, and
the empty state.

The "Voice mode is active" row at the top of the screenshot belongs to
composer.md and navigation.md. It is decided: while voice mode is active,
every screen except the main chat shows it, and the Tasks content moves down
by `voiceRowShift` (60). The y positions below are given **relative to the
title**, so they carry over to the screen with or without the row.

```
 ┌───────────────────────────────────────────────┐
 │ (≡)            Tasks            [⊞• | L]      │  A  title, centred
 │                                               │
 │ ☑ switchboard ⌄                     🔍   ≡    │  B  one channel chosen: glyph + name
 │ ┌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌┐ │  C  dashed rounded box
 │ ╎               ┌───┐⚑                      ╎ │  D  sketch illustration
 │ ╎               │•— │                       ╎ │
 │ ╎               │•— │                       ╎ │
 │ ╎               └───┘                       ╎ │
 │ ╎               No tasks yet                ╎ │  E  title
 │ ╎ Tasks Switchboard takes on for you will … ╎ │  F  subtitle
 │ ╎             ( Add a task )                ╎ │  G  outline capsule button
 │ └╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌┘ │
 │                                               │
 │ ╭ Add a task…                            (🎤) ╮│  the field stays
 │ ╭ 💬 [☑︎=] ✎ ╮ ( ▭ )                            │
 └───────────────────────────────────────────────┘
```

- **A. "Tasks"**, centred in the top bar (same as the video).
- **B. Channel filter, one channel.** With a channel chosen, the label is
  the channel's **icon** followed by its name **without a "#"**:
  "switchboard ⌄", `titleMedium` (20 medium). The icon here is a small
  check-box glyph (a square with a tick, like `checkmark.square`) in the
  channel's colour, violet (read #9E96E5). This is the channel's own icon and
  colour (as set in Customize #channel, see the sidebar doc), not a fixed
  glyph. With "All channels" there is no icon. The search and filter icons
  do not change.
- **C. Dashed box**: holds the empty state. `dashedRing` (on `bg`: #3C3C3C),
  corners `radiusHint` (16), no fill.
- **D. Illustration**: a hand-drawn ("sketch") style picture: a sheet of paper
  with three bullet points and lines, and a flag at its top right corner, the
  flag filled dark grey. The strokes are uneven, like a marker drawing.
- **E. "No tasks yet"**, centred, `bodyLarge` (17 regular).
- **F. Subtitle**, centred, `subhead` (14) `textSecondary`: **"Tasks
  Switchboard takes on for you will show up here."** (the screenshot's copy
  names another product; never use it).
- **G. "Add a task"**: an outline pill, centred, `bodyStrong` (16 semibold)
  label, `chipStroke` stroke.
- The "Add a task…" field and the tab bar stay at the bottom as usual. The
  rest of the screen is empty: there are no section headers at all, not even
  "Important · 0".

### 2.2 Task thread page (107.5–117.7 s)

```
 ┌───────────────────────────────────────────────┐
 │ (‹)  ╭▣ Build a hosted web vers…         ╮ (✓)│  header: back, pill, done
 │      │  Idle · Forge is back up, and…    │    │
 │      ╰  5 updates                        ╯    │
 │ ┌───────────────────────────────────────────┐ │
 │ │ Your other session on the sandbox …       │ │  transcript cards (chat-style)
 │ └───────────────────────────────────────────┘ │
 │ ~~~~~~~~~~~~~~~~~ New ~~~~~~~~~~~~~~~~~~~~~~~ │
 │ ┌───────────────────────────────────────────┐ │
 │ │ Needs you: forge is back up …             │ │
 │ └───────────────────────────────────────────┘ │
 │ ╭ +  Add a reply                        🎤 ╮  │  reply bar
 └───────────────────────────────────────────────┘
```

- **Back button**: 50 pt glass circle, `glassFill` (reads #242424 over `bg`), ‹.
- **Pill**: 250 pt wide, from x 76 to 326; height grows with its lines (66.7 pt
  with three lines). Glass, `glassFill`. Inside: a 30×33 pt dark icon tile
  with a "lines" glyph; the title, 15 semibold, `textPrimary` (#EDEAE9), cut
  by a fade; the status line, `footnote` (13) `textSecondary` (#BAB7AF)
  ("Ready for review · 5 updates" in `success` and grey at first, then
  "Idle · Forge is back up, and…" with "5 updates" on a third line from
  108.0). **Tapping the pill opens the task page.**
- **Done button** (✓): 52 pt glass circle.
- **Transcript**: the chat cards and the wavy "New" divider (the chat agent's
  styles). While it loads, grey skeleton bars stand in for them (107.4–107.9).
- **Reply bar**: "+ Add a reply · 🎤", a `sizeComposer` (52) glass capsule.

### 2.3 Task page (detail sheet)

Medium detent (110.7 s):

```
     (thread page behind, backdropScale 0.893, dimmed, its top at 50 pt)
 ┌─────────────────────────────────────────────┐   sheet: inset marginSheet, radiusSheetTop / radiusSheetBottom
 │                  ▬▬▬▬▬▬                     │   grabber
 │  Build a hosted web            ⟳  (…)  (×)  │   title (3 lines) + actions
 │  version of the                             │
 │  DedForge MCP server                        │
 │                                             │
 │  The hosted MCP server is built, merged …   │   summary
 │  Last updated Fri, 19:24                    │   caption
 │                                             │
 │  What <agent> is doing                      │   section header
 │  ●✓ Plan the hosted server with a Fable …   │   done step + note
 │      done in a separate sandbox session     │
 │  ●✓ Build it with an Opus agent on a branch │
 │  ●✓ Deploy it to forge                      │
 │  ◔  Turn on MCP OAuth in Instance settings  │   active step (bold, white)
 │      once forge is back: yours to do …      │
 │  ◌  Add the router DNS entry for the …      │   pending step (dashed)
 │  ◌  Check the nightly backups, which …      │
 │  ●✓ Report the branch and what's left …     │
 │      replaced by the deploy and settings …  │
 │  ∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿∿     │   wavy divider
 │  Decisions and updates                      │
 │  •  Forge is back up, and turning on MCP …  │   update, no date
 │  •  In dednets, a forge OAuth change waits  │
 │     on your yes to push and redeploy forge  │
 │     Fri, 19:24                              │   update date
 │  …                                          │
 └─────────────────────────────────────────────┘
```

At the large detent (from 112.0 s) the sheet is full width, its top at 62 pt,
its top corners rounded (`radiusDisplay`), and the content scrolls under the
grabber with a thin scroll indicator on the right.

Parts:
- **Sheet**: `sheet` (#151515), inset `marginSheet` (8), corners
  `radiusSheetTop` (38) / `radiusSheetBottom` (54).
- **Grabber**: `sizeGrabber` (57×4, #504F54, 6 pt below the sheet's top edge).
- **Title**: wraps to at most ~247 pt wide (it leaves room for the actions),
  `title` (20 semibold, line pitch 26.8), `textPrimary` (#EDEAE9).
- **⟳ refresh**: a plain glyph (no circle), 13 pt, `iconSecondary` (#BAB7AF).
- **… more** and **× close**: `sizeSmallButton` circles (36; read 35), fill
  `buttonFill` (#282828; read #272727), `iconPrimary` glyphs.
- **Summary**: `callout` (15 regular), `textPrimary`, line pitch 20.2 pt.
- **"Last updated Fri, 19:24"**: `caption` (12), `textSecondary`.
- **"What <agent> is doing"**: `footnoteEmphasis` (13 semibold), `textPrimary`.
  The agent's name, for example "What opencode is doing", or "What
  Switchboard is doing" when there is no single worker.
- **Checklist steps**: an icon, a title, an optional note.
  - *done*: a filled grey disc, `iconTertiary` (#7D7A75), 12.3 pt, with a dark
    check; title `callout`, `textSecondary`.
  - *active*: a `success` ring 13.7 pt, the arc ≈86 % (same shape as the ready
    ring) over a dim green track; title `callout` **semibold**, `textPrimary`.
  - *pending*: a dashed ring, 13.3 pt, 8 dashes, `iconTertiary`; title
    `callout`, `textSecondary`.
  - note: `caption`, `textTertiary` (#7D7A75), under the title, may wrap.
  - A finished-but-superseded step ("Report the branch…") is shown as *done* with
    the note "replaced by the deploy and settings steps".
- **Wavy divider**: `dividerWavy` (1 pt sine, #3B3B3B, period 16 pt, 3.7 pt
  peak to peak), spanning the content width.
- **"Decisions and updates"**: `footnoteEmphasis`, `textPrimary`.
- **Update**: a 6 pt dot in `textSecondary`; text `callout` `textPrimary`,
  line pitch 21.3 pt; an optional date "Fri, 19:24", `footnote` (13),
  `textSecondary`. The newest update has no date. Newest first.
- **"Add a reply"**: not on the sheet; it is the thread page's reply bar,
  visible behind the sheet and after it closes.

### 2.4 Make tab (122.9 s, loaded)

```
 ┌───────────────────────────────────────────────┐
 │ (≡)             Make            [⊞• | L]      │  top bar (shared)
 │ ┌───────────────────────────────────────────┐ │
 │ │               ┌──────┐                 ×  │ │  hero card: page mock + close
 │ │               │ ▬▬▬  │                    │ │
 │ │               │      │                    │ │
 │ │               └──────┘                    │ │
 │ │ ╭(🌐 Web page) A booking page for my …(↑)╮│ │  prompt bar: type chip, text, send
 │ └───────────────────────────────────────────┘ │
 │ Recent ⌄    All types ⌄               🔍  ⊞   │  sort, type, search, grid toggle
 │ ┌────────┐ design-notes.md                ⋯   │  file row
 │ │   📖   │ MD · 20 hr ago                     │
 │ └────────┘                                    │
 │ ┌────────┐ release-workflows.patch        ⋯   │
 │ │   🗋   │ PATCH · 2 days ago                 │
 │ ┌────────┐ Stalwart v1 cleanup runbook…   ⋯   │  (white preview)
 │ ┌────────┐ Feature Control Center         ⋯   │  (design preview)
 │ ┌────────┐ dist download site             ⋯   │
 │ ┌────────┐ Syntasync main screen          (+) │  orange + button floats
 │ ╭ 💬  ☑︎=  [✎]  ╮ ( ▭ )                         │
 └───────────────────────────────────────────────┘
```

Parts:
- **Title "Make"**: `pageTitle` (18 semibold), `textPrimary` (#EDEAE9).
- **Loading skeleton** (120.4–121.0): two grey cards side by side, 180×160 pt,
  8 pt apart, the second running off the right edge (a horizontal row of
  cards). This is the "grid of cards" seen while the tab slides in; once loaded
  it is replaced by the hero card and the list.
- **Hero card**: the "make something" card. A dark brown panel; in its middle a
  page mock (77×105 pt) that the prompt draws; a × at the top right; at the
  bottom a prompt bar with a "🌐 Web page" type chip, the prompt text with a
  caret, and a round ↑ send button.
- **Controls row**: "Recent ⌄" (sort) and "All types ⌄" (type filter), both
  15 semibold, `textPrimary`; a magnifying glass; a grid-view toggle (two
  stacked rounded squares, cut off by the floating strip in the video).
- **File row**: a 96×50.7 pt tile (an icon or a preview image), the name
  (`body`), and "TYPE · age" under it (`footnote`), then "⋯" at the trailing
  edge.
- **+ button**: an `accentButton` (#BE5437) circle, bottom right, above the
  tab bar.

Tile kinds:

| Kind | Tile fill | Glyph |
|---|---|---|
| MD | #161616, 1 px border #272727 | open book, `iconSecondary` (#BAB7AF), ~18×16 pt |
| PATCH | same | document outline |
| Document with a preview | white image of the first page | — |
| Document without one ("How to Solve a Rubik's Cube") | navy #09162A | document glyph, blue |
| Design | violet #1B1440 until the preview loads, then the preview image | palette, violet (#9589EC, the palette's `channel9`) |
| Web page ("3D Cube Trainer") | `accentDeepFill` (#2F130C) | globe, `accentBright` (#EA754F) |

---

## 3. Layout and measurements

### 3.1 Tasks tab

| Part | Measurement |
|---|---|
| Screen background | `bg` (#0E0E0E) |
| Title "Tasks" | `pageTitle` (18 semibold), `textPrimary` (#EDEAE9), centre y 96 pt |
| "All channels" | `titleMedium` (20 medium), `textPrimary`, x 16.3, centre y 163.7 |
| its ⌄ | 9×5 pt, same colour, 8 pt after the text (estimated from the bbox) |
| Search glyph | 13.7 pt glyph, centre x 331.8; `iconPrimary` at reduced weight (grey #C8C5C0 on its anti-aliased stroke) |
| Filter glyph | 13.7×11.7 pt, centre x 375.8, right edge 382.7 (19.3 pt from the edge) |
| "All channels" → first section header | 49.7 pt, cap top to cap top |
| Section header | `sectionLabel` (16 regular, `textSecondary` #BAB7AF), x 17.3; chevron ⌄ 9×5 pt, › 5×9 pt, ~10 pt after the count. Re-measured on "Scheduled · 1": x-height 8.67, ascender 12.0 = SF 16 (the earlier cap-derived 17 read ≈0.7 pt high) |
| Header → first row title | 42 pt, cap top to cap top |
| Row pitch (two-line row) | 69.7 pt, title to title |
| Status mark | 19.3 pt outer, 2 pt stroke, centre x 26.8; aligned to the title's line |
| Title | `bodyEmphasis` (16 medium), `textPrimary`, x 51.3; fade from x ≈338 to ≈360 pt (≈22 pt), ending ≈6 pt before the time. Re-measured: "infra: health check every 6 hours" has an ink width of 243.7 pt ≈ SF 16 medium |
| Time | `subhead` (14), `textTertiary` (#7D7A75), right-aligned at ≈376 pt |
| Subtitle | `subhead` (14 regular), x 51.3, 23 pt below the title's cap top; status `success` (#4AB645), rest `textSecondary`, "·" with a space each side |
| Thumbnail | 160×90 pt, x 50, 3.4 pt below the subtitle's descenders (top at 369 pt for row 2), radius `radiusThumb` (11) continuous, fill #FBFBFB, a rendered document (serif title) |
| Thread line | `separatorStrong` (1 pt, #353535; read #343434, anti-aliased to 2–4 px), x 26.8 (the mark's centre); from the mark's bottom down to the thumbnail's mid-height, then a corner of radius ≈8 pt into a horizontal run that stops 4.3 pt before the thumbnail |
| Thumbnail → next section header | ≈44 pt (bottom 459 → cap top 503.3) |
| Suggestion icon | light bulb, 15×20 pt, `iconTertiary` (#7D7A75), centre x 27 |
| Suggestion title fade | from ≈287 to ≈303 pt, ending ≈20 pt before the Start button |
| Start button | 63×31 pt outline pill, x 323–386 (`marginScreen` 16 on the right), no fill (shows `bg`), 1 pt `chipStroke` (#404040; reads #262626 on `bg`); "Start" `bodyStrong` (16 semibold), `textPrimary`; vertically centred on the two-line row |
| "Show 1 more" | `body` (16 regular), `textTertiary`, x 50.7 (aligned with titles); 66 pt from its cap top to the next header's cap top |
| Closed header → next header | 56 pt |
| Scheduled row | clock 20 pt `iconTertiary` at x 17–36.7; title `bodyEmphasis`; subtitle `subhead` `textSecondary`; tag glyph 10×8 pt `accentBright` (#EA754F) at x 336.7, "#infra" `subhead` `textSecondary` at x 353 |
| Scheduled title → next header | 83.7 pt |
| "Add a task…" field | x 16–386 (370 pt wide), `sizeComposer` (52) capsule, `glassField` (reads #222222 over `bg`) with the glass rim: a bright 1 px top edge #5E5E5E fading over ~4 px |
| Placeholder | "Add a task…", `bodyLarge` (17 regular), `textPlaceholder` (#898983), x 37.7 (21.7 pt inside the field) |
| Mic disc | `sizeSmallButton` (36), `onLight` (#FEFEFE), 8 pt from the field's trailing edge, vertically centred; `iconOnLight` `mic` glyph ≈14×16 pt |
| Field → tab bar | `gapComposerTab` (12; read 13.3); tab bar `sizeTabBar` (302 × 60; read 59) at y 780–840, its bottom `bottomInset` (34) above the screen bottom |
| Minimised state | round tab button 52 pt at x 16–68; field x 76–386 (310 pt), 52 pt tall, centred on the tab bar's row (y ≈810–814). Confirmed in foundations §9 |

### 3.1b Tasks tab, one channel and empty (screenshot)

Screen background in the screenshot: #0B0B0B, which is `bg` (#0E0E0E; the
screenshot is a PNG, the video is compressed). "Below the title" means from
the centre of the "Tasks" title.

| Part | Measurement |
|---|---|
| "Tasks" | `pageTitle` (18 semibold; read 18–19), `textPrimary` (#EDEAE9), centred; the same as the video within a pixel |
| Filter row | centre 64 pt below the title (67.7 pt in the video, with "All channels": treat it as the same, ±4 pt) |
| Channel icon | 13×10.3 pt glyph, the channel's colour (violet, read #9E96E5), x 18.3 pt, vertically centred on the name |
| Channel name | "switchboard", `titleMedium` (20 medium), `textPrimary`, x 39 pt (7 pt after the icon) |
| Chevron ⌄ | 9×5 pt, `textPrimary`, 11.7 pt after the name |
| Search glyph | 13 pt, `iconSecondary` (#BAB7AF; read #C3C2B8), x 325–338 pt (same as the video) |
| Filter glyph | 13.7×11.7 pt, `iconSecondary`, x 369–382.7 pt (same as the video) |
| Dashed box | x 16 pt to ≈386 pt (its right edge is under the floating strip; assumed symmetric), top 38.3 pt below the filter row's centre, 201.7 pt tall; corners `radiusHint` (16; read ≈15); no fill; `dashedRing` (1 pt, 3 on / 2 off, #3C3C3C on `bg`) |
| Illustration | 43.7×54.3 pt, centred, top 24.3 pt inside the box; strokes ≈1–1.3 pt `textPrimary`, hand-drawn; the flag filled #454442 |
| "No tasks yet" | `bodyLarge` (17 regular), `textPrimary`, centred; cap top 13.3 pt below the illustration |
| Subtitle | `subhead` (14 regular), `textSecondary`, centred, one line (320 pt wide in the screenshot); cap top 22 pt below the title's cap top |
| "Add a task" button | 116.3×43.3 pt outline pill, centred, top 13.3 pt below the subtitle's descenders; no fill; 1 pt `chipStroke` (#404040; reads #2B2B2A on `bg`); label `bodyStrong` (16 semibold), `textPrimary` |
| Button → box bottom | 19.3 pt |
| "Add a task…" field | as in 3.1, `glassField` (reads #252525 here, #222222 in the video: the backdrop differs) |

### 3.2 Task thread page

| Part | Measurement |
|---|---|
| Back circle | 50 pt, x 16–66, y 73–126, glass `glassFill` (reads #242424 over `bg`) |
| Pill | x 76–325.7, top y 66, 66.7 pt tall with three lines, glass `glassFill`, `capsule` |
| Pill icon tile | 30×33 pt, x 90–120 |
| Pill title | 15 semibold, `textPrimary` (#EDEAE9), x 127.3 |
| Pill status | `footnote` (13), `textSecondary` (#BAB7AF) (`success` for "Ready for review") |
| Done circle | 52 pt, x 338–390, glass |
| Reply bar | `sizeComposer` (52) glass capsule (`glassField`), "+" leading, "Add a reply" `bodyLarge` (17) in `textPlaceholder` (#898983), mic trailing |

### 3.3 Task page (sheet)

| Part | Medium detent | Large detent |
|---|---|---|
| Sheet frame | x 8–394 (`marginSheet` 8), top 235.7, bottom 865.3 (≈`marginSheet` above the screen bottom) | x 0–402, top 62, to the bottom |
| Sheet fill | `sheet` (#151515), a bright 1 px glass rim along the top edge (#343434 peak) | `sheet` |
| Corner radius | `radiusSheetTop` (38; read 38.7) continuous; bottom `radiusSheetBottom` (54) | top only, `radiusDisplay` (62) |
| What is behind | the thread page scaled by `backdropScale`: 0.893 measured (x 22–380, top at 50 pt), dimmed, over `backdrop` black | same page, further back and darker (#0B0B0B) |

`backdropScale` is the system's and depends on the sheet's height: 0.893
behind this 630 pt sheet, 0.920 behind the 451 pt More sheet. Use the system
`.sheet`; don't set the scale by hand.

| Part | Measurement (sheet-relative x unless noted) |
|---|---|
| Grabber | `sizeGrabber` (57×4, #504F54, 6 pt below the sheet's top; read 3.7 and 6.3), centred |
| Content padding | 20.7 pt left and right |
| Title | `title` (20 semibold, line pitch 26.8), `textPrimary` (#EDEAE9), cap top 37.3 pt below the sheet's top |
| ⟳ | 13.3 pt glyph, `iconSecondary` (#BAB7AF), centre x 257.3 (screen 265.3), on the title's first line |
| … button | `sizeSmallButton` circle (36; read 35), `buttonFill` (#282828; read #272727), centre x 303 (screen 311); dots 15 pt wide, `iconPrimary` |
| × button | same circle, centre x 349.3 (screen 357.3), 19.3 pt from the sheet's right edge; × 11 pt, `iconPrimary` |
| Gap between … and × | `space12` (12) |
| Title → summary | 19.3 pt (last title line's baseline to the summary's cap top, estimated ±1) |
| Summary | `callout` (15 regular), `textPrimary`, line pitch 20.2 pt |
| "Last updated …" | `caption` (12), `textSecondary`, 5 pt below the summary |
| → "What … is doing" | 38.7 pt, cap top to cap top |
| Section header | `footnoteEmphasis` (13 semibold), `textPrimary` |
| Header → first step | 27.7 pt, cap top to cap top |
| Step icon | centre x 28.7 (screen 36.7); done disc 12.3 pt, active ring 13.7 pt, pending dashed ring 13.3 pt; centred on the title's first line |
| Step title | x 51 (screen 59), `callout`, line pitch 20.5 pt |
| Step note | `caption` (12, line pitch 18), `textTertiary` (#7D7A75) |
| Step pitch | 44 pt for a one-line title with a one-line note |
| Wavy divider | `dividerWavy` (1 pt, #3B3B3B, period 16, 3.7 pt peak to peak), x 20–382 |
| → "Decisions and updates" | 25.3 pt below the wave |
| Update dot | 6 pt, `textSecondary`, centre x 29.8 |
| Update text | x 53.3, `callout`, `textPrimary`, line pitch 21.3 pt |
| Update date | `footnote` (13), `textSecondary`, directly under the text |
| Update spacing | ≈19 pt between one update's last line and the next's first |
| Scroll indicator (large detent) | 2.7 pt wide, #7E7E7E, 3 pt from the right edge |

### 3.4 Make tab

| Part | Measurement |
|---|---|
| Title "Make" | `pageTitle` (18 semibold), `textPrimary` (#EDEAE9) |
| Skeleton cards | 180×160 pt, top at 204 pt, x 16.3 and 205; radius `radiusHint` (16); fill #1F1F1F; no shimmer seen |
| Hero card | x 16–386 (the right edge is under the floating strip; assumed symmetric), y 142–313.7 (171.7 pt tall); radius `radiusCard` (20; read 19.3) continuous; fill #21120F; 1 px border #31241F |
| Page mock | 77×105 pt, centred, top 154 pt (12 pt inside the card), radius ≈8 pt (estimated) |
| Mock, while typing | outline drawing (frame, two title lines, text lines, a field, a button), stroke ≈1.5 pt, `accent` (#D46A4D) at ~85 % |
| Mock, after sending | filled #1D1D1D page, a white title bar 43×4 pt at its top left, then grey lines appearing one by one |
| Card × | 11 pt glyph, `iconPrimary`, centre (364, 164) |
| Prompt bar | x 32–370 (338 pt), y 272–305.7 (34 pt tall), `capsule`, fill #1D1D1D |
| Type chip | 86×20 pt capsule, x 38.7, fill `accentDeepFill` (#2F130C); globe 11 pt + "Web page" `caption2` medium (11), `accentBright` (#EA754F) |
| Prompt text | `caption2` (11 regular), `textPrimary`, x 131 |
| Caret | 1 pt, `accent`, ≈13 pt tall |
| Send ↑ | 23 pt circle, centre x 353; `accent` with a white ↑ while typing; #634B45 with a dim ↑ after sending |
| Controls row | centre y 338 pt; "Recent" at x 17.3, "All types" at x 112, both 15 semibold `textPrimary` (no token: `calloutEmphasis` size at semibold weight); chevrons ⌄ 9×5 pt; search glyph 17 pt, centre x 331 |
| Controls → first tile | 31 pt (tile top 372.7) |
| File row pitch | 72 pt |
| Tile | 96×50.7 pt, x 16, radius `radiusTile` (9) continuous, 1 px border |
| Name | `body` (16 regular), `textPrimary`, x 124.7, one line, ellipsis ("Stalwart v1 cleanup runbook…") |
| Meta | `footnote` (13 regular), `textSecondary` (#BAB7AF), "MD · 20 hr ago" |
| ⋯ | 10×2.3 pt glyph, `iconSecondary`, right edge at 380 pt, centred on the row |
| + button | 48 pt circle (49 measured with anti-aliasing), fill `accentButton` (#BE5437), centre (358.5, 741.2); "+" 15 pt, white, regular weight; ≈15 pt above the tab bar |

---

## 4. States and variants

**Tasks tab**
- *Section open or closed*: ⌄ with rows, or › with none.
- *Suggested overflow*: three rows, then "Show N more".
- *Row with output*: a thread line and a document thumbnail under it.
- *Status colours*: "Ready for review" `success`. The recording shows no other
  statuses in the list; the thread pill shows "Idle" in grey.
- *Time*: changes live; the first row read "8h" before the tap and "now" just
  after (107.2 s).
- *Scrolled*: the tab bar minimises and the field joins it (see 6.6). The filter
  row scrolls away with the list.
- *Long text*: titles and suggestion subtitles fade out at the right; the
  subtitle of a task row is clipped at the screen edge.
- *Channel filter*: "All channels ⌄" (text only), or one channel shown as
  its icon in its colour plus its bare name ("☑ switchboard ⌄", no "#").
  See 2.1b.
- *Empty* (screenshot): no section headers. A dashed rounded box with the
  sketch illustration, "No tasks yet", "Tasks Switchboard takes on for you will
  show up here." and an outline "Add a task" button. The "Add a task…" field
  stays at the bottom. See 2.1b and 3.1b. The screenshot shows it for one channel;
  the same box presumably shows for "All channels" with no tasks at all.
- *Voice mode active*: the voice row shows at the top and the content moves
  down `voiceRowShift` (60) (composer.md, navigation.md).
- *Not shown*: the "All channels" menu open, search active, the filter menu,
  a Start pressed, a failed task, keyboard up in "Add a task…".

**Task page**
- *Medium* (top at 235.7 pt) and *large* (top at 62 pt) detents.
- *Step states*: done, active, pending (see 2.3). Only one active step is shown.
- *Updates with and without a date*.

**Make tab**
- *Loading*: the skeleton row of cards.
- *Loaded*: the hero card and the list, faded in together.
- *Hero card*: typing (orange outline drawing in step with the prompt) →
  sent (filled page mock, lines appearing, send button dimmed, caret gone).
- *Tiles*: an icon tile until a preview is ready, then the preview.
- *Not shown*: the Recent and All types menus, search, the grid view, the "⋯"
  menu, what "+" or the card's × do.

---

## 5. Interaction

| Gesture | Where | Result |
|---|---|---|
| Tap | Tasks tab button | The tab pages in from the right (6.1). |
| Scroll down | Tasks list | Tab bar minimises; the field moves into its row (6.6). Scroll up restores it (105.0–105.2). |
| Tap | a task row | Zoom transition from the row into the task thread page (6.3). |
| Tap | the pill on the thread page | The task page sheet rises to its medium detent (6.4). |
| Drag up | sheet grabber or content at medium | Sheet goes to the large detent (6.4b), then the content scrolls. |
| Drag down / fling | sheet at large detent, content at top | Sheet is dismissed straight off the bottom (6.4c). |
| Tap | ‹ on the thread page | Zoom back into the row (6.5). |
| Tap | "Add a task" in the empty state | Not shown. Expected: focus the "Add a task…" field (keyboard up), with the channel filter as the task's channel. |
| Tap | Start | Not shown. Expected: start the suggestion as a task. |
| Tap | Show 1 more | Not shown. Expected: reveal the hidden suggestion. |
| Tap | a section header | Not shown. Expected: open or close it. |
| Tap | Make tab button | The tab pages in (6.7); skeleton, then content (6.8). |
| — | Make hero card | Plays a typing demo on its own (6.9). |

---

## 6. Motion

How these were measured: features were tracked frame by frame in full-resolution
60 fps frames, and their progress fitted (least squares, with the start time
free) against SwiftUI's `spring(duration:bounce:)`, a cubic ease-in-out and
linear. The recording drops a frame now and then (two identical frames); the
second copy was left out of the fits. Scripts and frames are in the scratchpad
under `design/tasks/`. Each fitted curve names the motion token to use; the
tokens are specified in motion.md.

### 6.1 Tab transition into Tasks (101.03 s)

- **Trigger**: tapping the Tasks tab while on the chat.
- **What moves**: the two pages side by side, as one strip: the chat slides out
  to the left and Tasks in from the right, 402 pt, at the same speed (checked
  with a feature on each page). No fade, no scale. The floating "needs you" card
  rides out with the chat page. The top-bar title cross-fades from the logo to
  "Tasks"; the composer's placeholder cross-fades into "Add a task…". The tab
  bar's selection pill slides from Chat to Tasks (100 pt) on its own, slightly
  slower spring.
- **Duration**: 450 ms to 99.9 % (moving pixels stop at 101.5).
- **Curve**: a critically damped spring, no overshoot. Fit:
  `.spring(duration: 0.41, bounce: 0.05)`, rms 0.014; ease-in-out fits worse
  (rms 0.040). **Token: `motion.panel`** (`.spring(duration: 0.42, bounce:
  0.1)`), which fits within rms .006–.021.
- Tab pill: fit `.spring(duration: 0.46, bounce: 0.1)`, rms 0.019, no visible
  overshoot. **Token: `motion.tab`** (system `TabView`; indicator by hand
  `.spring(duration: 0.5, bounce: 0.15)`).

| t (ms) | 17 | 33 | 50 | 67 | 100 | 117 | 133 | 167 | 200 | 233 | 267 | 300 | 333 | 367 | 400 | 450 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| page progress | .02 | .08 | .22 | .32 | .47 | .55 | .67 | .73 | .83 | .90 | .94 | .97 | .98 | .99 | 1.0 | 1.0 |

### 6.2 Section expand ("Show 1 more")

Not in the recording: "Show 1 more" and the section headers are never tapped.
No duration can be measured. Use `motion.list` (`.spring(duration: 0.33,
bounce: 0.1)`, the measured list insertion in 6.10) for the rows; new rows
fade in place over ~200 ms.

### 6.3 Opening a task: a zoom, not a push (107.18 s)

- **Trigger**: tap on the first Important row.
- **What moves**: the row's frame becomes a card that grows to fill the screen.
  The card's fill is the page colour, so what you see is its 1 px outline
  (#161616) and the content inside it: the row's content fades out while the
  thread page's header (‹, pill, ✓) fades in, already in place inside the
  growing card. Outside the card, the Tasks list dims (`bg` #0E0E0E →
  #0B0B0B, ≈20 % black). The tab bar fades out under the card and "Add a
  reply" fades in (107.43–107.5). The left and right edges of the card start
  ≈7 pt inside the screen and reach the edges at the end.
  This is the iOS zoom navigation transition
  (`.navigationTransition(.zoom(sourceID:in:))` with
  `.matchedTransitionSource` on the row), not a slide-in push, not a sheet.
- **After it lands**: skeleton bars where the transcript will go (107.4), which
  cross-fade into the real cards over ≈350 ms (107.5–107.85). The floating
  "needs you" card fades back in (107.57–107.7).
- **Duration**: the card fills the screen in ≈400 ms (107.18 → ≈107.58).
- **Curve**: a spring with no overshoot. Top edge: `.spring(duration: 0.36,
  bounce: 0)`, rms 0.020; bottom edge: `.spring(duration: 0.40, bounce: 0)`,
  rms 0.020. Ease-in-out fits about half as well. **Token: `motion.zoom`**
  (the system zoom transition; by hand `.spring(duration: 0.4, bounce: 0.05)`).

Card edges in px (row frame ≈700–900 px before the tap):

| t (ms) | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 150 | 167 |
|---|---|---|---|---|---|---|---|---|---|
| top (px) | 690 | 638 | 558 | 487 | 410 | 347 | 260 | 217 | <150 |
| top progress | .01 | .09 | .20 | .30 | .41 | .50 | .63 | .69 | — |
| bottom (px) | 912 | 1010 | 1162 | 1311 | 1478 | 1625 | 1840 | 1957 | 2160 |
| bottom progress | .01 | .06 | .15 | .24 | .34 | .42 | .55 | .61 | .73 |

### 6.4 The task page sheet

**a. Present (110.08 s).** Trigger: tap on the header pill. The sheet slides up
from below the screen to its medium detent (grabber from y ≈880 pt to 242 pt).
At the same time the thread page behind it scales down by `backdropScale`
(0.893 here) about its top centre, moves its top to 50 pt, gains rounded
corners and dims; the gap around it is `backdrop` black. Duration ≈400 ms to
99.6 %. Fit: `.spring(duration: 0.33, bounce: 0)`, rms 0.003 (ease-in-out rms
0.029); motion.md's refit gives 0.32/0. No overshoot. **Token: `motion.sheet`**
(the system sheet presentation; use `.sheet` with detents).

| t (ms) | 17 | 33 | 50 | 67 | 83 | 100 | 133 | 167 | 200 | 250 | 300 | 350 | 400 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | .10 | .21 | .33 | .44 | .55 | .63 | .76 | .85 | .91 | .96 | .98 | .99 | 1.0 |

**b. Medium → large (111.70 s).** Trigger: a drag up. The grabber goes from
242 to 69 pt in ≈270 ms (111.70–111.97). The motion follows the finger, so it
has no curve of its own to fit (system detent drag). The page behind scales
further back and darkens.

**c. Dismiss (115.90 s).** Trigger: a drag down from the large detent. The finger
pulls the sheet from 69 pt to 379 pt (115.90–116.10), holds ≈67 ms, then
releases; the sheet flies off the bottom in ≈170 ms (116.15–116.33).
After release: `.spring(duration: 0.31, bounce: 0.2)`, rms 0.010, but the sheet
leaves the screen at 98 % so the bounce cannot be seen and is not meaningful.
**Token: `motion.sheet`** (system dismiss). The page behind scales back to
full size and un-dims over the same 170 ms, done by 116.35. The sheet does
**not** stop at the medium detent on the way.

| t after release (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| progress to off-screen | 0 | .11 | .24 | .40 | .51 | .64 | .74 | .82 | .89 | .94 | .98 |

### 6.5 Closing the task (117.75 s)

- **Trigger**: tap on ‹ (it highlights at 117.70).
- **What moves**: the reverse of 6.3. The thread page shrinks into the row's
  frame (≈697–885 px, a 62.7 pt tall rect at y 232 pt). The page's content fades out
  and the row's content fades in. The Tasks list behind un-dims; the tab bar
  and "Add a task…" fade back in; the reply bar fades out.
- **Duration**: ≈400 ms (bottom edge at 99.9 % at 117.75 + 0.40 s).
- **Curve**: bottom edge `.spring(duration: 0.44, bounce: 0.10)`, rms 0.002;
  top edge `.spring(duration: 0.39, bounce: 0.15)`, rms 0.004. No overshoot
  visible (the top edge stops at 697 px and stays). **Token: `motion.zoom`**
  (the system zoom transition).

| t (ms) | 17 | 33 | 50 | 67 | 83 | 100 | 133 | 167 | 200 | 233 | 267 | 300 | 333 | 400 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| bottom progress | .23 | .32 | .42 | .50 | .58 | .65 | .76 | .85 | .91 | .95 | .97 | .98 | .99 | 1.0 |
| top progress | .34 | .45 | .55 | .63 | .71 | .78 | .88 | .94 | .97 | .99 | 1.0 | 1.0 | — | — |

(t = 0 is frame 117.80, so the motion was already ≈50 ms in: the fits put its
start at 117.75.)

### 6.6 Tab bar minimise on scroll (102.60 s) and restore (105.0 s)

- **Trigger**: scrolling the list down; scrolling back up restores it.
- **What moves**: the "Add a task…" field drops 72 pt into the tab bar's row and
  shortens from 370 to 310 pt; the tab bar collapses into one 52 pt round button
  showing the selected tab's glyph, at the left (x 16–68). The mic disc is
  squashed and clipped while the glass shapes merge (its visible height goes
  36 → 6 → 36 pt).
- **Duration**: ≈300 ms (102.60–102.90). Restore: ≈250 ms (104.98–105.23).
- **Curve**: not fittable cleanly because of the morph (rms 0.04 for any curve).
  **System**: the Liquid Glass tab bar,
  `.tabBarMinimizeBehavior(.onScrollDown)` with the field as the tab view's
  bottom accessory. Do not hand-animate it.

### 6.7 Tab transition into Make (120.35 s)

- **Trigger**: tapping the Make tab while on Tasks.
- Same as 6.1: Tasks and Make slide left together by 402 pt; title
  cross-fades "Tasks" → "Make"; "Add a task…" slides away with the Tasks page
  (the field belongs to the page, not the bar); the tab pill slides one place.
- **Duration**: ≈430 ms to 99.9 %.
- **Curve**: fit `.spring(duration: 0.41, bounce: 0.10)`, rms 0.003; no
  overshoot seen (max 0.999). **Token: `motion.panel`** for the pages, as in
  6.1; the tab pill `motion.tab`.

| t (ms) | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 167 | 200 | 233 | 267 | 300 | 333 | 400 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | .00 | .04 | .12 | .22 | .32 | .42 | .51 | .59 | .73 | .83 | .90 | .94 | .97 | .98 | 1.0 |

### 6.8 Make tab: loading cross-fade (120.97 s)

- **Trigger**: the content arrives ≈600 ms after the tab lands.
- **What moves**: the skeleton fades out while the hero card, the controls and
  the list fade in, in place, with no movement. The + button fades in at the same
  time (`bg` → #B05944 → `accentButton`).
- **Duration**: ≈180 ms (120.97–121.15).
- **Curve**: an ease-out fade (text brightness 15 → 147 → 222 → 246 at 0, 67, 133,
  167 ms). **Token: `motion.fade`** (`.easeOut(duration: 0.18)`).
- **Then**: the design tiles swap from the violet icon tile to their preview
  image with a cross-fade, ≈120 ms each, 121.62–121.75. Use `motion.fade`.

### 6.9 Make hero card: typing demo (121.30–122.9 s)

- The caret appears; the prompt types at a steady ≈33 ms per character
  (31 characters in ≈1.0 s, 121.33–122.33), spaces no slower. The `accent`
  outline drawing of the page builds up in step with the text. This timing is
  the demo's own (no token).
- At ≈122.40, sent: the caret goes, the ↑ button dims to #634B45, and the
  outline cross-fades (≈170 ms, `motion.fade`) into a filled dark page. A
  white title bar appears at its top, then grey text lines one by one
  (122.57, 122.73, 122.9), as if the page were being generated.
- The recording ends before the demo can loop.

### 6.10 List item insertion (Make, 121.37 s)

- **Trigger**: two newer files arrive after the list shows.
- **What moves**: "design-notes.md" and "release-workflows.patch" are inserted
  at the top together; every row below slides down 144 pt (two rows) at once.
  The new rows fade in in place (no slide of their own): opacity ≈0.2 at 33 ms,
  0.5 at 83 ms, 0.9 at 167 ms, 1.0 at 217 ms.
- **Duration**: 300 ms to arrive, settled by 470 ms.
- **Curve**: a spring with a slight overshoot (2 px = 0.7 pt, 0.5 %), then back.
  Fit: `.spring(duration: 0.33, bounce: 0.1)`, rms 0.004 (ease-in-out rms
  0.031). **Token: `motion.list`.**

| t (ms) | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 200 | 233 | 267 | 300 | 333 | 400 | 467 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | .01 | .08 | .19 | .31 | .43 | .54 | .64 | .73 | .80 | .85 | .91 | .96 | .99 | 1.0 | 1.005 | 1.005 | 1.0 |

No list insertion happens in the Tasks list in the recording; use
`motion.list` there too.

### 6.11 Start button press

Not in the recording (no Start is tapped). Start is an outline pill, not
glass: use the outline-pill highlight (the label dims to ~50 % while
pressed). If it is made glass, use `motion.press`. On start, the row leaves
Suggested and is inserted into Important with `motion.list`.

---

## 7. Mapping to Switchboard

### Backend
- **Tasks** are channel tasks (`TabTask`) and schedules (`TabSchedule`), already
  decoded in `TasksTab.swift` and sorted by `TaskBoard.build` into the five
  sections. Ready rows map to tasks whose worker finished; Suggested to
  proposed tasks; Scheduled to schedules (with the channel tag); Resolved to
  closed tasks.
- **The task thread page** is the task's session transcript; the pill status
  ("Idle", "Ready for review") is the session state; "5 updates" the count of
  updates.
- **The task page sheet**: the summary, the checklist (the worker's plan steps
  and their states) and the updates timeline. "Last updated" is the task's
  updated time. None of this is served by the API yet as far as the views show;
  `TaskStory` holds sample data.
- **Make**: no backend. The files and the hero card are sample data.

### Branding
- The checklist header is **"What <agent> is doing"** (for example "What
  opencode is doing"), or "What Switchboard is doing" when there is no single
  worker. The recording's header names another product; never copy it.
- "asked Luiz" in an update is the user's own name; keep it data-driven.
- "Fable planner", "Opus agent" in the sample steps are sample text; use
  Switchboard's own sample wording.
- The Make hero card has no third-party branding; keep it.
- Empty state: **"Tasks Switchboard takes on for you will show up here."**
- The empty-state illustration must be our own drawing (SwiftUI paths in a
  hand-drawn style, or an SF Symbol such as `list.bullet.rectangle` with a
  flag). Do not copy the screenshot's artwork.

### Swift files
- `ios/Sources/TasksTab.swift`: `TasksTab`, `TaskRow`, `TaskMarkView`,
  `DocThumbView`, `TaskPage` (thread page), `TaskDetailSheet`, `StepRow`.
- `ios/Sources/MakeTab.swift`: `MakeTab`, `MakeCard`, `Wireframe`, `FileThumb`,
  `DesignSketch`.
- The tab paging (6.1, 6.7), the tab bar (6.6) and the top-bar title live in
  `AppShell.swift` and `Chrome.swift`, owned by navigation.md; the items below
  for those files are the ones that show on the Tasks and Make tabs.

### Where the current code differs from the video

**`ios/Sources/TasksTab.swift`**

1. **[P1]** Opening a task: code pushes with `navigationDestination` (a slide
   from the right); design zooms from the row, `motion.zoom`
   (`.navigationTransition(.zoom)` with `.matchedTransitionSource`), §6.3, §6.5.
2. **[P1]** No empty state: code `TaskBoard.build` fills empty sections with
   sample rows (`SB_SAMPLE_TASKS` forces them), so the tab never reads empty;
   design shows no headers, a `dashedRing` box (`radiusHint`) with the
   illustration, "No tasks yet" (`bodyLarge`), the subtitle (`subhead`) and an
   outline "Add a task" button (`bodyStrong`, `chipStroke`), §2.1b, §3.1b.
   Samples should be a debug or screenshot option only.
3. **[P1]** Filter label: code shows "#name" as plain text (menu items too);
   design shows the channel's icon in its colour and the bare name
   (`titleMedium`), §2.1b.
4. **[P1]** "Add a task…" field: code is a solid #242423 capsule, 50 tall,
   inside the page; design is a `glassField` capsule `sizeComposer` (52) with a
   lit rim, the tab view's bottom accessory so it minimises with the tab bar,
   §3.1, §6.6.
5. **[P1]** Thread page chrome: code draws ‹, the pill, ✓ and the reply bar as
   solid `Theme.bar` / #242423 fills; design is glass (`glassFill`; reply bar
   `glassField`), §2.2, §3.2.
6. **[P2]** Task row title: code 17 medium; design `bodyEmphasis` (16 medium),
   §3.1.
7. **[P2]** Row subtitle and time: code 15; design `subhead` (14). Subtitle
   detail: code `Theme.secondary` #969491; design `textSecondary` (#BAB7AF),
   §3.1.
8. **[P2]** Section headers: code 16.5 regular in #ACA9A4 with a 12 pt semibold
   chevron; design `sectionLabel` (16 regular, `textSecondary`), chevron 9×5
   pt and lighter, §3.1.
9. **[P2]** "Show N more": code 17; design `body` (16) in `textTertiary`, §3.1.
10. **[P2]** Suggestion and scheduled icons: code `Theme.secondary` #969491 at
    18 / 19 pt; design `iconTertiary` (#7D7A75), bulb 15×20, clock 20, §2.1.
11. **[P2]** Scheduled tag: code glyph 11 pt `Theme.accent` and "#infra" 15 pt
    `TaskColors.faint`; design glyph 10×8 `accentBright`, label `subhead`
    `textSecondary`, §3.1.
12. **[P2]** Ready ring: code trims to 0.8 and rotates −50° (a 72° gap across 12
    o'clock), 2.2 pt stroke; design ≈0.86 from 12 o'clock clockwise, the ≈50°
    gap between ~10:20 and 12, 2 pt, static, §2.1.
13. **[P2]** Thread line: code white 0.28 (≈#515151), corner 10; design
    `separatorStrong` (#353535), corner ≈8, §3.1.
14. **[P2]** Section expand, "Show more" and load: code `.snappy` /
    `.snappy(duration: 0.32)`, rows move in from the top; design `motion.list`,
    new rows fade in place, §6.2, §6.10.
15. **[P2]** Field placeholder: code 18 in `TaskColors.faint`; design
    `bodyLarge` (17) in `textPlaceholder` (#898983), §3.1. The reply bar's
    placeholder has the same mismatch, §3.2.
16. **[P2]** Search and filter: code 17 pt glyphs in 44 pt frames, row padded 4
    on the right, filter chevron 13 pt semibold; design 13.7 pt glyphs, filter
    right edge at 382.7, chevron 9×5 and lighter, §3.1, §3.1b.
17. **[P2]** Thread page pill: code fixed 48 tall with two lines, title 15.5;
    design grows with its lines (66.7 with title, status and "5 updates"),
    title 15 semibold, status `footnote`, §3.2. Back and done circles: code
    48; design 50 and 52, §3.2.
18. **[P2]** Sheet detents: code `.fraction(0.79)` and `.large`; design medium
    top at 235.7 of 874 pt, ≈`.fraction(0.72)` from the bottom inset, §3.3.
19. **[P2]** Sheet fill: code `TaskColors.sheet` #1F1F1E; design `sheet`
    (#151515), §3.3.
20. **[P2]** Sheet corners: code `.presentationCornerRadius(40)`; design the
    system floating sheet, `radiusSheetTop` (38) / `radiusSheetBottom` (54),
    inset `marginSheet`; drop the override, §3.3.
21. **[P2]** Sheet title: code 21 medium; design `title` (20 semibold, line
    pitch 26.8), §3.3.
22. **[P2]** ⟳: code 17 pt medium in a 36 pt frame, spins on tap; design a
    bare 13 pt glyph in `iconSecondary`, §2.3.
23. **[P2]** … and ×: code 34 pt, white 0.08; design `sizeSmallButton` (35–36),
    `buttonFill`, §3.3.
24. **[P2]** Step icons: code a 20 pt frame with a 17 pt
    `checkmark.circle.fill`; design done disc 12.3 (`iconTertiary`), active
    ring 13.7 (`success`), pending dashed ring 13.3 with 8 dashes; step title
    at x 51, §2.3, §3.3.
25. **[P2]** "Last updated" and update dates: code 12.5 in `TaskColors.faint`;
    design `caption` and `footnote` in `textSecondary`, §3.3.
26. **[P2]** Wavy divider: code period 11, white 0.22; design `dividerWavy`
    (period 16, #3B3B3B, 3.7 pt peak to peak), §3.3.
27. **[P2]** Update bullets: code a "•" text glyph; design a 6 pt dot in
    `textSecondary` at x 29.8, §3.3.
28. **[P3]** Green: code #4CAF50; design `success` (#4AB645), §2.1.
29. **[P3]** Times and step notes: code `TaskColors.faint` #787673 at 15 /
    12.5; design `textTertiary` (#7D7A75) at `subhead` / `caption` (12),
    §3.1, §3.3.
30. **[P3]** Thumbnail corner: code 10; design `radiusThumb` (11), §3.1.
31. **[P3]** Start button: code 62 wide, stroke white 0.16; design 63×31,
    `chipStroke`, §3.1.
32. **[P3]** Step titles: code white 0.75 (#BFBFBF); design `textSecondary`,
    §2.3.
33. **[P3]** Checklist header: code always "What Switchboard is doing"; design
    "What <agent> is doing", Switchboard only with no single worker, §7.
34. **[P3]** Thread page skeleton: code waits 450 ms then `.easeOut(duration:
    0.25)`; design cross-fades into the cards over ≈350 ms, §6.3.

**`ios/Sources/MakeTab.swift`**

35. **[P1]** No loading state: design shows a skeleton row of two 180×160 pt
    cards (`radiusHint`), then a `motion.fade` cross-fade into the content,
    §6.8.
36. **[P1]** No insertion: code shows all eight files at once; design lists
    six, then inserts the two newest at the top with `motion.list`, §6.10.
37. **[P1]** Hero card has no "sent" phase: design cross-fades the outline into
    a filled page, draws lines one by one and dims ↑ to #634B45, §6.9.
38. **[P2]** Typing: code 65 ms per character and 110 ms per space; design
    ≈33 ms for every character, §6.9.
39. **[P2]** Hero card: code gradient #2C1B15 → #211612, radius 22, white 5 %
    border; design flat #21120F, `radiusCard` (20), 1 px #31241F, §3.4.
40. **[P2]** Prompt bar: code 32 tall, black 28 %; design 34, #1D1D1D. Chip:
    code `accentDeep` at 35 %, 12.5 pt; design `accentDeepFill`, `caption2`
    medium (11) in `accentBright`. Send: code 26; design 23, §3.4.
41. **[P2]** File row text: code 15.5 and 13.5 (16 / 14 in the grid), meta in
    `TaskColors.faint`; design name `body` (16) `textPrimary`, meta `footnote`
    (13) `textSecondary`, §3.4.
42. **[P2]** Filter labels: code 16 medium, chevron 12 semibold; design 15
    semibold `textPrimary`, chevron 9×5, §3.4.
43. **[P2]** + button: code 52 pt, `Theme.accent` #D46A4D, 25 pt glyph, with a
    shadow; design 48 pt, `accentButton` (#BE5437), 15 pt glyph, §3.4.
44. **[P2]** Tile colours: Design code #221848 / #AA96FF, design #1B1440 /
    #9589EC; Web page code #3A1814, design `accentDeepFill` with an
    `accentBright` globe; a Document without a preview is navy #09162A with a
    document glyph, the code always draws the white page, §2.4.
45. **[P2]** Preview swap: code swaps all tiles at once with
    `.easeInOut(duration: 0.35)` after 700 ms; design cross-fades each tile
    with `motion.fade`, §6.8.

**`ios/Sources/AppShell.swift` / `ios/Sources/Chrome.swift`**

46. **[P1]** Tab paging: `AppShell.swift` swaps the tab's view in a `switch`
    with no transition (`Chrome.swift` animates with `.spring(duration: 0.35,
    bounce: 0.15)`); design slides the pages as one strip with `motion.panel`,
    the pill with `motion.tab`, §6.1, §6.7.
47. **[P1]** Tab bar minimise: `Chrome.swift`'s `TabBar` is custom and never
    minimises; design uses the system `.tabBarMinimizeBehavior(.onScrollDown)`
    with the "Add a task…" field as the bottom accessory, §6.6.
48. **[P2]** Title "Tasks" / "Make": `Chrome.swift` 17 semibold; design
    `pageTitle` (18 semibold), §3.1, §3.4.
49. **[P2]** Field → tab bar gap: the field's 12 pt bottom padding plus the tab
    bar's 13 pt top padding make 25; design `gapComposerTab` (12), §3.1.

---

## 8. Open questions

- The "All channels" menu, the search field and the filter menu are never
  opened: their look and items are unknown (the code's menu and inline search
  are guesses). Whether the menu's items show each channel's icon, as the
  label does, is unknown.
- The empty state's motion (does the box fade in, and how does it give way to
  the first task?) and what the "Add a task" button does are not shown.
- Whether "All channels" with no tasks uses the same empty box and copy.
- What "Show 1 more", a section header tap and Start look like in motion.
- The look of other task states in the list: needs-you (accent ring), working
  (turning ring?), failed, idle (dashed ring like the pending step?).
- What the Resolved and Can wait rows look like (their sections stay closed).
- What the ✓ on the thread page does (mark the task done?), and the … menu and
  ⟳ on the sheet.
- What the Make tab's +, the card's ×, the row "⋯", the grid view, Recent and
  All types menus do or look like.
- Whether the hero card's demo loops, and what happens after the page is
  "generated".
- The grid view that the skeleton hints at (two cards per row, 180×160 pt):
  is it the default layout before content, or the grid toggle's layout?
- The sheet's exact detent: whether it is a fraction or a fixed height.
- Keyboard up in "Add a task…" and dictation from its mic.

---

## 9. Decisions not shown in the video

Luiz: "implement the way you think it's better". Each decision below was
written here first, then built. They use only existing tokens.

### 9.1 Scheduled rows: Pause, Resume, Delete

**Decided.** A schedule has no conversation, so tapping a Scheduled row
does not open a thread page. The row is the label of a system `Menu`
(and the same items are its `.contextMenu` on a long press):

```
 ┌───────────────────────────────┐
 │ Every 6 hours                 │   section title: the cadence
 │ ⏸  Pause                      │   (▶ Resume when paused)
 │ 🗑  Delete…                    │   destructive
 └───────────────────────────────┘
```

- **Pause** → `POST /schedules/{id}/pause`; **Resume** →
  `POST /schedules/{id}/resume`; **Delete…** asks first (a system
  confirmation dialog, "Delete schedule" in `destructive`, Cancel), then
  `DELETE /schedules/{id}`. These are the server's existing routes
  (docs/channels.md, API).
- A paused schedule keeps its row: the clock becomes `pause.circle`
  (`iconTertiary`, the same 20 pt), and the subtitle reads "Every 6 hours ·
  paused". The title does not dim: a paused schedule is still yours to
  resume, not finished.
- After an action the list reloads; the row's change (or its removal)
  animates with `motion.list`. A failed call leaves the row as it was.
- Sample schedules (`SB_SAMPLE_TASKS=1`) show the same menu and act on
  the phone only.

Why: a menu is what the filter and channel controls already use, it needs
no new screen, and the destructive action sits behind a confirmation as
everywhere else in iOS.

### 9.2 The sort menu (filter glyph)

**Decided.** The filter glyph opens a system `Menu` with two inline
groups:

- **Sort**: "Newest first", "Oldest first", the current one with the
  system ✓ (a `Picker` in the menu, `.inline`). The ✓ is the system's, in
  `iconPrimary`, not the accent (principle 3).
- **Sections**: "Open all sections", "Close all sections".

Changing the order animates the rows with `motion.list`.

### 9.3 "Add a task…" while dictating

**Decided** (the video never taps its mic). The field keeps its size and
place (`sizeComposer` 52, `glassField`); only its contents change, with
`motion.morph`:

```
 ╭ Get the backups running ag|  ▁▃▅▃▁·· (■) ╮   listening
```

- the words heard so far fill the field in `textDictating` (#97948E),
  turning `textPrimary` when listening stops (`motion.fade`); before the
  first word the placeholder reads "Listening…" in `textPlaceholder`;
- a short live waveform (the composer's dictation wave, 56 pt wide)
  sits left of the disc;
- the `onLight` mic disc shows ■ (`stop.fill`) instead of the mic, and
  tapping it stops listening; a pause in speech stops it too
  (`Voice.pauseToSend`); the text stays in the field, ready to send;
- accessibility: the disc reads "Stop dictating" while listening.

Why: it is the composer's dictation (composer.md §2.3) folded into the
one-line field, so the two inputs behave alike without the composer's
expanding panel, which would cover the list.

### 9.4 The Make tab lists the files your sessions changed

**Decided.** The video shows things the agents made but not where they
come from. Switchboard has no store of "made things"; what it does have
is the sessions' folders. So the Make tab's list is **the files changed
lately across every session's and channel's folder**, newest first.

- **Source**: `GET /files/recent?limit=N` (owner only). The server reads
  each distinct session and channel folder that is a git work tree
  (newest session first, at most 40 folders) through `safeGitDir`, never
  running git on a worker's own config: `git status` (modified, added,
  deleted, untracked) plus the files touched by commits on HEAD in the
  last 14 days. One entry per path, newest first, with the newest
  session working in that folder. Folders that are not git work trees
  are skipped (walking them could be huge). Code:
  `internal/server/files.go`.
- **Row**: the tile by file type (the table in §2.4: Markdown → book,
  patch/diff → document outline, HTML → web page, images → design
  violet, PDF/text → navy document, code → `chevron.left.forwardslash.chevron.right`
  on the MD tile), the file name (`body`), and "TYPE · age · where" in
  `footnote` `textSecondary`, where "where" is the session's name (else
  the folder's name). A deleted file reads "Deleted · age · where".
- **Tap a row** opens the session that changed it (the session page).
  **⋯** offers "Open session" and "Copy path". There is no rename or
  delete: the phone never edits files in a worker's folder.
- **Recent ⌄** sorts: Recent (default), Name, Type, with the system ✓.
  **All types ⌄** filters by the types present, with the system ✓.
  Search filters by name. The grid toggle stays.
- **Loading**: the skeleton row of two cards (§3.4) until the first
  answer, then `motion.fade`. Later polls (every 15 s) insert new files
  at the top with `motion.list`, new rows fading in place (§6.10).
- **Empty**: the dashed box of the Tasks empty state, "Nothing changed
  yet", "Files your sessions change will show up here.", no button.
- **Hero card**: stays as in the video (the typing demo, then "sent"):
  it is the "make something new" invitation. Its × hides it (kept on the
  phone); the orange **+** brings it back and scrolls to the top.
- **Samples**: `SB_SAMPLE_TASKS=1` shows the recording's eight sample
  files instead, with the two newest inserted after the list shows
  (§6.10), for screenshots.

Why: it answers "what did my agents make?" with real files and no new
storage, and opening the session is the one useful action the phone can
take on a file today.
