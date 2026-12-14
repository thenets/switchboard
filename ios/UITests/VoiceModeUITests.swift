import XCTest

/// Voice mode in the chat's input bar (Composer) on the paired test server.
/// SB_CALL_SAY drives the conversation silently against the paired test server.
@MainActor
final class VoiceModeUITests: XCTestCase {
    func testTalkingStaysInTheChat() throws {
        guard let main = ProcessInfo.processInfo.environment["SB_MAIN"], !main.isEmpty else {
            throw XCTSkip("set SB_MAIN to the main session on the paired test server")
        }
        let app = XCUIApplication()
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
        XCTAssertTrue(app.buttons["End voice conversation"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["Mute"].waitForExistence(timeout: 5))
        XCTAssertFalse(start.exists)
        XCTAssertFalse(app.buttons["End call"].exists, "no call screen")

        // His words fill the field as he speaks, with the orb listening.
        let field = app.staticTexts["voiceField"]
        XCTAssertTrue(wait(10) { field.label.hasPrefix("In one short") && field.label != question },
                      "words arrive one by one: \(field.label)")
        XCTAssertEqual(orb.label, "Listening")
        shot("v2-listening")

        // The main session processes the turn before the script ends the call.
        XCTAssertTrue(wait(20) { orb.exists && ["Working", "Replying"].contains(orb.label) },
                      "its turn: \(orb.label)")
        shot("v3-thinking")

        // "end call" restores the normal composer.
        XCTAssertTrue(start.waitForExistence(timeout: 120), "back to the normal input after \"end call\"")
        XCTAssertFalse(orb.exists)
        shot("v4-ended")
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

    /// A channel has its own voice button.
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

    func testVoiceTurnStaysInItsChannel() throws {
        guard let channel = ProcessInfo.processInfo.environment["SB_VOICE_CHANNEL"], !channel.isEmpty else {
            throw XCTSkip("set SB_VOICE_CHANNEL to an echo channel on the paired test server")
        }
        continueAfterFailure = false
        let app = XCUIApplication()
        let question = "Which project gets voice check \(UUID().uuidString)?"
        app.launchEnvironment = ["SB_CHANNEL": channel, "SB_CALL_SAY": question]
        app.launch()

        let header = app.descendants(matching: .any)["channelHeader"].firstMatch
        XCTAssertTrue(header.waitForExistence(timeout: 15))
        let start = app.buttons["Start voice conversation"]
        XCTAssertTrue(start.waitForExistence(timeout: 5))
        start.tap()
        let orb = app.descendants(matching: .any)["voiceOrb"]
        XCTAssertTrue(orb.waitForExistence(timeout: 10))
        XCTAssertEqual(orb.value as? String, "Talking to #\(channel)")
        XCTAssertTrue(header.exists)

        let reply = app.staticTexts.containing(NSPredicate(format: "label BEGINSWITH[c] 'echo:' AND label CONTAINS %@", question)).firstMatch
        XCTAssertTrue(reply.waitForExistence(timeout: 30), "the channel displays its reply to the voice turn")
        XCTAssertTrue(header.exists)

        app.buttons["Sessions"].firstMatch.tap()
        let voiceRow = app.buttons["voiceRow"]
        XCTAssertTrue(voiceRow.waitForExistence(timeout: 5))
        XCTAssertEqual(voiceRow.label, "Talking to #\(channel)")
        voiceRow.tap()
        XCTAssertTrue(orb.waitForExistence(timeout: 5), "returns to the channel conversation")
        XCTAssertTrue(header.exists)
        app.buttons["End voice conversation"].tap()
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
