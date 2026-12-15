import Speech
import SwiftUI

// Barge-in: Luiz talks over a reply, the phone stops speaking and what he
// says is his next turn. See docs/voice-call.md, "Barge-in".
//
// Only recognised words cut a reply, never loudness alone: the level is the
// cheap trigger that starts a short recognition probe, and the reply is cut
// only if the probe hears real words that aren't the reply's own echo.
//
// The detector and the word rule are plain values, and the watcher reads
// its level, clock and probe through closures, so all are tested with
// made-up levels and words (BargeInTests) and run on the phone with the
// microphone's.

/// Decides when the microphone's level may be him talking, worth asking the
/// recognizer: at or above `threshold` for `hold` (dips of up to `gap` don't
/// reset it), and not in the first `settle` of a reply, while the echo
/// canceller adapts.
struct BargeInDetector {
    /// AudioLevel units: -55 dB → 0 … -15 dB → 1, so 0.5 ≈ -35 dB RMS.
    var threshold = 0.5
    /// Speech this long: a cough or a click is shorter.
    var hold: TimeInterval = 0.2
    /// Gaps between syllables this short don't reset the count.
    var gap: TimeInterval = 0.1
    /// Nothing counts this soon after the reply started.
    var settle: TimeInterval = 0.3

    /// Clock readings are Doubles: 0.2 s may come out as 0.19999….
    private static let slack: TimeInterval = 1e-6
    private var armedAt: Date?
    private var aboveSince: Date?
    private var lastAbove: Date?

    var armed: Bool { armedAt != nil }

    /// A reply started playing (`settled`: a probe heard nothing, so listen
    /// again at once).
    mutating func arm(at now: Date, settled: Bool = false) {
        armedAt = settled ? now.addingTimeInterval(-settle) : now
        aboveSince = nil
        lastAbove = nil
    }

    mutating func disarm() {
        armedAt = nil
        aboveSince = nil
        lastAbove = nil
    }

    /// One reading; true when it is him talking (once per arming).
    mutating func feed(_ level: Double, at now: Date) -> Bool {
        guard let armedAt, now.timeIntervalSince(armedAt) >= settle - Self.slack else { return false }
        if level >= threshold {
            if let last = lastAbove, now.timeIntervalSince(last) > gap + Self.slack { aboveSince = nil }
            if aboveSince == nil { aboveSince = now }
            lastAbove = now
            if now.timeIntervalSince(aboveSince!) >= hold - Self.slack {
                disarm()
                return true
            }
        } else if let last = lastAbove, now.timeIntervalSince(last) > gap + Self.slack {
            aboveSince = nil
            lastAbove = nil
        }
        return false
    }
}

/// One word a probe recognised; `confidence` 0 means not given (Speech
/// gives it only in final results).
struct ProbeWord: Equatable, Sendable {
    var text: String
    var confidence: Float = 0
}

/// When what the probe heard is words clearly said to the phone.
enum BargeInWords {
    /// Sounds, not words (after repeated letters are collapsed: "hmmm" is
    /// "hm"), English and Portuguese.
    static let fillers: Set<String> = [
        "uh", "um", "uhm", "hm", "hum", "m", "mhm", "mh", "er", "erm", "ah", "eh", "oh", "huh",
        "ahn", "an", "e", "a", "o", "ha", "aham", "uhum", "ne",
    ]
    /// A word given with a confidence under this is not counted.
    static let minConfidence: Float = 0.3

    /// At least two words, or one of four letters or more, that aren't
    /// filler, aren't low-confidence and aren't in `reply` (the phone's own
    /// voice coming back).
    static func cut(_ heard: [ProbeWord], reply: String) -> Bool {
        let echo = Set(CallController.normalized(reply).split(separator: " ").map(String.init))
        let words = heard.compactMap { w -> String? in
            guard w.confidence == 0 || w.confidence >= minConfidence else { return nil }
            let n = CallController.normalized(w.text).replacingOccurrences(of: " ", with: "")
            guard !n.isEmpty, !fillers.contains(collapsed(n)), !echo.contains(n) else { return nil }
            return n
        }
        return words.count >= 2 || words.contains { $0.count >= 4 }
    }

    /// "hmmm" → "hm", "uhhh" → "uh".
    static func collapsed(_ w: String) -> String {
        var out = ""
        for c in w where c != out.last { out.append(c) }
        return out
    }

