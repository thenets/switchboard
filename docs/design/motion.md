# Motion

The single reference for animation in Switchboard's iPhone app. It lists
every animation seen in the reference recording, the named motion tokens,
and the rules for animating new features.

The measurements live in the area docs, with their 60 fps progress tables.
This doc points to them and gives the token each one uses. Colours, sizes
and the other tokens are in [`foundations.md`](foundations.md).

## 1. How the curves were fitted

- Each area doc tracked one feature frame by frame on 60 fps frames
  (1 px = 1 pt after scaling to 402 × 874) and kept a t (ms) → progress
  table.
- For this doc every table was refitted against SwiftUI's
  `.spring(duration:bounce:)` with a free start offset (least squares,
  duration 0.20–0.60 s, bounce 0–0.30). The fits are in §4.
- A token is chosen when one spring fits a family of animations within
  rms ≈0.02. A system-provided animation (sheets, zoom transitions, the
  keyboard, the tab bar, context menus) is named as system: use the system
  API, and use the hand-made spring only when building it by hand.
- "Measured" means the curve came from the video. "Estimated" means the
  video doesn't show it and the token is a decision.

SwiftUI's spring: `duration` is the perceptual duration (response);
`bounce` 0 is critically damped; `bounce` 0.1 overshoots by ≈0.5 %, 0.2 by
≈2 %. `.smooth(duration: d)` is `.spring(duration: d, bounce: 0)`.

## 2. Motion tokens

| Token | SwiftUI | Character | Use it for |
|---|---|---|---|
| `motion.sheet` | system `.sheet` / detents; by hand `.spring(duration: 0.34, bounce: 0)` | ≈400 ms, no overshoot, fast start | floating sheets (present, dismiss, detents) and the backdrop's scale and dim |
| `motion.cover` | `.spring(duration: 0.5, bounce: 0.15)` | ≈400 ms to arrive, ≈4 pt overshoot, settles by ≈750 ms | full-screen covers that slide up over an unscaled page (Sessions) |
| `motion.panel` | `.spring(duration: 0.42, bounce: 0.1)` | ≈430 ms, overshoot invisible | large panel moves: the sidebar, tab paging, the enlarged modal, the voice row and the top bar's 60 pt shift |
| `motion.zoom` | system `.navigationTransition(.zoom(sourceID:in:))` + `.matchedTransitionSource`; by hand `.spring(duration: 0.4, bounce: 0.05)` | ≈400–450 ms, interactive dismiss | anything that grows out of the thing you tapped: the access page from the logo, the session page from the floating card, a task from its row |
| `motion.tab` | system `TabView` (iOS 26); indicator by hand `.spring(duration: 0.5, bounce: 0.15)` | ≈400 ms | the tab bar's selection capsule, glyph fill swap |
| `motion.float` | `.spring(duration: 0.4, bounce: 0.2)` | ≈270 ms to arrive, 1–2 pt overshoot | the floating needs-you card: tuck, untuck, glide with push/pop, appear |
| `motion.list` | `.spring(duration: 0.33, bounce: 0.1)`, inserted rows fade in place over ≈200 ms | ≈300 ms, 0.5 % overshoot | list inserts, removals, section expand/collapse, "Show N more" |
| `motion.morph` | `.spring(duration: 0.2, bounce: 0)` inside a `GlassEffectContainer` with `glassEffectID` where glass shapes split or merge | ≈180–230 ms | layout changes of a control: the composer growing/collapsing, dictation panel, the voice bar budding its discs, selection rings |
| `motion.press` | native `.glassEffect(.regular.interactive())` / `.buttonStyle(.glass)`; by hand: down ≈70 ms `.easeOut` to scale 1.15 plus a white 0.15 overlay, up `.spring(duration: 0.35, bounce: 0.3)` | grows ≈1.13–1.2× and lightens; never shrinks | every glass button and glass shape |
| `motion.keyboard` | the system keyboard curve: lay out in the keyboard safe area; don't animate separately (fits `.spring(duration: 0.26, bounce: 0)`) | ≈350 ms | anything that rides on the keyboard |
| `motion.fade` | `.easeOut(duration: 0.18)` | 180 ms | content swaps in place: skeleton → content, cross-fades of faces and glyphs, small appear/disappear, dims that ride along with nothing else |
| `motion.needsPulse` | `.easeInOut(duration: 1.1).repeatForever(autoreverses: true)` between `accentNeedsLow` and `accentNeedsHigh` | 2.2 s period | everything that signals "needs you" |
| `motion.orbColor` | `.easeOut(duration: 1.6)`, RGB interpolation | slow, exponential | the voice orb's dim ↔ bright |
| `motion.boil` | step a hand-drawn shape to a new variant every 1/12 s (`TimelineView(.periodic(from: .now, by: 1/12))`), no interpolation | 12 fps | the voice orb, its line, pills and wave |
| `motion.instant` | no animation (`withAnimation(nil)`, `.transaction { $0.animation = nil }`) | 0 ms | new chat messages while pinned to the bottom |

