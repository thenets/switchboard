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

    /// The bottom bar's buttons, left to right.
    private func tab(_ index: Int) -> XCUIElement {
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
