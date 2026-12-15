import XCTest

@MainActor
final class ChannelSessionUITests: XCTestCase {
    private func openMenu() -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_CHANNEL": "demo-idle"]
        app.launch()

        let header = app.descendants(matching: .any)["channelHeader"].firstMatch
        XCTAssertTrue(header.waitForExistence(timeout: 10))
        header.tap()
        return app
    }

    func testSwitchHarnessDisablesCurrentAndUnavailableChoices() {
        let app = openMenu()
        let action = app.buttons.matching(NSPredicate(
            format: "identifier == %@ OR label == %@", "channelMenuSwitchHarness", "Switch harness"
        )).firstMatch
        XCTAssertTrue(action.waitForExistence(timeout: 5))
        action.tap()
        XCTAssertTrue(app.navigationBars["Switch harness"].waitForExistence(timeout: 5))
        let current = app.buttons["channelSessionHarness.opencode"]
        XCTAssertTrue(current.waitForExistence(timeout: 5))
        XCTAssertFalse(current.isEnabled)
        XCTAssertTrue(current.label.contains("Current") || app.staticTexts["Current"].exists)
        XCTAssertFalse(app.buttons["channelSessionHarness.claude"].isEnabled)
        let codex = app.buttons["channelSessionHarness.codex"]
        XCTAssertTrue(codex.isEnabled)
        XCTAssertEqual(current.frame.height, codex.frame.height, accuracy: 2,
                       "The checkmark should not stretch a single-line harness row.")
        let shot = XCTAttachment(screenshot: app.screenshot())
        shot.lifetime = .keepAlways
        add(shot)
    }

    func testChannelMenuShowsHarnessesForItsMachine() {
        let app = openMenu()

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
