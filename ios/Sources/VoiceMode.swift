import SwiftUI
import AVFAudio
import UIKit

// OWNER: agent "composer" (docs/duet-ui.md). The hands-free conversation:
// the engine wrapper, the orb above the input, the input bar while it runs,
// (nothing is shown after it ends: Luiz removed the ended row).

/// The hands-free conversation with the main session, inside the chat:
/// no call screen. The mark above the input shows who has the turn (lime
/// bars following his voice, characters while the reply is worked on,
/// white bars while it is read); what was said and answered lands in the
/// chat like typed messages.
/// The engine is CallController (Call.swift), unchanged.
@MainActor @Observable
final class VoiceMode {
    private(set) var call: CallController?
    private(set) var problem: String?
    /// When the conversation started.
    private(set) var startedAt: Date?
    private var recognitionNotice: String?
    private var audio: CallAudio?
    /// Cuts a reply when he talks over it (nil: barge-in off or no echo
    /// cancellation). docs/voice-call.md, "Barge-in".
    private var bargeIn: BargeIn?
    /// The microphone or recorded questions reach the audio engine (not
    /// with SB_CALL_SAY, which has no audio in).
    private var measuresInput = false

    var active: Bool { call != nil && call?.phase != .ended }

    /// What a conversation is made of. `audio` is nil in tests.
    struct Parts {
        var ear: Ear
        var mouth: Mouth
        var line: Line
        var audio: CallAudio?
        var files = 0
    }

    /// Asks for the permissions and starts the audio: the parts, or why not.
    /// Tests replace it (no microphone, no prompts).
    var assemble: @MainActor (_ api: API, _ target: CallTarget, _ language: String) async -> Result<Parts, StartProblem>
        = VoiceMode.realParts

    struct StartProblem: Error { let message: String }

    /// A start is in flight (permission prompts, the audio starting): a
    /// second tap does nothing.
    private var starting = false
    /// Stopped while it was starting: it doesn't come up.
    private var startCancelled = false
    /// A conversation is on somewhere in the app (dictation stays off then:
    /// it would take the audio session from under it).
    static private(set) var onAir = false
    static let hostSpeechSettingKey = "callHostSpeech"

    /// Who the conversation going now is with.
    private(set) var target: CallTarget?
    private(set) var destination: String?

    func start(api: API, mainID: String, language: String) async {
        await start(api: api, target: .main(mainID), language: language)
    }

    func start(api: API, target: CallTarget, language: String, destination: String? = nil) async {
        if let call, call.phase != .ended {
            Diag.log("voice.start_ignored", ["reason": "already_running", "phase": "\(call.phase)"])
            return
        }
        guard !starting else {
            Diag.log("voice.start_ignored", ["reason": "starting"])
            return
        }
        // One that has ended but isn't cleared yet: clear it, start afresh.
        if call != nil { stop() }
        starting = true
        startCancelled = false
        defer { starting = false }
        problem = nil
        var fields = target.diagnostics
        fields["language"] = language
        fields["barge_in"] = BargeIn.isOn()
        Diag.shared.beginConversation(fields)
        let parts: Parts
        switch await assemble(api, target, language) {
        case let .failure(p):
            problem = p.message
            Diag.shared.endConversation("start_failed", ["problem": p.message])
            return
        case let .success(p):
            parts = p
        }
        guard !startCancelled else {
            parts.audio?.stop()
            return
        }
        let audio = parts.audio
        let call = CallController(ear: parts.ear, mouth: parts.mouth, line: parts.line)
        if let ear = parts.ear as? MicEar {
            ear.feedback = { [weak self, weak call] message in
                guard let self, let call, self.call === call else { return }
                self.recognitionNotice = message
            }
        }
        audio?.onInterruption = { began in call.interruption(began: began) }
        audio?.onRestart = { call.audioRestarted() }
        // However it ends (a spoken goodbye, "end call", the idle limit),
        // stop as the × does, on whatever screen is showing.
        call.onEnd = { [weak self, weak call] in
            Task { @MainActor in
                if let self, let call, self.call === call { self.stop() }
            }
        }
        self.audio = audio
        self.call = call
        self.target = target
        self.destination = destination
        if let audio { bargeIn = BargeIn.watch(call, audio: audio, language: language) }
        measuresInput = audio.map { $0.usesMicrophone || parts.files > 0 } ?? false
        startedAt = Date()
        Self.onAir = true
        UIApplication.shared.isIdleTimerDisabled = true
        call.start()
        Diag.log("voice.started", ["mic": audio?.usesMicrophone, "echo_cancelled": audio?.echoCancelled, "barge_in_watch": bargeIn != nil])
        print("switchboard: voice mode started (microphone: \(audio?.usesMicrophone ?? false), files: \(parts.files))")
    }

