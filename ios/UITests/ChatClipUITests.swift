import XCTest

/// TN-498, on sample data (SB_OFFLINE: no server): scroll content runs
/// under the top bar, never under the composer or the tab bar. Rows below
/// the visible area of a long chat scrolled up must not show through the
/// composer or the tab bar, so that strip looks the same as with a short
/// chat that has nothing below. The same for the Sessions tab's rows and
/// its tab bar. SB_SHOTS: a folder to also write screenshots to.
@MainActor
final class ChatClipUITests: XCTestCase {
    func testFollowArrivalsAboveComposer() {
        continueAfterFailure = false
        let app = launch(["SB_MAIN_DEMO": "arrivals"])
        let field = composer(app)
        let receive = app.buttons["Receive message"]
        let jump = app.descendants(matching: .any)["scrollToLatest"].firstMatch
        func reply(_ text: String) -> XCUIElement {
            app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", text)).firstMatch
        }
        func visibleBottom(_ text: String) -> CGFloat {
            let row = reply(text)
            XCTAssertTrue(row.waitForExistence(timeout: 5))
            XCTAssertTrue(row.isHittable)
            XCTAssertLessThan(row.frame.maxY, field.frame.minY)
            return row.frame.maxY
        }

        _ = visibleBottom("Reply 13")
        receive.tap()
        let bottom = visibleBottom("Build finished")
        receive.tap()
        XCTAssertEqual(visibleBottom("Tests passed"), bottom, accuracy: 2)

        let start = app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.45))
        start.press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.75)))
        XCTAssertTrue(jump.waitForExistence(timeout: 5))
        receive.tap()
        XCTAssertTrue(jump.exists)
        XCTAssertFalse(reply("Deployment finished").isHittable)
        jump.tap()
        _ = visibleBottom("Deployment finished")

        let input = app.descendants(matching: .any)["composerField"].firstMatch
        input.tap()
        let oneLine = input.frame.height
        input.typeText(String(repeating: "draft ", count: 24))
        XCTAssertGreaterThan(input.frame.height, oneLine)
        XCTAssertTrue(reply("Deployment finished").isHittable)
        XCTAssertLessThan(reply("Deployment finished").frame.maxY, input.frame.minY)
    }

    func testNoChatRowUnderTheComposerOrTheTabBar() throws {
        continueAfterFailure = false
        // A short chat: nothing below the composer's top.
        let short = launch(["SB_MAIN_DEMO": "answers"])
        let field = composer(short)
        let top = field.frame.minY
        let clean = strip(short, from: top, "clip-chat-short")
        short.terminate()

        // A long one, scrolled up so rows lie below the visible area.
        let long = launch(["SB_MAIN_DEMO": "long"])
        _ = composer(long)
        XCTAssertTrue(long.staticTexts.containing(NSPredicate(format: "label CONTAINS 'Reply 13'")).firstMatch
            .waitForExistence(timeout: 10), "the long chat")
        let start = long.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.45))
        start.press(forDuration: 0.05, thenDragTo: long.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.6)))
        XCTAssertTrue(long.descendants(matching: .any)["scrollToLatest"].firstMatch.waitForExistence(timeout: 5),
                      "scrolled up")
        sleep(1)
        let leaked = strip(long, from: top, "clip-chat-long-scrolled")
        let d = Self.difference(clean, leaked)
        print("switchboard: chat strip difference \(d)")
        XCTAssertLessThan(d, 0.002, "rows show under the composer or the tab bar")
    }

    func testNoSessionRowUnderTheTabBar() throws {
        continueAfterFailure = false
        // Offline, no samples: only "New session" near the top.
        let empty = launch(["SB_TAB": "sessions"])
        let bar = tabBarTop(empty)
        let clean = strip(empty, from: bar, "clip-sessions-empty")
        empty.terminate()

        // Sample sessions: Running fills the page down to the tab bar,
        // Finished is below it.
        let full = launch(["SB_TAB": "sessions", "SB_SAMPLE_SESSIONS": "1"])
        XCTAssertTrue(full.buttons["sessions-finished"].waitForExistence(timeout: 10))
        XCTAssertEqual(tabBarTop(full), bar, accuracy: 1)
        let leaked = strip(full, from: bar, "clip-sessions-full")
        let d = Self.difference(clean, leaked)
        print("switchboard: sessions strip difference \(d)")
        XCTAssertLessThan(d, 0.002, "rows show under the tab bar")
    }

    // MARK: helpers

    private func launch(_ env: [String: String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = env.merging(["SB_OFFLINE": "1"]) { a, _ in a }
        app.launch()
        return app
    }

    private func composer(_ app: XCUIApplication) -> XCUIElement {
        let field = app.descendants(matching: .any)
            .matching(NSPredicate(format: "placeholderValue == 'Message Switchboard' OR label == 'Message Switchboard'"))
            .firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 15), "the composer")
        return field
    }

    /// Inside the tab bar: from the Chat tab button's top (the bar's own
    /// edge, above it, may show a card that ends at its top).
    private func tabBarTop(_ app: XCUIApplication) -> CGFloat {
        let chat = app.buttons["Chat"].firstMatch
        XCTAssertTrue(chat.waitForExistence(timeout: 15), "the tab bar")
        sleep(1)
        return chat.frame.minY
    }

    /// The screen from `y` (points) to the bottom, as RGBA bytes.
    private func strip(_ app: XCUIApplication, from y: CGFloat, _ name: String) -> (bytes: [UInt8], width: Int, height: Int) {
        let shot = XCUIScreen.main.screenshot()
        let a = XCTAttachment(screenshot: shot)
        a.name = name
        a.lifetime = .keepAlways
        add(a)
        if let dir = ProcessInfo.processInfo.environment["SB_SHOTS"], !dir.isEmpty {
            try? shot.pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent(name + ".png"))
        }
        let image = shot.image
        guard let cg = image.cgImage else { XCTFail("no image"); return ([], 0, 0) }
        let scale = CGFloat(cg.height) / app.frame.height
        let top = Int((y * scale).rounded(.up))
        // Above the home indicator's area, which the system draws over.
        let bottom = cg.height - Int(20 * scale)
        let rect = CGRect(x: 0, y: top, width: cg.width, height: max(1, bottom - top))
        guard let crop = cg.cropping(to: rect) else { XCTFail("no crop"); return ([], 0, 0) }
        let w = crop.width, h = crop.height
        var bytes = [UInt8](repeating: 0, count: w * h * 4)
        let ctx = CGContext(data: &bytes, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                            space: CGColorSpaceCreateDeviceRGB(),
                            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
        ctx?.draw(crop, in: CGRect(x: 0, y: 0, width: w, height: h))
        return (bytes, w, h)
    }

    /// The share of pixels that differ by more than a little.
    static func difference(_ a: (bytes: [UInt8], width: Int, height: Int),
                           _ b: (bytes: [UInt8], width: Int, height: Int)) -> Double {
        guard a.width == b.width, a.height == b.height, a.width > 0 else { return 1 }
        var differ = 0
        let n = a.width * a.height
        for i in 0..<n {
            let o = i * 4
            let d = max(abs(Int(a.bytes[o]) - Int(b.bytes[o])),
                        abs(Int(a.bytes[o + 1]) - Int(b.bytes[o + 1])),
                        abs(Int(a.bytes[o + 2]) - Int(b.bytes[o + 2])))
            if d > 10 { differ += 1 }
        }
        return Double(differ) / Double(n)
    }
}
