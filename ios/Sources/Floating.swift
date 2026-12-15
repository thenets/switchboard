import SwiftUI
import UIKit

/// Where a tap goes: a session's conversation, or its live terminal.
struct Route: Hashable {
    let id: String
    var terminal = false
    var request: String? = nil
}

// MARK: - Terminal text

/// Turns a captured terminal screen (tmux, 200×50, plain text) into
/// something readable on a phone.
enum TerminalText {
    /// Agents draw a side panel from about column 160; the transcript is to
    /// its left.
    static let columns = 158

    /// Every row, right-trimmed, with trailing blank rows dropped.
    static func trimmed(_ screen: String) -> [String] {
        var rows = screen.split(separator: "\n", omittingEmptySubsequences: false).map(rightTrimmed)
        while rows.last?.isEmpty == true { rows.removeLast() }
        return rows
    }

    /// The agent's output: side panel cut off, and the agent's own input box
    /// at the bottom (opencode's `┃ … ╹▀▀▀`, Claude Code's `╭ > ╰` or
    /// `── > ──`) and anything below it removed.
    static func output(_ screen: String) -> [String] {
        var rows = trimmed(screen).map { rightTrimmed(Substring($0.prefix(columns))) }
        if let edge = rows.indices.last(where: { $0 >= rows.count / 2 && isBoxEdge(rows[$0]) }) {
            var top = edge
            while top > 0 && isInsideBox(rows[top - 1]) { top -= 1 }
            rows.removeSubrange(top...)
        }
        while rows.last?.isEmpty == true { rows.removeLast() }
        return rows
    }

    /// The last `count` non-blank rows of the output, without the indent
    /// they share.
    static func tail(_ screen: String, count: Int) -> [String] {
        let rows = Array(output(screen).filter { !$0.isEmpty }.suffix(count))
        let indent = rows.map { $0.prefix(while: { $0 == " " }).count }.min() ?? 0
        return rows.map { String($0.dropFirst(indent)) }
    }

    private static func rightTrimmed(_ s: Substring) -> String {
        var s = s
        while let c = s.last, c.isWhitespace { s.removeLast() }
        return String(s)
    }

    private static func isBoxEdge(_ row: String) -> Bool {
        let t = row.drop { $0 == " " }
        guard let c = t.first else { return false }
        return c == "╹" || c == "╰" || t.allSatisfy { "─━▀▄".contains($0) }
    }

    private static func isInsideBox(_ row: String) -> Bool {
        guard let c = row.drop(while: { $0 == " " }).first else { return false }
        return "┃│╭╮>❯─━".contains(c)
    }
}

// MARK: - Which worker the card shows

/// Which worker the floating card shows, as workers come and go.
struct FloatingPicker {
    struct Worker: Equatable {
        let id: String
        let waiting: Bool
    }

    private(set) var ids: [String] = []
    private(set) var selectedID: String?
    private var waiting: Set<String> = []
    private var lastFlip = Date.distantPast
    /// A worker that starts waiting takes the card, unless he flipped by
    /// hand this recently.
    static let handsOff: TimeInterval = 10

    var index: Int? { selectedID.flatMap { ids.firstIndex(of: $0) } }
    var count: Int { ids.count }

    mutating func update(_ workers: [Worker], now: Date) {
        let newIDs = workers.map(\.id)
        if let sel = selectedID, !newIDs.contains(sel) {
            // The one shown ended: show the one that took its place.
            let old = ids.firstIndex(of: sel) ?? 0
            selectedID = newIDs.isEmpty ? nil : newIDs[min(old, newIDs.count - 1)]
        }
        if selectedID == nil { selectedID = newIDs.first }
        if let started = workers.first(where: { $0.waiting && !waiting.contains($0.id) }),
           now.timeIntervalSince(lastFlip) >= Self.handsOff {
            selectedID = started.id
        }
        ids = newIDs
        waiting = Set(workers.filter(\.waiting).map(\.id))
    }

    /// ‹ is -1, › is +1; wraps around.
    mutating func flip(_ by: Int, now: Date) {
        guard let i = index, count > 1 else { return }
        selectedID = ids[((i + by) % count + count) % count]
        lastFlip = now
    }

    mutating func select(index i: Int) {
        if ids.indices.contains(i) { selectedID = ids[i] }
    }
}

// MARK: - Where the card sits

/// Which side the card is tucked into, if any.
enum FloatSide: String {
    case none, leading, trailing
}

/// The card's geometry: where a released card settles, whether it tucks
/// into a side, where it rests under a header, and the order of the deck.
/// Pure, for tests.
enum FloatLayout {
    /// How much of a tucked card stays on screen (chat.md §3.13).
    static let strip: CGFloat = 26
    /// From the screen's sides (`marginScreen`, chat.md §3.12).
    static let margin: CGFloat = Theme.marginScreen
    /// A card released with more than this much of its width past a side
    /// tucks into it.
    static let tuckPast: CGFloat = 0.4

    /// Where a card released at `predicted` (its center at the end of the
    /// fling, unclamped) comes to rest: tucked into a side, or against the
    /// nearer side's edge.
    static func settle(predicted p: CGPoint, size: CGSize, area: CGSize, margin m: CGFloat = margin) -> (center: CGPoint, side: FloatSide) {
        let half = size.width / 2
        let pastLeading = max(0, half - p.x) / size.width
        let pastTrailing = max(0, p.x + half - area.width) / size.width
        let y = clamp(p, size: size, area: area, margin: m).y
        if pastLeading > tuckPast { return (CGPoint(x: tuckedX(.leading, size: size, area: area), y: y), .leading) }
        if pastTrailing > tuckPast { return (CGPoint(x: tuckedX(.trailing, size: size, area: area), y: y), .trailing) }
        // Otherwise it snaps to the nearer side, never left mid-screen.
        let x = p.x < area.width / 2 ? -CGFloat.infinity : CGFloat.infinity
        return (clamp(CGPoint(x: x, y: p.y), size: size, area: area, margin: m), .none)
    }

    /// Keeps the whole card inside the area.
    static func clamp(_ p: CGPoint, size: CGSize, area: CGSize, margin m: CGFloat = margin) -> CGPoint {
        func fit(_ v: CGFloat, _ len: CGFloat, _ room: CGFloat) -> CGFloat {
            let lo = len / 2 + m, hi = room - len / 2 - m
            return hi < lo ? room / 2 : min(max(v, lo), hi)
        }
        return CGPoint(x: fit(p.x, size.width, area.width), y: fit(p.y, size.height, area.height))
    }

    /// The center of a card tucked into `side`: all but a strip off screen.
    static func tuckedX(_ side: FloatSide, size: CGSize, area: CGSize) -> CGFloat {
        switch side {
        case .leading: strip - size.width / 2
        case .trailing: area.width - strip + size.width / 2
        case .none: area.width / 2
        }
    }

    /// The center for a stored position (fractions of the free room, 0…1).
    static func center(fx: Double, fy: Double, side: FloatSide, size: CGSize, area: CGSize, margin m: CGFloat = margin) -> CGPoint {
        let fx = fx.isFinite ? min(max(fx, 0), 1) : 1, fy = fy.isFinite ? min(max(fy, 0), 1) : 0
        let x = m + size.width / 2 + CGFloat(fx) * max(0, area.width - size.width - 2 * m)
        let y = m + size.height / 2 + CGFloat(fy) * max(0, area.height - size.height - 2 * m)
        let p = clamp(CGPoint(x: x, y: y), size: size, area: area, margin: m)
        return side == .none ? p : CGPoint(x: tuckedX(side, size: size, area: area), y: p.y)
    }

    /// The stored fractions for a center (inverse of `center`).
    static func fractions(_ p: CGPoint, size: CGSize, area: CGSize, margin m: CGFloat = margin) -> (fx: Double, fy: Double) {
        let roomX = area.width - size.width - 2 * m, roomY = area.height - size.height - 2 * m
        let fx = roomX > 0 ? (p.x - size.width / 2 - m) / roomX : 1
        let fy = roomY > 0 ? (p.y - size.height / 2 - m) / roomY : 0
        return (Double(min(max(fx, 0), 1)), Double(min(max(fy, 0), 1)))
    }

