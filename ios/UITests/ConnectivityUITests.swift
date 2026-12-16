import XCTest

@MainActor
final class ConnectivityUITests: XCTestCase {
    func testUnavailableServerBlocksShell() {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_CHECK_CONNECTION": "1"]
        app.launch()
        let retry = app.buttons["Retry"]
        XCTAssertTrue(retry.waitForExistence(timeout: 10), "Unreachable server must offer Retry")
        XCTAssertFalse(app.buttons["Sessions"].firstMatch.exists)
        XCTAssertTrue(app.staticTexts["127.0.0.1:9"].exists)
        guard retry.exists else { return }
        retry.tap()
        XCTAssertTrue(retry.waitForExistence(timeout: 8))
        XCTAssertFalse(app.buttons["Chat"].firstMatch.exists)
    }
}
