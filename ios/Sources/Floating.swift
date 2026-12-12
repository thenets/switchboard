import SwiftUI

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

// MARK: - The floating card

enum FloatCorner: String {
    case leading, trailing
}

/// Workers floating over the main session's screen: one card with the live
/// terminal of one worker, ‹ › to flip, tap to open, ✕ to fold into a pill.
struct FloatingSessions: View {
    let api: API
    let workers: [AgentSession]

    @AppStorage("floatOpen") private var open = true
    @AppStorage("floatCorner") private var corner = FloatCorner.trailing
    @State private var picker = FloatingPicker()
    @State private var screens: [String: [String]] = [:]
    @State private var unreadable: Set<String> = []
    @State private var drag = CGSize.zero
    @State private var firstPick = ProcessInfo.processInfo.environment["SB_FLOAT"].flatMap(Int.init)

    var body: some View {
        // A view that is always there, so onAppear/onChange fire even
        // while there are no workers yet.
        ZStack {
            Color.clear.allowsHitTesting(false)
            if !workers.isEmpty {
                Group {
                    if open { card } else { pill }
                }
                .offset(drag)
                .padding(10)
                .frame(maxWidth: .infinity, maxHeight: .infinity,
                       alignment: corner == .trailing ? .topTrailing : .topLeading)
                .animation(.spring(duration: 0.3), value: corner)
                .animation(.spring(duration: 0.3), value: open)
            }
        }
        .onAppear { refresh() }
        .onChange(of: workers) { refresh() }
    }

    private var waitingCount: Int { workers.filter { $0.status == "waiting" }.count }
    private var selected: AgentSession? { workers.first { $0.id == picker.selectedID } ?? workers.first }

    private func refresh() {
        picker.update(workers.map { .init(id: $0.id, waiting: $0.status == "waiting") }, now: Date())
        if let n = firstPick, picker.count > n {
            picker.select(index: n)
            firstPick = nil
        }
    }

    /// Drag the header (or the pill) sideways to move it to the other top corner.
    private var move: some Gesture {
        DragGesture(minimumDistance: 8)
            .onChanged { drag = $0.translation }
            .onEnded { v in
                let x = v.predictedEndTranslation.width
                if x < -80 { corner = .leading } else if x > 80 { corner = .trailing }
                drag = .zero
            }
    }

    private var pill: some View {
        Button { open = true } label: {
            HStack(spacing: 4) {
                Image(systemName: "terminal.fill")
                Text("\(workers.count)").monospacedDigit()
            }
            .font(.footnote.weight(.semibold))
            .padding(.horizontal, 10).padding(.vertical, 6)
            .foregroundStyle(waitingCount > 0 ? .white : .primary)
            .background(waitingCount > 0 ? AnyShapeStyle(.orange) : AnyShapeStyle(.regularMaterial), in: Capsule())
            .shadow(color: .black.opacity(0.2), radius: 6, y: 2)
        }
        .buttonStyle(.plain)
        .simultaneousGesture(move)
        .accessibilityLabel("Show workers (\(workers.count))")
    }

