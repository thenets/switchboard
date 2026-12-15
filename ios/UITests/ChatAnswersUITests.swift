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
        let worker = app.descendants(matching: .any)["channelWorker"].firstMatch
        XCTAssertTrue(worker.waitForExistence(timeout: 15))
        XCTAssertEqual(worker.label, "This server")
        XCTAssertEqual(worker.value as? String, "opencode")
        XCTAssertFalse(app.staticTexts["One active session per channel"].exists)
    }

    func testChannelToolApproval() {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_CHANNEL": "demo-idle", "SB_MAIN_DEMO": "channel-approval"]
        app.launch()

        let indicator = app.buttons["chatPendingApprovals"]
        XCTAssertTrue(indicator.waitForExistence(timeout: 15))
        XCTAssertEqual(indicator.label, "1 approval pending")
        indicator.tap()
        XCTAssertTrue(app.navigationBars["Pending approvals"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["Run list_issues on OpenLinear?"].firstMatch.exists)
        XCTAssertTrue(app.buttons["quickReply-Run tool"].firstMatch.exists)
        XCTAssertTrue(app.buttons["quickReply-Deny"].firstMatch.exists)
    }

    func testChannelDelegationShowsItsStatusAndApproval() {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_CHANNEL": "demo-idle", "SB_MAIN_DEMO": "channel-delegation"]
        app.launch()

        let indicator = app.buttons["chatPendingApprovals"]
        XCTAssertTrue(indicator.waitForExistence(timeout: 15))
        XCTAssertEqual(indicator.label, "1 approval pending")
        XCTAssertTrue(app.staticTexts["Switchboard"].firstMatch.exists)
        XCTAssertTrue(app.staticTexts["Delegation awaiting approval · codex"].exists)
        indicator.tap()
        XCTAssertTrue(app.navigationBars["Pending approvals"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["Send to codex in #demo-idle?"].firstMatch.exists)
        let assignment = NSPredicate(format: "label CONTAINS %@", "Fix the installation instructions. Keep the existing examples.")
        XCTAssertTrue(app.staticTexts.containing(assignment).firstMatch.exists)
        XCTAssertTrue(app.buttons["quickReply-Allow"].firstMatch.isEnabled)
        XCTAssertTrue(app.buttons["quickReply-Deny"].firstMatch.isEnabled)
        XCTAssertFalse(app.staticTexts["Send to codex in #other?"].exists)
    }

    func testPendingApprovalsOpenFromChatHeader() {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_MAIN_DEMO": "approvals"]
        app.launch()

        let indicator = app.buttons["chatPendingApprovals"]
        XCTAssertTrue(indicator.waitForExistence(timeout: 15))
        XCTAssertEqual(indicator.label, "2 approvals pending")
        app.swipeDown()
        XCTAssertTrue(indicator.isHittable)
        shot(app, "chat-pending-approvals")

        indicator.tap()
        let navigation = app.navigationBars["Pending approvals"]
        XCTAssertTrue(navigation.waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["Enroll lab for SSH?"].firstMatch.exists)
        XCTAssertTrue(app.staticTexts["Archive #docs?"].firstMatch.exists)
        XCTAssertTrue(app.buttons["quickReply-Enroll account"].firstMatch.exists)
        shot(app, "chat-pending-approval-sheet")
        navigation.buttons["Done"].tap()
        XCTAssertTrue(navigation.waitForNonExistence(timeout: 5))
        XCTAssertTrue(indicator.waitForExistence(timeout: 5))
    }

    func testProjectReviewShowsEachReadBeforeDecision() {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_MAIN_DEMO": "project-review"]
        app.launch()

        let indicator = app.buttons["chatPendingApprovals"]
        XCTAssertTrue(indicator.waitForExistence(timeout: 15))
        indicator.tap()
        XCTAssertTrue(app.staticTexts["Allow 2 project file reads?"].firstMatch.waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["read docs/setup.md"].firstMatch.exists)
        XCTAssertTrue(app.staticTexts["read docs/usage.md"].firstMatch.exists)
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label BEGINSWITH %@", "Remembered reads expire")).firstMatch.exists)
        XCTAssertTrue(app.buttons["quickReply-Allow all reads"].firstMatch.exists)
        XCTAssertTrue(app.buttons["quickReply-Deny all reads"].firstMatch.exists)
    }

    func testFoldedAnswerOpensOnTap() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_MAIN_DEMO": "newer"]
        app.launch()

        let vita = app.descendants(matching: .any)["answer-a-v"].firstMatch
        let atreo = app.descendants(matching: .any)["answer-a-a"].firstMatch
        XCTAssertTrue(vita.waitForExistence(timeout: 15), "no #vita answer")
        XCTAssertFalse(app.buttons["chatPendingApprovals"].exists)
        XCTAssertEqual(app.descendants(matching: .any)["channelWorker"].firstMatch.value as? String, "Claude Agent SDK")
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