    /// The phone's parts: permissions, the call's audio, its ear and mouth.
    static func realParts(api: API, target: CallTarget, language: String) async -> Result<Parts, StartProblem> {
        let env = ProcessInfo.processInfo.environment
        // Relative paths are in the app's own folder (copied there with
        // `devicectl device copy to --domain-type appDataContainer`).
        let files = (env["SB_CALL_FILES"] ?? "").split(separator: ",").map { p in
            p.hasPrefix("/") ? URL(fileURLWithPath: String(p))
                : URL(fileURLWithPath: NSHomeDirectory()).appendingPathComponent(String(p))
        }
        let line = ServerLine(api: api, target: target)
        if let script = env["SB_CALL_SAY"] {
            let turns = script.split(separator: "|").map(String.init)
            return .success(Parts(ear: ScriptEar(turns), mouth: SilentMouth(), line: line, audio: nil))
        }
        let hostSpeech = UserDefaults.standard.bool(forKey: hostSpeechSettingKey)
        let audio = CallAudio(files: files, microphone: true, echoCancel: BargeIn.isOn())
        // Load the model concurrently with permissions, Bluetooth routing
        // and engine setup. No reply or microphone audio is needed.
        if hostSpeech {
            audio.prewarmHostSpeech(api, locale: SpeechMouth.hostSpeechLocale(language))
        }
        defer { if !audio.running { audio.cancelHostPrewarm() } }
        do {
            if audio.usesMicrophone {
                let voice = Voice()
                guard await voice.authorize() else {
                    return .failure(StartProblem(message: voice.problem ?? "No microphone."))
                }
            } else if await !Voice.speechAuthorized() {
                return .failure(StartProblem(message: "Speech recognition is off for Switchboard (Settings → Privacy → Speech Recognition)."))
            }
            try audio.start()
        } catch {
            return .failure(StartProblem(message: "Couldn't start the audio: \(error.localizedDescription)"))
        }
        let mouth = SpeechMouth(audio: audio, hostSpeechAPI: hostSpeech ? api : nil, language: language)
        mouth.warmUpLocalVoice()
        let ear = MicEar(audio: audio, language: language, hostRecognitionAPI: api)
        ear.recognitionTarget = { line.target.recognitionTarget }
        ear.hints = { VocabCache.shared.beginListen(line.target.vocab, source: api) }
        return .success(Parts(ear: ear, mouth: mouth, line: line, audio: audio, files: files.count))
    }

    /// What the screen should say is wrong, if anything.
    var shownProblem: String? { problem ?? call?.problem ?? recognitionNotice }

    /// How loud the turn is, for the orb: the microphone while he talks,
    /// the playback while the reply is read. nil: nothing to measure.
    func level(at now: Date) -> Double? {
        guard let audio, let call else { return nil }
        switch call.phase {
        case .speaking: return audio.outLevel.smoothed(at: now)
        case .listening, .asking: return measuresInput ? audio.micLevel.smoothed(at: now) : nil
        default: return nil
        }
    }

    /// Ends it; returns how long it lasted (nil if it never started).
    @discardableResult
    func stop() -> TimeInterval? {
        let lasted = startedAt.map { Date().timeIntervalSince($0) }
        if starting { startCancelled = true }
        if call != nil { Self.onAir = false }
        Diag.shared.endConversation("stop", ["lasted_s": lasted, "phase": call.map { "\($0.phase)" }])
        bargeIn?.stop()
        bargeIn = nil
        call?.end()
        audio?.stop()
        audio = nil
        recognitionNotice = nil
        call = nil
        target = nil
        destination = nil
        startedAt = nil
        UIApplication.shared.isIdleTimerDisabled = false
        return lasted
    }
}

// MARK: - the orb

/// What the orb shows. Mirrors CallController.Phase, so a preview or the
/// demo switch can drive it without a call.
enum OrbMood: Equatable {
    /// Starting, with "Connecting…" under the mark.
    case connecting
    /// His turn.
    case listening
    /// Its turn, nothing said yet.
    case thinking
    /// Reading the answer.
    case speaking
    case muted

