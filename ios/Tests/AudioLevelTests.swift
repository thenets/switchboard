import AVFoundation
import XCTest
@testable import Switchboard

/// The level the voice orb and the dictation waveform follow: a buffer's
/// loudness, smoothed (quick up, slower down).
final class AudioLevelTests: XCTestCase {
    private func buffer(amplitude: Float, int16: Bool = false) -> AVAudioPCMBuffer {
        let format = AVAudioFormat(commonFormat: int16 ? .pcmFormatInt16 : .pcmFormatFloat32,
                                   sampleRate: 22_050, channels: 1, interleaved: false)!
        let b = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 1024)!
        b.frameLength = 1024
        for i in 0..<1024 {
            let x = amplitude * sin(Float(i) * 0.2)
            if int16 { b.int16ChannelData![0][i] = Int16(x * 32767) } else { b.floatChannelData![0][i] = x }
        }
        return b
    }

    func testSilentBuffersAndRealSignal() {
        let level = AudioLevel()
        for _ in 0..<30 { level.measure(buffer(amplitude: 0)) }
        XCTAssertFalse(level.hasSignal)
        level.measure(buffer(amplitude: 0.1))
        level.measure(buffer(amplitude: 0))
        XCTAssertTrue(level.hasSignal)
        level.reset()
        XCTAssertFalse(level.hasSignal)
    }

    func testLoudness() {
        XCTAssertEqual(AudioLevel.loudness(buffer(amplitude: 0)), 0)
        XCTAssertEqual(AudioLevel.loudness(buffer(amplitude: 1)), 1, "full scale is the top")
        let speech = AudioLevel.loudness(buffer(amplitude: 0.1)) // about -23 dB RMS
        XCTAssertGreaterThan(speech, 0.6)
        XCTAssertLessThan(speech, 0.95)
        XCTAssertEqual(AudioLevel.loudness(buffer(amplitude: 0.1, int16: true)), speech, accuracy: 0.01)
    }

    func testSmoothedRisesFastAndFallsSlowly() {
        let level = AudioLevel()
        let t0 = Date()
        XCTAssertEqual(level.smoothed(at: t0), 0)
        level.set(1)
        let up = level.smoothed(at: t0.addingTimeInterval(0.1))
        XCTAssertGreaterThan(up, 0.8, "rises within a tenth of a second")
        XCTAssertLessThan(up, 1)
        level.set(0)
        let down = level.smoothed(at: t0.addingTimeInterval(0.2))
        XCTAssertGreaterThan(down, 0.4, "falls more slowly")
        XCTAssertLessThan(level.smoothed(at: t0.addingTimeInterval(1.2)), 0.05)
        level.reset()
        XCTAssertEqual(level.smoothed(at: t0.addingTimeInterval(2)), 0)
    }
}
