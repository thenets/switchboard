import XCTest
@testable import Switchboard

/// The main session's requests to close its workers: one card each.
final class StopRequestsTests: XCTestCase {
    private func session(_ id: String, asked: String?, why: String? = nil, status: String = "idle",
                         channel: String? = nil, agent: String = "opencode") -> AgentSession {
        AgentSession(id: id, name: id, agent: agent, dir: "/Users/luiz/projects/\(id)", status: status,
                     prompt: nil, prompt_text: nil, channel: channel, stop_asked: asked, stop_why: why)
    }

    func testFiveRequestsAreFiveCardsInTheOrderAsked() {
        // Go writes nanoseconds and the server's offset.
        let all = [
            session("e", asked: "2026-12-12T07:26:33.000000005-03:00"),
            session("a", asked: "2026-12-12T07:26:30.123456789-03:00"),
            session("c", asked: "2026-12-12T07:26:32.5-03:00"),
            session("b", asked: "2026-12-12T10:26:31Z"),
            session("d", asked: "2026-12-12T07:26:32.9-03:00"),
            session("idle", asked: nil),
        ]
        XCTAssertEqual(StopRequests.pending(all).map(\.id), ["a", "b", "c", "d", "e"])
    }

    func testOnlyLiveWorkersOfTheMainSession() {
        let all = [
            session("gone", asked: "2026-12-12T10:00:00Z", status: "exited"),
            session("chan", asked: "2026-12-12T10:00:00Z", channel: "c1"),
            session("main", asked: "2026-12-12T10:00:00Z", agent: "main"),
            session("busy", asked: "2026-12-12T10:00:00Z", status: "busy"),
            session("waiting", asked: "2026-12-12T10:00:01Z", status: "waiting"),
        ]
        XCTAssertEqual(StopRequests.pending(all).map(\.id), ["busy", "waiting"])
    }

    func testCardText() {
        let s = session("vita", asked: "2026-12-12T10:00:00Z", why: " its branch is merged ")
        XCTAssertEqual(StopRequests.title(s), "Close vita?")
        XCTAssertEqual(StopRequests.card(s), "its branch is merged\n\nFolder: `vita`")
        XCTAssertEqual(StopRequests.card(session("api", asked: "2026-12-12T10:00:00Z")),
                       "The main session asks to close it.\n\nFolder: `api`")
        XCTAssertEqual(StopRequests.allow, "Allow")
        XCTAssertEqual(StopRequests.notNow, "Not now")
    }

    func testDecodesTheServerFields() throws {
        let json = #"{"id":"s1","name":"vita","agent":"opencode","dir":"/x/vita","status":"idle","stop_asked":"2026-12-12T07:26:33.123456789-03:00","stop_why":"done"}"#
        let s = try JSONDecoder().decode(AgentSession.self, from: Data(json.utf8))
        XCTAssertEqual(s.stop_why, "done")
        XCTAssertNotNil(ServerTime.parse(s.stop_asked))
        XCTAssertEqual(StopRequests.pending([s]).count, 1)
    }
}

/// main's other requests (close, delete, stop a channel, cancel a task,
/// remove a schedule): one card each, like a stop request.
final class ActionRequestsTests: XCTestCase {
    func testToolApprovalIsSharedWithOnlyItsOriginatingChannel() throws {
        let data = Data("""
        [
          {"id":"one","kind":"mcp.call","target":"shared","label":"Tools","title":"Run?","channel":"c1"},
          {"id":"two","kind":"mcp.call","target":"shared","label":"Tools","title":"Run?","channel":"c2"},
          {"id":"main","kind":"mcp.call","target":"shared","label":"Tools","title":"Run?"}
        ]
        """.utf8)
        let calls = try JSONDecoder().decode([ActionRequest].self, from: data)
        XCTAssertEqual(ActionRequests.pending(calls).map(\.id), ["one", "two", "main"])
        XCTAssertEqual(ActionRequests.pending(calls, channel: "c1").map(\.id), ["one"])
        XCTAssertTrue(ActionRequests.pending(Array(calls.dropFirst()), channel: "c1").isEmpty)
    }

    private func request(_ id: String, kind: String = "channel.archive", asked: String?, title: String = "Close #docs?",
                         why: String? = nil, detail: String? = nil) -> ActionRequest {
        ActionRequest(id: id, kind: kind, target: "c1", label: "#docs", title: title, detail: detail, why: why, asked: asked)
    }

