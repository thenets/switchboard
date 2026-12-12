import SwiftUI

// OWNER: agent "sessions" (docs/duet-ui.md). The Sessions sheet, a
// session's page and its More sheet. Sizes are read from the reference
// recording (pixels ÷ 3); the colours below are the few it shows that the
// shared Theme doesn't name.

private enum SessionsLook {
    /// The cards on the Sessions sheet (a touch bluer than Theme.card).
    static let card = Color(red: 26 / 255, green: 25 / 255, blue: 28 / 255)
    /// The round × ⟳ ‹ … buttons.
    static let roundButton = Color(red: 34 / 255, green: 34 / 255, blue: 34 / 255)
    static let header = Color(red: 132 / 255, green: 131 / 255, blue: 134 / 255)
    static let rowSeparator = Color(red: 43 / 255, green: 42 / 255, blue: 45 / 255)
    /// The </> tile and its glyph.
    static let tile = Color(red: 27 / 255, green: 36 / 255, blue: 51 / 255)
    static let tileGlyph = Color(red: 94 / 255, green: 140 / 255, blue: 210 / 255)
    static let chevron = Color(red: 120 / 255, green: 119 / 255, blue: 122 / 255)
    /// The session page's input field.
    static let field = Color(red: 31 / 255, green: 31 / 255, blue: 31 / 255)
    /// The More sheet and its cards.
    static let sheet = Color(red: 21 / 255, green: 21 / 255, blue: 21 / 255)
    static let sheetCard = Color(red: 29 / 255, green: 29 / 255, blue: 29 / 255)
    static let live = Color(red: 0, green: 135 / 255, blue: 0)
}

/// SB_SAMPLE_SESSIONS=1: rows from the recording fill the sheet when the
/// server has few sessions (for screenshots).
private let sampleSessions = ProcessInfo.processInfo.environment["SB_SAMPLE_SESSIONS"] == "1"

// MARK: - Round buttons

/// The round charcoal buttons of the recording (× ⟳ ‹ …), with a faint rim.
private struct RoundIcon: View {
    let systemName: String
    var size: CGFloat = 44
    var weight: Font.Weight = .regular
    var iconSize: CGFloat = 19

    var body: some View {
        Image(systemName: systemName)
            .font(.system(size: iconSize, weight: weight))
            .foregroundStyle(Theme.text.opacity(0.85))
            .frame(width: size, height: size)
            .background(SessionsLook.roundButton, in: Circle())
            .overlay(Circle().strokeBorder(Color.white.opacity(0.07), lineWidth: 0.5))
            .contentShape(Circle())
    }
}

private struct PressDim: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.opacity(configuration.isPressed ? 0.6 : 1)
    }
}

// MARK: - The Sessions sheet

/// One row of the sheet: a real session, or a sample from the recording.
private struct SessionRowItem: Identifiable {
    let id: String
    let title: String
    let detail: String
    var unread = false
    /// Needs input, or something new since he last looked: a bold title.
    var strong = false
    var session: AgentSession?
}

struct SessionsSheet: View {
    let api: API
    let open: (AgentSession) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var sessions: [AgentSession] = []
    @State private var error: String?
    @State private var spin = 0.0
    @State private var showNew = false

