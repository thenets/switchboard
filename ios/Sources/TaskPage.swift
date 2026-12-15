import SwiftUI

// OWNER: agent "tasks" (docs/duet-ui.md). A task's page (TN-502): its plan
// (steps Luiz and the channel edit; a step the open run finished is
// locked, and the channel's changes carry their reason and an Undo), the
// trigger, Run and Cancel, a waiting step's approval, the runs and the log,
// and the task's own conversation with its channel, written to and talked
// to from the Chat composer at the bottom. The New task sheet is here too.

struct TaskPage: View {
    let api: API
    let planID: String
    /// The channels the tab already read (names and colours).
    var channels: [Channel] = []

    @Environment(\.dismiss) private var dismiss
    @State private var plan: Plan?
    @State private var messages: [PlanMessage] = []
    @State private var delegationRequests: [String: ActionRequest] = [:]
    @State private var workers: [String: AgentSession] = [:]
    @State private var replies: [String: [String: WorkerReply]] = [:]
    @State private var toolItem: NativeItem?
    @State private var commandList: CommandList?
    @State private var answering = false
    @State private var answerError: String?
    @State private var allChannels: [Channel] = []
    @State private var error: String?
    /// What the server said about the last change ("step s1 is already done…").
    @State private var note: String?
    @State private var editing: StepDraft?
    @State private var editingTrigger = false
    @State private var confirmDelete = false
    /// Runs opened past the newest.
    @State private var openRuns: Set<String> = []
    @State private var allChanges = false
    @State private var busy = false

    private var source: TaskSource { TaskSources.make(api) }
    private static let barHeight: CGFloat = 64

    var body: some View {
        VStack(spacing: 0) {
            ChatScroll(enabled: !messages.isEmpty, topInset: Self.barHeight) {
                VStack(alignment: .leading, spacing: 0) {
                    if let plan {
                        content(plan)
                    } else if let error {
                        Text(error)
                            .typeStyle(Typography.callout)
                            .foregroundStyle(Theme.textSecondary)
                            .padding(.top, Theme.space20)
                    } else {
                        ProgressView().tint(Theme.textSecondary).frame(maxWidth: .infinity).padding(.top, 45)
                    }
                }
                .padding(.horizontal, Theme.marginScreen)
            }
            .scrollDismissesKeyboard(.interactively)
            if let plan {
                Composer(api: api, sessionID: nil, channelID: plan.channel,
                         placeholder: "Message #\(channelName(plan.channel))",
                         deliver: { text, voice, heard in
                             try await source.send(plan.id, text: text, voice: voice, heard: heard)
                         },
                         call: .to(.task(plan: plan.id, channel: plan.channel))) {
                    await load()
                }
            }
        }
        .overlay(alignment: .top) { topBar }
        .background(alignment: .bottom) {
            VStack(spacing: 0) {
                Theme.bg
                LinearGradient(colors: [Theme.bg, Theme.bgBottom], startPoint: .top, endPoint: .bottom)
                    .frame(height: 90)
            }
            .ignoresSafeArea()
        }
        .toolbar(.hidden, for: .navigationBar)
        .nativeDetails(toolItem: $toolItem, commandList: $commandList)
        .sheet(item: $editing) { d in
            StepEditor(draft: d, plan: plan) { e in await apply(e) }
                .presentationDetents([.large])
        }
        .sheet(isPresented: $editingTrigger) {
            if let plan {
                TriggerEditor(trigger: plan.trigger, channel: plan.channel, channels: liveChannels) { t in
                    await apply(PlanEdit(op: "trigger", trigger: t))
                }
                .presentationDetents([.medium, .large])
            }
        }
        .confirmationDialog("Delete this task?", isPresented: $confirmDelete, titleVisibility: .visible) {
            Button("Delete task", role: .destructive) {
                Task {
                    try? await source.delete(planID)
                    dismiss()
                }
            }
        } message: {
            Text("Its plan, runs and history go too.")
        }
        .task {
            allChannels = channels
            await followEvents(api, live: source.live, when: refreshes) { await load() }
        }
        #if DEBUG
        .onChange(of: replies) { _, _ in SessionPerfStats.increment(planID, "renders") }
        #endif
        // A container: its own id must not replace its children's.
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("taskPage")
    }

    private var liveChannels: [Channel] { allChannels.filter { !$0.isArchived && !$0.isPending } }

    private func channelName(_ id: String) -> String { SessionBoard.channelName(id, channels: allChannels) }

    /// This task's events, its channel's (the conversation's replies) and
    /// every approval's.
    private func refreshes(_ e: ServerEvent) -> Bool {
        if e.type.hasPrefix("machine."), let machine = e.status,
           workers.values.contains(where: { $0.machine == machine }) {
            return true
        }
        if let id = e.session, e.type.hasPrefix("session."), messages.contains(where: { $0.session == id }) {
            return ["session.status", "session.prompt", "session.permissions", "session.watchdog", "session.replaced"]
                .contains(e.type)
        }
        return e.plan == planID || e.type.hasPrefix("request.")
            || (e.channel != nil && e.channel == plan?.channel && e.type == "session.status")
            || (e.channel != nil && e.channel == plan?.channel && e.type.hasPrefix("task."))
            || (e.type == "speak" && e.channel != nil && e.channel == plan?.channel)
    }

