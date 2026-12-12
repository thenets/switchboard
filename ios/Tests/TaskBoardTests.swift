import XCTest
@testable import Switchboard

/// Real channel tasks and schedules sorted into the Tasks tab's sections,
/// with the recording's samples where a section has nothing real.
final class TaskBoardTests: XCTestCase {
    private let now = ServerTime.parse("2026-12-12T12:00:00Z")!

    private func task(_ id: String, _ status: String, text: String = "do it", ended: String? = nil) -> TabTask {
        TabTask(id: id, session: "s1", text: text, status: status, reply: "said so", channel: "c1",
                created: "2026-12-12T04:00:00Z", ended: ended)
    }

    func testStatusesGoToTheirSections() {
        XCTAssertEqual(TaskBoard.section(forStatus: "waiting"), .important)
        XCTAssertEqual(TaskBoard.section(forStatus: "running"), .canWait)
        XCTAssertEqual(TaskBoard.section(forStatus: "queued"), .suggested)
        XCTAssertEqual(TaskBoard.section(forStatus: "done"), .resolved)
        XCTAssertEqual(TaskBoard.section(forStatus: "failed"), .resolved)
        XCTAssertEqual(TaskBoard.section(forStatus: "lost"), .resolved)
    }

    func testRealRowsReplaceSamplesOnlyInTheirSection() {
        let board = TaskBoard.build(tasks: [task("t1", "waiting"), task("t2", "done", ended: "2026-12-12T11:59:30Z")],
                                    schedules: [], channelNames: ["c1": "infra"], now: now)
        XCTAssertEqual(board[.important]?.map(\.id), ["t1"])
        XCTAssertEqual(board[.important]?.first?.status, "Needs input")
        XCTAssertEqual(board[.important]?.first?.time, "8h")
        XCTAssertEqual(board[.resolved]?.map(\.id), ["t2"])
        XCTAssertEqual(board[.resolved]?.first?.time, "now")
        // Nothing real: the recording's samples.
        XCTAssertEqual(board[.suggested]?.count, 4)
        XCTAssertTrue(board[.suggested]!.allSatisfy(\.isSample))
        XCTAssertEqual(board[.canWait]?.count, 1)
    }

    func testQueuedIsASuggestionAndRunningCanWait() {
        let board = TaskBoard.build(tasks: [task("q", "queued", text: "Renew the cert\nit expires soon"), task("r", "running")],
                                    schedules: [], channelNames: [:], now: now)
        XCTAssertEqual(board[.suggested]?.first?.title, "Renew the cert")
        XCTAssertEqual(board[.suggested]?.first?.detail, "it expires soon")
        XCTAssertEqual(board[.suggested]?.first?.mark, .suggestion)
        XCTAssertEqual(board[.canWait]?.first?.mark, .working)
    }

    func testSchedulesAreScheduled() {
        let s = TabSchedule(id: "x1", channel: "c1", text: "health check", every: "6h0m0s",
                            next_run: "2026-12-12T18:38:00Z")
        let board = TaskBoard.build(tasks: [], schedules: [s], channelNames: ["c1": "infra"], now: now)
        let row = board[.scheduled]?.first
        XCTAssertEqual(row?.title, "infra: health check")
        XCTAssertEqual(row?.channelTag, "#infra")
        XCTAssertTrue(row?.detail.hasPrefix("Every 6 hours · next run ") ?? false)
        XCTAssertFalse(row?.isSample ?? true)
    }

    func testSampleOnlyIgnoresRealData() {
        let board = TaskBoard.build(tasks: [task("t1", "waiting")], schedules: [], channelNames: [:], sampleOnly: true)
        XCTAssertEqual(board[.important]?.count, 2)
        XCTAssertTrue(board.values.joined().allSatisfy(\.isSample))
        XCTAssertFalse(board.values.joined().contains { $0.title.contains("Claude") || $0.detail.contains("Claude") })
    }

    func testDurationsAndAges() {
        XCTAssertEqual(TaskBoard.humanDuration("6h0m0s"), "6 hours")
        XCTAssertEqual(TaskBoard.humanDuration("30m0s"), "30 minutes")
        XCTAssertEqual(TaskBoard.shortAge(now.addingTimeInterval(-3 * 86400), now: now), "3d")
        XCTAssertEqual(TaskBoard.shortAge(now.addingTimeInterval(-600), now: now), "10m")
    }

    func testDecodesTheServersTask() throws {
        let t = try JSONDecoder().decode(TabTask.self, from: Data("""
        {"id":"t1","session":"","text":"x","status":"queued","created":"2026-12-12T00:52:00-03:00","channel":"c1","origin":"luiz"}
        """.utf8))
        XCTAssertEqual(t.channel, "c1")
        XCTAssertNil(t.reply)
    }
}
