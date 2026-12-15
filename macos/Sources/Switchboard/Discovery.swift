import Darwin
import Foundation

/// Discovers interactive coding harnesses from process metadata only.
/// It deliberately does not inspect transcripts, databases, environment values, or files.
struct Discovery {
    private static let processDateFormatter: DateFormatter = {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.timeZone = TimeZone.current
        formatter.dateFormat = "EEE MMM d HH:mm:ss yyyy"
        return formatter
    }()

    static func sessions() -> [LiveSession] {
        let records = readProcesses()
        let candidates = records.compactMap { process -> (ProcessRecord, Harness, Bool)? in
            guard let harness = harness(in: process.command) else { return nil }
            return (process, harness, isServerProcess(process.command, harness: harness))
        }
        let parents = Dictionary(records.map { ($0.pid, $0.parentPID) }, uniquingKeysWith: { first, _ in first })
        let leaves = candidates.filter { candidate in
            !candidates.contains { child in
                child.0.parentPID == candidate.0.pid && child.1 == candidate.1 && child.2 == candidate.2
            }
        }
        return leaves.map { process, harness, isServer in
            var ancestors = [Int32]()
            var parent = process.parentPID
            while parent > 1 && !ancestors.contains(parent) {
                ancestors.append(parent)
                parent = parents[parent] ?? 0
            }
            return LiveSession(
                id: "local:\(harness.rawValue):\(process.pid):\(Int(process.started.timeIntervalSince1970))",
                harness: harness,
                directory: workingDirectory(pid: process.pid),
                pid: process.pid,
                started: process.started,
                isServer: isServer, ancestors: ancestors,
                feed: harness == .opencode ? openCodeSource(process.command) : nil
            )
        }.sorted { ($0.started ?? .distantPast) < ($1.started ?? .distantPast) }
    }

    private struct ProcessRecord {
        let pid: Int32
        let parentPID: Int32
        let started: Date
        let command: String
    }

    private static func readProcesses() -> [ProcessRecord] {
        let task = Process()
        task.executableURL = URL(fileURLWithPath: "/bin/ps")
        task.environment = ["LC_ALL": "C"]
        task.arguments = ["-ww", "-U", String(getuid()), "-o", "uid=,pid=,ppid=,lstart=,command="]
        let output = Pipe()
        task.standardOutput = output
        task.standardError = FileHandle.nullDevice
        do {
            try task.run()
            let data = output.fileHandleForReading.readDataToEndOfFile()
            task.waitUntilExit()
            guard task.terminationStatus == 0 else { return [] }
            let text = String(decoding: data, as: UTF8.self)
            return text.split(separator: "\n").compactMap(parseProcessLine)
        } catch {
            return []
        }
    }

    private static func parseProcessLine(_ line: Substring) -> ProcessRecord? {
        let fields = line.split(maxSplits: 8, omittingEmptySubsequences: true, whereSeparator: \.isWhitespace)
        guard fields.count == 9,
              let uid = uid_t(fields[0]), uid == getuid(),
              let pid = Int32(fields[1]), let ppid = Int32(fields[2]) else { return nil }
        let dateText = fields[3...7].joined(separator: " ")
        guard let started = processDateFormatter.date(from: dateText) else { return nil }
        return ProcessRecord(pid: pid, parentPID: ppid, started: started, command: String(fields[8]))
    }

    static func harness(in command: String) -> Harness? {
        // `command` is used only transiently for executable identification and is
        // never returned, logged, or persisted. Ignore general prompt text by
        // matching executable-like tokens only.
        let tokens = command.split(maxSplits: 4, whereSeparator: \.isWhitespace)
        guard let first = tokens.first else { return nil }
        let runtime = ["node", "bun", "deno"].contains((String(first) as NSString).lastPathComponent)
        let index = runtime ? 1 : 0
        guard tokens.indices.contains(index) else { return nil }
        let path = String(tokens[index])
        let name = (path as NSString).lastPathComponent
        let args = tokens.dropFirst(index + 1)
        if name == "claude" || path.hasSuffix("/claude-code/cli.js") ||
            (path.contains("/claude/versions/") && name.first?.isNumber == true) {
            if ["rc", "remote-control", "mcp", "update", "doctor"].contains(args.first ?? "") { return nil }
            return .claude
        }
        if name == "codex" || path.hasSuffix("/codex/bin/codex.js") {
            if ["mcp-server", "mcp", "login", "logout", "completion"].contains(args.first ?? "") { return nil }
            return .codex
        }
        if name == "opencode" || name == "opencode.exe" {
            if ["serve", "web", "auth", "mcp", "upgrade"].contains(args.first ?? "") { return nil }
            return .opencode
        }
        return nil
    }

    static func openCodeSource(_ command: String) -> FeedSource? {
        let tokens = command.split(whereSeparator: \.isWhitespace)
        for (index, token) in tokens.enumerated() {
            if token == "--" { break }
            let id: String
            if token.hasPrefix("--session=") {
                id = String(token.dropFirst("--session=".count))
            } else if (token == "-s" || token == "--session"), index + 1 < tokens.count {
                id = String(tokens[index + 1])
            } else { continue }
            if id.hasPrefix("ses_"), id.dropFirst(4).allSatisfy({ $0.isLetter || $0.isNumber }) {
                return .openCode(id)
            }
        }
        return nil
    }

    private static func isServerProcess(_ command: String, harness: Harness) -> Bool {
        guard harness == .codex else { return false }
        let tokens = command.split(maxSplits: 3, whereSeparator: \.isWhitespace)
        let index = tokens.first == "codex" || tokens.first?.hasSuffix("/codex") == true ? 1 : 2
        return tokens.indices.contains(index) && tokens[index] == "app-server"
    }

    private static func workingDirectory(pid: Int32) -> String? {
        var info = proc_vnodepathinfo()
        let count = proc_pidinfo(pid, PROC_PIDVNODEPATHINFO, 0, &info, Int32(MemoryLayout<proc_vnodepathinfo>.size))
        guard count == MemoryLayout<proc_vnodepathinfo>.size else { return nil }
        return withUnsafePointer(to: &info.pvi_cdir.vip_path) {
            $0.withMemoryRebound(to: CChar.self, capacity: Int(MAXPATHLEN)) { pointer in
                let path = String(cString: pointer)
                return path.isEmpty ? nil : path
            }
        }
    }
}
