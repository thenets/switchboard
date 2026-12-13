import Foundation

// Where the Tasks tab reads and changes tasks: the server, or (DEBUG,
// SB_TASKS_DEMO=1, for UI tests and screenshots with SB_OFFLINE=1) a fixture
// of the server's own JSON, decoded by the same types, that changes on the
// phone only.

/// What the Tasks tab and a task's page do with tasks.
@MainActor
protocol TaskSource: Sendable {
    /// The server's events can refresh it (the fixture has none).
    var live: Bool { get }
    func plans() async throws -> [Plan]
    func channels() async throws -> [Channel]
    func plan(_ id: String) async throws -> Plan
    func messages(_ id: String) async throws -> [PlanMessage]
    func edit(_ id: String, _ edit: PlanEdit) async throws -> PlanEditResult
    func undo(_ id: String, rev: Int) async throws -> PlanEditResult
    /// run, cancel, pause, resume.
    func op(_ id: String, _ op: String) async throws -> Plan
    func delete(_ id: String) async throws
    func answer(request: String, allow: Bool) async throws
    func send(_ id: String, text: String, voice: Bool, heard: String?) async throws
    func create(channel: String, text: String, voice: Bool) async throws -> Plan
}

/// The server.
struct ServerTasks: TaskSource {
    let api: API
    var live: Bool { true }
    func plans() async throws -> [Plan] { try await api.plans() }
    func channels() async throws -> [Channel] { try await api.channels() }
    func plan(_ id: String) async throws -> Plan { try await api.plan(id) }
    func messages(_ id: String) async throws -> [PlanMessage] { try await api.planMessages(id) }
    func edit(_ id: String, _ edit: PlanEdit) async throws -> PlanEditResult { try await api.editPlan(id, edit) }
    func undo(_ id: String, rev: Int) async throws -> PlanEditResult { try await api.undoPlan(id, rev: rev) }
    func op(_ id: String, _ op: String) async throws -> Plan { try await api.planOp(id, op) }
    func delete(_ id: String) async throws { try await api.deletePlan(id) }
    func answer(request: String, allow: Bool) async throws { try await api.answerRequest(request, allow: allow) }
    func send(_ id: String, text: String, voice: Bool, heard: String?) async throws {
        try await api.sendPlanMessage(id, text: text, voice: voice, heard: heard)
    }
    func create(channel: String, text: String, voice: Bool) async throws -> Plan {
        try await api.createPlan(channel: channel, text: text, voice: voice)
    }
}

enum TaskSources {
    /// SB_TASKS_DEMO=1 (DEBUG): the fixture instead of the server.
    static var demo: Bool {
        #if DEBUG
        return ProcessInfo.processInfo.environment["SB_TASKS_DEMO"] == "1"
        #else
        return false
        #endif
    }

    /// The fixture is shared by the tab and the pages it opens.
    @MainActor static func make(_ api: API) -> TaskSource {
        #if DEBUG
        if demo { return DemoTasks.shared }
        #endif
        return ServerTasks(api: api)
    }
}

#if DEBUG
/// The fixture: tasks in every group, a waiting approval, a channel's edit
/// with its reason, a locked step and its replacement, a planning
/// conversation. Changes apply here only.
@MainActor
final class DemoTasks: TaskSource {
    static let shared = DemoTasks()

    var live: Bool { false }
    private(set) var all: [Plan]
    private var talk: [String: [PlanMessage]]

    init(now: Date = Date()) {
        all = Self.decode([Plan].self, Self.plansJSON, now: now)
        talk = Self.decode([String: [PlanMessage]].self, Self.messagesJSON, now: now)
    }

    func plans() async throws -> [Plan] { all }
    func channels() async throws -> [Channel] { SidebarView.sampleChannels }
    func plan(_ id: String) async throws -> Plan {
        guard let p = all.first(where: { $0.id == id }) else { throw APIError(message: "no task \(id)") }
        return p
    }
    func messages(_ id: String) async throws -> [PlanMessage] { talk[id] ?? [] }

