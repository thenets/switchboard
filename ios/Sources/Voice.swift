import AVFoundation
import NaturalLanguage
import Observation
import Speech

/// Speech in and out, on the phone: Speech framework recognition (on-device
/// whenever the language supports it) and AVSpeechSynthesizer for replies.
@MainActor @Observable
final class Voice {
    enum State: Equatable { case idle, listening, finishing }

    private(set) var state: State = .idle
    /// What has been heard so far while listening.
    private(set) var transcript = ""
    private(set) var problem: String?
    /// Whether the current language recognises without sending audio to Apple.
    private(set) var onDevice = false

    /// "" is the phone's language; otherwise a locale id like "pt-BR".
    var language: String {
        didSet { UserDefaults.standard.set(language, forKey: "voiceLanguage") }
    }
    var readReplies: Bool {
        didSet { UserDefaults.standard.set(readReplies, forKey: "readReplies") }
    }

    /// The microphone's loudness while listening (the dictation waveform).
    @ObservationIgnored let level = AudioLevel()
    private let engine = AVAudioEngine()
    private let synth = AVSpeechSynthesizer()
    private var request: SFSpeechAudioBufferRecognitionRequest?
    private var task: SFSpeechRecognitionTask?
    private var finished: CheckedContinuation<String, Never>?

    static let busyInConversation = "You're in a voice conversation: just say it there."

    /// How long a silence after speech counts as "done talking".
    static let pauseToSend: TimeInterval = 1.5
    /// Nothing heard at all for this long: stop listening.
    static let giveUpAfter: TimeInterval = 10
    /// Called when a pause ends the request (the view sends it).
    var onPause: (@MainActor () -> Void)?
    private var lastHeard = Date()
    private var pauseWatch: Task<Void, Never>?

    init() {
        language = UserDefaults.standard.string(forKey: "voiceLanguage") ?? ""
        readReplies = UserDefaults.standard.object(forKey: "readReplies") as? Bool ?? true
    }

    private var locale: Locale { language.isEmpty ? Locale.current : Locale(identifier: language) }

    private func recognizer() -> SFSpeechRecognizer? {
        let r = SFSpeechRecognizer(locale: locale) ?? SFSpeechRecognizer(locale: Locale(identifier: "en-US"))
        onDevice = r?.supportsOnDeviceRecognition ?? false
        return r
    }

    /// Asks for speech recognition and microphone access (iOS shows its
    /// prompts the first time only).
    func authorize() async -> Bool {
        guard await Self.speechAuthorized() else {
            Diag.log("auth", ["speech": false])
            problem = "Speech recognition is off for Switchboard (Settings → Privacy → Speech Recognition)."
            return false
        }
        guard await AVAudioApplication.requestRecordPermission() else {
            Diag.log("auth", ["speech": true, "mic": false])
            problem = "The microphone is off for Switchboard (Settings → Privacy → Microphone)."
            return false
        }
        Diag.log("auth", ["speech": true, "mic": true])
        return true
    }

    // MARK: listening (hold to talk)

    /// `hints`: the target's word list (VocabCache.beginListen), given to
    /// the recognizer as contextual strings.
    func startListening(hints: [String] = []) async {
        Diag.log("dict.tap", ["state": "\(state)"])
        guard state == .idle else { Diag.log("dict.ignored", ["reason": "not_idle", "state": "\(state)"]); return }
        problem = nil
        transcript = ""
        // A voice conversation owns the microphone and the audio session:
        // dictation would reconfigure it and, when done, switch it off under
        // the call (its microphone dead while it shows listening).
        guard !VoiceMode.onAir else {
            Diag.log("dict.ignored", ["reason": "conversation_on"])
            problem = Self.busyInConversation
            return
        }
        stopSpeaking()
        guard await authorize(), let rec = recognizer(), rec.isAvailable else {
            if problem == nil { problem = "Speech recognition is not available right now." }
            Diag.log("dict.refused", ["problem": problem])
            return
        }
        do {
            let session = AVAudioSession.sharedInstance()
            try session.setCategory(.playAndRecord, mode: .measurement,
                                    options: [.defaultToSpeaker, .allowBluetoothHFP])
            try session.setActive(true, options: .notifyOthersOnDeactivation)

            let req = SFSpeechAudioBufferRecognitionRequest()
            req.shouldReportPartialResults = true
            req.requiresOnDeviceRecognition = onDevice // audio stays on the phone
            req.addsPunctuation = true
            if !hints.isEmpty { req.contextualStrings = hints }
            request = req

            level.reset()
            Self.feed(engine.inputNode, into: req, level: level)
            engine.prepare()
            try engine.start()
            state = .listening
            Diag.log("dict.start", ["on_device": onDevice, "language": language, "session": Diag.session(),
                                    "hints": hints.count])
            lastHeard = Date()
            watchForPause()
            task = Self.recognize(rec, req) { [weak self] text, done, failure in
                Task { @MainActor in self?.heard(text, done: done, failure: failure) }
            }
        } catch {
            problem = "Could not start the microphone: \(error.localizedDescription)"
            Diag.log("dict.start_failed", Diag.error(error))
            teardown()
        }
    }

