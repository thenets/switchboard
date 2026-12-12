import XCTest
@testable import Switchboard

/// The New channel sheet's live checks, which mirror the server's
/// (channels.go: [a-z0-9-]{1,32}, not main or all), and what it decodes.
final class NewChannelTests: XCTestCase {
    func testNormalize() {
        XCTAssertEqual(NewChannelRules.normalize("My Project_2"), "my-project-2")
        XCTAssertEqual(NewChannelRules.normalize("docs"), "docs")
        XCTAssertEqual(NewChannelRules.normalize("Ünï"), "ünï", "kept, so the rule says why")
    }

    func testNameProblems() {
        let taken = ["docs"]
        XCTAssertNil(NewChannelRules.problem("", taken: taken), "empty is not an error yet")
        XCTAssertFalse(NewChannelRules.isValid("", taken: taken))
        XCTAssertNil(NewChannelRules.problem("web-2", taken: taken))
        XCTAssertTrue(NewChannelRules.isValid("web-2", taken: taken))
        XCTAssertTrue(NewChannelRules.isValid(String(repeating: "a", count: 32), taken: taken))
        XCTAssertNotNil(NewChannelRules.problem(String(repeating: "a", count: 33), taken: taken))
        XCTAssertEqual(NewChannelRules.problem("a.b", taken: taken), "“.” can't be in a name: use a–z, 0–9 and -.")
        XCTAssertNotNil(NewChannelRules.problem("ünï", taken: taken))
        XCTAssertEqual(NewChannelRules.problem("main", taken: taken), "“main” is reserved.")
        XCTAssertNotNil(NewChannelRules.problem("all", taken: taken))
        XCTAssertEqual(NewChannelRules.problem("docs", taken: taken), "There's already a #docs.")
    }

    func testServerErrorsFindTheirField() {
        XCTAssertEqual(NewChannelRules.field(of: "a channel name is 1 to 32 of a-z, 0-9 and -, and not main or all: \"X\""), .name)
        XCTAssertEqual(NewChannelRules.field(of: "a channel is already named \"docs\""), .name)
        XCTAssertEqual(NewChannelRules.field(of: "dir must be an existing absolute directory: \"/nope\""), .folder)
        XCTAssertEqual(NewChannelRules.field(of: "a sandboxed project folder must be inside /Users/luiz, and not /Users/luiz itself"), .folder)
        XCTAssertEqual(NewChannelRules.field(of: "refusing to mount /Users/luiz/Library/x into a sandbox: it is under ~/Library"), .folder)
        XCTAssertEqual(NewChannelRules.field(of: "unknown worker agent \"x\" (have: opencode)"), .other)
        XCTAssertEqual(NewChannelRules.field(of: "image img is not built: run `make agent-images`"), .other)
    }

    func testShortPath() {
        XCTAssertEqual(NewChannelRules.short("/Users/luiz/projects/dednets"), "~/projects/dednets")
        XCTAssertEqual(NewChannelRules.short("/srv/x"), "/srv/x")
    }

    func testDecode() throws {
        let folders = try JSONDecoder().decode([ProjectFolder].self, from: Data("""
        [{"name":"dednets","path":"/Users/luiz/projects/dednets","git":true}]
        """.utf8))
        XCTAssertEqual(folders, [ProjectFolder(name: "dednets", path: "/Users/luiz/projects/dednets", git: true)])

        let agents = try JSONDecoder().decode([AgentDef].self, from: Data("""
        [{"name":"main","command":["node"],"image":"switchboard-main:1","role":"main"},
         {"name":"opencode","command":["opencode"],"image":"switchboard-opencode:2.5.1"},
         {"name":"claude","command":["claude"]}]
        """.utf8))
        XCTAssertEqual(agents.filter(\.isWorker).map(\.name), ["opencode", "claude"])

        // POST /channels answers a Channel without status or queue.
        let made = try JSONDecoder().decode(CreatedChannel.self, from: Data("""
        {"id":"c1","name":"docs","repo":"/r","dir":"/d","agent":"opencode","pending":true,"created":"2026-12-12T00:00:00Z"}
        """.utf8))
        XCTAssertEqual(made.id, "c1")
        XCTAssertTrue(made.isPending)
    }
}