    /// The card's center at rest under a screen's header (chat.md §3.12,
    /// §7.5 item 5): its top at `top` (the area's y; it may be above the
    /// area) plus `dy` from a drag, against the trailing or leading edge, or
    /// tucked into `side`. Kept on screen.
    static func anchored(trailing: Bool, side: FloatSide, top: CGFloat, dy: CGFloat, size: CGSize, area: CGSize,
                         margin m: CGFloat = margin) -> CGPoint {
        let x = trailing ? area.width - m - size.width / 2 : m + size.width / 2
        let lo = min(top, m) + size.height / 2
        let hi = max(lo, area.height - m - size.height / 2)
        let dy = dy.isFinite ? dy : 0
        let y = min(max(top + dy + size.height / 2, lo), hi)
        return side == .none ? CGPoint(x: x, y: y) : CGPoint(x: tuckedX(side, size: size, area: area), y: y)
    }

    /// The cards drawn, front first: the selected one, then those after it
    /// in turn (wrapping), at most `limit`.
    static func stack(ids: [String], selected: String?, limit: Int = 3) -> [(id: String, depth: Int)] {
        guard let sel = selected, let i = ids.firstIndex(of: sel) else { return [] }
        return (0..<min(limit, ids.count)).map { d in (ids[(i + d) % ids.count], d) }
    }
}

// MARK: - What a card previews

/// One block of a card's preview (chat.md §7.5 item 7).
struct PreviewItem: Equatable, Sendable {
    /// `tool`: one line per tool call ("Ran wc -l notes.txt"); `status`: the
    /// live activity line ("Running …"), shimmering (session-native.md §10).
    enum Kind: Equatable, Sendable { case user, reply, summary, tool, status }
    let kind: Kind
    let text: String
}

/// What the card shows under its header: the session's transcript as
/// prose, or its terminal's last lines when there is none yet.
enum CardPreview: Equatable, Sendable {
    case empty
    case prose([PreviewItem])
    case terminal([String])
    case unreadable

    /// The last `limit` tasks (Luiz's text and the reply), then a waiting
    /// session's summary. Pure, for tests.
    static func items(tasks: [ChatTask], worker: AgentSession, limit: Int = 4) -> [PreviewItem] {
        var out: [PreviewItem] = []
        for t in tasks.suffix(limit) {
            if !t.text.isEmpty { out.append(PreviewItem(kind: .user, text: t.text)) }
            if let r = t.reply, !r.isEmpty { out.append(PreviewItem(kind: .reply, text: r)) }
        }
        if worker.status == "waiting", let s = PromptSummary.text(worker.prompt_text), !s.isEmpty {
            out.append(PreviewItem(kind: .summary, text: s))
        }
        return out
    }

    /// A structured session's preview (session-native.md §10): Luiz's last
    /// message, what followed it (prose, one line per tool call or helper,
    /// approvals), then the live activity line while it works. Pure, for tests.
    /// `status`: the session list's status, which may run ahead of the
    /// transcript's own state: a busy or waiting session always gets its
    /// status line, so the card is never blank while it works (§11).
    static func items(native t: NativeTranscript, status: String? = nil, limit: Int = 10) -> [PreviewItem] {
        let rows = t.rows
        let start = rows.lastIndex { if case .inbound = $0 { true } else { false } } ?? 0
        var out: [PreviewItem] = []
        for row in rows[start...] {
            switch row {
            case .inbound(let i): out.append(PreviewItem(kind: .user, text: i.text ?? ""))
            case .text(let i): out.append(PreviewItem(kind: .reply, text: i.text ?? ""))
            case .tool(let i):
                let line = "\(i.rowVerb) \(i.rowObject)"
                out.append(PreviewItem(kind: .tool, text: i.isFailed ? "Failed · " + line : line))
            case .group(_, _, let summary): out.append(PreviewItem(kind: .tool, text: summary.text))
            case .helpers(_, let batch):
                for h in batch { out.append(PreviewItem(kind: .tool, text: "Helper: \(h.helperTitle)")) }
            case .background(let i):
                out.append(PreviewItem(kind: .tool, text: "\(i.isRunning ? "Running" : "Ran") in background \(i.title ?? i.commandText ?? "")"))
            case .permission(let i): out.append(PreviewItem(kind: .tool, text: i.permissionText))
            case .error(let i): out.append(PreviewItem(kind: .tool, text: i.text ?? "Error"))
            case .thinking, .helperMessage, .notice, .turn: break
            }
        }
        out = Array(out.suffix(limit))
        let st = t.state
        if st.busy == true || st.status == "waiting" {
            let a = st.activity?.isEmpty == false ? st.activity! : st.status == "waiting" ? "Waiting for you" : "Working…"
            out.append(PreviewItem(kind: .status, text: a))
        } else if status == "busy" || status == "waiting" || out.isEmpty {
            out.append(statusLine(status))
        }
        return out
    }

    /// The plain status line: "Working…", "Waiting for you", "Idle".
    static func statusLine(_ status: String?) -> PreviewItem {
        PreviewItem(kind: .status, text: status == "waiting" ? "Waiting for you" : status == "busy" ? "Working…" : "Idle")
    }

    /// Reads a session's preview: the rendered session when it streams
    /// natively, else its tasks, else a status line. nil: it could not be
    /// read this time (the card keeps what it shows, never goes blank).
    @MainActor
    static func load(api: API, worker: AgentSession, rows: Int = 40) async -> CardPreview? {
        // SB_SAMPLE_FLOAT=1 with SB_SAMPLE_NATIVE=recorded: the working card
        // previews the recorded opencode session.
        if ChatDemo.floating && NativeSample.recorded && worker.id == "demo-f2" {
            return .prose(items(native: NativeSample.transcript()))
        }
        if ChatDemo.floating && worker.id.hasPrefix("demo-") { return ChatDemo.floatPreview(worker.id) }
        if let incident = worker.manualIncident {
            return .prose([PreviewItem(kind: .summary, text: incident.summary)])
        }
        if !worker.pendingPermissions.isEmpty {
            return .prose(worker.pendingPermissions.map { PreviewItem(kind: .summary, text: $0.text) })
        }
        if worker.isStructured {
            // Never the terminal: its TUI is no preview of the work (§10).
            guard let t = try? await api.nativeTail(session: worker.id, tail: 24) else { return nil }
            NativeCache.put(worker.id, t, full: false)
            return .prose(items(native: t, status: worker.status))
        }
        // Never the terminal either (Luiz: the card shows rendered content,
        // not a terminal emulator): its tasks, else what it is asking, else
        // a plain status line.
        var list = (try? await api.chatTasks(session: worker.id)).map { items(tasks: $0, worker: worker) } ?? []
        if list.isEmpty || worker.status == "busy" || worker.status == "waiting" {
            list.append(PreviewItem(kind: .status, text: worker.status == "waiting" ? "Waiting for you"
                                    : worker.status == "busy" ? "Working…" : "Idle"))
        }
        return .prose(list)
    }
}

// MARK: - The floating cards

extension EnvironmentValues {
    /// Opens a screen: the navigation stack's path, from wherever it is.
    @Entry var openRoute: @MainActor (Route) -> Void = { _ in }
    /// Another screen is over the chat (access page, Sessions, a session's
    /// page): the card tucks itself into the strip while it is (chat.md §5).
    /// Set by the app shell.
    @Entry var floatAutoTuck = false
    /// The namespace the session page zooms out of (`motion.zoom`): the card
    /// is its `matchedTransitionSource`, with the session's id. Set by the
    /// app shell next to `.navigationTransition(.zoom(sourceID:in:))`.
    @Entry var floatZoom: Namespace.ID? = nil
}