    /// Stops listening and returns the final transcript ("" if nothing).
    func stopListening() async -> String {
        guard state == .listening else { Diag.log("dict.stop_ignored", ["state": "\(state)"]); return "" }
        state = .finishing
        Diag.log("dict.stop")
        engine.stop()
        engine.inputNode.removeTap(onBus: 0)
        request?.endAudio()
        let text = await withCheckedContinuation { c in
            finished = c
            // Never wait forever for the recognizer's last word.
            Task { @MainActor in
                try? await Task.sleep(for: .seconds(3))
                self.heard(nil, done: true)
            }
        }
        teardown()
        Diag.log("dict.result", [:], text: text)
        return text
    }

    /// Partial results arrive as words are recognised, so the time since the
    /// transcript last changed is the time since the last word.
    private func watchForPause() {
        pauseWatch?.cancel()
        let started = Date()
        pauseWatch = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .milliseconds(250))
                guard let self, self.state == .listening else { return }
                let quiet = Date().timeIntervalSince(self.lastHeard)
                if !self.transcript.isEmpty && quiet >= Self.pauseToSend
                    || self.transcript.isEmpty && Date().timeIntervalSince(started) >= Self.giveUpAfter {
                    Diag.log("dict.pause", ["heard": !self.transcript.isEmpty])
                    self.onPause?()
                    return
                }
            }
        }
    }

    private func heard(_ text: String?, done: Bool, failure: String? = nil) {
        if let text, !text.isEmpty, text != transcript {
            transcript = text
            lastHeard = Date()
        }
        if let failure { Diag.log("dict.error", ["error": failure, "heard": !transcript.isEmpty, "state": "\(state)"]) }
        if let failure, transcript.isEmpty, state == .finishing {
            problem = "Didn't catch that (\(failure))."
        }
        if done, let c = finished {
            finished = nil
            c.resume(returning: transcript)
        }
    }

    private func teardown() {
        pauseWatch?.cancel()
        pauseWatch = nil
        task?.cancel()
        task = nil
        request = nil
        if engine.isRunning { engine.stop() }
        level.reset()
        state = .idle
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }

    /// Transcribes a recorded file through the same recognizer (the
    /// SB_VOICE_FILE test switch: a voice request without a microphone).
    func transcribe(file: URL) async -> String {
        guard await Self.speechAuthorized(), let rec = recognizer() else {
            problem = "Speech recognition is not authorized."
            return ""
        }
        let req = SFSpeechURLRecognitionRequest(url: file)
        req.requiresOnDeviceRecognition = onDevice
        req.addsPunctuation = true
        let words = AsyncStream<(String?, Bool)> { cont in
            _ = Self.recognize(rec, req) { text, done, _ in
                cont.yield((text, done))
                if done { cont.finish() }
            }
        }
        var last = ""
        for await (text, _) in words {
            if let text, !text.isEmpty { last = text }
        }
        return last
    }

    // Callbacks from Speech and the audio engine run on their own threads.
    // Written inside this main-actor class they would count as main-actor
    // code, and Swift 6 traps when they run elsewhere: so they live in
    // nonisolated helpers.

    nonisolated static func speechAuthorized() async -> Bool {
        await withCheckedContinuation { c in
            SFSpeechRecognizer.requestAuthorization { c.resume(returning: $0 == .authorized) }
        }
    }

    nonisolated private static func feed(_ input: AVAudioInputNode, into req: SFSpeechAudioBufferRecognitionRequest,
                                         level: AudioLevel) {
        nonisolated(unsafe) let req = req
        input.installTap(onBus: 0, bufferSize: 1024, format: input.outputFormat(forBus: 0)) { buffer, _ in
            level.measure(buffer)
            req.append(buffer)
        }
    }

    /// Calls `update(text, done, error)` from Speech's thread.
    nonisolated private static func recognize(_ rec: SFSpeechRecognizer, _ req: SFSpeechRecognitionRequest,
                                              update: @escaping @Sendable (String?, Bool, String?) -> Void) -> SFSpeechRecognitionTask {
        rec.recognitionTask(with: req) { result, error in
            if let error { print("switchboard: recognition error: \(error.localizedDescription)"); Diag.log("dict.asr_error", Diag.error(error)) }
            update(result?.bestTranscription.formattedString, (result?.isFinal ?? false) || error != nil,
                   error?.localizedDescription)
        }
    }

    // MARK: speaking

    func speak(_ text: String) {
        guard readReplies, !text.isEmpty else { return }
        let utterance = AVSpeechUtterance(string: text)
        utterance.voice = Self.bestVoice(for: Self.languageCode(of: text) ?? locale.identifier)
        try? AVAudioSession.sharedInstance().setCategory(.playback, mode: .spokenAudio, options: [.duckOthers])
        try? AVAudioSession.sharedInstance().setActive(true)
        synth.speak(utterance)
        print("switchboard: speaking reply (\(utterance.voice?.name ?? "default"), quality \(utterance.voice?.quality.rawValue ?? 0)): \(text)")
    }

    func stopSpeaking() {
        synth.stopSpeaking(at: .immediate)
    }

    /// The nicest installed voice for a language: Premium, then Enhanced
    /// (both downloaded in Settings → Accessibility → Spoken Content →
    /// Voices), then the default. Prefers the exact region (pt-BR) over
    /// another of the same language (pt-PT).
    static func bestVoice(for language: String, preferFemale: Bool = false) -> AVSpeechSynthesisVoice? {
        let base = language.split(separator: "-").first.map(String.init) ?? language
        func rank(_ v: AVSpeechSynthesisVoice) -> Int {
            let quality: Int = switch v.quality {
            case .premium: 2
            case .enhanced: 1
            default: 0
            }
            // Quality first, then the exact region; novelty voices last.
            let region = v.language == language ? 1 : 0
            let novelty = v.voiceTraits.contains(.isNoveltyVoice) ? -10 : 0
            return quality * 10 + region + novelty
        }
        let candidates = AVSpeechSynthesisVoice.speechVoices().filter {
            $0.language == language || $0.language.hasPrefix(base + "-")
        }
        if preferFemale {
            let female = candidates.filter { $0.gender == .female && !$0.voiceTraits.contains(.isNoveltyVoice) }
            let regional = female.filter { $0.language == language }
            if let voice = (regional.isEmpty ? female : regional).max(by: { rank($0) < rank($1) }) {
                return voice
            }
        }
        return candidates.max { rank($0) < rank($1) } ?? AVSpeechSynthesisVoice(language: language)
    }

    /// For the menu: which voice replies in this language get.
    func voiceDescription(for language: String) -> String {
        guard let v = Self.bestVoice(for: language) else { return "system default" }
        let quality = switch v.quality {
        case .premium: "Premium"
        case .enhanced: "Enhanced"
        default: "default quality"
        }
        return "\(v.name), \(quality)"
    }

    /// The reply's own language, so a Portuguese answer gets a Portuguese voice.
    static func languageCode(of text: String) -> String? {
        let r = NLLanguageRecognizer()
        r.processString(text)
        guard let lang = r.dominantLanguage else { return nil }
        switch lang {
        case .portuguese: return "pt-BR"
        case .english: return "en-US"
        default: return lang.rawValue
        }
    }
}
