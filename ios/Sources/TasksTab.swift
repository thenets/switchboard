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

    var statusColor: Color {
        switch tone {
        case .green: TaskColors.green
        case .accent: Theme.accent
        case .red: TaskColors.red
        case .plain: Theme.secondary
        }
    }
}

enum TaskColors {
    static let green = Color(red: 76 / 255, green: 175 / 255, blue: 80 / 255)
    static let red = Color(red: 229 / 255, green: 83 / 255, blue: 75 / 255)
    static let sheet = Color(red: 31 / 255, green: 31 / 255, blue: 30 / 255)
    static let faint = Color(red: 120 / 255, green: 118 / 255, blue: 115 / 255)
    static let header = Color(red: 172 / 255, green: 169 / 255, blue: 164 / 255)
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
                        detail: when, mark: .scheduled, channelTag: "#" + name, channelID: s.channel)
    }

    private static func with(_ i: TaskItem, mark: TaskMark, status: String?, tone: StatusTone, detail: String) -> TaskItem {
        var i = i
        i = TaskItem(id: i.id, section: i.section, title: i.title, status: status, tone: tone, detail: detail,
                     time: i.time, mark: mark, thumb: i.thumb, channelTag: i.channelTag, channelID: i.channelID,
                     isSample: i.isSample, task: i.task, at: i.at)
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
                 isSample: true),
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
    @State private var newestFirst = true
    /// "Dictate a task": the words fill the field.
    @State private var voice = Voice()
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
    @FocusState private var searchFocus: Bool
    @FocusState private var draftFocus: Bool

    var body: some View {
        ZStack(alignment: .bottom) {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    header
                    ForEach(TaskSection.allCases, id: \.self) { s in
                        // Nothing in it (or nothing the search finds): no header.
                        if !rows(s).isEmpty { section(s) }
                    }
                    Color.clear.frame(height: 110)
                }
            }
            .scrollIndicators(.hidden)
            .scrollDismissesKeyboard(.immediately)
            addBar
        }
        .background(Theme.background)
        .navigationDestination(item: $opened) { item in
            TaskPage(api: api, item: item)
        }
        .task {
            await poll(every: 5) { await load() }
        }
        .onAppear { voice.onPause = { Task { await finishDictation() } } }
        .onDisappear { if voice.state == .listening { Task { _ = await voice.stopListening() } } }
        .onChange(of: voice.transcript) { _, said in
            if voice.state == .listening, !said.isEmpty {
                draft = join(beforeDictation, said)
                dictated = true
            }
        }
        .onChange(of: draft) { _, now in if now.isEmpty { dictated = false } }
        .accessibilityIdentifier("tasksTab")
    }

    // MARK: Header

    private var header: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 0) {
                Menu {
                    Button { withAnimation(.snappy) { filter = nil } } label: {
                        if filter == nil { Label("All channels", systemImage: "checkmark") } else { Text("All channels") }
                    }
                    ForEach(channelChoices, id: \.id) { c in
                        Button { withAnimation(.snappy) { filter = c.id } } label: {
                            if filter == c.id { Label("#" + c.name, systemImage: "checkmark") } else { Text("#" + c.name) }
                        }
                    }
                } label: {
                    HStack(spacing: 7) {
                        Text(filterName)
                            .font(.system(size: 20, weight: .medium))
                            .foregroundStyle(Theme.text)
                        Image(systemName: "chevron.down")
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundStyle(Theme.text)
                    }
                }
                .accessibilityIdentifier("channelFilter")
                Spacer()
                Button {
                    withAnimation(.snappy) {
                        searching.toggle()
                        if !searching { query = "" }
                    }
                    searchFocus = searching
                } label: {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 17, weight: .regular))
                        .frame(width: 44, height: 44)
                }
                .accessibilityLabel("Search tasks")
                Menu {
                    Button("Newest first") { withAnimation(.snappy) { newestFirst = true } }
                    Button("Oldest first") { withAnimation(.snappy) { newestFirst = false } }
                    Divider()
                    Button { withAnimation(.snappy) { open = Set(TaskSection.allCases) } } label: {
                        Label("Open all sections", systemImage: "chevron.down")
                    }
                    Button { withAnimation(.snappy) { open = [] } } label: {
                        Label("Close all sections", systemImage: "chevron.right")
                    }
                } label: {
                    Image(systemName: "line.3.horizontal.decrease")
                        .font(.system(size: 17, weight: .regular))
                        .frame(width: 44, height: 44)
                }
                .accessibilityLabel("Sort and show")
            }
            .foregroundStyle(Theme.text)
            .padding(.leading, 16).padding(.trailing, 4)
            if searching {
                HStack(spacing: 8) {
                    Image(systemName: "magnifyingglass").foregroundStyle(Theme.secondary)
                    TextField("Search tasks", text: $query)
                        .focused($searchFocus)
                        .foregroundStyle(Theme.text)
                    if !query.isEmpty {
                        Button { query = "" } label: { Image(systemName: "xmark.circle.fill") }
                            .foregroundStyle(Theme.secondary)
                    }
                }
                .font(.system(size: 17))
                .padding(.horizontal, 14).frame(height: 40)
                .background(Theme.field, in: Capsule())
                .overlay(Capsule().stroke(Color.white.opacity(0.06)))
                .padding(.horizontal, 16)
                .transition(.move(edge: .top).combined(with: .opacity))
            }
        }
        .padding(.top, 19)
    }

    private var filterName: String {
        guard let filter else { return "All channels" }
        return channelChoices.first { $0.id == filter }.map { "#" + $0.name } ?? "All channels"
    }

    private var channelChoices: [(id: String, name: String)] {
        let live = channels.filter { !$0.isArchived && !$0.isPending }
        if !live.isEmpty || !TaskSamples.forced { return live.map { ($0.id, $0.name) } }
        return [("sample-infra", "infra"), ("sample-dednets", "dednets"), ("sample-atreonova", "atreonova")]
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
                withAnimation(.snappy(duration: 0.32)) {
                    if isOpen { open.remove(s) } else { open.insert(s) }
                }
            } label: {
                HStack(spacing: 8) {
                    Text("\(s.title) · \(list.count)")
                        .font(.system(size: 16.5))
                        .foregroundStyle(TaskColors.header)
                    Image(systemName: "chevron.down")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(TaskColors.header)
                        .rotationEffect(.degrees(isOpen ? 0 : -90))
                }
                .padding(.horizontal, 16)
                .frame(height: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("section-\(s.rawValue)")
            if isOpen {
                let limit = (s == .suggested && !showAllSuggested) ? 3 : list.count
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(list.prefix(limit)) { item in
                        TaskRow(item: item) { opened = item }
                            .onTapGesture { opened = item }
                            .transition(.opacity.combined(with: .move(edge: .top)))
                    }
                    if list.count > limit {
                        Button {
                            withAnimation(.snappy) { showAllSuggested = true }
                        } label: {
                            Text("Show \(list.count - limit) more")
                                .font(.system(size: 17))
                                .foregroundStyle(TaskColors.faint)
                                .padding(.leading, 50)
                                .frame(height: 44)
                        }
                        .buttonStyle(.plain)
                        .padding(.top, 6)
                    }
                }
                .padding(.top, 2)
                .padding(.bottom, 6)
                .transition(.asymmetric(insertion: .opacity.combined(with: .move(edge: .top)),
                                        removal: .opacity))
            }
        }
        .padding(.top, s == .important ? 8 : 10)
        .clipped()
    }

    // MARK: Add a task

    private var addBar: some View {
        VStack(spacing: 0) {
            LinearGradient(colors: [Theme.background.opacity(0), Theme.background], startPoint: .top, endPoint: .bottom)
                .frame(height: 28)
                .allowsHitTesting(false)
            HStack(spacing: 8) {
                TextField("", text: $draft, prompt: Text("Add a task…").foregroundStyle(TaskColors.faint))
                    .font(.system(size: 18))
                    .foregroundStyle(Theme.text)
                    .focused($draftFocus)
                    .submitLabel(.send)
                    .onSubmit { Task { await addTask() } }
                    .padding(.leading, 21)
                    .accessibilityIdentifier("addTaskField")
                Button { Task { await dictate() } } label: {
                    Image(systemName: "mic")
                        .font(.system(size: 17, weight: .medium))
                        .foregroundStyle(.black)
                        .frame(width: 36, height: 36)
                        .background(Color.white, in: Circle())
                }
                .accessibilityLabel("Dictate a task")
                .padding(.trailing, 7)
            }
            .frame(height: 50)
            .background(Color(red: 36 / 255, green: 36 / 255, blue: 35 / 255), in: Capsule())
            .overlay(Capsule().stroke(Color.white.opacity(0.07), lineWidth: 1))
            .padding(.horizontal, 16)
            .padding(.bottom, 12)
            .background(Theme.background)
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

    /// The mic: listens, the words fill the field; a pause (or the mic
    /// again) stops it, and what was heard stays there to send.
    private func dictate() async {
        if voice.state == .listening { return await finishDictation() }
        guard voice.state == .idle else { return }
        draftFocus = false
        beforeDictation = draft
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
        let built = TaskBoard.build(tasks: (try? await t) ?? [], schedules: (try? await s) ?? [],
                                    channelNames: names)
        withAnimation(.snappy) {
            channels = chans
            sections = built
        }
    }
}

// MARK: - A row

struct TaskRow: View {
    let item: TaskItem
    var start: () -> Void = {}

    var body: some View {
        HStack(alignment: .top, spacing: 0) {
            TaskMarkView(mark: item.mark)
                .frame(width: 22, height: 22)
                .padding(.leading, 16)
                .padding(.top, 1)
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    FadeText(text: Text(item.title).font(.system(size: 17, weight: .medium)).foregroundStyle(Theme.text))
                    if !item.time.isEmpty {
                        Text(item.time)
                            .font(.system(size: 15))
                            .foregroundStyle(TaskColors.faint)
                            .fixedSize()
                    }
                }
                HStack(spacing: 0) {
                    FadeText(text: subtitle)
                    if let tag = item.channelTag, item.section == .scheduled {
                        HStack(spacing: 5) {
                            Image(systemName: "checkmark.rectangle")
                                .font(.system(size: 11))
                                .foregroundStyle(Theme.accent)
                            Text(tag).font(.system(size: 15)).foregroundStyle(TaskColors.faint)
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
                                .stroke(Color.white.opacity(0.28), lineWidth: 1)
                                .frame(width: 24, height: 75)
                                .offset(x: -24, y: -30)
                        }
                        .padding(.top, 12)
                }
            }
            .padding(.leading, 12)
            if item.section == .suggested {
                Button(action: start) {
                    Text("Start")
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundStyle(Theme.text)
                        .frame(width: 62, height: 31)
                        .overlay(Capsule().stroke(Color.white.opacity(0.16), lineWidth: 1))
                        .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .padding(.leading, 12)
                .padding(.top, 5)
                .accessibilityIdentifier("start-\(item.id)")
            }
        }
        .padding(.trailing, 16)
        .padding(.vertical, 12)
        .contentShape(Rectangle())
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("taskRow-\(item.id)")
    }

    private var subtitle: Text {
        let rest = Text(item.detail).foregroundStyle(Theme.secondary)
        guard let status = item.status else { return rest.font(.system(size: 15)) }
        let head = Text(status).foregroundStyle(item.statusColor)
        if item.detail.isEmpty { return head.font(.system(size: 15)) }
        return Text("\(head)\(Text(" · ").foregroundStyle(Theme.secondary))\(rest)").font(.system(size: 15))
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
        let x = r.minX + 0.5, radius: CGFloat = 10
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
        case .ready: ring(TaskColors.green)
        case .needsYou: ring(Theme.accent)
        case .working:
            ring(Theme.secondary)
                .rotationEffect(.degrees(turn ? 360 : 0))
                .animation(.linear(duration: 1.4).repeatForever(autoreverses: false), value: turn)
                .onAppear { turn = true }
        case .idle:
            Circle().stroke(Theme.secondary, style: StrokeStyle(lineWidth: 1.6, dash: [2.2, 2.8]))
                .padding(2)
        case .suggestion:
            Image(systemName: "lightbulb").font(.system(size: 18)).foregroundStyle(Theme.secondary)
        case .scheduled:
            Image(systemName: "clock").font(.system(size: 19)).foregroundStyle(Theme.secondary)
        case .done:
            Image(systemName: "checkmark.circle.fill").font(.system(size: 19))
                .symbolRenderingMode(.palette)
                .foregroundStyle(Theme.background, Theme.secondary)
        case .failed:
            Image(systemName: "xmark.circle.fill").font(.system(size: 19))
                .symbolRenderingMode(.palette)
                .foregroundStyle(Theme.background, TaskColors.red)
        }
    }

    private func ring(_ c: Color) -> some View {
        ZStack {
            Circle().stroke(c.opacity(0.22), lineWidth: 2.2)
            Circle().trim(from: 0, to: 0.8)
                .stroke(c, style: StrokeStyle(lineWidth: 2.2, lineCap: .round))
                .rotationEffect(.degrees(-50))
        }
        .padding(1.2)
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
        .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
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

    static func of(_ item: TaskItem) -> TaskStory {
        if let t = item.task { return real(item, t) }
        return sample(item)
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
        .background(Theme.background.ignoresSafeArea())
        .toolbar(.hidden, for: .navigationBar)
        .sheet(isPresented: $showDetail) {
            TaskDetailSheet(story: story, link: TaskLink.of(current, base: api.conn.base),
                            channelID: item.isSample ? nil : item.channelID,
                            refresh: item.task == nil ? nil : { await refresh() })
                .presentationDetents([.fraction(0.79), .large])
                .presentationDragIndicator(.visible)
                .presentationBackground(TaskColors.sheet)
                .presentationCornerRadius(40)
        }
        .task {
            try? await Task.sleep(for: .milliseconds(450))
            withAnimation(.easeOut(duration: 0.25)) { loaded = true }
        }
    }

    private var topBar: some View {
        HStack(spacing: 13) {
            circleButton("chevron.left", label: "Back") { dismiss() }
            Button { showDetail = true } label: {
                HStack(spacing: 10) {
                    Image(systemName: "text.alignleft")
                        .font(.system(size: 12, weight: .bold))
                        .foregroundStyle(Theme.secondary)
                        .frame(width: 26, height: 26)
                        .background(Color(white: 0.11), in: RoundedRectangle(cornerRadius: 7, style: .continuous))
                        .overlay(RoundedRectangle(cornerRadius: 7, style: .continuous).stroke(Color.white.opacity(0.12)))
                    VStack(alignment: .leading, spacing: 1) {
                        FadeText(text: Text(story.title).font(.system(size: 15.5, weight: .semibold)).foregroundStyle(Theme.text))
                        Text("\(Text(story.pillStatus).foregroundStyle(statusColor))\(Text(" · \(story.updates.count - 1) updates").foregroundStyle(Theme.secondary))")
                            .font(.system(size: 13))
                            .lineLimit(1)
                    }
                }
                .padding(.leading, 13).padding(.trailing, 14)
                .frame(height: 48)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Theme.bar, in: Capsule())
                .overlay(Capsule().stroke(Color.white.opacity(0.07)))
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("taskPill")
            circleButton("checkmark", label: "Mark resolved") { Task { await resolve() } }
        }
        .padding(.horizontal, 16)
        .padding(.top, 14)
        .padding(.bottom, 10)
        .background(
            LinearGradient(stops: [.init(color: Theme.background, location: 0), .init(color: Theme.background.opacity(0.95), location: 0.7),
                                   .init(color: Theme.background.opacity(0), location: 1)],
                           startPoint: .top, endPoint: .bottom)
                .ignoresSafeArea())
    }

    private var statusColor: Color {
        switch story.pillTone {
        case .green: TaskColors.green
        case .accent: Theme.accent
        case .red: TaskColors.red
        case .plain: Theme.secondary
        }
    }

    private func circleButton(_ icon: String, label: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: icon)
                .font(.system(size: icon == "checkmark" ? 21 : 18, weight: .regular))
                .foregroundStyle(Theme.text)
                .frame(width: 48, height: 48)
                .background(Theme.bar, in: Circle())
                .overlay(Circle().stroke(Color.white.opacity(0.07)))
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }

    private var replyBar: some View {
        HStack(spacing: 14) {
            Image(systemName: "plus").font(.system(size: 21, weight: .light)).foregroundStyle(Theme.text)
            TextField("", text: $reply, prompt: Text("Add a reply").foregroundStyle(TaskColors.faint))
                .font(.system(size: 18))
                .foregroundStyle(Theme.text)
                .focused($typing)
                .submitLabel(.send)
                .onSubmit { Task { await send() } }
            Image(systemName: "mic").font(.system(size: 19)).foregroundStyle(Theme.text)
        }
        .padding(.horizontal, 18)
        .frame(height: 52)
        .background(Color(red: 36 / 255, green: 36 / 255, blue: 35 / 255), in: Capsule())
        .overlay(Capsule().stroke(Color.white.opacity(0.07)))
        .padding(.horizontal, 16)
        .padding(.bottom, 6)
        .background(
            LinearGradient(colors: [Theme.background.opacity(0), Theme.background], startPoint: .top, endPoint: .center)
                .ignoresSafeArea())
    }

    /// Marks the real task resolved on the server, then closes the page.
    private func resolve() async {
        if !item.isSample, let t = item.task { try? await api.resolveTask(t.id) }
        dismiss()
    }

    private func refresh() async {
        guard let id = item.task?.id, let t = try? await api.tabTask(id) else { return }
        withAnimation(.snappy) { fresh = t }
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
                    .font(.system(size: 16.5))
                    .lineSpacing(3.5)
                    .foregroundStyle(Theme.text)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(.horizontal, 14).padding(.vertical, 16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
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
        RoundedRectangle(cornerRadius: 20, style: .continuous).fill(Theme.card).frame(width: width, height: height)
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
                        .font(.system(size: 21, weight: .medium))
                        .foregroundStyle(Theme.text)
                        .lineSpacing(2)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.trailing, 20)
                    HStack(spacing: 10) {
                        Button {
                            withAnimation(.easeInOut(duration: 0.6)) { turning.toggle() }
                            if let refresh { Task { await refresh() } }
                        } label: {
                            Image(systemName: "arrow.clockwise")
                                .font(.system(size: 17, weight: .medium))
                                .rotationEffect(.degrees(turning ? 360 : 0))
                                .frame(width: 36, height: 36)
                        }
                        .accessibilityLabel("Refresh")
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
                            Image(systemName: "ellipsis")
                                .font(.system(size: 17, weight: .bold))
                                .frame(width: 34, height: 34)
                                .background(Color.white.opacity(0.08), in: Circle())
                        }
                        Button { dismiss() } label: {
                            Image(systemName: "xmark")
                                .font(.system(size: 16, weight: .medium))
                                .frame(width: 34, height: 34)
                                .background(Color.white.opacity(0.08), in: Circle())
                        }
                        .accessibilityLabel("Close")
                    }
                    .foregroundStyle(Theme.text)
                    .padding(.top, -3)
                }
                Text(story.summary)
                    .font(.system(size: 15))
                    .lineSpacing(3)
                    .foregroundStyle(Theme.text)
                    .padding(.top, 14)
                Text(story.updated)
                    .font(.system(size: 12.5))
                    .foregroundStyle(TaskColors.faint)
                    .padding(.top, 6)

                Text("What Switchboard is doing")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(Theme.text)
                    .padding(.top, 28)
                VStack(alignment: .leading, spacing: 11) {
                    ForEach(story.steps, id: \.self) { step in StepRow(step: step) }
                }
                .padding(.top, 12)

                Wave(period: 11).stroke(Color.white.opacity(0.22), lineWidth: 1)
                    .frame(height: 4)
                    .padding(.top, 22)

                Text("Decisions and updates")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(Theme.text)
                    .padding(.top, 26)
                VStack(alignment: .leading, spacing: 12) {
                    ForEach(story.updates, id: \.self) { u in
                        HStack(alignment: .firstTextBaseline, spacing: 0) {
                            Text("•").font(.system(size: 15)).foregroundStyle(Theme.secondary)
                                .frame(width: 32, alignment: .leading).padding(.leading, 6)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(u.text).font(.system(size: 15)).foregroundStyle(Theme.text).lineSpacing(3)
                                if let d = u.date {
                                    Text(d).font(.system(size: 12.5)).foregroundStyle(TaskColors.faint)
                                }
                            }
                        }
                    }
                }
                .padding(.top, 14)
            }
            .padding(.horizontal, 20)
            .padding(.top, 32)
            .padding(.bottom, 40)
        }
        .scrollIndicators(.visible)
    }
}

private struct StepRow: View {
    let step: TaskStory.Step

    var body: some View {
        HStack(alignment: .top, spacing: 0) {
            icon.frame(width: 20, height: 20).padding(.top, 1)
            VStack(alignment: .leading, spacing: 2) {
                Text(step.text)
                    .font(.system(size: 15, weight: step.state == .current ? .semibold : .regular))
                    .foregroundStyle(step.state == .current ? Theme.text : Color(white: 0.75))
                    .lineSpacing(3)
                if let note = step.note {
                    Text(note).font(.system(size: 12.5)).foregroundStyle(TaskColors.faint)
                }
            }
            .padding(.leading, 17)
        }
    }

    @ViewBuilder private var icon: some View {
        switch step.state {
        case .done:
            Image(systemName: "checkmark.circle.fill").font(.system(size: 17))
                .symbolRenderingMode(.palette)
                .foregroundStyle(TaskColors.sheet, Color(white: 0.6))
        case .current:
            TaskMarkView(mark: .ready).padding(1)
        case .pending:
            Circle().stroke(Color(white: 0.55), style: StrokeStyle(lineWidth: 1.4, dash: [2, 2.6])).padding(2)
        }
    }
}
