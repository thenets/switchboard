import SwiftUI

// OWNER: agent "tasks" (docs/duet-ui.md). The Tasks tab (TN-502): tasks are
// plans of steps built by conversation with a channel (Plans.swift,
// docs/tasks.md), in the Sessions tab's groups: Needs you, Running,
// Scheduled and Finished, folded, by day. A row opens the task's page
// (TaskPage.swift); "+ New task" picks a channel and plans one by talking.

struct TasksTab: View {
    let api: API

    @State private var plans: [Plan] = []
    @State private var channels: [Channel] = []
    @State private var loaded = false
    @State private var error: String?
    @State private var showFinished = false
    /// One channel's tasks (nil: every channel's, each row with its badge).
    @State private var filter: String?
    @State private var searching = false
    @State private var query = ""
    @State private var showNew = false
    @State private var opened: TaskRoute?
    /// The task the New task sheet made: opened once the sheet is down.
    @State private var created: Plan?
    @FocusState private var searchFocus: Bool

    private var source: TaskSource { TaskSources.make(api) }

    var body: some View {
        let board = TaskBoard.build(shown, now: Date())
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                header
                newTask
                    .padding(.top, Theme.space12)
                    .padding(.horizontal, Theme.marginScreen)
                if !loaded {
                    ProgressView()
                        .tint(Theme.textSecondary)
                        .frame(maxWidth: .infinity)
                        .padding(.top, 45)
                        .accessibilityIdentifier("tasksLoading")
                }
                if let error {
                    Text(error)
                        .typeStyle(Typography.callout)
                        .foregroundStyle(Theme.textSecondary)
                        .padding(.horizontal, 21 + Theme.marginScreen).padding(.top, Theme.space20)
                }
                if loaded {
                    Group {
                        group("Needs you", id: "needsYou", board.needsYou, empty: "Nothing is waiting on you.", strong: true)
                        group("Running", id: "running", board.running, empty: "Nothing is running.")
                        group("Scheduled", id: "scheduled", board.scheduled, empty: "Nothing is scheduled.")
                        finished(board)
                    }
                    .padding(.horizontal, Theme.marginScreen)
                }
            }
            .padding(.bottom, Theme.space20)
        }
        .scrollIndicators(.hidden)
        // Under the top bar only: never under the tab bar (TN-498).
        .scrollsUnderTopBarOnly()
        .scrollDismissesKeyboard(.immediately)
        .refreshable { await load() }
        .background(Theme.bg)
        .navigationDestination(item: $opened) { r in
            TaskPage(api: api, planID: r.id, channels: channels)
        }
        .sheet(isPresented: $showNew, onDismiss: openCreated) {
            NewTaskSheet(api: api, channels: liveChannels) { p in created = p }
        }
        .task { await followEvents(api, live: source.live, when: TaskBoard.refreshes) { await load() } }
        // A container: its own id must not replace its children's.
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("tasksTab")
    }

    private func openCreated() {
        guard let p = created else { return }
        created = nil
        Task { await load() }
        opened = TaskRoute(id: p.id)
    }

    /// The chosen channel's tasks that the search finds.
    private var shown: [Plan] {
        plans.filter { p in
            (filter == nil || p.channel == filter)
                && TaskBoard.matches(p, query, channelName: SessionBoard.channelName(p.channel, channels: channels))
        }
    }

    private var liveChannels: [Channel] { channels.filter { !$0.isArchived && !$0.isPending } }

    // MARK: header

    private var header: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 0) {
                Menu {
                    Button { withAnimation(Motion.list.animation) { filter = nil } } label: {
                        if filter == nil { Label("All channels", systemImage: "checkmark") } else { Text("All channels") }
                    }
                    ForEach(liveChannels) { c in
                        Button { withAnimation(Motion.list.animation) { filter = c.id } } label: {
                            let name = SidebarStore.title(c)
                            if filter == c.id { Label(name, systemImage: "checkmark") } else { Text(name) }
                        }
                    }
                } label: {
                    HStack(spacing: 0) {
                        if let c = channels.first(where: { $0.id == filter }) {
                            let look = SidebarStore.look(c)
                            SidebarGlyph(icon: look.icon, color: Color(sidebarHex: look.color), size: 15)
                                .padding(.trailing, 7)
                        }
                        Text(filterName)
                            .typeStyle(Typography.titleMedium)
                            .foregroundStyle(Theme.textPrimary)
                            .lineLimit(1)
                        Image(systemName: "chevron.down")
                            .font(.system(size: 9, weight: .medium))
                            .foregroundStyle(Theme.textPrimary)
                            .padding(.leading, 8)
                    }
                }
                .accessibilityIdentifier("channelFilter")
                Spacer()
                Button {
                    withAnimation(Motion.morph.animation) {
                        searching.toggle()
                        if !searching { query = "" }
                    }
                    searchFocus = searching
                } label: {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 15, weight: .regular))
                        .frame(width: 44, height: 44)
                }
                .accessibilityLabel("Search tasks")
            }
            .foregroundStyle(Theme.iconSecondary)
            .padding(.leading, Theme.marginScreen).padding(.trailing, 4)
            if searching {
                HStack(spacing: 8) {
                    Image(systemName: "magnifyingglass").foregroundStyle(Theme.iconSecondary)
                    TextField("", text: $query, prompt: Text("Search tasks").foregroundStyle(Theme.textPlaceholder))
                        .focused($searchFocus)
                        .foregroundStyle(Theme.textPrimary)
                        .accessibilityIdentifier("Search tasks")
                    if !query.isEmpty {
                        Button { query = "" } label: { Image(systemName: "xmark.circle.fill") }
                            .foregroundStyle(Theme.iconTertiary)
                            .accessibilityLabel("Clear search")
                    }
                }
                .typeStyle(Typography.bodyLarge)
                .padding(.horizontal, 14).frame(height: 40)
                .background(Theme.glassField, in: Capsule())
                .padding(.horizontal, Theme.marginScreen)
                .transition(.opacity)
            }
        }
        .padding(.top, 19)
    }

    private var filterName: String {
        channels.first { $0.id == filter }.map(SidebarStore.title) ?? "All channels"
    }

    /// "+ New task", as the Sessions tab's "+ New session" (sessions.md §1).
    private var newTask: some View {
        Button { showNew = true } label: {
            HStack(spacing: 0) {
                Image(systemName: "plus")
                    .font(.system(size: 17, weight: .light))
                    .foregroundStyle(Theme.iconSecondary)
                    .frame(width: 66)
                Text("New task")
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
        .accessibilityIdentifier("newTask")
    }

    // MARK: groups

    private func groupHeader(_ title: String) -> some View {
        Text(title)
            .typeStyle(Typography.bodyLarge)
            .foregroundStyle(Theme.textSystemSecondary)
            .padding(.leading, 21)
            .padding(.top, 27)
            .padding(.bottom, 9)
            .accessibilityAddTraits(.isHeader)
    }

    @ViewBuilder
    private func group(_ title: String, id: String, _ rows: [Plan], empty: String, strong: Bool = false) -> some View {
        groupHeader(title).accessibilityIdentifier("tasks-\(id)")
        if rows.isEmpty {
            Text(empty)
                .typeStyle(Typography.footnote)
                .foregroundStyle(Theme.textTertiary)
                .padding(.leading, 21)
        } else {
            card(rows, strong: strong)
        }
    }

    private func card(_ rows: [Plan], strong: Bool = false) -> some View {
        VStack(spacing: 0) {
            ForEach(Array(rows.enumerated()), id: \.element.id) { i, p in
                TaskRow(plan: p, badge: filter == nil ? .of(channel: p.channel, in: channels) : nil,
                        detail: TaskBoard.detail(p, channelName: { SessionBoard.channelName($0, channels: channels) }),
                        strong: strong, last: i == rows.count - 1) { opened = TaskRoute(id: p.id) }
            }
        }
        .background(Theme.cardSystem, in: RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
        .clipShape(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
    }

    /// Finished (N) ›, folded by default; opened, a card per day.
    @ViewBuilder
    private func finished(_ board: TaskBoard) -> some View {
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
            .accessibilityIdentifier("tasks-finished")
            .accessibilityValue(showFinished ? "open" : "folded")
            if showFinished {
                ForEach(board.finished) { day in
                    Text(day.title)
                        .typeStyle(Typography.footnoteEmphasis)
                        .foregroundStyle(Theme.textTertiary)
                        .padding(.leading, 21)
                        .padding(.top, Theme.space12)
                        .padding(.bottom, 6)
                        .accessibilityIdentifier("tasks-day-\(day.title)")
                    card(day.plans)
                }
            }
        }
    }

    // MARK: loading

    private func load() async {
        do {
            async let p = source.plans()
            async let c = source.channels()
            plans = try await p
            channels = (try? await c) ?? channels
            error = nil
        } catch {
            self.error = "Can't reach the server: \(error.localizedDescription)"
        }
        loaded = true
    }
}

/// A task's page, pushed from the tab.
struct TaskRoute: Hashable, Identifiable {
    let id: String
}

/// Reads again when the server says something shown changed (GET /events,
/// reconnecting), and every half minute in case an event was missed.
@MainActor
func followEvents(_ api: API, live: Bool, when matches: @escaping (ServerEvent) -> Bool,
                  _ load: @escaping @MainActor () async -> Void) async {
    await load()
    guard live else { return }
    async let backstop: Void = {
        while !Task.isCancelled {
            try? await Task.sleep(for: .seconds(30))
            await load()
        }
    }()
    var delay = 1.0
    while !Task.isCancelled {
        do {
            for try await e in api.events() {
                delay = 1
                if matches(e) { await load() }
            }
        } catch {}
        try? await Task.sleep(for: .seconds(delay))
        delay = min(delay * 2, 30)
    }
    await backstop
}

// MARK: - A row

/// A row, as the Sessions tab's: its mark top-aligned, the title
/// (`headline` when it needs him), then its channel's badge and the line
/// under it, the chevron 27 pt from the card's edge.
struct TaskRow: View {
    let plan: Plan
    /// nil: one channel is shown, so no badge.
    let badge: ChannelBadge.Look?
    let detail: String
    var strong = false
    let last: Bool
    let tap: () -> Void

    var body: some View {
        Button(action: tap) {
            HStack(alignment: .top, spacing: 10.7) {
                TaskMark(plan: plan)
                    .frame(width: 36, height: 36)
                    .padding(.top, 15)
                VStack(alignment: .leading, spacing: 4) {
                    Text(plan.title.isEmpty ? "New task" : plan.title)
                        .typeStyle(strong ? Typography.headline : Typography.bodyLarge)
                        .foregroundStyle(Theme.textPrimary)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        if let badge { ChannelBadge(look: badge) }
                        Text(detail)
                            .typeStyle(strong ? Typography.footnoteEmphasis : Typography.footnote)
                            .foregroundStyle(strong ? Theme.accentBright : Theme.textSecondary)
                            .lineLimit(2)
                    }
                }
                .padding(.vertical, 13)
                Spacer(minLength: 8)
                Image(systemName: "chevron.right")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(Theme.iconTertiary)
                    .frame(maxHeight: .infinity)
            }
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
        .buttonStyle(TaskRowPress())
        .accessibilityIdentifier("task-\(plan.id)")
    }
}

private struct TaskRowPress: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.background(configuration.isPressed ? Theme.rowPressed : .clear)
    }
}

