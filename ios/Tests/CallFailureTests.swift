import XCTest
@testable import Switchboard

// What goes wrong on the phone during a voice conversation, with fakes:
// the microphone or the recognizer failing, a phone call or Siri taking the
// audio, AirPods coming and going, taps that come too fast, replies cut
// short. docs/voice-call.md, "Failure situations". FakeEar, FakeLine
// (CallTests) and ParkedMouth (BargeInTests) are shared.

@MainActor
final class CallFailureTests: XCTestCase {
    var ear: FakeEar!
    var mouth: ParkedMouth!
    var line: FakeLine!
    var call: CallController!
    var clock = Date(timeIntervalSince1970: 0)

    override func setUp() async throws {
        ear = FakeEar()
        mouth = ParkedMouth()
        line = FakeLine()
        call = CallController(ear: ear, mouth: mouth, line: line, now: { [unowned self] in clock })
        call.retryDelay = .milliseconds(100)
    }

    override func tearDown() async throws {
        call.end()
    }

    func until(_ what: String, _ cond: @escaping @MainActor () -> Bool) async {
        for _ in 0..<400 {
            if cond() { return }
            try? await Task.sleep(for: .milliseconds(5))
        }
        XCTFail("timed out waiting for: \(what) (phase \(call.phase), said \(mouth.said), sent \(line.sent), listens \(ear.listens))")
    }

    func tones(_ cue: Cue) -> Int { mouth.cues.filter { $0 == cue }.count }

