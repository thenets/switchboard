import Foundation

// The native session's data: the normalized items and stream ops of
// docs/native-sessions.md §3.3–3.4, folded into one transcript, and the
// display rows the session page draws from them (session-native.md §9).
// The backend doesn't send these yet: SB_SAMPLE_NATIVE=1 renders
// `NativeSample`, and a session without a structured stream keeps the
// task transcript (the terminal is the fallback).

// MARK: - JSON

/// Any JSON value: items are kept raw so a stream `update` can patch any
/// field, then decoded into `NativeItem` for display.
enum JSONValue: Codable, Equatable, Sendable {
    case null
    case bool(Bool)
    case number(Double)
    case string(String)
    case array([JSONValue])
    case object([String: JSONValue])

    init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() { self = .null }
        else if let b = try? c.decode(Bool.self) { self = .bool(b) }
        else if let n = try? c.decode(Double.self) { self = .number(n) }
        else if let s = try? c.decode(String.self) { self = .string(s) }
        else if let a = try? c.decode([JSONValue].self) { self = .array(a) }
        else { self = .object(try c.decode([String: JSONValue].self)) }
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .null: try c.encodeNil()
        case .bool(let b): try c.encode(b)
        case .number(let n): try c.encode(n)
        case .string(let s): try c.encode(s)
        case .array(let a): try c.encode(a)
        case .object(let o): try c.encode(o)
        }
    }

    var object: [String: JSONValue]? { if case .object(let o) = self { o } else { nil } }
    var string: String? { if case .string(let s) = self { s } else { nil } }

    /// A patch's fields over this object's (one level deep, as the stream sends them).
    func merging(_ patch: [String: JSONValue]) -> JSONValue {
        var o = object ?? [:]
        for (k, v) in patch {
            if case .null = v { o[k] = nil } else { o[k] = v }
        }
        return .object(o)
    }
}

// MARK: - Items

/// One thing on the page (native-sessions.md §3.3). Every field but `id`
/// and `type` is optional: a harness fills what it has.
struct NativeItem: Decodable, Identifiable, Equatable, Sendable {
    let id: String
    let type: String
    var parent: String?
    var task: String?
    /// running, waiting, done, failed, cancelled.
    var status: String?
    var started: String?
    var ended: String?

    // user_message, assistant_text, thinking, notice, error, subagent_message
    var text: String?
    /// user_message: luiz, main, channel or agent.
    var origin: String?
    /// user_message: who sent it ("Switchboard"), and from which channel.
    var sender: String?
    var channel: String?

    // tool_call
    var tool: Tool?
    var verb: String?
    var title: String?
    var command: String?
    var input: Input?
    var output: Output?
    var exit: Int?
    var failed: Bool?
    var lines_added: Int?
    var lines_removed: Int?
    var created: Bool?
    /// The call asked to run in the background (its job is a `background` item).
    var background: Bool?
    /// edit, write, and a permission for one: the files and their diffs.
    var files: [FileChange]?

    // permission
    /// What it asks to do: edit, bash, ...
    var action: String?
    var request: String?
    /// once, always, reject (set when answered).
    var answer: String?
    /// The tool call it holds up.
    var call: String?

    // group
    var members: [String]?
    var summary: NativeSummary?

    // subagent
    var agent: String?
    var prompt: String?
    var steps: Int?
    var now: [String]?
    var result: String?
    /// subagent_message: the subagent's id.
    var subagent: String?

    // thinking, turn
    var duration: Double?
    var tokens: Int?
    var outcome: String?
    // notice
    var level: String?
    // background
    var kind: String?
    var output_tail: String?

    struct Tool: Decodable, Equatable, Sendable {
        var name: String?
        /// shell, edit, write, read, search, web, subagent, todo, other.
        var kind: String?
        var title: String?
    }

    struct Input: Decodable, Equatable, Sendable {
        var command: String?
        var description: String?
        var path: String?
    }

    struct FileChange: Decodable, Equatable, Sendable {
        var path: String?
        /// added, modified, deleted.
        var status: String?
        var additions: Int?
        var deletions: Int?
        /// A unified diff.
        var patch: String?
    }

