import SwiftUI

// The native session view's components (session-native.md §3, §6, §9):
// inbound cards, agent text, tool rows, helper rows and cards, the running
// panel with helper Details, and the tool, command-list and host Details
// sheets. Fed by `NativeTranscript` (NativeSession.swift).

// MARK: - Shared bits

/// Tool rows dim on touch-down, no highlight (session-native.md §6.4; no token, one-off).
struct RowDim: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.opacity(configuration.isPressed ? 0.65 : 1)
    }
}

/// A Liquid Glass circle or capsule on iOS 26; the hand-drawn `glassFill`
/// veil before it (foundations §3.6).
struct SessionGlass<S: Shape>: ViewModifier {
    let shape: S
    var fill: Color = Theme.glassFill

    func body(content: Content) -> some View {
        if #available(iOS 26.0, *) {
            content.glassEffect(.regular.interactive(), in: shape)
        } else {
            content.background(fill, in: shape)
                .overlay(shape.stroke(Color.white.opacity(0.08), lineWidth: 0.5))
        }
    }
}

extension View {
    func sessionGlass<S: Shape>(_ shape: S, fill: Color = Theme.glassFill) -> some View {
        modifier(SessionGlass(shape: shape, fill: fill))
    }
}

/// A sheet's round header button: `sizeSheetButton` on `buttonFill` (× ‹ in sheets).
struct SheetCircleButton: View {
    let systemName: String
    let label: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: systemName)
                .font(.system(size: 17, weight: .medium))
                .foregroundStyle(Theme.textOnSheetTitle)
                .frame(width: Theme.sizeSheetButton, height: Theme.sizeSheetButton)
                .background(Theme.buttonFill, in: Circle())
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
        .accessibilityIdentifier("sheet-\(label)")
    }
}

/// `motion.shimmer`: a brighter band sweeps left → right over running text
/// (session-native.md §6.12), opacity 0.35 → 1 → 0.35.
struct Shimmer: ViewModifier {
    @State private var phase = false
    private let band: CGFloat = 160

    func body(content: Content) -> some View {
        content.mask {
            GeometryReader { g in
                ZStack(alignment: .leading) {
                    Color.white.opacity(0.35)
                    LinearGradient(colors: [.white.opacity(0.35), .white, .white.opacity(0.35)],
                                   startPoint: .leading, endPoint: .trailing)
                        .frame(width: band * 2)
                        .offset(x: phase ? g.size.width : -band * 2)
                }
            }
        }
        .onAppear { withAnimation(Motion.shimmer.animation) { phase = true } }
    }
}

/// A view whose content is clamped to `lines` lines plus a fading one,
/// with Show more / Show less (session-native.md §3.3, §6.6).
struct Clamped<Content: View>: View {
    let lines: Int
    var lineHeight: CGFloat = Typography.transcript.lineHeight ?? 23.9
    @ViewBuilder let content: Content

    @State private var full: CGFloat = 0
    @State private var expanded = false

    private var clampHeight: CGFloat { CGFloat(lines + 1) * lineHeight }
    private var clamps: Bool { full > clampHeight + 2 }

    var body: some View {
        VStack(alignment: .leading, spacing: Theme.space8) {
            content
                .fixedSize(horizontal: false, vertical: true)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { full = $0 }
                .frame(height: clamps && !expanded ? clampHeight : nil, alignment: .top)
                .clipped()
                .mask {
                    if clamps && !expanded {
                        VStack(spacing: 0) {
                            Color.white
                            LinearGradient(colors: [.white, .white.opacity(0)], startPoint: .top, endPoint: .bottom)
                                .frame(height: lineHeight)
                        }
                    } else {
                        Color.white
                    }
                }
            if clamps {
                Button(expanded ? "Show less" : "Show more") {
                    withAnimation(Motion.list.animation) { expanded.toggle() }
                }
                .buttonStyle(.plain)
                .typeStyle(Typography.subhead)
                .foregroundStyle(Theme.textSecondary)
                .accessibilityIdentifier(expanded ? "showLess" : "showMore")
            }
        }
    }
}

// MARK: - The transcript

struct NativeTranscriptView: View {
    let transcript: NativeTranscript
    let onTool: (NativeItem) -> Void
    let onGroup: ([NativeItem]) -> Void
    let onHelper: (NativeItem) -> Void

    var body: some View {
        let rows = transcript.rows
        ForEach(Array(rows.enumerated()), id: \.element.id) { i, row in
            rowView(row)
                .padding(.top, i == 0 ? Theme.space8 : gap(rows[i - 1], row))
                .transition(.opacity)
        }
    }

    /// Rows that are 44 pt tall carry their own air; prose and cards get a
    /// paragraph's (≈17.7) or a card's (≈26) gap (session-native.md §3.3–3.7).
    private func gap(_ a: NativeRow, _ b: NativeRow) -> CGFloat {
        func compact(_ r: NativeRow) -> Bool {
            switch r {
            case .tool, .group, .helperMessage, .background, .thinking, .permission: true
            default: false
            }
        }
        if compact(a) && compact(b) { return 0 }
        if case .inbound = a { return 26 - (compact(b) ? 12 : 0) }
        if case .helpers = a { return 14 - (compact(b) ? 12 : 0) }
        if compact(a) || compact(b) { return 4 }
        return SessionMarkdown.paragraphGap
    }

    @ViewBuilder private func rowView(_ row: NativeRow) -> some View {
        switch row {
        case .inbound(let item):
            InboundCard(item: item)
        case .text(let item):
            SessionMarkdown(source: item.text ?? "")
        case .thinking(let item):
            ThinkingRow(item: item)
        case .tool(let item):
            if item.isFailed {
                FailedRow(item: item) { onTool(item) }
            } else {
                ToolRow(item: item) { onTool(item) }
            }
        case .group(_, let members, let summary):
            GroupRow(summary: summary) { onGroup(members) }
        case .helpers(_, let batch):
            HelpersCard(batch: batch, inPanel: false)
        case .helperMessage(let item, let helper):
            HelperMessageRow(item: item, helper: helper)
        case .background(let item):
            BackgroundRow(item: item)
        case .permission(let item):
            PermissionRow(item: item) { onTool(item) }
        case .notice(let item):
            Text(item.text ?? "")
                .typeStyle(Typography.footnote)
                .foregroundStyle(Theme.textTertiary)
        case .error(let item):
            HStack(alignment: .firstTextBaseline, spacing: Theme.space8) {
                Image(systemName: "exclamationmark.triangle")
                Text(item.text ?? "Something went wrong.").typeStyle(Typography.callout)
            }
            .foregroundStyle(Theme.danger)
        case .turn(let item):
            Text(turnText(item))
                .typeStyle(Typography.footnote)
                .foregroundStyle(Theme.textTertiary)
        }
    }

