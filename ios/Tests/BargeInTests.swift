import AVFoundation
import Speech
import XCTest
@testable import Switchboard

// Barge-in (docs/voice-call.md, "Barge-in"): made-up microphone levels and a
// fake clock, no real audio. FakeEar and FakeLine are CallTests'.

/// A mouth that keeps talking until stopped (or `finish()`), like a long reply.
@MainActor
final class ParkedMouth: Mouth {
    private(set) var said: [String] = []
    private(set) var cues: [Cue] = []
    private(set) var stops = 0
    private var parked: CheckedContinuation<Void, Never>?

    var talking: Bool { parked != nil }

    func say(_ text: String) async {
        said.append(text)
        await withCheckedContinuation { parked = $0 }
    }

    /// The reply ends by itself.
    func finish() {
        parked?.resume()
        parked = nil
    }

    func stop() {
        stops += 1
        finish()
    }

    func cue(_ cue: Cue) async { cues.append(cue) }
}

final class BargeInDetectorTests: XCTestCase {
    let t0 = Date(timeIntervalSince1970: 1000)

    /// Feeds `level` every 25 ms from `from` to `to` (seconds after t0);
    /// returns when it fired (seconds after t0), or nil.
    func run(_ d: inout BargeInDetector, _ level: Double, from: Double, to: Double) -> Double? {
        var i = 0
        while from + Double(i) * 0.025 <= to + 1e-9 {
            let t = from + Double(i) * 0.025
            if d.feed(level, at: t0.addingTimeInterval(t)) { return t }
            i += 1
        }
        return nil
    }

    func testSpeechOverTheThresholdForTheHoldFires() throws {
        var d = BargeInDetector()
        d.arm(at: t0)
        XCTAssertNil(run(&d, 0.1, from: 0, to: 0.5), "a quiet room")
        let fired = try XCTUnwrap(run(&d, 0.8, from: 0.5, to: 1.0))
        XCTAssertEqual(fired, 0.7, accuracy: 0.001, "200 ms after his voice began")
        XCTAssertFalse(d.armed, "once per reply")
    }

    func testNoiseUnderTheThresholdNeverFires() {
        var d = BargeInDetector()
        d.arm(at: t0)
        XCTAssertNil(run(&d, 0.45, from: 0, to: 5), "just under 0.5, for 5 s")
        XCTAssertNil(run(&d, 0.0, from: 5, to: 6))
    }

    func testAShortBurstDoesNotFire() {
        var d = BargeInDetector()
        d.arm(at: t0)
        // A cough: 150 ms loud, then quiet long enough to reset, then again.
        XCTAssertNil(run(&d, 0.9, from: 1.0, to: 1.15))
        XCTAssertNil(run(&d, 0.1, from: 1.175, to: 1.5))
        XCTAssertNil(run(&d, 0.9, from: 1.525, to: 1.675))
        XCTAssertNil(run(&d, 0.1, from: 1.7, to: 2.0))
    }

    func testShortDipsBetweenSyllablesKeepCounting() throws {
        var d = BargeInDetector()
        d.arm(at: t0)
        XCTAssertNil(run(&d, 0.8, from: 1.0, to: 1.1))
        XCTAssertNil(run(&d, 0.2, from: 1.125, to: 1.175), "a 75 ms gap")
        let fired = try XCTUnwrap(run(&d, 0.8, from: 1.2, to: 1.5))
        XCTAssertEqual(fired, 1.2, accuracy: 0.001, "counted from 1.0 s")
    }

    func testALongDipStartsOver() throws {
        var d = BargeInDetector()
        d.arm(at: t0)
        XCTAssertNil(run(&d, 0.8, from: 1.0, to: 1.15))
        XCTAssertNil(run(&d, 0.2, from: 1.175, to: 1.4), "250 ms of quiet")
        let fired = try XCTUnwrap(run(&d, 0.8, from: 1.425, to: 2))
        XCTAssertEqual(fired, 1.625, accuracy: 0.001)
    }

    func testNothingCountsWhileTheReplySettles() throws {
        var d = BargeInDetector()
        d.arm(at: t0)
        // Loud from the first moment (echo the canceller hasn't learned yet).
        let fired = try XCTUnwrap(run(&d, 0.9, from: 0, to: 1))
        XCTAssertEqual(fired, 0.5, accuracy: 0.001, "300 ms settle + 200 ms hold")
    }

    func testNotArmedNeverFires() {
        var d = BargeInDetector()
        XCTAssertNil(run(&d, 1, from: 0, to: 2))
    }
}

