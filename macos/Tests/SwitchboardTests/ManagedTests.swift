import XCTest
@testable import Switchboard

final class ManagedTests: XCTestCase {
    func testOnlyLiveLocalPanesWithSupportedHarnesses() throws {
        let registry = """
        {"channels":[{"id":"abc","name":"Research"}],"sessions":[
          {"id":"1","agent":"custom","harness":"opencode","channel":"abc","terminal":"sb-1",
           "status":"busy","active_at":"2026-12-13T10:00:00.123456Z"},
          {"id":"2","agent":"codex","terminal":"sb-2","machine":"remote"},
          {"id":"3","agent":"claude","terminal":"sb-3"},
          {"id":"4","agent":"claude","terminal":"sb-4"},
          {"id":"5","agent":"main","terminal":"sb-5"},
          {"id":"6","agent":"codex","terminal":"sb-6","status":"lost"}
        ]}
        """
        let rows = try Managed.decode(Data(registry.utf8), panes: """
        sb-1 25 0
        sb-2 26 0
        sb-3 27 1
        sb-5 28 0
        sb-6 30 0
        """)
        XCTAssertEqual(rows.map(\.id), ["1"])
        XCTAssertEqual(rows.first?.channel, "Research")
        XCTAssertEqual(rows.first?.pid, 25)
        XCTAssertEqual(rows.first?.status, .working)
        XCTAssertNotNil(rows.first?.updated)
    }
}
