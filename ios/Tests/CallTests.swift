import XCTest
@testable import Switchboard

// The call's state machine with a fake microphone, speaker and server.

@MainActor
final class FakeEar: Ear {
    /// What the next listens hear; nil waits until stopped (a quiet room).
    var script: [Heard?] = []
    var partials: [String: String] = [:]
    var hearingVoice = false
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

    func yieldWhenQuiet() {
        if !hearingVoice { stop() }
    }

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
    var holdSentCue = false
    var holdSpeech = false
    private var sentCue: CheckedContinuation<Void, Never>?
    private var speech: CheckedContinuation<Void, Never>?
    func say(_ text: String) async {
        said.append(text)
        if holdSpeech {
            await withCheckedContinuation { speech = $0 }
        } else {
            await Task.yield()
        }
    }
    func stop() {
        releaseSentCue()
        speech?.resume()
        speech = nil
    }
    func cue(_ cue: Cue) async {
        cues.append(cue)
        if cue == .sent && holdSentCue {
            await withCheckedContinuation { sentCue = $0 }
        }
    }
    func releaseSentCue() {
        sentCue?.resume()
        sentCue = nil
    }
}

@MainActor
final class FakeLine: Line {
    var allowsConcurrentTurns = false
    private(set) var sent: [String] = []
    /// Each sent turn's `interrupted`.
    private(set) var interrupted: [Bool] = []
    private(set) var answers: [(String, Bool)] = []
    private var cont: AsyncStream<LineEvent>.Continuation?
    var failSend = false

    func events() -> AsyncStream<LineEvent> {
        AsyncStream { cont = $0 }
    }

    func push(_ e: LineEvent) { cont?.yield(e) }

    func send(_ text: String, interrupted: Bool) async throws -> String {
        if failSend { throw APIError(message: "offline") }
        sent.append(text)
        self.interrupted.append(interrupted)
        return "t\(sent.count)"
    }

    private(set) var permissionAnswers: [(String, Bool)] = []