/// The card's words and its component-only fills (chat.md §3.12–§3.14).
enum NeedsYou {
    /// The needs-you card's × disc.
    static let closeDisc = Color(hex: 0x423B37)
    /// The chip, and the working card's × disc (glass over the preview).
    static let chip = Color(hex: 0x3A3736)
    /// The working card's ‹ › and ■ discs.
    static let disc = Color(hex: 0x464342)
    /// The needs-you card's hairline rim, lighter than its frame.
    static let rim = Color(hex: 0xB8715C)
    /// The enlarged modal's top buttons and its Close.
    static let modalButton = Color(hex: 0x1D1D1D)
    static let modalClose = Color(hex: 0x434343)

    static func title(_ w: AgentSession) -> String {
        switch w.status {
        case "waiting": w.pendingPermissions.count > 1 ? "Needs you (\(w.pendingPermissions.count))" : "Needs you"
        case _ where w.manualIncident != nil: "Needs you"
        case "busy", "running", "starting": "Working"
        case "idle", "done": "Your turn"
        default: w.status.capitalized
        }
    }

    static func action(_ w: AgentSession) -> String {
        switch w.status {
        case _ where w.manualIncident != nil: "Open terminal"
        case "waiting": "Answer"
        case "busy", "running", "starting": "Watch \(w.agent)"
        default: "Reply to \(w.agent)"
        }
    }

    static func isWaiting(_ w: AgentSession) -> Bool { w.status == "waiting" || w.manualIncident != nil }

    static func isWorking(_ w: AgentSession) -> Bool {
        !isWaiting(w) && ["busy", "running", "starting"].contains(w.status)
    }

    /// Since when it works (the server's `active_at` turns over when the
    /// status changes): the run time's start.
    static func workingSince(_ w: AgentSession) -> Date? {
        isWorking(w) ? ServerTime.parse(w.active_at) : nil
    }

    /// "Working · 4:12": the status, with a live run time while it works.
    static func statusLine(_ w: AgentSession) -> Text {
        if let since = workingSince(w) {
            return Text("\(title(w)) · \(Text(since, style: .timer).monospacedDigit())")
        }
        return Text(title(w))
    }
}

/// `accentNeedsLow` ↔ `accentNeedsHigh` on a 2.2 s sine (`motion.needsPulse`),
/// in step everywhere it is drawn, whenever it appears.
struct NeedsPulse: View {
    var body: some View {
        TimelineView(.animation(minimumInterval: 1.0 / 30)) { ctx in
            let t = ctx.date.timeIntervalSinceReferenceDate
            let p = (1 - cos(t * .pi / Motion.needsPulseHalfPeriod)) / 2
            Theme.accentNeedsLow.mix(with: Theme.accentNeedsHigh, by: p)
        }
    }
}

/// Sessions floating over the chat, like the iPhone's "needs you" stack: a
/// card at the top right, under the screen's header, showing the session.
/// Orange and pulsing when it waits on Luiz, dark while it works (with its
/// run time and ■). Drag it (it snaps to a side), shuffle with ‹ ›, tap to
/// zoom into the session's page, hold to enlarge it; × or a push past a
/// side tucks it into a strip with ‹ and a count.
struct FloatingSessions: View {
    let api: API
    let workers: [AgentSession]
    /// The card's top at rest, in screen points (152 on the main chat, 122
    /// on a channel); nil: the area's top margin.
    var anchorTop: CGFloat? = nil
    @Environment(\.openRoute) private var open
    @Environment(\.floatAutoTuck) private var autoTuck
    @Environment(\.floatZoom) private var zoom

    /// 144 × 216 pt (chat.md §3.12).
    static let cardSize = CGSize(width: 144, height: 216)
    static let edge = Theme.marginScreen
    /// How far the back card slides out from under the front one (chat.md §6.5).
    static let shuffleReach: CGFloat = 125

    /// Which edge it rests against (0 leading, 1 trailing).
    @AppStorage("floatX") private var fx = 1.0
    /// A drag's vertical offset from the header anchor.
    @AppStorage("floatDY") private var dy = 0.0
    @AppStorage("floatSide") private var side = FloatSide.none
    @State private var picker = FloatingPicker()
    @State private var previews: [String: CardPreview] = [:]
    /// The card's center while a finger moves it (else its resting spot).
    @State private var dragging: CGPoint?
    @State private var dragStart: CGPoint?
    @State private var shuffle: Shuffle?
    @State private var refreshLater = false
    @State private var firstPick = ProcessInfo.processInfo.environment["SB_FLOAT"].flatMap(Int.init)
    /// The session shown enlarged in the middle (hold the card).
    @State private var enlarged: AgentSession?
    /// A hold just enlarged it: the tap that ends it doesn't open.
    @State private var held = false
    /// The ×1.03 lift before the modal grows.
    @State private var lifted = false
    @State private var cardFrame = CGRect.zero
    @State private var stopAsk: AgentSession?

    /// A ‹ › shuffle in flight: the card coming forward, the arrow, the phase.
    struct Shuffle: Equatable {
        enum Phase { case out, comeIn }
        let incoming: String
        let by: Int
        var phase: Phase
    }

    var body: some View {
        GeometryReader { geo in
            let area = geo.size
            let top = anchorTop.map { $0 - geo.frame(in: .global).minY } ?? Self.edge
            ZStack(alignment: .topLeading) {
                Color.clear.allowsHitTesting(false)
                if !workers.isEmpty && area.width > 0 && area.height > 0 {
                    let size = Self.cardSize
                    let tucked = (side != .none || autoTuck) && dragging == nil
                    let tuckSide: FloatSide = side != .none ? side : (fx < 0.5 ? .leading : .trailing)
                    let rest = FloatLayout.anchored(trailing: fx >= 0.5, side: tucked ? tuckSide : .none, top: top,
                                                    dy: CGFloat(dy), size: size, area: area, margin: Self.edge)
                    deck(size: size, tucked: tucked, tuckSide: tuckSide)
                        .frame(width: size.width, height: size.height)
                        .scaleEffect(lifted ? 1.03 : 1)
                        .accessibilityElement(children: .contain)
                        .accessibilityIdentifier("floatCard")
                        .contentShape(Rectangle())
                        // Any touch that moves drags, wherever it starts,
                        // even on a button; only a still tap opens.
                        .highPriorityGesture(move(rest: rest, top: top, size: size, area: area))
                        // Hold it still: it lifts, then opens enlarged.
                        .simultaneousGesture(LongPressGesture(minimumDuration: 0.45).onEnded { _ in hold(tucked: tucked) })
                        .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { cardFrame = $0 }
                        .position(dragging ?? rest)
                        // It glides with push and pop, and tucks for other screens.
                        .animation(Motion.float.animation, value: top)
                        .animation(Motion.float.animation, value: autoTuck)
                }
            }
            .coordinateSpace(.named("floatArea"))
        }
        .onAppear {
            // SB_FLOAT_RESET=1 (UI tests): start from the default spot.
            if ProcessInfo.processInfo.environment["SB_FLOAT_RESET"] == "1" { fx = 1; dy = 0; side = .none }
            refresh()
        }
        .onChange(of: workers) { refresh() }
        .task(id: picker.selectedID) { await fetchLoop() }
        .fullScreenCover(item: $enlarged) { w in
            NeedsYouModal(api: api, worker: workers.first { $0.id == w.id } ?? w, preview: previews[w.id] ?? .empty,
                          from: cardFrame) {
                held = false
                quietly { enlarged = nil }
            } openSession: {
                held = false
                quietly { enlarged = nil }
                open(w.inputIncident?.route ?? Route(id: w.id))
            } stop: {
                stopAsk = w
            }
            .presentationBackground(.clear)
        }
        .confirmationDialog("Stop \(stopAsk?.label ?? "it")?", isPresented: Binding(
            get: { stopAsk != nil }, set: { if !$0 { stopAsk = nil } }), titleVisibility: .visible, presenting: stopAsk) { w in
            Button("Stop", role: .destructive) { Task { await stop(w) } }
                .accessibilityIdentifier("confirmStop")
        } message: { w in
            Text(w.channel != nil ? "Its session ends and the running task fails. The channel's queue goes on."
                 : "Its turn ends; the session stays.")
        }
    }

