import XCTest

/// Controls of the new screens that now do something, against the live
/// server. Nothing is archived or sent: Archive runs on a sample page
/// (SB_SAMPLE_SESSIONS=1). The Tasks tab's are in TasksUITests, offline.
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
}
