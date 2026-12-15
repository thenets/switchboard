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

/// A probe whose words the test sets.
@MainActor
final class FakeProbe: BargeInProbe {
    var heard: [ProbeWord] = []
    private(set) var starts = 0
    private(set) var stops: [Bool] = []
    var listening: Bool { starts > stops.count }

    func start() { starts += 1; heard = [] }
    func stop(handOver: Bool) { stops.append(handOver) }
    func hears(_ text: String) { heard = BargeInWords.words(text) }
}

final class BargeInWordsTests: XCTestCase {
    func cut(_ text: String, reply: String = "The build passed and the tests are green.") -> Bool {
        BargeInWords.cut(BargeInWords.words(text), reply: reply)
    }

    func testRealWordsCut() {
        XCTAssertTrue(cut("wait, stop"))
        XCTAssertTrue(cut("Wait"), "one word of four letters")
        XCTAssertTrue(cut("no no"), "two short words")
        XCTAssertTrue(cut("espera aí"))
    }

    func testNothingOrFillerNeverCuts() {
        XCTAssertFalse(cut(""))
        XCTAssertFalse(cut("no"), "one short word")
        XCTAssertFalse(cut("uh um"))
        XCTAssertFalse(cut("Hmmm, uhh. Mhm"))
        XCTAssertFalse(cut("Ahn é"))
    }

    func testTheReplysOwnWordsNeverCut() {
        XCTAssertFalse(cut("the tests are green"), "its own voice, back through the mic")
        XCTAssertFalse(cut("Build passed."))
        XCTAssertTrue(cut("the tests wait"), "his word among the echo")
    }

    func testLowConfidenceWordsDontCount() {
        let unsure = [ProbeWord(text: "Wait", confidence: 0.1), ProbeWord(text: "stop", confidence: 0.2)]
        XCTAssertFalse(BargeInWords.cut(unsure, reply: ""))
        XCTAssertTrue(BargeInWords.cut([ProbeWord(text: "Wait", confidence: 0.8)], reply: ""))
    }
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
    var probe: FakeProbe!
    var mic = 0.0
    var enabled = true
    var ready = true
    var preroll = 0
    var ducks: [Bool] = []
    var clock = Date(timeIntervalSince1970: 0)

