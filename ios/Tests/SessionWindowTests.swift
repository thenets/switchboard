import XCTest
@testable import Switchboard

final class SessionWindowTests: XCTestCase {
    private struct Row: Identifiable {
        let id: String
    }

    private func rows(_ count: Int) -> [Row] {
        (0..<count).map { Row(id: String($0)) }
    }

    func testEveryRowIsReachableInBothDirections() {
        for count in [0, 1, 48, 49, 100, 3500] {
            let items = rows(count)
            var window = SessionWindow()
            XCTAssertEqual(window.range(in: items).upperBound, count)
            window.hold(items)
            for backwards in [true, false] {
                var seen: Set<String> = []
                for _ in 0...count {
                    let range = window.range(in: items)
                    XCTAssertLessThanOrEqual(range.count, 48)
                    seen.formUnion(items[range].map(\.id))
                    let visible = Set((backwards ? items[range].prefix(6) : items[range].suffix(6)).map(\.id))
                    window.move(in: items, visible: visible)
                    let updated = window.range(in: items)
                    XCTAssertTrue(visible.isSubset(of: Set(items[updated].map(\.id))))
                    if updated == range { break }
                }
                XCTAssertEqual(seen.count, count)
            }
        }
    }

    func testLiveAppendAndRegroupingPreserveHistory() {
        var items = rows(200)
        var window = SessionWindow()
        window.hold(items)
        window.move(in: items, visible: ["153", "154"])
        let previous = items[window.range(in: items)].map(\.id)
        items += rows(80).map { Row(id: "live-" + $0.id) }
        items.removeFirst(5)
        XCTAssertEqual(items[window.range(in: items)].map(\.id), previous)
        window.move(in: items, visible: ["stale"])
        XCTAssertEqual(items[window.range(in: items)].map(\.id), previous)
        window = SessionWindow()
        XCTAssertEqual(items[window.range(in: items)].last?.id, "live-79")
        XCTAssertEqual(window.range(in: rows(3)), 0..<3)
    }
}
