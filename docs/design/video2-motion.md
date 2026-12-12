# Second recording: navigation and motion

Source: `inbox/ScreenRecording_12-12-2026 04-30-56_1.MP4` (78 s, 1206 × 2622,
60 fps, a 3× iPhone: **px ÷ 3 = pt**). This doc covers what is **new or
different** about navigation and motion in this second recording. It does not
repeat `navigation.md`, `chat.md`, `sessions.md` or `motion.md`; it points at
them. The session transcript's components (tool rows, helper cards, "Show
more", Markdown) belong to `session-native.md`. Only their motion is here.

Branding: "Claude needs you" is **Needs you**; "Answer Claude" is **Answer**;
"Message Claude Code" is **Message <agent>**; "Sent to Claude" is **Sent to
<agent>**; "Claude in Duet #switchboard" is **Switchboard #switchboard**;
"Claude's access" is **<agent>'s access**.

How it was measured. Times are presentation timestamps (`ffmpeg -ss T -t D
-vf fps=60`). The 1 fps stills `tNNN.jpg` show second NNN − 1. Each curve was
fitted by least squares against SwiftUI's `spring(duration:bounce:)` step
response (free start time). "rms" is the fit error in progress units.
**The recording stalls in places:** pairs of identical frames (41.8–42.4 s,
53.9–54.8 s, 35.98–36.0 s, 17.0 s) and one long freeze (59.0–59.83 s). Those
frames were left out of the fits. Scratch frames and scripts are in
`/private/tmp/claude-501/-Users-luiz-projects/caeadea1-437c-5c52-8b59-e9de5c9416c9/scratchpad/design/v2-motion/`.

**Tokens.** Every animation below names its motion token from
`foundations.md` §6 / `motion.md`; colours and sizes name their
`foundations.md` §3 token in backticks next to the measured value. The
measurements and fits are kept as read; where a token's value differs from a
fit, the fit stays and the token is what the code uses.

| Animation (§) | Token | Token value |
|---|---|---|
| Message Details present / dismiss (6.1), detail sheets at medium, detents, dismiss (6.5–6.7), machine Details (6.11) | `motion.sheet` | system sheet ≈ `.spring(0.34, 0)` |
| Session page slides up, no source card (6.2, 6.3) | `motion.slideUp` | `.spring(0.39, 0.06)`, scrim ≈ 0.33, no scale |
| Header subtitle cross-fade (6.4) | `motion.fade` | `.easeOut(0.18)` (+ the 2–3 pt drift) |
| Running panel morph open / close (6.8), panel → helper Details and back (6.10) | `motion.panelMorph` | open `.spring(0.43, 0.34)`, close `.spring(0.45, 0)` |
| Live row insert in the panel (6.9), helper-row expand/collapse (6.12) | `motion.list` | `.spring(0.33, 0.1)`, rows fade in place |
| Panel pulled and released (6.9) | `motion.panel` | `.spring(0.42, 0.1)` |
| "Now" line in progress (6.12) | `motion.shimmer` | linear sweep ≈ 150 pt/s, 2.2 s |
| Composer ■ ↔ mic (6.13) | `motion.morph` | `.spring(0.2, 0)` |
| Session page interactive dismiss (6.14), card → page (6.16) | `motion.zoom` | system zoom; video 1's 0.38/0.06 kept over video 2's 0.43/0.16 |
| Strip → card (6.15), the tuck at the end of 6.14 | `motion.float` | `.spring(0.4, 0.2)`; video 1's ≈ 250 ms kept over video 2's ≈ 480 ms |
| Card shuffle ‹ › (6.17) | `motion.shuffle` | out `.spring(0.35, 0.27)`, in `.spring(0.45, 0.18)`; the mirrored › fit 0.42/0.23 is the same token |
| Face, chip, badge and content swaps (6.8, 6.10, 6.14–6.17) | `motion.fade` | `.easeOut(0.18)` |
| × / strip / ‹ › presses (6.10, 6.15, 6.17) | `motion.press` | native interactive glass |
| Machine Details tabs (6.11, not filmed) | `motion.tab` | system |

---

## 1. Purpose: a timeline of the 78 s

| s | Screen | What happens | § |
|---|---|---|---|
| 0–1.6 | Channel chat **#switchboard** (≡, channel pill, apps + account), strip tucked at the right edge (y ≈ 122) | idle; the composer is the idle "Message" bar | — |
| 1.62 | → **message Details sheet** | tap a "◁ Sent to <agent> · Switchboard server founda… ›" row. A **large floating sheet** rises; the chat recedes | 6.1 |
| 2.0–5.8 | Details sheet: × · "Details" · title · the message (quoted) · "mymac · Sent 4:28" · "Context shared with <agent> · 2 messages ⌄" · **Open session** · **Ask before messaging** | 3.05: a small touch on the sheet nudges it ≈ 4 pt and back | 6.1 |
| 5.82 | → **session page** | tap "Open session": the sheet goes down (5.83–6.2), **then** the session page slides up from the bottom (6.43–6.85) | 6.2, 6.3 |
| 6.85–7.12 | session page, empty: header "Switchboard server foundation / mymac", a spinner | loading | 6.3 |
| 7.12 | — | transcript and the subtitle "mymac · Working" appear in one frame; the composer shows mic and ■ | 6.4 |
| 7.70 | — | the subtitle cross-fades "mymac · Working" → "1 running ⌄" | 6.4 |
| 8.4–13.4 | session page | flick-scrolls of the transcript (system deceleration) | — |
| 14.05 | — | an expanded helper-message row collapses in **one frame** (no animation) | 6.12 |
| 15.17 | → **Bash detail sheet**, medium detent | tap the "›_ Ran git merge …" row | 6.5 |
| 17.2–17.6 | Bash, **large** | drag the sheet up; it goes edge-to-edge | 6.6 |
| 17.95–19.1 | Bash, dragged down past medium | released, it **snaps back to medium** | 6.6 |
| 19.27 | Bash dismissed | flick down | 6.7 |
| 21.25 | → **ReadNotifications sheet**, medium | tap "🔧 Used ReadNotifications ›" | 6.5 |
| 22.05 | large | drag up and release: **overshoots ≈ 9 pt** past large | 6.6 |
| 23.0–24.8 | large | scroll inside the output | — |
| 24.97 | dismissed | tap × | 6.7 |
| 25.7–31.7 | session page | scrolling; the subtitle reads "2 running ⌄" | — |
| 32.55 | → **running panel** | tap "2 running ⌄": a panel **morphs out of the subtitle** and covers the header | 6.8 |
| ≈ 34.55, 35.97 | panel | rows insert live: "Reconcile design docs · Running", then "Build New channel sheet · Running" | 6.9 |
| 38.0 | → **helper Details** (inside the panel) | tap "Build New channel sheet · Running ›": the panel grows to full height and its content swaps to "‹ Details ×" | 6.10 |
| 38.3–49.2 | helper Details | live updates (Steps 47 → 49, "Running · 5 min"), "Show more", a scroll to the top with a rubber-band overscroll (48.4–49.2) | 6.12 |
| 51.57 | → panel | tap ×: the panel shrinks back to the list | 6.10 |
| 53.97 | → **machine Details sheet** | tap "🖥 mymac · Working": × · Details · ⟳ Edit · "mymac • On" · tabs "Work here · 1" / "<agent>'s access" · "Working" list | 6.11 |
| 57.95 | → panel | × | 6.11 |
| ≈ 58 | — | the composer loses ■ (the main agent went idle; it happened under the sheet, not measurable) | 6.13 |
| 59.83 | panel, stretched | a drag on the panel (the recording froze 59.0–59.83): it is pulled ≈ 140 pt longer and its header becomes "× Background tasks"; released, it snaps back | 6.9 |
| 60.9 | → session page | tap "2 running ⌃": the panel collapses into the subtitle; ‹ and … return | 6.8 |
| 63.27–65.0 | → channel chat | **swipe down**: the page shrinks (clamps ≈ 0.70), is held, and on release **flies into the strip** at the right edge | 6.14 |
| 66.05 | chat | tap the strip: the card comes out, showing a **dark "Working" card** with ‹ › and a red "1" badge | 6.15 |
| 67.33 | → session page | tap the card: **zoom** into the page | 6.16 |
| 68.47–70.1 | → chat | swipe down again, release at 69.82: into the strip | 6.14 |
| 71.28 | chat | tap the strip: the card comes out | 6.15 |
| 72.67, 73.82, 74.8 | chat | tap ‹ / ›: the cards **shuffle** between the dark "Working" card and the orange "Needs you" card (DedNets-mono…) | 6.17 |
| 75.3–78 | chat | the orange "Needs you" card, pulsing | chat.md 6.1 |

