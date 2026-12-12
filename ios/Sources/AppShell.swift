import SwiftUI

/// The app's frame, after the reference recording: a top bar (menu, logo or
/// channel, apps and profile), the current tab, and a bottom bar (chat,
/// tasks, make; sessions apart). The sidebar lies underneath: opening it
/// slides the whole app to the right, dimmed, with a rounded edge.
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
    @State private var keyboardUp = false
    /// A session's page, full screen over everything (as in the recording).
    @State private var page: PageID?
    @State private var path: NavigationPath
    @State private var dragDown: CGFloat = 0

    init(api: API, pairing: Pairing, onUnpair: @escaping () -> Void) {
        self.api = api
        self.pairing = pairing
        self.onUnpair = onUnpair
        // SB_OPEN=<id>[,<id>:terminal]: a session's page, then its terminal.
        var p = NavigationPath()
        var first: PageID?
        for item in (ProcessInfo.processInfo.environment["SB_OPEN"] ?? "").split(separator: ",") {
            let parts = item.split(separator: ":")
            let r = Route(id: String(parts[0]), terminal: parts.dropFirst().first == "terminal")
            if !r.terminal && first == nil && p.isEmpty { first = PageID(id: r.id) } else { p.append(r) }
        }
        _path = State(initialValue: p)
        _page = State(initialValue: first)
    }

    var body: some View {
        GeometryReader { geo in
            let push = geo.size.width * 0.7
            ZStack(alignment: .leading) {
                if showSidebar {
                    SidebarView(api: api, selected: $channel) { closeSidebar() }
                }
                app
                    .clipShape(RoundedRectangle(cornerRadius: showSidebar ? 32 : 0, style: .continuous))
                    .overlay {
                        if showSidebar {
                            Color.black.opacity(0.35)
                                .clipShape(RoundedRectangle(cornerRadius: 32, style: .continuous))
                                .contentShape(Rectangle())
                                .onTapGesture { closeSidebar() }
                                .gesture(DragGesture(minimumDistance: 12).onEnded { v in
                                    if v.translation.width < -60 { closeSidebar() }
                                })
                                .accessibilityHidden(true)
                        }
                    }
                    .offset(x: showSidebar ? push : 0)
                    .ignoresSafeArea(.container, edges: showSidebar ? .all : [])
            }
        }
        .background(Color.black.ignoresSafeArea())
        .fullScreenCover(isPresented: $showSessions) {
            SessionsSheet(api: api) { s in
                showSessions = false
                page = PageID(id: s.id)
            }
        }
        .fullScreenCover(isPresented: $showAccess) { AccessSheet() }
        .fullScreenCover(item: $page) { p in
            cover(p)
        }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in
            keyboardUp = true
        }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in
            keyboardUp = false
        }
        .preferredColorScheme(.dark)
        .tint(Theme.accent)
    }

    private var app: some View {
        NavigationStack(path: $path) {
            VStack(spacing: 0) {
                TopBar(tab: tab, channel: channel, pairing: pairing,
                       onMenu: { withAnimation(.smooth(duration: 0.35)) { showSidebar = true } },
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
                // The keyboard sits right under the input, as in the recording.
                if !keyboardUp {
                    TabBar(tab: $tab, onSessions: { showSessions = true })
                }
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
        .environment(\.openRoute) { open($0) }
        .environment(\.openChannel) { id in Task { await show(channel: id) } }
    }

    /// A channel's chat: back to the chat tab, everything pushed closed.
    private func show(channel id: String) async {
        guard let c = try? await api.channels().first(where: { $0.id == id }) else { return }
        page = nil
        path = NavigationPath()
        withAnimation(.spring(duration: 0.35, bounce: 0.15)) {
            tab = .chat
            channel = c
        }
    }

    /// A session's page opens full screen; its terminal is pushed.
    private func open(_ r: Route) {
        if r.terminal {
            page = nil
            path.append(r)
        } else {
            page = PageID(id: r.id)
        }
    }

    private func closeSidebar() {
        withAnimation(.smooth(duration: 0.3)) { showSidebar = false }
    }

    /// The page full screen, with a grabber: pull it down to close.
    private func cover(_ p: PageID) -> some View {
        SessionPage(api: api, sessionID: p.id)
            .environment(\.openRoute) { open($0) }
            .overlay(alignment: .top) {
                Capsule().fill(Color.white.opacity(0.35)).frame(width: 36, height: 5)
                    .padding(.top, 6)
                    .frame(maxWidth: .infinity, minHeight: 24, alignment: .top)
                    .contentShape(Rectangle())
                    .ignoresSafeArea(edges: .top)
                    .accessibilityHidden(true)
            }
            .offset(y: dragDown)
            .simultaneousGesture(
                DragGesture(minimumDistance: 20)
                    .onChanged { v in
                        if v.startLocation.y < 120 { dragDown = max(0, v.translation.height) }
                    }
                    .onEnded { v in
                        if dragDown > 120 || (v.startLocation.y < 120 && v.predictedEndTranslation.height > 300) {
                            page = nil
                        }
                        withAnimation(.snappy) { dragDown = 0 }
                    }
            )
            .presentationBackground(Theme.background)
    }
}

extension EnvironmentValues {
    /// Shows a channel's chat (by id), from wherever it is.
    @Entry var openChannel: @MainActor (String) -> Void = { _ in }
}

/// A session page to show full screen.
struct PageID: Identifiable, Hashable {
    let id: String
}
