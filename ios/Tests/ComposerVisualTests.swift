import XCTest
@testable import Switchboard

/// The composer's and the voice orb's measured values (docs/design/composer.md).
@MainActor
final class ComposerVisualTests: XCTestCase {
    func testDictationWaveScrollsAt100PointsPerSecond() {
        XCTAssertEqual(WaveSamples.speed, 100)
        XCTAssertEqual(WaveSamples.pitch, 6)
        XCTAssertEqual(WaveSamples.rate, 100.0 / 6, accuracy: 0.001) // one sample per 60 ms
        let wave = WaveSamples()
        wave.reset()
        let start = Date()
        wave.advance(to: start)
        wave.advance(to: start.addingTimeInterval(1.2))
        XCTAssertEqual(wave.samples.count, 20, accuracy: 1)
    }

    func testDictationPillsAreElevenToTwentyFivePointsTall() {
        XCTAssertEqual(DictationWave.minLoudHeight, 11)
        XCTAssertEqual(DictationWave.maxHeight, 25)
        XCTAssertEqual(DictationWave.sampleWidth, 2.67, accuracy: 0.01)
    }

    func testOrbSizesPerState() {
        XCTAssertEqual(VoiceOrb.diameter(.connecting), 44)
        XCTAssertEqual(VoiceOrb.diameter(.listening), 47)
        XCTAssertEqual(VoiceOrb.diameter(.speaking), 50.5)
        XCTAssertEqual(VoiceOrb.lineWidth, 84)
        XCTAssertEqual(VoiceOrb.pills, 15)
        XCTAssertEqual(VoiceOrb.pillPitch, 5.6)
        XCTAssertEqual(VoiceOrb.pillPeak, 31)
        XCTAssertEqual(VoiceOrb.waveHeight, 25...41)
        XCTAssertEqual(VoiceOrb.aboveBar, 68)
    }

    /// The orb starts brightening while the reply is being thought about.
    func testOrbBrightensFromThinking() {
        XCTAssertFalse(OrbMood(.listening).bright)
        XCTAssertTrue(OrbMood(.waiting).bright)
        XCTAssertTrue(OrbMood(.sending).bright)
        XCTAssertTrue(OrbMood(.speaking).bright)
    }

    /// A boil step always draws the same variant; the next step differs.
    func testBoilDrawingsAreSeeded() {
        var a = SeededRandom(42), b = SeededRandom(42), c = SeededRandom(43)
        let x = a.next(in: 0...1), y = b.next(in: 0...1), z = c.next(in: 0...1)
        XCTAssertEqual(x, y)
        XCTAssertNotEqual(x, z)
        let rect = CGRect(x: 0, y: 0, width: 120, height: 60)
        XCTAssertEqual(OrbDisc(diameter: 44, seed: 7).path(in: rect).description,
                       OrbDisc(diameter: 44, seed: 7).path(in: rect).description)
        XCTAssertNotEqual(OrbDisc(diameter: 44, seed: 7).path(in: rect).description,
                          OrbDisc(diameter: 44, seed: 8).path(in: rect).description)
        // Out of round by well under a point.
        let box = OrbDisc(diameter: 44, seed: 3).path(in: rect).boundingRect
        XCTAssertEqual(box.width, 44, accuracy: 1.6)
    }

    func testEndedRow() {
        XCTAssertEqual(EndedRow.duration(15), "15s")
        XCTAssertEqual(EndedRow.duration(75), "1m 15s")
        XCTAssertEqual(WaveGlyph.heights.max()! * EndedRow.glyphScale, 11.3, accuracy: 0.01)
    }

    func testSendPhrase() {
        XCTAssertEqual(Composer.withoutSendPhrase("Fix the build, okay send."), "Fix the build")
        XCTAssertNil(Composer.withoutSendPhrase("Fix the build"))
    }
}
