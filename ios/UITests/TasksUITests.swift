import XCTest

/// The Tasks tab (TN-502) on the offline fixture (SB_OFFLINE=1, no server;
/// SB_TASKS_DEMO=1: the server's JSON decoded by the app's own types,
/// changed on the phone only): the four groups, Finished folded by day, a
/// task's page (a channel's change with its reason and Undo, a locked
/// step's edit becoming a new step, an approval), the Chat bottom bar, and
/// a new task's channel picker. SB_SHOTS: a folder to also write
/// screenshots to.
@MainActor
final class TasksUITests: XCTestCase {
    private var app: XCUIApplication!

    private func launch() {
        continueAfterFailure = false
        app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_TASKS_DEMO": "1", "SB_TAB": "tasks"]
        app.launch()
        XCTAssertTrue(any("tasks-needsYou").waitForExistence(timeout: 15), "the Tasks tab")
    }

    func testGroupsFinishedFoldedAndSearch() throws {
        launch()
        for g in ["tasks-needsYou", "tasks-running", "tasks-scheduled"] {
            XCTAssertTrue(any(g).exists, g)
        }
        XCTAssertTrue(app.buttons["task-p-dkim"].exists, "an approval: Needs you")
        XCTAssertTrue(app.buttons["task-p-notes"].exists, "never run: Needs you")
        XCTAssertTrue(app.buttons["task-p-mcp"].exists, "a run going")
        XCTAssertTrue(app.buttons["task-p-dkim"].label.contains("Approve step 2"), "the row says what he must do")
        XCTAssertTrue(app.buttons["task-p-dkim"].label.contains("Channel infra"), "the channel's badge")
        XCTAssertTrue(app.buttons["task-sc-backup"].label.contains("paused"), "a paused schedule says so")
        XCTAssertTrue(app.buttons["task-sc-health"].label.contains("next run"), "the next run")
        // Finished: folded.
        let finished = app.buttons["tasks-finished"]
        XCTAssertTrue(finished.exists)
        XCTAssertEqual(finished.value as? String, "folded")
        XCTAssertFalse(app.buttons["task-p-images"].exists)
        sleep(1)
        shot("tasks-1-groups")

        scrollTo(finished)
        finished.tap()
        XCTAssertTrue(wait(3) { (finished.value as? String) == "open" })
        XCTAssertTrue(any("tasks-day-Today").waitForExistence(timeout: 3))
        XCTAssertTrue(any("tasks-day-Yesterday").exists)
        XCTAssertTrue(app.buttons["task-p-images"].exists)
        app.swipeUp(velocity: .slow)
        sleep(1)
        shot("tasks-2-finished-open")
        // The last row stays above the tab bar: nothing hittable under it.
        let bar = app.tabBars.firstMatch
        if bar.exists {
            let last = app.buttons["task-p-flaky"]
            for _ in 0..<3 where !last.isHittable { app.swipeUp(velocity: .slow) }
            XCTAssertTrue(last.isHittable)
        }

        // Search: a step's words find its task only.
        app.swipeDown(velocity: .fast)
        app.swipeDown(velocity: .fast)
        app.buttons["Search tasks"].firstMatch.tap()
        let field = app.textFields["Search tasks"]
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.typeText("DKIM")
        XCTAssertTrue(wait(3) { !self.app.buttons["task-p-mcp"].exists }, "others hidden")
        XCTAssertTrue(app.buttons["task-p-dkim"].exists)
    }

    func testTaskPageChannelEditUndoAndLockedStep() throws {
        launch()
        app.buttons["task-p-mcp"].tap()
        XCTAssertTrue(any("taskPage").waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["taskTitle"].waitForExistence(timeout: 5))
        // s1 is done in the open run: locked. s4 is the channel's, with its reason and Undo.
        XCTAssertTrue(any("locked-s1").waitForExistence(timeout: 5), "the locked step")
        XCTAssertTrue(any("author-s4").exists, "the channel's change")
        XCTAssertTrue(app.staticTexts["s1 was built before the registry fix landed"].exists, "its why")
        XCTAssertTrue(app.buttons["undo-6"].exists)
        sleep(1)
        shot("tasks-3-page-top")

        // An edit to the locked step: the server's note says it became a new step.
        any("step-s1").tap()
        let text = any("stepText")
        XCTAssertTrue(text.waitForExistence(timeout: 5))
        text.coordinate(withNormalizedOffset: CGVector(dx: 0.98, dy: 0.5)).tap()
        text.typeText(" with the cache off")
        app.buttons["saveStep"].tap()
        XCTAssertTrue(any("taskNote").waitForExistence(timeout: 5), "the note")
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'already done in this run'"))
            .firstMatch.exists)
        XCTAssertTrue(any("step-s5").exists, "the new step")
        sleep(1)
        shot("tasks-4-locked-edit-note")

