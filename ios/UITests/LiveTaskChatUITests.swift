import XCTest

/// Runs against the disposable TLS server and scripted OpenCode worker in test/tasks/run.sh.
@MainActor
final class LiveTaskChatUITests: XCTestCase {
    private let app = XCUIApplication()

    func testSharedWorkerKeepsLiveToolActivityAndPermissionsInTheirTask() throws {
        let env = ProcessInfo.processInfo.environment
        guard let pair = env["SB_PAIR_LINK"], let alpha = env["SB_TASK_ALPHA"], let beta = env["SB_TASK_BETA"] else {
            throw XCTSkip("Run test/tasks/run.sh with a fresh simulator.")
        }
        continueAfterFailure = false
        app.launchEnvironment = ["SB_PAIR": pair, "SB_TAB": "tasks"]
        app.launch()
        open(alpha)
        send("Inspect fixture")

        let inspected = app.buttons["tool-c-inspect"]
        XCTAssertTrue(inspected.waitForExistence(timeout: 20), "tool arrives through the structured stream")
        XCTAssertTrue(inspected.label.contains("Running printf"), inspected.label)
        reveal(inspected)
        shot("01-running-tool")
        back()
        open(alpha)
        XCTAssertTrue(inspected.waitForExistence(timeout: 10), "reopening restores the running tool")
        XCTAssertTrue(inspected.label.contains("Running printf"), inspected.label)
        reveal(inspected)
        shot("02-reopened-during-tool")

        let report = app.staticTexts["Fixture report"]
        XCTAssertTrue(report.waitForExistence(timeout: 50), "the live stream finishes after reopening")
        XCTAssertTrue(inspected.label.contains("Ran printf"), inspected.label)
        reveal(inspected)
        inspected.tap()
        let sheet = element("toolSheet")
        XCTAssertTrue(sheet.waitForExistence(timeout: 5))
        XCTAssertTrue(sheet.staticTexts["Command"].exists)
        XCTAssertTrue(sheet.staticTexts["Output"].exists)
        XCTAssertTrue(sheet.staticTexts.containing(NSPredicate(format: "label BEGINSWITH %@", "fixture tool output")).firstMatch.exists)
        shot("03-completed-tool-detail")
        app.buttons["sheet-Close"].tap()

        assertReport()
        shot("04-markdown-final-answer")

        send("Write alpha marker")
        let alphaTurn = turn(containing: "Write alpha marker")
        let allow = alphaTurn.buttons["Allow"]
        XCTAssertTrue(allow.waitForExistence(timeout: 15))
        XCTAssertTrue(alphaTurn.buttons["Deny"].exists)
        XCTAssertTrue(alphaTurn.buttons["permission-p-request-allow"].exists)
        reveal(allow)
        shot("05-alpha-inline-permission")

        // Beta is on the same channel, but Alpha's active permission stays on Alpha.
        back()
        open(beta)
        XCTAssertFalse(app.buttons["Allow"].exists)
        XCTAssertFalse(app.buttons["permission-p-request-allow"].exists)
        XCTAssertFalse(report.exists)
        send("Write beta marker")
        XCTAssertTrue(app.staticTexts["Write beta marker"].waitForExistence(timeout: 10))
        XCTAssertFalse(app.buttons["Allow"].exists)
        back()

        // Relaunch against the same paired server while the worker is waiting.
        app.terminate()
        app.launchEnvironment = ["SB_TAB": "tasks"]
        app.launch()
        open(alpha)
        XCTAssertTrue(allow.waitForExistence(timeout: 12))
        reveal(allow)
        allow.tap()
        XCTAssertTrue(app.staticTexts["Alpha marker written"].waitForExistence(timeout: 15))
        XCTAssertFalse(allow.exists)
        XCTAssertFalse(app.staticTexts["Write beta marker"].exists)
        XCTAssertFalse(app.buttons["permission-p-request-deny"].exists)
        reveal(app.staticTexts["Alpha marker written"])
        shot("06-alpha-allowed")

        back()
        open(beta)
        let betaTurn = turn(containing: "Write beta marker")
        let deny = betaTurn.buttons["Deny"]
        XCTAssertTrue(deny.waitForExistence(timeout: 15))
        XCTAssertTrue(betaTurn.buttons["permission-p-request-deny"].exists)
        XCTAssertFalse(app.staticTexts["Alpha marker written"].exists)
        XCTAssertFalse(app.buttons["permission-p-request-allow"].exists)
        reveal(deny)
        shot("07-beta-inline-permission")
        deny.tap()
        let blocked = app.staticTexts["Beta marker blocked"]
        XCTAssertTrue(blocked.waitForExistence(timeout: 15))
        XCTAssertFalse(deny.exists)
        reveal(blocked)
        shot("08-beta-denied")

        back()
        open(alpha)
        XCTAssertTrue(app.staticTexts["Alpha marker written"].waitForExistence(timeout: 15))
        XCTAssertFalse(blocked.exists)
        XCTAssertFalse(app.buttons["Allow"].exists)
        assertReport()

        back()
        open(beta)
        XCTAssertTrue(blocked.waitForExistence(timeout: 15))
        XCTAssertEqual(app.staticTexts.matching(identifier: "Beta marker blocked").count, 1)
        XCTAssertFalse(app.buttons["Deny"].exists)
        XCTAssertFalse(report.exists)
        back()

        app.buttons["Chat"].firstMatch.tap()
        app.buttons["Channels"].firstMatch.tap()
        let channel = app.buttons["sidebar-channel-task-fixture"]
        XCTAssertTrue(channel.waitForExistence(timeout: 10))
        channel.tap()
        XCTAssertTrue(blocked.waitForExistence(timeout: 15))
        XCTAssertTrue(app.staticTexts["Alpha marker written"].exists)
        XCTAssertTrue(report.exists)
        XCTAssertFalse(app.buttons["Allow"].exists)
        XCTAssertFalse(app.buttons["Deny"].exists)
        shot("09-shared-channel-transcript")
    }

