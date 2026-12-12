import XCTest

/// The New channel sheet. The simulator must be paired.
///
/// testFormAndFolderPicker uses the sample channels (SB_SAMPLE_CHANNELS=1):
/// the agents and folders come from the server, but Create makes a sample
/// channel on this iPhone only, so nothing on the server changes. A server
/// older than GET /folders shows the picker's error state; either is fine.
///
/// testCreateOnServer really creates a channel, `ui-test-<random>`, and
/// archives and deletes it afterwards through the API. It runs only when
/// SB_CREATE_FOLDER (a scratch folder on the server's Mac), SB_API (the
/// server's https URL as the simulator reaches it) and SB_TOKEN (an owner
/// token of that server) are set, as TEST_RUNNER_ variables. SB_CREATE_AGENT
/// picks the agent (e.g. a host agent on a test server without the sandbox).
/// SB_SHOT_DIR (TEST_RUNNER_SB_SHOT_DIR) saves screenshots there.
@MainActor
final class NewChannelUITests: XCTestCase {
    private var made: String?

    func testFormAndFolderPicker() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_SAMPLE_CHANNELS": "1"]
        app.launch()
        openSheet(app)
        shot("nc-1-empty")

        let create = app.buttons["newChannelCreate"]
        XCTAssertFalse(create.isEnabled, "Create is dimmed while the form is empty")

        // The name is lowercased as it is typed, spaces become -.
        let name = app.textFields["newChannelName"]
        name.tap()
        name.typeText("Bad.Name")
        XCTAssertEqual(name.value as? String, "bad.name")
        let caption = app.staticTexts["newChannelNameCaption"]
        XCTAssertTrue(caption.label.contains("can't be in a name"), caption.label)
        shot("nc-2-invalid")
        name.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 8))
        name.typeText("UI Test")
        XCTAssertEqual(name.value as? String, "ui-test")
        XCTAssertEqual(caption.label, "Lowercase letters, digits and -, up to 32.")
        XCTAssertFalse(create.isEnabled, "no folder yet")

        // The folder picker is pushed inside the sheet, and comes back.
        app.buttons["newChannelFolder"].tap()
        let search = app.textFields["folderSearch"]
        XCTAssertTrue(search.waitForExistence(timeout: 5), "the picker is pushed")
        // Rows (a new server) or the empty / error state (an older one).
        let loaded = NSPredicate { _, _ in
            app.staticTexts["folderEmpty"].exists
                || app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH 'folder-row-'")).count > 0
        }
        expectation(for: loaded, evaluatedWith: nil)
        waitForExpectations(timeout: 10)
        shot("nc-3-picker")
        app.navigationBars.buttons.firstMatch.tap()
        XCTAssertTrue(name.waitForExistence(timeout: 5), "back on the form")
        XCTAssertEqual(name.value as? String, "ui-test", "the form kept its name")

        // A typed path is offered as a row: choosing it pops the picker.
        app.buttons["newChannelFolder"].tap()
        XCTAssertTrue(search.waitForExistence(timeout: 5))
        search.tap()
        search.typeText("/tmp/sb-ui-test")
        let use = app.buttons["folder-row-sb-ui-test"]
        XCTAssertTrue(use.waitForExistence(timeout: 5))
        use.tap()
        XCTAssertTrue(create.waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["newChannelFolder"].label.contains("sb-ui-test"), app.buttons["newChannelFolder"].label)
        XCTAssertTrue(create.isEnabled, "valid name and a folder")
        shot("nc-4-ready")

        // Sample mode: Create adds it on this iPhone, selects it and closes.
        create.tap()
        XCTAssertTrue(app.textFields["newChannelName"].waitForNonExistence(timeout: 5), "the sheet closes")
        XCTAssertTrue(app.buttons["sidebar-everything"].waitForNonExistence(timeout: 5), "the sidebar closes")
        let header = app.descendants(matching: .any).matching(identifier: "channelHeader").firstMatch
        XCTAssertTrue(header.waitForExistence(timeout: 5))
        XCTAssertTrue(header.label.contains("ui-test"), "the new channel is chosen: \(header.label)")
    }

    func testCancel() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["SB_SAMPLE_CHANNELS": "1"]
        app.launch()
        openSheet(app)
        app.buttons["newChannelCancel"].tap()
        XCTAssertTrue(app.textFields["newChannelName"].waitForNonExistence(timeout: 5))
        XCTAssertTrue(app.buttons["sidebar-new-channel"].exists, "the sidebar stays open")
    }

    func testCreateOnServer() throws {
        let env = ProcessInfo.processInfo.environment
        guard let folder = env["SB_CREATE_FOLDER"], !folder.isEmpty,
              env["SB_API"]?.isEmpty == false, env["SB_TOKEN"]?.isEmpty == false else {
            throw XCTSkip("set SB_CREATE_FOLDER, SB_API and SB_TOKEN to create a channel on a server")
        }
        let channel = "ui-test-" + String(UUID().uuidString.lowercased().prefix(6))
        made = channel
        let app = XCUIApplication()
        app.launch()
        openSheet(app)
        let name = app.textFields["newChannelName"]
        name.tap()
        name.typeText(channel)
        app.buttons["newChannelFolder"].tap()
        let search = app.textFields["folderSearch"]
        XCTAssertTrue(search.waitForExistence(timeout: 5))
        search.tap()
        search.typeText(folder)
        let use = app.buttons["folder-row-\(URL(fileURLWithPath: folder).lastPathComponent)"]
        XCTAssertTrue(use.waitForExistence(timeout: 5))
        use.tap()
        let topic = app.textFields["newChannelTopic"]
        XCTAssertTrue(topic.waitForExistence(timeout: 5))
        if let agent = env["SB_CREATE_AGENT"], !agent.isEmpty {
            app.buttons["newChannelAgent"].tap()
            let item = app.buttons[agent]
            XCTAssertTrue(item.waitForExistence(timeout: 5), "\(agent) in the agent menu")
            item.tap()
        }
        topic.tap()
        topic.typeText("Made by NewChannelUITests")
        let create = app.buttons["newChannelCreate"]
        XCTAssertTrue(create.isEnabled)
        create.tap()
        XCTAssertTrue(app.textFields["newChannelName"].waitForNonExistence(timeout: 10), "the sheet closes")
        XCTAssertTrue(app.buttons["sidebar-everything"].waitForNonExistence(timeout: 5), "the sidebar closes")
        shot("nc-5-created")
        app.buttons["Channels"].firstMatch.tap()
        XCTAssertTrue(app.buttons["sidebar-channel-\(channel)"].waitForExistence(timeout: 5), "listed in the sidebar")
        shot("nc-6-listed")

        // The same name again: the phone already knows it is taken.
        app.buttons["sidebar-new-channel"].tap()
        XCTAssertTrue(name.waitForExistence(timeout: 5))
        name.tap()
        name.typeText(channel)
        XCTAssertEqual(app.staticTexts["newChannelNameCaption"].label, "There's already a #\(channel).")
        app.buttons["newChannelCancel"].tap()
    }

    /// Archive, then delete, whatever testCreateOnServer made.
    override func tearDown() async throws {
        guard let made else { return }
        self.made = nil
        let env = ProcessInfo.processInfo.environment
        guard let base = env["SB_API"], let token = env["SB_TOKEN"] else { return }
        let api = TestAPI(base: base, token: token)
        struct Ch: Decodable { let id: String; let name: String }
        let list: [Ch] = try await api.call("GET", "/channels")
        for c in list where c.name == made {
            _ = try await api.raw("POST", "/channels/\(c.id)/archive")
            _ = try await api.raw("DELETE", "/channels/\(c.id)")
        }
        let after: [Ch] = try await api.call("GET", "/channels")
        XCTAssertFalse(after.contains { $0.name == made }, "\(made) deleted")
    }

    private func openSheet(_ app: XCUIApplication) {
        let menu = app.buttons["Channels"].firstMatch
        XCTAssertTrue(menu.waitForExistence(timeout: 15))
        menu.tap()
        let row = app.buttons["sidebar-new-channel"]
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        row.tap()
        XCTAssertTrue(app.textFields["newChannelName"].waitForExistence(timeout: 5), "the sheet opens")
        sleep(1)
    }

    private func shot(_ name: String) {
        let png = XCUIScreen.main.screenshot().pngRepresentation
        let a = XCTAttachment(data: png, uniformTypeIdentifier: "public.png")
        a.name = name
        a.lifetime = .keepAlways
        add(a)
        if let dir = ProcessInfo.processInfo.environment["SB_SHOT_DIR"], !dir.isEmpty {
            try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
        }
    }
}