        // Undo the channel's step: it goes.
        app.buttons["undo-6"].firstMatch.tap()
        XCTAssertTrue(wait(3) { !self.any("step-s4").exists }, "undone")
    }

    func testApprovalButtons() throws {
        launch()
        app.buttons["task-p-dkim"].tap()
        let allow = app.buttons["approve-rq-dkim"]
        XCTAssertTrue(allow.waitForExistence(timeout: 5), "Allow")
        XCTAssertTrue(app.buttons["deny-rq-dkim"].exists, "Not now")
        XCTAssertTrue(app.buttons["cancelRun"].exists, "a run is going")
        sleep(1)
        shot("tasks-5-approval")
        allow.tap()
        XCTAssertTrue(wait(3) { !allow.exists }, "answered")
    }

    func testBottomBarSendsToTheTask() throws {
        launch()
        app.buttons["task-p-notes"].tap()
        let field = any("composerField")
        XCTAssertTrue(field.waitForExistence(timeout: 5), "the Chat composer")
        XCTAssertTrue(app.buttons["Dictate"].exists, "the mic")
        XCTAssertTrue(app.buttons["Start voice conversation"].exists, "the live conversation")
        XCTAssertTrue(app.buttons["runTask"].exists)
        // The planning conversation sits above the bar, never under it.
        let reply = app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'collect the merged changes'")).firstMatch
        XCTAssertTrue(reply.waitForExistence(timeout: 5))
        app.swipeUp(velocity: .slow)
        sleep(1)
        XCTAssertLessThanOrEqual(reply.frame.maxY, field.frame.minY, "above the composer")
        shot("tasks-6-bottom-bar")

        field.tap()
        field.typeText("Also list the fixed bugs")
        app.buttons["Send"].tap()
        XCTAssertTrue(app.staticTexts["Also list the fixed bugs"].waitForExistence(timeout: 5), "sent to the task")
    }

    func testNewTaskPicksAChannelThenPlansByTalking() throws {
        launch()
        app.buttons["newTask"].tap()
        let infra = app.buttons["newTask-channel-sample-infra"]
        XCTAssertTrue(infra.waitForExistence(timeout: 5), "the channel picker")
        sleep(1)
        shot("tasks-7-new-task-picker")
        infra.tap()
        XCTAssertTrue(app.staticTexts["opencode · Default: Codex CLI · gpt-test"].waitForExistence(timeout: 5))
        let field = any("composerField")
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.tap()
        field.typeText("Check the disks on the NAS")
        app.buttons["Send"].tap()
        // The new task's page opens.
        XCTAssertTrue(any("taskPage").waitForExistence(timeout: 8), "its page")
        XCTAssertTrue(app.staticTexts["Check the disks on the NAS"].waitForExistence(timeout: 5))
    }

    // MARK: helpers

    private func any(_ id: String) -> XCUIElement { app.descendants(matching: .any)[id].firstMatch }

    private func scrollTo(_ e: XCUIElement) {
        for _ in 0..<4 where !e.isHittable { app.swipeUp(velocity: .slow) }
    }

    private func wait(_ seconds: Double, _ ok: () -> Bool) -> Bool {
        let end = Date().addingTimeInterval(seconds)
        while Date() < end {
            if ok() { return true }
            RunLoop.current.run(until: Date().addingTimeInterval(0.2))
        }
        return ok()
    }

    private func shot(_ name: String) {
        let s = XCUIScreen.main.screenshot()
        let a = XCTAttachment(screenshot: s)
        a.name = name
        a.lifetime = .keepAlways
        add(a)
        if let dir = ProcessInfo.processInfo.environment["SB_SHOTS"], !dir.isEmpty {
            try? s.pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent(name + ".png"))
        }
    }
}