    func answer(_ request: CallRequest, allow: Bool) async throws {
        if let permission = request.permission {
            permissionAnswers.append((permission.request, allow))
        } else {
            answers.append((request.session, allow))
        }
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

    func testChannelFollowupAndWorkerAnswerIndependently() async {
        line.allowsConcurrentTurns = true
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        ear.say("Run the tests")
        await until("listening during work") { [self] in ear.parkedNow && line.sent.count == 1 }
        line.push(.taskOpened(task: "t1"))
        ear.say("List the tasks")
        await until("second turn") { [self] in ear.parkedNow && line.sent.count == 2 }
        XCTAssertEqual(call.pendingChannelTurns, 2)
        line.push(.reply(task: "t2", text: "Two tasks."))
        await until("side reply") { [self] in ear.parkedNow && mouth.said == ["Two tasks."] }
        XCTAssertEqual(call.pendingChannelTurns, 1)
        line.push(.reply(task: "t1", text: "Tests passed."))
        line.push(.reply(task: "t1", text: "Tests passed."))
        await until("worker result") { [self] in ear.parkedNow && mouth.said == ["Two tasks.", "Tests passed."] }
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

    func testDispatchDoesNotWaitForTheSentTone() async {
        mouth.holdSentCue = true
        defer { mouth.releaseSentCue() }
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        ear.say("Check the build")
        await until("sent while the tone is held") { [self] in
            mouth.cues.contains(.sent) && line.sent == ["Check the build"]
        }
        line.push(.ack(task: "t1", text: "Checking the build."))
        await Task.yield()
        XCTAssertTrue(mouth.said.isEmpty, "speech waits for the tone to finish")
        mouth.releaseSentCue()
        await until("acknowledgment") { [self] in mouth.said == ["Checking the build."] }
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

    func testVoiceApprovalWaitsForSpeechBeforeTheFirstPartial() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        ear.hearingVoice = true
        line.push(.startPending(CallRequest(session: "s1", name: "lab", agent: "codex", folder: "lab")))
        try? await Task.sleep(for: .milliseconds(50))
        XCTAssertTrue(ear.parkedNow)
        XCTAssertTrue(mouth.said.isEmpty)

        ear.hearingVoice = false
        ear.say("Let me finish my question")
        await until("the full turn is sent before the approval") { [self] in
            line.sent == ["Let me finish my question"] && mouth.said.first?.contains("Say allow or deny") == true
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

    func testDoneBeforeReplyStillReadsTheAnswer() async {
        call.start()
        call.handle(.taskOpened(task: "t1"))
        call.handle(.taskClosed(task: "t1", status: "done", note: "Ready.", spoken: false))
        call.handle(.jobDone(task: "t1"))
        try? await Task.sleep(for: .milliseconds(50))
        call.handle(.reply(task: "t1", text: "Ready."))
        await until("answer") { [self] in !mouth.said.isEmpty }
        XCTAssertEqual(mouth.said, ["Ready."])
    }

    func testLateWaitForResultAllowsAnotherTaskToAnswer() async {
        call.start()
        call.handle(.taskOpened(task: "t1"))
        call.handle(.taskClosed(task: "t1", status: "done", note: "", spoken: false))
        call.handle(.later(task: "t1"))
        try? await Task.sleep(for: .seconds(1))
        call.handle(.reply(task: "t2", text: "Built."))
        call.handle(.jobDone(task: "t1"))
        await until("result") { [self] in mouth.said.last == "Built." }
        XCTAssertEqual(mouth.said, ["Built."])
    }

    func testReplyReplacesFallbackQueuedDuringAnInterruption() async {
        call.start()
        call.interruption(began: true)
        call.handle(.taskOpened(task: "t1"))
        call.handle(.taskClosed(task: "t1", status: "done", note: "", spoken: false))
        try? await Task.sleep(for: .seconds(1))
        call.handle(.reply(task: "t1", text: "Ready."))
        call.interruption(began: false)
        await until("answer") { [self] in !mouth.said.isEmpty }
        XCTAssertEqual(mouth.said, ["Ready."])
    }

    func testResultFollowsNoteAloneSuppressesFallback() async {
        call.start()
        call.handle(.taskOpened(task: "t1"))
        call.handle(.taskClosed(task: "t1", status: "done", note: "result follows: building", spoken: false))
        try? await Task.sleep(for: .seconds(1))
        XCTAssertTrue(mouth.said.isEmpty)
    }

    func testDoneWithoutReplyWaitsThenReportsOnlyThatTask() async {
        call.start()
        call.handle(.taskOpened(task: "t1"))
        call.handle(.taskClosed(task: "t1", status: "done", note: "", spoken: false))
        call.handle(.reply(task: "t2", text: "Other answer."))
        await until("first line") { [self] in !mouth.said.isEmpty }
        XCTAssertEqual(mouth.said, ["Other answer."])
        await until("missing answer") { [self] in mouth.said.count == 2 }
        XCTAssertEqual(mouth.said, ["Other answer.", "No spoken answer came back."])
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

    func testParallelPermissionsByVoice() async throws {
        let data = Data(#"{"id":"w","agent":"codex","dir":"/work","status":"waiting","permissions":[{"request":"7","name":"bash","text":"Run pwd"},{"request":"8","name":"bash","text":"Run ls"}]}"#.utf8)
        let worker = try JSONDecoder().decode(AgentSession.self, from: data)
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.permissions([worker]))
        await until("first") { [self] in mouth.said.last?.contains("Run pwd") == true && ear.parkedNow }
        ear.say("Deny")
        await until("second") { [self] in mouth.said.last?.contains("Run ls") == true && ear.parkedNow }
        ear.say("Allow")
        await until("answered both") { [self] in line.permissionAnswers.count == 2 }
        XCTAssertEqual(line.permissionAnswers.map { $0.0 }, ["7", "8"])
        XCTAssertEqual(line.permissionAnswers.map { $0.1 }, [false, true])
        XCTAssertTrue(line.sent.isEmpty)
    }

    func testApproveAStartByVoice() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.startPending(CallRequest(session: "s1", name: "scratch", agent: "opencode", folder: "switchboard-demo")))
        await until("asked") { [self] in mouth.said.first?.contains("Say allow or deny") == true && ear.parkedNow }
        ear.say("Approve.")
        await until("approved") { [self] in line.answers.count == 1 }
        XCTAssertEqual(line.answers.first?.0, "s1")
        XCTAssertEqual(line.answers.first?.1, true)
        await until("confirmed") { [self] in mouth.said.last == "Approved." }
        XCTAssertEqual(line.sent, [], "the answer is never sent to the main session")
    }

    func testAmbiguousApprovalStaysOutOfDispatch() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.startPending(CallRequest(session: "s1", name: "w", agent: "opencode", folder: "w")))
        await until("asked") { [self] in mouth.said.count == 1 && ear.parkedNow }
        ear.say("Yes, please")
        await until("review reminder") { [self] in ear.parkedNow && mouth.said.last == "Review the pending approval on screen." }
        ear.say("Sim, por favor")
        await until("second reminder") { [self] in ear.parkedNow && mouth.said.count == 3 }
        ear.say("Allow 2")
        await until("numbered response stays on screen") { [self] in ear.parkedNow && mouth.said.count == 4 }
        XCTAssertTrue(line.answers.isEmpty)
        XCTAssertTrue(line.sent.isEmpty)
    }

    func testStaleApprovalDoesNotAnswerTheNextRequest() async {
        let first = CallRequest(session: "s1", name: "first", agent: "codex", folder: "first")
        let second = CallRequest(session: "s2", name: "second", agent: "codex", folder: "second")
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        call.handle(.starts([first, second]))
        await until("first request") { [self] in ear.parkedNow && mouth.said.last?.contains("first") == true }
        ear.say("Allow")
        call.handle(.starts([second]))
        await until("second request") { [self] in ear.parkedNow && mouth.said.last?.contains("second") == true }
        XCTAssertTrue(line.answers.isEmpty)
        XCTAssertTrue(line.sent.isEmpty)
        ear.say("Deny")
        await until("second request denied") { [self] in line.answers.count == 1 }
        XCTAssertEqual(line.answers.first?.0, "s2")
        XCTAssertEqual(line.answers.first?.1, false)
    }

    func testChannelDelegationRequiresTheScreen() async {
        line.allowsConcurrentTurns = true
        let request = ActionRequest(id: "a1", kind: "channel.delegate", target: "t1", label: "codex",
                                    title: "Send to codex in #docs?", detail: "Fix the docs.", why: nil,
                                    asked: nil, channel: "docs")
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        call.handle(.channelApprovals([request]))
        call.handle(.ack(task: "t1", text: "Review the delegation on screen."))
        await until("screen reminder") { [self] in ear.parkedNow && mouth.said == ["Review the delegation on screen."] }
        ear.say("Allow")
        await until("approval redirected to the screen") { [self] in ear.parkedNow && mouth.said.count == 2 }
        XCTAssertTrue(line.answers.isEmpty)
        XCTAssertTrue(line.sent.isEmpty)
        call.handle(.channelApprovals([]))
        call.handle(.reply(task: "t1", text: "Updated the docs."))
        await until("worker result") { [self] in ear.parkedNow && mouth.said.last == "Updated the docs." }
        XCTAssertFalse(mouth.said.contains { $0.contains("Say allow") })
    }

    /// TN-495: what he says while a start waits for approval is his turn,
    /// not noise: it reaches the main session, and the question isn't
    /// repeated over it.
    func testSpeechDuringAnApprovalReachesTheMainSession() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.startPending(CallRequest(session: "s1", name: "api", agent: "claude", folder: "api")))
        await until("asked") { [self] in mouth.said.count == 1 && ear.parkedNow }
        ear.say("It should fix the login bug in the API")
        await until("sent") { [self] in line.sent == ["It should fix the login bug in the API"] }
        XCTAssertTrue(line.answers.isEmpty, "not an answer to the start")
        XCTAssertEqual(mouth.said.count, 1, "no re-prompt over his words: \(mouth.said)")
        await until("waiting for the reply") { [self] in call.phase == .waiting }
    }

    /// TN-497: a tap on Allow while the call asks ends the question: the
    /// listen stops, nothing more is said about it, and the call goes on.
    func testATapOnAllowEndsTheQuestion() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.startPending(CallRequest(session: "s1", name: "api", agent: "claude", folder: "api")))
        await until("asked") { [self] in mouth.said.count == 1 && ear.parkedNow && call.phase == .asking }
        line.push(.startResolved(session: "s1"))
        await until("a new listen") { [self] in ear.listens == 3 && ear.parkedNow && call.phase == .listening }
        XCTAssertEqual(mouth.said.count, 1, "nothing more about the start: \(mouth.said)")
        ear.say("Thanks")
        await until("sent") { [self] in line.sent == ["Thanks"] }
        XCTAssertTrue(line.answers.isEmpty)
    }

    /// TN-497: "allow" is the word the main session tells him to say.
    func testAllowApprovesAStart() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.startPending(CallRequest(session: "s1", name: "api", agent: "claude", folder: "api")))
        await until("asked") { [self] in mouth.said.count == 1 && ear.parkedNow }
        ear.say("Allow.")
        await until("approved") { [self] in line.answers.count == 1 }
        XCTAssertEqual(line.answers.first?.1, true)
        XCTAssertEqual(line.sent, [])
    }

    /// TN-496: a reply about a start, held while the call asked, is stale
    /// once the start is answered: it is dropped, other replies are said.
    func testAQueuedReplyAboutAnAnsweredStartIsNotSaid() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.startPending(CallRequest(session: "s1", name: "api", agent: "claude", folder: "api")))
        await until("asked") { [self] in mouth.said.count == 1 && ear.parkedNow && call.phase == .asking }
        line.push(.reply(task: "u1", text: "It worked this time. Tap Allow or say allow."))
        line.push(.reply(task: "u2", text: "Vita finished its tests."))
        try? await Task.sleep(for: .milliseconds(20))
        line.push(.startResolved(session: "s1"))
        await until("the other reply") { [self] in mouth.said.last == "Vita finished its tests." }
        await until("listening") { [self] in ear.parkedNow && call.phase == .listening }
        XCTAssertFalse(mouth.said.contains { $0.contains("Tap Allow") }, "stale: \(mouth.said)")
    }

    /// The same when he answers by voice.
    func testAQueuedReplyAboutAStartApprovedByVoiceIsNotSaid() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.startPending(CallRequest(session: "s1", name: "api", agent: "claude", folder: "api")))
        await until("asked") { [self] in mouth.said.count == 1 && ear.parkedNow && call.phase == .asking }
        line.push(.reply(task: "u1", text: "The start is waiting for your approval."))
        try? await Task.sleep(for: .milliseconds(20))
        ear.say("Allow")
        await until("approved") { [self] in mouth.said.last == "Approved." }
        await until("listening") { [self] in ear.parkedNow && call.phase == .listening }
        XCTAssertEqual(mouth.said.count, 2, "stale: \(mouth.said)")
    }

    func testEndPhraseEndsTheCall() async {
        ear.script = [.said("Hang up.")]
        call.start()
        await until("ended") { [self] in call.phase == .ended }
        XCTAssertEqual(line.sent, [])
        XCTAssertEqual(mouth.said, ["Ending the call."])
    }

    func testNaturalEndPhraseInterruptsAReply() async {
        mouth.holdSpeech = true
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.reply(task: "t1", text: "A reply being read."))
        await until("speaking") { [self] in call.phase == .speaking && mouth.said.count == 1 }
        mouth.holdSpeech = false
        call.bargeIn()
        await until("listening after interruption") { [self] in ear.parkedNow }
        ear.say("Okay, that's fine, we can finish the call.")
        await until("ended") { [self] in call.phase == .ended }
        XCTAssertEqual(line.sent, [])
        XCTAssertEqual(mouth.said, ["A reply being read.", "Ending the call."])
    }

    func testAmbiguousEndPhraseDuringApprovalAsksForAnExplicitHangup() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        line.push(.startPending(CallRequest(session: "s1", name: "api", agent: "claude", folder: "api")))
        await until("approval question") { [self] in call.phase == .asking && ear.parkedNow }
        ear.say("No, it is fine that we can’t finish the call.")
        await until("clarified and listening") { [self] in
            mouth.said.last?.hasPrefix("Did you mean to end the call?") == true && ear.parkedNow
        }
        XCTAssertEqual(call.phase, .listening)
        XCTAssertTrue(line.answers.isEmpty)
        XCTAssertTrue(line.sent.isEmpty)
        ear.say("Tudo bem, podemos encerrar a chamada.")
        await until("ended on explicit request") { [self] in call.phase == .ended }
        XCTAssertEqual(mouth.said.last, "Ending the call.")
        XCTAssertTrue(line.answers.isEmpty)
        XCTAssertTrue(line.sent.isEmpty)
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
        XCTAssertEqual(CallController.decision("Allow"), true)
        XCTAssertEqual(CallController.decision("Allowed."), true)
        XCTAssertEqual(CallController.decision("Permitir"), true)
        XCTAssertEqual(CallController.decision("permito"), true)
        XCTAssertNil(CallController.decision("yes"))
        XCTAssertNil(CallController.decision("allow 2"))
        XCTAssertNil(CallController.decision("approve the thing"))
        for response in ["Please.", "Por favor.", "Yes, please", "yes sure", "go ahead and do it", "Sim, por favor!", "Não, obrigado", "Pode fazer", "approve all"] {
            XCTAssertTrue(CallController.isApprovalResponse(response), response)
        }
        XCTAssertFalse(CallController.isApprovalResponse("Yes, what are the next steps?"))
        XCTAssertFalse(CallController.isApprovalResponse("Allow me to explain"))
        XCTAssertTrue(CallController.isEndPhrase("End call."))
        XCTAssertTrue(CallController.isEndPhrase("Desligar"))
        XCTAssertFalse(CallController.isEndPhrase("end the build call"))
        for request in ["No, that's fine, thank you. Let’s finish the call.", "No, it is fine that we can finish the call.",
                        "Could you hang up, please?", "Não, tudo bem. Vamos encerrar a ligação, por favor."] {
            XCTAssertTrue(CallController.isEndPhrase(request), request)
        }
        for phrase in ["Okay, that's fine, thank you.", "Thank you.", "No end the call.", "Don't hang up.",
                       "We can finish the call, no.", "We can finish the call when the tests pass.",
                       "Não podemos terminar a chamada.", "Vamos encerrar a ligação com o cliente."] {
            XCTAssertFalse(CallController.isEndPhrase(phrase), phrase)
        }
        XCTAssertNotNil(CallController.callEndClarification("Okay, we can't end the call, thank you."))
        XCTAssertNotNil(CallController.callEndClarification("Não podemos encerrar a ligação."))
        XCTAssertNil(CallController.callEndClarification("We can't finish the call until tomorrow."))
    }
}

