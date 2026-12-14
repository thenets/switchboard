import SwiftUI

struct MainMemoryEntry: Decodable, Identifiable, Sendable {
    let id: String
    let kind: String
    let scope: String
    let topic: String
    let text: String
    let source: String
    let sourceRetained: Bool
    let excerpt: String?

    enum CodingKeys: String, CodingKey {
        case id, kind, scope, topic, text, source, excerpt
        case sourceRetained = "source_retained"
    }

    var inferred: Bool { kind == "inferred" }
}

extension API {
    func mainMemories() async throws -> [MainMemoryEntry] {
        try await call("GET", "/main/memory")
    }

    func deleteMainMemory(_ id: String) async throws {
        struct Response: Decodable { let ok: Bool }
        let _: Response = try await call("DELETE", "/main/memory/\(id)")
    }
}

struct MainMemorySheet: View {
    let api: API
    @Environment(\.dismiss) private var dismiss
    @State private var entries: [MainMemoryEntry] = []
    @State private var loading = true
    @State private var deleting: String?
    @State private var error: String?

    var body: some View {
        NavigationStack {
            List {
                if loading {
                    ProgressView()
                } else if entries.isEmpty && error == nil {
                    Text("No saved preferences").foregroundStyle(.secondary)
                }
                ForEach(entries) { entry in
                    VStack(alignment: .leading, spacing: 6) {
                        Text(verbatim: entry.text)
                        Text(entry.inferred ? "Inferred" : "Confirmed by you")
                            .font(.subheadline)
                        Text(verbatim: entry.scope == "global" ? "All conversations" : entry.scope)
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                        if entry.source.hasPrefix("turn:") {
                            if entry.sourceRetained {
                                Text(verbatim: entry.source)
                                    .font(.caption.monospaced())
                                    .foregroundStyle(.secondary)
                                if let excerpt = entry.excerpt {
                                    Text(verbatim: excerpt).font(.footnote).foregroundStyle(.secondary)
                                }
                            } else {
                                Text("Source conversation is no longer retained")
                                    .font(.footnote)
                                    .foregroundStyle(.secondary)
                            }
                        }
                    }
                    .accessibilityIdentifier("memory-\(entry.id)")
                    .swipeActions {
                        if entry.inferred {
                            Button("Delete", role: .destructive) { Task { await remove(entry) } }
                                .disabled(deleting != nil)
                        }
                    }
                }
                if let error {
                    Text(verbatim: error).foregroundStyle(.red)
                }
            }
            .navigationTitle("Main memory")
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
            .task { await load() }
            .refreshable { await load() }
        }
    }

    private func load() async {
        defer { loading = false }
        do {
            entries = try await api.mainMemories()
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func remove(_ entry: MainMemoryEntry) async {
        guard deleting == nil else { return }
        deleting = entry.id
        defer { deleting = nil }
        do {
            try await api.deleteMainMemory(entry.id)
            entries.removeAll { $0.id == entry.id }
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }
}
