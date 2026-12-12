import XCTest

/// Voice mode in the chat's input bar (Composer), against the live server.
/// The ear is scripted (SB_CALL_SAY: no speech recognition in the
/// Simulator); everything else is real, so it asks the live main session
/// one question.
@MainActor
final class VoiceModeUITests: XCTestCase {
    func testTalkingStaysInTheChat() throws {
        let app = XCUIApplication()
        let main = ProcessInfo.processInfo.environment["SB_MAIN"].flatMap { $0.isEmpty ? nil : $0 } ?? "s58c0f3"
        let question = "In one short sentence, how many workers are running right now?"
        // The Everything chat: its composer talks to the main session.
        app.launchEnvironment = ["SB_MAIN": main, "SB_CALL_SAY": "\(question)|end call"]
        app.launch()

        // The white round button right of the field starts it; no call screen.
        let start = app.buttons["Start voice conversation"]
        XCTAssertTrue(start.waitForExistence(timeout: 15))
        XCTAssertTrue(app.buttons["Dictate"].exists, "the mic for dictation sits beside it")
        shot("v1-idle")
        start.tap()

        // The orb rises above the input; the bar becomes + field · mic · ×.
        let orb = app.descendants(matching: .any)["voiceOrb"]
        XCTAssertTrue(orb.waitForExistence(timeout: 5), "the orb above the input")
        XCTAssertTrue(app.buttons["End voice conversation"].exists)
        XCTAssertTrue(app.buttons["Mute"].exists)
        XCTAssertFalse(start.exists)
        XCTAssertFalse(app.buttons["End call"].exists, "no call screen")

        // His words fill the field as he speaks, with the orb listening.
        let field = app.staticTexts["voiceField"]
        XCTAssertTrue(wait(10) { field.label.hasPrefix("In one short") && field.label != question },
                      "words arrive one by one: \(field.label)")
        XCTAssertEqual(orb.label, "Listening")
        shot("v2-listening")

        // Sent: the main session thinks, then reads its answer.
        XCTAssertTrue(wait(20) { ["Thinking", "Speaking"].contains(orb.label) || !orb.exists },
                      "its turn: \(orb.label)")
        shot("v3-thinking")

        // "end call" ends it: back to the normal input, with the ended row.
        XCTAssertTrue(start.waitForExistence(timeout: 120), "back to the normal input after \"end call\"")
        XCTAssertFalse(orb.exists)
        let ended = app.staticTexts["Conversation ended"]
        XCTAssertTrue(ended.waitForExistence(timeout: 5), "Conversation ended · Ns")
        shot("v4-ended")
        app.buttons["Dismiss"].tap()
        XCTAssertTrue(wait(3) { !ended.exists })
    }

    /// The + opens "Add to chat"; typing turns the round button into send.
    func testPlusAndTyping() throws {
        let app = XCUIApplication()
        app.launch()
        let field = app.descendants(matching: .any)["composerField"].firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 15))
        XCTAssertTrue(app.buttons["Start voice conversation"].exists)
        field.tap()
        field.typeText("hello")
        XCTAssertTrue(app.buttons["Send"].waitForExistence(timeout: 3), "a send arrow when there is text")
        XCTAssertFalse(app.buttons["Start voice conversation"].exists)
        shot("t1-typing")

        app.buttons["Add to chat"].tap()
        XCTAssertTrue(app.staticTexts["Add to chat"].waitForExistence(timeout: 3))
        for row in ["Camera", "Add files", "Plugins", "Skills", "New session"] {
            XCTAssertTrue(app.staticTexts[row].exists, row)
        }
        // The photo strip says "Loading…" first, then shows the photos.
        XCTAssertTrue(wait(3) { !app.staticTexts["Loading…"].exists }, "the strip loads")
        shot("t2-add")
        app.buttons["Close"].tap()
        XCTAssertTrue(wait(3) { !app.staticTexts["Add to chat"].exists })
    }

    /// A channel's composer has the voice button too (composer.md §1,
    /// 133–144 s); it talks to the main session.
    func testChannelComposerCanTalk() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_CHANNEL": "*"]
        app.launch()
        let field = app.descendants(matching: .any)["composerField"].firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 15))
        XCTAssertTrue(app.buttons["Start voice conversation"].waitForExistence(timeout: 5),
                      "the voice button in a channel's composer")
        XCTAssertTrue(app.buttons["Dictate"].exists)
        shot("c1-channel-composer")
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
