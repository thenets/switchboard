import XCTest
@testable import Switchboard

/// The New session sheet (sessions.md §6c): what POST /sessions gets, the
/// machines it reads leniently, and where errors go.
final class NewSessionTests: XCTestCase {
    private func json(_ d: Data) throws -> [String: String] {
        try JSONDecoder().decode([String: String].self, from: d)
    }

    func testMachineIsSentOnlyWhenChosen() throws {
        let here = try json(NewSessionRules.body(agent: "opencode", dir: "/p/x", name: "  ", machine: nil))
        XCTAssertEqual(here, ["agent": "opencode", "dir": "/p/x", "name": ""])
        let lab = try json(NewSessionRules.body(agent: "claude", dir: "/w/api", name: "api work", machine: "lab"))
        XCTAssertEqual(lab, ["agent": "claude", "dir": "/w/api", "name": "api work", "machine": "lab"])
    }

    func testMachinesDecodeLeniently() throws {
        let list = try JSONDecoder().decode([MachineInfo].self, from: Data(#"""
        [{"name":"lab","state":"online","agents":["opencode"]},
         {"name":"w2","state":"reconnecting","agents":[{"name":"claude","version":"2.1"}]},
         {"name":"pi"}]
        """#.utf8))
        XCTAssertEqual(list.map(\.name), ["lab", "w2", "pi"])
        XCTAssertEqual(list[1].agents, ["claude"])
        XCTAssertTrue(list[0].isOnline)
        XCTAssertFalse(list[1].isOnline)
        XCTAssertTrue(list[2].isOnline, "no state: assumed online")
    }

    func testNameRules() {
        XCTAssertNil(NewSessionRules.problem("", live: ["api"]), "the name is optional")
        XCTAssertNil(NewSessionRules.problem("web", live: ["api"]))
        XCTAssertEqual(NewSessionRules.problem(" api ", live: ["api"]), "A live session is already named “api”.")
    }

    func testErrorsFindTheirCard() {
        XCTAssertEqual(NewSessionRules.field(of: "a live session is already named \"api\" (s-1)"), .name)
        XCTAssertEqual(NewSessionRules.field(of: "dir must be under the project folders"), .folder)
        XCTAssertEqual(NewSessionRules.field(of: "that folder belongs to a channel: send the work to the channel instead"), .folder)
        XCTAssertEqual(NewSessionRules.field(of: "unknown agent \"x\" (have: opencode)"), .other)
    }
}
