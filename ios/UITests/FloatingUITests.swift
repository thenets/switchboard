import XCTest

/// The floating worker cards in the real app, against the live server
/// (the simulator must be paired; two or more workers running).
@MainActor
final class FloatingUITests: XCTestCase {
    func testCardMovesShufflesTucksAndOpens() throws {
        let app = XCUIApplication()
        let main = ProcessInfo.processInfo.environment["SB_MAIN"].flatMap { $0.isEmpty ? nil : $0 } ?? "sdc42e0"
        app.launchEnvironment = ["SB_OPEN": main, "SB_FLOAT_RESET": "1"]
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
        XCTAssertFalse(app.buttons["Chat"].exists, "a drag must never open the terminal")
        XCTAssertEqual(card.frame.minX, 8, accuracy: 4, "snapped to the left edge")
        XCTAssertEqual(card.frame.midY, screen.height * 0.55, accuracy: 30)
        shot("2-moved")
        // And from the middle again to the right of center: the right edge.
        card.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
            .press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.6, dy: 0.45)),
                   withVelocity: .slow, thenHoldForDuration: 0.2)
        sleep(1)
        XCTAssertFalse(app.buttons["Chat"].exists, "a drag must never open the terminal")
        XCTAssertEqual(card.frame.maxX, screen.maxX - 8, accuracy: 4, "snapped to the right edge")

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

        // 4. Tap the card: the worker's terminal opens, sized to the phone.
        card.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).tap()
        XCTAssertTrue(app.buttons["Chat"].firstMatch.waitForExistence(timeout: 5), "terminal page")
        sleep(4)
        shot("6-terminal")
    }

    /// The worker terminal page: fits the screen, scrolls, takes typing.
    /// Types into scratch's input box and deletes it again (no Enter).
    func testTerminalScrollsAndTakesTyping() throws {
        let app = XCUIApplication()
        let main = ProcessInfo.processInfo.environment["SB_MAIN"].flatMap { $0.isEmpty ? nil : $0 } ?? "sdc42e0"
        let worker = ProcessInfo.processInfo.environment["SB_WORKER"].flatMap { $0.isEmpty ? nil : $0 } ?? "s994f1c"
        app.launchEnvironment = ["SB_OPEN": "\(main),\(worker):terminal"]
        app.launch()
        XCTAssertTrue(app.buttons["Chat"].firstMatch.waitForExistence(timeout: 10), "terminal page")
        sleep(5) // sized, re-rendered, read
        shot("t1-fitted")
        let before = visibleText(app)
        XCTAssertFalse(before.isEmpty, "screen text")

        // The keyboard: the terminal re-fits above it (fewer rows).
        app.buttons["Type into the terminal"].firstMatch.tap()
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

        // Type, see it on the terminal, delete it (no Enter).
        app.typeText("hello")
        sleep(2)
        XCTAssertTrue(visibleText(app).contains("hello"), "typed text on the terminal")
        shot("t4-typed")
        app.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 5))
        sleep(2)
        XCTAssertFalse(visibleText(app).contains("hello"), "deleted again")
        app.buttons["Hide the keyboard"].firstMatch.tap()
        sleep(1)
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
