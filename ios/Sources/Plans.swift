import Foundation

// The Tasks tab's model (TN-502, docs/tasks.md): a task is a plan of steps
// Luiz builds by conversation with one channel, then runs now, every so
// often, on a day, or when a task in another channel ends. The server calls
// it a Plan (`Task` is one message); these types decode its JSON tolerantly
// (optional fields are left out when empty, and a Go nil slice is `null`).
// The view is TasksTab.swift and TaskPage.swift.

// MARK: - The server's types

/// A task (the server's Plan).
struct Plan: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    let channel: String
    var title: String
    var steps: [PlanStep]
    var revisions: [PlanRevision]
    var stepSeq: Int
    var trigger: PlanTrigger
    var runs: [PlanRun]
    var log: [PlanLogLine]
    var paused: Bool
    var pausedWhy: String?
    var failures: Int
    var maxRetries: Int
    var limitMin: Int
    var lastRun: String?
    var lastTask: String?
    var createdBy: String?
    var created: String?
    var updated: String?
}

// In an extension: the memberwise init stays (the demo builds plans).
extension Plan {
    private enum CodingKeys: String, CodingKey {
        case id, channel, title, steps, revisions, step_seq, trigger, runs, log, paused, paused_why,
             failures, max_retries, limit_min, last_run, last_task, created_by, created, updated
    }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        channel = try c.decodeIfPresent(String.self, forKey: .channel) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        steps = try c.decodeIfPresent([PlanStep].self, forKey: .steps) ?? []
        revisions = try c.decodeIfPresent([PlanRevision].self, forKey: .revisions) ?? []
        stepSeq = try c.decodeIfPresent(Int.self, forKey: .step_seq) ?? 0
        trigger = try c.decodeIfPresent(PlanTrigger.self, forKey: .trigger) ?? PlanTrigger(kind: "now")
        runs = try c.decodeIfPresent([PlanRun].self, forKey: .runs) ?? []
        log = try c.decodeIfPresent([PlanLogLine].self, forKey: .log) ?? []
        paused = try c.decodeIfPresent(Bool.self, forKey: .paused) ?? false
        pausedWhy = try c.decodeIfPresent(String.self, forKey: .paused_why)
        failures = try c.decodeIfPresent(Int.self, forKey: .failures) ?? 0
        maxRetries = try c.decodeIfPresent(Int.self, forKey: .max_retries) ?? 0
        limitMin = try c.decodeIfPresent(Int.self, forKey: .limit_min) ?? 0
        lastRun = try c.decodeIfPresent(String.self, forKey: .last_run)
        lastTask = try c.decodeIfPresent(String.self, forKey: .last_task)
        createdBy = try c.decodeIfPresent(String.self, forKey: .created_by)
        created = try c.decodeIfPresent(String.self, forKey: .created)
        updated = try c.decodeIfPresent(String.self, forKey: .updated)
    }
}

/// One step of the plan as it is now.
struct PlanStep: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    var text: String
    var needs_approval: Bool? = nil
    var depends_on: [String]? = nil
    /// luiz, channel or main.
    var author: String? = nil
    /// The channel's (or the main session's) reason for its change.
    var why: String? = nil
    /// The revision that last changed it (what Undo takes back).
    var rev: Int? = nil
    /// The finished step this one was made from (a locked step's edit).
    var replaces: String? = nil

    var needsApproval: Bool { needs_approval ?? false }
    var dependsOn: [String] { depends_on ?? [] }
}

/// One change to the plan; history is never pruned.
struct PlanRevision: Decodable, Identifiable, Hashable, Sendable {
    let n: Int
    var time: String? = nil
    var author: String? = nil
    var why: String? = nil
    /// create, add, edit, remove, trigger, title, undo.
    var op: String
    var step: String? = nil
    var before: PlanStep? = nil
    var after: PlanStep? = nil
    var index: Int? = nil
    var trigger_before: PlanTrigger? = nil
    var trigger_after: PlanTrigger? = nil
    var title_before: String? = nil
    var title_after: String? = nil
    /// An undo: the revision it took back.
    var undoes: Int? = nil
    /// Made while this run was going.
    var run: String? = nil