    private func turnText(_ item: NativeItem) -> String {
        let word = item.outcome == "interrupted" ? "Stopped" : item.outcome == "failed" ? "Failed" : "Done"
        guard let d = item.duration else { return word }
        return "\(word) · \(NativeFormat.duration(d))"
    }
}

// MARK: - B. Inbound message

/// Everything sent to the agent: a left-aligned `cardInbound` card, max
/// 329 wide, 7 lines then Show more; the attribution line when the main
/// agent or a channel sent it (session-native.md §3.3, §9).
struct InboundCard: View {
    let item: NativeItem
    static let maxWidth: CGFloat = 329

    var body: some View {
        VStack(alignment: .leading, spacing: 12.7) {
            // Sent by another agent or a channel; not Luiz's own words,
            // nor what was typed in the session's terminal.
            if let o = item.origin, !["luiz", "terminal"].contains(o) {
                attribution
            }
            card(item.text ?? "")
        }
    }

    private var attribution: some View {
        HStack(spacing: 0) {
            // Our mark: the accent disc with a wave, on a 20 pt ring (one-off sizes).
            ZStack {
                Circle().fill(Theme.sheet)
                    .overlay(Circle().strokeBorder(Color(hex: 0x3A3A3A), lineWidth: 0.5))
                    .frame(width: 20, height: 20)
                Circle().fill(Theme.accent).frame(width: 14.3, height: 14.3)
                Image(systemName: "waveform")
                    .font(.system(size: 7, weight: .bold))
                    .foregroundStyle(.white)
            }
            .padding(.leading, 2)
            Text(item.sender ?? "Switchboard")
                .font(.system(size: Typography.subhead.size, weight: .semibold))
                .foregroundStyle(Theme.textSecondary)
                .padding(.leading, 10)
            if let ch = item.channel, !ch.isEmpty {
                Text("#\(ch)")
                    .typeStyle(Typography.subhead)
                    .foregroundStyle(Theme.textSecondary)
                    .padding(.leading, 6)
            }
        }
        .lineLimit(1)
    }

    private func card(_ text: String) -> some View {
        InboundBody(text: text)
    }
}

/// The card itself, also used for a helper's expanded message (no attribution).
struct InboundBody: View {
    let text: String

    var body: some View {
        Clamped(lines: 7) { SessionMarkdown(source: text) }
            .padding(.horizontal, Theme.cardPadH)
            .padding(.top, Theme.space12)
            .padding(.bottom, 11)
            .frame(maxWidth: InboundCard.maxWidth, alignment: .leading)
            .background(Theme.cardInbound, in: RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous))
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

// MARK: - D. Tool rows

/// `>_` one shell command, a list for a group, a wrench for any other tool.
struct ToolIcon: View {
    let kind: String

    var body: some View {
        Group {
            switch kind {
            case "shell":
                Text(">_").font(.system(size: 15, weight: .medium, design: .monospaced))
            case "group": Image(systemName: "list.bullet").font(.system(size: 16))
            case "read": Image(systemName: "doc.text").font(.system(size: 15))
            case "edit", "write": Image(systemName: "pencil").font(.system(size: 15))
            case "search": Image(systemName: "magnifyingglass").font(.system(size: 15))
            case "background": Image(systemName: "clock.arrow.circlepath").font(.system(size: 15))
            case "permission": Image(systemName: "hand.raised").font(.system(size: 15))
            default: Image(systemName: "wrench").font(.system(size: 15))
            }
        }
        .foregroundStyle(Theme.iconSecondary)
        .frame(width: 24)
    }
}

/// "Ran git merge …  ›": icon column centred at x 28, the label at 49.3,
/// the verb `textSecondary`, the object `textPrimary`, the chevron
/// following the text (session-native.md §3.5). A running call reads
/// "Running …" under `motion.shimmer` (§9).
struct ToolRow: View {
    let item: NativeItem
    let tap: () -> Void

    var body: some View {
        Button(action: tap) {
            HStack(spacing: 0) {
                ToolIcon(kind: item.toolKind)
                label
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .padding(.leading, 9.3)
                    .modifier(RunningShimmer(on: item.isRunning))
                Image(systemName: "chevron.right")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(Theme.iconTertiary)
                    .padding(.leading, 8)
                Spacer(minLength: 0)
            }
            .frame(height: Theme.sizeToolRow)
            .contentShape(Rectangle())
        }
        .buttonStyle(RowDim())
        .accessibilityIdentifier("tool-\(item.id)")
    }

    private var label: Text {
        var verb = AttributedString(item.rowVerb + " ")
        verb.foregroundColor = Theme.textSecondary
        var obj = AttributedString(item.rowObject)
        obj.foregroundColor = Theme.textPrimary
        var out = verb + obj
        // An edit's line counts: "Edited notes.txt +1 −1" (§10).
        if ["edit", "write"].contains(item.toolKind), !item.isRunning {
            let d = item.diffCounts
            if d.added > 0 { var a = AttributedString(" +\(d.added)"); a.foregroundColor = Theme.diffAdd; out += a }
            if d.removed > 0 { var r = AttributedString(" −\(d.removed)"); r.foregroundColor = Theme.danger; out += r }
        }
        return Text(out).font(Typography.toolLabel.font)
    }
}

private struct RunningShimmer: ViewModifier {
    let on: Bool
    func body(content: Content) -> some View {
        if on { content.modifier(Shimmer()) } else { content }
    }
}

/// "Failed · Ran python3 …": a 28.3 pt `failedFill` pill, all in `danger` (§3.5).
struct FailedRow: View {
    let item: NativeItem
    let tap: () -> Void

