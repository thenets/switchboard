import SwiftUI

// OWNER: agent "tasks" (docs/duet-ui.md). The Tasks tab and task pages.
//
// Real channel tasks and schedules, sorted into the reference recording's
// sections (TaskBoard.build); a section with nothing in it is hidden.
// SB_SAMPLE_TASKS=1 shows the recording's sample rows instead (for
// screenshots), as SB_SAMPLE_SESSIONS and SB_SAMPLE_CHANNELS do.

// MARK: - Model

enum TaskSection: String, CaseIterable, Hashable, Sendable {
    case important, suggested, canWait, scheduled, resolved

    var title: String {
        switch self {
        case .important: "Important"
        case .suggested: "Suggested"
        case .canWait: "Can wait"
        case .scheduled: "Scheduled"
        case .resolved: "Resolved"
        }
    }

    /// Open when the tab first shows (as in the recording).
    var startsOpen: Bool { self != .canWait && self != .resolved }
}

/// The icon left of a row.
enum TaskMark: Hashable, Sendable {
    case ready      // green ring: done its part, yours to look at
    case needsYou   // accent ring: waits on Luiz
    case working    // turning ring
    case idle       // dashed ring
    case suggestion // light bulb
    case scheduled  // clock
    case paused     // a paused schedule
    case done       // grey check
    case failed     // red ×
}

enum StatusTone: Hashable, Sendable { case green, accent, plain, red }

/// A small document drawn as the row's preview.
struct DocThumb: Hashable, Sendable {
    let title: String
    let lead: String
    let heading: String
    let bullet: String
}

struct TaskItem: Identifiable, Hashable, Sendable {
    let id: String
    let section: TaskSection
    let title: String
    /// Coloured first part of the subtitle ("Ready for review"), if any.
    var status: String? = nil
    var tone: StatusTone = .plain
    var detail: String = ""
    var time: String = ""
    let mark: TaskMark
    var thumb: DocThumb? = nil
    /// "#infra" under a schedule.
    var channelTag: String? = nil
    var channelID: String? = nil
    var isSample = false
    /// The real task behind it, if any.
    var task: TabTask? = nil
    /// When it last moved (ended, else started, else queued): the sort key.
    var at: Date? = nil
    /// A Scheduled row's schedule (its menu acts on it) and whether it is paused.
    var scheduleID: String? = nil
    var paused = false
    /// The channel's worker agent ("What opencode is doing").
    var agent: String? = nil

    var statusColor: Color {
        switch tone {
        case .green: TaskColors.green
        case .accent: Theme.accent
        case .red: TaskColors.red
        case .plain: Theme.textSecondary
        }
    }
}

/// The tab's colours, all foundations tokens (tasks.md §3).
enum TaskColors {
    static let green = Theme.success
    static let red = Theme.danger
    static let sheet = Theme.sheet
    static let faint = Theme.textTertiary
    static let header = Theme.textSecondary
}

/// A channel task with the fields the tab needs (the server's Task).
struct TabTask: Decodable, Hashable, Sendable {
    let id: String
    let session: String
    let text: String
    let status: String
    var reply: String? = nil
    var note: String? = nil
    var channel: String? = nil
    var origin: String? = nil
    var route: String? = nil
    var created: String? = nil
    var started: String? = nil
    var ended: String? = nil
    /// Luiz marked it resolved (the task page's checkmark).
    var resolved: Bool? = nil
}

/// A schedule with its next run (the server's Schedule).
struct TabSchedule: Decodable, Hashable, Sendable {
    let id: String
    let channel: String
    let text: String
    var every: String? = nil
    var on: String? = nil
    var next_run: String? = nil
    var paused: Bool? = nil
}

extension API {
    /// Every channel's tasks, newest first.
    func tabTasks() async throws -> [TabTask] {
        let list: [TabTask]? = try await call("GET", "/tasks?channel=all")
        return list ?? []
    }

    /// Marks a task resolved: it moves to the Resolved section.
    func resolveTask(_ id: String) async throws {
        let _: TabTask = try await call("POST", "/tasks/\(id)/resolve")
    }

    func tabSchedules() async throws -> [TabSchedule] {
        let list: [TabSchedule]? = try await call("GET", "/schedules")
        return list ?? []
    }

    func tabTask(_ id: String) async throws -> TabTask {
        try await call("GET", "/tasks/\(id)")
    }

    /// The Scheduled row's menu (tasks.md §9.1).
    func pauseSchedule(_ id: String) async throws {
        let _: TabSchedule = try await call("POST", "/schedules/\(id)/pause")
    }

    func resumeSchedule(_ id: String) async throws {
        let _: TabSchedule = try await call("POST", "/schedules/\(id)/resume")
    }

    func deleteSchedule(_ id: String) async throws {
        let _: [String: Bool] = try await call("DELETE", "/schedules/\(id)")
    }
}

// MARK: - Sorting into sections

enum TaskBoard {
    /// Real tasks and schedules into sections, or only the recording's
    /// samples when `sampleOnly` (SB_SAMPLE_TASKS=1). A section with
    /// nothing in it is left out.
    static func build(tasks: [TabTask], schedules: [TabSchedule], channelNames: [String: String],
                      now: Date = Date(), sampleOnly: Bool = false) -> [TaskSection: [TaskItem]] {
        if sampleOnly { return Dictionary(grouping: TaskSamples.rows, by: \.section) }
        var out: [TaskSection: [TaskItem]] = [:]
        for t in tasks {
            let item = self.item(for: t, channelNames: channelNames, now: now)
            out[item.section, default: []].append(item)
        }
        for s in schedules {
            out[.scheduled, default: []].append(item(for: s, channelNames: channelNames, now: now))
        }
        return out
    }

    /// Newest first (the server's order) or oldest first, by when each row
    /// last moved; rows without a time (schedules) keep their place
    /// after the timed ones.
    static func sorted(_ list: [TaskItem], newestFirst: Bool) -> [TaskItem] {
        list.enumerated().sorted { a, b in
            switch (a.element.at, b.element.at) {
            case let (x?, y?) where x != y: return newestFirst ? x > y : x < y
            case (_?, nil): return true
            case (nil, _?): return false
            default: return a.offset < b.offset
            }
        }.map(\.element)
    }

    /// What the search field matches: the title and the subtitle (status,
    /// detail and channel tag), case and accents ignored.
    static func matches(_ item: TaskItem, _ query: String) -> Bool {
        let q = query.trimmingCharacters(in: .whitespaces)
        if q.isEmpty { return true }
        let hay = [item.title, item.status ?? "", item.detail, item.channelTag ?? ""].joined(separator: " ")
        return hay.range(of: q, options: [.caseInsensitive, .diacriticInsensitive]) != nil
    }

    static func section(forStatus status: String) -> TaskSection {
        switch status {
        case "waiting", "input", "needs_input": .important
        case "running", "busy", "starting": .canWait
        case "queued": .suggested
        default: .resolved // done, failed, lost
        }
    }

    static func item(for t: TabTask, channelNames: [String: String], now: Date) -> TaskItem {
        let section = t.resolved == true ? .resolved : section(forStatus: t.status)
        let lines = t.text.split(separator: "\n", omittingEmptySubsequences: true)
        let title = lines.first.map(String.init) ?? t.text
        let said = (t.reply ?? t.note ?? "").split(separator: "\n").first.map(String.init) ?? ""
        let chan = t.channel.flatMap { channelNames[$0] }.map { "#" + $0 }
        let when = ServerTime.parse(t.ended) ?? ServerTime.parse(t.started) ?? ServerTime.parse(t.created)
        var item = TaskItem(id: t.id, section: section, title: title,
                            time: when.map { shortAge($0, now: now) } ?? "", mark: .idle,
                            channelID: t.channel, task: t, at: when)
        switch t.status {
        case "waiting", "input", "needs_input":
            item = with(item, mark: .needsYou, status: "Needs input", tone: .accent, detail: said.isEmpty ? (chan ?? "") : said)
        case "running", "busy", "starting":
            item = with(item, mark: .working, status: "Working", tone: .plain, detail: chan ?? "")
        case "queued":
            item = with(item, mark: .suggestion, status: nil, tone: .plain,
                        detail: lines.dropFirst().first.map(String.init) ?? t.route ?? chan ?? "Waiting to start")
        case "done":
            item = with(item, mark: .done, status: "Done", tone: .green, detail: said)
        default:
            item = with(item, mark: .failed, status: t.status == "lost" ? "Lost" : "Failed", tone: .red, detail: said)
        }
        return item
    }

