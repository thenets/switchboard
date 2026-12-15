import SwiftUI

// OWNER: agent "chat" (docs/design/chat.md). The main / channel
// conversation, with the floating "needs you" card over it and the
// Composer under it.
//
// Replies are dark cards that hug their text (`card`, `radiusCard`, `body`
// 16/23), Luiz's messages are bubbles tinted with the channel's colour
// (`bubbleUser`), days are split by a centred "Today", a channel's work in
// the main chat sits under a "#channel ›" tag, and in a channel each task
// says where it went ("Sent to opencode · title ›", which opens the message
// Details sheet) or that it waits on him ("title · Needs input") with quick
// replies under it. Every value is a token from Theme.swift; the few
// component-only values are named where they are used (chat.md §3).

/// A task as the chat shows it: AgentTask plus when it was sent.
struct ChatTask: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    let session: String
    let text: String
    let status: String
    var reply: String? = nil
    var note: String? = nil
    var created: String? = nil
    var channel: String? = nil
    var origin: String? = nil
    var route: String? = nil
    var started: String? = nil
    /// Luiz said it (voice mode): the bubble and its reply get the ılı glyph.
    var voice: Bool? = nil
    var assistant: Bool? = nil
    var delegation: TaskDelegation? = nil
    /// What the main session put on the screen with its spoken reply (logs,
    /// lists, diffs; docs/voice-call.md, "Pacing"): shown under the reply,
    /// never read aloud.
    var details: String? = nil
    var spoken: String? = nil
    var incidents: [WorkerIncident]? = nil

    /// The reply as the card shows it: the spoken line, then any details
    /// in a code block.
    var shownReply: String? {
        guard var reply, !reply.isEmpty else { return reply }
        if let spoken, spoken == "The details are in the chat.", spoken != reply {
            reply = spoken + "\n\n" + reply
        }
        guard let d = details?.trimmingCharacters(in: .whitespacesAndNewlines), !d.isEmpty else { return reply }
        return reply + "\n\n```\n" + d.replacingOccurrences(of: "```", with: "ʼʼʼ") + "\n```"
    }

    var date: Date? { ServerTime.parse(created) }
    var open: Bool { status == "queued" || status == "running" || status == "waiting" }
    var wasVoice: Bool { voice ?? false }
}

extension API {
    /// A session's tasks, oldest first, with their times.
    func chatTasks(session: String) async throws -> [ChatTask] {
        let list: [ChatTask]? = try await call("GET", "/tasks?session=\(session)")
        return (list ?? []).reversed()
    }

    /// A channel's tasks ("all": every channel's), oldest first.
    func chatChannelTasks(_ id: String) async throws -> [ChatTask] {
        let list: [ChatTask]? = try await call("GET", "/tasks?channel=\(id)")
        return (list ?? []).reversed()
    }

    /// Ends a session's turn (its agent's interrupt key); the session stays.
    func interrupt(session: String) async throws {
        let _: [String: Bool] = try await call("POST", "/sessions/\(session)/interrupt")
    }
}

/// What the message Details sheet shows for a "Sent to" row.
struct SentDetail: Equatable {
    let text: String
    let date: Date?
    let folder: String
}

/// One line of the conversation, in order.
enum ChatLine: Identifiable, Equatable {
    case day(String)
    case tag(id: String, channel: String, channelID: String?)
    case label(id: String, text: String)
    case user(id: String, text: String, voice: Bool)
    case sent(id: String, agent: String, title: String, session: String, detail: SentDetail)
    case needs(id: String, title: String, session: String?)
    case card(id: String, text: String, voice: Bool)
    /// A channel's answer under its tag in the main chat (TN-492): open
    /// while it is the latest item, folded to one line once a newer bubble
    /// is below it (a tap opens it again).
    case answer(id: String, text: String, open: Bool)
    case status(id: String, text: String, busy: Bool)
    case chips(id: String, session: String, start: Bool)
    case incident(WorkerIncident)

    var id: String {
        switch self {
        case .day(let d): "day-\(d)"
        case .incident(let incident): incident.id
        case .tag(let id, _, _), .label(let id, _), .user(let id, _, _), .sent(let id, _, _, _, _), .needs(let id, _, _),
             .card(let id, _, _), .answer(let id, _, _), .status(let id, _, _), .chips(let id, _, _): id
        }
    }

    enum Kind { case day, tag, label, user, sent, needs, card, answer, status, chips, incident }
    var kind: Kind {
        switch self {
        case .day: .day
        case .tag: .tag
        case .label: .label
        case .user: .user
        case .sent: .sent
        case .needs: .needs
        case .card: .card
        case .answer: .answer
        case .status: .status
        case .chips: .chips
        case .incident: .incident
        }
    }

    /// The space above `self` when it follows `prev`, edge to edge
    /// (chat.md §3.10). Where the doc measures to a cap top or from a
    /// baseline, the value here is that distance less the line box's
    /// half-leading, so the caps land where measured.
    func gap(after prev: Kind?) -> CGFloat {
        guard let prev else { return Theme.space8 }
        switch (prev, kind) {
        // 31 to the cap top and from the baseline: `caption2`'s box adds ≈3.
        case (_, .day), (.day, _): return 28
        case (.user, .user): return Theme.gapRun
        // The tag's pill and the needs row sit 7–8 above the card they label.
        case (.tag, _): return 7
        case (.needs, _): return Theme.space8
        case (.label, _): return Theme.space8
        // 21 to the sent row's caps and from its baseline: `callout`'s box adds ≈5.
        case (_, .sent): return 16
        case (.sent, _): return 16
        case (.card, .chips), (.status, .chips): return Theme.space16
        case (_, .tag), (_, .needs): return Theme.space16
        case (.user, _): return Theme.space16
        case (.card, .user), (.answer, .user), (.status, .user), (.chips, .user): return Theme.space24
        default: return Theme.gapMessages
        }
    }
}

/// Builds the lines from the tasks. Pure, so it can be tested.
enum ChatBuilder {
    static func dayLabel(_ d: Date, now: Date = Date()) -> String {
        let cal = Calendar.current
        if cal.isDate(d, inSameDayAs: now) { return "Today" }
        if let y = cal.date(byAdding: .day, value: -1, to: now), cal.isDate(d, inSameDayAs: y) { return "Yesterday" }
        return d.formatted(.dateTime.weekday(.abbreviated).month(.abbreviated).day())
    }

    /// The main chat: the main session's own tasks, and the work it routed
    /// to channels under each channel's tag (TN-492): a channel's answer is
    /// a card, open while it is the latest item and folded once a newer
    /// bubble is below it; a channel still working shows no tag yet, only
    /// in one status line at the end ("Waiting on #vita and #atreonova").
    static func main(tasks: [ChatTask], routed: [ChatTask], channels: [String: String],
                     sessions: [String: AgentSession]) -> [ChatLine] {
        let all = (tasks + routed).enumerated().sorted { a, b in
            switch (a.element.date, b.element.date) {
            case let (x?, y?) where x != y: x < y
            default: a.offset < b.offset
            }
        }.map(\.element)
        var out: [ChatLine] = []
        var lastDay: String?
        var waitingOn: [String] = []
        for t in all {
            let name = t.channel.flatMap { $0.isEmpty ? nil : (channels[$0] ?? $0) }
            if let name, t.delegation == nil, t.open, t.status != "waiting", sessions[t.session]?.status != "waiting" {
                if !waitingOn.contains(name) { waitingOn.append(name) }
                continue
            }
            if let d = t.date {
                let label = dayLabel(d)
                if label != lastDay { out.append(.day(label)); lastDay = label }
            }
            if let name, let ch = t.channel {
                out.append(.tag(id: "tag-\(t.id)", channel: name, channelID: ch))
                appendChannelActivity(t, into: &out)
                if t.status == "done", let reply = t.shownReply, !reply.isEmpty {
                    out.append(.answer(id: "a-\(t.id)", text: reply, open: false))
                } else {
                    appendAnswer(t, sessions: sessions, into: &out)
                }
            } else {
                if !t.text.isEmpty { out.append(.user(id: "u-\(t.id)", text: t.text, voice: t.wasVoice)) }
                appendAnswer(t, sessions: sessions, into: &out)
            }
        }
        // Open while nothing newer (a bubble or card) is below it.
        var newer = false
        for i in out.indices.reversed() {
            switch out[i] {
            case .answer(let id, let text, _):
                out[i] = .answer(id: id, text: text, open: !newer)
                newer = true
            case .user, .card: newer = true
            default: break
            }
        }
        if !waitingOn.isEmpty {
            out.append(.status(id: "waiting", text: waitingLine(waitingOn), busy: true))
        }
        return out
    }

    /// "Waiting on #vita", "… #vita and #atreonova", "… #a, #b and #c".
    static func waitingLine(_ names: [String]) -> String {
        let tags = names.map { "#" + $0 }
        let list = tags.count < 2 ? tags.joined() : tags.dropLast().joined(separator: ", ") + " and " + tags.last!
        return "Waiting on " + list
    }

    /// A channel's chat: what was sent, where it went, what came back.
    static func channel(tasks: [ChatTask], sessions: [String: AgentSession], channel: String? = nil) -> [ChatLine] {
        var out: [ChatLine] = []
        var lastDay: String?
        for t in tasks {
            if let d = t.date {
                let label = dayLabel(d)
                if label != lastDay { out.append(.day(label)); lastDay = label }
            }
            switch t.origin {
            case "main":
                out.append(.label(id: "l-\(t.id)", text: "From Switchboard" + (t.route.map { $0.isEmpty ? "" : " · \($0)" } ?? "")))
            case "schedule": out.append(.label(id: "l-\(t.id)", text: "Scheduled"))
            case "event": out.append(.label(id: "l-\(t.id)", text: "Triggered"))
            default: break
            }
            if !t.text.isEmpty { out.append(.user(id: "u-\(t.id)", text: t.text, voice: t.wasVoice)) }
            appendChannelActivity(t, into: &out)
            let s = sessions[t.session]
            let waiting = t.open && (t.status == "waiting" || s?.status == "waiting")
            if !t.session.isEmpty && !waiting {
                out.append(.sent(id: "s-\(t.id)", agent: s?.agent ?? "worker", title: s?.label ?? t.session,
                                 session: t.session,
                                 detail: SentDetail(text: t.text, date: t.date, folder: s?.folder ?? "")))
            }
            appendAnswer(t, sessions: sessions, channelNotes: true, into: &out)
            for incident in t.incidents ?? [] where incident.kind != "permission" {
                out.append(.incident(incident))
            }
        }
        if let channel {
            let unassigned = sessions.values.filter { $0.channel == channel }
                .flatMap { $0.incidents ?? [] }.filter { $0.task == nil }
            out.append(contentsOf: unassigned.sorted { $0.id < $1.id }.map(ChatLine.incident))
        }
        return out
    }

