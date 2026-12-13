import XCTest
@testable import Switchboard

/// The access page's server-update card: what it reads from `GET /update`,
/// what it shows, and how it follows an apply through the restart.
final class UpdateCardTests: XCTestCase {
    private let now = ServerTime.parse("2026-12-12T10:05:00Z")!

    private func decode(_ json: String) throws -> ServerUpdateStatus {
        try JSONDecoder().decode(ServerUpdateStatus.self, from: Data(json.utf8))
    }

    private func status(available: ServerUpdateStatus.Release? = nil, confirm: String = "",
                        blocked: String = "", apply: ServerUpdateStatus.Apply? = nil) -> ServerUpdateStatus {
        var s = ServerUpdateStatus(current: .init(version: "0.1.0", build: 155))
        s.last_check = "2026-12-12T10:00:00Z"
        s.available = available
        s.confirm = confirm
        s.blocked = blocked
        s.apply = apply
        return s
    }

    private let release = ServerUpdateStatus.Release(version: "0.2.0", build: 170)

    // MARK: decoding

    func testDecodesAFullStatus() throws {
        let s = try decode(#"""
        {"policy":"notify","channel":"stable",
         "current":{"version":"0.1.0","build":155,"commit":"abc"},
         "min_app_build":12,"checking":false,"last_check":"2026-12-12T10:00:00Z",
         "last_error":"","no_release":false,
         "available":{"version":"0.2.0","build":170,"commit":"def","published":"2026-12-12T09:00:00Z",
                      "notes":"fixes","min_app_build":5,"api":1,"schema":2},
         "blocked":"","warnings":["schema migrates"],"staged":"0.2.0","confirm":"u170-3fa9c2",
         "apply":{"state":"restarting","detail":"Restarting...","from":"0.1.0","to":"0.2.0",
                  "from_build":155,"to_build":170,"at":"2026-12-12T10:01:00Z"}}
        """#)
        XCTAssertEqual(s.policy, "notify")
        XCTAssertEqual(s.channel, "stable")
        XCTAssertEqual(s.current, .init(version: "0.1.0", build: 155, commit: "abc"))
        XCTAssertEqual(s.min_app_build, 12)
        XCTAssertEqual(s.last_check, "2026-12-12T10:00:00Z")
        XCTAssertEqual(s.available?.version, "0.2.0")
        XCTAssertEqual(s.available?.build, 170)
        XCTAssertEqual(s.available?.min_app_build, 5)
        XCTAssertEqual(s.available?.schema, 2)
        XCTAssertEqual(s.available?.notes, "fixes")
        XCTAssertEqual(s.warnings, ["schema migrates"])
        XCTAssertEqual(s.staged, "0.2.0")
        XCTAssertEqual(s.confirm, "u170-3fa9c2")
        XCTAssertEqual(s.apply?.state, "restarting")
        XCTAssertEqual(s.apply?.to_build, 170)
    }

    func testDecodesAMinimalStatus() throws {
        let s = try decode(#"{"current":{"version":"0.1.0","build":155}}"#)
        XCTAssertEqual(s.current.version, "0.1.0")
        XCTAssertEqual(s.min_app_build, 0)
        XCTAssertNil(s.available)
        XCTAssertNil(s.apply)
        XCTAssertEqual(s.warnings, [])
        XCTAssertEqual(s.confirm, "")
        XCTAssertNil(try decode("{}").last_check)
    }

    func testIgnoresUnknownAndMistypedFields() throws {
        let s = try decode(#"""
        {"current":{"version":"0.1.0","build":155,"arch":"arm64"},"future":{"x":[1,2]},
         "warnings":null,"available":null,"checking":"yes","min_app_build":"7"}
        """#)
        XCTAssertEqual(s.current.build, 155)
        XCTAssertNil(s.available)
        XCTAssertEqual(s.warnings, [])
        XCTAssertFalse(s.checking)
        XCTAssertEqual(s.min_app_build, 0)
    }

    func testABodyThatIsNotAStatusDoesNotDecode() {
        // A 404 page or a list: the card stays hidden.
        XCTAssertThrowsError(try decode("[]"))
        XCTAssertThrowsError(try decode("404 page not found"))
    }

    // MARK: what it shows

    func testNoUpdate() {
        let c = UpdateCardContent(status(), appBuild: 100, now: now)
        XCTAssertEqual(c.server, "Server 0.1.0 (build 155)")
        XCTAssertEqual(c.checkLine, "Last checked 5 min ago")
        XCTAssertFalse(c.checkFailed)
        XCTAssertNil(c.available)
        XCTAssertFalse(c.canUpdate)
        XCTAssertNil(c.appTooOld)
        XCTAssertNil(c.progress)
        XCTAssertNil(c.result)
    }

    func testAvailableAndApplicable() {
        var s = status(available: release, confirm: "u170-3fa9c2")
        s.warnings = ["The database schema changes (1 -> 2)"]
        let c = UpdateCardContent(s, appBuild: 100, now: now)
        XCTAssertEqual(c.available, "Update available: 0.2.0 (build 170)")
        XCTAssertTrue(c.canUpdate)
        XCTAssertEqual(c.updateVersion, "0.2.0")
        XCTAssertEqual(c.warnings, ["The database schema changes (1 -> 2)"])
        XCTAssertNil(c.blocked)
        XCTAssertEqual(UpdateCardContent.confirmMessage("0.2.0"),
                       "Update the server to 0.2.0? It restarts; sessions keep running. If the new version is not healthy within a minute it rolls back.")
    }

    func testAvailableWithoutConfirmHasNoButton() {
        let c = UpdateCardContent(status(available: release), appBuild: 100, now: now)
        XCTAssertNotNil(c.available)
        XCTAssertFalse(c.canUpdate)
    }

    func testBlocked() {
        let c = UpdateCardContent(status(available: release, confirm: "u170", blocked: "Not enough disk space"),
                                  appBuild: 100, now: now)
        XCTAssertEqual(c.blocked, "Not enough disk space")
        XCTAssertFalse(c.canUpdate)
    }

    func testAppTooOldForTheRelease() {
        var r = release
        r.min_app_build = 200
        let c = UpdateCardContent(status(available: r, confirm: "u170"), appBuild: 150, now: now)
        XCTAssertEqual(c.releaseNeedsApp, "Update the app first (needs build 200)")
        XCTAssertFalse(c.canUpdate)
        // A new enough app may update.
        XCTAssertTrue(UpdateCardContent(status(available: r, confirm: "u170"), appBuild: 200, now: now).canUpdate)
    }

    func testTheRunningServerNeedsANewerApp() {
        var s = status()
        s.min_app_build = 300
        XCTAssertEqual(UpdateCardContent(s, appBuild: 150, now: now).appTooOld,
                       "Update the app: the server needs app build 300 or newer (this is build 150)")
        XCTAssertNil(UpdateCardContent(s, appBuild: 300, now: now).appTooOld)
        s.min_app_build = 0
        XCTAssertNil(UpdateCardContent(s, appBuild: 1, now: now).appTooOld)
    }

    func testCheckLine() {
        var s = status()
        s.no_release = true
        XCTAssertEqual(UpdateCardContent(s, appBuild: 1, now: now).checkLine, "No release yet")
        s.last_error = "dist.thenets.org: connection refused"
        let failed = UpdateCardContent(s, appBuild: 1, now: now)
        XCTAssertEqual(failed.checkLine, "Check failed: dist.thenets.org: connection refused")
        XCTAssertTrue(failed.checkFailed)
        s.checking = true
        XCTAssertEqual(UpdateCardContent(s, appBuild: 1, now: now).checkLine, "Checking for updates…")
        XCTAssertNil(UpdateCardContent(ServerUpdateStatus(current: .init(version: "0.1.0")), appBuild: 1, now: now).checkLine)
    }

    func testProgressStates() {
        for (state, text) in [("selftest", "Testing the new version…"), ("backup", "Backing up…"),
                              ("swapping", "Installing…"), ("restarting", "Restarting…")] {
            let c = UpdateCardContent(status(available: release, confirm: "u170", apply: .init(state: state)),
                                      appBuild: 100, now: now)
            XCTAssertEqual(c.progress, text, state)
            XCTAssertFalse(c.canUpdate, state)
            XCTAssertNil(c.result, state)
        }
        let detailed = UpdateCardContent(status(apply: .init(state: "restarting", detail: "Restarting...")),
                                         appBuild: 100, now: now)
        XCTAssertEqual(detailed.progress, "Restarting...")
        let timedOut = UpdateCardContent(status(apply: .init(state: "restarting")), appBuild: 100, now: now, timedOut: true)
        XCTAssertNil(timedOut.progress)
        XCTAssertEqual(timedOut.result, UpdateCardContent.timedOut)
    }

    func testDone() {
        let c = UpdateCardContent(status(apply: .init(state: "done", from: "0.1.0", to: "0.2.0")), appBuild: 100, now: now)
        XCTAssertEqual(c.result, "Updated to 0.2.0")
        XCTAssertEqual(c.resultPhase, .done)
        XCTAssertNil(c.progress)
    }

    func testRolledBackWithReason() {
        let c = UpdateCardContent(status(apply: .init(state: "rolled_back", detail: "health check failed", from: "0.1.0", to: "0.2.0")),
                                  appBuild: 100, now: now)
        XCTAssertEqual(c.result, "Rolled back to 0.1.0: health check failed")
        XCTAssertEqual(c.resultPhase, .rolledBack)
        let failed = UpdateCardContent(status(apply: .init(state: "failed", detail: "selftest failed")), appBuild: 100, now: now)
        XCTAssertEqual(failed.result, "Update failed: selftest failed")
        XCTAssertEqual(failed.resultPhase, .failed)
    }

    // MARK: the model

    /// Answers each fetch with the next item (an error: the server is restarting).
    private final class Script: @unchecked Sendable {
        private let lock = NSLock()
        private var answers: [Result<ServerUpdateStatus, Error>]
        private(set) var fetches = 0
        private(set) var applied: (String, Int)?
        var seconds: TimeInterval = 0

        init(_ answers: [Result<ServerUpdateStatus, Error>]) { self.answers = answers }

        func next() throws -> ServerUpdateStatus {
            try lock.withLock {
                fetches += 1
                let a = answers.count > 1 ? answers.removeFirst() : answers[0]
                return try a.get()
            }
        }

        func apply(_ confirm: String, _ build: Int) { lock.withLock { applied = (confirm, build) } }
        func tick() { lock.withLock { seconds += 2 } }
        var date: Date { lock.withLock { Date(timeIntervalSince1970: seconds) } }
    }

    @MainActor
    private func model(_ script: Script, applyAnswer: ServerUpdateStatus? = nil) -> UpdateCardModel {
        UpdateCardModel(appBuild: 100,
                        fetch: { try script.next() },
                        check: { try script.next() },
                        apply: { confirm, build, _ in
                            script.apply(confirm, build)
                            if let applyAnswer { return applyAnswer }
                            throw APIError(message: "stale confirm", status: 409)
                        },
                        pause: { _ in script.tick() },
                        clock: { script.date })
    }

    @MainActor
    func testA404HidesTheCard() async {
        let m = model(Script([.failure(APIError(message: "Server answered 404", status: 404))]))
        await m.load()
        XCTAssertNil(m.status)
        XCTAssertNil(m.content)
    }

    @MainActor
    func testLoadShowsTheCard() async {
        let m = model(Script([.success(status(available: release, confirm: "u170"))]))
        await m.load()
        XCTAssertEqual(m.content?.canUpdate, true)
    }

    @MainActor
    func testApplyFollowsTheRestartUntilDone() async {
        let restarting = URLError(.cannotConnectToHost)
        let script = Script([
            .success(status(available: release, confirm: "u170-3fa9c2")),
            .success(status(apply: .init(state: "swapping"))),
            .failure(restarting),
            .failure(restarting),
            .success(status(apply: .init(state: "done", from: "0.1.0", to: "0.2.0"))),
        ])
        let m = model(script, applyAnswer: status(apply: .init(state: "selftest")))
        await m.load()
        await m.applyUpdate()
        XCTAssertEqual(script.applied?.0, "u170-3fa9c2")
        XCTAssertEqual(script.applied?.1, 100)
        XCTAssertEqual(m.content?.result, "Updated to 0.2.0")
        XCTAssertFalse(m.applying)
        XCTAssertFalse(m.timedOut)
        XCTAssertEqual(script.fetches, 5)
    }

    @MainActor
    func testApplyEndsWithARollback() async {
        let script = Script([
            .success(status(available: release, confirm: "u170")),
            .success(status(apply: .init(state: "rolled_back", detail: "not healthy", from: "0.1.0", to: "0.2.0"))),
        ])
        let m = model(script, applyAnswer: status(apply: .init(state: "selftest")))
        await m.load()
        await m.applyUpdate()
        XCTAssertEqual(m.content?.result, "Rolled back to 0.1.0: not healthy")
    }

    @MainActor
    func testApplyGivesUpAfterThreeMinutes() async {
        let script = Script([
            .success(status(available: release, confirm: "u170")),
            .failure(URLError(.cannotConnectToHost)),
        ])
        let m = model(script, applyAnswer: status(apply: .init(state: "selftest")))
        await m.load()
        await m.applyUpdate()
        XCTAssertTrue(m.timedOut)
        XCTAssertEqual(m.content?.result, UpdateCardContent.timedOut)
        XCTAssertNil(m.content?.progress)
        // 2 s a poll for 180 s.
        XCTAssertEqual(script.fetches, 1 + 90)
    }

    @MainActor
    func testARefusedApplyShowsWhy() async {
        let script = Script([.success(status(available: release, confirm: "u170"))])
        let m = model(script)
        await m.load()
        await m.applyUpdate()
        XCTAssertEqual(m.actionError, "stale confirm")
        XCTAssertFalse(m.applying)
        XCTAssertNotNil(m.status)
    }

    @MainActor
    func testCheckNowRefreshes() async {
        let script = Script([.success(status()), .success(status(available: release, confirm: "u170"))])
        let m = model(script)
        await m.load()
        XCTAssertNil(m.content?.available)
        await m.checkNow()
        XCTAssertEqual(m.content?.available, "Update available: 0.2.0 (build 170)")
        XCTAssertFalse(m.checking)
    }

    @MainActor
    func testOpeningMidUpdateFollowsIt() async {
        let script = Script([
            .success(status(apply: .init(state: "backup"))),
            .success(status(apply: .init(state: "done", to: "0.2.0"))),
        ])
        let m = model(script)
        await m.load()
        XCTAssertEqual(m.content?.result, "Updated to 0.2.0")
    }
    // MARK: busy sessions (TN-493)

    private let busyJSON = #"""
    {"current":{"version":"0.1.0","build":155},"available":{"version":"0.2.0","build":170},"confirm":"u170",
     "busy_sessions":[{"id":"s1","name":"api","agent":"claude","status":"busy"},
                      {"id":"s2","agent":"opencode","status":"waiting"}]}
    """#

    func testDecodesBusySessions() throws {
        let s = try decode(busyJSON)
        XCTAssertEqual(s.busy_sessions.count, 2)
        XCTAssertEqual(s.busy_sessions[0], .init(id: "s1", name: "api", agent: "claude", status: "busy"))
        XCTAssertEqual(s.busy_sessions[1].name, "")
        XCTAssertEqual(try decode("{}").busy_sessions, [])
    }

    func testBusySessionsWarnBeforeTheUpdate() throws {
        let c = UpdateCardContent(try decode(busyJSON), appBuild: 100, now: now)
        XCTAssertTrue(c.canUpdate)
        let busy = try XCTUnwrap(c.busy)
        XCTAssertTrue(busy.contains("2 sessions are at work"), busy)
        XCTAssertTrue(busy.contains("api"), busy)
        XCTAssertTrue(busy.contains("s2"), busy)
        XCTAssertNil(UpdateCardContent(status(available: release, confirm: "u170"), appBuild: 100, now: now).busy)
    }

    /// The server refuses an apply while sessions are at work (409): the
    /// card asks "Restart anyway", and that apply says so.
    @MainActor
    func testRestartAnywayAfterTheServerWarns() async throws {
        let busy = try decode(busyJSON)
        let script = Script([.success(busy), .success(busy), .success(status(apply: .init(state: "done", to: "0.2.0")))])
        let sent = OSAllocatedUnfairLockBox()
        let m = UpdateCardModel(appBuild: 100,
                                fetch: { try script.next() },
                                check: { try script.next() },
                                apply: { _, _, anyway in
                                    sent.append(anyway)
                                    if !anyway { throw APIError(message: "2 sessions are at work", status: 409) }
                                    return ServerUpdateStatus(current: .init(version: "0.1.0", build: 155))
                                },
                                pause: { _ in script.tick() },
                                clock: { script.date })
        await m.load()
        await m.applyUpdate()
        XCTAssertTrue(m.askRestartAnyway)
        XCTAssertNil(m.actionError)
        XCTAssertFalse(m.applying)
        await m.applyUpdate(restartAnyway: true)
        XCTAssertFalse(m.askRestartAnyway)
        XCTAssertEqual(sent.values, [false, true])
    }

    /// A 409 for another reason (a stale confirm) is shown as an error, not
    /// as the sessions question.
    @MainActor
    func testAConflictWithoutBusySessionsIsAnError() async {
        let script = Script([.success(status(available: release, confirm: "u170"))])
        let m = model(script)
        await m.load()
        await m.applyUpdate()
        XCTAssertFalse(m.askRestartAnyway)
        XCTAssertEqual(m.actionError, "stale confirm")
    }
}

/// Collects values across tasks.
private final class OSAllocatedUnfairLockBox: @unchecked Sendable {
    private let lock = NSLock()
    private var items: [Bool] = []
    func append(_ v: Bool) { lock.withLock { items.append(v) } }
    var values: [Bool] { lock.withLock { items } }
}
