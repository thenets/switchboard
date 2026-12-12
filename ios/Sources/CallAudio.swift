import AVFoundation
import Speech

// The phone's side of a call: one audio session and one engine for the whole
// call (restarting input between turns fails once the app is in the
// background), a software gate deciding which recognition request, if any,
// gets the microphone's buffers, tones played through the same engine, and
// speech through AVSpeechSynthesizer.

/// Where the microphone's buffers go: the current recognition request, or
/// nowhere (between turns and while the phone talks). Touched from the
/// audio thread, so it is a lock, not an actor.
final class Gate: @unchecked Sendable {
    private let lock = NSLock()
    private var request: SFSpeechAudioBufferRecognitionRequest?

    func open(_ r: SFSpeechAudioBufferRecognitionRequest?) {
        lock.lock(); request = r; lock.unlock()
    }

    func append(_ buffer: AVAudioPCMBuffer) {
        lock.lock(); let r = request; lock.unlock()
        r?.append(buffer)
    }
}

@MainActor
final class CallAudio {
    let gate = Gate()
    private let engine = AVAudioEngine()
    private let player = AVAudioPlayerNode()
    private let toneFormat = AVAudioFormat(standardFormatWithSampleRate: 44_100, channels: 1)!
    /// Recorded questions instead of the microphone (SB_CALL_FILES).
    private(set) var files: [URL]
    private var observers: [NSObjectProtocol] = []
    var onInterruption: ((Bool) -> Void)?
    private(set) var running = false

    /// False: neither the microphone nor recorded files (SB_CALL_SAY).
    let usesMicrophone: Bool

    init(files: [URL] = [], microphone: Bool = true) {
        self.files = files
        usesMicrophone = microphone && files.isEmpty
    }

    func start() throws {
        let session = AVAudioSession.sharedInstance()
        // .default, not .voiceChat: voice chat lowers the speech volume and
        // forces Bluetooth into narrow-band (HFP), which also hurts recognition.
        try session.setCategory(.playAndRecord, mode: .default,
                                options: [.defaultToSpeaker, .allowBluetoothA2DP])
        try session.setActive(true)
        engine.attach(player)
        engine.connect(player, to: engine.mainMixerNode, format: toneFormat)
        if usesMicrophone {
            let format = engine.inputNode.outputFormat(forBus: 0)
            guard format.sampleRate > 0, format.channelCount > 0 else {
                throw APIError(message: "No microphone is available.")
            }
            Self.tap(engine.inputNode, format: format, into: gate)
        }
        engine.prepare()
        try engine.start()
        running = true
        watch()
    }

    func stop() {
        observers.forEach(NotificationCenter.default.removeObserver)
        observers = []
        gate.open(nil)
        if usesMicrophone { engine.inputNode.removeTap(onBus: 0) }
        player.stop()
        engine.stop()
        running = false
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }

