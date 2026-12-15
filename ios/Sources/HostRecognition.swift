import AVFoundation
import Foundation

/// A listen owns one clip. Apple remains responsible for live partials and
/// endpointing. Only completed utterances are sent to the paired host.
@MainActor
final class HostRecognition {
    static let settingKey = "hostRecognition"
    private let clip = RecognitionClip()
    private let api: API
    private let locale: String
    private let hints: [String]

    private struct Request: Encodable, Sendable {
        let locale: String
        let hints: [String]
        let pcm: Data
    }

    private struct Response: Decodable, Sendable {
        let text: String
    }

    static func enabled(api: API, locale: String, hints: [String]) -> HostRecognition? {
        guard UserDefaults.standard.bool(forKey: settingKey),
              let language = supportedLocale(locale) else { return nil }
        return HostRecognition(api: api, locale: language, hints: hints)
    }

    static func supportedLocale(_ identifier: String) -> String? {
        switch Locale(identifier: identifier).language.languageCode?.identifier {
        case "en": "en-US"
        case "pt": "pt-BR"
        default: nil
        }
    }

    private init(api: API, locale: String, hints: [String]) {
        self.api = api
        self.locale = locale
        self.hints = Array(hints.filter { $0.utf8.count <= 256 }.prefix(100))
        Task {
            let body = Request(locale: locale, hints: [], pcm: Data())
            let _: Response? = try? await api.call("POST", "/asr", body: body, timeout: 2)
        }
    }

    nonisolated func append(_ buffer: AVAudioPCMBuffer) {
        clip.append(buffer)
    }

    static func select(_ candidate: String, fallback: String) -> String {
        let text = candidate.trimmingCharacters(in: .whitespacesAndNewlines)
        // Reject obvious prompt echoes or dropped chunks. Never splice models.
        guard !text.isEmpty, text.count <= max(48, fallback.count * 3),
              text.count * 4 >= fallback.count else { return fallback }
        return text
    }

    func finish(fallback: String) async -> String {
        guard !Task.isCancelled, !fallback.isEmpty else { return fallback }
        let start = Date()
        guard let pcm = await Task.detached(priority: .userInitiated, operation: { [clip] in
            clip.pcm()
        }).value, !Task.isCancelled else {
            Diag.log("asr.host_fallback", ["reason": "capture"])
            return fallback
        }
        do {
            let body = Request(locale: locale, hints: hints, pcm: pcm)
            let response: Response = try await api.call("POST", "/asr", body: body, timeout: 3)
            try Task.checkCancellation()
            let chosen = Self.select(response.text, fallback: fallback)
            let accepted = !response.text.isEmpty && chosen == response.text
            Diag.log(accepted ? "asr.host_success" : "asr.host_fallback",
                     ["reason": accepted ? "recognized" : "rejected", "locale": locale,
                      "ms": Int(Date().timeIntervalSince(start) * 1000), "hints": hints.count])
            return chosen
        } catch {
            if !Task.isCancelled {
                Diag.log("asr.host_fallback", ["reason": "request", "status": (error as? APIError)?.status ?? 0])
            }
            return fallback
        }
    }
}

/// Copies tap buffers under a lock, then transfers ownership to one background
/// conversion. Never submit a partial clip after overflow or a route change.
final class RecognitionClip: @unchecked Sendable {
    private let lock = NSLock()
    private var buffers: [AVAudioPCMBuffer]? = []
    private var frames = 0

    func append(_ b: AVAudioPCMBuffer) {
        guard b.frameLength > 0 else { return }
        lock.lock()
        defer { lock.unlock() }
        guard buffers != nil else { return }
        frames += Int(b.frameLength)
        guard b.format.sampleRate > 0, Double(frames) <= 60 * b.format.sampleRate,
              buffers?.first.map({ $0.format == b.format }) ?? true,
              let copy = Gate.copy(b) else {
            buffers = nil
            return
        }
        buffers?.append(copy)
    }

    func pcm() -> Data? {
        lock.lock()
        let captured = buffers
        buffers = nil
        lock.unlock()
        guard let captured, let source = captured.first?.format,
              let target = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 16000,
                                         channels: 1, interleaved: false),
              let converter = AVAudioConverter(from: source, to: target),
              let out = AVAudioPCMBuffer(pcmFormat: target, frameCapacity: 4096) else { return nil }
        let input = Input(captured)
        var data = Data()
        while data.count <= 60 * 32000 {
            let status = converter.convert(to: out, error: nil) { _, state in input.next(state) }
            guard status != .error, let samples = out.int16ChannelData?[0] else { return nil }
            data.append(UnsafeRawPointer(samples).assumingMemoryBound(to: UInt8.self), count: Int(out.frameLength) * 2)
            if status == .endOfStream { return data.isEmpty || data.count > 60 * 32000 ? nil : data }
            if out.frameLength == 0 { return nil }
        }
        return nil
    }

    // AVAudioConverter pulls input synchronously from this single consumer.
    private final class Input: @unchecked Sendable {
        var iterator: IndexingIterator<[AVAudioPCMBuffer]>
        init(_ buffers: [AVAudioPCMBuffer]) { iterator = buffers.makeIterator() }
        func next(_ state: UnsafeMutablePointer<AVAudioConverterInputStatus>) -> AVAudioBuffer? {
            let buffer = iterator.next()
            state.pointee = buffer == nil ? .endOfStream : .haveData
            return buffer
        }
    }
}