    /// The call is reading `text` aloud (the mouth holds until stopped or finished).
    func speaking(_ text: String = "A long answer.") async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.reply(task: "r1", text: text))
        await until("speaking") { [self] in mouth.talking && call.phase == .speaking }
    }

    // MARK: (a) the microphone dead while it shows listening

    func testAListenThatFailsIsRetriedWithoutSpinning() async {
        ear.script = [.failed("no recognizer"), .failed("no recognizer"), .failed("no recognizer")]
        call.start()
        try? await Task.sleep(for: .milliseconds(40))
        XCTAssertLessThanOrEqual(ear.listens, 2, "a failing recognizer must not be asked again at once")
        await until("listening again after the failures") { [self] in ear.parkedNow && ear.listens == 4 }
        ear.say("Are you there?")
        await until("sent") { [self] in line.sent == ["Are you there?"] }
    }

    func testRepeatedFailuresAreShownOnceAndClearWhenItHearsAgain() async {
        ear.script = [.failed("Speech recognition isn't available right now."),
                      .failed("Speech recognition isn't available right now.")]
        call.start()
        await until("listening after two failures") { [self] in ear.parkedNow && ear.listens == 3 }
        XCTAssertEqual(call.problem, "Can't hear you: Speech recognition isn't available right now.")
        XCTAssertEqual(tones(.problem), 1, "one problem tone, not one per retry")
        ear.say("Hello")
        await until("sent") { [self] in line.sent == ["Hello"] }
        XCTAssertNil(call.problem, "hearing again clears it")
    }

    func testOneFailureIsShownWithoutATone() async {
        ear.script = [.failed("blip")]
        call.start()
        await until("listening again") { [self] in ear.parkedNow && ear.listens == 2 }
        XCTAssertEqual(call.problem, "Can't hear you: blip")
        XCTAssertEqual(tones(.problem), 0)
    }

    func testRepeatedQuietListensKeepListeningWithOneTone() async {
        ear.script = [.silence, .silence, .silence, .cancelled]
        call.start()
        await until("listening") { [self] in ear.parkedNow && ear.listens == 5 }
        XCTAssertEqual(call.phase, .listening)
        XCTAssertEqual(tones(.yourTurn), 1, "a new request each time, the same turn: no new tone")
    }

    func testAirPodsMidListenOpenAFreshRequest() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        call.audioRestarted()
        await until("a fresh listen") { [self] in ear.parkedNow && ear.listens == 2 }
        XCTAssertEqual(tones(.yourTurn), 1, "same turn: no new tone")
        XCTAssertEqual(call.phase, .listening)
    }

    func testAirPodsWhileHeTalksKeepHisWords() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        ear.hear("half a sen")
        call.audioRestarted()
        try? await Task.sleep(for: .milliseconds(30))
        XCTAssertEqual(ear.listens, 1, "his words so far aren't thrown away")
        ear.say("half a sentence")
        await until("sent") { [self] in line.sent == ["half a sentence"] }
    }

    func testSiriMidListenThenListeningResumes() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        call.interruption(began: true)
        await until("paused") { [self] in !ear.parkedNow && call.phase == .muted }
        call.interruption(began: false)
        await until("listening again") { [self] in ear.parkedNow && ear.listens == 2 }
        XCTAssertEqual(tones(.yourTurn), 2, "a tone says it listens again")
        XCTAssertFalse(call.muted)
    }

    func testAnInterruptionLeavesHisOwnMuteAlone() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        call.muted = true
        await until("muted") { [self] in call.phase == .muted }
        call.interruption(began: true)
        call.interruption(began: false)
        try? await Task.sleep(for: .milliseconds(30))
        XCTAssertTrue(call.muted, "the end of a phone call doesn't unmute him")
        XCTAssertEqual(call.phase, .muted)
        XCTAssertEqual(ear.listens, 1)
    }

    func testAnInterruptionEndWithoutABeginChangesNothing() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        call.interruption(began: false) // the app came back to the front
        try? await Task.sleep(for: .milliseconds(30))
        XCTAssertEqual(ear.listens, 1)
        XCTAssertTrue(ear.parkedNow)
        XCTAssertEqual(tones(.yourTurn), 1)
    }

    // MARK: (c) replies stopping midway

    func testAPhoneCallMidReplyReadsItAgainAfter() async {
        await speaking("A long answer.")
        call.interruption(began: true)
        await until("the reply stops") { [self] in !mouth.talking && call.phase == .muted }
        XCTAssertEqual(mouth.stops, 1)
        try? await Task.sleep(for: .milliseconds(30))
        XCTAssertEqual(mouth.said, ["A long answer."], "nothing is read while the phone call goes on")
        call.interruption(began: false)
        await until("read again") { [self] in mouth.talking && mouth.said == ["A long answer.", "A long answer."] }
        mouth.finish()
        await until("listening") { [self] in ear.parkedNow }
    }

    func testARepliesArrivingDuringAnInterruptionWait() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        call.interruption(began: true)
        await until("paused") { [self] in call.phase == .muted }
        line.push(.reply(task: "r1", text: "Done."))
        try? await Task.sleep(for: .milliseconds(30))
        XCTAssertEqual(mouth.said, [], "not over a phone call")
        call.interruption(began: false)
        await until("read after") { [self] in mouth.said == ["Done."] }
    }

    func testAnEngineRestartMidReplyDoesNotCutIt() async {
        await speaking()
        call.audioRestarted()
        try? await Task.sleep(for: .milliseconds(30))
        XCTAssertEqual(mouth.stops, 0)
        XCTAssertTrue(mouth.talking)
        mouth.finish()
        await until("listening") { [self] in ear.parkedNow }
    }

    func testANewReplyWhileOnePlaysIsQueuedNotCutting() async {
        await speaking("First.")
        line.push(.reply(task: "r2", text: "Second."))
        try? await Task.sleep(for: .milliseconds(30))
        XCTAssertEqual(mouth.stops, 0, "a new reply never cuts the one playing")
        mouth.finish()
        await until("second read") { [self] in mouth.said == ["First.", "Second."] }
        mouth.finish()
        await until("listening") { [self] in ear.parkedNow }
    }

    func testAReplyWithoutItsTaskEndGivesTheTurnBack() async {
        // The stream dropped after `speak`: the resync brings the reply, and
        // `task.done` never comes. A reply finishes its task on the server.
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        ear.say("What's running?")
        await until("waiting") { [self] in call.phase == .waiting }
        line.push(.reply(task: "t1", text: "Two workers."))
        await until("reading") { [self] in mouth.talking }
        mouth.finish()
        await until("his turn again") { [self] in ear.parkedNow && ear.listens == 2 }
    }

    func testTheReplyToHisNewestTurnIsNeverDropped() async {
        // He talks over a reply; the reply to his new turn arrives before
        // his turn has even been sent (the server is fast, the phone slow).
        await speaking("Old news.")
        line.push(.taskOpened(task: "t9"))
        await until("t9 open") { [self] in call.working }
        call.bargeIn()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.reply(task: "t1", text: "Fresh answer.")) // t1: what send() will return
        ear.say("Actually, what changed?")
        await until("sent") { [self] in line.sent == ["Actually, what changed?"] }
        await until("fresh answer read") { [self] in mouth.said.last == "Fresh answer." }
        mouth.finish()
        line.push(.reply(task: "t9", text: "Stale."))
        try? await Task.sleep(for: .milliseconds(30))
        XCTAssertFalse(mouth.said.contains("Stale."), "the earlier task's reply stays in the chat")
    }

    func testTheReplyToTheNewTurnAfterItIsSentIsRead() async {
        await speaking("Old news.")
        call.bargeIn()
        await until("listening") { [self] in ear.parkedNow }
        ear.say("Stop, new question")
        await until("waiting") { [self] in call.phase == .waiting }
        line.push(.taskOpened(task: "t1"))
        line.push(.reply(task: "t1", text: "New answer."))
        await until("read") { [self] in mouth.said.last == "New answer." }
    }
}

