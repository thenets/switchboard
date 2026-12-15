import AVFoundation
import XCTest
@testable import Switchboard

final class HostRecognitionTests: XCTestCase {
    @MainActor
    func testLanguageAndFallback() async {
        XCTAssertEqual(HostRecognition.supportedLocale("pt_BR"), "pt-BR")
        XCTAssertEqual(HostRecognition.supportedLocale("en-US"), "en-US")
        XCTAssertNil(HostRecognition.supportedLocale("ja-JP"))
        let apple = "Run the tests on tail scale."
        XCTAssertEqual(HostRecognition.select("  ", fallback: apple), apple)
        XCTAssertEqual(HostRecognition.select("Git", fallback: apple), apple)
        XCTAssertEqual(HostRecognition.select(String(repeating: "Docker ", count: 20), fallback: apple), apple)
        XCTAssertEqual(HostRecognition.select(" Run the tests on Tailscale. ", fallback: apple), "Run the tests on Tailscale.")
    }

    func testConversionAndBufferReuse() throws {
        for rate in [16000.0, 24000, 44100, 48000] {
            let clip = RecognitionClip()
            let format = try XCTUnwrap(AVAudioFormat(standardFormatWithSampleRate: rate, channels: 1))
            let count = Int(rate / 10)
            let b = try XCTUnwrap(AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(count)))
            b.frameLength = b.frameCapacity
            let samples = try XCTUnwrap(b.floatChannelData?[0])
            for i in 0..<count { samples[i] = 0.5 }
            for _ in 0..<10 { clip.append(b) }
            for i in 0..<count { samples[i] = 0 }
            let data = try XCTUnwrap(clip.pcm())
            XCTAssertEqual(data.count, 32000, accuracy: 128)
            XCTAssertEqual(data.withUnsafeBytes { $0.loadUnaligned(fromByteOffset: 4000, as: Int16.self) }, 16384, accuracy: 32)
            XCTAssertNil(clip.pcm())
        }
    }

    func testDropOnFormatChangeAndOverflow() throws {
        let clip = RecognitionClip()
        let long = RecognitionClip()
        for rate in [16000.0, 48000] {
            let format = try XCTUnwrap(AVAudioFormat(standardFormatWithSampleRate: rate, channels: 1))
            let b = try XCTUnwrap(AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(rate)))
            b.frameLength = b.frameCapacity
            clip.append(b)
            if rate == 16000 { for _ in 0..<61 { long.append(b) } }
        }
        XCTAssertNil(clip.pcm())
        XCTAssertNil(long.pcm())
    }
}
