# Shell and navigation

The frame around every screen: the top bar, the bottom tab bar and the
sessions button, the channel sidebar and its long-press menu, the scrims
behind the chrome, and the rules every sheet and full-screen page follows
when it is presented or dismissed.

All sizes are in pt on a 402 × 874 pt screen (the recording is 1206 × 2622 px
at 3×). Colours, type, spacing, radii, sizes and motion are named by the
tokens in [`foundations.md`](foundations.md), in backticks, with the raw
value in parentheses the first time a token appears in a section. Motion
tokens (`motion.panel` and the rest) are specified in `motion.md`. Values that
belong to one component only (the tree line, the menu glyph) stay raw.
"Measured" means read from full-resolution frames. "Estimated" means the
video did not settle it, and the reason is given. Duration figures come from
60 fps frames, and the progress tables are kept as evidence, with the chosen
token next to each fitted curve.

> **A note on timestamps.** The 1 fps stills (`tNNN.jpg`) and frames taken
> with `ffmpeg -ss` disagree by up to about 1 s in places. The recording has
> a variable frame rate and duplicates frames, often in pairs. All seconds
> below come from `ffmpeg -ss <t> -t <d>` bursts. Durations are measured
> relative to the start of each burst, so they do not depend on this offset.

---

## 1. Purpose