    static func item(for s: TabSchedule, channelNames: [String: String], now: Date) -> TaskItem {
        let name = channelNames[s.channel] ?? s.channel
        var when = s.every.map { "Every " + humanDuration($0) } ?? (s.on ?? "")
        if s.paused == true {
            when += " · paused"
        } else if let next = ServerTime.parse(s.next_run) {
            when += " · next run " + nextRunText(next, now: now)
        }
        return TaskItem(id: "sched-" + s.id, section: .scheduled, title: "\(name): \(s.text)",
                        detail: when, mark: .scheduled, channelTag: "#" + name, channelID: s.channel,
                        scheduleID: s.id, paused: s.paused == true)
    }

    /// A Scheduled row paused or resumed on the phone (samples).
    static func pausing(_ i: TaskItem, _ pause: Bool) -> TaskItem {
        var i = i
        i.paused = pause
        let cadence = i.detail.components(separatedBy: " · ").first ?? i.detail
        i.detail = pause ? cadence + " · paused" : cadence
        return i
    }

    private static func with(_ i: TaskItem, mark: TaskMark, status: String?, tone: StatusTone, detail: String) -> TaskItem {
        var i = i
        i = TaskItem(id: i.id, section: i.section, title: i.title, status: status, tone: tone, detail: detail,
                     time: i.time, mark: mark, thumb: i.thumb, channelTag: i.channelTag, channelID: i.channelID,
                     isSample: i.isSample, task: i.task, at: i.at, scheduleID: i.scheduleID, paused: i.paused,
                     agent: i.agent)
        return i
    }

    /// "now", "12m", "8h", "3d".
    static func shortAge(_ date: Date, now: Date) -> String {
        let s = max(0, now.timeIntervalSince(date))
        if s < 60 { return "now" }
        if s < 3600 { return "\(Int(s / 60))m" }
        if s < 86400 { return "\(Int(s / 3600))h" }
        return "\(Int(s / 86400))d"
    }

    /// Go's "6h0m0s" → "6 hours"; "30m0s" → "30 minutes".
    static func humanDuration(_ go: String) -> String {
        var h = 0, m = 0, num = ""
        for c in go {
            if c.isNumber { num.append(c); continue }
            if c == "h" { h = Int(num) ?? 0 }
            if c == "m" { m = Int(num) ?? 0 }
            num = ""
        }
        if h > 0 && m == 0 { return h == 1 ? "hour" : "\(h) hours" }
        if h == 0 && m > 0 { return "\(m) minutes" }
        if h > 0 { return "\(h) h \(m) min" }
        return go
    }

    static func nextRunText(_ d: Date, now: Date) -> String {
        let cal = Calendar.current
        let time = d.formatted(.dateTime.hour(.twoDigits(amPM: .omitted)).minute(.twoDigits))
        if cal.isDate(d, inSameDayAs: now) { return "today at \(time)" }
        if let tomorrow = cal.date(byAdding: .day, value: 1, to: now), cal.isDate(d, inSameDayAs: tomorrow) {
            return "tomorrow at \(time)"
        }
        return d.formatted(.dateTime.month(.abbreviated).day()) + " at \(time)"
    }
}

// MARK: - Sample rows (the recording's)

enum TaskSamples {
    static let runbook = DocThumb(
        title: "Stalwart v1 cleanup runbook (TN-445)",
        lead: "Prepared Dec 11, 2026. Nothing has been run, deleted or changed. Every command below runs on portainer.lan (./infra ssh portainer.lan), with no YubiKey needed.",
        heading: "Where v1 stands",
        bullet: "Live since: v1.2.4 went healthy on 2026-12-09 at 08:05 UTC (05:05 BRT). Seven green days end on 2026-12-16 at 08:05")

    static let rows: [TaskItem] = [
        TaskItem(id: "sample-mcp", section: .important, title: "Build a hosted web version of the DedForge MCP server",
                 status: "Ready for review", tone: .green,
                 detail: "Forge is back up, and turning on MCP OAuth in Instance settings is yours to do",
                 time: "8h", mark: .ready, channelTag: "#dednets", isSample: true),
        TaskItem(id: "sample-stalwart", section: .important, title: "Prepare the Stalwart old store cleanup",
                 status: "Ready for review", tone: .green,
                 detail: "TN-445 shows the old Stalwart store still mounted on portainer",
                 time: "17h", mark: .ready, thumb: runbook, channelTag: "#infra", isSample: true),
        TaskItem(id: "sample-backups", section: .suggested, title: "Get the stopped backups running again",
                 detail: "AtreoNova's off-site copy hasn't run since Dec 8", mark: .suggestion, isSample: true),
        TaskItem(id: "sample-synology", section: .suggested, title: "Renew the Synology certificate before it lapses",
                 detail: "The Synology's cloud certificate expires in 5 days", mark: .suggestion, isSample: true),
        TaskItem(id: "sample-yubikey", section: .suggested, title: "Prepare the YubiKey secret rotation",
                 detail: "Pocket ID and Stalwart secrets still need new keys", mark: .suggestion, isSample: true),
        TaskItem(id: "sample-docker", section: .suggested, title: "Clear old images off the sandbox",
                 detail: "The sandbox disk is 87% full", mark: .suggestion, isSample: true),
        TaskItem(id: "sample-uptime", section: .canWait, title: "Write the November uptime report",
                 status: "Working", detail: "#dednets", time: "2h", mark: .working, isSample: true),
        TaskItem(id: "sample-health", section: .scheduled, title: "infra: health check every 6 hours",
                 detail: "Every 6 hours · next run today at 06:38", mark: .scheduled, channelTag: "#infra",
                 isSample: true, scheduleID: "sample-health"),
        TaskItem(id: "sample-registry", section: .resolved, title: "Fix the forge image registry",
                 status: "Done", tone: .green, detail: "Forge came back on the new release at 6:51 AM",
                 time: "21h", mark: .done, isSample: true),
        TaskItem(id: "sample-immich", section: .resolved, title: "Clean Immich's old thumbnails",
                 status: "Done", tone: .green, detail: "412 GB freed on the NAS", time: "1d", mark: .done,
                 isSample: true),
    ]

    static var forced: Bool { ProcessInfo.processInfo.environment["SB_SAMPLE_TASKS"] == "1" }
}

// MARK: - The tab

struct TasksTab: View {
    let api: API

    @State private var sections: [TaskSection: [TaskItem]] = TaskBoard.build(
        tasks: [], schedules: [], channelNames: [:], sampleOnly: TaskSamples.forced)
    /// The first answer came (the empty state waits for it).
    @State private var loaded = TaskSamples.forced
    @State private var newestFirst = true
    /// "Dictate a task": the words fill the field (tasks.md §9.3).
    @State private var voice = Voice()
    @State private var wave = WaveSamples()
    @State private var beforeDictation = ""
    /// Some of the draft came from the mic: it goes as voice.
    @State private var dictated = false
    @State private var channels: [Channel] = []
    @State private var filter: String? = nil // channel id
    @State private var open: Set<TaskSection> = Set(TaskSection.allCases.filter(\.startsOpen))
    @State private var showAllSuggested = false
    @State private var searching = false
    @State private var query = ""
    @State private var draft = ""
    @State private var opened: TaskItem?
    /// The schedule whose Delete… waits for a yes.
    @State private var deleting: TaskItem?
    @FocusState private var searchFocus: Bool
    @FocusState private var draftFocus: Bool
    @Namespace private var zoom

