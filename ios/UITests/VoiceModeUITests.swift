import XCTest

/// Voice mode in the main session's chat, against the live server. The
/// ear is scripted (SB_CALL_SAY: no speech recognition in the Simulator);
/// everything else is real, so it asks the live main session one question.
@MainActor
final class VoiceModeUITests: XCTestCase {
    func testTalkingStaysInTheChat() throws {
        let app = XCUIApplication()
        let main = ProcessInfo.processInfo.environment["SB_MAIN"].flatMap { $0.isEmpty ? nil : $0 } ?? "s58c0f3"
        let question = "In one short sentence, how many workers are running right now?"
        app.launchEnvironment = ["SB_OPEN": main, "SB_CALL_SAY": "\(question)|end call"]
        app.launch()

        // The round button right of the field starts it; no call screen.
        let start = app.buttons["Start voice conversation"]
        XCTAssertTrue(start.waitForExistence(timeout: 15))
        shot("v1-idle")
        start.tap()
        let status = app.staticTexts["voiceStatus"]
        XCTAssertTrue(status.waitForExistence(timeout: 5), "voice bar in the input area")
        XCTAssertTrue(app.navigationBars.firstMatch.exists, "still the chat, not a call screen")
        XCTAssertFalse(app.buttons["End call"].exists)

        // His words fill the field as he speaks, with "Listening" above.
        let field = app.staticTexts["voiceField"]
        XCTAssertTrue(wait(10) { field.label.hasPrefix("In one short") && field.label != question },
                      "words arrive one by one: \(field.label)")
        XCTAssertEqual(status.label, "Listening")
        shot("v2-listening")

        // Sent: it shows in the chat as his message, and the main session thinks.
        let bubble = app.staticTexts[question]
        XCTAssertTrue(bubble.waitForExistence(timeout: 15), "his words in the chat")
        XCTAssertTrue(wait(15) { ["Sending", "Thinking…", "Reading the answer"].contains(status.label) || !status.exists })
        shot("v3-thinking")

        // The answer lands in the chat; "end call" then ends voice mode.
        XCTAssertTrue(start.waitForExistence(timeout: 120), "back to the normal input after \"end call\"")
        XCTAssertFalse(status.exists)
        shot("v4-done")
    }

    private func wait(_ seconds: Double, _ ok: () -> Bool) -> Bool {
        let end = Date().addingTimeInterval(seconds)
        while Date() < end {
            if ok() { return true }
            RunLoop.current.run(until: Date().addingTimeInterval(0.1))
        }
        return ok()
    }

    private func shot(_ name: String) {
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }
}
