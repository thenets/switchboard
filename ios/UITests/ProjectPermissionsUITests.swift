import XCTest

@MainActor
final class ProjectPermissionsUITests: XCTestCase {
    func testDisplaysCLIRuleAndAddsPhoneRule() throws {
        let env = ProcessInfo.processInfo.environment
        guard let folder = env["SB_RULE_PROJECT"] else {
            throw XCTSkip("set SB_RULE_PROJECT and SB_PAIR_LINK for a test server with the CLI rule read cli.txt")
        }
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_PAIR": env["SB_PAIR_LINK"] ?? "", "SB_SAMPLE_CHANNELS": "1"]
        app.launch()

        let access = app.buttons["Switchboard"].firstMatch
        XCTAssertTrue(access.waitForExistence(timeout: 20))
        access.tap()
        let permissions = app.buttons["access-project-permissions"]
        XCTAssertTrue(permissions.waitForExistence(timeout: 5))
        if !permissions.isHittable { app.swipeUp() }
        permissions.tap()
        XCTAssertTrue(app.staticTexts["read cli.txt"].waitForExistence(timeout: 10))

        app.descendants(matching: .any)["project-rule-project"].firstMatch.tap()
        let project = app.buttons[folder].firstMatch
        XCTAssertTrue(project.waitForExistence(timeout: 5))
        project.tap()
        let target = app.textFields["project-rule-target"]
        XCTAssertTrue(target.waitForExistence(timeout: 5))
        target.tap()
        target.typeText("phone.txt")
        app.buttons["Add rule"].tap()
        XCTAssertTrue(app.staticTexts["read phone.txt"].waitForExistence(timeout: 10))
    }
}