    private static func appendChannelActivity(_ t: ChatTask, into out: inout [ChatLine]) {
        if t.assistant == true && t.session.isEmpty {
            out.append(.label(id: "assistant-\(t.id)", text: "Switchboard"))
        }
        if let delegation = t.delegation {
            out.append(.status(id: "delegation-\(t.id)", text: delegation.summary, busy: t.status == "running"))
        }
    }

    private static func appendAnswer(_ t: ChatTask, sessions: [String: AgentSession], channelNotes: Bool = false,
                                     into out: inout [ChatLine]) {
        let s = sessions[t.session]
        let manualInput = t.incidents?.contains { $0.manual_input == true } == true
        let waiting = t.open && !manualInput && t.delegation?.state != "awaiting_approval"
            && (t.status == "waiting" || s?.status == "waiting")
        if waiting {
            out.append(.needs(id: "n-\(t.id)", title: s?.label ?? t.session, session: t.session.isEmpty ? nil : t.session))
        }
        if let reply = t.shownReply, !reply.isEmpty {
            out.append(.card(id: "c-\(t.id)", text: reply, voice: t.wasVoice))
        } else if waiting, let s, s.pendingPermissions.isEmpty, let summary = PromptSummary.text(s.prompt_text), !summary.isEmpty {
            // No reply yet: what the agent said just above its question (chat.md §7.5 item 3).
            out.append(.card(id: "c-\(t.id)", text: summary, voice: false))
        } else if !waiting && t.delegation == nil && !(channelNotes && t.status == "failed") {
            switch t.status {
            case "queued":
                let note = channelNotes ? ChannelFailure.note(for: t) : nil
                out.append(.status(id: "st-\(t.id)", text: note ?? "Queued", busy: false))
            case "running": out.append(.status(id: "st-\(t.id)", text: "Working…", busy: true))
            case "done": break
            default: out.append(.status(id: "st-\(t.id)", text: t.note ?? t.status.capitalized, busy: false))
            }
        }
        if channelNotes && t.status == "failed" {
            if let note = ChannelFailure.note(for: t) {
                out.append(.status(id: "st-\(t.id)", text: note, busy: false))
            } else if t.delegation == nil {
                out.append(.status(id: "st-\(t.id)", text: "Failed", busy: false))
            }
        }
        if waiting, let s, s.status == "waiting", s.isLive {
            out.append(.chips(id: "ch-\(t.id)", session: s.id, start: s.prompt == "start"))
        }
    }
}

/// A permission card's summary: the agent's lines just above its prompt, at
/// most `limit` characters (chat.md §7.5 item 3). Pure, for tests.
enum PromptSummary {
    static let limit = 200

    static func text(_ promptText: String?) -> String? {
        guard let promptText, !promptText.isEmpty else { return nil }
        let lines = promptText.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
        // The prompt is drawn under a rule: what is above it is the agent's.
        let ruleAt = lines.lastIndex { isRule($0) }
        var above = ruleAt.map { Array(lines[..<$0]) } ?? lines
        var question: String?
        if ruleAt == nil {
            // No rule: drop the answers and hints, keep the question apart.
            above = above.filter { !isOption($0) && !isHint($0) }
            if let q = above.lastIndex(where: { $0.trimmingCharacters(in: .whitespaces).hasSuffix("?") }) {
                question = clean(above[q])
                above.removeSubrange(q...)
            }
        } else if let after = ruleAt.map({ lines[($0 + 1)...] }) {
            question = after.map(clean).last { $0.hasSuffix("?") }
        }
        let kept = above.filter { !isUserLine($0) && !isRule($0) && !isOption($0) && !isHint($0) }
            .map(clean).filter { !$0.isEmpty }
        var out: [String] = []
        var count = 0
        for line in kept.reversed() {
            let need = line.count + (out.isEmpty ? 0 : 1)
            if count + need <= limit {
                out.insert(line, at: 0)
                count += need
            } else {
                if out.isEmpty || limit - count > 20 {
                    let room = limit - count - (out.isEmpty ? 0 : 1) - 1
                    if room > 0 { out.insert("…" + String(line.suffix(room)), at: 0) }
                }
                break
            }
        }
        if out.isEmpty, let question { return String(question.prefix(limit)) }
        return out.isEmpty ? nil : out.joined(separator: "\n")
    }

    private static func isRule(_ s: String) -> Bool {
        let t = s.trimmingCharacters(in: .whitespaces)
        return t.count >= 3 && t.allSatisfy { "─━═-".contains($0) }
    }

    private static func isOption(_ s: String) -> Bool {
        var t = Substring(s.trimmingCharacters(in: .whitespaces))
        if t.hasPrefix("❯") || t.hasPrefix(">") { t = t.dropFirst().drop { $0 == " " } }
        guard let dot = t.firstIndex(of: "."), dot > t.startIndex else { return false }
        return t[..<dot].allSatisfy(\.isNumber)
    }

    private static func isHint(_ s: String) -> Bool {
        let t = s.lowercased()
        return ["esc to", "to cancel", "enter to", "tab to", "ctrl+", "for shortcuts"].contains { t.contains($0) }
    }

    /// Luiz's own input in the agent's transcript (`❯ …`, `> …`).
    private static func isUserLine(_ s: String) -> Bool {
        let t = s.trimmingCharacters(in: .whitespaces)
        return t.hasPrefix("❯") || t.hasPrefix("> ")
    }

    private static func clean(_ s: String) -> String {
        var t = Substring(s)
        while let c = t.first, c.isWhitespace || "⏺⎿│┃╭╰╮╯●•".contains(c) { t = t.dropFirst() }
        while let c = t.last, c.isWhitespace || "│┃╮╯".contains(c) { t = t.dropLast() }
        return String(t)
    }
}

/// The sessions a reply's links can point at (chat.md §7.5 item 4).
struct ChatSessions: Equatable {
    var byID: [String: AgentSession] = [:]

    /// A link is a session's when its URL is switchboard://session/<id> or
    /// its text is a live session's title.
    func session(url: URL?, text: String) -> AgentSession? {
        if let url, url.scheme == "switchboard", url.host() == "session" {
            return byID[url.lastPathComponent]
        }
        let t = text.trimmingCharacters(in: .whitespaces)
        guard !t.isEmpty else { return nil }
        return byID.values.filter(\.isLive).first { $0.label == t }
    }

    static func url(_ id: String) -> URL? { URL(string: "switchboard://session/\(id)") }

    /// The id in a switchboard://session/<id> link.
    static func id(in url: URL) -> String? {
        url.scheme == "switchboard" && url.host() == "session" ? url.lastPathComponent : nil
    }
}

extension EnvironmentValues {
    @Entry var chatSessions = ChatSessions()
}

/// Kept outside the message scroll so the destination stays visible while typing.
struct HarnessCaption: View {
    let agent: String
    let machine: String

    init(channel: Channel) {
        agent = channel.agent
        machine = channel.machineTitle
    }

    init(main: HarnessState) {
        agent = main.display == "Claude Agent SDK" ? main.display : main.name
        machine = "This server"
    }

    // Template assets from @lobehub/icons-static-svg 1.107.0 (LobeIcons-LICENSE.txt).
    private var logo: Image {
        switch agent {
        case "claude": Image("HarnessClaudeCode")
        case "Claude Agent SDK": Image("HarnessClaude")
        case "codex": Image("HarnessCodex")
        case "opencode": Image("HarnessOpencode")
        default: Image(systemName: "terminal")
        }
    }

    var body: some View {
        HStack(spacing: 5) {
            logo.resizable().scaledToFit().frame(width: 15, height: 15)
            Text(machine).font(.caption).lineLimit(1).truncationMode(.middle)
        }
        .foregroundStyle(Theme.textSecondary)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(machine)
        .accessibilityValue(agent)
    }
}

private struct MainHarnessCaption: View {
    let api: API
    @State private var worker: HarnessState?

    var body: some View {
        VStack(spacing: 0) {
            if let worker { HarnessCaption(main: worker) }
        }
        .task {
            #if DEBUG
            if ChatDemo.answersStage != nil {
                worker = HarnessState(name: "main", display: "Claude Agent SDK")
                return
            }
            #endif
            await followEvents(api, live: true, when: HarnessRules.refreshes) {
                if let next = await api.harnessPreview(channel: nil), !Task.isCancelled {
                    worker = next.worker
                }
            }
        }
    }
}

struct ChatScreen: View {
    let api: API
    /// nil: Everything (the main session's conversation).
    let channel: Channel?

    /// The session the active call writes to, only in Everything.
    let callSessionID: String?

    @Environment(\.openRoute) private var open
    @Environment(\.openChannel) private var openChannel
    @Environment(\.openPageSliding) private var openSliding
    @State private var mainID: String?
    @State private var lines: [ChatLine] = []
    @State private var workers: [AgentSession] = []
    @State private var sessions = ChatSessions()
    /// Workers waiting for him to let them start, and the main session
    /// itself when it waits on a prompt.
    @State private var asks: [AgentSession] = []
    /// Workers main asked to close, each its own confirmation (§7.5 item 10).
    @State private var stops: [AgentSession] = []
    /// main's other requests (close, delete or stop a channel, cancel a
    /// task, remove a schedule), each its own confirmation.
    @State private var actions: [ActionRequest] = []
    /// Channels main asked to create (under "ask"), waiting for his yes.
    @State private var pendingChannels: [Channel] = []
    @State private var loaded = false
    @State private var error: String?
    @State private var channelFailures = ChannelFailureState()
    @State private var channelFailureDetails: ChannelFailure?
    @State private var channelRefresh = 0
    @State private var answering = false
    @State private var showingApprovals = false
    #if DEBUG
    @State private var arrivals = 0
    #endif
    /// The "Sent to" row whose message Details sheet is open.
    @State private var details: SentRow?
    /// Channel answers he tapped open: they stay open (TN-492).
    @State private var unfolded: Set<String> = []

