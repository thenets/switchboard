# Chat and the floating "needs you" card

Measured from the reference recording (`inbox/ScreenRecording_12-12-2026 03-09-56_1.MP4`,
1206×2622 at 60 fps, px ÷ 3 = pt). All sizes are in pt. The screen is 402 pt
wide. Colours are sampled from flat areas. Every shared value is a token from
[`foundations.md`](foundations.md), named in backticks with its raw value in
parentheses the first time it appears in a section. Motion tokens are
specified in [`motion.md`](motion.md). Values that belong to one component only
(the floating card's × disc and chip, the hook geometry, the modal's sizes)
stay raw.

**About the font.** Type sizes follow foundations §3.2: each size is the SF Pro
size whose x-height, ascender and width (÷ 0.965) match the recording. The
reference face is a geometric grotesque ≈3.5 % narrower than SF Pro; use the
system font. Chat reply cards and user bubbles are `body` (16 regular, 23 pt
line pitch). Re-measured at 1.5 s: x-height 8.67 pt, ascender 12.0 pt, and an
ink width of 174.3 pt for "watch forge come back.", against SF Pro 16's 8.67 /
12.0 / 180.7 pt advance. The session page transcript is 17 (`bodyLarge`); it is
not part of this doc.

---

## 1. Purpose

The chat is the main surface. It is a conversation between Luiz and the
assistant. Replies are dark cards and his messages are tinted bubbles. Work
delegated to other sessions shows as small labelled rows.

- **Main chat, "Everything"** (0–14 s, 26–46 s, 46–69 s, 75–78 s). The
  assistant's replies, and the work it routed to a channel. That work sits
  under a "#infra ›" tag.
