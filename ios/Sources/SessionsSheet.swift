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

// MARK: - The Sessions cover

/// One row of the sheet: a real session, or a sample from the recording.
private struct SessionRowItem: Identifiable {
    let id: String
    let title: String
    let detail: String
    var unread = false
    /// Needs input, or something new since he last looked: a bold title.
    var strong = false
    var session: AgentSession?
    /// Its machine is lost: dimmed, "lab: connection lost" (sessions.md §6d).
    var stale = false
}

struct SessionsSheet: View {
    let api: API
    let open: (AgentSession) -> Void

    @Environment(\.dismiss) private var dismiss
    @Environment(\.closeCover) private var closeCover
    @State private var sessions: [AgentSession] = []
    @State private var loaded = false
    @State private var error: String?
    @State private var spin = 0.0
    @State private var showNew = false
    /// The session the New session sheet started: opened once the sheet is down.
    @State private var startedSession: AgentSession?

    var body: some View {
        VStack(spacing: 0) {
            header
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    newSession
                        .padding(.top, 44.5)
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
                    section("Needs input", needsInput, first: true)
                    section("Your turn", yourTurn, first: needsInput.isEmpty)
                    section("Working", working, first: needsInput.isEmpty && yourTurn.isEmpty)
                }
                .padding(.horizontal, Theme.marginScreen)
                .padding(.bottom, Theme.space20)
            }
            .scrollIndicators(.hidden)
            .refreshable { await load() }
        }
        .background(Theme.bg.ignoresSafeArea())
        .presentationBackground(Theme.bg)
        .presentationDragIndicator(.hidden)
        .preferredColorScheme(.dark)
        .task { await poll(every: 3) { await load() } }
        .sheet(isPresented: $showNew, onDismiss: openStarted) {
            NewSessionSheet(api: api, live: workers.filter(\.isLive).compactMap(\.name), sample: sampleSessions) { s in
                startedSession = s
            }
        }
    }

    private func close() {
        if let closeCover { closeCover() } else { dismiss() }
    }

    private func openStarted() {
        guard let s = startedSession else { return }
        startedSession = nil
        Task { await load() }
        open(s)
    }

    private var header: some View {
        ZStack {
            Text("Sessions")
                .typeStyle(Typography.headline)
                .foregroundStyle(Theme.textOnSheetTitle)
            HStack {
                Button { close() } label: { GlassCircle(systemName: "xmark") }
                    .buttonStyle(GlassPress())
                    .accessibilityLabel("Close")
                Spacer()
                Button {
                    withAnimation(.easeInOut(duration: 0.6)) { spin += 360 }
                    Task { await load() }
                } label: {
                    GlassCircle(systemName: "arrow.clockwise").rotationEffect(.degrees(spin))
                }
                .buttonStyle(GlassPress())
                .accessibilityLabel("Refresh")
            }
        }
        .padding(.horizontal, Theme.marginScreen)
        .padding(.top, 0.5)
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

    @ViewBuilder
    private func section(_ title: String, _ rows: [SessionRowItem], first: Bool) -> some View {
        if !rows.isEmpty {
            Text(title)
                .typeStyle(Typography.bodyLarge)
                .foregroundStyle(Theme.textSystemSecondary)
                .padding(.leading, 21)
                .padding(.top, first ? 25 : 27)
                .padding(.bottom, 9)
            VStack(spacing: 0) {
                ForEach(Array(rows.enumerated()), id: \.element.id) { i, row in
                    SessionSheetRow(item: row, last: i == rows.count - 1) {
                        if let s = row.session { open(s) }
                    }
                }
            }
            .background(Theme.cardSystem, in: RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
            .clipShape(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
        }
    }

    // Workers only: the main session is the chat itself.
    private var workers: [AgentSession] { sessions.filter { $0.agent != "main" } }

    private var needsInput: [SessionRowItem] {
        let real = workers.filter { $0.status == "waiting" }.map { s in
            SessionRowItem(id: s.id, title: s.label, detail: s.isStale ? s.sheetDetail() : s.place, strong: true, session: s,
                           stale: s.isStale)
        }
        return pad(real, with: SampleSessions.needs)
    }

    private var yourTurn: [SessionRowItem] {
        let real = workers.filter { ["idle", "done", "exited", "lost"].contains($0.status) }
            .sorted { $0.isLive && !$1.isLive }
            .map { s in
                SessionRowItem(id: s.id, title: s.label,
                               detail: s.sheetDetail(),
                               unread: s.isLive, strong: s.isLive, session: s, stale: s.isStale)
            }
        return pad(real, with: SampleSessions.turn)
    }

    private var working: [SessionRowItem] {
        workers.filter { !["waiting", "idle", "done", "exited", "lost"].contains($0.status) }.map { s in
            SessionRowItem(id: s.id, title: s.label, detail: s.sheetDetail(), session: s, stale: s.isStale)
        }
    }

    private func pad(_ real: [SessionRowItem], with samples: [SessionRowItem]) -> [SessionRowItem] {
        guard sampleSessions, real.count < samples.count else { return real }
        return real + samples.prefix(samples.count - real.count)
    }

    private func load() async {
        do {
            sessions = try await api.sessions()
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
/// `headline` when unread or waiting) at x 82.7, the subtitle `footnote`,
/// the chevron 27 pt from the card's edge (sessions.md §1).
private struct SessionSheetRow: View {
    let item: SessionRowItem
    let last: Bool
    let tap: () -> Void

    var body: some View {
        Button(action: tap) {
            HStack(alignment: .top, spacing: 10.7) {
                CodeTile(unread: item.unread)
                    .padding(.top, 15)
                VStack(alignment: .leading, spacing: 1) {
                    Text(item.title)
                        .typeStyle(item.strong ? Typography.headline : Typography.bodyLarge)
                        .lineSpacing(Typography.bodyLarge.lineSpacing)
                        .foregroundStyle(Theme.textPrimary)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    Text(item.detail)
                        .typeStyle(Typography.footnote)
                        .foregroundStyle(Theme.textSecondary)
                        .lineLimit(item.stale ? 2 : 1)
                }
                .padding(.vertical, 13)
                Spacer(minLength: 8)
                Image(systemName: "chevron.right")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(Theme.iconTertiary)
                    .frame(maxHeight: .infinity)
            }
            .opacity(item.stale ? Theme.staleOpacity : 1)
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
        .accessibilityIdentifier("session-\(item.id)")
    }
}

// MARK: - A session's page

/// "Ran N commands" opened, as a sheet item.
private struct CommandList: Identifiable {
    let id = UUID()
    let members: [NativeItem]
}

struct SessionPage: View {
    let api: API
    let sessionID: String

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
    @State private var native: NativeTranscript?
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
    /// The `/stream` subscription is up: it alone moves the transcript.
    @State private var streaming = false
    @State private var panel: PanelMode = .closed
    @State private var toolItem: NativeItem?
    @State private var commandList: CommandList?
    @State private var showHost = false
    @State private var atBottom = true

    /// Dictation (the mic).
    @State private var voice = Voice()
    @State private var beforeDictation = ""
    @State private var dictated = false
    @State private var showAdd = false

    #if DEBUG
    private enum DemoCover: String, Identifiable { case sessions, new; var id: String { rawValue } }
    @State private var demoCover: DemoCover?
    #endif

    init(api: API, sessionID: String) {
        self.api = api
        self.sessionID = sessionID
        // Open on what the card (or an earlier visit) already has: the page
        // is full at once, already at the bottom (session-native.md §11).
        if !NativeSample.enabled, let seen = NativeCache.entries[sessionID] {
            _native = State(initialValue: seen.transcript)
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
        .onChange(of: native) { _, t in
            if let t, !NativeSample.enabled { NativeCache.put(sessionID, t, full: nativeFull) }
        }
        .onAppear { voice.onPause = { if voice.transcript.isEmpty { cancelDictation() } } }
        .onDisappear { Task { _ = await voice.stopListening() } }
        .onChange(of: voice.transcript) { _, said in
            guard voice.state == .listening, !said.isEmpty else { return }
            draft = join(beforeDictation, said)
            dictated = true
        }
        .onChange(of: draft) { _, now in if now.isEmpty { dictated = false } }
        .sheet(isPresented: $showMore, onDismiss: runAfterMore) {
            MoreSheet(title: title, detail: detail, agent: agentName) { action in
                afterMore = action
                showMore = false
            }
        }
        .sheet(item: $toolItem) { item in
            ToolSheet(item: item)
                .presentationDetents([.medium, .large])
                .presentationBackground(Theme.sheet)
                .presentationDragIndicator(.visible)
                .preferredColorScheme(.dark)
        }
        .sheet(item: $commandList) { list in
            CommandListSheet(members: list.members)
                .presentationDetents([.medium, .large])
                .presentationBackground(Theme.sheet)
                .presentationDragIndicator(.visible)
                .preferredColorScheme(.dark)
        }
        .sheet(isPresented: $showHost) {
            HostDetailsSheet(api: api, host: hostName, online: session?.isLive ?? true)
                .preferredColorScheme(.dark)
        }
        .sheet(isPresented: $showAdd) { AddToChatSheet() }
        #if DEBUG
        .sessionsCover(isPresented: Binding(get: { demoCover == .sessions }, set: { if !$0 { demoCover = nil } })) {
            SessionsSheet(api: api) { _ in demoCover = nil }
        }
        .sheet(isPresented: Binding(get: { demoCover == .new }, set: { if !$0 { demoCover = nil } })) {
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

    private var transcript: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    if !loaded {
                        if slow {
                            ProgressView()
                                .tint(Theme.textSecondary)
                                .frame(maxWidth: .infinity)
                                .padding(.top, 20)
                        }
                    } else if let native {
                        NativeTranscriptView(transcript: native,
                                             onTool: { toolItem = $0 },
                                             onGroup: { commandList = CommandList(members: $0) },
                                             onHelper: { panel = .details($0.id) })
                    } else {
                        if shownTasks.isEmpty {
                            Text("Nothing sent yet.")
                                .typeStyle(Typography.bodyLarge)
                                .foregroundStyle(Theme.textSecondary)
                                .frame(maxWidth: .infinity)
                                .padding(.top, 40)
                        }
                        ForEach(shownTasks) { t in
                            TranscriptTurn(task: t)
                        }
                    }
                    Color.clear.frame(height: 1).id("bottom")
                }
                .padding(.horizontal, Theme.marginScreen)
                .padding(.top, Theme.space8)
                .padding(.bottom, Theme.space12)
            }
            .scrollDismissesKeyboard(.interactively)
            .defaultScrollAnchor(.bottom)
            .defaultScrollAnchor(.bottom, for: .sizeChanges)
            // Not drawn until it sits at its bottom (§11).
            .opacity(settled || !loaded ? 1 : 0)
            .onScrollGeometryChange(for: PagePin.self) { g in
                // The end of the content above the composer, not under it:
                // the composer is a bottom inset, and `visibleRect` reaches
                // behind it (a new row hidden there read as "at the bottom").
                let end = g.contentSize.height + g.contentInsets.bottom - g.containerSize.height
                return PagePin(height: g.containerSize.height, content: g.contentSize.height,
                               bottom: g.contentOffset.y >= end - 40)
            } action: { old, now in
                // Pinned, and the view or its content changed size (rows
                // arriving, text streaming in, lazy rows measuring): stay at
                // the bottom in the same frame, no animated scroll (§11);
                // only his own scroll unpins it.
                if atBottom, now.height != old.height || now.content != old.content {
                    proxy.scrollTo("bottom", anchor: .bottom)
                    return
                }
                if now.bottom != atBottom { withAnimation(Motion.fade) { atBottom = now.bottom } }
            }
            .task(id: loaded) {
                // The first content: put it at its bottom, let the lazy rows
                // measure, put it there again, then show it.
                guard loaded, !settled else { return }
                proxy.scrollTo("bottom", anchor: .bottom)
                await Task.yield()
                try? await Task.sleep(for: .milliseconds(16))
                proxy.scrollTo("bottom", anchor: .bottom)
                atBottom = true
                settled = true
            }
            .onChange(of: typing) { _, now in
                if now { withAnimation(Motion.keyboard.animation) { proxy.scrollTo("bottom", anchor: .bottom) } }
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                VStack(spacing: 0) {
                    if !atBottom {
                        HStack {
                            Spacer()
                            Button {
                                withAnimation(Motion.list.animation) { proxy.scrollTo("bottom", anchor: .bottom) }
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
                PromptCard(session: session, busy: answering) { allow in await answer(allow) }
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
                Text(listening ? "Listening…" : "Message \(agentName)").foregroundStyle(Theme.textPlaceholder)
            }
            .typeStyle(Typography.bodyLarge)
            .foregroundStyle(Theme.textPrimary)
            .tint(Theme.textSecondary)
            .focused($typing)
            .lineLimit(1...6)
            .padding(.vertical, 14.5)
            .accessibilityIdentifier("sessionField")
            Button { Task { await toggleDictation() } } label: {
                Image(systemName: listening ? "waveform" : "mic")
                    .font(.system(size: Theme.glyphComposer))
                    .foregroundStyle(Theme.iconPrimary)
                    .symbolEffect(.variableColor.iterative, isActive: listening)
                    .frame(width: 44, height: Theme.sizeComposer)
            }
            .buttonStyle(RowDim())
            .accessibilityLabel(listening ? "Stop dictation" : "Dictate")
            .padding(.trailing, trailing == .none ? 4 : 0)
            switch trailing {
            case .send:
                Button { Task { await send() } } label: {
                    Image(systemName: "arrow.up")
                        .font(.system(size: 17, weight: .medium))
                        .foregroundStyle(Theme.iconOnLight)
                        .frame(width: Theme.sizeSmallButton, height: Theme.sizeSmallButton)
                        .background(sending ? Theme.onLightDisabled : Theme.onLight, in: Circle())
                        .frame(width: 52, height: Theme.sizeComposer)
                }
                .buttonStyle(RowDim())
                .disabled(sending)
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
            native = NativeSample.transcript()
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
            async let s = api.sessions()
            async let t = api.tasks(session: sessionID)
            session = try await s.first { $0.id == sessionID }
            let new = try await t
            if new != tasks { tasks = new }
            error = nil
        } catch {
            if !sampleSessions { self.error = error.localizedDescription }
        }
        if !NativeSample.enabled, let session {
            // The session list says whether it streams (docs/native-sessions.md).
            if session.isStructured {
                // While no stream is up, the poll refreshes it; a snapshot
                // older than what the stream already folded in is dropped.
                if !streaming, let t = await api.nativeTranscript(session: sessionID, known: true), !streaming {
                    if t.seq >= native?.seq ?? .min {
                        nativeFull = true
                        if t != native { native = t }
                    }
                }
                if structured != true { structured = true }
            } else if structured == nil {
                structured = false
            }
        } else if !NativeSample.enabled, structured == nil, !sampleSessions {
            structured = false
        }
        loaded = true
    }

    /// Follows `GET /sessions/{id}/stream` from the transcript's seq: each op
    /// folds in as it comes. A `reset` (the server can't replay from there)
    /// refetches the items; a dropped stream reconnects after 2 s, the
    /// 2 s poll covering the gap (session-native.md §10).
    private func follow() async {
        guard structured == true, !NativeSample.enabled, !sessionID.hasPrefix("sample-") else { return }
        // The card's tail it may have opened on is not enough to follow from.
        var refetch = native == nil || !nativeFull
        var reset = false
        while !Task.isCancelled {
            if refetch, let t = await api.nativeTranscript(session: sessionID, known: true) {
                let next = NativeTranscript.newer(native, t, force: reset)
                if next != native { native = next }
                nativeFull = true
                refetch = false
                reset = false
            }
            if let from = native?.seq, !refetch {
                do {
                    for try await op in api.nativeStream(session: sessionID, after: from) {
                        streaming = true
                        if op.op == "reset" { refetch = true; reset = true; break }
                        // In place, no animation: a row appears in one frame
                        // at the bottom while pinned (§11).
                        native?.apply(op)
                    }
                } catch {}
                streaming = false
                if refetch { continue }
            }
            try? await Task.sleep(for: .seconds(2))
        }
        streaming = false
    }

    private func send() async {
        if listening { _ = await voice.stopListening() }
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

    private func answer(_ allow: Bool) async {
        answering = true
        defer { answering = false }
        do {
            try await api.answer(session: sessionID, allow: allow)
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
            case "sessions": demoCover = .sessions
            case "new": demoCover = .new
            default: break
            }
        }
    }
    #endif

    // MARK: Dictation

    /// The mic: listen, putting what is heard into the field; tap again to stop.
    private func toggleDictation() async {
        if listening {
            let said = await voice.stopListening()
            if !said.isEmpty { draft = join(beforeDictation, said); dictated = true }
            return
        }
        typing = false
        error = nil
        beforeDictation = draft
        await voice.startListening()
    }

    private func cancelDictation() {
        Task { _ = await voice.stopListening() }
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
            if let reply = task.reply, !reply.isEmpty {
                SessionMarkdown(source: reply)
            } else if let note = statusNote {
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

/// SB_SAMPLE_SESSIONS=1: the rows from the recording. Each opens a page
/// (id sample-N, also for SB_OPEN) with the recording's reply.
private enum SampleSessions {
    static let needs = [
        row(1, "DedForge hosted MCP server", "sandbox", strong: true),
        row(2, "DedNets-mono MCP web conversion", "sandbox", strong: true),
    ]
    static let turn = [
        row(3, "Switchboard server foundation", "Stopped 12 min ago · mymac", folder: "mymac", unread: true),
        row(4, "Kasm container migration and storage cleanup", "Stopped 4 hr ago · sandbox"),
        row(5, "Stalwart v1 cleanup (TN-445)", "Stopped 18 hr ago · sandbox", unread: true),
        row(6, "Herdr-voice project research", "Stopped 21 hr ago · sandbox"),
        row(7, "Vita project migration to dist", "Stopped 21 hr ago · sandbox"),
    ]

    static func row(_ n: Int, _ title: String, _ detail: String, folder: String = "sandbox",
                    unread: Bool = false, strong: Bool = false) -> SessionRowItem {
        SessionRowItem(id: "sample-\(n)", title: title, detail: detail, unread: unread,
                       strong: strong || unread, session: session(n, title, folder))
    }

    static func session(_ n: Int, _ title: String, _ folder: String) -> AgentSession {
        AgentSession(id: "sample-\(n)", name: nil, agent: "opencode", dir: "/home/luiz/\(folder)",
                     status: n <= 2 ? "waiting" : "idle", prompt: nil, prompt_text: nil, title: title)
    }

    static func session(id: String) -> AgentSession? {
        (needs + turn).first { $0.id == id }?.session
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