    var id: Int { n }
}

/// When a task runs.
struct PlanTrigger: Codable, Hashable, Sendable {
    /// now, every, on, event.
    var kind: String
    /// A Go duration ("6h0m0s").
    var every: String? = nil
    var at: String? = nil
    /// "done:<channel id>" or "failed:<channel id>".
    var event: String? = nil
    var next_run: String? = nil
}

/// One run of a task: its own state for every step.
struct PlanRun: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    var n: Int
    /// running, waiting, done, failed, cancelled.
    var status: String
    var origin: String?
    var rev: Int
    var started: String?
    var ended: String?
    var note: String?
    var steps: [RunStep]
    var session: String?

    /// Going: running, or waiting on an approval.
    var isOpen: Bool { status == "running" || status == "waiting" }

    func state(of step: String) -> RunStep? { steps.first { $0.step == step } }
}

extension PlanRun {
    private enum CodingKeys: String, CodingKey { case id, n, status, origin, rev, started, ended, note, steps, session }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        n = try c.decodeIfPresent(Int.self, forKey: .n) ?? 0
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        origin = try c.decodeIfPresent(String.self, forKey: .origin)
        rev = try c.decodeIfPresent(Int.self, forKey: .rev) ?? 0
        started = try c.decodeIfPresent(String.self, forKey: .started)
        ended = try c.decodeIfPresent(String.self, forKey: .ended)
        note = try c.decodeIfPresent(String.self, forKey: .note)
        steps = try c.decodeIfPresent([RunStep].self, forKey: .steps) ?? []
        session = try c.decodeIfPresent(String.self, forKey: .session)
    }
}

/// A step's state within one run.
struct RunStep: Decodable, Hashable, Sendable {
    let step: String
    /// pending, running, done, waiting, redone, failed, skipped, approved.
    var state: String
    var task: String? = nil
    /// Its approval request while it waits (POST /requests/{id}/approve).
    var request: String? = nil
    var started: String? = nil
    var ended: String? = nil
    var result: String? = nil
    var redos: Int? = nil
    var attempt: Int? = nil
    /// The step's text when the run took it.
    var text: String? = nil

    /// The run finished it: it can't change in this run (the server's
    /// `Run.locked`). An edit to it becomes a new step.
    var isLocked: Bool { ["done", "failed", "skipped"].contains(state) }
    /// Waiting on Luiz's yes.
    var awaitsApproval: Bool { state == "waiting" && !(request ?? "").isEmpty }
}

/// A line of the task's log: a skipped run, an approval, a note.
struct PlanLogLine: Decodable, Hashable, Sendable {
    var time: String? = nil
    var kind: String? = nil
    var run: String? = nil
    var step: String? = nil
    var text: String
}

/// What an edit did (POST /plans/{id}/edit, /undo).
struct PlanEditResult: Decodable, Sendable {
    var rev: Int? = nil
    var step: String? = nil
    var new_step: Bool? = nil
    /// Why it didn't go as asked ("step s2 is already done in this run, so…").
    var note: String? = nil
    var plan: Plan
}

/// One message of the task's conversation (the server's Task): those with
/// no run are the planning conversation; a run's step messages have one.
struct PlanMessage: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    var text: String
    var status: String
    var reply: String? = nil
    var note: String? = nil
    var spoken: String? = nil
    var voice: Bool? = nil
    var hung_up: Bool? = nil
    var run: String? = nil
    var step: String? = nil
    var created: String? = nil

    var session: String? = nil
    var final: String? = nil
    var incidents: [WorkerIncident]? = nil
    var assistant: Bool? = nil
    var delegation: TaskDelegation? = nil

    var isPlanning: Bool { (run ?? "").isEmpty }
    var isOpen: Bool { ["queued", "running", "waiting"].contains(status) }
}