    var body: some View {
        Button(action: tap) {
            HStack(spacing: 0) {
                Image(systemName: "exclamationmark.triangle")
                    .font(.system(size: 12))
                    .frame(width: 20)
                    .padding(.leading, 7)
                Text("Failed · \(item.toolKind == "shell" ? "Ran" : "Used") \(item.rowObject)")
                    .typeStyle(Typography.footnote)
                    .lineLimit(1)
                    .padding(.leading, 9)
                Spacer(minLength: 8)
                Image(systemName: "chevron.right")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(Theme.iconTertiary)
                    .padding(.trailing, 13)
            }
            .foregroundStyle(Theme.danger)
            .frame(height: 28.3)
            .background(Theme.failedFill, in: RoundedRectangle(cornerRadius: Theme.radiusTile, style: .continuous))
            .contentShape(Rectangle())
        }
        .buttonStyle(RowDim())
        .padding(.vertical, Theme.space4)
        .accessibilityIdentifier("tool-\(item.id)")
    }
}

/// An approval the agent asked for: "Waiting for you · Edit notes.txt"
/// (shimmering) until answered, then "Allowed · …" or "Denied · …" (§10).
struct PermissionRow: View {
    let item: NativeItem
    let tap: () -> Void

    var body: some View {
        Button(action: tap) {
            HStack(spacing: 0) {
                ToolIcon(kind: "permission")
                Text(item.permissionText)
                    .font(Typography.toolLabel.font)
                    .foregroundStyle(Theme.textSecondary)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .padding(.leading, 9.3)
                    .modifier(RunningShimmer(on: item.isRunning))
                Image(systemName: "chevron.right")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(Theme.iconTertiary)
                    .padding(.leading, 8)
                Spacer(minLength: 0)
            }
            .frame(height: Theme.sizeToolRow)
            .contentShape(Rectangle())
        }
        .buttonStyle(RowDim())
        .accessibilityIdentifier("permission-\(item.id)")
    }
}

/// A file's unified diff in the §3.10 code block: added lines `diffAdd`,
/// removed `danger`, hunk lines `textTertiary` (session-native.md §10).
struct DiffBlock: View {
    let patch: String
    @Environment(\.displayScale) private var scale

    var body: some View {
        Text(attributed)
            .typeStyle(Typography.monoCode)
            .foregroundStyle(Color(hex: 0xE6E6EA))
            .textSelection(.enabled)
            .padding(.horizontal, Theme.space16)
            .padding(.vertical, Theme.space12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Theme.codeBlock, in: RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous)
                .strokeBorder(Theme.codeBlockRim, lineWidth: 1 / scale))
    }

    private var attributed: AttributedString {
        var out = AttributedString()
        for (i, line) in NativeFormat.diffLines(patch).enumerated() {
            if i > 0 { out += AttributedString("\n") }
            switch line {
            case .added(let s): var a = AttributedString(s); a.foregroundColor = Theme.diffAdd; out += a
            case .removed(let s): var a = AttributedString(s); a.foregroundColor = Theme.danger; out += a
            case .hunk(let s): var a = AttributedString(s); a.foregroundColor = Theme.textTertiary; out += a
            case .context(let s): out += AttributedString(s)
            }
        }
        return out
    }
}

/// "Ran 2 commands ›", all `textSecondary`, chevron `iconSecondary` 11.7 after.
struct GroupRow: View {
    let summary: NativeSummary
    let tap: () -> Void

    var body: some View {
        Button(action: tap) {
            HStack(spacing: 0) {
                ToolIcon(kind: "group")
                SummaryText(summary: summary)
                    .lineLimit(1)
                    .padding(.leading, 9.3)
                Image(systemName: "chevron.right")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(Theme.iconSecondary)
                    .padding(.leading, 11.7)
                Spacer(minLength: 0)
            }
            .frame(height: Theme.sizeToolRow)
            .contentShape(Rectangle())
        }
        .buttonStyle(RowDim())
        .accessibilityIdentifier("toolGroup")
    }
}

/// "Ran 43 commands, read a file, +860, created 4 files": `textSecondary`,
/// the lines added in `diffAdd`.
struct SummaryText: View {
    let summary: NativeSummary

    var body: some View {
        var out = AttributedString()
        for (i, p) in summary.parts.enumerated() {
            if i > 0 { out += AttributedString(", ") }
            switch p {
            case .text(let s): out += AttributedString(s)
            case .added(let n):
                var a = AttributedString("+\(n)"); a.foregroundColor = Theme.diffAdd; out += a
            case .removed(let n):
                var a = AttributedString("−\(n)"); a.foregroundColor = Theme.danger; out += a
            }
        }
        return Text(out)
            .font(Typography.toolLabel.font)
            .foregroundStyle(Theme.textSecondary)
    }
}

/// A background job's row in the transcript.
struct BackgroundRow: View {
    let item: NativeItem

    var body: some View {
        HStack(spacing: 0) {
            ToolIcon(kind: "background")
            Text(label)
                .font(Typography.toolLabel.font)
                .lineLimit(1)
                .padding(.leading, 9.3)
            Spacer(minLength: 0)
        }
        .frame(height: Theme.sizeToolRow)
    }

    private var label: AttributedString {
        var verb = AttributedString(item.isRunning ? "Running in background " : "Ran in background ")
        verb.foregroundColor = Theme.textSecondary
        var obj = AttributedString(item.title ?? item.commandText ?? "a job")
        obj.foregroundColor = Theme.textPrimary
        return verb + obj
    }
}

/// "Thought for 6 s ›": one `callout` line; expanded, the text in `textTertiary`.
struct ThinkingRow: View {
    let item: NativeItem
    @State private var open = false

    var body: some View {
        VStack(alignment: .leading, spacing: Theme.space4) {
            Button {
                withAnimation(Motion.list.animation) { open.toggle() }
            } label: {
                HStack(spacing: Theme.space8) {
                    Text(item.isRunning ? "Thinking…" : item.duration.map { "Thought for \(NativeFormat.duration($0))" } ?? "Thought")
                    Image(systemName: "chevron.right")
                        .font(.system(size: 11, weight: .semibold))
                        .rotationEffect(.degrees(open ? 90 : 0))
                }
                .typeStyle(Typography.callout)
                .foregroundStyle(Theme.textSecondary)
                .frame(minHeight: Theme.sizeToolRow)
                .contentShape(Rectangle())
            }
            .buttonStyle(RowDim())
            .disabled((item.text ?? "").isEmpty)
            if open, let t = item.text {
                Text(t)
                    .typeStyle(Typography.callout)
                    .foregroundStyle(Theme.textTertiary)
                    .padding(.bottom, Theme.space8)
                    .transition(.opacity)
            }
        }
    }
}