// MARK: - one listen, decided

/// MicEar's decision at each poll (the recognizer's ways of ending, with
/// made-up times).
final class ListenVerdictTests: XCTestCase {
    func testSilentBluetoothFallback() {
        func needsPhone(_ elapsed: Double, signal: Bool = false, tried: Bool = false,
                        bluetooth: Bool = true, text: String = "", buffers: Int = 30) -> Bool {
            MicEar.needsPhoneMic(bluetooth: bluetooth, tried: tried, hasSignal: signal,
                                 elapsed: elapsed, buffers: buffers, transcript: text)
        }
        XCTAssertTrue(needsPhone(3))
        XCTAssertTrue(needsPhone(2, buffers: 0))
        XCTAssertFalse(needsPhone(2))
        XCTAssertFalse(needsPhone(4, signal: true))
        XCTAssertFalse(needsPhone(4, tried: true))
        XCTAssertFalse(needsPhone(4, bluetooth: false))
        XCTAssertFalse(needsPhone(4, text: "hello"))
    }

    func verdict(_ p: MicEar.Poll) -> Heard? { MicEar.verdict(p, pause: 1.2, window: 45) }

    func testTheRecognizersTimeLimitMidSentenceKeepsTheWords() {
        // Server recognition stops at about a minute: the words so far are the turn.
        XCTAssertEqual(verdict(.init(transcript: "and then the build", quiet: 0.1, elapsed: 60, done: true, error: 1110)),
                       .said("and then the build"))
    }

    func testNoSpeechIsAQuietTurn() {
        for code in [1110, 216, 301, 203] {
            XCTAssertEqual(verdict(.init(elapsed: 5, done: true, error: code, errorText: "x")), .silence, "code \(code)")
        }
    }

    func testARealRecognizerErrorIsAFailure() {
        XCTAssertEqual(verdict(.init(elapsed: 1.1, done: true, error: 1101, errorText: "Couldn't connect")),
                       .failed("Couldn't connect"))
    }

    func testNoSoundFromTheMicrophoneIsAFailure() {
        XCTAssertNil(verdict(.init(elapsed: 1.5, buffers: 0)), "a moment to start")
        XCTAssertEqual(verdict(.init(elapsed: 2.5, buffers: 0)), .failed("The microphone isn't sending any sound."))
    }

    func testAQuietRoomIsSilenceAfterTheWindow() {
        XCTAssertNil(verdict(.init(elapsed: 30, buffers: 300)))
        XCTAssertEqual(verdict(.init(elapsed: 45, buffers: 450)), .silence)
    }

    func testARecognizerThatGivesUpAtOnceIsNotAskedAgainAtOnce() {
        XCTAssertNil(verdict(.init(elapsed: 0.2, done: true, error: 1101, errorText: "x")))
        XCTAssertNil(verdict(.init(elapsed: 0.2, done: true, error: 1110)))
    }

    func testAPauseAfterWordsEndsTheTurn() {
        XCTAssertNil(verdict(.init(transcript: "fix the", quiet: 0.5, elapsed: 3)))
        XCTAssertEqual(verdict(.init(transcript: "fix the build", quiet: 1.2, elapsed: 4)), .said("fix the build"))
    }

    func testUnchangedTranscriptDoesNotEndWhileMicStillHearsSpeech() {
        XCTAssertNil(verdict(.init(transcript: "run the tests", quiet: 2, speechQuiet: 0.1, elapsed: 8)))
        XCTAssertEqual(verdict(.init(transcript: "run the tests", quiet: 2, speechQuiet: 1.2, elapsed: 9)),
                       .said("run the tests"))
    }

