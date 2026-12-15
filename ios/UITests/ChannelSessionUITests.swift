import XCTest

@MainActor
final class ChannelSessionUITests: XCTestCase {
    func testChannelMenuShowsHarnessesForItsMachine() {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_CHANNEL": "demo-idle"]
        app.launch()

        let header = app.descendants(matching: .any)["channelHeader"].firstMatch
        XCTAssertTrue(header.waitForExistence(timeout: 10))
        header.tap()

        let newSession = app.buttons.matching(NSPredicate(
            format: "identifier == %@ OR label == %@", "channelMenuNewSession", "New session"
        )).firstMatch
        XCTAssertTrue(newSession.waitForExistence(timeout: 5))
        newSession.tap()

        XCTAssertTrue(app.navigationBars["New session"].waitForExistence(timeout: 5))
        let codex = app.buttons["channelSessionHarness.codex"]
        let opencode = app.buttons["channelSessionHarness.opencode"]
        let claude = app.buttons["channelSessionHarness.claude"]
        XCTAssertTrue(codex.waitForExistence(timeout: 5))
        XCTAssertTrue(codex.isEnabled)
        XCTAssertTrue(opencode.isEnabled)
        XCTAssertTrue(claude.exists)
        XCTAssertFalse(claude.isEnabled)
        let signInReason = app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", "isn't signed in on this server"))
        XCTAssertTrue(claude.label.contains("isn't signed in on this server") || signInReason.firstMatch.exists)
    }
}
