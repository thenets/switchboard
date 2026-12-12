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

    // MARK: FloatLayout

    private let card = CGSize(width: 200, height: 150)
    private let area = CGSize(width: 400, height: 600)

    func testReleasedInsideSnapsToTheNearerSide() {
        let (r, rs) = FloatLayout.settle(predicted: CGPoint(x: 210, y: 300), size: card, area: area)
        XCTAssertEqual(rs, .none)
        XCTAssertEqual(r, CGPoint(x: 400 - FloatLayout.margin - 100, y: 300), "right of center: the right edge")
        let (l, ls) = FloatLayout.settle(predicted: CGPoint(x: 150, y: 250), size: card, area: area)
        XCTAssertEqual(ls, .none)
        XCTAssertEqual(l, CGPoint(x: FloatLayout.margin + 100, y: 250), "left of center: the left edge")
    }

    func testClampedInsideTheArea() {
        let (c, side) = FloatLayout.settle(predicted: CGPoint(x: 20, y: -50), size: card, area: area)
        XCTAssertEqual(side, .none, "30 % past the side does not tuck")
        XCTAssertEqual(c, CGPoint(x: 116, y: 91))
    }

    func testTucksIntoEitherSide() {
        let (r, rs) = FloatLayout.settle(predicted: CGPoint(x: 400, y: 300), size: card, area: area)
        XCTAssertEqual(rs, .trailing)
        XCTAssertEqual(r.x, 400 - FloatLayout.strip + 100)
        let (l, ls) = FloatLayout.settle(predicted: CGPoint(x: -10, y: 300), size: card, area: area)
        XCTAssertEqual(ls, .leading)
        XCTAssertEqual(l.x, FloatLayout.strip - 100)
        XCTAssertEqual(l.y, 300)
    }

    func testStoredPositionRoundTrips() {
        let p = CGPoint(x: 150, y: 400)
        let f = FloatLayout.fractions(p, size: card, area: area)
        let back = FloatLayout.center(fx: f.fx, fy: f.fy, side: .none, size: card, area: area)
        XCTAssertEqual(back.x, p.x, accuracy: 0.001)
        XCTAssertEqual(back.y, p.y, accuracy: 0.001)
        // Nonsense stored values still land on screen.
        let odd = FloatLayout.center(fx: .nan, fy: 7, side: .none, size: card, area: area)
        XCTAssertEqual(odd, CGPoint(x: 284, y: 509))
        // A tiny area does not produce NaN.
        let tiny = FloatLayout.center(fx: 0.5, fy: 0.5, side: .none, size: card, area: CGSize(width: 10, height: 10))
        XCTAssertFalse(tiny.x.isNaN || tiny.y.isNaN)
    }

    func testStackOrder() {
        let s = FloatLayout.stack(ids: ["a", "b", "c", "d"], selected: "c")
        XCTAssertEqual(s.map(\.id), ["c", "d", "a"])
        XCTAssertEqual(s.map(\.depth), [0, 1, 2])
        XCTAssertEqual(FloatLayout.stack(ids: ["a", "b"], selected: "b").map(\.id), ["b", "a"])
        XCTAssertTrue(FloatLayout.stack(ids: [], selected: nil).isEmpty)
        XCTAssertTrue(FloatLayout.stack(ids: ["a"], selected: "zz").isEmpty)
    }

    // MARK: The card is never blank (session-native.md §11)

    private func transcript(_ items: [[String: JSONValue]], state: NativeState? = nil) -> NativeTranscript {
        NativeTranscript(snapshot: NativeSnapshot(seq: 1, items: items.map { .object($0) }, state: state))
    }

    func testABusySessionAlwaysHasItsStatusLine() {
        // Nothing in the tail, the session list says it works.
        XCTAssertEqual(CardPreview.items(native: transcript([]), status: "busy"),
                       [PreviewItem(kind: .status, text: "Working…")])
        // Only rows the card skips (thinking, a turn line), state not yet busy.
        let skipped = transcript([["id": .string("k"), "type": .string("thinking")],
                                  ["id": .string("t"), "type": .string("turn"), "outcome": .string("done")]])
        XCTAssertEqual(CardPreview.items(native: skipped, status: "busy"), [PreviewItem(kind: .status, text: "Working…")])
        XCTAssertEqual(CardPreview.items(native: skipped, status: "waiting"), [PreviewItem(kind: .status, text: "Waiting for you")])
        // Idle with nothing to show: still a line, never an empty card.
        XCTAssertEqual(CardPreview.items(native: skipped, status: "idle"), [PreviewItem(kind: .status, text: "Idle")])
        // The transcript's own state gives the activity.
        let busy = transcript([], state: NativeState(status: "busy", busy: true, activity: "Running ls"))
        XCTAssertEqual(CardPreview.items(native: busy, status: "idle").last, PreviewItem(kind: .status, text: "Running ls"))
        let waiting = transcript([], state: NativeState(status: "waiting", busy: false))
        XCTAssertEqual(CardPreview.items(native: waiting).last, PreviewItem(kind: .status, text: "Waiting for you"))
    }

    func testTheLatestLinesComeLastAndTheStatusLineAfterThem() {
        let t = transcript([["id": .string("u"), "type": .string("user_message"), "text": .string("go")],
                            ["id": .string("x"), "type": .string("assistant_text"), "text": .string("On it")]])
        XCTAssertEqual(CardPreview.items(native: t, status: "busy"), [
            PreviewItem(kind: .user, text: "go"), PreviewItem(kind: .reply, text: "On it"),
            PreviewItem(kind: .status, text: "Working…"),
        ])
        // Idle with content: no status line under it.
        XCTAssertEqual(CardPreview.items(native: t, status: "idle").map(\.kind), [.user, .reply])
        // A long run keeps its newest lines, not the first ones.
        var many: [[String: JSONValue]] = [["id": .string("u"), "type": .string("user_message"), "text": .string("go")]]
        for k in 0..<30 { many.append(["id": .string("x\(k)"), "type": .string("assistant_text"), "text": .string("line \(k)")]) }
        let tail = CardPreview.items(native: transcript(many), status: "busy")
        XCTAssertEqual(tail.dropLast().last?.text, "line 29")
        XCTAssertEqual(tail.last?.kind, .status)
    }
}
