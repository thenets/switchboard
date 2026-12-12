# Switchboard iPhone design system

This folder is the source of truth for Switchboard's iPhone app. It maps,
in measured detail, the UI of two reference screen recordings (the app as a
whole, and the native session view), renamed and re-branded as Switchboard. The app is re-implemented from these docs, and
new features build on their tokens and rules.

## Doc map

| Doc | What it covers |
|---|---|
| [`foundations.md`](foundations.md) | **The tokens**: colour, type, spacing, radii, sizes, materials, icons, controls, motion token names. §9 logs every conflict between the area docs and the value chosen. |
| [`motion.md`](motion.md) | **Every animation**: trigger, duration, curve, what moves with it, measured or estimated; the motion tokens; rules for new features. |
| [`navigation.md`](navigation.md) | The shell: top bar, tab bar and laptop button, sidebar and its context menu, scrims and dims, sheet and page presentation rules, the voice row's placement. |
| [`chat.md`](chat.md) | The chat: reply cards, user bubbles, tags, sent and needs rows, chips, links, the floating needs-you card, its strip and its enlarged modal. |
| [`composer.md`](composer.md) | The composer in every state: focused, typing, dictation, the voice conversation and its orb, the ended row, the Add to chat sheet, the voice row's contents. |
| [`tasks.md`](tasks.md) | The Tasks tab, its empty state, the task thread page, the task page sheet, the Make tab. |
| [`sessions.md`](sessions.md) | The Sessions cover, the session page, the More, access, Customize and Instructions sheets (and the New channel sheet). |
| [`session-native.md`](session-native.md) | Video 2: the native session transcript's components: page and header, inbound cards, agent text, tool rows, helper rows and cards, the running panel, helper Details, the tool, message and session/host Details sheets, ↓ and the composer's stop ■. |
| [`video2-motion.md`](video2-motion.md) | Video 2: every transition around the native session view (message Details → Open session, slide-up entrance, detents, the running panel's morph, the card shuffle, strip ↔ Working card), and its corrections to the earlier docs (§8, applied). |

The brief the mapping agents followed has been retired; its method is in
[Measuring from recordings](#measuring-from-recordings) below.

Every area doc follows the same order: Purpose, Anatomy, Layout and
measurements, States, Interaction, Motion, Mapping to Switchboard (with a
prioritised list of code differences), Open questions.

## Principles

These are drawn from the recording. A new feature should be explainable in
their terms.

1. **Dark, neutral surfaces.** Everything is near-black and grey with no
   warm or cool tint: `bg` #0E0E0E, `card` #202020, `sheet` #151515,
   `sheetCard` #1D1D1D. Depth comes from small steps in grey, not from
   shadows. Dark-only.
2. **Glass for the chrome, solid for the content.** Bars and the controls
   on them (top-bar buttons and pills, composer, tab bar, laptop button,
   sheet header buttons, the voice row) are iOS 26 Liquid Glass. Content
   (cards, bubbles, lists, sheets) is opaque. Content scrolls under the
   chrome and is hidden by a plain gradient (`scrimTop`, the Chat tab's
   fade to black), never blurred.
3. **The accent is used sparingly.** The orange (`accent` #D46A4D) is the
   logo, the voice orb at full voice, and attention: badge dots
   (`accentDot`) and the pulsing needs-you card. It is not a button colour
   and not a selection colour. If it is orange, it means "Switchboard" or
   "needs you".
4. **Channel colours tint, they don't shout.** Each channel has one of nine
   palette colours. It colours the channel's icon and, deepened to ≈28 %
   brightness, its user bubbles (`bubbleUser`), so you can tell which
   channel you are in from the bubbles alone.
5. **Zoom when something grows from a source; sheets for settings.** The
   access page grows from the logo, the session page from the floating
   card, a task from its row (`motion.zoom`), and they shrink back into it.
   Settings and forms (Customize, Instructions, More, Add to chat, the task
   page) are floating bottom sheets (`motion.sheet`) that push the page
   back. A full list summoned from the chrome (Sessions) is a cover.
6. **Quiet type, one face.** SF Pro at the standard width. Body is 16/23 in
   chat and 17 in transcripts and forms. Weight, not size, carries emphasis;
   secondary text is a warm grey (`textSecondary`).
7. **Motion is quick and lands softly.** 180–450 ms springs with no visible
   overshoot, except things that dock (the floating card, the Sessions
   cover). Glass buttons grow when pressed; nothing shrinks. Live messages
   appear instantly.
8. **Ambient attention, not alerts.** A session that needs Luiz is a
   floating, pulsing miniature of itself, tucked to a strip when it is in
   the way. No banners, no badges with numbers except the strip's count.

## Branding rules

The recording is of another company's product. Switchboard copies its
interaction design, not its identity.

- **Our names only.** The app is **Switchboard**; the assistant is
  Switchboard; worker sessions are named by their agent (`opencode`, …):
  "Message Switchboard", "Message <agent>", "Open in <agent>", "What
  <agent> is doing", "Needs you", "Answer".
- **Never** write "Claude", "Claude Duet", "Claude Code", or any Anthropic
  product name in the UI, in sample data or in screenshots, and never use
  an Anthropic logo or mark. The docs mention those names only where they
  record what was replaced.
- **Our logo** is the orange disc with a white wave. The orb and wave glyphs
  are our own drawings.
- **No third-party marks.** Connector tiles use neutral SF Symbols or
  coloured letter tiles; the empty-state illustration is our own drawing.
- **Never commit video frames** or crops of them: they carry the other
  product's branding. Measurements and our own drawings only.

## How to add a component

1. **Look for an existing one.** Most new UI is a sheet, a grouped list,
   a card, a row, a glass button or a chip. Reuse its spec from the area
   doc that owns it.
2. **Build it from tokens.** Every colour, size, radius, spacing and type
   style comes from `foundations.md`. If you need a value that isn't a
   token, use the nearest one; if none is close, add a token to
   foundations.md (and say where it is used) before using it. Never write
   raw hex in a component doc that already has a token.
3. **Pick its motion from `motion.md` §5.** New sheet → `motion.sheet`;
   grows from a source → `motion.zoom`; list change → `motion.list`; press
   → `motion.press`; control reshapes → `motion.morph`; swap in place →
   `motion.fade`. If none fits, define a token there first.
4. **Write it into the area doc that owns the screen**, in the standard
   order (Purpose … Open questions), with an ASCII sketch and a
   measurements table that names tokens. Mark what is decided rather than
   measured as **estimated** or **decided**, and who decided it.
5. **Check it against the principles** above: glass only on chrome, the
   accent only for brand and attention, our names only.
6. **Add its code differences** to the area doc's list and to the
   consolidated list below.

## Cross-cutting decisions

### Voice row on every screen except the main chat

Decided by Luiz, from his screenshot of the Tasks tab. While a voice
conversation is active:

- **The main chat ("Everything")** keeps the in-composer voice UI: the orb
  above the input and "+ Message · mic · ×" (composer.md §2.5).
- **Every other screen** shows the "Voice mode is active" row above the
  top bar: channel chats, Tasks, Make, and full-screen pages (the session
  page, the task thread page, the Sessions cover). Partial sheets don't
  draw their own: the row stays on the screen behind them. In the sidebar
  it belongs to the app card and moves with it.
- The row is the voice bar's geometry at the top: a glass pill (wave glyph
  + "Voice mode is active"), a mic disc (mute) and a × disc (end, salmon
  glyph `warningSalmon`), y 71–121. The top bar, the top content inset and
  `scrimTop` move down `voiceRowShift` (60 pt).
- It enters and leaves with `motion.panel`; its × collapses with
  `motion.morph` (decided, not measured).
- This needs `VoiceMode` to live at the app shell, not inside `Composer`.
- Specs: composer.md "Voice active outside the main chat" (contents,
  behaviour) and navigation.md §3.6 (placement, stacking).

### New channel sheet

Decided by Luiz. "+ New channel" in the sidebar opens a **bottom sheet in
the Customize style** (floating `sheet`, Cancel / title / Save header in
`sizeSheetPill` capsules, `sheetCard` fields, `motion.sheet`) that **grows
to full height**, with an **inner folder-picker screen** pushed inside the
sheet to choose the channel's folder. The spec is sessions.md §6b: Cancel /
"New channel" / Create header, cards for Name, Folder + Agent and Topic,
medium and large detents (large on focus or when the picker is pushed),
the folder picker pushed inside the sheet's own `NavigationStack`. Code:
`ios/Sources/NewChannel.swift`.

§6b is now on the tokens: `sheet`, `sheetCard`, `radiusGroup`, `separator`
(2 px), `buttonFill` capsules at `sizeSheetPill` (38, not 40), cards at
`marginInSheet` (x ≈24), the Add to chat chevron (6 × 11 `iconTertiary`),
errors in `destructive` (not #FF6961), the chosen-folder ✓ in `iconPrimary`
(the accent is not a selection colour, principle 3), `motion.sheet` with
`backdropScale`, and `motion.morph` instead of `.snappy`.
`NewChannel.swift` still has the old values:

- **P2** `NewChannel.swift`: capsules 40 → 38 and `buttonFill`; cards at
  `marginInSheet`; chevron 6 × 11 `iconTertiary`; divider 2 px; errors
  `destructive`; ✓ `iconPrimary`; `.snappy` → `motion.morph`.

### Native session view

The plan is `docs/native-sessions.md`; the design is
[`session-native.md`](session-native.md) and
[`video2-motion.md`](video2-motion.md). Worker sessions render natively:
Markdown straight on `bg` in `transcript` 17/23.9, inbound messages as
left-aligned `cardInbound` cards, tool rows (`toolLabel`, `sizeToolRow`),
helper rows and cards, code in `codeBlock` / `monoCode`, the running
`panel` (x 8–394, top ≈82) with `motion.panelMorph`, and the "Message
<agent>" composer with a stop ■. The **terminal is kept as a fallback**.
The session page has **two entrances**: it zooms from the floating card or
strip (`motion.zoom`), and slides up (`motion.slideUp`) when there is no
source, as from "Open session" on message Details (dismiss, ≈230 ms, then
present). The floating card's preview shows the same transcript at
`micro` size (chat.md §3.12) and falls back to terminal text only when
there is no transcript.

## Re-implementation list: code vs video

All differences from the five area docs, merged and de-duplicated, grouped
by file, highest priority first. **P1**: wrong structure, transition
family, navigation, material, or a missing component or state. **P2**: a
visible mismatch (≥1 pt, ≥10 colour levels, weight, spring). **P3**:
polish. The area doc's § has the measurements.

Do these first, across files: (1) `Theme.swift` tokens; (2) Liquid Glass
for all chrome; (3) the transition families (zoom, sheet, cover, paging);
(4) the system `TabView` with minimise; (5) the voice row and `VoiceMode`
at the shell; (6) the floating card's pulse, prose preview and zoom;
(7) the session page as a zoom cover with the slide-up fallback, and
message Details; (8) the native transcript (**needs native backend**).

Items marked **needs native backend** can't ship until the structured item
stream of `docs/native-sessions.md` exists; everything else works on the
terminal page too (video2-motion.md §7.4).

### `ios/Sources/Theme.swift` (foundations.md §7)
- **P1** Define every foundations token with its name: surfaces (`sheet`,
  `sheetCard`, `cardGrouped`, `cardSystem`, `chip`, `scrimTop`, dims),
  text levels (`textTertiary`, `textPlaceholder`, `textDisabled`,
  `textSystemSecondary`), `accentDot`, `accentNeedsLow/High`,
  `accentBright`, `accentButton`, `link`, `success`, `destructive`, the
  channel palette and `bubbleUser`, type scale, spacing, radii, sizes, and
  the motion tokens.
- **P2** `card` #20201E → #202020; `secondary` #969491 → `textSecondary`
  #BAB7AF (too dark everywhere it is used); `field`/`bar` → glass, not
  fills.

### `ios/Sources/AppShell.swift`
- **P1** Access page: `.fullScreenCover` slide → `motion.zoom` from the
  logo (nav 6.8, ses 4).
- **P1** Session page: cover slide / NavigationStack push → `motion.zoom`
  from the floating card, interactive swipe-down back into it (ses 2).
- **P1** Sidebar push: slides width × 0.7 → app card to x 334, scale 0.955
  (scale first), corners `radiusDisplay`, panel parallax from −75 pt, one
  `dimSidebar`, `motion.panel` both ways (nav 6.1–6.2; code uses
  `.smooth(0.35/0.3)` and two stacked 0.35 dims).
- **P1** Tab switch: no transition → horizontal paging `motion.panel`,
  indicator `motion.tab`; best as the iOS 26 `TabView` (nav 6.3, tasks 6.1).
- **P1** Tab bar removed when the keyboard shows (layout jump) → stays and
  the keyboard covers it (nav 6.9).
- **P1** `VoiceMode` is `@State` in `Composer` and stops on disappear →
  live at the shell so the conversation outlives the chat (comp "Voice
  active…").
- **P2** Sessions: default cover → `motion.cover` (0.5/0.15), `scrimCover`
  0.24, no scale (ses 1).
- **P2** App card corner 32 → `radiusDisplay`; session-page grabber white
  35 % at y 6 → `sizeGrabberPage` at y 66 (nav, ses 2).

### `ios/Sources/Chrome.swift`
- **P1** `Glass` is an opaque fill with a black 0.35 shadow → Liquid Glass
  (`.glassEffect(.regular.interactive())`), no shadow (nav 3.1).
- **P1** No top scrim → `scrimTop` (#120F10 to y ≈111, fade to ≈150, no
  blur) (nav 3.4).
- **P1** No voice row → the row on every screen but the main chat, top bar
  +60 (nav 3.6).
- **P1** No tab bar minimise → `.tabBarMinimizeBehavior(.onScrollDown)` with
  the field as bottom accessory; 52 circle at x 16–68, field x 76–386; the
  same minimised variant for a scrolled chat (nav 6.6, tasks 6.6, comp 3.8).
- **P1** Always ≡ in a channel → ‹ back when opened from a channel tag.
- **P2** `Pressable` shrinks to 0.94 → `motion.press` (grows ≈1.15 and
  lightens).
- **P2** Tab indicator → `tabSelected` 98 × 48 inset 4/6; chat glyph filled
  only when selected; Tasks badge `accentDot`, hidden on Tasks; apps dot
  `accentDot`.
- **P2** Channel pill: icon in `accent` → the channel's own colour; name 17
  semibold → `bodyEmphasis`. Tab titles 17 → `pageTitle` 18.
- **P2** Black under the tab bar on every tab → Chat only (`bg` →
  `bgBottom`, 690–721); Tasks and Make stay `bg`.
- **P2** Composer → tab bar gap 25 (12 + 13) → `gapComposerTab` 12.

### `ios/Sources/ChatScreen.swift` (chat.md §7.4)
- **P1** `ReplyCard` always full width → hugs its text, max 370.
- **P1** Links lack the ◯ icon and the `accentDot` status dot.
- **P1** `UserBubble` always #4C1F12 → `bubbleUser` per channel.
- **P1** The voice waveform glyph is missing from bubbles and replies.
- **P2** Body 17 / lineSpacing 2.7 → `body` 16/23, bold `bodyStrong`.
- **P2** Card padding 14/12, block spacing 11 → `cardPadH` 15, `cardPadV`
  9.5, `space12`; bubble padding 16/8.5 → 15/9.5; bubble overhang −4 →
  flush; bubble max 330 → 323; grouped corners `radiusBubbleJoin` 6.
- **P2** `ChatLine.gap`: user→user 5 → 2; user→card 20 → 16; card→user 20 →
  24; default 26 → 28; day 28 → 31; card→chips 14 → 16; tag→card 8 → 7.
- **P2** Tag: text 15 → `footnote`; pill 22 → 24 tall, padding 10/14,
  stroke `accent` ≈20 %, icon `accentBright`, chevron `textTertiary`, hook
  full `accent`. Needs row 15 → `footnote`, middle truncation, hook
  `separatorStrong`. Sent-row title semibold. Day separator 15 →
  `caption2` medium.
- **P2** `QuickReplies` → `chip`/`chipStroke`, 36 tall, `calloutEmphasis`,
  padding 18/17. ↓ button 36 → 40 glass at `marginScreen`.
- **P2** New lines animate in → `motion.instant` while pinned.
- **P3** Link #689BE2 → `link`, underline ≈45 %; inline code → `mono` on
  `cardGrouped`, `radiusSmall`.

### `ios/Sources/Floating.swift` (chat.md §7.4)
- **P1** Preview is a monospaced terminal → the session's transcript as
  `micro` prose, bottom-anchored (terminal as fallback).
- **P1** Static colour → `motion.needsPulse` `accentNeedsLow` ↔
  `accentNeedsHigh`, card and strip.
- **P1** Tap opens the terminal route → `motion.zoom` into the session
  page.
- **P1** Stored-fraction position → anchored under each screen's header
  (152 / 122 / 183), gliding with `motion.float`; auto-tuck when another
  screen opens.
- **P1** Tuck fades deck/strip → the card slides while an orange face
  cross-fades; modal grows from the card's frame (×1.79) after a ×1.03
  lift.
- **P2** Springs → `motion.float` (tuck, untuck, settle), `motion.panel`
  (modal). Card 143×215 r17 → 144×216 `radiusFloating`; header, chip,
  strip, shadow and modal sizes per chat.md.

### `ios/Sources/Composer.swift` (composer.md §7)
- **P1** Flat bar and panels → `glassField` glass, panels `radiusGroup`.
- **P1** `VoiceModeBar` appears with a scale/fade → discs bud off (× then
  mic) in a `GlassEffectContainer` (`motion.morph`), merge back on end.
- **P1** Channels can't start voice (`canTalk` false) → the voice button in
  channel composers.
- **P1** Add to chat: fixed 4 tiles → a scrolling strip that bleeds right,
  "Loading…" first; × → glass `sizeSheetButton`; system floating sheet (no
  `presentationCornerRadius(44)`), cards at `marginInSheet`.
- **P2** `.snappy` everywhere → `motion.morph`, `motion.keyboard`,
  `motion.fade`. Waveform 200 → 100 pt/s, pills grow in; ↑ starts
  `onLightDisabled`; voice-button pressed state; hint pill `radiusHint`;
  caret `textSecondary`; grabber `sizeGrabber`; row icons, chevrons, title
  colours per composer.md.

### `ios/Sources/VoiceMode.swift` (composer.md §7)
- **P1** Bar and discs flat → glass; × press `motion.press`.
- **P1** Orb entrance 0.28 → 1 spring → rise 25 pt disc, two-step pop to
  44, line draws in.
- **P2** Orb wobble 60 fps → `motion.boil`; colour switch → `motion.orbColor`
  starting during thinking; speaking wave 25–41 pt; pills peak ≈31;
  "Connecting…" `footnote` `textSecondary`; ended row `headline`,
  `iconSecondary` glyphs.

### `ios/Sources/TasksTab.swift` (tasks.md §7)
- **P1** Opening a task pushes → `motion.zoom` from the row.
- **P1** No empty state (samples fill sections) → dashed box, "No tasks
  yet", "Add a task" outline pill; samples behind a debug flag.
- **P1** Filter label "#name" → the channel's icon in its colour + bare
  name, `titleMedium`.
- **P1** "Add a task…" is a solid in-page field → glass bottom accessory;
  thread-page ‹, pill, ✓ and reply bar → glass.
- **P2** Row title 17 → `bodyEmphasis` 16; subtitles/times 15 →
  `subhead`; headers → `sectionLabel` `textSecondary`, chevron 9×5; "Show
  more" → `body` `textTertiary`; ready ring ≈0.86 from 12 o'clock;
  `motion.list` for expand and inserts; thread line `separatorStrong`.
- **P2** Task page sheet: detent 0.79 → ≈0.72; fill → `sheet`; system
  corners; title `title` 20 semibold; step icons 12.3–13.7; ⟳ bare glyph;
  … × `sizeSmallButton`; `dividerWavy`; update dots.
- **P3** Green → `success`; thumbnail `radiusThumb`; "What <agent> is
  doing".

### `ios/Sources/MakeTab.swift` (tasks.md §7)
- **P1** No loading skeleton → skeleton then `motion.fade`; no insertion →
  two newest inserted with `motion.list`; no "sent" phase in the hero demo.
- **P2** Typing 65 → 33 ms per character; hero card flat #21120F,
  `radiusCard`; prompt bar, chip (`accentDeepFill`, `accentBright`), send
  23; row text `body`/`footnote`; + button 48 `accentButton`; tile colours.

### `ios/Sources/SessionsSheet.swift` (sessions.md §8)
- **P1** "Your turn" subtitle lacks "Stopped 12 min ago" (needs a server
  timestamp); no loading spinner.
- **P2** Sessions: labels → `bodyLarge` `textSystemSecondary` regular;
  tile top-aligned; subtitle `footnote`; chevron 27 from the edge; unread
  dot `accentDot` 7.5.
- **P2** Session page: no header divider; title `bodyStrong` 16; subtitle
  `footnote`; inline code chip on `cardGrouped` with padding and
  `radiusSmall`.
- **P2** More: `.height(451)`; rows 49.3; icons `iconSecondary` 14; header
  gap 25.
- **P3** More card `radiusGroup`; list-item gap ≈3.8.

### `ios/Sources/Sidebar.swift` (navigation.md §7, sessions.md §8)
- **P1** Access big logo flat → glass `sizeBigLogo`.
- **P2** Sidebar: header → `title` 20 semibold; subtitles `caption2`;
  rows `rowTitleLarge`; entrance ≈130 ms fade, 33 ms stagger, no per-row
  slide.
- **P2** Access: name `title`; rows and connectors `body` regular; Connect
  outline pill `bodyStrong` + `chipStroke`; "Search plugins"
  `sectionLabel`; insets 16.
- **P2** Customize: 552 tall, system floating corners; pills
  `sizeSheetPill`; Cancel `textSecondary`; field `bodyLarge`; icon grid
  44.3 pitch, duotone glyphs, centred last row; swatches 27 / pitch 38.3,
  selected shrinks inside a 32.7 ring.
- **P2** Instructions: label `body`; text `bodyLarge`; caption `footnote`
  `textSecondary`; full-height corners `radiusDisplay`.
- **P3** Header divider `separatorStrong`; card radius `radiusGroup`.

### Native session view: `SessionsSheet.swift` `SessionPage`, `AppShell.swift`, `ChatScreen.swift`, `Floating.swift` (session-native.md §7.5, video2-motion.md §7.2–7.3)
- **P1** Session page as a zoom cover: `.navigationTransition(.zoom)` with
  `.matchedTransitionSource` on the floating card and the strip
  (`motion.zoom`); with no visible source it slides up (`motion.slideUp`,
  scrim ≈0.33, no scale). System interactive dismiss lands on the card or
  strip. Remove the hand-made `dragDown` and the white grabber.
- **P1** Sent row (`ChatScreen.swift`) opens a **message Details** sheet;
  its Open session is dismiss, ≈230 ms, present. The sheet itself works
  without the native backend.
- **P1** Detail sheets get `[.medium, .large]` detents (large edge to edge),
  replacing `.height(437)`.
- **P1** Card shuffle (`Floating.swift` `flip`): the back card (×0.94,
  +10 pt, 1.5°) comes forward with `motion.shuffle`; tilt ≤2°, not 8°.
- **P1** Working card variant (dark, `accentDot` count badge, no pulse)
  besides the orange needs-you card (chat.md §3.12a).
- **P1** Host/session Details sheet with the segmented control
  (`segmentTrack`/`segmentThumb`), presented without a width re-layout.
  Needs the host model, not the item stream.
- **P1** No "Working…" status line; no ↓ scroll-to-bottom button yet: add
  it.
- **P1 needs native backend** Transcript as an item stream: inbound
  `cardInbound` cards (329 max, 7-line clamp, Show more, attribution line),
  agent text, tool rows, failed rows (`danger`), helper rows and cards.
- **P1 needs native backend** Header subtitle states ("N running ⌄" vs
  "host · Working", `footnote`) that open the running `panel`
  (`motion.panelMorph`), live row inserts (`motion.list`), helper Details
  inside it, pull to stretch into Background tasks (replaces the empty
  `BackgroundTasksSheet`).
- **P1 needs native backend** Tool detail sheet (`codeBlock`, `monoCode`,
  `diffAdd`) and helper Details.
- **P2 needs native backend** Composer stop ■ while the turn runs
  (`motion.morph`), from the harness's turn state.
- **P2** Header title `bodyStrong` 16 (not 17); divider `separator` 1 px.
- **P2** Code: `codeBlock` with `codeBlockRim`, `monoCode` 13/16.2, shell
  highlighting (`codeString`, `codeKeyword`), copy button; inline code
  `mono` on `codeInline`.
- **P2** Header subtitle cross-fade `motion.fade` (3 pt rise).
- **P3** The floating card's chip detaches during the zoom (offset 40 +
  fade).

## Measuring from recordings

How every value in these docs was measured. Use the same method for any new
recording.

- **Sources** (in `inbox/`, never in the repo's docs):
  - Video 1, the app as a whole: `ScreenRecording_12-12-2026 03-09-56_1.MP4`
    (176 s); its timeline is `docs/duet-ui.md`.
  - Video 2, the native session view:
    `ScreenRecording_12-12-2026 04-30-56_1.MP4` (78 s). Its timeline is in
    `session-native.md` §1 and `video2-motion.md` §2. It stalls in places
    (pairs of identical frames at 17.0, 35.98–36.0, 41.8–42.4, 53.9–54.8 s and
    a freeze at 59.0–59.83 s): leave those frames out of fits.
  - Both are 1206 × 2622 at 60 fps from a 3× iPhone: **px ÷ 3 = pt**, the
    screen is 402 × 874 pt.
- **Frames:** full size with `ffmpeg -ss 12.5 -i VIDEO -frames:v 1 out.png`;
  60 fps bursts for motion with `ffmpeg -ss 12.0 -t 1 -i VIDEO dir/%03d.png`.
  1 fps half-size stills (603 × 1311, px × 2 ÷ 3 = pt) are in the scratchpad:
  video 1 `…/scratchpad/ref/full/tNNN.jpg` (NNN = second + 1), video 2
  `…/scratchpad/ref2/tNNN.jpg` (shows second NNN − 1). Scratchpad:
  `/private/tmp/claude-501/-Users-luiz-projects/caeadea1-437c-5c52-8b59-e9de5c9416c9/scratchpad/`;
  per-area work under `design/<area>/`.
- **Tools:** ffmpeg/ffprobe and python3 with PIL (no numpy). Install nothing.
- **Never put video frames in the repo**: they carry another company's
  branding.
- **Colours:** sample flat areas, not anti-aliased edges; note opacity over a
  known background. Readings within ±4 levels are one token.
- **Sizes:** in pt, from full-resolution frames, edges found by scanning rows
  and columns. Say "estimated" and why when a value can't be measured.
- **Type:** the SF Pro size whose x-height, ascender and ink width (÷ 0.965)
  match. Cap height ÷ 0.705 reads ≈0.7 pt high on this face. To render a
  comparison in PIL, `/System/Library/Fonts/SFNS.ttf` with
  `set_variation_by_axes([width 100, opsz max(17, size), GRAD 400, weight])`.
- **Motion:** name the trigger; track one feature frame by frame at 60 fps;
  give the duration in ms and a t → progress table; fit SwiftUI
  `spring(duration:bounce:)` (ω = 2π/d, ζ = 1 − bounce) by least squares with a
  free start time; say what else moves with it. Then map it to a token in
  [`motion.md`](motion.md), or argue a new one there.