    func edit(_ id: String, _ e: PlanEdit) async throws -> PlanEditResult {
        var p = try await plan(id)
        let n = (p.revisions.map(\.n).max() ?? 0) + 1
        var note: String?
        var stepID = e.step
        var newStep = false
        switch e.op {
        case "add":
            p.stepSeq += 1
            let s = PlanStep(id: "s\(p.stepSeq)", text: e.text ?? "", needs_approval: e.needs_approval,
                             depends_on: e.depends_on, author: "luiz", rev: n)
            p.steps.append(s)
            p.revisions.append(PlanRevision(n: n, author: "luiz", op: "add", step: s.id, after: s))
            stepID = s.id
        case "edit":
            guard let i = p.steps.firstIndex(where: { $0.id == e.step }) else { throw APIError(message: "no step") }
            var s = p.steps[i]
            if let t = e.text { s.text = t }
            if let a = e.needs_approval { s.needs_approval = a }
            if let d = e.depends_on { s.depends_on = d }
            if p.isLocked(s.id) {
                // As the server does: a finished step's change is a new step after it.
                p.stepSeq += 1
                let old = s.id
                s = PlanStep(id: "s\(p.stepSeq)", text: s.text, needs_approval: s.needs_approval,
                             depends_on: s.depends_on, author: "luiz", rev: n, replaces: old)
                p.steps.insert(s, at: i + 1)
                if let r = p.runs.lastIndex(where: \.isOpen) { p.runs[r].steps.append(RunStep(step: s.id, state: "pending")) }
                note = "step \(old) is already done in this run, so the change is a new step, \(s.id)"
                newStep = true
            } else {
                s.author = "luiz"
                s.why = nil
                s.rev = n
                p.steps[i] = s
            }
            p.revisions.append(PlanRevision(n: n, author: "luiz", op: newStep ? "add" : "edit", step: s.id, after: s))
            stepID = s.id
        case "remove":
            p.steps.removeAll { $0.id == e.step }
            p.revisions.append(PlanRevision(n: n, author: "luiz", op: "remove", step: e.step))
        case "trigger":
            if let t = e.trigger {
                p.revisions.append(PlanRevision(n: n, author: "luiz", op: "trigger", trigger_before: p.trigger, trigger_after: t))
                p.trigger = t
                if t.kind == "every", p.trigger.next_run == nil {
                    p.trigger.next_run = ISO8601DateFormatter().string(from: Date().addingTimeInterval(3600))
                }
            }
        default:
            break
        }
        put(p)
        return PlanEditResult(rev: n, step: stepID, new_step: newStep, note: note, plan: p)
    }

    func undo(_ id: String, rev: Int) async throws -> PlanEditResult {
        var p = try await plan(id)
        guard let r = p.revision(rev) else { throw APIError(message: "no revision \(rev)") }
        let n = (p.revisions.map(\.n).max() ?? 0) + 1
        if let before = r.before, let i = p.steps.firstIndex(where: { $0.id == before.id }) {
            var b = before
            b.rev = n
            p.steps[i] = b
        } else if r.op == "add", let s = r.step {
            p.steps.removeAll { $0.id == s }
        }
        p.revisions.append(PlanRevision(n: n, author: "luiz", op: "undo", step: r.step, undoes: rev))
        put(p)
        return PlanEditResult(rev: n, step: r.step, plan: p)
    }

    func op(_ id: String, _ op: String) async throws -> Plan {
        var p = try await plan(id)
        switch op {
        case "pause": p.paused = true; p.pausedWhy = "paused by Luiz"
        case "resume": p.paused = false; p.pausedWhy = nil
        case "cancel":
            if let r = p.runs.lastIndex(where: \.isOpen) {
                p.runs[r].status = "cancelled"
                p.runs[r].ended = ISO8601DateFormatter().string(from: Date())
            }
        case "run":
            let n = (p.runs.map(\.n).max() ?? 0) + 1
            let steps = p.steps.enumerated().map { i, s in RunStep(step: s.id, state: i == 0 ? "running" : "pending") }
            p.runs.append(PlanRun(id: "r-demo-\(n)", n: n, status: "running", origin: "luiz",
                                  rev: p.revisions.map(\.n).max() ?? 0,
                                  started: ISO8601DateFormatter().string(from: Date()), steps: steps))
        default: break
        }
        put(p)
        return p
    }

    func delete(_ id: String) async throws { all.removeAll { $0.id == id } }

    func answer(request: String, allow: Bool) async throws {
        for (pi, p) in all.enumerated() {
            for (ri, r) in p.runs.enumerated() {
                guard let si = r.steps.firstIndex(where: { $0.request == request }) else { continue }
                all[pi].runs[ri].steps[si].state = allow ? "approved" : "skipped"
                all[pi].runs[ri].steps[si].request = nil
                all[pi].runs[ri].status = "running"
                return
            }
        }
    }

    func send(_ id: String, text: String, voice: Bool, heard: String?) async throws {
        talk[id, default: []].append(PlanMessage(id: "m-demo-\(talk[id]?.count ?? 0)", text: text, status: "queued", voice: voice))
    }

