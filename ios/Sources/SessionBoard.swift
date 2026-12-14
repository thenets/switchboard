import Foundation

// The Sessions tab's model (TN-499): every worker sorted into Needs you,
// Running and Finished from the server's own state (status, the prompt's
// name, pending_start, stop_asked), never from "your turn". The view is
// SessionsTab in SessionsSheet.swift.

/// The three groups of the Sessions tab.
struct SessionBoard {
    /// One day of Finished: "Today", "Yesterday", "Wednesday, Dec 9".
    struct Day: Equatable, Identifiable {
        let title: String
        let sessions: [AgentSession]
        var id: String { title }
    }

    /// Blocked on Luiz: a prompt, an approval, a question, a start or a
    /// close the main session asked for.
    var needsYou: [AgentSession] = []
    /// Working right now (or starting).
    var running: [AgentSession] = []
    /// Done and waiting for the next instruction, or stopped: by day, newest first.
    var finished: [Day] = []

    var finishedCount: Int { finished.reduce(0) { $0 + $1.sessions.count } }
    var isEmpty: Bool { needsYou.isEmpty && running.isEmpty && finished.isEmpty }

    /// Workers only: the main session is the chat itself.
    static func build(_ sessions: [AgentSession], now: Date, calendar: Calendar = .current) -> SessionBoard {
        var board = SessionBoard()
        var done: [AgentSession] = []
        let newest = sessions.filter { $0.agent != "main" }.sorted { a, b in
            (ServerTime.parse(a.active_at) ?? .distantPast) > (ServerTime.parse(b.active_at) ?? .distantPast)
        }
        for s in newest {
            if s.ask != nil {
                board.needsYou.append(s)
            } else if s.isWorking {
                board.running.append(s)
            } else {
                done.append(s)
            }
        }
        var days: [(key: Date?, title: String, sessions: [AgentSession])] = []
        for s in done {
            let at = ServerTime.parse(s.active_at)
            let key = at.map { calendar.startOfDay(for: $0) }
            if let i = days.firstIndex(where: { $0.key == key }) {
                days[i].sessions.append(s)
            } else {
                days.append((key, dayTitle(at, now: now, calendar: calendar), [s]))
            }
        }
        board.finished = days.map { Day(title: $0.title, sessions: $0.sessions) }
        return board
    }

    /// "Today", "Yesterday", "Wednesday, Dec 9" this year, "Nov 2, 2025"
    /// before it; "Earlier" without a date (an older server).
    static func dayTitle(_ date: Date?, now: Date, calendar: Calendar) -> String {
        guard let date else { return "Earlier" }
        if calendar.isDate(date, inSameDayAs: now) { return "Today" }
        if let y = calendar.date(byAdding: .day, value: -1, to: now), calendar.isDate(date, inSameDayAs: y) {
            return "Yesterday"
        }
        let f = DateFormatter()
        f.calendar = calendar
        f.timeZone = calendar.timeZone
        f.locale = calendar.locale ?? Locale(identifier: "en_US_POSIX")
        let sameYear = calendar.component(.year, from: date) == calendar.component(.year, from: now)
        f.dateFormat = sameYear ? "EEEE, MMM d" : "MMM d, yyyy"
        return f.string(from: date)
    }

    /// The row's badge: the channel that started the session or that it
    /// works for; the main session's own workers belong to Everything.
    static func channelName(_ s: AgentSession, channels: [Channel]) -> String {
        channelName(s.channel, channels: channels)
    }

    /// A channel's shown name by id ("Everything" for none).
    static func channelName(_ id: String?, channels: [Channel]) -> String {
        guard let id, !id.isEmpty else { return "Everything" }
        guard let c = channels.first(where: { $0.id == id }) else { return "Channel" }
        return SidebarStore.title(c)
    }
}

extension AgentSession {
    /// Working now: busy, starting, or being launched.
    var isWorking: Bool {
        guard isLive else { return false }
        if launching == true { return true }
        return !["idle", "done", "waiting"].contains(status)
    }

    /// What Luiz must do, in plain words; nil when nothing waits on him.
    var ask: String? {
        guard isLive else { return nil }
        if pending_start == true { return "Approve starting this session" }
        if let manualIncident { return manualIncident.summary }
        if pendingPermissions.count > 1 { return "Waiting for you (\(pendingPermissions.count))" }
        if status == "waiting" { return Self.askLabel(prompt: prompt, text: prompt_text) }
        if stop_asked != nil { return "Approve closing this session" }
        return nil
    }

    /// The prompt's name says what it is: a terminal prompt (trust,
    /// permission), a structured approval's kind (edit, bash, webfetch), a
    /// question, or the pending start.
    static func askLabel(prompt: String?, text: String?) -> String {
        switch (prompt ?? "").lowercased() {
        case "start": return "Approve starting this session"
        case "trust": return "Trust this folder"
        case "edit", "write", "multiedit", "patch", "apply_patch", "notebookedit": return "Approve a file change"
        case "bash", "shell": return "Approve a command"
        case "webfetch", "websearch", "fetch", "web": return "Approve a web request"
        case "askuserquestion", "question", "": return "Answer a question"
        case "permission": return terminalPermission(text)
        default: return "Approve an action"
        }
    }

    /// Claude Code's terminal permission prompt carries no kind of its own:
    /// the header it draws under its last rule ("Bash command", "Edit
    /// file", "Create file", "Fetch") says which.
    private static func terminalPermission(_ text: String?) -> String {
        guard let text else { return "Approve an action" }
        let lines = text.components(separatedBy: .newlines)
        let rule = lines.lastIndex { $0.contains("────") } ?? -1
        let header = lines.dropFirst(rule + 1)
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .first { !$0.isEmpty } ?? ""
        if header.hasPrefix("Bash command") { return "Approve a command" }
        if header.hasPrefix("Edit file") || header.hasPrefix("Create file") || header.hasPrefix("Write") {
            return "Approve a file change"
        }
        if header.hasPrefix("Fetch") { return "Approve a web request" }
        return "Approve an action"
    }

    /// Where it runs: the place, or the lost machine's line (sessions.md §6d).
    func placeLine(now: Date = Date()) -> String {
        if isStale, let ssh_error { return ssh_error }
        if isStale, let machine {
            let heard = ServerTime.parse(last_heard).map { " · last heard \(Ago.text($0, now: now))" } ?? ""
            return "\(machine): connection lost\(heard) · \(folder)"
        }
        return place
    }

    /// The row's line under the title: the ask, "Working", "Finished 12
    /// min ago" or "Stopped 4 hr ago", then where it runs. A lost machine
    /// says so instead (sessions.md §6d).
    func rowDetail(now: Date = Date()) -> String {
        if isStale { return "\(ask.map { "\($0) · " } ?? "")\(placeLine(now: now))" }
        if let ask { return "\(ask) · \(place)" }
        if isWorking { return "Working · \(place)" }
        let word = isLive ? "Finished" : "Stopped"
        if let at = ServerTime.parse(active_at) { return "\(word) \(Ago.text(at, now: now)) · \(place)" }
        return "\(word) · \(place)"
    }
}