    /// Where the floating card rests (screen y): under each screen's header.
    static let floatTopMain: CGFloat = 152
    static let floatTopChannel: CGFloat = 122

    /// The user bubble's fill: the main chat's as measured, a channel's
    /// from its colour (chat.md §7.5 item 6).
    private var bubbleFill: Color {
        guard let channel else { return Theme.bubbleUserMain }
        return Theme.bubbleUser(for: Color(sidebarHex: SidebarStore.look(channel).color))
    }

    private var pendingCount: Int { asks.count + stops.count + actions.count + pendingChannels.count }

    private var showsApprovalIndicator: Bool { pendingCount > 0 }

    private var floatingTop: CGFloat? {
        if showsApprovalIndicator { return nil }
        return channel == nil ? Self.floatTopMain : Self.floatTopChannel
    }

    var body: some View {
        VStack(spacing: 0) {
            Group {
                if let channel {
                    HarnessCaption(channel: channel)
                } else {
                    MainHarnessCaption(api: api)
                }
            }
                .accessibilityIdentifier("channelWorker")
                .padding(.bottom, 4)
                .padding(.horizontal, Theme.marginScreen)
                .frame(maxWidth: .infinity)
                .background(Theme.bg)
                .zIndex(1)
            if showsApprovalIndicator {
                pendingIndicator
                    .zIndex(1)
            }
            #if DEBUG
            if channel == nil, ChatDemo.answersStage == "arrivals" {
                Button("Receive message") {
                    arrivals += 1
                    lines = ChatDemo.arrivals(arrivals)
                }
                .zIndex(1)
            }
            #endif
            ChatScroll(scrollsUnderHeader: !showsApprovalIndicator) {
                VStack(alignment: .leading, spacing: 0) {
                    if callSessionID == nil && loaded && lines.isEmpty && asks.isEmpty
                        && stops.isEmpty && actions.isEmpty && pendingChannels.isEmpty {
                        Text("Nothing here yet.")
                            .typeStyle(Typography.callout)
                            .foregroundStyle(Theme.textSecondary)
                            .frame(maxWidth: .infinity)
                            .padding(.top, 60)
                    }
                    ForEach(Array(lines.enumerated()), id: \.element.id) { i, line in
                        row(line, at: i)
                            .padding(.top, line.gap(after: i > 0 ? lines[i - 1].kind : nil))
                    }
                    approvalRows
                    if let error {
                        Text(error).typeStyle(Typography.footnote).foregroundStyle(Theme.destructive)
                            .padding(.top, Theme.space12)
                    }
                }
                .padding(.horizontal, Theme.marginScreen)
            }
            .overlay {
                FloatingSessions(api: api, workers: workers, anchorTop: floatingTop)
            }
            if let failure = channelFailures.visible {
                channelFailureBanner(failure)
            }
            composer
        }
        .environment(\.chatSessions, sessions)
        .environment(\.openURL, OpenURLAction { url in
            if let id = ChatSessions.id(in: url) {
                open(Route(id: id))
                return .handled
            }
            return .systemAction
        })
        .background(alignment: .bottom) {
            VStack(spacing: 0) {
                Theme.bg
                LinearGradient(colors: [Theme.bg, Theme.bgBottom], startPoint: .top, endPoint: .bottom)
                    .frame(height: 90)
            }
        }
        .sheet(item: $details) { d in
            MessageDetailsSheet(row: d) {
                details = nil
                // The sheet goes first, then the page slides up (video2-motion.md §6.2).
                Task {
                    try? await Task.sleep(for: .milliseconds(230))
                    openSliding(d.session)
                }
            }
        }
        .sheet(isPresented: $showingApprovals) {
            NavigationStack {
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        approvalRows
                        if let error {
                            Text(error)
                                .typeStyle(Typography.footnote)
                                .foregroundStyle(Theme.destructive)
                                .padding(.top, Theme.space12)
                        }
                    }
                    .padding(.horizontal, Theme.marginScreen)
                    .padding(.bottom, Theme.space24)
                }
                .background(Theme.bg)
                .navigationTitle("Pending approvals")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done") { showingApprovals = false }
                    }
                }
            }
        }
        .onChange(of: pendingCount) { _, count in
            if count == 0 { showingApprovals = false }
        }
        .alert(item: $channelFailureDetails) { failure in
            Alert(title: Text(failure.title), message: Text(verbatim: failure.message))
        }
        .task(id: callSessionID) {
            await poll(every: 1.5) { await load() }
        }
    }

    // MARK: rows

    private var composer: some View {
        let sendFailure: ((String) -> Void)? = channel.map { _ in
            { message in
                channelFailures.action = ChannelFailure(source: .send, title: "Couldn’t send message", message: message)
            }
        }
        return Composer(api: api, sessionID: channel == nil ? mainID : nil, channelID: channel?.id,
                        placeholder: channel == nil ? "Message Switchboard" : "Message",
                        call: channel.map { .to(.channel($0.id)) } ?? .main,
                        callCaption: channel.map { "Talking to #\($0.name)" },
                        onSendFailure: sendFailure) {
            if channelFailures.action?.source == .send { channelFailures.action = nil }
            await load()
        }
    }

    private func channelFailureBanner(_ failure: ChannelFailure) -> some View {
        HStack(spacing: Theme.space8) {
            Button { channelFailureDetails = failure } label: {
                VStack(alignment: .leading, spacing: Theme.space4) {
                    Text(failure.title).typeStyle(Typography.calloutEmphasis)
                    Text(verbatim: failure.message)
                        .typeStyle(Typography.footnote)
                        .foregroundStyle(Theme.textPrimary)
                        .lineLimit(3)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.vertical, Theme.space8)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("channelFailure")
            .accessibilityHint("Shows the full message")
            Button { channelFailures.dismiss() } label: {
                Image(systemName: "xmark").frame(width: 44, height: 44)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Dismiss error")
        }
        .foregroundStyle(Theme.destructive)
        .padding(.leading, Theme.space12)
        .background(Theme.cardGrouped, in: RoundedRectangle(cornerRadius: Theme.space12))
        .padding(.horizontal, Theme.marginScreen)
        .padding(.bottom, Theme.space8)
    }

    private var pendingIndicator: some View {
        Button { showingApprovals = true } label: {
            HStack(spacing: Theme.space8) {
                Image(systemName: "exclamationmark.circle.fill")
                    .foregroundStyle(Theme.accentNeedsHigh)
                    .accessibilityHidden(true)
                Text(pendingCount == 1 ? "1 approval pending" : "\(pendingCount) approvals pending")
                    .typeStyle(Typography.calloutEmphasis)
                Spacer(minLength: Theme.space8)
                Image(systemName: "chevron.right")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(Theme.textSecondary)
                    .accessibilityHidden(true)
            }
            .foregroundStyle(Theme.textPrimary)
            .padding(.horizontal, Theme.space12)
            .padding(.vertical, Theme.space8)
            .frame(minHeight: 44)
            .background(Theme.cardGrouped, in: RoundedRectangle(cornerRadius: Theme.space12))
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("chatPendingApprovals")
        .padding(.horizontal, Theme.marginScreen)
        .padding(.vertical, Theme.space4)
    }

    @ViewBuilder private var approvalRows: some View {
        ForEach(asks) { s in
            askRows(s).padding(.top, Theme.gapMessages)
        }
        ForEach(stops) { s in
            stopAskRows(s).padding(.top, Theme.gapMessages)
        }
        ForEach(actions) { r in
            actionAskRows(r).padding(.top, Theme.gapMessages)
        }
        ForEach(pendingChannels) { c in
            channelAskRows(c).padding(.top, Theme.gapMessages)
        }
    }

    @ViewBuilder private func row(_ line: ChatLine, at i: Int) -> some View {
        switch line {
        case .day(let d):
            Text(d)
                .font(Typography.caption2.font.weight(.medium))
                .foregroundStyle(Theme.textSecondary)
                .frame(maxWidth: .infinity)
        case .tag(_, let channel, let channelID):
            ChannelTag(name: channel) { if let channelID { openChannel(channelID) } }
        case .label(_, let text):
            Text(text).typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary)
                .frame(maxWidth: .infinity, alignment: .trailing)
        case .user(_, let text, let voice):
            UserBubble(text: text, fill: bubbleFill, voice: voice,
                       joinAbove: i > 0 && lines[i - 1].kind == .user,
                       joinBelow: i + 1 < lines.count && lines[i + 1].kind == .user)
        case .sent(_, let agent, let title, let session, let detail):
            SentRowView(agent: agent, title: title) {
                details = SentRow(agent: agent, title: title, session: session, detail: detail)
            }
        case .needs(_, let title, let session):
            NeedsRow(title: title) { if let session { open(Route(id: session)) } }
        case .card(_, let text, let voice):
            ReplyCard(text: text, voice: voice, showSpeech: true)
        case .answer(let id, let text, let open):
            AnswerCard(text: text, open: open || unfolded.contains(id)) {
                withAnimation(Motion.fade) { _ = unfolded.insert(id) }
            }
            .accessibilityIdentifier("answer-\(id)")
        case .status(_, let text, let busy):
            HStack(spacing: Theme.space8) {
                if busy { ProgressView().controlSize(.small).tint(Theme.textSecondary) }
                Text(text).typeStyle(Typography.callout).foregroundStyle(Theme.textSecondary)
            }
            .padding(.leading, Theme.space4)
        case .incident(let incident):
            WorkerIncidentRow(incident: incident)
        case .chips(_, let session, let start):
            if let worker = sessions.byID[session], !worker.pendingPermissions.isEmpty {
                ForEach(worker.pendingPermissions) { permission in
                    PromptCard(session: worker, busy: answering, permission: permission, showReminder: channel != nil) {
                        await answer(session, $0, prompt: nil, request: permission.request)
                    }
                    .accessibilityIdentifier("approval-\(permission.request)")
                }
            } else {
                QuickReplies(options: start ? [("Start it", true), ("Not yet", false)] : [("Allow", true), ("Deny", false)],
                             busy: answering) { allow in
                    await answer(session, allow, prompt: start ? "start" : nil)
                }
            }
        }
    }

    /// The main session's own prompt, or a worker it asked to start: the
    /// needs row, a card with the summary, and the quick replies.
    @ViewBuilder private func askRows(_ s: AgentSession) -> some View {
        let start = s.prompt == "start"
        VStack(alignment: .leading, spacing: 0) {
            NeedsRow(title: start ? "Start \(s.label)?" : s.label) { if !start { open(Route(id: s.id)) } }
            let summary = start ? s.prompt_text : PromptSummary.text(s.prompt_text)
            if let summary, !summary.isEmpty {
                ReplyCard(text: summary).padding(.top, Theme.space8)
            }
            QuickReplies(options: start ? [("Start it", true), ("Not yet", false)] : [("Allow", true), ("Deny", false)],
                         busy: answering) { allow in
                await answer(s.id, allow, prompt: start ? "start" : nil)
            }
            .padding(.top, Theme.space16)
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("ask-\(s.id)")
    }

    /// A worker main asked to close: "Close vita?", main's reason, and
    /// Allow / Not now. One per session, each answered on its own.
    @ViewBuilder private func stopAskRows(_ s: AgentSession) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            NeedsRow(title: StopRequests.title(s)) { open(Route(id: s.id)) }
            ReplyCard(text: StopRequests.card(s)).padding(.top, Theme.space8)
            QuickReplies(options: [(StopRequests.allow, true), (StopRequests.notNow, false)], busy: answering) { allow in
                await answer(s.id, allow, prompt: StopRequests.prompt)
            }
            .padding(.top, Theme.space16)
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("stopAsk-\(s.id)")
    }

    /// A request to approve an action, account enrollment, or MCP tool call.
    @ViewBuilder private func actionAskRows(_ r: ActionRequest) -> some View {
        if r.isProjectReview {
            ProjectReviewRows(review: r, answering: answering) { allow, remember in
                await answerProjectReview(r, allow: allow, remember: remember)
            }
            .id(r.id)
        } else {
            ActionApprovalCard(request: r, answering: answering) { allow in
                await answerAction(r.id, allow)
            }
        }
    }

    /// A channel main asked to create: the same needs row, card and
    /// quick replies as any other question (TN-484 approval under "ask").
    @ViewBuilder private func channelAskRows(_ c: Channel) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            NeedsRow(title: "New channel #\(c.name)?") {}
            let text = [c.topic, c.repo.isEmpty ? nil : "Folder: `\(c.repo)`"].compactMap { $0 }
                .filter { !$0.isEmpty }.joined(separator: "\n\n")
            if !text.isEmpty {
                ReplyCard(text: text).padding(.top, Theme.space8)
            }
            QuickReplies(options: [("Create it", true), ("Not yet", false)], busy: answering) { allow in
                await answerChannel(c.id, allow)
            }
            .padding(.top, Theme.space16)
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("channelAsk-\(c.name)")
    }

    // MARK: data

    private func loadChannel(_ channel: Channel) async {
        channelRefresh += 1
        let refresh = channelRefresh
        do {
            async let sessionReply = api.sessions()
            async let taskReply = api.chatChannelTasks(channel.id)
            async let requestReply = api.actionRequests()
            let (all, tasks) = try await (sessionReply, taskReply)
            let requests = try? await requestReply
            guard refresh == channelRefresh, !Task.isCancelled else { return }
            let byID = Dictionary(all.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
            if let requests {
                actions = ActionRequests.pending(requests, channel: channel.id)
            }
            let channelSessions = all.filter { $0.channel == channel.id }
            lines = ChatBuilder.channel(tasks: tasks, sessions: byID, channel: channel.id)
            sessions = ChatSessions(byID: byID)
            workers = channelSessions.filter { $0.isLive && $0.launching != true
                && !($0.status == "waiting" && $0.prompt == "start") }
            if ChatDemo.floating { workers = ChatDemo.floatWorkers + workers }
            channelFailures.refresh(ChannelFailure.current(tasks: tasks, sessions: channelSessions))
            loaded = true
            error = nil
        } catch {
            guard refresh == channelRefresh, !Task.isCancelled else { return }
            self.error = error.localizedDescription
            if ChatDemo.floating && workers.isEmpty { workers = ChatDemo.floatWorkers }
        }
    }

    private func load() async {
        #if DEBUG
        if ProcessInfo.processInfo.environment["SB_OFFLINE"] == "1", let channel, channel.id.hasPrefix("sample-") {
            if ChatDemo.answersStage == "channel-approval" {
                let call = ActionRequest(id: "tool", kind: "mcp.call", target: "linear", label: "OpenLinear",
                                         title: "Run list_issues on OpenLinear?", detail: "Arguments\n{}",
                                         why: nil, asked: nil, channel: channel.id)
                actions = ActionRequests.pending(ChatDemo.pendingApprovals + [call], channel: channel.id)
            } else if ChatDemo.answersStage == "channel-delegation" {
                let request = ActionRequest(id: "delegation", kind: "channel.delegate", target: "turn", label: "codex",
                                            title: "Send to codex in #demo-idle?", detail: "Fix the installation instructions. Keep the existing examples.",
                                            why: nil, asked: nil, channel: channel.id)
                let other = ActionRequest(id: "other-delegation", kind: request.kind, target: "other", label: "codex",
                                          title: "Send to codex in #other?", detail: "Other assignment.", why: nil,
                                          asked: nil, channel: "other")
                actions = ActionRequests.pending([request, other], channel: channel.id)
                let turn = ChatTask(id: "turn", session: "", text: "Update the docs", status: "waiting", assistant: true,
                                    delegation: TaskDelegation(state: "awaiting_approval", objective: "Fix the installation instructions.", worker: "codex"))
                lines = ChatBuilder.channel(tasks: [turn], sessions: [:])
                loaded = true
                return
            }
            lines = []
            loaded = true
            return
        }
        #endif
        if channel == nil, let stage = ChatDemo.answersStage {
            // SB_MAIN_DEMO (screenshots, UI tests): the 08:15 call's main
            // chat from sample tasks; nothing is asked of the server.
            #if DEBUG
            if stage == "approvals" || stage == "project-review" {
                lines = ChatDemo.answers("long")
                actions = stage == "project-review" ? [ChatDemo.projectReview] : ChatDemo.pendingApprovals
            } else {
                lines = stage == "arrivals" ? ChatDemo.arrivals(arrivals) : ChatDemo.answers(stage)
            }
            #else
            lines = ChatDemo.answers(stage)
            #endif
            loaded = true
            error = nil
            return
        }
        if let channel, channel.id != ChatDemo.channel.id {
            await loadChannel(channel)
            return
        }
        do {
            let all = try await api.sessions()
            let byID = Dictionary(all.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
            if channel?.id == ChatDemo.channel.id {
                // SB_CHANNEL=demo: sample tasks (no channel on the server).
                lines = ChatBuilder.channel(tasks: ChatDemo.tasks, sessions: ChatDemo.sessions)
                sessions = ChatSessions(byID: ChatDemo.sessions.merging(byID) { a, _ in a })
                workers = all.filter { $0.isLive && $0.agent != "main" && $0.channel == nil }
                asks = []
                stops = []
                actions = []
                pendingChannels = []
            } else {
                let main = all.first { $0.agent == "main" && $0.isLive } ?? all.first { $0.agent == "main" }
                let sessionID = callSessionID ?? main?.id
                mainID = sessionID
                sessions = ChatSessions(byID: byID)
                guard let sessionID else {
                    lines = []
                    stops = []
                    if let requests = try? await api.actionRequests() {
                        actions = ActionRequests.pending(requests)
                    }
                    loaded = true
                    return
                }
                async let t = api.chatTasks(session: sessionID)
                async let r = api.chatChannelTasks("all")
                async let c = api.channels()
                async let q = api.actionRequests()
                let routed = ((try? await r) ?? []).filter { $0.origin == "main" }
                let chans = (try? await c) ?? []
                let names = Dictionary(chans.map { ($0.id, $0.name) }, uniquingKeysWith: { a, _ in a })
                pendingChannels = chans.filter { $0.isPending && !$0.isArchived }
                if let requests = try? await q {
                    actions = ActionRequests.pending(requests)
                }
                lines = ChatBuilder.main(tasks: try await t, routed: routed, channels: names, sessions: byID)
                // Only main's own workers float here: a channel's float on its page.
                workers = all.filter { $0.isLive && $0.agent != "main" && $0.channel == nil
                    && !($0.status == "waiting" && $0.prompt == "start") }
                asks = all.filter { $0.id != sessionID && $0.status == "waiting" && $0.prompt == "start" }
                if let main = byID[sessionID], main.status == "waiting" { asks.append(main) }
                stops = StopRequests.pending(all)
            }
            if ChatDemo.floating {
                workers = ChatDemo.floatWorkers + workers
            }
            loaded = true
            error = nil
        } catch {
            self.error = error.localizedDescription
            // SB_SAMPLE_FLOAT with SB_OFFLINE: the sample cards still float.
            if ChatDemo.floating && workers.isEmpty { workers = ChatDemo.floatWorkers }
        }
    }

    private func answerProjectReview(_ review: ActionRequest, allow: Bool, remember: String?) async {
        answering = true
        defer { answering = false }
        do {
            try await api.answerProjectReview(review, allow: allow, remember: remember)
            actions.removeAll { $0.id == review.id }
            await load()
        } catch {
            await load()
            self.error = error.localizedDescription
        }
    }

    private func answerAction(_ id: String, _ allow: Bool) async {
        guard !answering, actions.contains(where: { $0.id == id }) else { return }
        answering = true
        defer { answering = false }
        do {
            try await api.answerRequest(id, allow: allow)
            actions.removeAll { $0.id == id }
            await load()
        } catch {
            await load()
            self.error = error.localizedDescription
        }
    }

    private func answerChannel(_ id: String, _ allow: Bool) async {
        answering = true
        defer { answering = false }
        do {
            _ = try await api.channelOp(id, allow ? "approve" : "deny")
            await load()
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func answer(_ session: String, _ allow: Bool, prompt: String?, request: String? = nil) async {
        answering = true
        defer { answering = false }
        do {
            try await api.answer(session: session, allow: allow, prompt: prompt, request: request)
            if channelFailures.action?.source == .answer { channelFailures.action = nil }
            await load()
        } catch {
            if channel != nil {
                let title = prompt == "start" && allow ? "Couldn’t start session" : "Couldn’t send answer"
                channelFailures.action = ChannelFailure(source: .answer, title: title, message: error.localizedDescription)
            } else {
                self.error = error.localizedDescription
            }
        }
    }
}

struct ActionApprovalCard: View {
    let request: ActionRequest
    let answering: Bool
    let answer: (Bool) async -> Void

    var body: some View {
        let isMCPCall = request.kind == "mcp.call"
        let approve = isMCPCall ? "Run tool" : request.isEnrollment ? "Enroll account" : StopRequests.allow
        let explicitDeny = isMCPCall || request.isEnrollment || request.isProjectPermission || request.isChannelDelegation
        VStack(alignment: .leading, spacing: 0) {
            NeedsRow(title: ActionRequests.title(request)) {}
            if explicitDeny {
                Text(verbatim: isMCPCall ? request.detail ?? "" : ActionRequests.card(request))
                    .font(.footnote.monospaced()).textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.top, Theme.space8)
            } else {
                ReplyCard(text: ActionRequests.card(request)).padding(.top, Theme.space8)
            }
            QuickReplies(options: [(approve, true), (explicitDeny ? "Deny" : StopRequests.notNow, false)],
                         busy: answering, pick: answer)
                .padding(.top, Theme.space16)
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("actionAsk-\(request.id)")
    }
}

private struct ProjectReviewRows: View {
    let review: ActionRequest
    let answering: Bool
    let answer: (Bool, String?) async -> Void
    @State private var remember: String?

    var body: some View {
        VStack(alignment: .leading, spacing: Theme.space8) {
            NeedsRow(title: ActionRequests.title(review)) {}
            Text(verbatim: ActionRequests.card(review))
                .font(.footnote)
                .fixedSize(horizontal: false, vertical: true)
            if let members = review.members, !members.isEmpty {
                ForEach(members) { action in
                    Text(verbatim: "\(action.tool) \(action.target)")
                        .font(.footnote.monospaced())
                        .textSelection(.enabled)
                }
                Picker("Remember a read", selection: $remember) {
                    Text("None").tag(String?.none)
                    ForEach(members) { action in
                        Text(verbatim: action.target).tag(Optional(action.id))
                    }
                }
                .accessibilityIdentifier("project-review-remember")
                if let expiry = ServerTime.parse(review.expires) {
                    Text("Remembered reads expire when the task ends or at \(expiry.formatted(date: .abbreviated, time: .shortened)).")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
                QuickReplies(options: [(members.count == 1 ? "Allow read" : "Allow all reads", true),
                                       (members.count == 1 ? "Deny read" : "Deny all reads", false)],
                             busy: answering) { allow in
                    await answer(allow, allow ? remember : nil)
                }
                .padding(.top, Theme.space8)
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("actionAsk-\(review.id)")
    }
}

// MARK: - Rows

/// The thin curve that ties a tag or a needs row to the card under it: up
/// from 4 pt above the card, curving (r ≈ 10) right towards the row
/// (chat.md §3.5, §3.7). `height` runs from the row's middle to the curve's
/// foot.
private struct Thread: View {
    let color: Color
    let height: CGFloat
    /// From the vertical stroke to where the curve ends.
    static let reach: CGFloat = 10

    var body: some View {
        Path { p in
            p.move(to: CGPoint(x: 1, y: height))
            p.addLine(to: CGPoint(x: 1, y: Self.reach))
            p.addQuadCurve(to: CGPoint(x: 1 + Self.reach, y: 1), control: CGPoint(x: 1, y: 1))
        }
        .stroke(color, style: StrokeStyle(lineWidth: 2, lineCap: .round))
        .frame(width: Self.reach + 2, height: height)
        .allowsHitTesting(false)
    }
}

/// "▣ #infra ›" over the work main routed to a channel (chat.md §3.5).
private struct ChannelTag: View {
    let name: String
    let action: () -> Void
    /// The pill's leading edge at x = 47; the hook's stroke at x ≈ 34.
    static let inset: CGFloat = 47 - Theme.marginScreen
    static let hookX: CGFloat = 34 - Theme.marginScreen - 1
    static let height: CGFloat = 24

    var body: some View {
        Button(action: action) {
            HStack(spacing: 0) {
                Image(systemName: "checkmark.square.fill")
                    .font(.system(size: 12))
                    .foregroundStyle(Theme.accentBright)
                    .padding(.trailing, Theme.space8)
                Text("#" + name).typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary)
                    .lineLimit(1)
                Image(systemName: "chevron.right")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(Theme.textTertiary)
                    .padding(.leading, 11)
            }
            .padding(.leading, 10).padding(.trailing, 14)
            .frame(height: Self.height)
            .overlay(Capsule().strokeBorder(Theme.accent.opacity(0.2), lineWidth: 1))
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .padding(.leading, Self.inset)
        // From the pill's middle down to 4 pt above the card (7 below the pill).
        .overlay(alignment: .bottomLeading) {
            Thread(color: Theme.accent, height: Self.height / 2 + 3).offset(x: Self.hookX, y: 3)
        }
        .accessibilityIdentifier("channelTag")
    }
}

/// "◯ <title> · Needs input" over a waiting session's card (chat.md §3.7).
private struct NeedsRow: View {
    let title: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 0) {
                Image(systemName: "bubble.left").font(.system(size: 12)).padding(.trailing, 7)
                Text(title).lineLimit(1).truncationMode(.middle)
                Text(" · Needs input").lineLimit(1).fixedSize()
                Spacer(minLength: 0)
            }
            .typeStyle(Typography.footnote)
            .foregroundStyle(Theme.textSecondary)
            .padding(.leading, 50 - Theme.marginScreen)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .overlay(alignment: .bottomLeading) {
            // From the row's middle to 4 pt above the card (8 below the row).
            Thread(color: Theme.separatorStrong, height: 12).offset(x: ChannelTag.hookX, y: 4)
        }
        .accessibilityIdentifier("needsRow")
    }
}

/// "◁ Sent to <agent> · <title> ›" (chat.md §3.6): opens message Details.
private struct SentRowView: View {
    let agent: String
    let title: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 0) {
                Image(systemName: "paperplane").font(.system(size: 13)).foregroundStyle(Theme.textSecondary)
                    .padding(.trailing, 10.7)
                Text("Sent to \(agent) · ").foregroundStyle(Theme.textSecondary).layoutPriority(1)
                Text(title).fontWeight(.semibold).foregroundStyle(Theme.textPrimary).lineLimit(1)
                Image(systemName: "chevron.right").font(.system(size: 11, weight: .medium))
                    .foregroundStyle(Theme.textSecondary).padding(.leading, Theme.space12)
                Spacer(minLength: 0)
            }
            .typeStyle(Typography.callout)
            .padding(.leading, 1)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("sentRow")
    }
}

/// The composer stays outside the scroll view. Both chat and the task page
/// follow layout changes until the reader scrolls back (TN-512).
struct ChatScroll<Content: View>: View {
    var enabled = true
    var topInset: CGFloat = 0
    var scrollsUnderHeader = true
    @ViewBuilder let content: Content
    @State private var follow = ChatScrollFollow()

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                content
                Color.clear.frame(height: Theme.space16).id("bottom")
            }
            .safeAreaPadding(.top, topInset)
            .onChange(of: enabled) { _, active in
                if active {
                    follow.jumpToLatest()
                    proxy.scrollTo("bottom", anchor: .bottom)
                }
            }
            .scrollIndicators(.hidden)
            .defaultScrollAnchor(enabled ? .bottom : nil, for: .initialOffset)
            .defaultScrollAnchor(enabled ? .bottom : nil, for: .alignment)
            .onScrollPhaseChange { old, phase, context in
                // A reply may have grown during the animated jump.
                if old == .animating, phase == .idle, follow.following,
                   context.geometry.contentSize.height - context.geometry.visibleRect.maxY > 1 {
                    proxy.scrollTo("bottom", anchor: .bottom)
                }
            }
            .onScrollGeometryChange(for: ChatScrollFollow.Geometry.self) { g in
                // visibleRect accounts for the header inset. The composer
                // is a sibling and already reduces the visible height.
                ChatScrollFollow.Geometry(
                    gap: g.contentSize.height - g.visibleRect.maxY,
                    contentHeight: g.contentSize.height,
                    containerHeight: g.containerSize.height,
                    topInset: g.contentInsets.top,
                    bottomInset: g.contentInsets.bottom
                )
            } action: { old, now in
                if enabled && follow.update(from: old, to: now) {
                    proxy.scrollTo("bottom", anchor: .bottom)
                }
            }
            .scrollsUnderTopBarOnly(scrollsUnderHeader)
            .overlay(alignment: .bottomTrailing) {
                if enabled && !follow.following {
                    ScrollToLatest {
                        follow.jumpToLatest()
                        withAnimation(Motion.panel.animation) { proxy.scrollTo("bottom", anchor: .bottom) }
                    }
                    .padding(.trailing, Theme.marginScreen).padding(.bottom, 13)
                    .transition(.opacity.combined(with: .scale(scale: 0.9)))
                }
            }
            .animation(Motion.fade, value: follow.following)
        }
    }
}