    @ViewBuilder private var card: some View {
        if let w = selected {
            VStack(alignment: .leading, spacing: 0) {
                header(w)
                NavigationLink(value: Route(id: w.id, terminal: true)) {
                    screen(w)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Open \(w.title)'s terminal")
                footer(w)
            }
            .frame(width: 270)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 16))
            .overlay(RoundedRectangle(cornerRadius: 16)
                .strokeBorder(w.status == "waiting" ? Color.orange : Color.secondary.opacity(0.25),
                              lineWidth: w.status == "waiting" ? 2 : 0.5))
            .background(alignment: .bottom) { stack }
            .overlay(alignment: .topLeading) { badge }
            .shadow(color: .black.opacity(0.18), radius: 10, y: 4)
            .task(id: w.id) { await poll(every: 1.5) { await fetch(w.id) } }
        }
    }

    /// The edges of the cards behind this one.
    @ViewBuilder private var stack: some View {
        ForEach(0..<min(workers.count - 1, 2), id: \.self) { i in
            RoundedRectangle(cornerRadius: 16)
                .fill(.regularMaterial)
                .overlay(RoundedRectangle(cornerRadius: 16).strokeBorder(.secondary.opacity(0.25), lineWidth: 0.5))
                .frame(height: 20)
                .padding(.horizontal, CGFloat(i + 1) * 10)
                .offset(y: CGFloat(i + 1) * 6)
                .zIndex(-Double(i))
        }
    }

    /// How many workers need him, like the iPhone's stack badge.
    @ViewBuilder private var badge: some View {
        if waitingCount > 0 {
            Text("\(waitingCount)")
                .font(.caption2.weight(.bold)).monospacedDigit()
                .foregroundStyle(.white)
                .frame(minWidth: 20, minHeight: 20)
                .background(.orange, in: Circle())
                .offset(x: -6, y: -6)
                .accessibilityLabel("\(waitingCount) need you")
        }
    }

    private func header(_ w: AgentSession) -> some View {
        HStack(spacing: 6) {
            Circle().fill(dot(w.status)).frame(width: 7, height: 7)
            Text(w.title).font(.caption.weight(.semibold)).lineLimit(1)
            Text(w.agent).font(.caption2).foregroundStyle(.secondary).lineLimit(1)
            Spacer(minLength: 4)
            if let i = picker.index {
                Text("\(i + 1)/\(picker.count)").font(.caption2).monospacedDigit().foregroundStyle(.secondary)
            }
            Button { open = false } label: {
                Image(systemName: "xmark").font(.caption2.weight(.bold)).frame(width: 22, height: 22)
            }
            .buttonStyle(.plain)
            .foregroundStyle(.secondary)
            .accessibilityLabel("Fold the workers away")
        }
        .padding(.leading, 12).padding(.trailing, 6).padding(.vertical, 6)
        .contentShape(Rectangle())
        .gesture(move)
    }

    private func screen(_ w: AgentSession) -> some View {
        let rows = screens[w.id] ?? []
        return VStack(alignment: .leading, spacing: 1) {
            if rows.isEmpty {
                Text(unreadable.contains(w.id) ? "Can't read the screen." : "…")
                    .foregroundStyle(.secondary)
            }
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                Text(row).lineLimit(1).truncationMode(.tail)
            }
            if unreadable.contains(w.id) && !rows.isEmpty {
                Text("can't read the screen").foregroundStyle(.orange)
            }
        }
        .font(.system(size: 9, design: .monospaced))
        .opacity(unreadable.contains(w.id) ? 0.5 : 1)
        .frame(maxWidth: .infinity, minHeight: 92, maxHeight: 92, alignment: .bottomLeading)
        .clipped()
        .padding(.horizontal, 10).padding(.vertical, 6)
        .background(.black.opacity(0.06))
        .contentShape(Rectangle())
    }

    private func footer(_ w: AgentSession) -> some View {
        HStack {
            Button { picker.flip(-1, now: Date()) } label: {
                Image(systemName: "chevron.left").frame(width: 36, height: 26)
            }
            .accessibilityLabel("Previous worker")
            Spacer()
            StatusBadge(status: w.status)
            Spacer()
            Button { picker.flip(1, now: Date()) } label: {
                Image(systemName: "chevron.right").frame(width: 36, height: 26)
            }
            .accessibilityLabel("Next worker")
        }
        .buttonStyle(.plain)
        .font(.footnote.weight(.semibold))
        .disabled(picker.count < 2)
        .padding(.horizontal, 4).padding(.vertical, 4)
    }

    private func dot(_ status: String) -> Color {
        switch status {
        case "waiting": .orange
        case "busy", "running", "starting": .blue
        case "idle": .green
        default: .secondary
        }
    }

    private func fetch(_ id: String) async {
        do {
            screens[id] = TerminalText.tail(try await api.screen(session: id), count: 8)
            unreadable.remove(id)
        } catch {
            unreadable.insert(id)
        }
    }
}

// MARK: - A worker's full terminal

/// A worker's whole live screen: 9 pt monospaced, scrolling both ways.
struct TerminalView: View {
    let api: API
    let sessionID: String

    @State private var session: AgentSession?
    @State private var rows: [String] = []
    @State private var problem: String?
    @State private var ended = false
    @State private var loads = 0

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView([.horizontal, .vertical]) {
                VStack(alignment: .leading, spacing: 0) {
                    Text(rows.joined(separator: "\n"))
                        .font(.system(size: 9, design: .monospaced))
                        .textSelection(.enabled)
                        .fixedSize()
                        .padding(8)
                    Color.clear.frame(height: 1).id("bottom")
                }
            }
            .onChange(of: rows) { proxy.scrollTo("bottom", anchor: .bottomLeading) }
        }
        .background(Color(.secondarySystemBackground))
        .safeAreaInset(edge: .bottom) {
            if let problem {
                Text(problem).font(.footnote).foregroundStyle(ended ? .secondary : Color.red)
                    .frame(maxWidth: .infinity).padding(8).background(.bar)
            }
        }
        .navigationTitle(session?.title ?? sessionID)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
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
            while !Task.isCancelled && !ended {
                await load()
                try? await Task.sleep(for: .seconds(1.5))
            }
        }
    }

    private func load() async {
        do {
            rows = TerminalText.trimmed(try await api.screen(session: sessionID))
            problem = nil
        } catch {
            // Find out why: a session that ended has no screen to read.
            session = try? await api.sessions().first { $0.id == sessionID }
            if let s = session, !s.isLive {
                ended = true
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
