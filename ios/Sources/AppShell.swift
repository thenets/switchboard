import SwiftUI

// OWNER: agent "nav" (docs/design/navigation.md). The app's frame: the
// tabs (the system TabView on iOS 26), the chrome over them (Chrome.swift),
// the sidebar under the app card, the voice conversation that outlives
// every screen, and how pages and covers are presented.

/// A Main call follows its own session even if the list of live sessions changes.
enum ChatVoice: Equatable {
    case idle
    case inMain(String)
    case inChannel
    case inAnotherChannel
    case returnToMain

    init(channelID: String?, target: CallTarget?) {
        switch target {
        case let .main(id): self = channelID == nil ? .inMain(id) : .returnToMain
        case let .channel(id): self = channelID == id ? .inChannel : .inAnotherChannel
        default: self = .idle
        }
    }

    var transcriptID: String? {
        if case let .inMain(id) = self { return id }
        return nil
    }
}

/// The app's frame, after the reference recording: a top bar over the
/// current tab, the tab bar at the bottom, and the sidebar underneath:
/// opening it slides the app card to x 334, scaled 0.955, dimmed and
/// rounded (navigation.md §3.3, §6.1). The voice conversation lives here,
/// so it keeps going whatever screen shows, and every screen but the main
/// chat shows the voice row (README "Voice row on every screen except the
/// main chat").
struct AppShell: View {
    let api: API
    let pairing: Pairing
    let onUnpair: () -> Void

    @State private var tab: DuetTab
    /// nil: Everything (the main channel).
    @State private var channel: Channel?
    @State private var callChannel: Channel?
    /// The channel came from a "#channel ›" tag: the top bar shows ‹.
    @State private var fromTag = false
    @State private var showSidebar: Bool
    /// The finger on the open sidebar's app card (≤ 0: toward closing).
    @State private var sidebarDrag: CGFloat = 0
    /// The finger pulling the closed sidebar open from the left edge (≥ 0).
    @State private var edgeDrag: CGFloat = 0
    /// The access page, and the top-bar button it zooms out of.
    @State private var access: AccessZoom?
    @State private var keyboardUp = false
    /// A session's page, zooming out of its floating card (or strip).
    @State private var page: PageID?
    /// A session's page with no source to zoom from: it slides up.
    @State private var slidePage: PageID?
    @State private var path: NavigationPath
    /// The hands-free conversation: here, so it outlives the chat.
    @State private var voice = VoiceMode()
    @Namespace private var zoom
    #if DEBUG
    /// SB_VOICE_ROW=1: the voice row without a conversation (screenshots, UI tests).
    @State private var demoVoice = ProcessInfo.processInfo.environment["SB_VOICE_ROW"] == "1"
    #endif

    init(api: API, pairing: Pairing, onUnpair: @escaping () -> Void) {
        self.api = api
        self.pairing = pairing
        self.onUnpair = onUnpair
        let env = ProcessInfo.processInfo.environment
        // SB_OPEN=<id>[,<id>:terminal]: a session's page, then its terminal.
        var p = NavigationPath()
        var first: PageID?
        for item in (env["SB_OPEN"] ?? "").split(separator: ",") {
            let parts = item.split(separator: ":")
            let r = Route(id: String(parts[0]), terminal: parts.dropFirst().first == "terminal")
            if !r.terminal && first == nil && p.isEmpty { first = PageID(id: r.id) } else { p.append(r) }
        }
        _path = State(initialValue: p)
        _slidePage = State(initialValue: first)
        // SB_TAB=tasks|sessions: start on that tab (any other name: Chat);
        // SB_SIDEBAR=1: with the sidebar open (screenshots).
        _tab = State(initialValue: DuetTab(saved: env["SB_TAB"]))
        _showSidebar = State(initialValue: env["SB_SIDEBAR"] == "1")
        // SB_ACCESS=1: with the access page open.
        _access = State(initialValue: env["SB_ACCESS"] == "1" ? AccessZoom(source: ChromeZoom.logo) : nil)
    }

    // MARK: voice