    private var waitingCount: Int { workers.filter(NeedsYou.isWaiting).count }

    private func worker(_ id: String) -> AgentSession? { workers.first { $0.id == id } }

    private func refresh() {
        // Mid-shuffle the order must hold still; catch up afterwards.
        if shuffle != nil { refreshLater = true; return }
        picker.update(workers.map { .init(id: $0.id, waiting: NeedsYou.isWaiting($0)) }, now: Date())
        if let n = firstPick, picker.count > n {
            picker.select(index: n)
            firstPick = nil
        }
    }

    /// Without the cover's slide: the modal brings its own animation.
    private func quietly(_ body: () -> Void) {
        var t = Transaction()
        t.disablesAnimations = true
        withTransaction(t, body)
    }

    /// The working card's ■: a channel's Stop, or a worker's interrupt
    /// (chat.md §7.5 item 1).
    private func stop(_ w: AgentSession) async {
        if ChatDemo.floating && w.id.hasPrefix("demo-") { stopAsk = nil; return }
        if let ch = w.channel, !ch.isEmpty {
            _ = try? await api.channelOp(ch, "stop")
        } else {
            try? await api.interrupt(session: w.id)
        }
        stopAsk = nil
    }

    // MARK: moving and tucking

    private func move(rest: CGPoint, top: CGFloat, size: CGSize, area: CGSize) -> some Gesture {
        DragGesture(minimumDistance: 6, coordinateSpace: .named("floatArea"))
            .onChanged { v in
                let start = dragStart ?? rest
                dragStart = start
                // No clamping while it moves: it has to be able to go past a side.
                dragging = CGPoint(x: start.x + v.translation.width, y: start.y + v.translation.height)
            }
            .onEnded { v in
                let start = dragStart ?? rest
                let predicted = CGPoint(x: start.x + v.predictedEndTranslation.width,
                                        y: start.y + v.predictedEndTranslation.height)
                let (center, newSide) = FloatLayout.settle(predicted: predicted, size: size, area: area, margin: Self.edge)
                withAnimation(Motion.float.animation) {
                    if newSide == .none { fx = center.x < area.width / 2 ? 0 : 1 }
                    dy = Double(center.y - size.height / 2 - top)
                    side = newSide
                    dragging = nil
                }
                dragStart = nil
            }
    }

    /// The card slides back out of the strip (chat.md §6.4).
    private func untuck() {
        withAnimation(Motion.float.animation) {
            fx = side == .leading ? 0 : 1
            side = .none
        }
    }

    /// The card slides into the nearer side, leaving the strip (chat.md §6.3).
    private func tuck() {
        withAnimation(Motion.float.animation) {
            side = fx < 0.5 ? .leading : .trailing
        }
    }

    /// Held still: ×1.03 in 70 ms, then the modal grows out of it (chat.md §6.7).
    private func hold(tucked: Bool) {
        guard !tucked, dragging == nil, let id = picker.selectedID, let w = worker(id) else { return }
        held = true
        UIImpactFeedbackGenerator(style: .medium).impactOccurred()
        withAnimation(Motion.press.down) { lifted = true }
        Task {
            try? await Task.sleep(for: .milliseconds(330))
            quietly {
                enlarged = w
                lifted = false
            }
        }
    }

    // MARK: the deck

    private func deck(size: CGSize, tucked: Bool, tuckSide: FloatSide) -> some View {
        var order = FloatLayout.stack(ids: picker.ids, selected: picker.selectedID)
        // A shuffle to a card beyond the third: it comes from just behind.
        if let s = shuffle, !order.contains(where: { $0.id == s.incoming }), !order.isEmpty {
            order = [order[0], (s.incoming, 1)] + order.dropFirst().map { ($0.id, $0.depth + 1) }
        }
        let shown = tucked ? Array(order.prefix(1)) : order
        let front = shown.first.flatMap { worker($0.id) }
        return ZStack {
            ForEach(shown, id: \.id) { item in
                if let w = worker(item.id) {
                    let depth = CGFloat(item.depth)
                    card(w, front: item.depth == 0, tucked: tucked)
                        .frame(width: size.width, height: size.height)
                        .scaleEffect(1 - (1 - Motion.shuffle.backScale) * depth)
                        .offset(y: Motion.shuffle.backOffsetY * depth)
                        .brightness(-0.08 * Double(item.depth))
                        .offset(x: shuffleOffset(item.id))
                        .rotationEffect(.degrees(shuffleTilt(item.id)))
                        .zIndex(-Double(item.depth))
                        .allowsHitTesting(item.depth == 0 && shuffle == nil)
                        .accessibilityHidden(item.depth > 0)
                        .transition(.opacity)
                }
            }
        }
        // The ‹ › discs and the badge stay put on top while cards move.
        .overlay {
            if let front, !tucked { frontControls(front) }
        }
        .overlay { tuckFace(tucked: tucked, side: tuckSide) }
    }

    private func shuffleOffset(_ id: String) -> CGFloat {
        guard let s = shuffle, s.incoming == id, s.phase == .out else { return 0 }
        return CGFloat(s.by) * Self.shuffleReach
    }

    private func shuffleTilt(_ id: String) -> Double {
        guard let s = shuffle, s.incoming == id, s.phase == .out else { return 0 }
        return Double(s.by) * Motion.shuffle.backTilt
    }

    /// ‹ / ›: the card behind slides out from under the front one to the
    /// arrow's side (`motion.shuffle` out), then comes to the front, scales
    /// to 1, straightens and slides back while the old one drops behind
    /// (`motion.shuffle` in) (chat.md §6.5).
    private func flip(_ by: Int) {
        guard shuffle == nil, let i = picker.index, picker.count > 1 else { return }
        let incoming = picker.ids[((i + by) % picker.count + picker.count) % picker.count]
        withAnimation(Motion.shuffle.cardOut.animation) {
            shuffle = Shuffle(incoming: incoming, by: by, phase: .out)
        } completion: {
            withAnimation(Motion.shuffle.cardIn.animation) {
                picker.flip(by, now: Date())
                shuffle?.phase = .comeIn
            } completion: {
                shuffle = nil
                if refreshLater { refreshLater = false; refresh() }
            }
        }
    }

    private func card(_ w: AgentSession, front: Bool, tucked: Bool) -> some View {
        NeedsYouCard(worker: w, preview: previews[w.id] ?? .empty, front: front,
                     onClose: { tuck() }, onStop: { stopAsk = w })
            .contentShape(RoundedRectangle(cornerRadius: Theme.radiusFloating, style: .continuous))
            .onTapGesture {
                // The finger that held it to enlarge it lifts here too.
                if held { held = false; return }
                open(w.inputIncident?.route ?? Route(id: w.id))
            }
            .accessibilityAction(named: "Enlarge") { quietly { enlarged = w } }
            // Faint: black ≈15–20 %, radius ≈8, y ≈3 (chat.md §3.12).
            .shadow(color: .black.opacity(front ? 0.18 : 0.1), radius: 8, y: 3)
            .modifier(ZoomSource(id: w.id, namespace: zoom))
    }

