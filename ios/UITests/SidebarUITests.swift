import XCTest

/// The sidebar with sample channels (SB_SAMPLE_CHANNELS=1: nothing on the
/// server is created, archived or deleted). The simulator must be paired.
/// SB_SHOT_DIR (TEST_RUNNER_SB_SHOT_DIR) saves screenshots there.
@MainActor
final class SidebarUITests: XCTestCase {
    func testChannelWorker() {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_SAMPLE_CHANNELS": "1", "SB_OFFLINE": "1"]
        app.launch()
        let menu = app.buttons["Channels"].firstMatch
        XCTAssertTrue(menu.waitForExistence(timeout: 15))
        menu.tap()
        let row = app.buttons["sidebar-channel-dednets"]
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        XCTAssertTrue(row.label.contains("This server"))
        XCTAssertFalse(app.staticTexts["One active session per channel"].exists)
        row.tap()
        let worker = app.descendants(matching: .any)["channelWorker"].firstMatch
        XCTAssertTrue(worker.waitForExistence(timeout: 5))
        XCTAssertEqual(worker.label, "This server")
        XCTAssertEqual(worker.value as? String, "opencode")
    }

    /// Swiping from the left edge toward the centre opens the sidebar; a
    /// short swipe springs back closed.
    func testEdgeSwipeOpensSidebar() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_SAMPLE_CHANNELS": "1"]
        app.launch()
        XCTAssertTrue(app.buttons["Channels"].firstMatch.waitForExistence(timeout: 15))
        let dednets = app.buttons["sidebar-channel-dednets"]
        XCTAssertFalse(dednets.isHittable, "starts closed")

        let edge = app.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: 0.5)).withOffset(CGVector(dx: 4, dy: 0))
        // A short, slow swipe (a flick would open it): stays closed.
        edge.press(forDuration: 0.05, thenDragTo: edge.withOffset(CGVector(dx: 40, dy: 0)),
                   withVelocity: XCUIGestureVelocity(60), thenHoldForDuration: 0.4)
        sleep(1)
        XCTAssertFalse(dednets.isHittable, "a short swipe springs back")

        edge.press(forDuration: 0.05, thenDragTo: edge.withOffset(CGVector(dx: 240, dy: 0)))
        XCTAssertTrue(dednets.waitForExistence(timeout: 5))
        sleep(1)
        XCTAssertTrue(dednets.isHittable, "the edge swipe opened the sidebar")
        shot("0-edge-swipe")
    }

    func testSidebarMenuAndSheets() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_SAMPLE_CHANNELS": "1"]
        app.launch()

        // The menu button, top left in the top bar.
        let menu = app.buttons["Channels"].firstMatch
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
        app.launchEnvironment = ["SB_SAMPLE_CHANNELS": "1", "SB_OFFLINE": "1"]
        app.launch()
        XCTAssertTrue(app.buttons["Channels"].firstMatch.waitForExistence(timeout: 15))
        // The logo, in the middle of the top bar.
        app.buttons["Switchboard"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["What Switchboard has access to"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.switches["callHostSpeech"].firstMatch.waitForExistence(timeout: 5))
        XCTAssertTrue(app.switches["hostRecognition"].firstMatch.waitForExistence(timeout: 5))
        sleep(1)
        shot("6-access")
        let microphone = app.buttons["microphoneInput"].firstMatch
        XCTAssertTrue(microphone.waitForExistence(timeout: 5))
        microphone.tap()
        let phone = app.buttons["iPhone microphone"].firstMatch
        XCTAssertTrue(phone.waitForExistence(timeout: 5))
        shot("6-microphone")
        phone.tap()
        XCTAssertTrue(microphone.label.contains("iPhone microphone"))
        microphone.tap()
        app.buttons["Automatic"].firstMatch.tap()
        app.buttons["Back"].tap()
    }

    func testCallMicrophoneMenu() {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_COMPOSER_DEMO": "speaking",
                                 "SB_MAIN_DEMO": "turn", "SB_SAMPLE_CHANNELS": "1"]
        app.launch()
        let mic = app.buttons["Mute"].firstMatch
        XCTAssertTrue(mic.waitForExistence(timeout: 15))
        mic.press(forDuration: 1)
        let input = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Microphone'")).firstMatch
        XCTAssertTrue(input.waitForExistence(timeout: 5))
        input.tap()
        XCTAssertTrue(app.buttons["iPhone microphone"].firstMatch.waitForExistence(timeout: 5))
        app.buttons["Automatic"].firstMatch.tap()
    }

    func testAccessLoadsStagedServerUpdate() throws {
        let env = ProcessInfo.processInfo.environment
        guard let pairing = env["SB_PAIR_LINK"], !pairing.isEmpty,
              let version = env["SB_EXPECTED_RELEASE"], !version.isEmpty else {
            throw XCTSkip("set SB_PAIR_LINK and SB_EXPECTED_RELEASE for an owner-paired server with a staged update")
        }

        let app = XCUIApplication()
        app.launchEnvironment = ["SB_PAIR": pairing, "SB_SAMPLE_CHANNELS": "1"]
        app.launch()

        let access = app.buttons["Switchboard"].firstMatch
        XCTAssertTrue(access.waitForExistence(timeout: 20))
        access.tap()

        let server = app.staticTexts["update-server"]
        guard server.waitForExistence(timeout: 20) else {
            return XCTFail("Access never loaded the server update status")
        }
        XCTAssertTrue(app.staticTexts["update-available"].label.contains(version))
        XCTAssertTrue(app.buttons["update-apply"].exists)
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