/// The ↓ button: a 40 pt glass circle (chat.md §3.11).
private struct ScrollToLatest: View {
    let action: () -> Void
    static let size: CGFloat = 40

    var body: some View {
        Button(action: action) {
            Image(systemName: "arrow.down")
                .font(.system(size: 15, weight: .medium))
                .foregroundStyle(Theme.iconPrimary)
                .frame(width: Self.size, height: Self.size)
                .chatGlass(Circle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Scroll to the latest")
        .accessibilityIdentifier("scrollToLatest")
    }
}

extension View {
    /// Liquid Glass on iOS 26 (interactive: it grows when pressed); the
    /// hand-drawn veil before it.
    @ViewBuilder func chatGlass<S: Shape>(_ shape: S) -> some View {
        if #available(iOS 26, *) {
            glassEffect(.regular.interactive(), in: shape)
        } else {
            background(shape.fill(Theme.glassFill))
        }
    }
}

// MARK: - Bubbles and cards

/// The ılı glyph that starts a message spoken in voice mode.
private func voiceGlyph() -> Text {
    Text(Image(systemName: "waveform")).font(.system(size: 11, weight: .semibold))
        .foregroundStyle(Theme.textPrimary.opacity(0.7))
}

/// What Luiz sent: a bubble tinted with the channel's colour on the right,
/// flush with the cards, at most 323 pt wide (chat.md §3.4). In a run the
/// trailing corners that face each other are `radiusBubbleJoin`.
struct UserBubble: View {
    let text: String
    var fill: Color = Theme.bubbleUserMain
    var voice = false
    var joinAbove = false
    var joinBelow = false
    static let maxWidth: CGFloat = 323

