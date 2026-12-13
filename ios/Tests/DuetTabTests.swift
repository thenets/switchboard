import XCTest
@testable import Switchboard

/// The bottom tabs (TN-501): Chat, Tasks and Sessions; a saved name of a
/// tab that no longer exists ("make") opens Chat instead of failing.
final class DuetTabTests: XCTestCase {
    func testTabsAreChatTasksSessions() {
        XCTAssertEqual(DuetTab.allCases, [.chat, .tasks, .sessions])
    }

    func testSavedNames() {
        XCTAssertEqual(DuetTab(saved: "tasks"), .tasks)
        XCTAssertEqual(DuetTab(saved: "sessions"), .sessions)
        XCTAssertEqual(DuetTab(saved: "chat"), .chat)
        XCTAssertEqual(DuetTab(saved: "make"), .chat)
        XCTAssertEqual(DuetTab(saved: ""), .chat)
        XCTAssertEqual(DuetTab(saved: nil), .chat)
        XCTAssertEqual(DuetTab(saved: "Tasks"), .chat)
    }
}
