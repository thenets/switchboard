import XCTest
@testable import Switchboard

// The call's state machine with a fake microphone, speaker and server.

@MainActor
final class FakeEar: Ear {
    /// What the next listens hear; nil waits until stopped (a quiet room).
    var script: [Heard?] = []
    var partials: [String: String] = [:]
    private(set) var listens = 0
    private var parked: CheckedContinuation<Heard, Never>?
    private var onPartial: (@MainActor (String) -> Void)?

    func listen(onPartial: @escaping @MainActor (String) -> Void) async -> Heard {
        listens += 1
        if !script.isEmpty, let next = script.removeFirst() {
            if case let .said(t) = next { onPartial(t) }
            await Task.yield()
            return next
        }
        self.onPartial = onPartial
        return await withCheckedContinuation { parked = $0 }
    }

    /// Words arrive while he is still talking.
    func hear(_ words: String) { onPartial?(words) }

    var parkedNow: Bool { parked != nil }

    func stop() {
        parked?.resume(returning: .cancelled)
        parked = nil
    }

    /// Luiz says something into a parked listen.
    func say(_ text: String) {
        parked?.resume(returning: .said(text))
        parked = nil
    }
}

@MainActor
final class FakeMouth: Mouth {
    private(set) var said: [String] = []
    private(set) var cues: [Cue] = []
    func say(_ text: String) async { said.append(text); await Task.yield() }
    func stop() {}
    func cue(_ cue: Cue) async { cues.append(cue) }
}

@MainActor
final class FakeLine: Line {
    private(set) var sent: [String] = []
    private(set) var answers: [(String, Bool)] = []
    private var cont: AsyncStream<LineEvent>.Continuation?
    var failSend = false

    func events() -> AsyncStream<LineEvent> {
        AsyncStream { cont = $0 }
    }

    func push(_ e: LineEvent) { cont?.yield(e) }

    func send(_ text: String) async throws -> String {
        if failSend { throw APIError(message: "offline") }
        sent.append(text)
        return "t\(sent.count)"
    }

    func answerStart(_ session: String, allow: Bool) async throws {
        answers.append((session, allow))
    }
}

@MainActor
final class CallTests: XCTestCase {
    var ear: FakeEar!
    var mouth: FakeMouth!
    var line: FakeLine!
    var call: CallController!
    var clock = Date(timeIntervalSince1970: 0)

    override func setUp() async throws {
        ear = FakeEar()
        mouth = FakeMouth()
        line = FakeLine()
        call = CallController(ear: ear, mouth: mouth, line: line, now: { [unowned self] in clock })
    }

    override func tearDown() async throws {
        call.end()
    }

    /// Lets the loop run until `cond` holds (or fails after 2 s).
    func until(_ what: String, _ cond: @escaping @MainActor () -> Bool) async {
        for _ in 0..<400 {
            if cond() { return }
            try? await Task.sleep(for: .milliseconds(5))
        }
        XCTFail("timed out waiting for: \(what) (phase \(call.phase), said \(mouth.said), sent \(line.sent))")
    }

    func testTwoTurnConversation() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        ear.say("What's running?")
        await until("sent") { [self] in line.sent == ["What's running?"] }
        await until("waiting") { [self] in call.phase == .waiting }
        XCTAssertFalse(ear.parkedNow, "the microphone stays closed while the main session works")