/// One delivery in a plan, in message order even when its worker changed.
struct PlanTurn: Identifiable {
    let message: PlanMessage
    let items: [NativeItem]
    /// A spoken reply can close the plan message before the harness ends its turn.
    var ownsTail = false
    var id: String { message.id }

    var requests: Set<String> {
        Set(items.compactMap { $0.type == "permission" && $0.status == "waiting" ? $0.request : nil })
    }

    /// A terminal or missing journal can still have a full answer. Avoid
    /// echoing the same text already displayed by the native transcript.
    var fallback: String? {
        let candidates = [message.final, message.reply].compactMap { $0?.trimmingCharacters(in: .whitespacesAndNewlines) }
        guard let text = candidates.first(where: { !$0.isEmpty }) else { return nil }
        let shown = items.contains {
            $0.parent == nil && $0.type == "assistant_text" && $0.text?.trimmingCharacters(in: .whitespacesAndNewlines) == text
        }
        return shown ? nil : text
    }

    static func map(_ messages: [PlanMessage], transcripts: [String: NativeTranscript]) -> [PlanTurn] {
        #if DEBUG
        SessionPerfStats.increment("model", "turnMaps")
        #endif
        var replies: [String: [NativeItem]] = [:]
        var tails: Set<String> = []
        for (session, group) in Dictionary(grouping: messages, by: { $0.session ?? "" }) {
            guard !session.isEmpty, let transcript = transcripts[session] else { continue }
            let ids = Set(group.map(\.id))
            var owner: String?
            var helpers: [String: String] = [:]
            var selected: [String: [String]] = [:]
            // Read boundaries before decoding display fields. Even an unreadable
            // or untagged input ends the preceding message's claim on the stream.
            for id in transcript.order {
                guard let fields = transcript.raw[id]?.object else { continue }
                let type = fields["type"]?.string
                if type == "user_message" {
                    owner = fields["task"]?.string.flatMap { ids.contains($0) ? $0 : nil }
                    continue // the plan message supplies the bubble
                }
                // A helper may report back after another delivery has started.
                let helper = type == "subagent_message" ? fields["subagent"]?.string : fields["parent"]?.string
                let task: String?
                if let helper { task = helpers[helper] } else { task = owner }
                if let task {
                    if type == "subagent" { helpers[id] = task }
                    selected[task, default: []].append(id)
                }
                if type == "turn" && fields["parent"]?.string == nil { owner = nil }
            }
            if let owner { tails.insert(owner) }
            for (task, keys) in selected { replies[task] = transcript.decoded(keys) }
        }
        return messages.map { PlanTurn(message: $0, items: replies[$0.id] ?? [], ownsTail: tails.contains($0.id)) }
    }
}

/// One change Luiz makes (POST /plans/{id}/edit). nil fields stay as they are.
struct PlanEdit: Encodable, Sendable {
    var op: String
    var step: String? = nil
    /// add: after this step ("^" first, nil last).
    var after: String? = nil
    var text: String? = nil
    var needs_approval: Bool? = nil
    var depends_on: [String]? = nil
    var trigger: PlanTrigger? = nil
    var title: String? = nil
}

extension API {
    /// Every channel's tasks, newest first.
    func plans() async throws -> [Plan] {
        let list: [Plan]? = try await call("GET", "/plans?channel=all")
        return list ?? []
    }

    func plan(_ id: String) async throws -> Plan {
        try await call("GET", "/plans/\(id)")
    }

    /// A new task in `channel`, planned by conversation: his first words go
    /// to the channel, which writes the steps.
    func createPlan(channel: String, text: String, voice: Bool) async throws -> Plan {
        struct Body: Encodable { let channel, text: String; let voice: Bool }
        return try await call("POST", "/plans", body: Body(channel: channel, text: text, voice: voice))
    }

    func editPlan(_ id: String, _ edit: PlanEdit) async throws -> PlanEditResult {
        try await call("POST", "/plans/\(id)/edit", body: edit)
    }

    func undoPlan(_ id: String, rev: Int) async throws -> PlanEditResult {
        try await call("POST", "/plans/\(id)/undo", body: ["rev": rev])
    }

