import Foundation

enum Harness: String, Sendable {
    case claude = "Claude Code"
    case codex = "Codex"
    case opencode = "OpenCode"
}

enum SessionStatus: String, Sendable {
    case working = "Working"
    case approval = "Waiting for approval"
    case input = "Waiting for input"
    case idle = "Idle"
    case unknown = "Unknown"
}

struct LiveSession: Identifiable, Equatable, Sendable {
    var id: String
    var harness: Harness
    var directory: String?
    var pid: Int32?
    var started: Date? = nil
    var title: String? = nil
    var channel: String? = nil
    var status: SessionStatus = .unknown
    var activity: String? = nil
    var updated: Date? = nil
    var channelID: String? = nil
    var isServer: Bool = false
    var ancestors: [Int32] = []
    var feed: FeedSource? = nil
}

extension LiveSession {
    static func merge(_ local: [LiveSession], _ managed: [LiveSession]) -> [LiveSession] {
        var remaining = local
        let combined = managed.map { managedRow in
            var row = managedRow
            if let pid = row.pid, let index = remaining.firstIndex(where: {
                ($0.pid == pid || $0.ancestors.contains(pid)) && $0.harness == row.harness
            }) {
                let match = remaining.remove(at: index)
                row.pid = match.pid
                if row.status == .unknown { row.status = match.status }
                row.activity = row.activity ?? match.activity
                row.directory = row.directory ?? match.directory
            }
            return row
        }
        return combined + remaining
    }
}