    /// Words out of a transcript (tests, and a result without segments).
    static func words(_ text: String) -> [ProbeWord] {
        text.split(separator: " ").map { ProbeWord(text: String($0)) }
    }
}

/// A short recognition of the microphone (the pre-roll, then live) while a
/// reply plays: is that loud stretch words?
@MainActor protocol BargeInProbe: AnyObject {
    func start()
    /// What it has recognised so far.
    var heard: [ProbeWord] { get }
    /// `handOver`: it cut the reply, and the turn's request gets its audio.
    func stop(handOver: Bool)
}

/// Watches a call while it speaks and cuts the reply when he talks over it.
@MainActor
final class BargeIn {
    /// "Interrupt by talking", on by default.
    static let settingKey = "voiceBargeIn"

    static func isOn(_ defaults: UserDefaults = .standard) -> Bool {
        defaults.object(forKey: settingKey) as? Bool ?? true
    }

    /// How often the level is read while the phone speaks.
    static let interval: Duration = .milliseconds(25)

    /// A probe that hears no qualifying words for this long gives up…
    static let probeWindow: TimeInterval = 1.5
    /// …and so does one when the level stays under the threshold this long.
    static let probeQuiet: TimeInterval = 0.8

    var detector = BargeInDetector()
    private let call: CallController
    private let makeProbe: () -> BargeInProbe
    private var probe: BargeInProbe?
    private var probeStarted = Date.distantPast
    private var lastLoud = Date.distantPast
    /// The microphone's latest level (0...1).
    private let level: () -> Double
    /// The setting, read at every reading: off stops it at once.
    private let enabled: () -> Bool
    /// The reply is playing through the echo-cancelled engine (a reply the
    /// synthesizer speaks itself would hear itself).
    private let ready: () -> Bool
    /// Fired just before the call is cut (the gate keeps its pre-roll for
    /// the next request).
    private let onBargeIn: () -> Void
    private var watching: Task<Void, Never>?
    private var activeReply: Int?
    private var duckedAt: Date?
    private let duck: (Bool) -> Void
    private let playing: () -> Bool
    static let duckDuration: TimeInterval = 0.1

    init(call: CallController, level: @escaping () -> Double,
         enabled: @escaping () -> Bool = { BargeIn.isOn() },
         ready: @escaping () -> Bool = { true },
         playing: @escaping () -> Bool = { true },
         duck: @escaping (Bool) -> Void = { _ in },
         probe: @escaping () -> BargeInProbe,
         onBargeIn: @escaping () -> Void = {}) {
        self.call = call
        self.makeProbe = probe
        self.level = level
        self.enabled = enabled
        self.ready = ready
        self.duck = duck
        self.playing = playing
        self.onBargeIn = onBargeIn
    }

    /// One reading at `now`; true if it cut the reply.
    @discardableResult
    func tick(at now: Date = Date()) -> Bool {
        let live = call.phase == .speaking && !call.muted && enabled() && ready()
        if !live || activeReply != call.replyNumber {
            reset()
        }
        guard live else { return false }
        // Allow an active probe to finish during the short playback tail.
        guard playing() || probe != nil else { return false }
        if activeReply == nil {
            activeReply = call.replyNumber
            detector.arm(at: now)
        }
        let level = level()
        guard let probe else {
            // Loud enough for long enough: ask the recognizer, the reply plays on.
            if detector.feed(level, at: now) {
                Diag.log("barge.trigger", ["level": level])
                let p = makeProbe()
                self.probe = p
                probeStarted = now
                lastLoud = now
                p.start()
            }
            return false
        }
        if level >= detector.threshold { lastLoud = now }
        let heard = probe.heard
        if BargeInWords.cut(heard, reply: call.lastReply) {
            guard let duckedAt else {
                self.duckedAt = now
                duck(true)
                Diag.log("barge.duck", ["words": heard.count, "ms": Int(now.timeIntervalSince(probeStarted) * 1000)])
                return false
            }
            guard now.timeIntervalSince(duckedAt) >= Self.duckDuration - 1e-6 else { return false }
            Diag.log("barge.cut", ["words": heard.count, "ms": Int(now.timeIntervalSince(probeStarted) * 1000)])
            endProbe(handOver: true)
            onBargeIn()
            call.bargeIn()
            reset()
            return true
        }
        // Speech can revise a partial into filler or an echo.
        restoreVolume()
        if now.timeIntervalSince(probeStarted) >= Self.probeWindow - 1e-3
            || now.timeIntervalSince(lastLoud) >= Self.probeQuiet - 1e-3 {
            if !heard.isEmpty { print("switchboard: call: not a barge-in (\"\(heard.map(\.text).joined(separator: " "))\")") }
            Diag.log("barge.no_cut", ["reason": now.timeIntervalSince(probeStarted) >= Self.probeWindow - 1e-3 ? "window" : "quiet",
                                      "words": heard.count, "heard": heard.map(\.text).joined(separator: " ")])
            endProbe(handOver: false)
            detector.arm(at: now, settled: true)
        }
        return false
    }

