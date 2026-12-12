import XCTest
@testable import Switchboard

/// The native session model (docs/native-sessions.md §3.3–3.4,
/// session-native.md §9): decoding, folding stream ops, the display rows.
final class NativeSessionTests: XCTestCase {
    func testSampleDecodesIntoTheRecordingsRows() {
        let t = NativeSample.transcript()
        XCTAssertEqual(t.state.busy, true)
        XCTAssertEqual(t.runningCount, 2)
        XCTAssertEqual(t.state.host, "mymac")
        let kinds = t.rows.map { row -> String in
            switch row {
            case .inbound: "inbound"
            case .text: "text"
            case .thinking: "thinking"
            case .tool(let i): i.isFailed ? "failed" : i.isRunning ? "running" : "tool"
            case .group(_, let m, _): "group\(m.count)"
            case .helpers(_, let b): "helpers\(b.count)"
            case .helperMessage: "helperMessage"
            case .background: "background"
            case .permission: "permission"
            case .notice: "notice"
            case .error: "error"
            case .turn: "turn"
            }
        }
        XCTAssertEqual(kinds, ["inbound", "tool", "helperMessage", "tool", "helpers1", "helperMessage", "text",
                               "group2", "failed", "group2", "text", "tool", "thinking", "text", "helpers1",
                               "running", "background"])
    }

    func testAHelpersOwnCallsStayOutOfTheTranscript() {
        let t = NativeSample.transcript()
        XCTAssertFalse(t.rows.contains { $0.id == "a1-1" || $0.id == "a1-2" })
        XCTAssertEqual(t.items.filter { $0.parent == "a1" }.count, 2)
    }

    func testToolRowWords() throws {
        let items = NativeSample.transcript().items
        let mcp = try XCTUnwrap(items.first { $0.id == "t1" })
        XCTAssertEqual(mcp.rowVerb, "Used")
        XCTAssertEqual(mcp.rowObject, "ReadNotifications")
        XCTAssertEqual(mcp.sheetTitle, "ReadNotifications")
        let git = try XCTUnwrap(items.first { $0.id == "t2" })
        XCTAssertEqual(git.rowVerb, "Ran")
        XCTAssertEqual(git.sheetTitle, "Bash")
        XCTAssertTrue(git.rowObject.hasPrefix("git merge --no-ff"))
        let py = try XCTUnwrap(items.first { $0.id == "t5" })
        XCTAssertTrue(py.isFailed)
        XCTAssertEqual(py.rowObject, "python3 - <<'EOF'", "first line only")
        let running = try XCTUnwrap(items.first { $0.id == "t9" })
        XCTAssertEqual(running.rowVerb, "Running")
    }

    func testStreamOpsFold() throws {
        var t = NativeTranscript(snapshot: NativeSnapshot(seq: 1, items: [], state: nil))
        func op(_ json: String) throws -> NativeOp { try JSONDecoder().decode(NativeOp.self, from: Data(json.utf8)) }
        t.apply(try op(#"{"seq":2,"op":"add","item":{"id":"i1","type":"tool_call","status":"running","tool":{"name":"shell","kind":"shell"},"input":{"command":"wc -l notes.txt"}}}"#))
        t.apply(try op(#"{"seq":3,"op":"add","item":{"id":"i2","type":"assistant_text","text":"Changed"}}"#))
        t.apply(try op(#"{"seq":4,"op":"delta","id":"i2","field":"text","append":" line 2"}"#))
        t.apply(try op(#"{"seq":5,"op":"update","id":"i1","patch":{"status":"done","exit":0,"output":{"text":"2 notes.txt\n"}}}"#))
        t.apply(try op(#"{"seq":6,"op":"state","session":{"status":"idle","busy":false,"running":0}}"#))
        t.apply(try op(#"{"seq":4,"op":"delta","id":"i2","field":"text","append":" again"}"#)) // old: ignored
        let items = t.items
        XCTAssertEqual(items.map(\.id), ["i1", "i2"])
        XCTAssertEqual(items[0].status, "done")
        XCTAssertEqual(items[0].output?.text, "2 notes.txt\n")
        XCTAssertEqual(items[0].commandText, "wc -l notes.txt")
        XCTAssertEqual(items[1].text, "Changed line 2")
        XCTAssertEqual(t.state.busy, false)
        XCTAssertEqual(t.seq, 6)
    }

    func testUnknownItemsAreSkipped() throws {
        let snap = try JSONDecoder().decode(NativeSnapshot.self, from: Data(#"""
        {"seq":3,"items":[{"id":"a","type":"hologram","x":[1,{"y":null}]},{"type":"no id"},{"id":"b","type":"assistant_text","text":"hi"}]}
        """#.utf8))
        let t = NativeTranscript(snapshot: snap)
        XCTAssertEqual(t.rows.map(\.id), ["b"])
    }

    func testServerGroupsAreUsedAsSent() throws {
        let snap = try JSONDecoder().decode(NativeSnapshot.self, from: Data(#"""
        {"seq":3,"items":[
          {"id":"c1","type":"tool_call","status":"done","tool":{"name":"read","kind":"read"}},
          {"id":"c2","type":"tool_call","status":"done","tool":{"name":"bash","kind":"shell"},"command":"ls"},
          {"id":"g","type":"group","members":["c1","c2"],"summary":{"commands":1,"reads":1,"lines_added":12}}
        ]}
        """#.utf8))
        let rows = NativeTranscript(snapshot: snap).rows
        XCTAssertEqual(rows.count, 1)
        guard case .group(let id, let members, let summary) = rows[0] else { return XCTFail("not a group") }
        XCTAssertEqual(id, "g")
        XCTAssertEqual(members.map(\.id), ["c1", "c2"])
        XCTAssertEqual(summary.text, "Ran a command, read a file, +12")
    }

    func testSummaryWords() {
        let s = NativeSummary(commands: 43, reads: 1, created: 4, lines_added: 860)
        XCTAssertEqual(s.text, "Ran 43 commands, read a file, +860, created 4 files")
        XCTAssertEqual(NativeSummary(commands: 2).text, "Ran 2 commands")
        XCTAssertEqual(NativeSummary(other: ["ReadNotifications": 1]).text, "Used ReadNotifications")
    }

    func testElapsed() {
        XCTAssertEqual(NativeFormat.elapsed(17), "17s")
        XCTAssertEqual(NativeFormat.elapsed(290), "4m 50s")
        XCTAssertEqual(NativeFormat.elapsed(300), "5m")
        XCTAssertEqual(NativeFormat.elapsed(3840), "1h 4m")
        XCTAssertEqual(NativeFormat.minutes(300), "5 min")
    }

    func testShellHighlighting() {
        let t = NativeFormat.shellTokens(#"git merge -m "Merge it" && echo 'done'"#)
        XCTAssertEqual(t, [.plain("git merge -m "), .string("\"Merge it\""), .plain(" && "), .keyword("echo"),
                           .plain(" "), .string("'done'")])
        XCTAssertEqual(NativeFormat.shellTokens("echoes"), [.plain("echoes")], "a builtin only as a whole word")
    }
}
