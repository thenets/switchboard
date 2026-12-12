import SwiftUI

// OWNER: agent "chat" (docs/duet-ui.md). The main / channel conversation,
// with the floating "needs you" card over it and the Composer under it.
//
// After the reference recording: replies are dark cards (#202020, 20 pt
// corners, 17 pt text), Luiz's messages are deep orange bubbles on the
// right, days are split by a centered "Today", a channel's work in the
// main chat sits under a "#channel ›" tag, and in a channel each task says
// where it went ("Sent to opencode · title ›") or that it waits on him
// ("title · Needs input") with quick replies under it.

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

    var date: Date? { ServerTime.parse(created) }
    var open: Bool { status == "queued" || status == "running" || status == "waiting" }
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
}

/// One line of the conversation, in order.
enum ChatLine: Identifiable, Equatable {
    case day(String)
    case tag(id: String, channel: String, session: String?)
    case label(id: String, text: String)
    case user(id: String, text: String)
    case sent(id: String, agent: String, title: String, session: String)
    case needs(id: String, title: String, session: String?)
    case card(id: String, text: String)
    case status(id: String, text: String, busy: Bool)
    case chips(id: String, session: String, start: Bool)

    var id: String {
        switch self {
        case .day(let d): "day-\(d)"
        case .tag(let id, _, _), .label(let id, _), .user(let id, _), .sent(let id, _, _, _), .needs(let id, _, _),
             .card(let id, _), .status(let id, _, _), .chips(let id, _, _): id
        }
    }

    enum Kind { case day, tag, label, user, sent, needs, card, status, chips }
    var kind: Kind {
        switch self {
        case .day: .day
        case .tag: .tag
        case .label: .label
        case .user: .user
        case .sent: .sent
        case .needs: .needs
        case .card: .card
        case .status: .status
        case .chips: .chips
        }
    }

    /// The space above `self` when it follows `prev` (measured).
    func gap(after prev: Kind?) -> CGFloat {
        guard let prev else { return 8 }
        switch (prev, kind) {
        case (_, .day), (.day, _): return 28
        case (.card, .card), (.user, .user): return 5
        case (.tag, _), (.sent, _), (.needs, _), (.label, _): return 8
        case (.card, .chips), (.status, .chips): return 14
        case (.user, .sent): return 12
        case (.user, _), (.card, .user), (.status, .user): return 20
        default: return 26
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
    /// to channels under each channel's tag.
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
        for t in all {
            if let d = t.date {
                let label = dayLabel(d)
                if label != lastDay { out.append(.day(label)); lastDay = label }
            }
            if let ch = t.channel, !ch.isEmpty {
                out.append(.tag(id: "tag-\(t.id)", channel: channels[ch] ?? ch, session: t.session.isEmpty ? nil : t.session))
                appendAnswer(t, sessions: sessions, into: &out, waitingRow: false)
            } else {
                if !t.text.isEmpty { out.append(.user(id: "u-\(t.id)", text: t.text)) }
                appendAnswer(t, sessions: sessions, into: &out, waitingRow: false)
            }
        }
        return out
    }

    /// A channel's chat: what was sent, where it went, what came back.
    static func channel(tasks: [ChatTask], sessions: [String: AgentSession]) -> [ChatLine] {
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
            if !t.text.isEmpty { out.append(.user(id: "u-\(t.id)", text: t.text)) }
            let s = sessions[t.session]
            let waiting = t.open && (t.status == "waiting" || s?.status == "waiting")
            if !t.session.isEmpty && !waiting {
                out.append(.sent(id: "s-\(t.id)", agent: s?.agent ?? "worker",
                                 title: s?.label ?? t.session, session: t.session))
            }
            appendAnswer(t, sessions: sessions, into: &out, waitingRow: true)
        }
        return out
    }