    /// run, cancel, pause, resume.
    func planOp(_ id: String, _ op: String) async throws -> Plan {
        try await call("POST", "/plans/\(id)/\(op)")
    }

    func deletePlan(_ id: String) async throws {
        let _: [String: Bool] = try await call("DELETE", "/plans/\(id)")
    }

    /// The task's conversation, oldest first.
    func planMessages(_ id: String) async throws -> [PlanMessage] {
        let list: [PlanMessage]? = try await call("GET", "/plans/\(id)/messages")
        return list ?? []
    }

    /// Luiz's words to the task's channel. `conversation`: a turn of the
    /// live conversation (the reply is read aloud).
    @discardableResult
    func sendPlanMessage(_ id: String, text: String, voice: Bool, conversation: Bool = false,
                         heard: String? = nil) async throws -> AgentTask {
        var body = MessageBody(text: text, voice: voice ? true : nil, conversation: conversation ? true : nil)
        body.heard = voice ? heard : nil
        return try await call("POST", "/plans/\(id)/messages", body: body)
    }
}

// MARK: - Reading a plan

extension Plan {
    /// The run going now (running or waiting), if any.
    var openRun: PlanRun? { runs.last { $0.isOpen } }
    /// The newest run.
    var latestRun: PlanRun? { runs.max { $0.n < $1.n } }
    var isTimed: Bool { ["every", "on", "event"].contains(trigger.kind) }

    /// A step's state in the open run (nil: no run going, or not in it).
    func runState(_ step: String) -> RunStep? { openRun?.state(of: step) }

    /// The run finished the step: an edit to it becomes a new step.
    func isLocked(_ step: String) -> Bool { runState(step)?.isLocked ?? false }

    /// The open run's steps waiting on Luiz's yes, in the plan's order.
    var waitingApprovals: [RunStep] {
        guard let run = openRun else { return [] }
        return run.steps.filter(\.awaitsApproval)
    }

    func step(_ id: String) -> PlanStep? { steps.first { $0.id == id } }

    func revision(_ n: Int) -> PlanRevision? { revisions.first { $0.n == n } }

    /// Revisions a later undo took back. Newest first: an undo that was
    /// itself undone takes nothing back.
    var undone: Set<Int> {
        var taken = Set<Int>()
        for r in revisions.sorted(by: { $0.n > $1.n }) where r.op == "undo" && !taken.contains(r.n) {
            if let u = r.undoes { taken.insert(u) }
        }
        return taken
    }

    /// A revision can be undone unless it made the task or was undone already.
    func canUndo(_ n: Int) -> Bool {
        guard let r = revision(n), r.op != "create" else { return false }
        return !undone.contains(n)
    }

    /// The step's last change, when the channel (or the main session) made
    /// it: what the step shows as its author, with Undo.
    func otherAuthorsChange(_ step: PlanStep) -> PlanRevision? {
        guard let author = step.author, author != "luiz", let n = step.rev, canUndo(n) else { return nil }
        return revision(n)
    }

    /// The day a finished task ended: its last run's end, else its last run.
    var endedAt: Date? {
        ServerTime.parse(latestRun?.ended) ?? ServerTime.parse(lastRun) ?? ServerTime.parse(latestRun?.started)
    }
}

/// Words for a task's states, shared by the row and the page.
enum PlanText {
    /// "Every 6 hours", "On Dec 14 at 09:00", "When #infra finishes a task",
    /// "Run by hand".
    static func trigger(_ t: PlanTrigger, channelName: (String) -> String, now: Date = Date()) -> String {
        switch t.kind {
        case "every": return "Every " + humanDuration(t.every ?? "")
        case "on":
            guard let at = ServerTime.parse(t.at) else { return "Once" }
            return "On " + dayAndTime(at, now: now)
        case "event":
            let parts = (t.event ?? "").split(separator: ":", maxSplits: 1).map(String.init)
            let ch = parts.count == 2 ? "#" + channelName(parts[1]) : "another channel"
            return parts.first == "failed" ? "When a task in \(ch) fails" : "When a task in \(ch) is done"
        default: return "Run by hand"
        }
    }