    // MARK: top bar

    private var topBar: some View {
        HStack(spacing: 10) {
            barButton("chevron.left", label: "Back") { dismiss() }
            Spacer(minLength: 0)
            if let plan {
                Menu {
                    if plan.isTimed {
                        if plan.paused {
                            Button { Task { await op("resume") } } label: { Label("Resume", systemImage: "play") }
                        } else {
                            Button { Task { await op("pause") } } label: { Label("Pause", systemImage: "pause") }
                        }
                    }
                    Button { editingTrigger = true } label: { Label("When it runs…", systemImage: "clock") }
                    Button(role: .destructive) { confirmDelete = true } label: { Label("Delete…", systemImage: "trash") }
                } label: {
                    barIcon("ellipsis")
                }
                .accessibilityLabel("More")
            }
        }
        .padding(.horizontal, Theme.marginScreen)
        .padding(.top, 4)
        .frame(height: Self.barHeight, alignment: .top)
        // `scrimTop` hides what scrolls under the bar: solid behind the
        // buttons, fading out just below them.
        .background(alignment: .top) {
            VStack(spacing: 0) {
                Theme.scrimTop
                LinearGradient(colors: [Theme.scrimTop, Theme.scrimTop.opacity(0)], startPoint: .top, endPoint: .bottom)
                    .frame(height: 20)
            }
            .padding(.bottom, -20)
            .ignoresSafeArea(edges: .top)
            .allowsHitTesting(false)
        }
    }

    private func barIcon(_ icon: String) -> some View {
        Image(systemName: icon)
            .font(.system(size: Theme.glyphBar, weight: .regular))
            .foregroundStyle(Theme.iconPrimary)
            .frame(width: Theme.sizeTopBarButton, height: Theme.sizeTopBarButton)
            .sessionGlass(Circle())
            .contentShape(Circle())
    }

    private func barButton(_ icon: String, label: String, action: @escaping () -> Void) -> some View {
        Button(action: action) { barIcon(icon) }
            .buttonStyle(.plain)
            .accessibilityLabel(label)
    }

    // MARK: content

    @ViewBuilder
    private func content(_ p: Plan) -> some View {
        heading(p)
        if let note {
            noteCard(note)
                .padding(.top, Theme.space16)
        }
        ForEach(p.waitingApprovals, id: \.step) { w in
            approval(p, w).padding(.top, Theme.space16)
        }
        section("Plan", trailing: AnyView(addStepButton(p)))
        steps(p)
        if !p.runs.isEmpty {
            section("Runs")
            runs(p)
        }
        if p.revisions.count > 1 {
            section("Changes")
            changes(p)
        }
        if !p.log.isEmpty {
            section("Log")
            logLines(p)
        }
        if !messages.isEmpty {
            section("Conversation")
            conversation(p)
        }
    }

