import Foundation

/// The destination of every turn in a live conversation.
enum CallTarget: Hashable, Sendable {
    case main(String)
    case channel(String)
    case task(plan: String, channel: String)

    /// The word list the ear listens with (docs/vocab.md).
    var vocab: VocabTarget {
        switch self {
        case let .main(id): .session(id)
        case let .channel(channel), let .task(_, channel): .channel(channel)
        }
    }

    var recognitionTarget: VocabTarget {
        var destination = vocab
        if case let .task(plan, _) = self { destination.plan = plan }
        return destination
    }

    var diagnostics: [String: any Sendable] {
        switch self {
        case let .main(session): ["route": "main", "session": session]
        case let .channel(channel): ["route": "channel", "channel": channel]
        case let .task(plan, channel): ["route": "task", "channel": channel, "plan": plan]
        }
    }
}

/// The call's view of the server: the live event stream (`GET /events`),
/// turned into `LineEvent`s for the main session (or a task's conversation),
/// with reconnects. After each (re)connect it reads the task list and
/// sessions once, so nothing said while the connection was down is lost; the
/// controller drops repeats.
@MainActor
final class ServerLine: Line {
    let api: API
    private(set) var target: CallTarget
    var allowsConcurrentTurns: Bool {
        switch target {
        case .channel, .task: true
        case .main: false
        }
    }
    /// The main session's id when the call targets Everything.
    var mainID: String {
        if case let .main(id) = target { return id }
        return ""
    }
    /// Replies that existed before the call: history, never read aloud.
    private var history: Set<String>?
    /// The IDs whose replies belong to the channel or task conversation.
    private var mine: Set<String> = []
    private var channelReplies: Set<String> = []
    private var sentConversationTurns: Set<String> = []
    private var conversationSends: [UUID: Task<String, Error>] = [:]
    private var planReplies: Set<String> = []
    private let sendPlan: @MainActor (String, String) async throws -> String

    init(api: API, target: CallTarget, sendPlan: (@MainActor (String, String) async throws -> String)? = nil) {
        self.api = api
        self.target = target
        self.sendPlan = sendPlan ?? { plan, text in
            try await api.sendPlanMessage(plan, text: text, voice: true, conversation: true).id
        }
    }

    convenience init(api: API, mainID: String) {
        self.init(api: api, target: .main(mainID))
    }

    func send(_ text: String, interrupted: Bool) async throws -> String {
        Diag.shared.mark("send")
        do {
            let id: String
            switch target {
            case let .main(mainID):
                let sent = try await api.sendTask(session: mainID, text: text, voice: true, conversation: true,
                                                  interrupted: interrupted)
                id = sent.id
                if !sent.session.isEmpty { target = .main(sent.session) }
            case let .channel(channel):
                id = try await sendInConversation {
                    try await self.api.sendChannel(channel, text: text, voice: true, conversation: true,
                                              interrupted: interrupted).id
                }
            case let .task(plan, _):
                id = try await sendInConversation {
                    try await self.sendPlan(plan, text)
                }
            }
            Diag.shared.sent(task: id)
            var fields = target.diagnostics
            fields["task"] = id
            fields["interrupted"] = interrupted
            fields["ms"] = Diag.shared.elapsed("send")
            Diag.log("turn.sent", fields, text: text)
            return id
        } catch {
            Diag.log("turn.send_failed", Diag.error(error, ["interrupted": interrupted, "ms": Diag.shared.elapsed("send")]), text: text)
            throw error
        }
    }

    private func sendInConversation(_ send: @escaping @MainActor () async throws -> String) async throws -> String {
        let key = UUID()
        let request = Task { try await send() }
        conversationSends[key] = request
        defer { conversationSends.removeValue(forKey: key) }
        let id = try await request.value
        mine.insert(id)
        sentConversationTurns.insert(id)
        return id
    }

    private func registerSent(_ id: String) async {
        for request in conversationSends.values {
            if (try? await request.value) == id {
                mine.insert(id)
                sentConversationTurns.insert(id)
                return
            }
        }
    }

