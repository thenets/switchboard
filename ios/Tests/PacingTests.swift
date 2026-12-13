import XCTest
@testable import Switchboard

// Pacing (docs/voice-call.md, "Pacing"): the server's acknowledgment,
// progress updates and the result, as the call queues and says them. Lines
// only ever play at a pause: never over Luiz, never over another line.
// FakeEar and FakeLine are CallTests', ParkedMouth is BargeInTests'.

@MainActor
final class PacingTests: XCTestCase {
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

    /// Lets queued work run, for "nothing happens" checks.
    func settle() async { try? await Task.sleep(for: .milliseconds(60)) }

    /// He asks for machine work; the server acknowledges it and the line
    /// has been said (finished).
    func askAndHearTheAck(_ words: String = "Build the app", ack: String = "Sure, I'll see if the build goes through.") async {
        ear.script = [.said(words)]
        call.start()
        await until("sent") { [self] in line.sent == [words] }
        line.push(.taskOpened(task: "t1"))
        line.push(.ack(task: "t1", text: ack))
        await until("ack spoken") { [self] in mouth.said == [ack] && mouth.talking }
        mouth.finish()
    }

    // MARK: the acknowledgment

    func testTheAckIsSaidAtOnceAndTheMicrophoneOpensAfterIt() async {
        await askAndHearTheAck()
        await until("listening while the machine works") { [self] in ear.parkedNow }
        XCTAssertFalse(call.working, "an acknowledged turn doesn't keep the microphone closed")
        XCTAssertEqual(call.phase, .listening)
        XCTAssertTrue(mouth.cues.contains(.yourTurn))
        // Even with the main session busy on it.
        line.push(.mainBusy(true))
        await settle()
        XCTAssertTrue(ear.parkedNow)
    }

    func testTheAckIsSaidWhileHisTurnIsStillBeingSent() async {
        // The server words the line in parallel with the cleanup, so it
        // usually arrives before the POST returns: it plays at once.
        let held = HeldLine()
        call = CallController(ear: ear, mouth: mouth, line: held, now: { [unowned self] in clock })
        ear.script = [.said("Build the app")]
        call.start()
        await until("sending") { held.pending != nil }
        XCTAssertNotEqual(call.phase, .listening)
        held.push(.ack(task: "t1", text: "Sure, I'll see if the build goes through."))
        await until("said before the POST returned") { [self] in mouth.said == ["Sure, I'll see if the build goes through."] }
        XCTAssertNotNil(held.pending, "still in flight")
        mouth.finish()
        await until("listening while it is still in flight") { [self] in ear.parkedNow }
        held.finish("t1")
        await settle()
        XCTAssertFalse(call.working)
        XCTAssertTrue(ear.parkedNow)
    }

    func testAnUnacknowledgedTurnStillWaitsWithTheMicrophoneClosed() async {
        ear.script = [.said("What's your name?")]
        call.start()
        await until("waiting") { [self] in call.phase == .waiting }
        line.push(.taskOpened(task: "t1"))
        await settle()
        XCTAssertFalse(ear.parkedNow)
        XCTAssertTrue(call.working)
    }

    func testAnAckAfterItsReplyIsNotSaid() async {
        ear.script = [.said("Run the tests")]
        call.start()
        await until("sent") { [self] in line.sent.count == 1 }
        line.push(.reply(task: "t1", text: "They pass."))
        line.push(.ack(task: "t1", text: "On it."))
        await until("reply") { [self] in mouth.said == ["They pass."] }
        mouth.finish()
        await settle()
        XCTAssertEqual(mouth.said, ["They pass."])
    }

