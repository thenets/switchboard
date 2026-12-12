import SwiftUI

// OWNER: agent "composer" (docs/duet-ui.md). The input bar and all its
// states (typing, dictation, voice conversation, conversation ended), and
// the "Add to chat" sheet behind its +.
//
// Sizes are read from the reference recording (pixels ÷ 3): the bar is
// 52 pt tall with 16 pt margins (8 pt while the keyboard is up), its
// buttons 36 pt circles 8 pt from its ends.

enum ComposerStyle {
    static let fill = Color(white: 28 / 255)
    /// A glassy rim: lighter along the top, faint on the sides.
    static let stroke = LinearGradient(stops: [.init(color: .white.opacity(0.22), location: 0),
                                               .init(color: .white.opacity(0.07), location: 0.5),
                                               .init(color: .white.opacity(0.16), location: 1)],
                                       startPoint: .top, endPoint: .bottom)
    static let placeholder = Color(red: 139 / 255, green: 136 / 255, blue: 130 / 255)
    /// The dark round buttons inside the dictation panel.
    static let button = Color(white: 42 / 255)
    static let hint = Color(white: 37 / 255)
    static let dot = Color(red: 186 / 255, green: 183 / 255, blue: 175 / 255)

    static var capsule: some View {
        Capsule().fill(fill).strokeBorder(stroke, lineWidth: 1)
    }
    static var circle: some View {
        Circle().fill(fill).strokeBorder(stroke, lineWidth: 1)
    }
}

struct Composer: View {
    let api: API
    /// The session messages go to (the main session for Everything).
    let sessionID: String?
    /// Or a channel's queue.
    let channelID: String?
    let placeholder: String
    /// Called after something was sent, to refresh the conversation.
    let onSent: () async -> Void

    @State private var draft = ""
    @FocusState private var focused: Bool
    @State private var sending = false
    @State private var error: String?
    /// Dictation (the mic).
    @State private var voice = Voice()
    /// What was in the field when dictation started.
    @State private var beforeDictation = ""
    /// Some of the draft came from dictation: it goes as voice.
    @State private var dictated = false
    @State private var hintShown = true
    @State private var wave = WaveSamples()
    /// The hands-free conversation (the round button). The app shell's,
    /// so it outlives this view (the voice row shows it elsewhere); a
    /// composer shown without a shell keeps its own.
    @Environment(VoiceMode.self) private var shellVoice: VoiceMode?
    @State private var ownVoice = VoiceMode()
    private var voiceMode: VoiceMode { shellVoice ?? ownVoice }
    /// The orb and the in-composer voice bar show here (the main chat);
    /// elsewhere the shell's voice row shows the conversation.
    @Environment(\.voiceInComposer) private var voiceHere
    @State private var ended: Int?
    @State private var showAdd = false
    /// The main session's id, and the agent behind `sessionID`.
    @State private var mainID: String?
    @State private var agent: String?
    #if DEBUG
    @State private var demo = ComposerDemo.fromEnvironment()
    @State private var demoWords = ""
    #endif

