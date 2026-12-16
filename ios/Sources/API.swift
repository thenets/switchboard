import CryptoKit
import Foundation
import Observation
import os
import Security

struct WorkerPermission: Decodable, Identifiable, Hashable, Sendable {
    let request: String
    let name: String
    let text: String
    var id: String { request }
}

struct WorkerIncident: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    let kind: String
    let summary: String
    let session: String
    var task: String? = nil
    var request: String? = nil
    var manual_input: Bool? = nil
    var replacement: String? = nil

    var requiresInput: Bool { kind == "permission" || kind == "terminal_input" }
    var route: Route {
        Route(id: replacement ?? session, terminal: manual_input == true, request: request)
    }
}

struct AgentSession: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    let name: String?
    let agent: String
    let dir: String
    let status: String
    let prompt: String?
    let prompt_text: String?
    var permissions: [WorkerPermission]? = nil
    var incidents: [WorkerIncident]? = nil
    var inputIncident: WorkerIncident? {
        incidents?.first { incident in
            if let request = incident.request {
                return pendingPermissions.contains { $0.id == request }
            }
            return incident.requiresInput
        }
    }
    var manualIncident: WorkerIncident? { incidents?.first { $0.manual_input == true } }

    func reminder(for request: String) -> WorkerIncident? {
        guard pendingPermissions.contains(where: { $0.id == request }) else { return nil }
        return incidents?.first { $0.kind == "permission" && $0.request == request }
    }
    var pendingPermissions: [WorkerPermission] {
        status == "waiting" ? permissions ?? [] : []
    }
    /// The channel it works for (nil: the main session's own worker).
    var channel: String? = nil
    /// The server is still starting it: no terminal yet.
    var launching: Bool? = nil
    /// The main session asked to start it and Luiz hasn't answered: no
    /// terminal yet (its prompt is "start"). `started_by`: who asked
    /// ("main", or "channel" for a channel's dispatcher).
    var pending_start: Bool? = nil
    var started_by: String? = nil

    /// A short human name a cheap model wrote from its work (the server
    /// refreshes it as the work moves on).
    var title: String? = nil
    /// Luiz named it by hand: it keeps that title.
    var title_set: Bool? = nil
    /// Its last activity (a task ended, it started waiting...), RFC 3339.
    var active_at: String? = nil
    /// The main session asked to close it and Luiz hasn't answered (RFC
    /// 3339), with its one-line reason (StopRequests.swift).
    var stop_asked: String? = nil
    var stop_why: String? = nil
    /// "structured": the server folds the agent's own event stream into
    /// items (`/sessions/{id}/items`, `/stream`); "terminal" or nil: only
    /// the terminal (docs/native-sessions.md).
    var mode: String? = nil
    /// Why a session asked for structured mode runs in the terminal.
    var mode_note: String? = nil
    var start_error: String? = nil
    var replaced_by: String? = nil

    var isStructured: Bool { mode == "structured" }

    /// The remote machine it runs on (nil: this server, docs/machines.md).
    var machine: String? = nil
    /// Its machine can't be reached now: stale, not failed (§7).
    var stale: Bool? = nil
    var ssh_error: String? = nil
    /// When its machine was last heard from, RFC 3339.
    var last_heard: String? = nil
    var machine_removed: Bool? = nil

    /// What to call it on screen: the written title, else its name.
    var label: String {
        if let title, !title.isEmpty { return title }
        return name?.isEmpty == false ? name! : agent == "main" ? "main" : id
    }
    var folder: String { URL(fileURLWithPath: dir).lastPathComponent }
    /// The folder, with its machine when it isn't this server: "lab · api" (sessions.md §6d).
    var place: String {
        if machine_removed == true { return "machine removed · \(folder)" }
        guard let machine, !machine.isEmpty else { return folder }
        return "\(machine) · \(folder)"
    }
    var isStale: Bool { stale == true && isLive }
    var isLive: Bool { status != "exited" && status != "lost" }
}

enum MainRetry: Equatable {
    case send(String)
    case start

    // GET /sessions returns newest first. A later stop supersedes the loss.
    static func route(_ id: String, in sessions: [AgentSession]) -> MainRetry? {
        guard sessions.contains(where: { $0.id == id && $0.agent == "main" && $0.status == "lost" }) else { return nil }
        let mains = sessions.filter { $0.agent == "main" }
        if let live = mains.first(where: { $0.isLive }) { return .send(live.id) }
        return mains.first?.status == "lost" ? .start : nil
    }
}

/// "just now", "12 min ago", "4 hr ago", "2 days ago", "3 wk ago".
enum Ago {
    static func text(_ date: Date, now: Date) -> String {
        let s = max(0, now.timeIntervalSince(date))
        switch s {
        case ..<60: return "just now"
        case ..<3600: return "\(Int(s / 60)) min ago"
        case ..<86400: return "\(Int(s / 3600)) hr ago"
        case ..<(7 * 86400):
            let d = Int(s / 86400)
            return d == 1 ? "1 day ago" : "\(d) days ago"
        default: return "\(Int(s / (7 * 86400))) wk ago"
        }
    }
}

struct TaskDelegation: Decodable, Hashable, Sendable {
    let state: String
    let objective: String
    var worker: String? = nil

