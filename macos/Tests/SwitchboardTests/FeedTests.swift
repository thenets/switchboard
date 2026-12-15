import XCTest
@testable import Switchboard

final class FeedTests: XCTestCase {
    func testCodexPairsResultsAndSkipsInjectedContext() {
        let rows = Feed.codex([
            ["type": "response_item", "payload": ["type": "message", "role": "user", "content": [["text": "workspace metadata"]]]],
            ["type": "event_msg", "payload": ["type": "item_completed", "item": ["type": "UserMessage", "content": [["text": "Test it"]]]]],
            ["type": "response_item", "payload": ["type": "function_call", "call_id": "call", "name": "build", "arguments": "{}"]],
            ["type": "response_item", "payload": ["type": "reasoning", "summary": "hidden"]],
            ["type": "response_item", "payload": ["type": "function_call_output", "call_id": "call", "output": "Passed"]],
            ["type": "response_item", "payload": ["type": "message", "role": "assistant", "content": [["text": "Done"]]]]
        ])
        XCTAssertEqual(rows.map(\.text), ["Test it", "{}", "Done"])
        XCTAssertEqual(rows[1].result, "Passed")
        XCTAssertEqual(rows[1].label, "build")
    }

    func testClaudeBlocksAndFailedTool() {
        let rows = Feed.claude([
            ["type": "user", "message": ["content": "Start"]],
            ["type": "assistant", "message": ["content": [
                ["type": "thinking", "thinking": "hidden"],
                ["type": "text", "text": "Checking"],
                ["type": "tool_use", "name": "Read", "id": "c", "input": ["path": "notes"]]
            ]]],
            ["type": "user", "message": ["content": [
                ["type": "tool_result", "tool_use_id": "c", "content": [["type": "text", "text": "Missing"]], "is_error": true]
            ]]]
        ])
        XCTAssertEqual(rows.map(\.kind), [.user, .assistant, .tool])
        XCTAssertEqual(rows.last?.result, "Missing")
        XCTAssertEqual(rows.last?.status, "Failed")
    }

    func testOpenCodeExplicitSessionAndTool() {
        XCTAssertEqual(Discovery.harness(in: "/usr/local/bin/opencode.exe run"), .opencode)
        XCTAssertEqual(Discovery.openCodeSource("opencode -s ses_123"), .openCode("ses_123"))
        XCTAssertNil(Discovery.openCodeSource("opencode run -- --session ses_123"))
        let rows = OpenCodeFeed.entries("a", role: "assistant", object: ["content": [
            ["type": "text", "text": "Ready"],
            ["type": "tool", "name": "ls", "state": ["content": [["text": "file"]], "status": "completed"]]
        ]])
        XCTAssertEqual(rows.map(\.kind), [.assistant, .tool])
        XCTAssertEqual(rows.last?.result, "file")
    }

    func testIgnoresPartialWriteUntilComplete() throws {
        let file = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: file) }
        let record = #"{"type":"user","message":{"content":"Hi"}}"#
        try Data((record + "\n" + record.dropLast()).utf8).write(to: file)
        XCTAssertEqual(try Feed.read(.claude(file)).map(\.text), ["Hi"])
    }
}