    var body: some View {
        VStack(spacing: 0) {
            if let error = error ?? voice.problem ?? voiceMode.problem {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(.red)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 8).padding(.bottom, 8)
            }
            if conversation {
                VoiceOrb(mood: orbMood, heard: heardWords, loudness: orbLoudness)
                    .transition(.opacity)
            } else if let ended {
                EndedRow(seconds: ended) { withAnimation(.snappy) { self.ended = nil } }
                    .padding(.bottom, 20)
                    .transition(.move(edge: .bottom).combined(with: .opacity))
            }
            if conversation {
                VoiceModeBar(placeholder: placeholder, words: heardWords, muted: muted,
                             onPlus: { showAdd = true },
                             onTapField: { voiceMode.call?.interrupt() },
                             onMute: { voiceMode.call?.muted.toggle() },
                             onEnd: { endConversation() })
                    .transition(.asymmetric(insertion: .scale(scale: 0.98, anchor: .leading).combined(with: .opacity),
                                            removal: .opacity))
            } else {
                panel
            }
        }
        .padding(.horizontal, focused ? 8 : 16)
        .padding(.top, 8)
        .padding(.bottom, focused ? 8 : 12)
        .background(alignment: .top) {
            // The conversation fades out under the bar.
            LinearGradient(colors: [Theme.background.opacity(0), Theme.background],
                           startPoint: .top, endPoint: .init(x: 0.5, y: 0.35))
                .padding(.top, -24)
                .allowsHitTesting(false)
        }
        .animation(.snappy(duration: 0.35), value: conversation)
        .animation(.snappy(duration: 0.3), value: dictating)
        .animation(.snappy(duration: 0.3), value: expanded)
        .animation(.snappy(duration: 0.3), value: focused)
        .animation(.snappy(duration: 0.3), value: ended)
        .sheet(isPresented: $showAdd) { AddToChatSheet() }
        .sensoryFeedback(.impact(weight: .light), trigger: voiceMode.call?.lastSaid)
        // Again when the host learns which session it is (it loads it first).
        .task(id: sessionID) { await resolve() }
        .task { await voiceFileTest() }
        .task {
            if ProcessInfo.processInfo.environment["SB_CALL"] == "1" { await startConversation() }
        }
        .onAppear { voice.onPause = { dictationPaused() } }
        .onDisappear { voice.stopSpeaking(); if shellVoice == nil { voiceMode.stop() } }
        .onChange(of: voiceMode.endedSeconds) { _, s in if voiceHere, let s { ended = s } }
        .onChange(of: voice.transcript) { _, said in heardWhileDictating(said) }
        .onChange(of: draft) { _, now in if now.isEmpty { dictated = false } }
        // What it heard goes to the chat at once, and so does the answer.
        .onChange(of: voiceMode.call?.phase) { _, phase in
            if phase == .ended { endConversation() }
            Task { await onSent() }
        }
    }

    // MARK: state

    private var dictating: Bool {
        #if DEBUG
        if demo == .dictation { return true }
        #endif
        return voice.state != .idle
    }
    private var conversation: Bool {
        #if DEBUG
        if demo?.isConversation == true { return true }
        #endif
        return voiceMode.active && voiceHere
    }
    private var orbMood: OrbMood {
        #if DEBUG
        if let mood = demo?.mood { return mood }
        #endif
        return voiceMode.call.map { OrbMood($0.phase) } ?? .connecting
    }
    /// The real level for the orb (none in the demo).
    private var orbLoudness: (@MainActor (Date) -> Double?)? {
        #if DEBUG
        if demo != nil { return nil }
        #endif
        let mode = voiceMode
        return { mode.level(at: $0) }
    }
    private var heardWords: String {
        #if DEBUG
        if demo == .listening { return demoWords }
        #endif
        guard let call = voiceMode.call, call.phase == .listening || call.phase == .asking else { return "" }
        return call.partial
    }
    private var muted: Bool { voiceMode.call?.muted ?? false }
    private var empty: Bool { draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    /// Text on its own line above the buttons.
    private var expanded: Bool { dictating || !draft.isEmpty }
    /// Voice conversations are with the main session only.
    private var canTalk: Bool {
        channelID == nil && (sessionID == nil || agent == "main")
    }

    // MARK: the panel

    /// One rounded panel for typing and dictation. The field never moves in
    /// the view tree (it keeps focus): empty, it sits inline between + and
    /// the mic; with text, it takes a line of its own above them.
    private var panel: some View {
        VStack(spacing: 0) {
            if dictating && hintShown {
                hint
                    .padding(.horizontal, 8).padding(.top, 8)
                    .transition(.opacity)
            }
            field
                .padding(.leading, expanded ? 13 : 49)
                .padding(.trailing, expanded ? 13 : trailingInline)
                .padding(.top, dictating && hintShown ? 23 : 15)
                .padding(.bottom, expanded ? 9 + 52 : 15)
        }
        .overlay(alignment: .bottom) { buttons }
        .background(
            RoundedRectangle(cornerRadius: 26, style: .continuous)
                .fill(ComposerStyle.fill)
                .strokeBorder(ComposerStyle.stroke, lineWidth: 1)
        )
        .contentShape(RoundedRectangle(cornerRadius: 26))
        .onTapGesture { if !dictating { focused = true } }
    }

    /// Room the inline field leaves for the mic and the round button.
    private var trailingInline: CGFloat { showsRoundButton ? 92 : 52 }

    private var field: some View {
        TextField("", text: $draft,
                  prompt: Text(placeholder).foregroundStyle(ComposerStyle.placeholder),
                  axis: .vertical)
            .font(.system(size: 17))
            .foregroundStyle(dictating ? Theme.text.opacity(0.62) : Theme.text)
            .tint(Color(white: 0.68))
            .lineLimit(1...6)
            .frame(minHeight: 22)
            .focused($focused)
            .disabled(dictating)
            .accessibilityIdentifier("composerField")
    }

    private var hint: some View {
        HStack {
            Text("Say “okay send” to send")
                .font(.system(size: 13.6))
                .foregroundStyle(Color(white: 0.76))
            Spacer()
            Button { withAnimation(.snappy) { hintShown = false } } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 15, weight: .light))
                    .foregroundStyle(Color(white: 0.76))
                    .frame(width: 32, height: 32)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Hide hint")
        }
        .padding(.leading, 12).padding(.trailing, 4)
        .frame(height: 40)
        .background(RoundedRectangle(cornerRadius: 20, style: .continuous).fill(ComposerStyle.hint))
    }

    /// The row along the panel's bottom: + or ×, the waveform while
    /// dictating, the mic or ■, and the round button.
    private var buttons: some View {
        HStack(spacing: 0) {
            Group {
                if dictating {
                    darkCircle(voice.state == .finishing ? "asterisk" : "xmark", size: 17, label: "Cancel dictation") {
                        cancelDictation()
                    }
                    .disabled(voice.state == .finishing)
                } else {
                    Button { showAdd = true } label: {
                        Image(systemName: "plus")
                            .font(.system(size: 21, weight: .light))
                            .foregroundStyle(Theme.text)
                            .frame(width: 36, height: 36)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Add to chat")
                }
            }
            .padding(.leading, 8)

            ZStack {
                if dictating {
                    DictationWave(samples: wave, live: voice.state == .listening)
                        .padding(.leading, 16).padding(.trailing, 14)
                        .transition(.opacity)
                }
            }
            .frame(maxWidth: .infinity)
            .frame(height: 36)

            if dictating {
                Button { Task { await stopDictation() } } label: {
                    RoundedRectangle(cornerRadius: 3)
                        .fill(Theme.text)
                        .frame(width: 12, height: 12)
                        .frame(width: 36, height: 36)
                        .background(Circle().fill(ComposerStyle.button))
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Stop dictation")
            } else {
                Button { Task { await startDictation() } } label: {
                    Image(systemName: "mic")
                        .font(.system(size: 20))
                        .scaleEffect(x: 1.2)
                        .foregroundStyle(Theme.text)
                        .frame(width: 36, height: 36)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Dictate")
            }

            if showsRoundButton {
                roundButton
                    .padding(.leading, 8)
            }
        }
        .padding(.trailing, 8)
        .frame(height: 52)
    }

    private var showsRoundButton: Bool { !empty || dictating || canTalk }

    @ViewBuilder private var roundButton: some View {
        if empty && !dictating && canTalk {
            Button { Task { await startConversation() } } label: {
                WaveGlyph(color: Theme.background, scale: 1)
                    .frame(width: 36, height: 36)
                    .background(Circle().fill(.white))
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Start voice conversation")
            .transition(.scale(scale: 0.6).combined(with: .opacity))
        } else {
            Button { Task { dictating ? await sendDictation() : await send() } } label: {
                Image(systemName: "arrow.up")
                    .font(.system(size: 17, weight: .medium))
                    .foregroundStyle(Theme.background)
                    .frame(width: 36, height: 36)
                    .background(Circle().fill(.white.opacity(sending || voice.state == .finishing ? 0.55 : 1)))
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Send")
            .disabled(sending)
            .transition(.scale(scale: 0.6).combined(with: .opacity))
        }
    }

    private func darkCircle(_ symbol: String, size: CGFloat, label: String,
                            action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: size, weight: .light))
                .foregroundStyle(Theme.text)
                .frame(width: 36, height: 36)
                .background(Circle().fill(ComposerStyle.button))
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }

    // MARK: sending

    private func resolve() async {
        #if DEBUG
        if let demo {
            draft = demo.draft
            if demo == .ended { ended = 15 }
            if demo == .listening {
                Task {
                    while !Task.isCancelled {
                        demoWords += "word "
                        try? await Task.sleep(for: .milliseconds(220))
                    }
                }
            }
            if demo == .add { showAdd = true }
            if demo == .typing || demo == .focused { focused = true }
            if demo == .dictation {
                draft = "This is"
                wave.demo()
            }
        }
        #endif
        let env = ProcessInfo.processInfo.environment["SB_MAIN"].flatMap { $0.isEmpty ? nil : $0 }
        guard let all = try? await api.sessions() else { return }
        if let sessionID { agent = all.first { $0.id == sessionID }?.agent }
        mainID = env ?? (sessionID.flatMap { id in agent == "main" ? id : nil })
            ?? all.first { $0.agent == "main" && $0.isLive }?.id
            ?? all.first { $0.agent == "main" }?.id
    }

    private func send() async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        sending = true
        defer { sending = false }
        do {
            if let channelID {
                _ = try await api.sendChannel(channelID, text: text, voice: dictated)
            } else {
                if mainID == nil && sessionID == nil { await resolve() }
                guard let target = sessionID ?? mainID else {
                    error = "No main session to send to."
                    return
                }
                try await api.send(session: target, text: text, voice: dictated)
            }
            draft = ""
            dictated = false
            error = nil
            await onSent()
        } catch {
            self.error = error.localizedDescription
        }
    }

    // MARK: dictation

    private func startDictation() async {
        focused = false
        error = nil
        beforeDictation = draft
        wave.reset()
        wave.level = voice.level
        await voice.startListening()
    }

    private func heardWhileDictating(_ said: String) {
        guard voice.state == .listening, !said.isEmpty else { return }
        wave.kick()
        // "okay send" ends it and sends what came before.
        if let body = Self.withoutSendPhrase(said) {
            draft = join(beforeDictation, body)
            dictated = true
            Task { await sendDictation(drop: true) }
            return
        }
        draft = join(beforeDictation, said)
        dictated = true
    }

    /// A pause just keeps listening ("okay send" or ↑ sends); nothing
    /// heard at all for a while ends dictation.
    private func dictationPaused() {
        if voice.transcript.isEmpty { cancelDictation() }
    }

    private func stopDictation() async {
        let said = await voice.stopListening()
        if !said.isEmpty {
            draft = join(beforeDictation, Self.withoutSendPhrase(said) ?? said)
            dictated = true
        }
    }

    private func sendDictation(drop: Bool = false) async {
        let said = await voice.stopListening()
        if !drop, !said.isEmpty {
            draft = join(beforeDictation, Self.withoutSendPhrase(said) ?? said)
            dictated = true
        }
        await send()
    }

    private func cancelDictation() {
        Task { _ = await voice.stopListening() }
        draft = beforeDictation
        #if DEBUG
        if demo == .dictation { demo = nil; draft = "" }
        #endif
    }

    private func join(_ a: String, _ b: String) -> String {
        a.isEmpty ? b : a.hasSuffix(" ") ? a + b : a + " " + b
    }

    /// "Fix the build, okay send." → "Fix the build"; nil without the phrase.
    static func withoutSendPhrase(_ text: String) -> String? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines.union(.punctuationCharacters))
        let lower = trimmed.lowercased()
        for phrase in ["okay send", "ok send", "okay, send", "ok, send", "okay sent"] where lower.hasSuffix(phrase) {
            return String(trimmed.dropLast(phrase.count))
                .trimmingCharacters(in: .whitespacesAndNewlines.union(.punctuationCharacters))
        }
        return nil
    }

    /// SB_VOICE_FILE=<audio file>: send it as if dictated (no microphone in
    /// the simulator).
    private func voiceFileTest() async {
        guard let path = ProcessInfo.processInfo.environment["SB_VOICE_FILE"] else { return }
        try? await Task.sleep(for: .seconds(2)) // let the first load settle
        let said = await voice.transcribe(file: URL(fileURLWithPath: path))
        print("switchboard: heard (on-device: \(voice.onDevice)): \(said)")
        guard !said.isEmpty else { return }
        draft = said
        dictated = true
        await send()
    }

    // MARK: voice conversation

    private func startConversation() async {
        if mainID == nil { await resolve() }
        guard let mainID else {
            error = "No main session to talk to."
            return
        }
        voice.stopSpeaking()
        focused = false
        ended = nil
        await voiceMode.start(api: api, mainID: mainID, language: voice.language)
    }

    private func endConversation() {
        // The "Conversation ended" row follows voiceMode.endedSeconds.
        voiceMode.stop()
    }
}

