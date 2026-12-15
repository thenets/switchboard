import SwiftUI

// OWNER: agent "composer". The input bar and all its states (typing,
// dictation, voice conversation, conversation ended), and the "Add to chat"
// sheet behind its +. Spec: docs/design/composer.md; built from the tokens
// in Theme.swift (52 pt glass bar at `marginScreen`, `marginKeyboard` with
// the keyboard up, 36 pt discs 8 pt from its ends).

/// Values that belong to the composer alone (composer.md §3.3: "component-only").
enum ComposerStyle {
    /// The dictation panel's dark discs (× and ■).
    static let dictationDisc = Color(hex: 0x2A2A2A)
    /// The "Say “okay send” to send" pill.
    static let hintFill = Color(hex: 0x252525)
    /// Dictation: ↑ is disabled this long after the mic opens, then fades in
    /// with the hint (composer.md §6.1).
    static let micWarmUp: Duration = .milliseconds(300)
    /// The voice button stays `onLightPressed` this long before the bar splits (§6.6).
    static let voicePress: Duration = .milliseconds(250)
    /// The bar's discs bud off one after the other (§6.6).
    static let budStagger: Duration = .milliseconds(100)
    /// The Add to chat strip shows "Loading…" this long first (§6.12).
    static let stripLoading: Duration = .milliseconds(600)

    /// SF Symbols draw smaller than their point size: these sizes draw the
    /// measured glyph boxes (§3.1, §3.3, §3.4, §3.5, §3.6).
    /// + 17 × 17 pt.
    static let plusFont: CGFloat = 21
    /// × 16 × 16 pt (voice bar, dictation).
    static let closeFont: CGFloat = 20.8
    /// × 12 pt (hint), 11.7 pt (ended row), 14 pt (sheet header).
    static func closeFont(glyph: CGFloat) -> CGFloat { glyph * 1.3 }
}

/// The composer's mic, 18 × 20 pt: wider than the SF Symbol's own shape.
struct MicGlyph: View {
    var slashed = false
    var body: some View {
        Image(systemName: slashed ? "mic.slash" : "mic")
            .font(.system(size: 19.5, weight: .regular))
            .scaleEffect(x: 1.3, y: 1)
            .contentTransition(.symbolEffect(.replace))
    }
}

// MARK: - Liquid Glass (foundations §3.6)

extension EnvironmentValues {
    /// The namespace the composer's glass shapes share, so the field and the
    /// voice bar's discs morph into each other (composer.md §6.6, §6.11).
    @Entry var composerGlass: Namespace.ID? = nil
}

/// Glass ids inside the composer's `GlassEffectContainer`.
enum ComposerGlassID: String, Hashable, Sendable {
    case field, mic, end
}

extension View {
    /// The composer's glass (`glassField`): iOS 26 Liquid Glass, or a veil
    /// with the lit rim before it. `interactive` gives `motion.press`.
    func composerGlass<S: Shape>(_ shape: S, interactive: Bool = false,
                                 id: ComposerGlassID? = nil) -> some View {
        modifier(ComposerGlassModifier(shape: shape, interactive: interactive, id: id))
    }
}

private struct ComposerGlassModifier<S: Shape>: ViewModifier {
    let shape: S
    let interactive: Bool
    let id: ComposerGlassID?
    @Environment(\.composerGlass) private var namespace
    /// Brings the system glass down to `glassField` over black (#1B1B1B).
    static var tint: Color? { Color.black.opacity(0.15) }

    func body(content: Content) -> some View {
        if #available(iOS 26, *) {
            let glass = Self.tint.map { SwiftUI.Glass.regular.tint($0) } ?? .regular
            let glassed = content.glassEffect(interactive ? glass.interactive() : glass, in: shape)
            if let id, let namespace {
                glassed.glassEffectID(id, in: namespace)
            } else {
                glassed
            }
        } else {
            content.background {
                shape.fill(Theme.glassField)
                    .overlay(shape.stroke(LinearGradient(colors: [Color(hex: 0x5B5B5B), .clear, Color(hex: 0x4C4C4C)],
                                                         startPoint: .top, endPoint: .bottom),
                                          lineWidth: 1))
            }
        }
    }
}

/// A `GlassEffectContainer` on iOS 26, where glass shapes split and merge.
struct ComposerGlassContainer<Content: View>: View {
    var spacing: CGFloat = Theme.space8
    @ViewBuilder let content: Content

