import AVFoundation
import XCTest
@testable import Switchboard

/// The Voice Prompt mark: which state each part of the app shows, and how
/// its bars move (the identity's keyframes, and the live level).
@MainActor
final class MarkTests: XCTestCase {
    // MARK: state mapping

    func testCallPhases() {
        let expected: [(CallController.Phase, MarkState)] = [
            (.connecting, .idle), (.listening, .listening), (.asking, .listening),
            (.sending, .working), (.waiting, .working), (.speaking, .replying),
            (.muted, .idle), (.ended, .idle),
        ]
        for (phase, state) in expected {
            XCTAssertEqual(MarkState(phase: phase), state, "\(phase)")
        }
    }

    func testOrbMoods() {
        XCTAssertEqual(MarkState(mood: .connecting), .idle)
        XCTAssertEqual(MarkState(mood: .listening), .listening)
        XCTAssertEqual(MarkState(mood: .thinking), .working)
        XCTAssertEqual(MarkState(mood: .speaking), .replying)
        XCTAssertEqual(MarkState(mood: .muted), .idle)
        // The demo switch and a live call agree.
        for phase: CallController.Phase in [.connecting, .listening, .asking, .sending, .waiting, .speaking, .muted] {
            XCTAssertEqual(MarkState(mood: OrbMood(phase)), MarkState(phase: phase), "\(phase)")
        }
    }

    func testSessionStatuses() {
        for busy in ["busy", "running", "starting"] {
            XCTAssertEqual(MarkState(sessionStatus: busy), .working, busy)
        }
        for other in ["idle", "done", "waiting", "", "stopped"] {
            XCTAssertEqual(MarkState(sessionStatus: other), .idle, other)
        }
        XCTAssertEqual(MarkState(sessionStatus: nil), .idle)
    }

    func testEnvironmentHook() {
        XCTAssertEqual(MarkState.fromEnvironment(["SB_MARK_STATE": "listening"]), .listening)
        XCTAssertEqual(MarkState.fromEnvironment(["SB_MARK_STATE": "replying"]), .replying)
        XCTAssertNil(MarkState.fromEnvironment(["SB_MARK_STATE": "nonsense"]))
        XCTAssertNil(MarkState.fromEnvironment([:]))
    }

    // MARK: the identity's keyframes

    func testCurves() {
        XCTAssertEqual(MarkMotion.easeInOut(0), 0)
        XCTAssertEqual(MarkMotion.easeInOut(1), 1)
        XCTAssertEqual(MarkMotion.easeInOut(0.5), 0.5, accuracy: 1e-6, "ease-in-out is symmetric")
        XCTAssertLessThan(MarkMotion.easeInOut(0.2), 0.2, "slow out of the start")
        XCTAssertGreaterThan(MarkMotion.ease(0.5), 0.75, "CSS ease is front-loaded")
    }

    func testIdle() {
        // The cursor: on for 56 % of 1.1 s.
        XCTAssertTrue(MarkMotion.cursorOn(.idle, at: 0))
        XCTAssertTrue(MarkMotion.cursorOn(.idle, at: 0.6))
        XCTAssertFalse(MarkMotion.cursorOn(.idle, at: 0.62))
        XCTAssertTrue(MarkMotion.cursorOn(.idle, at: 1.1))
        // Bars breathe 0.8…1 over 3.6 s, a third of a period apart.
        XCTAssertEqual(MarkMotion.barScale(.idle, bar: 0, at: 0), 0.8, accuracy: 1e-6)
        XCTAssertEqual(MarkMotion.barScale(.idle, bar: 0, at: 1.8), 1, accuracy: 1e-6)
        XCTAssertEqual(MarkMotion.barScale(.idle, bar: 1, at: 0), MarkMotion.barScale(.idle, bar: 0, at: 1.2), accuracy: 1e-6)
        for t in stride(from: 0.0, to: 4, by: 0.05) {
            for i in 0..<3 {
                XCTAssertTrue((0.8 - 1e-9...1 + 1e-9).contains(MarkMotion.barScale(.idle, bar: i, at: t)))
            }
        }
        XCTAssertEqual(MarkMotion.chevronShift(.idle, at: 0.45), 0)
        XCTAssertEqual(MarkMotion.chevronOpacity(.idle), 1)
    }

    func testListeningWithoutALevelSwingsTheWholeRange() {
        // Bar 1: 0.46 s each way, alternating.
        XCTAssertEqual(MarkMotion.barScale(.listening, bar: 0, at: 0), 0.35, accuracy: 1e-6)
        XCTAssertEqual(MarkMotion.barScale(.listening, bar: 0, at: 0.46), 1.25, accuracy: 1e-6)
        XCTAssertEqual(MarkMotion.barScale(.listening, bar: 0, at: 0.92), 0.35, accuracy: 1e-6)
        // The chevron leans 3 units at the middle of its 0.9 s.
        XCTAssertEqual(MarkMotion.chevronShift(.listening, at: 0.45), 3, accuracy: 1e-6)
        XCTAssertEqual(MarkMotion.chevronShift(.listening, at: 0), 0, accuracy: 1e-6)
        XCTAssertTrue(MarkMotion.cursorOn(.listening, at: 0.7), "the cursor holds steady")
    }