// MARK: - pieces

/// The five-bar waveform glyph of the round button (and the ended row):
/// bars 2.3, 7.3, 18, 7.3, 2.5 pt high, 4.1 pt apart.
struct WaveGlyph: View {
    let color: Color
    let scale: CGFloat

    var body: some View {
        HStack(spacing: 4.1 * scale - 1.4 * scale) {
            ForEach(Array([2.4, 7.3, 18, 7.3, 2.4].enumerated()), id: \.offset) { _, h in
                Capsule().fill(color).frame(width: 1.4 * scale, height: max(1.4, h) * scale)
            }
        }
        .accessibilityHidden(true)
    }
}

/// What the dictation waveform draws: one sample per tick, newest on the
/// right; loud ones are bars, quiet ones dots. Each sample is the
/// microphone's smoothed level (Voice.level); without one, heard words
/// make it loud for a moment.
@MainActor
final class WaveSamples {
    struct Sample { let at: Date; let level: Double }
    private(set) var samples: [Sample] = []
    private var lastKick = Date.distantPast
    private var lastTick = Date.distantPast
    private var started = Date()
    /// Samples per second; with a 6 pt pitch the line moves 200 pt/s.
    static let rate = 33.0

    func reset() {
        samples = []
        lastKick = .distantPast
        started = Date()
        lastTick = started
    }