    var statusLabel: String {
        switch state {
        case "awaiting_approval": "Delegation awaiting approval"
        case "queued": "Delegation queued"
        case "delivered": "Delegation delivered"
        case "completed": "Delegation completed"
        case "failed": "Delegation failed"
        case "superseded": "Delegation superseded"
        default: "Delegation \(state.replacingOccurrences(of: "_", with: " "))"
        }
    }

    var summary: String {
        guard let worker, !worker.isEmpty else { return statusLabel }
        return "\(statusLabel) · \(worker)"
    }
}

struct AgentTask: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    var incidents: [WorkerIncident]? = nil
    let session: String
    let text: String
    let status: String
    let reply: String?
    let note: String?
    /// What the main session put on the screen with its spoken reply (logs,
    /// lists, diffs): shown under the reply, never read aloud.
    var details: String? = nil
    /// The reply as read aloud, when it differs from `reply` (the written
    /// form the screen shows; TN-492).
    var spoken: String? = nil
    // Channel tasks (Channels.swift).
    var channel: String? = nil
    var origin: String? = nil
    var route: String? = nil
    var attempt: Int? = nil
    var started: String? = nil
    var retry_at: String? = nil
    var hung_up: Bool? = nil
    var assistant: Bool? = nil
    var delegation: TaskDelegation? = nil

    var channelActivity: String? {
        let actor = assistant == true && session.isEmpty ? "Switchboard" : nil
        let parts = [actor, delegation?.summary].compactMap { $0 }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    /// What was read aloud: the spoken form, else the reply.
    var said: String? {
        if let spoken, !spoken.isEmpty { return spoken }
        return reply
    }
}

/// One server event (`GET /events`): speak, task.<status>, session.prompt...
struct ServerEvent: Decodable, Sendable, Equatable {
    let seq: Int64
    let type: String
    let session: String?
    let task: String?
    let status: String?
    let text: String?
    /// The channel and the task (plan) an event is about, when it is.
    var channel: String? = nil
    var plan: String? = nil
}

/// `GET /sessions/{id}/screen?history=N`.
struct ScreenDump: Decodable, Sendable {
    let screen: String
    let history: String?
    let alt: Bool?
}

struct APIError: LocalizedError {
    let message: String
    var unauthorized = false
    /// The HTTP status the server answered (0: none).
    var status = 0
    /// The server presented another key than the paired one (ServerTrust).
    var keyChanged = false
    var errorDescription: String? { message }
}

/// All views of one paired client share a reader and a replay cursor.
/// A disconnect ends all subscriptions so callers keep their existing
/// resync and backoff behavior. The first to retry opens the next socket.
@MainActor
final class EventFeed {
    typealias Events = AsyncThrowingStream<ServerEvent, Error>
    private var listeners: [UUID: Events.Continuation] = [:]
    private var reader: Task<Void, Never>?
    private var last: Int64?

    nonisolated init() {}

    func subscribe(_ read: @escaping @MainActor (Int64?, @MainActor (ServerEvent?) -> Void) async throws -> Void) -> Events {
        let id = UUID()
        let (events, sink) = Events.makeStream()
        listeners[id] = sink
        sink.onTermination = { [weak self] _ in
            Task { @MainActor in self?.remove(id) }
        }
        if reader == nil {
            reader = Task {
                do {
                    try await read(last) { event in
                        guard !Task.isCancelled else { return }
                        self.last = event?.seq
                        if let event {
                            for listener in self.listeners.values { listener.yield(event) }
                        }
                    }
                    finish(nil)
                } catch {
                    finish(error)
                }
            }
        }
        return events
    }

    private func remove(_ id: UUID) {
        guard listeners.removeValue(forKey: id) != nil, listeners.isEmpty else { return }
        reader?.cancel()
        reader = nil
        last = nil
    }

    private func finish(_ error: Error?) {
        guard !Task.isCancelled else { return }
        reader = nil
        for listener in listeners.values { listener.finish(throwing: error) }
        listeners.removeAll()
    }
}

/// A thin client of the switchboard server's HTTP API: HTTPS only, trusting
/// only the server key it paired with, and showing this iPhone's token.
struct API: Sendable {
    let conn: Connection
    let token: String

    func sessions() async throws -> [AgentSession] {
        try await call("GET", "/sessions")
    }

    func tasks(session: String) async throws -> [AgentTask] {
        // The server lists newest first; a conversation reads oldest first.
        let list: [AgentTask]? = try await call("GET", "/tasks?session=\(session)")
        return (list ?? []).reversed()
    }

    /// What the session's terminal shows now (plain text, 200×50).
    func screen(session: String) async throws -> String {
        let r: [String: String] = try await call("GET", "/sessions/\(session)/screen")
        return r["screen"] ?? ""
    }

    /// Asks the server to size the session's terminal to cols×rows while
    /// the phone shows it (a lease: renew within 10 s). 0 gives it back.
    /// Returns the size the terminal has now (clamped by the server).
    func resize(session: String, cols: Int, rows: Int) async throws -> (cols: Int, rows: Int) {
        let r: [String: Int] = try await call("POST", "/sessions/\(session)/size", body: ["cols": cols, "rows": rows])
        return (r["cols"] ?? 0, r["rows"] ?? 0)
    }

