import SwiftUI
import UIKit

// OWNER: agent "composer" (docs/duet-ui.md). The hands-free conversation:
// the engine wrapper, the orb above the input, the input bar while it runs,
// and the "Conversation ended" row after it.

/// The hands-free conversation with the main session, inside the chat:
/// no call screen. The orb above the input shows who has the turn (dim and
/// a dotted line while he speaks, bright with a wave while the reply is
/// read); what was said and answered lands in the chat like typed messages.
/// The engine is CallController (Call.swift), unchanged.
@MainActor @Observable
final class VoiceMode {
    private(set) var call: CallController?
    private(set) var problem: String?
    /// When the conversation started (for "Conversation ended · 15s").
    private(set) var startedAt: Date?
    /// How long the last conversation lasted, in whole seconds (at least 1),
    /// set when it ends wherever it was ended (the composer's ×, the voice
    /// row's ×, "end call"); nil while one runs. The main chat's composer
    /// shows its "Conversation ended" row from this.
    private(set) var endedSeconds: Int?
    private var audio: CallAudio?
    /// The microphone or recorded questions reach the audio engine (not
    /// with SB_CALL_SAY, which has no audio in).
    private var measuresInput = false

    var active: Bool { call != nil && call?.phase != .ended }

    func start(api: API, mainID: String, language: String) async {
        guard call == nil else { return }
        problem = nil
        endedSeconds = nil
        let env = ProcessInfo.processInfo.environment
        // Relative paths are in the app's own folder (copied there with
        // `devicectl device copy to --domain-type appDataContainer`).
        let files = (env["SB_CALL_FILES"] ?? "").split(separator: ",").map { p in
            p.hasPrefix("/") ? URL(fileURLWithPath: String(p))
                : URL(fileURLWithPath: NSHomeDirectory()).appendingPathComponent(String(p))
        }
        let script = env["SB_CALL_SAY"].map { $0.split(separator: "|").map(String.init) }
        let audio = CallAudio(files: files, microphone: script == nil)
        do {
            if audio.usesMicrophone {
                let voice = Voice()
                guard await voice.authorize() else {
                    problem = voice.problem
                    return
                }
            } else if script == nil, await !Voice.speechAuthorized() {
                problem = "Speech recognition is off for Switchboard (Settings → Privacy → Speech Recognition)."
                return
            }
            try audio.start()
        } catch {
            problem = "Couldn't start the audio: \(error.localizedDescription)"
            return
        }
        let mouth = SpeechMouth(audio: audio)
        mouth.warmUp()
        let ear: Ear = script.map { ScriptEar($0) } ?? MicEar(audio: audio, language: language)
        let call = CallController(ear: ear, mouth: mouth, line: ServerLine(api: api, mainID: mainID))
        audio.onInterruption = { began in call.muted = began }
        self.audio = audio
        self.call = call
        measuresInput = audio.usesMicrophone || !files.isEmpty
        startedAt = Date()
        UIApplication.shared.isIdleTimerDisabled = true
        call.start()
        print("switchboard: voice mode started (microphone: \(audio.usesMicrophone), files: \(files.count))")
    }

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
        if let lasted { endedSeconds = max(1, Int(lasted.rounded())) }
        call?.end()
        audio?.stop()
        audio = nil
        call = nil
        startedAt = nil
        UIApplication.shared.isIdleTimerDisabled = false
        return lasted
    }
}

// MARK: - the orb

/// What the orb shows. Mirrors CallController.Phase, so a preview or the
/// demo switch can drive it without a call.
enum OrbMood: Equatable {
    /// Rising, small and dim, with "Connecting…" under it.
    case connecting
    /// His turn: dim, a dotted line that jumps while he talks.
    case listening
    /// Its turn, nothing said yet: bright, a flat line.
    case thinking
    /// Reading the answer: bright, the line waves inside the orb.
    case speaking
    /// Muted: dim, a flat line.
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