    /// The microphone, when there is one.
    var level: AudioLevel?

    func kick() { lastKick = Date() }

    /// When the newest sample was taken (a still picture draws up to it).
    var newest: Date { samples.last?.at ?? Date() }

    /// Adds the samples due by `now`.
    func advance(to now: Date) {
        if lastTick == .distantPast { lastTick = now }
        while now.timeIntervalSince(lastTick) >= 1 / Self.rate {
            lastTick += 1 / Self.rate
            let since = lastTick.timeIntervalSince(lastKick)
            var level = 0.0
            if let meter = self.level {
                level = meter.smoothed(at: lastTick)
            } else if since < 0.45 {
                let env = 1 - since / 0.45
                level = env * Double.random(in: 0.25...1)
                if Double.random(in: 0...1) < 0.18 { level = 0 }
            }
            samples.append(Sample(at: lastTick, level: level))
            if samples.count > 80 { samples.removeFirst(samples.count - 80) }
        }
    }

    /// A still picture, for the demo switch.
    func demo() {
        let levels: [Double] = [0, 0, 0, 0, 0, 0, 0, 0, 1, 0.82, 0.82, 1, 0.3, 0.27, 0.27, 0, 0.27, 0.6, 0,
                                0.9, 0.95, 0, 0.75, 0.8, 0.8, 0.33, 0.75, 0.33, 0, 0.8, 0.75, 0.75, 0.7, 0,
                                0.82, 0.3, 0.75, 0.82, 0.5]
        let now = Date()
        samples = levels.enumerated().map { i, l in
            Sample(at: now.addingTimeInterval(-Double(levels.count - i) / Self.rate), level: l)
        }
        lastTick = now
        started = now
    }
}