    init(_ phase: CallController.Phase) {
        switch phase {
        case .connecting: self = .connecting
        case .listening, .asking: self = .listening
        case .sending, .waiting, .ended: self = .thinking
        case .speaking: self = .speaking
        case .muted: self = .muted
        }
    }
}

/// The voice mark above the input during a voice conversation: the
/// Voice Prompt mark in the call's state (listening, working, replying;
/// idle while connecting or muted), its bars following the real level
/// (the microphone while he talks, the playback while the reply is read),
/// and the state's name under it in JetBrains Mono.
struct VoiceOrb: View {
    let mood: OrbMood
    /// His words as they are heard (kept for the call sites; the bars
    /// follow `loudness`, or the identity's own rhythm without one).
    let heard: String
    /// The real audio level, 0...1 (VoiceMode.level): the microphone while
    /// listening, the playback while speaking.
    var loudness: (@MainActor (Date) -> Double?)? = nil
    var destination: String? = nil

    /// The mark's side, and the frame it sits in above the bar.
    static let markSize: CGFloat = 52
    static let height: CGFloat = 96

    /// Arriving: it grows in from below.
    static let entrance: AnyTransition = .offset(y: 24).combined(with: .scale(scale: 0.6)).combined(with: .opacity)
    /// Leaving (§6.11): it jumps ≈75 pt up, shrinks and is gone.
    static let exit: AnyTransition = .asymmetric(
        insertion: entrance,
        removal: .offset(y: -75).combined(with: .scale(scale: 0.6)).combined(with: .opacity))

    private var state: MarkState {
        #if DEBUG
        if let hook = MarkState.hook { return hook }
        #endif
        return MarkState(mood: mood)
    }

    var body: some View {
        VStack(spacing: Theme.space8) {
            VoicePromptMark(state: state, level: loudness)
                .frame(width: Self.markSize, height: Self.markSize)
            Text(Self.caption(mood))
                .font(BrandFont.mono(13, relativeTo: .footnote))
                .foregroundStyle(Theme.brandPaper)
                .contentTransition(.opacity)
                .animation(Motion.fade, value: mood)
            if let destination {
                Text(destination)
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.textSecondary)
            }
        }
        .frame(minHeight: Self.height)
        .frame(maxWidth: .infinity)
        .accessibilityElement()
        .accessibilityLabel(Self.label(mood))
        .accessibilityValue(destination ?? "")
        .accessibilityIdentifier("voiceOrb")
    }

    /// The name under the mark.
    static func caption(_ mood: OrbMood) -> String {
        switch mood {
        case .connecting: "Connecting…"
        case .listening: "Listening"
        case .thinking: "Working on it"
        case .speaking: "Replying"
        case .muted: "Muted"
        }
    }

    static func label(_ mood: OrbMood) -> String {
        switch mood {
        case .connecting: "Connecting"
        case .listening: "Listening"
        case .thinking: "Working"
        case .speaking: "Replying"
        case .muted: "Muted"
        }
    }
}

/// A tiny deterministic generator (SplitMix64): the working mark's
/// characters, reproducible from a seed.
struct SeededRandom {
    private var state: UInt64
    init(_ seed: Int) { state = UInt64(bitPattern: Int64(seed)) &+ 0x9E37_79B9_7F4A_7C15 }

    mutating func next() -> UInt64 {
        state &+= 0x9E37_79B9_7F4A_7C15
        var z = state
        z = (z ^ (z >> 30)) &* 0xBF58_476D_1CE4_E5B9
        z = (z ^ (z >> 27)) &* 0x94D0_49BB_1331_11EB
        return z ^ (z >> 31)
    }

    mutating func next(in range: ClosedRange<Double>) -> Double {
        range.lowerBound + Double(next() >> 11) / Double(1 << 53) * (range.upperBound - range.lowerBound)
    }
}

// MARK: - the input bar during a conversation

struct MicrophoneOptions: View {
    @AppStorage(MicrophoneChoice.key) private var selected = MicrophoneChoice.automatic

    var body: some View {
        Picker("Microphone", selection: Binding(get: { selected }, set: { choice in
            selected = choice
            NotificationCenter.default.post(name: MicrophoneChoice.changed, object: nil)
        })) {
            ForEach(MicrophoneChoice.allCases, id: \.self) { choice in
                Text(choice.display).tag(choice)
            }
        }
        .pickerStyle(.inline)
    }
}