/// The mark left of a row, by group: the accent ring (needs him), a turning
/// ring (running), a clock or pause (scheduled), a check or × (finished).
struct TaskMark: View {
    let plan: Plan
    @State private var turn = false

    var body: some View {
        ZStack {
            switch TaskBoard.group(plan) {
            case .needsYou: TaskRing(color: Theme.accent).frame(width: 21, height: 21)
            case .running:
                TaskRing(color: Theme.textSecondary)
                    .frame(width: 21, height: 21)
                    .rotationEffect(.degrees(turn ? 360 : 0))
                    .animation(.linear(duration: 1.4).repeatForever(autoreverses: false), value: turn)
                    .onAppear { turn = true }
            case .scheduled:
                Image(systemName: plan.paused ? "pause.circle" : "clock")
                    .font(.system(size: 19, weight: .regular))
                    .foregroundStyle(Theme.iconTertiary)
            case .finished:
                let failed = ["failed", "cancelled"].contains(plan.latestRun?.status ?? "")
                Image(systemName: failed ? "xmark.circle.fill" : "checkmark.circle.fill")
                    .font(.system(size: 19))
                    .symbolRenderingMode(.palette)
                    .foregroundStyle(Theme.cardSystem, failed ? Theme.danger : Theme.iconTertiary)
            }
        }
        .accessibilityHidden(true)
    }
}

/// An open ring (tasks.md §2.1): a 2 pt arc clockwise from 12 o'clock for
/// ≈310°. `track`: over a dim full ring (a step running on the task page).
struct TaskRing: View {
    let color: Color
    var lineWidth: CGFloat = 2
    var track = false

    var body: some View {
        ZStack {
            if track { Circle().stroke(color.opacity(0.22), lineWidth: lineWidth) }
            Circle().trim(from: 0, to: 0.86)
                .stroke(color, style: StrokeStyle(lineWidth: lineWidth, lineCap: .round))
                .rotationEffect(.degrees(-90))
        }
        .padding(lineWidth / 2)
    }
}
