import XCTest

/// The native session page on the sample transcript (SB_SAMPLE_NATIVE=1,
/// session-native.md §9) and the New session sheet (sessions.md §6c).
/// Nothing here writes to the server: the samples stay on the phone.
final class NativeSessionUITests: XCTestCase {
    private func launch(_ extra: [String: String] = [:]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_SAMPLE_SESSIONS": "1", "SB_SAMPLE_NATIVE": "1", "SB_OPEN": "sample-3"]
            .merging(extra) { $1 }
        app.launch()
        XCTAssertTrue(app.staticTexts["sessionTitle"].waitForExistence(timeout: 10))
        return app
    }

    func testRunningPanelAndHelperDetails() {
        let app = launch()
        let running = app.buttons["sessionRunning"]
        XCTAssertTrue(running.waitForExistence(timeout: 5), "“2 running ⌄” while helpers run")
        XCTAssertTrue(app.buttons["sessionStop"].exists, "■ while the agent works")
        running.tap()
        let helper = app.buttons["panelHelper-a1"]
        XCTAssertTrue(helper.waitForExistence(timeout: 5), "the panel lists the helpers")
        helper.tap()
        XCTAssertTrue(app.staticTexts["Details"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["Build New channel sheet"].exists)
        app.buttons["sheet-Back"].tap()
        XCTAssertTrue(helper.waitForExistence(timeout: 5), "back to the list")
        app.buttons["panelRunning"].tap()
        XCTAssertTrue(waitGone(helper), "the panel closes")
    }

    func testToolSheetAndCommandList() {
        let app = launch()
        let tool = app.buttons["tool-t9"]
        XCTAssertTrue(tool.waitForExistence(timeout: 5))
        tool.tap()
        XCTAssertTrue(app.staticTexts["Bash"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["Command"].exists)
        app.buttons["sheet-Close"].tap()
        let group = app.buttons["toolGroup"].firstMatch
        if !group.isHittable { app.swipeDown() }
        XCTAssertTrue(group.waitForExistence(timeout: 5))
        group.tap()
        XCTAssertTrue(app.staticTexts["2 commands"].waitForExistence(timeout: 5))
    }

    func testNewSessionSheet() {
        let app = launch(["SB_SESSION_DEMO": "new"])
        let start = app.buttons["newSessionStart"]
        XCTAssertTrue(start.waitForExistence(timeout: 8))
        XCTAssertFalse(start.isEnabled, "Start waits for a folder")
        XCTAssertTrue(app.buttons["newSessionMachine"].exists, "the sample lists machines")
        app.buttons["newSessionFolder"].tap()
        let row = app.buttons["folder-row-switchboard"]
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        row.tap()
        XCTAssertTrue(start.waitForExistence(timeout: 5))
        XCTAssertTrue(start.isEnabled, "a folder lights Start")
        app.buttons["newSessionCancel"].tap()
    }

    private func waitGone(_ e: XCUIElement, _ seconds: TimeInterval = 5) -> Bool {
        let end = Date().addingTimeInterval(seconds)
        while Date() < end { if !e.exists { return true }; RunLoop.current.run(until: Date().addingTimeInterval(0.2)) }
        return false
    }
}