    private static func appendAnswer(_ t: ChatTask, sessions: [String: AgentSession], into out: inout [ChatLine], waitingRow: Bool) {
        let s = sessions[t.session]
        let waiting = t.open && (t.status == "waiting" || s?.status == "waiting")
        if waiting {
            out.append(.needs(id: "n-\(t.id)", title: s?.label ?? t.session, session: t.session.isEmpty ? nil : t.session))
        }
        if let reply = t.reply, !reply.isEmpty {
            out.append(.card(id: "c-\(t.id)", text: reply))
        } else if !waiting {
            switch t.status {
            case "queued": out.append(.status(id: "st-\(t.id)", text: "Queued", busy: false))
            case "running": out.append(.status(id: "st-\(t.id)", text: "Working…", busy: true))
            case "done": break
            default: out.append(.status(id: "st-\(t.id)", text: t.note ?? t.status.capitalized, busy: false))
            }
        }
        if waiting, let s, s.status == "waiting", s.isLive {
            out.append(.chips(id: "ch-\(t.id)", session: s.id, start: s.prompt == "start"))
        }
    }
}

struct ChatScreen: View {
    let api: API
    /// nil: Everything (the main session's conversation).
    let channel: Channel?

    /// SB_CHANNEL=<name or id> (UI tests, screenshots): show that channel
    /// while Everything is selected.
    @State private var hooked: Channel?
    private static let hook = ProcessInfo.processInfo.environment["SB_CHANNEL"].flatMap { $0.isEmpty ? nil : $0 }
    private var current: Channel? { channel ?? hooked }

    @Environment(\.openRoute) private var open
    @State private var mainID: String?
    @State private var lines: [ChatLine] = []
    @State private var workers: [AgentSession] = []
    /// Workers waiting for him to let them start, and the main session
    /// itself when it waits on a prompt.
    @State private var asks: [AgentSession] = []
    /// Channels main asked to create (under "ask"), waiting for his yes.
    @State private var pendingChannels: [Channel] = []
    @State private var loaded = false
    @State private var error: String?
    @State private var answering = false
    @State private var atBottom = true

