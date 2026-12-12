import SwiftUI

/// One session: the conversation, a prompt to answer, and a box to send.
struct SessionView: View {
    let api: API
    let sessionID: String

    @State private var session: AgentSession?
    /// Worker starts waiting for Luiz. Shown on the main session's screen
    /// too: that is where he is when the main session asks for one.
    @State private var pendingStarts: [AgentSession] = []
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
    /// The hands-free call (main session only). SB_CALL=1 opens it at launch.
    @State private var inCall = ProcessInfo.processInfo.environment["SB_CALL"] == "1"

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

            if let session, session.status == "waiting" {
                PromptCard(session: session, busy: answering) { allow in
                    await answer(allow)
                }
            }
            if session?.agent == "main" {
                ChannelCards(api: api)
                ForEach(pendingStarts) { start in
                    PromptCard(session: start, busy: answering) { allow in
                        await answer(allow, for: start.id, prompt: "start")
                    }
                }
            }
            if let error = error ?? voice.problem {
                Text(error).font(.footnote).foregroundStyle(.red).padding(.horizontal)
            }
            composer
        }
        .navigationTitle(session?.title ?? sessionID)
        .navigationBarTitleDisplayMode(.inline)
        .fullScreenCover(isPresented: $inCall) {
            CallView(api: api, mainID: sessionID, language: voice.language) { inCall = false }
        }
        .sheet(isPresented: $showTasks) { AllTasksView(api: api) }
        .toolbar {
            if session?.agent == "main" {
                ToolbarItem(placement: .topBarTrailing) {
                    Button { showTasks = true } label: { Image(systemName: "list.bullet.rectangle") }
                        .accessibilityLabel("Tasks across channels")
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        voice.stopSpeaking()
                        inCall = true
                    } label: { Image(systemName: "phone.fill") }
                    .accessibilityLabel("Start a voice call")
                    .disabled(session?.isLive == false)
                }
            }
            ToolbarItem(placement: .topBarTrailing) { voiceMenu }
            ToolbarItem(placement: .topBarTrailing) {
                if let session { StatusBadge(status: session.status) }
            }
        }
        .task { await poll(every: 1.5) { await load() } }
        .task { await voiceFileTest() }
        .onAppear { voice.onPause = { Task { await finishTalking() } } }
        .onDisappear { voice.stopSpeaking() }
    }

    private var voiceMenu: some View {
        Menu {
            Toggle("Read replies aloud", isOn: $voice.readReplies)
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

    private var composer: some View {
        HStack(alignment: .bottom, spacing: 8) {
            if voice.state != .idle {
                Text(voice.transcript.isEmpty ? "Listening… pause to send" : voice.transcript)
                    .foregroundStyle(voice.transcript.isEmpty ? .secondary : .primary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(10)
                    .background(.red.opacity(0.12), in: RoundedRectangle(cornerRadius: 18))
            } else {
                TextField("Ask the agent…", text: $draft, axis: .vertical)
                    .focused($typing)
                    .lineLimit(1...5)
                    .padding(10)
                    .background(.quaternary, in: RoundedRectangle(cornerRadius: 18))
            }
            // Tap: listen until a short pause, then send. Hold: send on
            // release (or at a pause). Tap while listening: send now.
            MicButton(listening: voice.state == .listening) {
                if voice.state == .listening {
                    Task { await finishTalking() }
                } else if voice.state == .idle {
                    Task { await voice.startListening() }
                }
            } onRelease: { held in
                if held && voice.state == .listening {
                    Task { await finishTalking() }
                }
            }
            .disabled(session?.isLive == false)
            Button {
                Task { await send() }
            } label: {
                Image(systemName: "arrow.up.circle.fill").font(.system(size: 32))
            }
            .disabled(sending || draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                      || session?.isLive == false)
        }
        .padding()
        .background(.bar)
    }

    private func load() async {
        do {
            async let s = api.sessions()
            async let t = api.tasks(session: sessionID)
            let all = try await s
            session = all.first { $0.id == sessionID }
            pendingStarts = all.filter { $0.id != sessionID && $0.status == "waiting" && $0.prompt == "start" }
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
            if !inCall { voice.speak(t.reply!) } // the call reads its own
        }
        heardReplies = heard
    }

    private func finishTalking() async {
        let said = await voice.stopListening().trimmingCharacters(in: .whitespacesAndNewlines)
        guard !said.isEmpty else { return }
        draft = said
        await send()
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
        await send()
    }

    private func send() async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        sending = true
        defer { sending = false }
        do {
            try await api.send(session: sessionID, text: text)
            draft = ""
            await load()
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func answer(_ allow: Bool, for id: String? = nil, prompt: String? = nil) async {
        answering = true
        defer { answering = false }
        do {
            try await api.answer(session: id ?? sessionID, allow: allow, prompt: prompt)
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
        Image(systemName: listening ? "mic.fill" : "mic.circle.fill")
            .font(.system(size: listening ? 26 : 32))
            .foregroundStyle(listening ? .white : Color.accentColor)
            .frame(width: 44, height: 44)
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
            HStack {
                answer
                Spacer(minLength: 40)
            }
        }
    }

    @ViewBuilder private var answer: some View {
        if let reply = task.reply, !reply.isEmpty {
            Text(reply)
                .padding(10)
                .background(.quaternary, in: RoundedRectangle(cornerRadius: 16))
                .onTapGesture { replay(reply) }
        } else {
            HStack(spacing: 6) {
                switch task.status {
                case "queued": Text("Queued…")
                case "running": ProgressView(); Text("Working…")
                case "waiting": Image(systemName: "hand.raised.fill"); Text("Waiting for your answer")
                default: Text(task.note ?? task.status)
                }
            }
            .font(.callout)
            .foregroundStyle(.secondary)
        }
    }
}

/// A prompt on the agent's screen (permission, trust) with Allow / Deny.
struct PromptCard: View {
    let session: AgentSession
    let busy: Bool
    let answer: (Bool) async -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label(session.prompt == "start" ? "Start \(session.title) (\(session.agent), \(session.folder))?"
                  : "\((session.prompt ?? "prompt").capitalized) needs your answer",
                  systemImage: "exclamationmark.shield.fill")
                .font(.headline)
                .foregroundStyle(.orange)
            if session.prompt == "start" {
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
                    Text("Deny").frame(maxWidth: .infinity)
                }
                .buttonStyle(.bordered)
                Button {
                    Task { await answer(true) }
                } label: {
                    Text("Approve").frame(maxWidth: .infinity)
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
