import SwiftUI

extension API {
    /// Names a session by hand; the server's model never renames it after.
    /// An empty title hands it back to the model.
    func rename(session: String, title: String) async throws {
        let _: AgentSession = try await call("POST", "/sessions/\(session)/title", body: ["title": title])
    }
}

/// "Rename…": an alert with the title in a field. Saving a name keeps it
/// for good; "Name it for me" gives it back to the automatic titles.
struct RenameAlert: ViewModifier {
    let api: API
    let session: AgentSession?
    @Binding var shown: Bool
    let done: () async -> Void
    @State private var text = ""
    @State private var problem: String?

    func body(content: Content) -> some View {
        content
            .alert("Rename", isPresented: $shown) {
                TextField("Title", text: $text)
                    .accessibilityIdentifier("renameField")
                Button("Save") { save(text) }
                if session?.title_set == true {
                    Button("Name it for me") { save("") }
                }
                Button("Cancel", role: .cancel) {}
            } message: {
                Text("Your name stays: it is never renamed automatically.")
            }
            .onChange(of: shown) { _, now in if now { text = session?.label ?? "" } }
            .alert("Couldn't rename it", isPresented: .constant(problem != nil)) {
                Button("OK") { problem = nil }
            } message: { Text(problem ?? "") }
    }

    private func save(_ title: String) {
        guard let id = session?.id else { return }
        Task {
            do {
                try await api.rename(session: id, title: title)
                await done()
            } catch {
                problem = error.localizedDescription
            }
        }
    }
}

extension View {
    func renameAlert(api: API, session: AgentSession?, shown: Binding<Bool>, done: @escaping () async -> Void) -> some View {
        modifier(RenameAlert(api: api, session: session, shown: shown, done: done))
    }
}
