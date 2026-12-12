import SwiftUI

/// Every agent session on the server.
struct SessionsView: View {
    let api: API
    let pairing: Pairing
    let onUnpair: () -> Void

    @State private var sessions: [AgentSession] = []
    @State private var channels: [Channel] = []
    @State private var showArchived = false
    @State private var error: String?
    @State private var loaded = false
    @State private var unauthorized = false
    @State private var confirmUnpair = false
    @State private var showEnded = false
    // SB_OPEN=<session id> in the launch environment opens that session;
    // a path such as `main-id,worker-id:terminal` opens screens in turn.
    // SB_CHANNEL=<channel id or name> opens a channel's page.
    @State private var path: NavigationPath = {
        var p = NavigationPath()
        let env = ProcessInfo.processInfo.environment
        for item in (env["SB_OPEN"] ?? "").split(separator: ",") {
            let parts = item.split(separator: ":")
            p.append(Route(id: String(parts[0]), terminal: parts.dropFirst().first == "terminal"))
        }
        if let ch = env["SB_CHANNEL"], !ch.isEmpty { p.append(ChannelRoute(id: ch)) }
        return p
    }()

    var body: some View {
        NavigationStack(path: $path) {
            List {
                if let error {
                    Section {
                        Label(error, systemImage: unauthorized ? "lock.slash" : "wifi.exclamationmark")
                            .foregroundStyle(.red)
                        Text("Server: \(pairing.url)").font(.footnote).foregroundStyle(.secondary)
                        if unauthorized {
                            Button("Pair again", action: onUnpair)
                        }
                    }
                }
                if let main = mainSession {
                    Section("Main session") {
                        NavigationLink(value: Route(id: main.id)) { SessionRow(session: main) }
                            .contextMenu { renameButton(main) }
                    }
                }
                if !activeChannels.isEmpty {
                    Section("Channels") {
                        ForEach(activeChannels) { c in
                            NavigationLink(value: ChannelRoute(id: c.id)) { ChannelRow(channel: c) }
                        }
                    }
                }
                Section {
                    ForEach(live) { s in
                        NavigationLink(value: Route(id: s.id)) { SessionRow(session: s) }
                            .contextMenu { renameButton(s) }
                    }
                } header: {
                    if !live.isEmpty { Text("Workers") }
                } footer: {
                    if loaded && sessions.isEmpty && error == nil {
                        Text("No sessions yet. Start one on the Mac:\nswitchboard start claude --dir <folder>")
                    }
                }
                if !archivedChannels.isEmpty {
                    Section(isExpanded: $showArchived) {
                        ForEach(archivedChannels) { c in
                            NavigationLink(value: ChannelRoute(id: c.id)) { ChannelRow(channel: c) }
                        }
                    } header: {
                        Text("Archived channels (\(archivedChannels.count))")
                    }
                }
                if !ended.isEmpty {
                    Section(isExpanded: $showEnded) {
                        ForEach(ended) { s in
                            NavigationLink(value: Route(id: s.id)) { SessionRow(session: s) }
                            .contextMenu { renameButton(s) }
                        }
                    } header: {
                        Text("Ended (\(ended.count))")
                    }
                }
            }
            .listStyle(.sidebar)
            .navigationTitle("Switchboard")
            .navigationDestination(for: ChannelRoute.self) { r in
                ChannelView(api: api, channelID: r.id)
            }
            .navigationDestination(for: Route.self) { r in
                if r.terminal {
                    TerminalView(api: api, sessionID: r.id)
                } else {
                    SessionView(api: api, sessionID: r.id)
                }
            }
            .toolbar {
                Menu {
                    Section("Paired over TLS") {
                        Text(pairing.url)
                        Text("Server key \(pairing.shortPin)")
                        Text("This iPhone: \(pairing.device)")
                    }
                    Button("Unpair this iPhone", role: .destructive) { confirmUnpair = true }
                } label: { Image(systemName: "gearshape") }
            }
            .refreshable { await load() }
            .task { await poll(every: 2) { await load() } }
            .confirmationDialog("Unpair this iPhone?", isPresented: $confirmUnpair, titleVisibility: .visible) {
                Button("Unpair", role: .destructive, action: onUnpair)
            } message: {
                Text("It forgets its token here. To cut it off on the server too, run switchboard revoke \(pairing.device) on the Mac.")
            }
        }
        .environment(\.openRoute) { path.append($0) }
        .renameAlert(api: api, session: renaming, shown: $renameShown) { await load() }
    }

    /// The live main session, shown on its own at the top.
    private var mainSession: AgentSession? { sessions.first { $0.agent == "main" && $0.isLive } }
    /// The main session's own workers (a channel's show on its page).
    private var live: [AgentSession] { sessions.filter { $0.isLive && $0.id != mainSession?.id && $0.channel == nil } }
    private var activeChannels: [Channel] { channels.filter { !$0.isArchived } }
    private var archivedChannels: [Channel] { channels.filter(\.isArchived) }
    private var ended: [AgentSession] { sessions.filter { !$0.isLive } }

    @State private var renaming: AgentSession?
    @State private var renameShown = false

    private func renameButton(_ s: AgentSession) -> some View {
        Button { renaming = s; renameShown = true } label: { Label("Rename…", systemImage: "pencil") }
    }

    private func load() async {
        do {
            async let s = api.sessions()
            async let c = api.channels()
            sessions = try await s
            channels = (try? await c) ?? []
            error = nil
        } catch let e as APIError where e.unauthorized {
            unauthorized = true
            sessions = []
            error = "This iPhone isn't paired with the server anymore."
        } catch {
            unauthorized = false
            self.error = "Can't reach the server: \(error.localizedDescription)"
        }
        loaded = true
    }
}

private struct SessionRow: View {
    let session: AgentSession

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(session.label).font(.headline)
                Spacer()
                StatusBadge(status: session.status)
            }
            Text([session.title?.isEmpty == false ? session.name : nil, session.agent, session.folder].compactMap { $0 }.joined(separator: " · "))
                .font(.subheadline).foregroundStyle(.secondary)
        }
        .padding(.vertical, 2)
        .opacity(session.isLive ? 1 : 0.5)
    }
}
