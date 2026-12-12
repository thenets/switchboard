import SwiftUI
import UIKit

/// Where a tap goes: a session's conversation, or its live terminal.
struct Route: Hashable {
    let id: String
    var terminal = false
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
/// into a side, and the order of the stack. Pure, for tests.
enum FloatLayout {
    /// How much of a tucked card stays on screen.
    static let strip: CGFloat = 18
    static let margin: CGFloat = 8
    /// A card released with more than this much of its width past a side
    /// tucks into it.
    static let tuckPast: CGFloat = 0.4

    /// Where a card released at `predicted` (its center at the end of the
    /// fling, unclamped) comes to rest: tucked into a side, or against the
    /// nearer side's edge.
    static func settle(predicted p: CGPoint, size: CGSize, area: CGSize) -> (center: CGPoint, side: FloatSide) {
        let half = size.width / 2
        let pastLeading = max(0, half - p.x) / size.width
        let pastTrailing = max(0, p.x + half - area.width) / size.width
        let y = clamp(p, size: size, area: area).y
        if pastLeading > tuckPast { return (CGPoint(x: tuckedX(.leading, size: size, area: area), y: y), .leading) }
        if pastTrailing > tuckPast { return (CGPoint(x: tuckedX(.trailing, size: size, area: area), y: y), .trailing) }
        // Otherwise it snaps to the nearer side, never left mid-screen.
        let x = p.x < area.width / 2 ? -CGFloat.infinity : CGFloat.infinity
        return (clamp(CGPoint(x: x, y: p.y), size: size, area: area), .none)
    }