    private func heading(_ p: Plan) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(p.title.isEmpty ? "New task" : p.title)
                .typeStyle(Typography.title)
                .foregroundStyle(Theme.textPrimary)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("taskTitle")
            HStack(spacing: 8) {
                ChannelBadge(look: .of(channel: p.channel, in: allChannels))
                Button { editingTrigger = true } label: {
                    HStack(spacing: 5) {
                        Image(systemName: p.paused ? "pause.circle" : p.isTimed ? "clock" : "hand.tap")
                            .font(.system(size: 12))
                        Text(triggerLine(p))
                            .typeStyle(Typography.footnote)
                            .lineLimit(2)
                    }
                    .foregroundStyle(Theme.textSecondary)
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("taskTrigger")
            }
            if p.paused, let why = p.pausedWhy, !why.isEmpty {
                Text("Paused: \(why)")
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.warningSalmon)
            }
            if let held = p.openRun?.steps.first(where: { $0.state == "needs_ssh" }),
               let task = held.task {
                Text(PlanText.stepState(held.state))
                    .typeStyle(Typography.footnote).foregroundStyle(Theme.warningSalmon)
                pill("Skip step and dependents", icon: "forward.end", id: "skipSSH", light: false) {
                    Task { await op("skip-ssh/\(task)") }
                }
                .disabled(busy)
            }
            HStack(spacing: 10) {
                if p.openRun != nil {
                    pill("Cancel run", icon: "stop.fill", id: "cancelRun", light: false) { Task { await op("cancel") } }
                } else {
                    pill("Run now", icon: "play.fill", id: "runTask", light: true) { Task { await op("run") } }
                        .disabled(p.steps.isEmpty)
                }
                if p.isTimed {
                    pill(p.paused ? "Resume" : "Pause", icon: p.paused ? "play" : "pause", id: "pauseTask", light: false) {
                        Task { await op(p.paused ? "resume" : "pause") }
                    }
                }
            }
            .padding(.top, 4)
            .disabled(busy)
        }
        .padding(.top, Theme.space8)
    }

    private func triggerLine(_ p: Plan) -> String {
        let when = PlanText.trigger(p.trigger, channelName: channelName)
        if p.paused { return when + " · paused" }
        if p.isTimed, let next = ServerTime.parse(p.trigger.next_run) {
            return when + " · next run " + PlanText.dayAndTime(next, now: Date())
        }
        return when
    }

    private func pill(_ title: String, icon: String, id: String, light: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Image(systemName: icon).font(.system(size: 12, weight: .semibold))
                Text(title).typeStyle(Typography.bodyStrong)
            }
            .foregroundStyle(light ? Theme.iconOnLight : Theme.textPrimary)
            .padding(.horizontal, 16)
            .frame(height: 36)
            .background(light ? Theme.onLight : Theme.buttonFill, in: Capsule())
            .contentShape(Capsule())
        }
        .buttonStyle(RowDim())
        .accessibilityIdentifier(id)
    }

    private func section(_ title: String, trailing: AnyView? = nil) -> some View {
        HStack {
            Text(title)
                .typeStyle(Typography.bodyLarge)
                .foregroundStyle(Theme.textSystemSecondary)
                .accessibilityAddTraits(.isHeader)
            Spacer()
            trailing
        }
        .padding(.leading, 21).padding(.trailing, 6)
        .padding(.top, 27)
        .padding(.bottom, 9)
    }

    private func noteCard(_ text: String) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "info.circle").foregroundStyle(Theme.accentBright)
            Text(text)
                .typeStyle(Typography.footnote)
                .foregroundStyle(Theme.textPrimary)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            Button { withAnimation(Motion.fade) { note = nil } } label: {
                Image(systemName: "xmark").font(.system(size: 11, weight: .semibold)).foregroundStyle(Theme.iconSecondary)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Hide note")
        }
        .padding(14)
        .background(Theme.cardSystem, in: RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("taskNote")
    }

    /// A step that waits for his yes: Allow / Not now (POST /requests/{id}).
    private func approval(_ p: Plan, _ w: RunStep) -> some View {
        let request = w.request ?? ""
        return VStack(alignment: .leading, spacing: 10) {
            Text("Step \(TaskBoard.stepNumber(w.step, in: p)) waits for your yes")
                .typeStyle(Typography.footnoteEmphasis)
                .foregroundStyle(Theme.accentBright)
            Text(p.step(w.step)?.text ?? w.text ?? w.step)
                .typeStyle(Typography.body)
                .foregroundStyle(Theme.textPrimary)
                .fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 10) {
                pill("Allow", icon: "checkmark", id: "approve-\(request)", light: true) {
                    Task { await answer(request, allow: true) }
                }
                pill("Not now", icon: "xmark", id: "deny-\(request)", light: false) {
                    Task { await answer(request, allow: false) }
                }
            }
            .disabled(busy)
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.cardSystem, in: RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous)
            .strokeBorder(Theme.accent.opacity(0.5), lineWidth: 1))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("approval-\(w.step)")
    }

    // MARK: steps

    private func addStepButton(_ p: Plan) -> some View {
        Button { editing = StepDraft(plan: p, step: nil) } label: {
            Label("Add a step", systemImage: "plus")
                .typeStyle(Typography.footnoteEmphasis)
                .foregroundStyle(Theme.textSecondary)
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("addStep")
    }

    @ViewBuilder
    private func steps(_ p: Plan) -> some View {
        if p.steps.isEmpty {
            Text("No steps yet: tell the channel what to do, and it writes them.")
                .typeStyle(Typography.footnote)
                .foregroundStyle(Theme.textTertiary)
                .padding(.leading, 21)
        } else {
            VStack(spacing: 0) {
                ForEach(Array(p.steps.enumerated()), id: \.element.id) { i, s in
                    StepRow(plan: p, step: s, number: i + 1, last: i == p.steps.count - 1,
                            edit: { editing = StepDraft(plan: p, step: s) },
                            undo: { rev in Task { await undo(rev) } })
                }
            }
            .background(Theme.cardSystem, in: RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
            .clipShape(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
        }
    }

    // MARK: conversation

    private func conversation(_ p: Plan) -> some View {
        let fill = allChannels.first { $0.id == p.channel }
            .map { Theme.bubbleUser(for: Color(sidebarHex: SidebarStore.look($0).color)) } ?? Theme.bubbleUserMain
        let deliveries = Dictionary(grouping: messages, by: { $0.session ?? "" })
        return VStack(alignment: .leading, spacing: Theme.gapMessages) {
            ForEach(messages) { m in
                let reply = replies[m.session ?? ""]?[m.id]
                let turn = PlanTurn(message: m, items: reply?.items ?? [])
                VStack(alignment: .leading, spacing: Theme.gapSameReply) {
                    if m.isPlanning {
                        UserBubble(text: m.text, fill: fill, voice: m.voice == true)
                    } else {
                        Label("Step \(m.step ?? "")", systemImage: "play.circle")
                            .typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary)
                        ReplyCard(text: m.text)
                    }
                    if m.assistant == true && (m.session ?? "").isEmpty {
                        Text("Switchboard").typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary)
                    }
                    if let delegation = m.delegation {
                        Text(delegation.summary).typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary)
                    }
                    if let request = delegationRequests[m.id], m.delegation?.state == "awaiting_approval" {
                        ActionApprovalCard(request: request, answering: busy) { allow in
                            await answer(request.id, allow: allow)
                        }
                    }
                    NativeTranscriptView(rows: reply?.rows ?? [],
                                         onTool: { toolItem = $0 },
                                         onGroup: { commandList = CommandList(members: $0) })
                    if let reply = turn.fallback {
                        ReplyCard(text: reply)
                    }
                    if let worker = workers[m.session ?? ""], worker.status == "waiting" {
                        let reminders = Set((m.incidents ?? []).compactMap(\.request))
                        ForEach(worker.pendingPermissions.filter {
                            turn.requests.contains($0.request) || reminders.contains($0.request)
                        }) { permission in
                            PromptCard(session: worker, busy: answering, permission: permission, allowLabel: "Allow") {
                                await answerWorker(worker, allow: $0, request: permission.request)
                            }
                        }
                        if !worker.isStructured && m.status == "waiting" && worker.pendingPermissions.isEmpty {
                            PromptCard(session: worker, busy: answering, allowLabel: "Allow") {
                                await answerWorker(worker, allow: $0, request: nil)
                            }
                        }
                    }
                    ForEach((m.incidents ?? []).filter { $0.kind != "permission" }) { incident in
                        WorkerIncidentRow(incident: incident)
                    }
                    if m.delegation == nil && turn.items.isEmpty && turn.fallback == nil && m.isOpen {
                        Text(m.status == "queued" ? "Queued" : "Working…")
                            .typeStyle(Typography.footnote).foregroundStyle(Theme.textTertiary)
                    } else if let n = m.note, !n.isEmpty,
                              m.status == "failed" || (turn.fallback == nil && !turn.items.contains { $0.type == "assistant_text" }) {
                        Text(n).typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary)
                    }
                }
                .accessibilityElement(children: .contain)
                .accessibilityIdentifier("message-\(m.id)")
            }
            if let answerError {
                Text(answerError).typeStyle(Typography.footnote).foregroundStyle(Theme.destructive)
            }
        }
        .background {
            // One snapshot per worker, one stream for each active worker.
            ForEach(deliveries.keys.sorted(), id: \.self) { id in
                if let worker = workers[id], worker.isStructured, let group = deliveries[id] {
                    Color.clear.task(id: WorkerFollowID(messages: group, live: worker.isLive)) {
                        await follow(worker, messages: group)
                    }
                }
            }
        }
    }

    private struct WorkerFollowID: Equatable {
        let messages: [PlanMessage]
        let live: Bool
    }

    private struct WorkerReply: Equatable, Sendable {
        let items: [NativeItem]
        let rows: [NativeRow]
    }

    private struct WorkerDisplay: Sendable {
        let seq: Int64
        let replies: [String: WorkerReply]
        let keepFollowing: Bool
    }

    /// Keep the full journal local to its reader. Only this plan's items
    /// survive in view state once an old worker's snapshot has been read.
    private func follow(_ worker: AgentSession, messages: [PlanMessage]) async {
        let id = worker.id
        let live = messages.contains(where: \.isOpen)
        let sync = NativeTranscriptSync()
        await sync.follow(api.nativeTranscriptSource(session: id), project: { transcript in
            let turns = PlanTurn.map(messages, transcripts: [id: transcript])
            let replies = Dictionary(uniqueKeysWithValues: turns.map { turn in
                (turn.id, WorkerReply(items: turn.items, rows: NativeRow.build(turn.items)))
            })
            return WorkerDisplay(seq: transcript.seq, replies: replies,
                                 keepFollowing: worker.isLive && (live || turns.contains(where: \.ownsTail)))
        }, publish: { display, _ in
            guard !Task.isCancelled else { return false }
            replies[id] = display.replies
            #if DEBUG
            SessionPerfStats.publish(id, display.seq)
            #endif
            return display.keepFollowing
        })
    }

    private func answerWorker(_ worker: AgentSession, allow: Bool, request: String?) async {
        guard !answering else { return }
        answering = true
        defer { answering = false }
        do {
            try await api.answer(session: worker.id, allow: allow,
                                 prompt: request == nil ? worker.prompt : nil, request: request)
            answerError = nil
            await load()
        } catch {
            answerError = error.localizedDescription
        }
    }

    // MARK: runs, changes, log

    private func runs(_ p: Plan) -> some View {
        let recent = p.runs.sorted { $0.n > $1.n }
        return VStack(spacing: Theme.space8) {
            ForEach(recent) { r in
                let open = r.id == recent.first?.id || openRuns.contains(r.id)
                VStack(alignment: .leading, spacing: 8) {
                    Button {
                        withAnimation(Motion.list.animation) {
                            if openRuns.contains(r.id) { openRuns.remove(r.id) } else { openRuns.insert(r.id) }
                        }
                    } label: {
                        HStack(spacing: 6) {
                            Text("Run \(r.n)").typeStyle(Typography.bodyStrong).foregroundStyle(Theme.textPrimary)
                            Text("· " + (r.steps.contains { $0.state == "needs_ssh" } ? "Waiting for SSH renewal" : PlanText.runStatus(r.status))).typeStyle(Typography.footnote)
                                .foregroundStyle(runColor(r.status))
                            Spacer()
                            if let at = ServerTime.parse(r.ended ?? r.started) {
                                Text(Ago.text(at, now: Date())).typeStyle(Typography.caption).foregroundStyle(Theme.textTertiary)
                            }
                        }
                    }
                    .buttonStyle(.plain)
                    if open {
                        ForEach(r.steps, id: \.step) { st in
                            HStack(alignment: .firstTextBaseline, spacing: 8) {
                                StateGlyph(state: st.state).frame(width: 14)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(p.step(st.step)?.text ?? st.text ?? st.step)
                                        .typeStyle(Typography.footnote).foregroundStyle(Theme.textPrimary)
                                    Text(PlanText.stepState(st.state) + (st.state == "needs_ssh" ? "" : st.result.map { ": " + $0 } ?? ""))
                                        .typeStyle(Typography.caption).foregroundStyle(Theme.textSecondary)
                                }
                            }
                        }
                        if let n = r.note, !n.isEmpty {
                            Text(n).typeStyle(Typography.caption).foregroundStyle(Theme.textTertiary)
                        }
                    }
                }
                .padding(14)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Theme.cardSystem, in: RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous))
                .accessibilityElement(children: .contain)
                .accessibilityIdentifier("run-\(r.n)")
            }
        }
    }

    private func runColor(_ s: String) -> Color {
        switch s {
        case "done": Theme.success
        case "failed": Theme.danger
        case "waiting": Theme.accentBright
        default: Theme.textSecondary
        }
    }

    private func changes(_ p: Plan) -> some View {
        let all = p.revisions.sorted { $0.n > $1.n }
        let list = allChanges ? all : Array(all.prefix(5))
        return VStack(alignment: .leading, spacing: 12) {
            ForEach(list) { r in
                HStack(alignment: .top, spacing: 10) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(Self.describe(r, in: p)).typeStyle(Typography.footnote).foregroundStyle(Theme.textPrimary)
                        if let why = r.why, !why.isEmpty {
                            Text("“\(why)”").typeStyle(Typography.caption).foregroundStyle(Theme.textSecondary)
                        }
                    }
                    Spacer(minLength: 0)
                    if p.canUndo(r.n) {
                        UndoButton(rev: r.n) { Task { await undo(r.n) } }
                    }
                }
            }
            if all.count > list.count {
                Button("Show all \(all.count) changes") { withAnimation(Motion.list.animation) { allChanges = true } }
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.textTertiary)
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.cardSystem, in: RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
    }

    /// "channel changed step 3", "you added step 2", "you undid change 4".
    static func describe(_ r: PlanRevision, in p: Plan) -> String {
        let who = PlanText.author(r.author)
        let step = r.step.map { "step " + TaskBoard.stepNumber($0, in: p) } ?? "a step"
        switch r.op {
        case "create": return "\(who) made the task"
        case "add": return "\(who) added \(step)"
        case "edit": return "\(who) changed \(step)"
        case "remove": return "\(who) removed \(r.before.map { "“\($0.text)”" } ?? step)"
        case "trigger": return "\(who) changed when it runs"
        case "title": return "\(who) renamed it"
        case "undo": return "\(who) undid change \(r.undoes ?? 0)"
        default: return "\(who): \(r.op)"
        }
    }

    private func logLines(_ p: Plan) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(p.log.reversed().enumerated()), id: \.offset) { _, l in
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(ServerTime.parse(l.time).map { Ago.text($0, now: Date()) } ?? "")
                        .typeStyle(Typography.caption).foregroundStyle(Theme.textTertiary)
                        .frame(width: 70, alignment: .leading)
                    Text(l.text).typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary)
                }
            }
        }
        .padding(.leading, 21)
    }

    // MARK: acting

    private func load() async {
        do {
            async let p = source.plan(planID)
            async let m = source.messages(planID)
            async let c = source.channels()
            let loadedPlan = try await p
            plan = loadedPlan
            messages = (try? await m) ?? messages
            if let chans = try? await c { allChannels = chans }
            if source.live, messages.contains(where: { !($0.session ?? "").isEmpty }),
               let sessions = try? await api.sessions() {
                let ids = Set(messages.compactMap(\.session))
                workers = Dictionary(uniqueKeysWithValues: sessions.filter { ids.contains($0.id) }.map { ($0.id, $0) })
            }
            let awaiting = Set(messages.filter { $0.delegation?.state == "awaiting_approval" }.map(\.id))
            if awaiting.isEmpty {
                delegationRequests = [:]
            } else if source.live, let requests = try? await api.actionRequests() {
                let matching = ActionRequests.pending(requests, channel: loadedPlan.channel)
                    .filter { $0.isChannelDelegation && awaiting.contains($0.target) }
                delegationRequests = Dictionary(matching.map { ($0.target, $0) }, uniquingKeysWith: { first, _ in first })
            }
            error = nil
        } catch {
            self.error = "Can't read this task: \(error.localizedDescription)"
        }
    }

    private func apply(_ e: PlanEdit) async {
        busy = true
        defer { busy = false }
        do {
            let res = try await source.edit(planID, e)
            withAnimation(Motion.list.animation) {
                plan = res.plan
                note = res.note
            }
        } catch {
            note = error.localizedDescription
        }
    }

    private func undo(_ rev: Int) async {
        busy = true
        defer { busy = false }
        do {
            let res = try await source.undo(planID, rev: rev)
            withAnimation(Motion.list.animation) {
                plan = res.plan
                note = res.note
            }
        } catch {
            note = error.localizedDescription
        }
    }

    private func op(_ name: String) async {
        busy = true
        defer { busy = false }
        do {
            let p = try await source.op(planID, name)
            withAnimation(Motion.list.animation) { plan = p }
        } catch {
            note = error.localizedDescription
        }
    }

    private func answer(_ request: String, allow: Bool) async {
        guard !busy else { return }
        busy = true
        defer { busy = false }
        do {
            try await source.answer(request: request, allow: allow)
            await load()
        } catch {
            await load()
            note = error.localizedDescription
        }
    }
}