// MARK: - E. Helper-message row

/// "◇ general-purpose helper sent a message ›"; tap expands the message
/// as an inbound card under it (session-native.md §3.6, `motion.list`).
struct HelperMessageRow: View {
    let item: NativeItem
    let helper: NativeItem?
    @State private var open = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                withAnimation(Motion.list.animation) { open.toggle() }
            } label: {
                HStack(spacing: 0) {
                    Image(systemName: "diamond")
                        .font(.system(size: 10.3))
                        .foregroundStyle(Theme.iconSecondary)
                        .frame(width: 22, height: 22)
                        .background(Theme.cardGrouped, in: Circle())
                        .frame(width: 24)
                    Text(label)
                        .font(Typography.toolLabel.font)
                        .lineLimit(1)
                        .padding(.leading, 9.3)
                    Image(systemName: "chevron.right")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(Theme.iconTertiary)
                        .rotationEffect(.degrees(open ? 90 : 0))
                        .padding(.leading, 4.7)
                    Spacer(minLength: 0)
                }
                .frame(height: Theme.sizeToolRow)
                .contentShape(Rectangle())
            }
            .buttonStyle(RowDim())
            .accessibilityIdentifier("helperMessage-\(item.id)")
            if open {
                InboundBody(text: item.text ?? item.result ?? "")
                    .padding(.top, 1)
                    .padding(.bottom, Theme.space12)
                    .transition(.opacity)
            }
        }
    }

    private var label: AttributedString {
        var kind = AttributedString(helper?.agent ?? "general-purpose")
        kind.font = .system(size: Typography.toolLabel.size, weight: .semibold)
        kind.foregroundColor = Theme.textPrimary
        var mid = AttributedString(" helper ")
        mid.foregroundColor = Theme.textSecondary
        var end = AttributedString("sent a message")
        end.foregroundColor = Theme.textPrimary
        return kind + mid + end
    }
}

// MARK: - F. Helpers card

/// "1 helper / Running 4m 50s / ■", then "1 running" under it (§3.7).
struct HelpersCard: View {
    let batch: [NativeItem]
    let inPanel: Bool

    private var runningCount: Int { batch.filter(\.isRunning).count }
    private var start: Date? { batch.compactMap { NativeFormat.date($0.started) }.min() }
    private var end: Date? {
        runningCount > 0 ? nil : batch.compactMap { NativeFormat.date($0.ended) }.max()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 0) {
                Text(batch.count == 1 ? "1 helper" : "\(batch.count) helpers")
                    .typeStyle(Typography.body)
                    .foregroundStyle(Theme.textMuted)
                HStack(spacing: 0) {
                    Text(statusWord)
                        .typeStyle(Typography.subhead)
                        .foregroundStyle(Theme.textPrimary)
                        .frame(width: 66, alignment: .leading)
                    if let start {
                        TimelineView(.periodic(from: .now, by: 1)) { ctx in
                            Text(NativeFormat.elapsed((end ?? ctx.date).timeIntervalSince(start)))
                                .font(.system(size: Typography.subhead.size).monospacedDigit())
                                .foregroundStyle(Theme.textMuted)
                        }
                    }
                }
                .padding(.top, Theme.space8)
                HStack(spacing: 6) {
                    ForEach(batch) { h in
                        RoundedRectangle(cornerRadius: 2, style: .continuous)
                            .fill(color(h))
                            .frame(width: 8, height: 8)
                    }
                }
                .padding(.top, 11)
            }
            .padding(.leading, 15.3)
            .padding(.vertical, 17)
            .frame(maxWidth: .infinity, minHeight: 91.3, alignment: .topLeading)
            .background { background }
            Text(runningCount > 0 ? "\(runningCount) running" : "Finished")
                .typeStyle(Typography.footnote)
                .foregroundStyle(Theme.textSecondary)
                .padding(.leading, 0.7)
                .padding(.top, 7.7)
        }
        .accessibilityIdentifier("helpersCard")
    }

    private var statusWord: String {
        if runningCount > 0 { return "Running" }
        return batch.contains(where: \.isFailed) ? "Failed" : "Done"
    }

    private func color(_ h: NativeItem) -> Color {
        if h.isRunning { return Theme.running }
        if h.isFailed { return Theme.danger }
        if h.status == "cancelled" { return Theme.textTertiary }
        return Theme.success
    }

    @ViewBuilder private var background: some View {
        let shape = RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous)
        if inPanel {
            shape.fill(LinearGradient(colors: [Theme.panelHelpersTop, Theme.panelHelpersBottom],
                                      startPoint: .top, endPoint: .bottom))
                .overlay(alignment: .top) {
                    shape.stroke(Theme.panelHelpersRim, lineWidth: 1)
                        .mask(LinearGradient(colors: [.white, .clear], startPoint: .top, endPoint: .init(x: 0.5, y: 0.15)))
                }
        } else {
            shape.fill(Theme.sheetCard)
        }
    }
}

// MARK: - G. Running panel

/// Where the running panel is: closed (the header's subtitle), the list,
/// pulled open as Background tasks, or a helper's Details.
enum PanelMode: Equatable {
    case closed, list, background
    case details(String)

    var isFull: Bool {
        switch self {
        case .background, .details: true
        default: false
        }
    }
}

/// The panel that drops from the header "N running ⌄" (session-native.md
/// §3.8–3.9, video2-motion.md §6.8–6.10): `panel` x 8–394 from y ≈82,
/// `motion.panelMorph` open (bouncy) and close (flat); a pull past 120 pt
/// opens Background tasks at full height; a helper's Details is pushed
/// inside it at full height.
struct RunningPanel: View {
    @Binding var mode: PanelMode
    let transcript: NativeTranscript
    let title: String
    let hostLine: AnyView
    let onTool: (NativeItem) -> Void
    let onGroup: ([NativeItem]) -> Void

