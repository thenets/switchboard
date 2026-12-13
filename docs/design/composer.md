# Composer and voice

The input bar at the bottom of every chat, and everything it turns into:
focused with the keyboard, typing, dictation, the hands-free voice
conversation (the orb), the "Conversation ended" row, and the "Add to chat"
sheet behind its **+**.

Every value here was measured on the reference recording (1206×2622 at 60 fps,
a 3× iPhone, 402×874 pt). Positions are in pt from the screen's top-left
corner. Colours are sampled from flat areas. When a value is an estimate, the
text says so and why. **Tokens come from [`foundations.md`](foundations.md)**
and are written in backticks, with the raw value in parentheses the first time
they appear in a section. A reading within a token's tolerance is that token.
Values that belong to one component only (the orb's colours, the waveform's
geometry, the hint pill, the dictation discs, the ended row's details) stay
raw. Motion tokens are named here and specified in `motion.md`.

---

## 1. Purpose

The composer is how the person talks to the main session (in **Everything**),
to a channel, or to one worker session. It appears at these times in the video:

| s | What the composer does |
|---|---|
| 0–30 | **Idle** in Everything: "+ Message Switchboard · mic · voice button", above the tab bar. |
| 30.0–32.5 | **Focused**: the keyboard is up, the bar rides on it, the field is empty with a caret. |
| 32.5–39.5 | **Dictation**: a taller panel with the "Say “okay send” to send" hint, the words as they're heard, and a row with × · moving waveform · ■ · ↑. |
| 39.6–43.1 | **Dictation finished, text kept**: the panel shrinks to the typed-text layout (text on its own line, "+ · mic · ↑" below). |
| 43.1–47.0 | **Typing** with the keyboard: the same expanded layout above the keyboard; the text is selected and cut at 46.9 s, and the panel collapses back to one line. |
| 49.9–65.2 | **Voice conversation**: the bar splits into "+ Message Switchboard · mic · ×"; an orange orb above it shows "Connecting…", then listening (pills), thinking (flat line, brightening), speaking (a wave inside the disc). |
| 65.2–~104 | **"Conversation ended · 15s"** row with 👍 👎 × above the idle bar. It is still there on the Tasks tab at 104 s and gone when Everything is shown again at 129 s. Its dismissal is never shown. |
| 70, 86–92, 166–175 | **Session page composer**: "+ Message <agent>" with only a mic, no voice button, no tab bar under it; with the keyboard at 168–175 s. |
| 92.8–98.9 | **Add to chat sheet** from the **+**: medium detent, dragged to large, dragged back, closed with ×. |
| (still) | **Voice active outside the main chat**: from Luiz's screenshot of 04:19, not the video. A "Voice mode is active · mic · ×" row above the top bar (own section below). |
| 133–144 | **Channel composer** "+ Message · mic · voice button", including a *minimized* variant that sits in the tab bar's row next to a round chat button (139–141 s). |

---

## 2. Anatomy

### 2.1 Idle (no keyboard)

```
                  y=716   ┌──────────────────────────────────────────────┐
 x=16                     │ (+)  Message Switchboard          🎤   (|||) │  sizeComposer 52, capsule, glassField
                  y=768   └──────────────────────────────────────────────┘ x=386
                          gapComposerTab 12
                  y=780   [ tab bar … ]
   (+)   plus glyph, centre x 42
   text  placeholder, starts x 66.7
   🎤    mic glyph, centre x 315.8
   (|||) voice button: sizeSmallButton onLight disc, centre x 359.8, 5-bar wave glyph
```

### 2.2 Focused, empty (keyboard up)

```
 y=486 ┌──────────────────────────────────────────────────────┐
 x=8   │ (+) |Message Switchboard                   🎤   (|||) │ 52 pt, x 8…394 (marginKeyboard)
 y=538 └──────────────────────────────────────────────────────┘
       marginKeyboard 8
 y=546 [ keyboard: "Write with Siri" bar, keys … ]
```

### 2.3 With text (typing, or after dictation)

```
 y=440 ┌──────────────────────────────────────────────────────┐
       │  This is listening to me now.                         │ text line, x 21.7
       │                                                       │
       │ (+)                                        🎤    (↑)  │ button row, centre y 512
 y=538 └──────────────────────────────────────────────────────┘  98 pt, radiusGroup 26
```
Without the keyboard the same panel sits at 670–768 (x 16…386).

### 2.4 Dictation

```
 y=613.7 ┌────────────────────────────────────────────────────┐ x 16…386
         │ ┌────────────────────────────────────────────────┐ │
         │ │ Say “okay send” to send                     ×  │ │ hint pill 40 pt (621.7–661.7)
         │ └────────────────────────────────────────────────┘ │
         │  This is listening to me now.                      │ heard words, textDictating
         │                                                    │
         │ (×)  |||||||||||||·······················  (■)  (↑) │ row centre y 741.8
 y=767.7 └────────────────────────────────────────────────────┘ 154 pt, radiusGroup 26
   (×) dark 36 pt disc, centre x 42      waveform x 77.3…285
   (■) dark 36 pt disc, centre x 315.8   (↑) onLight 36 pt disc, centre x 359.8
```

### 2.5 Voice conversation

```
                        ╭───╮
           ─────────────┤ ● ├─────────────     orb: disc ≈46 pt, centre (201, 648)
                        ╰───╯                  line 84 pt wide (x 159…243)
                     Connecting…               footnote, centre y 700.7 (only while connecting)
 y=716 ┌───────────────────────────┐ ┌────┐ ┌────┐
 x=16  │ (+)  Message Switchboard  │ │ 🎤 │ │ ×  │   field 16…266, mic 274…326, × 334…386
 y=768 └───────────────────────────┘ └────┘ └────┘   all glassField, sizeComposer 52
```

### 2.6 Conversation ended

```
 y=644 ┌──────────────────────────────────────────────────────┐ x 16…386, 52 pt, chip fill
       │ ılı  Conversation ended                 👍   👎   ×  │
       │      15s                                             │
 y=696 └──────────────────────────────────────────────────────┘
       space20 gap
 y=716 [ idle bar ]
```

### 2.7 Add to chat sheet (medium detent)

```
 y≈415  ╭────────────────────────────────────────────────────╮  sheet x 8…394 (marginSheet), `sheet`
        │                     ▬▬▬▬▬                          │  sizeGrabber, 6 pt below the top
        │ (×)            Add to chat                  Photos │  row centre y 451.5
        │ ┌──────┬────────┬───────┬─────…                     │  photo strip ≈104 pt, bleeds right
        │ │   ┌────────────────────────────────────┐         │
        │ │   │ 🌸 Private Access to Photos         │         │  system banner over the strip
        │ │   │ Your photo library is shown here, … │         │
        │ │   │               OK                    │         │
        │ └───┴────────────────────────────────────┴───…     │
        │   ┌────────────────────────────────────────────┐   │
        │   │ 📷  Camera                                  │   │  card 1: 2 rows × 54, x ≈24…378
        │   │     ───────────────────────────────────── │   │
        │   │ 📄  Add files                               │   │
        │   └────────────────────────────────────────────┘   │  space16 gap
        │   ┌────────────────────────────────────────────┐   │
        │   │ ⊞   Plugins                              ›  │   │  card 2: 3 rows × 54
        │   │ ▤   Skills                               ›  │   │
        │   │ ▭   New session                          ›  │   │
        │   └────────────────────────────────────────────┘   │
 y≈866  ╰────────────────────────────────────────────────────╯
```
In the large detent the sheet is full width, its top at y ≈ 62, the header row at
y 100 and the strip at 148–252. The cards follow at 268 and 392.

---

## 3. Layout and measurements

### 3.1 The bar (all states share these)

| Part | Value |
|---|---|
| Idle capsule | x 16…386 (`marginScreen` 16), y 716…768, `sizeComposer` (52) tall, `capsule` |
| Idle bar → tab bar | `gapComposerTab` (12): composer bottom 768, tab bar top 780 |
| Focused capsule | x 8…394 (386 wide), y 486…538; side margins and gap above the keyboard are `marginKeyboard` (8) (keyboard top 546) |
| Material | Liquid Glass, `glassField` (#1B1B1B over black), with the glass rim of foundations §3.6 (measured here: a 1 px #545454–#585858 highlight along the top and bottom, almost none on the sides, and a lighter band #252525 for ~1.3 pt at the top fading over ~4 pt). The bar's discs (voice conversation) are the same glass |
| Page behind the bar | `bg` (#0E0E0E) darkens from y ≈ 687 and is `bgBottom` (#000000) from the bar's top edge down. In voice mode the black region starts higher, at y ≈ 622, behind the orb |
| **+** | 17×17 pt glyph, ~1.3 pt stroke, `iconPrimary` (#EDEAE9). Centre x = bar left + 26 (42 idle, 34 focused). Centre y = bar centre |
| Placeholder | "Message Switchboard" (main), "Message" (channel), "Message <agent>" (session). `bodyLarge` (17 regular), `textPlaceholder` (#898983). Starts 50.7 pt from the bar's left edge (x 66.7 idle). With focus, the caret takes x 56.8–58.8 and the placeholder starts at x 61 (53 from the edge) |
| Caret | 2 × 23 pt, `textSecondary` (#BAB7AF) (warm grey, not the accent) |
| Mic | SF Symbol `mic`, glyph 18 × 20 pt, `iconPrimary`. Centre 70.2 pt from the bar's right edge (x 315.8 idle, 323.8 focused) when the voice button is there; in the voice button's slot (26 pt from the right edge) when it isn't (session page) |
| Voice button | `sizeSmallButton` (36) disc, `onLight` (#FEFEFE), 8 pt from the bar's right edge (centre 26 pt in), vertically centred |
| Voice glyph | 5 vertical bars, 1.3 pt wide, **2.3 / 7.3 / 17.7 / 7.3 / 2.3 pt** tall, 4.1 pt apart, centred; `iconOnLight` (#0E0E0E) |
| Send button | Same `onLight` disc and slot; SF Symbol `arrow.up` ≈ 17 pt medium, `iconOnLight` |
| Typed text | `bodyLarge`, `textPrimary` (#EDEAE9; read #F6F6F4) |

### 3.2 Expanded (text present)

| Part | Value |
|---|---|
| Panel | 98 pt tall; `radiusGroup` (26), continuous; the same `glassField` (#1B1B1B–#1D1D1D) glass. Keyboard: x 8…394, y 440…538. No keyboard: x 16…386, y 670…768 |
| Text | `bodyLarge` (17), `textPrimary` (#EDEAE9). Starts 13.7 pt from the panel's left edge. First line: line box ≈ 16 pt below the panel top (cap top 20.7 pt below). Lines are 22 pt |
| Button row | 36 pt row whose centre is 26 pt above the panel's bottom (it stays where the one-line bar's buttons were). + at left + 26, mic at right − 70.2, ↑ at right − 26 |
| Text → buttons | `space16` (16) from the text line's bottom to the discs' top |

### 3.3 Dictation panel

| Part | Value |
|---|---|
| Panel | x 16…386, y 613.7…767.7 (**154 pt**), `radiusGroup` (26), `glassField` (#1C1C1C over black), glass rim as in 3.1 |
| Hint pill | inset 8 pt: x 24…378, y 621.7…661.7 (**40 pt**), `radiusHint` (16), fill **#252525** (component-only) |
| Hint text | "Say “okay send” to send", `footnote` (13 regular), `textSecondary` (#BAB7AF; read #B8B8AF), starts 12.7 pt into the pill, vertically centred |
| Hint × | 12 × 12 pt glyph (light stroke), `iconSecondary` (#BAB7AF), centre x 355.8 (22 pt from the pill's right edge) |
| Words | `bodyLarge` (17), `textDictating` (#97948E) while listening (cap top 690.7, i.e. a line box ≈ 24 pt under the pill). The placeholder "Message Switchboard" (`textPlaceholder`, #898983) shows until the first word |
| Row | centre y 741.8 (26 pt above the panel bottom) |
| × (cancel) | `sizeSmallButton` (36) disc **#2A2A2A** (component-only), centre x 42; × glyph 16 pt, ~2 pt stroke, `iconPrimary` (#EDEAE9; read #F6F6F4) |
| ■ (stop) | 36 pt disc #2A2A2A, centre x 315.8; a 12 × 12 pt rounded square (radius ≈ 3, estimated), `iconPrimary` |
| ↑ (send) | `onLight` (#FEFEFE) 36 pt disc, centre x 359.8, arrow `iconOnLight` (#0E0E0E). Disabled while starting: `onLightDisabled` (#6C6C6C) |
| Waveform | spans x 77.3…285 (16 pt after the × disc, 13 pt before the ■ disc), vertically centred on the row |
| Loud sample | a pill **2.67 pt wide**, 11–25 pt tall (max **25 pt**), `textPrimary` |
| Quiet sample | a dot 2.67–3 pt, `textSecondary` |
| Pitch | **6 pt** between samples |

### 3.4 Voice conversation

> **Superseded (Voice Prompt identity):** the orange orb is gone. Above the
> input the app now draws the Voice Prompt mark (52 pt) in the call's state,
> with the state's name under it in JetBrains Mono ("Connecting…",
> "Listening", "Working on it", "Replying", "Muted"); the talk button
> carries the mark on light. See foundations §3.9. The orb's measurements
> below (and §6.7–6.10) are kept as the record of the reference.

| Part | Value |
|---|---|
| Bar | `sizeComposer` (52), y 716…768. Field capsule x 16…266 (250 wide). Mic disc x 274…326 (52). × disc x 334…386 (52). `space8` (8) gaps. All three are Liquid Glass, `glassField` (discs read #1E1E1E–#222222 over black), the same rim as the field |
| Field contents | + at centre x 42; placeholder at x 66.7 (`textPlaceholder` #898983, `bodyLarge` 17), truncates at the field's end ("Message Switchboard" fits; nothing longer is shown) |
| Mic glyph | 18 × 20, `iconPrimary` (#EDEAE9), centred in its disc (x 300) |
| × glyph | 16 × 16, thin stroke, `iconPrimary`, centred (x 360) |
| Orb | centre **(201, 648)**, i.e. 68 pt above the bar's top. Disc diameter: 25 pt while it rises, **44** connecting, **47** listening, **45–46** thinking, **50–51** speaking. Its outline is hand-drawn, slightly out of round |
| Orb colours | dim **#7E4434** (connecting, listening; component-only); brightens through #954E3B, #A85640, #C26247 to `accent` (#D46A4D) at full brightness as the reply starts; back to dim after it |
| Line (connecting, thinking) | a white (#FFFFFF) hand-drawn stroke **≈3 pt** thick, x 159…243 (**84 pt**), across the disc's middle, with a wobble of ±1 pt |
| Pills (listening) | **15** white pills, ~3 pt wide, centres **5.6 pt** apart, x 161…240. Heights follow a bell: ~5.5 pt at the ends, up to **31 pt** at the centre while he speaks |
| Wave (speaking) | inside the disc, a white stroke ~2.7 pt thick forms **about 4 tall loops** (wavelength ≈ 13 pt), total height **25–41 pt** with the loudness; outside the disc the line continues flat to 84 pt wide with a small hand-drawn kink where it meets the disc |
| "Connecting…" | `footnote` (13 regular), `textSecondary` (#BAB7AF; read #B8B8AF), letter-spaced (83 pt wide), centred at y 700.7 (15.3 pt above the bar) |

### 3.5 Conversation ended row

| Part | Value |
|---|---|
| Row | x 16…386, y 644…696 (52 pt), radius ≈ 14 measured (within tolerance of `radiusHint`, 16), fill `chip` (#191919), a 1 px #2B2B2B hairline along the top |
| Gap to bar | `space20` (20) |
| Glyph | the 5-bar wave glyph at 11.3 pt tall, `iconSecondary` (#BAB7AF), centre (31.8, 669.8) |
| Title | "Conversation ended", `headline` (17 semibold), `textPrimary` (#EDEAE9; read #EBEBE7), starts x 49, cap centre y 660.5 |
| Subtitle | "15s" (seconds, rounded), `footnote` (13 regular), `textSecondary` (#BAB7AF), starts x 48.7, centre y 682 |
| 👍 | SF Symbol `hand.thumbsup`, 13 × 14 pt, `iconSecondary`, centre x 256.3 |
| 👎 | `hand.thumbsdown`, 13 × 14 pt, `iconSecondary`, centre x 307.5 |
| × | 11.7 pt glyph, thin, `iconSecondary`, centre x 360 (26 pt from the row's right edge) |

### 3.6 Add to chat sheet

| Part | Medium detent | Large detent |
|---|---|---|
| Sheet | floating, inset `marginSheet` (8): x 8…394, top ≈ 415, bottom 866; fill `sheet` (#151515); corners `radiusSheetTop` (38) / `radiusSheetBottom` (54) | full width, top ≈ 62 (corner radius not measured) |
| Grabber | `sizeGrabber` (57 × 4, #504F54), centre x 201, 6 pt below the sheet's top (centre measured y 420.7) | 6 pt below the top (y 68) |
| × button | `buttonFill` (#282828) glass disc, `sizeSheetButton` (44); × glyph 14 pt, `iconPrimary` (read #D4D2C5); centre (44.2, 451.7) | 16 pt from the edge, centre (37.7, 100) |
| Title | "Add to chat", `headline` (17 semibold), `textOnSheetTitle` (#FFFFFF), centred (x 201), same y as × | y 100 |
| "Photos" | `bodyLarge` (17 regular), `textSecondary` (#BAB7AF), right-aligned 16.7 pt from the sheet's right edge | |
| Photo strip | ≈ 104 pt tall, starts `marginInSheet` (16) from the sheet's left edge and **bleeds off the right edge** (it scrolls). Photos at their own aspect ratios, 1 pt apart, rounded corners ≈ 20 pt (estimated). y ≈ 497–600 | y 148–252 |
| Banner | iOS's limited-library notice over the strip, a translucent dark plate (#262322 over the photos) x 40…362: an icon and **"Private Access to Photos"** (≈15 pt semibold, white), two lines "Your photo library is shown here, but “Switchboard” can only access the items you select. Learn more…" (≈13 pt, white; "Learn more…" grey), and **OK** (≈15 pt semibold, #A9AA9C). Drawn by iOS | |
| Strip → card | `space16` (16) | 16 pt |
| Cards | inset `marginInSheet` (16) inside the sheet: x ≈ 24…378 (re-measured at 93.8 s); fill `sheetCard` (#1D1D1D); `radiusGroup` (26); `space16` apart | card 1 at 268, card 2 at 392 |
| Rows | **54 pt** tall. Icon: an SF Symbol ~18–20 pt, `iconSecondary` (#BAB7AF), centred 31.8 pt from the card's left edge. Label: `bodyLarge`, `textPrimary` (#EDEAE9), starting 53 pt from the card's left edge | |
| Chevron | `chevron.right`, 6 × 11 pt, `iconTertiary` (#7D7A75), 30 pt from the card's right edge (centre) | |
| Divider | `separator` (#303030, 2 px), from the label's start (card x + 52) to 20 pt before the card's right edge | |
| Rows | card 1: Camera (`camera`), Add files (`doc.badge.arrow.up`); card 2: Plugins (`square.grid.2x2`-like, two squares and a rounded square), Skills (`list.bullet.rectangle`-like), New session (`laptopcomputer`-like) | |
| Page behind | medium: the page recedes by `backdropScale` (system; 0.921 measured here) to a card inset 16 at the sides with its top at y ≈ 50, rounded to `radiusDisplay`, and dims with `dimSheet` (text lum 246 → 73) | covered |

### 3.7 Session page composer

| Part | Value |
|---|---|
| Bar | x 16…386, y 781…831 (`sizeComposer`, 52; read 50–52), no tab bar under it; 43 pt from the screen's bottom |
| Material | `glassField` (#1F1F1F over `bg`, with a #252525 top band and a #2B2B2B rim): lighter than in Everything because the backdrop is `bg`, not black |
| Contents | + (centre x 42), "Message <agent>" (x 66.7, `textPlaceholder` #898983), mic in the **trailing** slot (centre x 359.8). No voice button: voice conversations are only with the main session |
| Keyboard | same as 2.2: x 8…394, y 486…538 (`marginKeyboard` 8), mic centre x 367.8, caret at x 56.8 |

### 3.8 Minimized variant (channel chat, 139–141 s)

While the chat is scrolled up, the tab bar shrinks to one round chat button,
`sizeComposer` (52), at x 16…68, and the composer moves down into the tab bar's
row: a capsule at x 76…386 (310 wide), centre y ≈ 814, with + · "Message" · mic ·
voice button at their usual offsets from its edges (re-measured at 104 s). It is
the same `glassField` glass (reads #161614–#1A1A14 over the content). This belongs
with the tab bar (`Chrome.swift`); the composer only has to accept a narrower
width and the lower position.

---

## 4. States and variants

| State | What shows |
|---|---|
| **Idle, empty** | Capsule: + · placeholder · mic · voice button (main session or a channel); + · placeholder · mic (a worker session) |
| **Pressed voice button** | The disc turns `onLightPressed` (#B2B2B2, white at ≈ 70 %) for the ~250 ms until the conversation starts |
| **Focused, empty** | Margins `marginKeyboard` (8), the bar 8 pt above the keyboard, caret before the placeholder. Buttons unchanged (the voice button stays) |
| **Has text** | Expanded panel (2.3): the text on its own line, buttons below; ↑ replaces the voice button; the mic stays. **Any** text expands it, even one short line |
| **Multi-line** | Not shown in the video. Expected: the panel grows upward 22 pt per line, the button row stays put (estimated from the expanded layout; the cap on lines is unknown) |
| **Text selected** | System selection, handles and the Cut / Copy / AutoFill menu above the panel (46.0–46.9 s). Nothing custom |
| **Dictation, starting** | Panel 2.4 with the placeholder; ×, ■ visible; ↑ `onLightDisabled` (#6C6C6C) and no hint for ~300 ms; the waveform is empty |
| **Dictation, listening** | Hint shown, ↑ `onLight`, the waveform runs (dots when quiet, pills when loud), the heard words appear in `textDictating` (#97948E) |
| **Dictation, finishing** | (39.43 s) × turns into a ✳-like spinner glyph, ↑ dims (#B0B0B0, ≈ `onLightPressed`), ■ cross-fades to the mic, the waveform fades; then the panel collapses (6.3) and the words turn `textPrimary` |
| **Voice: connecting** | Orb small, then 44 pt dim with the line; "Connecting…" under it |
| **Voice: listening** | Dim disc with the 15 pills, which jump with his voice; his words go to the chat |
| **Voice: thinking** | Flat line; the disc brightens slowly toward `accent` (#D46A4D) |
| **Voice: speaking** | Bright disc (`accent`), a little larger, with the looping wave whose height follows the reply's loudness |
| **Voice: after speaking** | Flat line, disc fading back to dim |
| **Voice: × pressed** | The × disc swells (≈ 1.2×) and lightens (#222 → #2F2F2F): `motion.press` |
| **Conversation ended** | Row 3.5 above the idle bar; the voice button comes back |
| **Disabled / error** | Not shown in the video |

---

## 5. Interaction

| Gesture | Result |
|---|---|
| Tap the field | Focus; the keyboard comes up and the bar rides on it (6.4) |
| Tap **+** | Opens the Add to chat sheet (medium detent) |
| Tap mic (idle or focused) | Starts dictation: the keyboard goes down and the dictation panel rises (6.1) |
| Say words | They appear in `textDictating` in the field; loud samples become pills in the waveform |
| Say "okay send" | Sends what came before it (not shown in the video; the hint promises it) |
| Tap ↑ during dictation | Sends the text heard so far (not shown) |
| Tap ■ | Stops listening and keeps the text in the field (39.4 s): finishing state, then the expanded panel |
| Tap × (dictation) | Cancels dictation, restoring the field (not shown) |
| Tap × on the hint | Hides the hint for this dictation (not shown) |
| Tap ↑ with text | Sends (not shown in the main chat) |
| Tap the voice button | Starts a voice conversation (6.6) |
| Tap mic during a conversation | Mutes (not shown; implied by the button) |
| Long-press mic during a conversation | A menu with the "Interrupt by talking" switch (not in the video; Decisions) |
| Talk while the reply is read | Cuts the reply; the orb goes to listening (not in the video; Decisions) |
| Tap × during a conversation | Ends it; the "Conversation ended · Ns" row replaces the orb (6.11) |
| Say "bye" during a conversation | Switchboard says a short goodbye about what is still running, then ends it exactly as × does (not in the video; docs/voice-call.md "Ending with goodbye") |
| End a conversation | Nothing is left above the input: the ended row was removed (Luiz, 2026-12-12) |
| Tap × on the ended row | Dismisses it (not shown) |
| Sheet: drag the grabber/header up | Large detent (94.35 s); down: back to medium (97.2 s), with a small overshoot |
| Sheet: tap × | Dismisses it (98.5 s) |
| Sheet: tap "Photos" | Not shown (probably the full photo picker) |
| Sheet rows | Not tapped in the video. Camera and Add files open the system pickers; Plugins, Skills and New session push a list (chevrons) |

---

## 6. Motion

All times are video seconds. Progress tables use the frame where motion
begins as 0 ms. The recording repeats frames in pairs in places, so some steps
are 33 ms apart. Each animation names its token; the curves are in `motion.md`.

| Animation | Token |
|---|---|
| Dictation starts, dictation ends, field collapse / grow, bar split into discs and merge back | `motion.morph` (`.spring(duration: 0.2, bounce: 0)`) |
| Keyboard up / down, the bar riding on it | `motion.keyboard` (the system curve) |
| Hint fade, ↑ grey → white, ended-row entrance, "Connecting…" fade | `motion.fade` (`.easeOut(duration: 0.18)`) |
| × press on the voice bar | `motion.press` (native interactive glass) |
| Orb colour dim ↔ bright | `motion.orbColor` (`.easeOut(duration: 1.6)`) |
| Orb redraw | `motion.boil` (a new drawing every 1/12 s) |
| Add to chat present, detents, dismiss | `motion.sheet` (system `.sheet` with detents) |
| Voice row enter / leave, top-bar shift (chosen, not measured) | `motion.panel` (`.spring(duration: 0.42, bounce: 0.1)`) |
| Waveform scroll | linear, 100 pt/s (component-only) |

### 6.1 Dictation starts (mic tap, 32.50 s)

1. **Trigger**: tap on the mic while focused.
2. **What happens**: the focused bar disappears in **one frame** (32.50). The
   keyboard slides down (top 555 → off-screen in ≈ 230 ms, `motion.keyboard`).
   The dictation panel rises from just under the keyboard's top edge to its
   place, with its side margins easing 13 → 16 pt and its contents fading in
   (placeholder lum 70 → 139 over the same frames).
3. **Duration**: panel ≈ **185 ms**. Then, about 300 ms after the tap, the **hint
   fades in** (≈ 150 ms) and **↑ goes from `onLightDisabled` to `onLight`**
   (≈ 200 ms). That is the cue that the mic is live.
4. **Token**: panel `motion.morph` (`.spring(duration: 0.2, bounce: 0)`, the best
   fit to the table below); hint and ↑ `motion.fade` (`.easeOut(duration: 0.18)`).

Panel top edge (pt):

| t (ms) | 0 | 33 | 67 | 100 | 133 | 150 | 183 |
|---|---|---|---|---|---|---|---|
| top y | 646.0 | 633.3 | 622.3 | 616.3 | 615.7 | 614.0 | 613.7 |
| progress | 0 | 0.39 | 0.73 | 0.92 | 0.94 | 0.99 | 1.00 |

Hint pill fill (lum 28 → 37) and ↑ (lum 108 → 254), from 32.85 s
(`motion.fade`):

| t (ms) | 0 | 33 | 67 | 100 | 133 | 167 | 200 |
|---|---|---|---|---|---|---|---|
| hint | 0.0 | 0.5 | 0.7 | 0.9 | 1.0 | 1.0 | 1.0 |
| ↑ | 0.17 | 0.34 | 0.60 | 0.78 | 0.91 | 0.98 | 1.0 |

### 6.2 The dictation waveform

1. **Trigger**: dictation listening; a new sample every **60 ms (≈ 16.7 per s)**.
2. **Motion**: the whole line scrolls **left at a constant 100 pt/s** (5 px per
   frame at 3×). Samples are 6 pt apart, and new ones enter at the right end
   (x ≈ 285).
3. **Reaction**: a quiet sample is a 3 pt dot (`textSecondary`, #BAB7AF). A loud
   sample is a rounded pill (`textPrimary`, #EDEAE9) whose height follows the
   level, **11–25 pt**. The newest pill **grows in over ≈ 100–130 ms** (seen
   heights 3 → 12 → 16 → 18 → 20 → 22 → 23 pt across 7 frames) and then keeps its
   height while it scrolls.
4. **Ends**: the two oldest samples at the left end (x 77–83) shrink to 0.3–2 pt,
   so the line tapers in over ≈ 12 pt instead of being cut.
5. **Start**: the line begins empty and fills from the right at the same speed
   (≈ 2 s to fill the 208 pt).
6. **Curve**: linear scroll, 100 pt/s (component-only, no token).

Tracking one pill (its centre x in px at 3×):

| frame (16.7 ms) | 0 | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 | 10 | 11 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| x | 740 | 735 | 730 | 725 | 720 | 715 | 710 | 705 | 700 | 695 | 690 | 685 |

### 6.3 Dictation ends with ■ (39.43–39.82 s)

1. **Trigger**: ■ tapped (39.43): the finishing state (× → spinner, ↑ dims).
2. **Then** (39.58) the hint fades out (≈ 50 ms, `motion.fade`) and the panel's
   **top edge drops** 613.7 → 670 while its bottom stays at 767.7. The words stay
   at the same y and go from `textDictating` (#97948E) to `textPrimary` (#EDEAE9)
   (≈ 170 ms, `motion.fade`). Dark discs fade, ✳ cross-fades to +, ■ to the mic,
   and ↑ comes back to `onLight`.
3. **Duration**: **≈ 233 ms**.
4. **Token**: `motion.morph` (`.spring(duration: 0.2, bounce: 0)`): a steep start
   and a long soft tail, no overshoot.

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 200 | 233 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| top y | 613.7 | 615.3 | 623.3 | 632.7 | 640.0 | 643.3 | 653.0 | 664.0 | 665.3 | 666.7 | 668.3 | 669.7 | 670.0 |
| progress | 0 | .03 | .17 | .34 | .47 | .53 | .70 | .89 | .92 | .94 | .97 | .99 | 1 |

### 6.4 The keyboard comes up under the expanded panel (43.12 s)

1. **Trigger**: tap on the text.
2. The panel rides on the keyboard: top 670 → 440 (230 pt), the margins
   `marginScreen` (16) → `marginKeyboard` (8).
3. **Duration**: **≈ 400 ms** (to within 0.5 pt by 300 ms).
4. **Token**: `motion.keyboard` (the system keyboard curve, critically damped).
   Follow the keyboard (the bar in the keyboard's safe area); don't animate it
   separately.

| t (ms) | 0 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 200 | 217 | 250 | 300 | 400 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0 | .10 | .24 | .37 | .50 | .61 | .71 | .78 | .93 | .95 | .97 | .99 | 1 |

### 6.5 The field collapses to one line when the text is cleared (46.97 s)

1. **Trigger**: the last character goes (here, Cut).
2. The panel's top edge drops 440 → 486 (46 pt). The caret slides diagonally from
   the start of the text line (x ≈ 22) into the inline position (x 56), and the
   placeholder fades in. ↑ becomes the voice button (cross-fade).
3. **Duration**: **≈ 183 ms**.
4. **Token**: `motion.morph` (`.spring(duration: 0.2, bounce: 0)`).
5. **Growing** (inline → expanded on the first character) is not filmed. Use the
   same token.

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 183 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| top y | 440.0 | 441.7 | 451.0 | 467.0 | 474.0 | 478.7 | 481.7 | 483.7 | 484.7 | 485.3 | 486.0 |
| progress | 0 | .04 | .24 | .59 | .74 | .84 | .90 | .95 | .97 | .99 | 1 |
| caret x | – | – | 28.7 | – | – | 50.7 | 52.7 | 54.3 | 55.0 | 55.3 | 56.0 |

### 6.6 Starting a voice conversation: the buttons split (50.18 s)

1. **Trigger**: the voice button tapped (≈ 49.9). It turns `onLightPressed`
   (#B2B2B2) and stays so ~250 ms.
2. **Morph**: the voice button disappears in one frame; then the **× disc buds off
   the capsule's right end** (x 334…386), and **~100 ms later the mic disc buds off**
   (x 274…326). Each time the field capsule's right edge pulls in, like a liquid-glass
   split. The placeholder and + don't move.
3. **Duration**: ≈ **183 ms** for both.
4. **Token**: `motion.morph` (`.spring(duration: 0.2, bounce: 0)`) per disc,
   staggered by 0.1 s. Build it as a `GlassEffectContainer` with a
   `glassEffectID` on the field and each disc, so the glass morphs.

| t (ms) from 50.183 | 0 | 17 | 33 | 67 | 83 | 100 | 117 | 150 | 183 |
|---|---|---|---|---|---|---|---|---|---|
| field right edge | 386 | 333.3 | 330.0 | 328.3 | 327.0 | 270.0 | 267.3 | 266.3 | 265.7 |
| discs | – | × | × | × | × | × + mic | × + mic | × + mic | × + mic |

### 6.7 The orb appears and "Connecting…" (50.27–52.25 s)

1. **Trigger**: the conversation starts.
2. **Rise**: a small dim disc comes up from behind the bar's top edge at the
   screen centre. It appears ≈ 37 pt wide and shrinks to **25 pt** as it rises
   **≈ 45 pt** (centre y 699 → 655) in ≈ **270 ms**, with an ease-out
   (component-only). "Connecting…" fades in at the same time (`textSecondary`,
   `motion.fade`).
3. **Pop**: at ≈ 50.67 the disc grows to 28 pt and then **44 pt** in two drawn steps
   (~100 ms apart), its centre settling at 648. This is a flipbook jump on the
   `motion.boil` clock, not a smooth scale.
4. **Line**: at 50.83 the line starts as a dot at its left end (x 159) and is full
   width (84 pt) by 50.93: it **draws left to right in ≈ 100 ms** (two drawings).
5. **Connecting → active**: "Connecting…" fades out around **52.1–52.25** (≈ 150 ms,
   estimated from the 4 fps contact sheet; `motion.fade`). Nothing else changes
   until the first speech (53.8 s), when the line turns into the pills at once.

| t (ms) from 50.267 | 33 | 67 | 100 | 133 | 167 | 200 | 233 | 267 | 367 | 400 | 500 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| centre y | 698.7 | 689.5 | 676.3 | 671.8 | 664.2 | 658.8 | 657.5 | 656.2 | 654.8 | 651 | 648.3 |
| width | 37 | 34.7 | 31 | 29 | 27 | 26 | 25.7 | 25 | 25 | 27.7 | 43.7 |

### 6.8 The orb's drawing: 12 fps "boil"

1. **What**: in every state the orb is redrawn as a slightly different hand-drawn
   frame **every 83 ms (5 video frames, 12 fps)**: the disc's outline wobbles by
   ±0.3–0.7 pt and the line's wobble changes. Measured hold lengths were 5 frames
   in each state (connecting, listening, thinking, speaking, after).
2. **Token**: `motion.boil`. Do not animate the wobble continuously at 60 fps:
   step it at 12 fps (e.g. `TimelineView(.periodic(from: .now, by: 1/12))`), with
   3–4 variant drawings or a seeded noise that changes per step.
3. Colour, unlike shape, changes smoothly (6.10).

### 6.9 Listening and speaking: how the orb reacts to speech

**Listening (53.8–56.3 s).** 15 pills across the line. The centre pills' heights
follow his voice: peak total height per drawing, at 12 fps (`motion.boil`):

| t (s) | 53.75 | 53.85 | 53.95 | 54.10 | 54.35 | 54.50 | 54.75 | 55.00 | 55.10 | 55.20 | 55.45 | 55.60 | 55.85 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| tallest pill (pt) | 3 | 14 | 27 | 25 | 23 | 26 | 19 | 12 | 8 | 22 | 11 | 4 | 23 |

The envelope across the 15 pills is a bell (sample at 54.0 s): 5.7, 6.3, 6.3, 7.7,
8.7, 10.7, 23.7, **31.3**, 16.7, 10.0, 8.3, 7.3, 6.7, 6.7, 5.0 pt. When he stops,
all pills drop to ~3–6 pt dots within one or two drawings. The disc stays dim and
≈ 47 pt.

**Speaking (58.4–63.4 s).** The disc is bright (`accent`) and grows to
**50–51 pt**. Inside it, a white line loops up and down about **4 times**
(wavelength ≈ 13 pt). Its **total height follows the reply's loudness, 25–41 pt**
(sample: 41, 38, 36, 34, 35, 38, 37, 36, 36, 33, 29, 25 pt over 1 s from 59.5 s).
The loops shift a little between drawings (≈ 1–2 pt), a slow drift to the right,
not a fast travel. Outside the disc the line is flat. When speech pauses, the wave
flattens to the plain line.

### 6.10 Orb colour: dim ↔ bright

1. **Trigger**: the turn changes. After his last words it **starts brightening
   during "thinking"** (≈ 56.85 s), well before the reply is heard (58.4 s). After the
   reply it fades back (from 63.45 s).
2. **Token**: `motion.orbColor` (`.easeOut(duration: 1.6)`), an exponential
   ease-out. Up: ≈ 1.5 s to reach 98 %. Down: ≈ 1.7 s and still at 7 % when the
   call ended. Interpolate in RGB between #7E4434 and `accent` (#D46A4D).

Progress = (R − 0x7E) / (0xD4 − 0x7E):

| up: t (ms) from 56.85 | 67 | 150 | 233 | 317 | 400 | 483 | 567 | 650 | 733 | 817 | 983 | 1150 | 1400 | 2070 | 2570 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | .20 | .31 | .40 | .47 | .53 | .60 | .63 | .69 | .72 | .77 | .84 | .87 | .94 | .98 | 1 |

| down: t (ms) from 63.45 | 50 | 133 | 217 | 300 | 383 | 467 | 550 | 633 | 717 | 800 | 967 | 1133 | 1300 | 1583 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress (to dim) | .05 | .12 | .20 | .28 | .34 | .45 | .50 | .57 | .63 | .70 | .80 | .83 | .88 | .93 |

### 6.11 Ending the conversation and the ended row (64.92–65.93 s)

1. **Trigger**: tap on ×.
2. **Press** (64.92–65.30): the × disc swells to ≈ 1.2× (52 → ≈ 64 pt) and lightens
   (#222 → #2F2F2F) in ≈ 120 ms, then shrinks back over ≈ 250 ms. Token:
   `motion.press`, the native interactive glass
   (`.glassEffect(.regular.interactive())`).
3. **Orb exit** (65.13–65.22): the orb jumps ≈ 75 pt up, shrinks to ≈ 30 pt and is
   gone the next drawing. Effectively a ≈ 100 ms fly-up and fade, on the
   `motion.boil` clock.
4. **Buttons merge** (65.48–65.58): the field capsule stretches right over the mic
   and × discs, which shrink into it: the right edge goes 266 → 284 → 301 → 386 in
   **≈ 100 ms**, the reverse of 6.6. Token: `motion.morph` (`.spring(duration: 0.2,
   bounce: 0)`) through the same `glassEffectID`s. The voice button fades in on the
   merged bar, lum 103 → 254 over ≈ 380 ms (65.55 → 65.93); use `motion.fade`.
5. **Ended row appears** (65.57–65.68): it slides up from behind the bar into its
   slot (top 663 → 644, ≈ 19 pt) while it fades in (title lum 84 → 236). That takes
   **≈ 100 ms**, an ease-out with no overshoot. Token: `motion.fade`
   (`.easeOut(duration: 0.18)`). The chat above scrolls up to make room at the
   same time.

| t (ms) from 65.567 | 0 | 17 | 33 | 50 | 67 | 83 | 100 |
|---|---|---|---|---|---|---|---|
| row top y | – | 663.3 (first) | 663.3 | 652.7 | 644.3 | 644.0 | 644.0 |
| title lum | 84 | 165 | 189 | 216 | 227 | 236 | 236 |

6. **Dismissal**: not in the video (the row survives a tab switch at 102–104 s and
   is gone by 129 s). Recommendation: × fades it out and slides it down behind the
   bar (the reverse of the entry, `motion.fade`), and it also goes when a new
   message is sent or the chat is left.

### 6.12 Add to chat: presenting (92.93 s)

1. **Trigger**: tap on **+**.
2. The sheet slides up from the bottom to the medium detent. The page behind
   recedes by `backdropScale` (system; 0.921 here) and dims with `dimSheet` (text
   lum 246 → 73 over ≈ 300 ms). The strip first shows a spinner and
   **"Loading…"** (≈ 600 ms); the photos and the permission banner appear at
   ≈ 93.55 s.
3. **Duration**: **≈ 420 ms**.
4. **Token**: `motion.sheet` (system `.sheet` with
   `.presentationDetents([.medium, .large])`); don't hand-roll it.

Title row centre y (start taken as 880, off-screen):

| t (ms) | 17 | 33 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 200 | 217 | 250 | 267 | 317 | 367 | 417 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| y | 820 | 767 | 716 | 647 | 610 | 579 | 541 | 521 | 507 | 494 | 480 | 466 | 462 | 455 | 452 | 449 |
| progress | .14 | .26 | .38 | .54 | .63 | .70 | .79 | .83 | .87 | .90 | .93 | .96 | .97 | .99 | .99 | 1 |

### 6.13 Add to chat: detents and dismissal

All three are `motion.sheet` (the system sheet with detents).

- **Up to large** (94.35–94.78): follows the finger. The title goes 449 → 100 in ≈ 430 ms
  and the sheet goes from floating with a `marginSheet` (8) inset to edge-to-edge as
  it rises.
- **Back to medium** (97.2–97.68): after release it **overshoots by ≈ 9 pt**
  (title to 458) and settles at 449 within ≈ 250 ms. It is the system spring
  with the release velocity.

| t (ms) from 97.417 | 0 | 17 | 67 | 117 | 150 | 200 | 267 |
|---|---|---|---|---|---|---|---|
| title y | 448 | 454 | 458 | 456 | 453 | 451 | 449 |

- **Dismiss with ×** (98.5 tap; sheet moves 98.65–98.86): it accelerates away and
  leaves the screen in **≈ 220 ms**, while the dim fades (text lum 73 → 246 by 99.0).

| t (ms) from 98.65 | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 183 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| title y | 455 | 483 | 532 | 579 | 655 | 697 | 736 | 768 | 796 | 818 | 837 | 852 |

- **Tab switch**: the sheet's only "tab" is the **Photos** label top right. It is never
  tapped in the video, so no tab-switch animation can be measured (see Open questions).

---

## Voice active outside the main chat

**Source**: not the video. Luiz's screenshot
`inbox/Screenshot 2026-12-12 at 04.19.59.png` (1206×2622, 3×, so px ÷ 3 = pt). It
shows a voice conversation running while the **Tasks** tab is open.

**Decided by Luiz**: while voice mode is active, **every screen except the main
chat ("Everything")** shows the "Voice mode is active" row above the top bar. That
includes channel chats, Tasks, and full-screen pages such as the session page
and the Sessions cover. Partial sheets (Add to chat, More, Customize …) don't draw
their own row; it stays on the page behind them. The main chat keeps the
in-composer voice UI (2.5): the orb above the input and "+ Message Switchboard ·
mic · ×".

### Anatomy

```
 status bar (time, island, battery)
 y=71   ┌────────────────────────────────┐ ┌────┐ ┌────┐
 x=16   │ ılı  Voice mode is active      │ │ 🎤 │ │ ✕  │   pill 16…266 · mic 274…326 · × 334…386
 y=121  └────────────────────────────────┘ └────┘ └────┘   (× glyph warningSalmon)
        space12
 y=133  (≡)              Tasks              (⊞ • | L)      the normal top bar, down voiceRowShift 60
 y=179
```

### Measurements

| Part | Value |
|---|---|
| Row | y 71…121 (50 tall, `sizeComposer`), centre y ≈ 96, which is where the top bar's centre normally is (`topBarY` 72, centre 96). Same x geometry as the in-chat voice bar (3.4): **pill x 16…266 (250 wide), mic disc x 274…326, × disc x 334…386, `space8` (8) gaps** |
| Pill | `capsule`, Liquid Glass `glassField` (#252525 over `bg`), with the glass rim of foundations §3.6 (read: a #2B2B2B top band, rim #323232 top / #2D2D2D bottom). Page background `bg` (#0E0E0E; the screenshot reads #0B0B0B, the same token) |
| Wave glyph | the 5-bar glyph (as in the voice button) at **18 pt** tall, `iconPrimary` (#EDEAE9; read #F0EFEC), centre x 43.8 (27.8 pt into the pill) |
| Label | "Voice mode is active", `subhead` medium (14 medium; cap height 9.7 pt), slightly letter-spaced (128 pt wide), `textPrimary`, starts at x 64.3, centred vertically |
| Mic disc | `sizeComposer` (52; read 50–52) glass disc, `glassField` (#262626 over `bg`). `mic` glyph 18 × 20 pt, `iconPrimary`, centre x 299.8 |
| × disc | the same disc; × glyph **16 × 16 pt, ~1.3 pt stroke, `warningSalmon` (#DE8481)**, centre x 359.8 |
| Gap to the top bar | `space12` (12; read 12.3): row bottom 121 → top-bar buttons' top 133 |
| Top bar shift | the top bar (≡, the title, the ⊞/avatar pill) moves down `voiceRowShift` (60): its button centre goes from y ≈ 96 (video, 104.5 s) to **≈ 156**; the circles span 133…179. Everything under it moves down by the same 60 pt, and `scrimTop` grows by 60 |

The row reuses the composer's voice-bar geometry exactly, so it can be the
**same view** (`VoiceModeBar`'s three glass shapes), placed at the top instead of
the bottom. Only the field's contents change: the wave glyph and "Voice mode is
active" replace the + and the placeholder. The × turns `warningSalmon`.

### Behaviour

- **The conversation outlives the screen.** `VoiceMode` (and its `CallController`)
  must live above the tabs and pages, at the app-shell level (`AppShell.swift`, a
  composer-owned environment object injected there), not inside `Composer`. Today it
  is a `@State` inside `Composer` and dies with the chat view.
- **Placement.** Main chat: the orb and the in-composer bar (2.5), no top row. Every
  other screen (channel chats, Tasks, the session page, the Sessions cover):
  the top row, and that screen's own input (e.g. "Add a task…", a channel's
  "Message") stays as it is, with no orb.
- **Mic** toggles mute/unmute (`call.muted`). Its muted glyph isn't shown; use
  `mic.slash` (assumption).
- **×** ends the conversation (`VoiceMode.stop()`). The "Conversation ended · Ns"
  row then shows above the main chat's composer as in 3.5 (assumption: the
  screenshot doesn't show what the other screen does after ending).
- **Tapping the pill returns to the main chat** (assumption, not shown) so the
  person sees the orb and the transcript.
- The orb's states (listening, speaking) aren't shown in the row; the glyph is static
  in the screenshot. Whether it animates is unknown.

### Motion (chosen tokens, not measured)

The screenshot is a still. These are chosen tokens, not measurements.

| Change | Token |
|---|---|
| Leaving the main chat while voice is on | The row comes in from under the status bar (`offset(y: −60 → 0)`, opacity 0 → 1) while the top bar and content move down `voiceRowShift` (60), all `motion.panel` (`.spring(duration: 0.42, bounce: 0.1)`). The orb and the in-composer bar leave with the chat itself (no extra animation) |
| Returning to the main chat | The reverse, `motion.panel`: the row slides up under the status bar and fades, and the top bar moves back up |
| × tapped in the row | `motion.press` on the × disc (swell ≈ 1.2×), then the three shapes merge leftward into the pill with `motion.morph` (`.spring(duration: 0.2, bounce: 0)`, as in 6.11), then the row leaves and the top bar moves up with `motion.panel` |
| Mic tapped | Cross-fade `mic` ↔ `mic.slash` with `.symbolEffect(.replace)`, plus `motion.press` |
| Voice started from another screen | Not possible in the design shown (the voice button lives in the main chat's and channels' composer); if it is ever added, use the "leaving the main chat" entrance |

The rest of the screenshot (the Tasks tab under the pushed-down top bar: channel
filter, empty state, "Add a task…") is described in `tasks.md` §2.1b.

---

## Decisions for the rebuild

Not measurable in the video, so decided while rebuilding `Composer.swift` and
`VoiceMode.swift` (Luiz: "implement the way you think it's better"). Each
says why.

- **Glass.** The field and the panels are `.glassEffect(.regular)`, **not
  interactive**: an interactive field would swell under the finger while he
  types or selects text. The discs (mic, × of the voice bar, the sheet's ×)
  are `.regular.interactive()`, which is `motion.press`. The system glass is
  tinted black 15 % so it renders `glassField` (#1B1B1B over black; the
  simulator reads #1B1B1B); before iOS 26 the same shapes draw a
  `glassField` veil with the lit rim of foundations §3.6.
- **Page behind the bar.** The composer paints `bgBottom` itself, from its
  bar's top edge down (from the orb's top in a conversation), with the
  `bgBottomFadeStart…End` band (33 pt) fading in above it. That gives the
  black from y ≈ 687 when idle and from y ≈ 622 in voice mode (§3.1)
  without the chat screen knowing the composer's state.
- **Glyph sizes.** SF Symbols draw smaller than their point size, so the
  code picks the point size that draws the measured box: + 21 pt (17 × 17),
  × 20.8 pt (16 × 16), the mic 19.5 pt stretched 1.3× wide (18 × 20), and
  1.3 × the box for the small × glyphs (hint 12, ended row 11.7, sheet 14).
  Checked against the stills to ±0.5 pt.
- **Dictation start.** For 300 ms after the mic tap ↑ is `onLightDisabled`
  and can't be tapped, and the hint isn't shown; then both come in with
  `motion.fade` (§6.1). The mic is disabled while dictating.
- **Voice button press.** It holds `onLightPressed` for 250 ms, then the
  conversation starts and the bar splits (§6.6), so the grey is seen even
  on a quick tap.
- **The split.** × buds first and the mic 100 ms later, each with
  `motion.morph` inside the composer's `GlassEffectContainer`; the field
  shares one `glassEffectID` between the idle bar and the voice bar, so the
  merge on end is the system's reverse morph.
- **The orb.** Its rise, pops and line follow §6.7 (rise 0–270 ms ease-out
  37 → 25 pt, pops at 400 and 500 ms, line half drawn at 560 ms and full at
  660 ms); after that it redraws only on the `motion.boil` clock (12 fps),
  each step a seeded variant, so a step always looks the same. Colour is
  the one smooth change (`motion.orbColor` on the disc's fill). With Reduce
  Motion it skips the rise and holds one drawing. Leaving, it jumps 75 pt
  up, shrinks to 0.6 and fades, on the conversation's `motion.morph`.
- **No meter.** When there is no audio level (the demo switch,
  `SB_CALL_SAY`) heard words kick the pills, and a reply gets a made-up
  loudness per drawing so the wave still moves.
- **Listening pills.** A bell across the 15 pills (the centre one reaches
  31 pt at full voice, its neighbours ≈70 %, the ends stay 3.5–5.7 pt
  dots), each pill jittered per drawing.
- **Mute** shows `mic.slash`, swapped with `.symbolEffect(.replace)`.
- **Barge-in** (`docs/voice-call.md`, "Barge-in"). Neither recording
  shows Luiz talking over a reply (video 1's conversation, 49.9–65.2 s, is
  listen → think → speak → end; video 2 has no voice), and it is audio, so
  nothing new is drawn: the orb goes from speaking to listening by the
  ordinary turn change, the listening size on the next `motion.boil`
  drawing, pills instead of the wave, bright → dim with `motion.orbColor`.
  No "your turn" tone: he is already talking. The on/off switch
  ("Interrupt by talking", on by default) is a context menu on the mic
  disc: the disc that is about the microphone, and out of the way of a tap
  (which still mutes).
- **Ended row.** A chosen 👍 / 👎 is the filled symbol in `iconPrimary`;
  unchosen ones stay `iconSecondary`. × dismisses it with the reverse of
  its entrance (down 19 pt and fade, `motion.fade`).
- **Channels.** The voice button shows in a channel's composer too (§1,
  133–144 s). Starting a conversation opens Everything, where the main
  session receives and answers spoken turns. Browsing a channel during the
  call shows the voice row with “Return to conversation” above the top bar.
  The channel keeps its own history and receives typed messages.
- **Add to chat.** The strip shows a small spinner and "Loading…"
  (`subhead`, `textSecondary`) for 600 ms, then fades to sample photos
  (`motion.fade`) at mixed aspect ratios (3:4, 4:3, 1:1, 9:16) 1 pt apart,
  clipped to 20 pt corners, scrolling and bleeding off the right edge. The
  limited-library notice is drawn by the sample (on a real library iOS
  draws it). The page behind is whatever the system sheet does: we don't
  hand-roll `backdropScale` or `dimSheet`.

---

## 7. Mapping to Switchboard

**Backend.**
- Send: `api.send(session:text:)` (main session or a worker session),
  `api.sendChannel(_:text:)` (a channel).
- Dictation: `Voice` (on-device speech). "okay send" is parsed in the app
  (`Composer.withoutSendPhrase`).
- Voice conversation: `VoiceMode` wraps `CallController` (`Call.swift`), with
  `ServerLine` to the main session. What he says and what it answers land in the
  chat as ordinary messages. Its `Phase` maps to the orb's moods.
- No "Conversation ended" row and no 👍 👎: Luiz removed both (2026-12-12). When a conversation ends the bar simply goes back to idle.
- Add to chat: Camera and Add files can feed an attachment upload (none exists yet).
  Plugins and Skills have no backend. **New session** maps to starting a worker
  session (as in the Sessions sheet). Sample content is fine for this pass.

**Branding.**
- The placeholders are **Message Switchboard** (main), **Message <agent>** (a
  worker session, e.g. "Message opencode") and **Message** (channels).
- The limited-library banner is drawn by iOS from the app name, so it says
  “Switchboard” by itself.
- The orb and the wave glyphs are our own drawings: no logo is involved.

**Files.**
- `ios/Sources/Composer.swift`: `Composer` (idle, focused, typing, dictation),
  `WaveGlyph`, `WaveSamples` and `DictationWave`, `AddToChatSheet`, `SampleList`.
- `ios/Sources/VoiceMode.swift`: `VoiceMode`, `VoiceOrb` (with `OrbMood` and
  `LevelMeter`), `VoiceModeBar`, `EndedRow`, and `VoiceBar` (for the old screens).
- `ios/Sources/Chrome.swift`: the minimized variant (3.8) and the voice row's place
  above the top bar.
- `ios/Sources/AppShell.swift`: where `VoiceMode` has to live.

**Where the current code differs from the video.**

**`ios/Sources/Composer.swift`**
1. **[P1]** Code draws the bar and panels as a flat `ComposerStyle.fill` (#1C1C1C)
   with a gradient stroke; design: Liquid Glass `glassField`
   (`.glassEffect(.regular.interactive(), in: .capsule)`, panels `radiusGroup`), §3.1.
2. **[P1]** Code inserts `VoiceModeBar` with `.scale(0.98)` + opacity; design buds
   the × disc off, then the mic, in a `GlassEffectContainer` with `glassEffectID`
   (`motion.morph`), and merges back on end, §6.6, §6.11.
3. **[P1]** Code sets `canTalk` false for channels; design shows the voice button in
   channel composers too (133–144 s), §1, §4.
4. **[P1]** Add to chat: code draws 4 fixed sample tiles in a 104 pt box; design is a
   horizontally scrolling strip that bleeds off the right edge, mixed aspect ratios,
   starting with a "Loading…" spinner, §3.6, §6.12.
5. **[P1]** Add to chat ×: code is a flat `Color(white: 40/255)` circle with a 19 pt
   light glyph; design is a `buttonFill` glass disc, `sizeSheetButton`, 14 pt glyph,
   `motion.press`, §3.6.
6. **[P2]** Code: Composer bottom padding 12 + `TabBar` top padding 13 = 25 pt
   between bar and tab bar; design `gapComposerTab` 12 (768 → 780), §3.1.
7. **[P2]** Code animates `dictating`, `expanded`, `focused` and `ended` with
   `.snappy(duration: 0.3)` and `conversation` with `.snappy(0.35)`; design
   `motion.morph` (0.2/0) for dictation start/end and collapse/grow,
   `motion.keyboard` for focus, `motion.fade` for the ended row, §6.
8. **[P2]** Code `WaveSamples.rate = 33` scrolls at 200 pt/s; design 16.7 samples/s,
   100 pt/s, §6.2.
9. **[P2]** Code shows a new waveform pill at full height; design grows it in over
   ≈ 100–130 ms, §6.2.
10. **[P2]** Code shows ↑ white at once when dictation starts; design `onLightDisabled`
    and no hint for ~300 ms, then both `motion.fade` in, §6.1.
11. **[P2]** Code dims ↑ to white 0.55 (#8C8C8C) while finishing; design #B0B0B0
    (≈ `onLightPressed`), §4.
12. **[P2]** Code has no pressed state on the voice button; design `onLightPressed`
    for ~250 ms, §4, §6.6.
13. **[P2]** Hint pill: code radius 20, × 15 pt in white 0.76; design `radiusHint`
    16, × 12 pt `iconSecondary`, §3.3.
14. **[P2]** Caret: code tint white 0.68 (#ADADAD); design `textSecondary`
    (#BAB7AF), §3.1.
15. **[P2]** Add to chat grabber: code 60 × 5, 5 pt from the top; design
    `sizeGrabber` 57 × 4, 6 pt below the top, §3.6.
16. **[P2]** Add to chat row icons: code `Theme.text` at 85 %; design `iconSecondary`,
    §3.6.
17. **[P2]** Add to chat chevron: code `Theme.secondary` (#969491); design
    `iconTertiary` (#7D7A75), §3.6.
18. **[P2]** Add to chat title: code `Theme.text`; design `textOnSheetTitle`
    (#FFFFFF), §3.6.
19. **[P2]** Add to chat: code sets `presentationCornerRadius(44)`; design is the
    system floating sheet (`marginSheet`, `radiusSheetTop` / `radiusSheetBottom`),
    §3.6.
20. **[P3]** Hint text: code 13.6 pt in white 0.76 (#C2C2C2); design `footnote` 13,
    `textSecondary`, §3.3.
21. **[P3]** Dictated words: code `Theme.text` at 62 % (≈ #9E9C9B); design
    `textDictating` (#97948E), §3.3.
22. **[P3]** Add to chat divider: code 1 pt #2E2E2E; design `separator` at 2 px
    (0.67 pt), §3.6.

**`ios/Sources/VoiceMode.swift`**
1. **[P1]** `VoiceModeBar` field and discs are a flat fill with a gradient stroke;
   design Liquid Glass `glassField`, §3.4.
2. **[P1]** Code has no press effect on the × disc; design `motion.press` (swells
   ≈ 1.2× and lightens), §6.11.
3. **[P1]** Orb entrance: code scales 0.28 → 1 with `.spring(0.7, 0.25)`; design
   rises a 25 pt disc (≈ 270 ms), pops to 44 pt in two drawn steps, then draws the
   line left to right in ≈ 100 ms, §6.7.
4. **[P2]** Orb drawing: code wobbles continuously at 60 fps
   (`TimelineView(.animation)`); design `motion.boil` (12 fps) for the disc, line,
   pills and wave, §6.8.
5. **[P2]** Orb colour: code switches dim/bright at once and `thinking` is already
   bright; design `motion.orbColor` ramp, starting during thinking, §6.10.
6. **[P2]** Speaking wave: code amplitude 15 (≈ 30 pt) on a 48 pt disc; design 25–41 pt
   with loudness, ~4 loops, on a 50–51 pt disc, §3.4, §6.9.
7. **[P2]** Listening pills: code peaks at 26 pt; design ≈ 31 pt, §6.9.
8. **[P2]** "Connecting…": code white 0.42 (#6B6B6B), 13.3 pt, `.easeOut(0.35)`;
   design `textSecondary`, `footnote` 13, `motion.fade`, §3.4, §6.7.
9. **[P2]** Voice bar glyphs: code + 21 light, mic 20, × 19 light; design + 17,
   mic 18 × 20, × 16, §3.4.
10. **[P2]** Ended row title: code `.medium`; design `headline` (semibold), §3.5.
11. **[P2]** Ended row subtitle, thumbs and ×: code `Theme.secondary` (#969491) and
    `Theme.text`; design `textSecondary` / `iconSecondary` (#BAB7AF), §3.5.
12. **[P2]** Ended row glyph: code `Theme.text` at 70 %, centre x ≈ 34; design
    `iconSecondary`, 11.3 pt tall, centre x 31.8, §3.5.
13. **[P3]** Listening pills pitch: code 5.75; design 5.6, §3.4.
14. **[P3]** Ended row: code strokes the whole border #2E2E2E; design a top hairline
    only (#2B2B2B), §3.5.

**`ios/Sources/Chrome.swift`**
1. **[P1]** The minimized variant is missing: design shrinks the tab bar to a 52 pt
   round chat button (x 16–68) and moves the composer into its row (x 76–386) while
   a chat is scrolled up, §3.8.
2. **[P1]** The voice row is missing: design shows "Voice mode is active · mic · ×"
   at y 71–121 on every screen except the main chat and moves the top bar down
   `voiceRowShift` (60) with `motion.panel`, "Voice active outside the main chat".

**`ios/Sources/AppShell.swift`**
1. **[P1]** `VoiceMode` is a `@State` in `Composer` (and `onDisappear` stops it), so a
   conversation ends when the chat view goes away; design keeps it alive at the app
   shell so the voice row can show on every other screen, "Voice active outside the
   main chat".

---

## 8. Open questions

- **Multi-line growth**: the video never types more than one line. The maximum
  number of lines before the field scrolls is unknown (the code uses 6).
- **Sending**: no typed or dictated message is ever sent from the main composer in
  the video, so the send animation (the field clearing, the bubble appearing) is
  not measured.
- **"okay send"**, **↑ during dictation**, **× (cancel dictation)** and the
  **hint's ×** are never used.
- **Mute** during a conversation is never used: its icon (`mic.slash`?) and disc
  colour are unknown.
- **Ended row dismissal** and the 👍 / 👎 selected states are not shown. When it
  goes away on its own is unknown (it was gone by 129 s).
- **"Photos" in the sheet**: a tab, or a button for the full picker? No tab switch
  is shown, so no tab-switch animation could be measured.
- **Sheet rows**: what Plugins, Skills and New session push is not shown.
- **Large-detent corner radius** is not measured (the medium detent uses
  `radiusSheetTop` / `radiusSheetBottom`).
- **Voice-mode field with words**: whether his words fill the field while he speaks
  (the code does this) isn't visible; the field kept its placeholder throughout
  53–56 s.
- **Voice row** (from the still only): whether its glyph animates with speech, what
  tapping the pill does, the muted look, and what the screen shows right after ×
  are unknown. Its motion is chosen, not measured.
- **Errors** (no microphone permission, connection failure while "Connecting…")
  are not shown.
