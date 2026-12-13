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

    // MARK: Following the stream without flicker (session-native.md §11)

    private func op(_ json: String) throws -> NativeOp { try JSONDecoder().decode(NativeOp.self, from: Data(json.utf8)) }
    private func shell(_ id: String, _ seq: Int, running: Bool = false) throws -> NativeOp {
        try op(#"{"seq":\#(seq),"op":"add","item":{"id":"\#(id)","type":"tool_call","status":"\#(running ? "running" : "done")","tool":{"name":"bash","kind":"shell"},"command":"echo \#(id)"}}"#)
    }

    func testDuplicateAndLateOpsChangeNothing() throws {
        var t = NativeTranscript(snapshot: NativeSnapshot(seq: 0, items: [], state: nil))
        let ops = [
            try op(#"{"seq":1,"op":"add","item":{"id":"u1","type":"user_message","text":"go"}}"#),
            try op(#"{"seq":2,"op":"add","item":{"id":"x1","type":"assistant_text","text":"Hel"}}"#),
            try op(#"{"seq":3,"op":"delta","id":"x1","field":"text","append":"lo"}"#),
            try shell("s1", 4),
        ]
        for o in ops { t.apply(o) }
        let once = t
        // The stream replayed after a reconnect, and an old op arriving late.
        for o in ops { t.apply(o) }
        t.apply(ops[2])
        XCTAssertEqual(t, once)
        XCTAssertEqual(t.items.map(\.id), ["u1", "x1", "s1"])
        XCTAssertEqual(t.items[1].text, "Hello", "a delta folds in once")
        // An `add` of an item it has (the `done` op) updates it in place.
        t.apply(try op(#"{"seq":5,"op":"done","item":{"id":"x1","type":"assistant_text","text":"Hello!"}}"#))
        XCTAssertEqual(t.items.map(\.id), ["u1", "x1", "s1"])
        XCTAssertEqual(t.items[1].text, "Hello!")
        XCTAssertEqual(t.seq, 5)
    }

    func testAnOlderPollNeverRollsTheStreamBack() throws {
        func snap(_ seq: Int64, _ ids: [String]) -> NativeTranscript {
            NativeTranscript(snapshot: NativeSnapshot(seq: seq, items: ids.map {
                .object(["id": .string($0), "type": .string("assistant_text"), "text": .string($0)])
            }, state: nil))
        }
        // The poll left at seq 2; the stream has folded up to seq 4 since.
        var live = snap(2, ["a", "b"])
        live.apply(try op(#"{"seq":3,"op":"add","item":{"id":"c","type":"assistant_text","text":"c"}}"#))
        live.apply(try op(#"{"seq":4,"op":"add","item":{"id":"d","type":"assistant_text","text":"d"}}"#))
        let late = snap(2, ["a", "b"])
        XCTAssertEqual(NativeTranscript.newer(live, late), live, "the late poll is dropped")
        XCTAssertEqual(NativeTranscript.newer(live, late).items.map(\.id), ["a", "b", "c", "d"])
        // A snapshot as new or newer wins (it is the server's own fold).
        let same = snap(4, ["a", "b", "c", "d"])
        XCTAssertEqual(NativeTranscript.newer(live, same).seq, 4)
        XCTAssertEqual(NativeTranscript.newer(live, snap(6, ["a", "b", "c", "d", "e"])).items.map(\.id), ["a", "b", "c", "d", "e"])
        XCTAssertEqual(NativeTranscript.newer(nil, late), late)
        // After a `reset` the server may have started over: its snapshot wins.
        XCTAssertEqual(NativeTranscript.newer(live, snap(1, ["z"]), force: true).items.map(\.id), ["z"])
        // Then the stream goes on from the snapshot in order, without doubles.
        var next = NativeTranscript.newer(live, same)
        next.apply(try op(#"{"seq":4,"op":"add","item":{"id":"d","type":"assistant_text","text":"dup"}}"#))
        next.apply(try op(#"{"seq":5,"op":"add","item":{"id":"e","type":"assistant_text","text":"e"}}"#))
        XCTAssertEqual(next.items.map(\.id), ["a", "b", "c", "d", "e"])
        XCTAssertEqual(next.items[3].text, "d")
    }

    func testRowIDsStayPutAsARunOfCommandsGrows() throws {
        var t = NativeTranscript(snapshot: NativeSnapshot(seq: 0, items: [], state: nil))
        t.apply(try op(#"{"seq":1,"op":"add","item":{"id":"u1","type":"user_message","text":"go"}}"#))
        t.apply(try shell("s1", 2))
        XCTAssertEqual(t.rows.map(\.id), ["u1", "s1"])
        t.apply(try shell("s2", 3, running: true))
        XCTAssertEqual(t.rows.map(\.id), ["u1", "s1", "s2"], "a running command shows on its own")
        t.apply(try shell("s2", 4))
        XCTAssertEqual(t.rows.map(\.id), ["u1", "s1"], "the run keeps the first command's row id")
        if case .group(_, let m, _) = t.rows[1] { XCTAssertEqual(m.map(\.id), ["s1", "s2"]) } else { XCTFail("not a group") }
        t.apply(try shell("s3", 5))
        t.apply(try op(#"{"seq":6,"op":"add","item":{"id":"x1","type":"assistant_text","text":"Done"}}"#))
        XCTAssertEqual(t.rows.map(\.id), ["u1", "s1", "x1"])
        XCTAssertEqual(Set(t.rows.map(\.id)).count, t.rows.count, "ids are unique")
        // The same items from a snapshot give the same rows.
        let snap = NativeTranscript(snapshot: NativeSnapshot(seq: t.seq, items: t.items.map { item in
            .object(["id": .string(item.id), "type": .string(item.type), "status": .string(item.status ?? "done"),
                     "text": .string(item.text ?? ""), "command": .string(item.command ?? ""),
                     "tool": .object(["name": .string("bash"), "kind": .string(item.toolKind)])])
        }, state: nil))
        XCTAssertEqual(snap.rows.map(\.id), t.rows.map(\.id))
    }

    func testTheCacheKeepsAFullTranscriptOverTheCardsTail() {
        func entry(_ seq: Int64, full: Bool) -> NativeCache.Entry {
            NativeCache.Entry(transcript: NativeTranscript(snapshot: NativeSnapshot(seq: seq, items: [], state: nil)), full: full)
        }
        XCTAssertEqual(NativeCache.merged(nil, entry(3, full: false)), entry(3, full: false))
        XCTAssertEqual(NativeCache.merged(entry(3, full: true), entry(9, full: false)), entry(3, full: true), "a tail never replaces every item")
        XCTAssertEqual(NativeCache.merged(entry(3, full: false), entry(9, full: false)), entry(9, full: false))
        XCTAssertEqual(NativeCache.merged(entry(9, full: false), entry(3, full: false)), entry(9, full: false))
        XCTAssertEqual(NativeCache.merged(entry(9, full: false), entry(3, full: true)), entry(3, full: true))
        XCTAssertEqual(NativeCache.merged(entry(3, full: true), entry(9, full: true)), entry(9, full: true))
    }
}

final class PlanTurnTests: XCTestCase {
    private func transcript(_ json: String) throws -> NativeTranscript {
        let items = try JSONDecoder().decode([JSONValue].self, from: Data(json.utf8))
        return NativeTranscript(snapshot: NativeSnapshot(seq: 1, items: items))
    }

    func testSharedWorkersAndRestarts() throws {
        let messages = try JSONDecoder().decode([PlanMessage].self, from: Data("""
        [{"id":"a","session":"old","text":"same","status":"done","final":"**Answer**"},
         {"id":"b","session":"new","text":"same","status":"running","run":"r","step":"s1"},
         {"id":"q","text":"next","status":"queued"}]
        """.utf8))
        let old = try transcript("""
        [{"id":"before","type":"assistant_text"},
         {"id":"u","type":"user_message","task":"a"},
         {"id":"t","type":"tool_call"},
         {"id":"r","type":"assistant_text","text":"**Answer**"},
         {"id":"e","type":"turn"},
         {"id":"after","type":"assistant_text"},
         {"id":"other","type":"user_message","task":"b"},
         {"id":"private","type":"assistant_text"}]
        """)
        var new = try transcript("""
        [{"id":"u","type":"user_message","task":"other","text":"same"},
         {"id":"p","type":"permission","status":"waiting","request":"other"},
         {"id":"v","type":"user_message","task":"b"},
         {"id":"t","type":"tool_call","status":"running"},
         {"id":"r","type":"assistant_text","text":"Hello"},
         {"id":"ask","type":"permission","status":"waiting","request":"ours"}]
        """)
        new.apply(NativeOp(seq: 2, op: "delta", id: "r", field: "text", append: "!"))
        let turns = PlanTurn.map(messages, transcripts: ["old": old, "new": new])
        XCTAssertEqual(turns.map(\.id), ["a", "b", "q"])
        XCTAssertEqual(turns.map { $0.items.map(\.id) }, [["t", "r", "e"], ["t", "r", "ask"], []])
        XCTAssertNil(turns[0].fallback)
        XCTAssertEqual(turns[1].items[1].text, "Hello!")
        XCTAssertEqual(turns[1].requests, ["ours"])
        XCTAssertEqual(PlanTurn.map(messages, transcripts: [:])[0].fallback, "**Answer**")
    }

    func testUntaggedInputEndsOwnershipAndAnsweredRequestsDisappear() throws {
        let message = PlanMessage(id: "a", text: "hi", status: "waiting", session: "s")
        let t = try transcript("""
        [{"id":"u","type":"user_message","task":"a"},
         {"id":"p","type":"permission","status":"done","request":"old"},
         {"id":"terminal","type":"user_message"},
         {"id":"p2","type":"permission","status":"waiting","request":"other"}]
        """)
        let turn = PlanTurn.map([message], transcripts: ["s": t])[0]
        XCTAssertEqual(turn.items.map(\.id), ["p"])
        XCTAssertTrue(turn.requests.isEmpty)
    }

    func testLateHelperAndUnreadableBoundaryCannotLeakIntoTurn() throws {
        let message = PlanMessage(id: "a", text: "hi", status: "done", session: "s", final: "OK")
        let t = try transcript("""
        [{"id":"h","type":"subagent"},
         {"id":"u","type":"user_message","task":"a"},
         {"id":"late","type":"subagent_message","subagent":"h","text":"unrelated"},
         {"id":"r","type":"assistant_text","text":" OK "},
         {"id":"boundary","type":"user_message","text":42},
         {"id":"wrong","type":"assistant_text"}]
        """)
        let turn = PlanTurn.map([message], transcripts: ["s": t])[0]
        XCTAssertEqual(turn.items.map(\.id), ["r"])
        XCTAssertNil(turn.fallback)
    }

    func testSpokenReplyCanPrecedeTheEndOfTheNativeTurn() throws {
        let m = PlanMessage(id: "a", text: "hi", status: "done", reply: "Spoken", session: "s")
        var t = try transcript("""
        [{"id":"u","type":"user_message","task":"a"},
         {"id":"h","type":"subagent"},
         {"id":"p","type":"permission","parent":"h","status":"waiting","request":"req"}]
        """)
        let open = PlanTurn.map([m], transcripts: ["s": t])[0]
        XCTAssertTrue(open.ownsTail)
        XCTAssertEqual(open.requests, ["req"])
        t.apply(NativeOp(seq: 2, op: "update", id: "p", patch: ["status": .string("done")]))
        t.apply(NativeOp(seq: 3, op: "add", item: .object(["id": .string("e"), "type": .string("turn")])))
        let closed = PlanTurn.map([m], transcripts: ["s": t])[0]
        XCTAssertFalse(closed.ownsTail)
        XCTAssertTrue(closed.requests.isEmpty)
    }
}
