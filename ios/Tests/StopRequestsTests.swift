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