    var body: some View {
        VStack(spacing: 0) {
            header
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    newSession
                        .padding(.top, 45)
                    if let error {
                        Text(error)
                            .font(.system(size: 15))
                            .foregroundStyle(Theme.secondary)
                            .padding(.horizontal, 21).padding(.top, 20)
                    }
                    section("Needs input", needsInput)
                    section("Your turn", yourTurn)
                    section("Working", working)
                }
                .padding(.horizontal, 16)
                .padding(.bottom, 24)
            }
            .scrollIndicators(.hidden)
            .refreshable { await load() }
        }
        .background(Theme.background.ignoresSafeArea())
        .presentationBackground(Theme.background)
        .presentationDragIndicator(.hidden)
        .preferredColorScheme(.dark)
        .task { await poll(every: 3) { await load() } }
        .alert("New session", isPresented: $showNew) {
            Button("OK", role: .cancel) {}
        } message: {
            Text("Start one on the Mac for now: switchboard start <agent> --dir <folder>")
        }
    }

    private var header: some View {
        ZStack {
            Text("Sessions")
                .font(.system(size: 17, weight: .semibold))
                .foregroundStyle(Theme.text)
            HStack {
                Button { dismiss() } label: { RoundIcon(systemName: "xmark", iconSize: 18) }
                    .buttonStyle(PressDim())
                    .accessibilityLabel("Close")
                Spacer()
                Button {
                    withAnimation(.easeInOut(duration: 0.6)) { spin += 360 }
                    Task { await load() }
                } label: {
                    RoundIcon(systemName: "arrow.clockwise", iconSize: 18)
                        .rotationEffect(.degrees(spin))
                }
                .buttonStyle(PressDim())
                .accessibilityLabel("Refresh")
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 6)
    }

    private var newSession: some View {
        Button { showNew = true } label: {
            HStack(spacing: 0) {
                Image(systemName: "plus")
                    .font(.system(size: 19, weight: .light))
                    .frame(width: 33 * 2, alignment: .center)
                    .padding(.leading, 0)
                Text("New session")
                    .font(.system(size: 17))
                    .padding(.leading, -9)
                Spacer()
            }
            .foregroundStyle(Theme.text)
            .frame(height: 52)
            .background(SessionsLook.card, in: Capsule())
            .contentShape(Capsule())
        }
        .buttonStyle(PressDim())
        .accessibilityIdentifier("newSession")
    }

    @ViewBuilder
    private func section(_ title: String, _ rows: [SessionRowItem]) -> some View {
        if !rows.isEmpty {
            Text(title)
                .font(.system(size: 17, weight: .medium))
                .foregroundStyle(SessionsLook.header)
                .padding(.leading, 21)
                .padding(.top, 28)
                .padding(.bottom, 9)
            VStack(spacing: 0) {
                ForEach(Array(rows.enumerated()), id: \.element.id) { i, row in
                    SessionSheetRow(item: row, last: i == rows.count - 1) {
                        if let s = row.session { open(s) }
                    }
                }
            }
            .background(SessionsLook.card, in: RoundedRectangle(cornerRadius: 26, style: .continuous))
        }
    }

    // Workers only: the main session is the chat itself.
    private var workers: [AgentSession] { sessions.filter { $0.agent != "main" } }

    private var needsInput: [SessionRowItem] {
        let real = workers.filter { $0.status == "waiting" }.map { s in
            SessionRowItem(id: s.id, title: s.label, detail: s.folder, strong: true, session: s)
        }
        return pad(real, with: SampleSessions.needs)
    }

    private var yourTurn: [SessionRowItem] {
        let real = workers.filter { ["idle", "done", "exited", "lost"].contains($0.status) }
            .sorted { $0.isLive && !$1.isLive }
            .map { s in
                SessionRowItem(id: s.id, title: s.label,
                               detail: "\(s.isLive ? "Idle" : "Stopped") · \(s.folder)",
                               unread: s.isLive, strong: s.isLive, session: s)
            }
        return pad(real, with: SampleSessions.turn)
    }

    private var working: [SessionRowItem] {
        workers.filter { !["waiting", "idle", "done", "exited", "lost"].contains($0.status) }.map { s in
            SessionRowItem(id: s.id, title: s.label, detail: "Working · \(s.folder)", session: s)
        }
    }

    private func pad(_ real: [SessionRowItem], with samples: [SessionRowItem]) -> [SessionRowItem] {
        guard sampleSessions, real.count < samples.count else { return real }
        return real + samples.prefix(samples.count - real.count)
    }

    private func load() async {
        do {
            sessions = try await api.sessions()
            error = nil
        } catch {
            self.error = "Can't reach the server: \(error.localizedDescription)"
        }
    }
}

