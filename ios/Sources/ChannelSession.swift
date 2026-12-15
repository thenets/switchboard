import SwiftUI

extension Notification.Name {
    static let channelSessionChanged = Notification.Name("channelSessionChanged")
}

extension Channel {
    var liveSessionID: String? {
        guard let session, !session.isEmpty else { return nil }
        return session
    }

    var sessionNeedsStop: Bool {
        running != nil || status == "waiting" || (liveSessionID != nil && status == "busy")
    }

    var canStartNewSession: Bool {
        !isArchived && !isPending && !sessionNeedsStop
    }
}

struct ChannelSessionRequest: Encodable, Sendable {
    let agent: String
    let session: String

    init(channel: Channel, agent: String) {
        self.agent = agent
        session = channel.liveSessionID ?? ""
    }
}

private struct ChannelStopRequest: Encodable, Sendable {
    let session: String
    let idle: Bool
}

extension API {
    func stopChannelSession(_ id: String, session: String, idle: Bool) async throws {
        let _: [String: Bool] = try await call("POST", "/channels/\(id)/stop",
                                              body: ChannelStopRequest(session: session, idle: idle))
    }

    func startChannelSession(_ channel: Channel, agent: String) async throws -> Channel {
        try await call("POST", "/channels/\(channel.id)/session",
                       body: ChannelSessionRequest(channel: channel, agent: agent))
    }
}

struct ChannelSessionPicker: View {
    let api: API
    let channel: Channel
    let switching: Bool
    let started: (Channel) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var machine: MachineHarnesses?
    @State private var loadError: String?
    @State private var starting = false
    @State private var startError: String?
    @State private var replacement: HarnessState?
    @State private var confirmReplacement = false

    private var usesSampleHarnesses: Bool {
        #if DEBUG
        let environment = ProcessInfo.processInfo.environment
        return environment["SB_OFFLINE"] == "1" && environment["SB_CHANNEL"] == "demo-idle"
            && channel.id.hasPrefix("sample-")
        #else
        return false
        #endif
    }

    var body: some View {
        NavigationStack {
            List {
                Section(channel.machineTitle) {
                    if let machine {
                        if machine.harnesses.isEmpty {
                            Text("No harnesses are available on this machine.")
                        }
                        ForEach(machine.harnesses) { harness in
                            harnessRow(harness, on: machine)
                        }
                    } else if let loadError {
                        Text(loadError)
                        Button("Try again") { Task { await load() } }
                    } else {
                        ProgressView("Loading harnesses")
                    }
                }
                if starting {
                    ProgressView("Starting session")
                }
                if let startError {
                    Text(startError)
                        .foregroundStyle(Theme.danger)
                        .accessibilityIdentifier("channelSessionError")
                }
            }
            .scrollContentBackground(.hidden)
            .background(Theme.sheet)
            .navigationTitle(switching ? "Switch harness" : "New session")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                        .disabled(starting)
                }
            }
            .confirmationDialog("Replace the current session?", isPresented: $confirmReplacement,
                                titleVisibility: .visible, presenting: replacement) { harness in
                Button(switching ? "Switch harness" : "Replace session", role: .destructive) { start(harness) }
            } message: { harness in
                Text("The current session will close and a fresh \(harness.display) session will start in #\(channel.name).")
            }
        }
        .presentationBackground(Theme.sheet)
        .interactiveDismissDisabled(starting)
        .task { await load() }
    }

    private func harnessRow(_ harness: HarnessState, on machine: MachineHarnesses) -> some View {
        let current = switching && harness.name == channel.agent
        let problem = HarnessRules.problem(harness.name, on: machine)
            ?? machine.state.flatMap { $0 == "online" ? nil : "Machine status: \($0)." }
        return Button {
            if channel.liveSessionID != nil {
                replacement = harness
                confirmReplacement = true
            } else {
                start(harness)
            }
        } label: {
            VStack(alignment: .leading, spacing: 4) {
                HStack {
                    Text(harness.ready ? harness.menuTitle : harness.display)
                    if current {
                        Spacer()
                        Image(systemName: "checkmark")
                            .font(.body.weight(.semibold))
                            .accessibilityLabel("Current")
                    }
                }
                if let problem {
                    Text(problem)
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
            }
        }
        .disabled(current || problem != nil || starting)
        .accessibilityIdentifier("channelSessionHarness.\(harness.name)")
    }

    private func load() async {
        loadError = nil
        let all: [MachineHarnesses]? = if usesSampleHarnesses {
            HarnessRules.samples()
        } else {
            await api.harnesses()
        }
        guard let all else {
            if !Task.isCancelled { loadError = "Couldn't load harnesses. Check the connection and try again." }
            return
        }
        guard !Task.isCancelled else { return }
        guard let here = HarnessRules.on(channel.machine, in: all) else {
            loadError = "The server did not list harnesses for \(channel.machineTitle)."
            return
        }
        machine = here
    }

    private func start(_ harness: HarnessState) {
        guard !starting else { return }
        guard !usesSampleHarnesses else {
            startError = "Starting a session requires a connected server."
            return
        }
        starting = true
        startError = nil
        Task {
            defer { starting = false }
            do {
                let updated = try await api.startChannelSession(channel, agent: harness.name)
                started(updated)
                dismiss()
            } catch {
                startError = error.localizedDescription
            }
        }
    }
}
