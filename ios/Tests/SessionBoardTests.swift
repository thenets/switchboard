import XCTest
@testable import Switchboard

/// The Sessions tab (TN-499): which group each session sits in, what the
/// Needs you rows say, the Finished days, and each row's channel badge.
final class SessionBoardTests: XCTestCase {
    private let now = ServerTime.parse("2026-12-12T15:00:00Z")!
    private var utc: Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = TimeZone(identifier: "UTC")!
        c.locale = Locale(identifier: "en_US_POSIX")
        return c
    }

    private func session(_ id: String, _ status: String, prompt: String? = nil, text: String? = nil,
                         activeAt: String? = nil, channel: String? = nil, pendingStart: Bool? = nil,
                         stopAsked: String? = nil, agent: String = "claude", launching: Bool? = nil) -> AgentSession {
        var s = AgentSession(id: id, name: nil, agent: agent, dir: "/Users/luiz/projects/mymac", status: status,
                             prompt: prompt, prompt_text: text, channel: channel, launching: launching,
                             active_at: activeAt, stop_asked: stopAsked)
        s.pending_start = pendingStart
        return s
    }

    func testLostMainRouting() {
        let lost = session("old", "lost", agent: "main")
        let live = session("new", "idle", agent: "main")
        let worker = session("worker", "lost")
        XCTAssertEqual(MainRetry.route("old", in: [lost, live]), .send("new"))
        XCTAssertEqual(MainRetry.route("old", in: [lost]), .start)
        XCTAssertNil(MainRetry.route("worker", in: [worker, live]))
        XCTAssertNil(MainRetry.route("old", in: [session("end", "exited", agent: "main"), lost]))
    }

    func testParallelPermissions() throws {
        let data = Data(#"{"id":"w","agent":"codex","dir":"/work","status":"waiting","permissions":[{"request":"7","name":"bash","text":"Run pwd"},{"request":"8","name":"bash","text":"Run ls"}]}"#.utf8)
        var worker = try JSONDecoder().decode(AgentSession.self, from: data)
        XCTAssertEqual(worker.pendingPermissions.map(\.id), ["7", "8"])
        XCTAssertEqual(worker.pendingPermissions.map(\.text), ["Run pwd", "Run ls"])
        let board = SessionBoard.build([worker], now: now, calendar: utc)
        XCTAssertEqual(board.needsYou.first?.ask, "Waiting for you (2)")
        XCTAssertEqual(board.needsYou.first?.pendingPermissions.map(\.id), ["7", "8"])
        worker.permissions?.removeFirst()
        XCTAssertEqual(worker.pendingPermissions.map(\.id), ["8"])
    }

    // MARK: the ask

    func testAsksNamedByTheirPrompt() {
        XCTAssertEqual(session("a", "waiting", prompt: "start", pendingStart: true).ask, "Approve starting this session")
        XCTAssertEqual(session("a", "waiting", prompt: "trust").ask, "Trust this folder")
        // Structured approvals: the prompt is the approval's kind.
        XCTAssertEqual(session("a", "waiting", prompt: "edit").ask, "Approve a file change")
        XCTAssertEqual(session("a", "waiting", prompt: "write").ask, "Approve a file change")
        XCTAssertEqual(session("a", "waiting", prompt: "bash").ask, "Approve a command")
        XCTAssertEqual(session("a", "waiting", prompt: "webfetch").ask, "Approve a web request")
        XCTAssertEqual(session("a", "waiting", prompt: "askuserquestion").ask, "Answer a question")
        XCTAssertEqual(session("a", "waiting", prompt: "question").ask, "Answer a question")
        XCTAssertEqual(session("a", "waiting", prompt: "external_directory").ask, "Approve an action")
        XCTAssertEqual(session("a", "waiting").ask, "Answer a question")
        // The main session asked to close it.
        XCTAssertEqual(session("a", "idle", stopAsked: "2026-12-12T14:00:00Z").ask, "Approve closing this session")
        // Nothing asked.
        XCTAssertNil(session("a", "idle").ask)
        XCTAssertNil(session("a", "busy").ask)
    }

    /// The terminal's "permission" prompt: the kind is the header Claude
    /// Code draws over "Do you want to proceed?".
    func testTerminalPermissionReadsItsHeader() {
        let bash = """
        ⏺ Creating empty probe file
          ⎿  $ touch probe.txt
        ────────────────────────────────
         Bash command
         touch probe.txt
         Do you want to proceed?
        """
        XCTAssertEqual(session("a", "waiting", prompt: "permission", text: bash).ask, "Approve a command")
        let edit = """
        ⏺ Update(main.go) — Edit file in the transcript above
        ────────────────────────────────
         Create file
         notes.md
         Do you want to proceed?
        """
        XCTAssertEqual(session("a", "waiting", prompt: "permission", text: edit).ask, "Approve a file change")
        XCTAssertEqual(session("a", "waiting", prompt: "permission", text: "Do you want to proceed?").ask,
                       "Approve an action")
    }

    // MARK: the groups

    func testGroups() {
        let all = [
            session("wait", "waiting", prompt: "edit", activeAt: "2026-12-12T14:00:00Z"),
            session("start", "waiting", prompt: "start", activeAt: "2026-12-12T14:30:00Z", pendingStart: true),
            session("close", "idle", activeAt: "2026-12-12T13:00:00Z", stopAsked: "2026-12-12T14:10:00Z"),
            session("busy", "busy", activeAt: "2026-12-12T14:50:00Z"),
            session("boot", "starting", activeAt: "2026-12-12T14:55:00Z"),
            session("idle", "idle", activeAt: "2026-12-12T12:00:00Z"),
            session("exit", "exited", activeAt: "2026-12-11T20:00:00Z"),
            session("lost", "lost", activeAt: "2026-12-09T08:00:00Z"),
            session("main", "idle", agent: "main"),
        ]
        let board = SessionBoard.build(all, now: now, calendar: utc)
        // Newest first.
        XCTAssertEqual(board.needsYou.map(\.id), ["start", "wait", "close"])
        XCTAssertEqual(board.open.map(\.id), ["boot", "busy", "idle"])
        XCTAssertEqual(board.finished.map(\.title), ["Yesterday", "Wednesday, Dec 9"])
        XCTAssertEqual(board.finished.map { $0.sessions.map(\.id) }, [["exit"], ["lost"]])
        XCTAssertEqual(board.finishedCount, 2)
    }

    /// An idle session can still take another message.
    func testIdleStaysOpen() {
        let board = SessionBoard.build([session("i", "idle", activeAt: "2026-12-12T14:59:00Z")], now: now, calendar: utc)
        XCTAssertTrue(board.needsYou.isEmpty)
        XCTAssertEqual(board.open.map(\.id), ["i"])
        XCTAssertTrue(board.finished.isEmpty)
        XCTAssertFalse(board.isEmpty)
    }

    /// A stopped session the main session asked to close is not asking anything.
    func testEndedSessionAsksNothing() {
        let s = session("x", "exited", activeAt: "2026-12-12T14:00:00Z", stopAsked: "2026-12-12T13:00:00Z")
        XCTAssertNil(s.ask)
        XCTAssertEqual(SessionBoard.build([s], now: now, calendar: utc).finishedCount, 1)
    }

    func testOlderYearAndNoActivity() {
        let board = SessionBoard.build([session("old", "exited", activeAt: "2025-11-02T10:00:00Z"),
                                        session("none", "exited")], now: now, calendar: utc)
        XCTAssertEqual(board.finished.map(\.title), ["Nov 2, 2025", "Earlier"])
    }

    func testLaunchingIsOpen() {
        let board = SessionBoard.build([session("l", "idle", launching: true)], now: now, calendar: utc)
        XCTAssertEqual(board.open.map(\.id), ["l"])
    }

    // MARK: the row's line and badge

    func testRowDetail() {
        XCTAssertEqual(session("a", "waiting", prompt: "bash").rowDetail(now: now), "Approve a command · mymac")
        XCTAssertEqual(session("a", "busy").rowDetail(now: now), "Working · mymac")
        XCTAssertEqual(session("a", "idle", activeAt: "2026-12-12T14:48:00Z").rowDetail(now: now),
                       "Last active 12 min ago · mymac")
        XCTAssertEqual(session("a", "exited", activeAt: "2026-12-12T11:00:00Z").rowDetail(now: now),
                       "Stopped 4 hr ago · mymac")
        XCTAssertEqual(session("a", "idle").rowDetail(now: now), "Idle · mymac")
    }

    func testChannelBadge() {
        let infra = Channel(id: "c1", name: "infra", topic: nil, repo: "/srv/infra", dir: "/srv/infra", branch: nil,
                            agent: "claude", pending: nil, archived: nil, status: "idle", summary: nil, queued: 0,
                            running: nil, session: nil)
        XCTAssertEqual(SessionBoard.channelName(session("a", "busy", channel: "c1"), channels: [infra]), "infra")
        // The main session's own workers belong to Everything.
        XCTAssertEqual(SessionBoard.channelName(session("a", "busy"), channels: [infra]), "Everything")
        // A channel this list doesn't have (deleted since).
        XCTAssertEqual(SessionBoard.channelName(session("a", "busy", channel: "gone"), channels: [infra]), "Channel")
    }

    func testDecodesPendingStart() throws {
        let json = #"{"id":"s1","agent":"claude","dir":"/x","status":"waiting","prompt":"start","pending_start":true,"started_by":"main"}"#
        let s = try JSONDecoder().decode(AgentSession.self, from: Data(json.utf8))
        XCTAssertEqual(s.pending_start, true)
        XCTAssertEqual(s.started_by, "main")
        XCTAssertEqual(s.ask, "Approve starting this session")
    }
}