// Ending with a spoken goodbye: the server answers "ok bye" with a closing
// line and `voice.end`; the call says the line, then ends as the × does.
@MainActor
final class GoodbyeCallTests: XCTestCase {
    var ear: FakeEar!
    var mouth: FakeMouth!
    var line: FakeLine!
    var call: CallController!

    override func setUp() async throws {
        ear = FakeEar()
        mouth = FakeMouth()
        line = FakeLine()
        call = CallController(ear: ear, mouth: mouth, line: line)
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

    func testGoodbyeSaysTheLineThenEnds() async {
        var ended = 0
        call.onEnd = { ended += 1 }
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        ear.say("ok bye")
        await until("sent") { [self] in line.sent == ["ok bye"] }
        // What the server sends back, in its order.
        line.push(.reply(task: "t1", text: "Okay, bye Luiz. Vita is still working."))
        line.push(.taskClosed(task: "t1", status: "done", note: "Okay, bye Luiz. Vita is still working.", spoken: false))
        line.push(.goodbye(task: "t1"))
        await until("ended") { [self] in call.phase == .ended }
        XCTAssertEqual(mouth.said, ["Okay, bye Luiz. Vita is still working."], "the line is heard, and nothing after it")
        XCTAssertEqual(ended, 1)
        XCTAssertFalse(ear.parkedNow, "the microphone does not open again")
        XCTAssertEqual(line.sent, ["ok bye"])
    }

    func testGoodbyeWhileTheMicrophoneWaitsTakesTheTurn() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        // The line and the end arrive before the send's answer is seen.
        line.push(.reply(task: "t9", text: "All quiet. Bye Luiz, talk soon."))
        line.push(.goodbye(task: "t9"))
        await until("ended") { [self] in call.phase == .ended }
        XCTAssertEqual(mouth.said, ["All quiet. Bye Luiz, talk soon."])
        XCTAssertEqual(ear.listens, 1, "no new turn after the goodbye")
    }