| What | When (s) |
|---|---|
| Top bar on the main chat ("Everything"): menu, logo, apps and account | 0–14, 25–100, 123–131 |
| Top bar inside a channel opened from a channel tag: **‹ back** and the "infra" pill | ≈ 10–11.6 |
| Top bar inside a channel opened from the sidebar: **menu** and the "dednets" pill | 132–152 |
| Top bar on Tasks (and the video's Make, removed in TN-501): a centred title in place of the logo | 101–123 |
| Logo button → the access page (a zoom transition) and back | 21.9–22.4, 24.8–25.3 |
| Keyboard rising under the composer | 27.35–27.75 |
| Tab switches: chat → tasks, tasks → make, make → chat | 101.0–101.5, 120.3–120.7, 123.2–123.6 |
| Tab bar shrinking on scroll down in Tasks, and growing back on scroll up | 102.6–102.9, 104.9–105.2 |
| Session page, full screen with a grabber | 70–118 |
| Sessions cover: slides up full width from the bottom, and back down on × (no zoom) | 124.3–124.9, 128.7–129.2 |
| Sidebar opens, then closes on a tap on "dednets" | 130.85–131.3, 132.55–133.0 |
| Customize sheet presented, dragged down and dismissed (the background scales) | 146.3–146.8, 149.55–150.4 |
| Sidebar opens again, a long press on "dednets", the context menu appears | 152.4–152.85, 153.7–154.5 |
| A menu item is tapped, the menu collapses and the Instructions sheet rises | 156.3–156.8 |
| **Extra source:** the voice row above the top bar on Tasks (Luiz's screenshot `inbox/Screenshot 2026-12-12 at 04.19.59.png`) | — |

---

## 2. Anatomy

### 2.1 Main screen (Chat tab, Everything)

```
 y(pt)
   0 ┌──────────────────────────────────────────────┐
     │ 03:09 ☾        ( dynamic island )   ▂▄▆ ≋ 29 │  status bar (system)
  66 │  ╭────╮         ╭──────╮        ╭──────────╮ │
     │  │ ≡  │ (A)     │ ~●~  │ (B)    │ ⧉•   (L) │ │  (C) apps+account pill
 120 │  ╰────╯         ╰──────╯        ╰──────────╯ │
     │░░░░░░░░░░░░ scrimTop (opaque to ≈111) ░░░░░░░│
 150 │· · · · · · fade to clear, ≈111 → 150 · · · · │
     │                                              │
     │            chat content scrolls              │
     │            under both scrims                 │
 690 │· · · · · bg → bgBottom fade (Chat only) · · ·│
 721 │██████████████████████████████████████████████│
     │ ╭ + Message Switchboard          🎙  (◉) ╮   │  composer (composer.md)
 780 │ ╭────────────────────────────────╮ ╭────╮    │
     │ │(▐ 💬 ▌)     ✓○•       ✎       │ │ ⌨  │    │  (D) tab bar · (E) laptop
 840 │ ╰────────────────────────────────╯ ╰────╯    │
 874 └──────────────────────────────────────────────┘  bottomInset 34
```

- **(A) Menu button:** opens the sidebar.
- **(B) Logo button:** opens the access page. Inside a channel this slot
  shows the channel pill, and on Tasks or Make it shows a title.
- **(C) Apps + account pill:** the apps glyph with an orange dot opens the
  access page; the "L" disc is the account.
- **(D) Tab bar pill:** chat, tasks, make, and the selection indicator.
- **(E) Laptop button:** opens the Sessions cover.

### 2.2 Inside a channel

```
 opened from the sidebar                  opened from a "#infra ›" tag
 ╭────╮ ╭─────────────────╮ ╭────────╮    ╭────╮ ╭──────────────╮ ╭────────╮
 │ ≡  │ │ (▣) dednets     │ │ ⧉•  (L)│    │ ‹  │ │ (▣) infra    │ │ ⧉•  (L)│
 ╰────╯ ╰─────────────────╯ ╰────────╯    ╰────╯ ╰──────────────╯ ╰────────╯
         ▲ centred between the side buttons, not on the screen
```

### 2.3 Sidebar open

```
 0  ┌──────────────────────────────────┬─ ─ ─ ─ ─ ┐
    │ status bar                       ╭─────────╮│  the app card, scaled 0.955,
 96 │  ~●~  Switchboard                │ ≡ (dim) ││  slid right so its left
138 │  ───────────────────────────     │         ││  edge is at x = 334,
152 │ ╭──────────────────────────────╮ │         ││  corners radiusDisplay
    │ │ ≋  Everything                │ │         ││  (≈ 57 after scaling),
204 │ ╰ ── Your main channel ────────╯ │         ││  dimSidebar
    │  │                               │         ││
    │  ╰─ ☑ dednets                     │  ...    ││
    │       You work on the DedNets…   │         ││
    │  ╰─ ☑ switchboard                 │         ││
    │       Planning and building…     │         ││
    │  ╰─ ☑ infra                       │         ││
    │       Keeping Luiz's self-host…  │         ││
408 │     +  New channel               │         ││
    │                                  │         ││
788 │ ╭───╮                            │         ││
    │ │ 🎟 │  (offers button)          ╰─────────╯│
836 │ ╰───╯                                       │
874 └──────────────────────────────────┴─ ─ ─ ─ ─ ┘
     x=0                            334        402
```

### 2.4 Long-press menu on a channel row

```
    (everything else dimmed by dimMenu, black 0.50)
 206 ╭────────────────────────────────────────╮   preview platter: the row,
     │ ╰─ ☑ dednets                            │   undimmed, on bg,
 262 ╰──── You work on the DedNets project ───╯   x 16 → 344, radiusCard
 279 ╭──────────────────────────╮
     │  ▢  Instructions          │  42 pt rows
     │  ◐  Customize #dednets    │
     │  ▣  Archive               │
 424 │      ───────────────      │  short separator (x 40 → 242)
     │  🗑  Delete   (destructive)│
 488 │══════════════════════════│  full-width separator
     │  ⊖  Ask Siri              │
 549 ╰──────────────────────────╯  x 15 → 266, radius ≈ 30 (system menu)
```

### 2.5 Voice mode active (screenshot, Tasks tab)

```
   0 ┌──────────────────────────────────────────────┐
     │ 04:19 ☾        ( island • )         ▂▄▆ ≋ 80 │  status bar
  71 │ ╭───────────────────────────────╮ ╭───╮ ╭───╮│
     │ │ ılı  Voice mode is active      │ │ 🎙 │ │ × ││  voice row (composer.md)
 121 │ ╰───────────────────────────────╯ ╰───╯ ╰───╯│
 132 │  ╭────╮           Tasks          ╭──────────╮│  top bar, + voiceRowShift 60
     │  │ ≡  │                           │ ⧉•   (L) ││
 180 │  ╰────╯                           ╰──────────╯│
 213 │  ☑ switchboard ⌄                      🔍   ⩸   │  content, inset +60
     │  ...                                         │
```

---

## 3. Layout and measurements

### 3.1 Top bar

| Part | Frame (pt) | Colour / type | Notes |
|---|---|---|---|
| Bar row | buttons at `topBarY` (72), y 72–120; the logo at y 66–129 | — | No backdrop of its own; `scrimTop` (§3.4) sits under it. |
| Menu button | circle `sizeTopBarButton` (48), x 16–64 (`marginScreen` 16), centre (40, 95.5) | Liquid Glass, `glassFill` (white ≈ 0.075–0.08; renders #212121–#242424 over `bg`) with the lit glass rim (foundations §3.6) | Shared by all round chrome buttons. No custom shadow: the glass has none visible on this background. |
| Menu glyph | 3 strokes, 1.5 pt thick, left edge x 31; y 88.7 / 95.8 / 103.2 (7.2 pt pitch); widths 17.7, 17.7, 8.7 | `iconPrimary` (#EDEAE9; reads #C8C8C4 because the stroke is thin) | The last stroke is half width, left-aligned. |
| Back button (channel opened from a tag) | `sizeTopBarButton`, same position | the same glass; chevron "‹" 7 × 14 pt at x 36–43, y 89–102, `iconPrimary`, ≈ 2 pt stroke | Replaces the menu button. |
| Logo button | circle `sizeLogoButton` (64), centre (201, 97.5) | the same glass | Its centre sits 2 pt lower than the side buttons' (measured 97.5 vs 95.5). |
| Logo mark | `accent` (#D46A4D) disc Ø ≈ 24, white wave #F8F5F2 crossing it, ≈ 38 pt wide | — | Our own logo (duet-ui.md). |
| Apps + account pill | capsule 96 × `sizeTopBarButton`, x 290–386, y 72–120 | the same glass | Its right edge is `marginScreen` from the screen edge. |
| Apps glyph | 20.7 × 20.7, x 303.7–324.3, y 85.3–106 | `iconPrimary`, ≈ 1.7 pt stroke | Three cells in an L, plus one square set apart at the top right. |
| Apps dot | `sizeBadge` (8), centre (330.7, 81) | `accentDot` (#B05035) | The "new" badge, at the glyph's top right corner. |
| Account disc | Ø 36, x 344–380, centred on y 95.5 | fill #201E1F, its own faint rim | "L": 17 pt medium, `textPrimary` (cap height 12 pt measured). |
| Channel pill | capsule ≈ 121 × `sizeTopBarButton` (width hugs the name), x 116–238 for "dednets"; centred on x = 177, **midway between the menu (right edge 64) and the apps pill (left edge 290)**, not on the screen centre | the same glass | |
| Channel icon disc | Ø ≈ 28, its left edge ≈ 10 pt inside the pill | `channelTint` at 12 % over the pill (#230D15 for dednets' pink) | Glyph ≈ 17 pt in the channel colour (dednets `channel1` #E56E9A, measured #EA6D94; infra `accent`). |
| Channel name | starts 9 pt after the icon disc, x 163 | `bodyEmphasis` (16 medium), `textPrimary` (ascender 11.3 pt, x-height 8.3 pt measured) | Trailing padding ≈ 18 pt. Long names: estimated single-line truncation. |
| Tab title ("Tasks" / "Sessions") | centred on x 201, y 95.8 | `pageTitle` (18 semibold), `textPrimary` | Replaces the logo on those tabs. |
| Pressed state (any top-bar button) | grows ≈ 1.13–1.2× (≡ at 152.3 s: 48 → 54.3 pt wide) | lightens to `buttonFillPressed` (≈ +28 levels on `bg`: lum 35 → 63, #232323 → #3F3F3F) within ≈ 70 ms | `motion.press`: the native interactive glass. An earlier read stopped before the swell and saw no size change; the re-measure shows it. |

### 3.2 Bottom tab bar

| Part | Frame (pt) | Colour / type | Notes |
|---|---|---|---|
| Tab pill | `sizeTabBar` (204 × 60) capsule, x 16–220 (the video: 302, x 16–318, with Make; TN-501 removed that segment), y 780–840 (`bottomInset` 34 to the screen bottom) | Liquid Glass, `glassFill` (renders #131313 over black; #1C–#21 over lighter content at 101 s) | The lit glass rim; no custom shadow. |
| Segment width | two equal segments of ≈ 98 (the video: three) | — | Glyph centres x 69.2 / 166.8, y ≈ 809.5. |
| Selection indicator | capsule 98 × 48, inset 4 from the pill's left edge and 6 from top and bottom (x 20–118 for chat) | `tabSelected` (#252525, measured #242424), a light 1 pt rim at the top (#4A4A4A) and the bottom; a dark 1 pt ring outside (#090909 to #0D0D0D) | Same width on every tab: it slides; it does not stretch. |
| Tab glyphs | ≈ 20 × 20 | selected `iconPrimary` (#EDEAE9), **filled**; unselected `iconSecondary` (#BAB7AF), **outline** | chat: speech bubble (filled when selected); tasks: ✓— over ○— (the ○ fills to ● when selected). (The video's third, make: square-and-pencil, was removed in TN-501.) |
| Tasks badge dot | `sizeBadge` (8), centre (183.7, 795), i.e. +17, −15 from the tasks glyph's centre | `accentDot` (#B05035) | **Fades out while Tasks is selected** (gone by the end of the switch at 101.4 s) and stays hidden on Tasks. |
| Laptop button | circle `sizeLaptopButton` (60), x 326–386, y 780–840, at the right edge (the video: `gapTabBarCircle` (8) after the three-segment pill) | the same glass | Glyph: a laptop in outline, 21 × 17, `iconSecondary`. |
| Collapsed tab bar (Tasks, scrolled down) | a `sizeComposer` (52) glass circle at x 16–68 holding the selected tab's glyph; the laptop button fades away | — | The tab's accessory (the "Add a task…" field) moves down into the bar row and spans x 76–386 (re-measured at 104 s). See §6.6. |

### 3.3 Sidebar

| Part | Frame (pt) | Colour / type | Notes |
|---|---|---|---|
| Panel | full height, its content spans x 0–334; no panel edge, the app card covers the rest | `bg` (#0E0E0E), the same as the app's | Status bar stays on top. |
| App card (open) | scaled **0.955** about the screen centre (top ≈ 19, bottom ≈ 854, measured 58 px / 2556–2563 px), left edge at **x = 334**, 68 pt of it visible | corners `radiusDisplay` (62), continuous: ≈ 57 pt after the 0.955 scale (fit: 170 px on screen) | `dimSidebar` (§3.4). |
| Header logo | x 26.7–58 (the wave sticks out of the disc), y 96–121 | `accent` disc ≈ 25 pt | Our logo. |
| Header title "Switchboard" | x 65, baseline y 116.7 | `title` (20 semibold), `textPrimary` | Replaces "Claude Duet". |
| Header divider | x 20–314, y 138, 1 pt | `separatorStrong` (#353535, white ≈ 0.15 over `bg`) | |
| Selected-row highlight | x 16–317 (301 wide), **52 pt tall**, `radiusCard` (20), continuous | `rowPressed` (#343434), fading to #2F2F2F at the right | Behind the selected row only. Everything's highlight: y 152–204. |
| Everything row | icon x 31–53, y 168–188 (a stack of three layers, `accent`, ≈ 21 pt); title x 65, baseline 176; subtitle baseline 193.7 | title "Everything" `rowTitleLarge` (18 medium), `textPrimary`; subtitle "Your main channel" `caption2` (11 regular), `textSecondary` (#BAB7AF) | |
| Tree line | x 39–55; vertical from y 216 to each row's centre, ending in a rounded "└" into each channel | `separatorStrong` (measured #393939), ≈ 1.2 pt | Hangs the channels under Everything. Geometry is this component's own. |
| Channel row | pitch **56**; icon x 64–85 (≈ 21 pt), title x 97.7, baselines 232 / 288 / 344 for rows 1–3; subtitle 17 pt below the title's baseline | title `rowTitleLarge`, `textPrimary`; subtitle `caption2`, `textSecondary`, **single line, truncated with "…"** at x ≈ 308 | The icon is a checkbox drawn in the channel colour on its own `channelTint` at 30 % (pink `channel1`, violet `channel9`, orange `accent`; the orange glyph measured #E5764A). |
| Selected channel row | the highlight starts at the icon (x ≈ 82 in the 152 s frames) and runs to x 317 | as above | The tree line stays outside the highlight. |
| "+ New channel" | plus x 67–84 (≈ 17 pt, light weight), text x 98, baseline 408 | `rowTitleLarge`, `textPrimary` | The same pitch as a row, with no subtitle. |
| Offers button | `sizeTopBarButton` (48), x 16–64, y 788–836 | Liquid Glass, `glassFill`; a dashed ticket glyph | It sits where the tab pill's left end was. |

### 3.4 Scrims, fades and dims

| Where | Measured |
|---|---|
| **Top scrim** (all tabs) | `scrimTop` (#120F10). From y 0 to ≈ 111 the content is hidden: the band reads #120F10 whatever lies under it (an orange `bubbleUser` #4B1F12 and `bg` both come out as #120F10; text shows at most +3 levels). From ≈ 111 to ≈ 150 it fades to clear. Alpha over the bubble at y = 113/116/119/128/131/134/137/140/143/146/149 is 0.95/0.88/0.84/0.67/0.53/0.47/0.40/0.30/0.26/0.16/0.02, roughly linear over ~38 pt. **No blur:** text inside the fade stays sharp, only darker. While the voice row shows, it grows by `voiceRowShift` (60) (§3.6). |
| **Bottom, Chat tab** | `bg` (#0E0E0E) darkens from y 690 to `bgBottom` (#000000) at y 721 (a ≈ 30 pt gradient), then stays black (#000000 to #020602, dithered) to the bottom edge, behind the composer and the tab bar. |
| **Bottom, Tasks and Make** | No black band: the background stays `bg` down to the edge behind the tab bar or the accessory. |
| **Sidebar dim over the app** | `dimSidebar` (#080808 at 0.60), one dim. The app's `bg` → #0A0A0A, cards → #111111, glass → #131313, text `textPrimary` → ≈ #6A6A6A. Fit: black at ≈ 58–61 %. |
| **Context menu dim** | `dimMenu` (black 0.50). `bg` → #0A0A0A, text 237 → 119. Fit: black ≈ 45–50 %. There is no blur outside the menu; behind the menu itself the system material blurs. |
| **Sheet background** | `dimSheet` (system). The app `bg` → ≈ #0A0A0A/#0B0B0B, and everything outside the scaled card is `backdrop` (#000000; measured #000000–#020202) (§3.5). |
| **Sessions cover** | `scrimCover` (black 0.24) over the unscaled page behind. |

### 3.5 Sheets and full-screen pages

| Part | Measured |
|---|---|
| Partial sheet (Customize, at 148 s) | Floats with `marginSheet` (8) at left, right and bottom (x 8–394, bottom 866); top at **y ≈ 316**. Corners `radiusSheetTop` (38; measured ≈ 37, circle fit 112 px) at the top and `radiusSheetBottom` (54; measured ≈ 53, fit 158 px) at the bottom, concentric with the display corners. Fill `sheet` (#151515). No grabber on sheets with a Cancel / title / Save header. |
| Background behind a partial sheet | The app scales by `backdropScale`: system, and it depends on the sheet's height. Behind Customize it is ≈ 0.905–0.906 (left edge x ≈ 19, top y ≈ 53); behind More and Add to chat 0.920; behind the task page 0.893. Its corners round to `radiusDisplay` (62, ≈ 56 after scaling); it dims (`dimSheet`); `backdrop` black around it. Use the system `.sheet`. |
| Sheet on a keyboard-focused field (Instructions, 156.7 s) | Grows to full height as the keyboard rises: the scaled background disappears (156.73 s) and the sheet covers the screen to the status bar. |
| Full-screen page (session page, 70 s) | Covers everything, on `bg`. **Grabber** `sizeGrabberPage`: 36 × 5 capsule at x 183–219, **y 66–71** (just below the island), `textTertiary` (#7D7A75). Its top bar (‹, two-line title, …) sits below the grabber. |
| Sheet detents (second recording, `video2-motion.md` §2, §6.5–6.7) | The `marginSheet` insets hold at the **medium** detent (detail sheets: top ≈ 416, grabber centre 422) and for the large message Details sheet (x 8–394, top 97.3, bottom 866). **Detail sheets (tool output: Bash, ReadNotifications) at the large detent go edge to edge**: no insets, no visible grabber, the title at 93.7; the backdrop is covered. Behind a medium detail sheet the session page scales to ≈ 0.924. A fast release overshoots large by ≈ 9 pt; a slow release below medium snaps back to medium. All `motion.sheet` (system detents). |
| Sheet over a full-screen page (More, 82 s) | The same floating sheet (`marginSheet` insets, `sizeGrabber` at its top centre); the page behind scales by `backdropScale` (0.920 here) and dims, and its own grabber stays visible. |
| Sessions cover (laptop button, 124 s) | A full-screen cover: full width, slides up from the bottom over the unscaled page behind, with `scrimCover` (black 0.24). Slides down on ×. Not a zoom (§6.8). |
| Zoom page (the access page from the logo) | Full screen. It grows out of the logo and shrinks back into it (§6.8). It has a "‹" at the top left. |

### 3.6 Voice mode row above the top bar

**Decided by Luiz.** While voice mode is active, every screen except the main
chat ("Everything") shows the "Voice mode is active" row above its top bar.
composer.md owns the row's contents and states. The measurements come from
the screenshot (Tasks tab).

| Part | Measured |
|---|---|
| Stacking, top to bottom | status bar (0–≈ 54) → **voice row** (y **71–121**, 50 tall) → **top bar** (buttons y **132–180**, centre y 155.5) → content |
| Voice row parts (owned by composer.md) | the pill "ılı Voice mode is active" at x 16–266, `capsule`, `glassField` (measured #252525); the mic button at x 273–326; the × button (`warningSalmon` ×) at x 333–386 |
| Top bar offset | **`voiceRowShift` (60)** (menu centre 95.5 → 155.5; the "Tasks" title centre 95.8 → 156.0). The gap from the voice row to the top bar is 11 pt. The voice row takes the top bar's old slot (its top is at 71, the top bar's normal top is at 72). |
| Content inset | The first content row (the "switchboard ⌄" filter) is at y 212.7–227, ≈ 60 pt lower than in the video's Tasks screen. **The top inset grows by `voiceRowShift`**; the bottom inset, the tab bar and the accessory do not move. `scrimTop` (§3.4) grows by the same 60 pt so content stays hidden behind both rows. |
| Tasks top bar | menu at the left, **"Tasks" centred** (`pageTitle`), apps + account pill at the right, the same as in the video. |
| Motion | The row and the top bar's shift use `motion.panel` (`.spring(duration: 0.42, bounce: 0.1)`). This is the chosen token, not a measurement: the video never shows the row enter or leave. |

**Which screens show the row (decided):**

| Screen | Voice row? |
|---|---|
| Chat tab, main channel ("Everything") | **No.** The orb and the composer's voice states show voice mode there (composer.md). |
| Chat tab inside a channel | **Yes.** |
| Tasks | **Yes** (shown in the screenshot). |
| Full-screen pages: the session page, the task thread page, the Sessions cover | **Yes**, above the page's own top bar. On the session page the grabber stays on top (y 66–71) and the row starts below it. |
| Partial sheets | **No**, a sheet draws no row of its own: the row stays on the screen behind the sheet, scaled down with it. |
| Sidebar | **No** in the panel: the row belongs to the app card and slides and scales with it. |

---

### 3.7 Decisions made while building (Phase B, nav agent)

Where the video does not settle it, Luiz asked for the better way. Each is
decided, with the reason.

- **Access page shows what Switchboard really reaches.** The recording's
  connectors (Mail, Calendar, Payments …) have no backend here. The card
  "What Switchboard has access to" lists, in this order: **Your server**
  (the paired host, "Connected" or "Can't reach it right now"), **Folders**
  (the non-archived channels' repos, counted; the chevron expands the list
  with `motion.list`; the dashed "+" opens the New channel sheet, since a
  channel is how a folder is added), **Coding agents** (the agents of the
  live worker sessions), then each iPhone permission already granted
  (**Microphone**, **Speech recognition**). "Suggested" lists the
  permissions not granted yet, each with an outline **Allow** pill
  (**Settings** once refused); the section is hidden when there are none.
  "Search plugins" is dropped: there are no plugins. Every row uses the
  measured row specs (§ sessions.md 4): `body` label, `subhead` detail,
  `cardGrouped` card at `radiusGroup`, neutral SF Symbols only.
- **The chat tab never minimises the tab bar.** Its composer is not a tab
  accessory and sits above the bar; shrinking the bar would leave a gap.
  Tasks and Make minimise on scroll down (`tabBarMinimizeBehavior`).
- **System tab bar on iOS 26.** The Sessions circle is the search-role
  tab. On the iOS 26/27 simulator the system draws it as a fourth item
  inside the pill, with labels under the glyphs, not as the separate
  circle of §3.2; the system's look is kept rather than a hand-made bar,
  so minimise and the glass come from the system. Before iOS 26 the
  hand-drawn bar (§3.2 geometry) is used.
- **Tab paging.** The system TabView swaps tabs in place, so the incoming
  page slides in from the side of the old tab (half the width) on
  `motion.panel`; Reduce Motion turns it off.
- **Tasks badge.** A system badge is a red capsule, so the `accentDot` is
  drawn into the unselected Tasks glyph and hidden while Tasks is selected.
- **Voice row placement.** Drawn by the shell above the tabs' top bar, on
  pages pushed by the shell (session page, terminal), and on the full-screen
  covers (session page, Sessions, access page). The pill returns to the
  main chat; the mic toggles mute (`mic.slash` when muted); × merges the
  discs into the pill (`motion.morph`) and then ends the conversation, the
  row leaving with `motion.panel`. The main chat's composer then shows the
  "Conversation ended" row (`VoiceMode.endedSeconds`).
- **The session page** zooms out of its floating card when the card opens
  it (`openPageZoomed`, source `ShellZoom.page(id)`); otherwise it slides
  up and is pulled down by its top 120 pt to close.
- **The sidebar's scale** uses `motion.panel` with the slide; the measured
  "scale runs ahead" (§6.1) is not reproduced (it needs a second spring
  that is not a token).

## 4. States and variants

| Component | State | Look |
|---|---|---|
| Top bar centre | Chat, main | Logo button. |
| | Chat, channel | Channel pill; left button is ≡ if the channel came from the sidebar, ‹ if it came from a channel tag (‹ goes back to Everything). |
| | Tasks / Sessions | Title text "Tasks" / "Sessions" in `pageTitle` (18 semibold), no glass behind it. |
| | Voice mode active (not the main chat) | The whole bar moves down `voiceRowShift` (60) under the voice row (§3.6). |
| Apps button | Something new | `accentDot` (#B05035) dot, `sizeBadge` (8). |
| Round buttons | Pressed | Grows ≈ 1.13–1.2× and lightens to `buttonFillPressed` (#232323 → #3F3F3F on `bg`) within ≈ 70 ms: `motion.press`, the native interactive glass. |
| Tab bar | Selected tab | `tabSelected` (#252525) indicator under it; glyph filled and `iconPrimary` (#EDEAE9). |
| | Tasks selected | The tasks badge dot is hidden. |
| | Scrolled down (Tasks) | Collapsed into one `sizeComposer` (52) circle at x 16–68 with the current glyph; the laptop button hides; the accessory field spans x 76–386. |
| | Scrolled back up | Expands to the full bar. |
| | Keyboard up | Not moved and not animated: the keyboard slides over it and it ends up hidden behind the keyboard. |
| Sidebar row | Selected | 52 pt `rowPressed` (#343434) highlight, `radiusCard` (20). |
| | Touch down for a long press | The selection highlight vanishes (one frame, 153.72 s); the row grows slowly, ≈ +4 % over ≈ 0.5 s. |
| | Menu open | The row is lifted on a platter (§3.3, §2.4) and the rest takes `dimMenu` (black 0.50). |
| | Long subtitle | One line, tail truncation "…" at x ≈ 308. |
| | Empty list | Not shown. Estimated: Everything plus "+ New channel" only. |
| Menu item | Destructive | "Delete": text and icon `destructive` (system red; measured #FF434C). |
| Sheet | Partial | Floating, `marginSheet` (8) insets; the background scales by `backdropScale` (system, height-dependent: 0.905–0.906 behind Customize). |
| | Keyboard | Full height; the background is covered. |
| | Detail sheet, large detent | Edge to edge: no insets, no visible grabber, the backdrop covered (second recording, §3.5). At medium it floats with `marginSheet` insets. |
| Sessions | Presented | Full-screen cover over `scrimCover` (black 0.24); the page behind is not scaled. |

---

## 5. Interaction

| Gesture | Result |
|---|---|
| Tap ≡ | Opens the sidebar (§6.1). |
| Tap the dimmed app card while the sidebar is open | Closes the sidebar (estimated: system pattern; the video only shows closing by choosing a row). |
| Tap a sidebar row | Selects the channel, closes the sidebar (§6.2); the top bar shows the channel pill. The highlight moves to the new row while the sidebar closes. |
| Swipe left on the open sidebar | Estimated: closes, following the finger (not shown). |
| Long press a channel row (≈ 0.5 s) | Lifts the row and shows the context menu (§6.4). |
| Tap a menu item | The menu collapses at once (§6.5), the dim fades, then the item's sheet rises (Instructions, Customize #x) or the action runs (Archive, Delete: the sidebar agent's confirm). "Ask Siri": a system item, no app action. |
| Tap outside the menu | Estimated: the same collapse without an action. |
| Tap the logo or the apps glyph | The access page zooms out of the logo (§6.8). Its ‹ zooms it back into the logo. |
| Tap the account disc "L" | The account menu (the video does not open it). |
| Tap a tab | Switches tab (§6.3); content slides horizontally, the indicator slides. Tapping a tab two segments away slides through the middle page. |
| Tap the laptop button | The Sessions cover slides up full width from the bottom (`motion.cover`); × slides it back down (§6.8). |
| Scroll down in Tasks | Collapses the tab bar (§6.6); scroll up expands it. |
| Tap ‹ in a channel opened from a tag | Back to Everything. |
| Drag a sheet down | The sheet follows the finger 1:1 while the background stays scaled; on release it flings out and the background grows back (§6.7). |
| Drag the grabber of a full-screen page down | Closes the page (the current code does this; the video only shows pages closing by ‹ or ×). |
| Focus a field | The keyboard rises; the composer rides on it (§6.9). |

---

## 6. Motion

The springs below are SwiftUI `spring(duration:bounce:)` values fitted to the
samples (least squares over duration, bounce and a start offset). "rms" is
the fit's error in progress units. Each section names the motion token to
use; the fits are kept as evidence. Tokens are specified in `motion.md`.

### 6.1 Sidebar open

- **Trigger:** tap on ≡ (130.85 s and 152.42 s, two runs).
- **Tracked:** the app card's left edge (x where the card's black bottom band starts, at y = 733 pt). It goes 0 → 334 pt, scale 1 → 0.955, and its corner radius 0 → `radiusDisplay` (62; ≈ 57 on screen after the scale).
- **Duration:** ≈ **430 ms** to 99 %.
- **Curve:** fit `.spring(duration: 0.42, bounce: 0.1)` (rms 0.003). **Token: `motion.panel`** (`.spring(duration: 0.42, bounce: 0.1)`). The overshoot is below 0.2 %, so it does not show. Close alternative: cubic (.25,.1,.25,1) over 390 ms (rms 0.006). Ease-in-out is clearly wrong (rms 0.034).
- **Scale runs ahead:** the scale reaches 24 % of its change on the first moving frame and is done by ≈ 300 ms, so the card visibly shrinks before it travels.
- **At the same time:**
  - **The dim** (`dimSidebar`, #080808 at 0.60) fades in on the app (bg 14 → 10 by ≈ 170 ms).
  - **The panel slides in with parallax:** its content starts ≈ 75 pt left of its place and follows the same curve (offset −21 pt at 167 ms, −13 at 200, −9 at 233, −5 at 267, −3 at 300, 0 by 400 ms).
  - **Rows fade in, staggered** with no extra slide: header from 33 ms; Everything at 167 ms; dednets and switchboard at 200 ms; infra and "+ New channel" at 267 ms. Each takes ≈ 130 ms to reach full opacity, so the stagger is ≈ 33 ms per row. The offers button arrives with the panel.
  - **The floating "needs you" strip** at the right edge disappears with the app.

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 183 | 200 | 217 | 233 | 250 | 267 | 283 | 300 | 333 | 367 | 400 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0 | .012 | .060 | .136 | .230 | .326 | .417 | .504 | .587 | .658 | .719 | .773 | .819 | .861 | .887 | .913 | .933 | .949 | .961 | .980 | .990 | .996 |

The second run (152.42 s) fits `.spring(duration: 0.42, bounce: 0.1)`, rms 0.014; it has one dropped frame. Chosen: `motion.panel`.

### 6.2 Sidebar close

- **Trigger:** tap on the "dednets" row (132.57 s).
- **Tracked:** the app card's left edge, 334 → 0 pt; it scales back to 1 and its corners go back to 0.
- **Duration:** ≈ **400 ms** to 99 %.
- **Curve:** fit `.spring(duration: 0.38, bounce: 0.05)` (rms 0.004). **Token: `motion.panel`** (`.spring(duration: 0.42, bounce: 0.1)`), the same as opening: the difference is not visible.
- **At the same time:** the dim fades out; the panel slides out left with the same parallax; the highlight moves to the tapped row before the panel leaves.

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 183 | 200 | 233 | 267 | 300 | 333 | 367 | 400 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0 | .045 | .126 | .226 | .328 | .428 | .521 | .603 | .678 | .740 | .794 | .838 | .873 | .925 | .957 | .976 | .988 | .996 | 1 |

### 6.3 Tab switch

- **Trigger:** tap on a tab (chat → tasks at 101.0 s; tasks → make at 120.35 s; make → chat at 123.25 s).
- **Indicator, tracked by its centre:** x 66.5 → 166.5 pt (100 pt). It starts ≈ 50 ms after the tap and keeps its width throughout: no stretch is measurable, though the glass looks briefly brighter at the edges.
  - **Duration:** ≈ **400 ms**.
  - **Curve:** fit `.spring(duration: 0.5, bounce: 0.15)` (rms 0.015; the data is noisy because of duplicated frames). **Token: `motion.tab`**: the system `TabView`; by hand `.spring(duration: 0.5, bounce: 0.15)`. The overshoot would be about 0.6 pt and none is visible.

  | t (ms) | 17 | 33 | 50 | 83 | 100 | 150 | 167 | 183 | 200 | 217 | 233 | 250 | 267 | 283 | 300 | 333 | 367 | 400 |
  |---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
  | progress | .015 | .113 | .207 | .348 | .445 | .615 | .688 | .777 | .823 | .860 | .890 | .917 | .937 | .950 | .963 | .980 | .990 | .997 |

- **Content:** the pages slide **horizontally**, like a pager. The old page leaves to the left and the new one enters from the right (for tabs to the right; mirrored for tabs to the left). Tracked by the horizontal offset of the incoming Tasks page (shift: 212 → 0 pt):

  | t (ms from the indicator start) | 67 | 83 | 100 | 133 | 150 | 167 | 183 | 200 | 233 | 267 | 300 | 350 | 417 |
  |---|---|---|---|---|---|---|---|---|---|---|---|---|---|
  | progress (1 − shift/402) | .47 | .55 | .67 | .73 | .79 | .83 | .87 | .90 | .94 | .968 | .983 | .995 | 1 |

  Fit: `.spring(duration: 0.41, bounce: 0.05)`. The page starts moving at the tap, about 30–50 ms before the indicator, so its curve looks front-loaded. **Token for the pages: `motion.panel`** (`.spring(duration: 0.42, bounce: 0.1)`). On make → chat the content slides past the Tasks page in the same ≈ 400 ms.
- **At the same time:**
  - **Glyphs:** the old tab's glyph changes filled → outline and the new one outline → filled, a crossfade over ≈ 100 ms.
  - **Badge:** the tasks dot fades out when Tasks becomes selected (≈ 150 ms).
  - **Top bar centre:** the logo fades and shrinks into an empty glass circle, which fades, while "Tasks" fades in. The reverse at 123.25 s shows the empty glass circle appearing first, then the logo fading in inside it, ≈ 200 ms in all.
  - **Composer:** it morphs into the tab's accessory (chat composer → "Add a task…") with the page.

### 6.4 Long press → context menu

- **Trigger:** touch held on a channel row.
- **Touch down (153.72 s):** the selection highlight disappears in one frame.
- **Hold, ≈ 500 ms:** the row scales up slowly, ≈ +4 % (title width 65 → 68 px at 1×).
- **Menu appears (154.217 s):**
  - The row snaps back to 1.0 and is drawn on the preview platter: `bg` (#0E0E0E), `radiusCard` (20), x 16–344, y 206–262. Everything else takes `dimMenu` (black 0.50) in ≈ 50 ms (2 frames).
  - The menu appears below the row, left-aligned with it, 17 pt below the platter. Its first visible frame is already 91 % of its final height. It then overshoots to 102 % and settles.

  | t (ms) | 0 | 33 | 50 | 83 | 100 | 133 | 183 | 250 |
  |---|---|---|---|---|---|---|---|---|
  | menu height / final (269 pt) | .914 | .963 | .993 | 1.015 | 1.022 | 1.015 | 1.004 | 1.0 |

  - **Duration:** ≈ **250 ms** from appearing to settled.
  - **Curve:** a bouncy spring, estimated `.spring(duration: 0.3, bounce: 0.25)`: the start scale cannot be measured because the menu is already 91 % tall on its first frame. **Chosen: system.** This is the system context-menu presentation, and `.contextMenu` reproduces it. No token.

### 6.5 Context menu dismiss (on a tap on "Instructions")

- **Trigger:** tap on a menu item (156.32 s).
- **Menu:** shrinks toward the row and fades within **≈ 33 ms** (2 frames: at 156.337 s it is 205 pt tall and 226 pt wide; at 156.353 s it is gone).
- **Dim:** fades out over **≈ 150 ms** (bg 10 → 13; Everything text 126 → 238 by 156.47 s).
- **Highlight:** the selection highlight on the row fades back in over the same ≈ 150 ms (lum 36 → 48).
- **Then:** the Instructions sheet starts rising ≈ 180 ms after the tap.
- **Chosen:** system (`.contextMenu`). No token.

### 6.6 Tab bar collapse on scroll (Tasks)

- **Trigger:** scrolling the Tasks list down (102.62 s). It is not driven by the finger: once triggered, it plays through.
- **Tracked:** the accessory's mic button centre, y 741.5 → 814 pt (72.5 pt).
- **Duration:** ≈ **320 ms**.
- **Curve:** two stages, so no single curve fits well. Best fit `.spring(duration: 0.5, bounce: 0.25)` (rms 0.033); linear over 220 ms fits as badly. The motion shows no overshoot. **Chosen: system**, the iOS 26 `TabView` with `.tabBarMinimizeBehavior(.onScrollDown)` and a `tabViewBottomAccessory`. Not a token curve.
- **At the same time:**
  - **Bar:** the unselected glyphs (chat, make) fade out in ≈ 70 ms, and the bar shrinks to the `sizeComposer` (52) circle at x 16–68 around the selected glyph.
  - **Laptop button:** fades out (mean brightness 38 → 27, then the area becomes the accessory).
  - **Field:** the accessory field slides down and widens into the freed row, to x 76–386.
- **Expand:** scrolling up (≈ 104.97–105.20 s, ≈ 250 ms) plays the reverse.

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 183 | 200 | 217 | 233 | 250 | 267 | 300 | 317 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0 | .034 | .103 | .200 | .324 | .366 | .462 | .510 | .545 | .614 | .752 | .862 | .903 | .931 | .945 | .972 | .979 | .993 | 1 |

### 6.7 Sheet present and dismiss (Customize, a partial sheet)

**Present** (trigger: "Customize #dednets" in the context menu; 146.317 s):

- **Tracked:** the sheet's title text, which moves from below the screen to y 348 (the sheet's top settles at 316).
- **Duration:** ≈ **400 ms** to 99 %.
- **Curve:** fit `.spring(duration: 0.34, bounce: 0)` (rms 0.004), critically damped, with no overshoot. **Token: `motion.sheet`** (the system `.sheet`; by hand `.spring(duration: 0.34, bounce: 0)`).
- **Background:** scales 1 → `backdropScale` (0.905–0.906 behind Customize) and moves down (its top 0 → 53 pt) on the same curve, fit `.spring(duration: 0.35, bounce: 0)`, rms 0.009. It dims (`dimSheet`) and its corners round to `radiusDisplay` at the same time. The system sheet does all of this.

| t (ms) | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 183 | 200 | 233 | 267 | 300 | 333 | 400 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| sheet progress | .235 | .353 | .457 | .557 | .642 | .711 | .769 | .817 | .855 | .885 | .910 | .944 | .968 | .980 | .989 | .996 |
| background progress | .15 | .26 | .38 | .47 | .57 | .66 | .74 | .77 | .81 | .85 | .91 | .94 | .94 | .96 | .98 | 1 |

**Dismiss** (trigger: drag down, 149.55 s):

- **During the drag:** the sheet follows the finger (title 347 → 429 pt over ≈ 380 ms). The background **stays scaled** until release.
- **On release (149.93 s):** the sheet flings off the bottom at roughly 30 pt per frame (the recording froze for 5 frames at 150.12–150.20 s, so the fling cannot be timed exactly).
- **Background:** grows back to full size in **≈ 200 ms** (its top 53 → 0 pt). Fit `.spring(duration: 0.33, bounce: 0.2)` (rms 0.008), but the freeze makes the start uncertain. **Token: `motion.sheet`**, the same as presenting.

| t (ms after the freeze) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 183 | 200 | 217 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| background progress | 0 | .11 | .23 | .36 | .50 | .61 | .71 | .80 | .86 | .91 | .94 | .975 | .994 | 1 |

**A sheet with a focused field (Instructions, 156.5 s):** it rises like the Customize sheet (≈ 230 ms to near the top), on `motion.sheet`. When the keyboard comes up it grows to full height, and the scaled background is covered at 156.73 s.

### 6.8 Zoom transition: the access page from the logo; the Sessions cover

**The access page zooms; nothing else in the shell does.**

- **Trigger:** tap on the logo (21.917 s); ‹ to dismiss (24.833 s).
- **Look:** the page grows out of the logo button as a rounded rectangle and fills the screen. The logo's disc becomes the page's big logo (`sizeBigLogo`). The app behind does not scale and is covered.
- **Tracked:** the orange disc's centre and size.
  - **Present:** the disc grows 19 → 30 pt (×1.58) in ≈ **200 ms**. Its centre first rises 97.5 → 74.5 and then drops to 123: the page is pinned to its top, and that top grows from the button upward before settling. The position settles at ≈ **430 ms** (22.35 s).

    | t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 150 | 183 | 217 | 250 | 283 | 317 | 350 | 400 | 433 |
    |---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
    | disc cy (pt) | 97.5 | 95.5 | 90 | 84.5 | 79.5 | 76 | 74.5 | 74.5 | 79 | 86.5 | 95 | 103.5 | 110 | 115 | 118.5 | 121.5 | 123 |
    | disc Ø (pt) | 19 | 20 | 21 | 22 | 22 | 24 | 26 | 26 | 27 | 29 | 30 | 30 | 30 | 30 | 30 | 30 | 30 |

  - **Dismiss:** the reverse. The disc drops 121 → 144, shrinks to 19 pt and rises back to the button; it reaches 97.5 at ≈ 400 ms, overshoots 1.5 pt upward (96.0) and settles by ≈ 600 ms (25.43 s). The shrinking page passes through a small dark card next to the logo (25.0–25.1 s).
- **Curve:** **Token: `motion.zoom`**, the system zoom navigation transition (iOS 18+: `.navigationTransition(.zoom(sourceID:in:))` with `.matchedTransitionSource`); by hand `.spring(duration: 0.4, bounce: 0.05)`. The overall ≈ 430 ms present and ≈ 420 ms dismiss with a small overshoot are consistent with its spring.
- **Note on "the small menu by the logo (24–28 s)"** in duet-ui.md: frame by frame there is no menu in 24–28 s. What is seen at ≈ 25.0 s is this zoom dismissal, the access page shrinking into the logo. After that the keyboard rises at 27.35 s.

**The Sessions cover does not zoom.** An earlier reading of frame-difference
activity took it for a zoom out of the laptop button. The frame strips at
124.3–124.9 s and 128.7–129.2 s show no zoom either way:

- **Present:** tap on the laptop button. The cover slides up from the bottom edge at full width and covers the screen. The page behind is not scaled; `scrimCover` (black 0.24) fades in over it. **Token: `motion.cover`** (`.spring(duration: 0.5, bounce: 0.15)`).
- **Dismiss:** tap on ×. The cover slides back down off the bottom edge on the same spring, and the scrim fades out.

### 6.9 Keyboard and chrome

- **Trigger:** tap in the composer (27.36 s).
- **Tracked:** the composer's send button top, y 725 → 495 pt (230 pt).
- **Duration:** ≈ **350 ms**.
- **Curve:** the system keyboard curve; fit `.spring(duration: 0.26, bounce: 0)` (rms 0.004). **Token: `motion.keyboard`**. Use the keyboard notification's own duration and curve, or a keyboard-safe-area layout, which follows it automatically.

  | t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 183 | 200 | 233 | 250 | 300 | 350 |
  |---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
  | progress | 0 | .035 | .148 | .30 | .435 | .557 | .661 | .743 | .813 | .861 | .896 | .926 | .943 | .970 | .974 | .987 | 1 |

- **What the chrome does:**
  - **Top bar:** stays put, and `scrimTop` stays.
  - **Tab bar:** does not animate and does not leave the layout. The keyboard slides up over it, so it is still visible under the rising keyboard at 27.40 s, and once the keyboard is up it is hidden.
  - **Composer:** rides on the keyboard (composer.md).
  - **Chat content:** scrolls with the composer, so the last message stays just above it.
  - **Floating card:** the "needs you" card tucks into its edge strip (chat.md).
  - **Sheets:** grow to full height (§6.7).

---

## 7. Mapping to Switchboard

### Backend

- **Sidebar rows:** `Channel`, from `api.channels()`, excluding archived channels. "Everything" is the main channel (`channel == nil` in AppShell).
- **Row subtitles:** the channel's instructions, else its topic, else its summary, else its folder (the `SidebarStore.subtitle` order).
- **Archive and Delete:** `api.channelOp(id, "archive" | "delete")`.
- **Apps dot:** no backend yet. It could later mean a new connector or access request.
- **Tasks dot:** tasks needing attention (tasks.md).
- **Laptop button:** sessions, via `SessionsSheet`, presented as a full-screen cover.
- **Voice row:** shown while a voice conversation is live (composer.md owns that state).

### Branding

- "Claude Duet" in the sidebar header becomes **Switchboard**, and the logo is our orange disc with a white wave.
- The access page title becomes "What Switchboard has access to".
- "Claude needs you" becomes **Needs you** (the floating card, chat.md).
- "Ask Siri" is a system context-menu item, not branding. Keep it only if the system adds it.

### Files

| Part | File |
|---|---|
| Shell, sidebar push, sheets, full-screen page and grabber | `ios/Sources/AppShell.swift` |
| `TopBar`, `TabBar`, `Glass`, `Pressable`, `SwitchboardLogo` | `ios/Sources/Chrome.swift` |
| `SidebarView`, the context menu, Instructions and Customize sheets, `AccessSheet` | `ios/Sources/Sidebar.swift` |

### Where the current code differs from the video

Priorities: **[P1]** wrong structure, transition family, navigation, missing
component or feature, or wrong material; **[P2]** a visible measurement
mismatch (size ≥ 1 pt, colour ≥ 10 levels, wrong type weight, wrong spring);
**[P3]** polish (< 1 pt, small tint, estimated values).

**`ios/Sources/AppShell.swift`**

1. **[P1] Sidebar push:** code slides the app `width × 0.7` (≈ 281 pt) with no scale; design slides it to x = 334 and scales it to 0.955 about its centre, the scale finishing first, §3.3, §6.1.
2. **[P1] Access page transition:** code presents it with `.fullScreenCover` (slides up); design zooms it out of the logo and back into it (`motion.zoom`), §6.8.
3. **[P1] Tab switch:** code swaps the tab's view with no transition; design slides the pages horizontally (`motion.panel`) while the indicator slides (`motion.tab`), §6.3.
4. **[P1] Tab bar and keyboard:** code removes the `TabBar` from the VStack when the keyboard shows, so the layout jumps; design leaves it in place and lets the keyboard cover it (`motion.keyboard`), §6.9.
5. **[P2] Sessions cover:** code uses a plain `.fullScreenCover` (system slide, no scrim); design is a full-width cover on `motion.cover` (`.spring(duration: 0.5, bounce: 0.15)`) over `scrimCover` (black 0.24), no background scale, sliding down on ×, §3.5, §6.8.
6. **[P2] App card corners:** code uses radius 32; design uses `radiusDisplay` (62, ≈ 57 after the 0.955 scale), continuous, §3.3.
7. **[P2] Sidebar dim:** code puts `black.opacity(0.35)` on the app and `SidebarView` adds its own 0.35 dim over the same region, so two stack; design has one `dimSidebar` (#080808 at 0.60), §3.4.
8. **[P2] Sidebar springs:** code uses `.smooth(duration: 0.35)` to open and `.smooth(duration: 0.3)` to close; design uses `motion.panel` (`.spring(duration: 0.42, bounce: 0.1)`) both ways, §6.1, §6.2.
9. **[P2] Sidebar parallax:** code inserts the panel with no motion of its own; design slides it in from ≈ −75 pt on `motion.panel`, §6.1.
10. **[P2] Session page grabber:** code draws a white 35 % capsule at y 6; design uses `sizeGrabberPage` (36 × 5, `textTertiary`, y 66), §3.5.

**`ios/Sources/Chrome.swift`**

11. **[P1] Glass material:** code's `Glass` is an opaque fill (#232221, #141414) with a stroke and a black 0.35 shadow; design uses Liquid Glass (`glassFill`, `.glassEffect(.regular.interactive())`) with no custom shadow on every top-bar button, pill, tab bar, laptop button and offers button, §3.1, §3.2.
12. **[P1] Top scrim:** code has none, so content shows under the buttons; design has `scrimTop` (#120F10 to y ≈ 111, then a ≈ 40 pt fade, no blur), §3.4.
13. **[P1] Back button in a channel:** code always shows ≡; design shows ‹ back when the channel was opened from a channel tag, §2.2, §4.
14. **[P1] Tab bar collapse:** code does not have it; design collapses the bar on scroll down in Tasks to a `sizeComposer` (52) circle at x 16–68 with the accessory at x 76–386, and expands it on scroll up (system `.tabBarMinimizeBehavior(.onScrollDown)` with `tabViewBottomAccessory`), §3.2, §6.6.
15. **[P1] Voice row:** code has none; design shows it on every screen except the main chat (channel chats, Tasks, full-screen pages and the Sessions cover), moves the top bar down `voiceRowShift` (60) and grows the top inset and `scrimTop` by 60, on `motion.panel`, §3.6.
16. **[P2] Pressed buttons:** `Pressable` shrinks to 0.94 and fades to 0.85, the wrong direction; design grows ≈ 1.13–1.2× and lightens to `buttonFillPressed` (`motion.press`, the native interactive glass), §3.1, §4.
17. **[P2] Tab indicator:** code pads it 4 on every side (52 tall) and animates it with `.spring(duration: 0.35, bounce: 0.15)`; design is `tabSelected` 98 × 48, inset 4 / 6, on `motion.tab` (system; by hand 0.5 / 0.15), §3.2, §6.3.
18. **[P2] Channel pill icon:** code uses `accent` at 12 % with an accent glyph; design uses the channel's own colour (`channelTint` at 12 %, glyph in the channel colour), §3.1.
19. **[P2] Channel pill name:** code uses 17 pt semibold; design uses `bodyEmphasis` (16 medium), §3.1.
20. **[P2] Tab titles:** code uses 17 pt semibold; design uses `pageTitle` (18 semibold), §3.1.
21. **[P2] Tab glyphs:** code always uses a filled chat bubble; design uses filled for the selected tab (`iconPrimary`) and outline for unselected tabs (`iconSecondary`), §3.2.
22. **[P2] Tasks badge:** code always shows the dot, in #C85238; design uses `accentDot` (#B05035) and fades it out while Tasks is selected, §3.2.
23. **[P2] Apps dot:** code uses `accent` (#D46A4D); design uses `accentDot` (#B05035), §3.1.
24. **[P2] Bottom background:** code fills the area under the tab bar with black on every tab; design does it only on Chat (`bg` → `bgBottom` from y 690 to 721); Tasks and Make stay `bg`, §3.4.

**`ios/Sources/Sidebar.swift`**

25. **[P2] Header title:** code uses 23 pt medium; design uses `title` (20 semibold), §3.3.
26. **[P2] Row subtitles:** code uses 12 pt; design uses `caption2` (11), §3.3.
27. **[P2] Row entrance:** code fades each row with `easeOut(0.22)`, a 40 ms stagger and a 10 pt slide per row; design uses a ≈ 130 ms fade, a ≈ 33 ms stagger and no per-row slide (the whole panel slides instead), §6.1.
28. **[P3] Row titles:** code uses 18.5 pt medium; design uses `rowTitleLarge` (18 medium), §3.3.
29. **[P3] Header divider:** code uses `white.opacity(0.12)`; design uses `separatorStrong` (#353535, white ≈ 0.15), §3.3.
30. **[P3] Subtitle colour:** code uses #C1C1BA (a max-sampled reading); design uses `textSecondary` (#BAB7AF), §3.3.

**Matches:** the sidebar highlight (`rowPressed`, `radiusCard`, 52 tall), the
56 pt row pitch, the 335 pt panel, the context-menu preview shape
(`radiusCard`), the tab bar and laptop button frames (`sizeTabBar`,
`sizeLaptopButton`, `gapTabBarCircle`), the selected tab fill (#282827 ≈
`tabSelected`).

---

## 8. Open questions

- **Sidebar by gesture:** does an edge swipe from the left open the sidebar interactively? The video always taps ≡.
- **Sidebar close by tapping the dim:** what does tapping the dimmed app card do, and does swiping it left close the sidebar? Not shown.
- **Account disc "L":** what its menu or page contains. It is never tapped.
- **Chat tab:** does the tab bar collapse on scroll in Chat? Collapse is only seen in Tasks; Chat's composer is not a tab accessory. It never collapses in the video's Chat.
- **Channel pill truncation:** what happens to a very long channel name. Estimated: tail truncation within the space between the two side buttons.
- **Channel pill tap:** does tapping it open Customize or a channel page? It is never tapped.
- **Context menu edge cases:** its position when the row is near the bottom (it should open upward); dismiss by tapping outside.
- **Voice row motion:** the screens that show the row are decided (§3.6), and only Tasks is seen. How the row enters and leaves is not shown; `motion.panel` is the chosen token, to be checked on a device.
- **Landscape and iPad:** not shown.