struct DictationWave: View {
    let samples: WaveSamples
    let live: Bool

    var body: some View {
        TimelineView(.animation(paused: !live)) { ctx in
            Canvas { g, size in
                let now = live ? ctx.date : samples.newest
                if live { samples.advance(to: now) }
                let speed = 6 * WaveSamples.rate
                let mid = size.height / 2
                for s in samples.samples.reversed() {
                    let x = size.width - CGFloat(now.timeIntervalSince(s.at)) * speed - 1.35
                    if x < 0 { break }
                    // The oldest end thins out to a dash.
                    let fade = min(1, x / 12)
                    if s.level < 0.08 {
                        let d: CGFloat = 2.67
                        let rect = CGRect(x: x - d / 2, y: mid - d / 2 * fade, width: d, height: d * fade)
                        g.fill(Path(ellipseIn: rect), with: .color(ComposerStyle.dot))
                    } else {
                        let h = max(2.67, CGFloat(s.level) * 25) * fade
                        let rect = CGRect(x: x - 1.33, y: mid - h / 2, width: 2.67, height: h)
                        g.fill(Path(roundedRect: rect, cornerRadius: 1.33), with: .color(Theme.text))
                    }
                }
            }
        }
        .accessibilityHidden(true)
    }
}

// MARK: - Add to chat

