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
    /// Cuts a reply when he talks over it (nil: barge-in off or no echo
    /// cancellation). docs/voice-call.md, "Barge-in".
    private var bargeIn: BargeIn?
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
        let audio = CallAudio(files: files, microphone: script == nil, echoCancel: BargeIn.isOn())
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
        // However it ends (a spoken goodbye, "end call", the idle limit),
        // stop as the × does, on whatever screen is showing.
        call.onEnd = { [weak self, weak call] in
            Task { @MainActor in
                if let self, let call, self.call === call { self.stop() }
            }
        }
        self.audio = audio
        self.call = call
        bargeIn = BargeIn.watch(call, audio: audio)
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
        bargeIn?.stop()
        bargeIn = nil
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

/// The orange orb above the input during a voice conversation
/// (composer.md §3.4, §6.7–6.10). A hand-drawn disc, centred 68 pt above
/// the bar, with a white line across it: flat while connecting and
/// thinking, 15 pills while he talks, a looping wave inside the disc while
/// the reply is read. The drawing "boils": a new variant every 1/12 s
/// (`motion.boil`); the colour ramps dim ↔ `accent` (`motion.orbColor`).
struct VoiceOrb: View {
    let mood: OrbMood
    /// Changes whenever new words are heard: the pills jump (when there is
    /// no `loudness` to follow).
    let heard: String
    /// The real audio level, 0...1 (VoiceMode.level): the microphone while
    /// listening, the playback while speaking.
    var loudness: (@MainActor (Date) -> Double?)? = nil

    /// Dim (connecting, listening, after a reply): component-only.
    static let dim = Color(hex: 0x7E4434)
    static let bright = Theme.accent

    /// Disc diameters per state (§3.4).
    static func diameter(_ mood: OrbMood) -> CGFloat {
        switch mood {
        case .connecting, .muted: 44
        case .listening: 47
        case .thinking: 45.5
        case .speaking: 50.5
        }
    }
    /// The line: 84 pt wide, ≈3 pt thick, ±1 pt hand-drawn wobble.
    static let lineWidth: CGFloat = 84
    static let stroke: CGFloat = 3
    /// Listening: 15 pills, 3 pt wide, 5.6 pt apart, up to 31 pt in the middle.
    static let pills = 15
    static let pillPitch: CGFloat = 5.6
    static let pillPeak: CGFloat = 31
    /// Speaking: ≈4 loops of 13 pt inside the disc, 25–41 pt tall.
    static let waveLength: CGFloat = 13
    static let waveHeight: ClosedRange<CGFloat> = 25...41
    /// The frame the orb draws in (the line, a speaking wave and the rise).
    static let canvas = CGSize(width: 120, height: 60)
    /// The orb's centre is this far above the bar's top.
    static let aboveBar: CGFloat = 68

    /// The entrance (§6.7), in seconds from appearing: rise until `riseEnd`
    /// (37 → 25 pt, 51 → 7 pt below its place), two drawn pops to full
    /// size, then the line draws in two drawings.
    enum Entrance {
        static let riseEnd = 0.27
        static let riseFrom: (size: CGFloat, drop: CGFloat) = (37, 51)
        static let riseTo: (size: CGFloat, drop: CGFloat) = (25, 7)
        static let pops: [(at: Double, size: CGFloat, drop: CGFloat)] = [(0.40, 28, 4), (0.50, 0, 0)]
        static let lineStart = 0.56
        static let lineFull = 0.66
    }

    /// Leaving (§6.11): it jumps ≈75 pt up, shrinks and is gone.
    static let exit: AnyTransition = .asymmetric(
        insertion: .identity,
        removal: .offset(y: -75).combined(with: .scale(scale: 0.6)).combined(with: .opacity))