    /// Keeps the whole card inside the area.
    static func clamp(_ p: CGPoint, size: CGSize, area: CGSize) -> CGPoint {
        func fit(_ v: CGFloat, _ len: CGFloat, _ room: CGFloat) -> CGFloat {
            let lo = len / 2 + margin, hi = room - len / 2 - margin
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
    static func center(fx: Double, fy: Double, side: FloatSide, size: CGSize, area: CGSize) -> CGPoint {
        let fx = fx.isFinite ? min(max(fx, 0), 1) : 1, fy = fy.isFinite ? min(max(fy, 0), 1) : 0
        let x = margin + size.width / 2 + CGFloat(fx) * max(0, area.width - size.width - 2 * margin)
        let y = margin + size.height / 2 + CGFloat(fy) * max(0, area.height - size.height - 2 * margin)
        let p = clamp(CGPoint(x: x, y: y), size: size, area: area)
        return side == .none ? p : CGPoint(x: tuckedX(side, size: size, area: area), y: p.y)
    }

    /// The stored fractions for a center (inverse of `center`).
    static func fractions(_ p: CGPoint, size: CGSize, area: CGSize) -> (fx: Double, fy: Double) {
        let roomX = area.width - size.width - 2 * margin, roomY = area.height - size.height - 2 * margin
        let fx = roomX > 0 ? (p.x - size.width / 2 - margin) / roomX : 1
        let fy = roomY > 0 ? (p.y - size.height / 2 - margin) / roomY : 0
        return (Double(min(max(fx, 0), 1)), Double(min(max(fy, 0), 1)))
    }

    /// The cards drawn, front first: the selected one, then those after it
    /// in turn (wrapping), at most `limit`.
    static func stack(ids: [String], selected: String?, limit: Int = 3) -> [(id: String, depth: Int)] {
        guard let sel = selected, let i = ids.firstIndex(of: sel) else { return [] }
        return (0..<min(limit, ids.count)).map { d in (ids[(i + d) % ids.count], d) }
    }
}

// MARK: - The floating cards

extension EnvironmentValues {
    /// Opens a screen: the navigation stack's path, from wherever it is.
    @Entry var openRoute: @MainActor (Route) -> Void = { _ in }
}

/// Workers floating over the main session's screen, like the iPhone's
/// "Claude needs you" stack: drag the card anywhere, flip with ‹ › (the
/// cards shuffle), tap to open the worker's terminal, push it into a side
/// to tuck it away.
struct FloatingSessions: View {
    let api: API
    let workers: [AgentSession]
    @Environment(\.openRoute) private var open

    static let cardSize = CGSize(width: 200, height: 150)

    @AppStorage("floatX") private var fx = 1.0
    @AppStorage("floatY") private var fy = 0.0
    @AppStorage("floatSide") private var side = FloatSide.none
    @State private var picker = FloatingPicker()
    @State private var screens: [String: [String]] = [:]
    @State private var unreadable: Set<String> = []
    /// The card's center while a finger moves it (else the stored spot).
    @State private var dragging: CGPoint?
    @State private var dragStart: CGPoint?
    /// The front card on its way aside during a flip: its id and direction.
    @State private var departing: (id: String, by: Int)?
    @State private var refreshLater = false
    @State private var firstPick = ProcessInfo.processInfo.environment["SB_FLOAT"].flatMap(Int.init)

    var body: some View {
        GeometryReader { geo in
            let area = geo.size
            ZStack(alignment: .topLeading) {
                Color.clear.allowsHitTesting(false)
                if !workers.isEmpty && area.width > 0 && area.height > 0 {
                    let size = Self.cardSize
                    let rest = FloatLayout.center(fx: fx, fy: fy, side: side, size: size, area: area)
                    deck(size: size)
                        .frame(width: size.width, height: size.height)
                        .overlay { if side != .none && dragging == nil { strip } }
                        .accessibilityElement(children: .contain)
                        .accessibilityIdentifier("floatCard")
                        .contentShape(Rectangle())
                        // Any touch that moves drags, wherever it starts,
                        // even on a button; only a still tap opens.
                        .highPriorityGesture(move(rest: rest, size: size, area: area))
                        .position(dragging ?? rest)
                }
            }
            .coordinateSpace(.named("floatArea"))
        }
        .onAppear {
            // SB_FLOAT_RESET=1 (UI tests): start from the default spot.
            if ProcessInfo.processInfo.environment["SB_FLOAT_RESET"] == "1" { fx = 1; fy = 0; side = .none }
            refresh()
        }
        .onChange(of: workers) { refresh() }
        .task(id: picker.selectedID) { await fetchLoop() }
    }

    private var waitingCount: Int { workers.filter { $0.status == "waiting" }.count }

    private func refresh() {
        // Mid-shuffle the order must hold still; catch up afterwards.
        if departing != nil { refreshLater = true; return }
        picker.update(workers.map { .init(id: $0.id, waiting: $0.status == "waiting") }, now: Date())
        if let n = firstPick, picker.count > n {
            picker.select(index: n)
            firstPick = nil
        }
    }

    // MARK: moving and tucking

    private func move(rest: CGPoint, size: CGSize, area: CGSize) -> some Gesture {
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
                let (center, newSide) = FloatLayout.settle(predicted: predicted, size: size, area: area)
                let f = FloatLayout.fractions(center, size: size, area: area)
                withAnimation(.spring(duration: 0.35, bounce: 0.2)) {
                    fx = f.fx
                    fy = f.fy
                    side = newSide
                    dragging = nil
                }
                dragStart = nil
            }
    }

    private func untuck() {
        withAnimation(.spring(duration: 0.35, bounce: 0.2)) {
            fx = side == .leading ? 0 : 1
            side = .none
        }
    }

    private func tuck() {
        withAnimation(.spring(duration: 0.35, bounce: 0.2)) {
            side = fx < 0.5 ? .leading : .trailing
        }
    }

    /// What shows of a tucked card: its edge, a chevron and the count.
    private var strip: some View {
        let tint: Color = waitingCount > 0 ? .orange : .accentColor
        return HStack(spacing: 0) {
            if side == .leading { Spacer(minLength: 0) }
            VStack(spacing: 4) {
                Image(systemName: side == .leading ? "chevron.right" : "chevron.left")
                    .font(.caption.weight(.bold))
                Text("\(waitingCount > 0 ? waitingCount : workers.count)")
                    .font(.caption2.weight(.bold)).monospacedDigit()
            }
            .foregroundStyle(.white)
            .frame(width: FloatLayout.strip)
            .frame(maxHeight: .infinity)
            .background(tint, in: UnevenRoundedRectangle(
                topLeadingRadius: side == .trailing ? 10 : 0, bottomLeadingRadius: side == .trailing ? 10 : 0,
                bottomTrailingRadius: side == .leading ? 10 : 0, topTrailingRadius: side == .leading ? 10 : 0))
            // A 44 pt target, though only the strip shows.
            .frame(width: 44)
            .contentShape(Rectangle())
            .offset(x: side == .leading ? (44 - FloatLayout.strip) / 2 : -(44 - FloatLayout.strip) / 2)
            .onTapGesture { untuck() }
            .accessibilityElement(children: .ignore)
            .accessibilityIdentifier("floatStrip")
            .accessibilityLabel("Show workers (\(workers.count))")
            .accessibilityAddTraits(.isButton)
            .accessibilityAction { untuck() }
            if side == .trailing { Spacer(minLength: 0) }
        }
    }

    // MARK: the stack

    private func deck(size: CGSize) -> some View {
        let order = FloatLayout.stack(ids: picker.ids, selected: picker.selectedID)
        let shown = side == .none || dragging != nil ? order : Array(order.prefix(1))
        return ZStack {
            ForEach(shown, id: \.id) { item in
                if let w = workers.first(where: { $0.id == item.id }) {
                    card(w, front: item.depth == 0)
                        .frame(width: size.width, height: size.height)
                        .scaleEffect(1 - 0.06 * CGFloat(item.depth))
                        .offset(y: 7 * CGFloat(item.depth))
                        .brightness(-0.04 * Double(item.depth))
                        .offset(x: departingOffset(item.id, size: size))
                        .rotationEffect(.degrees(departingTilt(item.id)))
                        .zIndex(-Double(item.depth))
                        .allowsHitTesting(item.depth == 0 && departing == nil)
                        .accessibilityHidden(item.depth > 0)
                        .transition(.opacity)
                }
            }
        }
    }

    private func departingOffset(_ id: String, size: CGSize) -> CGFloat {
        guard let d = departing, d.id == id else { return 0 }
        return CGFloat(d.by) * size.width * 0.6
    }

    private func departingTilt(_ id: String) -> Double {
        guard let d = departing, d.id == id else { return 0 }
        return Double(d.by) * 8
    }

    /// The front card slides aside, then the stack reorders and springs
    /// into place: the card behind comes forward, the old one drops back.
    private func flip(_ by: Int) {
        guard departing == nil, let id = picker.selectedID, picker.count > 1 else { return }
        withAnimation(.easeIn(duration: 0.16)) {
            departing = (id, by)
        } completion: {
            withAnimation(.spring(duration: 0.4, bounce: 0.25)) {
                picker.flip(by, now: Date())
                departing = nil
            }
            if refreshLater { refreshLater = false; refresh() }
        }
    }

    private func card(_ w: AgentSession, front: Bool) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            header(w, front: front)
            screen(w)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel("Open \(w.title)'s terminal")
                .accessibilityAddTraits(.isButton)
                .accessibilityAction { open(Route(id: w.id, terminal: true)) }
            footer(w)
        }
        .contentShape(RoundedRectangle(cornerRadius: 14))
        .onTapGesture { open(Route(id: w.id, terminal: true)) }
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 14))
        .overlay(RoundedRectangle(cornerRadius: 14)
            .strokeBorder(w.status == "waiting" ? Color.orange : Color.secondary.opacity(0.3),
                          lineWidth: w.status == "waiting" ? 2 : 0.5))
        .overlay { if front { arrows } }
        .overlay(alignment: .topLeading) { if front { badge } }
        .shadow(color: .black.opacity(front ? 0.2 : 0.08), radius: front ? 10 : 4, y: 3)
    }

    /// How many workers need him, like the iPhone's stack badge.
    @ViewBuilder private var badge: some View {
        if waitingCount > 0 {
            Text("\(waitingCount)")
                .font(.caption2.weight(.bold)).monospacedDigit()
                .foregroundStyle(.white)
                .frame(minWidth: 18, minHeight: 18)
                .background(.orange, in: Circle())
                .offset(x: -6, y: -6)
                .accessibilityLabel("\(waitingCount) need you")
        }
    }

    private func header(_ w: AgentSession, front: Bool) -> some View {
        HStack(spacing: 5) {
            Circle().fill(dot(w.status)).frame(width: 6, height: 6)
            Text(w.title).font(.caption2.weight(.semibold)).lineLimit(1)
                .accessibilityIdentifier(front ? "floatTitle" : "")
            Text(w.agent).font(.system(size: 9)).foregroundStyle(.secondary).lineLimit(1)
            Spacer(minLength: 2)
            Button { tuck() } label: {
                Image(systemName: "xmark").font(.system(size: 9, weight: .bold)).frame(width: 22, height: 22)
            }
            .buttonStyle(.plain)
            .foregroundStyle(.secondary)
            .accessibilityLabel("Tuck the workers away")
        }
        .padding(.leading, 9).padding(.trailing, 3).padding(.vertical, 2)
    }

    private func screen(_ w: AgentSession) -> some View {
        let rows = screens[w.id] ?? []
        let bad = unreadable.contains(w.id)
        return VStack(alignment: .leading, spacing: 0) {
            if rows.isEmpty {
                Text(bad ? "Can't read the screen." : "…").foregroundStyle(.secondary)
            }
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                Text(row).lineLimit(1).truncationMode(.tail)
            }
        }
        .font(.system(size: 8, design: .monospaced))
        .opacity(bad ? 0.5 : 1)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomLeading)
        .clipped()
        .padding(.horizontal, 8).padding(.vertical, 4)
        .background(.black.opacity(0.06))
        .contentShape(Rectangle())
    }

    /// ‹ and ›: round, see-through buttons halfway down each side, as in
    /// Claude Duet; each takes a 44 pt touch though it shows 30 pt.
    @ViewBuilder private var arrows: some View {
        if picker.count > 1 {
            HStack(spacing: 0) {
                arrow(-1, "chevron.left", "Previous worker")
                Spacer(minLength: 0)
                arrow(1, "chevron.right", "Next worker")
            }
            .padding(.horizontal, -3)
        }
    }

    private func arrow(_ by: Int, _ symbol: String, _ label: String) -> some View {
        Button { flip(by) } label: {
            Image(systemName: symbol)
                .font(.system(size: 13, weight: .bold))
                .foregroundStyle(.white)
                .frame(width: 30, height: 30)
                .background(.black.opacity(0.45), in: Circle())
                .overlay(Circle().strokeBorder(.white.opacity(0.15), lineWidth: 0.5))
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }

    private func footer(_ w: AgentSession) -> some View {
        HStack(spacing: 0) {
            Spacer(minLength: 0)
            if let i = picker.index {
                Text("\(i + 1)/\(picker.count)").font(.system(size: 9)).monospacedDigit().foregroundStyle(.secondary)
                    .padding(.trailing, 6)
            }
            StatusBadge(status: w.status).scaleEffect(0.85)
            Spacer(minLength: 0)
        }
        .frame(height: 24)
        .padding(.horizontal, 2).padding(.vertical, 2)
    }

    private func dot(_ status: String) -> Color {
        switch status {
        case "waiting": .orange
        case "busy", "running", "starting": .blue
        case "idle": .green
        default: .secondary
        }
    }

    /// The front card's screen every 1.5 s, the others' every 6 s; nothing
    /// while tucked away.
    private func fetchLoop() async {
        var tick = 0
        while !Task.isCancelled {
            if side == .none {
                let order = FloatLayout.stack(ids: picker.ids, selected: picker.selectedID)
                for item in order where item.depth == 0 || tick % 4 == 0 {
                    await fetch(item.id)
                }
            }
            tick += 1
            try? await Task.sleep(for: .seconds(1.5))
        }
    }

    private func fetch(_ id: String) async {
        do {
            screens[id] = TerminalText.tail(try await api.screen(session: id), count: 9)
            unreadable.remove(id)
        } catch {
            unreadable.insert(id)
        }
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
        .background(Color(.secondarySystemBackground))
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
        .navigationTitle(session?.title ?? sessionID)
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