    struct Output: Decodable, Equatable, Sendable {
        var text: String?
        var truncated: Bool?
    }
}

/// Counters over a run of tool calls ("Ran 42 commands, read a file, +860,
/// created 4 files"), sent by the adapter on `group` and `subagent` items,
/// or counted by the app.
struct NativeSummary: Decodable, Equatable, Sendable {
    var commands: Int? = nil
    var reads: Int? = nil
    var edits: Int? = nil
    var created: Int? = nil
    var searches: Int? = nil
    var lines_added: Int? = nil
    var lines_removed: Int? = nil
    /// Other tools by short name: {"ReadNotifications": 1}.
    var other: [String: Int]? = nil

    enum Part: Equatable { case text(String), added(Int), removed(Int) }

    /// The row's words, in the video's order: "Ran 43 commands", "read a
    /// file", "+860", "created 4 files", then the rest.
    var parts: [Part] {
        var out: [Part] = []
        func n(_ v: Int?) -> Int { v ?? 0 }
        func count(_ k: Int, _ one: String, _ many: String) -> String { k == 1 ? one : many.replacingOccurrences(of: "#", with: "\(k)") }
        var first = true
        func say(_ s: String) {
            out.append(.text(first ? s.prefix(1).uppercased() + s.dropFirst() : s))
            first = false
        }
        if n(commands) > 0 { say(count(n(commands), "ran a command", "ran # commands")) }
        if n(reads) > 0 { say(count(n(reads), "read a file", "read # files")) }
        if n(edits) > 0 { say(count(n(edits), "edited a file", "edited # files")) }
        if n(lines_added) > 0 { out.append(.added(n(lines_added))); first = false }
        if n(lines_removed) > 0 { out.append(.removed(n(lines_removed))); first = false }
        if n(created) > 0 { say(count(n(created), "created a file", "created # files")) }
        if n(searches) > 0 { say(count(n(searches), "searched once", "searched # times")) }
        for (name, k) in (other ?? [:]).sorted(by: { $0.key < $1.key }) where k > 0 {
            say(k == 1 ? "used \(name)" : "used \(name) \(k) times")
        }
        return out
    }

    /// The parts as one plain string ("Ran 2 commands, +12").
    var text: String {
        parts.map {
            switch $0 {
            case .text(let s): s
            case .added(let k): "+\(k)"
            case .removed(let k): "−\(k)"
            }
        }.joined(separator: ", ")
    }

    /// Counts a run of tool calls.
    static func of(_ calls: [NativeItem]) -> NativeSummary {
        var s = NativeSummary()
        func inc(_ k: inout Int?) { k = (k ?? 0) + 1 }
        for c in calls {
            switch c.toolKind {
            case "shell": inc(&s.commands)
            case "read": inc(&s.reads)
            case "edit": inc(&s.edits)
            case "write":
                if c.created == true { inc(&s.created) } else { inc(&s.edits) }
            case "search": inc(&s.searches)
            default:
                var o = s.other ?? [:]
                o[c.toolName, default: 0] += 1
                s.other = o
            }
            if let a = c.lines_added, a > 0 { s.lines_added = (s.lines_added ?? 0) + a }
            if let r = c.lines_removed, r > 0 { s.lines_removed = (s.lines_removed ?? 0) + r }
        }
        return s
    }
}

extension NativeItem {
    var isRunning: Bool { status == "running" || status == "waiting" }
    var isFailed: Bool { failed == true || status == "failed" || (exit ?? 0) != 0 }

    var toolKind: String {
        if let k = tool?.kind { return k }
        switch (tool?.name ?? "").lowercased() {
        case "bash", "shell": return "shell"
        case "read": return "read"
        case "edit", "multiedit": return "edit"
        case "write": return "write"
        case "grep", "glob", "search": return "search"
        default: return "other"
        }
    }
    var isShell: Bool { type == "tool_call" && toolKind == "shell" }

    /// The tool's short name: "mcp__notes__ReadNotifications" → "ReadNotifications".
    var toolName: String {
        let raw = tool?.name ?? "tool"
        return raw.components(separatedBy: "__").last ?? raw
    }

