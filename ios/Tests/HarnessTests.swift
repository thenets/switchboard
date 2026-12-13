import XCTest
@testable import Switchboard

/// Harnesses in the app (docs/harnesses.md): GET /harnesses read
/// leniently, the machine's default preselected, and a harness that isn't
/// installed or signed in says why and can't be started.
final class HarnessTests: XCTestCase {
    func testPreviewLocations() throws {
        let data = Data(#"{"worker":{"name":"main","display":"Claude Agent SDK","isolation":"container"},"default":{"name":"codex","display":"Codex CLI","isolation":"host"}}"#.utf8)
        let preview = try JSONDecoder().decode(HarnessPreview.self, from: data)
        XCTAssertEqual(preview.caption, "Claude Agent SDK · in a container · Default: Codex CLI · on this Mac")
    }

    func testLiveWorkerAndNewDefaultCanDifferOnlyInLocation() throws {
        let data = Data(#"{"worker":{"name":"opencode","isolation":"host"},"default":{"name":"opencode","isolation":"container"}}"#.utf8)
        let preview = try JSONDecoder().decode(HarnessPreview.self, from: data)
        XCTAssertEqual(preview.caption, "opencode · on this Mac · Default: opencode · in a container")
    }

    func testPreview() throws {
        let data = Data(#"{"worker":{"name":"main","display":"Claude Agent SDK"},"default":{"name":"codex","display":"Codex CLI","model":"gpt-test"}}"#.utf8)
        let preview = try JSONDecoder().decode(HarnessPreview.self, from: data)
        XCTAssertEqual(preview.caption, "Claude Agent SDK · Default: Codex CLI · gpt-test")
        let same = HarnessPreview(worker: preview.worker, defaultHarness: preview.worker)
        XCTAssertEqual(same.caption, "Claude Agent SDK")
        let m = try JSONDecoder().decode(MachineHarnesses.self, from: Data(#"{"harnesses":[{"name":"codex","display":"Codex CLI","model":"gpt-test"}]}"#.utf8))
        XCTAssertEqual(HarnessRules.display("codex", in: m), "Codex CLI · gpt-test")
    }

    private let reply = Data(#"""
    [{"machine":"","name":"this","state":"online","default":"opencode","harnesses":[
       {"name":"claude","display":"Claude Code","installed":true,"version":"switchboard-claude:2.1.346-relay1",
        "signed_in":"no","ready":false,
        "message":"Claude Code isn't signed in on this server: its sessions run in containers, and Switchboard never carries a login into them."},
       {"name":"opencode","display":"opencode","installed":true,"signed_in":"not needed","ready":true,"default":true}]},
     {"machine":"macbook","name":"macbook","state":"online","default":"claude","harnesses":[
       {"name":"claude","display":"Claude Code","installed":true,"version":"2.1.346","signed_in":"yes","ready":true,"default":true},
       {"name":"opencode","display":"opencode","installed":false,"signed_in":"no","ready":false,
        "message":"opencode isn't installed for luiz on macbook."}]},
     {"machine":"old"}]
    """#.utf8)

    private func all() throws -> [MachineHarnesses] { try JSONDecoder().decode([MachineHarnesses].self, from: reply) }

    func testDecodes() throws {
        let list = try all()
        XCTAssertEqual(list.map(\.name), ["this", "macbook", "old"])
        XCTAssertEqual(list[0].harnesses.map(\.display), ["Claude Code", "opencode"])
        XCTAssertEqual(list[0].harnesses[0].signedIn, "no")
        XCTAssertTrue(list[0].harnesses[1].isDefault)
        XCTAssertEqual(list[2].harnesses, [], "a machine without harnesses decodes")
    }

    func testEachMachinePreselectsItsDefault() throws {
        let list = try all()
        XCTAssertEqual(HarnessRules.on(nil, in: list)?.name, "this")
        XCTAssertEqual(HarnessRules.preselect(HarnessRules.on(nil, in: list)!), "opencode")
        XCTAssertEqual(HarnessRules.preselect(HarnessRules.on("macbook", in: list)!), "claude")
        let noDefault = MachineHarnesses(machine: "x", defaultHarness: "", harnesses: [
            HarnessState(name: "claude", ready: false), HarnessState(name: "opencode")])
        XCTAssertEqual(HarnessRules.preselect(noDefault), "opencode", "no default: the first ready one")
    }

    func testNotReadySaysWhy() throws {
        let list = try all()
        let here = HarnessRules.on(nil, in: list)
        XCTAssertTrue(HarnessRules.problem("claude", on: here)?.contains("never carries a login") == true)
        XCTAssertNil(HarnessRules.problem("opencode", on: here))
        let mb = HarnessRules.on("macbook", in: list)
        XCTAssertEqual(HarnessRules.problem("opencode", on: mb), "opencode isn't installed for luiz on macbook.")
        XCTAssertNil(HarnessRules.problem("claude", on: nil), "no list: the server decides")
    }

    func testMenuTitles() throws {
        let list = try all()
        XCTAssertEqual(list[0].harnesses.map(\.menuTitle), ["Claude Code · not signed in", "opencode · default"])
        XCTAssertEqual(list[1].harnesses.map(\.menuTitle), ["Claude Code · default", "opencode · not installed"])
        XCTAssertEqual(HarnessRules.display("claude", in: list[1]), "Claude Code")
        XCTAssertEqual(HarnessRules.display("pi", in: list[1]), "pi")
    }

    func testChosenHarnessIsSent() throws {
        let body = try JSONDecoder().decode([String: String].self,
                                            from: NewSessionRules.body(agent: "claude", dir: "/w", name: "", machine: "macbook"))
        XCTAssertEqual(body["agent"], "claude")
        XCTAssertEqual(body["machine"], "macbook")
    }

    func testMachineDefaultDecodes() throws {
        let m = try JSONDecoder().decode(Machine.self, from: Data(#"{"name":"macbook","default_harness":"claude"}"#.utf8))
        XCTAssertEqual(m.default_harness, "claude")
    }
}
