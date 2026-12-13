import XCTest

/// The machines screens on the sample machines (SB_SAMPLE_MACHINES=1),
/// with SB_OFFLINE=1: the app points at a dead address, so nothing reaches
/// any server, and every machine action answers locally.
/// TEST_RUNNER_SB_SHOTS=<dir> saves the screenshots there.
@MainActor
final class MachinesUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func launch(access: Bool = true) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_OFFLINE": "1", "SB_SAMPLE_MACHINES": "1"]
        if access { app.launchEnvironment["SB_ACCESS"] = "1" }
        app.launch()
        return app
    }

    private func openMachines(_ app: XCUIApplication) {
        let row = app.buttons["access-machines"]
        XCTAssertTrue(row.waitForExistence(timeout: 15), "the access page has a Machines row")
        XCTAssertTrue(row.label.contains("need a look"), row.label)
        shot("m-0-access")
        row.tap()
        XCTAssertTrue(app.buttons["machine-lab"].waitForExistence(timeout: 5), "the Machines page")
    }

    private func text(_ app: XCUIApplication, _ id: String) -> XCUIElement {
        app.descendants(matching: .any).matching(identifier: id).firstMatch
    }

    func testListStatesAndWarnings() {
        let app = launch()
        openMachines(app)
        for name in ["lab", "mini", "old-box", "w2"] {
            XCTAssertTrue(app.buttons["machine-\(name)"].exists, name)
        }
        XCTAssertTrue(app.buttons["machine-w2"].label.contains("Connection lost · last heard 4 min ago"), app.buttons["machine-w2"].label)
        XCTAssertTrue(app.buttons["machine-mini"].label.contains("Key refused"), app.buttons["machine-mini"].label)
        XCTAssertTrue(app.buttons["machine-old-box"].label.contains("Host key changed"))
        XCTAssertTrue(app.buttons["machine-lab"].label.contains("Online · opencode, pi · 3 warnings"), app.buttons["machine-lab"].label)
        shot("m-1-list")

        // lab: the §8.1 fix with its command, and warnings with Got it.
        app.buttons["machine-lab"].tap()
        XCTAssertTrue(text(app, "fix-W13-text").waitForExistence(timeout: 5))
        XCTAssertEqual(text(app, "fix-W13-text").label, "sudo loginctl enable-linger luiz")
        XCTAssertTrue(app.buttons["fix-W13-copy"].exists)
        XCTAssertTrue(app.buttons["fixCheck-W13"].exists)
        shot("m-2-lab")
        let gotIt = app.buttons["ack-W10"]
        app.swipeUp()
        XCTAssertTrue(gotIt.waitForExistence(timeout: 5))
        gotIt.tap()
        XCTAssertTrue(gotIt.waitForNonExistence(timeout: 5), "Got it acknowledges the warning")
        XCTAssertTrue(text(app, "warning-W10").exists, "it stays listed, dimmed")
        // Agents: a missing harness has its docs link, no command.
        XCTAssertTrue(text(app, "harness-opencode").exists)
        shot("m-3-lab-warnings")
        app.navigationBars.buttons.firstMatch.tap()

        // old-box: W8 is a stop, with both fingerprints and Trust the new key.
        XCTAssertTrue(app.buttons["machine-old-box"].waitForExistence(timeout: 5))
        app.buttons["machine-old-box"].tap()
        XCTAssertTrue(text(app, "machineW8").waitForExistence(timeout: 5))
        XCTAssertTrue(text(app, "fingerprintOld-text").exists)
        XCTAssertTrue(text(app, "fingerprintNew-text").exists)
        XCTAssertFalse(app.buttons["machineCheck"].exists, "nothing reconnects before the new key is trusted")
        shot("m-4-w8")
        app.buttons["machineTrustNew"].tap()
        let confirm = app.alerts.buttons["Trust the new key"]
        XCTAssertTrue(confirm.waitForExistence(timeout: 5), "it asks once more")
        confirm.tap()
        XCTAssertTrue(text(app, "machineW8").waitForNonExistence(timeout: 5), "trusted: the stop is gone")
        app.navigationBars.buttons.firstMatch.tap()

        // mini: key refused shows the key to paste again.
        app.buttons["machine-mini"].tap()
        XCTAssertTrue(text(app, "publicKey-text").waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["publicKey-copy"].exists)
        shot("m-5-key-refused")
    }

    func testAddFlow() {
        let app = launch()
        openMachines(app)
        app.buttons["machinesAdd"].tap()
        let next = app.buttons["machineAddNext"]
        XCTAssertTrue(next.waitForExistence(timeout: 5))
        XCTAssertFalse(next.isEnabled, "empty form")
        shot("m-6-add-target")
        // A suggestion fills the form.
        XCTAssertTrue(app.buttons["suggestion-lab2"].waitForExistence(timeout: 5))
        app.buttons["suggestion-lab2"].tap()
        XCTAssertEqual(app.textFields["addName"].value as? String, "lab2")
        XCTAssertEqual(app.textFields["addHost"].value as? String, "192.168.50.22")
        XCTAssertTrue(next.isEnabled)
        next.tap()

        // Authorize the key.
        XCTAssertTrue(text(app, "publicKey-text").waitForExistence(timeout: 5))
        XCTAssertTrue(text(app, "authorizeText").label.contains("~/.ssh/authorized_keys for luiz on 192.168.50.22"),
                      text(app, "authorizeText").label)
        XCTAssertTrue(app.buttons["publicKey-copy"].exists)
        shot("m-7-add-key")
        next.tap()

        // Trust the host key (W7).
        XCTAssertTrue(text(app, "fingerprint-text").waitForExistence(timeout: 5))
        XCTAssertTrue(text(app, "trustText").label.contains("Check that this fingerprint"))
        XCTAssertEqual(next.label, "Trust")
        shot("m-8-add-trust")
        next.tap()

        // Connect and probe: the checklist.
        XCTAssertTrue(text(app, "checkPlatform").waitForExistence(timeout: 10))
        XCTAssertTrue(text(app, "harness-pi").exists, "a missing harness is listed")
        XCTAssertTrue(app.buttons["docs-pi"].exists, "with its docs link")
        shot("m-9-add-check")
        next.tap()

        // Folders, then Save: the new machine's page.
        XCTAssertTrue(app.textFields["root-0"].waitForExistence(timeout: 5))
        XCTAssertEqual(next.label, "Save")
        shot("m-10-add-folders")
        next.tap()
        XCTAssertTrue(app.navigationBars["lab2"].waitForExistence(timeout: 5), "the new machine's page")
    }

    func testRemoveAsksInOrder() {
        let app = launch()
        openMachines(app)
        // Online: stop and uninstall? then keep or delete the logs?
        app.buttons["machine-lab"].tap()
        let remove = app.buttons["machineRemove"]
        XCTAssertTrue(remove.waitForExistence(timeout: 5))
        app.swipeUp(); app.swipeUp()
        remove.tap()
        let yes = app.alerts.buttons["Yes, stop and uninstall"]
        XCTAssertTrue(yes.waitForExistence(timeout: 5))
        XCTAssertTrue(app.alerts.buttons["No, leave them running"].exists)
        shot("m-11-remove-ask")
        yes.tap()
        let keep = app.alerts.buttons["Keep logs"]
        XCTAssertTrue(keep.waitForExistence(timeout: 5), "logs are asked only after Yes")
        XCTAssertTrue(app.alerts.buttons["Delete logs"].exists)
        keep.tap()
        XCTAssertTrue(app.buttons["machine-lab"].waitForNonExistence(timeout: 5), "back to the list, lab gone")

        // Offline: only the configuration can go.
        app.buttons["machine-w2"].tap()
        XCTAssertTrue(remove.waitForExistence(timeout: 5))
        app.swipeUp(); app.swipeUp()
        remove.tap()
        let config = app.alerts.buttons["Remove configuration"]
        XCTAssertTrue(config.waitForExistence(timeout: 5))
        XCTAssertTrue(app.alerts.staticTexts["Can't reach w2"].exists)
        shot("m-12-remove-offline")
        config.tap()
        XCTAssertTrue(app.buttons["machine-w2"].waitForNonExistence(timeout: 5))
    }

    func testSessionsAndNewSheets() {
        let app = launch(access: false)
        let sessions = app.buttons["Sessions"].firstMatch
        XCTAssertTrue(sessions.waitForExistence(timeout: 15))
        sessions.tap()
        // Idle: under Finished, folded by default (TN-499).
        let finished = app.buttons["sessions-finished"]
        XCTAssertTrue(finished.waitForExistence(timeout: 10))
        finished.tap()
        let stale = app.buttons["session-sample-m2"]
        XCTAssertTrue(stale.waitForExistence(timeout: 10))
        XCTAssertTrue(stale.label.contains("w2: connection lost · last heard 4 min ago"), stale.label)
        XCTAssertTrue(app.buttons["session-sample-m1"].label.contains("lab · api"), app.buttons["session-sample-m1"].label)
        shot("m-13-sessions")
        app.buttons["newSession"].tap()
        XCTAssertTrue(app.buttons["newSessionMachine"].waitForExistence(timeout: 5), "the Machine row shows")
        shot("m-14-new-session")
        app.buttons["newSessionCancel"].tap()
        XCTAssertTrue(app.buttons["newSessionCancel"].waitForNonExistence(timeout: 5))
        // Sessions is a tab (TN-499): back to Chat from the tab bar.
        app.buttons["Chat"].firstMatch.tap()

        // The New channel sheet has it too.
        let menu = app.buttons["Channels"].firstMatch
        XCTAssertTrue(menu.waitForExistence(timeout: 5))
        menu.tap()
        let row = app.buttons["sidebar-new-channel"]
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        row.tap()
        XCTAssertTrue(app.buttons["newChannelMachine"].waitForExistence(timeout: 5), "the Machine row shows")
        shot("m-15-new-channel")
    }

    private func shot(_ name: String) {
        let s = XCUIScreen.main.screenshot()
        let a = XCTAttachment(screenshot: s)
        a.name = name
        a.lifetime = .keepAlways
        add(a)
        if let dir = ProcessInfo.processInfo.environment["SB_SHOTS"], !dir.isEmpty {
            try? s.pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent(name + ".png"))
        }
    }
}