    override func setUp() async throws {
        ear = FakeEar()
        mouth = ParkedMouth()
        line = FakeLine()
        call = CallController(ear: ear, mouth: mouth, line: line)
        probe = FakeProbe()
        watcher = BargeIn(call: call, level: { [unowned self] in mic },
                          enabled: { [unowned self] in enabled },
                          ready: { [unowned self] in ready },
                          duck: { [unowned self] in ducks.append($0) },
                          probe: { [unowned self] in probe },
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

    /// Loud until the probe starts (it hears nothing yet); at once if one
    /// is already listening.
    func probing() {
        for _ in 0..<80 where !probe.listening {
            XCTAssertNil(talk(0.8, for: 0.025), "loudness alone never cuts")
        }
        XCTAssertTrue(probe.listening, "loudness starts the probe")
    }

    /// He says `words` while loud: returns how long until the cut, or nil.
    @discardableResult
    func says(_ words: String, for seconds: Double = 0.5) -> Double? {
        probing()
        probe.hears(words)
        return talk(0.8, for: seconds)
    }

    func testTalkingOverTheReplyCutsItAndListens() async throws {
        await speaking()
        let tones = mouth.cues.filter { $0 == .yourTurn }.count
        XCTAssertNil(talk(0.1, for: 0.5), "the room")
        XCTAssertNil(talk(0.8, for: 0.2))
        XCTAssertEqual(probe.starts, 0)
        XCTAssertNil(talk(0.8, for: 0.025), "200 ms of loud: the probe starts")
        XCTAssertEqual(probe.starts, 1)
        XCTAssertEqual(call.phase, .speaking, "the reply plays on while it listens")
        XCTAssertEqual(mouth.stops, 0)
        probe.hears("Wait, use")
        let after = try XCTUnwrap(talk(0.8, for: 1))
        XCTAssertEqual(after, 0.125, accuracy: 0.001)
        XCTAssertEqual(ducks, [true, false])
        XCTAssertEqual(probe.stops, [true], "its audio goes to his turn")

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

    func testPhoneMicWithBluetoothPlayback() {
        XCTAssertTrue(CallAudio.canInterrupt(echoCancelled: false, outputs: [.bluetoothA2DP]))
        XCTAssertTrue(CallAudio.canInterrupt(echoCancelled: false, outputs: [.headphones]))
        XCTAssertFalse(CallAudio.canInterrupt(echoCancelled: false, outputs: [.builtInSpeaker]))
        XCTAssertFalse(CallAudio.canInterrupt(echoCancelled: false, outputs: [.bluetoothA2DP, .builtInSpeaker]))
        XCTAssertFalse(CallAudio.canInterrupt(echoCancelled: false, outputs: []))
        XCTAssertTrue(CallAudio.canInterrupt(echoCancelled: true, outputs: [.builtInSpeaker]))
    }

    func testDuckRequiresWordsAndRecoversOnCorrectionAndRouteLoss() async {
        await speaking()
        probing()
        for words in ["first", "uh hmm", ""] {
            probe.hears(words)
            XCTAssertNil(talk(0.9, for: 0.05))
        }
        XCTAssertTrue(ducks.isEmpty)
        probe.hears("wait")
        XCTAssertNil(talk(0.9, for: 0.025))
        XCTAssertEqual(ducks, [true])
        XCTAssertEqual(mouth.stops, 0)
        probe.hears("first")
        XCTAssertNil(talk(0.9, for: 0.025))
        XCTAssertEqual(ducks, [true, false])
        probe.hears("stop")
        XCTAssertNil(talk(0.9, for: 0.025))
        ready = false
        XCTAssertNil(talk(0.9, for: 0.3))
        XCTAssertEqual(ducks, [true, false, true, false])
        XCTAssertEqual(probe.stops, [false])
    }

    func testEnergyWithoutWordsNeverCuts() async {
        await speaking()
        // The TV: loud for 5 s, the probe hears nothing it can make words of.
        XCTAssertNil(talk(0.9, for: 5))
        XCTAssertTrue(ducks.isEmpty)
        XCTAssertEqual(call.phase, .speaking)
        XCTAssertEqual(mouth.stops, 0)
        XCTAssertEqual(preroll, 0)
        XCTAssertGreaterThanOrEqual(probe.starts, 3, "one probe after another, each timing out")
        XCTAssertTrue(probe.stops.allSatisfy { !$0 }, "none handed over")
    }

    func testFillerNeverCuts() async {
        await speaking()
        XCTAssertNil(says("uh, hmm um"))
        XCTAssertNil(says("Mmm"))
        XCTAssertEqual(call.phase, .speaking)
        XCTAssertEqual(mouth.stops, 0)
    }

    func testTheReplysOwnEchoNeverCuts() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.reply(task: "r1", text: "The deploy finished without errors."))
        await until("speaking") { [self] in mouth.talking && call.phase == .speaking }
        XCTAssertNil(says("deploy finished without errors"))
        XCTAssertEqual(mouth.stops, 0)
        XCTAssertNotNil(says("deploy finished, wait, stop"), "his words over the echo")
    }

    func testTwoRealWordsCut() async {
        await speaking()
        XCTAssertNotNil(says("wait stop"))
        XCTAssertEqual(mouth.stops, 1)
        XCTAssertEqual(call.phase, .listening)
    }

    func testTheProbeTimesOutAndReArms() async throws {
        await speaking()
        probing()
        // 1.5 s from the probe's start with nothing: it gives up quietly.
        XCTAssertNil(talk(0.8, for: 1.475))
        XCTAssertEqual(probe.stops, [], "still listening at 1.475 s")
        XCTAssertNil(talk(0.8, for: 0.025))
        XCTAssertEqual(probe.stops, [false])
        XCTAssertEqual(call.phase, .speaking)
        // Re-armed, no settle: 200 ms more of loud starts the next one.
        XCTAssertNil(talk(0.8, for: 0.225))
        XCTAssertEqual(probe.starts, 2)
        probe.hears("hold on")
        XCTAssertNotNil(talk(0.8, for: 0.15))
    }

    func testTheProbeEndsWhenTheLevelDrops() async {
        await speaking()
        probing()
        XCTAssertNil(talk(0.1, for: 0.85), "a cough's tail, then quiet")
        XCTAssertEqual(probe.stops, [false])
        probe.hears("too late") // a late result of a stopped probe
        XCTAssertNil(talk(0.1, for: 0.5))
        XCTAssertEqual(mouth.stops, 0)
    }

    func testTheCutTurnKeepsTheWords() async {
        await speaking()
        XCTAssertNotNil(says("wait use"))
        XCTAssertEqual(probe.stops, [true], "the probe's audio is handed to the turn")
        XCTAssertEqual(preroll, 1)
        await until("listening") { [self] in ear.parkedNow }
        // His turn's recognizer starts with the probe's audio, so the words
        // the probe heard begin the transcript (GatePrerollTests).
        ear.say("wait use the other branch")
        await until("sent") { [self] in line.sent == ["wait use the other branch"] }
    }

    /// He sent three messages; their replies come one by one. He cuts the
    /// first: the others are never read, even when they arrive after his new
    /// turn, and only the reply to that turn is spoken. The new turn tells
    /// the main session he interrupted.
    func testAfterABargeInOnlyTheReplyToHisNewTurnIsSpoken() async throws {
        call.start()
        for (i, words) in ["check the build", "and the tests", "and the docs"].enumerated() {
            await until("listening") { [self] in ear.parkedNow }
            ear.say(words)
            await until("sent") { [self] in line.sent.count == i + 1 }
            await until("waiting") { [self] in call.phase == .waiting }
            call.interrupt() // add something while it works
        }
        call.muted = true // stop listening; the replies come
        call.muted = false
        await until("listening") { [self] in ear.parkedNow }
        line.push(.reply(task: "t1", text: "The build passed."))
        line.push(.reply(task: "t2", text: "The tests are green."))
        await until("the first reply") { [self] in mouth.talking && call.phase == .speaking }
        XCTAssertEqual(mouth.said, ["The build passed."])

        XCTAssertNotNil(says("wait stop"))
        await until("listening to him") { [self] in ear.parkedNow }
        // A stale reply arriving mid-turn neither takes the turn nor is queued.
        line.push(.reply(task: "t3", text: "The docs are fine."))
        try? await Task.sleep(for: .milliseconds(50))
        XCTAssertTrue(ear.parkedNow, "still his turn")

        ear.say("just tell me the latest")
        await until("his new turn") { [self] in line.sent.count == 4 }
        XCTAssertEqual(line.interrupted, [false, false, false, true], "the new turn says he interrupted")
        // The main session answers the old ones too, late: never read aloud.
        line.push(.taskClosed(task: "t2", status: "done", note: "", spoken: false))
        line.push(.reply(task: "t3", text: "The docs are fine."))
        line.push(.taskClosed(task: "t3", status: "done", note: "The docs are fine.", spoken: false))
        line.push(.reply(task: "t4", text: "All good; the docs needed nothing."))
        await until("the reply to his new turn") { [self] in mouth.said.count == 2 }
        XCTAssertEqual(mouth.said, ["The build passed.", "All good; the docs needed nothing."])
        line.push(.taskClosed(task: "t1", status: "done", note: "The build passed.", spoken: false))
        line.push(.taskClosed(task: "t4", status: "done", note: "All good; the docs needed nothing.", spoken: false))
        mouth.finish()
        await until("listening again") { [self] in ear.parkedNow }
        XCTAssertEqual(mouth.said.count, 2, "nothing stale after it either")

        ear.say("thanks")
        await until("sent") { [self] in line.sent.count == 5 }
        XCTAssertEqual(line.interrupted.last, false, "only the one turn is marked")
    }

    func testTheConversationContinuesAfterABargeIn() async throws {
        await speaking()
        XCTAssertNotNil(says("stop there"))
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
        XCTAssertEqual(probe.starts, 0, "too quiet to ask the recognizer")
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
        XCTAssertEqual(probe.starts, 0)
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
        XCTAssertNotNil(says("wait stop"))
    }

    func testMutedNothingCuts() async {
        await speaking()
        probing()
        probe.hears("wait stop")
        call.muted = true
        XCTAssertNil(talk(0.9, for: 2))
        XCTAssertEqual(mouth.stops, 0)
        XCTAssertEqual(probe.stops.first, false, "muted ends the probe")
    }

    func testNotThroughTheEchoCancellerNothingCuts() async {
        ready = false // the synthesizer speaks the reply itself
        await speaking()
        probe.hears("wait stop")
        XCTAssertNil(talk(0.9, for: 2))
        XCTAssertEqual(probe.starts, 0)
        XCTAssertEqual(call.phase, .speaking)
    }

    func testAReplyArrivingWhileHeTalksWaitsForHisTurn() async {
        await speaking()
        XCTAssertNotNil(says("go on"))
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
        probe.hears("wait stop")
        XCTAssertNil(talk(0.9, for: 2), "his ordinary turn is not a barge-in")
        XCTAssertEqual(preroll, 0)
        XCTAssertEqual(probe.starts, 0)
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

    func testAProbeKeepsWhatItHeardForTheTurn() {
        let gate = Gate()
        gate.keepPreroll(true)
        for _ in 0..<40 { gate.append(buffer(seconds: 0.05)) }
        gate.openProbe(SFSpeechAudioBufferRecognitionRequest())
        for _ in 0..<30 { gate.append(buffer(seconds: 0.05)) } // 1.5 s of probe
        XCTAssertEqual(gate.prerollHeld, Gate.prerollSeconds + 1.5, accuracy: 0.051, "not trimmed while it listens")

        gate.closeProbe(handOver: true) // it cut the reply
        gate.append(buffer(seconds: 0.05)) // before the turn's request opens
        XCTAssertEqual(gate.prerollHeld, Gate.prerollSeconds + 1.55, accuracy: 0.051, "kept for the turn")
        gate.open(SFSpeechAudioBufferRecognitionRequest())
        XCTAssertEqual(gate.prerollHeld, 0, "handed to the turn's request")
    }

    func testAProbeThatHeardNothingGoesBackToThePreroll() {
        let gate = Gate()
        gate.keepPreroll(true)
        gate.openProbe(SFSpeechAudioBufferRecognitionRequest())
        for _ in 0..<40 { gate.append(buffer(seconds: 0.05)) }
        XCTAssertEqual(gate.prerollHeld, 2.0, accuracy: 0.051)
        gate.closeProbe(handOver: false)
        gate.append(buffer(seconds: 0.05))
        XCTAssertEqual(gate.prerollHeld, Gate.prerollSeconds, accuracy: 0.051)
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
