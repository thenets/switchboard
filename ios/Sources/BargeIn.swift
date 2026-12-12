import SwiftUI

// Barge-in: Luiz talks over a reply, the phone stops speaking at once and
// what he says is his next turn. See docs/voice-call.md, "Barge-in".
//
// The detector is a plain value fed levels and times, and the watcher reads
// its level and clock through closures, so both are tested with made-up
// levels (BargeInTests) and run on the phone with the microphone's.

/// Decides when the microphone's level is him talking, not the room: at or
/// above `threshold` for `hold` (dips of up to `gap` don't reset it), and
/// not in the first `settle` of a reply, while the echo canceller adapts.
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

    /// A reply started playing.
    mutating func arm(at now: Date) {
        armedAt = now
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

    var detector = BargeInDetector()
    private let call: CallController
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
    private var wasLive = false

    init(call: CallController, level: @escaping () -> Double,
         enabled: @escaping () -> Bool = { BargeIn.isOn() },
         ready: @escaping () -> Bool = { true },
         onBargeIn: @escaping () -> Void = {}) {
        self.call = call
        self.level = level
        self.enabled = enabled
        self.ready = ready
        self.onBargeIn = onBargeIn
    }

    /// One reading at `now`; true if it cut the reply.
    @discardableResult
    func tick(at now: Date = Date()) -> Bool {
        // Playing a reply it can hear past: each reply re-arms (and settles).
        let live = call.phase == .speaking && !call.muted && enabled() && ready()
        defer { wasLive = live }
        guard live else {
            detector.disarm()
            return false
        }
        if !wasLive { detector.arm(at: now) }
        guard detector.feed(level(), at: now) else { return false }
        print("switchboard: call: barge-in")
        onBargeIn()
        call.bargeIn()
        return true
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
    }
}

extension BargeIn {
    /// The watcher for a call on the phone's microphone, or nil when the
    /// audio has no echo cancellation (then the phone would cut itself off).
    static func watch(_ call: CallController, audio: CallAudio) -> BargeIn? {
        guard audio.echoCancelled else { return nil }
        let gate = audio.gate
        let b = BargeIn(call: call, level: { gate.level.latest },
                        ready: { [weak audio] in audio?.playingThroughEngine ?? false },
                        onBargeIn: { gate.usePrerollNext() })
        b.start()
        return b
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