    private var voiceActive: Bool {
        #if DEBUG
        if demoVoice { return true }
        #endif
        return voice.active
    }

    private var chatVoice: ChatVoice {
        #if DEBUG
        if demoVoice, channel != nil { return .returnToMain }
        #endif
        return ChatVoice(channelID: channel?.id, target: voice.target)
    }

    private var onMainChat: Bool {
        tab == .chat && path.isEmpty && chatVoice != .returnToMain && chatVoice != .inAnotherChannel
    }

    private func voiceRow<V: View>(_ v: V, shown: Bool) -> some View {
        v.voiceRow(voice, shown: shown, onOpen: openVoiceChat, onEnd: endVoice)
    }

    private func openVoiceChat() {
        if case let .channel(id) = voice.target {
            if let callChannel, callChannel.id == id {
                showChannelChat(callChannel)
            } else {
                Task { await show(channel: id) }
            }
        } else {
            backToMainChat()
        }
    }

    private func endVoice() {
        #if DEBUG
        if demoVoice { withAnimation(Motion.panel.animation) { demoVoice = false }; return }
        #endif
        withAnimation(Motion.panel.animation) { _ = voice.stop() }
    }

    /// The pill in the voice row: back to the main chat, where the orb is.
    private func backToMainChat() {
        page = nil
        slidePage = nil
        access = nil
        path = NavigationPath()
        withAnimation(Motion.panel.animation) {
            showSidebar = false
            tab = .chat
            channel = nil
            fromTag = false
        }
    }

    // MARK: body

