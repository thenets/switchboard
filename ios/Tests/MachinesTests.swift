import XCTest
@testable import Switchboard

/// Remote machines (docs/machines.md, sessions.md §6d): what the server's
/// /machines routes answer, how each state reads, and the rules the forms check.
final class MachinesTests: XCTestCase {
    /// A View as internal/machines/manager.go writes it.
    private let labJSON = #"""
    {"name":"lab","host":"192.168.50.20","port":22,"user":"luiz","key":"/Users/luiz/.ssh/id_ed25519",
     "roots":["~/work"],"state":"online","last_heard":"2026-12-12T10:00:00.123456Z",
     "fingerprint":"SHA256:abc","os":"linux","arch":"arm64","node_version":"0.9.3","node_copies":1,
     "agents":["opencode"],
     "harnesses":[{"name":"opencode","display":"opencode","found":true,"version":"0.15","logged_in":"yes"},
                  {"name":"pi","display":"Pi","found":false,"message":"Pi isn't installed for luiz on lab.","link":"https://github.com/earendil-works/pi"}],
     "git":true,
     "warnings":[{"id":"W10","text":"Agents here can push with this user's git access."},
                 {"id":"W11","text":"This is the key you use yourself…","acked":true},
                 {"id":"W12","text":"Whether this machine also accepts passwords over SSH: can't tell.","cant_tell":true},
                 {"id":"W13","text":"If you don't run this command, sessions on lab will stop whenever the connection drops.","fix":"sudo loginctl enable-linger luiz"}],
     "unacked":2,"public_key":"ssh-ed25519 AAAA x","authorized_keys":"~/.ssh/authorized_keys","probed":"2026-12-12T09:59:00Z"}
    """#

    private func decode(_ s: String) throws -> Machine {
        try JSONDecoder().decode(Machine.self, from: Data(s.utf8))
    }

    func testDecodesTheServersView() throws {
        let m = try decode(labJSON)
        XCTAssertEqual(m.name, "lab")
        XCTAssertEqual(m.address, "luiz@192.168.50.20")
        XCTAssertEqual(m.status, .online)
        XCTAssertNotNil(m.lastHeard, "fractional seconds parse")
        XCTAssertEqual(m.harnesses?.count, 2)
        XCTAssertEqual(m.harnesses?[1].link, "https://github.com/earendil-works/pi")
        XCTAssertEqual(m.fixes.map(\.id), ["W13"])
        XCTAssertEqual(m.fixes.first?.fix, "sudo loginctl enable-linger luiz")
        XCTAssertEqual(m.plainWarnings.map(\.id), ["W10", "W11", "W12"])
        XCTAssertTrue(m.usesDefaultKey)
        XCTAssertEqual(MachineText.platform(m), "Linux arm64")
        XCTAssertEqual(MachineText.glyph(m), "server.rack")
    }

    func testDecodesTheMainRolesShortViewAndOddPorts() throws {
        let m = try decode(#"{"name":"w2","state":"reconnecting","agents":[],"roots":["~/p"]}"#)
        XCTAssertEqual(m.port, 22)
        XCTAssertEqual(m.warnings, [])
        XCTAssertEqual(m.status, .reconnecting)
        var n = m
        n.user = "dev"; n.host = "h"; n.port = 2222
        XCTAssertEqual(n.address, "dev@h:2222")
    }

    func testStateMapping() {
        XCTAssertEqual(MachineState("online"), .online)
        XCTAssertEqual(MachineState("connecting"), .connecting)
        XCTAssertEqual(MachineState(""), .connecting)
        XCTAssertEqual(MachineState("not trusted"), .untrusted)
        XCTAssertEqual(MachineState("reconnecting"), .reconnecting)
        XCTAssertEqual(MachineState("key refused"), .keyRefused)
        XCTAssertEqual(MachineState("host key changed"), .hostKeyChanged)
        XCTAssertEqual(MachineState("unsupported"), .unsupported)
        XCTAssertEqual(MachineState("error"), .error)
        XCTAssertEqual(MachineState("sleeping"), .other("sleeping"))
        XCTAssertTrue(MachineState("host key changed").needsYou)
        XCTAssertTrue(MachineState("key refused").needsYou)
        XCTAssertTrue(MachineState("not trusted").needsYou)
        XCTAssertFalse(MachineState("reconnecting").needsYou)
        XCTAssertTrue(MachineState("reconnecting").isStale)
    }

    func testRowLinesAndDots() throws {
        let now = Date()
        var m = try decode(labJSON)
        XCTAssertEqual(MachineText.rowDetail(m), "Online · opencode · 2 warnings")
        XCTAssertEqual(MachineText.dot(m), .needsYou, "unacknowledged warnings need a look")
        m.unacked = 0
        XCTAssertEqual(MachineText.rowDetail(m), "Online · opencode")
        XCTAssertEqual(MachineText.dot(m), .online)
        m.agents = []
        XCTAssertEqual(MachineText.rowDetail(m), "Online · No agents")
        m.state = "reconnecting"
        m.last_heard = ISO8601DateFormatter().string(from: now.addingTimeInterval(-240))
        XCTAssertEqual(MachineText.rowDetail(m, now: now), "Connection lost · last heard 4 min ago")
        XCTAssertEqual(MachineText.dot(m), .none, "lost is waiting, not alarming")
        m.state = "key refused"
        XCTAssertEqual(MachineText.rowDetail(m), "Key refused: add the key again")
        XCTAssertEqual(MachineText.dot(m), .needsYou)
        m.state = "host key changed"
        XCTAssertEqual(MachineText.rowDetail(m), "Host key changed: connection stopped")
        m.state = "error"; m.reason = "ssh: no route to host\nmore"
        XCTAssertEqual(MachineText.rowDetail(m), "Ssh: no route to host")
    }

    func testAccessRow() {
        XCTAssertEqual(MachineText.accessDetail([], failure: nil), "This server only: add a machine")
        XCTAssertEqual(MachineText.accessDetail(nil, failure: "This server has no remote machines set up"),
                       "This server has no remote machines set up")
        let samples = MachineSamples.machines()
        XCTAssertEqual(MachineText.accessDetail(samples, failure: nil), "4 machines · 4 need a look")
        var one = samples.first { $0.name == "w2" }!
        XCTAssertEqual(MachineText.accessDetail([one], failure: nil), "w2 · w2: connection lost")
        one.state = "online"
        XCTAssertEqual(MachineText.accessDetail([one], failure: nil), "w2")
    }

    func testNameAndRootRules() {
        XCTAssertNil(MachineRules.nameProblem("", taken: []))
        XCTAssertNil(MachineRules.nameProblem("lab-2", taken: ["lab"]))
        XCTAssertEqual(MachineRules.normalize("Lab Box_2"), "lab-box-2")
        XCTAssertEqual(MachineRules.nameProblem("lab", taken: ["lab"]), "There's already a machine named lab.")
        XCTAssertEqual(MachineRules.nameProblem("this", taken: []), "“this” is reserved.")
        XCTAssertNotNil(MachineRules.nameProblem("-x", taken: []))
        XCTAssertNotNil(MachineRules.nameProblem("a.b", taken: []))
        XCTAssertTrue(MachineRules.validTarget(name: "lab", host: "h", port: "22", user: "u", taken: []))
        XCTAssertFalse(MachineRules.validTarget(name: "lab", host: "h", port: "70000", user: "u", taken: []))
        XCTAssertFalse(MachineRules.validTarget(name: "lab", host: " ", port: "22", user: "u", taken: []))
        XCTAssertNil(MachineRules.rootProblem("~/work"))
        XCTAssertNil(MachineRules.rootProblem("/srv/x"))
        XCTAssertEqual(MachineRules.rootProblem("work"), "A folder is a full path, or starts with ~/.")
        XCTAssertEqual(MachineRules.rootProblem("~"), "Sessions could reach every file in this user's home.")
        XCTAssertEqual(MachineRules.cleanRoots([" ~/a ", "", "  "]), ["~/a"])
    }

    func testRemoveQueryAndOffline() {
        XCTAssertEqual(MachineRules.removeQuery(uninstall: false, deleteLogs: false), "?uninstall=0")
        XCTAssertEqual(MachineRules.removeQuery(uninstall: true, deleteLogs: false), "?uninstall=1&logs=keep")
        XCTAssertEqual(MachineRules.removeQuery(uninstall: true, deleteLogs: true), "?uninstall=1&logs=delete")
        XCTAssertTrue(MachineRules.isOffline("can't reach the machine, so nothing there can be stopped or removed now; remove only its configuration with uninstall=0"))
        XCTAssertTrue(MachineRules.isUnavailable(APIError(message: "x", status: 404)))
        XCTAssertTrue(MachineRules.isUnavailable(APIError(message: "this server has no remote machines set up", status: 400)))
        XCTAssertFalse(MachineRules.isUnavailable(APIError(message: "timeout", status: 0)))
    }

    func testEditBodySendsOnlyWhatChanged() throws {
        let d = try JSONEncoder().encode(MachineEditBody(roots: ["~/w"]))
        XCTAssertEqual(String(data: d, encoding: .utf8), #"{"roots":["~\/w"]}"#)
        let add = try JSONSerialization.jsonObject(with: JSONEncoder().encode(
            MachineAddBody(name: "lab", host: "h", port: 22, user: "u", key: "", roots: []))) as? [String: Any]
        XCTAssertEqual(add?["key"] as? String, "", "\"\" asks for the default key")
        XCTAssertEqual(MachineKeyChoice().sent, "")
        var custom = MachineKeyChoice(); custom.custom = true
        XCTAssertFalse(custom.valid, "a custom key needs a path")
        custom.path = " ~/.ssh/k "
        XCTAssertEqual(custom.sent, "~/.ssh/k")
    }

    func testSessionPlaceAndStaleLine() {
        let now = Date()
        var s = AgentSession(id: "s1", name: nil, agent: "opencode", dir: "/home/dev/api", status: "busy", prompt: nil, prompt_text: nil)
        XCTAssertEqual(s.place, "api")
        s.machine = "lab"
        XCTAssertEqual(s.place, "lab · api")
        XCTAssertEqual(s.sheetDetail(now: now), "Working · lab · api")
        s.stale = true
        s.last_heard = ISO8601DateFormatter().string(from: now.addingTimeInterval(-240))
        XCTAssertTrue(s.isStale)
        XCTAssertEqual(s.sheetDetail(now: now), "lab: connection lost · last heard 4 min ago · api")
        var ended = AgentSession(id: "s1", name: nil, agent: "opencode", dir: "/home/dev/api", status: "exited", prompt: nil, prompt_text: nil)
        ended.machine = "lab"; ended.stale = true
        XCTAssertFalse(ended.isStale, "an ended session isn't stale")
        ended.machine_removed = true
        XCTAssertEqual(ended.place, "machine removed · api")
        let decoded = try? JSONDecoder().decode(AgentSession.self, from: Data(#"""
        {"id":"a","agent":"opencode","dir":"/x/y","status":"idle","machine":"w2","stale":true,"last_heard":"2026-12-12T10:00:00Z"}
        """#.utf8))
        XCTAssertEqual(decoded?.machine, "w2")
        XCTAssertEqual(decoded?.isStale, true)
    }

    func testMachineInfoKnowsWhenAgentsAreTheWholeTruth() throws {
        let list = try JSONDecoder().decode([MachineInfo].self, from: Data(#"""
        [{"name":"lab","state":"online","agents":[],"probed":"2026-12-12T10:00:00Z"},
         {"name":"new","state":"not trusted","agents":[]},
         {"name":"w2","state":"online","agents":["opencode"]}]
        """#.utf8))
        XCTAssertEqual(list[0].knownAgents, [], "probed with none: no agents to offer")
        XCTAssertNil(list[1].knownAgents, "never probed: unknown")
        XCTAssertEqual(list[2].knownAgents, ["opencode"])
        XCTAssertEqual(list[1].menuTitle, "new · not trusted")
    }

    func testNewChannelSendsMachineOnlyWhenChosen() {
        XCTAssertNil(NewChannelRules.body(name: "a", folder: "/f", topic: "", agent: "opencode", machine: nil)["machine"])
        XCTAssertEqual(NewChannelRules.body(name: "a", folder: "/f", topic: "", agent: "opencode", machine: "lab")["machine"], "lab")
    }

    func testSamplesCoverEveryStateThatNeedsAScreen() {
        let states = Set(MachineSamples.machines().map(\.state))
        XCTAssertEqual(states, ["online", "reconnecting", "key refused", "host key changed"])
        let added = MachineSamples.added(MachineAddBody(name: "x", host: "h", port: 22, user: "root", key: "", roots: []))
        XCTAssertEqual(added.status, .untrusted)
        XCTAssertEqual(added.authorized_keys, "/root/.ssh/authorized_keys")
        XCTAssertNotNil(added.pending_fingerprint)
        for m in MachineSamples.machines() + [added] {
            for h in m.harnesses ?? [] { XCTAssertFalse(h.title.contains("Claude"), "our names only in sample data") }
        }
    }
}
