import SwiftUI

/// The app's frame, after the reference recording: a top bar (menu, logo or
/// channel, apps and profile), the current tab, and a bottom bar (chat,
/// tasks, make; sessions apart). The sidebar slides in from the left.
/// Each screen lives in its own file (docs/duet-ui.md lists them).
struct AppShell: View {
    let api: API
    let pairing: Pairing
    let onUnpair: () -> Void

    @State private var tab: DuetTab = .chat
    /// nil: Everything (the main channel).
    @State private var channel: Channel?
    @State private var showSidebar = false
    @State private var showSessions = false
    @State private var showAccess = false
    @State private var path: NavigationPath = {
        var p = NavigationPath()
        let env = ProcessInfo.processInfo.environment
        for item in (env["SB_OPEN"] ?? "").split(separator: ",") {
            let parts = item.split(separator: ":")
            p.append(Route(id: String(parts[0]), terminal: parts.dropFirst().first == "terminal"))
        }
        return p
    }()

    var body: some View {
        ZStack(alignment: .leading) {
            NavigationStack(path: $path) {
                VStack(spacing: 0) {
                    TopBar(tab: tab, channel: channel, pairing: pairing,
                           onMenu: { withAnimation(.snappy) { showSidebar = true } },
                           onLogo: { showAccess = true },
                           onUnpair: onUnpair)
                    Group {
                        switch tab {
                        case .chat: ChatScreen(api: api, channel: channel)
                        case .tasks: TasksTab(api: api)
                        case .make: MakeTab()
                        }
                    }
                    .frame(maxHeight: .infinity)
                    TabBar(tab: $tab, onSessions: { showSessions = true })
                }
                .background(Theme.background.ignoresSafeArea())
                .toolbar(.hidden, for: .navigationBar)
                .navigationDestination(for: Route.self) { r in
                    if r.terminal {
                        TerminalView(api: api, sessionID: r.id)
                    } else {
                        SessionPage(api: api, sessionID: r.id)
                    }
                }
            }
            .environment(\.openRoute) { path.append($0) }

            if showSidebar {
                SidebarView(api: api, selected: $channel) {
                    withAnimation(.snappy) { showSidebar = false }
                }
                .transition(.move(edge: .leading))
                .zIndex(1)
            }
        }
        .sheet(isPresented: $showSessions) {
            SessionsSheet(api: api) { s in
                showSessions = false
                path.append(Route(id: s.id, terminal: false))
            }
        }
        .sheet(isPresented: $showAccess) { AccessSheet() }
        .preferredColorScheme(.dark)
        .tint(Theme.accent)
    }
}