    /// AirPods in or out change the input format: a tap with the old one
    /// crashes, so it is put back. A phone call or Siri pauses the call.
    private func watch() {
        let nc = NotificationCenter.default
        observers.append(nc.addObserver(forName: .AVAudioEngineConfigurationChange, object: engine, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.restartEngine() }
        })
        observers.append(nc.addObserver(forName: AVAudioSession.interruptionNotification, object: nil, queue: .main) { [weak self] note in
            let began = (note.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt) == AVAudioSession.InterruptionType.began.rawValue
            MainActor.assumeIsolated {
                if !began { self?.restartEngine() }
                self?.onInterruption?(began)
            }
        })
        observers.append(nc.addObserver(forName: AVAudioSession.mediaServicesWereResetNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.stop()
                try? self.start()
            }
        })
    }

    private func restartEngine() {
        guard running else { return }
        if usesMicrophone {
            engine.inputNode.removeTap(onBus: 0)
            let format = engine.inputNode.outputFormat(forBus: 0)
            if format.sampleRate > 0 { Self.tap(engine.inputNode, format: format, into: gate) }
        }
        if !engine.isRunning { try? engine.start() }
    }

    /// The next recorded question, fed to the gate at real-time pace and
    /// followed by silence, as if spoken (SB_CALL_FILES test switch).
    func playNextFile() -> (url: URL, task: Task<Void, Never>)? {
        guard !files.isEmpty else { return nil }
        let url = files.removeFirst()
        let gate = gate
        return (url, Task.detached { await Self.feed(url, into: gate) })
    }

    /// A turn cut before anything was heard: that question comes again.
    func replay(_ url: URL) {
        files.insert(url, at: 0)
    }

    nonisolated private static func feed(_ url: URL, into gate: Gate) async {
        guard let file = try? AVAudioFile(forReading: url) else {
            print("switchboard: can't open \(url.lastPathComponent)")
            print("switchboard: can't read \(url.path)")
            return
        }
        let format = file.processingFormat
        print("switchboard: playing \(url.lastPathComponent) (\(format))")
        let chunk: AVAudioFrameCount = 4096
        try? await Task.sleep(for: .milliseconds(600)) // "your turn", then speech
        while let buf = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: chunk),
              (try? file.read(into: buf, frameCount: chunk)) != nil, buf.frameLength > 0 {
            gate.append(buf)
            try? await Task.sleep(for: .seconds(Double(buf.frameLength) / format.sampleRate))
        }
        for _ in 0..<30 { // 3 s of silence: the pause that ends the turn
            guard let quiet = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(format.sampleRate / 10)) else { return }
            quiet.frameLength = quiet.frameCapacity // zero-filled
            gate.append(quiet)
            try? await Task.sleep(for: .milliseconds(100))
            if Task.isCancelled { return }
        }
    }

    nonisolated private static func tap(_ input: AVAudioInputNode, format: AVAudioFormat, into gate: Gate) {
        input.installTap(onBus: 0, bufferSize: 1024, format: format) { buffer, _ in
            gate.append(buffer)
        }
    }

    // MARK: tones

    func cue(_ cue: Cue) async {
        guard running else { return }
        let notes: [(Double, Double)] = switch cue {
        case .yourTurn: [(660, 0.07), (990, 0.09)]
        case .sent: [(990, 0.06), (740, 0.08)]
        case .problem: [(330, 0.18)]
        }
        guard let buffer = tone(notes) else { return }
        if !player.isPlaying { player.play() }
        await withCheckedContinuation { (c: CheckedContinuation<Void, Never>) in
            player.scheduleBuffer(buffer, completionCallbackType: .dataPlayedBack) { _ in c.resume() }
        }
    }

    private func tone(_ notes: [(Double, Double)]) -> AVAudioPCMBuffer? {
        let rate = toneFormat.sampleRate
        let frames = notes.reduce(0) { $0 + Int($1.1 * rate) }
        guard let buf = AVAudioPCMBuffer(pcmFormat: toneFormat, frameCapacity: AVAudioFrameCount(frames)),
              let out = buf.floatChannelData?[0] else { return nil }
        var i = 0
        for (freq, length) in notes {
            let n = Int(length * rate)
            for k in 0..<n {
                let envelope = min(1, Double(k) / 200, Double(n - k) / 400) // no clicks
                out[i] = Float(0.25 * envelope * sin(2 * .pi * freq * Double(k) / rate))
                i += 1
            }
        }
        buf.frameLength = AVAudioFrameCount(frames)
        return buf
    }
}

// MARK: - ear

/// Recognition on the call's microphone: a new request per turn, fed by the
/// gate. A turn ends at a pause after speech; with nothing said it ends
/// after `window` (and the call simply listens again).
@MainActor
final class MicEar: Ear {
    private let audio: CallAudio
    private let language: String
    var pause: TimeInterval = 1.2
    var window: TimeInterval = 45
    private(set) var onDevice = false

    private var stopped = false
    private var listening = false

    init(audio: CallAudio, language: String) {
        self.audio = audio
        self.language = language
    }

    func stop() {
        if listening { stopped = true }
    }

    func listen(onPartial: @escaping @MainActor (String) -> Void) async -> Heard {
        stopped = false
        listening = true
        defer { listening = false; stopped = false }

        let locale = language.isEmpty ? Locale.current : Locale(identifier: language)
        guard let rec = SFSpeechRecognizer(locale: locale) ?? SFSpeechRecognizer(locale: Locale(identifier: "en-US")),
              rec.isAvailable else {
            try? await Task.sleep(for: .seconds(1))
            return .silence
        }
        onDevice = rec.supportsOnDeviceRecognition
        #if targetEnvironment(simulator)
        onDevice = false // claimed, but its on-device recognizer fails to start
        #endif
        let req = SFSpeechAudioBufferRecognitionRequest()
        req.shouldReportPartialResults = true
        req.requiresOnDeviceRecognition = onDevice // audio stays on the phone
        req.addsPunctuation = true

        let box = Heard.Box()
        let task = Self.recognize(rec, req, into: box)
        audio.gate.open(req)
        let feeding = audio.playNextFile()
        defer {
            audio.gate.open(nil)
            req.endAudio()
            task.cancel()
            feeding?.task.cancel()
        }

        let started = Date()
        var transcript = ""
        var lastChange = Date()
        while true {
            try? await Task.sleep(for: .milliseconds(100))
            if stopped {
                if transcript.isEmpty, let url = feeding?.url { audio.replay(url) }
                return .cancelled
            }
            let (text, done) = box.read()
            if !text.isEmpty, text != transcript {
                transcript = text
                lastChange = Date()
                onPartial(text)
            }
            let quiet = Date().timeIntervalSince(lastChange)
            if !transcript.isEmpty && (quiet >= pause || done) { return .said(transcript) }
            let elapsed = Date().timeIntervalSince(started)
            // A recognizer that gives up at once is not let to spin: 1 s at least.
            if transcript.isEmpty && (done && elapsed >= 1 || elapsed >= window) { return .silence }
        }
    }

