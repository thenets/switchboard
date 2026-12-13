import Foundation

/// Who a live conversation is with: the main session, or one task's
/// conversation in its channel (TN-502; turns go to POST /plans/{id}/messages
/// with conversation:true, and the channel's replies to them are read aloud).
enum CallTarget: Hashable, Sendable {
    case main(String)
    case task(plan: String, channel: String)

    /// The word list the ear listens with (docs/vocab.md).
    var vocab: VocabTarget {
        switch self {
        case let .main(id): .session(id)
        case let .task(_, channel): .channel(channel)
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
    /// The main session's id ("" in a task's conversation).
    var mainID: String {
        if case let .main(id) = target { return id }
        return ""
    }
    /// Replies that existed before the call: history, never read aloud.
    private var history: Set<String>?
    /// A task's conversation: its messages (the channel's events about them
    /// carry the message, not the task).
    private var mine: Set<String> = []

    init(api: API, target: CallTarget) {
        self.api = api
        self.target = target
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
            case let .task(plan, _):
                id = try await api.sendPlanMessage(plan, text: text, voice: true, conversation: true).id
                mine.insert(id)
            }
            Diag.shared.sent(task: id)
            Diag.log("turn.sent", ["task": id, "interrupted": interrupted, "ms": Diag.shared.elapsed("send")], text: text)
            return id
        } catch {
            Diag.log("turn.send_failed", Diag.error(error, ["interrupted": interrupted, "ms": Diag.shared.elapsed("send")]), text: text)
            throw error
        }
    }

    func answer(_ request: CallRequest, allow: Bool) async throws {
        try await api.answer(session: request.session, allow: allow,
                             prompt: request.permission == nil ? "start" : nil, request: request.permission?.request)
    }

    private func permissions(_ sessions: [AgentSession]) -> LineEvent {
        switch target {
        case .main: return .permissions(sessions.filter { !$0.pendingPermissions.isEmpty })
        case let .task(_, channel): return .permissions(sessions.filter { $0.channel == channel && !$0.pendingPermissions.isEmpty })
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
        if case let .task(plan, _) = target { return await resyncTask(plan, cont) }
        do {
            let sessions = try await api.sessions()
            if case .send(let id) = MainRetry.route(mainID, in: sessions) { target = .main(id) }
            let tasks = try await api.tasks(session: mainID)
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
            for s in sessions where s.status == "waiting" && s.prompt == "start" {
                cont.yield(.startPending(Self.request(s)))
            }
            cont.yield(.connected(true))
            Diag.log("line.resync", ["tasks": tasks.count, "open": tasks.filter { $0.status == "queued" || $0.status == "running" }.count,
                                     "main_status": sessions.first(where: { $0.id == mainID })?.status])
        } catch {
            print("switchboard: resync: \(error.localizedDescription)")
            Diag.log("line.resync_failed", Diag.error(error))
        }
    }

    /// A task's conversation: its planning messages stand in for the main
    /// session's tasks; there is no main session to be busy or start workers.
    private func resyncTask(_ plan: String, _ cont: AsyncStream<LineEvent>.Continuation) async {
        do {
            if let sessions = try? await api.sessions() { cont.yield(permissions(sessions)) }
            let tasks = try await api.planMessages(plan).filter(\.isPlanning)
            mine.formUnion(tasks.map(\.id))
            let replied = tasks.filter { $0.status == "done" && !($0.reply ?? "").isEmpty }
            if history == nil { history = Set(replied.map(\.id)) }
            for t in tasks where t.status == "queued" || t.status == "running" {
                cont.yield(.taskOpened(task: t.id))
            }
            for t in replied where !history!.contains(t.id) {
                cont.yield(.reply(task: t.id, text: (t.spoken ?? "").isEmpty ? t.reply! : t.spoken!))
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
        if e.type == "session.permissions" || e.type == "session.answered",
           let sessions = try? await api.sessions() {
            return [permissions(sessions)]
        }
        if case .task = target {
            return Self.taskEvents(e, mine: mine)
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
        case "speak", "task.queued", "task.status", "task.done", "task.failed", "task.lost":
            return mainEvents(e)
        default:
            return []
        }
    }

    static func request(_ s: AgentSession) -> CallRequest {
        CallRequest(session: s.id, name: s.label, agent: s.agent, folder: s.folder)
    }
}