    /// ‹ and › (≈30 pt discs, 21 pt inside each edge, 44 pt targets) and,
    /// on a card that doesn't wait, the count of those that do.
    @ViewBuilder private func frontControls(_ front: AgentSession) -> some View {
        ZStack {
            if picker.count > 1 {
                HStack(spacing: 0) {
                    arrow(-1, "chevron.left", "Previous worker")
                    Spacer(minLength: 0)
                    arrow(1, "chevron.right", "Next worker")
                }
                .padding(.horizontal, 21 - 22)
            }
            let others = NeedsYou.isWaiting(front) ? 0 : waitingCount
            if others > 0 {
                Text("\(others)")
                    .font(Typography.caption.font.weight(.semibold)).monospacedDigit()
                    .foregroundStyle(.white)
                    .frame(width: 20, height: 20)
                    .background(Theme.accentDot, in: Circle())
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topTrailing)
                    .offset(x: 4, y: -4)
                    .opacity(shuffle == nil ? 1 : 0)
                    .animation(Motion.fade, value: shuffle == nil)
                    .accessibilityLabel("\(others) need you")
                    .accessibilityIdentifier("floatBadge")
                    .allowsHitTesting(false)
            }
        }
    }

    private func arrow(_ by: Int, _ symbol: String, _ label: String) -> some View {
        Button { flip(by) } label: {
            Image(systemName: symbol)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(.white)
                .frame(width: 30, height: 30)
                .background(NeedsYou.disc.opacity(0.92), in: Circle())
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(GrowPress())
        .accessibilityLabel(label)
    }

    /// Tucked: an opaque face fades in over the card while it slides, with ‹
    /// and the count in the 26 pt left on screen (chat.md §6.3, §3.13).
    /// Orange and pulsing when someone waits; dark when they only work.
    private func tuckFace(tucked: Bool, side: FloatSide) -> some View {
        let waiting = waitingCount
        let leading = side == .leading
        return ZStack {
            Group {
                if waiting > 0 { NeedsPulse() } else { Theme.bg }
            }
            .clipShape(RoundedRectangle(cornerRadius: Theme.radiusFloating, style: .continuous))
            .overlay {
                if waiting == 0 {
                    RoundedRectangle(cornerRadius: Theme.radiusFloating, style: .continuous)
                        .strokeBorder(Theme.chipStroke, lineWidth: 1)
                }
            }
            ZStack {
                Image(systemName: leading ? "chevron.right" : "chevron.left")
                    .font(.system(size: 17, weight: .medium))
                Text("\(waiting > 0 ? waiting : workers.count)")
                    .font(Typography.caption.font.weight(.semibold)).monospacedDigit()
                    .offset(y: 30)
            }
            .foregroundStyle(.white)
            .frame(width: FloatLayout.strip)
            .frame(maxWidth: .infinity, alignment: leading ? .trailing : .leading)
            .opacity(tucked ? 1 : 0)
            .animation(Motion.fade.delay(0.05), value: tucked)
        }
        .opacity(tucked ? 1 : 0)
        .animation(Motion.fade, value: tucked)
        .allowsHitTesting(tucked)
        .onTapGesture { untuck() }
        // A 44 pt target, though only the strip shows.
        .overlay(alignment: leading ? .trailing : .leading) {
            if tucked {
                Color.clear
                    .frame(width: 44)
                    .contentShape(Rectangle())
                    .offset(x: leading ? (44 - FloatLayout.strip) / 2 : -(44 - FloatLayout.strip) / 2)
                    .onTapGesture { untuck() }
                    .accessibilityElement(children: .ignore)
                    .accessibilityIdentifier("floatStrip")
                    .accessibilityLabel("Show workers (\(workers.count))")
                    .accessibilityAddTraits(.isButton)
                    .accessibilityAction { untuck() }
            }
        }
    }

    /// The front card's preview every 1.5 s, the others' every 6 s; nothing
    /// while tucked away.
    private func fetchLoop() async {
        var tick = 0
        while !Task.isCancelled {
            if side == .none && !autoTuck {
                let order = FloatLayout.stack(ids: picker.ids, selected: picker.selectedID)
                for item in order where item.depth == 0 || tick % 4 == 0 {
                    if let w = worker(item.id) {
                        if let p = await CardPreview.load(api: api, worker: w), p != previews[item.id] {
                            previews[item.id] = p
                        }
                    }
                }
            }
            tick += 1
            try? await Task.sleep(for: .seconds(1.5))
        }
    }
}

/// The card as a zoom source, when the app shell gives a namespace.
private struct ZoomSource: ViewModifier {
    let id: String
    let namespace: Namespace.ID?

    func body(content: Content) -> some View {
        if let namespace {
            content.matchedTransitionSource(id: id, in: namespace)
        } else {
            content
        }
    }
}

/// One floating card. Waiting: the orange needs-you card (chat.md §3.12),
/// pulsing, with × "Needs you" / "Answer" over the preview and a chip with
/// the title. Otherwise the dark working card (§3.12a): the preview from
/// the top, ×, and a two-line chip "<> title / Working · 4:12" with ■.
/// `large` is the enlarged one in the modal (×1.79, §3.14).
struct NeedsYouCard: View {
    let worker: AgentSession
    var preview: CardPreview = .empty
    var large = false
    var front = true
    var onClose: (() -> Void)?
    var onStop: (() -> Void)?

    /// The modal's card over the small one: 258 / 144.
    static let largeScale: CGFloat = 258.0 / 144
    private var scale: CGFloat { large ? Self.largeScale : 1 }
    private var waiting: Bool { NeedsYou.isWaiting(worker) }
    private var radius: CGFloat { large ? 32 : Theme.radiusFloating }

    var body: some View {
        Group {
            if waiting { needsCard } else { workingCard }
        }
        .accessibilityElement(children: .contain)
    }

    // MARK: needs you

    private var needsCard: some View {
        VStack(alignment: .leading, spacing: 0) {
            needsHeader
            previewView(top: 4, bottom: large ? 10 : 32)
                .background(Theme.bg)
                .clipShape(UnevenRoundedRectangle(bottomLeadingRadius: radius - 2, bottomTrailingRadius: radius - 2,
                                                  style: .continuous))
                .overlay(alignment: .bottom) { if !large { chip } }
                .padding([.horizontal, .bottom], 2 * (large ? 1.5 : 1))
        }
        .background { NeedsPulse() }
        .clipShape(RoundedRectangle(cornerRadius: radius, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: radius, style: .continuous).strokeBorder(NeedsYou.rim, lineWidth: 1.0 / 3))
    }

    @ViewBuilder private var needsHeader: some View {
        if large {
            Text(NeedsYou.title(worker))
                .typeStyle(Typography.title)
                .foregroundStyle(Theme.textOnSheetTitle)
                .padding(.leading, 25.7)
                .frame(maxWidth: .infinity, minHeight: 71, maxHeight: 71, alignment: .leading)
        } else {
            ZStack(alignment: .topLeading) {
                closeButton(fill: NeedsYou.closeDisc)
                Text(NeedsYou.title(worker))
                    .font(Typography.caption2.font.weight(.semibold))
                    .foregroundStyle(Theme.textOnSheetTitle)
                    .lineLimit(1)
                    .frame(height: 20.5)
                    .offset(x: 38.7, y: 9.75)
                // Baseline 45 pt from the card's top.
                Text(NeedsYou.action(worker))
                    .font(Typography.caption2.font.weight(.medium))
                    .foregroundStyle(Theme.textOnSheetTitle)
                    .lineLimit(1)
                    .offset(x: 10, y: 34.5)
            }
            .frame(maxWidth: .infinity, minHeight: 58, maxHeight: 58, alignment: .topLeading)
        }
    }

    /// "<> DedNets-mono…": 123 × 22, 8 from the preview's sides, 7.7 from the bottom.
    private var chip: some View {
        HStack(spacing: 7) {
            Image(systemName: "chevron.left.forwardslash.chevron.right")
                .font(.system(size: 8, weight: .bold))
            Text(worker.label)
                .font(Typography.caption2.font.weight(.semibold))
                .lineLimit(1).truncationMode(.tail)
                .accessibilityIdentifier(front ? "floatTitle" : "")
            Spacer(minLength: 0)
        }
        .foregroundStyle(.white)
        .padding(.leading, 6.3).padding(.trailing, Theme.space8)
        .frame(height: 22)
        .background(NeedsYou.chip, in: Capsule())
        .padding(.horizontal, Theme.space8).padding(.bottom, 5.7)
    }

    // MARK: working

    private var markState: MarkState {
        #if DEBUG
        if let hook = MarkState.hook { return hook }
        #endif
        return MarkState(sessionStatus: worker.status)
    }

