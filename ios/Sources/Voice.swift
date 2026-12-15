import AVFoundation
import NaturalLanguage
import Observation
import os
import Speech

/// Apple speech recognition and reply playback, with optional paired-host
/// recognition for completed live dictation.
@MainActor @Observable
final class Voice {
    enum State: Equatable { case idle, starting, listening, finishing }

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
    private var recordingID: UUID?
    private var audioSessionActive = false
    private var inputOpen: OSAllocatedUnfairLock<Bool>?
    private var request: SFSpeechAudioBufferRecognitionRequest?
    private var task: SFSpeechRecognitionTask?
    private var appleDone = false
    private var appleWaiter: CheckedContinuation<Void, Never>?
    private var appleTimeout: Task<Void, Never>?
    private var host: HostRecognition?
    private var hostFinish: Task<String, Never>?

    static let busyInConversation = "You're in a voice conversation: just say it there."

    /// How long a silence after speech counts as "done talking".
    static let pauseToSend: TimeInterval = 1.5
    /// Nothing heard at all for this long: stop listening.
    static let giveUpAfter: TimeInterval = 10
    /// Called for a pause after speech or a timeout without any words.
    var onPause: (@MainActor () async -> Void)?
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
        let id = recordingID
        let speech = await Self.speechAuthorized()
        guard recordingID == id else { return false }
        guard speech else {
            Diag.log("auth", ["speech": false])
            problem = "Speech recognition is off for Switchboard (Settings → Privacy → Speech Recognition)."
            return false
        }
        let mic = await AVAudioApplication.requestRecordPermission()
        guard recordingID == id else { return false }
        guard mic else {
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
    func startListening(api: API? = nil, target: VocabTarget? = nil, phoneRetry: Bool = false) async {
        let hints = target.map { VocabCache.shared.beginListen($0, source: api) } ?? []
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
        let id = UUID()
        recordingID = id
        state = .starting
        stopSpeaking()
        let authorized = await authorize()
        guard recordingID == id else { return }
        guard !VoiceMode.onAir else {
            problem = Self.busyInConversation
            resetListening()
            return
        }
        guard authorized, let rec = recognizer(), rec.isAvailable else {
            if problem == nil { problem = "Speech recognition is not available right now." }
            Diag.log("dict.refused", ["problem": problem])
            resetListening()
            return
        }
        do {
            let session = AVAudioSession.sharedInstance()
            let choice: MicrophoneChoice = phoneRetry ? .phone : .saved
            let options: AVAudioSession.CategoryOptions = choice == .automatic
                ? [.defaultToSpeaker, .allowBluetoothHFP]
                : choice.plan(echoCancel: false, inputs: [], outputs: []).options
            try session.setCategory(.playAndRecord, mode: .measurement, options: options)
            try session.setActive(true, options: .notifyOthersOnDeactivation)
            audioSessionActive = true
            if let port = choice.port {
                let ports = session.availableInputs ?? []
                let preferred = ports.first { $0.portType == port }
                guard let mic = preferred ?? ports.first(where: { $0.portType == .builtInMic }) else {
                    throw APIError(message: "No microphone available.")
                }
                try session.setPreferredInput(mic)
                if phoneRetry { problem = "No sound from Bluetooth. Please repeat into the iPhone mic." }
                else if preferred == nil { problem = "Selected microphone unavailable. Using the iPhone mic." }
            } else {
                try session.setPreferredInput(nil)
            }

            let input = engine.inputNode
            let format = input.outputFormat(forBus: 0)
            guard format.sampleRate > 0, format.channelCount > 0 else {
                problem = "The microphone is not available right now."
                resetListening()
                return
            }

            let req = SFSpeechAudioBufferRecognitionRequest()
            req.shouldReportPartialResults = true
            req.requiresOnDeviceRecognition = onDevice // Apple live recognition, independent of host finalization
            req.addsPunctuation = true
            if !hints.isEmpty { req.contextualStrings = hints }
            request = req
            let languageID = locale.identifier.replacingOccurrences(of: "_", with: "-")
            let host = api.flatMap { HostRecognition.enabled(api: $0, locale: languageID, hints: hints, target: target) }
            self.host = host

            level.reset()
            let inputOpen = OSAllocatedUnfairLock(initialState: true)
            self.inputOpen = inputOpen
            Self.feed(input, format: format, into: req, level: level, host: host, inputOpen: inputOpen)
            engine.prepare()
            try engine.start()
            state = .listening
            Diag.log("dict.start", ["on_device": onDevice, "language": language, "session": Diag.session(),
                                    "hints": hints.count])
            lastHeard = Date()
            watchForPause(id: id, api: api, target: target, phoneRetry: phoneRetry)
            task = Self.recognize(rec, req) { [weak self] text, done, failure in
                Task { @MainActor in self?.heard(text, done: done, failure: failure, id: id) }
            }
        } catch {
            problem = "Could not start the microphone: \(error.localizedDescription)"
            Diag.log("dict.start_failed", Diag.error(error))
            resetListening()
        }
    }

    /// An empty result is a completed listen without words. Nil means the
    /// listen was discarded or another caller already claimed the stop.
    func stopListening() async -> String? {
        guard state == .listening, let id = recordingID else { return nil }
        state = .finishing
        Diag.log("dict.stop")
        pauseWatch?.cancel()
        pauseWatch = nil
        stopCapture()
        request?.endAudio()
        if !appleDone {
            await withCheckedContinuation { waiter in
                appleWaiter = waiter
                appleTimeout = Task { [weak self] in
                    try? await Task.sleep(for: .seconds(3))
                    guard !Task.isCancelled else { return }
                    self?.heard(nil, done: true, id: id)
                }
            }
        }
        guard recordingID == id else { return nil }
        task?.cancel()
        task = nil
        request = nil
        deactivateAudioSession()
        let fallback = transcript
        var text = fallback
        if !fallback.isEmpty { problem = nil }
        if let host {
            let finish = Task {
                guard !Task.isCancelled else { return fallback }
                return await host.finish(fallback: fallback) { [weak self] in
                    guard self?.recordingID == id else { return }
                    self?.problem = HostRecognition.fallbackMessage
                }
            }
            hostFinish = finish
            text = await finish.value
            guard recordingID == id else { return nil }
        }
        if text.isEmpty && problem == nil { problem = "No speech detected. Please try again." }
        resetListening()
        Diag.log("dict.result", [:], text: text)
        return text.isEmpty ? nil : text
    }

    func cancelListening() {
        guard state != .idle else { return }
        resetListening()
        transcript = ""
        problem = nil
    }

    /// Partial results arrive as words are recognised, so the time since the
    /// transcript last changed is the time since the last word.
    private func watchForPause(id: UUID, api: API?, target: VocabTarget?, phoneRetry: Bool) {
        pauseWatch?.cancel()
        let started = Date()
        pauseWatch = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .milliseconds(250))
                guard !Task.isCancelled, let self, self.recordingID == id, self.state == .listening else { return }
                let quiet = Date().timeIntervalSince(self.lastHeard)
                let elapsed = Date().timeIntervalSince(started)
                if self.transcript.isEmpty {
                    if !phoneRetry, elapsed >= 3, !self.level.hasSignal,
                       AVAudioSession.sharedInstance().currentRoute.inputs.contains(where: { $0.portType == .bluetoothHFP }) {
                        Diag.log("dict.mic_fallback")
                        self.pauseWatch = nil
                        self.resetListening()
                        await self.startListening(api: api, target: target, phoneRetry: true)
                        return
                    }
                    if self.appleDone || elapsed >= Self.giveUpAfter {
                        Diag.log("dict.empty", ["signal": self.level.hasSignal])
                        self.pauseWatch = nil
                        self.resetListening()
                        if self.problem == nil || phoneRetry { self.problem = "No speech detected. Check your microphone and try again." }
                        return
                    }
                } else if quiet >= Self.pauseToSend {
                    Diag.log("dict.pause", ["heard": !self.transcript.isEmpty])
                    self.pauseWatch = nil
                    await self.onPause?()
                    return
                }
            }
        }
    }

    private func heard(_ text: String?, done: Bool, failure: String? = nil, id: UUID) {
        guard recordingID == id, !appleDone else { return }
        if let text, !text.isEmpty, text != transcript {
            transcript = text
            problem = nil
            lastHeard = Date()
        }
        if let failure { Diag.log("dict.error", ["error": failure, "heard": !transcript.isEmpty, "state": "\(state)"]) }
        if let failure, transcript.isEmpty {
            problem = "Didn't catch that (\(failure))."
        }
        if done {
            appleDone = true
            appleTimeout?.cancel()
            appleTimeout = nil
            appleWaiter?.resume()
            appleWaiter = nil
        }
    }

    private func stopCapture() {
        guard let inputOpen else { return }
        // Seal both consumers before ending the request or finalizing the host audio.
        inputOpen.withLock { $0 = false }
        engine.stop()
        engine.inputNode.removeTap(onBus: 0)
        self.inputOpen = nil
        level.reset()
    }

    private func deactivateAudioSession() {
        guard audioSessionActive else { return }
        audioSessionActive = false
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }

    private func resetListening() {
        recordingID = nil
        pauseWatch?.cancel()
        pauseWatch = nil
        stopCapture()
        appleTimeout?.cancel()
        appleTimeout = nil
        appleWaiter?.resume()
        appleWaiter = nil
        appleDone = false
        task?.cancel()
        task = nil
        request = nil
        deactivateAudioSession()
        hostFinish?.cancel()
        hostFinish = nil
        host = nil
        state = .idle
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

    nonisolated private static func feed(_ input: AVAudioInputNode, format: AVAudioFormat,
                                         into req: SFSpeechAudioBufferRecognitionRequest,
                                         level: AudioLevel, host: HostRecognition?,
                                         inputOpen: OSAllocatedUnfairLock<Bool>) {
        nonisolated(unsafe) let req = req
        input.installTap(onBus: 0, bufferSize: 1024, format: format) { buffer, _ in
            inputOpen.withLockUnchecked { open in
                guard open else { return }
                level.measure(buffer)
                req.append(buffer)
                host?.append(buffer)
            }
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