    var body: some View {
        HStack(spacing: 0) {
            Spacer(minLength: 370 - Self.maxWidth)
            content
                .typeStyle(Typography.body)
                .foregroundStyle(Theme.textPrimary)
                .padding(.horizontal, Theme.cardPadH).padding(.vertical, Theme.cardPadV)
                .background {
                    GeometryReader { g in
                        let r = min(Theme.radiusCard, g.size.height / 2)
                        UnevenRoundedRectangle(
                            topLeadingRadius: r,
                            bottomLeadingRadius: r,
                            bottomTrailingRadius: joinBelow ? Theme.radiusBubbleJoin : r,
                            topTrailingRadius: joinAbove ? Theme.radiusBubbleJoin : r,
                            style: .continuous)
                            .fill(fill)
                    }
                }
                .textSelection(.enabled)
        }
    }

    private var content: Text {
        voice ? Text("\(voiceGlyph())\u{2002}\(text)") : Text(text)
    }
}

/// A reply: a dark card of Markdown (paragraphs, bullets, bold, inline
/// code, links) that hugs its text, at most the column's 370 pt (chat.md
/// §3.2). Links to a session get the ◯ icon and a status dot (§3.3).
struct ReplyCard: View {
    let text: String
    var voice = false
    @Environment(\.chatSessions) private var sessions