    var body: some View {
        VStack(spacing: 0) {
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        if loaded && lines.isEmpty && asks.isEmpty && pendingChannels.isEmpty {
                            Text("Nothing here yet.")
                                .font(.system(size: 15))
                                .foregroundStyle(Theme.secondary)
                                .frame(maxWidth: .infinity)
                                .padding(.top, 60)
                        }
                        ForEach(Array(lines.enumerated()), id: \.element.id) { i, line in
                            row(line)
                                .padding(.top, line.gap(after: i > 0 ? lines[i - 1].kind : nil))
                        }
                        ForEach(asks) { s in
                            askRows(s).padding(.top, 26)
                        }
                        ForEach(pendingChannels) { c in
                            channelAskRows(c).padding(.top, 26)
                        }
                        if let error {
                            Text(error).font(.footnote).foregroundStyle(.red).padding(.top, 12)
                        }
                        Color.clear.frame(height: 16).id("bottom")
                    }
                    .padding(.leading, 16).padding(.trailing, 21)
                }
                .scrollIndicators(.hidden)
                .defaultScrollAnchor(.bottom)
                .onScrollGeometryChange(for: Bool.self) { g in
                    g.contentOffset.y + g.containerSize.height >= g.contentSize.height - 40
                } action: { _, now in
                    withAnimation(.easeOut(duration: 0.2)) { atBottom = now }
                }
                .onChange(of: lines.count) {
                    if atBottom { withAnimation { proxy.scrollTo("bottom", anchor: .bottom) } }
                }
                .onChange(of: current?.id) { proxy.scrollTo("bottom", anchor: .bottom) }
                .overlay(alignment: .bottomTrailing) {
                    if !atBottom {
                        Button { withAnimation { proxy.scrollTo("bottom", anchor: .bottom) } } label: {
                            Image(systemName: "arrow.down")
                                .font(.system(size: 15, weight: .medium))
                                .foregroundStyle(Theme.text)
                                .frame(width: 36, height: 36)
                                .background(Glass(shape: Circle()))
                        }
                        .buttonStyle(Pressable())
                        .accessibilityLabel("Scroll to the latest")
                        .padding(.trailing, 14).padding(.bottom, 8)
                        .transition(.opacity.combined(with: .scale(scale: 0.8)))
                    }
                }
            }
            .overlay {
                FloatingSessions(api: api, workers: workers)
            }
            Composer(api: api, sessionID: current == nil ? mainID : nil, channelID: current?.id,
                     placeholder: current == nil ? "Message Switchboard" : "Message") {
                await load()
            }
        }
        .background(alignment: .bottom) {
            VStack(spacing: 0) {
                Theme.background
                LinearGradient(colors: [Theme.background, .black], startPoint: .top, endPoint: .bottom)
                    .frame(height: 90)
            }
        }
        .task(id: current?.id) {
            lines = []
            loaded = false
            if channel == nil, hooked == nil, let name = Self.hook {
                let all = (try? await api.channels()) ?? []
                // "*": the first channel that isn't archived.
                hooked = name == "demo" ? ChatDemo.channel
                    : all.first { name == "*" ? !$0.isArchived : ($0.name == name || $0.id == name) }
                if hooked != nil { return } // the task restarts for it
            }
            await poll(every: 1.5) { await load() }
        }
    }

    // MARK: rows

    @ViewBuilder private func row(_ line: ChatLine) -> some View {
        switch line {
        case .day(let d):
            Text(d)
                .font(.system(size: 15, weight: .medium))
                .foregroundStyle(Color(red: 185 / 255, green: 185 / 255, blue: 178 / 255))
                .frame(maxWidth: .infinity)
        case .tag(_, let channel, let session):
            Button { if let session { open(Route(id: session)) } } label: {
                HStack(spacing: 6) {
                    Image(systemName: "checkmark.square").font(.system(size: 13, weight: .medium))
                        .foregroundStyle(Theme.accent)
                    Text("#" + channel).font(.system(size: 15)).foregroundStyle(Theme.secondary)
                    Image(systemName: "chevron.right").font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(Theme.secondary.opacity(0.8))
                }
                .padding(.leading, 9).padding(.trailing, 11)
                .frame(height: 22)
                .background(Capsule().strokeBorder(Theme.accent.opacity(0.35), lineWidth: 1))
            }
            .buttonStyle(Pressable())
            .padding(.leading, 32)
            .overlay(alignment: .bottomLeading) { Thread(color: Theme.accent.opacity(0.85)).offset(x: 17, y: 8) }
            .accessibilityIdentifier("channelTag")
        case .label(_, let text):
            Text(text).font(.system(size: 13)).foregroundStyle(Theme.secondary)
                .frame(maxWidth: .infinity, alignment: .trailing)
        case .user(_, let text):
            UserBubble(text: text)
        case .sent(_, let agent, let title, let session):
            Button { open(Route(id: session)) } label: {
                HStack(spacing: 0) {
                    Image(systemName: "paperplane").font(.system(size: 13)).foregroundStyle(Theme.secondary)
                        .padding(.trailing, 7)
                    Text("Sent to \(agent) · ").foregroundStyle(Theme.secondary).layoutPriority(1)
                    Text(title).foregroundStyle(Theme.text).fontWeight(.medium).lineLimit(1)
                    Image(systemName: "chevron.right").font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(Theme.secondary).padding(.leading, 6)
                    Spacer(minLength: 0)
                }
                .font(.system(size: 15))
                .padding(.leading, 4)
            }
            .buttonStyle(Pressable())
            .accessibilityIdentifier("sentRow")
        case .needs(_, let title, let session):
            Button { if let session { open(Route(id: session)) } } label: {
                HStack(spacing: 0) {
                    Image(systemName: "bubble.left").font(.system(size: 13)).foregroundStyle(Theme.secondary)
                        .padding(.trailing, 7)
                    Text(title).foregroundStyle(Theme.secondary).lineLimit(1)
                    Text(" · Needs input").foregroundStyle(Theme.secondary).layoutPriority(1)
                    Spacer(minLength: 0)
                }
                .font(.system(size: 15))
                .padding(.leading, 34)
            }
            .buttonStyle(Pressable())
            .overlay(alignment: .bottomLeading) { Thread(color: .white.opacity(0.22)).offset(x: 17, y: 8) }
            .accessibilityIdentifier("needsRow")
        case .card(_, let text):
            ReplyCard(text: text)
        case .status(_, let text, let busy):
            HStack(spacing: 8) {
                if busy { ProgressView().controlSize(.small).tint(Theme.secondary) }
                Text(text).font(.system(size: 15)).foregroundStyle(Theme.secondary)
            }
            .padding(.leading, 4)
        case .chips(_, let session, let start):
            QuickReplies(options: start ? [("Start it", true), ("Not yet", false)] : [("Allow", true), ("Deny", false)],
                         busy: answering) { allow in
                await answer(session, allow, prompt: start ? "start" : nil)
            }
        }
    }

    /// The main session's own prompt, or a worker it asked to start.
    @ViewBuilder private func askRows(_ s: AgentSession) -> some View {
        let start = s.prompt == "start"
        VStack(alignment: .leading, spacing: 8) {
            row(.needs(id: "ask-n-\(s.id)", title: start ? "Start \(s.label)?" : s.label, session: start ? nil : s.id))
            if let text = s.prompt_text, !text.isEmpty {
                ReplyCard(text: start ? text : "```\n\(text)\n```")
            }
            QuickReplies(options: start ? [("Start it", true), ("Not yet", false)] : [("Allow", true), ("Deny", false)],
                         busy: answering) { allow in
                await answer(s.id, allow, prompt: start ? "start" : nil)
            }
            .padding(.top, 6)
        }
    }

    /// A channel main asked to create: the same needs row, card and
    /// quick replies as any other question (TN-484 approval under "ask").
    @ViewBuilder private func channelAskRows(_ c: Channel) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            row(.needs(id: "chan-n-\(c.id)", title: "New channel #\(c.name)?", session: nil))
            ReplyCard(text: ([c.topic, c.repo.isEmpty ? nil : "Folder: `\(c.repo)`"].compactMap { $0 }
                .filter { !$0.isEmpty }).joined(separator: "\n\n"))
            QuickReplies(options: [("Create it", true), ("Not yet", false)], busy: answering) { allow in
                await answerChannel(c.id, allow)
            }
            .padding(.top, 6)
        }
        .accessibilityIdentifier("channelAsk-\(c.name)")
    }

    // MARK: data

    private func load() async {
        do {
            let all = try await api.sessions()
            let byID = Dictionary(all.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
            if current?.id == ChatDemo.channel.id {
                // SB_CHANNEL=demo: sample tasks (no channel on the server).
                lines = ChatBuilder.channel(tasks: ChatDemo.tasks, sessions: ChatDemo.sessions)
                workers = all.filter { $0.isLive && $0.agent != "main" && $0.channel == nil }
                asks = []
                pendingChannels = []
            } else if let channel = current {
                let tasks = try await api.chatChannelTasks(channel.id)
                lines = ChatBuilder.channel(tasks: tasks, sessions: byID)
                workers = all.filter { $0.isLive && $0.channel == channel.id && $0.launching != true
                    && !($0.status == "waiting" && $0.prompt == "start") }
                asks = []
                pendingChannels = []
            } else {
                let main = all.first { $0.agent == "main" && $0.isLive } ?? all.first { $0.agent == "main" }
                mainID = main?.id
                guard let main else { lines = []; loaded = true; return }
                async let t = api.chatTasks(session: main.id)
                async let r = api.chatChannelTasks("all")
                async let c = api.channels()
                let routed = ((try? await r) ?? []).filter { $0.origin == "main" }
                let chans = (try? await c) ?? []
                let names = Dictionary(chans.map { ($0.id, $0.name) }, uniquingKeysWith: { a, _ in a })
                pendingChannels = chans.filter { $0.isPending && !$0.isArchived }
                lines = ChatBuilder.main(tasks: try await t, routed: routed, channels: names, sessions: byID)
                // Only main's own workers float here: a channel's float on its page.
                workers = all.filter { $0.isLive && $0.agent != "main" && $0.channel == nil
                    && !($0.status == "waiting" && $0.prompt == "start") }
                asks = all.filter { $0.id != main.id && $0.status == "waiting" && $0.prompt == "start" }
                    + (main.status == "waiting" ? [main] : [])
            }
            loaded = true
            error = nil
        } catch {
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

    private func answer(_ session: String, _ allow: Bool, prompt: String?) async {
        answering = true
        defer { answering = false }
        do {
            try await api.answer(session: session, allow: allow, prompt: prompt)
            await load()
        } catch {
            self.error = error.localizedDescription
        }
    }
}

/// The thin curve that ties a tag or a row to the card under it.
private struct Thread: View {
    let color: Color

    var body: some View {
        Path { p in
            p.move(to: CGPoint(x: 1, y: 16))
            p.addLine(to: CGPoint(x: 1, y: 10))
            p.addQuadCurve(to: CGPoint(x: 10, y: 1), control: CGPoint(x: 1, y: 1))
        }
        .stroke(color, style: StrokeStyle(lineWidth: 2, lineCap: .round))
        .frame(width: 11, height: 16)
        .allowsHitTesting(false)
    }
}

/// What Luiz sent: a deep orange bubble on the right.
struct UserBubble: View {
    let text: String
    static let fill = Color(red: 76 / 255, green: 31 / 255, blue: 18 / 255)

    var body: some View {
        HStack {
            Spacer(minLength: 56)
            Text(text)
                .font(.system(size: 17))
                .lineSpacing(2.7)
                .foregroundStyle(Theme.text)
                .padding(.horizontal, 16).padding(.vertical, 8.5)
                .background(Self.fill, in: RoundedRectangle(cornerRadius: 19, style: .continuous))
                .textSelection(.enabled)
        }
        // Bubbles reach 4 pt further right than the cards.
        .padding(.trailing, -4)
    }
}

/// A reply: a dark card of Markdown-ish text (paragraphs, bullets, bold,
/// code, links in blue).
struct ReplyCard: View {
    let text: String
    static let link = Color(red: 104 / 255, green: 155 / 255, blue: 226 / 255)

    var body: some View {
        VStack(alignment: .leading, spacing: 11) {
            ForEach(Array(Self.blocks(text).enumerated()), id: \.offset) { _, b in
                block(b)
            }
        }
        .font(.system(size: 17))
        .lineSpacing(2.7)
        .foregroundStyle(Theme.text)
        .tint(Self.link)
        .padding(.horizontal, 14).padding(.vertical, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        .textSelection(.enabled)
    }

    enum Block { case para(String), bullet(String), code(String), heading(String) }

    static func blocks(_ text: String) -> [Block] {
        var out: [Block] = []
        var para: [String] = []
        var code: [String]?
        func flush() {
            if !para.isEmpty { out.append(.para(para.joined(separator: "\n"))); para = [] }
        }
        for raw in text.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) {
            let line = raw.trimmingCharacters(in: .whitespaces)
            if line.hasPrefix("```") {
                if let c = code { out.append(.code(c.joined(separator: "\n"))); code = nil } else { flush(); code = [] }
                continue
            }
            if code != nil { code!.append(raw); continue }
            if line.isEmpty { flush(); continue }
            if line.hasPrefix("- ") || line.hasPrefix("* ") || line.hasPrefix("• ") {
                flush(); out.append(.bullet(String(line.dropFirst(2))))
            } else if line.hasPrefix("#") {
                flush(); out.append(.heading(line.drop(while: { $0 == "#" }).trimmingCharacters(in: .whitespaces)))
            } else {
                para.append(line)
            }
        }
        if let c = code { out.append(.code(c.joined(separator: "\n"))) }
        flush()
        return out
    }

    @ViewBuilder private func block(_ b: Block) -> some View {
        switch b {
        case .para(let s): Text(Self.inline(s))
        case .heading(let s): Text(Self.inline(s)).fontWeight(.semibold)
        case .bullet(let s):
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Text("•")
                Text(Self.inline(s))
            }
            .padding(.leading, 8)
        case .code(let s):
            Text(s)
                .font(.system(size: 12, design: .monospaced))
                .lineSpacing(1)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(10)
                .background(Theme.field, in: RoundedRectangle(cornerRadius: 10))
        }
    }

    static func inline(_ s: String) -> AttributedString {
        var a = (try? AttributedString(markdown: s, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)))
            ?? AttributedString(s)
        for run in a.runs {
            if run.link != nil {
                a[run.range].foregroundColor = link
                a[run.range].underlineStyle = .single
            }
            if run.inlinePresentationIntent?.contains(.code) == true {
                a[run.range].font = .system(size: 14, design: .monospaced)
                a[run.range].backgroundColor = Color.white.opacity(0.07)
            }
            if run.inlinePresentationIntent?.contains(.stronglyEmphasized) == true {
                a[run.range].font = .system(size: 17, weight: .semibold)
            }
        }
        return a
    }
}