Not in this recording: the keyboard, the composer while typing, the sidebar,
the tab bar switching, the sessions sheet from the laptop button, tab switching
inside the machine Details sheet, and the scroll-to-latest ↓ appearing (it is
on screen throughout the session page, bottom right, above the composer).

---

## 2. Anatomy (only what is new)

```
 session page, panel open (33 s)          helper Details in the panel (39 s)
 ┌──────────────────────────────┐         ┌──────────────────────────────┐
 │ status bar                   │         │ status bar                   │
 │            ▬▬ (page grabber) │         │ (‹)        Details       (×) │ y ≈ 80
 │╭────────────────────────────╮│ y ≈ 97* │╭────────────────────────────╮│
 ││ Switchboard server founda… ││ title   ││ ◌ Build New channel sheet  ││
 ││      2 running ⌃           ││         ││   Running · 5 min          ││
 ││   🖥• mymac · Working  ◄──┼┼ tap →   ││ Now   (three live lines)   ││
 ││ ╭ 1 helper  Running 5m13s ╮││ 6.11    ││ Steps 47  ☰ Ran 42 cmds… › ││
 ││ 1 running                  ││         ││ Prompt  (Markdown, Show…)  ││
 ││ ◌ Build New channel… › ◄───┼┼ tap →   ││                            ││
 ││ ╭ 1 helper  Running 17s   ╮││ 6.10    ││                            ││
 ││ 1 running                  ││         ││                            ││
 ││ ◌ Reconcile design docs  › ││         ││                            ││
 ││            ▬▬  (grabber)   ││ y ≈ 401 ││            ▬▬              ││ y ≈ 826
 │╰────────────────────────────╯│         │╰────────────────────────────╯│
 │ transcript, dimmed slightly  │         │ (the page is covered)        │
 │ (+ Message <agent>   🎙 ■)   │         └──────────────────────────────┘
 └──────────────────────────────┘
```