/// "Undo" on a change the channel (or anyone) made.
private struct UndoButton: View {
    let rev: Int
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text("Undo")
                .typeStyle(Typography.footnoteEmphasis)
                .foregroundStyle(Theme.textPrimary)
                .padding(.horizontal, 12)
                .frame(height: 28)
                .overlay(Capsule().strokeBorder(Theme.chipStroke, lineWidth: 1))
                .contentShape(Capsule())
        }
        .buttonStyle(RowDim())
        .accessibilityIdentifier("undo-\(rev)")
    }
}

/// One step: its state in the open run, its text, what it needs and waits
/// on, who changed it last and why (with Undo), and whether it's locked.
private struct StepRow: View {
    let plan: Plan
    let step: PlanStep
    let number: Int
    let last: Bool
    let edit: () -> Void
    let undo: (Int) -> Void

    var body: some View {
        let state = plan.runState(step.id)
        let locked = plan.isLocked(step.id)
        HStack(alignment: .top, spacing: 12) {
            ZStack {
                if let state {
                    StateGlyph(state: state.state)
                } else {
                    Text("\(number)")
                        .typeStyle(Typography.footnoteEmphasis)
                        .foregroundStyle(Theme.textTertiary)
                }
            }
            .frame(width: 22, height: 22)
            .padding(.top, 1)
            VStack(alignment: .leading, spacing: 5) {
                Text(step.text)
                    .typeStyle(Typography.body)
                    .foregroundStyle(locked ? Theme.textSecondary : Theme.textPrimary)
                    .fixedSize(horizontal: false, vertical: true)
                let tags = self.tags(state: state, locked: locked)
                if !tags.isEmpty {
                    Text(tags.joined(separator: " · "))
                        .typeStyle(Typography.caption)
                        .foregroundStyle(Theme.textSecondary)
                }
                if let rev = plan.otherAuthorsChange(step) {
                    HStack(alignment: .top, spacing: 8) {
                        VStack(alignment: .leading, spacing: 1) {
                            Text(PlanText.author(step.author))
                                .typeStyle(Typography.caption)
                                .foregroundStyle(Theme.accentBright)
                            if let why = step.why ?? rev.why, !why.isEmpty {
                                Text(why)
                                    .typeStyle(Typography.caption)
                                    .foregroundStyle(Theme.textSecondary)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                        }
                        Spacer(minLength: 0)
                        UndoButton(rev: rev.n) { undo(rev.n) }
                    }
                    .padding(.top, 2)
                    .accessibilityElement(children: .contain)
                    .accessibilityIdentifier("author-\(step.id)")
                }
            }
            Spacer(minLength: 0)
            if locked {
                Image(systemName: "lock.fill")
                    .font(.system(size: 12))
                    .foregroundStyle(Theme.iconTertiary)
                    .padding(.top, 4)
                    .accessibilityLabel("Locked")
                    .accessibilityIdentifier("locked-\(step.id)")
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 13)
        .overlay(alignment: .bottom) {
            if !last { SeparatorLine().padding(.leading, 50) }
        }
        .contentShape(Rectangle())
        .onTapGesture(perform: edit)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("step-\(step.id)")
    }

    /// "Done in this run · locked", "Needs your yes", "After step 1", "Replaces step 1".
    private func tags(state: RunStep?, locked: Bool) -> [String] {
        var out: [String] = []
        if let state {
            out.append(PlanText.stepState(state.state) + (locked ? " in this run · locked" : ""))
        }
        if step.needsApproval && state?.state != "waiting" { out.append("Needs your yes") }
        if !step.dependsOn.isEmpty {
            out.append("After step " + step.dependsOn.map { TaskBoard.stepNumber($0, in: plan) }.joined(separator: ", "))
        }
        if let r = step.replaces, !r.isEmpty { out.append("Replaces step " + TaskBoard.stepNumber(r, in: plan)) }
        return out
    }
}

/// A step's state in a run, as a small glyph.
private struct StateGlyph: View {
    let state: String

    var body: some View {
        switch state {
        case "done", "approved":
            Image(systemName: "checkmark.circle.fill").font(.system(size: 15))
                .symbolRenderingMode(.palette).foregroundStyle(Theme.cardSystem, Theme.success)
        case "running":
            TaskRing(color: Theme.success, lineWidth: 1.8, track: true).frame(width: 15, height: 15)
        case "waiting":
            Image(systemName: "hand.raised.circle.fill").font(.system(size: 15))
                .symbolRenderingMode(.palette).foregroundStyle(Theme.cardSystem, Theme.accent)
        case "failed":
            Image(systemName: "xmark.circle.fill").font(.system(size: 15))
                .symbolRenderingMode(.palette).foregroundStyle(Theme.cardSystem, Theme.danger)
        case "skipped":
            Image(systemName: "arrow.uturn.forward.circle").font(.system(size: 15)).foregroundStyle(Theme.iconTertiary)
        case "redone":
            Image(systemName: "arrow.clockwise.circle").font(.system(size: 15)).foregroundStyle(Theme.iconSecondary)
        default:
            Circle().stroke(Theme.iconTertiary, style: StrokeStyle(lineWidth: 1.3, dash: [2.36, 2.36]))
                .frame(width: 13, height: 13)
        }
    }
}

// MARK: - Editing a step

/// The step editor's subject: a step of the plan, or a new one.
struct StepDraft: Identifiable {
    let plan: Plan
    let step: PlanStep?
    var id: String { step?.id ?? "new" }
}

private struct StepEditor: View {
    let draft: StepDraft
    let plan: Plan?
    let save: (PlanEdit) async -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var text = ""
    @State private var needsApproval = false
    @State private var dependsOn: Set<String> = []

    private var others: [PlanStep] { (plan ?? draft.plan).steps.filter { $0.id != draft.step?.id } }
    private var locked: Bool { draft.step.map { (plan ?? draft.plan).isLocked($0.id) } ?? false }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("What the channel should do", text: $text, axis: .vertical)
                        .lineLimit(2...8)
                        .accessibilityIdentifier("stepText")
                    Toggle("Needs your yes before it runs", isOn: $needsApproval)
                        .accessibilityIdentifier("stepNeedsApproval")
                } footer: {
                    if locked {
                        Text("This step is done in the run going now: your change becomes a new step after it.")
                    }
                }
                if !others.isEmpty {
                    Section("Runs after") {
                        ForEach(others) { s in
                            Toggle(isOn: Binding(get: { dependsOn.contains(s.id) },
                                                 set: { on in if on { dependsOn.insert(s.id) } else { dependsOn.remove(s.id) } })) {
                                Text("\(TaskBoard.stepNumber(s.id, in: plan ?? draft.plan)). \(s.text)").lineLimit(2)
                            }
                        }
                    }
                }
                if let step = draft.step {
                    Section {
                        Button("Remove this step", role: .destructive) {
                            Task {
                                await save(PlanEdit(op: "remove", step: step.id))
                                dismiss()
                            }
                        }
                        .accessibilityIdentifier("removeStep")
                    }
                }
            }
            .navigationTitle(draft.step == nil ? "New step" : "Step \(TaskBoard.stepNumber(draft.step!.id, in: plan ?? draft.plan))")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save") {
                        Task {
                            await save(edit)
                            dismiss()
                        }
                    }
                    .disabled(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    .accessibilityIdentifier("saveStep")
                }
            }
        }
        .onAppear {
            text = draft.step?.text ?? ""
            needsApproval = draft.step?.needsApproval ?? false
            dependsOn = Set(draft.step?.dependsOn ?? [])
        }
    }

    /// Only what changed goes (the server refuses an edit that changes nothing).
    private var edit: PlanEdit {
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        let deps = others.map(\.id).filter(dependsOn.contains)
        guard let s = draft.step else {
            return PlanEdit(op: "add", text: t, needs_approval: needsApproval, depends_on: deps)
        }
        var e = PlanEdit(op: "edit", step: s.id)
        if t != s.text { e.text = t }
        if needsApproval != s.needsApproval { e.needs_approval = needsApproval }
        if Set(deps) != Set(s.dependsOn) { e.depends_on = deps }
        return e
    }
}