    /// Go's "6h0m0s" → "6 hours"; "30m0s" → "30 minutes"; "24h0m0s" → "day".
    static func humanDuration(_ go: String) -> String {
        var h = 0, m = 0, num = ""
        for c in go {
            if c.isNumber { num.append(c); continue }
            if c == "h" { h = Int(num) ?? 0 }
            if c == "m" { m = Int(num) ?? 0 }
            num = ""
        }
        if h == 24 && m == 0 { return "day" }
        if h > 0 && m == 0 { return h == 1 ? "hour" : "\(h) hours" }
        if h == 0 && m > 0 { return "\(m) minutes" }
        if h > 0 { return "\(h) h \(m) min" }
        return go
    }

    /// "today at 06:38", "tomorrow at 09:00", "Dec 14 at 09:00".
    static func dayAndTime(_ d: Date, now: Date, calendar: Calendar = .current) -> String {
        let f = DateFormatter()
        f.calendar = calendar
        f.timeZone = calendar.timeZone
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "HH:mm"
        let time = f.string(from: d)
        if calendar.isDate(d, inSameDayAs: now) { return "today at \(time)" }
        if let tomorrow = calendar.date(byAdding: .day, value: 1, to: now), calendar.isDate(d, inSameDayAs: tomorrow) {
            return "tomorrow at \(time)"
        }
        f.dateFormat = "MMM d"
        return f.string(from: d) + " at \(time)"
    }

    /// A run's state in a few words.
    static func runStatus(_ s: String) -> String {
        switch s {
        case "running": "Running"
        case "waiting": "Waiting for you"
        case "done": "Done"
        case "failed": "Failed"
        case "cancelled": "Cancelled"
        default: s.capitalized
        }
    }

    /// A step's state in a run, in a few words.
    static func stepState(_ s: String) -> String {
        switch s {
        case "pending": "Not started"
        case "running": "Running"
        case "done": "Done"
        case "needs_ssh": "Attempt failed · waiting for SSH renewal"
        case "waiting": "Waits for your yes"
        case "redone": "Sent back"
        case "failed": "Failed"
        case "skipped": "Skipped"
        case "approved": "Approved"
        default: s
        }
    }

    /// Who made a change.
    static func author(_ a: String?) -> String {
        switch a {
        case "channel": "channel"
        case "main": "main session"
        default: "you"
        }
    }
}

// MARK: - The groups

/// The Tasks tab's groups (TN-502), aligned with the Sessions tab's
/// (SessionBoard): Needs you, Running, Scheduled, and Finished by day.
struct TaskBoard {
    /// One day of Finished.
    struct Day: Equatable, Identifiable {
        let title: String
        let plans: [Plan]
        var id: String { title }
    }

    /// A step waits on his yes, or a task to run by hand he hasn't run yet.
    var needsYou: [Plan] = []
    /// A run is going.
    var running: [Plan] = []
    /// Waits for its time or its event (next run first; paused ones last).
    var scheduled: [Plan] = []
    /// Ran by hand, or a one-off whose day came, and the run ended: by the
    /// day it ended, newest first.
    var finished: [Day] = []

    var finishedCount: Int { finished.reduce(0) { $0 + $1.plans.count } }
    var isEmpty: Bool { needsYou.isEmpty && running.isEmpty && scheduled.isEmpty && finished.isEmpty }

    enum Group: Equatable { case needsYou, running, scheduled, finished }

    /// Where one task goes.
    static func group(_ p: Plan) -> Group {
        if let run = p.openRun {
            return run.steps.contains(where: \.awaitsApproval) ? .needsYou : .running
        }
        switch p.trigger.kind {
        case "every", "event": return .scheduled
        case "on":
            // A one-off whose day came and went: done with.
            return p.trigger.next_run == nil && !p.runs.isEmpty ? .finished : .scheduled
        default:
            // To run by hand: never run, it waits for him to plan and run it.
            return p.runs.isEmpty && p.lastRun == nil ? .needsYou : .finished
        }
    }