/// The </> tile.
private struct CodeTile: View {
    var unread = false
    var body: some View {
        Image(systemName: "chevron.left.forwardslash.chevron.right")
            .font(.system(size: 15, weight: .regular))
            .foregroundStyle(SessionsLook.tileGlyph)
            .frame(width: 36, height: 36)
            .background(SessionsLook.tile, in: RoundedRectangle(cornerRadius: 9, style: .continuous))
            .overlay(alignment: .topTrailing) {
                if unread {
                    Circle().fill(Theme.accent)
                        .frame(width: 8, height: 8)
                        .overlay(Circle().stroke(SessionsLook.card, lineWidth: 2))
                        .offset(x: -1, y: -3)
                }
            }
    }
}

private struct SessionSheetRow: View {
    let item: SessionRowItem
    let last: Bool
    let tap: () -> Void

    var body: some View {
        Button(action: tap) {
            HStack(alignment: .center, spacing: 10) {
                CodeTile(unread: item.unread)
                VStack(alignment: .leading, spacing: 1) {
                    Text(item.title)
                        .font(.system(size: 17, weight: item.strong ? .semibold : .regular))
                        .lineSpacing(3)
                        .foregroundStyle(Theme.text)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    Text(item.detail)
                        .font(.system(size: 14.5))
                        .foregroundStyle(Theme.secondary)
                        .lineLimit(1)
                }
                Spacer(minLength: 8)
                Image(systemName: "chevron.right")
                    .font(.system(size: 14, weight: .medium))
                    .foregroundStyle(SessionsLook.chevron)
                    .padding(.trailing, 4)
            }
            .padding(.leading, 20).padding(.trailing, 20)
            .padding(.vertical, 13)
            .frame(minHeight: 69)
            .overlay(alignment: .bottom) {
                if !last {
                    Rectangle().fill(SessionsLook.rowSeparator)
                        .frame(height: 1)
                        .padding(.leading, 66).padding(.trailing, 20)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(RowPress())
        .accessibilityIdentifier("session-\(item.id)")
    }
}

private struct RowPress: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.background(Color.white.opacity(configuration.isPressed ? 0.05 : 0))
    }
}

// MARK: - A session's page

struct SessionPage: View {
    let api: API
    let sessionID: String

    @Environment(\.dismiss) private var dismiss
    @Environment(\.openRoute) private var openRoute
    @State private var session: AgentSession?
    @State private var tasks: [AgentTask] = []
    @State private var loaded = false
    @State private var error: String?
    @State private var draft = ""
    @State private var sending = false
    @State private var answering = false
    @FocusState private var typing: Bool

    @State private var showMore = false
    /// What the More sheet asked for, done once it has gone down.
    @State private var afterMore: MoreAction?
    @State private var renameShown = false
    @State private var confirmArchive = false
    @State private var showBackground = false