// MARK: - When it runs

private struct TriggerEditor: View {
    let trigger: PlanTrigger
    let channel: String
    let channels: [Channel]
    let save: (PlanTrigger) async -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var kind = "now"
    @State private var every = "6h"
    @State private var at = Date().addingTimeInterval(3600)
    @State private var eventKind = "done"
    @State private var eventChannel = ""

    static let cadences: [(String, String)] = [("30m", "30 minutes"), ("1h", "hour"), ("3h", "3 hours"),
                                               ("6h", "6 hours"), ("12h", "12 hours"), ("24h", "day"), ("168h", "week")]

    var body: some View {
        NavigationStack {
            Form {
                Picker("Runs", selection: $kind) {
                    Text("By hand").tag("now")
                    Text("Every").tag("every")
                    Text("Once").tag("on")
                    Text("After").tag("event")
                }
                .pickerStyle(.segmented)
                .accessibilityIdentifier("triggerKind")
                switch kind {
                case "every":
                    Picker("Every", selection: $every) {
                        ForEach(Self.cadences, id: \.0) { Text($0.1).tag($0.0) }
                    }
                case "on":
                    DatePicker("On", selection: $at, in: Date()...)
                case "event":
                    Picker("When a task", selection: $eventKind) {
                        Text("is done").tag("done")
                        Text("fails").tag("failed")
                    }
                    Picker("In", selection: $eventChannel) {
                        ForEach(channels.filter { $0.id != channel }) { c in
                            Text("#" + SidebarStore.title(c)).tag(c.id)
                        }
                    }
                default:
                    Text("It runs when you tap Run now, or when the channel starts it after you say go.")
                        .foregroundStyle(Theme.textSecondary)
                }
            }
            .navigationTitle("When it runs")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save") {
                        Task {
                            await save(edited)
                            dismiss()
                        }
                    }
                    .disabled(kind == "event" && eventChannel.isEmpty)
                    .accessibilityIdentifier("saveTrigger")
                }
            }
        }
        .onAppear {
            kind = trigger.kind
            if let e = trigger.every, !e.isEmpty {
                // "6h0m0s" → "6h"; a cadence not offered is added as is.
                let short = e.replacingOccurrences(of: "m0s", with: "m").replacingOccurrences(of: "h0m", with: "h")
                every = short
            }
            if let d = ServerTime.parse(trigger.at) { at = d }
            let parts = (trigger.event ?? "").split(separator: ":", maxSplits: 1).map(String.init)
            if parts.count == 2 { eventKind = parts[0]; eventChannel = parts[1] }
            if eventChannel.isEmpty { eventChannel = channels.first { $0.id != channel }?.id ?? "" }
        }
    }

    private var edited: PlanTrigger {
        switch kind {
        case "every": return PlanTrigger(kind: "every", every: every)
        case "on":
            let f = ISO8601DateFormatter()
            return PlanTrigger(kind: "on", at: f.string(from: at))
        case "event": return PlanTrigger(kind: "event", event: "\(eventKind):\(eventChannel)")
        default: return PlanTrigger(kind: "now")
        }
    }
}