@MainActor
final class BargeInTests: XCTestCase {
    var ear: FakeEar!
    var mouth: ParkedMouth!
    var line: FakeLine!
    var call: CallController!
    var watcher: BargeIn!
    var mic = 0.0
    var enabled = true
    var ready = true
    var preroll = 0
    var clock = Date(timeIntervalSince1970: 0)

    override func setUp() async throws {
        ear = FakeEar()
        mouth = ParkedMouth()
        line = FakeLine()
        call = CallController(ear: ear, mouth: mouth, line: line)
        watcher = BargeIn(call: call, level: { [unowned self] in mic },
                          enabled: { [unowned self] in enabled },
                          ready: { [unowned self] in ready },
                          onBargeIn: { [unowned self] in preroll += 1 })
    }

    override func tearDown() async throws {
        call.end()
    }

    func until(_ what: String, _ cond: @escaping @MainActor () -> Bool) async {
        for _ in 0..<400 {
            if cond() { return }
            try? await Task.sleep(for: .milliseconds(5))
        }
        XCTFail("timed out waiting for: \(what) (phase \(call.phase), said \(mouth.said), sent \(line.sent))")
    }

    /// Ticks the watcher every 25 ms of fake time with the mic at `level`;
    /// returns how long until it cut the reply (nil: it didn't).
    @discardableResult
    func talk(_ level: Double, for seconds: Double) -> Double? {
        mic = level
        var t = 0.0
        while t < seconds - 1e-9 {
            clock = clock.addingTimeInterval(0.025)
            t += 0.025
            if watcher.tick(at: clock) { return t }
        }
        return nil
    }

    /// The call is reading "First." aloud (with "Second." queued).
    func speaking() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.reply(task: "r1", text: "First."))
        line.push(.reply(task: "r2", text: "Second."))
        await until("speaking") { [self] in mouth.talking && call.phase == .speaking }
    }

    func testTalkingOverTheReplyCutsItAndListens() async throws {
        await speaking()
        let tones = mouth.cues.filter { $0 == .yourTurn }.count
        XCTAssertNil(talk(0.1, for: 0.5), "the room")
        let after = try XCTUnwrap(talk(0.8, for: 1))
        XCTAssertEqual(after, 0.225, accuracy: 0.001, "200 ms after the first loud reading")

        XCTAssertEqual(call.phase, .listening, "straight from speaking to listening")
        XCTAssertEqual(mouth.stops, 1)
        XCTAssertEqual(preroll, 1, "the next request gets the words already said")
        await until("listening to him") { [self] in ear.parkedNow }
        XCTAssertEqual(mouth.cues.filter { $0 == .yourTurn }.count, tones, "no tone: he is already talking")
        XCTAssertEqual(mouth.said, ["First."], "the queued reply is dropped")

        ear.say("Wait, use the other branch")
        await until("his turn sent") { [self] in line.sent == ["Wait, use the other branch"] }
        XCTAssertEqual(mouth.said, ["First."])
    }

    func testTheConversationContinuesAfterABargeIn() async throws {
        await speaking()
        XCTAssertNotNil(talk(0.9, for: 1))
        await until("listening") { [self] in ear.parkedNow }
        let tones = mouth.cues.filter { $0 == .yourTurn }.count
        ear.say("Stop there")
        await until("sent") { [self] in line.sent.count == 1 }
        line.push(.reply(task: "t1", text: "Stopped."))
        line.push(.taskClosed(task: "t1", status: "done", note: "Stopped.", spoken: false))
        await until("the answer is read") { [self] in mouth.said.last == "Stopped." && mouth.talking }
        mouth.finish()
        await until("listening again") { [self] in ear.parkedNow && call.phase == .listening }
        XCTAssertEqual(mouth.cues.filter { $0 == .yourTurn }.count, tones + 1, "an ordinary turn change has its tone")
    }

    func testNoiseUnderTheThresholdLetsTheReplyFinish() async {
        await speaking()
        XCTAssertNil(talk(0.4, for: 3))
        XCTAssertEqual(call.phase, .speaking)
        XCTAssertEqual(mouth.stops, 0)
        mouth.finish()
        await until("the queued reply") { [self] in mouth.said == ["First.", "Second."] }
    }

    func testAShortBurstDoesNotCut() async {
        await speaking()
        talk(0.1, for: 0.5)
        XCTAssertNil(talk(0.9, for: 0.15), "a cough")
        XCTAssertNil(talk(0.1, for: 1))
        XCTAssertEqual(call.phase, .speaking)
        XCTAssertEqual(mouth.stops, 0)
    }

    func testOffInTheSettingsNothingCuts() async {
        enabled = false
        await speaking()
        XCTAssertNil(talk(0.9, for: 2))
        XCTAssertEqual(call.phase, .speaking)
        XCTAssertEqual(preroll, 0)
        // Turned back on (the call already has echo cancellation): it works.
        enabled = true
        XCTAssertNotNil(talk(0.9, for: 1))
    }

    func testMutedNothingCuts() async {
        await speaking()
        call.muted = true
        XCTAssertNil(talk(0.9, for: 2))
        XCTAssertEqual(mouth.stops, 0)
    }

    func testNotThroughTheEchoCancellerNothingCuts() async {
        ready = false // the synthesizer speaks the reply itself
        await speaking()
        XCTAssertNil(talk(0.9, for: 2))
        XCTAssertEqual(call.phase, .speaking)
    }

    func testAReplyArrivingWhileHeTalksWaitsForHisTurn() async {
        await speaking()
        XCTAssertNotNil(talk(0.9, for: 1))
        await until("listening") { [self] in ear.parkedNow }
        // Nothing recognised yet, and a reply comes: it must not take the turn.
        line.push(.reply(task: "r3", text: "A worker finished."))
        try? await Task.sleep(for: .milliseconds(50))
        XCTAssertTrue(ear.parkedNow, "still his turn")
        ear.say("Go on")
        await until("sent") { [self] in line.sent == ["Go on"] }
        await until("then the reply") { [self] in mouth.said.last == "A worker finished." }
    }

    func testOnlyWhileSpeaking() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        XCTAssertNil(talk(0.9, for: 2), "his ordinary turn is not a barge-in")
        XCTAssertEqual(preroll, 0)
        call.bargeIn()
        XCTAssertEqual(call.phase, .listening)
        XCTAssertEqual(mouth.stops, 0)
    }

    func testTheSettingIsOnByDefault() throws {
        let defaults = try XCTUnwrap(UserDefaults(suiteName: "bargein-tests"))
        defaults.removePersistentDomain(forName: "bargein-tests")
        XCTAssertTrue(BargeIn.isOn(defaults))
        defaults.set(false, forKey: BargeIn.settingKey)
        XCTAssertFalse(BargeIn.isOn(defaults))
        defaults.removePersistentDomain(forName: "bargein-tests")
    }
}