    var body: some View {
        VStack(spacing: 0) {
            header
            transcript
            if let session, session.status == "waiting", !session.id.hasPrefix("sample-") {
                PromptCard(session: session, busy: answering) { allow in await answer(allow) }
            }
            if let error {
                Text(error).font(.footnote).foregroundStyle(.red)
                    .padding(.horizontal, 16).padding(.bottom, 4)
            }
            composer
        }
        .background(Theme.background.ignoresSafeArea())
        .toolbar(.hidden, for: .navigationBar)
        .preferredColorScheme(.dark)
        .task { await poll(every: 2) { await load() } }
        .sheet(isPresented: $showMore, onDismiss: runAfterMore) {
            MoreSheet(title: title, detail: detail, agent: agentName) { action in
                afterMore = action
                showMore = false
            }
        }
        .sheet(isPresented: $showBackground) { BackgroundTasksSheet() }
        .renameAlert(api: api, session: session, shown: $renameShown) { await load() }
        .confirmationDialog("Archive this session?", isPresented: $confirmArchive, titleVisibility: .visible) {
            Button("Archive session", role: .destructive) { Task { await archive() } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("It moves out of your list. Its worker isn't stopped.")
        }
    }

    private var title: String {
        if let session { return session.label }
        return loaded ? sessionID : " "
    }
    private var detail: String { session?.folder ?? (sampleSessions ? "sandbox" : "") }
    private var agentName: String {
        guard let a = session?.agent, !a.isEmpty else { return "the agent" }
        return a
    }

    // MARK: Header

    private var header: some View {
        HStack(spacing: 0) {
            Button { dismiss() } label: {
                RoundIcon(systemName: "chevron.left", size: 48, weight: .medium, iconSize: 18)
            }
            .buttonStyle(PressDim())
            .accessibilityLabel("Back")
            VStack(spacing: 2) {
                Text(title)
                    .font(.system(size: 17, weight: .semibold))
                    .foregroundStyle(Theme.text)
                    .lineLimit(1)
                    .accessibilityIdentifier("sessionTitle")
                HStack(spacing: 6) {
                    Image(systemName: "laptopcomputer")
                        .font(.system(size: 12))
                        .foregroundStyle(Theme.secondary)
                        .overlay(alignment: .bottomTrailing) {
                            Circle()
                                .fill(session?.isLive == false ? Theme.secondary : SessionsLook.live)
                                .frame(width: 7.5, height: 7.5)
                                .offset(x: 3, y: 3)
                        }
                    Text(detail)
                        .font(.system(size: 15))
                        .foregroundStyle(Theme.secondary)
                        .lineLimit(1)
                }
            }
            .frame(maxWidth: .infinity)
            .padding(.horizontal, 8)
            Button { showMore = true } label: {
                RoundIcon(systemName: "ellipsis", size: 48, weight: .bold, iconSize: 17)
            }
            .buttonStyle(PressDim())
            .accessibilityLabel("More")
        }
        .padding(.horizontal, 16)
        .padding(.top, 24)
        .padding(.bottom, 5)
        .background(Theme.background)
        .overlay(alignment: .bottom) {
            Rectangle().fill(Color.white.opacity(0.05)).frame(height: 0.5)
        }
        .zIndex(1)
    }

    // MARK: Transcript

    private var transcript: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    if shownTasks.isEmpty && loaded {
                        Text("Nothing sent yet.")
                            .font(.system(size: 17))
                            .foregroundStyle(Theme.secondary)
                            .frame(maxWidth: .infinity)
                            .padding(.top, 40)
                    }
                    ForEach(shownTasks) { t in
                        TranscriptTurn(task: t)
                    }
                    Color.clear.frame(height: 1).id("bottom")
                }
                .padding(.horizontal, 16)
                .padding(.top, 8)
                .padding(.bottom, 12)
            }
            .scrollDismissesKeyboard(.interactively)
            .defaultScrollAnchor(.bottom)
            .onChange(of: tasks) { withAnimation(.snappy) { proxy.scrollTo("bottom", anchor: .bottom) } }
            .onChange(of: typing) { _, now in
                if now { withAnimation(.snappy) { proxy.scrollTo("bottom", anchor: .bottom) } }
            }
        }
    }

    private var shownTasks: [AgentTask] {
        if tasks.isEmpty && sampleSessions { return [SampleTranscript.task(session: sessionID)] }
        return tasks
    }

    // MARK: Composer

    private var composer: some View {
        let empty = draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        return HStack(alignment: .bottom, spacing: 0) {
            Button {} label: {
                Image(systemName: "plus")
                    .font(.system(size: 21, weight: .light))
                    .foregroundStyle(Theme.text.opacity(0.85))
                    .frame(width: 44, height: 50)
            }
            .buttonStyle(PressDim())
            .accessibilityLabel("Add")
            .padding(.leading, 3)
            TextField(text: $draft, axis: .vertical) {
                Text("Message \(agentName)").foregroundStyle(Theme.secondary)
            }
                .font(.system(size: 17))
                .foregroundStyle(Theme.text)
                .tint(Theme.text)
                .focused($typing)
                .lineLimit(1...6)
                .padding(.vertical, 14)
                .accessibilityIdentifier("sessionField")
            Group {
                if empty {
                    Image(systemName: "mic")
                        .font(.system(size: 19))
                        .foregroundStyle(Theme.text.opacity(0.85))
                        .frame(width: 44, height: 50)
                        .accessibilityLabel("Dictate")
                } else {
                    Button { Task { await send() } } label: {
                        Image(systemName: "arrow.up")
                            .font(.system(size: 16, weight: .bold))
                            .foregroundStyle(.white)
                            .frame(width: 34, height: 34)
                            .background(Theme.accent.opacity(sending ? 0.4 : 1), in: Circle())
                            .frame(width: 44, height: 50)
                    }
                    .buttonStyle(PressDim())
                    .disabled(sending)
                    .accessibilityLabel("Send")
                    .transition(.scale.combined(with: .opacity))
                }
            }
            .padding(.trailing, 6)
            .animation(.snappy(duration: 0.2), value: empty)
        }
        .background(SessionsLook.field, in: RoundedRectangle(cornerRadius: 25, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 25, style: .continuous).strokeBorder(Color.white.opacity(0.06), lineWidth: 0.5))
        // It widens a little while the keyboard is up, as in the recording.
        .padding(.horizontal, typing ? 8 : 16)
        .animation(.snappy(duration: 0.3), value: typing)
        .padding(.top, 6)
        .padding(.bottom, 9)
    }

    // MARK: Actions

    private func runAfterMore() {
        guard let action = afterMore else { return }
        afterMore = nil
        switch action {
        case .rename: renameShown = true
        case .background: showBackground = true
        case .archive: confirmArchive = true
        case .open: openRoute(Route(id: sessionID, terminal: true))
        }
    }

    /// `DELETE /sessions/{id}`, then back to where the page was opened
    /// from. A sample only closes the page.
    private func archive() async {
        if !sessionID.hasPrefix("sample-") {
            do {
                let _: [String: Bool] = try await api.call("DELETE", "/sessions/\(sessionID)")
            } catch {
                self.error = error.localizedDescription
                return
            }
        }
        error = nil
        dismiss()
    }

    private func load() async {
        if sampleSessions, let sample = SampleSessions.session(id: sessionID) {
            session = sample
            loaded = true
            return
        }
        do {
            async let s = api.sessions()
            async let t = api.tasks(session: sessionID)
            session = try await s.first { $0.id == sessionID }
            let new = try await t
            if new != tasks { tasks = new }
            error = nil
        } catch {
            if !sampleSessions { self.error = error.localizedDescription }
        }
        loaded = true
    }

    private func send() async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        sending = true
        defer { sending = false }
        do {
            try await api.send(session: sessionID, text: text)
            draft = ""
            await load()
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func answer(_ allow: Bool) async {
        answering = true
        defer { answering = false }
        do {
            try await api.answer(session: sessionID, allow: allow)
            await load()
        } catch {
            self.error = error.localizedDescription
        }
    }
}

