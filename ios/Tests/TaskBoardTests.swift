import XCTest
@testable import Switchboard

/// Real channel tasks and schedules sorted into the Tasks tab's sections;
/// the recording's samples only when asked for (SB_SAMPLE_TASKS=1).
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

    func testRealRowsAndNoSamples() {
        let board = TaskBoard.build(tasks: [task("t1", "waiting"), task("t2", "done", ended: "2026-12-12T11:59:30Z")],
                                    schedules: [], channelNames: ["c1": "infra"], now: now)
        XCTAssertEqual(board[.important]?.map(\.id), ["t1"])
        XCTAssertEqual(board[.important]?.first?.status, "Needs input")
        XCTAssertEqual(board[.important]?.first?.time, "8h")
        XCTAssertEqual(board[.resolved]?.map(\.id), ["t2"])
        XCTAssertEqual(board[.resolved]?.first?.time, "now")
        // Nothing real in them: empty (the tab hides them), no samples.
        XCTAssertNil(board[.suggested])
        XCTAssertNil(board[.canWait])
        XCTAssertNil(board[.scheduled])
        XCTAssertFalse(board.values.joined().contains(where: \.isSample))
    }

    func testNothingRealIsAnEmptyBoard() {
        let board = TaskBoard.build(tasks: [], schedules: [], channelNames: [:], now: now)
        XCTAssertTrue(board.values.joined().isEmpty)
    }

    func testSortsNewestOrOldestFirst() {
        let s = TabSchedule(id: "x1", channel: "c1", text: "health check", every: "6h0m0s")
        let board = TaskBoard.build(tasks: [task("old", "done", ended: "2026-12-12T08:00:00Z"),
                                            task("new", "done", ended: "2026-12-12T11:00:00Z"),
                                            task("mid", "failed", ended: "2026-12-12T10:00:00Z")],
                                    schedules: [s], channelNames: [:], now: now)
        let resolved = board[.resolved]!
        XCTAssertEqual(TaskBoard.sorted(resolved, newestFirst: true).map(\.id), ["new", "mid", "old"])
        XCTAssertEqual(TaskBoard.sorted(resolved, newestFirst: false).map(\.id), ["old", "mid", "new"])
        // A schedule has no time: it stays where it is.
        XCTAssertEqual(TaskBoard.sorted(board[.scheduled]!, newestFirst: false).map(\.id), ["sched-x1"])
    }

    func testSearchMatchesTitleAndSubtitle() {
        let item = TaskBoard.item(for: task("t1", "waiting", text: "Renew the cert\nsoon"),
                                  channelNames: ["c1": "infra"], now: now)
        XCTAssertTrue(TaskBoard.matches(item, "renew"))
        XCTAssertTrue(TaskBoard.matches(item, "SAID so"), "the detail")
        XCTAssertTrue(TaskBoard.matches(item, "needs input"), "the status")
        XCTAssertTrue(TaskBoard.matches(item, "  "), "an empty search matches all")
        XCTAssertFalse(TaskBoard.matches(item, "backups"))
    }

    func testCopyLinkPrefersALinkInTheReply() {
        var t = task("t1", "done")
        t.reply = "Opened https://git.example.org/pr/4 for review."
        let withLink = TaskBoard.item(for: t, channelNames: [:], now: now)
        XCTAssertEqual(TaskLink.of(withLink, base: "https://mac:8443/"), "https://git.example.org/pr/4")
        let plain = TaskBoard.item(for: task("t2", "done"), channelNames: [:], now: now)
        XCTAssertEqual(TaskLink.of(plain, base: "https://mac:8443/"), "https://mac:8443/tasks/t2")
        XCTAssertNil(TaskLink.of(TaskSamples.rows[0], base: "https://mac:8443"))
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

    /// The Scheduled row's menu needs the schedule's id and paused state
    /// (tasks.md §9.1).
    func testScheduleRowsCarryTheirScheduleAndPause() {
        let paused = TabSchedule(id: "x2", channel: "c1", text: "backup", every: "6h0m0s", paused: true)
        let board = TaskBoard.build(tasks: [], schedules: [paused], channelNames: ["c1": "infra"], now: now)
        let row = try? XCTUnwrap(board[.scheduled]?.first)
        XCTAssertEqual(row?.scheduleID, "x2")
        XCTAssertEqual(row?.paused, true)
        XCTAssertEqual(row?.detail, "Every 6 hours · paused")
        let resumed = TaskBoard.pausing(row!, false)
        XCTAssertFalse(resumed.paused)
        XCTAssertEqual(resumed.detail, "Every 6 hours")
        XCTAssertEqual(TaskBoard.pausing(resumed, true).detail, "Every 6 hours · paused")
    }

    func testDoingHeaderNamesTheAgent() {
        var item = TaskBoard.item(for: task("t1", "running"), channelNames: [:], now: now)
        XCTAssertEqual(TaskStory.of(item).doingHeader, "What Switchboard is doing")
        item.agent = "opencode"
        XCTAssertEqual(TaskStory.of(item).doingHeader, "What opencode is doing")
    }

    func testSampleOnlyIgnoresRealData() {
        let board = TaskBoard.build(tasks: [task("t1", "waiting")], schedules: [], channelNames: [:], sampleOnly: true)
        XCTAssertEqual(board[.important]?.count, 2)
        XCTAssertEqual(board[.suggested]?.count, 4)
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