    var bright: Bool { self == .thinking || self == .speaking }
}

/// The orange orb above the input during a voice conversation (measured
/// from the recording: a 45 pt disc, its line 83 pt wide, 68 pt above the
/// bar; "Connecting…" 16 pt above the bar).
struct VoiceOrb: View {
    let mood: OrbMood
    /// Changes whenever new words are heard: the dotted line jumps (when
    /// there is no `loudness` to follow).
    let heard: String
    /// The real audio level, 0...1 (VoiceMode.level): the microphone while
    /// listening, the playback while speaking.
    var loudness: (@MainActor (Date) -> Double?)? = nil

    static let dim = Color(red: 126 / 255, green: 68 / 255, blue: 52 / 255)
    static let bright = Color(red: 212 / 255, green: 106 / 255, blue: 77 / 255)

    @State private var risen = false
    @State private var appeared = Date()
    @State private var level = LevelMeter()

    var body: some View {
        ZStack {
            TimelineView(.animation) { ctx in
                let t = ctx.date.timeIntervalSinceReferenceDate
                Canvas { g, size in
                    draw(&g, center: CGPoint(x: size.width / 2, y: size.height / 2), t: t)
                }
            }
            .frame(width: 120, height: 60)
            .scaleEffect(risen ? 1 : 0.28)
            .offset(y: risen ? -20 : 50)
            .opacity(risen ? 1 : 0.6)

            Text("Connecting…")
                .font(.system(size: 13.3))
                .tracking(0.6)
                .foregroundStyle(Color(white: 0.42))
                .offset(y: 32)
                .opacity(mood == .connecting ? 1 : 0)
                .animation(.easeOut(duration: 0.35), value: mood)
        }
        .frame(height: 96)
        .frame(maxWidth: .infinity)
        .onAppear {
            withAnimation(.spring(duration: 0.7, bounce: 0.25)) { risen = true }
            appeared = Date()
        }
        .onChange(of: heard) { level.kick() }
        .accessibilityElement()
        .accessibilityLabel(label)
        .accessibilityIdentifier("voiceOrb")
    }

    private var label: String {
        switch mood {
        case .connecting: "Connecting"
        case .listening: "Listening"
        case .thinking: "Thinking"
        case .speaking: "Speaking"
        case .muted: "Muted"
        }
    }