/// "↳ Push and deploy" "↳ Not yet": answers in one tap.
struct QuickReplies: View {
    let options: [(String, Bool)]
    let busy: Bool
    let pick: (Bool) async -> Void

    var body: some View {
        HStack(spacing: 8) {
            ForEach(options, id: \.0) { title, value in
                Button { Task { await pick(value) } } label: {
                    HStack(spacing: 8) {
                        Image(systemName: "arrow.turn.down.right").font(.system(size: 13))
                        Text(title).font(.system(size: 17))
                    }
                    .foregroundStyle(Theme.text)
                    .padding(.horizontal, 14)
                    .frame(height: 35)
                    .background(Capsule().fill(Color(red: 20 / 255, green: 20 / 255, blue: 20 / 255)))
                    .overlay(Capsule().strokeBorder(.white.opacity(0.17), lineWidth: 1))
                }
                .buttonStyle(Pressable())
                .accessibilityIdentifier("quickReply-\(title)")
            }
        }
        .disabled(busy)
        .opacity(busy ? 0.5 : 1)
    }
}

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
          "title":"Connect forge to the DedNets console MCP","channel":"demo"},
         {"id":"demo-w0","agent":"opencode","dir":"/work/dednets","status":"idle",
          "title":"Read-only token for the console","channel":"demo"}]
        """.utf8))
        return Dictionary(uniqueKeysWithValues: list.map { ($0.id, $0) })
    }()

    static var tasks: [ChatTask] {
        let now = Date()
        func at(_ minutes: Double) -> String { ISO8601DateFormatter().string(from: now.addingTimeInterval(-minutes * 60)) }
        return [
            ChatTask(id: "d1", session: "demo-w0", text: "Just did it myself", status: "done",
                     reply: "Nice, thanks for setting it up. Did forge's Test list the 16 read-only tools, and did a hosts list come back? If anything failed, send me the error and I'll dig in.",
                     created: at(30), channel: "demo"),
            ChatTask(id: "d2", session: "demo-w0", text: "Yeah, all tools work properly explained, so it's working.", status: "done",
                     reply: "Great, forge is now reading from the console in production. The OAuth sign-in build for forge's connectors is still going, and I'll check with you before anything is pushed.",
                     created: at(20), channel: "demo"),
            ChatTask(id: "d3", session: "demo-w1", text: "", status: "waiting",
                     reply: "OAuth sign-in for forge's MCP connectors is built and ready. Pushing it to forge's main needs your yes, because that deploys forge.thenets.org right away.\n\nAll checks pass except two older Go tests that can't run on that machine. Details are on [Connect forge to the DedNets console MCP](https://forge.thenets.org). Should I push it?",
                     created: at(5), channel: "demo", origin: "event"),
        ]
    }
}