    var body: some View {
        if #available(iOS 26, *) {
            GlassEffectContainer(spacing: spacing) { content }
        } else {
            content
        }
    }
}

/// The white disc (voice button, ↑): `onLight`, `onLightPressed` while
/// held (or while `holding`), `onLightDisabled` while the mic warms up.
struct OnLightDisc: ButtonStyle {
    var dimmed = false
    var holding = false
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .frame(width: Theme.sizeSmallButton, height: Theme.sizeSmallButton)
            .background(Circle().fill(fill(pressed: configuration.isPressed)))
            .contentShape(Circle())
    }

    private func fill(pressed: Bool) -> Color {
        if dimmed || pressed || holding { return Theme.onLightPressed }
        return enabled ? Theme.onLight : Theme.onLightDisabled
    }
}

/// Who a composer's live conversation is with.
enum ComposerCall: Equatable {
    /// The main session (Everything).
    case main
    /// A channel or a task's conversation.
    case to(CallTarget)
    /// No conversation from here.
    case off
}

struct Composer: View {
    let api: API
    /// The session messages go to (the main session for Everything).
    let sessionID: String?
    /// Or a channel's queue.
    let channelID: String?
    let placeholder: String
    /// Somewhere else to send to (a task's conversation, a new task's first
    /// words): text, whether it was dictated, and the draft as heard.
    var deliver: ((_ text: String, _ voice: Bool, _ heard: String?) async throws -> Void)? = nil
    /// Who the round button talks to.
    var call: ComposerCall = .main
    var callCaption: String? = nil
    var onSendFailure: ((String) -> Void)? = nil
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
    /// The draft as dictation left it, before any hand fix: sent as `heard`
    /// when he edited it, so the server learns the fixes (docs/vocab.md).
    @State private var heardDraft: String?
    @State private var hintShown = true
    /// The mic is live (≈300 ms after dictation starts): the hint and ↑ fade in.
    @State private var micLive = false
    /// The voice button holds `onLightPressed` until the bar splits.
    @State private var voicePressed = false
    @Namespace private var glass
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
    @State private var showAdd = false
    /// The main session's id, and the agent behind `sessionID`.
    @State private var mainID: String?
    @State private var agent: String?
    #if DEBUG
    @State private var demo = ComposerDemo.fromEnvironment()
    @State private var demoWords = ""
    #endif

    private var liveCaption: String? {
        guard let callCaption, let count = voiceMode.call?.pendingChannelTurns, count > 0 else { return callCaption }
        return "\(callCaption) · \(count) pending"
    }