    var showSpeech = false

    var body: some View {
        let groups = Self.groups(text)
        VStack(alignment: .leading, spacing: Typography.bodyParagraphGap) {
            ForEach(Array(groups.enumerated()), id: \.offset) { index, group in
                if group.first?.visual == true && showSpeech {
                    VStack(alignment: .leading, spacing: 8) {
                        Label("On screen only", systemImage: "eye")
                            .typeStyle(Typography.caption)
                            .foregroundStyle(Theme.textSecondary)
                        content(group, first: false)
                    }
                    .padding(10)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Theme.cardGrouped, in: RoundedRectangle(cornerRadius: Theme.radiusTile))
                } else {
                    content(group, first: index == 0)
                }
            }
        }
        .typeStyle(Typography.body)
        .foregroundStyle(Theme.textPrimary)
        .tint(Theme.link)
        .padding(.horizontal, Theme.cardPadH).padding(.vertical, Theme.cardPadV)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous))
        .textSelection(.enabled)
    }

    private func content(_ group: [Block], first: Bool) -> some View {
        ForEach(Array(group.enumerated()), id: \.offset) { i, b in
            block(b, first: first && i == 0)
        }
    }

    enum Block: Equatable {
        case para(String), bullet(String), numbered(String), code(String), heading(String), table([[String]])

        var visual: Bool {
            if case .para = self { return false }
            return true
        }
    }

    static func groups(_ text: String) -> [[Block]] {
        var groups: [[Block]] = []
        for block in blocks(text) {
            if groups.last?.first?.visual != block.visual { groups.append([]) }
            groups[groups.count - 1].append(block)
        }
        return groups
    }

    static func cells(_ line: String) -> [String] {
        var row = line[...]
        if row.first == "|" { row = row.dropFirst() }
        if row.last == "|" { row = row.dropLast() }
        return row.components(separatedBy: "|").map { $0.trimmingCharacters(in: .whitespaces) }
    }

    // Keep the screen-only boundaries aligned with plainChannelSpeech on the server.
    static func blocks(_ text: String) -> [Block] {
        var out: [Block] = []
        var para: [String] = []
        let raw = text.components(separatedBy: "\n")
        let lines = raw.map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
        var log = false
        var list = false
        func flush() {
            if !para.isEmpty { out.append(.para(para.joined(separator: "\n"))); para = [] }
        }
        var i = 0
        while i < lines.count {
            let line = lines[i]
            let original = raw[i]
            i += 1
            if line.hasPrefix("```") || line.hasPrefix("~~~") {
                flush()
                list = false
                log = false
                let fence = line.prefix(while: { $0 == line.first })
                let start = i
                while i < lines.count && !(lines[i].hasPrefix(fence) && lines[i].allSatisfy({ $0 == fence.first })) { i += 1 }
                out.append(.code(raw[start..<i].joined(separator: "\n")))
                if i < lines.count { i += 1 }
            } else if let match = line.prefixMatch(of: /^#{1,6}\s+/) {
                flush()
                list = false
                let title = String(line[match.range.upperBound...])
                log = ["build log", "logs", "log"].contains(title.lowercased())
                out.append(.heading(title))
            } else if line.isEmpty {
                flush()
            } else if log {
                let start = i - 1
                while i < lines.count && !lines[i].isEmpty && lines[i].prefixMatch(of: /^(#{1,6}\s+|```|~~~)/) == nil {
                    i += 1
                }
                out.append(.code(raw[start..<i].joined(separator: "\n")))
                log = false
            } else if line.contains("|"), i < lines.count,
                      lines[i].wholeMatch(of: /\|?\s*:?[-]+:?\s*(\|\s*:?[-]+:?\s*)+\|?/) != nil {
                flush()
                list = false
                var rows = [cells(line)]
                i += 1
                while i < lines.count && lines[i].contains("|") {
                    rows.append(cells(lines[i]))
                    i += 1
                }
                out.append(.table(rows))
            } else if let match = line.prefixMatch(of: /^([-+*•]|[0-9]+[.)])\s+/) {
                flush()
                list = true
                out.append(line.first?.isNumber == true ? .numbered(line) : .bullet(String(line[match.range.upperBound...])))
            } else if list && (original.hasPrefix("  ") || original.hasPrefix("\t")) {
                out.append(.numbered(line))
            } else {
                list = false
                para.append(line)
            }
        }
        flush()
        return out
    }

    private func table(_ rows: [[String]]) -> some View {
        ScrollView(.horizontal) {
            Grid(alignment: .topLeading, horizontalSpacing: 16, verticalSpacing: 6) {
                ForEach(Array(rows.enumerated()), id: \.offset) { r, row in
                    GridRow {
                        ForEach(Array(row.enumerated()), id: \.offset) { _, cell in
                            Self.prose(cell, style: r == 0 ? Typography.calloutEmphasis : Typography.callout, sessions: sessions)
                                .frame(maxWidth: 240, alignment: .leading)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    if r == 0 { Divider().gridCellUnsizedAxes(.horizontal) }
                }
            }
        }
    }

    @ViewBuilder private func block(_ b: Block, first: Bool) -> some View {
        let lead: Text? = first && voice ? voiceGlyph() : nil
        switch b {
        case .para(let s): Self.prose(s, style: Typography.body, sessions: sessions, lead: lead)
        case .heading(let s): Self.prose(s, style: Typography.bodyStrong, sessions: sessions, lead: lead)
        case .table(let rows): table(rows)
        case .numbered(let s): Self.prose(s, style: Typography.body, sessions: sessions)
        case .bullet(let s):
            HStack(alignment: .firstTextBaseline, spacing: 0) {
                Text("•").frame(width: 18, alignment: .leading).padding(.leading, 3)
                Self.prose(s, style: Typography.body, sessions: sessions, lead: lead)
            }
        case .code(let s):
            Text(s)
                .font(Typography.monoCode.font)
                .lineSpacing(Typography.monoCode.lineSpacing)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(10)
                .background(Theme.cardGrouped, in: RoundedRectangle(cornerRadius: Theme.radiusTile, style: .continuous))
        }
    }

    /// One paragraph as Text: inline Markdown at `style`, and each session
    /// link with its ◯ icon before it and its status dot after it.
    static func prose(_ s: String, style: TypeStyle, sessions: ChatSessions = ChatSessions(), lead: Text? = nil,
                      mono: TypeStyle = Typography.monoChat, iconScale: CGFloat = 1) -> Text {
        let a = inline(s, style: style, mono: mono)
        var out = lead.map { Text("\($0)\u{2002}") } ?? Text("")
        var lastLink: URL?
        for run in a.runs {
            let piece = Text(AttributedString(a[run.range]))
            let text = String(a[run.range].characters)
            if let url = run.link, url != lastLink, let session = sessions.session(url: url, text: text) {
                var linked = AttributedString(a[run.range])
                if let u = ChatSessions.url(session.id) { linked.link = u }
                let icon = Text(Image(systemName: "bubble.left"))
                    .font(.system(size: 12.3 * iconScale)).foregroundStyle(Theme.link)
                out = Text("\(out)\(icon)\u{2009}\(Text(linked))")
                if let dot = linkDot(session) {
                    let disc = Text(Image(systemName: "circle.fill"))
                        .font(.system(size: Theme.sizeBadge * 0.79 * iconScale)).foregroundStyle(dot)
                        .baselineOffset(1.5 * iconScale)
                    out = Text("\(out)\u{2009}\(disc)")
                }
            } else {
                out = Text("\(out)\(piece)")
            }
            lastLink = run.link
        }
        return out
    }

    /// The link's dot: waiting is the needs-you orange, working is `running`.
    static func linkDot(_ s: AgentSession) -> Color? {
        switch s.status {
        case "waiting": Theme.accentDot
        case "busy", "running", "starting": Theme.running
        default: nil
        }
    }

    static func inline(_ s: String, style: TypeStyle = Typography.body, mono: TypeStyle = Typography.monoChat) -> AttributedString {
        var a = (try? AttributedString(markdown: s, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)))
            ?? AttributedString(s)
        for run in a.runs {
            if run.link != nil {
                a[run.range].foregroundColor = Theme.link
                a[run.range].underlineStyle = Text.LineStyle(pattern: .solid, color: Theme.link.opacity(Theme.linkUnderlineOpacity))
            }
            if run.inlinePresentationIntent?.contains(.code) == true {
                a[run.range].font = mono.font
                a[run.range].backgroundColor = Theme.cardGrouped
            }
            if run.inlinePresentationIntent?.contains(.stronglyEmphasized) == true {
                a[run.range].font = Font.system(size: style.size, weight: .semibold)
            }
        }
        return a
    }
}

/// A channel's answer in the main chat (TN-492): the full reply card while
/// open, one line of it while folded; tapping a folded card opens it.
struct AnswerCard: View {
    let text: String
    let open: Bool
    let toggle: () -> Void

