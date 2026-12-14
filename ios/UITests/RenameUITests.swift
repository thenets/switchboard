import XCTest

/// Renaming a disposable worker from the Sessions tab on the paired test server.
///
/// SB_SHOTS=<folder> (TEST_RUNNER_SB_SHOTS) also writes each screenshot there.
@MainActor
final class RenameUITests: XCTestCase {
    private let demoName = "Demo scratch pad"

    func testRenameAWorkerAndGiveItBack() throws {
        let scratch = try scratchSession()
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launch()

        openSessionsSheet(app)
        let row = app.buttons["session-\(scratch)"]
        reveal(row, in: app)
        shot("r0-sessions")
        row.tap()

        // Its page, with the title in the header.
        let title = app.staticTexts["sessionTitle"]
        XCTAssertTrue(title.waitForExistence(timeout: 10), "scratch's page")

        rename(app, to: demoName)
        XCTAssertTrue(wait(10) { title.label == self.demoName }, "the new name in the header (\(title.label))")
        shot("r1-renamed")

        // The Sessions tab shows it too.
        app.buttons["Back"].tap()
        openSessionsSheet(app)
        reveal(row, in: app)
        XCTAssertTrue(wait(10) { row.exists && row.label.contains(self.demoName) }, "the new name in Sessions")
        row.tap()
        XCTAssertTrue(title.waitForExistence(timeout: 10))

        // Give it back.
        app.buttons["More"].tap()
        tapWhenReady(app.buttons["more-Rename"])
        XCTAssertTrue(app.alerts.buttons["Name it for me"].waitForExistence(timeout: 5))
        app.alerts.buttons["Name it for me"].tap()
        XCTAssertTrue(wait(30) { title.label != self.demoName }, "back to automatic")
        shot("r2-automatic")
    }

