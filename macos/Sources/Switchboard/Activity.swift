import Foundation

enum Activity {
    static func enrich(_ sessions: [LiveSession]) -> [LiveSession] {
        let pids = sessions.filter { $0.harness == .codex }.compactMap(\.pid)
        let files = openRollouts(pids)
        var seen = Set<String>()
        return sessions.flatMap { row -> [LiveSession] in
            guard let pid = row.pid else { return [row] }
            switch row.harness {
            case .claude:
                let url = FileManager.default.homeDirectoryForCurrentUser
                    .appendingPathComponent(".claude/sessions/\(pid).json")
                guard let file = try? FileHandle(forReadingFrom: url) else { return [row] }
                defer { try? file.close() }
                guard let data = try? file.read(upToCount: 65536) else { return [row] }
                return [claude(row, data: data)]
            case .codex:
                let rollouts = (files[pid] ?? []).compactMap { codex(row, file: $0) }
                if rollouts.isEmpty { return row.isServer ? [] : [row] }
                return rollouts.filter { seen.insert($0.id).inserted }
            case .opencode: return [row]
            }
        }
    }

    private struct ClaudeState: Decodable {
        let pid: Int32
        let cwd: String?
        let sessionId: String?
        let startedAt: Double
        let status: String?
        let statusUpdatedAt: Double?
        let waitingFor: String?
    }

    static func claude(_ row: LiveSession, data: Data) -> LiveSession {
        guard let state = try? JSONDecoder().decode(ClaudeState.self, from: data),
              state.pid == row.pid, let start = row.started,
              abs(start.timeIntervalSince1970 - state.startedAt / 1000) < 60 else { return row }
        var result = row
        result.directory = state.cwd ?? row.directory
        if let id = state.sessionId, UUID(uuidString: id) != nil, let cwd = result.directory {
            let folder = cwd.replacingOccurrences(of: "[^a-zA-Z0-9]", with: "-", options: .regularExpression)
            let home = FileManager.default.homeDirectoryForCurrentUser
            let url = home.appendingPathComponent(".claude/projects/\(folder)/\(id).jsonl")
            result.feed = .claude(url)
        }
        result.updated = state.statusUpdatedAt.map { Date(timeIntervalSince1970: $0 / 1000) }
        switch state.status {
        case "idle": result.status = .idle
        case "busy", "working", "running": result.status = .working
        case "waiting": result.status = state.waitingFor == "permission prompt" ? .approval : .input
        default: break
        }
        return result
    }

    // An app-server can host several threads. Only inspect rollouts held open
    // by a live Codex process, never enumerate the user's session history.
    private static func openRollouts(_ pids: [Int32]) -> [Int32: Set<URL>] {
        guard !pids.isEmpty else { return [:] }
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/sbin/lsof")
        process.arguments = ["-nP", "-p", pids.map(String.init).joined(separator: ","), "-Fpn"]
        let pipe = Pipe()
        process.standardOutput = pipe
        process.standardError = FileHandle.nullDevice
        do { try process.run() } catch { return [:] }
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        var current: Int32?
        var files = [Int32: Set<URL>]()
        for line in String(decoding: data, as: UTF8.self).split(separator: "\n") {
            if line.first == "p" { current = Int32(line.dropFirst()) }
            if let current, line.hasPrefix("n/"), line.hasSuffix(".jsonl"), line.contains("/rollout-") {
                files[current, default: []].insert(URL(fileURLWithPath: String(line.dropFirst())))
            }
        }
        return files
    }

    private struct Event: Decodable {
        struct Payload: Decodable {
            let id: String?
            let cwd: String?
            let type: String?
        }
        let type: String
        let timestamp: String?
        let payload: Payload
    }

    static func codex(_ row: LiveSession, file: URL) -> LiveSession? {
        guard let handle = try? FileHandle(forReadingFrom: file) else { return nil }
        defer { try? handle.close() }
        let decoder = JSONDecoder()
        guard let head = try? handle.read(upToCount: 262144),
              let first = head.split(separator: 10, maxSplits: 1).first,
              let meta = try? decoder.decode(Event.self, from: first),
              meta.type == "session_meta", let id = meta.payload.id, UUID(uuidString: id) != nil,
              let length = try? handle.seekToEnd() else { return nil }
        var result = row
        result.id = "codex:\(id)"
        result.directory = meta.payload.cwd ?? row.directory
        result.feed = .codex(file)
        result.title = "Codex · \(id.suffix(6))"
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        result.started = meta.timestamp.flatMap(formatter.date)
        let limit: UInt64 = 131072
        do {
            try handle.seek(toOffset: length > limit ? length - limit : 0)
            let tail = try handle.read(upToCount: Int(limit)) ?? Data()
            for line in tail.split(separator: 10).reversed() {
                guard let event = try? decoder.decode(Event.self, from: line),
                      event.type == "event_msg" || event.type == "response_item" else { continue }
                if result.updated == nil { result.updated = event.timestamp.flatMap(formatter.date) }
                switch event.payload.type {
                case "task_complete", "turn_aborted": result.status = .idle
                case "task_started", "user_message": result.status = .working
                case "function_call", "custom_tool_call":
                    result.status = .working
                    result.activity = "Tool requested"
                case "function_call_output", "custom_tool_call_output":
                    result.status = .working
                    result.activity = "Tool result received"
                case "reasoning": result.status = .working
                default: continue
                }
                break
            }
        } catch { return result }
        return result
    }
}