    /// The tool sheet's title: the harness's own name, capitalised ("bash" → "Bash").
    var sheetTitle: String {
        if toolKind == "shell" { return "Bash" }
        let n = toolName
        return n.prefix(1).uppercased() + n.dropFirst()
    }

    /// The full command of a shell call.
    var commandText: String? { command ?? input?.command }

    /// "Ran", "Read", "Edited", "Created", "Searched", "Used"; "Running" while it runs.
    var rowVerb: String {
        if isRunning { return "Running" }
        if let verb { return verb }
        switch toolKind {
        case "shell": return "Ran"
        case "read": return "Read"
        case "edit": return "Edited"
        case "write": return created == true ? "Created" : "Edited"
        case "search": return "Searched"
        default: return "Used"
        }
    }

    /// What follows the verb: the command's first line, the path, or the tool's name.
    var rowObject: String {
        if toolKind == "shell", let c = commandText {
            return c.split(separator: "\n", omittingEmptySubsequences: false).first.map(String.init) ?? c
        }
        if rowVerb == "Used" { return toolName }
        return title ?? tool?.title ?? input?.path ?? toolName
    }

    /// A permission's row: "Waiting for you · Edit notes.txt", "Allowed · …", "Denied · …".
    var permissionText: String {
        let what = title ?? action ?? "a request"
        if status == "waiting" || (answer == nil && status != "done") { return "Waiting for you · \(what)" }
        return answer == "reject" ? "Denied · \(what)" : "Allowed · \(what)"
    }

    /// The lines an edit added and removed: its own counts, else its files'.
    var diffCounts: (added: Int, removed: Int) {
        let a = lines_added ?? files?.reduce(0) { $0 + ($1.additions ?? 0) } ?? 0
        let r = lines_removed ?? files?.reduce(0) { $0 + ($1.deletions ?? 0) } ?? 0
        return (a, r)
    }

    /// A helper's name for its rows: its title, else the task it was given.
    var helperTitle: String { title ?? input?.description ?? agent ?? "Helper" }
}

// MARK: - Session state

/// Session-level state from the `state` op (native-sessions.md §3.3).
struct NativeState: Decodable, Equatable, Sendable {
    var status: String? = nil
    /// Shows the stop ■ and "· Working".
    var busy: Bool? = nil
    /// Running helpers and background jobs: "2 running ⌄".
    var running: Int? = nil
    /// The machine's name: "mymac".
    var host: String? = nil
    var online: Bool? = nil
    var activity: String? = nil
}

/// `GET /sessions/{id}/items`: the folded snapshot.
struct NativeSnapshot: Decodable, Sendable {
    var seq: Int64
    var items: [JSONValue]
    var state: NativeState?
}

/// One stream op (`GET /sessions/{id}/stream`).
struct NativeOp: Decodable, Sendable {
    var seq: Int64
    /// add, delta, update, done, state.
    var op: String
    var item: JSONValue?
    var id: String?
    var field: String?
    var append: String?
    var patch: [String: JSONValue]?
    var session: NativeState?
}

// MARK: - The transcript

/// The items in arrival order, folded from a snapshot and stream ops.
struct NativeTranscript: Equatable, Sendable {
    private(set) var order: [String] = []
    private(set) var raw: [String: JSONValue] = [:]
    private(set) var seq: Int64 = 0
    var state = NativeState()

    init() {}

    init(snapshot: NativeSnapshot) {
        for item in snapshot.items { put(item) }
        seq = snapshot.seq
        if let s = snapshot.state { state = s }
    }

    private mutating func put(_ item: JSONValue) {
        guard let id = item.object?["id"]?.string else { return }
        if raw[id] == nil { order.append(id) }
        raw[id] = item
    }

    mutating func apply(_ op: NativeOp) {
        guard op.seq > seq else { return }
        seq = op.seq
        switch op.op {
        case "add", "done":
            if let item = op.item { put(item) }
        case "delta":
            guard let id = op.id, let field = op.field, let add = op.append, let old = raw[id] else { return }
            let now = (old.object?[field]?.string ?? "") + add
            raw[id] = old.merging([field: .string(now)])
        case "update":
            guard let id = op.id, let patch = op.patch, let old = raw[id] else { return }
            raw[id] = old.merging(patch)
        case "state":
            if let s = op.session { state = s }
        default:
            break
        }
    }

