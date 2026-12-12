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
