import XCTest

@MainActor
final class SessionPerfUITests: XCTestCase {
    private let app = XCUIApplication()
    private var profile = "representative"
    private var snapshot: Int64 = 3_000
    private var legacy = false

    private func launch(cycleMode: Bool = false, pauseCatchup: Bool = false) throws {
        let environment = ProcessInfo.processInfo.environment
        guard environment["SB_PERF"] == "1" else {
            throw XCTSkip("Set TEST_RUNNER_SB_PERF=1 and build with SB_PERF=1 to run the offline performance UI tests.")
        }
        continueAfterFailure = false
        profile = environment["SB_PERF_UI_PROFILE"] ?? "representative"
        snapshot = try XCTUnwrap(["small": 300, "representative": 3_000, "large": 15_000, "stress": 50_000][profile])
        legacy = environment["SB_PERF_LEGACY"] == "1"
        app.launchEnvironment = ["SB_PERF_PROFILE": profile, "SB_PERF_LEGACY": legacy ? "1" : "0",
                                 "SB_PERF_CYCLES": cycleMode ? "1" : "0",
                                 "SB_PERF_PAUSE_CATCHUP": pauseCatchup ? "1" : "0"]
        app.launch()
        XCTAssertTrue(element("perfStats").waitForExistence(timeout: 10), "performance fixtures must load")
    }

    func testSessionColdCachedReconnectAndSwitch() throws {
        try launch()
        let session = "perf-session"
        let end = app.buttons["scrollToEnd"]
        let field = element("sessionField")

        let launchStart = ContinuousClock.now
        app.buttons["Performance session"].tap()
        XCTAssertTrue(field.waitForExistence(timeout: 10))
        let cold = waitForSeq(snapshot, scope: session)
        XCTAssertTrue(element("sessionTitle").label.contains("Performance session"))
        XCTAssertTrue(turn(Int(snapshot / 100)).waitForExistence(timeout: 10))
        XCTAssertFalse(end.exists, "a cold session opens pinned")
        assertCatchupBudget(cold, scope: session)
        record("sessionCold", since: launchStart, cold)

        field.tap()
        let pinnedStart = ContinuousClock.now
        app.buttons["Stream 1"].tap()
        field.typeText("Draft while streaming")
        let pinned = waitForSeq(snapshot + 70, scope: session)
        XCTAssertEqual(field.value as? String, "Draft while streaming")
        XCTAssertFalse(end.exists, "live updates preserve the pin")
        record("sessionPinnedTyping", since: pinnedStart, pinned)

        scrollBack(until: end)
        let reconnectStart = ContinuousClock.now
        XCUIDevice.shared.press(.home)
        XCTAssertTrue(app.wait(for: .runningBackground, timeout: 8))
        app.activate()
        let resumed = waitForSeq(snapshot + 85, scope: session)
        XCTAssertTrue(end.exists, "foreground reconnect leaves history visible")
        XCTAssertGreaterThan(resumed["\(session).connections", default: 0], pinned["\(session).connections", default: 0])
        XCTAssertGreaterThanOrEqual(resumed["\(session).afterSeq", default: 0], snapshot + 70)
        XCTAssertGreaterThanOrEqual(resumed["\(session).offlineReplayOps", default: 0], 15)
        record("sessionForegroundReconnect", since: reconnectStart, resumed)

        let backStart = ContinuousClock.now
        app.buttons["Stream 2"].tap()
        let scrolled = waitForSeq(snapshot + 100, scope: session)
        XCTAssertTrue(end.exists, "new content does not pull the reader to the end")
        XCTAssertEqual(field.value as? String, "Draft while streaming")
        end.tap()
        XCTAssertTrue(waitUntil { !end.exists })
        XCTAssertTrue(turn(Int(snapshot / 100 + 1)).waitForExistence(timeout: 8))
        record("sessionScrolledBack", since: backStart, scrolled)

        app.buttons["Back"].tap()
        let alternateStart = ContinuousClock.now
        app.buttons["Alternate session"].tap()
        XCTAssertTrue(waitUntil { self.element("sessionTitle").label == "Alternate session" })
        let alternate = waitForSeq(snapshot, scope: "perf-alternate")
        XCTAssertGreaterThan(alternate["perf-alternate.connections", default: 0], 0)
        record("sessionSwitch", since: alternateStart, alternate)

        app.buttons["Back"].tap()
        let cachedStart = ContinuousClock.now
        app.buttons["Performance session"].tap()
        XCTAssertTrue(turn(Int(snapshot / 100 + 1)).waitForExistence(timeout: 8))
        XCTAssertFalse(end.exists, "a cached session also opens pinned")
        let cached = waitForMetric("\(session).connections", greaterThan: scrolled["\(session).connections", default: 0])
        XCTAssertGreaterThan(cached["\(session).cacheOpens", default: 0], 0)
        XCTAssertEqual(cached["\(session).afterSeq"], snapshot + 100)
        XCTAssertEqual(cached["\(session).publicationsSeq"], snapshot + 100)
        XCTAssertEqual(cached["\(session).publications"], scrolled["\(session).publications"],
                       "the cached cursor needs no replay")
        record("sessionCached", since: cachedStart, cached)
    }