    /// Results arrive on Speech's own thread; they are kept in the box.
    nonisolated private static func recognize(_ rec: SFSpeechRecognizer, _ req: SFSpeechAudioBufferRecognitionRequest,
                                              into box: Heard.Box) -> SFSpeechRecognitionTask {
        rec.recognitionTask(with: req) { result, error in
            if let error { print("switchboard: call recognition: \(error.localizedDescription)") }
            // No speech (1110), cancelled (301, 216): a quiet turn, not a problem.
            box.write(result?.bestTranscription.formattedString, done: (result?.isFinal ?? false) || error != nil)
        }
    }
}

extension Heard {
    /// The latest words and whether recognition ended, written from Speech's thread.
    final class Box: @unchecked Sendable {
        private let lock = NSLock()
        private var text = ""
        private var done = false

        func write(_ t: String?, done d: Bool) {
            lock.lock()
            if let t, !t.isEmpty { text = t }
            if d { done = true }
            lock.unlock()
        }

        func read() -> (String, Bool) {
            lock.lock(); defer { lock.unlock() }
            return (text, done)
        }
    }
}

// MARK: - mouth

@MainActor
final class SpeechMouth: Mouth {
    private let audio: CallAudio
    private let synth = AVSpeechSynthesizer()
    private let delegate = SynthDelegate()
    private var waiting: [ObjectIdentifier: CheckedContinuation<Void, Never>] = [:]

    init(audio: CallAudio) {
        self.audio = audio
        synth.usesApplicationAudioSession = true
        synth.delegate = delegate
        delegate.onEnd = { [weak self] id in
            Task { @MainActor in self?.finished(id) }
        }
    }

    /// The first utterance after launch is slow to start: say nothing once.
    func warmUp() {
        let u = AVSpeechUtterance(string: " ")
        u.volume = 0
        synth.speak(u)
    }

    func say(_ text: String) async {
        let u = AVSpeechUtterance(string: text)
        u.voice = Voice.bestVoice(for: Voice.languageCode(of: text) ?? Locale.current.identifier)
        u.prefersAssistiveTechnologySettings = false
        let id = ObjectIdentifier(u)
        await withCheckedContinuation { c in
            waiting[id] = c
            synth.speak(u)
        }
        // The room's echo of the last word, before the microphone opens.
        try? await Task.sleep(for: .milliseconds(250))
    }

    func stop() {
        synth.stopSpeaking(at: .immediate)
        // Cut before it started, there may be no callback: resume all.
        let all = waiting.values
        waiting.removeAll()
        all.forEach { $0.resume() }
    }

    func cue(_ cue: Cue) async {
        await audio.cue(cue)
    }

    private func finished(_ id: ObjectIdentifier) {
        waiting.removeValue(forKey: id)?.resume()
    }
}

/// AVSpeechSynthesizer calls back on its own thread.
final class SynthDelegate: NSObject, AVSpeechSynthesizerDelegate, @unchecked Sendable {
    var onEnd: (@Sendable (ObjectIdentifier) -> Void)?

    func speechSynthesizer(_ synthesizer: AVSpeechSynthesizer, didFinish utterance: AVSpeechUtterance) {
        onEnd?(ObjectIdentifier(utterance))
    }

    func speechSynthesizer(_ synthesizer: AVSpeechSynthesizer, didCancel utterance: AVSpeechUtterance) {
        onEnd?(ObjectIdentifier(utterance))
    }
}

// MARK: - scripted ear (tests)

/// SB_CALL_SAY="first|second|end call": says these turns, one per listen,
/// with no microphone or recognizer (the Simulator has no working speech
/// recognition). Everything else in the call is real.
@MainActor
final class ScriptEar: Ear {
    private var lines: [String]
    private var parked: CheckedContinuation<Heard, Never>?

    init(_ lines: [String]) { self.lines = lines }

    func listen(onPartial: @escaping @MainActor (String) -> Void) async -> Heard {
        guard !lines.isEmpty else {
            return await withCheckedContinuation { parked = $0 }
        }
        stoppedEarly = false
        listening = true
        defer { listening = false }
        try? await Task.sleep(for: .seconds(1.5))
        if stoppedEarly { return .cancelled }
        let text = lines.removeFirst()
        // Word by word, as speech recognition gives them.
        var said: [Substring] = []
        for word in text.split(separator: " ") {
            said.append(word)
            onPartial(said.joined(separator: " "))
            try? await Task.sleep(for: .milliseconds(180))
            if stoppedEarly { return .cancelled }
        }
        try? await Task.sleep(for: .seconds(1.2)) // the pause that ends a turn
        return .said(text)
    }

    private var stoppedEarly = false
    private var listening = false

    func stop() {
        if let p = parked {
            parked = nil
            p.resume(returning: .cancelled)
        } else if listening {
            stoppedEarly = true
        }
    }
}
