import XCTest
@testable import Switchboard

final class ChannelSessionTests: XCTestCase {
    func testReplacementSendsHarnessAndExpectedSession() throws {
        let channel = try channel(session: "previous")
        let request = ChannelSessionRequest(channel: channel, agent: "codex")

        XCTAssertEqual(try payload(request), ["agent": "codex", "session": "previous"])
    }

    func testNewSessionSendsExplicitEmptyExpectation() throws {
        let channel = try channel()
        let request = ChannelSessionRequest(channel: channel, agent: "claude")

        XCTAssertNil(channel.liveSessionID)
        XCTAssertEqual(try payload(request), ["agent": "claude", "session": ""])
    }

    func testBusyAndWaitingSessionsRequireStop() throws {
        for status in ["busy", "waiting"] {
            let channel = try channel(status: status, session: "active")
            XCTAssertTrue(channel.sessionNeedsStop)
            XCTAssertFalse(channel.canStartNewSession)
        }
        let channel = try channel(session: "active", running: true)
        XCTAssertTrue(channel.sessionNeedsStop)
        XCTAssertFalse(channel.canStartNewSession)
    }

    func testUnassignedQueueStillAllowsStartingSession() throws {
        let channel = try channel(status: "busy", queued: 1)

        XCTAssertFalse(channel.sessionNeedsStop)
        XCTAssertTrue(channel.canStartNewSession)
    }

    func testIdleSessionsCanBeReplacedAndInactiveChannelsCannotStart() throws {
        XCTAssertTrue(try channel(session: "idle").canStartNewSession)
        XCTAssertFalse(try channel(archived: true).canStartNewSession)
        XCTAssertFalse(try channel(pending: true).canStartNewSession)
    }

    private func payload(_ request: ChannelSessionRequest) throws -> [String: String] {
        try JSONDecoder().decode([String: String].self, from: JSONEncoder().encode(request))
    }

    private func channel(status: String = "idle", session: String? = nil, queued: Int = 0,
                         running: Bool = false, archived: Bool = false, pending: Bool = false) throws -> Channel {
        var body: [String: Any] = [
            "id": "c", "name": "repo", "repo": "/repo", "dir": "/repo", "agent": "opencode",
            "status": status, "queued": queued, "archived": archived, "pending": pending,
        ]
        body["session"] = session
        if running {
            body["running"] = ["id": "task", "session": session ?? "", "text": "work", "status": "running"]
        }
        return try JSONDecoder().decode(Channel.self, from: JSONSerialization.data(withJSONObject: body))
    }
}
