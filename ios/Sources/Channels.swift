import SwiftUI

// Channels (docs/channels.md): Luiz's topic threads, each with its own
// worker, folder and task queue. The server runs the queues; this file
// shows them and sends to them.

struct Channel: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    let name: String
    let topic: String?
    let repo: String
    let dir: String
    let branch: String?
    let agent: String
    let pending: Bool?
    let archived: Bool?
    let status: String
    let summary: String?
    let queued: Int
    let running: AgentTask?
    let session: String?
    /// Luiz's instructions for its worker, and its icon and colour (RRGGBB)
    /// in the sidebar: kept on the server, the same on every device.
    var instructions: String? = nil
    var icon: String? = nil
    var color: String? = nil
    var machine: String? = nil

    var machineTitle: String {
        guard let machine, !machine.isEmpty else { return "This server" }
        return machine
    }

    var isArchived: Bool { archived ?? false }
    var isPending: Bool { pending ?? false }
    var folder: String { URL(fileURLWithPath: repo).lastPathComponent }
}

struct Schedule: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    let channel: String
    let text: String
    let every: String?
    let on: String?
    let paused: Bool?
    let paused_why: String?
    let failures: Int
    let limit_min: Int

    var isPaused: Bool { paused ?? false }
    /// Paused by its failures or by someone, not because its channel was archived.
    var needsLuiz: Bool { isPaused && paused_why != "channel archived" }
    var when: String {
        if let every, !every.isEmpty { return "every \(every)" }
        let parts = (on ?? "").split(separator: ":", maxSplits: 1)
        return parts.count == 2 ? "when \(parts[1]) is \(parts[0])" : (on ?? "")
    }
}

/// Where a tap on a channel goes.
struct ChannelRoute: Hashable {
    let id: String
}

/// Go's RFC 3339 times, with or without fractions of a second.
enum ServerTime {
    nonisolated(unsafe) private static let withFraction: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()
    nonisolated(unsafe) private static let plain = ISO8601DateFormatter()

    static func parse(_ s: String?) -> Date? {
        guard let s else { return nil }
        return withFraction.date(from: s) ?? plain.date(from: s)
    }
}

extension API {
    func channels() async throws -> [Channel] {
        try await call("GET", "/channels")
    }

    func channel(_ id: String) async throws -> Channel {
        try await call("GET", "/channels/\(id)")
    }

    /// A channel's tasks ("all": every channel's), oldest first.
    func channelTasks(_ id: String) async throws -> [AgentTask] {
        let list: [AgentTask]? = try await call("GET", "/tasks?channel=\(id)")
        return (list ?? []).reversed()
    }

    @discardableResult
    func sendChannel(_ id: String, text: String, mode: String = "auto", voice: Bool = false,
                     heard: String? = nil, conversation: Bool = false, interrupted: Bool = false) async throws -> AgentTask {
        var body = MessageBody(text: text, mode: mode, voice: voice ? true : nil,
                               conversation: voice && conversation ? true : nil)
        body.heard = voice ? heard : nil
        body.interrupted = voice && conversation && interrupted ? true : nil
        return try await call("POST", "/channels/\(id)/tasks", body: body)
    }

    /// stop, archive, unarchive, approve, deny, merge; or delete.
    func channelOp(_ id: String, _ op: String) async throws -> String? {
        if op == "delete" {
            let _: [String: Bool] = try await call("DELETE", "/channels/\(id)")
            return nil
        }
        struct Out: Decodable { let result: String? }
        let out: Out = try await call("POST", "/channels/\(id)/\(op)")
        return out.result
    }

    /// Sets a channel's instructions, icon or colour; nil keeps a value.
    func updateChannel(_ id: String, instructions: String? = nil, icon: String? = nil, color: String? = nil) async throws {
        var body: [String: String] = [:]
        if let instructions { body["instructions"] = instructions }
        if let icon { body["icon"] = icon }
        if let color { body["color"] = color }
        struct Out: Decodable { let id: String }
        let _: Out = try await call("POST", "/channels/\(id)", body: body)
    }