    /// The transcript a fresh `/items` snapshot leaves: the snapshot when it
    /// is at least as new as `current`, else `current` (a poll that left
    /// before stream ops landed must not roll them back: rows would vanish
    /// and come back, session-native.md §11). `force` after a `reset`,
    /// when the server's seq may have started over. Pure, for tests.
    static func newer(_ current: NativeTranscript?, _ snapshot: NativeTranscript, force: Bool = false) -> NativeTranscript {
        guard let current, !force else { return snapshot }
        return snapshot.seq >= current.seq ? snapshot : current
    }

    /// Every item, decoded; ones the app can't read are skipped.
    var items: [NativeItem] { decoded(order) }

    func decoded(_ ids: [String]) -> [NativeItem] {
        #if DEBUG
        SessionPerfStats.increment("model", "itemDecodes", by: Int64(ids.count))
        #endif
        let enc = JSONEncoder()
        let dec = JSONDecoder()
        return ids.compactMap { id in
            guard let v = raw[id], let data = try? enc.encode(v) else { return nil }
            return try? dec.decode(NativeItem.self, from: data)
        }
    }

    var rows: [NativeRow] { NativeRow.build(items) }

    /// Helpers (subagents) and background jobs, in start order.
    var running: [NativeItem] { items.filter { ($0.type == "subagent" || $0.type == "background") && $0.parent == nil } }

    /// "N running": the server's count, else the running helpers and jobs.
    var runningCount: Int { state.running ?? running.filter(\.isRunning).count }
}

// MARK: - Display rows

/// One row of the transcript, after folding (session-native.md §3.3–3.7).
enum NativeRow: Identifiable, Equatable, Sendable {
    case inbound(NativeItem)
    case text(NativeItem)
    case thinking(NativeItem)
    case tool(NativeItem)
    /// Two or more shell calls with nothing between: "Ran N commands".
    case group(id: String, members: [NativeItem], summary: NativeSummary)
    /// Helpers started together: one card.
    case helpers(id: String, batch: [NativeItem])
    case helperMessage(NativeItem, helper: NativeItem?)
    case background(NativeItem)
    /// An approval the agent asked for (session-native.md §10).
    case permission(NativeItem)
    case notice(NativeItem)
    case error(NativeItem)
    case turn(NativeItem)

    var id: String {
        switch self {
        case .inbound(let i), .text(let i), .thinking(let i), .tool(let i), .background(let i), .permission(let i),
             .notice(let i), .error(let i), .turn(let i), .helperMessage(let i, _):
            i.id
        case .group(let id, _, _), .helpers(let id, _):
            id
        }
    }