    private func draw(_ g: inout GraphicsContext, center c: CGPoint, t: Double) {
        let r: CGFloat = mood == .speaking ? 24 : 22.5
        // A disc that breathes a little out of round.
        var blob = Path()
        let n = 64
        for i in 0...n {
            let a = Double(i) / Double(n) * 2 * .pi
            let wobble = 0.35 * sin(3 * a + t * 1.3) + 0.25 * sin(5 * a - t * 0.9) + 0.3 * sin(2 * a + t * 0.7)
            let rr = r + CGFloat(wobble)
            let p = CGPoint(x: c.x + rr * CGFloat(cos(a)), y: c.y + rr * CGFloat(sin(a)))
            if i == 0 { blob.move(to: p) } else { blob.addLine(to: p) }
        }
        blob.closeSubpath()
        g.fill(blob, with: .color(mood.bright ? Self.bright : Self.dim))

        // The line grows out of the disc once it has risen.
        let grown = min(1, max(0, (t - appeared.timeIntervalSinceReferenceDate - 0.55) / 0.45))
        guard grown > 0 else { return }
        let half: CGFloat = (mood == .speaking ? 45 : 41.5) * CGFloat(1 - pow(1 - grown, 3))
        let white = GraphicsContext.Shading.color(.white)
        switch mood {
        case .listening:
            // 15 short pills 5.75 pt apart; the middle ones grow (up to
            // 26 pt) while words arrive.
            let pitch: CGFloat = 5.75
            let now = Date(timeIntervalSinceReferenceDate: t)
            let loud = loudness?(now) ?? level.value(at: now)
            for i in -7...7 {
                let x = c.x + CGFloat(i) * pitch
                guard abs(x - c.x) <= half + 0.5 else { continue }
                let d = CGFloat(abs(i)) / 7
                let shape = CGFloat(exp(-Double(d * d) * 3.2))
                let jitter = 0.45 + 0.55 * abs(sin(t * 7 + Double(i) * 2.3))
                let h = 5.5 + CGFloat(loud * jitter) * shape * 20.5
                let rect = CGRect(x: x - 1.5, y: c.y - h / 2, width: 3, height: h)
                g.fill(Path(roundedRect: rect, cornerRadius: 1.5), with: white)
            }
        case .speaking:
            // Flat outside the disc; inside it, a tall squiggle (about four
            // peaks) that leans and swells as the words go by.
            var p = Path()
            // Its height follows the voice being played (about 15 pt while
            // it talks, lower in the gaps between words).
            let voice = loudness?(Date(timeIntervalSinceReferenceDate: t)).map { 6 + 11 * min(1, $0) } ?? 15
            let amp = voice + 3 * sin(t * 2.3) * sin(t * 0.83)
            let steps = 220
            for s in 0...steps {
                let x = -half + CGFloat(s) / CGFloat(steps) * half * 2
                let inside = max(0, 1 - pow(abs(x) / (r - 1), 8))
                let phase = Double(x) * 0.68 - t * 3.2
                let lean = CGFloat(1.2 * cos(phase)) * inside
                let tilt = -x * 0.03 // the tails droop a little
                let y = CGFloat(amp) * inside * CGFloat(sin(phase)) * (1 - 0.12 * x / r) + tilt
                let pt = CGPoint(x: c.x + x + lean, y: c.y + y)
                if s == 0 { p.move(to: pt) } else { p.addLine(to: pt) }
            }
            g.stroke(p, with: white, style: StrokeStyle(lineWidth: 3.2, lineCap: .round, lineJoin: .round))
        default:
            var p = Path()
            // The line drawn by hand: a hair of wave.
            let steps = 40
            for s in 0...steps {
                let x = -half + CGFloat(s) / CGFloat(steps) * half * 2
                let y = 0.6 * CGFloat(sin(Double(x) * 0.15 + t))
                let pt = CGPoint(x: c.x + x, y: c.y + y)
                if s == 0 { p.move(to: pt) } else { p.addLine(to: pt) }
            }
            g.stroke(p, with: white, style: StrokeStyle(lineWidth: 3, lineCap: .round))
        }
    }
}

/// A stand-in level for when there is no audio to measure (the demo
/// switch, SB_CALL_SAY): each newly heard word kicks it up and it decays.
@MainActor
final class LevelMeter {
    private var kicks: [Date] = []
    func kick() {
        kicks.append(Date())
        if kicks.count > 20 { kicks.removeFirst(kicks.count - 20) }
    }
    func value(at now: Date) -> Double {
        var v = 0.0
        for k in kicks {
            let age = now.timeIntervalSince(k)
            if age >= 0 && age < 0.6 { v = max(v, 1 - age / 0.6) }
        }
        return v
    }
}

// MARK: - the input bar during a conversation