    private var listening: Bool { voice.state == .listening }

    var body: some View {
        ZStack(alignment: .bottom) {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    header
                    if isEmpty {
                        TasksEmptyState { draftFocus = true }
                            .padding(.horizontal, Theme.marginScreen)
                            .padding(.top, 20)
                            .transition(.opacity)
                    }
                    ForEach(TaskSection.allCases, id: \.self) { s in
                        // Nothing in it (or nothing the search finds): no header.
                        if !rows(s).isEmpty { section(s) }
                    }
                    Color.clear.frame(height: 110)
                }
            }
            .scrollIndicators(.hidden)
            .scrollsUnderTopBarOnly()
            .scrollDismissesKeyboard(.immediately)
            addBar
        }
        .background(Theme.bg)
        .navigationDestination(item: $opened) { item in
            TaskPage(api: api, item: item)
                .navigationTransition(.zoom(sourceID: item.id, in: zoom))
        }
        .confirmationDialog("Delete this schedule?", isPresented: Binding(
            get: { deleting != nil }, set: { if !$0 { deleting = nil } }), titleVisibility: .visible,
                            presenting: deleting) { item in
            Button("Delete schedule", role: .destructive) { Task { await scheduleAction(item, .delete) } }
            Button("Cancel", role: .cancel) {}
        } message: { item in
            Text(item.title)
        }
        .task {
            await poll(every: 5) { await load() }
        }
        .onAppear { voice.onPause = { Task { await finishDictation() } } }
        .onDisappear { if voice.state == .listening { Task { _ = await voice.stopListening() } } }
        .onChange(of: voice.transcript) { _, said in
            if voice.state == .listening, !said.isEmpty {
                wave.kick()
                draft = join(beforeDictation, said)
                dictated = true
            }
        }
        .onChange(of: draft) { _, now in if now.isEmpty { dictated = false } }
        .accessibilityIdentifier("tasksTab")
    }

    /// No task at all in the chosen channel (not a search that finds none).
    private var isEmpty: Bool {
        loaded && query.trimmingCharacters(in: .whitespaces).isEmpty
            && TaskSection.allCases.allSatisfy { rows($0).isEmpty }
    }

    // MARK: Header

    private var header: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 0) {
                Menu {
                    Button { withAnimation(Motion.list.animation) { filter = nil } } label: {
                        if filter == nil { Label("All channels", systemImage: "checkmark") } else { Text("All channels") }
                    }
                    ForEach(channelChoices, id: \.id) { c in
                        Button { withAnimation(Motion.list.animation) { filter = c.id } } label: {
                            if filter == c.id { Label(c.name, systemImage: "checkmark") } else { Text(c.name) }
                        }
                    }
                } label: {
                    HStack(spacing: 0) {
                        if let look = filterLook {
                            SidebarGlyph(icon: look.icon, color: Color(sidebarHex: look.color), size: 15)
                                .padding(.trailing, 7)
                        }
                        Text(filterName)
                            .typeStyle(Typography.titleMedium)
                            .foregroundStyle(Theme.textPrimary)
                            .lineLimit(1)
                        TaskChevron(open: true)
                            .foregroundStyle(Theme.textPrimary)
                            .padding(.leading, filterLook == nil ? 8 : 11.7)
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
                Menu {
                    // tasks.md §9.2: the order with the system ✓, then the sections.
                    Picker("Sort", selection: Binding(
                        get: { newestFirst },
                        set: { v in withAnimation(Motion.list.animation) { newestFirst = v } })) {
                        Text("Newest first").tag(true)
                        Text("Oldest first").tag(false)
                    }
                    .pickerStyle(.inline)
                    Section {
                        Button { withAnimation(Motion.list.animation) { open = Set(TaskSection.allCases) } } label: {
                            Label("Open all sections", systemImage: "chevron.down")
                        }
                        Button { withAnimation(Motion.list.animation) { open = [] } } label: {
                            Label("Close all sections", systemImage: "chevron.right")
                        }
                    }
                } label: {
                    Image(systemName: "line.3.horizontal.decrease")
                        .font(.system(size: 15, weight: .regular))
                        .frame(width: 44, height: 44)
                }
                .accessibilityLabel("Sort and show")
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
                .modifier(TaskGlass(shape: Capsule(), fill: Theme.glassField))
                .padding(.horizontal, Theme.marginScreen)
                .transition(.opacity)
            }
        }
        .padding(.top, 19)
    }

    private var filterName: String {
        guard let filter else { return "All channels" }
        return channelChoices.first { $0.id == filter }?.name ?? "All channels"
    }

    /// The chosen channel's icon and colour (none for All channels).
    private var filterLook: SidebarLook? {
        guard let filter, let c = channels.first(where: { $0.id == filter }) else {
            if filter != nil, TaskSamples.forced { return SidebarLook(icon: "check", color: "9589E7") }
            return nil
        }
        return SidebarStore.look(c)
    }

    private var channelChoices: [(id: String, name: String)] {
        let live = channels.filter { !$0.isArchived && !$0.isPending }
        if !live.isEmpty || !TaskSamples.forced { return live.map { ($0.id, SidebarStore.title($0)) } }
        return [("sample-infra", "infra"), ("sample-dednets", "dednets"), ("sample-switchboard", "switchboard")]
    }

    // MARK: Sections

    private func rows(_ s: TaskSection) -> [TaskItem] {
        var list = sections[s] ?? []
        if let filter {
            let name = channelChoices.first { $0.id == filter }?.name
            list = list.filter { $0.channelID == filter || (name != nil && $0.channelTag == "#" + name!) }
        }
        list = list.filter { TaskBoard.matches($0, query) }
        return TaskBoard.sorted(list, newestFirst: newestFirst)
    }

    @ViewBuilder
    private func section(_ s: TaskSection) -> some View {
        let list = rows(s)
        let isOpen = open.contains(s)
        VStack(alignment: .leading, spacing: 0) {
            Button {
                withAnimation(Motion.list.animation) {
                    if isOpen { open.remove(s) } else { open.insert(s) }
                }
            } label: {
                HStack(spacing: 10) {
                    Text("\(s.title) · \(list.count)")
                        .typeStyle(Typography.sectionLabel)
                    TaskChevron(open: isOpen)
                }
                .foregroundStyle(Theme.textSecondary)
                .padding(.leading, 17.3).padding(.trailing, Theme.marginScreen)
                .frame(height: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("section-\(s.rawValue)")
            if isOpen {
                let limit = (s == .suggested && !showAllSuggested) ? 3 : list.count
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(list.prefix(limit)) { item in
                        rowView(item)
                            .transition(.opacity.animation(.easeOut(duration: Motion.listInsertFade)))
                    }
                    if list.count > limit {
                        Button {
                            withAnimation(Motion.list.animation) { showAllSuggested = true }
                        } label: {
                            Text("Show \(list.count - limit) more")
                                .typeStyle(Typography.body)
                                .foregroundStyle(Theme.textTertiary)
                                .padding(.leading, 50.7)
                                .frame(height: 44)
                        }
                        .buttonStyle(.plain)
                        .padding(.top, 6)
                    }
                }
                .padding(.top, 2)
                .padding(.bottom, 6)
                .transition(.opacity.animation(.easeOut(duration: Motion.listInsertFade)))
            }
        }
        .padding(.top, s == .important ? 8 : 10)
        .clipped()
    }

    /// A schedule's row is its menu (tasks.md §9.1); any other row zooms
    /// into its page.
    @ViewBuilder
    private func rowView(_ item: TaskItem) -> some View {
        if item.section == .scheduled {
            Menu {
                scheduleMenu(item)
            } label: {
                TaskRow(item: item)
            }
            .buttonStyle(.plain)
            .contextMenu { scheduleMenu(item) }
            .accessibilityIdentifier("schedule-\(item.id)")
        } else {
            TaskRow(item: item) { opened = item }
                .matchedTransitionSource(id: item.id, in: zoom)
                .onTapGesture { opened = item }
        }
    }

    @ViewBuilder
    private func scheduleMenu(_ item: TaskItem) -> some View {
        Section(item.detail.components(separatedBy: " · ").first ?? item.title) {
            if item.paused {
                Button { Task { await scheduleAction(item, .resume) } } label: {
                    Label("Resume", systemImage: "play")
                }
            } else {
                Button { Task { await scheduleAction(item, .pause) } } label: {
                    Label("Pause", systemImage: "pause")
                }
            }
            Button(role: .destructive) { deleting = item } label: {
                Label("Delete…", systemImage: "trash")
            }
        }
    }

    enum ScheduleAction { case pause, resume, delete }

    /// Pause, Resume or Delete on the server, then reload; a sample acts on
    /// the phone only.
    private func scheduleAction(_ item: TaskItem, _ action: ScheduleAction) async {
        if item.isSample {
            withAnimation(Motion.list.animation) {
                var list = sections[.scheduled] ?? []
                if action == .delete {
                    list.removeAll { $0.id == item.id }
                } else if let i = list.firstIndex(where: { $0.id == item.id }) {
                    list[i] = TaskBoard.pausing(list[i], action == .pause)
                }
                sections[.scheduled] = list
            }
            return
        }
        guard let id = item.scheduleID else { return }
        do {
            switch action {
            case .pause: try await api.pauseSchedule(id)
            case .resume: try await api.resumeSchedule(id)
            case .delete: try await api.deleteSchedule(id)
            }
        } catch { return }
        await load()
    }

    // MARK: Add a task

    private var addBar: some View {
        VStack(spacing: 0) {
            LinearGradient(colors: [Theme.bg.opacity(0), Theme.bg], startPoint: .top, endPoint: .bottom)
                .frame(height: 28)
                .allowsHitTesting(false)
            HStack(spacing: 8) {
                TextField("", text: $draft, prompt: Text(listening ? "Listening…" : "Add a task…")
                    .foregroundStyle(Theme.textPlaceholder))
                    .typeStyle(Typography.bodyLarge)
                    .foregroundStyle(listening ? Theme.textDictating : Theme.textPrimary)
                    .animation(Motion.fade, value: listening)
                    .focused($draftFocus)
                    .submitLabel(.send)
                    .onSubmit { Task { await addTask() } }
                    .padding(.leading, 21.7)
                    .accessibilityIdentifier("addTaskField")
                if listening {
                    DictationWave(samples: wave, live: true)
                        .frame(width: 56, height: 28)
                        .clipped()
                        .transition(.opacity)
                }
                Button { Task { await dictate() } } label: {
                    Image(systemName: listening ? "stop.fill" : "mic")
                        .font(.system(size: listening ? 13 : 16, weight: .medium))
                        .contentTransition(.symbolEffect(.replace))
                        .foregroundStyle(Theme.iconOnLight)
                        .frame(width: Theme.sizeSmallButton, height: Theme.sizeSmallButton)
                        .background(Theme.onLight, in: Circle())
                }
                .accessibilityLabel(listening ? "Stop dictating" : "Dictate a task")
                .accessibilityIdentifier("dictateTask")
                .padding(.trailing, 8)
            }
            .frame(height: Theme.sizeComposer)
            .modifier(TaskGlass(shape: Capsule(), fill: Theme.glassField))
            .animation(Motion.morph.animation, value: listening)
            .padding(.horizontal, Theme.marginScreen)
            .padding(.bottom, Theme.gapComposerTab)
        }
    }

    /// Queues the task on the chosen channel. With "All channels" there is
    /// nowhere to send it yet: it stays in the field.
    private func addTask() async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, let filter, channels.contains(where: { $0.id == filter }) else { return }
        do {
            try await api.sendChannel(filter, text: text, voice: dictated)
            draft = ""
            dictated = false
            await load()
        } catch {}
    }

    /// The mic: listens, the words fill the field; a pause (or ■) stops
    /// it, and what was heard stays there to send.
    private func dictate() async {
        if voice.state == .listening { return await finishDictation() }
        guard voice.state == .idle else { return }
        draftFocus = false
        beforeDictation = draft
        wave.reset()
        wave.level = voice.level
        await voice.startListening()
    }

    private func finishDictation() async {
        let said = await voice.stopListening()
        if !said.isEmpty {
            draft = join(beforeDictation, said)
            dictated = true
        }
    }

    private func join(_ a: String, _ b: String) -> String {
        a.isEmpty ? b : a.hasSuffix(" ") ? a + b : a + " " + b
    }

    private func load() async {
        if TaskSamples.forced { return }
        async let t = api.tabTasks()
        async let s = api.tabSchedules()
        async let c = api.channels()
        let chans = (try? await c) ?? channels
        let names = Dictionary(chans.map { ($0.id, $0.name) }, uniquingKeysWith: { a, _ in a })
        let agents = Dictionary(chans.map { ($0.id, $0.agent) }, uniquingKeysWith: { a, _ in a })
        var built = TaskBoard.build(tasks: (try? await t) ?? [], schedules: (try? await s) ?? [],
                                    channelNames: names)
        for (k, list) in built {
            built[k] = list.map { i in var i = i; i.agent = i.channelID.flatMap { agents[$0] }; return i }
        }
        withAnimation(Motion.list.animation) {
            channels = chans
            sections = built
            loaded = true
        }
    }
}