// MARK: - A new task

/// "+ New task": pick its channel, then say or type what it is; the words
/// go to the channel (POST /plans with text), which plans it with him on
/// the task's page.
struct NewTaskSheet: View {
    let api: API
    let channels: [Channel]
    let created: (Plan) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var channel: Channel?

    private var source: TaskSource { TaskSources.make(api) }

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                if let channel {
                    VStack(alignment: .leading, spacing: 12) {
                        ChannelBadge(look: .of(channel: channel.id, in: channels))
                        HarnessCaption(channel: channel).accessibilityIdentifier("taskWorker")
                        Text("What should it do? The channel plans it with you: the steps, what needs your yes, and when it runs.")
                            .typeStyle(Typography.callout)
                            .foregroundStyle(Theme.textSecondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 21 + Theme.marginScreen)
                    .padding(.top, Theme.space16)
                    Spacer()
                    Composer(api: api, sessionID: nil, channelID: channel.id, placeholder: "Describe the task",
                             deliver: { text, voice, _ in
                                 let p = try await source.create(channel: channel.id, text: text, voice: voice)
                                 created(p)
                                 dismiss()
                             },
                             call: .off) {}
                } else {
                    picker
                }
            }
            .background(Theme.sheet.ignoresSafeArea())
            .navigationTitle(channel == nil ? "New task in…" : "New task")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    if channel != nil {
                        Button { withAnimation(Motion.fade) { channel = nil } } label: { Image(systemName: "chevron.left") }
                            .accessibilityLabel("Channels")
                    } else {
                        Button("Cancel") { dismiss() }
                    }
                }
            }
        }
        .presentationDragIndicator(.visible)
        .accessibilityIdentifier("newTaskSheet")
    }

    private var picker: some View {
        ScrollView {
            VStack(spacing: 0) {
                if channels.isEmpty {
                    Text("No channels yet. Make one from the sidebar first.")
                        .typeStyle(Typography.callout)
                        .foregroundStyle(Theme.textSecondary)
                        .padding(.top, Theme.space20)
                }
                ForEach(Array(channels.enumerated()), id: \.element.id) { i, c in
                    Button { withAnimation(Motion.fade) { channel = c } } label: {
                        HStack(spacing: 12) {
                            let look = SidebarStore.look(c)
                            SidebarGlyph(icon: look.icon, color: Color(sidebarHex: look.color), size: 22)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(SidebarStore.title(c)).typeStyle(Typography.bodyLarge).foregroundStyle(Theme.textPrimary)
                                Text(SidebarStore.subtitle(c)).typeStyle(Typography.footnote)
                                    .foregroundStyle(Theme.textSecondary).lineLimit(1)
                            }
                            Spacer()
                            Image(systemName: "chevron.right").font(.system(size: 12, weight: .semibold))
                                .foregroundStyle(Theme.iconTertiary)
                        }
                        .padding(.horizontal, Theme.space20)
                        .frame(minHeight: 60)
                        .overlay(alignment: .bottom) {
                            if i < channels.count - 1 { SeparatorLine().padding(.leading, 54) }
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(RowDim())
                    .accessibilityIdentifier("newTask-channel-\(c.id)")
                }
            }
            .background(Theme.cardSystem, in: RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
            .clipShape(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
            .padding(.horizontal, Theme.marginScreen)
            .padding(.top, Theme.space12)
        }
    }
}
