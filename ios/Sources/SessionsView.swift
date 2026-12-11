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
    // SB_OPEN=<session id> in the launch environment opens that session.
    @State private var path: [String] = ProcessInfo.processInfo.environment["SB_OPEN"].map { [$0] } ?? []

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
                Section {
                    ForEach(sessions) { s in
                        NavigationLink(value: s.id) {
                            SessionRow(session: s)
                        }
                    }
                } footer: {
                    if loaded && sessions.isEmpty && error == nil {
                        Text("No sessions yet. Start one on the Mac:\nswitchboard start claude --dir <folder>")
                    }
                }
            }
            .navigationTitle("Switchboard")
            .navigationDestination(for: String.self) { id in
                SessionView(api: api, sessionID: id)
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
    }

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