    func answer(_ request: CallRequest, allow: Bool) async throws {
        if let project = request.projectApproval {
            guard project.isProjectPermission else { throw APIError(message: "Review this request on screen.") }
            try await api.answerRequest(project.id, allow: allow, voice: true)
            return
        }
        try await api.answer(session: request.session, allow: allow,
                             prompt: request.permission == nil ? "start" : nil, request: request.permission?.request)
    }

    private func permissions(_ sessions: [AgentSession]) -> LineEvent {
        switch target {
        case .main: return .permissions(sessions.filter { !$0.pendingPermissions.isEmpty })
        case let .channel(channel), let .task(_, channel):
            return .permissions(sessions.filter { $0.channel == channel && !$0.pendingPermissions.isEmpty })
        }
    }

    private func approvals(_ requests: [ActionRequest]) -> LineEvent {
        switch target {
        case .main: return .projectApprovals(requests)
        case let .channel(channel), let .task(_, channel):
            return .channelApprovals(requests.filter { $0.isChannelDelegation && $0.channel == channel })
        }
    }

    func events() -> AsyncStream<LineEvent> {
        AsyncStream { cont in
            let task = Task { @MainActor in
                var delay = 1.0
                while !Task.isCancelled {
                    let stream = api.events()
                    Diag.log("line.connect", ["retry_in": delay])
                    // Read the state just after subscribing: whatever the
                    // stream missed shows up here, and repeats are harmless.
                    let resync = Task { @MainActor in
                        try? await Task.sleep(for: .milliseconds(300))
                        guard !Task.isCancelled else { return }
                        await self.resync(cont)
                    }
                    do {
                        for try await e in stream {
                            delay = 1
                            for out in await self.map(e) { cont.yield(out) }
                        }
                    } catch {
                        print("switchboard: event stream: \(error.localizedDescription)")
                        Diag.log("line.error", Diag.error(error))
                    }
                    Diag.log("line.disconnected")
                    resync.cancel()
                    cont.yield(.connected(false))
                    try? await Task.sleep(for: .seconds(delay))
                    delay = min(delay * 2, 10)
                }
                cont.finish()
            }
            cont.onTermination = { _ in task.cancel() }
        }
    }

    private func resync(_ cont: AsyncStream<LineEvent>.Continuation) async {
        if case let .channel(channel) = target { return await resyncChannel(channel, cont) }
        if case let .task(plan, _) = target { return await resyncTask(plan, cont) }
        do {
            let sessions = try await api.sessions()
            if case .send(let id) = MainRetry.route(mainID, in: sessions) { target = .main(id) }
            let tasks = try await api.tasks(session: mainID)
            guard !Task.isCancelled else { return }
            let replied = tasks.filter { $0.status == "done" && !($0.reply ?? "").isEmpty }
            if history == nil { history = Set(replied.map(\.id)) }
            for task in tasks where task.status == "queued" || task.status == "running" {
                cont.yield(.taskOpened(task: task.id))
            }
            for task in replied where !history!.contains(task.id) {
                // Said as read aloud (TN-492): the spoken form, else the reply.
                cont.yield(.reply(task: task.id, text: task.said ?? task.reply!))
            }
            if let main = sessions.first(where: { $0.id == mainID }) {
                cont.yield(.mainBusy(main.status == "busy"))
            }
            cont.yield(permissions(sessions))
            if let requests = try? await api.actionRequests() { cont.yield(approvals(requests)) }
            guard !Task.isCancelled else { return }
            cont.yield(.starts(sessions.filter { $0.status == "waiting" && $0.prompt == "start" }.map(Self.request)))
            cont.yield(.connected(true))
            Diag.log("line.resync", ["tasks": tasks.count, "open": tasks.filter { $0.status == "queued" || $0.status == "running" }.count,
                                     "main_status": sessions.first(where: { $0.id == mainID })?.status])
        } catch {
            print("switchboard: resync: \(error.localizedDescription)")
            Diag.log("line.resync_failed", Diag.error(error))
        }
    }

