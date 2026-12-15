import SwiftUI

/// One session: the conversation, a prompt to answer, and a box to send.
struct SessionView: View {
    let api: API
    let sessionID: String

    @State private var session: AgentSession?
    @AppStorage(BargeIn.settingKey) private var bargeIn = true
    /// Worker starts waiting for Luiz. Shown on the main session's screen
    /// too: that is where he is when the main session asks for one.
    @State private var pendingStarts: [AgentSession] = []
    /// Workers the main session asked to close (one card each).
    @State private var pendingStops: [AgentSession] = []
    /// Live workers, floating over the main session's screen.
    @State private var workers: [AgentSession] = []
    @FocusState private var typing: Bool
    @State private var tasks: [AgentTask] = []
    @State private var draft = ""
    @State private var error: String?
    @State private var sending = false
    @State private var answering = false
    @State private var voice = Voice()
    /// Replies already there when the screen opened, or already read aloud.
    @State private var heardReplies: Set<String>?
    /// Every channel's tasks (main session only).
    @State private var showTasks = false
    /// The hands-free conversation (main session only), in the input bar.
    /// SB_CALL=1 starts it at launch.
    @State private var voiceMode = VoiceMode()
    @State private var renameShown = false

    var body: some View {
        VStack(spacing: 0) {
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 12) {
                        if tasks.isEmpty {
                            Text("Nothing sent yet.")
                                .foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity)
                                .padding(.top, 40)
                        }
                        ForEach(tasks) { t in
                            Exchange(task: t) { voice.speak($0) }
                        }
                        Color.clear.frame(height: 1).id("bottom")
                    }
                    .padding()
                }
                .onChange(of: tasks) { proxy.scrollTo("bottom") }
            }
            .overlay {
                // Out of the way while he types or talks.
                if session?.agent == "main" && !typing && voice.state == .idle {
                    FloatingSessions(api: api, workers: workers)
                }
            }

            if let incidents = session?.incidents {
                ForEach(incidents.filter { $0.kind != "permission" }) { incident in
                    WorkerIncidentRow(incident: incident, showLink: incident.route != Route(id: sessionID))
                        .padding(.horizontal)
                }
            }
            if let session, session.status == "waiting" {
                PromptCards(session: session, busy: answering) { allow, request in
                    await answer(allow, request: request)
                }
            }
            if session?.agent == "main" {
                ChannelCards(api: api)
                ForEach(pendingStarts) { start in
                    PromptCard(session: start, busy: answering) { allow in
                        await answer(allow, for: start.id, prompt: "start")
                    }
                }
                ForEach(pendingStops) { stop in
                    PromptCard(session: stop, busy: answering, stop: true) { allow in
                        await answer(allow, for: stop.id, prompt: StopRequests.prompt)
                    }
                }
            }
            if let error = error ?? voice.problem ?? voiceMode.shownProblem {
                Text(error).font(.footnote).foregroundStyle(.red).padding(.horizontal)
            }
            composer
        }
        .navigationTitle(session?.label ?? sessionID)
        .navigationBarTitleDisplayMode(.inline)
        .toolbarTitleMenu {
            Button { renameShown = true } label: { Label("Rename…", systemImage: "pencil") }
        }
        .renameAlert(api: api, session: session, shown: $renameShown) { await load() }
        .sheet(isPresented: $showTasks) { AllTasksView(api: api) }
        .toolbar {
            if session?.agent == "main" {
                ToolbarItem(placement: .topBarTrailing) {
                    Button { showTasks = true } label: { Image(systemName: "list.bullet.rectangle") }
                        .accessibilityLabel("Tasks across channels")
                }
            }
            ToolbarItem(placement: .topBarTrailing) { voiceMenu }
            ToolbarItem(placement: .topBarTrailing) {
                if let session { StatusBadge(status: session.status) }
            }
        }
        .task { await poll(every: 1.5) { await load() } }
        .task { await voiceFileTest() }
        .onAppear { configureDictationPause() }
        .onChange(of: sessionID) { _, _ in
            voice.cancelListening()
            configureDictationPause()
        }
        .onDisappear {
            voice.cancelListening()
            voice.onPause = nil
            voice.stopSpeaking()
            voiceMode.stop()
        }
        .task {
            if ProcessInfo.processInfo.environment["SB_CALL"] == "1" { await startVoiceMode() }
        }
        // What it heard goes to the chat at once, and so does the answer.
        .onChange(of: voiceMode.call?.phase) { _, phase in
            if phase == .ended { voiceMode.stop() }
            Task { await load() }
        }
    }

    private var voiceMenu: some View {
        Menu {
            Toggle("Read replies aloud", isOn: $voice.readReplies)
            BargeInToggle(isOn: $bargeIn)
            DiagToggle()
            Picker("I speak", selection: $voice.language) {
                Text("Phone's language").tag("")
                Text("English").tag("en-US")
                Text("Português").tag("pt-BR")
            }
            Section("Voices reading replies") {
                Text("English: \(voice.voiceDescription(for: "en-US"))")
                Text("Português: \(voice.voiceDescription(for: "pt-BR"))")
            }
        } label: {
            Image(systemName: voice.readReplies ? "speaker.wave.2.fill" : "speaker.slash.fill")
        }
    }

    /// Like Claude Duet's: a rounded field with a mic for dictation, and on
    /// the right a round button that sends what's typed or, when the field
    /// is empty, starts a voice conversation right here in the chat.
    private var composer: some View {
        Group {
            if let call = voiceMode.call, voiceMode.active {
                VoiceBar(call: call) { voiceMode.stop() }
            } else {
                HStack(alignment: .bottom, spacing: 8) {
                    HStack(alignment: .bottom, spacing: 2) {
                        if voice.state != .idle {
                            Text(voice.transcript.isEmpty
                                 ? (voice.state == .finishing ? "Finishing…" : "Listening… pause to send")
                                 : voice.transcript)
                                .foregroundStyle(voice.transcript.isEmpty ? .secondary : .primary)
                                .frame(maxWidth: .infinity, minHeight: 22, alignment: .leading)
                                .padding(.vertical, 9)
                        } else {
                            TextField(session?.agent == "main" ? "Message the main session" : "Ask the agent…",
                                      text: $draft, axis: .vertical)
                                .focused($typing)
                                .lineLimit(1...5)
                                .padding(.vertical, 9)
                        }
                        // Dictation. Tap: listen until a short pause, then
                        // send. Hold: send on release. Tap while listening: send now.
                        MicButton(listening: voice.state == .listening) {
                            if voice.state == .listening {
                                Task { await finishTalking() }
                            } else if voice.state == .idle {
                                typing = false
                                Task {
                                    await voice.startListening(api: api, hints: VocabCache.shared.beginListen(.session(sessionID), source: api))
                                }
                            }
                        } onRelease: { held in
                            if held && voice.state == .listening {
                                Task { await finishTalking() }
                            }
                        }
                        .disabled(sending || session?.isLive == false || voice.state == .finishing)
                    }
                    .padding(.leading, 14).padding(.trailing, 2)
                    .background(.quaternary, in: RoundedRectangle(cornerRadius: 22))
                    rightButton
                }
            }
        }
        .padding(.horizontal, 12).padding(.vertical, 8)
        .background(.bar)
    }

    @ViewBuilder private var rightButton: some View {
        let empty = draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        if empty && session?.agent == "main" && voice.state == .idle {
            Button { Task { await startVoiceMode() } } label: {
                Image(systemName: "waveform")
                    .font(.system(size: 17, weight: .semibold))
                    .frame(width: 40, height: 40)
                    .foregroundStyle(Color(uiColor: .systemBackground))
                    .background(Color(uiColor: .label), in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Start voice conversation")
            .disabled(session?.isLive == false)
        } else {
            Button { Task { await send() } } label: {
                Image(systemName: "arrow.up")
                    .font(.system(size: 17, weight: .bold))
                    .frame(width: 40, height: 40)
                    .foregroundStyle(Color(uiColor: .systemBackground))
                    .background(Color(uiColor: .label).opacity(empty || sending ? 0.3 : 1), in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Send")
            .disabled(sending || empty || session?.isLive == false || voice.state != .idle)
        }
    }

    private func startVoiceMode() async {
        guard voice.state == .idle else { return }
        voice.stopSpeaking()
        typing = false
        await voiceMode.start(api: api, mainID: sessionID, language: voice.language)
    }

    private func load() async {
        do {
            async let s = api.sessions()
            async let t = api.tasks(session: sessionID)
            let all = try await s
            session = all.first { $0.id == sessionID }
            pendingStarts = all.filter { $0.id != sessionID && $0.status == "waiting" && $0.prompt == "start" }
            pendingStops = StopRequests.pending(all)
            // Pending starts have no terminal yet; they have their cards below.
            // Only main's own workers: a channel's float on its own page.
            workers = all.filter { $0.isLive && $0.agent != "main" && $0.channel == nil
                && !($0.status == "waiting" && $0.prompt == "start") }
            tasks = try await t
            error = nil
            readNewReplies()
        } catch {
            self.error = error.localizedDescription
        }
    }

    /// Reads aloud each reply that arrives while the screen is open.
    private func readNewReplies() {
        let replied = tasks.filter { $0.status == "done" && !($0.reply ?? "").isEmpty }
        guard var heard = heardReplies else {
            heardReplies = Set(replied.map(\.id)) // history stays quiet
            return
        }
        for t in replied where !heard.contains(t.id) {
            heard.insert(t.id)
            if !voiceMode.active { voice.speak(t.reply!) } // voice mode reads its own
        }
        heardReplies = heard
    }

    private func configureDictationPause() {
        voice.onPause = {
            if voice.transcript.isEmpty {
                voice.cancelListening()
            } else {
                await finishTalking()
            }
        }
    }

    private func finishTalking() async {
        guard let transcript = await voice.stopListening() else { return }
        let said = transcript.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !said.isEmpty else { return }
        draft = said
        await send(voice: true)
    }

    /// SB_VOICE_FILE=<audio file>: send it as if spoken (no microphone in
    /// the simulator); the reply is read aloud like any other.
    private func voiceFileTest() async {
        guard let path = ProcessInfo.processInfo.environment["SB_VOICE_FILE"] else { return }
        try? await Task.sleep(for: .seconds(2)) // let the first load settle
        let said = await voice.transcribe(file: URL(fileURLWithPath: path))
        print("switchboard: heard (on-device: \(voice.onDevice)): \(said)")
        guard !said.isEmpty else { return }
        draft = said
        await send(voice: true)
    }

    private func send(voice: Bool = false) async {
        guard !sending, self.voice.state == .idle else { return }
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        sending = true
        defer { sending = false }
        do {
            try await api.send(session: sessionID, text: text, voice: voice)
            draft = ""
            await load()
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func answer(_ allow: Bool, for id: String? = nil, prompt: String? = nil, request: String? = nil) async {
        answering = true
        defer { answering = false }
        do {
            try await api.answer(session: id ?? sessionID, allow: allow, prompt: prompt, request: request)
            await load()
        } catch {
            self.error = error.localizedDescription
        }
    }
}

/// Tap to talk (a pause sends), or hold to talk (release sends).
private struct MicButton: View {
    let listening: Bool
    let onPress: () -> Void
    /// `held` is true after a long press, false after a tap.
    let onRelease: (_ held: Bool) -> Void
    @State private var pressed = false
    @State private var pressedAt = Date()

    var body: some View {
        Image(systemName: "mic.fill")
            .font(.system(size: listening ? 15 : 17))
            .foregroundStyle(listening ? Color.white : Color.secondary)
            .frame(width: 36, height: 36)
            .background(listening ? Circle().fill(.red) : Circle().fill(.clear))
            .scaleEffect(pressed ? 1.15 : 1)
            .animation(.spring(duration: 0.2), value: pressed)
            .gesture(
                DragGesture(minimumDistance: 0)
                    .onChanged { _ in
                        if !pressed { pressed = true; pressedAt = Date(); onPress() }
                    }
                    .onEnded { _ in
                        pressed = false
                        onRelease(Date().timeIntervalSince(pressedAt) >= 0.4)
                    }
            )
            .accessibilityLabel(listening ? "Send now" : "Talk")
    }
}

/// What was sent, and what came back. Tap a reply to hear it again.
struct Exchange: View {
    let task: AgentTask
    let replay: (String) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            // The main session also speaks unasked (a worker finished): no bubble of yours then.
            if !task.text.isEmpty {
                HStack {
                    Spacer(minLength: 40)
                    Text(task.text)
                        .padding(10)
                        .background(Color.accentColor, in: RoundedRectangle(cornerRadius: 16))
                        .foregroundStyle(.white)
                }
            }
            HStack(alignment: .top) {
                VStack(alignment: .leading, spacing: 4) { answer }
                Spacer(minLength: 40)
            }
        }
    }

    @ViewBuilder private var answer: some View {
        if let activity = task.channelActivity {
            Text(activity).font(.caption).foregroundStyle(.secondary)
        }
        if let reply = task.reply, !reply.isEmpty {
            Text(reply)
                .padding(10)
                .background(.quaternary, in: RoundedRectangle(cornerRadius: 16))
                .onTapGesture { replay(reply) }
        } else if task.delegation == nil {
            HStack(spacing: 6) {
                switch task.status {
                case "queued": Text("Queued…")
                case "running": ProgressView(); Text("Thinking…")
                case "waiting": Image(systemName: "hand.raised.fill"); Text("Waiting for your answer")
                default: Text(task.note ?? task.status)
                }
            }
            .font(.callout)
            .foregroundStyle(.secondary)
        }
    }
}

/// Keep the composer reachable even when a turn asks for many approvals.
struct PromptCards: View {
    let session: AgentSession
    let busy: Bool
    var request: String? = nil
    let answer: (Bool, String?) async -> Void

    private var permissions: [WorkerPermission] {
        guard let request else { return session.pendingPermissions }
        return session.pendingPermissions.filter { $0.id == request }
            + session.pendingPermissions.filter { $0.id != request }
    }

    var body: some View {
        if permissions.isEmpty {
            PromptCard(session: session, busy: busy) { await answer($0, nil) }
        } else {
            ScrollView {
                VStack(spacing: 8) {
                    ForEach(permissions) { permission in
                        PromptCard(session: session, busy: busy, permission: permission) {
                            await answer($0, permission.request)
                        }
                        .accessibilityIdentifier("approval-\(permission.request)")
                    }
                }
            }
            .frame(maxHeight: 280)
        }
    }
}

/// A prompt on the agent's screen (permission, trust) with Allow / Deny.
struct PromptCard: View {
    let session: AgentSession
    let busy: Bool
    /// The main session's request to close it, not a prompt on its screen.
    var stop = false
    var permission: WorkerPermission? = nil
    var allowLabel = "Approve"
    var showReminder = true
    let answer: (Bool) async -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label(stop ? StopRequests.title(session)
                  : session.prompt == "start" ? "Start \(session.label) (\(session.agent), \(session.folder))?"
                  : "\((permission?.name ?? session.prompt ?? "prompt").capitalized) needs your answer",
                  systemImage: "exclamationmark.shield.fill")
                .font(.headline)
                .foregroundStyle(.orange)
            if stop {
                Text(.init(StopRequests.card(session))).font(.callout)
            } else if let permission {
                if showReminder, let reminder = session.reminder(for: permission.id) {
                    Text(reminder.summary)
                        .font(.footnote)
                        .accessibilityIdentifier("worker-reminder-\(permission.id)")
                }
                Text(permission.text)
                    .font(.system(.footnote, design: .monospaced))
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            } else if session.prompt == "start" {
                Text(session.prompt_text ?? "").font(.callout)
            } else {
                ScrollView {
                    Text(session.prompt_text ?? "")
                        .font(.system(size: 11, design: .monospaced))
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 160)
            }
            HStack {
                Button(role: .destructive) {
                    Task { await answer(false) }
                } label: {
                    Text(stop ? StopRequests.notNow : "Deny").frame(maxWidth: .infinity)
                }
                .buttonStyle(.bordered)
                Button {
                    Task { await answer(true) }
                } label: {
                    Text(stop ? StopRequests.allow : allowLabel).frame(maxWidth: .infinity)
                }
                .buttonStyle(.borderedProminent)
                .tint(.green)
            }
            .disabled(busy)
        }
        .padding()
        .background(.orange.opacity(0.08))
    }
}

/// A worker observation links into its existing session or terminal.
struct WorkerIncidentRow: View {
    let incident: WorkerIncident
    var showLink = true
    @Environment(\.openRoute) private var open

    var body: some View {
        VStack(alignment: .leading, spacing: Theme.space4) {
            if incident.manual_input == true {
                Button { open(incident.route) } label: {
                    Label("Open terminal", systemImage: "terminal")
                }
                .buttonStyle(.plain)
            }
            if showLink && incident.manual_input != true {
                Button { open(incident.route) } label: {
                    Label(incident.summary, systemImage: "exclamationmark.circle")
                        .fixedSize(horizontal: false, vertical: true)
                }
                .buttonStyle(.plain)
            } else {
                Text(incident.summary).fixedSize(horizontal: false, vertical: true)
            }
        }
        .typeStyle(Typography.footnote)
        .foregroundStyle(incident.requiresInput ? Theme.accentBright : Theme.textSecondary)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("worker-incident-\(incident.id)")
    }
}
