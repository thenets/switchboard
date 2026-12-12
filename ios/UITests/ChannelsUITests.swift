import XCTest

/// A channel's page in the real app, against a server (make ios-uitest-channels:
/// a test server with `serve --no-sandbox`, never the live one). SB_PAIR_LINK
/// pairs a fresh simulator; SB_CHANNEL names a channel whose agent answers
/// "echo: <text>" after a few seconds.
@MainActor
final class ChannelsUITests: XCTestCase {
    func testSendSeeBusyThenDoneStopAndArchive() throws {
        let env = ProcessInfo.processInfo.environment
        guard let channel = env["SB_CHANNEL"], !channel.isEmpty else {
            throw XCTSkip("set SB_CHANNEL (and SB_PAIR_LINK for a fresh simulator)")
        }
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_CHANNEL": channel, "SB_PAIR": env["SB_PAIR_LINK"] ?? ""]
        app.launch()

        let composer = app.textFields["channelComposer"].exists ? app.textFields["channelComposer"] : app.textViews["channelComposer"]
        XCTAssertTrue(composer.waitForExistence(timeout: 20), "channel page")
        shot("c1-channel")

        // Send: busy with the task, then done with the agent's reply.
        composer.tap()
        composer.typeText("hello from the ui test")
        app.buttons["Send to the channel"].tap()
        XCTAssertTrue(app.otherElements["busyBar"].waitForExistence(timeout: 15), "busy bar")
        shot("c2-busy")
        let reply = app.staticTexts.containing(NSPredicate(format: "label BEGINSWITH 'echo:' AND label CONTAINS 'hello from the ui test'")).firstMatch
        XCTAssertTrue(reply.waitForExistence(timeout: 30), "the reply")
        XCTAssertTrue(waitGone(app.otherElements["busyBar"], 10), "busy bar gone when done")
        shot("c3-done")

        // Send again and stop it while it runs.
        composer.tap()
        composer.typeText("one to stop")
        app.buttons["Send to the channel"].tap()
        XCTAssertTrue(app.buttons["channelStop"].waitForExistence(timeout: 15), "stop button")
        app.buttons["channelStop"].tap()
        XCTAssertTrue(app.staticTexts["stopped by Luiz"].waitForExistence(timeout: 10), "stopped task")
        shot("c4-stopped")

        // Archive from the menu: the composer goes.
        app.buttons["Channel menu"].tap()
        app.buttons["Archive"].tap()
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label BEGINSWITH 'Archived.'")).firstMatch
            .waitForExistence(timeout: 10), "archived")
        XCTAssertFalse(composer.exists)
        shot("c5-archived")
        app.buttons["Channel menu"].tap()
        app.buttons["Unarchive"].tap()
        XCTAssertTrue(composer.waitForExistence(timeout: 10), "unarchived")
    }

    private func waitGone(_ e: XCUIElement, _ seconds: Double) -> Bool {
        let gone = expectation(for: NSPredicate(format: "exists == false"), evaluatedWith: e)
        return XCTWaiter.wait(for: [gone], timeout: seconds) == .completed
    }

    private func shot(_ name: String) {
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }
}