    private func resyncChannel(_ channel: String, _ cont: AsyncStream<LineEvent>.Continuation) async {
        do {
            let tasks = try await api.channelTasks(channel)
            guard !Task.isCancelled else { return }
            for task in tasks where mine.contains(task.id) {
                for event in Self.channelTaskEvents(task) { cont.yield(event) }
            }
            if let sessions = try? await api.sessions() { cont.yield(permissions(sessions)) }
            if let requests = try? await api.actionRequests() { cont.yield(approvals(requests)) }
            guard !Task.isCancelled else { return }
            cont.yield(.connected(true))
        } catch {
            Diag.log("line.resync_failed", Diag.error(error, target.diagnostics))
        }
    }

    /// A task's conversation: its planning messages stand in for the main
    /// session's tasks; there is no main session to be busy or start workers.
    private func resyncTask(_ plan: String, _ cont: AsyncStream<LineEvent>.Continuation) async {
        do {
            if let sessions = try? await api.sessions() { cont.yield(permissions(sessions)) }
            if let requests = try? await api.actionRequests() { cont.yield(approvals(requests)) }
            let tasks = try await api.planMessages(plan).filter(\.isPlanning)
            guard !Task.isCancelled else { return }
            mine.formUnion(tasks.map(\.id))
            let replied = tasks.filter { $0.status == "done" && !($0.reply ?? "").isEmpty }
            if history == nil { history = Set(replied.map(\.id)) }
            for t in tasks where t.status == "queued" || t.status == "running" {
                cont.yield(.taskOpened(task: t.id))
            }
            for t in tasks where t.delegation?.state == "awaiting_approval" && sentConversationTurns.contains(t.id) {
                cont.yield(.taskOpened(task: t.id))
                cont.yield(.ack(task: t.id, text: "Review the delegation on screen."))
            }
            for t in replied {
                let endsThisCall = t.hung_up == true && sentConversationTurns.contains(t.id)
                if (endsThisCall || !history!.contains(t.id)) && planReplies.insert(t.id).inserted {
                    cont.yield(.reply(task: t.id, text: (t.spoken ?? "").isEmpty ? t.reply! : t.spoken!))
                }
                if endsThisCall { cont.yield(.goodbye(task: t.id)) }
            }
            cont.yield(.connected(true))
            Diag.log("line.resync", ["plan": plan, "tasks": tasks.count])
        } catch {
            Diag.log("line.resync_failed", Diag.error(error))
        }
    }

    private func map(_ e: ServerEvent) async -> [LineEvent] {
        if e.type == "vocab" {
            // A word list changed (docs/vocab.md): download it for the next listen.
            VocabCache.shared.changed(project: e.text ?? "")
            return []
        }
        if ["request.filed", "request.answered", "request.dropped", "request.withdrawn"].contains(e.type),
           let requests = try? await api.actionRequests() {
            return [approvals(requests)]
        }
        if e.type == "session.permissions" || e.type == "session.answered",
           let sessions = try? await api.sessions() {
            return [permissions(sessions)]
        }
        switch target {
        case let .channel(channel):
            // A fast worker can reply on the event stream before the POST returns.
            // Resolve the submitted task ID before giving that reply to the call.
            if let id = e.task, !mine.contains(id), e.channel == channel,
               !Self.taskEvents(e, mine: [id]).isEmpty {
                await registerSent(id)
            }
            guard let id = e.task, mine.contains(id) else { return [] }
            if e.type == "speak", !(e.text ?? "").isEmpty { channelReplies.insert(id) }
            // A structured worker can finish with an answer without emitting `speak`.
            // The task record distinguishes an answer from a completion note.
            if e.type == "task.done", !channelReplies.contains(id),
               let task: AgentTask = try? await api.call("GET", "/tasks/\(id)"), task.channel == channel {
                return Self.channelTaskEvents(task)
            }
            return Self.taskEvents(e, mine: mine)
        case .task:
            return await planEvents(e)
        case .main:
            break
        }
        if e.session == mainID {
            if e.type == "session.replaced", let replacement = e.text { target = .main(replacement) }
            Diag.log("line.event", ["type": e.type, "task": e.task, "status": e.status, "seq": Int(e.seq),
                                    "since_send_ms": Diag.shared.sinceSent(e.task), "len": e.text?.count])
            return Self.mainEvents(e)
        }
        guard let session = e.session else { return [] }
        if e.type == "session.prompt", e.status == "start" {
            // The event has no name or folder: read them.
            guard let s = try? await api.sessions().first(where: { $0.id == session }),
                  s.status == "waiting", s.prompt == "start" else { return [] }
            return [.startPending(Self.request(s))]
        }
        if e.type == "session.status", e.status != "waiting" {
            return [.startResolved(session: session)]
        }
        return []
    }