    @State private var listHeight: CGFloat = 300
    @State private var pull: CGFloat = 0
    @State private var shown = false
    /// Background tasks came from pulling the list down: × goes back to
    /// the list. Opened from the More sheet, × closes the panel.
    @State private var pulledFromList = false

    private let collapsed = CGSize(width: 70, height: 20)

    var body: some View {
        // Screen coordinates: the panel's rest top is y ≈ 82, the full
        // states start at 0 (their bars sit under the status bar).
        GeometryReader { outer in
            // Read the insets here (a reader that ignores the safe area
            // reports none), then lay out in screen coordinates.
            let safeTop = outer.safeAreaInsets.top
            let screen = CGSize(width: outer.size.width,
                                height: outer.size.height + safeTop + outer.safeAreaInsets.bottom)
            panelBody(size: screen, safeTop: safeTop)
                .frame(width: screen.width, height: screen.height, alignment: .top)
                .offset(y: -safeTop)
        }
        .onChange(of: mode) { old, new in
            if old == .closed, new != .closed {
                withAnimation(Motion.panelMorph.open.animation) { shown = true }
            }
        }
        .onAppear { if mode != .closed { withAnimation(Motion.panelMorph.open.animation) { shown = true } } }
    }

    private func panelBody(size g: CGSize, safeTop: CGFloat) -> some View {
        Group {
            let full = mode.isFull
            let open = mode != .closed && shown
            let top = full ? 0 : safeTop + 20
            let width = open ? g.width - 2 * Theme.marginSheet : collapsed.width
            let height = open ? (full ? g.height : listHeight + max(0, pull)) : collapsed.height
            let radius = open ? (full ? Theme.radiusDisplay : Theme.radiusSheetTop) : collapsed.height / 2
            ZStack(alignment: .top) {
                // The page behind darkens one level while it is open; a tap there closes it.
                Color.black.opacity(open ? 0.08 : 0)
                    .contentShape(Rectangle())
                    .onTapGesture { close() }
                    .allowsHitTesting(open && !full)
                RoundedRectangle(cornerRadius: radius, style: .continuous)
                    .fill(full ? Theme.sheet : Theme.panel)
                    .overlay {
                        RoundedRectangle(cornerRadius: radius, style: .continuous)
                            .strokeBorder(Theme.panelRim, lineWidth: full ? 0 : 1)
                    }
                    .frame(width: width, height: height)
                    .offset(y: open ? top : safeTop + 48)
                    .opacity(shown ? 1 : 0)
                content(g: g, safeTop: safeTop)
                    .frame(width: g.width - 2 * Theme.marginSheet)
                    .offset(y: top)
                    .opacity(open ? 1 : 0)
                    .allowsHitTesting(open)
            }
            .frame(width: g.width, height: g.height, alignment: .top)
        }
    }

    func close() {
        withAnimation(Motion.panelMorph.close.animation) {
            shown = false
        } completion: {
            mode = .closed
        }
    }

    @ViewBuilder private func content(g: CGSize, safeTop: CGFloat) -> some View {
        switch mode {
        case .details(let id):
            if let helper = transcript.items.first(where: { $0.id == id }) {
                HelperDetails(helper: helper, steps: transcript.items.filter { $0.parent == id },
                              onBack: { back() }, onClose: { back() }, onGroup: onGroup)
                    .padding(.top, safeTop)
                    .frame(height: g.height, alignment: .top)
                    .transition(.opacity)
            }
        case .background:
            backgroundTasks(safeTop: safeTop)
                .frame(height: g.height, alignment: .top)
                .transition(.opacity)
        default:
            list
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { listHeight = $0 }
                .gesture(pullGesture)
                .transition(.opacity)
        }
    }

    private func back() {
        withAnimation(Motion.panelMorph.close.animation) { mode = .list }
    }

    private var pullGesture: some Gesture {
        DragGesture(minimumDistance: 8)
            .onChanged { v in pull = v.translation.height > 0 ? v.translation.height * 0.6 : v.translation.height }
            .onEnded { v in
                if v.translation.height < -40 {
                    pull = 0
                    close()
                } else if pull > 120 {
                    pulledFromList = true
                    withAnimation(Motion.panelMorph.open.animation) { pull = 0; mode = .background }
                } else {
                    withAnimation(Motion.panel.animation) { pull = 0 }
                }
            }
    }

    // MARK: List