    @State private var appeared = Date()
    /// Risen and drawn: the 12 fps boil from here on.
    @State private var settled = false
    @State private var level = LevelMeter()
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        ZStack {
            // 60 fps only while it rises; then the 12 fps boil.
            TimelineView(.animation(minimumInterval: settled ? Motion.boilInterval : nil,
                                    paused: reduceMotion && settled)) { ctx in
                let now = ctx.date
                let step = reduceMotion ? 0 : Int(now.timeIntervalSinceReferenceDate / Motion.boilInterval)
                let geo = geometry(at: now)
                ZStack {
                    OrbDisc(diameter: geo.size, seed: step)
                        .fill(mood.bright ? Self.bright : Self.dim)
                        .frame(width: Self.canvas.width, height: Self.canvas.height)
                        .offset(y: geo.drop)
                        .animation(Motion.orbColor, value: mood.bright)
                    Canvas { g, size in
                        drawLine(&g, center: CGPoint(x: size.width / 2, y: size.height / 2),
                                 now: now, step: step, drawn: geo.line)
                    }
                    .frame(width: Self.canvas.width, height: Self.canvas.height)
                }
            }
            .frame(width: Self.canvas.width, height: Self.canvas.height)
            .offset(y: -(Self.aboveBar - Self.height / 2))

            Text("Connecting…")
                .typeStyle(Typography.footnote)
                .tracking(0.8)
                .foregroundStyle(Theme.textSecondary)
                .offset(y: Self.height / 2 - 15.3)
                .opacity(mood == .connecting ? 1 : 0)
                .animation(Motion.fade, value: mood)
        }
        .frame(height: Self.height)
        .frame(maxWidth: .infinity)
        .onAppear { appeared = Date() }
        .task {
            try? await Task.sleep(for: .seconds(Entrance.lineFull))
            settled = true
        }
        .onChange(of: heard) { level.kick() }
        .accessibilityElement()
        .accessibilityLabel(label)
        .accessibilityIdentifier("voiceOrb")
    }

    /// The orb's own height above the bar (the bar sits right under it).
    static let height: CGFloat = 96

    private var label: String {
        switch mood {
        case .connecting: "Connecting"
        case .listening: "Listening"
        case .thinking: "Thinking"
        case .speaking: "Speaking"
        case .muted: "Muted"
        }
    }

    /// The disc's size and drop below its place, and how much of the line
    /// is drawn (0...1), at `now`.
    private func geometry(at now: Date) -> (size: CGFloat, drop: CGFloat, line: CGFloat) {
        let full = Self.diameter(mood)
        if reduceMotion { return (full, 0, 1) }
        let e = now.timeIntervalSince(appeared)
        if e < Entrance.riseEnd {
            let p = CGFloat(max(0, e) / Entrance.riseEnd)
            let ease = 1 - (1 - p) * (1 - p) * (1 - p)
            let from = Entrance.riseFrom, to = Entrance.riseTo
            return (from.size + (to.size - from.size) * ease, from.drop + (to.drop - from.drop) * ease, 0)
        }
        // Drawn steps on the boil clock: no interpolation.
        var size = Entrance.riseTo.size, drop = Entrance.riseTo.drop
        for pop in Entrance.pops where e >= pop.at {
            size = pop.size == 0 ? full : pop.size
            drop = pop.drop
        }
        let line: CGFloat = e < Entrance.lineStart ? 0 : e < Entrance.lineFull ? 0.5 : 1
        return (size, drop, line)
    }

    private func drawLine(_ g: inout GraphicsContext, center c: CGPoint, now: Date, step: Int, drawn: CGFloat) {
        guard drawn > 0 else { return }
        var rng = SeededRandom(step)
        let white = GraphicsContext.Shading.color(.white)
        let half = Self.lineWidth / 2
        let r = Self.diameter(mood) / 2
        // It draws in from the left end.
        let end = -half + Self.lineWidth * drawn
        // No meter (the demo, SB_CALL_SAY): heard words kick the pills, and
        // the reply gets a made-up loudness.
        let loud = loudness?(now) ?? (mood == .speaking ? rng.next(in: 0.35...1) : level.value(at: now))

        switch mood {
        case .listening:
            // A bell across 15 pills: the middle follows his voice.
            let mid = Self.pills / 2
            for i in 0..<Self.pills {
                let k = i - mid
                let x = CGFloat(k) * Self.pillPitch
                guard x <= end else { continue }
                let d = Double(abs(k)) / Double(mid)
                let bell = exp(-d * d * 17)
                let jitter = rng.next(in: 0.6...1)
                let base = 3.5 + 2.2 * (1 - d) * rng.next(in: 0.7...1)
                let h = CGFloat(base) + CGFloat(loud * bell * jitter) * (Self.pillPeak - CGFloat(base))
                let rect = CGRect(x: c.x + x - 1.5, y: c.y - h / 2, width: 3, height: h)
                g.fill(Path(roundedRect: rect, cornerRadius: 1.5), with: white)
            }
        case .speaking where loud > 0.05:
            // Flat outside the disc; inside, ≈4 loops whose height follows
            // the reply's loudness, drifting right a little each drawing.
            let total = Self.waveHeight.lowerBound + CGFloat(min(1, loud)) * (Self.waveHeight.upperBound - Self.waveHeight.lowerBound)
            let amp = total / 2
            let drift = CGFloat(step % 64) * 1.5
            let kink = CGFloat(rng.next(in: 0...(2 * .pi)))
            var p = Path()
            let steps = 168
            for s in 0...steps {
                let x = -half + CGFloat(s) / CGFloat(steps) * (end + half)
                let inside = max(0, 1 - pow(abs(x) / (r - 2), 6))
                let phase = (x - drift) / Self.waveLength * 2 * .pi
                let y = amp * inside * sin(phase) + 0.5 * sin(x * 0.2 + kink)
                let pt = CGPoint(x: c.x + x, y: c.y + y)
                if s == 0 { p.move(to: pt) } else { p.addLine(to: pt) }
            }
            g.stroke(p, with: white, style: StrokeStyle(lineWidth: Self.stroke - 0.3, lineCap: .round, lineJoin: .round))
        default:
            // The plain line, drawn by hand.
            var p = Path()
            let steps = 28
            let a = rng.next(in: 0...(2 * .pi)), b = rng.next(in: 0...(2 * .pi))
            for s in 0...steps {
                let x = -half + CGFloat(s) / CGFloat(steps) * (end + half)
                let y = 0.45 * CGFloat(sin(Double(x) * 0.11 + a)) + 0.3 * CGFloat(sin(Double(x) * 0.29 + b))
                let pt = CGPoint(x: c.x + x, y: c.y + y)
                if s == 0 { p.move(to: pt) } else { p.addLine(to: pt) }
            }
            g.stroke(p, with: white, style: StrokeStyle(lineWidth: Self.stroke, lineCap: .round, lineJoin: .round))
        }
    }
}