// MARK: - Transcript

/// One exchange: what was sent (an orange bubble), then the worker's reply
/// as plain text, bold lead-ins and bullets kept.
private struct TranscriptTurn: View {
    let task: AgentTask

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if !task.text.isEmpty {
                HStack {
                    Spacer(minLength: 60)
                    Text(task.text)
                        .font(.system(size: 17))
                        .foregroundStyle(Theme.text)
                        .padding(.horizontal, 14).padding(.vertical, 9)
                        .background(Theme.accentDeep, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
                }
                .padding(.top, 18)
                .padding(.bottom, 14)
            }
            if let reply = task.reply, !reply.isEmpty {
                SessionMarkdown(source: reply)
            } else {
                status
            }
        }
    }

    @ViewBuilder private var status: some View {
        HStack(spacing: 8) {
            switch task.status {
            case "queued": Text("Queued…")
            case "running": ProgressView().controlSize(.small); Text("Working…")
            case "waiting": Image(systemName: "hand.raised.fill"); Text("Waiting for your answer")
            default: Text(task.note ?? task.status)
            }
        }
        .font(.system(size: 15))
        .foregroundStyle(Theme.secondary)
        .padding(.vertical, 6)
    }
}

/// A small Markdown reader for replies: paragraphs, bullet and numbered
/// lists, headings, fenced code; bold, italics and `code` inline.
private struct SessionMarkdown: View {
    let source: String