    private var list: some View {
        VStack(spacing: 0) {
            VStack(spacing: 2) {
                Text(title)
                    .typeStyle(Typography.bodyStrong)
                    .foregroundStyle(Theme.textPrimary)
                    .lineLimit(1)
                Button { close() } label: {
                    HStack(spacing: 7.7) {
                        Text("\(transcript.runningCount) running")
                        Image(systemName: "chevron.up").font(.system(size: 9, weight: .semibold))
                    }
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.textSecondary)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("panelRunning")
                hostLine
            }
            .padding(.horizontal, 56)
            .padding(.top, 10)
            if pull > 60 {
                Text("Release for Background tasks")
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.textTertiary)
                    .padding(.top, Theme.space8)
                    .transition(.opacity)
            }
            jobs
                .padding(.top, 10)
            Capsule().fill(Theme.textTertiary)
                .frame(width: Theme.sizeGrabberPage.width, height: Theme.sizeGrabberPage.height)
                .padding(.top, Theme.space8)
                .padding(.bottom, 7)
        }
        .padding(.horizontal, Theme.marginScreen - Theme.marginSheet)
        // A container: its rows and buttons keep their own identifiers.
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("runningPanel")
    }

    /// Helpers by batch, then background jobs.
    private var jobs: some View {
        // Each batch keeps its own card, as in the transcript.
        let rows = transcript.rows.filter {
            switch $0 {
            case .helpers, .background: true
            default: false
            }
        }
        return VStack(alignment: .leading, spacing: Theme.space8) {
            ForEach(rows) { row in panelRow(row) }
            if rows.isEmpty {
                Text("Nothing running in the background")
                    .typeStyle(Typography.callout)
                    .foregroundStyle(Theme.textSecondary)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, Theme.space16)
            }
        }
        .animation(Motion.list.animation, value: rows.map(\.id))
    }

    @ViewBuilder private func panelRow(_ row: NativeRow) -> some View {
        if case .helpers(_, let batch) = row {
            VStack(alignment: .leading, spacing: 0) {
                HelpersCard(batch: batch, inPanel: true)
                ForEach(batch) { h in
                    PanelTaskRow(title: h.helperTitle, running: h.isRunning, failed: h.isFailed) {
                        withAnimation(Motion.panelMorph.open.animation) { mode = .details(h.id) }
                    }
                    .padding(.top, 14)
                    .accessibilityIdentifier("panelHelper-\(h.id)")
                }
            }
        } else if case .background(let b) = row {
            PanelTaskRow(title: b.title ?? b.commandText ?? "Background job", running: b.isRunning, failed: b.isFailed) {
                onTool(b)
            }
        }
    }

    // MARK: Background tasks (pulled open)

    private func backgroundTasks(safeTop: CGFloat) -> some View {
        VStack(spacing: 0) {
            ZStack {
                Text("Background tasks")
                    .typeStyle(Typography.headline)
                    .foregroundStyle(Theme.textOnSheetTitle)
                HStack {
                    SheetCircleButton(systemName: "xmark", label: "Close") {
                        if pulledFromList {
                            pulledFromList = false
                            withAnimation(Motion.panelMorph.close.animation) { mode = .list }
                        } else {
                            close()
                        }
                    }
                    Spacer()
                }
            }
            .padding(.top, safeTop + 15)
            ScrollView {
                jobs.padding(.top, Theme.space20)
            }
            .scrollIndicators(.hidden)
        }
        .padding(.horizontal, Theme.marginScreen - Theme.marginSheet)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("backgroundTasks")
    }
}

/// A panel row: "◌ Build New channel sheet · Running ›", a 35 pt `cardInbound` capsule.
struct PanelTaskRow: View {
    let title: String
    let running: Bool
    var failed = false
    let tap: () -> Void

    var body: some View {
        Button(action: tap) {
            HStack(spacing: 0) {
                Group {
                    if running {
                        ProgressView().controlSize(.mini).tint(Theme.iconSecondary)
                    } else {
                        Image(systemName: failed ? "exclamationmark.triangle" : "checkmark")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(failed ? Theme.danger : Theme.iconSecondary)
                    }
                }
                .frame(width: 16)
                .padding(.leading, 9)
                Text("\(title) · \(running ? "Running" : failed ? "Failed" : "Done")")
                    .typeStyle(Typography.bodyLarge)
                    .foregroundStyle(Theme.textPrimary)
                    .lineLimit(1)
                    .padding(.leading, 5)
                Spacer(minLength: 8)
                Image(systemName: "chevron.right")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(Theme.iconTertiary)
                    .padding(.trailing, 14)
            }
            .frame(height: 35)
            .background(Theme.cardInbound, in: Capsule())
            .contentShape(Capsule())
        }
        .buttonStyle(RowDim())
    }
}

// MARK: - H. Helper Details

/// ‹ Details ×, the status card, Now (the in-progress line shimmers),
/// Steps N with the summary, and the Prompt clamped to 8 lines (§3.9).
struct HelperDetails: View {
    let helper: NativeItem
    let steps: [NativeItem]
    let onBack: () -> Void
    let onClose: () -> Void
    let onGroup: ([NativeItem]) -> Void