    private func restoreVolume() {
        guard duckedAt != nil else { return }
        duckedAt = nil
        duck(false)
    }

    private func reset() {
        restoreVolume()
        endProbe(handOver: false)
        detector.disarm()
        activeReply = nil
    }

    private func endProbe(handOver: Bool) {
        probe?.stop(handOver: handOver)
        probe = nil
    }

    func start() {
        guard watching == nil else { return }
        watching = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: Self.interval)
                guard let self else { return }
                self.tick()
            }
        }
    }

    func stop() {
        watching?.cancel()
        watching = nil
        reset()
    }
}

extension BargeIn {
    /// A microphone call can gain or lose echo cancellation as its route changes.
    static func watch(_ call: CallController, audio: CallAudio, language: String) -> BargeIn? {
        guard audio.usesMicrophone, audio.router.echoCancel else { return nil }
        let gate = audio.gate
        let b = BargeIn(call: call, level: { gate.level.latest },
                        ready: { [weak audio] in audio?.canInterrupt == true },
                        playing: { [weak audio] in audio?.playingThroughEngine == true },
                        duck: { [weak audio] in audio?.duckReply($0) },
                        probe: { MicProbe(gate: gate, language: language) })
        // A phone mic at a distance can produce brief peaks between syllables.
        // These only open recognition. Volume still requires non-echo words.
        b.detector.hold = 0.1
        b.detector.settle = 0.1
        Diag.log("barge.ready", ["available": audio.canInterrupt, "echo_cancelled": audio.echoCancelled])
        b.start()
        return b
    }
}

/// The probe on the phone: the call's recognizer (MicEar's setup and
/// language) on a request the gate feeds the pre-roll and then the live
/// microphone. With no recognizer it hears nothing, so nothing is cut.
@MainActor
final class MicProbe: BargeInProbe {
    private let gate: Gate
    private let language: String
    private let box = Box()
    private var request: SFSpeechAudioBufferRecognitionRequest?
    private var task: SFSpeechRecognitionTask?

    init(gate: Gate, language: String) {
        self.gate = gate
        self.language = language
    }

    func start() {
        guard let (rec, req) = MicEar.recognizer(language) else { Diag.log("barge.probe_unavailable"); return }
        Diag.log("barge.probe_start")
        let box = box
        task = rec.recognitionTask(with: req) { result, _ in
            guard let t = result?.bestTranscription else { return }
            let words = t.segments.map { ProbeWord(text: $0.substring, confidence: $0.confidence) }
            box.set(words.isEmpty ? BargeInWords.words(t.formattedString) : words)
        }
        request = req
        gate.openProbe(req)
    }

    var heard: [ProbeWord] { box.get() }

    func stop(handOver: Bool) {
        gate.closeProbe(handOver: handOver)
        request?.endAudio()
        task?.cancel()
        request = nil
        task = nil
    }

    /// Written from Speech's thread.
    final class Box: @unchecked Sendable {
        private let lock = NSLock()
        private var words: [ProbeWord] = []
        func set(_ w: [ProbeWord]) { lock.lock(); words = w; lock.unlock() }
        func get() -> [ProbeWord] { lock.lock(); defer { lock.unlock() }; return words }
    }
}

/// "Interrupt by talking", for menus (the mic disc's long press, the old
/// session screen's voice menu).
struct BargeInToggle: View {
    @Binding var isOn: Bool

    var body: some View {
        Toggle(isOn: $isOn) {
            Text("Interrupt by talking")
            Text("Talk over a reply to cut it. Turning it on applies from the next conversation.")
        }
    }
}