final class GatePrerollTests: XCTestCase {
    func buffer(seconds: Double, value: Float = 0.5) -> AVAudioPCMBuffer {
        let format = AVAudioFormat(standardFormatWithSampleRate: 16_000, channels: 1)!
        let n = AVAudioFrameCount(seconds * 16_000)
        let b = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: n)!
        b.frameLength = n
        for i in 0..<Int(n) { b.floatChannelData![0][i] = value }
        return b
    }

    func testKeepsTheLastStretchOnlyWhenAsked() {
        let gate = Gate()
        for _ in 0..<20 { gate.append(buffer(seconds: 0.05)) }
        XCTAssertEqual(gate.prerollHeld, 0, "barge-in off: nothing kept")

        gate.keepPreroll(true)
        for _ in 0..<40 { gate.append(buffer(seconds: 0.05)) }
        XCTAssertEqual(gate.prerollHeld, Gate.prerollSeconds, accuracy: 0.051)

        gate.open(SFSpeechAudioBufferRecognitionRequest())
        XCTAssertEqual(gate.prerollHeld, 0, "handed over (or dropped) when a request opens")
        gate.append(buffer(seconds: 0.05))
        XCTAssertEqual(gate.prerollHeld, 0, "not while a request is open")
        gate.open(nil)
        gate.append(buffer(seconds: 0.05))
        XCTAssertEqual(gate.prerollHeld, 0.05, accuracy: 0.001)
    }

    func testCopiesTheSamples() throws {
        let src = buffer(seconds: 0.01, value: 0.25)
        let copy = try XCTUnwrap(Gate.copy(src))
        src.floatChannelData![0][0] = 0.9 // the tap reuses its buffer
        XCTAssertEqual(copy.frameLength, src.frameLength)
        XCTAssertEqual(copy.floatChannelData![0][0], 0.25)
        XCTAssertEqual(copy.floatChannelData![0][Int(copy.frameLength) - 1], 0.25)
    }
}