    /// The screen, up to `history` lines above it, and whether a full-screen
    /// app holds it (then tmux has no history: the app scrolls itself).
    func screenAll(session: String, history: Int) async throws -> ScreenDump {
        try await call("GET", "/sessions/\(session)/screen?history=\(history)")
    }

    /// Types text and/or presses one named key (Enter, BSpace, Up, C-c...).
    func input(session: String, text: String = "", key: String = "") async throws {
        let _: [String: Bool] = try await call("POST", "/sessions/\(session)/input", body: ["text": text, "key": key])
    }

    /// Turns the mouse wheel in a full-screen app: lines < 0 shows older.
    func scroll(session: String, lines: Int) async throws {
        let _: [String: Bool] = try await call("POST", "/sessions/\(session)/scroll", body: ["lines": lines])
    }

    /// `voice`: the text came from speech recognition; the server fixes
    /// misheard words before the agent gets it (docs/voice-cleanup.md).
    /// `heard`: a dictated draft as recognised, before Luiz fixed it by hand.
    func send(session: String, text: String, voice: Bool = false, heard: String? = nil) async throws {
        _ = try await sendTask(session: session, text: text, voice: voice, heard: heard)
    }

    func sendTask(session: String, text: String, voice: Bool = false, conversation: Bool = false,
                  interrupted: Bool = false, heard: String? = nil) async throws -> AgentTask {
        var body = MessageBody(text: text, voice: voice ? true : nil, conversation: conversation ? true : nil)
        body.interrupted = interrupted ? true : nil
        body.heard = voice ? heard : nil
        do {
            return try await call("POST", "/sessions/\(session)/messages", body: body)
        } catch let failure as APIError where failure.message == "session \(session) is lost" {
            // Retry only an explicit rejection. An ambiguous network error may
            // have happened after the server accepted the message.
            guard let route = MainRetry.route(session, in: try await sessions()) else { throw failure }
            let target: String
            switch route {
            case .send(let id): target = id
            case .start:
                do {
                    target = try await startSession(agent: "main", dir: "", name: "main", machine: nil).id
                } catch {
                    // Automatic recovery may have won the race.
                    guard let live = try await sessions().first(where: { $0.agent == "main" && $0.isLive }) else { throw error }
                    target = live.id
                }
            }
            return try await call("POST", "/sessions/\(target)/messages", body: body)
        }
    }

    /// `prompt` set: answers only if the session still waits on that prompt.
    func answer(session: String, allow: Bool, prompt: String? = nil, request: String? = nil) async throws {
        let query: String
        if let request {
            // Codex string IDs include their JSON quotes and may contain +, & or #.
            guard !request.isEmpty, let id = request.addingPercentEncoding(withAllowedCharacters: .alphanumerics) else {
                throw APIError(message: "Invalid permission request.")
            }
            query = "?request=\(id)"
        } else {
            query = prompt.map { "?prompt=\($0)" } ?? ""
        }
        let _: [String: String] = try await call("POST", "/sessions/\(session)/\(allow ? "approve" : "deny")\(query)")
    }

    private let feed = EventFeed()

    @MainActor
    func events() -> EventFeed.Events {
        feed.subscribe { [conn, token] after, send in
            try await conn.readEvents(after: after, token: token, send: send)
        }
    }

    static func eventsPath(after: Int64?) -> String {
        guard let after, after > 0 else { return "/events" }
        return "/events?after=\(after)"
    }

    func call<T: Decodable>(_ method: String, _ path: String, body: (any Encodable & Sendable)? = nil,
                            timeout: TimeInterval? = nil) async throws -> T {
        try await conn.call(method, path, token: token, body: body, timeout: timeout)
    }

    /// A batch of diagnostics, already JSON (`{"events": [...]}`, Diag.swift).
    func postDiag(_ body: Data) async throws {
        try await conn.post(raw: body, "/diag", token: token)
    }
}

/// One pinned HTTPS connection to the server, at one of its addresses
/// (TN-472): a pairing link names them all (LAN, tailnet, VPN). It starts at
/// the one that answered last; when that stops answering, it tries them all
/// at once (`race`) and moves to the first that answers with the pinned key.
final class Connection: Sendable {
    /// Every address of the server, the remembered one first.
    let bases: [String]
    let pin: String
    private let session: URLSession
    private let check: PinCheck
    private let current: OSAllocatedUnfairLock<String>
    private let racing = OSAllocatedUnfairLock<Task<Report, Never>?>(initialState: nil)
    private let probe: @Sendable (String) async -> Probe
    private let onPicked: @Sendable (String) -> Void

    /// The address in use now.
    var base: String { current.withLock { $0 } }

    convenience init(base: String, pin: String) {
        self.init(bases: [base], pin: pin)
    }

    /// The paired server, at every address it has; the address that answers
    /// is saved for the next launch (RootView races them once at launch).
    convenience init(pairing p: Pairing, token: String) {
        self.init(bases: p.addresses, pin: p.pin,
                  probe: { await Connection.probe($0, pin: p.pin, token: token) },
                  onPicked: { Pairing.remember($0, pin: p.pin) })
    }