    enum Block: Hashable {
        case paragraph(String)
        case heading(String)
        case bullet(String)
        case numbered(String, String)
        case code(String)
    }

    var body: some View {
        let blocks = Self.blocks(source)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { i, b in
                view(b)
                    .padding(.top, i == 0 ? 0 : gap(blocks[i - 1], b))
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .textSelection(.enabled)
    }

    private func gap(_ a: Block, _ b: Block) -> CGFloat {
        switch (a, b) {
        case (.bullet, .bullet), (.numbered, .numbered): 5
        default: 18
        }
    }

    @ViewBuilder private func view(_ b: Block) -> some View {
        switch b {
        case .paragraph(let s):
            inline(s)
        case .heading(let s):
            inline(s).fontWeight(.bold)
        case .bullet(let s):
            HStack(alignment: .firstTextBaseline, spacing: 0) {
                Circle().fill(Theme.text).frame(width: 6, height: 6)
                    .frame(width: 24, alignment: .center)
                    .alignmentGuide(.firstTextBaseline) { d in d[VerticalAlignment.center] + 5.5 }
                inline(s)
            }
        case .numbered(let n, let s):
            HStack(alignment: .firstTextBaseline, spacing: 0) {
                Text(n).font(.system(size: 17)).foregroundStyle(Theme.text)
                    .frame(width: 24, alignment: .trailing).padding(.trailing, 6)
                inline(s)
            }
        case .code(let s):
            ScrollView(.horizontal, showsIndicators: false) {
                Text(s).font(.system(size: 13.5, design: .monospaced)).foregroundStyle(Theme.text)
                    .padding(12)
            }
            .background(Theme.card, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        }
    }

    private func inline(_ s: String) -> some View {
        Text(Self.attributed(s))
            .font(.system(size: 17))
            .lineSpacing(3)
            .foregroundStyle(Theme.text)
            .fixedSize(horizontal: false, vertical: true)
    }

    static func attributed(_ s: String) -> AttributedString {
        var a = (try? AttributedString(markdown: s, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)))
            ?? AttributedString(s)
        for run in a.runs {
            guard let intent = run.inlinePresentationIntent else { continue }
            if intent.contains(.code) {
                a[run.range].font = .system(size: 15, design: .monospaced)
                a[run.range].backgroundColor = Color.white.opacity(0.07)
            } else if intent.contains(.stronglyEmphasized) {
                a[run.range].font = .system(size: 17, weight: .semibold)
            }
        }
        return a
    }

    static func blocks(_ text: String) -> [Block] {
        var out: [Block] = []
        var para: [String] = []
        var code: [String]?
        func flush() {
            if !para.isEmpty { out.append(.paragraph(para.joined(separator: " "))); para = [] }
        }
        for raw in text.components(separatedBy: "\n") {
            let line = raw.trimmingCharacters(in: .whitespaces)
            if line.hasPrefix("```") {
                if let c = code { out.append(.code(c.joined(separator: "\n"))); code = nil }
                else { flush(); code = [] }
                continue
            }
            if code != nil { code!.append(raw); continue }
            if line.isEmpty { flush(); continue }
            if let r = line.range(of: #"^[-*•]\s+"#, options: .regularExpression) {
                flush(); out.append(.bullet(String(line[r.upperBound...]))); continue
            }
            if let r = line.range(of: #"^\d+[.)]\s+"#, options: .regularExpression) {
                flush()
                let n = line[..<r.upperBound].trimmingCharacters(in: .whitespaces)
                out.append(.numbered(n, String(line[r.upperBound...]))); continue
            }
            if let r = line.range(of: #"^#{1,6}\s+"#, options: .regularExpression) {
                flush(); out.append(.heading(String(line[r.upperBound...]))); continue
            }
            // A continuation line of a list item (indented in the source).
            if para.isEmpty, raw.hasPrefix("  "), let last = out.last {
                switch last {
                case .bullet(let s): out[out.count - 1] = .bullet(s + " " + line); continue
                case .numbered(let n, let s): out[out.count - 1] = .numbered(n, s + " " + line); continue
                default: break
                }
            }
            para.append(line)
        }
        if let c = code { out.append(.code(c.joined(separator: "\n"))) }
        flush()
        return out
    }
}

/// SB_SAMPLE_SESSIONS=1: the rows from the recording. Each opens a page
/// (id sample-N, also for SB_OPEN) with the recording's reply.
private enum SampleSessions {
    static let needs = [
        row(1, "DedForge hosted MCP server", "sandbox", strong: true),
        row(2, "DedNets-mono MCP web conversion", "sandbox", strong: true),
    ]
    static let turn = [
        row(3, "Switchboard server foundation", "Stopped 12 min ago · mymac", folder: "mymac", unread: true),
        row(4, "Kasm container migration and storage cleanup", "Stopped 4 hr ago · sandbox"),
        row(5, "Stalwart v1 cleanup (TN-445)", "Stopped 18 hr ago · sandbox", unread: true),
        row(6, "Herdr-voice project research", "Stopped 21 hr ago · sandbox"),
        row(7, "Vita project migration to dist", "Stopped 21 hr ago · sandbox"),
    ]

