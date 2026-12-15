import Foundation

/// The main session's requests to close its workers (docs/contract.md,
/// "Closing sessions"; docs/design/chat.md §7.5 item 10). Each one is its
/// own confirmation: five requests, five cards, each answered on its own
/// with `approve|deny?prompt=stop`.
enum StopRequests {
    static let allow = "Allow"
    static let notNow = "Not now"
    /// The `prompt` a stop request answers to.
    static let prompt = "stop"

    /// The live sessions of the main session's own (no channel) with a
    /// request waiting, oldest request first: the order main asked in.
    static func pending(_ sessions: [AgentSession]) -> [AgentSession] {
        sessions.filter { $0.isLive && $0.channel == nil && $0.agent != "main" && $0.stop_asked != nil }
            .enumerated()
            .sorted { a, b in
                let x = ServerTime.parse(a.element.stop_asked), y = ServerTime.parse(b.element.stop_asked)
                if let x, let y, x != y { return x < y }
                return a.offset < b.offset
            }
            .map(\.element)
    }

    /// "Close vita?"
    static func title(_ s: AgentSession) -> String { "Close \(s.label)?" }

    /// The card under the title: main's reason, then the folder.
    static func card(_ s: AgentSession) -> String {
        let why = s.stop_why?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let reason = why.isEmpty ? "The main session asks to close it." : why
        return s.dir.isEmpty ? reason : "\(reason)\n\nFolder: `\(s.folder)`"
    }
}

/// The main session's other requests (docs/contract.md, "What the main
/// session can do"): close, delete or stop a channel, cancel a task,
/// remove a schedule. Each is its own confirmation, like a stop request:
/// one card, Allow / Not now, answered with `/requests/{id}/approve|deny`.
/// The server writes each card's question and what approving does.
struct ActionRequest: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    let kind: String
    let target: String
    let label: String
    let title: String
    let detail: String?
    let why: String?
    let asked: String?
    var channel: String? = nil
    var advisory: ActionRisk? = nil
    var members: [ProjectReviewAction]? = nil
    var expires: String? = nil
    var isEnrollment: Bool { kind == "machine.enroll" }
    var isProjectPermission: Bool { kind == "worker.permission" }
    var isProjectReview: Bool { kind == "worker.permission.review" }
    var isChannelDelegation: Bool { kind == "channel.delegate" }
}

struct ProjectReviewAction: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    let tool: String
    let target: String
}

private struct ProjectReviewDecision: Encodable, Sendable {
    let members: [String]
    let remember: String?
}

struct ActionRisk: Decodable, Hashable, Sendable {
    let level: String
    let reason: String
}

enum ActionRequests {
    /// GET /requests lists stop requests too ("session.stop"); their cards
    /// come from the sessions (StopRequests), so they are left out here.
    static let stopKind = "session.stop"

    /// The requests to show as cards, oldest first: the order main asked in.
    static func pending(_ all: [ActionRequest], channel: String? = nil) -> [ActionRequest] {
        all.filter { $0.kind != stopKind && (channel == nil || $0.channel == channel) }
            .enumerated()
            .sorted { a, b in
                let x = ServerTime.parse(a.element.asked), y = ServerTime.parse(b.element.asked)
                if let x, let y, x != y { return x < y }
                return a.offset < b.offset
            }
            .map(\.element)
    }

    /// "Close #docs?"; the server's question, or one made from the label.
    static func title(_ r: ActionRequest) -> String {
        r.title.isEmpty ? "\(r.label)?" : r.title
    }

    /// The card under the title: main's reason, then what approving does.
    static func card(_ r: ActionRequest) -> String {
        let why = r.why?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let reason = why.isEmpty ? (r.isChannelDelegation ? "Switchboard asks to delegate this work." : "The main session asks for this.") : why
        let detail = r.detail?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if r.isEnrollment { return detail }
        let description = detail.isEmpty ? reason : "\(reason)\n\n\(detail)"
        guard r.isProjectPermission, let advisory = r.advisory else { return description }
        return "\(description)\n\nAdvisory risk: \(advisory.level.capitalized). \(advisory.reason)"
    }
}

extension API {
    /// What waits for Luiz's yes (GET /requests). A server without the
    /// route answers an error; callers treat that as none.
    func actionRequests() async throws -> [ActionRequest] {
        try await call("GET", "/requests")
    }

    /// Allow or Not now on one request.
    func answerRequest(_ id: String, allow: Bool, voice: Bool = false) async throws {
        let query = voice ? "?voice=true" : ""
        let _: ActionRequest = try await call("POST", "/requests/\(id)/\(allow ? "approve" : "deny")\(query)")
    }
}

extension API {
    func answerProjectReview(_ review: ActionRequest, allow: Bool, remember: String?) async throws {
        guard let members = review.members else { return }
        let decision = ProjectReviewDecision(members: members.map(\.id), remember: allow ? remember : nil)
        let _: ActionRequest = try await call("POST", "/project-permissions/reviews/\(review.id)/\(allow ? "approve" : "deny")",
                                              body: decision)
    }
}