/// The orb's disc: a circle drawn by hand, slightly out of round, a
/// different drawing for each `seed` (one per `motion.boil` step).
struct OrbDisc: Shape {
    var diameter: CGFloat
    var seed: Int

    func path(in rect: CGRect) -> Path {
        var rng = SeededRandom(seed &* 7919 &+ 13)
        let c = CGPoint(x: rect.midX, y: rect.midY)
        let r = diameter / 2
        let harmonics = (2...4).map { k in (k: Double(k), amp: rng.next(in: 0.15...0.4), phase: rng.next(in: 0...(2 * .pi))) }
        var path = Path()
        let n = 64
        for i in 0...n {
            let a = Double(i) / Double(n) * 2 * .pi
            let wobble = harmonics.reduce(0) { $0 + $1.amp * sin($1.k * a + $1.phase) }
            let rr = r + CGFloat(wobble)
            let p = CGPoint(x: c.x + rr * CGFloat(cos(a)), y: c.y + rr * CGFloat(sin(a)))
            if i == 0 { path.move(to: p) } else { path.addLine(to: p) }
        }
        path.closeSubpath()
        return path
    }
}

/// A tiny deterministic generator (SplitMix64) so a boil step always draws
/// the same variant.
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
                .contextMenu { BargeInToggle(isOn: $bargeIn) }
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

/// "Conversation ended · 15s" with 👍 👎 × above the input (composer.md
/// §2.6, §3.5): a `chip` row with a hairline along its top. It slides up
/// 19 pt from behind the bar as it fades in (`motion.fade`), and back.
struct EndedRow: View {
    let seconds: Int
    let onClose: () -> Void
    @State private var vote: Bool?

    /// The hairline along the top (component-only).
    static let hairline = Color(hex: 0x2B2B2B)
    static let entrance: AnyTransition = .offset(y: 19).combined(with: .opacity)
    /// The 5-bar glyph at 11.3 pt tall.
    static let glyphScale: CGFloat = 11.3 / WaveGlyph.heights.max()!

    var body: some View {
        HStack(spacing: 0) {
            WaveGlyph(color: Theme.iconSecondary, scale: Self.glyphScale)
                .frame(width: 20)
                .padding(.leading, 5.8)
            VStack(alignment: .leading, spacing: 1) {
                Text("Conversation ended")
                    .typeStyle(Typography.headline)
                    .foregroundStyle(Theme.textPrimary)
                Text(Self.duration(seconds))
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.textSecondary)
            }
            .padding(.leading, 7.2)
            Spacer(minLength: 0)
            HStack(spacing: Theme.space8) {
                thumb(up: true)
                thumb(up: false)
                Button(action: onClose) {
                    Image(systemName: "xmark")
                        .font(.system(size: ComposerStyle.closeFont(glyph: 11.7), weight: .light))
                        .foregroundStyle(Theme.iconSecondary)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Dismiss")
            }
            .padding(.trailing, 4)
        }
        .frame(height: Theme.sizeComposer)
        .background {
            let shape = RoundedRectangle(cornerRadius: Theme.radiusHint, style: .continuous)
            shape.fill(Theme.chip)
                .overlay(alignment: .top) {
                    shape.stroke(Self.hairline, lineWidth: 1)
                        .mask(LinearGradient(colors: [.white, .clear], startPoint: .top, endPoint: .init(x: 0.5, y: 0.25)))
                }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("conversationEnded")
    }

    /// Off: `iconSecondary` outline. Chosen: filled `iconPrimary` (decided,
    /// composer.md "Decisions").
    private func thumb(up: Bool) -> some View {
        let on = vote == up
        return Button {
            withAnimation(Motion.fade) { vote = on ? nil : up }
        } label: {
            Image(systemName: up ? (on ? "hand.thumbsup.fill" : "hand.thumbsup")
                                 : (on ? "hand.thumbsdown.fill" : "hand.thumbsdown"))
                .font(.system(size: 14))
                .foregroundStyle(on ? Theme.iconPrimary : Theme.iconSecondary)
                .contentTransition(.symbolEffect(.replace))
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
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
