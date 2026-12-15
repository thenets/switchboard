import XCTest
@testable import Switchboard

final class ActivityTests: XCTestCase {
    func testClaudeRejectsStalePidAndDistinguishesPermissionPrompts() {
        var row = LiveSession(id: "live", harness: .claude, directory: nil, pid: 44,
                              started: Date(timeIntervalSince1970: 100))
        let data = Data(#"{"pid":44,"startedAt":100000,"status":"waiting","waitingFor":"permission prompt"}"#.utf8)
        XCTAssertEqual(Activity.claude(row, data: data).status, .approval)
        row.started = Date(timeIntervalSince1970: 300)
        XCTAssertEqual(Activity.claude(row, data: data), row)
    }

    func testCodexUsesLatestTurnAndIgnoresPartialWrite() throws {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: url) }
        let events = """
        {"type":"session_meta","payload":{"id":"96fa2a70-2fbb-4fbf-b14d-0a309e163efc","cwd":"/app"}}
        {"type":"event_msg","payload":{"type":"task_started"}}
        {"type":"event_msg","payload":{"type":"task_complete"}}
        {"type":
        """
        try Data(events.utf8).write(to: url)
        let server = LiveSession(id: "server", harness: .codex, directory: "/", pid: 4, isServer: true)
        let row = try XCTUnwrap(Activity.codex(server, file: url))
        XCTAssertEqual(row.status, .idle)
        XCTAssertEqual(row.directory, "/app")
        XCTAssertNotEqual(row.id, server.id)
    }

    func testManagedRelayMergesOnlyItsOwnChild() {
        let managed = LiveSession(id: "managed", harness: .claude, directory: "/a", pid: 15, channel: "docs")
        let child = LiveSession(id: "child", harness: .claude, directory: "/a", pid: 16, ancestors: [15])
        let other = LiveSession(id: "other", harness: .claude, directory: "/a", pid: 17)
        let merged = LiveSession.merge([child, other], [managed])
        XCTAssertEqual(merged.map(\.pid), [16, 17])
        XCTAssertEqual(merged.first?.channel, "docs")
    }
}