/// The 9 × 5 chevron of the section headers and the filter (⌄ open, › closed).
struct TaskChevron: View {
    let open: Bool

    var body: some View {
        Image(systemName: "chevron.down")
            .font(.system(size: 9, weight: .medium))
            .frame(width: 9, height: 9)
            .rotationEffect(.degrees(open ? 0 : -90))
            .accessibilityHidden(true)
    }
}

/// Liquid Glass on iOS 26 (interactive: it grows when pressed,
/// `motion.press`); the glass fill before it.
struct TaskGlass<S: Shape>: ViewModifier {
    let shape: S
    var fill: Color = Theme.glassFill

    func body(content: Content) -> some View {
        if #available(iOS 26.0, *) {
            content.glassEffect(.regular.interactive(), in: shape)
        } else {
            content.background(fill, in: shape)
        }
    }
}

/// No tasks (tasks.md §2.1b): a dashed box, our own drawing, the copy and
/// an outline "Add a task" button that focuses the field.
struct TasksEmptyState: View {
    let add: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            EmptyTasksSketch()
                .frame(width: 43.7, height: 54.3)
                .padding(.top, 24.3)
            Text("No tasks yet")
                .typeStyle(Typography.bodyLarge)
                .foregroundStyle(Theme.textPrimary)
                .padding(.top, 13.3)
            Text("Tasks Switchboard takes on for you will show up here.")
                .typeStyle(Typography.subhead)
                .foregroundStyle(Theme.textSecondary)
                .multilineTextAlignment(.center)
                .padding(.top, 6)
                .padding(.horizontal, Theme.marginScreen)
            Button(action: add) {
                Text("Add a task")
                    .typeStyle(Typography.bodyStrong)
                    .foregroundStyle(Theme.textPrimary)
                    .padding(.horizontal, 20)
                    .frame(height: 43.3)
                    .overlay(Capsule().strokeBorder(Theme.chipStroke, lineWidth: 1))
                    .contentShape(Capsule())
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("emptyAddTask")
            .padding(.top, 13.3)
            .padding(.bottom, 19.3)
        }
        .frame(maxWidth: .infinity)
        .overlay(
            RoundedRectangle(cornerRadius: Theme.radiusHint, style: .continuous)
                .strokeBorder(Theme.dashedRingOnBg, style: StrokeStyle(lineWidth: 1, dash: Theme.dashedRingDash)))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("tasksEmpty")
    }
}