    var body: some View {
        VStack(spacing: 0) {
            ZStack {
                Text("Details").typeStyle(Typography.headline).foregroundStyle(Theme.textOnSheetTitle)
                HStack {
                    SheetCircleButton(systemName: "chevron.left", label: "Back", action: onBack)
                    Spacer()
                    SheetCircleButton(systemName: "xmark", label: "Close", action: onClose)
                }
            }
            .padding(.horizontal, Theme.marginInSheet - Theme.marginSheet)
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    status
                    label("Now")
                    card { now }
                    label("Steps", count: helper.steps ?? steps.count)
                    card { summaryRow }
                    if let p = helper.prompt, !p.isEmpty {
                        label("Prompt")
                        card { Clamped(lines: 8) { SessionMarkdown(source: p) } }
                    }
                }
                .padding(.horizontal, Theme.marginInSheet - Theme.marginSheet)
                .padding(.top, Theme.space20)
                .padding(.bottom, 60)
            }
            .scrollIndicators(.hidden)
            Capsule().fill(Theme.textTertiary)
                .frame(width: Theme.sizeGrabberPage.width, height: Theme.sizeGrabberPage.height)
                .padding(.bottom, 10)
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("helperDetails")
    }

    private var status: some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Group {
                if helper.isRunning { ProgressView().controlSize(.mini).tint(Theme.iconSecondary) }
                else { Image(systemName: helper.isFailed ? "exclamationmark.triangle" : "checkmark").font(.system(size: 11, weight: .semibold)) }
            }
            .frame(width: 13)
            .foregroundStyle(Theme.iconSecondary)
            VStack(alignment: .leading, spacing: 4) {
                Text(helper.helperTitle)
                    .typeStyle(Typography.bodyStrong)
                    .foregroundStyle(Theme.textPrimary)
                TimelineView(.periodic(from: .now, by: 30)) { ctx in
                    Text(statusLine(now: ctx.date))
                        .typeStyle(Typography.footnote)
                        .foregroundStyle(Theme.textSecondary)
                }
            }
        }
        .padding(.horizontal, 21)
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.sheetCard, in: RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous))
    }

    private func statusLine(now: Date) -> String {
        let word = helper.isRunning ? "Running" : helper.isFailed ? "Failed" : "Done"
        guard let s = NativeFormat.date(helper.started) else { return word }
        let e = NativeFormat.date(helper.ended) ?? now
        return "\(word) · \(NativeFormat.minutes(e.timeIntervalSince(s)))"
    }

    private func label(_ text: String, count: Int? = nil) -> some View {
        HStack(spacing: 6) {
            Text(text).foregroundStyle(Theme.textSecondary)
            if let count { Text("\(count)").foregroundStyle(Theme.textTertiary) }
        }
        .typeStyle(Typography.callout)
        .padding(.leading, 21)
        .padding(.top, 30)
        .padding(.bottom, 12)
    }

    private func card<C: View>(@ViewBuilder _ content: () -> C) -> some View {
        content()
            .padding(.horizontal, 21)
            .padding(.vertical, 12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Theme.sheetCard, in: RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous))
    }

    /// The last three activity lines, newest first and brightest.
    private var nowLines: [String] {
        if let n = helper.now, !n.isEmpty { return Array(n.prefix(3)) }
        return steps.reversed().prefix(3).map { "\($0.rowVerb) \($0.rowObject)" }
    }

    private var now: some View {
        VStack(alignment: .leading, spacing: 2) {
            ForEach(Array(nowLines.enumerated()), id: \.offset) { i, line in
                Text(line)
                    .typeStyle(i == 0 ? Typography.bodyLarge : Typography.toolLabel)
                    .foregroundStyle(i == 2 ? Theme.textTertiary : Theme.textSecondary)
                    .lineLimit(1)
                    .contentTransition(.opacity)
                    .modifier(RunningShimmer(on: i == 0 && helper.isRunning && line.hasPrefix("Running")))
                    .frame(minHeight: 22, alignment: .leading)
            }
            if nowLines.isEmpty {
                Text("Nothing yet").typeStyle(Typography.toolLabel).foregroundStyle(Theme.textTertiary)
            }
        }
        .animation(Motion.fade, value: nowLines)
    }

    private var summaryRow: some View {
        Button { onGroup(steps) } label: {
            HStack(alignment: .firstTextBaseline, spacing: 0) {
                Image(systemName: "list.bullet")
                    .font(.system(size: 15))
                    .foregroundStyle(Theme.iconSecondary)
                    .frame(width: 22, alignment: .leading)
                SummaryText(summary: helper.summary ?? .of(steps))
                    .padding(.leading, 8)
                Image(systemName: "chevron.right")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(Theme.iconSecondary)
                    .padding(.leading, 8)
                Spacer(minLength: 0)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(RowDim())
        .disabled(steps.isEmpty)
    }
}

// MARK: - I. Tool sheet

/// The tool's name, ×, and Command (shell, highlighted) and Output blocks
/// with copy buttons, at medium and large detents (session-native.md §3.10).
struct ToolSheet: View {
    let item: NativeItem
    var showsClose = true
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                if item.toolKind == "shell" || item.type == "background" || item.type == "permission", let c = item.commandText {
                    section("Command", text: c, highlight: true)
                }
                ForEach(Array((item.files ?? []).enumerated()), id: \.offset) { _, f in
                    if let patch = f.patch, !patch.isEmpty {
                        changes(f, patch: patch)
                    }
                }
                if item.type != "permission" {
                    section("Output", text: outputText, highlight: false)
                        .padding(.top, item.toolKind == "shell" ? 16 : 0)
                }
            }
            .padding(.horizontal, Theme.marginInSheet)
            .padding(.bottom, Theme.space24)
        }
        .scrollIndicators(.hidden)
        .safeAreaInset(edge: .top, spacing: 0) {
            ZStack {
                Text(item.type == "background" ? "Background job" : item.type == "permission" ? "Approval" : item.sheetTitle)
                    .typeStyle(Typography.headline)
                    .foregroundStyle(Theme.textOnSheetTitle)
                if showsClose {
                    HStack {
                        Spacer()
                        SheetCircleButton(systemName: "xmark", label: "Close") { dismiss() }
                    }
                }
            }
            .padding(.horizontal, Theme.marginInSheet)
            .padding(.top, Theme.space20)
            .padding(.bottom, Theme.space4)
        }
        .background(Theme.sheet)
        // A container: its rows and buttons keep their own identifiers.
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("toolSheet")
    }

    private var outputText: String {
        let t = item.output?.text ?? item.output_tail ?? ""
        if t.isEmpty { return item.isRunning ? "Running…" : "No output." }
        return item.output?.truncated == true ? t + "\n…" : t
    }

    /// "notes.txt  +1 −1", then its diff.
    private func changes(_ f: NativeItem.FileChange, patch: String) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6) {
                Text(f.path ?? "Changes").typeStyle(Typography.callout).foregroundStyle(Theme.textSecondary)
                    .lineLimit(1).truncationMode(.middle)
                if let a = f.additions, a > 0 { Text("+\(a)").typeStyle(Typography.callout).foregroundStyle(Theme.diffAdd) }
                if let d = f.deletions, d > 0 { Text("−\(d)").typeStyle(Typography.callout).foregroundStyle(Theme.danger) }
                Spacer()
                CopyButton(text: patch)
            }
            .padding(.horizontal, Theme.space16)
            .padding(.top, Theme.space20)
            .padding(.bottom, Theme.space8)
            DiffBlock(patch: patch)
        }
        .accessibilityIdentifier("toolChanges")
    }

    private func section(_ title: String, text: String, highlight: Bool) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text(title).typeStyle(Typography.callout).foregroundStyle(Theme.textSecondary)
                Spacer()
                CopyButton(text: text)
            }
            .padding(.horizontal, Theme.space16)
            .padding(.top, Theme.space20)
            .padding(.bottom, Theme.space8)
            CodeBlock(text: text, highlightShell: highlight)
        }
    }
}

/// "Ran N commands" opened: its member rows, each opening the tool sheet (§9).
struct CommandListSheet: View {
    let members: [NativeItem]
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(members) { m in
                        NavigationLink {
                            ToolSheet(item: m, showsClose: false)
                                .toolbar(.visible, for: .navigationBar)
                                .navigationBarTitleDisplayMode(.inline)
                        } label: {
                            if m.isFailed { FailedRowLabel(item: m) } else { ToolRowLabel(item: m) }
                        }
                        .buttonStyle(RowDim())
                    }
                }
                .padding(.horizontal, Theme.marginInSheet)
                .padding(.top, Theme.space12)
            }
            .safeAreaInset(edge: .top, spacing: 0) {
                ZStack {
                    Text(members.count == 1 ? "1 command" : "\(members.count) commands")
                        .typeStyle(Typography.headline)
                        .foregroundStyle(Theme.textOnSheetTitle)
                        .lineLimit(1)
                        .padding(.horizontal, 64)
                    HStack {
                        Spacer()
                        SheetCircleButton(systemName: "xmark", label: "Close") { dismiss() }
                    }
                }
                .padding(.horizontal, Theme.marginInSheet)
                .padding(.top, Theme.space20)
            }
            .background(Theme.sheet)
            .toolbar(.hidden, for: .navigationBar)
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("commandList")
    }
}