    var body: some View {
        GeometryReader { geo in
            sidebarLayout(geo)
        }
        .background(Theme.bg.ignoresSafeArea())
        .environment(voice)
        // Only a new call changes selection. Browsing during a call stays put.
        .onChange(of: voice.target) {
            if case let .channel(id) = voice.target, channel?.id == id {
                callChannel = channel
            } else {
                callChannel = nil
            }
            if chatVoice == .returnToMain { backToMainChat() }
        }
        .task {
            // Select the test channel once, through the same state as the sidebar.
            guard channel == nil, let name = ProcessInfo.processInfo.environment["SB_CHANNEL"],
                  !name.isEmpty else { return }
            if name == "demo" { channel = ChatDemo.channel; return }
            if name == "demo-idle" { channel = SidebarView.sampleChannels.first; return }
            let all = (try? await api.channels()) ?? []
            channel = all.first { name == "*" ? !$0.isArchived : ($0.name == name || $0.id == name) }
        }
        .fullScreenCover(item: $access) { a in
            voiceRow(AccessSheet(api: api, pairing: pairing), shown: voiceActive)
                .environment(voice)
                .navigationTransition(.zoom(sourceID: a.source, in: zoom))
        }
        // The session page: zooming out of its card, or sliding up (`motion.slideUp`).
        .fullScreenCover(item: $page) { p in
            zoomCover(p)
        }
        .sessionPageSlideUp(item: $slidePage) { p in
            sessionPage(p)
        }
        .onReceive(NotificationCenter.default.publisher(for: .channelSessionChanged)) { notification in
            guard let updated = notification.object as? Channel, updated.id == channel?.id else { return }
            channel = updated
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

    // MARK: sidebar (navigation.md §3.3, §6.1–6.2)

    /// How open the sidebar is, 0…1, following the finger while dragged.
    private var sidebarProgress: CGFloat {
        guard showSidebar else { return max(0, min(1, edgeDrag / Self.cardLeft)) }
        return max(0, min(1, 1 + sidebarDrag / Self.cardLeft))
    }

    /// How far in from the screen's left edge a drag must start to open the
    /// sidebar (navigation.md §6.1).
    static let edgeWidth: CGFloat = 24

    /// Swiping from the left edge toward the centre opens the sidebar,
    /// following the finger, on the main screen: not over a pushed page,
    /// where the same swipe goes back.
    private var edgeOpen: some Gesture {
        DragGesture(minimumDistance: 10, coordinateSpace: .global)
            .onChanged { v in
                guard !showSidebar, path.isEmpty, v.startLocation.x <= Self.edgeWidth else { return }
                edgeDrag = max(0, v.translation.width)
            }
            .onEnded { v in
                guard !showSidebar, edgeDrag > 0 else { edgeDrag = 0; return }
                if v.translation.width > 80 || v.predictedEndTranslation.width > 160 {
                    withAnimation(Motion.panel.animation) {
                        showSidebar = true
                        sidebarDrag = 0
                        edgeDrag = 0
                    }
                } else {
                    withAnimation(Motion.panel.animation) { edgeDrag = 0 }
                }
            }
    }

    /// The open app card's left edge, its scale, and the panel's parallax.
    static let cardLeft: CGFloat = 334
    static let cardScale: CGFloat = 0.955
    static let panelParallax: CGFloat = 75

    private func sidebarLayout(_ geo: GeometryProxy) -> some View {
        let p = sidebarProgress
        let inset = geo.safeAreaInsets
        let screen = CGSize(width: geo.size.width + inset.leading + inset.trailing,
                            height: geo.size.height + inset.top + inset.bottom)
        let scale = 1 - (1 - Self.cardScale) * p
        // Scaled about the screen's centre, not the safe area's.
        let anchor = UnitPoint(x: 0.5, y: (screen.height / 2 - inset.top) / max(1, geo.size.height))
        let shift = (Self.cardLeft - screen.width * (1 - Self.cardScale) / 2) * p
        return ZStack(alignment: .topLeading) {
            SidebarView(api: api, selected: Binding(get: { channel }, set: { c in
                channel = c
                fromTag = false
            }), open: showSidebar, close: closeSidebar)
            .offset(x: -Self.panelParallax * (1 - p))
            .opacity(p > 0 ? 1 : 0)
            .allowsHitTesting(showSidebar)

            card
                .overlay {
                    if p > 0 {
                        Theme.dimSidebar
                            .opacity(p)
                            .ignoresSafeArea()
                            .contentShape(Rectangle())
                            .onTapGesture(perform: closeSidebar)
                            .gesture(DragGesture(minimumDistance: 12)
                                .onChanged { v in sidebarDrag = min(0, v.translation.width) }
                                .onEnded { v in
                                    if v.translation.width < -80 || v.predictedEndTranslation.width < -160 {
                                        closeSidebar()
                                    } else {
                                        withAnimation(Motion.panel.animation) { sidebarDrag = 0 }
                                    }
                                })
                            .accessibilityLabel("Close sidebar")
                            .accessibilityAddTraits(.isButton)
                            .accessibilityIdentifier("sidebarDim")
                    }
                }
                .mask {
                    RoundedRectangle(cornerRadius: Theme.radiusDisplay * p, style: .continuous)
                        .ignoresSafeArea()
                }
                .scaleEffect(scale, anchor: anchor)
                .offset(x: shift)
                .simultaneousGesture(edgeOpen)
        }
    }

    private func openSidebar() {
        sidebarDrag = 0
        withAnimation(Motion.panel.animation) { showSidebar = true; edgeDrag = 0 }
    }

    private func closeSidebar() {
        withAnimation(Motion.panel.animation) {
            showSidebar = false
            sidebarDrag = 0
        }
    }

    // MARK: the app card

    private var card: some View {
        NavigationStack(path: $path) {
            root
                .toolbar(.hidden, for: .navigationBar)
                .navigationDestination(for: Route.self) { r in
                    // Pushed pages show the voice row above their own top bar.
                    if r.terminal {
                        voiceRow(TerminalView(api: api, sessionID: r.id), shown: voiceActive)
                    } else {
                        voiceRow(SessionPage(api: api, sessionID: r.id, request: r.request), shown: voiceActive)
                    }
                }
        }
        .background(Theme.bg.ignoresSafeArea())
        .environment(\.openRoute) { open($0) }
        .environment(\.openChannel) { id in Task { await show(channel: id) } }
        .environment(\.openPageZoomed) { id in page = PageID(id: id, zoom: true) }
        .environment(\.openPageSliding) { id in slidePage = PageID(id: id) }
        .environment(\.zoomNamespace, zoom)
        // The floating card is the session page's zoom source, and tucks
        // into its strip while another screen is over the chat.
        .environment(\.floatZoom, zoom)
        .environment(\.floatAutoTuck, access != nil || page != nil || slidePage != nil)
        .environment(\.voiceInComposer, false)
    }

    /// The voice row shows above this screen's top bar.
    private var rowShown: Bool { voiceActive && !onMainChat }

    /// What the chrome takes from the top of each tab: the top bar, and the
    /// voice row while it shows (`voiceRowShift`).
    private var chromeHeight: CGFloat { TopBar.height + (rowShown ? Theme.voiceRowShift : 0) }

    /// The tabs, with the chrome over them: content scrolls under the top
    /// bar and is hidden by `scrimTop` (§3.4), never blurred. The system
    /// TabView doesn't pass a safe-area inset to its tabs, so each tab's
    /// page gets the chrome's height as safe-area padding (`tabPage`).
    private var root: some View {
        tabs
            .overlay {
                // From the screen's very top (y 0), under the bar and the row.
                VStack(spacing: 0) {
                    ScrimTop(shift: rowShown ? Theme.voiceRowShift : 0)
                    Spacer(minLength: 0)
                }
                .ignoresSafeArea()
                .allowsHitTesting(false)
                .animation(Motion.panel.animation, value: rowShown)
            }
            .overlay(alignment: .top) {
                VStack(spacing: 0) {
                    if rowShown {
                        VoiceRowSlot(voice: voice, onOpen: openVoiceChat, onEnd: endVoice,
                                     label: tab == .chat ? "Return to conversation" : "Voice mode is active")
                    }
                    topBar
                }
                .animation(Motion.panel.animation, value: rowShown)
            }
    }

    private var topBar: some View {
                TopBar(api: api, tab: tab, channel: channel, fromTag: fromTag, pairing: pairing, zoom: zoom,
                       onMenu: openSidebar,
                       onBack: {
                           withAnimation(Motion.panel.animation) {
                               channel = nil
                               fromTag = false
                           }
                       },
                       onAccess: { access = AccessZoom(source: $0) },
                       onUnpair: onUnpair)
    }

    @ViewBuilder private var tabs: some View {
        if #available(iOS 26, *) {
            systemTabs
        } else {
            handTabs
        }
    }

    /// iOS 26: the system TabView, its Liquid Glass bar, the Sessions
    /// circle as the search-role tab (a page like the others, TN-499), and
    /// the bar minimising on scroll down on Tasks and Sessions
    /// (navigation.md §6.3, §6.6; the chat never minimises: §8, decided).
    @available(iOS 26, *)
    private var systemTabs: some View {
        TabView(selection: Binding(get: { ShellTab(tab) }, set: select)) {
            Tab(value: ShellTab.chat) {
                tabPage(.chat) { chatScreen }
            } label: {
                Label("Chat", systemImage: tab == .chat ? "message.fill" : "message")
                    .environment(\.symbolVariants, .none)
            }
            Tab(value: ShellTab.tasks) {
                tabPage(.tasks) { TasksTab(api: api) }
            } label: {
                Label { Text("Tasks") } icon: {
                    Image(uiImage: tab == .tasks ? TabGlyphs.tasksOn : TabGlyphs.tasksOff)
                }
            }
            Tab("Sessions", systemImage: "laptopcomputer", value: ShellTab.sessions, role: .search) {
                tabPage(.sessions) { sessionsTab }
            }
        }
        .tabBarMinimizeBehavior(tab == .chat ? .never : .onScrollDown)
        .tint(Theme.iconPrimary)
    }

    private func select(_ t: ShellTab) {
        tab = t.page
    }

    /// Before iOS 26: the pages slide as one strip (`motion.panel`) above
    /// the hand-drawn tab bar.
    private var handTabs: some View {
        VStack(spacing: 0) {
            ZStack {
                switch tab {
                case .chat: tabPage(.chat) { chatScreen }
                case .tasks: tabPage(.tasks) { TasksTab(api: api) }
                case .sessions: tabPage(.sessions) { sessionsTab }
                }
            }
            .frame(maxHeight: .infinity)
            .clipped()
            if !keyboardUp {
                TabBar(tab: Binding(get: { tab }, set: { t in withAnimation(Motion.panel.animation) { tab = t } }))
            }
        }
    }

    /// One tab's page: its own background (black under the bars on Chat
    /// only, §3.4), sliding in from the side of the tab it came from.
    private func tabPage<V: View>(_ t: DuetTab, @ViewBuilder _ content: () -> V) -> some View {
        content()
            .modifier(NoTopEdgeEffect())
            .safeAreaPadding(.top, chromeHeight)
            .animation(Motion.panel.animation, value: chromeHeight)
            .background {
                ZStack(alignment: .bottom) {
                    Theme.bg.ignoresSafeArea()
                    // Chat only: black behind the composer and the tab bar (§3.4).
                    if t == .chat {
                        Theme.bgBottom.frame(height: 1).ignoresSafeArea(edges: .bottom)
                    }
                }
            }
            .modifier(PageIn(page: t, current: tab))
    }

    /// Sessions: a page like Tasks under the same top bar and over the
    /// same tab bar; a row opens its session's page sliding up.
    private var sessionsTab: some View {
        SessionsTab(api: api) { s in
            if let incident = s.inputIncident {
                open(incident.route)
            } else {
                slidePage = PageID(id: s.id)
            }
        }
    }

    private var chatScreen: some View {
        ChatScreen(api: api, channel: channel, callSessionID: chatVoice.transcriptID)
            // A late channel refresh must never replace Everything's transcript.
            .id(channel?.id)
            .environment(\.voiceInComposer, chatVoice != .returnToMain && chatVoice != .inAnotherChannel)
    }

    /// A channel's chat (from a "#channel ›" tag): back to the chat tab,
    /// everything pushed closed, ‹ in the top bar.
    private func show(channel id: String) async {
        guard let c = try? await api.channels().first(where: { $0.id == id }) else { return }
        showChannelChat(c)
    }

    private func showChannelChat(_ c: Channel) {
        page = nil
        slidePage = nil
        path = NavigationPath()
        withAnimation(Motion.panel.animation) {
            tab = .chat
            channel = c
            fromTag = true
        }
    }

    /// A session's page opens full screen; its terminal is pushed.
    private func open(_ r: Route) {
        if r.terminal {
            page = nil
            slidePage = nil
            path.append(r)
        } else {
            // From the chat, the floating card is the source (`floatZoom`,
            // the session's id): the page zooms out of it. Elsewhere, and
            // from message Details (`openPageSliding`), it slides up.
            if tab == .chat && path.isEmpty && access == nil {
                page = PageID(id: r.id, zoom: true, request: r.request)
            } else {
                slidePage = PageID(id: r.id, request: r.request)
            }
        }
    }

    // MARK: full-screen pages

    /// The session page's content, with the voice row above its own top bar.
    private func sessionPage(_ p: PageID) -> some View {
        voiceRow(SessionPage(api: api, sessionID: p.id, request: p.request), shown: voiceActive)
            .environment(\.openRoute) { open($0) }
            .environment(voice)
            .environment(\.voiceInComposer, false)
    }

    /// The session page zooming out of its floating card or strip
    /// (`motion.zoom`); the system's interactive swipe-down flies it back.
    private func zoomCover(_ p: PageID) -> some View {
        sessionPage(p)
            .overlay(alignment: .top) { pageGrabber }
            .presentationBackground(Theme.bg)
            .navigationTransition(.zoom(sourceID: ShellZoom.page(p.id), in: zoom))
    }

    /// `sizeGrabberPage` at y 66, just below the island (§3.5).
    private var pageGrabber: some View {
        Capsule().fill(Theme.textTertiary)
            .frame(width: Theme.sizeGrabberPage.width, height: Theme.sizeGrabberPage.height)
            .padding(.top, Theme.grabberPageY)
            .frame(maxWidth: .infinity, alignment: .top)
            .ignoresSafeArea(edges: .top)
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }
}

/// The incoming tab slides in from the side of the tab it replaces
/// (`motion.panel`, navigation.md §6.3): the system TabView swaps tabs in
/// place, so the slide is drawn here.
private struct PageIn: ViewModifier {
    let page: DuetTab
    let current: DuetTab
    @State private var dx: CGFloat = 0
    @State private var width: CGFloat = 402
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func body(content: Content) -> some View {
        content
            .offset(x: dx)
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
            .onChange(of: current) { old, new in
                guard new == page, old != new, !reduceMotion else { return }
                dx = (Self.order(new) > Self.order(old) ? 1 : -1) * width * 0.5
                withAnimation(Motion.panel.animation) { dx = 0 }
            }
    }