    /// `probe`: how one address is tried (default: GET /health over a pinned
    /// connection of its own).
    init(bases: [String], pin: String, probe: (@Sendable (String) async -> Probe)? = nil,
         onPicked: @escaping @Sendable (String) -> Void = { _ in }) {
        self.bases = bases.isEmpty ? [""] : bases
        self.pin = pin
        self.probe = probe ?? { base in await Connection.probe(base, pin: pin) }
        self.onPicked = onPicked
        current = OSAllocatedUnfairLock(initialState: self.bases[0])
        let hook = MismatchHook()
        let many = self.bases.count > 1
        let cfg = URLSessionConfiguration.ephemeral
        cfg.timeoutIntervalForRequest = 8
        check = PinCheck(pin: pin, onMismatch: { hook.fire() })
        session = URLSession(configuration: cfg, delegate: check, delegateQueue: nil)
        hook.set { [weak self] in
            // One address with another key: with others to try, that address
            // may be another device on this network; the key changed only if
            // none of them answers with the pinned one.
            guard many, let self else {
                Task { @MainActor in ServerTrust.shared.report() }
                return
            }
            Task {
                if await self.repick() == .otherKey {
                    await MainActor.run { ServerTrust.shared.report() }
                }
            }
        }
    }

    /// What trying one address found.
    enum Probe: Sendable, Equatable { case answered, otherKey, unauthorized, timedOut, unreachable }
    struct Report: Sendable {
        let result: RaceResult
        let attempts: [String: Probe]
    }
    enum RaceResult: Sendable, Equatable { case found(String), otherKey, unauthorized, unreachable }

    /// Tries every address at once; the first that answers wins. None: the
    /// key changed if one answered with another key, else unreachable.
    static func race(_ bases: [String], probe: @escaping @Sendable (String) async -> Probe) async -> RaceResult {
        await inspect(bases, probe: probe).result
    }

    private static func inspect(_ bases: [String], probe: @escaping @Sendable (String) async -> Probe) async -> Report {
        await withTaskGroup(of: (String, Probe).self) { group in
            for b in bases {
                group.addTask { (b, await probe(b)) }
            }
            var attempts: [String: Probe] = [:]
            for await (base, result) in group {
                attempts[base] = result
                if result == .answered {
                    group.cancelAll()
                    return Report(result: .found(base), attempts: attempts)
                }
            }
            let result: RaceResult = attempts.values.contains(.unauthorized) ? .unauthorized
                : attempts.values.contains(.otherKey) ? .otherKey : .unreachable
            return Report(result: result, attempts: attempts)
        }
    }

    /// GET /health at `base`, trusting only `pin`, without reporting a
    /// mismatch (the race decides what one means).
    static func probe(_ base: String, pin: String, token: String? = nil) async -> Probe {
        guard base.hasPrefix("https://"), let url = URL(string: base + "/health") else { return .unreachable }
        let check = PinCheck(pin: pin)
        let cfg = URLSessionConfiguration.ephemeral
        cfg.timeoutIntervalForRequest = 5
        cfg.timeoutIntervalForResource = 5
        let session = URLSession(configuration: cfg, delegate: check, delegateQueue: nil)
        defer { session.invalidateAndCancel() }
        do {
            var request = URLRequest(url: url)
            if let token { request.setValue("Bearer " + token, forHTTPHeaderField: "Authorization") }
            let (_, resp) = try await session.data(for: request)
            guard let http = resp as? HTTPURLResponse else { return .unreachable }
            // A degraded server returns 503. It is still reachable.
            return healthResponse(http.statusCode, authenticated: token != nil)
        } catch {
            if check.mismatched { return .otherKey }
            return (error as? URLError)?.code == .timedOut ? .timedOut : .unreachable
        }
    }

    static func healthResponse(_ status: Int, authenticated: Bool) -> Probe {
        authenticated && status == 401 ? .unauthorized : .answered
    }

    /// Races the addresses and moves to the winner (one race at a time:
    /// callers that come during one share it).
    @discardableResult
    func repick() async -> RaceResult {
        await connectionReport().result
    }

    func connectionReport() async -> Report {
        let task = racing.withLock { t -> Task<Report, Never> in
            if let t { return t }
            let bases = self.bases, probe = self.probe
            let n = Task { await Connection.inspect(bases, probe: probe) }
            t = n
            return n
        }
        let report = await task.value
        racing.withLock { t in if t == task { t = nil } }
        if case .found(let b) = report.result {
            let moved = current.withLock { cur -> Bool in
                defer { cur = b }
                return cur != b
            }
            if moved {
                Diag.log("conn.address", ["picked": b, "of": bases.count])
                onPicked(b)
            }
        }
        return report
    }

    static let needsCheck = Notification.Name("Switchboard.connectionNeedsCheck")

    /// An error that says the address can't be reached now (worth trying
    /// the others), not that the server answered or the request was cancelled.
    static func unreachable(_ error: Error) -> Bool {
        guard let e = error as? URLError else { return false }
        switch e.code {
        case .cannotConnectToHost, .cannotFindHost, .dnsLookupFailed, .notConnectedToInternet,
             .timedOut, .networkConnectionLost, .secureConnectionFailed:
            return true
        default:
            return false
        }
    }

    /// An error that says the request never left: safe to send again elsewhere.
    static func neverSent(_ error: Error) -> Bool {
        guard let e = error as? URLError else { return false }
        return [.cannotConnectToHost, .cannotFindHost, .dnsLookupFailed, .notConnectedToInternet].contains(e.code)
    }