    /// Top-level items only (a helper's own calls carry its id in `parent`);
    /// the members of a server `group` are drawn by the group.
    static func build(_ all: [NativeItem]) -> [NativeRow] {
        #if DEBUG
        SessionPerfStats.increment("model", "rowBuilds")
        #endif
        let byID = Dictionary(all.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        let grouped = Set(all.filter { $0.type == "group" }.flatMap { $0.members ?? [] })
        var out: [NativeRow] = []
        var shells: [NativeItem] = []
        var helpers: [NativeItem] = []

        func flushShells() {
            if shells.count == 1 { out.append(.tool(shells[0])) }
            else if shells.count > 1 {
                // The first command's own id: the row it was keeps its
                // place and identity as the run grows (§11).
                out.append(.group(id: shells[0].id, members: shells, summary: .of(shells)))
            }
            shells = []
        }
        func flushHelpers() {
            if !helpers.isEmpty { out.append(.helpers(id: "h-" + helpers[0].id, batch: helpers)) }
            helpers = []
        }

        for item in all where item.parent == nil && !grouped.contains(item.id) {
            // The helpers card stands for a subagent's call (§10).
            if item.type == "tool_call" && item.toolKind == "subagent" { continue }
            if item.type != "subagent" { flushHelpers() }
            // A running or failed command breaks a run: it shows on its own.
            if item.isShell && !item.isFailed && !item.isRunning {
                shells.append(item)
                continue
            }
            flushShells()
            switch item.type {
            case "user_message": out.append(.inbound(item))
            case "assistant_text":
                if !(item.text ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.append(.text(item)) }
            case "thinking": out.append(.thinking(item))
            case "tool_call": out.append(.tool(item))
            case "permission": out.append(.permission(item))
            case "group":
                let members = (item.members ?? []).compactMap { byID[$0] }
                out.append(.group(id: item.id, members: members, summary: item.summary ?? .of(members)))
            case "subagent": helpers.append(item)
            case "subagent_message": out.append(.helperMessage(item, helper: item.subagent.flatMap { byID[$0] }))
            case "background": out.append(.background(item))
            case "notice": out.append(.notice(item))
            case "error": out.append(.error(item))
            case "turn": out.append(.turn(item))
            default: break
            }
        }
        flushShells()
        flushHelpers()
        return out
    }
}

// MARK: - Formats

enum NativeFormat {
    /// The helpers card's timer: "17s", "4m 50s", "5m" at an exact minute, "1h 4m".
    static func elapsed(_ seconds: TimeInterval) -> String {
        let s = max(0, Int(seconds))
        if s < 60 { return "\(s)s" }
        if s < 3600 { return s % 60 == 0 ? "\(s / 60)m" : "\(s / 60)m \(s % 60)s" }
        let m = (s % 3600) / 60
        return m == 0 ? "\(s / 3600)h" : "\(s / 3600)h \(m)m"
    }

    /// Helper Details' "Running · 5 min".
    static func minutes(_ seconds: TimeInterval) -> String {
        let m = Int(seconds) / 60
        if m < 1 { return "under a minute" }
        if m < 60 { return "\(m) min" }
        return "\(m / 60) hr \(m % 60) min"
    }

    /// "Thought for 6 s".
    static func duration(_ seconds: Double) -> String {
        seconds < 60 ? "\(Int(seconds.rounded())) s" : "\(Int(seconds) / 60) min \(Int(seconds) % 60) s"
    }

    static func date(_ s: String?) -> Date? {
        guard let s else { return nil }
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = f.date(from: s) { return d }
        f.formatOptions = [.withInternetDateTime]
        return f.date(from: s)
    }

    /// One line of a unified diff, for the Changes block (session-native.md §10).
    enum DiffLine: Equatable { case added(String), removed(String), hunk(String), context(String) }

    /// A unified diff's lines without its `Index:`, `===`, `---` and `+++` header.
    static func diffLines(_ patch: String) -> [DiffLine] {
        var out: [DiffLine] = []
        var inHunk = false
        for raw in patch.split(separator: "\n", omittingEmptySubsequences: false) {
            let l = String(raw)
            if l.hasPrefix("@@") { inHunk = true; out.append(.hunk(l)); continue }
            if !inHunk { continue }
            if l.hasPrefix("+") { out.append(.added(l)) }
            else if l.hasPrefix("-") { out.append(.removed(l)) }
            else if l.hasPrefix("\\") { continue }
            else { out.append(.context(l)) }
        }
        while case .context(let l)? = out.last, l.isEmpty { out.removeLast() }
        return out
    }

    /// One shell token class for the Bash sheet's Command block.
    enum ShellToken: Equatable { case plain(String), string(String), keyword(String) }

    static let shellKeywords: Set<String> = [
        "echo", "cd", "export", "set", "unset", "source", "printf", "test", "exit", "return",
        "if", "then", "else", "elif", "fi", "for", "while", "do", "done", "case", "esac", "in",
        "local", "read", "eval", "exec", "true", "false",
    ]