    func testSessionPagesInBothDirections() throws {
        try launch()
        guard profile != "small" else { throw XCTSkip("Small fits in one window.") }
        app.buttons["Performance session"].tap()
        let cold = waitForSeq(snapshot, scope: "perf-session")
        let key = "perf-session.windowStartSeq"
        let initial = try XCTUnwrap(cold[key])
        XCTAssertGreaterThan(initial, 0)
        XCTAssertEqual(cold["perf-session.maxRows"], 48)
        let scroll = app.scrollViews.firstMatch
        let end = app.buttons["scrollToEnd"]
        var start = initial
        for _ in 0..<18 where start == initial {
            scroll.swipeDown(velocity: XCUIGestureVelocity(rawValue: 6500))
            start = try XCTUnwrap(sample()[key])
        }
        XCTAssertLessThan(start, initial, "scrolling up loads earlier rows")
        XCTAssertTrue(end.exists)
        let older = start
        for _ in 0..<18 where start <= older {
            scroll.swipeUp(velocity: XCUIGestureVelocity(rawValue: 6500))
            start = try XCTUnwrap(sample()[key])
        }
        XCTAssertGreaterThan(start, older, "scrolling down restores later rows")
        for _ in 0..<18 where start == initial {
            scroll.swipeDown(velocity: XCUIGestureVelocity(rawValue: 6500))
            start = try XCTUnwrap(sample()[key])
        }
        XCTAssertLessThan(start, initial)
        end.tap()
        XCTAssertTrue(turn(Int(snapshot / 100)).waitForExistence(timeout: 8))
        XCTAssertTrue(waitUntil { !end.exists })
        let latest = sample()
        XCTAssertEqual(latest[key], initial)
        XCTAssertEqual(latest["perf-session.maxRows"], 48)
    }

    func testTaskCatchupLiveTypingAndNavigation() throws {
        try launch()
        let worker = "perf-task-worker"
        let end = app.buttons["scrollToLatest"]
        let field = element("composerField")
        let coldStart = ContinuousClock.now
        app.buttons["Performance task"].tap()
        XCTAssertTrue(element("taskPage").waitForExistence(timeout: 8))
        XCTAssertTrue(field.waitForExistence(timeout: 8))
        let cold = waitForSeq(snapshot, scope: worker)
        XCTAssertTrue(turn(Int(snapshot / 100)).waitForExistence(timeout: 8))
        XCTAssertFalse(end.exists, "the current task opens pinned")
        assertCatchupBudget(cold, scope: worker)
        record("taskCold", since: coldStart, cold)

        field.tap()
        let pinnedStart = ContinuousClock.now
        app.buttons["Stream 1"].tap()
        field.typeText("Task draft")
        let pinned = waitForSeq(snapshot + 70, scope: worker)
        XCTAssertEqual(field.value as? String, "Task draft")
        XCTAssertFalse(end.exists, "task updates preserve the pin")
        record("taskPinnedTyping", since: pinnedStart, pinned)

        scrollBack(until: end)
        let reconnectStart = ContinuousClock.now
        XCUIDevice.shared.press(.home)
        XCTAssertTrue(app.wait(for: .runningBackground, timeout: 8))
        app.activate()
        let resumed = waitForSeq(snapshot + 85, scope: worker)
        XCTAssertTrue(end.exists)
        XCTAssertGreaterThan(resumed["\(worker).connections", default: 0], pinned["\(worker).connections", default: 0])
        XCTAssertGreaterThanOrEqual(resumed["\(worker).afterSeq", default: 0], snapshot + 70)
        XCTAssertGreaterThanOrEqual(resumed["\(worker).offlineReplayOps", default: 0], 15)
        record("taskForegroundReconnect", since: reconnectStart, resumed)

        let backStart = ContinuousClock.now
        app.buttons["Stream 2"].tap()
        let scrolled = waitForSeq(snapshot + 100, scope: worker)
        XCTAssertTrue(end.exists, "task updates leave the reader in history")
        XCTAssertEqual(field.value as? String, "Task draft")
        end.tap()
        XCTAssertTrue(waitUntil { !end.exists })
        XCTAssertTrue(turn(Int(snapshot / 100 + 1)).waitForExistence(timeout: 8))
        let id = String(format: "message-task-%05lld", snapshot / 100 + 1)
        XCTAssertTrue(element(id).exists, "the final native reply belongs to its task message")
        record("taskScrolledBack", since: backStart, scrolled)

        let navStart = ContinuousClock.now
        app.buttons["Back"].tap()
        XCTAssertTrue(app.buttons["Performance task"].waitForExistence(timeout: 5))
        record("taskNavigation", since: navStart, sample())
    }