- **Channel chat** (#infra 5–12 s, #dednets 132–142 s). The same parts, plus
  "Sent to … · <title> ›" rows, "<title> · Needs input" rows and quick-reply
  chips.
- **Floating "needs you" card.** It sits above the chat at the top right
  whenever a session waits on Luiz. It is a live miniature of that session's
  page. It can be tucked into a strip on the right edge (22–39 s, 101–107 s,
  124–145 s). Holding it opens it enlarged in the middle (72.7–73.9 s,
  76–78 s). Tapping it zooms it into the session page (70 s, 74 s).

---

## 2. Anatomy

```
 ┌──────────────── top bar (Chrome.swift) ────────────────┐
 │  ≡            (logo)              ▣• L                 │
 └────────────────────────────────────────────────────────┘
   ╭ ▣ #infra › ╮                         ┌────────────────┐ ← floating card
   │   (channel tag + orange thread hook)  │(×) Needs you   │   144×216, marginScreen
 ┌─┴──────────────────────────────────┐   │ Answer         │   from the right edge
 │ Your #infra channel is set up …    │   │▓ preview text ▓│
 └────────────────────────────────────┘   │▓ (prose, micro)│
 ┌────────────────────────────────────┐   │ (<> title…)    │ ← chip
 │ One catch: … (same reply, gapSameReply)  └────────────────┘
 └────────────────────────────────────┘
                                  (gapMessages to the next reply)
 ┌────────────────────────────────────┐
 │ The forge push … Your ◯ hosted     │ ← link: icon + underlined text + dot
 │ DedForge MCP server • task …       │
 └────────────────────────────────────┘
                     Today                ← day separator
            ╭───────────────────────────╮
            │ ılı This is a live conv.  │ ← user bubble (bubbleUser, channel-tinted)
            ╰───────────────────────────┤   gapRun, radiusBubbleJoin inner corners
                          ╭─────────────┤
                          │ ılı right?  │
                          ╰─────────────╯
 ╭──────────────────────────────────╮
 │ ılı Sorry, I only caught …       │ ← short reply card hugs its text
 ╰──────────────────────────────────╯

 channel chat only:
 ◁ Sent to <agent> · Kasm container migration a… ›    ← sent row
   ╭ ◯ Connect forge to the DedNets c… · Needs input   ← needs row + grey hook
 ┌─┴──────────────────────────────────┐
 │ … Should I push it?                │
 └────────────────────────────────────┘
 (↳ Push and deploy) (↳ Not yet)                      ← quick-reply chips
                                                 (↓)  ← scroll-to-latest (glass)
 [+ Message …                    🎙 (ılı)]             ← Composer (other doc)
```

The parts, from top to bottom:

1. **Channel tag** "#infra ›" (main chat only). A capsule outline with an
   orange tray-check icon, "#name" and a chevron. An orange thread hook curves
   from the tag down into the reply card below it.
2. **Reply card.** A dark rounded card of Markdown: paragraphs, bullets, bold,
   inline code and links.
3. **Inline link.** Blue text with a leading chat-bubble icon, an underline,
   and a trailing status dot when the link points at a session.
4. **Day separator** "Today", centred.
5. **User bubble.** A deep tint of the channel's colour, on the right. Bubbles
   in a run are grouped. A message spoken in voice mode starts with a small
   waveform glyph.
6. **Sent row** (channel). A paper plane, "Sent to <agent> · ", a bold title
   and ›.
7. **Needs row** (channel). A grey thread hook, a speech-bubble icon, the
   title, and "· Needs input".
8. **Quick-reply chips** (channel). Outlined capsules with a ↳ glyph.
9. **Scroll-to-latest button** (↓). A round Liquid Glass button above the
   composer, shown when the chat is not at the bottom.
10. **Floating card** (overlay): the header (× disc, "Needs you", "Answer"), a
    preview of the session (prose), a chip with the session title, and a
    pulsing orange frame.
11. **Strip** (the tucked card): 26 pt of orange on the right edge, with ‹ and
    a count.
12. **Enlarged modal**: × and … at the top, the card at 258×387 in the middle,
    the title and "Answer" under it, and Close.

---

## 3. Layout and measurements

### 3.1 Column

| Item | Value |
|---|---|
| Content side margins | `marginScreen` (16) left and right. Cards span x 16–386, so the content width is **370 pt**. |
| Background | `bg` (#0E0E0E) |
| Body text colour | `textPrimary` (#EDEAE9; sampled #EEEAE9) |

### 3.2 Reply card

| Property | Value |
|---|---|
| Fill | `card` (#202020), flat and neutral. The theme's #20201E is wrong (foundations §7). |
| Corner radius | `radiusCard` (20), continuous. A circle fit gives r ≈ 60 px. |
| Width | It hugs its text. Its **maximum width is 370 pt**, the full content width. "Got it, starting the Immich cleanup now." is 322 pt wide. A two-line reply that wraps is 365 pt. |
| Horizontal padding | `cardPadH` (15): text starts 15.3 pt from the edge, and a hugging card ends 15.3 pt after its text. |
| Vertical padding, one paragraph | `cardPadV` (9.5) around a 19 pt line box. Measured: 13 pt from the card top to the ascender top, and 13 pt from the last baseline to the bottom. A one-line card is 37.7 pt tall (38 with the token). |
| Vertical padding, several blocks | 16 pt to the first ascender, and 18 pt from the last baseline. That is about 3 pt more at each end. It is measured on two separate cards. The cause is unknown (see §8). |
| Body type | `body` (16 regular, **23 pt** line pitch), `textPrimary`. Re-measured at 1.5 s: x-height 8.67, ascender 12.0, ink width 174.3 pt for "watch forge come back." (SF Pro 16: 8.67 / 12.0 / 180.7). The 23 pt pitch is about 4 pt of `.lineSpacing` over SF Pro 16's natural ≈19 pt line. |
| Paragraph spacing | Baselines are 35 pt apart across a paragraph break, against 23 pt within a paragraph. That adds `space12` (12). |
| Bullets | "•" hangs in the gutter, and the text is indented about 33 pt from the card edge. Bullet spacing is the same as the line pitch. The bold lead-in ("**Immich:**") is semibold. |
| Bold | `bodyStrong` (16 semibold), the same size. |
| Inline code | `mono` (SF Mono ≈14 in chat) on a `cardGrouped` (#1B1B1B) pill, `radiusSmall` (4). The pill was read as #1B1B19 inside the floating card's preview. |
| Voice reply | Starts with a waveform glyph (ılı), about 11 pt wide, 6 pt before the text, in `textPrimary` at about 70 %. |

### 3.3 Inline link and link chip

The link is "Your ◯ hosted DedForge MCP server ● task" (main chat, 0–60 s),
or "Details are on ◯ Connect forge to the DedNets console MCP ●." (dednets).

| Part | Value |
|---|---|
| Text | `link` (#619BEA), `body` (16) regular, the same size as the text around it |
| Leading icon | A speech-bubble outline (SF Symbol `bubble.left` or similar), 12.3×12.3 pt, in `link`. 9 pt of space between it and the text. It marks a link to a session. |
| Underline | Under the whole text and not under the icon. 1.3 pt thick, about 4.5 pt below the baseline. `link` at **about 45 %** (sampled #3D526C over `card`). |
| Status dot | A disc **6.3 pt** in diameter (the inline variant of `sizeBadge`), 5 pt after the text, vertically centred on the x-height. `accentDot` (#B05035; sampled #B05033), the needs-you orange. It probably pulses with the card (§6.1). That is not verified. |
| Plain links | Not seen. Assume the same colour and underline, without the icon or the dot. |

### 3.4 User bubble

| Property | Value |
|---|---|
| Fill | `bubbleUser`: a deep tint of the channel's colour (foundations §3.1). Main chat and #infra: **#4C1F12**. #dednets: **#431325**, its pink. |
| Text | `body` (16 regular, 23 pt pitch), `textPrimary` (#EDEAE9), the same as the cards |
| Padding | `cardPadH` (15) horizontally (14.7 on the left, 15.7 on the right). `cardPadV` (9.5) vertically: 13.5 pt from the cap top to the bubble top, and from the baseline to the bottom. A one-line bubble is **38 pt** tall (37–38.7 measured). |
| Alignment | Its trailing edge is at x = 386, **flush with the cards' right edge** (`marginScreen`). It does not overhang them. |
| Max width | **323 pt**: the leading edge is never before x = 63. The long bubble at 3 s spans x 63–386. |
| Corner radius | `radiusCard` (20), continuous, capped at height ÷ 2, so a one-line bubble is a capsule. |
| Grouping | In a run of bubbles, the **trailing corners that face each other are `radiusBubbleJoin` (6)**. The first bubble has a 6 pt bottom-right corner, and the last a 6 pt top-right corner. A bubble on its own has every corner round. |
| Voice glyph | A waveform (ılı) 11 pt wide, 6 pt before the text, `textPrimary` at about 70 %. Only on messages spoken in voice mode. |

### 3.5 Channel tag "#infra ›" (main chat)

| Part | Value |
|---|---|
| Pill | A capsule **24 pt** tall, with its leading edge at **x = 47**. "#infra" makes it 94 pt wide. No fill. A 1 pt stroke of `accent` (#D46A4D) at **about 20 %** (sampled #33241F). |
| Icon | A tray with a check (`checkmark.square`-like), filled `accentBright` (#EA754F; sampled #E9764F), **12 pt**, 10 pt from the pill's leading edge |
| Text | "#infra", `footnote` (13 regular; x-height 6.7 pt), `textSecondary` (#BAB7AF; sampled #BCB9B3), 8 pt after the icon |
| Chevron | › about 4.3×8.7 pt, `textTertiary` (#7D7A75), 11 pt after the text, 14 pt before the trailing edge |
| Thread hook | A 2 pt round-capped stroke in `accent` (sampled #D66A4D). The vertical part runs at x = 33.3–34.7 from 4 pt above the card's top up to the pill's mid-height. It curves with r ≈ 10 pt and ends at x = 44, 3 pt before the pill. |
| Spacing | `space16` (16) from the item above to the pill. **7 pt** from the pill to the card. |

### 3.6 Sent row "◁ Sent to <agent> · <title> ›" (channel)

| Part | Value |
|---|---|
| Icon | A paper plane (`paperplane`), 13×13 pt, in `textSecondary` (#BAB7AF; sampled #B9B9B7), at x = 17 |
| "Sent to <agent> · " | `callout` (15 regular; cap 10.7, x 8 pt), `textSecondary`. 10.7 pt after the icon. |
| Title | `callout` **semibold** (15), `textPrimary` (#EDEAE9; sampled #EDEDEB). One line, ending in "…". |
| Chevron | ›, 5×9 pt, `textSecondary` (sampled #B9B9B2), 12 pt after the title |
| Spacing | **21 pt** from the card above to the cap top. **21 pt** from the baseline to the next card. The row has no background. |

### 3.7 Needs row "◯ <title> · Needs input" (channel)

| Part | Value |
|---|---|
| Hook | The same shape as the tag's hook (x = 33–35, r ≈ 10, ending at x ≈ 44), but `separatorStrong` (#353535; sampled #363636): white at about 15 % over `bg` |
| Icon | A speech-bubble outline, **12 pt**, at x = 50, in `textSecondary` (#BAB7AF; sampled #BBBBBB) |
| Text | `footnote` (13 regular; cap 9, x 6.7 pt), `textSecondary`, 7 pt after the icon. The title is truncated in the middle with "…", and " · Needs input" always shows in full. |
| Spacing | **11 pt** from the baseline to the card it labels. The row sits above that card. |

### 3.8 Quick-reply chips (channel)

| Part | Value |
|---|---|
| Shape | A `capsule` **36 pt** tall (`sizeSmallButton`). Fill `chip` (#191919). A 1 pt stroke of `chipStroke` (#404040, white at about 19 %). |
| Content | ↳ (`arrow.turn.down.right`), 11 pt wide, then 8 pt of space, then the label in `calloutEmphasis` (15 medium; cap 10.7), `textPrimary` (#EDEAE9; sampled #EFEFED). The chat reading looked regular; foundations sets medium, so use medium. |
| Padding | 18 pt leading and 16.7 pt trailing. "↳ Push and deploy" is 168 pt wide and "↳ Not yet" is 105 pt wide. |
| Spacing | `gapChips` (8) between chips. `space16` (16) below the card. The first chip's leading edge is at `marginScreen` (x = 16). |

### 3.9 Day separator "Today"

| Part | Value |
|---|---|
| Type | `caption2` medium (11; cap 7.7, x 5.7 pt), `textSecondary` (#BAB7AF; sampled #B9B9B7), centred |
| Spacing | **31 pt** from the card above to the cap top. **31 pt** from the baseline to the next bubble. |

### 3.10 Vertical rhythm

Each gap runs from the bottom edge of one item to the top edge of the next.

| From → to | Gap |
|---|---|
| Reply card → the next card of the same reply | `gapSameReply` (4; measured 4.3, 13 px). At 6 s, 41 s. |
| Reply card → a separate reply | `gapMessages` (28; 85 px) |
| Reply card → user bubble | `space24` (24; 71–72 px). At 8.5 s, 140 s. |
| User bubble → reply card | `space16` (16; 48 px) |
| User bubble → user bubble (a run) | `gapRun` (2; 5 px) |
| User bubble → channel tag | `space16` |
| Channel tag → its card | 7 pt |
| Card → sent row → card | 21 pt to the cap top, and 21 pt from the baseline |
| Needs row baseline → its card | 11 pt |
| Card → chips | `space16` |
| Card → "Today" → bubble | 31 pt to the cap top, and 31 pt from the baseline |

### 3.11 Scroll-to-latest button

A **40 pt** Liquid Glass circle (foundations §3.6: `glassFill` over the chat,
lit rim), with a ↓ glyph 14 pt tall in `iconPrimary` (#EDEAE9). Its trailing
edge is at x = 386, `marginScreen` (16) from the screen edge. It floats about
13 pt above the composer (estimated). It gives `motion.press` feedback.

### 3.12 Floating card

| Part | Value |
|---|---|
| Size | **144 × 216 pt** (432×648 px) |
| Position | `marginScreen` (16) from the right edge, so x = 242. The top depends on the screen, which shows that the card is anchored under each screen's header: **152 pt** on the main chat, **122 pt** on a channel, **183 pt** on the Tasks tab (the strip). |
| Corner radius | `radiusFloating` (18), continuous (r ≈ 54 px) |
| Frame colour | Orange that **pulses** between `accentNeedsLow` (#893E2A) and `accentNeedsHigh` (#B05035) with `motion.needsPulse` (see §6.1). The midpoint is #A14931. |
| Rim | A hairline, about 0.33 pt and 1 px, lighter than the frame (#B8715C) on the outside. The orange frame is **2 pt** wide around the preview, on the sides and at the bottom. |
| Header | **58 pt** tall, the orange area above the preview |
| × disc | **20.5 pt** in diameter, centred at (20, 20) from the card's top-left. Fill **#423B37** (sampled, opaque; component-only). A white ×, with a glyph about 8 pt across and a stroke about 1.7 pt. |
| Title | "**Needs you**". `caption2` semibold (11; cap 7.7, x 6 pt), `textOnSheetTitle` (#FFFFFF). Its leading edge is 38.7 pt from the card edge, 8 pt after the disc. It is centred on the disc vertically. One line. |
| "Answer" | "**Answer**". `caption2` medium (11), `textOnSheetTitle`. Its leading edge is 10 pt from the card edge. Its baseline is 45 pt from the card top. |
| Preview area | Fill `bg` (#0E0E0E), the app background, not black. It runs from 2 pt inside the frame on the sides and bottom up to the header. Its inner bottom corners are about 16 pt. |
| Preview content | **Prose, not terminal text.** It is the session's own chat transcript, rendered as Markdown in `micro` (≈6.3 regular; cap 4.3, x 3.3 pt), with an **8.5 pt line pitch**, in `textPrimary`. **Bold** runs are semibold. `Inline code` is `mono` on a `cardGrouped` (#1B1B1B; read #1B1B19) pill. Paragraph gaps add about 6 pt. The text starts 4 pt inside the preview. It is **anchored to the bottom**: it shows the last lines, and the top line is cut off under the header. It reads as the session page at about 0.36×. |
| Chip | A capsule **123 × 22 pt**, fill **#3A3736** (component-only). 8 pt from the preview's sides, and 7.7 pt from the card's bottom edge. Its content is `chevron.left.forwardslash.chevron.right` (<>, 10 pt wide), 6.3 pt from the chip's leading edge, then 7 pt of space, then the session title in `caption2` semibold (11), white, truncated at the tail ("DedNets-mono…"). 22 pt of preview is left clear above the chip. |
| Shadow | Faint (foundations §3.6). It darkens `card` (#202020) to #1C1C1C up to about 8 pt below the card, and to #1E1E1E about 6 pt to the side. That is black at about **15–20 %**, with a radius of about 8 pt and y about 3 pt (estimated from a low-contrast background). |

#### 3.12a Working card (dark variant, second recording)

Added from `video2-motion.md` §2, §6.15–6.17 (66–75 s of the second
recording). When the session in front of the deck is **working** rather than
waiting, the card has no orange frame or header. Re-measured on the frames at
67.0 s and 71.6–72.6 s (channel screen):

| Part | Value |
|---|---|
| Size and place | The same as the needs-you card: 144 × 216, x 242–386, top **122** on a channel (video2-motion.md's "x 244–388, top ≈ 119" is the same card within the detector's error) |
| Fill | `bg` (#0E0E0E, read #0E0E0E / #0E0E0C) all the way to the top: the live preview fills the card from the top edge |
| Rim | 1 px, read #41413F ≈ `chipStroke` (#404040) |
| Corner radius | `radiusFloating` (18) |
| × disc | 20.5 pt, centred (20, 20) from the card's top-left, as on the needs-you card; fill read #3A3736 (the chip's fill, translucent glass over the preview, component-only) |
| ‹ › discs | ≈ 30 pt, on the left and right edges over the card's vertical middle; fill read #464342 (component-only); white chevrons. 44 pt hit areas |
| Chip | Two lines: "<> Switchboard s…" (`caption2` semibold, white, truncated at the tail) over "**Working**" (`caption2`, `textSecondary`). ≈ 128 × 36 pt (x 250–378, y 294–330: 8 pt from the card's sides and bottom), fill #3A3736 like the one-line chip |
| Count badge | A **20 pt** disc centred at (380, 128), i.e. ≈ 6 pt inside the card's top-right corner, overhanging it. Fill read **#B05035** in every frame (12 frames, 71.6–72.6 s): exactly `accentDot`, **not** `destructive` (#FD4B51). The "red" of the earlier notes is this orange. White "1", `caption` semibold (12). It is the number of sessions that need you, shown while a non-waiting session is in front. It does **not** pulse (constant across the frames) |
| Shadow | As the needs-you card |

### 3.13 Strip (tucked card)

| Part | Value |
|---|---|
| Visible part | **26 pt** wide (x 376–402) and **216 pt** tall: the card itself, slid right, with its leading corners (`radiusFloating`, 18) showing |
| Vertical position | The same as the card's own on that screen: 122 pt on the main chat and on channels, 183 pt on Tasks |
| Fill | The card's orange, pulsing `accentNeedsLow` (#893E2A) ↔ `accentNeedsHigh` (#B05035). The preview is hidden under an opaque orange face. |
| ‹ | White, about 7×13 pt, medium weight (`chevron.left` at about 17 pt). Centred in the visible 26 pt, at the strip's vertical centre. |
| Count | "1", `caption` semibold (12), white, centred **30 pt below** the ‹. It counts the sessions that need you. |

### 3.14 Enlarged modal (72.7–73.9 s, 76–78 s)

| Part | Value |
|---|---|
| Backdrop | The chat under it is heavily blurred (radius about 20 pt or more) and darkened. Its average is #1F1F1F. |
| × and … | Round buttons about **35 pt** across (`sizeSmallButton`, 36), filled #1D1D1D (very subtle), with white glyphs. The leading one is 17 pt from the screen's left edge and the trailing one 17 pt from the right. Both are centred about 33 pt below the status bar (y ≈ 80 pt). |
| Card | **258 × 387 pt** (1.79 × the small card), centred horizontally (x 72–330), with its top at **y = 220**. The corners are about 32 pt (the small card's, scaled). The header is **71 pt** tall and has **no × and no "Answer"**. The title alone is in `title` (20 semibold), white, 25.7 pt from the leading edge. The preview is the same prose at about 11 pt. There is no chip. |
| Under the card | 6 pt below it. First "<> <session title>" in `footnoteEmphasis` (13 semibold), white, centred, truncated ("DedNets-mono MCP web convers…"). Then "**Answer**" in `caption` (12 regular), white at about 85 %, 2 pt below. |
| Close | A capsule **76 × 36 pt**, filled **#434343**, with "Close" in `subhead` medium (14), white. Its top is at y = 675, 28 pt below "Answer". |

---

## 4. States and variants

- **Main chat and channel chat.** The main chat shows "#channel ›" tags over
  the work it routed. A channel shows "Sent to" and "Needs input" rows. A
  channel's user bubbles use the channel's `bubbleUser` (dednets pink
  #431325).
- **Voice transcript.** Bubbles and replies get the ılı glyph. Messages arrive
  with `motion.instant` (§6.8).
- **Short and long reply.** A short reply hugs its text. A long one is capped
  at 370 pt and wraps.
- **A reply in several cards.** Consecutive cards of one reply sit
  `gapSameReply` (4) apart.
- **A run of bubbles.** The inner trailing corners are `radiusBubbleJoin` (6).
- **Long titles.** Sent-row titles are truncated at the tail. Needs-row titles
  are truncated in the middle, and " · Needs input" stays. The chip on the
  card is truncated at the tail.
- **Scrolled up.** The ↓ button shows. The tab bar collapses into one round
  chat button, `sizeComposer` (52), to the left of the composer: the system
  tab bar minimise behaviour (Chrome's job, seen at 3–4 s and 15–17 s).
- **Floating card.** It can be:
  - *shown*: top right;
  - *tucked*: the strip;
  - *enlarged*: the modal;
  - *opened*: zoomed into the session page.

  The card is not in the tree when no session needs Luiz.
- **Card variant** (second recording, `video2-motion.md` §4):
  - *needs you*: the orange card (§3.12), when the session in front waits;
  - *working*: the dark card with a count badge (§3.12a), when the session in
    front is working and another one needs you. The badge counts the waiting
    sessions (`accentDot`).
  With two or more sessions in the deck, ‹ › shuffle between them (§6.5).
- **Card colour.** The needs-you card always pulses (§6.1), both as a card
  and as a strip. The working card and its badge do not pulse.
- **Not seen in the video:** an empty chat, loading, failure, the keyboard over
  the chat (that belongs to the composer doc), a pressed chip, the arrows on
  the card, a second waiting session. (The second recording shows the ‹ ›
  arrows and a second session in the deck: §3.12a, §6.5.)

---

## 5. Interaction

| Target | Gesture | Result |
|---|---|---|
| Channel tag "#infra ›" | tap | Opens that channel (inferred, not shown) |
| Sent row | tap | Opens the **message Details** sheet (a large floating sheet, `motion.sheet`), not the session; its "Open session" dismisses the sheet, then slides the session page up (`motion.slideUp`). Seen in the second recording, `video2-motion.md` §5, §6.1–6.3; sessions.md §2 |
| Needs row | tap | Opens that session (inferred) |
| Link with ◯ | tap | Opens the linked session (inferred) |
| Quick-reply chip | tap | Sends that answer (not shown in the video); `motion.press` |
| ↓ button | tap | Scrolls to the latest message |
| Floating card | tap | **Zooms into the session page** (70 s, 74 s), `motion.zoom`. The card's frame grows into the page. |
| Floating card | long press (about 0.5 s) | The card lifts (×1.03, `motion.press`-like), then **opens enlarged** in the middle (72.4–72.8 s), `motion.panel` |
| Card × | tap | Tucks the card into the strip (inferred; the video's tuck is automatic) |
| Strip (‹ n) | tap | Pulls the card back out (39.9 s), `motion.float` |
| Opening another screen (the access sheet at 21.9 s) | — | **The card tucks itself** into the strip and stays tucked over that screen |
| Modal card | tap | Zooms into the session page (73.9 s), `motion.zoom` |
| Modal Close, ×, backdrop | tap | Collapses the modal (not exercised in the video) |
| Modal … | tap | A menu (not shown) |
| Card ‹ / › | tap | **Shuffles** to the previous / next session in the deck (second recording, 72.7–74.8 s), `motion.shuffle`, §6.5 |
| Card drag, snap to an edge | — | **Not in either video**. See §8. |

---

## 6. Motion

Every motion was measured on 60 fps frames. t = 0 is the first moving frame.
The video's playback is not slowed. Each fitted curve names its token from
foundations §6; the curves are specified in motion.md.

| Motion | Token |
|---|---|
| Needs-you pulse (§6.1) | `motion.needsPulse` |
| Card glide with push and pop (§6.2) | `motion.float` |
| Tuck and untuck (§6.3, §6.4) | `motion.float` |
| Face cross-fades during tuck and untuck | `motion.fade` |
| Card → session page and back (§6.6, §6.7) | `motion.zoom` |
| Card appears when a session starts waiting (estimated) | `motion.float` |
| Long-press lift ×1.03 (§6.7) | `motion.press`-like |
| Expand to the modal (§6.7) | `motion.panel` |
| Message arrival (§6.8) | `motion.instant` |
| ↓ button show and hide (§6.8) | `motion.fade` |
| Chip press (§6.9, not in the video) | `motion.press` |
| Card-to-card shuffle with ‹ › (§6.5, second recording) | `motion.shuffle` |
| Working card's badge fade during the shuffle (§6.5) | `motion.fade` |

### 6.1 Needs-you pulse

- **Trigger:** always on while the card or strip is shown.
- **Measured:** the header colour at 7–13 s (360 frames).
- **Duration:** a **2.2 s period**: 1.1 s down and 1.1 s up. The colour holds
  for about 0.15 s at each extreme.
- **Curve:** smooth and symmetric, close to a sine or ease-in-out. Each way
  autoreverses.
- **Range:** `accentNeedsLow` (#893E2A) ↔ `accentNeedsHigh` (#B05035).

| frame (60 fps) | red channel | progress |
|---|---|---|
| 57 (trough) | 137 | 0 |
| 72 | 145 | 0.21 |
| 78 | 149 | 0.31 |
| 84 | 156 | 0.49 |
| 90 | 161 | 0.62 |
| 96 | 168 | 0.79 |
| 102 | 173 | 0.92 |
| 114 (peak) | 176 | 1 |
| 180 (trough) | 137 | 0 |

- **Token:** `motion.needsPulse` =
  `.easeInOut(duration: 1.1).repeatForever(autoreverses: true)` between the
  two colours.
- **Also moving:** the strip and, probably, the link's status dot.

### 6.2 Card position follows the screen (push and pop)

- **Trigger:** navigating between the main chat and a channel (4.9 s, 11.5 s).
- **Tracked:** the card's top, which moves 152 → 122 and back.
- **Duration:** about **250 ms** to arrive. x stays the same.

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 117 | 133 | 150 | 167 | 183 | 200 | 233 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0 | .07 | .17 | .27 | .37 | .47 | .67 | .73 | .80 | .87 | .90 | .93 | 1 |

- **Curve:** ease-out, with no overshoot visible. **Token: `motion.float`**
  (`.spring(duration: 0.4, bounce: 0.2)`). Refitting this table gives rms
  ≈0.01 for `motion.float`; the earlier `.smooth(duration: 0.25)` fits 3–4×
  worse (foundations §9).

### 6.3 Tuck into the strip

- **Trigger:** the access sheet opening at 21.90 s, which tucks automatically.
  The × does the same.
- **Tracked:** the card's left edge, x 242 → 378, a 136 pt slide right. The
  top also moves 152 → 122 because the new screen anchors it higher.
- **Duration:** about **265 ms** to arrive. There is a 1 pt overshoot at
  316 ms, settled by 350 ms.

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 183 | 200 | 233 | 267 | 317 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0 | .04 | .11 | .21 | .32 | .43 | .53 | .62 | .69 | .76 | .83 | .88 | .91 | .97 | 1.0 | 1.007 |

- **Curve:** a spring from rest (a soft start, then deceleration). **Token:
  `motion.float`** (`.spring(duration: 0.4, bounce: 0.2)`), rms ≈0.01 on this
  table. The earlier fit, 0.3/0.05, is 3–4× worse.
- **At the same time, the face changes** (each a `motion.fade` cross-fade):
  - from 67 ms to 150 ms, the header text and the preview fade to 0;
  - from about 83 ms to 167 ms, an **opaque orange face fades in** over the
    whole card;
  - ‹ and the count fade in with that face, from about 117 ms to 183 ms.

  This is no 3D rotation. The card does not shrink: it slides until only
  26 pt is left on screen.

### 6.4 Pull back out of the strip

- **Trigger:** a tap on the strip at 39.88 s.
- **Tracked:** the left edge, x 376 → 242. The top moves 122 → 152 (back on
  the main chat).
- **Duration:** about **250 ms** to arrive. There is a **2 pt overshoot** (to
  240) from 283 to 417 ms, settled at about 430 ms.

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 100 | 117 | 133 | 150 | 167 | 183 | 200 | 217 | 250 | 333 | 433 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0 | .03 | .10 | .21 | .31 | .43 | .52 | .61 | .70 | .78 | .84 | .88 | .93 | .99 | 1.0 | 1.015 | 1.0 |

- **Curve:** **token `motion.float`** (`.spring(duration: 0.4, bounce: 0.2)`),
  rms ≈0.01. The earlier fit, 0.32/0.12, is 3–4× worse.
- **At the same time** (`motion.fade`):
  - the orange face fades out between 17 and 100 ms;
  - the header text fades in between 83 and 183 ms;
  - the preview shows through as the face goes.
- **Second recording** (`video2-motion.md` §6.15, strip → working card, 66.05
  and 71.28 s): read ≈ 480 ms to arrive with a ≈ 5 pt overshoot, best fit
  `.spring(duration: 0.74, bounce: 0.26)` (rms 0.016). That track is a
  two-detector estimate across the face change, with a gap. **This table's
  values are kept** (`motion.float`); video 2's reading is noted only.

### 6.5 "Flip" and the card-to-card shuffle

The timeline's "flips and tucks" is the **face swap** described in §6.3: the
content face cross-fades into the orange strip face while the card slides. No
3D flip appears in either video. In the first video only one session waits
(count 1), so §6.3 and §6.4 are the flip.

**Card-to-card shuffle (second recording, `video2-motion.md` §6.17).** This
corrects the earlier "no card-to-card shuffle": with two sessions in the deck
(the dark working card, §3.12a, and the orange needs-you card), ‹ and › on the
front card shuffle between them (72.67, 73.82, 74.8 s).

- **The deck at rest:** the card behind sits at **scale 0.94**, **≈ 10 pt
  lower**, and tilts **≈ 1.5°** while it moves (tilt ≤ 2°).
- **Out** (≈ 180 ms): the **back** card slides out from under the front card
  toward the arrow's side (‹ → left), its left edge 229 → 104 pt (−125 pt),
  still behind (0.94, 10 pt lower, ≈ 1.5° tilt).
  `.spring(duration: 0.35, bounce: 0.27)` (rms 0.008).
- **Swap and in** (≈ 330 ms): the z-order flips at the apex; that card comes
  to the front, scales to 1, straightens, rises 10 pt and slides back (104 →
  244 pt). The old front card drops back to 0.94 behind it.
  `.spring(duration: 0.45, bounce: 0.18)` (rms 0.004). Total ≈ 520 ms.
- **›** mirrors it (the front card leaves to the right); its fit
  `.spring(duration: 0.42, bounce: 0.23)` (rms 0.007) is the same token.
- The ‹ › discs stay put on top. The count badge fades out during the swap and
  back in after it (`motion.fade`).
- **Token: `motion.shuffle`** (out 0.35/0.27, in 0.45/0.18).

| out, t (ms) | 32 | 48 | 65 | 82 | 98 | 115 | 132 | 148 | 165 | 182 |
|---|---|---|---|---|---|---|---|---|---|---|
| progress | .11 | .26 | .39 | .51 | .63 | .73 | .81 | .89 | .94 | .99 |

| in, t (ms) | 22 | 55 | 88 | 122 | 155 | 188 | 222 | 255 | 288 | 322 |
|---|---|---|---|---|---|---|---|---|---|---|
| progress | .04 | .20 | .39 | .56 | .71 | .83 | .90 | .95 | .99 | 1.0 |

### 6.6 Card appearance

- **Returning from the session page** (75.3 s), the reverse of the tap-to-open
  zoom. The session page shrinks back into the card's frame at the top right.
- **Tracked:** the page's left edge, x 0 → 242, read from the frames.

| t (ms) | 0 | 50 | 100 | 150 | 200 | 250 | 300 | 350 |
|---|---|---|---|---|---|---|---|---|
| progress | 0 | .43 | .69 | .79 | .90 | .97 | .98 | 1.0 |

- Once the frame matches the card, its bottom edge undershoots by 2 pt
  (y 366 → 364) and settles 150 ms later.
- **Curve:** a fast-start spring, the iOS zoom navigation transition. **Token:
  `motion.zoom`** (system `.navigationTransition(.zoom)`; by hand
  `.spring(duration: 0.4, bounce: 0.05)`).
- **Second recording** (`video2-motion.md` §6.14, §6.16): the card → page zoom
  read `.spring(duration: 0.43, bounce: 0.16)` (rms 0.019, estimated from
  frames); video 1's `.spring(duration: 0.38, bounce: 0.06)` (sessions.md §2,
  a cleaner track) **is kept**. New details: the dismissed page lands wherever
  the card is, **including the strip** when it is tucked (the zoom then ends as
  a tuck), and on the way in the card's chip **detaches**, sliding ≈ 40 pt down
  and fading over ≈ 120 ms on its own.
- **At the same time:**
  - the orange frame and header fade in over the last 40 % of the motion;
  - the page's composer ("Message <agent>") fades out;
  - the backdrop's blur lifts.
- **First appearance** at launch: the card was already shown, and it slid in
  with the chat when the sidebar closed (0.4–0.8 s, part of the sidebar's
  motion). No standalone fade-in was seen. Recommendation: when a session
  starts waiting, the card scales in from 0.9 with an opacity fade, with
  `motion.float` (estimated, not in the video).

### 6.7 Expand to the modal, and collapse

- **Trigger:** a long press on the card.
- **Lift:** at 72.42 s the card grows to **×1.03** in 67 ms (2 pt on each
  side) and holds for 0.33 s. This is `motion.press`-like, with a smaller
  scale than a glass button.
- **Expand:** starts at 72.75 s.
- **Tracked:** the card's left edge, x 240 → 70 (170 pt). The card scales
  ×1.79 about its own frame and moves to the centre (to y 220).
- **Duration:** **333 ms**. There is a 2 pt overshoot (to 70, then back to 72)
  from 333 to 560 ms.

| t (ms) | 0 | 17 | 33 | 50 | 67 | 83 | 117 | 133 | 150 | 167 | 200 | 217 | 233 | 250 | 267 | 283 | 300 | 333 | 560 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| progress | 0 | .05 | .12 | .20 | .28 | .39 | .57 | .64 | .71 | .77 | .84 | .88 | .91 | .94 | .96 | .98 | .99 | 1.01 | 1.0 |

- **Curve:** **token `motion.panel`** (`.spring(duration: 0.42, bounce: 0.1)`),
  rms 0.012 on this table. The earlier fit, 0.4/0.1, is the same family.
- **At the same time:**
  - the backdrop's blur and darkening ramp from 0 to full in about 250 ms;
  - the ×, "Answer" and the chip fade out in the first 100 ms;
  - the header grows from 58 to 71 pt (scaled);
  - the title, "Answer" and Close under the card fade in from about 117 ms;
  - Close is fully opaque by about 250 ms;
  - the × and … at the top fade in with the backdrop.
- **Collapse into the session page** (73.9 s, a tap on the modal card): the
  card zooms out to full screen in about 250 ms, `motion.zoom`. The orange
  header fades within the first 100 ms, the page's composer fades in, and
  Close fades out. The exact curve is not tracked. Treat it as the reverse of
  §6.6.
- **Collapse back to the card** (Close): not in the video. Recommendation: the
  reverse of the expand with `motion.panel`, and the backdrop fading with
  `motion.fade` (estimated).

### 6.8 Message arrival and scrolling

- **Trigger:** a new message while the chat is at the bottom (voice mode,
  58.27 s, 58.57 s, 58.95 s).
- **Measured:** the bubble's pixel count jumped from 0 to full in **one frame**.
  The content above moved up by exactly the inserted height in that same frame
  (69, 40 and 79 pt).
- **Duration:** **0 ms.** No fade, no slide, no animated scroll. The list stays
  pinned to the bottom, and the new row just appears. **Token:
  `motion.instant`.**
- Arrival of a typed message was not captured. 139–141 s is a manual scroll
  and not an arrival.
- Open each conversation at the bottom. While following, keep the end above
  the composer as replies grow in place or the keyboard and composer resize.
  Apply corrections immediately. Scrolling more than 40 pt from the end pauses
  following and shows ↓. Preserve the reading position until the reader scrolls
  back within 40 pt, reaches the end, or taps ↓.
- **↓ button:** it appears when the chat leaves the bottom. Its fade was not
  measured. Use `motion.fade` (`.easeOut(duration: 0.18)`) on opacity with a
  0.9 scale.
- **Tab bar:** it minimises while scrolling, the system tab bar behaviour.
  That is Chrome's job.

### 6.9 Chip tap

The video never taps a quick-reply chip, so this is **not measured**.
Recommendation, matching the app's other buttons:
- press and release with `motion.press`;
- once one is picked, dim both chips to 50 % until the row goes away.

---

## 7. Mapping to Switchboard

### 7.1 Backend

| On screen | In Switchboard |
|---|---|
| Reply card | `ChatTask.reply` (`ChatLine.card`) |
| User bubble | `ChatTask.text` (`.user`) |
| "Today" | `ChatBuilder.dayLabel` (`.day`) |
| "#infra ›" tag | A task with a `channel`, in the main chat (`.tag`) |
| Sent row | A channel task routed to a worker session (`.sent`): the agent is `AgentSession.agent`, the title is `label` |
| Needs row and chips | A waiting session (`status == "waiting"`), with `.needs`, then `.card`, then `.chips` |
| Chip answers | `api.answer(session:allow:prompt:)` |
| Floating card | `FloatingSessions` over waiting and live workers |
| Card preview | The session's latest reply: the task's `reply` or `prompt_text`, rendered with `ReplyCard`'s Markdown at `micro` size. Today it is the terminal (`api.screen`). Keep the terminal text only as a fallback. |
| Chip on the card | `AgentSession.label` |
| Count on the strip | The sessions with `status == "waiting"` |
| Link ◯ with a dot | A link to a session, with that session's status as the dot. A new Markdown convention will be needed to tell a session link apart from a plain one. |
| Bubble colour | `bubbleUser`: the channel's colour, deepened (dednets → #431325). The main chat uses `accent` (→ #4C1F12). |

### 7.2 Branding

- The card's title is **Needs you**.
- Its action is **Answer**.
- The sent row reads "Sent to <agent> ·", for example opencode.
- "Message Switchboard" and "Message <agent>" belong to the composer doc.
- No vendor names and no third-party glyphs. The <> on the chip is the SF
  Symbol `chevron.left.forwardslash.chevron.right`.

### 7.3 Files

- `ios/Sources/ChatScreen.swift`: `ChatScreen`, `ChatLine.gap`, the rows,
  `UserBubble`, `ReplyCard`, `QuickReplies`, `Thread`, the ↓ button.
- `ios/Sources/Floating.swift`: `FloatingSessions` (deck, strip, tuck and
  untuck, drag), `NeedsYouCard`, `NeedsYouModal`, `FloatLayout`. Keep
  `TerminalView` there working.

### 7.4 Where the current code differs from the video

Priorities: **[P1]** wrong structure, transition family, navigation, missing
component or feature, or wrong material. **[P2]** a visible measurement
mismatch (size ≥1 pt, colour ≥10 levels, wrong weight, wrong spring). **[P3]**
polish (<1 pt, a small tint, estimated values).

**File: `ios/Sources/ChatScreen.swift`**

1. **[P1]** `ReplyCard` uses `.frame(maxWidth: .infinity)`, so every card is
   full width; short replies should **hug their text**, up to 370 pt, §3.2.
2. **[P1]** Links have no leading ◯ icon and no status dot; the design has
   both (dot `accentDot`, 6.3 pt), §3.3.
3. **[P1]** `UserBubble` always uses #4C1F12; the design uses `bubbleUser`,
   derived from the channel's colour (dednets #431325), §3.4.
4. **[P1]** The voice waveform glyph (ılı) is missing from bubbles and
   replies; the design shows it on spoken messages, §3.2, §3.4.
5. **[P2]** `ReplyCard` and `UserBubble` set `.system(size: 17)` with
   `.lineSpacing(2.7)`, and bold runs `.system(size: 17, weight: .semibold)`;
   the design is `body` 16/23 (about 4 pt of line spacing over SF Pro 16) and
   `bodyStrong` 16 semibold, §3.2, §3.4.
6. **[P2]** `ReplyCard` padding is 14 / 12 and block spacing 11; the design is
   `cardPadH` 15 / `cardPadV` 9.5 and `space12` 12, §3.2.
7. **[P2]** `UserBubble` padding is 16 / 8.5; the design is `cardPadH` 15 /
   `cardPadV` 9.5, §3.4.
8. **[P2]** The bubble's `.padding(.trailing, -4)` makes it overhang by 4 pt;
   its trailing edge should be **flush with the cards** (`marginScreen`),
   §3.4.
9. **[P2]** `Spacer(minLength: 56)` gives a 330 pt maximum bubble; the design
   is **323 pt** (leading edge ≥ x 63), §3.4.
10. **[P2]** The grouped inner corners are missing; facing trailing corners in
    a run should be `radiusBubbleJoin` 6, §3.4.
11. **[P2]** The link underline is fully opaque; the design is `link` at
    **about 45 %**, §3.3.
12. **[P2]** Every row's grey is `Theme.secondary` (#969491); the design is
    `textSecondary` (#BAB7AF), §3.5–§3.7.
13. **[P2]** `ChatLine.gap` differs from the measurements, §3.10:

    | Gap | Code | Design |
    |---|---|---|
    | user → user | 5 | `gapRun` 2 |
    | user → card | 20 | `space16` 16 |
    | card → user | 20 | `space24` 24 |
    | separate cards (default) | 26 | `gapMessages` 28 |
    | around the day separator | 28 | 31 |
    | card → chips | 14 | `space16` 16 |
    | tag → card | 8 | 7 |
    | sent row | 12 | about 14 above the row box (21 to the caps) |

14. **[P2]** The day separator is 15 pt medium; the design is `caption2`
    medium (11), `textSecondary`, §3.9.
15. **[P2]** Channel tag text is 15 pt; the design is `footnote` (13), §3.5.
16. **[P2]** Channel tag pill is 22 pt tall with paddings 9 / 11 and an
    `accent` stroke at 35 %; the design is 24 pt, 10 / 14, `accent` at about
    20 %, §3.5.
17. **[P2]** Channel tag icon is `Theme.accent` at 13 pt medium; the design is
    `accentBright` at 12 pt, §3.5.
18. **[P2]** Channel tag chevron is `Theme.secondary` at 80 %; the design is
    `textTertiary`, §3.5.
19. **[P2]** The tag's thread hook is `accent` at 85 % (≈#B65B43 over `bg`);
    the design is `accent` at full strength, §3.5.
20. **[P2]** The needs row's hook is white at 22 % (≈#434343); the design is
    `separatorStrong` (#353535), §3.7.
21. **[P2]** Needs row text is 15 pt with tail truncation; the design is
    `footnote` (13), with the title truncated in the middle, §3.7.
22. **[P2]** Sent row title is `.medium`; the design is `callout` semibold,
    `textPrimary`, §3.6.
23. **[P2]** Sent row icon is 7 pt from the text with a leading padding of 4;
    the design is 10.7 pt and 1 (the icon at x = 17), §3.6.
24. **[P2]** `QuickReplies` differs, §3.8:

    | Property | Code | Design |
    |---|---|---|
    | label | 17 pt regular | `calloutEmphasis` (15 medium) |
    | height | 35 | 36 (`sizeSmallButton`) |
    | horizontal padding | 14 | 18 / 17 |
    | fill | #141414 | `chip` (#191919) |
    | stroke | white 17 % | `chipStroke` (#404040) |

25. **[P2]** The ↓ button is a 36 pt glass circle, trailing inset 14; the
    design is a **40 pt** Liquid Glass circle at `marginScreen` 16, §3.11.
26. **[P2]** New lines scroll in with `withAnimation`; the design **inserts
    with `motion.instant`** while pinned to the bottom, §6.8.
27. **[P3]** The link colour is #689BE2; the design is `link` (#619BEA), §3.3.
28. **[P3]** The tag pill sits 48 pt from the screen edge; the design has 47,
    §3.5.
29. **[P3]** The ↓ button shows with `.easeOut(0.2)`, opacity and scale 0.8;
    the design is `motion.fade` with a 0.9 scale (estimated), §6.8.
30. **[P3]** Inline code is 14 pt mono on white at 7 %; the design is `mono`
    on `cardGrouped` with `radiusSmall` (read only in the card preview), §3.2.
31. **[P1]** The sent row opens the session directly (`open(Route(id:))`); the
    design opens the **message Details** sheet first, §5 (second recording,
    `video2-motion.md` §6.1–6.2).

**File: `ios/Sources/Floating.swift`**

1. **[P1]** The preview is a monospaced terminal (5.5 pt); the design shows
   **the session's chat as prose**: `micro` (≈6.3 pt, 8.5 pitch), bold,
   inline code, anchored to the bottom, §3.12.
2. **[P1]** The colour is static (`NeedsYou.orange` #AF4F34; strip #91422B);
   the design **pulses** `accentNeedsLow` ↔ `accentNeedsHigh` with
   `motion.needsPulse`, on the card and the strip, §6.1.
3. **[P1]** A tap opens the terminal route; the design **zooms the card into
   the session page** with `motion.zoom`, §6.6.
4. **[P1]** The position is a stored fraction of the area; the design
   **anchors the card under each screen's header** (152 main chat, 122
   channel, 183 Tasks) and glides with push and pop using `motion.float`,
   §3.12, §6.2.
5. **[P1]** The card does not tuck when another screen opens; the design
   **auto-tucks** (21.9 s), §5, §6.3.
6. **[P1]** Tuck drops the deck to opacity 0 and fades the strip in; the
   design **slides the card while an orange face cross-fades over it**
   (`motion.fade`), §6.3, §6.4.
7. **[P1]** The modal scales from 0.55 about anchor (0.8, 0.25); the design
   **grows from the card's own frame** (×1.79) after a ×1.03 lift, §6.7.
8. **[P2]** Tuck and untuck use `.spring(0.3, 0.05)` and `.spring(0.32,
   0.12)`, and the drag settle `.spring(0.35, 0.2)`; all should be
   `motion.float` (`.spring(duration: 0.4, bounce: 0.2)`), §6.3, §6.4.
9. **[P2]** The modal's spring is `.spring(0.42, 0.18)`; the design is
   `motion.panel` (`.spring(duration: 0.42, bounce: 0.1)`), §6.7.
10. **[P2]** The card is 143×215 with radius 17; the design is **144×216**
    with `radiusFloating` 18, §3.12.
11. **[P2]** The header differs, §3.12:

    | Property | Code | Design |
    |---|---|---|
    | × disc | 24 pt, black at 62 % | 20.5 pt, #423B37 |
    | title | 13 pt | `caption2` semibold (11) |
    | "Answer" | 13 pt | `caption2` medium (11) |
    | header height | 56 | 58 |

12. **[P2]** The card's chip differs, §3.12:

    | Property | Code | Design |
    |---|---|---|
    | label | 12.5 pt | `caption2` semibold (11) |
    | height | 21 | 22 |
    | side inset | 4 + 2 | 8 from the preview |
    | bottom inset | 6 | 7.7 |

13. **[P2]** The shadow is black at 45 %, radius 14, y 4; the design's is
    **faint**: about 15–20 %, radius about 8, y about 3, §3.12.
14. **[P2]** The strip differs, §3.13:

    | Property | Code | Design |
    |---|---|---|
    | width | 29 | 26 |
    | corner | 13 | `radiusFloating` 18 (the card's) |
    | ‹ | 19 pt medium | about 17 pt |
    | count | 13 pt semibold | `caption` semibold (12) |

15. **[P2]** The modal differs, §3.14:

    | Property | Code | Design |
    |---|---|---|
    | card | 252×375 | 258×387, top at y = 220 |
    | title under the card | 15 pt | `footnoteEmphasis` (13 semibold) |
    | "Answer" under it | 13 pt | `caption` (12) |
    | Close | white at 14 %, 35 pt tall | #434343, 76×36, `subhead` medium (14) |
    | top buttons | 34 pt | about 35 pt (`sizeSmallButton`) |

16. **[P3]** The modal dismisses with `.easeIn(0.2)`; the design's collapse is
    not measured: use `motion.panel` with a `motion.fade` backdrop
    (estimated), §6.7.
17. **[P3]** The border is white at 16 %, 0.6 pt; the design is a lighter
    hairline (#B8715C) about 0.33 pt over a 2 pt orange frame, §3.12.
18. **[P3]** `FloatLayout.margin` is 8 while `FloatingSessions.edge` is 16; the
    design shows only `marginScreen` 16, §3.12.
19. **[P1]** Every card is the orange needs-you card (`NeedsYouCard`); the
    design adds the dark **working** variant (no header, preview from the top,
    two-line chip "… / Working") with a 20 pt `accentDot` count badge on its
    top-right corner, §3.12a (second recording).
20. **[P1]** `flip(_:)` moves the **front** card out by 0.6 × width with an 8°
    tilt (`easeIn(0.16)`), then reorders with `.spring(0.4, 0.25)`; the
    design slides the **back** card out from under it (−125 pt, ≈ 1.5° tilt,
    0.94 → 1) and brings it to the front, `motion.shuffle` (out 0.35/0.27, in
    0.45/0.18), tilt ≤ 2°, §6.5. The deck's resting values (0.94 scale, 8 pt
    lower in code vs ≈ 10 measured) already match within error.
21. **[P2]** The count badge does not fade out during the shuffle and back in
    after it (`motion.fade`), §6.5.
22. **[P3]** The deck's back card is 8 pt lower in code; the second recording
    reads ≈ 10 pt, §6.5.
23. **[P3]** During the card → page zoom the chip does not leave on its own;
    the design slides it ≈ 40 pt down and fades it over ≈ 120 ms
    (`.transition(.offset(y: 40).combined(with: .opacity))`), §6.6.

### 7.5 Decided for Switchboard (not in either video)

Decided by the chat agent in Phase B, on Luiz's "implement the way you think
it's better". Each is built from existing tokens.

1. **Stop and run time on the working card** (requirements C4). The video's
   working card has no Stop, but a session that works on its own needs one,
   and the old channel page had "Stop" with an elapsed timer.
   - The working card's two-line chip reads "<> <title>" over
     "Working · 4:12": the run time is a live timer (`motion.instant`, digits
     `monospacedDigit`) from the session's `active_at`, which the server sets
     when the session's status changes to busy. Same `caption2` /
     `textSecondary` as "Working".
   - A **■ stop disc** sits at the chip's trailing end: 22 pt (the chip's
     height, so the chip keeps its shape), fill #464342 (the ‹ › discs'
     fill), a white `stop.fill` glyph at 8 pt, a 36 pt hit area. It is the
     composer's ■ (session-native.md §3.11) brought to the card.
   - Tapping ■ asks first (a system confirmation dialog: "Stop <title>?",
     destructive "Stop", Cancel), because the card is small and a stray tap
     would kill work. A channel's worker stops with the channel's Stop
     (`POST /channels/{id}/stop`: the session is killed, the running task
     fails "stopped by Luiz", the queue goes on). One of the main session's
     own workers is interrupted (`POST /sessions/{id}/interrupt`: its turn
     ends, the session stays). The card then turns idle on the next poll.
   - The enlarged modal (§3.14) of a working card shows "Working · 4:12"
     under the title instead of "Answer", and a **Stop** capsule next to
     Close (the same 76 × 36 capsule, #434343, `subhead` medium, the label in
     `destructive`).
   - The orange needs-you card has no ■: it waits on Luiz, nothing runs.
2. **Merge from the channel pill** (requirements C11). The channel's pill in
   the top bar opens a system `Menu` (glass, the system's own motion). Its
   item is "Merge into <folder>" (`arrow.triangle.merge`); "Stop" joins it
   while the channel is busy. Merge asks first (confirmation dialog: "Merge
   #<name> into <folder>?" with the server's rule underneath: "Its branch is
   merged into the folder's current branch. Nothing is pushed.") and then
   shows the server's answer (`POST /channels/{id}/merge`'s `result`, or its
   error) in an alert. A channel that works in its folder directly has no
   branch to merge: the item is not shown (`branch` empty). The component is
   `ChannelPillMenu` in `ChatScreen.swift`; the top bar wraps its pill in it.
3. **Permission-card summaries** (functional plan #12). A waiting session's
   card shows a short summary, not the raw screen: the agent's lines just
   above the prompt, at most **200 characters**, as prose in the card
   (`body`). Taken from `prompt_text` (the screen's last lines): the lines
   above the prompt's rule (`────`), without the agent's glyphs (⏺ ⎿ │ ┃),
   without his own input lines (❯ …), without the answer list ("1. Yes") and
   key hints ("esc to cancel"). The newest lines are kept; an older cut-off
   line starts with "…". When nothing is left, the question line itself
   ("Do you want to proceed?") is the summary. Used on the main chat's ask
   rows, a channel's needs card when the task has no reply yet, and the
   floating card's preview of a waiting session.
4. **Session links.** A link is a session link when its URL is
   `switchboard://session/<id>` or its text is a live session's title. It
   gets the ◯ icon (§3.3) and opens that session. Its trailing dot is
   `accentDot` while the session waits on Luiz and `running` while it works;
   no dot otherwise (open question 8: the dot does not pulse, the card does).
5. **The card's vertical place after a drag.** The card rests under each
   screen's header (152 main chat, 122 channel); a drag keeps its vertical
   distance from that anchor, so the card still glides with push and pop
   (`motion.float`). A drag still snaps it to the nearer side or tucks it.
6. **Bubble colour of the main chat** is `bubbleUserMain` (#4C1F12, as
   measured); a channel's is `bubbleUser(for:)` its colour (sidebar look,
   Customize sheet).
7. **The card preview's transcript.** Until the native item stream exists,
   the preview is the session's tasks as prose at `micro`: each task's text
   in a small right-aligned `bubbleUser` bubble and its reply as text, then a
   waiting session's summary (item 3), anchored to the bottom. With no task
   text yet it falls back to the terminal's last lines.
8. **The strip when nobody waits.** The strip counts the sessions that need
   Luiz and pulses orange (§3.13). When the deck holds only working
   sessions, the tucked face is the dark card's (`bg`, `chipStroke` rim, no
   pulse) and its number counts the sessions in the deck.
9. **Tap opens the session page**, not the terminal: the card is a
   `matchedTransitionSource` when the app shell provides the `floatZoom`
   namespace, so the page can zoom out of it (`motion.zoom`). The terminal
   stays reachable from the session page and from the modal's … menu
   ("Open session").
10. **Close confirmations** (the main session's `stop_worker`,
    docs/contract.md "Closing sessions"). Each worker the main session
    asked to close is **its own ask row** in the main chat, after the start
    asks and before the channel asks, oldest request first (the order main
    asked in). Five requests are five rows, each answered on its own; a row
    leaves on the next poll once answered.
    - The needs row (§3.7) reads "Close <title>?" (the session's `label`);
      tapping it opens the session page, so he can look before he answers.
    - The card under it (§3.2, `body`) is the main session's reason
      (`stop_why`), or "The main session asks to close it." when it gave
      none, then "Folder: `<folder>`".
    - The quick replies (§3.8) are **Allow** and **Not now**: the same
      `chip` capsules as every other ask, no destructive red. The row is
      itself the confirmation he was asked for, so no system dialog follows
      (unlike the card's ■ in item 1, which is a stray-tap guard). Allow is
      `POST /sessions/{id}/approve?prompt=stop`, Not now `.../deny?prompt=stop`.
    - A spoken "allow" answers every row at once (server-side, contract.md
      "Voice approval"); the rows simply go on the next poll.
    - The older session screen (`SessionView`, the main session's page
      there) shows the same request as a `PromptCard` titled "Close
      <title>?" with Not now / Allow, beside the start cards.

---

## 8. Open questions

1. **Drag and snap to an edge.** The card is never dragged in the video. Keep
   the current behaviour: it settles against the nearer side, and a fling past
   40 % of the card's width tucks it. Use `motion.float` for the settle.
2. **Side arrows ‹ ›** for flipping between several waiting sessions.
   Answered by the second recording: ≈ 30 pt discs on the card's sides, a
   two-phase shuffle (§3.12a, §6.5). Still open: a deck of three or more.
3. **What × on the card does.** It is never tapped. Assume it tucks.
4. **The modal's Close, × and … and the backdrop tap** are never used. The
   collapse animation and the … menu are unknown.
5. **The card's y.** It is 152, 122 or 183 depending on the screen. That fits
   "under each screen's header". Whether a drag changes it per screen is
   unknown.
6. **Why multi-block reply cards have about 3 pt more padding** than
   one-paragraph cards (16 and 18 against 13). It may be Markdown block
   margins. Pick one value, `cardPadV` (9.5), unless the difference matters.
7. **Plain links** (without ◯ and the dot), **headings**, **code blocks** and
   **images** in reply cards are not seen.
8. **Whether the link's status dot pulses** with the card, and which colours it
   takes for states other than needs-you.
9. **A pressed chip**, the state after a chip is answered, and a disabled chip
   are not seen.
10. **How a typed message arrives** (it may slide up, or fade), and the ↓
    button's own fade, are not captured.
11. **Bubble colours of other channels.** Only orange (main, infra) and pink
    (dednets) are seen. The `bubbleUser` rule "a deep tint of the channel
    colour" is inferred from those two (foundations §8).
