import SwiftUI

/// Every agent session on the server.
struct SessionsView: View {
    @State private var server = Server.initial
    @State private var sessions: [AgentSession] = []
    @State private var error: String?
    @State private var loaded = false
    @State private var editingServer = false
    // SB_OPEN=<session id> in the launch environment opens that session.
    @State private var path: [String] = ProcessInfo.processInfo.environment["SB_OPEN"].map { [$0] } ?? []

    private var api: API { API(base: server) }

    var body: some View {
        NavigationStack(path: $path) {
            List {
                if let error {
                    Section {
                        Label(error, systemImage: "wifi.exclamationmark")
                            .foregroundStyle(.red)
                        Text("Server: \(server)").font(.footnote).foregroundStyle(.secondary)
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
                Button { editingServer = true } label: { Image(systemName: "gearshape") }
            }
            .refreshable { await load() }
            .task(id: server) { await poll(every: 2) { await load() } }
            .alert("Server address", isPresented: $editingServer) {
                ServerField(server: $server)
            } message: {
                Text("Where switchboard serve --lan is listening.")
            }
        }
    }

    private func load() async {
        do {
            sessions = try await api.sessions()
            error = nil
        } catch {
            self.error = "Can't reach the server: \(error.localizedDescription)"
        }
        loaded = true
    }
}

private struct ServerField: View {
    @Binding var server: String
    @State private var text = ""

    var body: some View {
        TextField(defaultServer, text: $text)
            .keyboardType(.URL)
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .onAppear { text = server }
        Button("Save") {
            server = text.isEmpty ? defaultServer : text
            UserDefaults.standard.set(server, forKey: Server.key)
        }
        Button("Cancel", role: .cancel) {}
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