`motion.panel`, `motion.zoom` and the system tab paging are the same
family (≈0.4 s, at most 0.1 bounce): screen-sized things move with it.
`motion.sheet` is the same speed with no bounce. `motion.cover` and
`motion.float` are the only springy ones, and both move something that
"lands".

## 3. Every animation in the app

Source: `nav` = navigation.md, `chat`, `comp` = composer.md, `tasks`,
`ses` = sessions.md, `fnd` = foundations.md. M = measured, E = estimated
(not in the video, or the curve could not be fitted).

### 3.1 Shell and navigation

| Animation | Trigger | Duration | Curve (SwiftUI) | Moves with it | Doc § | M/E |
|---|---|---|---|---|---|---|
| Sidebar open | tap ≡ | ≈430 ms | `motion.panel` | app card → x 334, scale 0.955 (scale finishes first, ≈300 ms), corners → `radiusDisplay`, `dimSidebar` fades in (≈170 ms); panel slides in from −75 pt; rows fade in ≈130 ms each, 33 ms stagger | nav 6.1 | M |
| Sidebar close | tap a row / the dimmed card | ≈400 ms | `motion.panel` | reverse; highlight moves to the tapped row first | nav 6.2 | M |
| Tab switch: pages | tap a tab | ≈400–450 ms | system `TabView`; by hand `motion.panel` | pages slide as one strip, 402 pt; top-bar centre cross-fades logo ↔ title (≈200 ms, `motion.fade`); composer ↔ accessory | nav 6.3, tasks 6.1, 6.7 | M |
| Tab switch: indicator | tap a tab | ≈400 ms | `motion.tab` | glyph outline ↔ filled (≈100 ms); Tasks badge fades out (≈150 ms) | nav 6.3 | M |
| Tab bar minimise / restore | scroll down / up (Tasks) | ≈300 / 250 ms | system `.tabBarMinimizeBehavior(.onScrollDown)` + `tabViewBottomAccessory` | bar → 52 pt circle at x 16–68; laptop fades; field drops 72 pt and spans x 76–386 | nav 6.6, tasks 6.6 | M |
| Context menu open | long press a sidebar row (≈0.5 s) | ≈250 ms | system `.contextMenu` (fits ≈`.spring(0.3, 0.25)`) | row grows ≈4 % while held, highlight hides; `dimMenu` in ≈50 ms | nav 6.4 | M |
| Context menu dismiss | tap an item | menu ≈33 ms, dim ≈150 ms | system | highlight fades back; the item's sheet rises ≈180 ms after the tap | nav 6.5 | M |
| Access page zoom | tap logo / ‹ | ≈450 / 350–600 ms | `motion.zoom` | page grows from the logo; the logo disc becomes the big logo; app behind unchanged | nav 6.8, ses 4 | M |
| Keyboard | focus a field | ≈350 ms | `motion.keyboard` | composer rides on it, margins 16 → `marginKeyboard`; tab bar stays and is covered; chat keeps its last line above the composer | nav 6.9, comp 6.4 | M |
| Voice row in / out | voice mode on a screen other than the main chat; voice ends | — | `motion.panel` | row slides from under the status bar and fades; top bar and content shift `voiceRowShift` (60); `scrimTop` grows | nav 3.6, comp "Voice active…" | E |
| Glass press | touch down on any glass control | ≈70 ms down, ≈350 ms back | `motion.press` | scale ≈1.13–1.2×, fill lightens (`buttonFillPressed`) | fnd 4, nav 3.1 | M |

### 3.2 Sheets and pages