- **Running panel** (`panel`). A dark panel (fill #0E0E0E = `bg`, 1 px rim
  `panelRim` #282828 and shadow; cards #1D1D1D, read as `panelHelpers`
  #1C1C1C → #212121) that grows out of the header's subtitle and covers the
  header. It holds the header's own title, "N running ⌃" and the machine line,
  then one group per helper, then a **grabber at its bottom edge** (35 × 5 pt,
  `sizeGrabberPage`). It is ≈ 382 pt wide (x ≈ 10–392) with its top at y ≈ 97.
  *Token note:* that reading was a **mid-morph frame**; re-measured at rest
  (36.8 s) the panel is **x 8–394 (`marginSheet`), top ≈ 82**, bottom corners
  `radiusSheetTop` (foundations.md `panel`, §9). (* in the diagram: same.)
  Height follows the content: 400.7 pt (grabber centre) with two groups of one
  row, +40.3 pt per added row.
- **Floating card, "working" variant (66–78 s).** New. A dark card the same
  size as the "Needs you" card (144 × 216 pt at x 244–388, top ≈ 119;
  re-measured at 67.0 s: x 242–386, top 122, i.e. `marginScreen` and the
  channel anchor of `chat.md` §3.12; `radiusFloating`): no orange header; the
  live preview (`bg`) fills the card from the top; 1 px rim ≈ `chipStroke`; a
  white × at the top left; ‹ and › discs over the middle; the chip "<>
  Switchboard s… / Working" at the bottom; a **red "1" badge** on the
  top-right corner (the number of sessions that need you, shown while a
  non-waiting session is in front). *Token note:* the badge reads **#B05035 =
  `accentDot`** (12 frames, 71.6–72.6 s, no pulse), not `destructive`; it is
  a 20 pt disc with a `caption` semibold "1". Full spec in `chat.md` §3.12a.
  The orange "Needs you" card is the one in `chat.md` §3.12.
- **Large floating sheet (Details, 2 s).** The same floating sheet as in
  `navigation.md` §3.5, at its large detent: x 8–394 (`marginSheet`), top
  **97.3 pt**, bottom 866, top corners ≈ 37 (`radiusSheetTop`), bottom ≈ 55–58
  (`radiusSheetBottom`), fill #151515 (`sheet`), grabber 103–107 pt
  (`sizeGrabber`). Backdrop #080808 (`backdrop` + `dimSheet`) with the app
  card scaled behind it (`backdropScale`). "Open session" is `sizeOpenButton`.
- **Detail sheets (Bash, ReadNotifications).** Medium detent first: top ≈ 416
  pt (grabber centre 422), 8 pt insets (`marginSheet`), fill #151515
  (`sheet`). At large they go
  **edge-to-edge**, with no insets and no visible grabber; the content's title
  sits at 93.7 pt.

---

## 3. Layout and measurements (motion-relevant)

| Thing | Value |
|---|---|
| Session page grabber (sheet-presented) | centre y **68.7 pt**, the same as the first video's 66–71 (`sizeGrabberPage`) |
| Session page ‹ top at rest | 87.7 pt |
| Backdrop when a detail sheet is at medium | `backdropScale`, `dimSheet`: the page scales to **≈ 0.924** (left edge 15.3 pt, top ≈ 53 pt); its grabber moves 68.7 → 117.3 pt; dimmed #0E → #0A; around it #020202 |
| Backdrop when the session page rises from the bottom | **not scaled**, dimmed: chat text 183 → 123 (a black scrim ≈ 0.33): `motion.slideUp`'s scrim |
| Backdrop when the session page zooms from the card | not scaled; dims slightly |
| Running panel, closed → open | grabber from the subtitle (≈ 110 pt) to 400.7 pt (`panel`, `motion.panelMorph`) |
| Running panel, open → helper Details | grabber 479.7 → **826 pt** |
| Interactive dismiss scale clamp | **≈ 0.70** (widths 0.91, 0.92, 0.91, 0.85, 0.88, 0.83, 0.75, 0.72, 0.70, 0.74, 0.72, 0.70, 0.70 at 0.1 s steps): the same as the first video |
| Card stack (shuffle) | the card behind is at **scale ≈ 0.94**, ≈ 10 pt lower; it tilts ≈ 1.5° while moving (`motion.shuffle`) |

---

## 4. States and variants

| Component | State | Look |
|---|---|---|
| Session page subtitle | loading | "🖥• mymac" (the machine, the green "on" dot) |
| | main agent working, no helpers | "🖥• mymac · Working" |
| | helpers running | "**N running ⌄**", the machine line moves into the panel |
| | panel open | "N running ⌃" plus "🖥• mymac · Working" on a third line |
| Page header | panel open | ‹ and … hidden (the panel covers them) |
| Composer (session page) | agent working | "+ Message <agent>  🎙  ■" |
| | agent idle | "+ Message <agent>  🎙" (no ■) |
| Floating card | a session needs you | orange "Needs you" card (`chat.md`) |
| | none needs you in front | dark "Working" card + red count badge |
| | tucked | the strip "‹ 1" (also over the session page, at the right edge) |
| Detail sheet | medium / large | floating with 8 pt insets / edge-to-edge |
| Running panel | normal / pulled | list / "× Background tasks" header while stretched |

---

## 5. Interaction rules

| Gesture | Result | Measured |
|---|---|---|
| Tap a "Sent to <agent> · … ›" row | opens the **message Details** sheet, not the session | 1.62 s |
| Tap "Open session" in that sheet | **sequential**: the sheet dismisses (≈ 350 ms), **then** the page slides up. Tap → page moving: ≈ 610 ms | 5.82 → 6.43 s |
| Tap a tool row ("Ran …", "Used …") | its detail sheet at **medium** | 15.17, 21.25 s |
| Drag a detail sheet up | follows the finger 1:1 (≈ 60–80 px per frame); release → large, with velocity overshoot | 17.2, 22.05 s |
| Drag it down from large past medium, release slowly | **snaps to medium**, not dismissed (released 92 pt below medium) | 18.75 s |
| Flick it down from medium | dismisses (fast velocity wins) | 19.27 s |
| × on any sheet | dismiss | 24.97, 57.95 s |
| Tap "N running ⌄" | toggles the running panel | 32.55, 60.9 s |
| Tap a helper row in the panel | the panel becomes that helper's Details; × goes back to the list, ‹ is "back" too | 38.0, 51.57 s |
| Tap the machine line | the machine Details sheet | 53.97 s |
| Pull the panel down by its grabber | stretches (rubber band) and shows "× Background tasks"; let go short → snaps back. What a longer pull does is not shown (probably opens Background tasks) | 59.83 s |
| Swipe down anywhere on the session page | interactive dismiss; the page shrinks to ≈ 0.70 and follows the finger anywhere; on release it flies into the card's **current** place (the strip, if tucked) | 63.27, 68.47 s |
| Tap the strip | the card comes out | 66.05, 71.28 s |
| Tap the card | zoom into that session | 67.33 s |
| Tap ‹ / › on the card | shuffle to the previous / next session | 72.67, 73.82, 74.8 s |

Tap targets: the subtitle row "N running ⌄" is the full centred label (≈ 90 ×
20 pt visible; give it ≥ 44 pt tall). The panel grabber, the strip (26 pt
visible) and ‹ › discs (≈ 30 pt) need 44 pt hit areas. Drag-to-dismiss on the
detail sheets: system detents. On the session page, a release velocity downward
or a shrink below ≈ 0.85 dismisses (estimated: every release seen dismissed).

---

## 6. Motion

### 6.1 Large floating sheet: message Details (present)

**Token: `motion.sheet`** (present and dismiss).

- **Trigger:** tap a "Sent to" row (1.62 s).
- **Tracked:** the "Details" title's top, 2716 → 384 px (from below the screen to 128 pt).
- **Duration:** ≈ 366 ms to 99 %.
- **Curve:** **`.spring(duration: 0.35, bounce: 0.02)`** (rms 0.002). Ease-in-out
  fits 10× worse (rms 0.024). No overshoot.
- **With it:** the app behind scales and moves down at once (its top reaches
  ≈ 63 pt within 2 frames) and dims; the strip goes with the app.

| t (ms) | 50 | 66 | 83 | 100 | 116 | 133 | 150 | 166 | 183 | 200 | 233 | 266 | 300 | 350 | 400 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | .217 | .336 | .447 | .542 | .627 | .700 | .758 | .807 | .848 | .880 | .926 | .955 | .973 | .988 | .994 |

**Dismiss** (Open session, 5.83 s): the grabber 315 → off-screen,
**`.spring(duration: 0.35, bounce: 0)`** (rms 0.003): .033 @17, .117 @33, .223
@50, .332 @67, .440 @83, .536 @100, .690 @133, .801 @167, .872 @200, .935 @250,
.967 @300 ms.

Matches `motion.sheet` (`.spring(duration: 0.34, bounce: 0)`). **Confirms** the
first video.

### 6.2 "Open session": two presentations in a row

**Tokens: `motion.sheet`** (the dismiss), then **`motion.slideUp`** (the page).

Tap at 5.82 s → the Details sheet dismisses (5.83–6.20 s) → nothing moves for
≈ 230 ms → the session page starts rising at **6.43 s**. They are not
cross-faded or chained by a zoom. In SwiftUI: dismiss, wait for the sheet's
`onDismiss`, then present.

### 6.3 Session page slides up from the bottom (new)

**Token: `motion.slideUp`** (`.spring(duration: 0.39, bounce: 0.06)`, scrim ≈ 0.33, no scale): the session page's entrance when there is no source card.

- **Trigger:** "Open session" (no visible source on screen, so no zoom).
- **Tracked:** the page's ‹ button top, 2885 → 263 px.
- **Duration:** ≈ 400 ms to 99 %.
- **Curve:** **`.spring(duration: 0.39, bounce: 0.06)`** (rms 0.002). No
  visible overshoot.
- **With it:** the chat behind **dims** (scrim ≈ 0.33) and **does not scale**;
  the page is a full-height card with rounded top corners that end at y = 0;
  the grabber appears at 68.7 pt. Content: a spinner for ≈ 300 ms, then the
  transcript, the composer and "· Working" all appear in one frame (7.12 s).

| t (ms) | 85 | 102 | 118 | 135 | 152 | 168 | 185 | 202 | 218 | 252 | 285 | 318 | 352 | 402 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | .407 | .503 | .585 | .666 | .727 | .778 | .823 | .862 | .896 | .938 | .965 | .982 | .991 | .997 |

This is the same curve as the first video's zoom (`.spring(duration: 0.38,
bounce: 0.06)`). It looks like one `fullScreenCover` with
`.navigationTransition(.zoom(sourceID:in:))`: with no source on screen, iOS
falls back to sliding up. **Its dismiss zooms into the floating card** (6.14).

### 6.4 Header subtitle change (new)

**Token: `motion.fade`** for the cross-fade, with the 2–3 pt drift; the first "· Working" is no animation. The measured ≈ 330 ms / `.spring(0.3, 0)` is kept below; the token is shorter (180 ms). (The data swap is the live subtitle; see §7.3 item 5.)

- **"mymac" → "mymac · Working"** (7.12 s): **instant**, one frame. The
  centred group re-centres with no animation.
- **"mymac · Working" → "1 running ⌄"** (7.70 s): a cross-fade with a small
  upward drift. The old text moves up ≈ 2 pt and fades; the new one rises ≈ 3
  pt into place and fades in.
- **Duration:** ≈ 330 ms (old at 50 % at 100 ms).
- **Curve:** ease-out-like, close to `.spring(duration: 0.3, bounce: 0)`.

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 133 | 167 | 200 | 250 | 300 | 333 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| old opacity (green dot) | 1 | .96 | .90 | .79 | .70 | .62 | .53 | .38 | .27 | .16 | .07 | .03 | 0 |

In SwiftUI: `Text(subtitle).id(subtitle).transition(.push(from: .bottom).combined(with: .opacity))`
is too big a move. Use `.contentTransition(.opacity)` with a 3 pt offset, or
`.transition(.asymmetric(insertion: .offset(y: 3).combined(with: .opacity), removal: .offset(y: -2).combined(with: .opacity)))`,
in `withAnimation(.spring(duration: 0.3, bounce: 0))`. Do not animate the first
"· Working" suffix: it simply appears.

### 6.5 Detail sheet present at medium (Bash, ReadNotifications)

**Token: `motion.sheet`** (system detents).

- **Trigger:** tap a tool row (15.17 s, 21.25 s).
- **Tracked:** the sheet's grabber, 2640 → 1267 px (to 422 pt).
- **Curve:** **`.spring(duration: 0.33, bounce: 0)`** (rms 0.003) and
  `.spring(duration: 0.34, bounce: 0)` (rms 0.003). ≈ 330 ms to 98 %.
- **Backdrop:** the page scales to ≈ 0.924 and moves down (its grabber 206 →
  352 px), **`.spring(duration: 0.36, bounce: 0.02)`**, starting with the sheet.

| t (ms) | 42 | 58 | 75 | 92 | 108 | 125 | 142 | 158 | 175 | 192 | 225 | 258 | 292 | 342 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| sheet (Bash) | .189 | .305 | .418 | .519 | .613 | .682 | .745 | .796 | .839 | .873 | .923 | .952 | .971 | .987 |
| backdrop | .219 | .329 | .432 | .527 | .616 | .685 | .747 | .795 | .836 | .870 | .918 | .952 | .966 | .986 |

`motion.sheet`. **Confirms** the first video.

### 6.6 Detents: medium ↔ large by dragging

**Token: `motion.sheet`** (system detents; the overshoot is the release velocity). At large, detail sheets go edge to edge (applied to `navigation.md` §3.5).

- **Drag up** (17.2 s, 22.05 s): the sheet follows the finger 1:1 (constant
  ≈ 60–80 px per frame). On release it reaches large in ≈ 150 ms. Going large it
  loses its 8 pt insets and grabber and spans the screen; the backdrop is
  covered.
- **Release with velocity** (22.05 s, ReadNotifications): **overshoots ≈ 9 pt
  past large** (title 281 → 254 → 281 px) and settles by ≈ 450 ms. The release
  velocity was ≈ 1 600 pt/s. That is the system detent spring with the finger's
  velocity; no fixed curve fits it (best `.spring(duration: 0.26, bounce: 0.4)`,
  rms 0.042). This matches `motion.md`'s "≈ 9 pt overshoot on release".

  | t after release (ms) | 42 | 58 | 75 | 108 | 125 | 142 | 158 | 192 | 225 | 258 | 292 | 342 | 392 | 442 |
  |---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
  | progress | .32 | .57 | .81 | .98 | 1.09 | 1.13 | 1.15 | 1.14 | 1.11 | 1.07 | 1.05 | 1.03 | 1.01 | 1.01 |

- **Snap back to medium** (released 92 pt below medium, at 18.75 s): grabber
  1544 → 1268 px, **`.spring(duration: 0.36, bounce: 0.03)`** (rms 0.003).

  | t (ms) | 20 | 37 | 53 | 70 | 87 | 103 | 120 | 137 | 153 | 170 | 203 | 237 | 270 | 320 | 370 |
  |---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
  | progress | .04 | .13 | .24 | .36 | .46 | .55 | .63 | .71 | .76 | .81 | .88 | .93 | .96 | .98 | .99 |

### 6.7 Detail sheet dismiss

**Token: `motion.sheet`** (system; the flick's backdrop overshoot is release velocity).

- **Flick down** (19.27 s, Bash): the sheet leaves with the finger's velocity
  (≈ 100 ms, the recording froze 7 frames in it). The **backdrop springs back
  with a visible overshoot**: its grabber 352 → 206 px goes 8 px (2.7 pt) past
  rest at ≈ 180 ms and settles by ≈ 350 ms. That is the release velocity
  carried into the backdrop.

  | t (ms) | 32 | 48 | 65 | 82 | 98 | 115 | 132 | 148 | 182 | 215 | 248 | 298 | 348 |
  |---|---|---|---|---|---|---|---|---|---|---|---|---|---|
  | backdrop | .30 | .51 | .70 | .82 | .91 | .97 | 1.01 | 1.03 | 1.055 | 1.05 | 1.03 | 1.01 | 1.0 |

- **× from large** (24.97 s, ReadNotifications): the sheet goes down with
  **`.spring(duration: 0.37, bounce: 0)`** (rms 0.006), off-screen in ≈ 130 ms
  of visible travel; the backdrop returns with **`.spring(duration: 0.36,
  bounce: 0.01)`** (rms 0.003), no overshoot.

  | t (ms) | 52 | 68 | 85 | 102 | 118 | 135 | 152 | 185 | 218 | 252 | 302 | 352 | 402 |
  |---|---|---|---|---|---|---|---|---|---|---|---|---|---|
  | backdrop | .23 | .34 | .44 | .53 | .62 | .69 | .75 | .84 | .90 | .94 | .97 | .99 | .99 |

- **× on the machine Details** (57.95 s): backdrop `.spring(duration: 0.31,
  bounce: 0)` (rms 0.011).

So: × → no bounce; a flick → the velocity can push the backdrop past rest.
Both are what the system sheet does; do not hand-roll it.

### 6.8 Running panel: morph out of the subtitle (new)

**Token: `motion.panelMorph`** (open `.spring(0.43, 0.34)`, close `.spring(0.45, 0)`); content `motion.fade`; surface `panel` (rest frame x 8–394, top ≈ 82).

- **Trigger:** tap "2 running ⌄" (32.55 s).
- **Look:** a dark rounded panel **grows out of the subtitle** (frame 1: a
  ≈ 70 × 20 pt blob under the title), widening and lengthening at once until it
  spans x ≈ 10–392 (read mid-morph; at rest x 8–394, `marginSheet`). Its content fades in while it grows (unreadable until
  ≈ 100 ms, solid by ≈ 200 ms). The header's ‹ and … are covered; the title
  becomes the panel's own top line; "⌄" turns to "⌃"; the machine line appears
  under it. The transcript behind dims slightly (#0E → #0D) and does not move.
- **Tracked:** the panel's bottom grabber, 330 → 1202 px.
- **Duration:** reaches its height at ≈ 200 ms, **overshoots 6 % (≈ 18 pt)**,
  and settles by ≈ 520 ms.
- **Curve:** **`.spring(duration: 0.43, bounce: 0.34)`** (rms 0.003). Ease-in-out
  fits 9× worse. This is the bounciest motion seen in either recording.

| t (ms) | 102 | 118 | 135 | 152 | 168 | 185 | 202 | 218 | 235 | 252 | 268 | 285 | 318 | 352 | 385 | 418 | 452 | 502 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | .536 | .641 | .736 | .818 | .885 | .942 | .985 | 1.017 | 1.040 | 1.054 | 1.061 | 1.063 | 1.058 | 1.046 | 1.031 | 1.019 | 1.010 | 1.002 |

- **Width:** on the same spring, slightly ahead of the height (full width by
  ≈ 120 ms, estimated from the frames).
- **Close** (tap "2 running ⌃", 60.9 s): the reverse, **without the bounce**:
  the grabber 1438 → up, `.spring(duration: 0.48, bounce: 0.01)` (rms 0.002;
  tracked to 50 %, then the panel fades into the subtitle). ≈ 300 ms; ‹ and …
  fade back in at the end.

In SwiftUI this is a morphing glass container: the subtitle and the panel share
a `glassEffectID` in a `GlassEffectContainer` (iOS 26), or a
`matchedGeometryEffect` from the subtitle's capsule to the panel's
`RoundedRectangle`, animated with `.spring(duration: 0.43, bounce: 0.34)`
for opening and `.spring(duration: 0.45, bounce: 0)` for closing. The content
inside is `.transition(.opacity)`.

### 6.9 Rows inserting live in the panel; pulling the panel

**Tokens: `motion.list`** (row insert, the row fading in place); **`motion.panel`** for the pulled panel's snap-back (fit 0.52/0.13 kept below); the header swap `motion.fade`.

- **Trigger:** a helper starts (34.55 s, 35.97 s; no tap).
- **What moves:** the rows below slide down by one row (40.3 pt); the panel's
  bottom and grabber move with them; the new row ("◌ Build New channel sheet ·
  Running ›") fades in place from ≈ 80 ms to ≈ 180 ms, no slide of its own.
- **Duration:** ≈ 250 ms, with a ≈ 1 pt overshoot (2.5 %) at ≈ 280 ms.
- **Curve:** ≈ `.spring(duration: 0.35, bounce: 0.15)` (the fit is noisy, rms
  0.022, because the recording duplicated frames 15–17 in it).

| t (ms) | 17 | 33 | 50 | 67 | 83 | 100 | 183 | 200 | 217 | 233 | 250 | 283 | 350 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | .03 | .11 | .21 | .27 | .43 | .55 | .93 | .96 | .99 | 1.01 | 1.02 | 1.025 | 1.0 |

This is `motion.list` with slightly more bounce; use `motion.list`.

- **Pulling the panel (59.83 s).** The drag itself was lost in a freeze. On
  release from 140 pt stretched, it snaps back with
  **`.spring(duration: 0.52, bounce: 0.13)`** (rms 0.003), ≈ 430 ms; the "×
  Background tasks" header cross-fades back to the title over ≈ 250 ms.

  | t (ms) | 17 | 50 | 83 | 117 | 150 | 183 | 217 | 250 | 283 | 317 | 350 | 400 | 450 |
  |---|---|---|---|---|---|---|---|---|---|---|---|---|---|
  | progress | .02 | .12 | .28 | .44 | .59 | .71 | .80 | .87 | .92 | .95 | .97 | .99 | 1.0 |

### 6.10 Panel → helper Details and back (new)

**Token: `motion.panelMorph`** (open 0.42/0.35 fits the open spring; back 0.45/0.08 is the close); content cross-fades `motion.fade`; the × press `motion.press`.

- **Open** (tap a helper row, 38.0 s): the panel's bottom grows from 480 to
  **826 pt**; the list cross-fades to "‹ Details ×" and the helper's sections
  (the old content is gone by ≈ 50 ms; the new one is solid by ≈ 100 ms). The
  transcript underneath is covered.
  **`.spring(duration: 0.42, bounce: 0.35)`** (rms 0.003), 6.4 % overshoot
  (≈ 22 pt) at ≈ 280 ms, settled by ≈ 500 ms: the same spring as 6.8.

  | t (ms) | 22 | 38 | 55 | 72 | 88 | 105 | 122 | 138 | 155 | 172 | 188 | 205 | 238 | 272 | 305 | 355 | 405 | 455 |
  |---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
  | progress | .048 | .129 | .232 | .351 | .469 | .581 | .684 | .776 | .858 | .918 | .967 | 1.006 | 1.049 | 1.064 | 1.061 | 1.040 | 1.019 | 1.006 |

- **Back** (× at 51.57 s; a press highlight from 51.45): the panel shrinks to
  the list, **`.spring(duration: 0.45, bounce: 0.08)`** (rms 0.004), ≈ 450 ms,
  no visible overshoot. The Details content fades out over the first ≈ 150 ms,
  the list fades in by ≈ 280 ms.

  | t (ms) | 33 | 50 | 67 | 133 | 150 | 183 | 200 | 233 | 267 | 300 | 350 | 400 | 450 |
  |---|---|---|---|---|---|---|---|---|---|---|---|---|---|
  | progress | .09 | .16 | .24 | .59 | .65 | .76 | .80 | .87 | .92 | .95 | .98 | .99 | 1.0 |

So the panel is one surface: **growing bounces (0.34–0.35), shrinking does
not (0–0.08).**

### 6.11 Machine Details sheet (tap the machine line)

**Token: `motion.sheet`**; its tabs `motion.tab` (not filmed). Segments `segmentTrack` / `segmentThumb`.

- **Present** (53.97 s): a large sheet from the bottom, header × at 93 pt,
  **`.spring(duration: 0.36, bounce: 0.02)`** (rms 0.003). The running panel
  and the page behind scale back and dim, then get covered.

  | t (ms) | 50 | 83 | 117 | 150 | 167 | 200 | 217 | 233 | 267 | 300 | 350 | 400 | 450 |
  |---|---|---|---|---|---|---|---|---|---|---|---|---|---|
  | progress | .22 | .42 | .61 | .74 | .79 | .87 | .90 | .93 | .95 | .97 | .99 | .995 | .998 |

- **An artefact to avoid:** the sheet's **body re-lays-out at a growing
  width** while the sheet rises. Text re-wraps every frame: "Work here · 1"
  wraps onto 3 lines and "Switchboard serve…" truncates, at a content width of
  59 → 149 → 212 → 266 → 316 → 340 → 350 pt over the first ≈ 300 ms. The header
  ("× Details ⟳ Edit") is full width from the start. This is SwiftUI
  animating the sheet content's proposed width inside the tap's transaction.
  **Don't reproduce it:** present the sheet outside any `withAnimation`, or give
  the body a fixed width.
- **Tabs** "Work here · 1" / "<agent>'s access": a 2-segment glass control;
  the selected segment is the lighter capsule. **Tab switching is not shown**
  (55–57 s is still). Use `motion.tab` (estimated).
- **Dismiss** (× at 57.95 s): see 6.7.

### 6.12 Other in-page motion

**Tokens:** helper-row expand/collapse `motion.list` (recommended; the collapse filmed was instant); the "Now" line in progress `motion.shimmer` (see `session-native.md` §6.12); scroll is the system's.

- **Helper message row collapse** (14.05 s): instant, one frame, no animation.
  Expanding was not filmed. Recommendation: `motion.list`.
- **Scroll overscroll** (helper Details, 48.4 s): a fling to the top
  overscrolls by **≈ 132 pt** and rubber-bands back over ≈ 800 ms (849 → 452
  px). That is UIScrollView's own bounce; keep the system scroll view.
- **Live values** (Running · 4m 55s → 5m 18s, Steps 47 → 49, "Now" lines):
  they change in place with no animation.

### 6.13 Composer: running ↔ idle

**Token: `motion.morph`** (estimated; not filmed).

- **Running:** "+  Message <agent>  🎙  ■". **Idle:** "+  Message <agent>
  🎙". The ■ (stop) is the trailing button while the agent works.
- The ■ appeared with the page's content in one frame (7.12 s, a load, not an
  animation). It vanished between 53 and 58 s, under the machine Details
  sheet, so the transition **could not be measured**. Recommendation:
  `motion.morph` (`.spring(duration: 0.2, bounce: 0)`): the mic slides to the
  trailing slot while ■ scales out to 0.8 and fades.
- No keyboard and no typing appear in this recording.

### 6.14 Session page interactive dismiss → into the strip

**Tokens: `motion.zoom`** (system interactive dismiss), ending as a tuck on the strip: the face fade `motion.fade`, the strip's settle `motion.float`.

- **Trigger:** swipe down on the page (63.27 s, 68.47 s).
- **Drag:** the page follows the finger, shrinks to **≈ 0.70** and holds
  there (table in §3), drifting down and left with the finger. The chat behind
  is full size and undimmed. The same as the first video.
- **Release** (64.65 s, 69.82 s): the page flies up and right. By ≈ 70–130 ms
  it is card-sized (≈ 144 pt wide) at the card's place; it keeps going right
  into the **strip**, and the orange face fades in at ≈ 230–330 ms. Settled by
  ≈ 370 ms. Estimated from the frames: the chat scrolled underneath, so no clean
  track exists.
- **New compared with the first video:** the target is **wherever the card is
  now, even tucked**. In the first video the card was out and the page landed
  on it. Here it lands on the strip and the "zoom" ends as a tuck.

### 6.15 Strip → card, "working" variant

**Token: `motion.float`**: video 1's ≈ 250 ms (`chat.md` §6.4) is kept over this recording's ≈ 480 ms reading. Face fade `motion.fade`; strip press `motion.press`.

- **Trigger:** tap the strip (66.05 s, 71.28 s).
- **Tracked:** the card's left edge, 382 → 249 pt (estimated: two detectors,
  the orange strip edge and then the dark card).
- **Duration:** ≈ 480 ms to arrive, then a **≈ 5 pt overshoot** to the left,
  settled by ≈ 650 ms. The orange face fades out (≈ 100–250 ms), revealing the
  dark card, its preview, ×, ‹ › and the chip; the red "1" badge pops in at
  ≈ 400 ms.
- **Curve:** best fit `.spring(duration: 0.74, bounce: 0.26)` (rms 0.016, with a
  gap in the track).

| t (ms) | 7 | 23 | 40 | 57 | 73 | 90 | 107 | 123 | 473 | 507 | 540 | 573 | 607 | 640 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | .02 | .03 | .04 | .11 | .17 | .21 | .25 | .28 | 1.03 | 1.04 | 1.035 | 1.025 | 1.015 | 1.0 |

**Differs from the first video** (`chat.md` §6.4: ≈ 250 ms, 2 pt overshoot,
`.spring(duration: 0.32, bounce: 0.12)`). I trust the **first video**: its
track is clean and continuous. This one is a two-detector estimate across a
face change, and its slow start may be the strip's press highlight. Keep
`motion.float`.

### 6.16 Card → session page zoom

**Token: `motion.zoom`**: video 1's `.spring(0.38, 0.06)` (`sessions.md` §2) is kept over this recording's 0.43/0.16. The chip's own exit and the card chrome's fade are `motion.fade`.

- **Trigger:** tap the dark card (67.33 s).
- **Look:** the page grows out of the card, with its **top-right corner
  anchored** near the card's, expanding left and down. The card's ×, ‹ › and
  badge fade out in ≈ 50 ms. **The chip "<> Switchboard s… / Working" detaches**:
  it slides down ≈ 40 pt and fades out over ≈ 120 ms, separately from the page.
  The page's composer fades in at the bottom. The chat behind dims a little.
- **Tracked:** the page's text left margin, 253 → 17 pt (estimated from
  frames).
- **Curve:** `.spring(duration: 0.43, bounce: 0.16)` (rms 0.019), ≈ 300 ms to
  99 %.

| t (ms) | 37 | 53 | 70 | 87 | 103 | 137 | 170 | 203 | 237 | 270 | 303 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | .11 | .15 | .33 | .41 | .50 | .64 | .79 | .87 | .95 | .98 | .99 |

**Compared with the first video** (`sessions.md` §2: `.spring(duration: 0.38,
bounce: 0.06)`, ≈ 400 ms, tracked by the composer width): the same transition
within the error. I trust the **first video** (a cleaner tracked feature). The
new detail worth keeping is the chip leaving on its own.

### 6.17 Card shuffle: ‹ › between sessions (new)

**Token: `motion.shuffle`** (out `.spring(0.35, 0.27)`, in `.spring(0.45, 0.18)`; the mirrored › fit 0.42/0.23 is the same token). Badge fade `motion.fade`; ‹ › presses `motion.press`.

- **Trigger:** tap ‹ or › on the front card (72.67, 73.82, 74.8 s). Only two
  sessions are in the deck: the working one (dark) and the waiting one
  (orange).
- **Look, a two-phase shuffle:**
  1. **Out** (≈ 180 ms): the card behind slides **out from under** the front
     card to the side of the arrow (‹ → left), its left edge 229 → 104 pt
     (−125 pt). Meanwhile it is still behind (scale ≈ 0.94, ≈ 10 pt lower,
     tilted ≈ 1.5°).
  2. **Swap and in** (≈ 330 ms): the z-order flips at the apex; that card comes
     to the front, scales to 1, straightens, rises 10 pt and slides back
     (104 → 244 pt). The old front card drops back to 0.94 behind it.
  The ‹ › discs stay where they are on top. The red badge fades out during the
  swap and back in after it.
- **Curves:** out `.spring(duration: 0.35, bounce: 0.27)` (rms 0.008); in
  **`.spring(duration: 0.45, bounce: 0.18)`** (rms 0.004). The other direction
  (›, 73.82 s) mirrors it: the front card leaves to the right,
  `.spring(duration: 0.42, bounce: 0.23)` (rms 0.007). Total ≈ 520 ms.

| out, t (ms) | 32 | 48 | 65 | 82 | 98 | 115 | 132 | 148 | 165 | 182 |
|---|---|---|---|---|---|---|---|---|---|---|
| progress | .11 | .26 | .39 | .51 | .63 | .73 | .81 | .89 | .94 | .99 |

| in, t (ms) | 22 | 55 | 88 | 122 | 155 | 188 | 222 | 255 | 288 | 322 |
|---|---|---|---|---|---|---|---|---|---|---|
| progress | .04 | .20 | .39 | .56 | .71 | .83 | .90 | .95 | .99 | 1.0 |

- **Corrects `chat.md` §6.5**, which says no card-to-card shuffle exists. It
  does when two sessions are in the deck. The face swap of §6.3 is a separate
  thing (tuck). *Applied* (`chat.md` §6.5).

---

## 7. Mapping to Switchboard

### 7.1 Backend

- Subtitle states come from the session: machine (`mymac`, online dot),
  "Working" from the main agent's status, "N running" from running helpers.
  Native sessions supply helpers and background tasks (`docs/native-sessions.md`
  §6); terminal sessions have none.
- Message Details ("Sent to" row) is the dispatch record: the message as sent,
  the sender machine and time, "Context shared · N messages", Open session,
  Ask before messaging.
- Machine Details is the machine record with its sessions ("Work here") and
  its access.
- The red badge on a working card is the count of waiting sessions (`accentDot`, see §2).

### 7.2 Files today

Priorities as in the area docs: **[P1]** wrong structure, transition family,
navigation, missing component or feature; **[P2]** a visible measurement or
spring mismatch; **[P3]** polish or estimated values.

| Transition | File | Today | Priority |
|---|---|---|---|
| Message Details sheet (6.1) | `ChatScreen.swift` (sent row, l. 323) | **missing**: the row opens the session directly (`open(Route(id:))`) | [P1] |
| Session page present (6.3) and dismiss (6.14) | `AppShell.swift` `cover(_:)`, `.fullScreenCover(item: $page)` | a plain `fullScreenCover` slide; a hand-made drag offset on the top 120 pt with `.snappy` snap-back; no zoom, no shrink, no landing on the card | [P1] |
| Card → page zoom (6.16) | `Floating.swift` + `AppShell.swift` | no `matchedTransitionSource` / `.navigationTransition(.zoom)` | [P1] |
| Subtitle (6.4), running panel (6.8–6.10), machine Details (6.11) | `SessionsSheet.swift` `SessionPage.header` | a static header; no subtitle states, no panel, no machine sheet | [P1]; "N running" and the panel need native backend |
| Detail sheets (6.5–6.7) | `SessionsSheet.swift` (`MoreSheet`, `BackgroundTasksSheet`) | `.presentationDetents([.height(437)])`: one fixed detent, no medium/large | [P1] |
| Background tasks | `SessionsSheet.swift` `BackgroundTasksSheet` | an empty sheet from More; in the video it's the panel's stretched state | [P1], needs native backend |
| Composer ■ (6.13) | `SessionsSheet.swift` `SessionPage` composer (`.animation(.snappy(duration: 0.3), value: typing)`) | send button scale+opacity; no running ■ state | [P2] |
| Strip ↔ card (6.15) | `Floating.swift` `untuck()` / `tuck()` | `.spring(0.32, 0.12)` / `.spring(0.3, 0.05)`: matches the first video; keep | — (keep; `motion.float` per chat.md is [P2] there) |
| Card shuffle (6.17) | `Floating.swift` `flip(_:)` | `easeIn(0.16)` slide of the **front** card by 0.6 × width and 8° tilt, then `.spring(0.4, 0.25)` reorder | [P1] |
| Working card variant | `Floating.swift` `NeedsYouCard` | every card is the orange "needs you" card | [P1] |

### 7.3 Differences to fix

1. **[P1]** **Sent row → message Details sheet** (large floating sheet,
   `motion.sheet`), with Open session doing dismiss-then-present (6.2). Today
   the row opens the session.
2. **[P1]** **Session page as a zoom cover**: `fullScreenCover` +
   `.navigationTransition(.zoom(sourceID: id, in: ns))`, with
   `.matchedTransitionSource(id:in:)` on the floating card (and the strip). This
   gives the slide-up when no source is visible (6.3, `motion.slideUp`), the
   zoom from the card (6.16, `motion.zoom`), and the system interactive
   dismiss (shrink to 0.70, land on the card or strip, 6.14). Remove the hand-made `dragDown` gesture and the 35 % white
   grabber at y 6 (`navigation.md` item 7 still applies: #7D7A75 at y 66–71).
3. **[P2]** **The backdrop must dim** (≈ 0.33) when the page slides up, and must not
   scale.
4. **[P1]** **Detail sheets**: `.presentationDetents([.medium, .large])`, starting at
   medium, with the system drag; large goes edge-to-edge. Replace the fixed
   `.height(437)`. The detents work anywhere; the tool-row sheets themselves
   *need native backend* (§7.4).
5. **[P1]** **Header subtitle states and the 0.3 s cross-fade** (6.4).
   "N running" *needs native backend* (§7.4); machine and "Working" do not.
6. **[P1]** **Running panel**: a morph from the subtitle (6.8), live row inserts
   (`motion.list`), the helper Details inside it (6.10), and pull-to-stretch →
   Background tasks (6.9). **Growing uses `.spring(duration: 0.43, bounce:
   0.34)`; shrinking uses `.spring(duration: 0.45, bounce: 0)`.** Neither exists
   in `motion.md`'s tokens; it needs a new one (proposed `motion.panelMorph`).
   *Now the token `motion.panelMorph` (foundations.md §6); the surface is
   `panel`, x 8–394, top ≈ 82.*
   *Needs native backend* (§7.4).
7. **[P1]** **Machine Details sheet** with the two tabs; present it without animating
   its content width (6.11).
8. **[P2]** **Composer ■** while the agent works (6.13). *Needs native
   backend* for the exact turn state (§7.4); a terminal page can only infer it.
9. **[P1]** **Card shuffle**: today the front card leaves by 0.6 × width with 8° tilt
   (`flip`). In the video the **back** card slides out from under it (125 pt,
   ≈ 1.5° tilt, scale 0.94 → 1), then comes to the front. Use out
   `.spring(duration: 0.35, bounce: 0.27)`, then in `.spring(duration: 0.45,
   bounce: 0.18)` (`motion.shuffle`); tilt ≤ 2°. The deck values (0.94 scale, 8 pt lower;
   code: 0.06 and 8) already match.
10. **[P1]** **Working card variant** plus the red count badge (§2; `accentDot`, `chat.md` §3.12a).
11. **[P3]** **The chip detaches** during the zoom (6.16): give it its own
    `.transition(.offset(y: 40).combined(with: .opacity))`.

### 7.4 What depends on the native session view

From `docs/native-sessions.md` §4.1 (mode `structured` vs `terminal`), §6 and §7. Left column: **needs native backend**, with the §7.3 item it blocks.

| Needs native (structured) sessions: **needs native backend** | Works on the terminal page too |
|---|---|
| Subtitle "N running" and its panel (6.4, 6.8–6.10): helpers exist only in the structured stream. **Needs native backend** (§7.3 items 5, 6 [P1]) | Sheet presentation and dismissal, detents (6.1, 6.5–6.7) |
| Tool-row detail sheets (Bash, ReadNotifications) (6.5–6.7). **Needs native backend** (§7.3 item 4 [P1]) | Message Details from a sent row (6.1, 6.2) |
| Live row inserts, helper Details, Background tasks (6.9, 6.10). **Needs native backend** (§7.3 item 6 [P1]) | Zoom open, slide up, interactive dismiss into the card/strip (6.3, 6.14, 6.16) |
| Helper-message expand/collapse, "Show more", live Steps (6.12). **Needs native backend** (`motion.list`, `motion.shimmer`; session-native.md) | Strip ↔ card, the shuffle, the working/needs-you variants (6.15, 6.17) |
| The ■ state, if it comes from the harness's turn state (6.13); the terminal page can only infer it. **Needs native backend** (§7.3 item 8 [P2]) | Machine Details (6.11), from the session's machine |

The card's live preview is prose in both recordings; on a terminal session it
falls back to the terminal tail (`native-sessions.md` §1.4).

---

## 8. Corrections to earlier docs

Status: **applied** means the earlier doc now carries the correction (this round). `motion.md` and `foundations.md` rows are owned by those docs and were reconciled there (foundations.md §9).

| Doc | Says | Second video | Trust | Status |
|---|---|---|---|---|
| `sessions.md` §2 "always opens from the floating card" | the session page only zooms from the card | it also **slides up from the bottom** (Open session, no source), dimming the chat ≈ 0.33 | both; one zoom cover does both | applied (§2 Purpose, Motion, §7, item 1) |
| `sessions.md` §2 dismiss | flies back into the floating card | lands on the card **or the strip**, wherever the card is | both | applied (§2 Interaction, Motion) |
| `chat.md` §6.5 "no card-to-card shuffle" | — | a two-phase shuffle with ‹ › (6.17), `motion.shuffle` | second video | applied (§5, §6.5, §7.4 Floating items 20–22, §8 q2) |
| `chat.md` §3.12, §4 | one card look (orange) | a dark **working** variant plus a red count badge | second video | applied (§3.12a, §4, §7.4 Floating item 19); badge is `accentDot` #B05035, not red |
| `chat.md` §6.4 pull-out | 250 ms, 2 pt overshoot | ≈ 480 ms, ≈ 5 pt (estimated) | **first** (clean track) | applied: video 2 noted, video 1 kept |
| `sessions.md` §2 zoom curve | `.spring(0.38, 0.06)` | `.spring(0.43, 0.16)` (estimated) | **first** | applied: video 2 noted, video 1 kept (also chat.md §6.6) |
| `motion.md` `motion.sheet`, detents ≈ 9 pt overshoot | — | confirmed: 0.33–0.37, bounce 0; 9 pt overshoot on a fast release | both agree | nothing to change |
| `motion.md` "at most 0.1 bounce" for screen-sized things | — | the running panel grows with **bounce 0.34** | second video: a new token is needed | token `motion.panelMorph` exists (foundations.md §6, §9); motion.md not edited here |
| `navigation.md` §3.5 sheets 8 pt insets | partial sheet | true at medium and for the large message sheet; **detail sheets at large go edge-to-edge** | both | applied (§3.5, §4) |
| `sessions.md` §2 dismiss scale clamp ≈ 0.70 | — | confirmed (0.70) | both agree | applied (noted as confirmed) |

---

## 9. Open questions

- What a long pull on the running panel does (opens Background tasks?).
- The ■ → mic transition (hidden under a sheet).
- Tab switching in machine Details ("Work here" / access).
- Expanding a helper-message row (only the collapse was filmed).
- The shuffle with three or more sessions: does the deck show the third card?
- Does ‹ on the helper Details go back to the panel list like ×?
- What "Ask before messaging" and "Context shared · 2 messages ⌄" do.
- The scroll-to-latest ↓ appearing and disappearing.