    var body: some View {
        Group {
            if open {
                ReplyCard(text: text, showSpeech: true)
            } else {
                Button(action: toggle) {
                    HStack(spacing: Theme.space8) {
                        Text(Self.folded(text))
                            .typeStyle(Typography.body)
                            .foregroundStyle(Theme.textSecondary)
                            .lineLimit(1)
                            .truncationMode(.tail)
                        Spacer(minLength: 0)
                        Image(systemName: "chevron.down")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(Theme.textTertiary)
                    }
                    .padding(.horizontal, Theme.cardPadH).padding(.vertical, Theme.space12)
                    .background(Theme.card, in: RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous))
                    .contentShape(RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous))
                }
                .buttonStyle(.plain)
                .accessibilityHint("Shows the whole answer")
            }
        }
        .accessibilityValue(open ? "open" : "folded")
    }

    /// The folded line: the answer's first line, without Markdown marks.
    nonisolated static func folded(_ text: String) -> String {
        let first = text.split(separator: "\n").first.map(String.init) ?? text
        let plain = (try? AttributedString(markdown: first, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)))
            .map { String($0.characters) } ?? first
        return plain.trimmingCharacters(in: .whitespaces)
    }
}

/// "↳ Push and deploy" "↳ Not yet": answers in one tap (chat.md §3.8).
struct QuickReplies: View {
    let options: [(String, Bool)]
    let busy: Bool
    let pick: (Bool) async -> Void

    var body: some View {
        HStack(spacing: Theme.gapChips) {
            ForEach(options, id: \.0) { title, value in
                Button { Task { await pick(value) } } label: {
                    HStack(spacing: Theme.space8) {
                        Image(systemName: "arrow.turn.down.right").font(.system(size: 12, weight: .medium))
                        Text(title).typeStyle(Typography.calloutEmphasis)
                    }
                    .foregroundStyle(Theme.textPrimary)
                    .padding(.leading, 18).padding(.trailing, 17)
                    .frame(height: Theme.sizeSmallButton)
                    .background(Capsule().fill(Theme.chip))
                    .overlay(Capsule().strokeBorder(Theme.chipStroke, lineWidth: 1))
                    .contentShape(Capsule())
                }
                .buttonStyle(GrowPress())
                .accessibilityIdentifier("quickReply-\(title)")
            }
        }
        .disabled(busy)
        .opacity(busy ? 0.5 : 1)
    }
}

/// `motion.press` by hand: down ease-out to `Motion.press.scale` with a
/// light veil, up on its spring. It grows; it never shrinks.
struct GrowPress: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .overlay(Capsule().fill(.white.opacity(configuration.isPressed ? Motion.press.overlay : 0)).allowsHitTesting(false))
            .scaleEffect(configuration.isPressed ? Motion.press.scale : 1)
            .animation(configuration.isPressed ? Motion.press.down : Motion.press.up.animation, value: configuration.isPressed)
    }
}

// MARK: - Message Details

/// A "Sent to" row, as the Details sheet needs it.
struct SentRow: Identifiable, Equatable {
    let agent: String
    let title: String
    let session: String
    let detail: SentDetail
    var id: String { session + (detail.date?.description ?? "") + detail.text }
}

/// The message Details sheet (session-native.md §3.12): × and "Details",
/// the session's title, the message as sent, where and when, and Open
/// session. Context sharing and "Ask before messaging" need the native
/// backend and are left out.
struct MessageDetailsSheet: View {
    let row: SentRow
    let openSession: () -> Void
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                ZStack {
                    Text("Details").typeStyle(Typography.headline).foregroundStyle(Theme.textOnSheetTitle)
                    HStack {
                        Button { dismiss() } label: {
                            Image(systemName: "xmark").font(.system(size: 15, weight: .semibold))
                                .foregroundStyle(Theme.iconPrimary)
                                .frame(width: Theme.sizeSheetButton, height: Theme.sizeSheetButton)
                                .background(Theme.buttonFill, in: Circle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Close")
                        Spacer()
                    }
                }
                .padding(.top, 22)
                Text(row.title).typeStyle(Typography.title).foregroundStyle(Theme.textPrimary)
                    .padding(.top, 20)
                if !row.detail.text.isEmpty {
                    Text(row.detail.text)
                        .typeStyle(Typography.callout)
                        .foregroundStyle(Theme.textPrimary)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, Theme.space8).padding(.vertical, 10)
                        .background(Theme.sheetCard, in: RoundedRectangle(cornerRadius: Theme.radiusThumb, style: .continuous))
                        .textSelection(.enabled)
                        .padding(.top, Theme.space16)
                }
                Text(meta).typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary)
                    .padding(.top, 11)
                Rectangle().fill(Theme.separator).frame(height: 1).padding(.top, Theme.space24)
                Button(action: openSession) {
                    Text("Open session")
                        .font(.system(size: Typography.bodyLarge.size, weight: .medium))
                        .foregroundStyle(Theme.iconOnLight)
                        .frame(maxWidth: .infinity)
                        .frame(height: Theme.sizeOpenButton)
                        .background(Theme.onLight, in: Capsule())
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("openSession")
                .padding(.top, Theme.space24)
            }
            .padding(.horizontal, Theme.marginInSheet)
            .padding(.bottom, 40)
        }
        .presentationDetents([.medium, .large])
        .presentationBackground(Theme.sheet)
        .presentationDragIndicator(.visible)
        .accessibilityIdentifier("messageDetails")
    }

    private var meta: String {
        var parts: [String] = []
        if !row.detail.folder.isEmpty { parts.append(row.detail.folder) }
        parts.append("Sent to \(row.agent)")
        if let d = row.detail.date { parts.append("Sent \(d.formatted(date: .omitted, time: .shortened))") }
        return parts.joined(separator: " · ")
    }
}

// MARK: - The channel pill's menu

struct ChannelPillMenu<Label: View>: View {
    let api: API
    let channel: Channel
    @ViewBuilder let label: () -> Label

    @State private var fresh: Channel?
    @State private var revision = 0
    @State private var working = false
    @State private var confirmMerge = false
    @State private var confirmClose = false
    @State private var closing: Channel?
    private struct SessionChoice: Identifiable {
        let channel: Channel
        let switching: Bool
        var id: String { channel.id }
    }

    @State private var starting: SessionChoice?
    @State private var result: ChannelOpResult?

    private var c: Channel {
        if let fresh, fresh.id == channel.id { return fresh }
        return channel
    }
    private var canMerge: Bool { !(c.branch ?? "").isEmpty }

    var body: some View {
        Menu {
            if canMerge {
                Button { confirmMerge = true } label: {
                    SwiftUI.Label("Merge into \(c.folder)", systemImage: "arrow.triangle.merge")
                }
                .accessibilityIdentifier("channelMerge")
            }
            if c.canStartNewSession {
                Button { starting = SessionChoice(channel: c, switching: true) } label: {
                    SwiftUI.Label("Switch harness", systemImage: "arrow.left.arrow.right")
                }
                .accessibilityIdentifier("channelMenuSwitchHarness")
                Button { starting = SessionChoice(channel: c, switching: false) } label: {
                    SwiftUI.Label("New session", systemImage: "plus")
                }
                .accessibilityIdentifier("channelMenuNewSession")
            }
            if c.liveSessionID != nil {
                Button(role: .destructive) {
                    closing = c
                    confirmClose = true
                } label: {
                    SwiftUI.Label(closeLabel(c), systemImage: c.sessionNeedsStop ? "stop.fill" : "xmark")
                }
                .accessibilityIdentifier(c.sessionNeedsStop ? "channelMenuStop" : "channelMenuCloseSession")
            }
            if !canMerge && !c.canStartNewSession && c.liveSessionID == nil {
                Text("No session actions available")
            }
        } label: {
            label()
        }
        .disabled(working)
        .confirmationDialog("Merge #\(c.name) into \(c.folder)?", isPresented: $confirmMerge, titleVisibility: .visible) {
            Button("Merge") { merge(c) }
        } message: {
            Text("Its branch is merged into the folder's current branch. Nothing is pushed.")
        }
        .confirmationDialog(closing.map { closeLabel($0) + "?" } ?? "Close session?",
                            isPresented: $confirmClose, titleVisibility: .visible, presenting: closing) { target in
            Button(closeLabel(target), role: .destructive) { close(target) }
        } message: { target in
            if target.sessionNeedsStop {
                Text("The session ends and any running task fails. Queued tasks can start another session.")
            } else {
                Text("The next task in #\(target.name) can start a new session.")
            }
        }
        .sheet(item: $starting) { target in
            ChannelSessionPicker(api: api, channel: target.channel, switching: target.switching, started: publish)
        }
        .alert(item: $result) { r in
            Alert(title: Text(r.title), message: Text(r.message))
        }
        .task(id: channel.id) {
            await poll(every: 5) {
                guard !working else { return }
                let observedRevision = revision
                guard let updated = try? await api.channel(channel.id),
                      !Task.isCancelled, !working, observedRevision == revision else { return }
                fresh = updated
            }
        }
    }

    private func closeLabel(_ target: Channel) -> String {
        target.sessionNeedsStop ? "Stop" : "Close session"
    }

    private func publish(_ updated: Channel) {
        revision += 1
        fresh = updated
        NotificationCenter.default.post(name: .channelSessionChanged, object: updated)
    }

    private func merge(_ target: Channel) {
        working = true
        Task {
            defer { working = false }
            do {
                let output = try await api.channelOp(target.id, "merge")
                let message = output.flatMap { $0.isEmpty ? nil : $0 } ?? "#\(target.name) is merged into \(target.folder)."
                result = ChannelOpResult(title: "Merged", message: message)
                if let updated = try? await api.channel(target.id) {
                    fresh = updated
                }
            } catch {
                result = ChannelOpResult(title: "Can't merge", message: error.localizedDescription)
            }
        }
    }

    private func close(_ target: Channel) {
        guard let session = target.liveSessionID else { return }
        working = true
        Task {
            defer { working = false }
            do {
                let current = try await api.channel(target.id)
                guard current.liveSessionID == session, !current.sessionNeedsStop || target.sessionNeedsStop else {
                    publish(current)
                    result = ChannelOpResult(title: "Session changed", message: "Open the channel menu again to review the current session.")
                    return
                }
                try await api.stopChannelSession(target.id, session: session, idle: !target.sessionNeedsStop)
            } catch {
                let title = target.sessionNeedsStop ? "Can't stop" : "Can't close session"
                result = ChannelOpResult(title: title, message: error.localizedDescription)
                return
            }
            do {
                publish(try await api.channel(target.id))
            } catch {
                result = ChannelOpResult(title: "Session closed", message: "Couldn't refresh #\(target.name). \(error.localizedDescription)")
            }
        }
    }
}