| Animation | Trigger | Duration | Curve | Moves with it | Doc § | M/E |
|---|---|---|---|---|---|---|
| Floating sheet present | Customize, Instructions, More, task page, Add to chat | ≈400–450 ms | `motion.sheet` | backdrop scales to `backdropScale` (height-dependent), rounds, dims, on the same curve | nav 6.7, ses 3/5/6, tasks 6.4a, comp 6.12 | M |
| Floating sheet dismiss | swipe down, ×, Cancel | ≈170–350 ms after release | `motion.sheet` (system, with release velocity) | backdrop grows back and un-dims | nav 6.7, ses 3/5/6, tasks 6.4c, comp 6.13 | M |
| Detent change | drag the grabber | follows the finger; ≈250 ms settle, ≈9 pt overshoot on release | system | the sheet goes edge-to-edge at large; the backdrop recedes further | comp 6.13, tasks 6.4b | M |
| Sheet grows for the keyboard | a focused field in a sheet | with the keyboard | `motion.keyboard` | the scaled backdrop is covered | nav 6.7, ses 6 | M |
| Sessions cover present | tap the laptop button | ≈400 ms + ≈350 ms settle | `motion.cover` | `scrimCover` in ≈33 ms; no backdrop scale | ses 1 | M |
| Sessions cover dismiss | × | ≈250 ms | `motion.cover` toward off-screen | scrim fades | ses 1 | M |
| Session page zoom in | tap the floating card | ≈400 ms | `motion.zoom` | card chrome (header, chip) fades; page composer fades in | ses 2, chat 6.6 | M |
| Session page dismiss | swipe down | finger, then ≈400 ms | `motion.zoom` interactive | page shrinks (clamps ≈0.70 while dragging), flies into the card; card chrome fades back ≈100 ms | ses 2 | M |
| Task open / close | tap a task row / ‹ | ≈400 ms | `motion.zoom` | list dims ≈20 %; tab bar fades; reply bar fades in; skeleton → transcript in ≈350 ms (`motion.fade`) | tasks 6.3, 6.5 | M |
| Customize selection | tap an icon or a colour | — | `motion.morph` (`matchedGeometryEffect` ring; colour cross-fade) | big icon recolours | ses 5 | E |

### 3.3 Chat and the floating card

| Animation | Trigger | Duration | Curve | Moves with it | Doc § | M/E |
|---|---|---|---|---|---|---|
| Needs-you pulse | card, strip or link dot on screen | 2.2 s period | `motion.needsPulse` | strip, link status dot (estimated) | chat 6.1, fnd | M |
| Card glide | push/pop between chats | ≈250 ms | `motion.float` | top 152 ↔ 122 ↔ 183 | chat 6.2 | M |
| Tuck into strip | another screen opens; card × | ≈270 ms | `motion.float` | header and preview fade (67–150 ms), orange face fades in (83–167 ms), ‹ and count (117–183 ms), `motion.fade` | chat 6.3 | M |
| Pull out of strip | tap the strip | ≈250 ms, 2 pt overshoot | `motion.float` | face fades out, header in | chat 6.4 | M |
| Card appears | a session starts waiting | — | `motion.float`, scale 0.9 → 1 + fade | — | chat 6.6 | E |
| Long-press lift | hold the card | 67 ms | `motion.press`-like, ×1.03 | — | chat 6.7 | M |
| Expand to modal | hold ≈0.33 s | ≈333 ms, 2 pt overshoot | `motion.panel` | backdrop blur and dim ramp ≈250 ms; header 58 → 71; Close etc. fade in from 117 ms | chat 6.7 | M |
| Modal collapse | Close / × / backdrop | — | `motion.panel`, backdrop `motion.fade` | — | chat 6.7 | E |
| Message arrival | new message while pinned | 0 ms | `motion.instant` | content above moves up by the inserted height in the same frame | chat 6.8 | M |
| Scroll-to-latest ↓ | leaving / reaching the bottom | ≈180 ms | `motion.fade` with scale 0.9 | — | chat 6.8 | E |
| Chip press / answered | tap a quick reply | — | `motion.press`; answered chips dim to 50 % with `motion.fade` | — | chat 6.9 | E |

### 3.4 Composer and voice