/// A sheet of paper with three bullets and a flag, drawn by hand (our own
/// drawing; strokes a little uneven, like a marker).
struct EmptyTasksSketch: View {
    var body: some View {
        Canvas { g, size in
            let w = size.width, h = size.height
            let ink = GraphicsContext.Shading.color(Theme.textPrimary)
            let line = StrokeStyle(lineWidth: 1.2, lineCap: .round, lineJoin: .round)
            // The page, its corners a touch off square.
            var page = Path()
            page.move(to: CGPoint(x: w * 0.06, y: h * 0.14))
            page.addQuadCurve(to: CGPoint(x: w * 0.74, y: h * 0.12), control: CGPoint(x: w * 0.4, y: h * 0.11))
            page.addQuadCurve(to: CGPoint(x: w * 0.77, y: h * 0.97), control: CGPoint(x: w * 0.78, y: h * 0.55))
            page.addQuadCurve(to: CGPoint(x: w * 0.05, y: h * 0.96), control: CGPoint(x: w * 0.42, y: h * 0.99))
            page.addQuadCurve(to: CGPoint(x: w * 0.06, y: h * 0.14), control: CGPoint(x: w * 0.03, y: h * 0.55))
            g.stroke(page, with: ink, style: line)
            // Three bullets and their lines.
            for (i, len) in [0.42, 0.34, 0.38].enumerated() {
                let y = h * (0.36 + 0.2 * CGFloat(i))
                g.fill(Path(ellipseIn: CGRect(x: w * 0.17 - 1.6, y: y - 1.6, width: 3.2, height: 3.2)), with: ink)
                var l = Path()
                l.move(to: CGPoint(x: w * 0.27, y: y))
                l.addQuadCurve(to: CGPoint(x: w * (0.27 + len), y: y + 0.6), control: CGPoint(x: w * (0.27 + len / 2), y: y - 0.8))
                g.stroke(l, with: ink, style: line)
            }
            // The flag at the top right corner: a pole and a filled pennant.
            var pole = Path()
            pole.move(to: CGPoint(x: w * 0.74, y: h * 0.17))
            pole.addLine(to: CGPoint(x: w * 0.76, y: h * 0.01))
            g.stroke(pole, with: ink, style: line)
            var flag = Path()
            flag.move(to: CGPoint(x: w * 0.76, y: h * 0.01))
            flag.addQuadCurve(to: CGPoint(x: w * 0.97, y: h * 0.06), control: CGPoint(x: w * 0.87, y: h * 0.0))
            flag.addLine(to: CGPoint(x: w * 0.75, y: h * 0.12))
            flag.closeSubpath()
            g.fill(flag, with: .color(Theme.chipStroke))
            g.stroke(flag, with: ink, style: line)
        }
        .accessibilityHidden(true)
    }
}

// MARK: - A row

struct TaskRow: View {
    let item: TaskItem
    var start: () -> Void = {}

    var body: some View {
        HStack(alignment: .top, spacing: 0) {
            TaskMarkView(mark: item.paused ? .paused : item.mark)
                .frame(width: 21, height: 21)
                .padding(.leading, 16.3)
            VStack(alignment: .leading, spacing: 4) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    FadeText(text: Text(item.title).font(Typography.bodyEmphasis.font).foregroundStyle(Theme.textPrimary))
                    if !item.time.isEmpty {
                        Text(item.time)
                            .typeStyle(Typography.subhead)
                            .foregroundStyle(Theme.textTertiary)
                            .fixedSize()
                    }
                }
                HStack(spacing: 0) {
                    FadeText(text: subtitle)
                    if let tag = item.channelTag, item.section == .scheduled {
                        HStack(spacing: 6) {
                            Image(systemName: "checkmark.rectangle")
                                .font(.system(size: 9, weight: .regular))
                                .foregroundStyle(Theme.accentBright)
                            Text(tag).typeStyle(Typography.subhead).foregroundStyle(Theme.textSecondary)
                        }
                        .fixedSize()
                        .padding(.leading, 10)
                    }
                }
                if let thumb = item.thumb {
                    DocThumbView(doc: thumb)
                        .frame(width: 160, height: 90)
                        .background(alignment: .topLeading) {
                            ThreadLine()
                                .stroke(Theme.separatorStrong, lineWidth: Theme.separatorStrongWidth)
                                .frame(width: 24.5 - 4.3, height: 45 + 36)
                                .offset(x: -24.5, y: -36)
                        }
                        .padding(.top, 8)
                }
            }
            .padding(.leading, 14)
            if item.section == .suggested {
                Button(action: start) {
                    Text("Start")
                        .typeStyle(Typography.bodyStrong)
                        .foregroundStyle(Theme.textPrimary)
                        .frame(width: 63, height: 31)
                        .overlay(Capsule().strokeBorder(Theme.chipStroke, lineWidth: 1))
                        .contentShape(Capsule())
                }
                .buttonStyle(TaskOutlinePress())
                .padding(.leading, 20)
                .padding(.top, 5)
                .accessibilityIdentifier("start-\(item.id)")
            }
        }
        .padding(.trailing, Theme.marginScreen)
        .padding(.vertical, 12)
        .contentShape(Rectangle())
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("taskRow-\(item.id)")
    }

    private var subtitle: Text {
        let rest = Text(item.detail).foregroundStyle(Theme.textSecondary)
        guard let status = item.status else { return rest.font(Typography.subhead.font) }
        let head = Text(status).foregroundStyle(item.statusColor)
        if item.detail.isEmpty { return head.font(Typography.subhead.font) }
        return Text("\(head)\(Text(" · ").foregroundStyle(Theme.textSecondary))\(rest)").font(Typography.subhead.font)
    }
}

/// An outline pill's press: the label dims to half while held (tasks.md §6.11).
struct TaskOutlinePress: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.opacity(configuration.isPressed ? 0.5 : 1)
    }
}

/// One line that fades out at the trailing edge instead of an ellipsis.
struct FadeText: View {
    let text: Text

    var body: some View {
        text
            .lineLimit(1)
            .fixedSize(horizontal: true, vertical: false)
            .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
            .clipped()
            .mask(
                LinearGradient(stops: [.init(color: .black, location: 0), .init(color: .black, location: 0.9),
                                       .init(color: .clear, location: 1)],
                               startPoint: .leading, endPoint: .trailing))
    }
}

/// From under the ring, down and round into the preview.
private struct ThreadLine: Shape {
    func path(in r: CGRect) -> Path {
        var p = Path()
        let x = r.minX + 0.5, radius: CGFloat = 8
        p.move(to: CGPoint(x: x, y: r.minY))
        p.addLine(to: CGPoint(x: x, y: r.maxY - radius))
        p.addQuadCurve(to: CGPoint(x: x + radius, y: r.maxY), control: CGPoint(x: x, y: r.maxY))
        p.addLine(to: CGPoint(x: r.maxX, y: r.maxY))
        return p
    }
}

struct TaskMarkView: View {
    let mark: TaskMark
    @State private var turn = false