/// A tool row's look without its button (inside a NavigationLink).
private struct ToolRowLabel: View {
    let item: NativeItem
    var body: some View {
        ToolRow(item: item) {}.allowsHitTesting(false)
    }
}

private struct FailedRowLabel: View {
    let item: NativeItem
    var body: some View {
        FailedRow(item: item) {}.allowsHitTesting(false)
    }
}

// MARK: - L. Session (host) Details

/// The machine a session runs on: its icon, name, "● On", the segmented
/// control (Work here · N | Switchboard's access) and its working
/// sessions (session-native.md §3.13). Presented with no animated width.
struct HostDetailsSheet: View {
    let api: API
    let host: String
    let online: Bool
    @Environment(\.dismiss) private var dismiss
    @State private var tab = 0
    @State private var sessions: [AgentSession] = []
    @State private var spin = 0.0

    private var working: [AgentSession] { sessions.filter { $0.agent != "main" && $0.isLive } }

    var body: some View {
        ScrollView {
            VStack(spacing: 0) {
                Image(systemName: "laptopcomputer")
                    .font(.system(size: 21))
                    .foregroundStyle(Theme.iconSecondary)
                    .padding(.top, Theme.space24)
                Text(host)
                    .typeStyle(Typography.title)
                    .foregroundStyle(Theme.textPrimary)
                    .padding(.top, Theme.space16)
                HStack(spacing: 6) {
                    Circle().fill(online ? Theme.online : Theme.textTertiary)
                        .frame(width: Theme.sizeBadge, height: Theme.sizeBadge)
                    Text(online ? "On" : "Off").typeStyle(Typography.subhead).foregroundStyle(Theme.textPrimary)
                }
                .padding(.top, Theme.space8)
                SegmentedControl(labels: ["Work here · \(working.count)", "Switchboard's access"], selection: $tab)
                    .padding(.top, Theme.space28)
                if tab == 0 {
                    VStack(alignment: .leading, spacing: Theme.space8) {
                        Text("Working")
                            .typeStyle(Typography.bodyLarge)
                            .foregroundStyle(Theme.textSystemSecondary)
                            .padding(.leading, 21)
                            .padding(.bottom, 4)
                        ForEach(working) { s in
                            HStack(spacing: 0) {
                                ProgressView().controlSize(.small).tint(Theme.accentNeedsHigh)
                                    .frame(width: 24).padding(.leading, 17)
                                Text(s.label)
                                    .typeStyle(Typography.bodyLarge)
                                    .foregroundStyle(Theme.textPrimary)
                                    .lineLimit(1)
                                    .padding(.leading, Theme.space24)
                                Spacer(minLength: 8)
                            }
                            .frame(height: 46)
                            .background(Theme.rowSession, in: Capsule())
                        }
                        if working.isEmpty {
                            Text("Nothing is working here.")
                                .typeStyle(Typography.callout)
                                .foregroundStyle(Theme.textSecondary)
                                .padding(.leading, 21)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.top, Theme.space28)
                } else {
                    Text("What Switchboard can reach on \(host) shows here once machines are set up.")
                        .typeStyle(Typography.callout)
                        .foregroundStyle(Theme.textSecondary)
                        .multilineTextAlignment(.center)
                        .padding(.top, Theme.space28)
                        .padding(.horizontal, Theme.space24)
                }
            }
            .padding(.horizontal, Theme.marginScreen)
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            ZStack {
                Text("Details").typeStyle(Typography.headline).foregroundStyle(Theme.textOnSheetTitle)
                HStack {
                    SheetCircleButton(systemName: "xmark", label: "Close") { dismiss() }
                    Spacer()
                    HStack(spacing: Theme.space16) {
                        Button {
                            withAnimation(.easeInOut(duration: 0.6)) { spin += 360 }
                            Task { await load() }
                        } label: {
                            Image(systemName: "arrow.clockwise")
                                .font(.system(size: 17))
                                .rotationEffect(.degrees(spin))
                        }
                        .accessibilityLabel("Refresh")
                        Text("Edit").typeStyle(Typography.bodyLarge)
                    }
                    .foregroundStyle(Theme.textSecondary)
                    .padding(.horizontal, Theme.space16)
                    .frame(height: Theme.sizeSheetButton)
                    .background(Theme.buttonFill, in: Capsule())
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, Theme.marginScreen)
            .padding(.top, Theme.space16)
        }
        .background(Theme.sheet)
        .presentationDetents([.large])
        .presentationBackground(Theme.sheet)
        .task { await load() }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("hostDetails")
    }

    private func load() async {
        if let s = try? await api.sessions() { sessions = s }
    }
}

/// A two-segment control: `segmentTrack` capsule, `segmentThumb` capsule
/// with a 1 px rim, labels `body` `textSecondary`; the thumb slides with
/// `motion.tab`.
struct SegmentedControl: View {
    let labels: [String]
    @Binding var selection: Int
    @Namespace private var ns

    var body: some View {
        HStack(spacing: 0) {
            ForEach(Array(labels.enumerated()), id: \.offset) { i, l in
                Button {
                    withAnimation(Motion.tab.animation) { selection = i }
                } label: {
                    Text(l)
                        .typeStyle(Typography.body)
                        .foregroundStyle(selection == i ? Theme.textPrimary : Theme.textSecondary)
                        .lineLimit(1)
                        .minimumScaleFactor(0.85)
                        .frame(maxWidth: .infinity)
                        .frame(height: 39)
                        .background {
                            if selection == i {
                                Capsule().fill(Theme.segmentThumb)
                                    .overlay(Capsule().strokeBorder(Color(hex: 0x575755), lineWidth: 1))
                                    .matchedGeometryEffect(id: "thumb", in: ns)
                            }
                        }
                        .contentShape(Capsule())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(2)
        .background(Theme.segmentTrack, in: Capsule())
    }
}
