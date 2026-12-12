import XCTest
@testable import Switchboard

final class FloatingTests: XCTestCase {
    // MARK: TerminalText

    func testOpencodeOutputDropsInputBoxAndSidePanel() {
        let rows = TerminalText.output(opencodeScreen)
        XCTAssertEqual(rows.last?.trimmingCharacters(in: .whitespaces), "Build · Big Pickle · 6.5s · 156.2 tok/s")
        XCTAssertFalse(rows.contains { $0.contains("Getting started") || $0.contains("ctrl+p") || $0.contains("▀") })
        XCTAssertFalse(rows.contains { $0.contains("7,003 tokens") }, "side panel")
        XCTAssertTrue(rows.allSatisfy { $0.count <= TerminalText.columns })
        // The transcript box at the top stays.
        XCTAssertTrue(rows.contains { $0.contains("[voice] In one sentence") })
    }

    func testTailIsTheLastRowsWithoutSharedIndent() {
        let rows = TerminalText.tail(opencodeScreen, count: 3)
        XCTAssertEqual(rows.count, 3)
        XCTAssertTrue(rows[0].hasPrefix("This is a small Go library"), rows[0])
        XCTAssertTrue(rows[1].hasPrefix("Panic/Fatal"), rows[1])
        XCTAssertEqual(rows[2], "Build · Big Pickle · 6.5s · 156.2 tok/s")
    }

    func testClaudeCodeStyleBoxes() {
        let rounded = """
          ⏺ All 12 tests pass.

          ╭──────────────────────╮
          │ >                    │
          ╰──────────────────────╯
            ? for shortcuts
        """
        XCTAssertEqual(TerminalText.tail(rounded, count: 5), ["⏺ All 12 tests pass."])
        let ruled = """
        ⏺ Done: the build is green.

        ────────────────────────
        >
        ────────────────────────
          ⏵⏵ accept edits on
        """
        XCTAssertEqual(TerminalText.tail(ruled, count: 5), ["⏺ Done: the build is green."])
    }

    func testPlainScreenIsKept() {
        let s = "$ ls\na  b\n$ \n\n\n"
        XCTAssertEqual(TerminalText.output(s), ["$ ls", "a  b", "$"])
        XCTAssertEqual(TerminalText.trimmed("x   \n\n"), ["x"])
        XCTAssertEqual(TerminalText.tail("", count: 4), [])
    }

    // MARK: FloatingPicker

    private func w(_ id: String, _ waiting: Bool = false) -> FloatingPicker.Worker { .init(id: id, waiting: waiting) }
    private let t0 = Date(timeIntervalSince1970: 1000)

    func testFlipWrapsAround() {
        var p = FloatingPicker()
        p.update([w("a"), w("b"), w("c")], now: t0)
        XCTAssertEqual(p.selectedID, "a")
        p.flip(-1, now: t0)
        XCTAssertEqual(p.selectedID, "c")
        p.flip(1, now: t0)
        p.flip(1, now: t0)
        XCTAssertEqual(p.selectedID, "b")
        XCTAssertEqual(p.index, 1)
    }

    func testKeepsSelectionWhenListChanges() {
        var p = FloatingPicker()
        p.update([w("a"), w("b")], now: t0)
        p.flip(1, now: t0)
        p.update([w("new"), w("a"), w("b")], now: t0)
        XCTAssertEqual(p.selectedID, "b")
    }

    func testFallsBackWhenShownWorkerEnds() {
        var p = FloatingPicker()
        p.update([w("a"), w("b"), w("c")], now: t0)
        p.flip(1, now: t0)
        p.update([w("a"), w("c")], now: t0)
        XCTAssertEqual(p.selectedID, "c")
        p.update([w("a")], now: t0)
        XCTAssertEqual(p.selectedID, "a")
        p.update([], now: t0)
        XCTAssertNil(p.selectedID)
        XCTAssertNil(p.index)
        p.flip(1, now: t0) // nothing to flip
        XCTAssertNil(p.selectedID)
    }

    func testJumpsToWorkerThatStartsWaiting() {
        var p = FloatingPicker()
        p.update([w("a"), w("b")], now: t0)
        p.update([w("a"), w("b", true)], now: t0.addingTimeInterval(30))
        XCTAssertEqual(p.selectedID, "b")
        // Still waiting: no further jumps once he flips away.
        p.flip(1, now: t0.addingTimeInterval(31))
        p.update([w("a"), w("b", true)], now: t0.addingTimeInterval(60))
        XCTAssertEqual(p.selectedID, "a")
    }

    func testNoJumpRightAfterAFlipByHand() {
        var p = FloatingPicker()
        p.update([w("a"), w("b"), w("c")], now: t0)
        p.flip(1, now: t0)
        p.update([w("a"), w("b"), w("c", true)], now: t0.addingTimeInterval(5))
        XCTAssertEqual(p.selectedID, "b")
    }

    func testAlreadyWaitingAtFirstLookIsShown() {
        var p = FloatingPicker()
        p.update([w("a"), w("b", true)], now: t0)
        XCTAssertEqual(p.selectedID, "b")
    }
}
