import SwiftUI

@main
struct SwitchboardApp: App {
    var body: some Scene {
        Window("Switchboard", id: "monitor") {
            MonitorView().frame(minWidth: 720, minHeight: 440)
        }
        .defaultSize(width: 960, height: 620)
    }
}

private struct Snapshot: Sendable {
    var groups: [SessionGroup] = []
    var warning: String?
    var rows: [LiveSession] { groups.flatMap(\.sessions) }

    static func read() -> Snapshot {
        let local = Activity.enrich(Discovery.sessions())
        do {
            let managed = try Managed.sessions()
            return Snapshot(groups: SessionGroup.groups(for: LiveSession.merge(local, managed)))
        } catch {
            return Snapshot(groups: SessionGroup.groups(for: local),
                            warning: "Switchboard channel data unavailable")
        }
    }
}

private struct MonitorView: View {
    @State private var snapshot = Snapshot()
    @State private var selection: String?
    @State private var collapsed = Set<SessionGroup.Key>()
    @State private var loading = true

    var body: some View {
        NavigationSplitView {
            List(selection: $selection) {
                ForEach(snapshot.groups) { group in
                    Section(isExpanded: expanded(group.id)) {
                        ForEach(group.sessions) { row in
                            SessionRow(row: row).tag(row.id)
                        }
                    } header: {
                        HStack {
                            Label(group.name, systemImage: group.id.icon).lineLimit(1).truncationMode(.middle)
                            Spacer()
                            Text(group.sessions.count, format: .number).monospacedDigit()
                        }
                        .help(group.name)
                    }
                }
            }
            .listStyle(.sidebar)
            .navigationSplitViewColumnWidth(min: 240, ideal: 285, max: 420)
            .safeAreaInset(edge: .bottom, spacing: 0) {
                VStack(alignment: .leading, spacing: 6) {
                    Divider()
                    if let warning = snapshot.warning {
                        Label(warning, systemImage: "exclamationmark.triangle").padding(.horizontal)
                    }
                    Text("\(snapshot.rows.count) live \(snapshot.rows.count == 1 ? "session" : "sessions")")
                        .padding(.horizontal).padding(.bottom, 10)
                }
                .font(.callout).foregroundStyle(.secondary).background(.bar)
            }
        } detail: {
            if let row = snapshot.rows.first(where: { $0.id == selection }) {
                SessionDetail(row: row).id(row.id)
            } else if loading {
                ProgressView("Looking for sessions…")
            } else if snapshot.rows.isEmpty {
                ContentUnavailableView("No live sessions", systemImage: "terminal",
                    description: Text("Claude Code, Codex and OpenCode sessions on this Mac appear here automatically."))
            } else {
                ContentUnavailableView("Select a session", systemImage: "sidebar.left")
            }
        }
        .task {
            while !Task.isCancelled {
                let next = await Task.detached(priority: .utility) { Snapshot.read() }.value
                guard !Task.isCancelled else { return }
                if next.groups != snapshot.groups || next.warning != snapshot.warning {
                    snapshot = next
                    collapsed.formIntersection(next.groups.map(\.id))
                    if !next.rows.contains(where: { $0.id == selection }) { selection = next.rows.first?.id }
                }
                loading = false
                try? await Task.sleep(for: .seconds(3))
            }
        }
    }

    private func expanded(_ key: SessionGroup.Key) -> Binding<Bool> {
        Binding(get: { !collapsed.contains(key) }, set: { expanded in
            if expanded { collapsed.remove(key) } else { collapsed.insert(key) }
        })
    }
}

private extension SessionGroup.Key {
    var icon: String {
        switch self {
        case .channel: "number"
        case .project: "folder"
        case .ungrouped: "tray"
        }
    }
}

private extension SessionStatus {
    var color: Color {
        switch self {
        case .working: .green
        case .approval: .orange
        case .input: .blue
        case .idle: .secondary
        case .unknown: .gray
        }
    }

    var indicator: some View {
        Image(systemName: self == .unknown ? "circle" : "circle.fill")
            .font(.system(size: 9)).foregroundStyle(color).accessibilityHidden(true)
    }
}

private struct SessionRow: View {
    let row: LiveSession

    var body: some View {
        HStack(spacing: 9) {
            row.status.indicator
            VStack(alignment: .leading, spacing: 3) {
                Text(row.title ?? row.harness.rawValue).fontWeight(.medium).lineLimit(1)
                HStack(spacing: 4) {
                    if let title = row.title, !title.hasPrefix(row.harness.rawValue) { Text(row.harness.rawValue + " ·") }
                    Text(row.status.rawValue)
                    if row.title == nil, let pid = row.pid { Text("· \(String(pid))") }
                }
                .font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
        }
        .padding(.vertical, 4)
    }
}

private struct SessionDetail: View {
    let row: LiveSession
    @State private var showInfo = false

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(row.title ?? row.harness.rawValue).font(.title2.bold()).lineLimit(1)
                    HStack {
                        row.status.indicator
                        Text(row.status.rawValue)
                        if let date = row.started { Text("·"); Text(date, style: .timer).monospacedDigit() }
                        if let activity = row.activity { Text("·"); Text(activity).lineLimit(1) }
                    }
                    .foregroundStyle(.secondary)
                }
                Spacer()
                Button { showInfo.toggle() } label: { Image(systemName: "info.circle").font(.title3) }
                    .buttonStyle(.plain).help("Session details")
                    .popover(isPresented: $showInfo) {
                        VStack(spacing: 12) {
                            LabeledContent("Harness", value: row.harness.rawValue)
                            if let channel = row.channel { LabeledContent("Channel", value: channel) }
                            if let directory = row.directory {
                                LabeledContent("Directory", value: (directory as NSString).abbreviatingWithTildeInPath)
                            }
                            if let pid = row.pid { LabeledContent("Process ID", value: String(pid)) }
                            if let date = row.started { LabeledContent("Started", value: date.formatted()) }
                            if let date = row.updated { LabeledContent("Last update", value: date.formatted()) }
                        }.padding(20).frame(width: 360).textSelection(.enabled)
                    }
            }.padding(20)
            Divider()
            Conversation(source: row.feed)
        }
    }
}