    static func row(_ n: Int, _ title: String, _ detail: String, folder: String = "sandbox",
                    unread: Bool = false, strong: Bool = false) -> SessionRowItem {
        SessionRowItem(id: "sample-\(n)", title: title, detail: detail, unread: unread,
                       strong: strong || unread, session: session(n, title, folder))
    }

    static func session(_ n: Int, _ title: String, _ folder: String) -> AgentSession {
        AgentSession(id: "sample-\(n)", name: nil, agent: "opencode", dir: "/home/luiz/\(folder)",
                     status: n <= 2 ? "waiting" : "idle", prompt: nil, prompt_text: nil, title: title)
    }

    static func session(id: String) -> AgentSession? {
        (needs + turn).first { $0.id == id }?.session
    }
}

/// SB_SAMPLE_SESSIONS=1 and nothing sent yet: the reply from the recording.
private enum SampleTranscript {
    static let reply = """
    Where things stand on the release path:

    - **The approval gate:** production releases still don't wait for anyone. The environment rule I added is only checked on the default branch, and the workflow runs from tags instead, so anyone with write access can still start a production release without approval.
    - **The limited key's reach:** it can still install whatever console build it's handed, so it isn't harmless if stolen. It just isn't a root shell. It also doesn't reach w2, so CI releases will skip the Homebrew and CLI download step with a warning.
    - **The release runner:** it still isn't committed or deployed. My permission check stopped both the commit and push to the infra repo and the change on the runner VM, and I haven't tried again. Until it's deployed, the GitHub release workflow has no runner and will stay queued.

    **Something I found:** the repo has an old repository-level `DEPLOY_SSH_KEY`, set on 2026-08-23. A workflow on any branch can read a repository-level secret, and the workflow's own notes say it must be deleted. It's probably the root key. I haven't touched it.

    Should I delete the old repository-level `DEPLOY_SSH_KEY` secret from the dednets-mono repo?
    """
    static func task(session: String) -> AgentTask {
        AgentTask(id: "sample", session: session, text: "", status: "done", reply: reply, note: nil)
    }
}

// MARK: - The More sheet

private enum MoreAction { case rename, background, archive, open }

private struct MoreSheet: View {
    let title: String
    let detail: String
    let agent: String
    let pick: (MoreAction?) -> Void