/// The + sheet: × "Add to chat" Photos, a strip of photos, Camera and
/// Add files, then Plugins, Skills and New session. Sample content.
struct AddToChatSheet: View {
    @Environment(\.dismiss) private var dismiss
    @State private var photoNoticeShown = true

    static let background = Color(white: 21 / 255)
    static let card = Color(white: 29 / 255)
    static let separator = Color(white: 46 / 255)

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    photos
                    group {
                        row("camera", "Camera", chevron: false)
                        divider
                        row("doc.badge.arrow.up", "Add files", chevron: false)
                    }
                    group {
                        NavigationLink { SampleList(title: "Plugins", items: Self.plugins) } label: {
                            row("square.grid.2x2", "Plugins", chevron: true)
                        }
                        divider
                        NavigationLink { SampleList(title: "Skills", items: Self.skills) } label: {
                            row("doc.text", "Skills", chevron: true)
                        }
                        divider
                        NavigationLink { SampleList(title: "New session", items: Self.agents) } label: {
                            row("laptopcomputer", "New session", chevron: true)
                        }
                    }
                }
                .buttonStyle(.plain)
                .padding(.horizontal, 16)
                .padding(.top, 15)
            }
            .scrollBounceBehavior(.basedOnSize)
            .safeAreaInset(edge: .top, spacing: 0) { header }
            .background(Self.background)
            .toolbar(.hidden, for: .navigationBar)
        }
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.hidden)
        .presentationCornerRadius(44)
        .presentationBackground(Self.background)
        .preferredColorScheme(.dark)
        .accessibilityIdentifier("addToChat")
    }

    private var header: some View {
        VStack(spacing: 0) {
            Capsule().fill(Color(red: 80 / 255, green: 79 / 255, blue: 82 / 255))
                .frame(width: 60, height: 5)
                .padding(.top, 5)
            ZStack {
                Text("Add to chat")
                    .font(.system(size: 17, weight: .semibold))
                    .foregroundStyle(Theme.text)
                HStack {
                    Button { dismiss() } label: {
                        Image(systemName: "xmark")
                            .font(.system(size: 19, weight: .light))
                            .foregroundStyle(Theme.text)
                            .frame(width: 44, height: 44)
                            .background(Circle().fill(Color(white: 40 / 255))
                                .strokeBorder(Color.white.opacity(0.08), lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Close")
                    Spacer()
                    Text("Photos")
                        .font(.system(size: 17))
                        .foregroundStyle(ComposerStyle.dot)
                }
            }
            .padding(.horizontal, 17)
            .padding(.top, 8)
        }
        .background(Self.background)
    }

    /// Recent photos (sample tiles) under the system's limited-access note.
    private var photos: some View {
        HStack(spacing: 1) {
            ForEach(0..<4, id: \.self) { i in
                LinearGradient(colors: Self.tiles[i], startPoint: .topLeading, endPoint: .bottomTrailing)
                    .overlay(alignment: .bottom) {
                        Image(systemName: Self.tileSymbols[i])
                            .font(.system(size: 30))
                            .foregroundStyle(.white.opacity(0.18))
                            .padding(.bottom, 18)
                    }
            }
        }
        .frame(height: 104)
        .clipShape(RoundedRectangle(cornerRadius: 24, style: .continuous))
        .overlay {
            if photoNoticeShown {
                VStack(spacing: 2) {
                    HStack(spacing: 5) {
                        Image(systemName: "photo.on.rectangle.angled")
                            .font(.system(size: 14, weight: .semibold))
                            .foregroundStyle(Theme.accent)
                        Text("Private Access to Photos")
                            .font(.system(size: 15, weight: .semibold))
                    }
                    (Text("Your photo library is shown here, but “Switchboard” can only access the items you select. ")
                     + Text("Learn more…").foregroundColor(Color(white: 0.6)))
                        .font(.system(size: 13))
                        .multilineTextAlignment(.center)
                        .lineLimit(2)
                        .minimumScaleFactor(0.85)
                    Button("OK") { withAnimation { photoNoticeShown = false } }
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(Color(white: 0.6))
                        .padding(.top, 2)
                }
                .foregroundStyle(Theme.text)
                .padding(.horizontal, 10).padding(.vertical, 8)
                .background(RoundedRectangle(cornerRadius: 16, style: .continuous).fill(Color(white: 0.14).opacity(0.9)))
                .padding(.horizontal, 16).padding(.vertical, 8)
            }
        }
    }

    private func group<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        VStack(spacing: 0) { content() }
            .background(RoundedRectangle(cornerRadius: 26, style: .continuous).fill(Self.card))
    }

    private var divider: some View {
        Rectangle().fill(Self.separator).frame(height: 1)
            .padding(.leading, 53).padding(.trailing, 20)
    }

    private func row(_ symbol: String, _ title: String, chevron: Bool) -> some View {
        HStack(spacing: 0) {
            Image(systemName: symbol)
                .font(.system(size: 19))
                .foregroundStyle(Theme.text.opacity(0.85))
                .frame(width: 32)
                .padding(.leading, 16)
            Text(title)
                .font(.system(size: 17))
                .foregroundStyle(Theme.text)
                .padding(.leading, 5)
            Spacer()
            if chevron {
                Image(systemName: "chevron.right")
                    .font(.system(size: 14, weight: .regular))
                    .foregroundStyle(Theme.secondary)
                    .padding(.trailing, 28)
            }
        }
        .frame(height: 54)
        .contentShape(Rectangle())
    }

    static let tiles: [[Color]] = [
        [Color(red: 0.55, green: 0.45, blue: 0.3), Color(red: 0.2, green: 0.18, blue: 0.15)],
        [Color(red: 0.25, green: 0.27, blue: 0.3), Color(red: 0.1, green: 0.1, blue: 0.12)],
        [Color(red: 0.85, green: 0.82, blue: 0.78), Color(red: 0.6, green: 0.42, blue: 0.3)],
        [Color(red: 0.6, green: 0.55, blue: 0.45), Color(red: 0.2, green: 0.17, blue: 0.14)],
    ]
    static let tileSymbols = ["sun.horizon", "moon.stars", "fork.knife", "person"]
    static let plugins: [(String, String)] = [
        ("server.rack", "Infrastructure checks"), ("envelope", "Mail digest"),
        ("calendar", "Calendar"), ("bubble.left.and.bubble.right", "Team chat"),
    ]
    static let skills: [(String, String)] = [
        ("hammer", "Fix a bug, red then green"), ("doc.richtext", "Write release notes"),
        ("magnifyingglass", "Review a diff"), ("arrow.triangle.branch", "Land a branch"),
    ]
    static let agents: [(String, String)] = [
        ("terminal", "opencode in sandbox"), ("terminal", "opencode in switchboard"),
        ("terminal", "opencode in dednets-mono"),
    ]
}

private struct SampleList: View {
    let title: String
    let items: [(String, String)]
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ScrollView {
            VStack(spacing: 0) {
                ForEach(Array(items.enumerated()), id: \.offset) { i, item in
                    if i > 0 {
                        Rectangle().fill(AddToChatSheet.separator).frame(height: 1)
                            .padding(.leading, 53).padding(.trailing, 20)
                    }
                    HStack(spacing: 0) {
                        Image(systemName: item.0).font(.system(size: 18))
                            .foregroundStyle(Theme.text.opacity(0.85)).frame(width: 32).padding(.leading, 16)
                        Text(item.1).font(.system(size: 17)).foregroundStyle(Theme.text).padding(.leading, 5)
                        Spacer()
                    }
                    .frame(height: 54)
                }
            }
            .background(RoundedRectangle(cornerRadius: 26, style: .continuous).fill(AddToChatSheet.card))
            .padding(16)
        }
        .background(AddToChatSheet.background)
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar(.visible, for: .navigationBar)
    }
}

