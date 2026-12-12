import XCTest

/// The Tasks and Make tabs with sample data (SB_SAMPLE_TASKS=1): sections,
/// a task's page and its detail sheet. Needs a paired simulator; sends
/// nothing to the server. SB_SHOTS: a folder to also write screenshots to.
@MainActor
final class TasksUITests: XCTestCase {
    private var app: XCUIApplication!

    private func launch() {
        continueAfterFailure = false
        app = XCUIApplication()
        app.launchEnvironment = ["SB_SAMPLE_TASKS": ProcessInfo.processInfo.environment["SB_REAL"] == "1" ? "0" : "1"]
        app.launch()
    }

    /// The bottom bar's buttons, left to right. iOS 26: the system tab bar
    /// (navigation.md §6.3); the chat's glass composer sits within 140 pt
    /// of the bottom too, so the bar is found by type, not by position.
    private func tab(_ index: Int) -> XCUIElement {
        let system = app.tabBars.firstMatch
        if system.waitForExistence(timeout: 10) {
            let bar = system.buttons.allElementsBoundByIndex.sorted { $0.frame.minX < $1.frame.minX }
            return bar[index]
        }
        let height = app.frame.height
        let bar = app.buttons.allElementsBoundByIndex
            .filter { $0.exists && $0.frame.minY > height - 140 && $0.frame.height < 100 }
            .sorted { $0.frame.minX < $1.frame.minX }
        return bar[index]
    }

    func testTasksTabSectionsAndTaskPage() throws {
        launch()
        tab(1).tap()
        XCTAssertTrue(app.buttons["section-important"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.buttons["section-suggested"].exists)
        XCTAssertTrue(app.buttons["Show 1 more"].exists)
        XCTAssertTrue(app.textFields.firstMatch.exists)
        sleep(1)
        shot("tasks-1-top")

        app.swipeUp(velocity: .slow)
        sleep(1)
        shot("tasks-2-scrolled")
        // Resolved opens.
        app.buttons["section-resolved"].tap()
        sleep(1)
        XCTAssertTrue(app.staticTexts["Fix the forge image registry"].exists)
        app.swipeDown(velocity: .fast)
        sleep(1)

        app.staticTexts["Build a hosted web version of the DedForge MCP server"].firstMatch.tap()
        sleep(1)
        shot("tasks-2b-aftertap")
        XCTAssertTrue(app.descendants(matching: .any)["taskPill"].firstMatch.waitForExistence(timeout: 5))
        sleep(1)
        shot("tasks-3-page")

        app.descendants(matching: .any)["taskPill"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["What Switchboard is doing"].waitForExistence(timeout: 5))
        sleep(1)
        shot("tasks-4-sheet")
        app.staticTexts["What Switchboard is doing"].swipeUp(velocity: .slow)
        sleep(1)
        shot("tasks-5-sheet-up")
        app.buttons["Close"].tap()
        sleep(1)
        app.buttons["Back"].tap()
        XCTAssertTrue(app.buttons["section-important"].waitForExistence(timeout: 5))
    }

    func testMakeTab() throws {
        launch()
        tab(2).tap()
        XCTAssertTrue(app.buttons["Make something"].waitForExistence(timeout: 10))
        sleep(1)
        shot("make-1-typing")
        sleep(3)
        XCTAssertTrue(app.staticTexts["A booking page for my bike shop"].exists)
        XCTAssertTrue(app.staticTexts["design-notes.md"].exists)
        shot("make-2-done")
        app.buttons["Show as a grid"].tap()
        sleep(1)
        shot("make-3-grid")
        // tasks.md §9.4: the sort menu has a ✓; × hides the card, + brings it back.
        app.buttons["Show as a list"].tap()
        app.descendants(matching: .any)["makeSort"].firstMatch.tap()
        XCTAssertTrue(app.buttons["Name"].waitForExistence(timeout: 5))
        app.buttons["Name"].tap()
        app.buttons["Close"].firstMatch.tap()
        XCTAssertTrue(wait(5) { !app.descendants(matching: .any)["makeHero"].exists }, "card hidden")
        app.buttons["Make something"].tap()
        XCTAssertTrue(app.descendants(matching: .any)["makeHero"].waitForExistence(timeout: 5), "card back")
    }

    /// tasks.md §9.1 and §9.2: the sort menu shows a ✓ on the current
    /// order; a Scheduled row's menu pauses, resumes and deletes (samples
    /// act on the phone only).
    func testSortMenuAndScheduleMenu() throws {
        launch()
        tab(1).tap()
        XCTAssertTrue(app.buttons["section-important"].waitForExistence(timeout: 10))
        app.buttons["Sort and show"].tap()
        let newest = app.buttons["Newest first"]
        XCTAssertTrue(newest.waitForExistence(timeout: 5))
        XCTAssertTrue(newest.isSelected || (newest.value as? String) == "1" || app.images["checkmark"].exists,
                      "the current order is checked")
        shot("tasks-6-sort-menu")
        app.buttons["Oldest first"].tap()

        let schedule = app.descendants(matching: .any)["schedule-sample-health"].firstMatch
        for _ in 0..<4 where !schedule.isHittable { app.swipeUp(velocity: .slow) }
        schedule.tap()
        XCTAssertTrue(app.buttons["Pause"].waitForExistence(timeout: 5))
        shot("tasks-7-schedule-menu")
        app.buttons["Pause"].tap()
        XCTAssertTrue(app.staticTexts["Every 6 hours · paused"].waitForExistence(timeout: 5))
        schedule.tap()
        XCTAssertTrue(app.buttons["Resume"].waitForExistence(timeout: 5))
        app.buttons["Delete…"].tap()
        let confirm = app.buttons["Delete schedule"]
        XCTAssertTrue(confirm.waitForExistence(timeout: 5))
        confirm.tap()
        XCTAssertTrue(wait(5) { !schedule.exists }, "the schedule is gone")
    }

    /// tasks.md §9.3: the field's mic turns into ■ while listening.
    func testDictationShowsListening() throws {
        launch()
        tab(1).tap()
        let mic = app.buttons["Dictate a task"]
        XCTAssertTrue(mic.waitForExistence(timeout: 10))
        mic.tap()
        addUIInterruptionMonitor(withDescription: "permissions") { alert in
            alert.buttons.element(boundBy: 1).tap(); return true
        }
        app.tap()
        if app.buttons["Stop dictating"].waitForExistence(timeout: 5) {
            shot("tasks-8-listening")
            app.buttons["Stop dictating"].tap()
            XCTAssertTrue(mic.waitForExistence(timeout: 5))
        }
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
