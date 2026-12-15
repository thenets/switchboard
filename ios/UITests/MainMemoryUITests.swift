import XCTest

@MainActor
final class MainMemoryUITests: XCTestCase {
    func testReviewsAndDeletesInferredPreference() throws {
        let env = ProcessInfo.processInfo.environment
        guard let pairing = env["SB_PAIR_LINK"], let memoryID = env["SB_MEMORY_ID"] else {
            throw XCTSkip("Pair to a disposable server with an inferred preference and set SB_MEMORY_ID")
        }
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_PAIR": pairing, "SB_SAMPLE_CHANNELS": "1"]
        app.launch()

        let access = app.buttons["Switchboard"].firstMatch
        XCTAssertTrue(access.waitForExistence(timeout: 20))
        access.tap()
        let memory = app.buttons["access-main-memory"]
        XCTAssertTrue(memory.waitForExistence(timeout: 8))
        if !memory.isHittable { app.swipeUp() }
        memory.tap()

        let entry = app.descendants(matching: .any)["memory-\(memoryID)"].firstMatch
        XCTAssertTrue(entry.waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label == %@", "Inferred")).firstMatch.exists)
        entry.swipeLeft()
        let delete = app.buttons["Delete"].firstMatch
        XCTAssertTrue(delete.waitForExistence(timeout: 5))
        delete.tap()
        XCTAssertTrue(app.staticTexts["No saved preferences"].waitForExistence(timeout: 10))
    }
}
