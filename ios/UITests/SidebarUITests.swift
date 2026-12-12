import XCTest

/// The sidebar with sample channels (SB_SAMPLE_CHANNELS=1: nothing on the
/// server is created, archived or deleted). The simulator must be paired.
/// SB_SHOT_DIR (TEST_RUNNER_SB_SHOT_DIR) saves screenshots there.
@MainActor
final class SidebarUITests: XCTestCase {
    func testSidebarMenuAndSheets() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_SAMPLE_CHANNELS": "1"]
        app.launch()

        // The menu button, top left in the top bar.
        let menu = app.buttons["line.3.horizontal"].firstMatch
        XCTAssertTrue(menu.waitForExistence(timeout: 15))
        menu.tap()

        let dednets = app.buttons["sidebar-channel-dednets"]
        XCTAssertTrue(dednets.waitForExistence(timeout: 5), "sample channels in the sidebar")
        XCTAssertTrue(app.buttons["sidebar-channel-switchboard"].exists)
        XCTAssertTrue(app.buttons["sidebar-channel-infra"].exists)
        sleep(1)
        shot("1-sidebar")

        // Select dednets: the sidebar closes; open it again to see it chosen.
        dednets.tap()
        sleep(1)
        XCTAssertFalse(app.buttons["sidebar-everything"].exists, "closed on select")
        menu.tap()
        XCTAssertTrue(dednets.waitForExistence(timeout: 5))
        sleep(1)
        shot("2-selected")

        // The long-press menu.
        dednets.press(forDuration: 1.0)
        let instructions = app.buttons["Instructions"]
        XCTAssertTrue(instructions.waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["Customize #dednets"].exists)
        XCTAssertTrue(app.buttons["Archive"].exists)
        XCTAssertTrue(app.buttons["Delete"].exists)
        XCTAssertTrue(app.buttons["Ask Siri"].exists)
        sleep(1)
        shot("3-menu")

        // Instructions: edit and save; the subtitle shows it.
        instructions.tap()
        let text = app.textViews["instructionsText"]
        XCTAssertTrue(text.waitForExistence(timeout: 5))
        sleep(1)
        shot("4-instructions")
        // Tap low in the text area: the cursor goes to the end.
        text.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.9)).tap()
        text.typeText(" now")
        app.buttons["Save"].tap()
        sleep(1)
        XCTAssertTrue(dednets.label.contains("You work on the DedNets project now"), dednets.label)

        // Customize.
        dednets.press(forDuration: 1.0)
        app.buttons["Customize #dednets"].tap()
        XCTAssertTrue(app.textFields["customizeName"].waitForExistence(timeout: 5))
        sleep(1)
        shot("5-customize")
        app.buttons["Cancel"].tap()
        sleep(1)

        // Delete asks first; Cancel keeps the channel.
        app.buttons["sidebar-channel-infra"].press(forDuration: 1.0)
        app.buttons["Delete"].tap()
        XCTAssertTrue(app.alerts.firstMatch.waitForExistence(timeout: 5))
        app.alerts.firstMatch.buttons["Cancel"].tap()
        XCTAssertTrue(app.buttons["sidebar-channel-infra"].exists)

        // Tap the dimmed app: it closes.
        app.otherElements["sidebarDim"].firstMatch.exists
            ? app.otherElements["sidebarDim"].firstMatch.tap()
            : app.coordinate(withNormalizedOffset: CGVector(dx: 0.95, dy: 0.5)).tap()
        sleep(1)
        XCTAssertFalse(dednets.exists, "closed by tapping outside")
    }

    func testAccessSheet() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_SAMPLE_CHANNELS": "1"]
        app.launch()
        XCTAssertTrue(app.buttons["line.3.horizontal"].firstMatch.waitForExistence(timeout: 15))
        // The logo, in the middle of the top bar.
        app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.1)).tap()
        XCTAssertTrue(app.staticTexts["What Switchboard has access to"].waitForExistence(timeout: 5))
        sleep(1)
        shot("6-access")
        app.buttons["Back"].tap()
    }

    private func shot(_ name: String) {
        let png = XCUIScreen.main.screenshot().pngRepresentation
        let a = XCTAttachment(data: png, uniformTypeIdentifier: "public.png")
        a.name = name
        a.lifetime = .keepAlways
        add(a)
        if let dir = ProcessInfo.processInfo.environment["SB_SHOT_DIR"], !dir.isEmpty {
            try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
        }
    }
}