    private var workingCard: some View {
        ZStack(alignment: .topLeading) {
            Theme.bg
            if large {
                VStack(alignment: .leading, spacing: 0) {
                    NeedsYou.statusLine(worker)
                        .typeStyle(Typography.title)
                        .foregroundStyle(Theme.textOnSheetTitle)
                        .padding(.leading, 25.7)
                        .frame(height: 71)
                    previewView(top: 0, bottom: 10)
                }
            } else {
                previewView(top: 6, bottom: 52)
                closeButton(fill: NeedsYou.chip)
            }
        }
        .clipShape(RoundedRectangle(cornerRadius: radius, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: radius, style: .continuous).strokeBorder(Theme.chipStroke, lineWidth: 1.0 / 3))
        .overlay(alignment: .bottom) { if !large { workingChip } }
    }

    /// "<> title" over "Working · 4:12", ≈128 × 36, 8 from the sides and
    /// bottom, with the ■ stop disc while it works (chat.md §7.5 item 1).
    private var workingChip: some View {
        HStack(spacing: 0) {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 4) {
                    // The mark in the session's state: working while it runs.
                    VoicePromptMark(state: markState, animated: front)
                        .frame(width: 13, height: 13)
                    Text(worker.label)
                        .font(Typography.caption2.font.weight(.semibold))
                        .lineLimit(1).truncationMode(.tail)
                        .accessibilityIdentifier(front ? "floatTitle" : "")
                }
                .foregroundStyle(.white)
                NeedsYou.statusLine(worker)
                    .font(Typography.caption2.font)
                    .foregroundStyle(Theme.textSecondary)
                    .lineLimit(1)
                    .accessibilityIdentifier(front ? "floatStatus" : "")
            }
            Spacer(minLength: 2)
            if NeedsYou.isWorking(worker), let onStop {
                Button(action: onStop) {
                    Image(systemName: "stop.fill")
                        .font(.system(size: 8, weight: .bold))
                        .foregroundStyle(.white)
                        .frame(width: 22, height: 22)
                        .background(NeedsYou.disc, in: Circle())
                        .frame(width: 36, height: 36)
                        .contentShape(Rectangle())
                }
                .buttonStyle(GrowPress())
                .padding(.trailing, -7)
                .accessibilityLabel("Stop \(worker.label)")
                .accessibilityIdentifier(front ? "floatStop" : "")
            }
        }
        .padding(.leading, 10).padding(.trailing, Theme.space8)
        .frame(height: 36)
        .background(NeedsYou.chip, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
        .padding([.horizontal, .bottom], Theme.space8)
    }

    // MARK: shared

    /// The × disc: 20.5 pt, centred 20 pt in from the top-left, a 44 pt target.
    @ViewBuilder private func closeButton(fill: Color) -> some View {
        if let onClose, !large {
            Button(action: onClose) {
                Image(systemName: "xmark")
                    .font(.system(size: 8, weight: .bold))
                    .foregroundStyle(.white)
                    .frame(width: 20.5, height: 20.5)
                    .background(fill, in: Circle())
                    .padding(11.75)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .padding(-2)
            .accessibilityLabel("Tuck the workers away")
        }
    }

    /// The session, bottom-anchored: its last lines show, the top is cut off.
    private func previewView(top: CGFloat, bottom: CGFloat) -> some View {
        Group {
            switch preview {
            case .prose(let items):
                // Its full height, bottom-aligned in the card: the latest
                // lines show, the top is cut off (§11).
                PreviewProse(items: items, scale: scale)
                    .fixedSize(horizontal: false, vertical: true)
            case .terminal(let rows):
                VStack(alignment: .leading, spacing: 2 * scale) {
                    ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                        Text(row).lineLimit(1).truncationMode(.tail)
                    }
                }
                .font(.system(size: 5.5 * scale, design: .monospaced))
                .foregroundStyle(Theme.textPrimary.opacity(0.95))
            case .unreadable:
                Text("Can't read the screen.").font(Typography.micro.font).foregroundStyle(Theme.textSecondary)
            case .empty:
                // Not read yet: its status line, never a blank card.
                PreviewProse(items: [CardPreview.statusLine(worker.status)], scale: scale)
            }
        }
        .padding(.horizontal, 4 * scale)
        .padding(.bottom, bottom)
        .frame(maxWidth: .infinity, minHeight: 0, maxHeight: .infinity, alignment: .bottomLeading)
        .clipped()
        .padding(.top, top)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Open \(worker.label)")
        .accessibilityAddTraits(.isButton)
    }
}

/// The session's chat at `micro` (≈0.36× the page): Luiz's messages in small
/// bubbles on the right, replies as prose (chat.md §3.12).
struct PreviewProse: View {
    let items: [PreviewItem]
    var scale: CGFloat = 1

    private var style: TypeStyle {
        TypeStyle(size: Typography.micro.size * scale, weight: .regular, lineHeight: (Typography.micro.lineHeight ?? 8.5) * scale)
    }
    private var mono: TypeStyle {
        TypeStyle(size: Typography.micro.size * 0.875 * scale, weight: .regular, lineHeight: nil, monospaced: true)
    }
    /// The page's 12 pt paragraph gap at this size.
    private var gap: CGFloat { 6 * scale }