    var body: some View {
        switch mark {
        case .ready: TaskRing(color: Theme.success)
        case .needsYou: TaskRing(color: Theme.accent)
        case .working:
            TaskRing(color: Theme.textSecondary)
                .rotationEffect(.degrees(turn ? 360 : 0))
                .animation(.linear(duration: 1.4).repeatForever(autoreverses: false), value: turn)
                .onAppear { turn = true }
        case .idle:
            Circle().stroke(Theme.iconTertiary, style: StrokeStyle(lineWidth: 1.5, dash: [2.2, 2.8]))
                .padding(2)
        case .suggestion:
            Image(systemName: "lightbulb").font(.system(size: 16, weight: .regular)).foregroundStyle(Theme.iconTertiary)
        case .scheduled:
            Image(systemName: "clock").font(.system(size: 18, weight: .regular)).foregroundStyle(Theme.iconTertiary)
        case .paused:
            Image(systemName: "pause.circle").font(.system(size: 18, weight: .regular)).foregroundStyle(Theme.iconTertiary)
        case .done:
            Image(systemName: "checkmark.circle.fill").font(.system(size: 18))
                .symbolRenderingMode(.palette)
                .foregroundStyle(Theme.bg, Theme.iconTertiary)
        case .failed:
            Image(systemName: "xmark.circle.fill").font(.system(size: 18))
                .symbolRenderingMode(.palette)
                .foregroundStyle(Theme.bg, Theme.danger)
        }
    }
}

/// The ready ring (tasks.md §2.1): a 2 pt arc clockwise from 12 o'clock
/// for ≈310°, the gap between about 10:20 and 12. Static.
struct TaskRing: View {
    let color: Color
    var lineWidth: CGFloat = 2
    /// Over a dim track (the task page's active step).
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

/// A white page with a serif heading: the document a task made.
struct DocThumbView: View {
    let doc: DocThumb

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(doc.title)
                .font(.system(size: 9.5, design: .serif))
                .foregroundStyle(.black)
                .lineLimit(2)
                .frame(width: 132, alignment: .leading)
            Text(doc.lead)
                .font(.system(size: 4.4))
                .foregroundStyle(Color.black.opacity(0.8))
                .lineLimit(3)
                .padding(.top, 3)
            Text(doc.heading)
                .font(.system(size: 7, design: .serif))
                .foregroundStyle(.black)
                .padding(.top, 6)
            HStack(alignment: .top, spacing: 2) {
                Text("•").font(.system(size: 4.4))
                Text(doc.bullet).font(.system(size: 4.4)).lineLimit(2)
            }
            .foregroundStyle(Color.black.opacity(0.8))
            .padding(.top, 3)
            .padding(.leading, 3)
            Spacer(minLength: 0)
        }
        .padding(.leading, 21).padding(.trailing, 10).padding(.top, 9)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(Color(white: 0.985))
        .clipShape(RoundedRectangle(cornerRadius: Theme.radiusThumb, style: .continuous))
    }
}

// MARK: - The task page

/// What a task page shows: the conversation and the detail sheet.
struct TaskStory {
    enum StepState { case done, current, pending }
    struct Step: Hashable { let text: String; var note: String? = nil; let state: StepState }
    struct Update: Hashable { let text: String; var date: String? = nil }

    let title: String
    let pillStatus: String
    let pillTone: StatusTone
    let summary: String
    let updated: String
    let steps: [Step]
    let updates: [Update]
    /// Reply cards; those from `newFrom` on come after the "New" line.
    let messages: [String]
    let newFrom: Int
    /// The worker's agent; nil: Switchboard itself.
    var agent: String? = nil

    /// "What opencode is doing", or Switchboard with no single worker.
    var doingHeader: String { "What \(agent.flatMap { $0.isEmpty ? nil : $0 } ?? "Switchboard") is doing" }

    static func of(_ item: TaskItem) -> TaskStory {
        var story = item.task.map { real(item, $0) } ?? sample(item)
        story.agent = item.agent
        return story
    }

    private static func real(_ item: TaskItem, _ t: TabTask) -> TaskStory {
        let reply = (t.reply ?? t.note ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let started = ServerTime.parse(t.started), ended = ServerTime.parse(t.ended)
        let created = ServerTime.parse(t.created)
        func stamp(_ d: Date?) -> String? { d.map { $0.formatted(.dateTime.weekday(.abbreviated).hour().minute()) } }
        let running = ["running", "busy", "starting", "waiting"].contains(t.status)
        let finished = ["done", "failed", "lost"].contains(t.status)
        var steps: [Step] = [
            Step(text: "Queue it" + (item.channelTag.map { " in \($0)" } ?? ""), note: stamp(created).map { "queued \($0)" },
                 state: .done),
            Step(text: "Work on it in a session", note: started == nil ? nil : "session \(t.session)",
                 state: finished ? .done : running ? .current : .pending),
        ]
        if t.status == "waiting" {
            steps.append(Step(text: "Wait for your answer", note: "the session asked something", state: .current))
        }
        steps.append(Step(text: "Report back", note: finished ? (t.status == "done" ? "done" : t.status) : nil,
                          state: finished ? .done : .pending))
        var updates: [Update] = []
        if let ended { updates.append(Update(text: t.status == "done" ? "Finished" : "Ended: \(t.status)", date: stamp(ended))) }
        if let started { updates.append(Update(text: "Started", date: stamp(started))) }
        if let route = t.route, !route.isEmpty { updates.append(Update(text: "Routed here: \(route)", date: stamp(created))) }
        updates.append(Update(text: "Asked: \(item.title)", date: stamp(created)))
        let paragraphs = reply.components(separatedBy: "\n\n").filter { !$0.isEmpty }
        return TaskStory(
            title: t.text, pillStatus: item.status ?? "Queued", pillTone: item.status == nil ? .plain : item.tone,
            summary: reply.isEmpty ? "Nothing reported yet." : (paragraphs.first ?? reply),
            updated: stamp(ended ?? started ?? created).map { "Last updated \($0)" } ?? "",
            steps: steps, updates: updates,
            messages: paragraphs.isEmpty ? [t.text] : paragraphs, newFrom: max(0, paragraphs.count - 1))
    }

    private static func sample(_ item: TaskItem) -> TaskStory {
        TaskStory(
            title: item.id == "sample-mcp" ? "Build a hosted web version of the DedForge MCP server" : item.title,
            pillStatus: item.status ?? "Idle", pillTone: item.status == nil ? .plain : item.tone,
            summary: "The hosted MCP server is built, merged and live on forge since Dec 11, after the sandbox session fixed the registry. MCP OAuth is still off, and the router DNS entry and nightly backups were also left open.",
            updated: "Last updated Fri, 19:24",
            steps: [
                Step(text: "Plan the hosted server with a planner session", note: "done in a separate sandbox session", state: .done),
                Step(text: "Build it with opencode on a branch", note: "merged into main as commit de37bcf", state: .done),
                Step(text: "Deploy it to forge", note: "live on the new release since 6:51 AM, after the registry fix", state: .done),
                Step(text: "Turn on MCP OAuth in Instance settings once forge is back: yours to do in forge", state: .current),
                Step(text: "Add the router DNS entry for the registry before the next deploy", state: .pending),
                Step(text: "Check the nightly backups, which the sandbox session says haven't run since Dec 8", state: .pending),
                Step(text: "Report the branch and what's left for your review", note: "replaced by the deploy and settings steps", state: .done),
            ],
            updates: [
                Update(text: "Forge is back up, and turning on MCP OAuth in Instance settings is yours to do"),
                Update(text: "In dednets, a forge OAuth change waits on your yes to push and redeploy forge", date: "Fri, 19:24"),
                Update(text: "Forge is back up on the new release; MCP OAuth is still off", date: "Fri, 10:24"),
                Update(text: "Checked Dec 11: forge back up at 6:51, OAuth still off, 4 decisions open", date: "Fri, 07:57"),
                Update(text: "Already built and merged; deploy failed and forge is down", date: "Fri, 06:47"),
                Update(text: "No work ran on this since 2:10 AM; asked Luiz whether to start now", date: "Fri, 06:46"),
            ],
            messages: [
                "Your other session on the sandbox planned it, built it, tested it and merged it as commit de37bcf. It's turned off by default. The deploy failed this morning because the image registry kept returning errors, and forge has been down since about 6:15 AM. That session is fixing it now.\n\nOnce forge is back up, what's left is turning on MCP OAuth in Instance settings.",
                "Needs you: forge is back up on the new release, and turning on MCP OAuth in Instance settings is yours to do.\n\nThe sandbox session fixed the registry and brought forge back at 6:51 AM. I couldn't open forge from here to check it myself. MCP OAuth is still off.\n\nThe sandbox session also left two other things open: a router DNS entry for the registry before the next deploy, and nightly backups it says haven't run since Dec 8.",
            ],
            newFrom: 1)
    }
}

/// A task's conversation: the header pill (tap: the detail sheet), its
/// replies, and "Add a reply".
struct TaskPage: View {
    let api: API
    let item: TaskItem

