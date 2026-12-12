import SwiftUI

/// Every agent session on the server.
struct SessionsView: View {
    let api: API
    let pairing: Pairing
    let onUnpair: () -> Void

    @State private var sessions: [AgentSession] = []
    @State private var error: String?
    @State private var loaded = false
    @State private var unauthorized = false
    @State private var confirmUnpair = false
    @State private var showEnded = false
    // SB_OPEN=<session id> in the launch environment opens that session;
    // a path such as `main-id,worker-id:terminal` opens screens in turn.
    @State private var path: [Route] = (ProcessInfo.processInfo.environment["SB_OPEN"] ?? "")
        .split(separator: ",").map { item in
            let parts = item.split(separator: ":")
            return Route(id: String(parts[0]), terminal: parts.dropFirst().first == "terminal")
        }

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
                    }
                }
                Section {
                    ForEach(live) { s in
                        NavigationLink(value: Route(id: s.id)) { SessionRow(session: s) }
                    }
                } header: {
                    if !live.isEmpty { Text("Workers") }
                } footer: {
                    if loaded && sessions.isEmpty && error == nil {
                        Text("No sessions yet. Start one on the Mac:\nswitchboard start claude --dir <folder>")
                    }
                }
                if !ended.isEmpty {
                    Section(isExpanded: $showEnded) {
                        ForEach(ended) { s in
                            NavigationLink(value: Route(id: s.id)) { SessionRow(session: s) }
                        }
                    } header: {
                        Text("Ended (\(ended.count))")
                    }
                }
            }
            .listStyle(.sidebar)
            .navigationTitle("Switchboard")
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
    }

    /// The live main session, shown on its own at the top.
    private var mainSession: AgentSession? { sessions.first { $0.agent == "main" && $0.isLive } }
    private var live: [AgentSession] { sessions.filter { $0.isLive && $0.id != mainSession?.id } }
    private var ended: [AgentSession] { sessions.filter { !$0.isLive } }

    private func load() async {
        do {
            sessions = try await api.sessions()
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
                Text(session.title).font(.headline)
                Spacer()
                StatusBadge(status: session.status)
            }
            Text("\(session.agent) · \(session.folder)")
                .font(.subheadline).foregroundStyle(.secondary)
        }
        .padding(.vertical, 2)
        .opacity(session.isLive ? 1 : 0.5)
    }
}