    func testQueuedAudioOnlyTakesTheTurnAfterTheMicIsQuiet() {
        XCTAssertNil(verdict(.init(elapsed: 0.8, wantsTurn: true)))
        XCTAssertNil(verdict(.init(speechQuiet: 0.1, elapsed: 2, wantsTurn: true)))
        XCTAssertEqual(verdict(.init(speechQuiet: 1.2, elapsed: 3, wantsTurn: true)), .cancelled)
        XCTAssertNil(verdict(.init(transcript: "let me finish", quiet: 0.2, elapsed: 3, wantsTurn: true)))
    }
}

// MARK: - starting and stopping

@MainActor
final class VoiceModeStartTests: XCTestCase {
    var api: API!
    var mode: VoiceMode!
    var builds = 0
    var ears: [FakeEar] = []
    var lines: [FakeLine] = []
    /// While set, building waits (a permission prompt on screen).
    var held: [CheckedContinuation<Void, Never>] = []
    var hold = false
    var failNext: String?

    override func setUp() async throws {
        api = API(conn: Connection(base: "https://127.0.0.1:9", pin: ""), token: "")
        builds = 0; ears = []; lines = []; held = []; hold = false; failNext = nil
        mode = VoiceMode()
        mode.assemble = { [unowned self] _, _, _ in
            builds += 1
            if hold { await withCheckedContinuation { held.append($0) } }
            if let f = failNext {
                failNext = nil
                return .failure(VoiceMode.StartProblem(message: f))
            }
            let ear = FakeEar(), line = FakeLine()
            ears.append(ear)
            lines.append(line)
            return .success(VoiceMode.Parts(ear: ear, mouth: FakeMouth(), line: line))
        }
    }

    override func tearDown() async throws {
        mode.stop()
    }

    func letItStart() {
        hold = false
        held.forEach { $0.resume() }
        held = []
    }

    func until(_ what: String, _ cond: @escaping @MainActor () -> Bool) async {
        for _ in 0..<400 {
            if cond() { return }
            try? await Task.sleep(for: .milliseconds(5))
        }
        XCTFail("timed out waiting for: \(what) (builds \(builds), active \(mode.active))")
    }

    func start() async { await mode.start(api: api, mainID: "main", language: "") }

    func testADoubleTapStartsOneConversation() async {
        hold = true
        let first = Task { await start() }
        let second = Task { await start() }
        await until("the first is starting") { [self] in held.count >= 1 }
        try? await Task.sleep(for: .milliseconds(20))
        letItStart()
        await first.value
        await second.value
        XCTAssertEqual(builds, 1, "the second tap must not build a second call (two engines on one microphone)")
        XCTAssertTrue(mode.active)
    }

    func testStopWhileStartingCancelsItAndTheNextStartWorks() async {
        hold = true
        let first = Task { await start() }
        await until("starting") { [self] in held.count == 1 }
        mode.stop()
        letItStart()
        await first.value
        XCTAssertFalse(mode.active, "stopped before it was up: it doesn't start anyway")
        XCTAssertNil(mode.call)
        await start()
        XCTAssertTrue(mode.active)
        XCTAssertEqual(builds, 2)
    }

    func testStartRightAfterACallEndedStartsAFreshOne() async {
        await start()
        let old = mode.call
        old?.end() // ending: VoiceMode hasn't cleared it yet
        await start()
        await until("a fresh call") { [self] in mode.active && mode.call !== old }
        XCTAssertEqual(builds, 2)
    }

    func testStartWhileOnDoesNothing() async {
        await start()
        let current = mode.call
        await start()
        XCTAssertTrue(mode.call === current)
        XCTAssertEqual(builds, 1)
    }

    func testAFailedStartSaysWhyAndTheNextTryWorks() async {
        failNext = "The microphone is off for Switchboard (Settings → Privacy → Microphone)."
        await start()
        XCTAssertFalse(mode.active)
        XCTAssertEqual(mode.shownProblem, "The microphone is off for Switchboard (Settings → Privacy → Microphone).")
        await start()
        XCTAssertTrue(mode.active)
        XCTAssertNil(mode.shownProblem)
    }