    func testOtherRepliesQueuedBeforeTheLineAreSaidFirst() async {
        call.start()
        await until("listening") { [self] in ear.parkedNow }
        ear.hear("ok")
        line.push(.reply(task: "u1", text: "Vita finished."))
        line.push(.reply(task: "t2", text: "Okay, bye Luiz."))
        line.push(.goodbye(task: "t2"))
        try? await Task.sleep(for: .milliseconds(30))
        XCTAssertTrue(ear.parkedNow, "a goodbye doesn't cut Luiz off mid-sentence")
        ear.say("ok bye")
        await until("ended") { [self] in call.phase == .ended }
        XCTAssertEqual(mouth.said, ["Vita finished.", "Okay, bye Luiz."])
    }

    func testTheEndEventMapsToGoodbye() {
        let e = ServerEvent(seq: 1, type: "voice.end", session: "m", task: "t1", status: "goodbye", text: "Luiz said goodbye")
        XCTAssertEqual(ServerLine.mainEvents(e), [.goodbye(task: "t1")])
        let speak = ServerEvent(seq: 2, type: "speak", session: "m", task: "t1", status: nil, text: "Bye Luiz.")
        XCTAssertEqual(ServerLine.mainEvents(speak), [.reply(task: "t1", text: "Bye Luiz.")])
        let other = ServerEvent(seq: 3, type: "voice.approved", session: "m", task: "t2", status: "allow", text: "x")
        XCTAssertEqual(ServerLine.mainEvents(other), [])
    }

    func testAConversationTurnAsksForTheGoodbyeRule() throws {
        let body = try JSONEncoder().encode(MessageBody(text: "bye", voice: true, conversation: true))
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: body) as? [String: Any])
        XCTAssertEqual(json["conversation"] as? Bool, true)
        let typed = try JSONEncoder().encode(MessageBody(text: "bye", voice: nil))
        let plain = try XCTUnwrap(JSONSerialization.jsonObject(with: typed) as? [String: Any])
        XCTAssertNil(plain["conversation"], "typed and dictated messages never ask for it")
    }
}