    private func element(_ identifier: String) -> XCUIElement {
        app.descendants(matching: .any)[identifier].firstMatch
    }

    private func turn(containing prompt: String) -> XCUIElement {
        app.otherElements.matching(NSPredicate(format: "identifier BEGINSWITH %@", "message-"))
            .containing(.staticText, identifier: prompt).firstMatch
    }

    private func open(_ id: String) {
        let task = app.buttons["task-\(id)"]
        XCTAssertTrue(task.waitForExistence(timeout: 20), "task is listed in Tasks")
        reveal(task)
        task.tap()
        XCTAssertTrue(element("composerField").waitForExistence(timeout: 10), "task composer")
    }

    private func back() {
        app.buttons["Back"].firstMatch.tap()
    }

    private func send(_ text: String) {
        let composer = element("composerField")
        composer.tap()
        composer.typeText(text)
        app.buttons["Send"].tap()
    }

    private func assertReport() {
        let report = app.staticTexts["Fixture report"]
        XCTAssertTrue(report.waitForExistence(timeout: 10))
        XCTAssertEqual(app.staticTexts.matching(identifier: "Fixture report").count, 1)
        XCTAssertTrue(app.staticTexts["Tool result is ready."].exists, "the bold Markdown list item is parsed")
        let code = app.staticTexts["fixture-code"]
        XCTAssertTrue(code.exists, "the fenced block is parsed")
        reveal(code)
        XCTAssertLessThanOrEqual(code.frame.maxY, element("composerField").frame.minY)
    }

    private func reveal(_ element: XCUIElement) {
        for _ in 0..<5 where !element.isHittable {
            if element.frame.midY < app.frame.midY { app.swipeDown(velocity: .slow) }
            else { app.swipeUp(velocity: .slow) }
        }
        XCTAssertTrue(element.isHittable, element.debugDescription)
    }

    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