    static func build(_ plans: [Plan], now: Date, calendar: Calendar = .current) -> TaskBoard {
        var board = TaskBoard()
        var done: [Plan] = []
        let newest = plans.sorted { (ServerTime.parse($0.updated) ?? .distantPast) > (ServerTime.parse($1.updated) ?? .distantPast) }
        for p in newest {
            switch group(p) {
            case .needsYou: board.needsYou.append(p)
            case .running: board.running.append(p)
            case .scheduled: board.scheduled.append(p)
            case .finished: done.append(p)
            }
        }
        board.scheduled.sort { a, b in
            if a.paused != b.paused { return !a.paused }
            let x = ServerTime.parse(a.trigger.next_run) ?? .distantFuture
            let y = ServerTime.parse(b.trigger.next_run) ?? .distantFuture
            return x < y
        }
        done.sort { ($0.endedAt ?? .distantPast) > ($1.endedAt ?? .distantPast) }
        var days: [(key: Date?, title: String, plans: [Plan])] = []
        for p in done {
            let at = p.endedAt
            let key = at.map { calendar.startOfDay(for: $0) }
            if let i = days.firstIndex(where: { $0.key == key }) {
                days[i].plans.append(p)
            } else {
                days.append((key, SessionBoard.dayTitle(at, now: now, calendar: calendar), [p]))
            }
        }
        board.finished = days.map { Day(title: $0.title, plans: $0.plans) }
        return board
    }

    /// The line under a row's title: what he must do, how far the run is,
    /// when it runs next, or how it ended.
    static func detail(_ p: Plan, channelName: (String) -> String, now: Date = Date()) -> String {
        if let run = p.openRun {
            if run.steps.contains(where: { $0.state == "needs_ssh" }) { return PlanText.stepState("needs_ssh") }
            if let w = run.steps.first(where: \.awaitsApproval) {
                return "Approve step \(stepNumber(w.step, in: p)): " + (p.step(w.step)?.text ?? w.text ?? w.step)
            }
            let total = run.steps.count
            let done = run.steps.filter { $0.isLocked }.count
            if let cur = run.steps.first(where: { $0.state == "running" }) {
                return "Running step \(stepNumber(cur.step, in: p)) of \(total)"
            }
            return "Run \(run.n) · \(done) of \(total) steps done"
        }
        switch group(p) {
        case .needsYou: return p.steps.isEmpty ? "Being planned · not run yet" : "Not run yet · \(p.steps.count) steps"
        case .scheduled:
            let when = PlanText.trigger(p.trigger, channelName: channelName, now: now)
            if p.paused { return when + " · paused" }
            if let next = ServerTime.parse(p.trigger.next_run) {
                return when + " · next run " + PlanText.dayAndTime(next, now: now)
            }
            return when
        default:
            let word = PlanText.runStatus(p.latestRun?.status ?? "done")
            if let at = p.endedAt { return "\(word) \(Ago.text(at, now: now))" }
            return word
        }
    }

    /// A step's place in the plan, 1-based ("s3" when it isn't in it anymore).
    static func stepNumber(_ id: String, in p: Plan) -> String {
        p.steps.firstIndex { $0.id == id }.map { String($0 + 1) } ?? id
    }

    /// What the search field matches: the title, the steps and the channel.
    static func matches(_ p: Plan, _ query: String, channelName: String) -> Bool {
        let q = query.trimmingCharacters(in: .whitespaces)
        if q.isEmpty { return true }
        let hay = ([p.title, channelName] + p.steps.map(\.text)).joined(separator: " ")
        return hay.range(of: q, options: [.caseInsensitive, .diacriticInsensitive]) != nil
    }

    /// The events after which the tab reads the tasks again.
    static func refreshes(on e: ServerEvent) -> Bool {
        e.type.hasPrefix("plan.") || e.type.hasPrefix("schedule.")
            || e.type.hasPrefix("request.")
    }
}