    func create(channel: String, text: String, voice: Bool) async throws -> Plan {
        let json = """
        {"id": "p-demo-\(all.count)", "channel": "\(channel)", "title": "", "steps": null, "revisions": [],
         "step_seq": 0, "trigger": {"kind": "now"}, "failures": 0, "max_retries": 2, "limit_min": 0,
         "created": "@-0m", "updated": "@-0m"}
        """
        var p = Self.decode(Plan.self, json, now: Date())
        p.title = String(text.prefix(60))
        all.insert(p, at: 0)
        talk[p.id] = [PlanMessage(id: "m-\(p.id)", text: text, status: "queued", voice: voice)]
        return p
    }

    private func put(_ p: Plan) {
        if let i = all.firstIndex(where: { $0.id == p.id }) { all[i] = p }
    }

    // MARK: the fixture

    /// The JSON with "@-90m", "@+3h", "@-1d" turned into times from `now`.
    static func decode<T: Decodable>(_ type: T.Type, _ json: String, now: Date) -> T {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        var out = json
        let re = try! NSRegularExpression(pattern: #""@([+-]\d+)([mhd])""#)
        for m in re.matches(in: json, range: NSRange(json.startIndex..., in: json)).reversed() {
            let n = Double(String(json[Range(m.range(at: 1), in: json)!]))!
            let unit = json[Range(m.range(at: 2), in: json)!]
            let secs = n * (unit == "m" ? 60 : unit == "h" ? 3600 : 86400)
            out.replaceSubrange(Range(m.range, in: out)!, with: "\"\(f.string(from: now.addingTimeInterval(secs)))\"")
        }
        return try! JSONDecoder().decode(T.self, from: Data(out.utf8))
    }

    static let plansJSON = """
    [
     {"id": "p-dkim", "channel": "sample-infra", "title": "Rotate the Stalwart DKIM key",
      "steps": [
        {"id": "s1", "text": "Generate a new DKIM key on portainer", "author": "luiz", "rev": 2},
        {"id": "s2", "text": "Publish the new key in DNS", "needs_approval": true, "depends_on": ["s1"],
         "author": "channel", "why": "DNS changes are public: you said to ask first", "rev": 4},
        {"id": "s3", "text": "Switch Stalwart to the new key", "depends_on": ["s2"], "author": "luiz", "rev": 3}],
      "revisions": [
        {"n": 1, "time": "@-50m", "author": "luiz", "op": "create"},
        {"n": 2, "time": "@-50m", "author": "luiz", "op": "add", "step": "s1"},
        {"n": 3, "time": "@-50m", "author": "luiz", "op": "add", "step": "s3"},
        {"n": 4, "time": "@-48m", "author": "channel", "why": "DNS changes are public: you said to ask first",
         "op": "add", "step": "s2", "index": 1}],
      "step_seq": 3, "trigger": {"kind": "now"},
      "runs": [{"id": "r1", "n": 1, "status": "waiting", "origin": "luiz", "rev": 4, "started": "@-40m",
        "steps": [
          {"step": "s1", "state": "done", "started": "@-40m", "ended": "@-31m", "result": "Key generated: stalwart-2026-12"},
          {"step": "s2", "state": "waiting", "request": "rq-dkim"},
          {"step": "s3", "state": "pending"}]}],
      "log": [{"time": "@-31m", "kind": "approval", "run": "r1", "step": "s2", "text": "step s2 waits for Luiz's yes"}],
      "failures": 0, "max_retries": 2, "limit_min": 30, "created": "@-50m", "updated": "@-31m"},

     {"id": "p-notes", "channel": "sample-switchboard", "title": "Write the release notes for 0.9",
      "steps": [
        {"id": "s1", "text": "Collect the merged changes since 0.8", "author": "channel", "why": "the notes start from the merge log", "rev": 2},
        {"id": "s2", "text": "Draft the notes for your review", "needs_approval": true, "depends_on": ["s1"], "author": "channel", "why": "you review before it goes out", "rev": 3}],
      "revisions": [
        {"n": 1, "time": "@-3h", "author": "luiz", "op": "create"},
        {"n": 2, "time": "@-3h", "author": "channel", "why": "the notes start from the merge log", "op": "add", "step": "s1"},
        {"n": 3, "time": "@-3h", "author": "channel", "why": "you review before it goes out", "op": "add", "step": "s2"}],
      "step_seq": 2, "trigger": {"kind": "now"}, "runs": null,
      "failures": 0, "max_retries": 2, "limit_min": 0, "created": "@-3h", "updated": "@-3h"},

     {"id": "p-mcp", "channel": "sample-dednets", "title": "Build the hosted MCP server",
      "steps": [
        {"id": "s1", "text": "Build the image", "author": "luiz", "rev": 2},
        {"id": "s4", "text": "Build the image again with the registry fix", "author": "channel",
         "why": "s1 was built before the registry fix landed", "rev": 6, "replaces": "s1"},
        {"id": "s2", "text": "Run the tests against the new image", "depends_on": ["s4"], "author": "luiz", "rev": 3},
        {"id": "s3", "text": "Deploy it to forge and check the health page", "depends_on": ["s2"], "author": "channel",
         "why": "the health page shows whether OAuth came up", "rev": 5}],
      "revisions": [
        {"n": 1, "time": "@-2h", "author": "luiz", "op": "create"},
        {"n": 2, "time": "@-2h", "author": "luiz", "op": "add", "step": "s1"},
        {"n": 3, "time": "@-2h", "author": "luiz", "op": "add", "step": "s2"},
        {"n": 4, "time": "@-2h", "author": "luiz", "op": "add", "step": "s3", "after": {"id": "s3", "text": "Deploy it to forge"}},
        {"n": 5, "time": "@-20m", "author": "channel", "why": "the health page shows whether OAuth came up", "op": "edit", "step": "s3",
         "before": {"id": "s3", "text": "Deploy it to forge", "depends_on": ["s2"], "author": "luiz", "rev": 4},
         "after": {"id": "s3", "text": "Deploy it to forge and check the health page", "depends_on": ["s2"], "author": "channel", "rev": 5}, "run": "r2"},
        {"n": 6, "time": "@-12m", "author": "channel", "why": "s1 was built before the registry fix landed", "op": "add", "step": "s4", "run": "r2"}],
      "step_seq": 4, "trigger": {"kind": "now"},
      "runs": [
        {"id": "r1", "n": 1, "status": "failed", "origin": "luiz", "rev": 4, "started": "@-1d", "ended": "@-23h",
         "note": "step s1 failed", "steps": [
          {"step": "s1", "state": "failed", "result": "The registry answered 502 three times"},
          {"step": "s2", "state": "skipped"}, {"step": "s3", "state": "skipped"}]},
        {"id": "r2", "n": 2, "status": "running", "origin": "luiz", "rev": 6, "started": "@-30m",
         "steps": [
          {"step": "s1", "state": "done", "started": "@-30m", "ended": "@-22m", "result": "Image dednets/mcp:0.4 built"},
          {"step": "s4", "state": "running", "started": "@-10m"},
          {"step": "s2", "state": "pending"}, {"step": "s3", "state": "pending"}]}],
      "log": [
        {"time": "@-23h", "kind": "run", "run": "r1", "text": "run 1 failed: step s1 failed"},
        {"time": "@-6h", "kind": "skip", "text": "skipped: a run was still going"}],
      "failures": 1, "max_retries": 2, "limit_min": 45, "created": "@-2d", "updated": "@-10m"},

     {"id": "sc-health", "channel": "sample-infra", "title": "Health check of the services",
      "steps": [{"id": "s1", "text": "Check every service's health page and report what's down", "author": "luiz", "rev": 2}],
      "revisions": [{"n": 1, "author": "luiz", "op": "create", "why": "made from schedule sc-health"}, {"n": 2, "author": "luiz", "op": "add", "step": "s1"}],
      "step_seq": 1, "trigger": {"kind": "every", "every": "6h0m0s", "next_run": "@+3h"},
      "runs": [{"id": "r1", "n": 1, "status": "done", "origin": "schedule", "rev": 2, "started": "@-3h", "ended": "@-170m",
        "steps": [{"step": "s1", "state": "done", "result": "All 14 services answer"}]}],
      "last_run": "@-3h", "failures": 0, "max_retries": 2, "limit_min": 20, "created": "@-9d", "updated": "@-170m"},

     {"id": "sc-backup", "channel": "sample-infra", "title": "Off-site backup of AtreoNova",
      "steps": [{"id": "s1", "text": "Run the off-site backup and check its size", "author": "luiz", "rev": 2}],
      "revisions": [{"n": 1, "author": "luiz", "op": "create"}, {"n": 2, "author": "luiz", "op": "add", "step": "s1"}],
      "step_seq": 1, "trigger": {"kind": "every", "every": "24h0m0s", "next_run": "@+20h"},
      "paused": true, "paused_why": "failed 3 times in a row",
      "failures": 3, "max_retries": 2, "limit_min": 60, "created": "@-30d", "updated": "@-1d"},

     {"id": "p-testflight", "channel": "sample-switchboard", "title": "Send the build to TestFlight",
      "steps": [{"id": "s1", "text": "Upload the new build and write what changed", "author": "luiz", "rev": 2}],
      "revisions": [{"n": 1, "author": "luiz", "op": "create"}, {"n": 2, "author": "luiz", "op": "add", "step": "s1"}],
      "step_seq": 1, "trigger": {"kind": "event", "event": "done:sample-dednets"},
      "failures": 0, "max_retries": 2, "limit_min": 0, "created": "@-4d", "updated": "@-4d"},

     {"id": "p-images", "channel": "sample-dednets", "title": "Clear old images off the sandbox",
      "steps": [{"id": "s1", "text": "Remove images older than 30 days", "author": "luiz", "rev": 2}],
      "revisions": [{"n": 1, "author": "luiz", "op": "create"}, {"n": 2, "author": "luiz", "op": "add", "step": "s1"}],
      "step_seq": 1, "trigger": {"kind": "now"},
      "runs": [{"id": "r1", "n": 1, "status": "done", "origin": "luiz", "rev": 2, "started": "@-150m", "ended": "@-2h",
        "steps": [{"step": "s1", "state": "done", "result": "38 GB freed"}]}],
      "last_run": "@-150m", "failures": 0, "max_retries": 2, "limit_min": 0, "created": "@-3h", "updated": "@-2h"},

     {"id": "p-cert", "channel": "sample-infra", "title": "Renew the Synology certificate",
      "steps": [{"id": "s1", "text": "Renew the certificate before it lapses", "author": "luiz", "rev": 2}],
      "revisions": [{"n": 1, "author": "luiz", "op": "create"}, {"n": 2, "author": "luiz", "op": "add", "step": "s1"}],
      "step_seq": 1, "trigger": {"kind": "on", "at": "@-1d"},
      "runs": [{"id": "r1", "n": 1, "status": "done", "origin": "schedule", "rev": 2, "started": "@-1d", "ended": "@-1d",
        "steps": [{"step": "s1", "state": "done", "result": "Renewed until March"}]}],
      "last_run": "@-1d", "failures": 0, "max_retries": 2, "limit_min": 0, "created": "@-5d", "updated": "@-1d"},

     {"id": "p-flaky", "channel": "sample-switchboard", "title": "Fix the flaky voice test",
      "steps": [{"id": "s1", "text": "Find why the barge-in test fails one run in ten", "author": "luiz", "rev": 2}],
      "revisions": [{"n": 1, "author": "luiz", "op": "create"}, {"n": 2, "author": "luiz", "op": "add", "step": "s1"}],
      "step_seq": 1, "trigger": {"kind": "now"},
      "runs": [{"id": "r1", "n": 1, "status": "failed", "origin": "luiz", "rev": 2, "started": "@-4d", "ended": "@-4d",
        "note": "step s1 failed", "steps": [{"step": "s1", "state": "failed", "result": "Couldn't make it fail on this Mac"}]}],
      "last_run": "@-4d", "failures": 1, "max_retries": 2, "limit_min": 0, "created": "@-5d", "updated": "@-4d"}
    ]
    """

    static let messagesJSON = """
    {
     "p-dkim": [
      {"id": "m1", "text": "Rotate the DKIM key on Stalwart, and ask me before anything public changes", "status": "done",
       "reply": "Planned it in three steps. Publishing the key in DNS waits for your yes, as you asked.", "created": "@-50m"},
      {"id": "m2", "text": "Generate a new DKIM key on portainer", "status": "done", "reply": "Key generated: stalwart-2026-12",
       "run": "r1", "step": "s1", "created": "@-40m"}],
     "p-notes": [
      {"id": "m1", "text": "Write the release notes for 0.9", "status": "done", "voice": true,
       "reply": "I'll collect the merged changes since 0.8, then draft the notes for you to review before they go out.", "created": "@-3h"}],
     "p-mcp": [
      {"id": "m1", "text": "Build the hosted MCP server and deploy it to forge", "status": "done",
       "reply": "Three steps: build the image, test it, deploy it.", "created": "@-2d"},
      {"id": "m2", "text": "The registry fix landed, use it", "status": "done",
       "reply": "Step 1 was already built, so I added a new step that builds the image again with the fix.", "created": "@-13m"}]
    }
    """
}
#endif