/// "+ Message … · mic · ×": the field shrinks to make room for two round
/// buttons, mute and end. His words fill the field while he speaks.
struct VoiceModeBar: View {
    let placeholder: String
    /// His words as he speaks ("" for the placeholder).
    let words: String
    let muted: Bool
    let onPlus: () -> Void
    let onTapField: () -> Void
    let onMute: () -> Void
    let onEnd: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            HStack(spacing: 0) {
                Button(action: onPlus) {
                    Image(systemName: "plus")
                        .font(.system(size: 21, weight: .light))
                        .foregroundStyle(Theme.text)
                        .frame(width: 36, height: 36)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Add to chat")
                .padding(.leading, 8)
                Text(words.isEmpty ? placeholder : words)
                    .font(.system(size: 17))
                    .foregroundStyle(words.isEmpty ? ComposerStyle.placeholder : Theme.text)
                    .lineLimit(1)
                    .truncationMode(.head)
                    .padding(.leading, 6)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .contentTransition(.opacity)
                    .accessibilityIdentifier("voiceField")
                    .accessibilityLabel(words.isEmpty ? placeholder : words)
            }
            .frame(height: 52)
            .background(ComposerStyle.capsule)
            .contentShape(Capsule())
            .onTapGesture(perform: onTapField)

            Button(action: onMute) {
                Image(systemName: muted ? "mic.slash" : "mic")
                    .font(.system(size: 20, weight: .regular))
                    .foregroundStyle(Theme.text)
                    .frame(width: 52, height: 52)
                    .background(ComposerStyle.circle)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(muted ? "Unmute" : "Mute")

            Button(action: onEnd) {
                Image(systemName: "xmark")
                    .font(.system(size: 19, weight: .light))
                    .foregroundStyle(Theme.text)
                    .frame(width: 52, height: 52)
                    .background(ComposerStyle.circle)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("End voice conversation")
        }
    }
}

// MARK: - after it

/// "Conversation ended · 15s" with 👍 👎 ×, above the input.
struct EndedRow: View {
    let seconds: Int
    let onClose: () -> Void
    @State private var vote: Bool?

    var body: some View {
        HStack(spacing: 0) {
            WaveGlyph(color: Theme.text.opacity(0.7), scale: 0.7)
                .frame(width: 16)
                .padding(.leading, 10)
            VStack(alignment: .leading, spacing: 2) {
                Text("Conversation ended")
                    .font(.system(size: 17, weight: .medium))
                    .foregroundStyle(Theme.text)
                Text(Self.duration(seconds))
                    .font(.system(size: 13))
                    .foregroundStyle(Theme.secondary)
            }
            .padding(.leading, 6)
            Spacer(minLength: 0)
            thumb(up: true)
            thumb(up: false)
            Button(action: onClose) {
                Image(systemName: "xmark")
                    .font(.system(size: 17, weight: .light))
                    .foregroundStyle(Theme.secondary)
                    .frame(width: 44, height: 44)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Dismiss")
            .padding(.trailing, 4)
        }
        .frame(height: 52)
        .background(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .fill(Color(white: 26 / 255))
                .strokeBorder(Color(white: 46 / 255), lineWidth: 1)
        )
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("conversationEnded")
    }

    private func thumb(up: Bool) -> some View {
        let on = vote == up
        return Button {
            withAnimation(.snappy) { vote = on ? nil : up }
        } label: {
            Image(systemName: up ? (on ? "hand.thumbsup.fill" : "hand.thumbsup")
                                 : (on ? "hand.thumbsdown.fill" : "hand.thumbsdown"))
                .font(.system(size: 14))
                .foregroundStyle(Theme.text)
                .frame(width: up ? 40 : 62, height: 44)
                .symbolEffect(.bounce, value: on)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(up ? "Good conversation" : "Bad conversation")
    }

    static func duration(_ s: Int) -> String {
        s < 60 ? "\(s)s" : "\(s / 60)m \(s % 60)s"
    }
}

/// The old screens (SessionView) still use this: the new bar and its orb.
struct VoiceBar: View {
    let call: CallController
    let onStop: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            VoiceOrb(mood: OrbMood(call.phase), heard: call.partial)
            VoiceModeBar(placeholder: "Message Switchboard",
                         words: call.phase == .listening ? call.partial : "",
                         muted: call.muted,
                         onPlus: {}, onTapField: { call.interrupt() },
                         onMute: { call.muted.toggle() }, onEnd: onStop)
        }
        .sensoryFeedback(.impact(weight: .light), trigger: call.lastSaid)
    }
}
