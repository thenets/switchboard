import XCTest

/// The Sessions tab (TN-499) on sample data (SB_SAMPLE_SESSIONS=1,
/// SB_OFFLINE=1: no server reached): a page under the top bar and over
/// the tab bar, no drawer; Needs you rows name the ask, Running, and
/// Finished folded by day; every row shows its channel. SB_SHOTS: a
/// folder to also write screenshots to.
@MainActor
final class SessionsUITests: XCTestCase {
    func testNewSessionHarness() {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_SAMPLE_SESSIONS": "1", "SB_TAB": "sessions"]
        app.launch()
        XCTAssertTrue(app.buttons["newSession"].waitForExistence(timeout: 15))
        app.buttons["newSession"].tap()
        let row = app.descendants(matching: .any)["newSessionAgent"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        expectation(for: NSPredicate(format: "label CONTAINS 'opencode · demo-model'"), evaluatedWith: row)
        waitForExpectations(timeout: 5)
    }

    func testSessionsIsATabPageWithThreeGroups() throws {
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_SAMPLE_SESSIONS": "1"]
        app.launch()

        let sessions = app.buttons["Sessions"].firstMatch
        XCTAssertTrue(sessions.waitForExistence(timeout: 15))
        sessions.tap()

        // The three groups.
        let any = app.descendants(matching: .any)
        XCTAssertTrue(any["sessions-needsYou"].firstMatch.waitForExistence(timeout: 10), "Needs you")
        XCTAssertTrue(any["sessions-running"].firstMatch.exists, "Running")
        let finished = app.buttons["sessions-finished"]
        XCTAssertTrue(finished.exists, "Finished")

        // The chrome stays: the top bar's menu at the top, the tab bar at the
        // bottom with Chat still in it. No drawer: no Close button.
        let menu = app.buttons["Channels"].firstMatch
        XCTAssertTrue(menu.exists, "top bar")
        XCTAssertLessThan(menu.frame.minY, 140, "top bar at the top")
        XCTAssertTrue(app.staticTexts["Sessions"].firstMatch.exists, "the top bar's title")
        let chat = app.buttons["Chat"].firstMatch
        XCTAssertTrue(chat.exists && chat.isHittable, "tab bar")
        XCTAssertGreaterThan(chat.frame.minY, app.frame.height - 140, "tab bar at the bottom")
        XCTAssertFalse(app.buttons["Close"].exists, "no drawer")

        // Needs you rows say what they need; each row has its channel.
        let edit = app.buttons["session-sample-1"]
        XCTAssertTrue(edit.exists)
        XCTAssertTrue(edit.label.contains("Approve a file change"), edit.label)
        XCTAssertTrue(edit.label.contains("dednets"), edit.label)
        XCTAssertTrue(app.buttons["session-sample-2"].label.contains("Answer a question"))
        XCTAssertTrue(app.buttons["session-sample-2"].label.contains("Everything"))
        XCTAssertTrue(app.buttons["session-sample-3"].label.contains("Approve starting this session"))
        XCTAssertFalse(app.staticTexts["Your turn"].exists)
        // Running.
        XCTAssertTrue(app.buttons["session-sample-4"].label.contains("Working"))
        XCTAssertTrue(app.buttons["session-sample-4"].label.contains("switchboard"))
        // Above the tab bar, not under it: the first rows are hittable.
        XCTAssertLessThan(edit.frame.maxY, chat.frame.minY)
        shot(app, "sessions-1-tab")

        // Finished: folded, then by day.
        XCTAssertFalse(app.buttons["session-sample-6"].exists, "Finished is folded")
        finished.tap()
        let today = any["sessions-day-Today"].firstMatch
        XCTAssertTrue(today.waitForExistence(timeout: 5))
        app.swipeUp(velocity: .slow)
        XCTAssertTrue(app.buttons["session-sample-6"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["session-sample-6"].label.contains("Finished"))
        XCTAssertTrue(any["sessions-day-Yesterday"].firstMatch.exists)
        // The chrome is still there after scrolling.
        XCTAssertTrue(menu.exists)
        shot(app, "sessions-2-finished")

        // A row opens its session's page; back returns to the tab.
        app.buttons["session-sample-6"].tap()
        XCTAssertTrue(app.staticTexts["sessionTitle"].waitForExistence(timeout: 5))
        app.buttons["Back"].firstMatch.tap()
        XCTAssertTrue(finished.waitForExistence(timeout: 5))

        // Back to Chat from the tab bar.
        chat.tap()
        XCTAssertTrue(app.buttons["Switchboard"].firstMatch.waitForExistence(timeout: 5), "the main chat")
    }

    private func shot(_ app: XCUIApplication, _ name: String) {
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
