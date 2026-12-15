import SwiftUI

// OWNER: agent "sessions". The Sessions cover, a session's page and its
// More sheet: docs/design/sessions.md §1–3, session-native.md (the native
// transcript, NativeSessionView.swift) and video2-motion.md. Built from the
// tokens in Theme.swift; values that belong to one component stay here,
// marked as one-offs.

/// The `</>` tile and the session page's status dot: this area's own colours (sessions.md, area-only values).
private enum SessionsLook {
    static let tile = Color(hex: 0x1B2433)
    static let tileGlyph = Color(hex: 0x5B8ED4)
}

/// SB_SAMPLE_SESSIONS=1: rows from the recording fill the sheet when the
/// server has few sessions (for screenshots).
private let sampleSessions = ProcessInfo.processInfo.environment["SB_SAMPLE_SESSIONS"] == "1"

// MARK: - Glass buttons

/// A glass circle (× ⟳ on the cover at `sizeSheetButton`, ‹ … on the page
/// at `sizeTopBarButton`), glyph `iconPrimary`; it grows when pressed
/// (`motion.press`, the interactive glass).
private struct GlassCircle: View {
    let systemName: String
    var size: CGFloat = Theme.sizeSheetButton
    var weight: Font.Weight = .regular
    var glyph: CGFloat = 17

    var body: some View {
        Image(systemName: systemName)
            .font(.system(size: glyph, weight: weight))
            .foregroundStyle(Theme.iconPrimary)
            .frame(width: size, height: size)
            .sessionGlass(Circle())
            .contentShape(Circle())
    }
}

/// By hand where the native glass doesn't: grow to `motion.press.scale`.
private struct GlassPress: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? Motion.press.scale : 1)
            .brightness(configuration.isPressed ? Motion.press.overlay : 0)
            .animation(configuration.isPressed ? Motion.press.down : Motion.press.up.animation, value: configuration.isPressed)
    }
}

private struct RowPress: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.background(configuration.isPressed ? Theme.rowPressed : .clear)
    }
}

// MARK: - The Sessions tab

/// The Sessions tab (TN-499): a page under the top bar, over the tab bar,
/// like Tasks. "+ New session", then Needs you (each row names the ask),
/// Open, and Finished, folded, by day. Each row carries its channel.
struct SessionsTab: View {
    let api: API
    let open: (AgentSession) -> Void

    @State private var sessions: [AgentSession] = []
    @State private var channels: [Channel] = []
    @State private var loaded = false
    @State private var error: String?
    @State private var showNew = false
    @State private var showFinished = false
    /// The session the New session sheet started: opened once the sheet is down.
    @State private var startedSession: AgentSession?

