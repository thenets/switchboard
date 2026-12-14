import XCTest

/// The floating "needs you" cards over the main chat, in the real app,
/// against the live server (the simulator must be paired; two or more of
/// the main session's workers running).
@MainActor
final class FloatingUITests: XCTestCase {
    /// The terminal page's own button: it is showing.
    private func terminal(_ app: XCUIApplication) -> XCUIElement { app.buttons["Type into the terminal"].firstMatch }

    func testCardMovesShufflesTucksAndOpens() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_FLOAT_RESET": "1"]
        app.launch()

        let card = app.otherElements["floatCard"]
        XCTAssertTrue(card.waitForExistence(timeout: 15), "no floating card")
        let title = app.staticTexts["floatTitle"]
        XCTAssertTrue(title.waitForExistence(timeout: 5))
        let screen = app.frame
        XCTAssertGreaterThan(card.frame.midX, screen.midX, "starts on the right")
        shot("1-card")

        // 1. Drag from the middle of the card (its screen), let go left of
        // center: it moves, does not open, and snaps to the left edge.
        card.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
            .press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.35, dy: 0.55)),
                   withVelocity: .slow, thenHoldForDuration: 0.2)
        sleep(1)
        XCTAssertFalse(terminal(app).exists, "a drag must never open the terminal")
        XCTAssertEqual(card.frame.minX, 16, accuracy: 4, "snapped to the left edge")
        XCTAssertEqual(card.frame.midY, screen.height * 0.55, accuracy: 30)
        shot("2-moved")
        // And from the middle again to the right of center: the right edge.
        card.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
            .press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.6, dy: 0.45)),
                   withVelocity: .slow, thenHoldForDuration: 0.2)
        sleep(1)
        XCTAssertFalse(terminal(app).exists, "a drag must never open the terminal")
        XCTAssertEqual(card.frame.maxX, screen.maxX - 16, accuracy: 4, "snapped to the right edge")

        // 2. The arrows: halfway down each side, with a finger-sized target.
        let next = app.buttons["Next worker"].firstMatch, prev = app.buttons["Previous worker"].firstMatch
        XCTAssertEqual(next.frame.midY, card.frame.midY, accuracy: 6, "next arrow at the vertical center")
        XCTAssertEqual(prev.frame.midY, card.frame.midY, accuracy: 6, "previous arrow at the vertical center")
        XCTAssertGreaterThan(next.frame.midX, card.frame.maxX - 40, "next arrow on the right side")
        XCTAssertLessThan(prev.frame.midX, card.frame.minX + 40, "previous arrow on the left side")
        XCTAssertGreaterThanOrEqual(next.frame.width, 44)
        XCTAssertGreaterThanOrEqual(next.frame.height, 44)
        let first = title.label
        next.tap()
        sleep(1)
        XCTAssertNotEqual(title.label, first, "flipped to another worker")
        shot("3-flipped")
        prev.tap()
        sleep(1)
        XCTAssertEqual(title.label, first, "and back")

        // 3. Push it into the right side: only a strip shows.
        card.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.08))
            .press(forDuration: 0.1, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.99, dy: 0.4)),
                   withVelocity: .fast, thenHoldForDuration: 0)
        let strip = app.buttons["floatStrip"].exists ? app.buttons["floatStrip"] : app.otherElements["floatStrip"]
        XCTAssertTrue(strip.waitForExistence(timeout: 5), "tucked strip")
        sleep(1)
        XCTAssertGreaterThan(card.frame.minX, screen.maxX - 40, "only the strip on screen")
        shot("4-tucked")

        // Tap the strip: it comes back.
        strip.tap()
        sleep(1)
        XCTAssertLessThanOrEqual(card.frame.maxX, screen.maxX, "back on screen")
        shot("5-back")

        // 4. Hold the card: it opens enlarged in the middle; Close puts it back.
        card.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).press(forDuration: 0.8)
        let large = app.otherElements["needsYouLarge"].firstMatch
        XCTAssertTrue(large.waitForExistence(timeout: 5), "enlarged card")
        sleep(1)
        XCTAssertEqual(large.frame.midX, screen.midX, accuracy: 4, "in the middle")
        XCTAssertGreaterThan(large.frame.width, 240)
        shot("6-enlarged")
        app.buttons["Close"].firstMatch.tap()
        sleep(1)
        XCTAssertFalse(large.exists, "closed")
        XCTAssertFalse(terminal(app).exists, "holding does not open the terminal")

        // 5. Tap the card: the session's page zooms out of it (chat.md §6.6).
        card.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).tap()
        XCTAssertTrue(app.staticTexts["sessionTitle"].firstMatch.waitForExistence(timeout: 5)
                      || app.textFields["sessionField"].firstMatch.waitForExistence(timeout: 5), "session page")
        XCTAssertFalse(terminal(app).exists, "the card opens the session page, not the terminal")
        sleep(2)
        shot("7-session")
    }

    /// The worker terminal page: fits the screen, scrolls, takes typing.
    /// Types into scratch's input box and deletes it again (no Enter).
    func testTerminalScrollsAndTakesTyping() throws {
        let env = ProcessInfo.processInfo.environment
        guard let worker = [env["SB_WORKER"], env["SB_SCRATCH"]].compactMap({ $0 }).first(where: { !$0.isEmpty }) else {
            throw XCTSkip("set SB_WORKER to a live scratch terminal on the paired test server")
        }
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OPEN": "\(worker):terminal"]
        app.launch()
        XCTAssertTrue(terminal(app).waitForExistence(timeout: 10), "terminal page")
        sleep(5) // sized, re-rendered, read
        shot("t1-fitted")
        let before = visibleText(app)
        XCTAssertFalse(before.isEmpty, "screen text")

        // The keyboard: the terminal re-fits above it (fewer rows).
        let type = terminal(app)
        XCTAssertTrue(type.isEnabled, "the scratch terminal must still be running")
        type.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5), "keyboard up")
        XCTAssertTrue(app.buttons["Escape"].firstMatch.exists, "key bar")
        sleep(5)
        let above = visibleText(app)
        XCTAssertLessThan(above.split(separator: "\n").count, before.split(separator: "\n").count, "fewer rows above the keyboard")
        shot("t2-keyboard")

        // Swipe down: older lines come into view; swipe up: back.
        app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.2))
            .press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)))
        sleep(2)
        XCTAssertNotEqual(visibleText(app), above, "scrolled to older lines")
        shot("t3-scrolled")
        for _ in 0..<3 {
            app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
                .press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.15)))
        }
        sleep(2)

        // Type, see it on the terminal, delete it (no Enter). A word no
        // screen shows already ("hello" is in scratch's own files).
        app.typeText("zqxjv")
        sleep(2)
        XCTAssertTrue(visibleText(app).contains("zqxjv"), "typed text on the terminal")
        shot("t4-typed")
        app.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 5))
        sleep(2)
        XCTAssertFalse(visibleText(app).contains("zqxjv"), "deleted again")
        app.buttons["Hide the keyboard"].firstMatch.tap()
        sleep(1)
    }

    /// × on the card tucks it into the strip; the strip brings it back.
    func testCloseTucksIntoTheStrip() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_FLOAT_RESET": "1"]
        app.launch()
        let card = app.otherElements["floatCard"]
        XCTAssertTrue(card.waitForExistence(timeout: 15), "no floating card")
        sleep(2)
        shot("c1-chat")
        app.buttons["Tuck the workers away"].firstMatch.tap()
        let strip = app.buttons["floatStrip"].exists ? app.buttons["floatStrip"] : app.otherElements["floatStrip"]
        XCTAssertTrue(strip.waitForExistence(timeout: 5), "tucked strip")
        sleep(1)
        XCTAssertGreaterThan(card.frame.minX, app.frame.maxX - 40, "only the strip on screen")
        shot("c2-tucked")
        strip.tap()
        sleep(1)
        XCTAssertEqual(card.frame.maxX, app.frame.maxX - 16, accuracy: 4, "back at the right edge")
    }

    /// A channel's chat (sample tasks: SB_CHANNEL=demo): the header pill,
    /// "Needs input" rows and quick replies. Nothing is sent.
    func testChannelChat() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_CHANNEL": "demo", "SB_FLOAT_RESET": "1"]
        app.launch()
        XCTAssertTrue(app.otherElements["channelHeader"].firstMatch.waitForExistence(timeout: 10)
                      || app.staticTexts["dednets"].firstMatch.exists, "channel header")
        XCTAssertTrue(app.buttons["needsRow"].firstMatch.waitForExistence(timeout: 10), "needs input row")
        XCTAssertTrue(app.buttons["sentRow"].firstMatch.exists, "sent to row")
        XCTAssertTrue(app.buttons["quickReply-Allow"].firstMatch.exists, "quick replies")
        sleep(2)
        shot("ch1-channel")
    }

    /// Sample sessions (SB_SAMPLE_FLOAT=1, nothing sent): the orange
    /// needs-you card in front, ‹ › shuffle to the dark working card with
    /// its run time, ■ and the count badge; ■ asks before it stops.
    func testWorkingCardShuffleAndStop() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_CHANNEL": "demo", "SB_SAMPLE_FLOAT": "1", "SB_FLOAT_RESET": "1"]
        app.launch()
        let card = app.otherElements["floatCard"]
        XCTAssertTrue(card.waitForExistence(timeout: 15), "no floating card")
        XCTAssertEqual(card.frame.maxX, app.frame.maxX - 16, accuracy: 4, "at marginScreen")
        XCTAssertEqual(card.frame.width, 144, accuracy: 2)
        XCTAssertFalse(app.buttons["floatStop"].exists, "the needs-you card has no stop")
        app.buttons["Next worker"].firstMatch.tap()
        sleep(1)
        XCTAssertTrue(app.buttons["floatStop"].firstMatch.waitForExistence(timeout: 3), "working card's stop")
        XCTAssertTrue(app.staticTexts["floatStatus"].firstMatch.label.hasPrefix("Working"), "run time line")
        XCTAssertTrue(app.staticTexts["floatBadge"].firstMatch.exists || app.otherElements["floatBadge"].firstMatch.exists,
                      "count of the sessions that need you")
        shot("w1-working")
        app.buttons["floatStop"].firstMatch.tap()
        XCTAssertTrue(app.buttons["confirmStop"].firstMatch.waitForExistence(timeout: 3), "asks before stopping")
        shot("w2-confirm")
        app.buttons["confirmStop"].firstMatch.tap()
    }

    /// The channel's sent row opens message Details, not the session.
    func testSentRowOpensMessageDetails() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_CHANNEL": "demo", "SB_FLOAT_RESET": "1"]
        app.launch()
        let sent = app.buttons["sentRow"].firstMatch
        XCTAssertTrue(sent.waitForExistence(timeout: 10), "sent row")
        sent.tap()
        XCTAssertTrue(app.buttons["openSession"].firstMatch.waitForExistence(timeout: 5), "message Details sheet")
        XCTAssertTrue(app.staticTexts["Details"].firstMatch.exists)
        shot("d1-details")
    }

    private func visibleText(_ app: XCUIApplication) -> String {
        app.staticTexts.allElementsBoundByIndex.filter { $0.isHittable || $0.frame.minY > 80 }.map(\.label).joined(separator: "\n")
    }

    private func shot(_ name: String) {
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }
}
