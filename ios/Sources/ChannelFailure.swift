import Foundation

struct ChannelFailure: Hashable, Identifiable {
    enum Source: Hashable {
        case send
        case answer
        case task(String)
        case session(String)
    }

    let source: Source
    let title: String
    let message: String
    var id: Self { self }

    static func note(for task: ChatTask) -> String? {
        detail(task.note)
    }

    private static func detail(_ text: String?) -> String? {
        guard let text = text?.trimmingCharacters(in: .whitespacesAndNewlines), !text.isEmpty else { return nil }
        return text
    }

    /// Tasks arrive oldest first and sessions newest first. Finished tasks
    /// keep their notes in the transcript when a new message takes their place.
    static func current(tasks: [ChatTask], sessions: [AgentSession]) -> Self? {
        if let session = sessions.first, session.status == "exited",
           let message = detail(session.start_error), tasks.last?.open != true {
            return Self(source: .session(session.id), title: "Session failed to start", message: message)
        }
        if let task = tasks.last, task.status == "failed", task.delegation?.state != "superseded", let message = note(for: task),
           !sessions.contains(where: { $0.isLive && $0.id != task.session }),
           !["stopped by Luiz", "cancelled by Luiz", "channel archived", "Luiz denied the channel"].contains(message) {
            return Self(source: .task(task.id), title: "Task failed", message: message)
        }
        if let session = sessions.first(where: \.isStale) {
            let machine = session.machine ?? "the remote machine"
            return Self(source: .session(session.id), title: "Session disconnected",
                        message: detail(session.ssh_error) ?? "Waiting to reconnect to \(machine).")
        }
        if let task = tasks.last(where: { $0.status == "queued" && note(for: $0) != nil }),
           let message = note(for: task) {
            return Self(source: .task(task.id), title: "Task waiting to start", message: message)
        }
        if !sessions.contains(where: \.isLive), let session = sessions.first, session.status == "lost",
           let message = detail(session.mode_note), message.hasPrefix("recovery failed:") {
            return Self(source: .session(session.id), title: "Couldn’t recover session", message: message)
        }
        return nil
    }
}

struct ChannelFailureState {
    var action: ChannelFailure?
    private(set) var server: ChannelFailure?
    private var dismissed: ChannelFailure?

    var visible: ChannelFailure? {
        action ?? (server == dismissed ? nil : server)
    }

    mutating func refresh(_ failure: ChannelFailure?) {
        if server != failure { dismissed = nil }
        server = failure
    }

    mutating func dismiss() {
        if action == nil { dismissed = server }
        action = nil
    }
}
