import XCTest

/// The shell (docs/design/navigation.md): the voice row on every screen
/// but the main chat, the sidebar's app card, the access page.
/// SB_VOICE_ROW=1 shows the row without a conversation. The simulator
/// must be paired.
@MainActor
final class NavUITests: XCTestCase {
    func testVoiceRowEverywhereButTheMainChat() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_VOICE_ROW": "1", "SB_TAB": "tasks", "SB_TASKS_DEMO": "1"]
        app.launch()

        // Tasks: the row above the top bar.
        let row = app.buttons["voiceRow"]
        XCTAssertTrue(row.waitForExistence(timeout: 15), "voice row on Tasks")
        XCTAssertTrue(app.buttons["voiceRowMute"].exists)
        XCTAssertTrue(app.buttons["voiceRowEnd"].exists)
        // The top bar sits under it.
        let menu = app.buttons["Channels"].firstMatch
        XCTAssertGreaterThan(menu.frame.minY, row.frame.maxY, "top bar below the row")

        // Sessions: still there.
        app.buttons["Sessions"].firstMatch.tap()
        XCTAssertTrue(row.waitForExistence(timeout: 3), "voice row on Sessions")

        // The pill goes back to the main chat, where the row isn't drawn.
        row.tap()
        XCTAssertTrue(app.buttons["Switchboard"].firstMatch.waitForExistence(timeout: 5), "the logo: main chat")
        XCTAssertTrue(wait(3) { !row.exists }, "no row in the main chat")

        // A channel shows it again; × ends it.
        app.buttons["Tasks"].firstMatch.tap()
        XCTAssertTrue(row.waitForExistence(timeout: 3))
        app.buttons["voiceRowEnd"].tap()
        XCTAssertTrue(wait(3) { !row.exists }, "× ends it")
    }

    /// TN-501: the tab bar is Chat, Tasks and Sessions; SB_TAB=make, the
    /// removed tab's name, opens the main chat.
    func testNoMakeTabAndMakeOpensChat() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_TAB": "make"]
        app.launch()
        XCTAssertTrue(app.buttons["Switchboard"].firstMatch.waitForExistence(timeout: 15), "the logo: main chat")
        XCTAssertTrue(app.buttons["Chat"].firstMatch.exists)
        XCTAssertTrue(app.buttons["Tasks"].firstMatch.exists)
        XCTAssertTrue(app.buttons["Sessions"].firstMatch.exists)
        XCTAssertFalse(app.buttons["Make"].exists, "no Make tab")
    }

    func testReturnToConversationFromEmptyChannel() {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_VOICE_ROW": "1",
                                 "SB_COMPOSER_DEMO": "speaking", "SB_MAIN_DEMO": "turn", "SB_SAMPLE_CHANNELS": "1"]
        app.launch()
        let row = app.buttons["voiceRow"]
        let menu = app.buttons["Channels"].firstMatch
        XCTAssertTrue(menu.waitForExistence(timeout: 15))
        XCTAssertFalse(row.exists, "no row in Everything")

        let question = app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'Which project?'")).firstMatch
        let reply = app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'DedOTP.'")).firstMatch
        XCTAssertTrue(question.waitForExistence(timeout: 5))
        menu.tap()
        let dednets = app.buttons["sidebar-channel-dednets"]
        XCTAssertTrue(dednets.waitForExistence(timeout: 5))
        dednets.tap()
        XCTAssertTrue(app.descendants(matching: .any)["channelHeader"].firstMatch.waitForExistence(timeout: 5)
                      || app.staticTexts["dednets"].firstMatch.exists, "in the channel")
        let empty = app.staticTexts["Nothing here yet."]
        XCTAssertTrue(empty.waitForExistence(timeout: 5))
        XCTAssertTrue(question.waitForNonExistence(timeout: 3))
        XCTAssertFalse(reply.exists)
        let orb = app.descendants(matching: .any)["voiceOrb"].firstMatch
        XCTAssertTrue(orb.waitForNonExistence(timeout: 3))
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        XCTAssertEqual(row.label, "Return to conversation")
        row.tap()
        XCTAssertTrue(question.waitForExistence(timeout: 5))
        XCTAssertTrue(reply.waitForExistence(timeout: 5))
        XCTAssertTrue(orb.waitForExistence(timeout: 3))
        XCTAssertFalse(empty.exists)
        XCTAssertTrue(row.waitForNonExistence(timeout: 3))
    }

    func testSidebarAndAccess() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_SAMPLE_CHANNELS": "1"]
        app.launch()
        let menu = app.buttons["Channels"].firstMatch
        XCTAssertTrue(menu.waitForExistence(timeout: 15))
        menu.tap()
        let dednets = app.buttons["sidebar-channel-dednets"]
        XCTAssertTrue(dednets.waitForExistence(timeout: 5))
        // The app card is pushed to x ≈ 334.
        let dim = app.descendants(matching: .any)["sidebarDim"].firstMatch
        XCTAssertTrue(dim.exists)
        XCTAssertEqual(dim.frame.minX, 334, accuracy: 12, "app card at x 334")
        dednets.tap()
        // The pill is a menu button since chat.md §7.5 (Merge, Stop).
        XCTAssertTrue(app.descendants(matching: .any)["channelHeader"].firstMatch.waitForExistence(timeout: 5)
                      || app.staticTexts["dednets"].firstMatch.exists, "channel pill")

        // Back to Everything, then the access page from the apps glyph.
        menu.tap()
        app.buttons["sidebar-everything"].tap()
        // The card slides back over `motion.panel` (navigation.md §6.1): the
        // top bar's buttons are under the finger once the sidebar has gone.
        XCTAssertTrue(app.buttons["sidebar-everything"].waitForNonExistence(timeout: 3), "the sidebar closes")
        app.buttons["What Switchboard has access to"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["What Switchboard has access to"].waitForExistence(timeout: 5))
        let server = app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH 'Your server'")).firstMatch
        XCTAssertTrue(server.exists, "the paired server row")
        XCTAssertTrue(app.descendants(matching: .any)["access-folders"].exists, "the folders row")
        app.buttons["Back"].tap()
        XCTAssertTrue(wait(3) { !server.exists })
    }

    private func wait(_ seconds: Double, _ ok: () -> Bool) -> Bool {
        let end = Date().addingTimeInterval(seconds)
        while Date() < end {
            if ok() { return true }
            RunLoop.current.run(until: Date().addingTimeInterval(0.1))
        }
        return ok()
    }
}