    func testAQueuedAckIsDroppedWhenItsReplyComes() async {
        // A line is playing; the ack and then its reply queue behind it.
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.reply(task: "u0", text: "Earlier news."))
        await until("playing") { [self] in mouth.talking }
        line.push(.ack(task: "t1", text: "On it."))
        line.push(.reply(task: "t1", text: "Done: it builds."))
        await settle() // all three are queued behind the line playing
        mouth.finish()
        await until("reply") { [self] in mouth.said.count == 2 }
        XCTAssertEqual(mouth.said, ["Earlier news.", "Done: it builds."])
    }

    // MARK: results wait for a pause

    func testAResultWaitsWhileLuizIsTalking() async {
        await askAndHearTheAck()
        await until("listening") { [self] in ear.parkedNow }
        ear.hear("And also check")
        line.push(.reply(task: "u1", text: "The build went through."))
        await settle()
        XCTAssertTrue(ear.parkedNow, "a result never cuts him off")
        XCTAssertEqual(mouth.said.count, 1)
        ear.say("And also check the docs")
        await until("his turn sent, then the result") { [self] in
            line.sent.last == "And also check the docs" && mouth.said.last == "The build went through."
        }
    }

    func testAResultWaitsWhileALineIsPlaying() async {
        ear.script = [.said("Build the app")]
        call.start()
        await until("sent") { [self] in line.sent.count == 1 }
        line.push(.ack(task: "t1", text: "Sure, I'll see if the build goes through."))
        await until("ack playing") { [self] in mouth.talking }
        line.push(.reply(task: "u1", text: "The build went through."))
        await settle()
        XCTAssertEqual(mouth.said.count, 1, "a result never cuts the line playing")
        XCTAssertEqual(mouth.stops, 0)
        mouth.finish()
        await until("result at the pause") { [self] in mouth.said.last == "The build went through." }
    }

    func testAResultTakesAQuietMicrophone() async {
        await askAndHearTheAck()
        await until("listening, nothing said") { [self] in ear.parkedNow }
        line.push(.reply(task: "u1", text: "The build went through."))
        await until("said at the pause") { [self] in mouth.said.last == "The build went through." }
    }

    // MARK: progress updates

    func testOnlyTheLatestUpdateIsSaid() async {
        ear.script = [.said("Run the tests")]
        call.start()
        await until("sent") { [self] in line.sent.count == 1 }
        line.push(.ack(task: "t1", text: "On it, running the tests."))
        await until("ack playing") { [self] in mouth.talking }
        line.push(.progress(task: "t1", text: "Vita has started on it."))
        line.push(.progress(task: "t1", text: "Vita is running go test."))
        await settle() // all three are queued behind the line playing
        mouth.finish()
        await until("one update") { [self] in mouth.said.count == 2 }
        mouth.finish()
        await settle()
        XCTAssertEqual(mouth.said, ["On it, running the tests.", "Vita is running go test."])
    }

    func testAResultDropsQueuedUpdates() async {
        ear.script = [.said("Run the tests")]
        call.start()
        await until("sent") { [self] in line.sent.count == 1 }
        line.push(.ack(task: "t1", text: "On it."))
        await until("ack playing") { [self] in mouth.talking }
        line.push(.progress(task: "t1", text: "Vita is running go test."))
        line.push(.reply(task: "u1", text: "The tests pass."))
        await settle() // all three are queued behind the line playing
        mouth.finish()
        await until("result") { [self] in mouth.said.count == 2 }
        mouth.finish()
        await settle()
        XCTAssertEqual(mouth.said, ["On it.", "The tests pass."])
    }

    func testAnUpdateAfterItsJobEndedIsDropped() async {
        await askAndHearTheAck()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.jobDone(task: "t1"))
        line.push(.progress(task: "t1", text: "Vita is running go test."))
        await settle()
        XCTAssertEqual(mouth.said.count, 1)
    }

    func testAnUpdateWaitsWhileLuizIsTalking() async {
        await askAndHearTheAck()
        await until("listening") { [self] in ear.parkedNow }
        ear.hear("how is")
        line.push(.progress(task: "t1", text: "Vita is running go test."))
        await settle()
        XCTAssertEqual(mouth.said.count, 1)
        XCTAssertTrue(ear.parkedNow)
    }

    // MARK: wait_for_result, barge-in, the idle limit

    func testWaitForResultSaysNoNoSpokenAnswer() async {
        await askAndHearTheAck()
        line.push(.later(task: "t1"))
        line.push(.taskClosed(task: "t1", status: "done", note: "result follows: vita is building", spoken: false))
        await settle()
        XCTAssertEqual(mouth.said, ["Sure, I'll see if the build goes through."])
        // The result comes later, as the main session's own line.
        line.push(.reply(task: "u9", text: "The build went through. Want me to install it?"))
        await until("result") { [self] in mouth.said.last == "The build went through. Want me to install it?" }
    }

    func testABargeInMakesEarlierAcksAndUpdatesStale() async {
        ear.script = [.said("Build the app")]
        call.start()
        await until("sent") { [self] in line.sent.count == 1 }
        line.push(.taskOpened(task: "t1"))
        line.push(.reply(task: "u0", text: "A long reply about something else."))
        await until("playing") { [self] in mouth.talking && call.phase == .speaking }
        call.bargeIn()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.ack(task: "t1", text: "Sure, I'll see if the build goes through."))
        line.push(.progress(task: "t1", text: "Vita is building."))
        await settle()
        XCTAssertEqual(mouth.said, ["A long reply about something else."])
        // His new turn's acknowledgment still plays.
        ear.say("Actually, run the tests")
        await until("sent") { [self] in line.sent.count == 2 }
        line.push(.ack(task: "t2", text: "On it, running the tests."))
        await until("new ack") { [self] in mouth.said.last == "On it, running the tests." }
    }

    func testNoIdleHangUpWhileAJobIsOpen() async {
        await askAndHearTheAck()
        await until("listening") { [self] in ear.parkedNow }
        clock = clock.addingTimeInterval(301)
        ear.script = [.silence]
        ear.stop()
        await until("listening again") { [self] in ear.listens >= 3 && ear.parkedNow }
        XCTAssertNotEqual(call.phase, .ended, "the machine still works on his request")
        line.push(.jobDone(task: "t1"))
        ear.script = [.silence]
        ear.stop()
        await until("said goodbye") { [self] in mouth.said.last == "Ending the call." }
        mouth.finish()
        await until("ended") { [self] in call.phase == .ended }
    }
}