    func schedules() async throws -> [Schedule] {
        try await call("GET", "/schedules")
    }

    /// pause, resume.
    func scheduleOp(_ id: String, _ op: String) async throws {
        let _: Schedule = try await call("POST", "/schedules/\(id)/\(op)")
    }
}

// MARK: - The root list

struct ChannelRow: View {
    let channel: Channel

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Circle().fill(dotColor(channel.status)).frame(width: 10, height: 10).padding(.top, 6)
            VStack(alignment: .leading, spacing: 3) {
                HStack {
                    Text("#" + channel.name).font(.headline)
                    if channel.status == "busy" { ProgressView().controlSize(.small) }
                    Spacer()
                    if channel.queued > 0 {
                        Text("\(channel.queued) queued").font(.caption).foregroundStyle(.secondary)
                    }
                    StatusBadge(status: channel.status)
                }
                Text(channel.summary?.isEmpty == false ? channel.summary! : (channel.topic ?? channel.folder))
                    .font(.subheadline).foregroundStyle(.secondary).lineLimit(2)
            }
        }
        .padding(.vertical, 2)
        .opacity(channel.isArchived ? 0.5 : 1)
        .accessibilityIdentifier("channel-\(channel.name)")
    }
}

func dotColor(_ status: String) -> Color {
    switch status {
    case "done", "idle": .green
    case "busy": .blue
    case "waiting", "pending": .orange
    case "failed": .red
    default: .secondary
    }
}

// MARK: - A channel's page

struct ChannelView: View {
    let api: API
    let channelID: String

    @State private var channel: Channel?
    @State private var tasks: [AgentTask] = []
    @State private var sessions: [AgentSession] = []
    @State private var draft = ""
    @State private var error: String?
    @State private var sending = false
    @State private var answering = false
    @State private var delegationRequests: [ActionRequest] = []
    @State private var showSchedules = false
    @State private var confirmDelete = false
    @State private var notice: String?
    @State private var voice = Voice()
    @FocusState private var typing: Bool