        line.push(.reply(task: "t1", text: "Two workers."))
        line.push(.taskClosed(task: "t1", status: "done", note: "Two workers.", spoken: false))
        await until("listening again") { [self] in ear.parkedNow && mouth.said == ["Two workers."] }
        ear.say("Thanks")
        await until("second turn sent") { [self] in line.sent.count == 2 }
        XCTAssertEqual(mouth.cues.filter { $0 == .sent }.count, 2)
        XCTAssertTrue(mouth.cues.contains(.yourTurn))
    }

    func testUnpromptedReplyTakesTheTurnFromAQuietMicrophone() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.reply(task: "u1", text: "The worker finished."))
        await until("spoken") { [self] in mouth.said == ["The worker finished."] }
        await until("listening again") { [self] in ear.parkedNow }
        XCTAssertEqual(line.sent, [])
    }

    func testReplyWaitsWhileLuizIsTalking() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        ear.hear("Start a worker for")
        line.push(.reply(task: "u2", text: "Done with that."))
        try? await Task.sleep(for: .milliseconds(50))
        XCTAssertTrue(ear.parkedNow, "a reply must not cut Luiz off")
        XCTAssertEqual(mouth.said, [])
        ear.say("Start a worker for the API")
        await until("sent, then spoken") { [self] in
            line.sent == ["Start a worker for the API"] && mouth.said == ["Done with that."]
        }
    }

    func testReplyIsNotReadTwice() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.reply(task: "t9", text: "Once."))
        line.push(.reply(task: "t9", text: "Once.")) // resync repeat
        line.push(.taskClosed(task: "t9", status: "done", note: "Once.", spoken: false))
        await until("spoken") { [self] in mouth.said == ["Once."] }
        try? await Task.sleep(for: .milliseconds(50))
        XCTAssertEqual(mouth.said, ["Once."])
    }

    func testTurnEndingWithoutAReplyIsSaid() async {
        ear.script = [.said("Do the thing")]
        call.start()
        await until("waiting") { [self] in call.phase == .waiting }
        line.push(.taskClosed(task: "t1", status: "failed", note: "the agent crashed", spoken: false))
        await until("said") { [self] in mouth.said == ["That didn't work: the agent crashed"] }
        await until("listening") { [self] in ear.parkedNow }
    }

    func testBusyMainSessionKeepsTheCallWaiting() async {
        ear.script = [.said("Check the logs")]
        call.start()
        await until("waiting") { [self] in call.phase == .waiting }
        line.push(.mainBusy(true))
        line.push(.reply(task: "t1", text: "Started a worker, approve it."))
        await until("spoken") { [self] in mouth.said.count == 1 }
        line.push(.taskClosed(task: "t1", status: "done", note: "", spoken: true))
        await until("still waiting") { [self] in call.phase == .waiting }
        XCTAssertFalse(ear.parkedNow)
        line.push(.mainBusy(false))
        await until("listening") { [self] in ear.parkedNow }
    }

    func testApproveAStartByVoice() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.startPending(StartRequest(session: "s1", name: "scratch", agent: "opencode", folder: "switchboard-demo")))
        await until("asked") { [self] in mouth.said.first?.contains("Say approve or deny") == true && ear.parkedNow }
        ear.say("Approve.")
        await until("approved") { [self] in line.answers.count == 1 }
        XCTAssertEqual(line.answers.first?.0, "s1")
        XCTAssertEqual(line.answers.first?.1, true)
        await until("confirmed") { [self] in mouth.said.last == "Approved." }
        XCTAssertEqual(line.sent, [], "the answer is never sent to the main session")
    }

    func testOnlyExactWordsApprove() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.startPending(StartRequest(session: "s1", name: "w", agent: "opencode", folder: "w")))
        await until("asked") { [self] in mouth.said.count == 1 && ear.parkedNow }
        ear.say("yes sure")
        await until("asked again") { [self] in mouth.said.last == "Say approve or deny." && ear.parkedNow }
        ear.say("sim")
        await until("left on screen") { [self] in mouth.said.last == "I'll leave it on the screen." }
        XCTAssertTrue(line.answers.isEmpty)
        await until("back to listening") { [self] in ear.parkedNow }
        // Not asked again.
        try? await Task.sleep(for: .milliseconds(50))
        XCTAssertEqual(mouth.said.count, 3)
    }

    func testEndPhraseEndsTheCall() async {
        ear.script = [.said("Hang up.")]
        call.start()
        await until("ended") { [self] in call.phase == .ended }
        XCTAssertEqual(line.sent, [])
        XCTAssertEqual(mouth.said, ["Ending the call."])
    }

    func testSilenceKeepsTheCallOpenUntilTheIdleLimit() async {
        ear.script = [.silence, .silence]
        call.start()
        await until("two silences") { [self] in ear.listens >= 3 }
        XCTAssertNotEqual(call.phase, .ended)
        clock = clock.addingTimeInterval(301)
        ear.stop() // the next listen will hear silence after the limit
        ear.script = [.silence]
        await until("ended") { [self] in call.phase == .ended }
        XCTAssertEqual(mouth.said.last, "Ending the call.")
    }

    func testSendFailureIsSpokenAndTheCallGoesOn() async {
        line.failSend = true
        ear.script = [.said("hello")]
        call.start()
        await until("problem said") { [self] in mouth.said.first?.hasPrefix("I couldn't send that") == true }
        await until("listening") { [self] in ear.parkedNow }
        XCTAssertTrue(mouth.cues.contains(.problem))
    }

    func testWords() {
        XCTAssertEqual(CallController.decision("Aprovar!"), true)
        XCTAssertEqual(CallController.decision("Deny."), false)
        XCTAssertNil(CallController.decision("yes"))
        XCTAssertNil(CallController.decision("approve the thing"))
        XCTAssertTrue(CallController.isEndPhrase("End call."))
        XCTAssertTrue(CallController.isEndPhrase("Desligar"))
        XCTAssertFalse(CallController.isEndPhrase("end the build call"))
    }
}
