import XCTest

/// TN-492, in the real app on sample data (SB_MAIN_DEMO, SB_OFFLINE: no
/// server): channel answers fold once a newer bubble is below them, and a
/// tap opens a folded one. TEST_RUNNER_SB_SHOTS=<dir> saves screenshots.
@MainActor
final class ChatAnswersUITests: XCTestCase {
    func testChannelHarness() {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_CHANNEL": "demo"]
        app.launch()
        XCTAssertTrue(app.staticTexts["opencode · Default: Claude Code"].waitForExistence(timeout: 15))
    }

    func testFoldedAnswerOpensOnTap() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_MAIN_DEMO": "newer"]
        app.launch()

        let vita = app.descendants(matching: .any)["answer-a-v"].firstMatch
        let atreo = app.descendants(matching: .any)["answer-a-a"].firstMatch
        XCTAssertTrue(vita.waitForExistence(timeout: 15), "no #vita answer")
        XCTAssertTrue(app.staticTexts["Claude Agent SDK · Default: Codex CLI · gpt-test"].exists)
        XCTAssertEqual(vita.value as? String, "folded")
        XCTAssertEqual(atreo.value as? String, "folded")
        shot(app, "tap-1-folded")

        vita.tap()
        let open = NSPredicate(format: "value == 'open'")
        expectation(for: open, evaluatedWith: vita)
        waitForExpectations(timeout: 5)
        XCTAssertEqual(atreo.value as? String, "folded", "only the tapped card opens")
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'startForeground'")).firstMatch.exists)
        shot(app, "tap-2-vita-open")
    }

    private func shot(_ app: XCUIApplication, _ name: String) {
        let png = app.screenshot().pngRepresentation
        let a = XCTAttachment(data: png, uniformTypeIdentifier: "public.png")
        a.name = name
        a.lifetime = .keepAlways
        add(a)
        if let dir = ProcessInfo.processInfo.environment["SB_SHOTS"] {
            try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent(name + ".png"))
        }
    }
}