    private static func order(_ t: DuetTab) -> Int {
        switch t {
        case .chat: 0
        case .tasks: 1
        case .sessions: 2
        }
    }
}

/// `scrimTop` hides what scrolls under the top bar: the system's scroll
/// edge effect (a blur and dim under bars, iOS 26) would add a second edge.
private struct NoTopEdgeEffect: ViewModifier {
    func body(content: Content) -> some View {
        if #available(iOS 26, *) {
            content.scrollEdgeEffectHidden(true, for: .top)
        } else {
            content
        }
    }
}

extension View {
    /// When enabled, scroll content runs up under the top bar
    /// (hidden there by `scrimTop`) but is cut at the view's bottom edge, so
    /// no row shows under the composer or the tab bar (TN-498:
    /// `.scrollClipDisabled()` alone let rows below the visible area draw
    /// there). The mask reaches far above and to the sides, not below.
    func scrollsUnderTopBarOnly(_ enabled: Bool = true) -> some View {
        scrollClipDisabled(enabled)
            .mask {
                Rectangle()
                    .padding(.top, enabled ? -4000 : 0)
                    .padding(.horizontal, -400)
            }
    }
}

/// The system TabView's tabs: Chat, Tasks and the Sessions circle (a page too).
private enum ShellTab: Hashable {
    case chat, tasks, sessions

