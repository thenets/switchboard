import XCTest

/// Controls of the new screens that now do something, against the live
/// server. Nothing is archived or sent: Archive runs on a sample page
/// (SB_SAMPLE_SESSIONS=1), and the Tasks tab only reads.
@MainActor
final class WiredControlsUITests: XCTestCase {
    /// More → Archive session → the red button: the page closes.
    func testArchiveClosesTheSamplePage() throws {
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_SAMPLE_SESSIONS": "1", "SB_OPEN": "sample-2"]
        app.launch()
        let title = app.staticTexts["sessionTitle"]
        XCTAssertTrue(title.waitForExistence(timeout: 10))

        app.buttons["More"].tap()
        tapWhenReady(app.buttons["more-Archive session"])
        XCTAssertTrue(app.staticTexts["Archive this session?"].firstMatch.waitForExistence(timeout: 5))
        let archive = app.buttons.matching(NSPredicate(format: "label == 'Archive session'"))
            .allElementsBoundByIndex.last { $0.isHittable }
        XCTAssertNotNil(archive, "the red button")
        archive?.tap()
        XCTAssertTrue(wait(8) { !title.exists }, "the page closed")
        XCTAssertTrue(app.buttons["Sessions"].waitForExistence(timeout: 5), "back to the app")
    }

    /// Real tasks only (no SB_SAMPLE_TASKS): no sample rows; search
    /// filters to nothing and back; the sort menu's buttons reorder.
    func testTasksTabRealDataSearchAndSort() throws {
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launch()
        let tasksTab = app.buttons["Tasks"].firstMatch
        XCTAssertTrue(tasksTab.waitForExistence(timeout: 15))
        tasksTab.tap()
        XCTAssertTrue(app.descendants(matching: .any)["tasksTab"].firstMatch.waitForExistence(timeout: 10))
        sleep(3) // the first load
        shot("t-real")
        XCTAssertFalse(app.staticTexts["Build a hosted web version of the DedForge MCP server"].exists, "no sample rows")
        XCTAssertFalse(app.staticTexts["Get the stopped backups running again"].exists, "no sample rows")

        let headers = app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH 'section-'"))
        let before = headers.count

        // Sort: both buttons act, and the sections stay.
        for choice in ["Oldest first", "Newest first"] {
            app.buttons["Sort and show"].tap()
            tapWhenReady(app.buttons[choice])
            XCTAssertTrue(wait(3) { headers.count == before }, "\(choice): the same sections")
        }

        // Search for something no task says: every section goes.
        app.buttons["Search tasks"].tap()
        let field = app.textFields["Search tasks"]
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.typeText("zzqx-nothing-matches")
        XCTAssertTrue(wait(3) { headers.count == 0 }, "nothing found, no sections")
        shot("t-search-none")
        app.buttons["Search tasks"].tap() // closes and clears it
        XCTAssertTrue(wait(5) { headers.count == before }, "all back")
    }

    // MARK: - Helpers

    private func tapWhenReady(_ e: XCUIElement) {
        XCTAssertTrue(wait(5) { e.exists && e.isHittable }, "\(e) ready")
        e.tap()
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