    /// The More sheet's other rows, all UI only: Background tasks, Archive
    /// (cancelled), and Open in <agent> (the live terminal).
    func testMoreSheet() throws {
        let scratch = try scratchSession()
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OPEN": scratch]
        app.launch()
        let title = app.staticTexts["sessionTitle"]
        XCTAssertTrue(title.waitForExistence(timeout: 10))
        XCTAssertTrue(app.textFields["sessionField"].exists || app.textViews["sessionField"].exists, "the message field")

        app.buttons["More"].tap()
        tapWhenReady(app.buttons["more-Background tasks"])
        XCTAssertTrue(app.staticTexts["Nothing running in the background"].waitForExistence(timeout: 5))
        app.buttons["Close"].firstMatch.tap()

        app.buttons["More"].tap()
        tapWhenReady(app.buttons["more-Archive session"])
        // It asks first; dismissed here without archiving (UI only anyway).
        let asks = app.staticTexts["Archive this session?"].firstMatch
        XCTAssertTrue(asks.waitForExistence(timeout: 5), "archive asks first")
        shot("m-archive")
        let cancel = app.buttons["Cancel"].firstMatch
        if cancel.exists && cancel.isHittable { cancel.tap() }
        else { app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.12)).tap() }
        XCTAssertTrue(wait(5) { !asks.exists }, "the question goes away")

        app.buttons["More"].tap()
        let open = app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH 'more-Open in '")).firstMatch
        tapWhenReady(open)
        XCTAssertTrue(app.buttons["Type into the terminal"].firstMatch.waitForExistence(timeout: 10),
                      "the terminal opened")
    }

    /// Screenshots for comparing with the recording (sample rows on).
    func testScreens() throws {
        guard ProcessInfo.processInfo.environment["SB_SHOTS"] != nil else { throw XCTSkip("SB_SHOTS not set") }
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_SAMPLE_SESSIONS": "1"]
        app.launch()
        openSessionsSheet(app)
        XCTAssertTrue(app.buttons["newSession"].waitForExistence(timeout: 10))
        sleep(3)
        shot("s-sessions")
        app.buttons["Close"].firstMatch.tap()
        sleep(1)

        app.terminate()
        app.launchEnvironment = ["SB_SAMPLE_SESSIONS": "1", "SB_OPEN": "sample-2"]
        app.launch()
        XCTAssertTrue(app.staticTexts["sessionTitle"].waitForExistence(timeout: 10))
        sleep(3)
        shot("s-page")
        app.buttons["More"].tap()
        sleep(2)
        shot("s-more")
        app.buttons["Close"].firstMatch.tap()
        sleep(1)
        let field = app.textFields["sessionField"].exists ? app.textFields["sessionField"] : app.textViews["sessionField"]
        field.tap()
        sleep(2)
        shot("s-keyboard")
    }

    // MARK: - Helpers

    private func scratchSession() throws -> String {
        guard let id = ProcessInfo.processInfo.environment["SB_SCRATCH"], !id.isEmpty else {
            throw XCTSkip("set SB_SCRATCH to a disposable worker on the paired test server")
        }
        return id
    }

    private func openSessionsSheet(_ app: XCUIApplication) {
        if app.buttons["newSession"].exists { return }
        // The bottom bar's laptop button (Chrome.swift names it).
        let candidates = ["Sessions", "sessions", "laptopcomputer", "Laptop computer", "Laptop", "Open sessions"]
        let deadline = Date().addingTimeInterval(15)
        while Date() < deadline {
            for c in candidates {
                let b = app.buttons[c].firstMatch
                if b.exists && b.isHittable { b.tap(); return }
            }
            RunLoop.current.run(until: Date().addingTimeInterval(0.3))
        }
        XCTFail("no Sessions button in the bottom bar")
    }

    private func reveal(_ row: XCUIElement, in app: XCUIApplication) {
        // A live worker with no pending work is grouped under Finished.
        let finished = app.buttons["sessions-finished"]
        XCTAssertTrue(wait(15) { row.exists || finished.exists }, "the Sessions list loaded")
        if !row.exists && finished.value as? String == "folded" {
            scrollTo(finished, in: app)
            tapWhenReady(finished)
        }
        XCTAssertTrue(row.waitForExistence(timeout: 10), "scratch in the Sessions list")
        scrollTo(row, in: app)
    }

    private func rename(_ app: XCUIApplication, to name: String) {
        app.buttons["More"].tap()
        tapWhenReady(app.buttons["more-Rename"])
        let alert = app.alerts["Rename"]
        XCTAssertTrue(alert.waitForExistence(timeout: 5), "the rename alert")
        let field = alert.textFields.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        // It starts with the current title: put the cursor at its end, clear it, type.
        field.coordinate(withNormalizedOffset: CGVector(dx: 0.97, dy: 0.5)).tap()
        if let title = field.value as? String, !title.isEmpty {
            field.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: title.count))
        }
        field.typeText(name)
        app.alerts.buttons["Save"].tap()
    }

    private func tapWhenReady(_ e: XCUIElement) {
        XCTAssertTrue(wait(5) { e.exists && e.isHittable }, "\(e) ready")
        e.tap()
    }

    private func scrollTo(_ e: XCUIElement, in app: XCUIApplication) {
        var tries = 0
        while !e.isHittable && tries < 8 {
            app.swipeUp()
            tries += 1
        }
    }

    private func wait(_ seconds: Double, _ ok: () -> Bool) -> Bool {
        let end = Date().addingTimeInterval(seconds)
        while Date() < end {
            if ok() { return true }
            RunLoop.current.run(until: Date().addingTimeInterval(0.2))
        }
        return ok()
    }

    private func shot(_ name: String) {
        let s = XCUIScreen.main.screenshot()
        let a = XCTAttachment(screenshot: s)
        a.name = name
        a.lifetime = .keepAlways
        add(a)
        if let dir = ProcessInfo.processInfo.environment["SB_SHOTS"] {
            try? s.pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
        }
    }
}