    /// Sends `attempt` to the current address; when it can't be reached and
    /// there are others, races them, and sends it once more to the winner
    /// when that is safe (a GET, or a request that never left).
    private func retrying<T>(_ method: String, _ attempt: (String) async throws -> T) async throws -> T {
        let used = base
        do {
            return try await attempt(used)
        } catch {
            if Connection.unreachable(error) || (error as? APIError)?.unauthorized == true {
                NotificationCenter.default.post(name: Self.needsCheck, object: self)
            }
            guard bases.count > 1, Connection.unreachable(error) else { throw error }
            guard case .found(let next) = await repick(), next != used,
                  method == "GET" || Connection.neverSent(error)
            else { throw error }
            return try await attempt(next)
        }
    }

    /// What a failed request means: when the pin check refused the server's
    /// key (the request is then cancelled), "the certificate changed";
    /// anything else as it is.
    static func explain(_ error: Error, keyMismatch: Bool) -> Error {
        if keyMismatch, error is URLError {
            return APIError(message: ServerTrust.message, keyChanged: true)
        }
        return error
    }

    static func eventRequest(base: String, after: Int64?, token: String) throws -> URLRequest {
        guard base.hasPrefix("https://"),
              var parts = URLComponents(string: base + API.eventsPath(after: after)), parts.host != nil
        else { throw APIError(message: "Bad server address") }
        parts.scheme = "wss"
        guard let url = parts.url else { throw APIError(message: "Bad server address") }
        var request = URLRequest(url: url, timeoutInterval: 40)
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        return request
    }

    /// Receives JSON events and the same colon-prefixed controls as SSE.
    @MainActor
    func readEvents(after: Int64?, token: String, send: @MainActor (ServerEvent?) -> Void) async throws {
        #if DEBUG
        if let transport = SessionPerfTransport.forBase(base) {
            try await transport.readEvents()
            return
        }
        #endif
        let request = try Self.eventRequest(base: base, after: after, token: token)
        let socket = session.webSocketTask(with: request)
        socket.maximumMessageSize = 16 << 20
        socket.resume()
        defer { socket.cancel() }
        do {
            try await withTaskCancellationHandler {
                while !Task.isCancelled {
                    // Heartbeats arrive every 15 s. A silent connection can
                    // otherwise linger after the phone changes networks.
                    let watchdog = Task {
                        try await Task.sleep(for: .seconds(40))
                        socket.cancel()
                    }
                    defer { watchdog.cancel() }
                    guard case .string(let frame) = try await socket.receive() else { continue }
                    if frame == ": reset" { send(nil) }
                    if !frame.hasPrefix(":") {
                        send(try JSONDecoder().decode(ServerEvent.self, from: Data(frame.utf8)))
                    }
                }
            } onCancel: {
                socket.cancel()
            }
        } catch {
            try Task.checkCancellation()
            if bases.count > 1 { await repick() }
            throw Connection.explain(error, keyMismatch: check.mismatched)
        }
    }