    func testNavigationAndTypingBeforeReplayCompletes() throws {
        guard (ProcessInfo.processInfo.environment["SB_PERF_UI_PROFILE"] ?? "") == "large" else {
            throw XCTSkip("Run with the large profile to pause midway through a batched replay.")
        }
        try launch(pauseCatchup: true)
        app.buttons["Performance session"].tap()
        let sessionPaused = waitForMetric("perf-session.catchupPaused", greaterThan: 0)
        XCTAssertLessThan(sessionPaused["perf-session.publicationsSeq", default: 0], snapshot)
        let navigationStart = ContinuousClock.now
        app.buttons["Back"].tap()
        XCTAssertTrue(app.buttons["Performance task"].waitForExistence(timeout: 5))
        record("navigationDuringCatchup", since: navigationStart, sample())

        app.buttons["Performance task"].tap()
        let worker = "perf-task-worker"
        let taskPaused = waitForMetric("\(worker).catchupPaused", greaterThan: 0)
        XCTAssertLessThan(taskPaused["\(worker).publicationsSeq", default: 0], snapshot)
        let start = ContinuousClock.now
        let field = element("composerField")
        XCTAssertTrue(field.waitForExistence(timeout: 8))
        field.tap()
        let keyboard = app.keyboards.firstMatch
        if !keyboard.waitForExistence(timeout: 5) { field.tap() }
        guard keyboard.waitForExistence(timeout: 8) else {
            XCTFail("The task composer did not acquire keyboard focus during catch-up.")
            return
        }
        app.typeText("Draft during catch-up")
        XCTAssertEqual(field.value as? String, "Draft during catch-up")
        let typing = sample()
        XCTAssertLessThan(typing["\(worker).publicationsSeq", default: 0], snapshot)
        record("typingDuringCatchup", since: start, typing)

        app.buttons["Stream 1"].tap()
        _ = waitForSeq(snapshot + 70, scope: worker)
        XCTAssertTrue(turn(Int(snapshot / 100)).waitForExistence(timeout: 8))
        XCTAssertEqual(field.value as? String, "Draft during catch-up")
    }

    func testRepeatedSessionSwitches() throws {
        guard let value = ProcessInfo.processInfo.environment["SB_PERF_CYCLES"],
              let cycles = Int(value), cycles > 0 else {
            throw XCTSkip("Set TEST_RUNNER_SB_PERF_CYCLES=4 to measure four passes over five sessions.")
        }
        try launch(cycleMode: true)
        let start = ContinuousClock.now
        record("sessionSwitchBeforeCycles", since: start, sample())
        var previous: [String: [String: Int64]] = [:]
        for cycle in 1...cycles {
            let cycleStart = ContinuousClock.now
            for session in 1...5 {
                let scope = "perf-cycle-\(session)"
                let title = "Cycle session \(session)"
                app.buttons[title].tap()
                XCTAssertTrue(waitUntil { self.element("sessionTitle").label == title })
                if cycle == 1 { _ = waitForSeq(snapshot, scope: scope) }
                XCTAssertTrue(turn(Int(snapshot / 100)).waitForExistence(timeout: 8))
                let values = waitForMetric("\(scope).connections",
                                           greaterThan: previous[scope]?["\(scope).connections"] ?? 0)
                if cycle > 1 {
                    XCTAssertEqual(values["\(scope).afterSeq"], snapshot)
                    XCTAssertEqual(values["\(scope).cacheOpens"], Int64(cycle - 1))
                    XCTAssertEqual(values["\(scope).publications"], previous[scope]?["\(scope).publications"])
                }
                previous[scope] = values
                app.buttons["Back"].tap()
            }
            record("sessionSwitchCycle\(cycle)", since: cycleStart, sample())
        }
    }