/// A line whose send stays in flight until `finish`.
@MainActor
final class HeldLine: Line {
    private var cont: AsyncStream<LineEvent>.Continuation?
    private(set) var pending: CheckedContinuation<String, Error>?

    func events() -> AsyncStream<LineEvent> { AsyncStream { cont = $0 } }
    func push(_ e: LineEvent) { cont?.yield(e) }
    func send(_ text: String, interrupted: Bool) async throws -> String {
        try await withCheckedThrowingContinuation { pending = $0 }
    }
    func finish(_ task: String) { pending?.resume(returning: task); pending = nil }
    func answerStart(_ session: String, allow: Bool) async throws {}
}

final class PacingLineTests: XCTestCase {
    func event(_ type: String, task: String = "t1", text: String? = nil) -> ServerEvent {
        ServerEvent(seq: 1, type: type, session: "main", task: task, status: nil, text: text)
    }

    @MainActor
    func testTheServersPacingEvents() {
        XCTAssertEqual(ServerLine.mainEvents(event("voice.ack", text: "On it.")), [.ack(task: "t1", text: "On it.")])
        XCTAssertEqual(ServerLine.mainEvents(event("voice.progress", text: "Vita is building.")),
                       [.progress(task: "t1", text: "Vita is building.")])
        XCTAssertEqual(ServerLine.mainEvents(event("voice.later")), [.later(task: "t1")])
        XCTAssertEqual(ServerLine.mainEvents(event("voice.job")), [.jobDone(task: "t1")])
    }

    func testDetailsShowUnderTheReplyNeverInIt() {
        let t = ChatTask(id: "t1", session: "main", text: "build it", status: "done", reply: "The build went through.",
                         details: "make build\nok")
        XCTAssertEqual(t.reply, "The build went through.")
        XCTAssertEqual(t.shownReply, "The build went through.\n\n```\nmake build\nok\n```")
        let plain = ChatTask(id: "t2", session: "main", text: "x", status: "done", reply: "Yes.")
        XCTAssertEqual(plain.shownReply, "Yes.")
    }
}