    /// Read one complete SSE event at a time and wait for the caller to
    /// consume it before reading the next one.
    func readStream(_ path: String, token: String?, consume: @Sendable (Data) async throws -> Void) async throws {
        let base = self.base
        do {
            #if DEBUG
            if let transport = SessionPerfTransport.forBase(base) {
                try await transport.readStream(path) { line in
                    if let data = try SessionEventReader.payload(line.utf8) {
                        try await consume(data)
                    }
                }
                return
            }
            #endif
            guard base.hasPrefix("https://"), let url = URL(string: base + path) else {
                throw APIError(message: "Bad server address: \(base)")
            }
            // A quiet stream pings every 15 seconds.
            var req = URLRequest(url: url, timeoutInterval: 40)
            if let token { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
            let (bytes, resp) = try await session.bytes(for: req)
            defer { bytes.task.cancel() }
            if let http = resp as? HTTPURLResponse, http.statusCode >= 300 {
                throw APIError(message: "Server answered \(http.statusCode)", unauthorized: http.statusCode == 401)
            }
            var reader = SessionEventReader()
            for try await byte in bytes {
                if let data = try reader.read(byte) {
                    try Task.checkCancellation()
                    try await consume(data)
                }
            }
            try reader.finish()
        } catch {
            try Task.checkCancellation()
            if bases.count > 1, Connection.unreachable(error) { await repick() }
            throw Connection.explain(error, keyMismatch: check.mismatched)
        }
    }

    func readSnapshot(_ path: String, token: String) async throws -> NativeSnapshot {
        try await retrying("GET") { base in
            var reader = NativeSnapshotReader()
            #if DEBUG
            if let transport = SessionPerfTransport.forBase(base) {
                let data = try await transport.response("GET", path)
                for byte in data { try reader.read(byte) }
                try Task.checkCancellation()
                return try reader.finish()
            }
            #endif
            guard base.hasPrefix("https://"), let url = URL(string: base + path) else {
                throw APIError(message: "Bad server address: \(base)")
            }
            var req = URLRequest(url: url)
            req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
            do {
                let (file, response) = try await session.download(for: req)
                defer { try? FileManager.default.removeItem(at: file) }
                if let http = response as? HTTPURLResponse, http.statusCode >= 300 {
                    throw APIError(message: "Server answered \(http.statusCode)", unauthorized: http.statusCode == 401,
                                   status: http.statusCode)
                }
                let input = try FileHandle(forReadingFrom: file)
                defer { try? input.close() }
                try FileManager.default.removeItem(at: file)
                while let chunk = try input.read(upToCount: 64 << 10), !chunk.isEmpty {
                    try Task.checkCancellation()
                    for byte in chunk { try reader.read(byte) }
                }
                try Task.checkCancellation()
                return try reader.finish()
            } catch {
                try Task.checkCancellation()
                throw Connection.explain(error, keyMismatch: check.mismatched)
            }
        }
    }

    /// POSTs a body that is JSON already; only the status matters.
    func post(raw body: Data, _ path: String, token: String?) async throws {
        try await retrying("POST") { base in try await post(raw: body, path, token: token, at: base) }
    }

    private func post(raw body: Data, _ path: String, token: String?, at base: String) async throws {
        guard base.hasPrefix("https://"), let url = URL(string: base + path) else {
            throw APIError(message: "Bad server address: \(base)")
        }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        if let token { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = body
        let resp: URLResponse
        do {
            (_, resp) = try await session.data(for: req)
        } catch {
            throw Connection.explain(error, keyMismatch: check.mismatched)
        }
        if let http = resp as? HTTPURLResponse, http.statusCode >= 300 {
            throw APIError(message: "Server answered \(http.statusCode)", unauthorized: http.statusCode == 401, status: http.statusCode)
        }
    }

    /// `timeout`: for the few calls that wait on purpose (a machine's check), longer than the default 8 s.
    func call<T: Decodable>(_ method: String, _ path: String, token: String?, body: (any Encodable & Sendable)? = nil,
                            timeout: TimeInterval? = nil) async throws -> T {
        try await retrying(method) { base in
            try await call(method, path, token: token, body: body, timeout: timeout, at: base)
        }
    }

    private func call<T: Decodable>(_ method: String, _ path: String, token: String?, body: (any Encodable & Sendable)?,
                                    timeout: TimeInterval?, at base: String) async throws -> T {
        #if DEBUG
        if let transport = SessionPerfTransport.forBase(base) {
            let data = try await transport.response(method, path)
            return try JSONDecoder().decode(T.self, from: data)
        }
        #endif
        guard base.hasPrefix("https://"), let url = URL(string: base + path) else {
            throw APIError(message: "Bad server address: \(base)")
        }
        var req = URLRequest(url: url)
        if let timeout { req.timeoutInterval = timeout }
        req.httpMethod = method
        if let token { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        if let body {
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = try JSONEncoder().encode(body)
        }
        let data: Data, resp: URLResponse
        do {
            (data, resp) = try await session.data(for: req)
        } catch {
            throw Connection.explain(error, keyMismatch: check.mismatched)
        }
        if let http = resp as? HTTPURLResponse, http.statusCode >= 300 {
            let msg = (try? JSONDecoder().decode([String: String].self, from: data))?["error"]
            throw APIError(message: msg ?? "Server answered \(http.statusCode)", unauthorized: http.statusCode == 401,
                           status: http.statusCode)
        }
        return try JSONDecoder().decode(T.self, from: data)
    }
}

/// Trusts exactly one server key: the SHA-256 of its uncompressed P-256 point,
/// base64url without padding (the same pin `switchboard serve` prints). No CA
/// and no host name check: the pin names the one server paired with. A server
/// with another key is refused, and reported once (onMismatch) until it
/// presents the right key again.
final class PinCheck: NSObject, URLSessionTaskDelegate, Sendable {
    // Keep every request on the pinned endpoint, including the WebSocket handshake.
    func urlSession(_ session: URLSession, task: URLSessionTask,
                    willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest) async -> URLRequest? { nil }

    let pin: String
    private let onMismatch: @Sendable () -> Void
    private let state = OSAllocatedUnfairLock(initialState: false)

    init(pin: String, onMismatch: @escaping @Sendable () -> Void = {}) {
        self.pin = pin
        self.onMismatch = onMismatch
    }

    /// The last server seen had another key.
    var mismatched: Bool { state.withLock { $0 } }

    /// Whether `trust`'s leaf key is the pinned one; a change to "no" is reported.
    func evaluate(_ trust: SecTrust) -> Bool {
        let ok = PinCheck.matches(trust, pin: pin)
        let newly = state.withLock { was -> Bool in
            defer { was = !ok }
            return !ok && !was
        }
        if newly { onMismatch() }
        return ok
    }

    static func matches(_ trust: SecTrust, pin: String) -> Bool {
        guard let cert = (SecTrustCopyCertificateChain(trust) as? [SecCertificate])?.first,
              let key = SecCertificateCopyKey(cert),
              let raw = SecKeyCopyExternalRepresentation(key, nil) as Data?
        else { return false }
        return encode(raw) == pin
    }

    func urlSession(_ session: URLSession, didReceive challenge: URLAuthenticationChallenge) async
        -> (URLSession.AuthChallengeDisposition, URLCredential?)
    {
        guard challenge.protectionSpace.authenticationMethod == NSURLAuthenticationMethodServerTrust,
              let trust = challenge.protectionSpace.serverTrust
        else {
            print("switchboard: refused a connection: method \(challenge.protectionSpace.authenticationMethod), host \(challenge.protectionSpace.host)")
            return (.cancelAuthenticationChallenge, nil)
        }
        guard evaluate(trust) else {
            print("switchboard: refused \(challenge.protectionSpace.host): not the paired server's key")
            return (.cancelAuthenticationChallenge, nil)
        }
        return (.useCredential, URLCredential(trust: trust))
    }

    static func encode(_ key: Data) -> String {
        Data(SHA256.hash(data: key)).base64EncodedString()
            .replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
    }
}

/// The mismatch callback of a Connection's PinCheck, set once the
/// connection exists (the check is made before it).
final class MismatchHook: Sendable {
    private let fn = OSAllocatedUnfairLock<(@Sendable () -> Void)?>(initialState: nil)
    func set(_ f: @escaping @Sendable () -> Void) { fn.withLock { $0 = f } }
    func fire() { fn.withLock { $0 }?() }
}

/// Whether the paired server's key changed (TN-494): set when the pin check
/// refuses a server, so the app shows "server certificate changed, pair
/// again" (KeyChangedView) instead of a network error on every screen.
@MainActor @Observable
final class ServerTrust {
    static let shared = ServerTrust()
    private(set) var keyChanged = false

    nonisolated static let message = "The server's certificate changed. If it was rotated (switchboard cert rotate), pair this iPhone again."

    func report() {
        if !keyChanged { Diag.log("pair.key_changed") }
        keyChanged = true
    }

    func reset() { keyChanged = false }
}

/// Where the paired server is (UserDefaults) and this iPhone's token for it
/// (the keychain, this device only).
struct Pairing: Codable, Equatable, Sendable {
    /// The address that answered last.
    let url: String
    let pin: String
    let device: String
    /// Every address of the server (TN-472); nil in a pairing saved before.
    var urls: [String]? = nil

    /// Every address, the one that answered last first.
    var addresses: [String] {
        [url] + (urls ?? []).filter { $0 != url }
    }

    /// The same pairing with `address` (one of its own) first.
    func remembering(_ address: String) -> Pairing {
        guard addresses.contains(address) else { return self }
        return Pairing(url: address, pin: pin, device: device, urls: [address] + addresses.filter { $0 != address })
    }

    /// Saves `address` as the one to try first, if the saved pairing is
    /// still the one with `pin` (the token stays where it is).
    static func remember(_ address: String, pin: String) {
        guard let data = UserDefaults.standard.data(forKey: key),
              let p = try? JSONDecoder().decode(Pairing.self, from: data), p.pin == pin
        else { return }
        let q = p.remembering(address)
        if q != p, let out = try? JSONEncoder().encode(q) {
            UserDefaults.standard.set(out, forKey: key)
        }
    }

    private static let key = "pairing"

    static func load() -> (Pairing, String)? {
        guard let data = UserDefaults.standard.data(forKey: key),
              let p = try? JSONDecoder().decode(Pairing.self, from: data),
              let token = Keychain.token
        else { return nil }
        return (p, token)
    }

    func save(token: String) throws {
        try Keychain.store(token)
        UserDefaults.standard.set(try JSONEncoder().encode(self), forKey: Pairing.key)
    }

    static func forget() {
        Keychain.remove()
        UserDefaults.standard.removeObject(forKey: key)
    }

    var shortPin: String { String(pin.prefix(12)) }
}

/// A switchboard://pair?url=…&url=…&pin=…&code=… link, from `switchboard
/// pair`: every address of the server (TN-472; one in a link from before).
struct PairLink: Equatable, Identifiable {
    let urls: [String]
    let pin: String
    let code: String
    var id: String { code }
    var url: String { urls[0] }

    init?(_ text: String) {
        guard let c = URLComponents(string: text.trimmingCharacters(in: .whitespacesAndNewlines)),
              c.scheme == "switchboard", c.host == "pair",
              let items = c.queryItems,
              let pin = items.first(where: { $0.name == "pin" })?.value, !pin.isEmpty,
              let code = items.first(where: { $0.name == "code" })?.value, !code.isEmpty
        else { return nil }
        let urls = items.filter { $0.name == "url" }.compactMap(\.value).filter { !$0.isEmpty }
        // No plain HTTP: one http:// address refuses the whole link.
        guard !urls.isEmpty, urls.allSatisfy({ $0.hasPrefix("https://") }) else { return nil }
        self.urls = urls
        self.pin = pin
        self.code = code
    }

    /// Tries every address at once, then trades the one-time code for a
    /// token at the first that answered, over a connection already pinned to
    /// the key in the link, and saves the pairing.
    func claim(name: String) async throws -> (Pairing, String) {
        struct Device: Decodable { let id: String }
        struct Claimed: Decodable { let token: String; let device: Device }
        let pin = self.pin
        var at = url
        if urls.count > 1 {
            switch await Connection.race(urls, probe: { await Connection.probe($0, pin: pin) }) {
            case .found(let b): at = b
            case .otherKey: throw APIError(message: "The server answered with another key than the code's. Make a new code with switchboard pair.", keyChanged: true)
            case .unauthorized, .unreachable: throw APIError(message: "None of the server's addresses answered: \(urls.joined(separator: ", "))")
            }
        }
        let conn = Connection(base: at, pin: pin)
        let out: Claimed = try await conn.call("POST", "/pair/claim", token: nil, body: ["code": code, "name": name])
        let p = Pairing(url: at, pin: pin, device: out.device.id, urls: urls).remembering(at)
        try p.save(token: out.token)
        return (p, out.token)
    }
}

enum Keychain {
    private static var query: [String: Any] { [
        kSecClass as String: kSecClassGenericPassword,
        kSecAttrService as String: "org.thenets.switchboard",
        kSecAttrAccount as String: "token",
    ] }

    static var token: String? {
        var q = query
        q[kSecReturnData as String] = true
        var out: CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    static func store(_ token: String) throws {
        remove()
        var q = query
        q[kSecValueData as String] = Data(token.utf8)
        q[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let status = SecItemAdd(q as CFDictionary, nil)
        if status != errSecSuccess {
            throw APIError(message: "Couldn't keep the token in the keychain (\(status))")
        }
    }

    static func remove() {
        SecItemDelete(query as CFDictionary)
    }
}

/// A message's body: `voice` only when it was dictated; `conversation`
/// only for a turn of a voice conversation (a spoken goodbye ends it);
/// `interrupted` only for the turn he began by talking over a reply.
struct MessageBody: Encodable, Sendable {
    let text: String
    var mode: String? = nil
    let voice: Bool?
    var conversation: Bool? = nil
    var interrupted: Bool? = nil
    /// A dictated draft before hand fixes (docs/vocab.md).
    var heard: String? = nil

    init(text: String, mode: String? = nil, voice: Bool?, conversation: Bool? = nil) {
        self.text = text
        self.mode = mode
        self.voice = voice
        self.conversation = conversation
    }
}

extension API {
    func prewarmHostSpeech(locale: String) async throws -> Bool {
        try await conn.readHostSpeech("", locale: locale, token: token) { _ in }
    }

    func readHostSpeech(_ text: String, locale: String, consume: HostSpeechFrames.Consumer) async throws {
        _ = try await conn.readHostSpeech(text, locale: locale, token: token, consume: consume)
    }
}

extension Connection {
    private struct SpeechRequest: Encodable {
        let text: String
        let locale: String
    }

    fileprivate func readHostSpeech(_ text: String, locale: String, token: String,
                                   consume: HostSpeechFrames.Consumer) async throws -> Bool {
        let base = self.base
        guard base.hasPrefix("https://"), let url = URL(string: base + "/tts") else {
            throw APIError(message: "Bad server address: \(base)")
        }
        var request = URLRequest(url: url, timeoutInterval: text.isEmpty ? 20 : 8)
        if text.isEmpty { request.setValue("wait", forHTTPHeaderField: "X-Switchboard-Warmup") }
        request.httpMethod = "POST"
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.setValue("application/octet-stream", forHTTPHeaderField: "Accept")
        request.httpBody = try JSONEncoder().encode(SpeechRequest(text: text, locale: locale))
        do {
            let (bytes, response) = try await session.bytes(for: request)
            let task = bytes.task
            defer { task.cancel() }
            // Also cancel the transfer while the consumer is waiting for space in the player.
            return try await withTaskCancellationHandler {
                guard let http = response as? HTTPURLResponse else {
                    throw APIError(message: "Invalid host speech response.")
                }
                let expected = text.isEmpty ? 204 : 200
                guard http.statusCode == expected else {
                    throw APIError(message: "Server answered \(http.statusCode)", unauthorized: http.statusCode == 401,
                                   status: http.statusCode)
                }
                if text.isEmpty { return http.value(forHTTPHeaderField: "X-Switchboard-Warmup") == "ready" }
                guard http.mimeType?.lowercased() == "application/octet-stream" else {
                    throw APIError(message: "Invalid host speech content type.")
                }
                try await HostSpeechFrames.read(bytes, consume: consume)
                return true
            } onCancel: {
                task.cancel()
            }
        } catch {
            try Task.checkCancellation()
            throw Connection.explain(error, keyMismatch: check.mismatched)
        }
    }
}

enum HostSpeechFrames {
    static let maxFrameBytes = 32_768
    typealias Consumer = @Sendable (Data) async throws -> Void

    enum FramingError: Error, Equatable {
        case invalidLength
        case prematureEOF
    }

    /// Pulls one frame at a time. The consumer can suspend reads while playback catches up.
    static func read<Bytes: AsyncSequence>(_ bytes: Bytes, consume: Consumer) async throws where Bytes.Element == UInt8 {
        var iterator = bytes.makeAsyncIterator()
        while true {
            var length: UInt32 = 0
            for _ in 0..<4 {
                guard let byte = try await iterator.next() else { throw FramingError.prematureEOF }
                length = (length << 8) | UInt32(byte)
            }
            try Task.checkCancellation()
            if length == 0 { return }
            guard length <= UInt32(maxFrameBytes), length.isMultiple(of: 2) else { throw FramingError.invalidLength }
            var pcm = Data(capacity: Int(length))
            for _ in 0..<length {
                guard let byte = try await iterator.next() else { throw FramingError.prematureEOF }
                pcm.append(byte)
            }
            try Task.checkCancellation()
            try await consume(pcm)
        }
    }
}