    private func element(_ id: String) -> XCUIElement {
        app.descendants(matching: .any)[id].firstMatch
    }

    private func turn(_ sequence: Int) -> XCUIElement {
        app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Verification report for turn \(sequence).")).firstMatch
    }

    private func scrollBack(until end: XCUIElement) {
        app.buttons["Hide keyboard"].tap()
        XCTAssertTrue(waitUntil { !self.app.keyboards.firstMatch.exists })
        let transcript = app.scrollViews.firstMatch
        XCTAssertTrue(transcript.exists)
        transcript.swipeDown(velocity: .slow)
        let from = transcript.coordinate(withNormalizedOffset: CGVector(dx: 0.72, dy: 0.25))
        let to = transcript.coordinate(withNormalizedOffset: CGVector(dx: 0.72, dy: 0.8))
        for _ in 0..<5 where !end.exists {
            from.press(forDuration: 0.05, thenDragTo: to, withVelocity: .fast, thenHoldForDuration: 0.12)
        }
        if !end.waitForExistence(timeout: 5) {
            let attachment = XCTAttachment(screenshot: app.screenshot())
            attachment.name = "scroll-back"
            attachment.lifetime = .keepAlways
            add(attachment)
            XCTFail("scrolling back must unpin the transcript. Last sample \(sample())")
        }
    }

    private func waitUntil(timeout: Duration = .seconds(12), _ condition: () -> Bool) -> Bool {
        let deadline = ContinuousClock.now + timeout
        while ContinuousClock.now < deadline {
            if condition() { return true }
            RunLoop.current.run(until: Date().addingTimeInterval(0.15))
        }
        return false
    }

    private func sample() -> [String: Int64] {
        app.buttons["Sample"].tap()
        let value = element("perfStats").value as? String ?? ""
        return Dictionary(uniqueKeysWithValues: value.split(separator: " ").compactMap { pair in
            let parts = pair.split(separator: "=", maxSplits: 1)
            guard parts.count == 2, let number = Int64(parts[1]) else { return nil }
            return (String(parts[0]), number)
        })
    }

    private func waitForSeq(_ seq: Int64, scope: String) -> [String: Int64] {
        waitForMetric("\(scope).publicationsSeq", greaterThan: seq - 1)
    }

    private func assertCatchupBudget(_ values: [String: Int64], scope: String) {
        guard !legacy else { return }
        let publications = values["\(scope).publications", default: 0]
        switch profile {
        case "representative":
            XCTAssertEqual(values["\(scope).snapshotHints", default: 0], 1)
            XCTAssertLessThanOrEqual(publications, 2, "start with one snapshot, then publish one replacement")
        case "small":
            XCTAssertLessThanOrEqual(publications, 3, "one snapshot and at most two bounded replay batches")
        default:
            XCTAssertLessThanOrEqual(publications, 17, "one snapshot and at most 16 bounded replay batches")
        }
    }

    private func waitForMetric(_ key: String, greaterThan value: Int64) -> [String: Int64] {
        var last: [String: Int64] = [:]
        let success = waitUntil(timeout: .seconds(90)) {
            last = sample()
            return last[key, default: 0] > value
        }
        XCTAssertTrue(success, "waiting for \(key) > \(value), last sample \(last)")
        return last
    }

    private func record(_ phase: String, since start: ContinuousClock.Instant, _ values: [String: Int64]) {
        let interval = (ContinuousClock.now - start).components
        let milliseconds = Double(interval.seconds) * 1_000 + Double(interval.attoseconds) / 1e15
        let counters = values.keys.sorted().map { "\($0)=\(values[$0, default: 0])" }.joined(separator: " ")
        let result = "SB_PERF profile=\(profile) legacy=\(legacy) phase=\(phase) elapsedMS=\(String(format: "%.3f", milliseconds)) \(counters)"
        print(result)
        let attachment = XCTAttachment(string: result)
        attachment.name = phase
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