/// "+ Message … · mic · ×" (composer.md §2.5, §3.4): three Liquid Glass
/// shapes, `sizeComposer` tall, `space8` apart. On appearing the × disc
/// buds off the field's right end and the mic 100 ms later (`motion.morph`
/// in the composer's `GlassEffectContainer`); they merge back when it ends.
/// His words fill the field while he speaks.
struct VoiceModeBar: View {
    let placeholder: String
    /// His words as he speaks ("" for the placeholder).
    let words: String
    let muted: Bool
    let onPlus: () -> Void
    let onTapField: () -> Void
    let onMute: () -> Void
    let onEnd: () -> Void

    /// How many discs have budded off: 0, 1 (×), 2 (× and mic).
    @State private var budded = 0
    /// Talking over a reply cuts it (long-press the mic disc).
    @AppStorage(BargeIn.settingKey) private var bargeIn = true

    var body: some View {
        HStack(spacing: Theme.space8) {
            HStack(spacing: 0) {
                Button(action: onPlus) {
                    Image(systemName: "plus")
                        .font(.system(size: ComposerStyle.plusFont, weight: .regular))
                        .foregroundStyle(Theme.iconPrimary)
                        .frame(width: Theme.sizeSmallButton, height: Theme.sizeSmallButton)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Add to chat")
                .padding(.leading, Theme.space8)
                Text(words.isEmpty ? placeholder : words)
                    .typeStyle(Typography.bodyLarge)
                    .foregroundStyle(words.isEmpty ? Theme.textPlaceholder : Theme.textPrimary)
                    .lineLimit(1)
                    .truncationMode(.head)
                    .padding(.leading, 6.7)
                    .padding(.trailing, Theme.space12)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .contentTransition(.opacity)
                    .accessibilityIdentifier("voiceField")
                    .accessibilityLabel(words.isEmpty ? placeholder : words)
            }
            .frame(height: Theme.sizeComposer)
            .composerGlass(Capsule(), id: .field)
            .contentShape(Capsule())
            .onTapGesture(perform: onTapField)

            if budded >= 2 {
                Button(action: onMute) {
                    MicGlyph(slashed: muted)
                        .foregroundStyle(Theme.iconPrimary)
                        .frame(width: Theme.sizeComposer, height: Theme.sizeComposer)
                        .composerGlass(Circle(), interactive: true, id: .mic)
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(muted ? "Unmute" : "Mute")
                .contextMenu {
                    Menu {
                        MicrophoneOptions()
                    } label: {
                        Label("Microphone", systemImage: "mic")
                        Text(AVAudioSession.sharedInstance().currentRoute.inputs.first?.portName ?? "Choose input")
                    }
                    BargeInToggle(isOn: $bargeIn)
                    if Diag.shared.enabled {
                        Button {
                            Diag.shared.log("bug.mark")
                            Diag.shared.flush()
                        } label: {
                            Label("Report a problem", systemImage: "ladybug")
                        }
                    }
                    DiagToggle()
                }
            }

            if budded >= 1 {
                Button(action: onEnd) {
                    Image(systemName: "xmark")
                        .font(.system(size: ComposerStyle.closeFont, weight: .regular))
                        .foregroundStyle(Theme.iconPrimary)
                        .frame(width: Theme.sizeComposer, height: Theme.sizeComposer)
                        .composerGlass(Circle(), interactive: true, id: .end)
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("End voice conversation")
            }
        }
        .task {
            withAnimation(Motion.morph.animation) { budded = 1 }
            try? await Task.sleep(for: ComposerStyle.budStagger)
            withAnimation(Motion.morph.animation) { budded = 2 }
        }
    }
}

// MARK: - after it

/// The old screens (SessionView) still use this: the new bar and its orb.
struct VoiceBar: View {
    let call: CallController
    let onStop: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            VoiceOrb(mood: OrbMood(call.phase), heard: call.partial)
            ComposerGlassContainer {
                VoiceModeBar(placeholder: "Message Switchboard",
                             words: call.phase == .listening ? call.partial : "",
                             muted: call.muted,
                             onPlus: {}, onTapField: { call.interrupt() },
                             onMute: { call.muted.toggle() }, onEnd: onStop)
            }
        }
        .sensoryFeedback(.impact(weight: .light), trigger: call.lastSaid)
    }
}