/// The server's API for the test's own cleanup. A test server's key is
/// self-signed: this trusts any, which the app itself never does.
private final class TestAPI: NSObject, URLSessionDelegate, @unchecked Sendable {
    let base: String
    let token: String
    private lazy var session = URLSession(configuration: .ephemeral, delegate: self, delegateQueue: nil)

    init(base: String, token: String) {
        self.base = base
        self.token = token
    }

    func raw(_ method: String, _ path: String) async throws -> Data {
        var req = URLRequest(url: URL(string: base + path)!)
        req.httpMethod = method
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        let (data, resp) = try await session.data(for: req)
        let code = (resp as? HTTPURLResponse)?.statusCode ?? 0
        guard code < 300 else {
            throw NSError(domain: "TestAPI", code: code, userInfo: [NSLocalizedDescriptionKey:
                "\(method) \(path): \(code) \(String(decoding: data, as: UTF8.self))"])
        }
        return data
    }

    func call<T: Decodable>(_ method: String, _ path: String) async throws -> T {
        try JSONDecoder().decode(T.self, from: try await raw(method, path))
    }

    func urlSession(_ session: URLSession, didReceive challenge: URLAuthenticationChallenge) async
        -> (URLSession.AuthChallengeDisposition, URLCredential?) {
        guard let trust = challenge.protectionSpace.serverTrust else { return (.performDefaultHandling, nil) }
        return (.useCredential, URLCredential(trust: trust))
    }
}