    var body: some View {
        let board = SessionBoard.build(sessions + (sampleSessions ? SampleSessions.all() : []), now: Date())
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                newSession
                    .padding(.top, Theme.space12)
                if !loaded && !sampleSessions {
                    ProgressView()
                        .tint(Theme.textSecondary)
                        .frame(maxWidth: .infinity)
                        .padding(.top, 45)
                        .accessibilityIdentifier("sessionsLoading")
                }
                if let error {
                    Text(error)
                        .typeStyle(Typography.callout)
                        .foregroundStyle(Theme.textSecondary)
                        .padding(.horizontal, 21).padding(.top, Theme.space20)
                }
                if loaded || sampleSessions {
                    group("Needs you", id: "needsYou", board.needsYou, empty: "Nothing is waiting on you.", strong: true)
                    group("Open", id: "open", board.open, empty: "No other open sessions.")
                    finished(board)
                }
            }
            .padding(.horizontal, Theme.marginScreen)
            .padding(.bottom, Theme.space20)
        }
        .scrollIndicators(.hidden)
        .scrollsUnderTopBarOnly()
        .refreshable { await load() }
        .task { await poll(every: 3) { await load() } }
        .sheet(isPresented: $showNew, onDismiss: openStarted) {
            NewSessionSheet(api: api, live: sessions.filter { $0.agent != "main" && $0.isLive }.compactMap(\.name),
                            sample: sampleSessions) { s in
                startedSession = s
            }
        }
    }

    private func openStarted() {
        guard let s = startedSession else { return }
        startedSession = nil
        Task { await load() }
        open(s)
    }

    /// "+ New session": a 52 pt `cardSystem` capsule; "+" light `iconSecondary`
    /// centred 33 pt in, the label `bodyLarge` at 57.3 (sessions.md §1).
    private var newSession: some View {
        Button { showNew = true } label: {
            HStack(spacing: 0) {
                Image(systemName: "plus")
                    .font(.system(size: 17, weight: .light))
                    .foregroundStyle(Theme.iconSecondary)
                    .frame(width: 66)
                Text("New session")
                    .typeStyle(Typography.bodyLarge)
                    .foregroundStyle(Theme.textPrimary)
                    .padding(.leading, -8.7)
                Spacer()
            }
            .frame(height: Theme.sizeComposer)
            .background(Theme.cardSystem, in: Capsule())
            .contentShape(Capsule())
        }
        .buttonStyle(RowDim())
        .accessibilityIdentifier("newSession")
    }

    private func header(_ title: String) -> some View {
        Text(title)
            .typeStyle(Typography.bodyLarge)
            .foregroundStyle(Theme.textSystemSecondary)
            .padding(.leading, 21)
            .padding(.top, 27)
            .padding(.bottom, 9)
            .accessibilityAddTraits(.isHeader)
    }

    /// A group's title, then its rows in one card; a quiet line when empty.
    @ViewBuilder
    private func group(_ title: String, id: String, _ rows: [AgentSession], empty: String, strong: Bool = false) -> some View {
        header(title).accessibilityIdentifier("sessions-\(id)")
        if rows.isEmpty {
            Text(empty)
                .typeStyle(Typography.footnote)
                .foregroundStyle(Theme.textTertiary)
                .padding(.leading, 21)
        } else {
            card(rows, strong: strong)
        }
    }

    private func card(_ rows: [AgentSession], strong: Bool = false) -> some View {
        VStack(spacing: 0) {
            ForEach(Array(rows.enumerated()), id: \.element.id) { i, s in
                SessionSheetRow(session: s, channel: badge(s), strong: strong, last: i == rows.count - 1) { open(s) }
            }
        }
        .background(Theme.cardSystem, in: RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
        .clipShape(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
    }

    /// Finished (N) ›, folded by default; opened, a card per day.
    @ViewBuilder
    private func finished(_ board: SessionBoard) -> some View {
        if !board.finished.isEmpty {
            Button {
                withAnimation(Motion.list.animation) { showFinished.toggle() }
            } label: {
                HStack(spacing: 7) {
                    Text("Finished (\(board.finishedCount))")
                    Image(systemName: showFinished ? "chevron.down" : "chevron.right")
                        .font(.system(size: 12, weight: .semibold))
                    Spacer()
                }
                .typeStyle(Typography.bodyLarge)
                .foregroundStyle(Theme.textSystemSecondary)
                .padding(.leading, 21)
                .padding(.top, 27)
                .padding(.bottom, 9)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("sessions-finished")
            .accessibilityValue(showFinished ? "open" : "folded")
            if showFinished {
                ForEach(board.finished) { day in
                    Text(day.title)
                        .typeStyle(Typography.footnoteEmphasis)
                        .foregroundStyle(Theme.textTertiary)
                        .padding(.leading, 21)
                        .padding(.top, Theme.space12)
                        .padding(.bottom, 6)
                        .accessibilityIdentifier("sessions-day-\(day.title)")
                    card(day.sessions)
                }
            }
        }
    }

    private func badge(_ s: AgentSession) -> ChannelBadge.Look {
        .of(channel: s.channel, in: allChannels)
    }

    private var allChannels: [Channel] {
        sampleSessions ? channels + SidebarView.sampleChannels : channels
    }

    private func load() async {
        do {
            async let s = api.sessions()
            async let c = api.channels()
            sessions = try await s
            channels = (try? await c) ?? channels
            error = nil
        } catch {
            if !sampleSessions && !MachineSamples.enabled { self.error = "Can't reach the server: \(error.localizedDescription)" }
        }
        if MachineSamples.enabled {  // sessions on the sample machines (SB_SAMPLE_MACHINES)
            sessions.removeAll { $0.id.hasPrefix("sample-m") }
            sessions += MachineSamples.sessions()
        }
        loaded = true
    }
}

/// The channel's name in a small capsule tinted with its colour, with its
/// icon when it has one: which channel started the session, or Everything.
struct ChannelBadge: View {
    struct Look: Equatable {
        let name: String
        let icon: String?
        let color: Color
    }
    let look: Look

    var body: some View {
        HStack(spacing: 4) {
            if let icon = look.icon {
                SidebarGlyph(icon: icon, color: look.color, size: 10)
                    .frame(width: 11, height: 11)
            }
            Text(look.name)
                .typeStyle(Typography.caption)
                .foregroundStyle(look.color)
                .lineLimit(1)
        }
        .padding(.horizontal, 7)
        .frame(height: 20)
        .background(look.color.opacity(Theme.channelTintDuotone - 0.07), in: Capsule())
        .fixedSize()
        .accessibilityElement(children: .combine)
        .accessibilityLabel("Channel \(look.name)")
    }
}

extension ChannelBadge.Look {
    /// A channel's badge (by id): its shown name, icon and colour; nil or
    /// empty is the main session's, Everything (the Sessions and Tasks tabs).
    static func of(channel id: String?, in channels: [Channel]) -> Self {
        let name = SessionBoard.channelName(id, channels: channels)
        if let id, let c = channels.first(where: { $0.id == id }) {
            let look = SidebarStore.look(c)
            return .init(name: name, icon: look.icon, color: Color(sidebarHex: look.color))
        }
        return .init(name: name, icon: nil, color: Theme.accent)
    }
}

/// The `</>` tile, 36 × 36 `radiusTile`; the unread dot (`accentDot`, 7.5)
/// sits on its top-right corner, 1 pt in, ringed in the card colour.
private struct CodeTile: View {
    var unread = false
    var body: some View {
        Image(systemName: "chevron.left.forwardslash.chevron.right")
            .font(.system(size: 15, weight: .regular))
            .foregroundStyle(SessionsLook.tileGlyph)
            .frame(width: 36, height: 36)
            .background(SessionsLook.tile, in: RoundedRectangle(cornerRadius: Theme.radiusTile, style: .continuous))
            .overlay(alignment: .topTrailing) {
                if unread {
                    Circle().fill(Theme.accentDot)
                        .frame(width: 7.5, height: 7.5)
                        .padding(1.75)
                        .background(Theme.cardSystem, in: Circle())
                        .offset(x: 4.5, y: -4.5)
                }
            }
    }
}

/// A row: the tile top-aligned 15 pt down, the title `bodyLarge` (or
/// `headline` when it needs him), then its channel's badge and the line
/// under it (the ask, Working, Last active...), the chevron 27 pt from the
/// card's edge (sessions.md §1, TN-499).
private struct SessionSheetRow: View {
    let session: AgentSession
    let channel: ChannelBadge.Look
    var strong = false
    let last: Bool
    let tap: () -> Void

    var body: some View {
        Button(action: tap) {
            HStack(alignment: .top, spacing: 10.7) {
                CodeTile(unread: strong)
                    .padding(.top, 15)
                VStack(alignment: .leading, spacing: 4) {
                    Text(session.label)
                        .typeStyle(strong ? Typography.headline : Typography.bodyLarge)
                        .lineSpacing(Typography.bodyLarge.lineSpacing)
                        .foregroundStyle(Theme.textPrimary)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    if let ask = session.ask {
                        // Needs you: the ask in full beside the badge, where it runs under it.
                        HStack(alignment: .firstTextBaseline, spacing: 6) {
                            ChannelBadge(look: channel)
                            Text(ask)
                                .typeStyle(Typography.footnoteEmphasis)
                                .foregroundStyle(Theme.accentBright)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        ForEach(session.pendingPermissions) { permission in
                            Text(permission.text.split(separator: "\n").first.map(String.init) ?? permission.name)
                                .typeStyle(Typography.footnote)
                                .foregroundStyle(Theme.textPrimary)
                                .multilineTextAlignment(.leading)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        Text(session.placeLine())
                            .typeStyle(Typography.footnote)
                            .foregroundStyle(Theme.textSecondary)
                            .lineLimit(session.isStale ? 2 : 1)
                    } else {
                        HStack(spacing: 6) {
                            ChannelBadge(look: channel)
                            Text(session.rowDetail())
                                .typeStyle(Typography.footnote)
                                .foregroundStyle(Theme.textSecondary)
                                .lineLimit(session.isStale ? 2 : 1)
                        }
                    }
                }
                .padding(.vertical, 13)
                Spacer(minLength: 8)
                Image(systemName: "chevron.right")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(Theme.iconTertiary)
                    .frame(maxHeight: .infinity)
            }
            .opacity(session.isStale ? Theme.staleOpacity : 1)
            .padding(.leading, Theme.space20)
            .padding(.trailing, 27)
            .frame(minHeight: 68.7)
            .overlay(alignment: .bottom) {
                if !last {
                    SeparatorLine().padding(.leading, 66).padding(.trailing, Theme.space20)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(RowPress())
        .accessibilityIdentifier("session-\(session.id)")
    }
}

// MARK: - A session's page

/// "Ran N commands" opened, as a sheet item.
struct CommandList: Identifiable {
    let id = UUID()
    let members: [NativeItem]
}

extension View {
    func nativeDetails(toolItem: Binding<NativeItem?>, commandList: Binding<CommandList?>) -> some View {
        self
            .sheet(item: toolItem) { item in
                ToolSheet(item: item)
                    .presentationDetents([.medium, .large])
                    .presentationBackground(Theme.sheet)
                    .presentationDragIndicator(.visible)
                    .preferredColorScheme(.dark)
            }
            .sheet(item: commandList) { list in
                CommandListSheet(members: list.members)
                    .presentationDetents([.medium, .large])
                    .presentationBackground(Theme.sheet)
                    .presentationDragIndicator(.visible)
                    .preferredColorScheme(.dark)
            }
    }
}

struct SessionPage: View {
    let api: API
    let sessionID: String
    let request: String?

    @Environment(\.dismiss) private var dismiss
    @Environment(\.closeCover) private var closeCover
    @Environment(\.openRoute) private var openRoute
    @State private var session: AgentSession?
    @State private var tasks: [AgentTask] = []
    @State private var loaded = false
    @State private var error: String?
    @State private var draft = ""
    @State private var sending = false
    @State private var answering = false
    @State private var stopping = false
    @FocusState private var typing: Bool

    /// The native transcript; nil keeps the task transcript (terminal sessions).
    @State private var nativeDisplay: NativeSessionDisplay?
    private var native: NativeTranscript? { nativeDisplay?.transcript }
    /// `native` holds every item, not only the floating card's tail it
    /// opened on (`NativeCache`).
    @State private var nativeFull = false
    /// nil until the first load says whether the session streams natively.
    @State private var structured: Bool?
    /// The transcript has been put at its bottom once: until then it is not
    /// drawn, so it never shows its top first and then jumps (§11).
    @State private var settled = false
    /// The first load is taking long: only then the spinner.
    @State private var slow = false
    @State private var panel: PanelMode = .closed
    @State private var toolItem: NativeItem?
    @State private var commandList: CommandList?
    @State private var showHost = false
    @State private var atBottom = true
    @State private var window = SessionWindow()
    @State private var scrollAnchor: String?
    @State private var pageAnchor: String?
    @State private var bottomVisible = false
    @State private var scrollPhase: ScrollPhase = .idle

    /// Dictation (the mic).
    @State private var voice = Voice()
    @State private var beforeDictation = ""
    @State private var dictated = false
    @State private var showAdd = false

    #if DEBUG
    @State private var demoNew = false
    #endif

    init(api: API, sessionID: String, request: String? = nil) {
        self.api = api
        self.sessionID = sessionID
        self.request = request
        // Open on what the card (or an earlier visit) already has: the page
        // is full at once, already at the bottom (session-native.md §11).
        if !NativeSample.enabled, let seen = NativeCache.entries[sessionID] {
            _nativeDisplay = State(initialValue: NativeSessionDisplay(transcript: seen.transcript,
                                                                     rows: seen.rows ?? seen.transcript.rows))
            _nativeFull = State(initialValue: seen.full)
            _structured = State(initialValue: true)
            _loaded = State(initialValue: true)
        }
    }

    @State private var showMore = false
    /// What the More sheet asked for, done once it has gone down.
    @State private var afterMore: MoreAction?
    @State private var renameShown = false
    @State private var confirmArchive = false

    var body: some View {
        VStack(spacing: 0) {
            header
            if let incidents = session?.incidents?.filter({ $0.kind != "permission" }), !incidents.isEmpty {
                ForEach(incidents) { incident in
                    WorkerIncidentRow(incident: incident, showLink: incident.route != Route(id: sessionID))
                        .padding(.horizontal, Theme.marginScreen)
                        .padding(.vertical, Theme.space4)
                }
            } else if let replacement = session?.replaced_by {
                Button("Open replacement session") { openRoute(Route(id: replacement)) }
                    .foregroundStyle(Theme.accentBright)
                    .padding(.vertical, 8)
            } else if let note = session?.mode_note, !note.isEmpty {
                Text(note)
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.textSecondary)
                    .padding(.horizontal)
                    .padding(.vertical, 6)
            }
            transcript
        }
        .background(Theme.bg.ignoresSafeArea())
        .overlay {
            if panel != .closed {
                RunningPanel(mode: $panel, transcript: native ?? NativeTranscript(), title: title,
                             hostLine: AnyView(hostLine(inPanel: true)),
                             onTool: { toolItem = $0 }, onGroup: { commandList = CommandList(members: $0) })
            }
        }
        .toolbar(.hidden, for: .navigationBar)
        .preferredColorScheme(.dark)
        .task { await poll(every: 2) { await load() } }
        .task(id: structured) { await follow() }
        .task {
            try? await Task.sleep(for: .seconds(0.8))
            slow = true
        }
        #if DEBUG
        .onChange(of: native?.seq) { _, seq in
            if let seq { SessionPerfStats.publish(sessionID, seq, kind: "renders") }
        }
        .onAppear {
            if nativeFull { SessionPerfStats.increment(sessionID, "cacheOpens") }
        }
        #endif
        .onAppear {
            voice.onPause = {
                if voice.transcript.isEmpty { cancelDictation() }
                else { await stopDictation() }
            }
        }
        .onDisappear {
            cancelDictation()
            voice.onPause = nil
        }
        .onChange(of: sessionID) { _, _ in cancelDictation() }
        .onChange(of: voice.transcript) { _, said in
            guard voice.state == .listening, !said.isEmpty else { return }
            draft = join(beforeDictation, said)
        }
        .onChange(of: draft) { _, now in if now.isEmpty { dictated = false } }
        .sheet(isPresented: $showMore, onDismiss: runAfterMore) {
            MoreSheet(title: title, detail: detail, agent: agentName) { action in
                afterMore = action
                showMore = false
            }
        }
        .nativeDetails(toolItem: $toolItem, commandList: $commandList)
        .sheet(isPresented: $showHost) {
            HostDetailsSheet(api: api, host: hostName, online: session?.isLive ?? true)
                .preferredColorScheme(.dark)
        }
        .sheet(isPresented: $showAdd) { AddToChatSheet() }
        #if DEBUG
        .sheet(isPresented: $demoNew) {
            NewSessionSheet(api: api, live: [], sample: true) { _ in }
        }
        #endif
        .renameAlert(api: api, session: session, shown: $renameShown) { await load() }
        .confirmationDialog("Archive this session?", isPresented: $confirmArchive, titleVisibility: .visible) {
            Button("Archive session", role: .destructive) { Task { await archive() } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Its worker is stopped. It stays in your list as stopped.")
        }
    }

    private var title: String {
        if let session { return session.label }
        return loaded ? sessionID : " "
    }
    private var detail: String { session?.place ?? (sampleSessions ? "sandbox" : "") }
    private var agentName: String {
        guard let a = session?.agent, !a.isEmpty else { return "the agent" }
        return a
    }
    /// The machine's name when the native state gives it, else the folder.
    private var hostName: String { native?.state.host ?? detail }
    /// The agent is working: the native state, or the terminal session's status.
    private var busy: Bool { native?.state.busy ?? (session?.status == "busy") }
    private var runningCount: Int { native?.runningCount ?? 0 }

    private func close() {
        if let closeCover { closeCover() } else { dismiss() }
    }

    // MARK: Header

    /// ‹ and … glass at `sizeTopBarButton`, the title `bodyStrong`, the
    /// subtitle, then a 1 px `separator` at y ≈140 (session-native.md §3.2).
    private var header: some View {
        HStack(alignment: .top, spacing: 0) {
            Button { close() } label: {
                GlassCircle(systemName: "chevron.left", size: Theme.sizeTopBarButton, weight: .medium, glyph: 18)
            }
            .buttonStyle(GlassPress())
            .accessibilityLabel("Back")
            VStack(spacing: 3) {
                Text(title)
                    .typeStyle(Typography.bodyStrong)
                    .foregroundStyle(Theme.textPrimary)
                    .lineLimit(1)
                    .accessibilityIdentifier("sessionTitle")
                subtitle
            }
            .padding(.top, 6)
            .frame(maxWidth: .infinity)
            .padding(.horizontal, Theme.space8)
            Button { showMore = true } label: {
                GlassCircle(systemName: "ellipsis", size: Theme.sizeTopBarButton, weight: .bold, glyph: 17)
            }
            .buttonStyle(GlassPress())
            .accessibilityLabel("More")
        }
        .padding(.horizontal, Theme.marginScreen)
        .padding(.top, Theme.space24)
        .padding(.bottom, 5.7)
        .background(Theme.bg)
        .overlay(alignment: .bottom) { HairLine() }
        .zIndex(1)
    }

    /// "N running ⌄" while helpers or jobs run, else the host line; they
    /// cross-fade with a 3 pt rise (`motion.fade`, video2-motion.md §6.4).
    private var subtitle: some View {
        ZStack {
            if runningCount > 0 {
                Button {
                    panel = .list
                } label: {
                    HStack(spacing: 7.7) {
                        Text("\(runningCount) running")
                        Image(systemName: "chevron.down").font(.system(size: 9, weight: .semibold))
                    }
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.textSecondary)
                    .frame(minHeight: 22)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("sessionRunning")
                .transition(.asymmetric(insertion: .offset(y: 3).combined(with: .opacity),
                                        removal: .offset(y: -2).combined(with: .opacity)))
            } else {
                hostLine(inPanel: false)
                    .transition(.asymmetric(insertion: .offset(y: 3).combined(with: .opacity),
                                            removal: .offset(y: -2).combined(with: .opacity)))
            }
        }
        .animation(Motion.fade, value: runningCount > 0)
    }

    /// The laptop glyph with its `online` dot, the host (underlined, a link
    /// to its Details when native), then " · Working" while busy.
    private func hostLine(inPanel: Bool) -> some View {
        HStack(spacing: 6) {
            Image(systemName: "laptopcomputer")
                .font(.system(size: 12))
                .foregroundStyle(Theme.iconSecondary)
                .overlay(alignment: .bottomTrailing) {
                    Circle()
                        .fill(session?.isLive == false ? Theme.textTertiary : Theme.online)
                        .frame(width: 5, height: 5)
                        .offset(x: 2, y: 1.5)
                }
            HStack(spacing: 0) {
                if native != nil {
                    Button { showHost = true } label: {
                        Text(hostName).underline()
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("sessionHost")
                } else {
                    Text(hostName)
                }
                if busy { Text(" · Working") }
            }
            .typeStyle(Typography.footnote)
            .foregroundStyle(Theme.textSecondary)
            .lineLimit(1)
        }
        .frame(minHeight: inPanel ? 18 : 22)
    }

    // MARK: Transcript

    private var transcriptReady: Bool {
        loaded && (structured != true || nativeDisplay != nil)
    }

    private func isUserScroll(_ phase: ScrollPhase) -> Bool {
        phase == .interacting || phase == .decelerating
    }

    private func setPinned(_ pinned: Bool) {
        guard atBottom != pinned else { return }
        if pinned {
            pageAnchor = nil
            window = SessionWindow()
        } else if let nativeDisplay {
            window.hold(nativeDisplay.rows)
        } else {
            window.hold(shownTasks)
        }
        withAnimation(Motion.fade) { atBottom = pinned }
    }

    private func bottomVisibility(_ visible: Bool) {
        guard !visible || showingLatest else { return }
        bottomVisible = visible
        if visible || isUserScroll(scrollPhase) { setPinned(visible) }
    }

    private var showingLatest: Bool {
        if let rows = nativeDisplay?.rows { return window.range(in: rows).upperBound == rows.count }
        return window.range(in: shownTasks).upperBound == shownTasks.count
    }

    private func page(_ ids: [String]) {
        guard settled, !ids.isEmpty, !atBottom || isUserScroll(scrollPhase) else { return }
        var next = window
        if let rows = nativeDisplay?.rows {
            next.move(in: rows, visible: Set(ids))
        } else {
            next.move(in: shownTasks, visible: Set(ids))
        }
        guard next != window else { return }
        setPinned(false)
        bottomVisible = false
        // A fast fling can carry the old offset into an entirely different
        // row after the swap. Keep the same visible ID across the layout.
        pageAnchor = scrollAnchor.flatMap { ids.contains($0) ? $0 : nil } ?? ids.first
        window = next
    }

    private func jumpToLatest(_ proxy: ScrollViewProxy) {
        let nearby = showingLatest
        setPinned(true)
        if nearby {
            withAnimation(Motion.list.animation) { proxy.scrollTo("bottom", anchor: .bottom) }
        } else {
            Task { @MainActor in
                await Task.yield()
                proxy.scrollTo("bottom", anchor: .bottom)
            }
        }
    }

    private var transcript: some View {
        let bounds = nativeDisplay.map { window.range(in: $0.rows) } ?? window.range(in: shownTasks)
        return ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    if !transcriptReady {
                        if slow {
                            ProgressView()
                                .tint(Theme.textSecondary)
                                .frame(maxWidth: .infinity)
                                .padding(.top, 20)
                        }
                    } else if let nativeDisplay {
                        NativeTranscriptView(rows: Array(nativeDisplay.rows[bounds]),
                                             onTool: { toolItem = $0 },
                                             onGroup: { commandList = CommandList(members: $0) })
                    } else {
                        if shownTasks.isEmpty {
                            Text("Nothing sent yet.")
                                .typeStyle(Typography.bodyLarge)
                                .foregroundStyle(Theme.textSecondary)
                                .frame(maxWidth: .infinity)
                                .padding(.top, 40)
                        }
                        ForEach(shownTasks[bounds]) { t in
                            TranscriptTurn(task: t)
                        }
                    }
                    Color.clear.frame(height: 1).id("bottom")
                        .overlay(alignment: .bottom) {
                            Color.clear.frame(height: 40)
                                .onScrollVisibilityChange(threshold: 0.5, bottomVisibility)
                                .onDisappear { bottomVisibility(false) }
                                .allowsHitTesting(false)
                        }
                }
                .scrollTargetLayout()
                .padding(.horizontal, Theme.marginScreen)
                .padding(.top, Theme.space8)
                .padding(.bottom, Theme.space12)
            }
            .scrollPosition(id: $scrollAnchor, anchor: .top)
            .onScrollTargetVisibilityChange(idType: String.self, threshold: 0.01, page)
            .onChange(of: bounds.lowerBound) { _, _ in
                guard let anchor = pageAnchor else { return }
                pageAnchor = nil
                proxy.scrollTo(anchor, anchor: .top)
            }
            #if DEBUG
            .onChange(of: bounds, initial: true) { _, range in
                SessionPerfStats.maximum(sessionID, "maxRows", value: Int64(range.count))
                SessionPerfStats.publish(sessionID, Int64(range.lowerBound), kind: "windowStart")
            }
            #endif
            .scrollDismissesKeyboard(.interactively)
            .defaultScrollAnchor(.bottom, for: .initialOffset)
            .defaultScrollAnchor(.bottom, for: .alignment)
            // Not drawn until it sits at its bottom (§11).
            .opacity(settled || !transcriptReady ? 1 : 0)
            .onScrollPhaseChange { old, phase in
                scrollPhase = phase
                if phase == .idle, isUserScroll(old) { setPinned(bottomVisible) }
            }
            .onScrollGeometryChange(for: PagePin.self) { g in
                // The end of the content above the composer, not under it:
                // the composer is a bottom inset, and `visibleRect` reaches
                // behind it (a new row hidden there read as "at the bottom").
                let end = g.contentSize.height + g.contentInsets.bottom - g.containerSize.height
                return PagePin(height: g.containerSize.height, content: g.contentSize.height,
                               bottom: g.contentOffset.y >= end - 40)
            } action: { old, now in
                // Lazy rows can resize during a drag into history. Let the
                // drag establish the pin before correcting other size changes.
                if isUserScroll(scrollPhase) {
                    if !now.bottom { setPinned(false) }
                    return
                }
                if atBottom, now.height != old.height || now.content != old.content {
                    proxy.scrollTo("bottom", anchor: .bottom)
                }
            }
            .task(id: transcriptReady) {
                // The first content: put it at its bottom, let the lazy rows
                // measure, put it there again, then show it.
                guard transcriptReady, !settled else { return }
                proxy.scrollTo("bottom", anchor: .bottom)
                await Task.yield()
                try? await Task.sleep(for: .milliseconds(16))
                proxy.scrollTo("bottom", anchor: .bottom)
                atBottom = true
                settled = true
            }
            .onChange(of: typing) { _, now in
                if now { jumpToLatest(proxy) }
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                VStack(spacing: 0) {
                    if !atBottom {
                        HStack {
                            Spacer()
                            Button {
                                jumpToLatest(proxy)
                            } label: {
                                Image(systemName: "arrow.down")
                                    .font(.system(size: 17, weight: .medium))
                                    .foregroundStyle(Theme.iconPrimary)
                                    .frame(width: 40, height: 40)
                                    .sessionGlass(Circle())
                            }
                            .buttonStyle(GlassPress())
                            .accessibilityLabel("Scroll to the end")
                            .accessibilityIdentifier("scrollToEnd")
                        }
                        .padding(.horizontal, Theme.marginScreen)
                        .padding(.bottom, Theme.space16)
                        .transition(.opacity)
                    }
                    bottom
                }
            }
        }
    }

    private var shownTasks: [AgentTask] {
        if tasks.isEmpty && sampleSessions { return [SampleTranscript.task(session: sessionID)] }
        return tasks
    }

    // MARK: Composer

    /// The prompt card while it waits, an error, then the composer, over a
    /// fade from `bg` to `bgBottom` (session-native.md §3.1).
    private var bottom: some View {
        VStack(spacing: 0) {
            if let session, session.status == "waiting", !session.id.hasPrefix("sample-") {
                PromptCards(session: session, busy: answering, request: request) { allow, request in
                    await answer(allow, request: request)
                }
            }
            if let error = error ?? voice.problem {
                Text(error)
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.destructive)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Theme.marginScreen)
                    .padding(.bottom, Theme.space4)
            }
            composer
        }
        .background(alignment: .top) {
            LinearGradient(colors: [Theme.bg.opacity(0), Theme.bgBottom], startPoint: .top, endPoint: .bottom)
                .padding(.top, -Theme.space24)
                .ignoresSafeArea(edges: .bottom)
                .allowsHitTesting(false)
        }
    }

    private var empty: Bool { draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    private var listening: Bool { voice.state != .idle }

    /// "+ Message <agent>  🎙  (■)": a `glassField` capsule, + 26 pt in,
    /// the placeholder at 50.7, the mic in the trailing slot or 70.2 in when
    /// the trailing slot holds ■ (while the agent works) or ↑ (with text).
    /// composer.md §3.7, session-native.md §3.11.
    private var composer: some View {
        let trailing: Trailing = !empty ? .send : (busy && !listening ? .stop : .none)
        return HStack(alignment: .bottom, spacing: 0) {
            Button { showAdd = true } label: {
                Image(systemName: "plus")
                    .font(.system(size: 19, weight: .light))
                    .foregroundStyle(Theme.iconPrimary)
                    .frame(width: 52, height: Theme.sizeComposer)
            }
            .buttonStyle(RowDim())
            .accessibilityLabel("Add")
            TextField(text: $draft, axis: .vertical) {
                Text(voice.state == .finishing ? "Finishing…" : listening ? "Listening…" : "Message \(agentName)")
                    .foregroundStyle(Theme.textPlaceholder)
            }
            .typeStyle(Typography.bodyLarge)
            .foregroundStyle(Theme.textPrimary)
            .tint(Theme.textSecondary)
            .focused($typing)
            .disabled(listening)
            .lineLimit(1...6)
            .padding(.vertical, 14.5)
            .accessibilityIdentifier("sessionField")
            Button {
                if listening {
                    Task { await stopDictation() }
                } else {
                    Task { await startDictation() }
                }
            } label: {
                Image(systemName: listening ? "waveform" : "mic")
                    .font(.system(size: Theme.glyphComposer))
                    .foregroundStyle(Theme.iconPrimary)
                    .symbolEffect(.variableColor.iterative, isActive: listening)
                    .frame(width: 44, height: Theme.sizeComposer)
            }
            .buttonStyle(RowDim())
            .accessibilityLabel(listening ? "Stop dictation" : "Dictate")
            .disabled(sending || voice.state == .starting || voice.state == .finishing)
            .padding(.trailing, trailing == .none ? 4 : 0)
            switch trailing {
            case .send:
                Button {
                    let finalizingDictation = listening
                    Task { await send(finalizingDictation: finalizingDictation) }
                } label: {
                    Image(systemName: "arrow.up")
                        .font(.system(size: 17, weight: .medium))
                        .foregroundStyle(Theme.iconOnLight)
                        .frame(width: Theme.sizeSmallButton, height: Theme.sizeSmallButton)
                        .background(sending ? Theme.onLightDisabled : Theme.onLight, in: Circle())
                        .frame(width: 52, height: Theme.sizeComposer)
                }
                .buttonStyle(RowDim())
                .disabled(sending || voice.state == .starting || voice.state == .finishing)
                .accessibilityLabel("Send")
                .transition(.scale(scale: 0.8).combined(with: .opacity))
            case .stop:
                Button { Task { await stop() } } label: {
                    RoundedRectangle(cornerRadius: 2, style: .continuous)
                        .fill(Theme.textPrimary)
                        .frame(width: 12, height: 12)
                        .frame(width: Theme.sizeSmallButton, height: Theme.sizeSmallButton)
                        .background(Theme.bg, in: Circle())
                        .opacity(stopping ? 0.5 : 1)
                        .frame(width: 52, height: Theme.sizeComposer)
                }
                .buttonStyle(RowDim())
                .disabled(stopping)
                .accessibilityLabel("Stop")
                .accessibilityIdentifier("sessionStop")
                .transition(.scale(scale: 0.8).combined(with: .opacity))
            case .none:
                EmptyView()
            }
        }
        .sessionGlass(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous), fill: Theme.glassField)
        .animation(Motion.morph.animation, value: trailing)
        .padding(.horizontal, typing ? Theme.marginKeyboard : Theme.marginScreen)
        .animation(Motion.keyboard.animation, value: typing)
        .padding(.top, 6)
        .padding(.bottom, Theme.marginKeyboard)
    }

    private enum Trailing { case none, send, stop }

    // MARK: Actions

    private func runAfterMore() {
        guard let action = afterMore else { return }
        afterMore = nil
        switch action {
        case .rename: renameShown = true
        case .background: panel = .background
        case .archive: confirmArchive = true
        case .open: openRoute(Route(id: sessionID, terminal: true))
        }
    }

    /// `DELETE /sessions/{id}`, then back to where the page was opened
    /// from. A sample only closes the page.
    private func archive() async {
        if !sessionID.hasPrefix("sample-") {
            do {
                let _: [String: Bool] = try await api.call("DELETE", "/sessions/\(sessionID)")
            } catch {
                self.error = error.localizedDescription
                return
            }
        }
        error = nil
        close()
    }

    private func load() async {
        if NativeSample.enabled, native == nil {
            let transcript = NativeSample.transcript()
            nativeDisplay = NativeSessionDisplay(transcript: transcript, rows: transcript.rows)
            structured = true
            #if DEBUG
            showDemo()
            #endif
        }
        if sampleSessions, let sample = SampleSessions.session(id: sessionID) {
            session = sample
            loaded = true
            return
        }
        do {
            session = try await api.sessions().first { $0.id == sessionID }
            // Only terminal sessions render the task history. Structured
            // sessions already receive every turn through the journal.
            if session?.isStructured != true && structured != true {
                let new = try await api.tasks(session: sessionID)
                if new != tasks { tasks = new }
            }
            error = nil
        } catch {
            if !sampleSessions { self.error = error.localizedDescription }
        }
        if !NativeSample.enabled, let session {
            // The session list says whether it streams (docs/native-sessions.md).
            if session.isStructured {
                if structured != true { structured = true }
            } else if structured == nil {
                structured = false
            }
        } else if !NativeSample.enabled, structured == nil, !sampleSessions {
            structured = false
        }
        loaded = true
    }

    private func follow() async {
        guard structured == true, !NativeSample.enabled, !sessionID.hasPrefix("sample-") else { return }
        // The card's tail it may have opened on is not enough to follow from.
        let sync = NativeTranscriptSync(full: nativeFull ? native : nil)
        let projection = NativeSessionProjection()
        await sync.follow(api.nativeTranscriptSource(session: sessionID), project: { transcript in
            await projection.display(transcript)
        }, publish: { display, reset in
            guard !Task.isCancelled else { return false }
            if reset { setPinned(true) }
            nativeFull = true
            nativeDisplay = display
            NativeCache.put(sessionID, display.transcript, full: true, rows: display.rows, reset: reset)
            #if DEBUG
            SessionPerfStats.publish(sessionID, display.transcript.seq)
            #endif
            return true
        })
    }

    private func send(finalizingDictation: Bool) async {
        guard !sending else { return }
        if finalizingDictation {
            guard await stopDictation() else { return }
        } else {
            guard !listening else { return }
        }
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        sending = true
        defer { sending = false }
        do {
            try await api.send(session: sessionID, text: text, voice: dictated)
            draft = ""
            dictated = false
            await load()
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func stop() async {
        stopping = true
        defer { stopping = false }
        if sessionID.hasPrefix("sample-") { return }
        do {
            try await api.interrupt(session: sessionID)
            error = nil
            await load()
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func answer(_ allow: Bool, request: String?) async {
        answering = true
        defer { answering = false }
        do {
            try await api.answer(session: sessionID, allow: allow, request: request)
            await load()
        } catch {
            self.error = error.localizedDescription
        }
    }

    #if DEBUG
    /// SB_SESSION_DEMO (with SB_SAMPLE_NATIVE=1), for screenshots: panel,
    /// details, background, tool, commands, host.
    private func showDemo() {
        guard let demo = ProcessInfo.processInfo.environment["SB_SESSION_DEMO"], let items = native?.items else { return }
        Task {
            try? await Task.sleep(for: .milliseconds(600))
            switch demo {
            case "panel": panel = .list
            case "details": panel = .details("a1")
            case "background": panel = .background
            case "tool": toolItem = items.first { $0.id == "t2" }
            case "edit": toolItem = items.first { $0.toolKind == "edit" }
            case "approval": toolItem = items.first { $0.type == "permission" }
            case "failed": toolItem = items.first { $0.id == "t5" }
            case "commands": commandList = CommandList(members: items.filter { $0.id == "t3" || $0.id == "t4" })
            case "host": showHost = true
            case "new": demoNew = true
            default: break
            }
        }
    }
    #endif

    // MARK: Dictation

    private func startDictation() async {
        guard !listening, !sending else { return }
        typing = false
        error = nil
        beforeDictation = draft
        await voice.startListening(api: api, hints: VocabCache.shared.beginListen(.session(sessionID), source: api))
    }

    @discardableResult
    private func stopDictation() async -> Bool {
        guard let said = await voice.stopListening() else { return false }
        draft = said.isEmpty ? beforeDictation : join(beforeDictation, said)
        if !said.isEmpty { dictated = true }
        return true
    }

    private func cancelDictation() {
        guard listening else { return }
        voice.cancelListening()
        draft = beforeDictation
    }

    private func join(_ a: String, _ b: String) -> String {
        let a = a.trimmingCharacters(in: .whitespaces)
        return a.isEmpty ? b : a + " " + b
    }
}

/// The header's 1 px `separator` (the list separator is 2 px).
private struct HairLine: View {
    @Environment(\.displayScale) private var scale
    var body: some View {
        Rectangle().fill(Theme.separator).frame(height: 1 / scale)
    }
}

// MARK: - Transcript (terminal sessions)

/// The transcript's scroll state: the view's and content's heights, and
/// whether it is at the bottom.
private struct PagePin: Equatable {
    var height: CGFloat
    var content: CGFloat
    var bottom: Bool
}

/// One exchange of a session without a native stream: what was sent (an
/// inbound card, left-aligned), then the reply as Markdown. No "Working…"
/// line: the ■ and the header carry the state (session-native.md §7.5).
private struct TranscriptTurn: View {
    let task: AgentTask

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if !task.text.isEmpty {
                InboundBody(text: task.text)
                    .padding(.top, Theme.space20)
                    .padding(.bottom, Theme.space16)
            }
            if let activity = task.channelActivity {
                Text(activity)
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.textTertiary)
                    .padding(.vertical, Theme.space4)
            }
            if let reply = task.reply, !reply.isEmpty {
                SessionMarkdown(source: reply)
            } else if task.delegation == nil, let note = statusNote {
                Text(note)
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.textTertiary)
                    .padding(.vertical, Theme.space4)
            }
        }
    }

    private var statusNote: String? {
        switch task.status {
        case "queued": "Queued"
        case "running", "waiting": nil
        default: task.note ?? (task.status == "done" ? nil : task.status.capitalized)
        }
    }
}

/// SB_SAMPLE_SESSIONS=1: sessions in every group of the Sessions tab,
/// on the sample channels (SidebarView.sampleChannels). Each opens a page
/// (id sample-N, also for SB_OPEN) with the recording's reply.
enum SampleSessions {
    static func all(now: Date = Date()) -> [AgentSession] {
        func at(_ minutes: Double) -> String {
            ISO8601DateFormatter().string(from: now.addingTimeInterval(-minutes * 60))
        }
        return [
            s(1, "DedForge hosted MCP server", "waiting", prompt: "edit", channel: "sample-dednets", at: at(2)),
            s(2, "DedNets-mono MCP web conversion", "waiting", prompt: "askuserquestion", at: at(9)),
            s(3, "Release runner for the GitHub workflow", "waiting", prompt: "start", at: at(14), pending: true),
            s(4, "Switchboard server foundation", "busy", channel: "sample-switchboard", at: at(1)),
            s(5, "Kasm container migration and storage cleanup", "busy", channel: "sample-infra", at: at(4)),
            s(6, "Stalwart v1 cleanup (TN-445)", "idle", channel: "sample-infra", at: at(40)),
            s(7, "Herdr-voice project research", "exited", at: at(26 * 60)),
            s(8, "Vita project migration to dist", "exited", channel: "sample-dednets", at: at(3 * 24 * 60)),
        ]
    }

    private static func s(_ n: Int, _ title: String, _ status: String, prompt: String? = nil, channel: String? = nil,
                          at: String, pending: Bool = false) -> AgentSession {
        var s = AgentSession(id: "sample-\(n)", name: nil, agent: "opencode", dir: "/home/luiz/sandbox",
                             status: status, prompt: prompt, prompt_text: nil, channel: channel, title: title,
                             active_at: at)
        if pending { s.pending_start = true; s.started_by = "main" }
        return s
    }

    static func session(id: String) -> AgentSession? {
        all().first { $0.id == id }
    }
}

/// SB_SAMPLE_SESSIONS=1 and nothing sent yet: the reply from the recording.
private enum SampleTranscript {
    static let reply = """
    Where things stand on the release path:

    - **The approval gate:** production releases still don't wait for anyone. The environment rule I added is only checked on the default branch, and the workflow runs from tags instead, so anyone with write access can still start a production release without approval.
    - **The limited key's reach:** it can still install whatever console build it's handed, so it isn't harmless if stolen. It just isn't a root shell. It also doesn't reach w2, so CI releases will skip the Homebrew and CLI download step with a warning.
    - **The release runner:** it still isn't committed or deployed. My permission check stopped both the commit and push to the infra repo and the change on the runner VM, and I haven't tried again. Until it's deployed, the GitHub release workflow has no runner and will stay queued.

    **Something I found:** the repo has an old repository-level `DEPLOY_SSH_KEY`, set on 2026-08-23. A workflow on any branch can read a repository-level secret, and the workflow's own notes say it must be deleted. It's probably the root key. I haven't touched it.

    Should I delete the old repository-level `DEPLOY_SSH_KEY` secret from the dednets-mono repo?
    """
    static func task(session: String) -> AgentTask {
        AgentTask(id: "sample", session: session, text: "", status: "done", reply: reply, note: nil)
    }
}

// MARK: - The More sheet

private enum MoreAction { case rename, background, archive, open }

/// × / More, the session card, then Rename, Background tasks, Archive
/// session and Open in <agent> (sessions.md §3).
private struct MoreSheet: View {
    let title: String
    let detail: String
    let agent: String
    let pick: (MoreAction?) -> Void

    var body: some View {
        VStack(spacing: 0) {
            ZStack {
                Text("More")
                    .typeStyle(Typography.headline)
                    .foregroundStyle(Theme.textOnSheetTitle)
                HStack {
                    Button { pick(nil) } label: { GlassCircle(systemName: "xmark") }
                        .buttonStyle(GlassPress())
                        .accessibilityLabel("Close")
                    Spacer()
                }
            }
            .padding(.horizontal, Theme.marginInSheet - 0.3)
            .padding(.top, Theme.space12)

            VStack(alignment: .leading, spacing: Theme.space2) {
                Text(title)
                    .typeStyle(Typography.bodyStrong)
                    .foregroundStyle(Theme.textPrimary)
                    .lineLimit(2)
                Text(detail)
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.textSecondary)
            }
            .frame(maxWidth: .infinity, minHeight: 66, alignment: .leading)
            .padding(.horizontal, Theme.space20)
            .background(Theme.sheetCard, in: RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
            .padding(.horizontal, Theme.marginInSheet)
            .padding(.top, 25)

            VStack(spacing: 0) {
                item("pencil", "Rename", .rename)
                item("rhombus", "Background tasks", .background)
                item("archivebox", "Archive session", .archive)
                item("arrow.up.right", "Open in \(agent)", .open, last: true)
            }
            .background(Theme.sheetCard, in: RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
            .clipShape(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
            .padding(.horizontal, Theme.marginInSheet)
            .padding(.top, Theme.space16)
            Spacer(minLength: 0)
        }
        .presentationDetents([.height(451)])
        .presentationBackground(Theme.sheet)
        .presentationDragIndicator(.visible)
        .preferredColorScheme(.dark)
    }

    private func item(_ icon: String, _ label: String, _ action: MoreAction, last: Bool = false) -> some View {
        Button { pick(action) } label: {
            HStack(spacing: 0) {
                Image(systemName: icon)
                    .font(.system(size: Theme.glyphRow))
                    .foregroundStyle(Theme.iconSecondary)
                    .frame(width: 26)
                    .padding(.leading, 15)
                Text(label)
                    .typeStyle(Typography.bodyLarge)
                    .foregroundStyle(Theme.textPrimary)
                    .padding(.leading, 6.4)
                Spacer()
            }
            .frame(height: 49.3)
            .overlay(alignment: .bottom) {
                if !last {
                    SeparatorLine().padding(.leading, 46).padding(.trailing, 19)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(RowPress())
        .accessibilityIdentifier("more-\(label)")
    }
}
