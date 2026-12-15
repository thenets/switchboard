import XCTest
@testable import Switchboard

/// Channels as the server sends them (internal/server: ChannelView, Task,
/// Schedule), decoded the way the app reads them.
final class ChannelsTests: XCTestCase {
    private func decode<T: Decodable>(_ type: T.Type, _ json: String) throws -> T {
        try JSONDecoder().decode(T.self, from: Data(json.utf8))
    }

    func testChannelMachineTitle() throws {
        var channel = try decode(Channel.self, """
        {"id":"c1","name":"build","repo":"/repo","dir":"/repo","machine":"lab","agent":"codex","status":"idle","queued":0}
        """)
        XCTAssertEqual(channel.machineTitle, "lab")
        channel.machine = ""
        XCTAssertEqual(channel.machineTitle, "This server")
    }

    func testChannelForTheOwner() throws {
        let c = try decode(Channel.self, """
        {"id":"c1269b6","name":"docs","topic":"the docs","repo":"/Users/luiz/projects/switchboard",
         "dir":"/Users/luiz/projects/.switchboard-channels/switchboard-docs","branch":"sb/docs","agent":"opencode",
         "created":"2026-12-12T00:51:53.123456-03:00","status":"busy","summary":"write the README","queued":2,
         "running":{"id":"t1","session":"s2c0b98","text":"write the README","status":"running",
                    "created":"2026-12-12T00:52:00-03:00","started":"2026-12-12T00:52:01.5-03:00",
                    "channel":"c1269b6","origin":"main","route":"docs work"},
         "session":"s2c0b98"}
        """)
        XCTAssertEqual(c.name, "docs")
        XCTAssertEqual(c.folder, "switchboard")
        XCTAssertEqual(c.branch, "sb/docs")
        XCTAssertFalse(c.isArchived)
        XCTAssertFalse(c.isPending)
        XCTAssertEqual(c.queued, 2)
        XCTAssertEqual(c.running?.origin, "main")
        XCTAssertEqual(c.running?.route, "docs work")
        XCTAssertNotNil(ServerTime.parse(c.running?.started))
    }

    func testChannelForTheMainRoleHasNoConversation() throws {
        // The server leaves out running and session for the main role, and
        // empty optional fields.
        let c = try decode(Channel.self, """
        {"id":"c2","name":"notes","repo":"/tmp/notes","dir":"/tmp/notes","agent":"opencode","pending":true,
         "created":"2026-12-12T00:51:53Z","status":"pending","queued":0}
        """)
        XCTAssertTrue(c.isPending)
        XCTAssertNil(c.branch)
        XCTAssertNil(c.running)
        XCTAssertNil(c.summary)
        XCTAssertEqual(dotColor(c.status), .orange)
    }

    func testChannelTaskAndPlainTask() throws {
        let tasks = try decode([AgentTask].self, """
        [{"id":"t2","session":"","text":"Retry 1 of a scheduled task.","status":"queued","created":"2026-12-12T00:51:53Z",
          "channel":"c1","origin":"schedule","schedule":"sc1","attempt":1,"retry_at":"2026-12-12T00:56:53.000000001-03:00",
          "limit_min":30},
         {"id":"t3","session":"s1","text":"hi","status":"done","reply":"hello","created":"2026-12-12T00:51:53Z"}]
        """)
        XCTAssertEqual(tasks[0].channel, "c1")
        XCTAssertEqual(tasks[0].attempt, 1)
        XCTAssertNotNil(ServerTime.parse(tasks[0].retry_at))
        XCTAssertNil(tasks[1].channel)
        XCTAssertNil(tasks[1].origin)
    }

    func testSessionOfAChannel() throws {
        let s = try decode([AgentSession].self, """
        [{"id":"s1","name":"#docs","agent":"opencode","dir":"/x","terminal":"sb-s1","log":"/l","status":"starting",
          "primed":false,"channel":"c1","launching":true,"created":"2026-12-12T00:51:53Z","updated":"2026-12-12T00:51:53Z"},
         {"id":"s2","name":"scratch","title":"Fixing the login bug","agent":"opencode","dir":"/x","terminal":"sb-s2","log":"/l","status":"idle","primed":true,
          "created":"2026-12-12T00:51:53Z","updated":"2026-12-12T00:51:53Z"}]
        """)
        XCTAssertEqual(s[0].channel, "c1")
        XCTAssertEqual(s[0].launching, true)
        XCTAssertEqual(s[0].label, "#docs", "no written title yet: its name")
        XCTAssertNil(s[1].channel)
        XCTAssertEqual(s[1].label, "Fixing the login bug", "the written title wins")
    }

    func testSchedules() throws {
        let list = try decode([Schedule].self, """
        [{"id":"sc1","channel":"c1","text":"check the backups","every":"30m0s","next_run":"2026-12-12T00:56:53-03:00",
          "failures":0,"max_retries":2,"limit_min":30,"created":"2026-12-12T00:51:53Z"},
         {"id":"sc2","channel":"c2","text":"deploy","on":"done:c1","failures":3,"paused":true,
          "paused_why":"failed 3 times in a row; last: agent exited","max_retries":2,"limit_min":10,"created":"2026-12-12T00:51:53Z"},
         {"id":"sc3","channel":"c3","text":"x","every":"1h0m0s","failures":0,"paused":true,"paused_why":"channel archived",
          "max_retries":2,"limit_min":30,"created":"2026-12-12T00:51:53Z"}]
        """)
        XCTAssertEqual(list[0].when, "every 30m0s")
        XCTAssertFalse(list[0].needsLuiz)
        XCTAssertEqual(list[1].when, "when c1 is done")
        XCTAssertTrue(list[1].needsLuiz)
        XCTAssertFalse(list[2].needsLuiz, "an archived channel's schedule is no news")
    }

    func testServerTimes() {
        XCTAssertNotNil(ServerTime.parse("2026-12-12T00:51:53Z"))
        XCTAssertNotNil(ServerTime.parse("2026-12-12T00:51:53.123456789-03:00"))
        XCTAssertNil(ServerTime.parse("yesterday"))
        XCTAssertNil(ServerTime.parse(nil))
    }
}