    var body: some View {
        VStack(alignment: .leading, spacing: gap) {
            ForEach(Array(items.enumerated()), id: \.offset) { _, item in
                switch item.kind {
                case .user:
                    HStack(spacing: 0) {
                        Spacer(minLength: 12 * scale)
                        Text(item.text)
                            .padding(.horizontal, Theme.cardPadH * 0.36 * scale)
                            .padding(.vertical, Theme.cardPadV * 0.36 * scale)
                            .background(Theme.bubbleUserMain, in: RoundedRectangle(cornerRadius: Theme.radiusCard * 0.36 * scale,
                                                                                   style: .continuous))
                    }
                    .fixedSize(horizontal: false, vertical: true)
                case .tool:
                    Text(item.text)
                        .lineLimit(1).truncationMode(.tail)
                        .foregroundStyle(Theme.textSecondary)
                case .status:
                    Text(item.text)
                        .lineLimit(1).truncationMode(.tail)
                        .foregroundStyle(Theme.textSecondary)
                        .modifier(Shimmer())
                        .accessibilityIdentifier("floatActivity")
                case .reply, .summary:
                    VStack(alignment: .leading, spacing: gap) {
                        ForEach(Array(ReplyCard.blocks(item.text).enumerated()), id: \.offset) { _, b in
                            block(b)
                        }
                    }
                    .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .typeStyle(style)
        .foregroundStyle(Theme.textPrimary)
    }

    @ViewBuilder private func block(_ b: ReplyCard.Block) -> some View {
        switch b {
        case .table(let rows):
            Text(rows.map { $0.joined(separator: "  ") }.joined(separator: "\n")).font(mono.font)
        case .numbered(let s), .para(let s): ReplyCard.prose(s, style: style, mono: mono, iconScale: 0.4 * scale)
        case .heading(let s): ReplyCard.prose(s, style: style, mono: mono, iconScale: 0.4 * scale).fontWeight(.semibold)
        case .bullet(let s):
            HStack(alignment: .firstTextBaseline, spacing: 3 * scale) {
                Text("•")
                ReplyCard.prose(s, style: style, mono: mono, iconScale: 0.4 * scale)
            }
        case .code(let s):
            Text(s).font(mono.font)
                .padding(3 * scale)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Theme.cardGrouped, in: RoundedRectangle(cornerRadius: Theme.radiusSmall, style: .continuous))
        }
    }
}

/// The card enlarged in the middle, over a blurred screen (chat.md §3.14):
/// × and … at the top, the card (258 × 387, top 220) grown out of the small
/// card's own frame, the title and "Answer" (or "Working · 4:12") under it,
/// and Close (and Stop while it works).
struct NeedsYouModal: View {
    let api: API
    let worker: AgentSession
    @State var preview: CardPreview
    /// The small card's frame on screen: the card grows out of it.
    var from: CGRect = .zero
    let close: () -> Void
    let openSession: () -> Void
    var stop: (() -> Void)?

    @State private var shown = false
    static let size = CGSize(width: 258, height: 387)
    static let top: CGFloat = 220

    var body: some View {
        GeometryReader { geo in
            let final = CGRect(x: (geo.size.width - Self.size.width) / 2, y: Self.top,
                               width: Self.size.width, height: Self.size.height)
            let start = from.width > 0 ? from : final
            ZStack(alignment: .topLeading) {
                Rectangle().fill(.ultraThinMaterial)
                    .overlay(Color.black.opacity(0.35))
                    .opacity(shown ? 1 : 0)
                    .onTapGesture { dismiss() }
                HStack {
                    round("xmark", "Close") { dismiss() }
                    Spacer()
                    Menu {
                        Button { openSession() } label: { Label("Open session", systemImage: "arrow.up.left.and.arrow.down.right") }
                        if NeedsYou.isWorking(worker), let stop {
                            Button(role: .destructive) { stop() } label: { Label("Stop", systemImage: "stop.fill") }
                        }
                    } label: { roundLabel("ellipsis") }
                        .accessibilityLabel("More")
                }
                .padding(.horizontal, 17)
                .frame(width: geo.size.width)
                .offset(y: 80 - Theme.sizeSmallButton / 2)
                .opacity(shown ? 1 : 0)
                NeedsYouCard(worker: worker, preview: preview, large: true)
                    .frame(width: Self.size.width, height: Self.size.height)
                    .shadow(color: .black.opacity(0.35), radius: 20, y: 8)
                    .scaleEffect(shown ? 1 : start.width / Self.size.width, anchor: .topLeading)
                    .offset(x: shown ? final.minX : start.minX, y: shown ? final.minY : start.minY)
                    .onTapGesture { openSession() }
                    .accessibilityIdentifier("needsYouLarge")
                VStack(spacing: 0) {
                    HStack(spacing: 5) {
                        Image(systemName: "chevron.left.forwardslash.chevron.right").font(.system(size: 10, weight: .bold))
                        Text(worker.label).font(Typography.footnoteEmphasis.font).lineLimit(1)
                    }
                    .foregroundStyle(Theme.textOnSheetTitle)
                    .frame(maxWidth: Self.size.width)
                    Group {
                        if NeedsYou.isWaiting(worker) { Text(NeedsYou.action(worker)) } else { NeedsYou.statusLine(worker) }
                    }
                    .font(Typography.caption.font)
                    .foregroundStyle(Theme.textOnSheetTitle.opacity(0.85))
                    .padding(.top, 2)
                    HStack(spacing: Theme.space8) {
                        capsule("Close", color: Theme.textOnSheetTitle) { dismiss() }
                        if NeedsYou.isWorking(worker), let stop {
                            capsule("Stop", color: Theme.destructive) { stop() }
                                .accessibilityIdentifier("modalStop")
                        }
                    }
                    .padding(.top, 28)
                }
                .frame(width: geo.size.width)
                .offset(y: final.maxY + 6)
                .opacity(shown ? 1 : 0)
            }
        }
        .ignoresSafeArea()
        .preferredColorScheme(.dark)
        .onAppear { withAnimation(Motion.panel.animation) { shown = true } }
        .task {
            while !Task.isCancelled {
                if let p = await CardPreview.load(api: api, worker: worker, rows: 46), p != preview { preview = p }
                try? await Task.sleep(for: .seconds(1.5))
            }
        }
    }

    /// The reverse of the expand: back into the card (`motion.panel`).
    private func dismiss() {
        withAnimation(Motion.panel.animation) { shown = false } completion: { close() }
    }

    private func capsule(_ title: String, color: Color, _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title).font(Typography.subhead.font.weight(.medium)).foregroundStyle(color)
                .frame(width: 76, height: Theme.sizeSmallButton)
                .background(NeedsYou.modalClose, in: Capsule())
        }
        .buttonStyle(GrowPress())
    }

    private func round(_ symbol: String, _ label: String, _ action: @escaping () -> Void) -> some View {
        Button(action: action) { roundLabel(symbol) }.buttonStyle(GrowPress()).accessibilityLabel(label)
    }

    private func roundLabel(_ symbol: String) -> some View {
        Image(systemName: symbol)
            .font(.system(size: 14, weight: .semibold))
            .foregroundStyle(Theme.textOnSheetTitle)
            .frame(width: Theme.sizeSmallButton, height: Theme.sizeSmallButton)
            .background(NeedsYou.modalButton, in: Circle())
    }
}

// MARK: - A worker's full terminal

/// Character metrics of the monospaced system font (main actor: UIFont).
@MainActor
enum Mono {
    /// Width of one cell at `size` points.
    static func advance(_ size: CGFloat) -> CGFloat {
        ("M" as NSString).size(withAttributes: [.font: UIFont.monospacedSystemFont(ofSize: size, weight: .regular)]).width
    }

    static func lineHeight(_ size: CGFloat) -> CGFloat {
        UIFont.monospacedSystemFont(ofSize: size, weight: .regular).lineHeight
    }

    /// The font size at which `cols` cells fill `width` exactly.
    static func fit(cols: Int, width: CGFloat) -> CGFloat {
        guard cols > 0 else { return 9 }
        return 9 * width / (CGFloat(cols) * advance(9)) * 0.995
    }
}

/// A worker's whole live screen. The phone asks the server to size the
/// terminal to fit it (as herdr does), and the agent re-renders for that
/// size; the font is then chosen so the columns fill the width exactly.
/// Swipe to scroll (a full-screen app gets mouse-wheel turns; a plain
/// terminal scrolls its history here), and type with the keyboard button.
struct TerminalView: View {
    let api: API
    let sessionID: String

    static let pad: CGFloat = 6

    @State private var session: AgentSession?
    @State private var rows: [String] = []
    @State private var history: [String] = []
    /// A full-screen app has the screen (alternate screen): no history here.
    @State private var alt = true
    @State private var problem: String?
    @State private var ended = false
    @State private var loads = 0
    @State private var area = CGSize.zero
    /// The size the server gave the terminal; nil while not sized (yet).
    @State private var applied: (cols: Int, rows: Int)?
    @State private var typing = false
    @State private var sender = InputSender()
    @State private var wheel: CGFloat = 0
    @State private var lastDrag: CGFloat = 0

    var body: some View {
        Group {
            if let applied, area.width > 0 {
                fitted(cols: applied.cols)
            } else {
                scrolling
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .onGeometryChange(for: CGSize.self) { $0.size } action: { area = $0 }
        .background(Theme.background)
        .background {
            KeyCatcher(active: $typing, onText: typed, onDelete: { press("BSpace") })
                .frame(width: 1, height: 1).opacity(0.01)
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            VStack(spacing: 0) {
                if let problem {
                    Text(problem).font(.footnote).foregroundStyle(ended ? .secondary : Color.red)
                        .frame(maxWidth: .infinity).padding(8)
                }
                if typing { keyBar }
            }
            .background(.bar)
        }
        .navigationTitle(session?.label ?? sessionID)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button { typing.toggle() } label: {
                    Image(systemName: typing ? "keyboard.chevron.compact.down" : "keyboard")
                }
                .accessibilityLabel(typing ? "Hide the keyboard" : "Type into the terminal")
                .disabled(ended)
            }
            ToolbarItem(placement: .topBarTrailing) {
                NavigationLink(value: Route(id: sessionID)) {
                    Label("Chat", systemImage: "bubble.left.and.bubble.right")
                }
            }
            ToolbarItem(placement: .topBarTrailing) {
                if let session { StatusBadge(status: session.status) }
            }
        }
        .task {
            var tick = 0
            while !Task.isCancelled && !ended {
                if tick % 2 == 0 { await lease() } // renew every 3 s
                await load()
                tick += 1
                try? await Task.sleep(for: .seconds(typing ? 0.6 : 1.5))
            }
        }
        .onChange(of: area) { Task { await lease() } }
        .onDisappear {
            let api = api, id = sessionID
            Task { _ = try? await api.resize(session: id, cols: 0, rows: 0) }
        }
    }

    // MARK: the screen

