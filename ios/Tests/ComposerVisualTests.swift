import XCTest
@testable import Switchboard

/// The composer's and the voice mark's measured values (docs/design/composer.md).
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

    /// The voice mark names its state under it, and keeps the orb's
    /// accessibility identity (VoiceModeUITests reads its label).
    func testVoiceOrbCaptionsAndLabels() {
        XCTAssertEqual(VoiceOrb.caption(.connecting), "Connecting…")
        XCTAssertEqual(VoiceOrb.caption(.thinking), "Working on it")
        XCTAssertEqual(VoiceOrb.label(.listening), "Listening")
        XCTAssertEqual(VoiceOrb.label(.thinking), "Working")
        XCTAssertEqual(VoiceOrb.label(.speaking), "Replying")
        XCTAssertEqual(OrbMood(.waiting), .thinking)
        XCTAssertEqual(OrbMood(.asking), .listening)
    }

    func testSeededRandomRepeats() {
        var a = SeededRandom(42), b = SeededRandom(42), c = SeededRandom(43)
        let x = a.next(in: 0...1), y = b.next(in: 0...1), z = c.next(in: 0...1)
        XCTAssertEqual(x, y)
        XCTAssertNotEqual(x, z)
    }

    func testSendPhrase() {
        XCTAssertEqual(Composer.withoutSendPhrase("Fix the build, okay send."), "Fix the build")
        XCTAssertNil(Composer.withoutSendPhrase("Fix the build"))
    }
}
