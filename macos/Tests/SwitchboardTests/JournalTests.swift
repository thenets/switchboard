import XCTest
@testable import Switchboard

final class JournalTests: XCTestCase {
    func testFoldsAddsDeltasAndUpdatesInOriginalOrder() {
        let rows = Journal.entries([
            ["op": "add", "item": ["id": "a", "type": "assistant_text", "text": "Hel"]],
            ["op": "add", "item": ["id": "u", "type": "user_message", "text": "Hi"]],
            ["op": "delta", "id": "a", "field": "text", "append": "lo"],
            ["op": "update", "id": "a", "patch": ["text": "Hello!"]],
            ["op": "delta", "id": "a", "field": "text", "append": " 🙂"],
            ["op": "done", "item": ["id": "a", "type": "assistant_text", "text": "Finished"]]
        ])

        XCTAssertEqual(rows.count, 2)
        XCTAssertEqual(rows.map(\.id), ["a", "u"])
        XCTAssertEqual(rows[0].text, "Finished")
        XCTAssertEqual(rows[1].kind, .user)
    }

    func testToolIncludesInputOutputAndStatus() {
        let rows = Journal.entries([
            ["op": "add", "item": [
                "id": "t", "type": "tool_call", "status": "running",
                "tool": ["name": "bash"], "input": ["command": "pwd"],
                "output": ["text": "/tmp"]
            ]]
        ])
        XCTAssertEqual(rows.count, 1)
        XCTAssertEqual(rows[0].kind, .tool)
        XCTAssertEqual(rows[0].label, "bash")
        XCTAssertEqual(rows[0].text, "pwd")
        XCTAssertEqual(rows[0].result, "/tmp")
        XCTAssertEqual(rows[0].status, "running")
    }

    func testIgnoresIncompleteOperationsAndPrivateOrSystemItems() {
        let rows = Journal.entries([
            ["op": "delta", "id": "missing", "field": "text", "append": "x"],
            ["op": "update", "id": "missing", "patch": ["type": "assistant_text"]],
            ["op": "add", "item": ["id": "think", "type": "thinking", "text": "private"]],
            ["op": "add", "item": ["id": "system", "type": "system", "text": "hidden"]],
            ["op": "add", "item": ["id": "n", "type": "notice", "text": "Ready"]],
            ["op": "state", "session": ["busy": true]],
            ["op": "add", "item": ["type": "assistant_text", "text": "missing id"]]
        ])
        XCTAssertEqual(rows.count, 1)
        XCTAssertEqual(rows[0].id, "n")
        XCTAssertEqual(rows[0].kind, .notice)
        XCTAssertEqual(rows[0].text, "Ready")
    }
}
