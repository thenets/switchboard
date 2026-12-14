import XCTest
@testable import Switchboard

final class WorkerIncidentTests: XCTestCase {
    func testReminderSelectsOnlyTheExistingMatchingRequest() throws {
        let data = Data(#"""
        {"id":"worker","agent":"codex","dir":"/work","status":"waiting",
         "permissions":[{"request":"first","name":"bash","text":"Run tests"},
                        {"request":"second","name":"edit","text":"Apply change"}],
         "incidents":[{"id":"reminder","kind":"permission","summary":"Still waiting",
                       "session":"worker","task":"task","request":"second"}]}
        """#.utf8)
        var session = try JSONDecoder().decode(AgentSession.self, from: data)
        XCTAssertNil(session.reminder(for: "first"))
        XCTAssertEqual(session.reminder(for: "second")?.route, Route(id: "worker", request: "second"))
        XCTAssertEqual(SessionBoard.build([session], now: .now).needsYou.map(\.id), ["worker"])
        session.permissions?.removeLast()
        XCTAssertNil(session.reminder(for: "second"))
    }

    func testOnlyManualIncidentAddsANeedsYouEntry() throws {
        let states = Data(#"""
        [{"id":"manual","agent":"claude","dir":"/work","status":"busy",
          "incidents":[{"id":"input","kind":"terminal_input","summary":"Manual input required",
                        "session":"manual","task":"task","manual_input":true}]},
         {"id":"loop","agent":"claude","dir":"/work","status":"busy",
          "incidents":[{"id":"repeat","kind":"repeated_failure","summary":"Repeated failure",
                        "session":"loop","task":"loop-task"}]},
         {"id":"crashed","agent":"claude","dir":"/work","status":"lost",
          "incidents":[{"id":"exit","kind":"unexpected_exit","summary":"Worker recovered",
                        "session":"crashed","task":"crash-task","replacement":"replacement"}]}]
        """#.utf8)
        let sessions = try JSONDecoder().decode([AgentSession].self, from: states)
        let board = SessionBoard.build(sessions, now: .now)
        XCTAssertEqual(board.needsYou.map(\.id), ["manual"])
        XCTAssertEqual(board.running.map(\.id), ["loop"])
        XCTAssertEqual(board.needsYou.first?.inputIncident?.route, Route(id: "manual", terminal: true))
        XCTAssertEqual(board.finished.first?.sessions.first?.incidents?.first?.route, Route(id: "replacement"))
    }

    func testChannelIncidentFollowsItsDeliveryAndClearsFromSnapshot() throws {
        let data = Data(#"""
        {"id":"task-a","session":"worker","text":"run tests","status":"running","channel":"a",
         "incidents":[{"id":"loop-id","kind":"repeated_failure","summary":"Repeated failure",
                       "session":"worker","task":"task-a"}]}
        """#.utf8)
        var message = try JSONDecoder().decode(ChatTask.self, from: data)
        let other = ChatTask(id: "task-b", session: "another-worker", text: message.text, status: "running", channel: "b")
        let lines = ChatBuilder.channel(tasks: [message], sessions: [:], channel: "a")
        XCTAssertEqual(lines.last?.id, "loop-id")
        XCTAssertFalse(ChatBuilder.channel(tasks: [other], sessions: [:], channel: "b").contains { $0.id == "loop-id" })
        message.incidents = []
        XCTAssertFalse(ChatBuilder.channel(tasks: [message], sessions: [:], channel: "a").contains { $0.id == "loop-id" })
    }
    @MainActor
    func testPlanCallReceivesSynchronousScopedReplyOnce() async throws {
        let gate = PlanSendGate()
        let api = API(conn: Connection(base: "http://127.0.0.1:9", pin: ""), token: "")
        let line = ServerLine(api: api,
                              target: .task(plan: "alpha", channel: "channel")) { plan, text in
            XCTAssertEqual(plan, "alpha")
            XCTAssertEqual(text, "What's the status?")
            return await gate.send()
        }
        let posting = Task { try await line.send("What's the status?", interrupted: false) }
        await gate.waitUntilSent()
        var other = ServerEvent(seq: 1, type: "speak", session: nil, task: "status", status: nil,
                                text: "Private reply", channel: "channel", plan: "beta")
        let ignored = await line.planEvents(other)
        XCTAssertTrue(ignored.isEmpty)
        other.plan = "alpha"
        let reply = other
        let reading = Task { await line.planEvents(reply) }
        await Task.yield()
        gate.complete()
        let id = try await posting.value
        let spoken = await reading.value
        let replay = await line.planEvents(reply)
        XCTAssertEqual(id, "status")
        XCTAssertEqual(spoken, [LineEvent.reply(task: "status", text: "Private reply")])
        XCTAssertTrue(replay.isEmpty)
    }

}


@MainActor
private final class PlanSendGate {
    private var request: CheckedContinuation<String, Never>?
    private var started: CheckedContinuation<Void, Never>?

    func send() async -> String {
        await withCheckedContinuation { continuation in
            request = continuation
            started?.resume()
            started = nil
        }
    }

    func waitUntilSent() async {
        if request != nil { return }
        await withCheckedContinuation { started = $0 }
    }

    func complete() {
        request?.resume(returning: "status")
        request = nil
    }
}