    func testEachRequestIsItsOwnCardInTheOrderAsked() {
        let all = [
            request("c", asked: "2026-12-12T07:26:32.5-03:00"),
            request("a", kind: "channel.delete", asked: "2026-12-12T07:26:30.123456789-03:00"),
            request("b", kind: "task.cancel", asked: "2026-12-12T10:26:31Z"),
            request("d", kind: "schedule.delete", asked: "2026-12-12T07:26:32.9-03:00"),
        ]
        XCTAssertEqual(ActionRequests.pending(all).map(\.id), ["a", "b", "c", "d"])
    }

    func testEnrollmentShowsVerbatimServerDecision() {
        let detail = "dev@192.0.2.2\ncert-authority,restrict,principals=\"sb-example\""
        let r = request("r", kind: "machine.enroll", asked: nil, why: "untrusted formatting", detail: detail)
        XCTAssertTrue(r.isEnrollment)
        XCTAssertEqual(ActionRequests.pending([r]), [r])
        XCTAssertEqual(ActionRequests.card(r), detail)
    }

    func testStopRequestsAreLeftToTheirOwnCards() {
        let all = [request("stop-s1", kind: "session.stop", asked: "2026-12-12T10:00:00Z"),
                   request("r1", kind: "channel.stop", asked: "2026-12-12T10:00:01Z")]
        XCTAssertEqual(ActionRequests.pending(all).map(\.id), ["r1"])
    }

    func testCardText() {
        let r = request("r1", asked: nil, why: " its work is merged ", detail: "Archives it. Its folder stays.")
        XCTAssertEqual(ActionRequests.title(r), "Close #docs?")
        XCTAssertEqual(ActionRequests.card(r), "its work is merged\n\nArchives it. Its folder stays.")
        XCTAssertEqual(ActionRequests.card(request("r2", asked: nil)), "The main session asks for this.")
        XCTAssertEqual(ActionRequests.title(request("r3", asked: nil, title: "")), "#docs?")
    }

    func testProjectRiskUpdatesTheApprovalCard() throws {
        let unrated = """
        {"id":"r1","kind":"worker.permission","target":"docs.md","label":"#docs","title":"Remove docs.md?",
         "why":"Removing a project file always requires owner approval.",
         "detail":"One file will be removed.",
         "advisory":{"level":"unrated","reason":"The automated risk check has no result."}}
        """
        let rated = unrated.replacingOccurrences(of: "unrated", with: "low")
            .replacingOccurrences(of: "The automated risk check has no result.", with: "Project instructions could be lost.")
        let decoder = JSONDecoder()
        let before = try decoder.decode(ActionRequest.self, from: Data(unrated.utf8))
        let after = try decoder.decode(ActionRequest.self, from: Data(rated.utf8))
        XCTAssertEqual(before.id, after.id)
        XCTAssertEqual(ActionRequests.card(before), """
        Removing a project file always requires owner approval.

        One file will be removed.

        Advisory risk: Unrated. The automated risk check has no result.
        """)
        XCTAssertEqual(ActionRequests.card(after), """
        Removing a project file always requires owner approval.

        One file will be removed.

        Advisory risk: Low. Project instructions could be lost.
        """)
    }

    func testDecodesTheServerFields() throws {
        let json = ##"[{"id":"r1a2b3c","kind":"channel.delete","target":"c9","label":"#old","title":"Delete #old?","detail":"Archives it, then removes it.","why":"done","asked":"2026-12-12T07:26:33.123456789-03:00"},{"id":"r2","kind":"schedule.delete","target":"sc1","label":"the schedule on #ops","title":"Remove a schedule on #ops?","asked":"2026-12-12T07:26:34-03:00"}]"##
        let list = try JSONDecoder().decode([ActionRequest].self, from: Data(json.utf8))
        XCTAssertEqual(list.map(\.title), ["Delete #old?", "Remove a schedule on #ops?"])
        XCTAssertNil(list[1].why)
        XCTAssertEqual(ActionRequests.card(list[0]), "done\n\nArchives it, then removes it.")
        XCTAssertEqual(ActionRequests.pending(list).map(\.id), ["r1a2b3c", "r2"])
    }
}
