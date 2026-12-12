import XCTest

/// Renaming a worker by hand from the session list, against the live
/// server; it hands the name back to the automatic titles at the end.
@MainActor
final class RenameUITests: XCTestCase {
    func testRenameAWorkerAndGiveItBack() throws {
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launch()
        // scratch's row: its subtitle starts with its name.
        let row = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'scratch · '")).firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 15), "scratch in the list")
        row.press(forDuration: 1.0)
        app.buttons["Rename…"].firstMatch.tap()
        let alert = app.alerts["Rename"]
        XCTAssertTrue(alert.waitForExistence(timeout: 5), "the rename alert")
        let field = alert.textFields.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        // It starts with the current title: put the cursor at its end, clear it, type.
        field.coordinate(withNormalizedOffset: CGVector(dx: 0.97, dy: 0.5)).tap()
        field.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 60))
        field.typeText("Demo scratch pad")
        app.alerts.buttons["Save"].tap()
        let renamed = app.staticTexts["Demo scratch pad"]
        XCTAssertTrue(renamed.waitForExistence(timeout: 10), "the new name in the list")
        shot("r1-renamed")

        // It stays after a reload; then give it back.
        row.press(forDuration: 1.0)
        app.buttons["Rename…"].firstMatch.tap()
        XCTAssertTrue(app.alerts.buttons["Name it for me"].waitForExistence(timeout: 5))
        app.alerts.buttons["Name it for me"].tap()
        XCTAssertTrue(wait(30) { !renamed.exists }, "back to automatic")
        shot("r2-automatic")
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
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }
}