    var body: some View {
        VStack(spacing: 0) {
            if let channel { HarnessCaption(channel: channel) }
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 12) {
                        if let topic = channel?.topic, !topic.isEmpty {
                            Text(topic).font(.callout).foregroundStyle(.secondary)
                        }
                        if let c = channel {
                            Text(c.branch.map { "\(c.agent) in a clone of \(c.folder), on \($0)" }
                                 ?? "\(c.agent) in \(c.folder) (shared folder)")
                                .font(.caption).foregroundStyle(.secondary)
                        }
                        if tasks.isEmpty {
                            Text("Nothing sent yet.")
                                .foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity)
                                .padding(.top, 40)
                        }
                        ForEach(tasks) { t in
                            VStack(alignment: .trailing, spacing: 4) {
                                if let label = originLabel(t) {
                                    Text(label).font(.caption).foregroundStyle(.secondary)
                                        .frame(maxWidth: .infinity, alignment: .trailing)
                                }
                                Exchange(task: t) { voice.speak($0) }
                            }
                        }
                        ForEach(delegationRequests) { request in
                            ActionApprovalCard(request: request, answering: answering) { allow in
                                await answerDelegation(request.id, allow: allow)
                            }
                        }
                        Color.clear.frame(height: 1).id("bottom")
                    }
                    .padding()
                }
                .onChange(of: tasks) { proxy.scrollTo("bottom") }
            }
            .overlay {
                if !typing {
                    FloatingSessions(api: api, workers: liveSessions.filter { $0.status != "launching" })
                }
            }
            if let running = channel?.running {
                BusyBar(task: running) { await op("stop") }
            }
            ForEach(sessions.filter { $0.isLive && $0.status == "waiting" }) { s in
                PromptCards(session: s, busy: answering) { allow, request in
                    await answer(s.id, allow, request: request)
                }
            }
            if let message = error ?? notice {
                Text(message).font(.footnote).foregroundStyle(error == nil ? Color.secondary : .red)
                    .padding(.horizontal)
            }
            if channel?.isArchived == true {
                Text("Archived. Unarchive it from the menu to send.").font(.footnote).foregroundStyle(.secondary).padding()
            } else {
                composer
            }
        }
        .navigationTitle("#" + (channel?.name ?? channelID))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) { menu }
            ToolbarItem(placement: .topBarTrailing) {
                if let channel { StatusBadge(status: channel.status) }
            }
        }
        .sheet(isPresented: $showSchedules) {
            SchedulesSheet(api: api, channel: channel)
        }
        .confirmationDialog("Delete #\(channel?.name ?? "")?", isPresented: $confirmDelete, titleVisibility: .visible) {
            Button("Delete", role: .destructive) { Task { await op("delete") } }
        } message: {
            Text("Its tasks and schedules go. Its clone goes too, but only if it is clean and merged; otherwise nothing is deleted.")
        }
        .task { await poll(every: 1.5) { await load() } }
        .onDisappear { voice.stopSpeaking() }
    }

    private var liveSessions: [AgentSession] { sessions.filter { $0.isLive } }

    private var menu: some View {
        Menu {
            Button { showSchedules = true } label: { Label("Schedules", systemImage: "clock.arrow.circlepath") }
            if channel?.branch != nil {
                Button { Task { await op("merge") } } label: {
                    Label("Merge into \(channel?.folder ?? "the repo")", systemImage: "arrow.triangle.merge")
                }
            }
            if channel?.isArchived == true {
                Button { Task { await op("unarchive") } } label: { Label("Unarchive", systemImage: "tray.and.arrow.up") }
                Button(role: .destructive) { confirmDelete = true } label: { Label("Delete", systemImage: "trash") }
            } else {
                Button(role: .destructive) { Task { await op("archive") } } label: { Label("Archive", systemImage: "archivebox") }
            }
        } label: { Image(systemName: "ellipsis.circle") }
            .accessibilityLabel("Channel menu")
    }

    private var composer: some View {
        HStack(alignment: .bottom, spacing: 8) {
            TextField("Queue a task…", text: $draft, axis: .vertical)
                .focused($typing)
                .lineLimit(1...5)
                .padding(10)
                .background(.quaternary, in: RoundedRectangle(cornerRadius: 18))
                .accessibilityIdentifier("channelComposer")
            Button {
                Task { await send() }
            } label: {
                Image(systemName: "arrow.up.circle.fill").font(.system(size: 32))
            }
            .accessibilityLabel("Send to the channel")
            .disabled(sending || draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
        }
        .padding()
        .background(.bar)
    }

    private func originLabel(_ t: AgentTask) -> String? {
        var parts: [String] = []
        switch t.origin {
        case "main": parts.append("routed by main" + (t.route.map { $0.isEmpty ? "" : ": \($0)" } ?? ""))
        case "schedule": parts.append("scheduled")
        case "event": parts.append("triggered")
        default: break
        }
        if let a = t.attempt, a > 0 { parts.append("retry \(a)") }
        if t.status == "queued", let at = ServerTime.parse(t.retry_at), at > Date() {
            parts.append("waits until \(at.formatted(date: .omitted, time: .shortened))")
        }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    private func load() async {
        do {
            async let c = api.channel(channelID)
            async let t = api.channelTasks(channelID)
            async let s = api.sessions()
            async let requests = api.actionRequests()
            let ch = try await c
            channel = ch
            tasks = try await t
            sessions = try await s.filter { $0.channel == ch.id }
            if let requests = try? await requests {
                delegationRequests = ActionRequests.pending(requests, channel: ch.id).filter(\.isChannelDelegation)
            }
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func answerDelegation(_ id: String, allow: Bool) async {
        guard !answering, delegationRequests.contains(where: { $0.id == id }) else { return }
        answering = true
        defer { answering = false }
        do {
            try await api.answerRequest(id, allow: allow)
            delegationRequests.removeAll { $0.id == id }
            await load()
        } catch {
            await load()
            self.error = error.localizedDescription
        }
    }

    private func send() async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        sending = true
        defer { sending = false }
        do {
            try await api.sendChannel(channel?.id ?? channelID, text: text)
            draft = ""
            await load()
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func op(_ name: String) async {
        do {
            let result = try await api.channelOp(channel?.id ?? channelID, name)
            notice = result ?? "\(name): done"
            error = nil
            await load()
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func answer(_ session: String, _ allow: Bool, request: String?) async {
        answering = true
        defer { answering = false }
        do {
            try await api.answer(session: session, allow: allow, request: request)
            await load()
        } catch {
            self.error = error.localizedDescription
        }
    }
}

/// The running task, how long it has run, and Stop.
private struct BusyBar: View {
    let task: AgentTask
    let stop: () async -> Void
    @State private var stopping = false

    var body: some View {
        HStack(spacing: 10) {
            ProgressView()
            VStack(alignment: .leading, spacing: 2) {
                Text(task.text).font(.callout).lineLimit(1)
                if let started = ServerTime.parse(task.started) {
                    Text(started, style: .timer).font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                }
            }
            Spacer()
            Button(role: .destructive) {
                stopping = true
                Task {
                    await stop()
                    stopping = false
                }
            } label: {
                Label("Stop", systemImage: "stop.fill")
            }
            .buttonStyle(.bordered)
            .disabled(stopping)
            .accessibilityIdentifier("channelStop")
        }
        .padding(.horizontal).padding(.vertical, 8)
        .background(.blue.opacity(0.08))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("busyBar")
    }
}

// MARK: - Schedules

struct SchedulesSheet: View {
    let api: API
    /// nil: every channel's.
    let channel: Channel?
    @Environment(\.dismiss) private var dismiss
    @State private var schedules: [Schedule] = []
    @State private var error: String?

    var body: some View {
        NavigationStack {
            List {
                if let error {
                    Text(error).foregroundStyle(.red)
                }
                if schedules.isEmpty {
                    Text("No schedules. The main session adds them (\"every morning, check…\"), or on the Mac: switchboard schedule add.")
                        .foregroundStyle(.secondary)
                }
                ForEach(schedules) { s in
                    ScheduleRow(schedule: s) { op in
                        do {
                            try await api.scheduleOp(s.id, op)
                            await load()
                        } catch {
                            self.error = error.localizedDescription
                        }
                    }
                }
            }
            .navigationTitle(channel.map { "#\($0.name) schedules" } ?? "Schedules")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { Button("Done") { dismiss() } }
            .task { await load() }
        }
    }

    private func load() async {
        do {
            let all = try await api.schedules()
            schedules = channel.map { c in all.filter { $0.channel == c.id } } ?? all
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }
}

struct ScheduleRow: View {
    let schedule: Schedule
    let op: (String) async -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(schedule.when).font(.subheadline.weight(.semibold))
                Spacer()
                Button(schedule.isPaused ? "Resume" : "Pause") {
                    Task { await op(schedule.isPaused ? "resume" : "pause") }
                }
                .buttonStyle(.bordered)
            }
            Text(schedule.text).font(.callout).lineLimit(3)
            if schedule.isPaused {
                Text("Paused: \(schedule.paused_why ?? "")").font(.caption).foregroundStyle(.orange)
            } else if schedule.failures > 0 {
                Text("\(schedule.failures) failed run(s) in a row").font(.caption).foregroundStyle(.secondary)
            }
            Text("Each run may take \(schedule.limit_min) min").font(.caption2).foregroundStyle(.secondary)
        }
    }
}

// MARK: - On the main session's page

/// Cards that need Luiz on the main page: channels the main session asked
/// for, and schedules paused by their failures.
struct ChannelCards: View {
    let api: API
    @State private var pending: [Channel] = []
    @State private var paused: [Schedule] = []
    @State private var names: [String: String] = [:]
    @State private var busy = false

    var body: some View {
        VStack(spacing: 0) {
            ForEach(pending) { c in
                card(title: "New channel #\(c.name)?",
                     text: "The main session wants a channel on \(c.folder) (\(c.agent))\(c.topic.map { ": \($0)" } ?? "").",
                     icon: "number.square.fill") {
                    HStack {
                        Button(role: .destructive) { Task { await run { _ = try await api.channelOp(c.id, "deny") } } } label: {
                            Text("Deny").frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.bordered)
                        Button { Task { await run { _ = try await api.channelOp(c.id, "approve") } } } label: {
                            Text("Approve").frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.borderedProminent).tint(.green)
                    }
                }
            }
            ForEach(paused) { s in
                card(title: "Schedule paused in #\(names[s.channel] ?? s.channel)",
                     text: "\(s.when): \(s.text)\n\(s.paused_why ?? "")",
                     icon: "clock.badge.exclamationmark.fill") {
                    Button { Task { await run { try await api.scheduleOp(s.id, "resume") } } } label: {
                        Text("Resume").frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.bordered)
                }
            }
        }
        .disabled(busy)
        .task { await poll(every: 3) { await load() } }
    }

    private func card<Buttons: View>(title: String, text: String, icon: String, @ViewBuilder buttons: () -> Buttons) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Label(title, systemImage: icon).font(.headline).foregroundStyle(.orange)
            Text(text).font(.callout).lineLimit(4)
            buttons()
        }
        .padding()
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.orange.opacity(0.08))
    }

    private func run(_ body: () async throws -> Void) async {
        busy = true
        defer { busy = false }
        try? await body()
        await load()
    }

    private func load() async {
        guard let chans = try? await api.channels() else { return }
        pending = chans.filter(\.isPending)
        names = Dictionary(chans.map { ($0.id, $0.name) }, uniquingKeysWith: { a, _ in a })
        paused = ((try? await api.schedules()) ?? []).filter(\.needsLuiz)
    }
}

/// Every task across channels, grouped by channel, newest first.
struct AllTasksView: View {
    let api: API
    @Environment(\.dismiss) private var dismiss
    @State private var tasks: [AgentTask] = []
    @State private var channels: [Channel] = []
    @State private var error: String?

    var body: some View {
        NavigationStack {
            List {
                if let error { Text(error).foregroundStyle(.red) }
                if tasks.isEmpty && error == nil {
                    Text("No channel tasks yet.").foregroundStyle(.secondary)
                }
                ForEach(groups, id: \.0) { name, list in
                    Section("#" + name) {
                        ForEach(list) { t in
                            VStack(alignment: .leading, spacing: 4) {
                                HStack {
                                    Text(t.text).lineLimit(2)
                                    Spacer()
                                    if t.delegation == nil { StatusBadge(status: t.status) }
                                }
                                if let activity = t.channelActivity {
                                    Text(activity).font(.caption).foregroundStyle(.secondary)
                                }
                                if let r = t.reply ?? t.note, !r.isEmpty {
                                    Text(r).font(.caption).foregroundStyle(.secondary).lineLimit(3)
                                }
                            }
                        }
                    }
                }
            }
            .navigationTitle("Tasks")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { Button("Done") { dismiss() } }
            .task { await poll(every: 3) { await load() } }
        }
    }

    /// Channels by their newest task, each one's tasks newest first.
    private var groups: [(String, [AgentTask])] {
        let names = Dictionary(channels.map { ($0.id, $0.name) }, uniquingKeysWith: { a, _ in a })
        var order: [String] = []
        var by: [String: [AgentTask]] = [:]
        for t in tasks.reversed() {
            let c = t.channel ?? ""
            if by[c] == nil { order.append(c) }
            by[c, default: []].append(t)
        }
        return order.map { (names[$0] ?? $0, by[$0] ?? []) }
    }

    private func load() async {
        do {
            async let t = api.channelTasks("all")
            async let c = api.channels()
            tasks = try await t
            channels = try await c
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }
}