    /// Splits a command into quoted strings, builtins and the rest
    /// (session-native.md §3.10: strings `codeString`, builtins `codeKeyword`).
    static func shellTokens(_ s: String) -> [ShellToken] {
        var out: [ShellToken] = []
        var plain = ""
        var word = ""
        var i = s.startIndex
        func flushWord() {
            if word.isEmpty { return }
            if shellKeywords.contains(word) {
                if !plain.isEmpty { out.append(.plain(plain)); plain = "" }
                out.append(.keyword(word))
            } else {
                plain += word
            }
            word = ""
        }
        while i < s.endIndex {
            let c = s[i]
            if c == "\"" || c == "'" {
                flushWord()
                var j = s.index(after: i)
                while j < s.endIndex, s[j] != c {
                    if c == "\"", s[j] == "\\", s.index(after: j) < s.endIndex { j = s.index(after: j) }
                    j = s.index(after: j)
                }
                let end = j < s.endIndex ? s.index(after: j) : j
                if !plain.isEmpty { out.append(.plain(plain)); plain = "" }
                out.append(.string(String(s[i..<end])))
                i = end
                continue
            }
            if c.isLetter || c.isNumber || c == "_" || c == "-" {
                word.append(c)
            } else {
                flushWord()
                plain.append(c)
            }
            i = s.index(after: i)
        }
        flushWord()
        if !plain.isEmpty { out.append(.plain(plain)) }
        return out
    }
}

// MARK: - Server

extension API {
    /// A structured session's full snapshot and replay followed by live ops.
    func nativeTranscriptSource(session: String) -> NativeTranscriptSync.Source {
        let path = "/sessions/\(session)"
        return NativeTranscriptSync.Source(
            snapshot: { try await conn.readSnapshot(path + "/items", token: token) },
            stream: { seq, replay, consume in
                let query = "?after=\(seq)&batch=1" + (replay ? "&replay=1" : "")
                try await conn.readStream(path + "/stream" + query, token: token, consume: consume)
            }
        )
    }

    /// The last `tail` top-level items, for the floating card.
    func nativeTail(session: String, tail: Int) async throws -> NativeTranscript {
        let snap: NativeSnapshot = try await call("GET", "/sessions/\(session)/items?tail=\(tail)")
        return NativeTranscript(snapshot: snap)
    }

}

/// Renderable rows accompany each transcript publication. The projection
/// reuses decoded items whose wire data has not changed since the last frame.
struct NativeSessionDisplay: Sendable {
    var transcript: NativeTranscript
    var rows: [NativeRow]
}

actor NativeSessionProjection {
    private var previous: NativeTranscript?
    private var items: [String: NativeItem] = [:]

    func display(_ transcript: NativeTranscript) -> NativeSessionDisplay {
        let changed = transcript.order.filter { previous?.raw[$0] != transcript.raw[$0] }
        for id in changed { items[id] = nil }
        for item in transcript.decoded(changed) { items[item.id] = item }
        if let previous, transcript.order.count < previous.order.count || transcript.seq <= previous.seq {
            items = items.filter { transcript.raw[$0.key] != nil }
        }
        previous = transcript
        return NativeSessionDisplay(transcript: transcript,
                                    rows: NativeRow.build(transcript.order.compactMap { items[$0] }))
    }
}

// MARK: - What the app last saw

/// Each structured session's last transcript, in memory: the floating card's
/// tail and the page's full one. A page opens on it at once, already at the
/// bottom, then the full snapshot and the stream take over (§11), so it
/// never opens blank or on a spinner.
@MainActor
enum NativeCache {
    struct Entry: Equatable {
        var transcript: NativeTranscript
        /// Every item (the page's), not only the card's tail.
        var full: Bool
        var rows: [NativeRow]? = nil
    }

    private(set) static var entries: [String: Entry] = [:]

    static func put(_ session: String, _ t: NativeTranscript, full: Bool, rows: [NativeRow]? = nil, reset: Bool = false) {
        let entry = Entry(transcript: t, full: full, rows: rows)
        entries[session] = reset ? entry : merged(entries[session], entry)
    }

    /// A full transcript is kept over a tail (the tail would drop the
    /// earlier rows); otherwise the newer one wins. Pure, for tests.
    nonisolated static func merged(_ old: Entry?, _ new: Entry) -> Entry {
        guard let old else { return new }
        if old.full && !new.full { return old }
        return new.transcript.seq >= old.transcript.seq || (!old.full && new.full) ? new : old
    }
}