    func planEvents(_ event: ServerEvent) async -> [LineEvent] {
        guard case let .task(plan, channel) = target, let id = event.task else { return [] }
        let needsOwnTurn = event.type == "voice.end" || event.type == "voice.ack"
        if !(needsOwnTurn ? sentConversationTurns : mine).contains(id),
           event.plan == plan, event.channel == channel,
           !Self.taskEvents(event, mine: [id]).isEmpty {
            // A server-side status reply can precede the POST response.
            await registerSent(id)
        }
        let events = Self.taskEvents(event, mine: needsOwnTurn ? sentConversationTurns : mine)
        return events.filter { event in
            guard case let .reply(task, _) = event else { return true }
            return planReplies.insert(task).inserted
        }
    }

    static func channelTaskEvents(_ task: AgentTask) -> [LineEvent] {
        if task.delegation?.state == "awaiting_approval" {
            return [.taskOpened(task: task.id), .ack(task: task.id, text: "Review the delegation on screen.")]
        }
        switch task.status {
        case "queued", "running", "waiting":
            return [.taskOpened(task: task.id)]
        case "done", "failed", "lost":
            if let reply = task.said, !reply.isEmpty {
                var events: [LineEvent] = [.reply(task: task.id, text: reply),
                                           .taskClosed(task: task.id, status: task.status, note: task.note ?? "", spoken: true)]
                if task.hung_up == true { events.append(.goodbye(task: task.id)) }
                return events
            }
            return [.taskClosed(task: task.id, status: task.status, note: task.note ?? "", spoken: false)]
        default:
            return []
        }
    }

    /// An event of the main session itself, as the call sees it.
    static func mainEvents(_ e: ServerEvent) -> [LineEvent] {
        let text = e.text ?? ""
        switch e.type {
        case "speak":
            if let task = e.task { return [.reply(task: task, text: text)] }
        case "task.queued", "task.status":
            if let task = e.task { return [.taskOpened(task: task)] }
        case "task.done", "task.failed", "task.lost":
            // A spoken reply comes as "speak" first; task.done then
            // carries the same text. The controller tells them apart.
            if let task = e.task {
                return [.taskClosed(task: task, status: e.status ?? "", note: text, spoken: false)]
            }
        case "session.status":
            return [.mainBusy(e.status == "busy")]
        case "voice.end":
            // Luiz said goodbye: the server's closing line came just
            // before (speak); the call ends once it has been heard.
            return [.goodbye(task: e.task ?? "")]
        // Pacing (docs/voice-call.md, "Pacing").
        case "voice.ack":
            if let task = e.task { return [.ack(task: task, text: text)] }
        case "voice.progress":
            if let task = e.task { return [.progress(task: task, text: text)] }
        case "voice.later":
            if let task = e.task { return [.later(task: task)] }
        case "voice.job":
            if let task = e.task { return [.jobDone(task: task)] }
        default:
            break
        }
        return []
    }

    /// An event of a task's conversation, as the call sees it: the channel's
    /// replies to his turns (and their open and close), nothing else.
    static func taskEvents(_ e: ServerEvent, mine: Set<String>) -> [LineEvent] {
        guard let task = e.task, mine.contains(task) else { return [] }
        switch e.type {
        case "speak", "task.queued", "task.status", "task.done", "task.failed", "task.lost", "voice.end", "voice.ack":
            return mainEvents(e)
        default:
            return []
        }
    }

    static func request(_ s: AgentSession) -> CallRequest {
        CallRequest(session: s.id, name: s.label, agent: s.agent, folder: s.folder)
    }
}