    func testTheCallsOwnProblemsAreShown() async {
        await start()
        lines.last?.push(.connected(false))
        await until("shown") { [self] in mode.shownProblem == "Reconnecting to the server…" }
    }

    func testStartThenStopThenStart() async {
        await start()
        mode.stop()
        XCTAssertFalse(mode.active)
        await start()
        XCTAssertTrue(mode.active)
        await until("listening") { [self] in ears.last?.parkedNow == true }
    }
}

// MARK: - the audio engine coming back, and dictation

final class EngineRetryTests: XCTestCase {
    func testARestartThatWorkedIsNotRetried() {
        XCTAssertNil(CallAudio.retryAfter(tapped: true, running: true, tries: 0))
    }

    func testNoInputFormatYetIsRetriedWithBackoffThenGivenUp() {
        let waits = (0..<7).map { CallAudio.retryAfter(tapped: false, running: true, tries: $0) }
        XCTAssertEqual(waits, [.milliseconds(250), .milliseconds(500), .seconds(1), .seconds(2), .seconds(2), .seconds(2), nil])
        XCTAssertNotNil(CallAudio.retryAfter(tapped: true, running: false, tries: 0), "an engine that wouldn't start")
    }
}

@MainActor
final class DictationDuringConversationTests: XCTestCase {
    func testDictationThenConversationThenDictation() async {
        let mode = VoiceMode()
        mode.assemble = { _, _, _ in .success(VoiceMode.Parts(ear: FakeEar(), mouth: FakeMouth(), line: FakeLine())) }
        XCTAssertFalse(VoiceMode.onAir)
        await mode.start(api: API(conn: Connection(base: "https://127.0.0.1:9", pin: ""), token: ""), mainID: "main", language: "")
        XCTAssertTrue(VoiceMode.onAir)
        // Dictation from another screen's composer while it's on: refused,
        // with a reason, before it touches the audio session.
        let voice = Voice()
        await voice.startListening()
        XCTAssertEqual(voice.state, .idle)
        XCTAssertEqual(voice.problem, Voice.busyInConversation)
        mode.stop()
        XCTAssertFalse(VoiceMode.onAir, "after it, dictation is allowed again")
    }
}

final class HostSpeechFrameTests: XCTestCase {
    private actor Frames {
        var values: [Data] = []
        func append(_ frame: Data) { values.append(frame) }
    }

    private func bytes(_ data: [UInt8]) -> AsyncStream<UInt8> {
        AsyncStream { continuation in
            for byte in data { continuation.yield(byte) }
            continuation.finish()
        }
    }

    func testBigEndianLengthsKeepPCMBytesAndAcceptMaximumFrame() async throws {
        let pcm: [UInt8] = [0xff, 0x7f, 0, 0x80]
        let largest = [UInt8](repeating: 0x42, count: 32_768)
        let wire: [UInt8] = [0, 0, 0, 4] + pcm + [0, 0, 0x80, 0] + largest + [0, 0, 0, 0]
        let frames = Frames()
        try await HostSpeechFrames.read(bytes(wire)) { await frames.append($0) }
        let values = await frames.values
        XCTAssertEqual(values, [Data(pcm), Data(largest)])
    }

    func testOddAndOversizedLengthsFailBeforeReadingPayload() async {
        await assertFramingError([0, 0, 0, 3], .invalidLength)
        await assertFramingError([0, 0, 0x80, 2], .invalidLength)
        await assertFramingError([0xff, 0xff, 0xff, 0xff], .invalidLength)
    }

    func testEOFRequiresAnExplicitTerminator() async {
        await assertFramingError([], .prematureEOF)
        await assertFramingError([0, 0, 0], .prematureEOF)
        await assertFramingError([0, 0, 0, 2, 0xff], .prematureEOF)
        await assertFramingError([0, 0, 0, 2, 0xff, 0x7f], .prematureEOF)
    }

    private func assertFramingError(_ wire: [UInt8], _ expected: HostSpeechFrames.FramingError,
                                    file: StaticString = #filePath, line: UInt = #line) async {
        do {
            try await HostSpeechFrames.read(bytes(wire)) { _ in }
            XCTFail("Expected \(expected)", file: file, line: line)
        } catch {
            XCTAssertEqual(error as? HostSpeechFrames.FramingError, expected, file: file, line: line)
        }
    }
}