    var body: some View {
        VStack(spacing: 0) {
            ZStack {
                Text("More")
                    .font(.system(size: 17, weight: .semibold))
                    .foregroundStyle(Theme.text)
                HStack {
                    Button { pick(nil) } label: {
                        RoundIcon(systemName: "xmark", iconSize: 18)
                    }
                    .buttonStyle(PressDim())
                    .accessibilityLabel("Close")
                    Spacer()
                }
            }
            .padding(.horizontal, 14)
            .padding(.top, 12)

            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(Theme.text)
                    .lineLimit(2)
                Text(detail)
                    .font(.system(size: 13.5))
                    .foregroundStyle(Theme.secondary)
            }
            .frame(maxWidth: .infinity, minHeight: 66, alignment: .leading)
            .padding(.horizontal, 20)
            .background(SessionsLook.sheetCard, in: RoundedRectangle(cornerRadius: 24, style: .continuous))
            .padding(.horizontal, 16)
            .padding(.top, 31)

            VStack(spacing: 0) {
                item("pencil", "Rename", .rename)
                item("rhombus", "Background tasks", .background)
                item("archivebox", "Archive session", .archive)
                item("arrow.up.right", "Open in \(agent)", .open, last: true)
            }
            .background(SessionsLook.sheetCard, in: RoundedRectangle(cornerRadius: 24, style: .continuous))
            .padding(.horizontal, 16)
            .padding(.top, 16)
            Spacer(minLength: 0)
        }
        .presentationDetents([.height(437)])
        .presentationBackground(SessionsLook.sheet)
        .presentationDragIndicator(.visible)
        .preferredColorScheme(.dark)
    }

    private func item(_ icon: String, _ label: String, _ action: MoreAction, last: Bool = false) -> some View {
        Button { pick(action) } label: {
            HStack(spacing: 0) {
                Image(systemName: icon)
                    .font(.system(size: 15))
                    .foregroundStyle(Theme.text.opacity(0.8))
                    .frame(width: 26)
                    .padding(.leading, 15)
                Text(label)
                    .font(.system(size: 17))
                    .padding(.leading, 5)
                Spacer()
            }
            .foregroundStyle(Theme.text)
            .frame(height: 51)
            .overlay(alignment: .bottom) {
                if !last {
                    Rectangle().fill(Color.white.opacity(0.09)).frame(height: 1)
                        .padding(.leading, 46).padding(.trailing, 19)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(RowPress())
        .accessibilityIdentifier("more-\(label)")
    }
}

/// "Background tasks": UI only for now.
private struct BackgroundTasksSheet: View {
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(spacing: 0) {
            ZStack {
                Text("Background tasks")
                    .font(.system(size: 17, weight: .semibold))
                    .foregroundStyle(Theme.text)
                HStack {
                    Button { dismiss() } label: { RoundIcon(systemName: "xmark", iconSize: 18) }
                        .buttonStyle(PressDim())
                        .accessibilityLabel("Close")
                    Spacer()
                }
            }
            .padding(.horizontal, 14)
            .padding(.top, 12)
            Spacer()
            Image(systemName: "rhombus")
                .font(.system(size: 30, weight: .light))
                .foregroundStyle(Theme.secondary)
            Text("Nothing running in the background")
                .font(.system(size: 17, weight: .semibold))
                .foregroundStyle(Theme.text)
                .padding(.top, 12)
            Text("Commands the worker leaves running show up here.")
                .font(.system(size: 15))
                .foregroundStyle(Theme.secondary)
                .multilineTextAlignment(.center)
                .padding(.top, 4)
                .padding(.horizontal, 40)
            Spacer()
        }
        .presentationDetents([.height(437)])
        .presentationBackground(SessionsLook.sheet)
        .presentationDragIndicator(.visible)
        .preferredColorScheme(.dark)
    }
}