    @Environment(\.dismiss) private var dismiss
    @State private var loaded = false
    @State private var showDetail = false
    @State private var reply = ""
    @FocusState private var typing: Bool
    /// The task as the server has it now (the detail sheet's ⟳).
    @State private var fresh: TabTask?

    private var current: TaskItem {
        guard let fresh else { return item }
        var i = TaskBoard.item(for: fresh, channelNames: [:], now: Date())
        i.channelTag = item.channelTag
        i.agent = item.agent
        return i
    }
    private var story: TaskStory { TaskStory.of(current) }

    var body: some View {
        ZStack(alignment: .top) {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if loaded {
                        ForEach(Array(story.messages.enumerated()), id: \.offset) { i, m in
                            if i == story.newFrom && i > 0 { NewDivider().padding(.vertical, 28) }
                            TaskReplyCard(text: m)
                                .transition(.opacity)
                        }
                    } else {
                        Skeleton()
                    }
                }
                .padding(.horizontal, 16)
                .padding(.top, 84)
                .padding(.bottom, 100)
            }
            .scrollIndicators(.hidden)
            .defaultScrollAnchor(.bottom)
            topBar
        }
        .safeAreaInset(edge: .bottom) { replyBar }
        .background(Theme.bg.ignoresSafeArea())
        .toolbar(.hidden, for: .navigationBar)
        .sheet(isPresented: $showDetail) {
            TaskDetailSheet(story: story, link: TaskLink.of(current, base: api.conn.base),
                            channelID: item.isSample ? nil : item.channelID,
                            refresh: item.task == nil ? nil : { await refresh() })
                // Medium: the sheet's top at 235.7 of 874 pt (tasks.md §3.3).
                .presentationDetents([.fraction(0.72), .large])
                .presentationDragIndicator(.visible)
                .presentationBackground(Theme.sheet)
        }
        .task {
            // The skeleton stands in while the zoom lands, then cross-fades.
            try? await Task.sleep(for: .milliseconds(250))
            withAnimation(Motion.fade) { loaded = true }
        }
    }

    private var topBar: some View {
        HStack(alignment: .top, spacing: 10) {
            circleButton("chevron.left", label: "Back", size: 50) { dismiss() }
                .padding(.top, 7)
            Button { showDetail = true } label: {
                HStack(alignment: .center, spacing: 7.3) {
                    Image(systemName: "text.alignleft")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(Theme.iconSecondary)
                        .frame(width: 30, height: 33)
                        .background(Theme.cardInbound, in: RoundedRectangle(cornerRadius: Theme.radiusTile, style: .continuous))
                    VStack(alignment: .leading, spacing: 1) {
                        FadeText(text: Text(story.title).font(.system(size: 15, weight: .semibold))
                            .foregroundStyle(Theme.textPrimary))
                        FadeText(text: Text("\(Text(story.pillStatus).foregroundStyle(statusColor))\(Text(statusDetail).foregroundStyle(Theme.textSecondary))")
                            .font(Typography.footnote.font))
                        if story.updates.count > 1 {
                            Text("\(story.updates.count - 1) updates")
                                .typeStyle(Typography.footnote)
                                .foregroundStyle(Theme.textSecondary)
                        }
                    }
                }
                .padding(.leading, 14).padding(.trailing, 16)
                .padding(.vertical, 8)
                .frame(minHeight: 50)
                .frame(maxWidth: .infinity, alignment: .leading)
                .modifier(TaskGlass(shape: RoundedRectangle(cornerRadius: 33.4, style: .continuous)))
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("taskPill")
            circleButton("checkmark", label: "Mark resolved", size: 52) { Task { await resolve() } }
                .padding(.top, 7)
        }
        .padding(.horizontal, Theme.marginScreen)
        .padding(.top, 4)
        .padding(.bottom, 10)
        .background(
            LinearGradient(stops: [.init(color: Theme.scrimTop, location: 0), .init(color: Theme.scrimTop, location: 0.7),
                                   .init(color: Theme.scrimTop.opacity(0), location: 1)],
                           startPoint: .top, endPoint: .bottom)
                .ignoresSafeArea())
    }

    /// After the status: the task's latest line ("Idle · Forge is back up…").
    private var statusDetail: String {
        let d = current.detail
        return d.isEmpty ? "" : " · " + d
    }

    private var statusColor: Color {
        switch story.pillTone {
        case .green: Theme.success
        case .accent: Theme.accent
        case .red: Theme.danger
        case .plain: Theme.textSecondary
        }
    }

    private func circleButton(_ icon: String, label: String, size: CGFloat, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: icon)
                .font(.system(size: Theme.glyphBar, weight: .regular))
                .foregroundStyle(Theme.iconPrimary)
                .frame(width: size, height: size)
                .modifier(TaskGlass(shape: Circle()))
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }

    private var replyBar: some View {
        HStack(spacing: 14) {
            Image(systemName: "plus").font(.system(size: Theme.glyphBar, weight: .light)).foregroundStyle(Theme.iconPrimary)
            TextField("", text: $reply, prompt: Text("Add a reply").foregroundStyle(Theme.textPlaceholder))
                .typeStyle(Typography.bodyLarge)
                .foregroundStyle(Theme.textPrimary)
                .focused($typing)
                .submitLabel(.send)
                .onSubmit { Task { await send() } }
            Image(systemName: "mic").font(.system(size: Theme.glyphComposer)).foregroundStyle(Theme.iconPrimary)
        }
        .padding(.horizontal, 18)
        .frame(height: Theme.sizeComposer)
        .modifier(TaskGlass(shape: Capsule(), fill: Theme.glassField))
        .padding(.horizontal, Theme.marginScreen)
        .padding(.bottom, 6)
        .background(
            LinearGradient(colors: [Theme.bg.opacity(0), Theme.bg], startPoint: .top, endPoint: .center)
                .ignoresSafeArea())
    }

    /// Marks the real task resolved on the server, then closes the page.
    private func resolve() async {
        if !item.isSample, let t = item.task { try? await api.resolveTask(t.id) }
        dismiss()
    }

    private func refresh() async {
        guard let id = item.task?.id, let t = try? await api.tabTask(id) else { return }
        withAnimation(Motion.fade) { fresh = t }
    }

    /// A reply to a real channel task goes to its channel as a new task.
    private func send() async {
        let text = reply.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, !item.isSample, let channel = item.channelID else { return }
        if (try? await api.sendChannel(channel, text: text)) != nil { reply = "" }
    }
}

private struct TaskReplyCard: View {
    let text: String

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            ForEach(Array(text.components(separatedBy: "\n\n").enumerated()), id: \.offset) { _, p in
                Text(p)
                    .typeStyle(Typography.body)
                    .foregroundStyle(Theme.textPrimary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(.horizontal, Theme.cardPadH).padding(.vertical, Theme.cardPadV + 4)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous))
    }
}

/// The grey shapes that stand in while a page loads.
private struct Skeleton: View {
    @State private var pulse = false