struct ChannelOpResult: Identifiable {
    let title: String
    let message: String
    var id: String { title + message }
}

// MARK: - Sample channel

/// SB_CHANNEL=demo: a channel with sample tasks, to see the channel chat
/// when the server has none. Built by the same ChatBuilder as real ones.
enum ChatDemo {
    static let channel: Channel = try! JSONDecoder().decode(Channel.self, from: Data("""
    {"id":"demo","name":"dednets","repo":"/work/dednets","dir":"/work/dednets","agent":"opencode",
     "status":"waiting","queued":0}
    """.utf8))

    static let sessions: [String: AgentSession] = {
        let list: [AgentSession] = try! JSONDecoder().decode([AgentSession].self, from: Data("""
        [{"id":"demo-w1","agent":"opencode","dir":"/work/dednets","status":"waiting","prompt":"permission",
          "title":"Connect forge to the DedNets console MCP","channel":"demo",
          "prompt_text":"⏺ The OAuth sign-in build is ready on fn-oauth.\\n────────\\n Bash command\\n git push origin fn-oauth:main\\n Do you want to proceed?\\n ❯ 1. Yes\\n   2. No"},
         {"id":"demo-w0","agent":"opencode","dir":"/work/dednets","status":"idle",
          "title":"Read-only token for the console","channel":"demo"}]
        """.utf8))
        return Dictionary(uniqueKeysWithValues: list.map { ($0.id, $0) })
    }()

    /// SB_SAMPLE_FLOAT=1: a waiting and a working session float over the
    /// chat, with sample previews (screenshots; nothing is sent).
    static let floating = ProcessInfo.processInfo.environment["SB_SAMPLE_FLOAT"] == "1"

    static var floatWorkers: [AgentSession] {
        let started = ISO8601DateFormatter().string(from: Date().addingTimeInterval(-252))
        return try! JSONDecoder().decode([AgentSession].self, from: Data("""
        [{"id":"demo-f1","agent":"opencode","dir":"/work/dednets-mono","status":"waiting","prompt":"permission",
          "title":"DedNets-mono MCP web conversion",
          "prompt_text":"Something I found: the repo has an old repository-level `DEPLOY_SSH_KEY`.\\n────\\nShould I delete it?\\n❯ 1. Yes\\n  2. No"},
         {"id":"demo-f2","agent":"opencode","dir":"/work/switchboard","status":"busy","active_at":"\(started)",
          "title":"Switchboard server foundation"}]
        """.utf8))
    }

    static func floatPreview(_ id: String) -> CardPreview {
        .prose(id == "demo-f1" ? [
            PreviewItem(kind: .reply, text: "GitHub release workflow has no runner and will stay queued."),
            PreviewItem(kind: .reply, text: "**Something I found:** the repo has an old repository-level `DEPLOY_SSH_KEY`, set on 2026-08-23. A workflow on any branch can read a repository-level secret, and the workflow's own notes say it must be deleted. It's probably the root key. I haven't touched it."),
            PreviewItem(kind: .summary, text: "Should I delete the old repository-level `DEPLOY_SSH_KEY` secret from the dednets-mono repo?"),
        ] : [
            PreviewItem(kind: .user, text: "Start as soon as the design docs agree."),
            PreviewItem(kind: .reply, text: "One agent is finishing that now. Then one small step puts the new colours and sizes into the app, and five areas get rebuilt in parallel: navigation, chat, the input bar with voice, tasks, and sessions."),
            PreviewItem(kind: .reply, text: "**One question.** I got a short \"Yes, please\" from you, but not the message it answered, so I haven't acted on it."),
        ])
    }

    static var tasks: [ChatTask] {
        let now = Date()
        func at(_ minutes: Double) -> String { ISO8601DateFormatter().string(from: now.addingTimeInterval(-minutes * 60)) }
        return [
            ChatTask(id: "d1", session: "demo-w0", text: "Just did it myself", status: "done",
                     reply: "Nice, thanks for setting it up. Did forge's Test list the 16 read-only tools, and did a hosts list come back? If anything failed, send me the error and I'll dig in.",
                     created: at(30), channel: "demo"),
            ChatTask(id: "d2", session: "demo-w0", text: "Yeah, all tools work properly explained, so it's working.", status: "done",
                     reply: "Great, forge is now reading from the console in production. The OAuth sign-in build for forge's connectors is still going, and I'll check with you before anything is pushed.",
                     created: at(20), channel: "demo", voice: true),
            ChatTask(id: "d2b", session: "demo-w0", text: "Sounds good.", status: "done",
                     reply: "Sorry, I only caught the start of that.",
                     created: at(19), channel: "demo"),
            ChatTask(id: "d3", session: "demo-w1", text: "", status: "waiting",
                     reply: "OAuth sign-in for forge's MCP connectors is built and ready. Pushing it to forge's main needs your yes, because that deploys forge.thenets.org right away.\n\nAll checks pass except two older Go tests that can't run on that machine. Details are on [Connect forge to the DedNets console MCP](https://forge.thenets.org). Should I push it?",
                     created: at(5), channel: "demo", origin: "event"),
        ]
    }
}

extension ChatDemo {
    /// SB_MAIN_DEMO=waiting|answers|summary|newer: the main chat of the
    /// 2026-12-13 08:15 call (TN-492), at each step: both channels working;
    /// both answers in; main's spoken summary; a newer message of his.
    /// SB_MAIN_DEMO=turn: one spoken question and reply with no channel dispatch.
    /// SB_MAIN_DEMO=long: a chat longer than the screen (TN-498).
    static let answersStage: String? = {
        #if DEBUG
        ProcessInfo.processInfo.environment["SB_MAIN_DEMO"].flatMap { $0.isEmpty ? nil : $0 }
        #else
        nil
        #endif
    }()

    #if DEBUG
    static let pendingApprovals = [
        ActionRequest(id: "enroll-example", kind: "machine.enroll", target: "lab",
                      label: "lab", title: "Enroll lab for SSH?", detail: "Account dev@lab, port 22",
                      why: nil, asked: nil),
        ActionRequest(id: "archive-example", kind: "channel.archive", target: "docs",
                      label: "#docs", title: "Archive #docs?", detail: nil,
                      why: nil, asked: nil)
    ]

    static let projectReview = ActionRequest(
        id: "review-example", kind: "worker.permission.review", target: "t-example",
        label: "Docs", title: "Allow 2 project file reads?", detail: "Project example · Worker Docs · Task t-example",
        why: "This project task requests your approval to read the listed files.", asked: nil,
        members: [ProjectReviewAction(id: "r-one", tool: "read", target: "docs/setup.md"),
                  ProjectReviewAction(id: "r-two", tool: "read", target: "docs/usage.md")],
        expires: ISO8601DateFormatter().string(from: Date().addingTimeInterval(1800))
    )

    static func arrivals(_ count: Int) -> [ChatLine] {
        var rows = answers("long")
        if count > 0 {
            rows.append(.user(id: "question", text: "Build status?", voice: true))
            rows.append(.card(id: "build", text: count == 1 ? "Build finished" : "Build finished\n\nTests passed", voice: true))
        }
        if count > 2 {
            rows.append(.card(id: "later", text: "Deployment finished", voice: false))
        }
        return rows
    }
    #endif

    static func answers(_ stage: String) -> [ChatLine] {
        let now = Date()
        func at(_ s: Double) -> String { ISO8601DateFormatter().string(from: now.addingTimeInterval(s - 120)) }
        if stage == "turn" {
            let turn = ChatTask(id: "t2b6fbe", session: "main", text: "Which project?", status: "done",
                                reply: "DedOTP.", voice: true)
            return ChatBuilder.main(tasks: [turn], routed: [], channels: [:], sessions: [:])
        }
        if stage == "long" {
            // TN-498: a chat longer than the screen, to scroll up in.
            let tasks = (0..<14).map { i in
                ChatTask(id: "l\(i)", session: "main", text: "Message \(i): what is the state of the build on vita?",
                         status: "done", reply: "Reply \(i): the build on vita is green, and the tests passed on the simulator.",
                         created: at(Double(i) * 5), voice: true)
            }
            return ChatBuilder.main(tasks: tasks, routed: [], channels: [:], sessions: [:])
        }
        let answered = stage != "waiting"
        var tasks = [
            ChatTask(id: "m1", session: "main", text: "OK, I would like to know what the latest commit is on vita and atreonova.",
                     status: "done", note: "result follows: both channels reporting", created: at(0), voice: true),
        ]
        let routed = [
            ChatTask(id: "v", session: "w-vita", text: "Latest commit on the channel's branch, and is the tree clean?",
                     status: answered ? "done" : "running",
                     reply: answered ? "On branch `sb/vita`, the latest commit is `26dce8a`, by Luiz Felipe Costa on November 16th: Vita Videos session service calls startForeground before it stops itself. The tree is clean, no uncommitted changes." : nil,
                     created: at(1), channel: "cv", origin: "main"),
            ChatTask(id: "a", session: "w-atreo", text: "Latest commit on the channel's branch, and is the tree clean?",
                     status: answered ? "done" : "running",
                     reply: answered ? "On branch `sb/atreonova`, the latest commit is `6cf97dd`, by Luiz Costa on November 26th, fixing notifications parking mail after Citadel recovers. There is one uncommitted change, in `docs/palette-notes.md`." : nil,
                     created: at(2), channel: "ca", origin: "main"),
        ]
        if stage == "summary" || stage == "newer" {
            tasks.append(ChatTask(id: "m2", session: "main", text: "", status: "done",
                                  reply: "Vita's latest commit is 26dce8a from November 16th, and AtreoNova's is 6cf97dd from November 26th, with one uncommitted change.",
                                  created: at(20), voice: true))
        }
        if stage == "newer" {
            tasks.append(ChatTask(id: "m3", session: "main", text: "Thanks. Can you commit that palette note on atreonova?",
                                  status: "done", reply: "Done, it's committed on sb/atreonova.", created: at(40), voice: true))
        }
        return ChatBuilder.main(tasks: tasks, routed: routed, channels: ["cv": "vita", "ca": "atreonova"], sessions: [:])
    }
}