| Animation | Trigger | Duration | Curve | Moves with it | Doc § | M/E |
|---|---|---|---|---|---|---|
| Dictation starts | tap mic | panel ≈185 ms; hint and ↑ +300 ms, ≈150–200 ms | `motion.morph`; hint and ↑ `motion.fade` | keyboard drops (system); side margins 13 → 16 | comp 6.1 | M |
| Waveform | listening | continuous | linear scroll 100 pt/s; new pill grows in ≈100–130 ms | ends taper | comp 6.2 | M |
| Dictation ends (■) | tap ■ | ≈233 ms | `motion.morph` | words `textDictating` → `textPrimary` ≈170 ms; discs cross-fade | comp 6.3 | M |
| Field collapses / grows | text cleared / first character | ≈183 ms | `motion.morph` | caret slides; ↑ ↔ voice button cross-fade | comp 6.5 | M |
| Voice bar splits | tap the voice button | ≈183 ms, × then mic +100 ms | `motion.morph` in a `GlassEffectContainer` | voice button greys (`onLightPressed`) ≈250 ms first | comp 6.6 | M |
| Orb rise, pop, line draw | conversation starts | ≈270 ms rise; pop and line in drawn steps | rise `.easeOut`-like ≈`motion.morph`; pop and line on `motion.boil` steps | "Connecting…" fades in/out (`motion.fade`) | comp 6.7 | M |
| Orb drawing | always | 83 ms per drawing | `motion.boil` | disc wobble, line, pills, wave | comp 6.8, 6.9 | M |
| Orb colour | turn changes | ≈1.5 s up, ≈1.7 s down | `motion.orbColor` | — | comp 6.10 | M |
| Conversation ends | tap × | press ≈120 + 250 ms; orb ≈100 ms; merge ≈100 ms; ended row ≈100 ms | `motion.press`, then `motion.morph`; ended row `motion.fade` + 19 pt rise | voice button fades in ≈380 ms; chat scrolls up | comp 6.11 | M |
| Ended row dismiss | × on the row | ≈200 ms | `motion.fade` + slide down | — | comp 6.11 | E |
| Mute | tap mic in a conversation | — | `.symbolEffect(.replace)` + `motion.press` | — | comp "Voice active…" | E |

### 3.5 Tasks and Make

| Animation | Trigger | Duration | Curve | Moves with it | Doc § | M/E |
|---|---|---|---|---|---|---|
| Section expand, Show N more | tap a header / link | — | `motion.list` | rows fade in place ≈200 ms | tasks 6.2 | E |
| Make loading | content arrives | ≈180 ms | `motion.fade` | skeleton out, hero + list + "+" in | tasks 6.8 | M |
| Tile preview swap | a preview is ready | ≈120 ms each | `motion.fade` | — | tasks 6.8 | M |
| Hero typing demo | Make shown | 33 ms per character; outline → page ≈170 ms; lines every ≈160 ms | linear typing; `motion.fade` | send ↑ dims | tasks 6.9 | M |
| List insertion | new files | ≈300 ms, settled ≈470 ms | `motion.list` | rows below slide; new rows fade in place | tasks 6.10 | M |
| Start | tap Start | — | outline-pill highlight; the row moves to Important with `motion.list` | — | tasks 6.11 | E |

## 4. Fits behind the tokens

rms in progress units, for the token's spring with the best start offset.
"Best" is the free fit.

