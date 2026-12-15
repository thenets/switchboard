import Foundation

enum Managed {
    private struct Registry: Decodable {
        struct Channel: Decodable { let id, name: String }
        struct Record: Decodable {
            let id: String
            let agent, harness, status, machine, dir, terminal, channel, name, title: String?
            let created, updated, activeAt: String?
            let pendingStart, launching: Bool?
        }
        let channels: [Channel]?
        let sessions: [Record]?
    }

    static func sessions() throws -> [LiveSession] {
        let home = FileManager.default.homeDirectoryForCurrentUser
        let registry = home.appendingPathComponent(".local/state/switchboard/registry.json")
        guard FileManager.default.fileExists(atPath: registry.path) else { return [] }
        let paths = ["/opt/homebrew/bin/tmux", "/usr/local/bin/tmux", "/opt/local/bin/tmux"]
        guard let path = paths.first(where: FileManager.default.isExecutableFile) else {
            throw CocoaError(.fileNoSuchFile)
        }
        let process = Process()
        process.executableURL = URL(fileURLWithPath: path)
        process.arguments = ["-N", "-L", "switchboard", "list-panes", "-a", "-F",
                             "#{session_name} #{pane_pid} #{pane_dead}"]
        let pipe = Pipe()
        process.standardOutput = pipe
        process.standardError = FileHandle.nullDevice
        try process.run()
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        guard process.terminationStatus == 0 else { return [] }
        return try decode(Data(contentsOf: registry), panes: String(decoding: data, as: UTF8.self))
    }

    static func decode(_ data: Data, panes: String) throws -> [LiveSession] {
        var live = [String: Int32]()
        for line in panes.split(separator: "\n") {
            let fields = line.split(separator: " ")
            guard fields.count == 3, fields[2] == "0", let pid = Int32(fields[1]) else { continue }
            live[String(fields[0])] = pid
        }
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        let registry = try decoder.decode(Registry.self, from: data)
        let fractional = ISO8601DateFormatter()
        fractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let plain = ISO8601DateFormatter()
        func date(_ value: String?) -> Date? {
            guard let value, !value.hasPrefix("0001-") else { return nil }
            return fractional.date(from: value) ?? plain.date(from: value)
        }
        return (registry.sessions ?? []).compactMap { record in
            guard (record.machine ?? "").isEmpty, record.pendingStart != true, record.launching != true,
                  record.status != "lost", record.status != "exited",
                  let terminal = record.terminal, let pid = live[terminal] else { return nil }
            let harness: Harness
            switch record.harness ?? record.agent {
            case "claude", "claude-code": harness = .claude
            case "codex": harness = .codex
            case "opencode": harness = .opencode
            default: return nil
            }
            let status: SessionStatus
            switch record.status {
            case "busy", "working", "starting": status = .working
            case "waiting": status = .approval
            case "idle", "ready": status = .idle
            default: status = .unknown
            }
            guard !record.id.isEmpty, record.id.allSatisfy({ $0.isLetter || $0.isNumber || $0 == "-" }) else { return nil }
            let journal = FileManager.default.homeDirectoryForCurrentUser
                .appendingPathComponent(".local/state/switchboard/sessions/\(record.id)/items.jsonl")
            let channel = registry.channels?.first { $0.id == record.channel }
            return LiveSession(id: record.id, harness: harness, directory: record.dir, pid: pid,
                               started: date(record.created), title: record.title ?? record.name,
                               channel: channel?.name ?? record.channel, status: status,
                               updated: date(record.activeAt) ?? date(record.updated), channelID: record.channel, feed: .journal(journal))
        }
    }
}