    var body: some View {
        VStack(alignment: .leading, spacing: 9) {
            bar(width: 222, height: 39)
            bar(width: 246, height: 63)
            HStack { Spacer(); bar(width: 147, height: 39) }.padding(.top, 15).padding(.trailing, -16)
            bar(width: 184, height: 39).padding(.top, 15)
        }
        .opacity(pulse ? 0.55 : 1)
        .animation(.easeInOut(duration: 0.8).repeatForever(), value: pulse)
        .onAppear { pulse = true }
    }

    private func bar(width: CGFloat, height: CGFloat) -> some View {
        RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous).fill(Theme.card).frame(width: width, height: height)
    }
}

/// ~~~ New ~~~ in the accent colour.
private struct NewDivider: View {
    var body: some View {
        HStack(spacing: 10) {
            Wave().stroke(Theme.accent.opacity(0.45), lineWidth: 1).frame(height: 3)
            Text("New").font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.accent)
            Wave().stroke(Theme.accent.opacity(0.45), lineWidth: 1).frame(height: 3)
        }
    }
}

/// A gentle sine line across its frame.
struct Wave: Shape {
    var period: CGFloat = 9

    func path(in r: CGRect) -> Path {
        var p = Path()
        let mid = r.midY, amp = r.height / 2
        p.move(to: CGPoint(x: r.minX, y: mid))
        var x = r.minX
        while x <= r.maxX {
            p.addLine(to: CGPoint(x: x, y: mid + amp * sin((x - r.minX) / period * 2 * .pi)))
            x += 0.5
        }
        return p
    }
}

// MARK: - The detail sheet

/// "Copy link": the first web link the task's reply (or request) holds,
/// else the task's own address on the server. Nothing for a sample.
enum TaskLink {
    static func of(_ item: TaskItem, base: String) -> String? {
        guard let t = item.task else { return nil }
        for text in [t.reply, t.note, t.text].compactMap({ $0 }) {
            if let url = firstURL(in: text) { return url }
        }
        return base.trimmingCharacters(in: CharacterSet(charactersIn: "/")) + "/tasks/" + t.id
    }

    static func firstURL(in text: String) -> String? {
        guard let d = try? NSDataDetector(types: NSTextCheckingResult.CheckingType.link.rawValue) else { return nil }
        let range = NSRange(text.startIndex..., in: text)
        return d.matches(in: text, range: range).lazy
            .compactMap(\.url)
            .first { $0.scheme == "http" || $0.scheme == "https" }?
            .absoluteString
    }
}

struct TaskDetailSheet: View {
    let story: TaskStory
    /// What "Copy link" copies (nil: nothing to copy).
    var link: String? = nil
    /// The channel "Open the channel" goes to.
    var channelID: String? = nil
    /// ⟳: fetch the task again.
    var refresh: (() async -> Void)? = nil
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openChannel) private var openChannel
    @State private var turning = false

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                HStack(alignment: .top, spacing: 0) {
                    Text(story.title)
                        .typeStyle(Typography.title)
                        .foregroundStyle(Theme.textPrimary)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.trailing, 12)
                    HStack(spacing: 0) {
                        Button {
                            withAnimation(Motion.fade) { turning.toggle() }
                            if let refresh { Task { await refresh() } }
                        } label: {
                            Image(systemName: "arrow.clockwise")
                                .font(.system(size: 13.3, weight: .medium))
                                .foregroundStyle(Theme.iconSecondary)
                                .rotationEffect(.degrees(turning ? 360 : 0))
                                .frame(width: 30, height: Theme.sizeSmallButton)
                        }
                        .accessibilityLabel("Refresh")
                        .padding(.trailing, 6)
                        Menu {
                            Button("Copy link") {
                                if let link { UIPasteboard.general.string = link }
                            }
                            Button("Open the channel") {
                                guard let channelID else { return }
                                dismiss()
                                openChannel(channelID)
                            }
                        } label: {
                            smallCircle("ellipsis")
                        }
                        .accessibilityLabel("More")
                        Button { dismiss() } label: { smallCircle("xmark") }
                            .accessibilityLabel("Close")
                            .padding(.leading, Theme.space12)
                    }
                    .padding(.top, -4)
                }
                Text(story.summary)
                    .typeStyle(Typography.callout)
                    .foregroundStyle(Theme.textPrimary)
                    .padding(.top, 14)
                Text(story.updated)
                    .typeStyle(Typography.caption)
                    .foregroundStyle(Theme.textSecondary)
                    .padding(.top, 5)

                Text(story.doingHeader)
                    .typeStyle(Typography.footnoteEmphasis)
                    .foregroundStyle(Theme.textPrimary)
                    .padding(.top, 26)
                VStack(alignment: .leading, spacing: 10) {
                    ForEach(story.steps, id: \.self) { step in StepRow(step: step) }
                }
                .padding(.top, 12)

                Wave(period: Theme.dividerWavyPeriod)
                    .stroke(Theme.dividerWavy, lineWidth: 1)
                    .frame(height: Theme.dividerWavyAmplitude)
                    .padding(.top, 22)

                Text("Decisions and updates")
                    .typeStyle(Typography.footnoteEmphasis)
                    .foregroundStyle(Theme.textPrimary)
                    .padding(.top, 25.3)
                VStack(alignment: .leading, spacing: 14) {
                    ForEach(story.updates, id: \.self) { u in
                        HStack(alignment: .firstTextBaseline, spacing: 0) {
                            Circle().fill(Theme.textSecondary).frame(width: 6, height: 6)
                                .alignmentGuide(.firstTextBaseline) { d in d[.bottom] - 0.5 }
                                .padding(.leading, 6)
                                .frame(width: 32.6, alignment: .leading)
                            VStack(alignment: .leading, spacing: 1) {
                                Text(u.text).font(Typography.callout.font).lineSpacing(21.3 - Typography.callout.uiFont.lineHeight)
                                    .foregroundStyle(Theme.textPrimary)
                                if let d = u.date {
                                    Text(d).typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary)
                                }
                            }
                        }
                    }
                }
                .padding(.top, 14)
            }
            .padding(.horizontal, 20.7)
            .padding(.top, 32)
            .padding(.bottom, 40)
        }
        .scrollIndicators(.visible)
    }

    private func smallCircle(_ icon: String) -> some View {
        Image(systemName: icon)
            .font(.system(size: 14, weight: .semibold))
            .foregroundStyle(Theme.iconPrimary)
            .frame(width: Theme.sizeSmallButton, height: Theme.sizeSmallButton)
            .background(Theme.buttonFill, in: Circle())
    }
}

private struct StepRow: View {
    let step: TaskStory.Step

    var body: some View {
        HStack(alignment: .top, spacing: 0) {
            icon.frame(width: 14, height: 14).frame(width: 15.7).padding(.top, 3.5)
            VStack(alignment: .leading, spacing: 2) {
                Text(step.text)
                    .font(.system(size: Typography.callout.size, weight: step.state == .current ? .semibold : .regular))
                    .lineSpacing(Typography.callout.lineSpacing)
                    .foregroundStyle(step.state == .current ? Theme.textPrimary : Theme.textSecondary)
                if let note = step.note {
                    Text(note).typeStyle(Typography.caption).foregroundStyle(Theme.textTertiary)
                }
            }
            .padding(.leading, 14.3)
        }
        .padding(.leading, 0.3)
    }

    @ViewBuilder private var icon: some View {
        switch step.state {
        case .done:
            Image(systemName: "checkmark.circle.fill").font(.system(size: 12.3))
                .symbolRenderingMode(.palette)
                .foregroundStyle(Theme.sheet, Theme.iconTertiary)
        case .current:
            TaskRing(color: Theme.success, lineWidth: 1.8, track: true).frame(width: 13.7, height: 13.7)
        case .pending:
            Circle().stroke(Theme.iconTertiary, style: StrokeStyle(lineWidth: 1.3, dash: [2.36, 2.36]))
                .frame(width: 12, height: 12)
        }
    }
}