@MainActor
final class HostSpeechPlaybackTests: XCTestCase {
    private typealias Outcome = HostSpeechPlayback.Outcome
    private var callbacks: [@MainActor () -> Void] = []
    private var outcome: Outcome?

    func testFailureBeforePlaybackAllowsFallback() async {
        let playback = HostSpeechPlayback()
        let result = await playback.play { _ in
            throw HostSpeechFrames.FramingError.prematureEOF
        } schedule: { _, _ in
            XCTFail("No frame should be scheduled")
            return false
        }
        XCTAssertEqual(result, .fallback)
    }

    func testHostCanStartAfterTheOldOneSecondCutoff() async {
        let playback = HostSpeechPlayback()
        let result = await playback.play { consume in
            try await Task.sleep(for: .milliseconds(1150))
            try await consume(Data([0, 0]))
        } schedule: { _, played in
            Task { @MainActor in played() }
            return true
        }
        XCTAssertEqual(result, .played)
        XCTAssertEqual(playback.framesPlayed, 1)
    }

    func testTimeoutReturnsFallbackAndIgnoresAnUncooperativeLateFrame() async {
        let playback = HostSpeechPlayback(firstAudioTimeout: .milliseconds(50))
        let gate = Gate()
        let result = await playback.play { consume in
            await gate.wait()
            do {
                try await consume(Data([0, 0]))
                XCTFail("A late frame should be rejected")
            } catch is CancellationError {
                await gate.markRejected()
            }
        } schedule: { _, _ in
            XCTFail("A late frame should not be scheduled")
            return false
        }
        XCTAssertEqual(result, .fallback)
        gate.release()
        await until { gate.rejected }
        XCTAssertEqual(playback.framesPlayed, 0)
    }

    func testBluetoothQueueCoversDelayedFirstCompletionAndDrainsAfterStreamFailure() async {
        let playback = HostSpeechPlayback()
        let reply = start(playback, frames: 21)
        defer { playback.stop() }
        // At 80 ms/frame, the first A2DP completion may arrive after 6
        // frames have rendered. No completion is required to queue 1.5 s.
        await until { callbacks.count >= 19 }
        guard callbacks.count == 19 else { return XCTFail("Expected bounded audio lookahead") }
        XCTAssertTrue(playback.isPlaying)
        callbacks[0]()
        await until { callbacks.count >= 20 }
        guard callbacks.count == 20 else { return XCTFail("One free slot should admit one frame") }
        callbacks[1]()
        await until { callbacks.count == 21 }
        guard callbacks.count == 21 else { return }
        for callback in callbacks[2..<20] { callback() }
        await Task.yield()
        XCTAssertNil(outcome)
        callbacks[20]()
        await reply.value
        XCTAssertEqual(outcome, .played)
        XCTAssertFalse(playback.isPlaying)
    }

    func testStopReleasesBackpressureAndDropsLatePlayerCompletions() async {
        let playback = HostSpeechPlayback()
        let reply = start(playback, frames: 30)
        await until { callbacks.count == 19 }
        playback.stop()
        callbacks.forEach { $0() }
        await reply.value
        XCTAssertEqual(callbacks.count, 19)
        XCTAssertEqual(outcome, .cancelled)
        XCTAssertFalse(playback.isPlaying)
    }

    private func start(_ playback: HostSpeechPlayback, frames: Int) -> Task<Void, Never> {
        Task {
            outcome = await playback.play { consume in
                for _ in 0..<frames { try await consume(Data(count: 3840)) }
                throw HostSpeechFrames.FramingError.prematureEOF
            } schedule: { _, played in
                self.callbacks.append(played)
                return true
            }
        }
    }

    private func until(_ condition: () -> Bool, file: StaticString = #filePath, line: UInt = #line) async {
        for _ in 0..<400 {
            if condition() { return }
            try? await Task.sleep(for: .milliseconds(5))
        }
        XCTFail("Timed out waiting for host playback", file: file, line: line)
    }

    @MainActor
    private final class Gate {
        private var waiter: CheckedContinuation<Void, Never>?
        private var isOpen = false
        private(set) var rejected = false

        func wait() async {
            if !isOpen { await withCheckedContinuation { waiter = $0 } }
        }

        func release() {
            isOpen = true
            waiter?.resume()
            waiter = nil
        }

        func markRejected() { rejected = true }
    }
}
