import XCTest
@testable import Switchboard

final class DiscoveryTests: XCTestCase {
    func testRecognizesHarnessExecutablesAndInstalledCLIPaths() {
        XCTAssertEqual(Discovery.harness(in: "/opt/homebrew/bin/claude --print")?.rawValue, Harness.claude.rawValue)
        XCTAssertEqual(Discovery.harness(in: "node /Users/me/.npm/@anthropic-ai/claude-code/cli.js")?.rawValue, Harness.claude.rawValue)
        XCTAssertEqual(Discovery.harness(in: "/Users/me/.local/share/claude/versions/2.0.1/claude")?.rawValue, Harness.claude.rawValue)
        XCTAssertEqual(Discovery.harness(in: "/usr/local/bin/codex app-server")?.rawValue, Harness.codex.rawValue)
        XCTAssertEqual(Discovery.harness(in: "bun /opt/opencode/bin/opencode")?.rawValue, Harness.opencode.rawValue)
    }

    func testDoesNotTreatOrdinaryWordsAsHarnesses() {
        XCTAssertNil(Discovery.harness(in: "/bin/zsh -l"))
        XCTAssertNil(Discovery.harness(in: "/usr/bin/echo codex"))
        XCTAssertNil(Discovery.harness(in: "node app.js --name claude"))
    }
}