    /// Exactly `cols` cells across. A plain terminal scrolls through its
    /// history; a full-screen app fits exactly and a swipe turns its wheel.
    private func fitted(cols: Int) -> some View {
        let size = Mono.fit(cols: cols, width: area.width - 2 * Self.pad)
        let lineHeight = Mono.lineHeight(size)
        let lines = alt ? rows : history + rows
        return ScrollView(.vertical) {
            LazyVStack(alignment: .leading, spacing: 0) {
                // Each row exactly one line high: the same height the row
                // count was worked out with, so the screen never overflows.
                ForEach(Array(lines.enumerated()), id: \.offset) { _, row in
                    Text(row.isEmpty ? " " : row).lineLimit(1)
                        .frame(height: lineHeight, alignment: .leading)
                }
            }
            .font(.system(size: size, design: .monospaced))
            .frame(width: max(0, area.width - 2 * Self.pad), alignment: .leading)
            .clipped()
            .padding(Self.pad)
        }
        .defaultScrollAnchor(.bottom)
        .defaultScrollAnchor(.bottom, for: .sizeChanges)
        .scrollDisabled(alt)
        .scrollIndicators(alt ? .hidden : .automatic)
        .contentShape(Rectangle())
        .simultaneousGesture(alt ? swipe(lineHeight: lineHeight) : nil)
        .onTapGesture { if !typing { typing = true } }
    }

    /// No size from the server (an older one, or not yet): the 200-column
    /// screen, scrolling both ways.
    private var scrolling: some View {
        ScrollView([.horizontal, .vertical]) {
            Text(TerminalText.trimmed((history + rows).joined(separator: "\n")).joined(separator: "\n"))
                .font(.system(size: 9, design: .monospaced))
                .textSelection(.enabled)
                .fixedSize()
                .padding(8)
        }
        .defaultScrollAnchor(.bottomLeading)
    }

    /// A swipe on a full-screen app: one wheel turn per 3 lines of finger
    /// travel (down shows older, like any scroll view).
    private func swipe(lineHeight: CGFloat) -> some Gesture {
        DragGesture(minimumDistance: 4)
            .onChanged { v in
                wheel += v.translation.height - lastDrag
                lastDrag = v.translation.height
                let step = max(lineHeight * 3, 12)
                let turns = Int(wheel / step)
                if turns != 0 {
                    wheel -= CGFloat(turns) * step
                    scroll(-turns)
                }
            }
            .onEnded { _ in wheel = 0; lastDrag = 0 }
    }

    // MARK: typing

    private var keyBar: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                key("esc", "Escape")
                key("tab", "Tab")
                key("^C", "C-c")
                key("↑", "Up")
                key("↓", "Down")
                key("←", "Left")
                key("→", "Right")
                key("PgUp", "PPage")
                key("PgDn", "NPage")
                key("⏎", "Enter")
            }
            .padding(.horizontal, 8).padding(.vertical, 6)
        }
    }

    private func key(_ label: String, _ name: String) -> some View {
        Button(label) { press(name) }
            .font(.system(.callout, design: .monospaced).weight(.semibold))
            .buttonStyle(.bordered)
            .accessibilityLabel(name)
    }

    /// Text from the keyboard: a return is the Enter key.
    private func typed(_ text: String) {
        let parts = text.split(separator: "\n", omittingEmptySubsequences: false)
        for (i, part) in parts.enumerated() {
            if i > 0 { press("Enter") }
            if !part.isEmpty { send(text: String(part)) }
        }
    }

    private func press(_ name: String) { send(key: name) }

    private func send(text: String = "", key: String = "") {
        let api = api, id = sessionID
        sender.send { try? await api.input(session: id, text: text, key: key) }
        refreshSoon()
    }

    private func scroll(_ lines: Int) {
        let api = api, id = sessionID
        sender.send { try? await api.scroll(session: id, lines: lines) }
        refreshSoon()
    }

    private func refreshSoon() {
        Task {
            await sender.idle()
            await load()
        }
    }

    // MARK: size and screen

    /// Asks for the terminal at this screen's size (or renews the lease).
    /// The rows are counted at the font that fills the width with the
    /// columns the server grants, so the screen never overflows.
    private func lease() async {
        guard area.width > 0, area.height > 0, !ended else { return }
        let w = area.width - 2 * Self.pad, h = area.height - 2 * Self.pad
        func rowsFitting(_ cols: Int) -> Int {
            Int((h / Mono.lineHeight(Mono.fit(cols: cols, width: w))).rounded(.down)) - 1 // a row of slack
        }
        let want = Int(w / Mono.advance(9))
        let cols = applied?.cols ?? want
        guard var got = try? await api.resize(session: sessionID, cols: want, rows: rowsFitting(cols)), got.cols > 0 else {
            applied = nil
            return
        }
        // The server may give more columns (the agent's minimum): a smaller
        // font, so more rows fit.
        let fits = rowsFitting(got.cols)
        if fits != got.rows, let again = try? await api.resize(session: sessionID, cols: want, rows: fits), again.cols > 0 {
            got = again
        }
        if applied?.cols != got.cols || applied?.rows != got.rows { applied = got }
    }

    private func load() async {
        do {
            let dump = try await api.screenAll(session: sessionID, history: alt ? 1 : 1000)
            var screen = dump.screen.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
            if screen.last == "" { screen.removeLast() }
            rows = screen
            alt = dump.alt ?? true
            if !alt, let h = dump.history {
                var lines = h.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
                if lines.last == "" { lines.removeLast() }
                history = lines
            } else if alt {
                history = []
            }
            problem = nil
        } catch {
            // Find out why: a session that ended has no screen to read.
            session = try? await api.sessions().first { $0.id == sessionID }
            if let s = session, !s.isLive {
                ended = true
                typing = false
                problem = "Session ended."
            } else if session?.status == "starting" {
                problem = "Starting…"
            } else {
                problem = "Can't read the screen: \(error.localizedDescription)"
            }
            return
        }
        loads += 1
        if session == nil || loads % 4 == 0 { // the status badge, every 6 s
            session = try? await api.sessions().first { $0.id == sessionID }
        }
    }
}

/// Sends keystrokes one after another, in order.
@MainActor
final class InputSender {
    private var last: Task<Void, Never>?

    func send(_ op: @escaping @Sendable () async -> Void) {
        let prev = last
        last = Task { await prev?.value; await op() }
    }

    /// Waits until everything sent so far has gone.
    func idle() async { await last?.value }
}

/// An invisible view that holds the keyboard while `active`, and passes on
/// what is typed: no autocorrection, no smart quotes, nothing changed.
struct KeyCatcher: UIViewRepresentable {
    @Binding var active: Bool
    let onText: (String) -> Void
    let onDelete: () -> Void

    func makeUIView(context: Context) -> KeyCatcherView { KeyCatcherView() }

    func updateUIView(_ view: KeyCatcherView, context: Context) {
        view.onText = onText
        view.onDelete = onDelete
        view.onResign = { if active { active = false } }
        if active && !view.isFirstResponder {
            DispatchQueue.main.async { view.becomeFirstResponder() }
        } else if !active && view.isFirstResponder {
            DispatchQueue.main.async { _ = view.resignFirstResponder() }
        }
    }
}

final class KeyCatcherView: UIView, UIKeyInput {
    var onText: (String) -> Void = { _ in }
    var onDelete: () -> Void = {}
    var onResign: () -> Void = {}

    var autocorrectionType: UITextAutocorrectionType = .no
    var autocapitalizationType: UITextAutocapitalizationType = .none
    var spellCheckingType: UITextSpellCheckingType = .no
    var smartQuotesType: UITextSmartQuotesType = .no
    var smartDashesType: UITextSmartDashesType = .no
    var smartInsertDeleteType: UITextSmartInsertDeleteType = .no
    var keyboardType: UIKeyboardType = .asciiCapable
    var inlinePredictionType: UITextInlinePredictionType = .no

    override var canBecomeFirstResponder: Bool { true }
    var hasText: Bool { true }
    func insertText(_ text: String) { onText(text) }
    func deleteBackward() { onDelete() }

    override func resignFirstResponder() -> Bool {
        let done = super.resignFirstResponder()
        if done { onResign() }
        return done
    }
}