    func testWorkingAndReplying() {
        XCTAssertFalse(MarkMotion.cursorOn(.working, at: 0.3), "0.5 s blink")
        XCTAssertTrue(MarkMotion.cursorOn(.working, at: 0.5))
        XCTAssertEqual(MarkMotion.chevronOpacity(.working), 0.45)
        XCTAssertEqual(MarkMotion.chevronOpacity(.replying), 0.45)
        XCTAssertEqual(MarkMotion.barScale(.replying, bar: 0, at: 0), 0.55, accuracy: 1e-6)
        XCTAssertEqual(MarkMotion.barScale(.replying, bar: 0, at: 0.8), 1.05, accuracy: 1e-6)
    }

    // MARK: following the level

    func testBarsFollowTheLevel() {
        let range = MarkMotion.talkRange
        // Silence: the bottom, whatever the rhythm.
        for r in [0.0, 0.5, 1.0] {
            XCTAssertEqual(MarkMotion.follow(0, range: range, rhythm: r), range.lowerBound, accuracy: 1e-9)
        }
        // Full voice: near the top, the rhythm still moving it.
        XCTAssertEqual(MarkMotion.follow(1, range: range, rhythm: 1), range.upperBound, accuracy: 1e-9)
        XCTAssertGreaterThan(MarkMotion.follow(1, range: range, rhythm: 0), 0.9)
        // Louder is taller.
        var last = 0.0
        for l in stride(from: 0.0, through: 1, by: 0.1) {
            let v = MarkMotion.follow(l, range: range, rhythm: 0.5)
            XCTAssertGreaterThanOrEqual(v, last)
            last = v
        }
        // Out-of-range levels are clamped.
        XCTAssertEqual(MarkMotion.follow(3, range: range, rhythm: 1), range.upperBound, accuracy: 1e-9)
        XCTAssertEqual(MarkMotion.follow(-1, range: range, rhythm: 1), range.lowerBound, accuracy: 1e-9)
        XCTAssertEqual(MarkMotion.barScale(.listening, bar: 1, at: 0.3, level: 0), 0.35, accuracy: 1e-9)
    }

    /// The level the bars read is the meter's smoothed one: a word makes
    /// the bars jump within a frame or three, and they settle after it.
    func testSmoothedLevelDrivesTheBars() {
        let level = AudioLevel()
        let t0 = Date()
        func bar(_ dt: Double) -> Double {
            MarkMotion.barScale(.listening, bar: 0, at: 0.46, level: level.smoothed(at: t0.addingTimeInterval(dt)))
        }
        XCTAssertEqual(bar(0), 0.35, accuracy: 1e-9)
        level.set(1)
        // At 30 fps: three frames in, most of the way up.
        XCTAssertGreaterThan(bar(0.1), 1.1)
        level.set(0)
        let falling = bar(0.2)
        XCTAssertGreaterThan(falling, 0.6, "falls more slowly than it rose")
        XCTAssertLessThan(bar(1.2), 0.4, "settled a second later")
    }

    // MARK: working's characters

    func testRainIsSeededAndBounded() {
        let a = MarkRain(seed: 7), b = MarkRain(seed: 7)
        XCTAssertEqual(a.grid, b.grid)
        XCTAssertEqual(a.heads, [0, 3, 6])
        for _ in 0..<50 { a.step(); b.step() }
        XCTAssertEqual(a.grid, b.grid)
        XCTAssertEqual(a.heads, b.heads)
        XCTAssertTrue(a.heads.allSatisfy { (0..<MarkRain.rows).contains($0) })
        XCTAssertEqual(a.grid.count, 3)
        XCTAssertTrue(a.grid.allSatisfy { $0.count == 4 && $0.allSatisfy(MarkRain.characters.contains) })
    }

    func testRainTrailFades() {
        let r = MarkRain(seed: 1)
        // Column 0's head is row 0: bright, then nothing above it is lit
        // except the far end of the trail (rows 1–3 are 7, 6, 5 behind).
        XCTAssertEqual(r.cell(column: 0, row: 0).opacity, 1)
        XCTAssertTrue(r.cell(column: 0, row: 0).head)
        XCTAssertEqual(r.cell(column: 0, row: 1).opacity, MarkRain.rest)
        // Column 1's head is row 3: rows 2, 1, 0 trail it at 0.9, 0.6, 0.35.
        XCTAssertEqual(r.cell(column: 1, row: 3).opacity, 1)
        XCTAssertEqual(r.cell(column: 1, row: 2).opacity, 0.9)
        XCTAssertEqual(r.cell(column: 1, row: 0).opacity, 0.35)
    }

    func testRainAdvancesOnItsOwnClock() {
        let r = MarkRain(seed: 3)
        r.advance(to: 100)
        let start = r.grid
        r.advance(to: 100.05)
        XCTAssertEqual(r.grid, start, "within one 80 ms tick nothing changes")
        r.advance(to: 101)
        XCTAssertNotEqual(r.grid, start)
    }
}