    var body: some View {
        VStack(spacing: 0) {
            if let error = error ?? voice.problem ?? voiceMode.shownProblem {
                Text(error)
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.destructive)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 8).padding(.bottom, 8)
            }
            if conversation {
                VoiceOrb(mood: orbMood, heard: heardWords, loudness: orbLoudness, destination: liveCaption)
                    .transition(VoiceOrb.exit)
            }
            ComposerGlassContainer {
            if conversation {
                VoiceModeBar(placeholder: placeholder, words: heardWords, muted: muted,
                             onPlus: { showAdd = true },
                             onTapField: { Diag.log("tap.field", tapState); voiceMode.call?.interrupt() },
                             onMute: { Diag.log("tap.mute", tapState); voiceMode.call?.muted.toggle() },
                             onEnd: { Diag.log("tap.end", tapState); endConversation() })
            } else {
                panel
            }
            }
            .environment(\.composerGlass, glass)
        }
        .padding(.horizontal, focused ? Theme.marginKeyboard : Theme.marginScreen)
        .padding(.top, Theme.space8)
        .padding(.bottom, focused ? Theme.marginKeyboard : Theme.gapComposerTab)
        .background(alignment: .top) {
            // The page turns `bgBottom` from the bar's top edge down (from
            // behind the orb in a conversation), fading in over the
            // `bgBottomFadeStart…End` band above it (composer.md §3.1).
            let fade = Theme.bgBottomFadeEnd - Theme.bgBottomFadeStart
            VStack(spacing: 0) {
                LinearGradient(colors: [Theme.bgBottom.opacity(0), Theme.bgBottom],
                               startPoint: .top, endPoint: .bottom)
                    .frame(height: fade)
                Theme.bgBottom
            }
            .padding(.top, Theme.space8 - fade)
            .allowsHitTesting(false)
        }
        .animation(Motion.morph.animation, value: conversation)
        .animation(Motion.morph.animation, value: dictating)
        .animation(Motion.morph.animation, value: expanded)
        .animation(Motion.keyboard.animation, value: focused)
        .onChange(of: dictating, initial: true) { _, now in
            micLive = false
            guard now else { return }
            Task {
                try? await Task.sleep(for: ComposerStyle.micWarmUp)
                withAnimation(Motion.fade) { micLive = dictating }
            }
        }
        .sheet(isPresented: $showAdd) { AddToChatSheet() }
        .sensoryFeedback(.impact(weight: .light), trigger: voiceMode.call?.lastSaid)
        // Again when the host learns which session it is (it loads it first).
        .task(id: sessionID) { await resolve() }
        .task { await voiceFileTest() }
        .task {
            if ProcessInfo.processInfo.environment["SB_CALL"] == "1" { await startConversation() }
        }
        .onAppear { voice.onPause = { dictationPaused() } }
        .onDisappear {
            cancelDictation()
            voice.onPause = nil
            voice.stopSpeaking()
            if shellVoice == nil { voiceMode.stop() }
        }
        .onChange(of: sessionID) { _, _ in cancelDictation() }
        .onChange(of: channelID) { _, _ in cancelDictation() }
        .onChange(of: voice.transcript) { _, said in heardWhileDictating(said) }
        .onChange(of: draft) { _, now in if now.isEmpty { dictated = false; heardDraft = nil } }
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
        if demo?.isConversation == true { return talkingHere }
        #endif
        return voiceMode.active && talkingHere
    }
    /// The conversation going now shows in this composer: in the main chat,
    /// or where it was started with someone else (a task's page).
    private var talkingHere: Bool {
        switch call {
        case .main: return voiceHere
        case let .to(target): return voiceMode.target == target
        case .off: return false
        }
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
    /// A call starts only when there is no other active conversation.
    private var canTalk: Bool {
        // Not while one is on elsewhere (the voice row shows it): the
        // button would do nothing.
        switch call {
        case .main: (sessionID == nil || agent == "main") && !voiceMode.active
        case .to: !voiceMode.active
        case .off: false
        }
    }

    // MARK: the panel

    /// One rounded panel for typing and dictation. The field never moves in
    /// the view tree (it keeps focus): empty, it sits inline between + and
    /// the mic; with text, it takes a line of its own above them.
    private var panel: some View {
        VStack(spacing: 0) {
            if dictating && hintShown && micLive {
                hint
                    .padding(.horizontal, Theme.space8).padding(.top, Theme.space8)
                    .transition(.opacity)
            }
            field
                .padding(.leading, expanded ? 13.7 : 50.7)
                .padding(.trailing, expanded ? 13.7 : trailingInline)
                .padding(.top, dictating && hintShown && micLive ? 23 : 15)
                .padding(.bottom, expanded ? 9 + Theme.sizeComposer : 15)
        }
        .overlay(alignment: .bottom) { buttons }
        // 26 is both `radiusGroup` and half of `sizeComposer`: one shape is
        // the capsule when it's one line and the panel when it grows.
        .composerGlass(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous), id: .field)
        .contentShape(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
        .onTapGesture { if !dictating { focused = true } }
    }

    /// Room the inline field leaves for the mic and the round button.
    private var trailingInline: CGFloat { showsRoundButton ? 92 : 52 }

    private var field: some View {
        TextField("", text: $draft,
                  prompt: Text(placeholder).foregroundStyle(Theme.textPlaceholder),
                  axis: .vertical)
            // `bodyLarge` at the field's own 22 pt line (composer.md §3.2).
            .font(Typography.bodyLarge.font)
            .foregroundStyle(dictating ? Theme.textDictating : Theme.textPrimary)
            .tint(Theme.textSecondary)
            .lineLimit(1...6)
            .frame(minHeight: 22)
            .focused($focused)
            .disabled(dictating)
            .accessibilityIdentifier("composerField")
    }

    private var hint: some View {
        HStack(spacing: 0) {
            Text("Say “okay send” to send")
                .typeStyle(Typography.footnote)
                .foregroundStyle(Theme.textSecondary)
            Spacer(minLength: 0)
            Button { withAnimation(Motion.fade) { hintShown = false } } label: {
                Image(systemName: "xmark")
                    .font(.system(size: ComposerStyle.closeFont(glyph: 12), weight: .light))
                    .foregroundStyle(Theme.iconSecondary)
                    .frame(width: 32, height: 32)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Hide hint")
        }
        .padding(.leading, 12.7).padding(.trailing, 6)
        .frame(height: 40)
        .background(RoundedRectangle(cornerRadius: Theme.radiusHint, style: .continuous).fill(ComposerStyle.hintFill))
    }

    /// The row along the panel's bottom: + or ×, the waveform while
    /// dictating, the mic or ■, and the round button.
    private var buttons: some View {
        HStack(spacing: 0) {
            ZStack {
                if dictating {
                    darkCircle(label: "Cancel dictation") { Diag.log("tap.dict_cancel", tapState); cancelDictation() } glyph: {
                        Image(systemName: voice.state == .finishing ? "asterisk" : "xmark")
                            .font(.system(size: ComposerStyle.closeFont, weight: .medium))
                            .contentTransition(.symbolEffect(.replace))
                    }
                    .disabled(voice.state == .finishing)
                    .transition(.opacity)
                } else {
                    Button { showAdd = true } label: {
                        Image(systemName: "plus")
                            .font(.system(size: ComposerStyle.plusFont, weight: .regular))
                            .foregroundStyle(Theme.iconPrimary)
                            .frame(width: Theme.sizeSmallButton, height: Theme.sizeSmallButton)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Add to chat")
                    .transition(.opacity)
                }
            }
            .padding(.leading, Theme.space8)

            ZStack {
                if dictating {
                    DictationWave(samples: wave, live: voice.state == .listening)
                        .padding(.leading, 17.3).padding(.trailing, 12.8)
                        .opacity(voice.state == .finishing ? 0 : 1)
                        .transition(.opacity)
                }
            }
            .frame(maxWidth: .infinity)
            .frame(height: Theme.sizeSmallButton)

            ZStack {
                if dictating && (voice.state == .listening || voice.state == .idle) {
                    darkCircle(label: "Stop dictation") { Diag.log("tap.dict_stop", tapState); Task { await stopDictation() } } glyph: {
                        RoundedRectangle(cornerRadius: 3, style: .continuous)
                            .frame(width: 12, height: 12)
                    }
                    .transition(.opacity)
                } else {
                    Button { Diag.log("tap.mic", tapState); Task { await startDictation() } } label: {
                        MicGlyph()
                            .foregroundStyle(Theme.iconPrimary)
                            .frame(width: Theme.sizeSmallButton, height: Theme.sizeSmallButton)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(dictating)
                    .accessibilityLabel("Dictate")
                    .transition(.opacity)
                }
            }

            if showsRoundButton {
                roundButton
                    .padding(.leading, Theme.space8)
            }
        }
        .padding(.trailing, Theme.space8)
        .frame(height: Theme.sizeComposer)
    }

    private var showsRoundButton: Bool { !empty || dictating || canTalk }

    @ViewBuilder private var roundButton: some View {
        if empty && !dictating && canTalk {
            Button {
                Diag.log("tap.voice", tapState)
                voicePressed = true
                Task {
                    try? await Task.sleep(for: ComposerStyle.voicePress)
                    await startConversation()
                    voicePressed = false
                }
            } label: {
                // The talk button carries the mark (on light: deep lime and void).
                VoicePromptMark(state: .idle, palette: .onLight)
                    .frame(width: 24, height: 24)
            }
            .buttonStyle(OnLightDisc(holding: voicePressed))
            .disabled(voicePressed)
            .accessibilityLabel("Start voice conversation")
            .transition(.opacity)
        } else {
            Button {
                Diag.log("tap.send", tapState)
                let liveDictation = voice.state == .listening
                Task { liveDictation ? await sendDictation() : await send() }
            } label: {
                Image(systemName: "arrow.up")
                    .font(.system(size: 17, weight: .medium))
                    .foregroundStyle(Theme.iconOnLight)
            }
            .buttonStyle(OnLightDisc(dimmed: sending || voice.state == .finishing))
            .disabled(sending || voice.state == .starting || voice.state == .finishing || (dictating && !micLive))
            .accessibilityLabel("Send")
            .transition(.opacity)
        }
    }

    /// The dictation panel's dark discs (× and ■): 36 pt, glyph `iconPrimary`.
    private func darkCircle<Glyph: View>(label: String, action: @escaping () -> Void,
                                         @ViewBuilder glyph: () -> Glyph) -> some View {
        Button(action: action) {
            glyph()
                .foregroundStyle(Theme.iconPrimary)
                .frame(width: Theme.sizeSmallButton, height: Theme.sizeSmallButton)
                .background(Circle().fill(ComposerStyle.dictationDisc))
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }

    // MARK: sending

    private func resolve() async {
        #if DEBUG
        if let demo {
            draft = demo.draft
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
        mainID = env ?? all.first { $0.agent == "main" && $0.isLive }?.id
            ?? (sessionID.flatMap { id in agent == "main" ? id : nil })
            ?? all.first { $0.agent == "main" }?.id
    }

    private func send() async {
        guard !sending, voice.state == .idle else { return }
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        sending = true
        defer { sending = false }
        do {
            let heard = dictated ? heardDraft?.trimmingCharacters(in: .whitespacesAndNewlines) : nil
            let edited = heard.flatMap { $0.isEmpty || $0 == text ? nil : $0 }
            if let deliver {
                try await deliver(text, dictated, edited)
            } else if let channelID {
                _ = try await api.sendChannel(channelID, text: text, voice: dictated, heard: edited)
            } else {
                if mainID == nil && sessionID == nil { await resolve() }
                let destination = agent == "main" ? (mainID ?? sessionID) : (sessionID ?? mainID)
                guard let target = destination else {
                    error = "No main session to send to."
                    return
                }
                let task = try await api.sendTask(session: target, text: text, voice: dictated, heard: edited)
                if (agent == "main" || sessionID == nil) && !task.session.isEmpty { mainID = task.session }
            }
            draft = ""
            dictated = false
            heardDraft = nil
            error = nil
            await onSent()
        } catch {
            if let onSendFailure {
                onSendFailure(error.localizedDescription)
            } else {
                self.error = error.localizedDescription
            }
        }
    }

    // MARK: dictation

    private func startDictation() async {
        guard voice.state == .idle, !sending else { return }
        focused = false
        error = nil
        beforeDictation = draft
        wave.reset()
        wave.level = voice.level
        await voice.startListening(api: api, target: vocabTarget)
    }

    /// The word list this composer's dictation uses: its channel's, its
    /// session's, or the main session's.
    private var vocabTarget: VocabTarget {
        if case let .to(destination) = call { return destination.recognitionTarget }
        if let channelID { return .channel(channelID) }
        return .session(sessionID ?? mainID ?? "main")
    }

    private func heardWhileDictating(_ said: String) {
        guard voice.state == .listening, !said.isEmpty else { return }
        wave.kick()
        // "okay send" ends it and sends what came before.
        if let body = Self.withoutSendPhrase(said) {
            draft = body.isEmpty ? beforeDictation : join(beforeDictation, body)
            Task { await sendDictation() }
            return
        }
        draft = join(beforeDictation, said)
    }

    // Leave deliberate pauses in the same draft until Stop or Send.
    private func dictationPaused() {
        if voice.transcript.isEmpty { cancelDictation() }
    }

    @discardableResult
    private func stopDictation() async -> Bool {
        guard let said = await voice.stopListening() else { return false }
        let body = Self.withoutSendPhrase(said) ?? said
        draft = body.isEmpty ? beforeDictation : join(beforeDictation, body)
        if !body.isEmpty {
            dictated = true
            heardDraft = draft
        }
        return true
    }

    private func sendDictation() async {
        guard await stopDictation() else { return }
        await send()
    }

    private func cancelDictation() {
        if voice.state != .idle {
            voice.cancelListening()
            draft = beforeDictation
        }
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
        guard voice.state == .idle else { return }
        if case let .to(target) = call {
            voice.stopSpeaking()
            focused = false
            await voiceMode.start(api: api, target: target, language: voice.language, destination: callCaption)
            return
        }
        if mainID == nil { await resolve() }
        guard voice.state == .idle else { return }
        guard let mainID else {
            error = "No main session to talk to."
            Diag.log("voice.refused", ["reason": "no_main_session"])
            return
        }
        voice.stopSpeaking()
        focused = false
        await voiceMode.start(api: api, mainID: mainID, language: voice.language)
    }

    private func endConversation() {
        voiceMode.stop()
    }

    /// The composer's state at a tap, for diagnostics.
    private var tapState: [String: any Sendable] {
        ["phase": voiceMode.call.map { "\($0.phase)" }, "active": voiceMode.active, "muted": muted,
         "dictation": "\(voice.state)", "pressed": voicePressed, "main": mainID != nil, "here": voiceHere]
    }
}

// MARK: - pieces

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
    /// Samples per second (one every 60 ms); with the 6 pt pitch the line
    /// scrolls 100 pt/s (composer.md §6.2).
    static let rate = speed / pitch
    static let pitch: CGFloat = 6
    static let speed: CGFloat = 100
    /// A new loud sample grows to its height over this long.
    static let growIn: Double = 0.12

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

/// The dictation waveform (composer.md §3.3, §6.2): quiet samples are
/// `textSecondary` dots, loud ones `textPrimary` pills 11–25 pt tall that
/// grow in; the line scrolls left at a constant 100 pt/s and tapers at
/// its old end.
struct DictationWave: View {
    let samples: WaveSamples
    let live: Bool

    static let sampleWidth: CGFloat = 2.67
    static let maxHeight: CGFloat = 25
    static let minLoudHeight: CGFloat = 11
    /// The old end tapers over this many points.
    static let taper: CGFloat = 12

    var body: some View {
        TimelineView(.animation(paused: !live)) { ctx in
            Canvas { g, size in
                let now = live ? ctx.date : samples.newest
                if live { samples.advance(to: now) }
                let mid = size.height / 2
                let w = Self.sampleWidth
                for s in samples.samples.reversed() {
                    let age = now.timeIntervalSince(s.at)
                    let x = size.width - CGFloat(age) * WaveSamples.speed - w / 2
                    if x < 0 { break }
                    let fade = min(1, x / Self.taper)
                    if s.level < 0.08 {
                        let rect = CGRect(x: x - w / 2, y: mid - w / 2 * fade, width: w, height: w * fade)
                        g.fill(Path(ellipseIn: rect), with: .color(Theme.textSecondary))
                    } else {
                        // Ease-out grow-in of the newest pill.
                        let p = live ? min(1, age / WaveSamples.growIn) : 1
                        let grow = CGFloat(1 - (1 - p) * (1 - p))
                        let full = Self.minLoudHeight + CGFloat(min(1, s.level)) * (Self.maxHeight - Self.minLoudHeight)
                        let h = max(w, full * grow) * fade
                        let rect = CGRect(x: x - w / 2, y: mid - h / 2, width: w, height: h)
                        g.fill(Path(roundedRect: rect, cornerRadius: w / 2), with: .color(Theme.textPrimary))
                    }
                }
            }
        }
        .accessibilityHidden(true)
    }
}

// MARK: - Add to chat

/// The + sheet (composer.md §2.7, §3.6): × "Add to chat" Photos, a strip
/// of recent photos that bleeds off the right edge, Camera and Add files,
/// then Plugins, Skills and New session. The system floating sheet
/// (`motion.sheet`) on `sheet`; sample content.
struct AddToChatSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.displayScale) private var displayScale
    @State private var photoNoticeShown = true
    @State private var loaded = false

    /// The strip's height and the photos' corner radius (component-only, estimated).
    static let stripHeight: CGFloat = 104
    static let stripRadius: CGFloat = 20
    /// Row pitch, icon centre and label start (from the card's left edge).
    static let rowHeight: CGFloat = 54
    static let iconCentre: CGFloat = 31.8
    static let labelStart: CGFloat = 53
    static let chevronCentre: CGFloat = 30

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: Theme.space16) {
                    photos
                    group {
                        row("camera", "Camera", chevron: false)
                        divider
                        row("doc.badge.arrow.up", "Add files", chevron: false)
                    }
                    .padding(.horizontal, Theme.marginInSheet)
                    group {
                        NavigationLink { SampleList(title: "Plugins", items: Self.plugins) } label: {
                            row("square.grid.2x2", "Plugins", chevron: true)
                        }
                        divider
                        NavigationLink { SampleList(title: "Skills", items: Self.skills) } label: {
                            row("list.bullet.rectangle", "Skills", chevron: true)
                        }
                        divider
                        NavigationLink { SampleList(title: "New session", items: Self.agents) } label: {
                            row("laptopcomputer", "New session", chevron: true)
                        }
                    }
                    .padding(.horizontal, Theme.marginInSheet)
                }
                .buttonStyle(.plain)
                // The strip's top is 45 pt below the header row's centre.
                .padding(.top, 23)
                .padding(.bottom, Theme.space16)
            }
            .scrollBounceBehavior(.basedOnSize)
            .safeAreaInset(edge: .top, spacing: 0) { header }
            .background(Theme.sheet)
            .toolbar(.hidden, for: .navigationBar)
        }
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.hidden)
        .presentationBackground(Theme.sheet)
        .preferredColorScheme(.dark)
        .accessibilityIdentifier("addToChat")
        .task {
            try? await Task.sleep(for: ComposerStyle.stripLoading)
            withAnimation(Motion.fade) { loaded = true }
        }
    }

    private var header: some View {
        VStack(spacing: 0) {
            Capsule().fill(Theme.grabber)
                .frame(width: Theme.sizeGrabber.width, height: Theme.sizeGrabber.height)
                .padding(.top, Theme.grabberTopGap)
            ZStack {
                Text("Add to chat")
                    .typeStyle(Typography.headline)
                    .foregroundStyle(Theme.textOnSheetTitle)
                HStack(spacing: 0) {
                    Button { dismiss() } label: {
                        Image(systemName: "xmark")
                            .font(.system(size: ComposerStyle.closeFont(glyph: Theme.glyphRow), weight: .medium))
                            .foregroundStyle(Theme.iconPrimary)
                            .frame(width: Theme.sizeSheetButton, height: Theme.sizeSheetButton)
                            .composerGlass(Circle(), interactive: true)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Close")
                    Spacer()
                    Text("Photos")
                        .typeStyle(Typography.bodyLarge)
                        .foregroundStyle(Theme.textSecondary)
                        .padding(.trailing, 2.7)
                }
            }
            .padding(.horizontal, 14)
            .padding(.top, 4.7)
        }
        .background(Theme.sheet)
    }

    /// Recent photos (sample tiles) under the system's limited-access note:
    /// a strip that scrolls and bleeds off the right edge, "Loading…" first.
    private var photos: some View {
        ZStack {
            if loaded {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 1) {
                        ForEach(Array(Self.tiles.enumerated()), id: \.offset) { i, tile in
                            LinearGradient(colors: tile.colors, startPoint: .topLeading, endPoint: .bottomTrailing)
                                .overlay(alignment: .bottom) {
                                    Image(systemName: tile.symbol)
                                        .font(.system(size: 28))
                                        .foregroundStyle(.white.opacity(0.18))
                                        .padding(.bottom, 18)
                                }
                                .frame(width: Self.stripHeight * tile.aspect)
                                .accessibilityHidden(true)
                        }
                    }
                    .frame(height: Self.stripHeight)
                    .clipShape(RoundedRectangle(cornerRadius: Self.stripRadius, style: .continuous))
                }
                .contentMargins(.leading, Theme.marginInSheet, for: .scrollContent)
                .overlay { if photoNoticeShown { notice } }
                .transition(.opacity)
            } else {
                HStack(spacing: Theme.space8) {
                    ProgressView().controlSize(.small).tint(Theme.textSecondary)
                    Text("Loading…")
                        .typeStyle(Typography.subhead)
                        .foregroundStyle(Theme.textSecondary)
                }
                .transition(.opacity)
            }
        }
        .frame(height: Self.stripHeight)
        .frame(maxWidth: .infinity)
    }

    /// iOS draws this on a real limited library; the sample draws its look.
    private var notice: some View {
        VStack(spacing: 2) {
            HStack(spacing: 5) {
                Image(systemName: "photo.on.rectangle.angled")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(Theme.accent)
                Text("Private Access to Photos")
                    .font(.system(size: 15, weight: .semibold))
            }
            (Text("Your photo library is shown here, but “Switchboard” can only access the items you select. ")
             + Text("Learn more…").foregroundColor(Theme.textSecondary))
                .typeStyle(Typography.footnote)
                .multilineTextAlignment(.center)
                .lineLimit(2)
                .minimumScaleFactor(0.85)
            Button("OK") { withAnimation(Motion.fade) { photoNoticeShown = false } }
                .font(.system(size: 15, weight: .semibold))
                .foregroundStyle(Theme.textSecondary)
                .padding(.top, 2)
        }
        .foregroundStyle(Theme.textOnSheetTitle)
        .padding(.horizontal, 10).padding(.vertical, 8)
        .background(RoundedRectangle(cornerRadius: Theme.radiusHint, style: .continuous)
            .fill(Color(hex: 0x262322).opacity(0.92)))
        .padding(.horizontal, 32).padding(.vertical, 8)
    }

    private func group<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        VStack(spacing: 0) { content() }
            .background(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous).fill(Theme.sheetCard))
    }

    /// `separator`, 2 px, from the label's start to 20 pt before the edge.
    private var divider: some View {
        Rectangle().fill(Theme.separator).frame(height: Theme.separatorPixels / displayScale)
            .padding(.leading, Self.labelStart - 1).padding(.trailing, 20)
    }

    private func row(_ symbol: String, _ title: String, chevron: Bool) -> some View {
        Self.row(symbol, title, chevron: chevron)
    }

    static func row(_ symbol: String, _ title: String, chevron: Bool) -> some View {
        HStack(spacing: 0) {
            ZStack(alignment: .leading) {
                Image(systemName: symbol)
                    .font(.system(size: 18))
                    .foregroundStyle(Theme.iconSecondary)
                    .frame(width: 30)
                    .offset(x: iconCentre - 15)
                Text(title)
                    .typeStyle(Typography.bodyLarge)
                    .foregroundStyle(Theme.textPrimary)
                    .padding(.leading, labelStart)
            }
            Spacer(minLength: 0)
            if chevron {
                Image(systemName: "chevron.right")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(Theme.iconTertiary)
                    .frame(width: (chevronCentre - 20) * 2)
                    .padding(.trailing, 20)
            }
        }
        .frame(height: rowHeight)
        .contentShape(Rectangle())
    }

    struct Tile { let colors: [Color]; let symbol: String; let aspect: CGFloat }
    static let tiles: [Tile] = [
        Tile(colors: [Color(red: 0.55, green: 0.45, blue: 0.3), Color(red: 0.2, green: 0.18, blue: 0.15)], symbol: "sun.horizon", aspect: 0.75),
        Tile(colors: [Color(red: 0.25, green: 0.27, blue: 0.3), Color(red: 0.1, green: 0.1, blue: 0.12)], symbol: "moon.stars", aspect: 1.33),
        Tile(colors: [Color(red: 0.85, green: 0.82, blue: 0.78), Color(red: 0.6, green: 0.42, blue: 0.3)], symbol: "fork.knife", aspect: 0.75),
        Tile(colors: [Color(red: 0.6, green: 0.55, blue: 0.45), Color(red: 0.2, green: 0.17, blue: 0.14)], symbol: "person", aspect: 1),
        Tile(colors: [Color(red: 0.3, green: 0.4, blue: 0.35), Color(red: 0.12, green: 0.15, blue: 0.13)], symbol: "leaf", aspect: 0.56),
        Tile(colors: [Color(red: 0.45, green: 0.35, blue: 0.5), Color(red: 0.15, green: 0.12, blue: 0.18)], symbol: "building.2", aspect: 1.33),
        Tile(colors: [Color(red: 0.7, green: 0.6, blue: 0.5), Color(red: 0.3, green: 0.25, blue: 0.2)], symbol: "cup.and.saucer", aspect: 0.75),
    ]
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
    @Environment(\.displayScale) private var displayScale

    var body: some View {
        ScrollView {
            VStack(spacing: 0) {
                ForEach(Array(items.enumerated()), id: \.offset) { i, item in
                    if i > 0 {
                        Rectangle().fill(Theme.separator).frame(height: Theme.separatorPixels / displayScale)
                            .padding(.leading, AddToChatSheet.labelStart - 1).padding(.trailing, 20)
                    }
                    AddToChatSheet.row(item.0, item.1, chevron: false)
                }
            }
            .background(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous).fill(Theme.sheetCard))
            .padding(Theme.marginInSheet)
        }
        .background(Theme.sheet)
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