// MARK: - demo switch (screenshots; DEBUG only)

#if DEBUG
/// SB_COMPOSER_DEMO=typing|dictation|connecting|listening|thinking|speaking|ended|add
/// puts the composer in that state with sample content, without a
/// microphone, for comparing against the recording.
enum ComposerDemo: String {
    case typing, focused, dictation, connecting, listening, thinking, speaking, ended, add

    static func fromEnvironment() -> ComposerDemo? {
        ProcessInfo.processInfo.environment["SB_COMPOSER_DEMO"].flatMap(ComposerDemo.init(rawValue:))
    }

    var isConversation: Bool { mood != nil }
    var mood: OrbMood? {
        switch self {
        case .connecting: .connecting
        case .listening: .listening
        case .thinking: .thinking
        case .speaking: .speaking
        default: nil
        }
    }
    var draft: String { self == .typing ? "This is listening to me now." : "" }
}

/// Hosts the Composer over sample chat cards until ChatScreen lands.
struct ComposerPreviewHost: View {
    let api: API
    var body: some View {
        VStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    ForEach(0..<3, id: \.self) { _ in
                        Text("The forge push waiting in dednets would redeploy forge while the registry route is still open.")
                            .font(.system(size: 17))
                            .foregroundStyle(Theme.text)
                            .padding(14)
                            .background(RoundedRectangle(cornerRadius: 22).fill(Theme.card))
                    }
                }
                .padding(16)
            }
            Composer(api: api, sessionID: nil, channelID: nil, placeholder: "Message Switchboard") {}
        }
        .background(Theme.background)
        .preferredColorScheme(.dark)
    }
}

#Preview {
    ComposerPreviewHost(api: API(conn: Connection(base: "https://localhost:7317", pin: ""), token: ""))
}
#endif
