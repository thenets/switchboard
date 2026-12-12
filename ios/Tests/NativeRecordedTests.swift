import XCTest
@testable import Switchboard

/// Real opencode sessions as the server folds them (docs/native-sessions.md
/// §10): `opencode-snapshot.json` and `opencode-ops.jsonl` are one live run's
/// `/items` and its stream ops (TestLiveStructuredOpencode, 2026-12-12);
/// `opencode-full.json` and `opencode-running.json` are
/// internal/native/testdata/opencode-session.jsonl folded whole and cut
/// while a helper and a background job run.
final class NativeRecordedTests: XCTestCase {
    private func data(_ name: String) throws -> Data {
        let url = try XCTUnwrap(Bundle(for: NativeRecordedTests.self).url(forResource: name, withExtension: nil),
                                "\(name) is not in the test bundle")
        return try Data(contentsOf: url)
    }

    private func snapshot(_ name: String) throws -> NativeTranscript {
        NativeTranscript(snapshot: try JSONDecoder().decode(NativeSnapshot.self, from: data(name)))
    }

    private func kinds(_ rows: [NativeRow]) -> [String] {
        rows.map { row in
            switch row {
            case .inbound: "inbound"
            case .text: "text"
            case .thinking: "thinking"
            case .tool(let i): i.isFailed ? "failed" : i.isRunning ? "running" : "tool:\(i.toolKind)"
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
    }

    func testLiveSnapshotDecodes() throws {
        let t = try snapshot("opencode-snapshot.json")
        XCTAssertEqual(t.seq, 69)
        XCTAssertEqual(t.state.status, "idle")
        XCTAssertEqual(t.state.busy, false)
        XCTAssertEqual(t.items.count, 12, "every item decodes")
        let user = try XCTUnwrap(t.items.first { $0.type == "user_message" })
        XCTAssertEqual(user.origin, "luiz")
        let shell = try XCTUnwrap(t.items.first { $0.isShell && $0.commandText == "wc -l notes.txt" })
        XCTAssertEqual(shell.output?.text, "2 notes.txt\n")
        XCTAssertEqual(shell.rowVerb, "Ran")
        let edit = try XCTUnwrap(t.items.first { $0.toolKind == "edit" })
        XCTAssertEqual(edit.rowVerb, "Edited")
        XCTAssertEqual(edit.rowObject, "notes.txt")
        XCTAssertEqual(edit.diffCounts.added, 1)
        XCTAssertEqual(edit.diffCounts.removed, 1)
        let file = try XCTUnwrap(edit.files?.first)
        XCTAssertEqual(file.path, "notes.txt")
        XCTAssertEqual(NativeFormat.diffLines(file.patch ?? ""),
                       [.hunk("@@ -1,2 +1,2 @@"), .context(" alpha"), .removed("-beta"), .added("+BETA")])
        let perm = try XCTUnwrap(t.items.first { $0.type == "permission" })
        XCTAssertEqual(perm.action, "edit")
        XCTAssertEqual(perm.answer, "once")
        XCTAssertEqual(perm.call, edit.id)
        XCTAssertEqual(perm.permissionText, "Allowed · Edit notes.txt")
        XCTAssertTrue(kinds(t.rows).contains("permission"))
        XCTAssertEqual(kinds(t.rows).last, "turn")
    }

    /// Folding the stream's ops from nothing ends where `/items` is.
    func testLiveOpsFoldToTheSnapshot() throws {
        let snap = try snapshot("opencode-snapshot.json")
        var t = NativeTranscript()
        let lines = String(decoding: try data("opencode-ops.jsonl"), as: UTF8.self).split(separator: "\n")
        XCTAssertEqual(lines.count, 69)
        for line in lines {
            t.apply(try JSONDecoder().decode(NativeOp.self, from: Data(line.utf8)))
        }
        XCTAssertEqual(t.seq, snap.seq)
        XCTAssertEqual(t.items, snap.items)
        XCTAssertEqual(t.state, snap.state)
    }

    func testRecordedSessionRows() throws {
        let t = try snapshot("opencode-full.json")
        XCTAssertEqual(kinds(t.rows), [
            "inbound", "thinking", "tool:shell", "tool:read", "tool:edit", "permission", "text", "turn",
            "inbound", "thinking", "tool:shell", "background", "helpers1", "failed", "text", "turn",
            "helperMessage", "notice", "thinking", "text", "turn", "notice", "text", "turn",
            "inbound", "thinking", "failed", "turn",
        ])
        // The subagent call is the helpers card; its own call stays inside it.
        XCTAssertFalse(t.rows.contains { if case .tool(let i) = $0 { i.toolKind == "subagent" } else { false } })
        let helper = try XCTUnwrap(t.items.first { $0.type == "subagent" })
        XCTAssertEqual(helper.status, "done")
        XCTAssertEqual(helper.helperTitle, "Run wc -c notes.txt")
        XCTAssertEqual(t.items.filter { $0.parent == helper.id }.count, 2)
        let cat = try XCTUnwrap(t.items.first { $0.commandText == "cat missing-file.txt" })
        XCTAssertTrue(cat.isFailed)
        XCTAssertEqual(cat.exit, 1)
        let job = try XCTUnwrap(t.items.first { $0.type == "background" })
        XCTAssertEqual(job.status, "done")
        XCTAssertTrue(job.output_tail?.contains("tick 3") ?? false, job.output_tail ?? "")
    }

    func testRunningSessionState() throws {
        let t = try snapshot("opencode-running.json")
        XCTAssertEqual(t.state.busy, true)
        XCTAssertEqual(t.runningCount, 2)
        XCTAssertEqual(t.state.activity, "Running wc -c notes.txt")
        XCTAssertEqual(t.running.filter(\.isRunning).map(\.type), ["background", "subagent"])
    }

    /// The floating card of a structured session: the last message and what
    /// followed, then the live status; never the terminal.
    func testCardPreviewOfARunningSession() throws {
        let items = CardPreview.items(native: try snapshot("opencode-running.json"))
        XCTAssertEqual(items.first?.kind, .user)
        XCTAssertTrue(items.first?.text.hasPrefix("Three things") ?? false)
        XCTAssertEqual(items.last, PreviewItem(kind: .status, text: "Running wc -c notes.txt"))
        let tools = items.filter { $0.kind == .tool }.map(\.text)
        XCTAssertTrue(tools.contains("Ran for i in 1 2 3; do echo tick $i; sleep 2; done"), "\(tools)")
        XCTAssertTrue(tools.contains("Helper: Run wc -c notes.txt"), "\(tools)")
        XCTAssertTrue(tools.contains("Failed · Ran cat missing-file.txt"), "\(tools)")
    }

    func testCardPreviewOfAnIdleSession() throws {
        let items = CardPreview.items(native: try snapshot("opencode-snapshot.json"))
        XCTAssertEqual(items.first?.kind, .user)
        XCTAssertFalse(items.contains { $0.kind == .status }, "no status line once idle")
        XCTAssertEqual(items.last?.kind, .reply)
        XCTAssertTrue(items.contains(PreviewItem(kind: .tool, text: "Edited notes.txt")))
        XCTAssertTrue(items.contains(PreviewItem(kind: .tool, text: "Allowed · Edit notes.txt")))
    }

    func testWaitingPermissionRow() throws {
        let snap = try JSONDecoder().decode(NativeSnapshot.self, from: Data(#"""
        {"seq":9,"state":{"status":"waiting","busy":true,"activity":"Waiting for you: Run rm -rf build"},"items":[
          {"id":"u1","type":"user_message","origin":"luiz","text":"clean up"},
          {"id":"c1","type":"tool_call","status":"waiting","tool":{"name":"shell","kind":"shell"},"command":"rm -rf build"},
          {"id":"p1","type":"permission","status":"waiting","action":"bash","request":"per_1","title":"Run rm -rf build","command":"rm -rf build","call":"c1"}
        ]}
        """#.utf8))
        let t = NativeTranscript(snapshot: snap)
        let p = try XCTUnwrap(t.items.first { $0.id == "p1" })
        XCTAssertEqual(p.permissionText, "Waiting for you · Run rm -rf build")
        XCTAssertTrue(p.isRunning)
        XCTAssertEqual(CardPreview.items(native: t).last, PreviewItem(kind: .status, text: "Waiting for you: Run rm -rf build"))
    }

    func testStreamControlOps() throws {
        var t = try snapshot("opencode-snapshot.json")
        let reset = try JSONDecoder().decode(NativeOp.self, from: Data(#"{"seq":0,"op":"reset"}"#.utf8))
        XCTAssertEqual(reset.op, "reset")
        t.apply(reset)
        XCTAssertEqual(t.seq, 69, "reset is the caller's to handle")
        t.apply(try JSONDecoder().decode(NativeOp.self, from: Data(#"{"seq":70,"op":"noop"}"#.utf8)))
        XCTAssertEqual(t.seq, 70)
        XCTAssertEqual(t.items.count, 12)
    }

    func testSessionMode() throws {
        let list = try JSONDecoder().decode([AgentSession].self, from: Data(#"""
        [{"id":"s1","agent":"opencode","dir":"/work/x","status":"idle","mode":"structured"},
         {"id":"s2","agent":"opencode","dir":"/work/x","status":"idle","mode":"terminal","mode_note":"image without sb-relay"},
         {"id":"s3","agent":"claude","dir":"/work/x","status":"idle"}]
        """#.utf8))
        XCTAssertEqual(list.map(\.isStructured), [true, false, false])
        XCTAssertEqual(list[1].mode_note, "image without sb-relay")
    }

    func testRecordedSampleDecodes() throws {
        let t = NativeSample.transcript(recorded: true)
        XCTAssertEqual(t.state.busy, true)
        XCTAssertEqual(t.state.host, "mymac")
        XCTAssertEqual(t.items.count, try snapshot("opencode-running.json").items.count)
    }
}