| Table (doc §) | Best free fit | Token | rms at token |
|---|---|---|---|
| Customize present (nav 6.7) | 0.33 / 0 | `motion.sheet` | 0.009 |
| Customize present (ses 5) | 0.34 / 0.02 | `motion.sheet` | 0.004 |
| Task page present (tasks 6.4a) | 0.32 / 0 | `motion.sheet` | 0.008 |
| Add to chat present (comp 6.12) | 0.37 / 0.06 | `motion.sheet` | 0.023 |
| Instructions present (ses 6; dropped frames) | 0.29 / 0 | `motion.sheet` | 0.038 |
| More present (fnd, ses 3; start assumed) | 0.48 / 0.16 | `motion.sheet` (system) | 0.031 |
| Sessions cover (ses 1) | 0.51 / 0.16 | `motion.cover` | ≈0.005 |
| Sidebar open (nav 6.1, fnd) | 0.44 / 0.1 | `motion.panel` | 0.006–0.007 |
| Sidebar close (nav 6.2) | 0.39 / 0.06 | `motion.panel` | 0.007 |
| Tab pages: Make (tasks 6.7) | 0.38 / 0.04 | `motion.panel` | 0.006 |
| Tab pages: Tasks (tasks 6.1) | 0.39 / 0.02 | `motion.panel` | 0.021 |
| Tab indicator (nav 6.3) | 0.51 / 0.16 | `motion.tab` (0.5/0.15) | ≈0.016 |
| Modal expand (chat 6.7) | 0.47 / 0.16 | `motion.panel` | 0.012 |
| Session page zoom (ses 2) | 0.37 / 0.04 | `motion.zoom` | ≈0.008 |
| Task zoom close (tasks 6.5) | 0.44 / 0.1 | `motion.zoom` | ≈0.01 |
| Tuck (chat 6.3) | 0.42 / 0.2 | `motion.float` | 0.009 |
| Untuck (chat 6.4) | 0.41 / 0.24 | `motion.float` | 0.011 |
| Card glide (chat 6.2) | 0.44 / 0.24 | `motion.float` | 0.011 |
| List insertion (tasks 6.10) | 0.33 / 0.1 | `motion.list` | 0.005 |
| Dictation start (comp 6.1) | — | `motion.morph` | 0.031 |
| Dictation end (comp 6.3) | 0.27 / 0.18 | `motion.morph` | 0.045 |
| Keyboard (nav 6.9) | 0.26 / 0 | `motion.keyboard` | 0.005 |

The More sheet's two tables fit a bouncier spring than the other floating
sheets, but both assumed where the sheet started. Every floating sheet is
the system sheet, so the difference never reaches the code.

## 5. Rules for new features

1. **Use the system animation when the system has the component.** A
   sheet is `.sheet` with detents, a zoom is `.navigationTransition(.zoom)`,
   tabs are `TabView`, menus are `.contextMenu`, glass presses are
   `.interactive()`. Hand-roll only what the system doesn't provide, and
   then use the token's spring.
2. **Choose by what the thing is, not by how big it is:**
   - a new **settings or form** surface → a floating sheet, `motion.sheet`;
   - something that **grows from what you tapped** (a row, a card, a
     button that represents the content) → `motion.zoom`;
   - a **full-screen list you summon from the chrome** and dismiss with × →
     a cover, `motion.cover`;
   - a **screen-sized move** (a drawer, paging, a modal panel, chrome
     shifting) → `motion.panel`;
   - a **list insert, delete or expand** → `motion.list`, rows fading in
     place;
   - a **control changing shape** (a field growing, buttons splitting or
     merging, a selection ring moving) → `motion.morph`;
   - a **swap in place** (skeleton → content, icon A → icon B) →
     `motion.fade`;
   - a **press** → `motion.press`; never shrink a glass button;
   - a **floating object that docks** (like the needs-you card) →
     `motion.float`;
   - **live data** arriving at the bottom of a pinned list →
     `motion.instant`;
   - **attention** → `motion.needsPulse` on `accentNeedsLow` ↔
     `accentNeedsHigh`. Nothing else pulses.
3. **Things that move together share one animation.** The backdrop
   scales on the sheet's curve; the dim fades with the panel; a
   cross-fade that rides along uses the parent's curve, not its own. Put
   them in one `withAnimation` transaction.
4. **Bounce is rare.** Only `motion.cover`, `motion.float` and the system's
   release-velocity settles overshoot visibly. Everything else lands with
   no visible overshoot.
5. **Interruptible.** Springs only (no fixed-duration curves for moves), so
   a second tap or a drag picks the motion up from where it is. Interactive
   dismisses follow the finger 1:1 and hand the release velocity to the
   spring.
6. **Durations stay in the 180–450 ms band** for UI motion. Slower is for
   ambient state only (`motion.needsPulse`, `motion.orbColor`).
7. **Reduce Motion:** replace `motion.zoom`, `motion.cover`,
   `motion.panel` and `motion.float` moves with `motion.fade`; stop
   `motion.needsPulse` at `accentNeedsHigh`; keep `motion.boil` but at a
   still drawing.
8. **A new animation that fits none of the tokens** is measured or
   argued in its area doc, then added here and to foundations.md §6 as a
   token before it is used twice.