    init(_ t: DuetTab) {
        switch t {
        case .chat: self = .chat
        case .tasks: self = .tasks
        case .sessions: self = .sessions
        }
    }

    var page: DuetTab {
        switch self {
        case .chat: .chat
        case .tasks: .tasks
        case .sessions: .sessions
        }
    }
}

/// The access page, zooming out of the top-bar button that opened it.
private struct AccessZoom: Identifiable {
    let source: String
    var id: String { source }
}

/// Zoom-transition sources other files mark with `.matchedTransitionSource`.
enum ShellZoom {
    /// The floating card or strip a session's page zooms out of.
    static func page(_ id: String) -> String { id }
}

extension EnvironmentValues {
    /// Shows a channel's chat (by id), from wherever it is.
    @Entry var openChannel: @MainActor (String) -> Void = { _ in }
    /// Opens a session's page zooming out of its source: mark the source
    /// with `.matchedTransitionSource(id: ShellZoom.page(id), in: zoomNamespace)`.
    @Entry var openPageZoomed: @MainActor (String) -> Void = { _ in }
    /// Opens a session's page sliding up (`motion.slideUp`): nothing on
    /// screen to zoom from (message Details' "Open session").
    @Entry var openPageSliding: @MainActor (String) -> Void = { _ in }
    /// The namespace the shell's zoom transitions use.
    @Entry var zoomNamespace: Namespace.ID? = nil
    /// The composer shows the voice conversation itself (the orb and the
    /// in-composer bar): true only in the main chat; elsewhere the shell's
    /// voice row shows it.
    @Entry var voiceInComposer: Bool = true
}

/// A session page to show full screen. `zoom`: it grows out of its
/// floating card (`ShellZoom.page`); otherwise it slides up.
struct PageID: Identifiable, Hashable {
    let id: String
    var zoom = false
    var request: String? = nil
}
