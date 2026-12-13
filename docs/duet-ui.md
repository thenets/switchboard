# The app's new look (from Luiz's reference recording)

Luiz recorded another app ("Claude Duet") for 176 s and asked for its UI
and animations, as close to pixel-perfect as possible. **This pass is UI
only:**
- Where the recording maps to something Switchboard already has, restyle
  the real code.
- Where it doesn't, build it as it looks, with sample data, even if
  nothing works behind it.

## Sources
- **Video:** `/Users/luiz/projects/switchboard/inbox/ScreenRecording_12-12-2026 03-09-56_1.MP4`
  (1206×2622 at 60 fps, a 3× iPhone: divide by 3 for points).
- **Frames at 1 fps, half size:**
  `/private/tmp/claude-501/-Users-luiz-projects/caeadea1-437c-5c52-8b59-e9de5c9416c9/scratchpad/ref/full/tNNN.jpg`.
  NNN is the second plus 1, so t001 is 0 s.
- **Finer frames:** extract them with ffmpeg, for example
  `-ss 12.5 -frames:v 1`, or a short burst at 30 fps to study an animation.

## Branding
Our own names, never theirs. This is Switchboard, not Claude:
- "Claude Duet" becomes **Switchboard**;
- "Message Claude Duet" becomes **Message Switchboard**;
- "Claude needs you" becomes **Needs you**;
- "Answer Claude" becomes **Answer**;
- "Claude Code" becomes the worker's agent name, such as "opencode";
- "What Claude has access to" becomes "What Switchboard has access to".

The logo is our own: an orange disc with a white wave, drawn in SwiftUI.
Use no Anthropic or third-party logos. Connector rows show a neutral SF
Symbol or a coloured letter tile.

## Theme
`Theme.swift`, measured from the video, all dark:
- background #0E0E0E;
- cards #20201E;
- field #1B1B19;
- bars #262626;
- accent #D46A4D;
- deep accent (the "needs you" card) #8C3F2A;
- text #EDEAE9.

The font is the system font; text sizes are read from the video
(pixels ÷ 3).

## Timeline (seconds)

| s | What |
|---|---|
| 0–14 | **Main chat ("Everything")**: assistant replies as dark cards; a link chip; a channel tag "#infra ›" above a group. The floating orange "needs you" card at top right, with "Answer" and a chip at the bottom, flips and tucks into a right-edge orange strip with ‹ and a count. Opening #infra shows a header pill "▣ infra", "Sent to … · <title> ›" rows and orange user bubbles ("Yes, clean Immich"). |
| 22 | **Logo tap**: the access sheet. A big logo, "What … has access to", rows (Files and docs, Mail, Calendar, Team chat, Payments "Can't make purchases yet") with + and ›, then "Suggested" with "Search plugins" and connector rows with Connect. |
| 24–28 | A small menu by the logo. |
| 30–34 | Keyboard up, typing in the field. |
| 32–46 | **Dictation**: a bar reading "Say “okay send” to send" with ×, then the field, then a row with × · a waveform line that moves · ■ · ↑. |
| 46–62 | **Voice conversation**: an orange orb above the input with "Connecting…", then an animated wave orb. A "Today" separator, orange user bubbles, the reply. The bar reads "+ Message … · mic · ×". |
| 64–68 | **"Conversation ended · 15s"** row with 👍 👎 ×. |
| 70 | **Session page**: ‹, a two-line title ("DedNets-mono MCP web convers…", "sandbox"), "…". A transcript, then "+ Message <agent>" with a mic. |
| 72 | **The "needs you" card enlarged** as a modal in the middle, with "Close". |
| 80–84 | **More sheet**: a card with the session name, then Rename, Background tasks, Archive session, Open in <agent>. |
| 86–98 | **"+" → Add to chat sheet**: × "Add to chat", a Photos tab; a Photos banner; Camera; Add files; Plugins ›; Skills ›; New session ›. |
| 104–110 | **Tasks tab**: "Tasks" title; an "All channels ⌄" filter with search; sections Important · 2, Suggested · 4 with Start buttons, "Show 1 more", Can wait · 1, Scheduled · 1, Resolved · 2; an "Add a task…" field with a mic. |
| 112–118 | **Task page**: title, ⟳ … ×, a summary, "Last updated", "What … is doing" (a checklist with states), "Decisions and updates" (a timeline), "Add a reply". |
| 120–122 | **Make tab** (not built: removed in TN-501): a grid of cards, then "Recent ⌄ · All types ⌄" with search, file rows (an icon, name, "MD · 20 h ago", …) and an orange + button. |
| 124–128 | **Sessions sheet**: × "Sessions" ⟳; "+ New session"; "Needs input" and "Your turn" sections of </> rows with a title and "Stopped 12 min ago · sandbox". |
| 130 | **Sidebar** opening from the left. |
| 132–142 | **Channel chat "dednets"**: "Connect forge to the DedNets c… · Needs input" rows, quick-reply chips ("↳ Push and deploy", "↳ Not yet"), orange user bubbles. |
| 144–150 | **Customize #dednets**: Cancel / title / Save, a big icon, the name field, an icon grid and a colour row. |
| 152–154 | **Sidebar**: Switchboard header, "Everything · Your main channel", channels with a subtitle, "+ New channel". A long press gives a menu: Instructions, Customize #x, Archive, Delete (red), Ask Siri. |
| 156–160 | **Instructions sheet**: Cancel / Instructions / Save, "#dednets", a text area, a caption. |
| 166–175 | Session page with the keyboard. |

## Who owns what
One agent per area, each in its own worktree on its own branch. **Edit only
your files.** Theme.swift, AppShell.swift and API.swift are shared and
read-only. If you need something from the API, add an `extension API` in
your own file.

| Agent | Files |
|---|---|
| chat | Chrome.swift (TopBar, TabBar), ChatScreen.swift, Floating.swift (the floating card + the enlarged modal; keep TerminalView working), UITests/FloatingUITests.swift |
| composer | Composer.swift (all input states + the Add to chat sheet), VoiceMode.swift (orb, ended row), UITests/VoiceModeUITests.swift |
| sidebar | Sidebar.swift (the sidebar, long-press menu, Instructions, Customize, AccessSheet) |
| tasks | TasksTab.swift (with the task page) |
| sessions | SessionsSheet.swift (the sheet, SessionPage, the More sheet), UITests/RenameUITests.swift |

**Interfaces fixed by AppShell.swift:**
- `TopBar`, `TabBar`;
- `ChatScreen(api:channel:)`;
- `Composer(api:sessionID:channelID:placeholder:onSent:)`;
- `SidebarView(api:selected:close:)`, `AccessSheet()`;
- `TasksTab(api:)`;
- `SessionsSheet(api:open:)`, `SessionPage(api:sessionID:)`.

Don't change these signatures. The old views (SessionsView, SessionView,
ChannelView) stay compiling for now; borrow their logic.
