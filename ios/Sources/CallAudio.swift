import AVFoundation
import Speech
import UIKit

// The phone's side of a call: one audio session and one engine for the whole
// call (restarting input between turns fails once the app is in the
// background), a software gate deciding which recognition request, if any,
// gets the microphone's buffers, tones played through the same engine, and
// speech from AVSpeechSynthesizer or the paired host.

/// How loud something is, for the orb and the dictation waveform (0...1):
/// written from the audio thread once per buffer, read on the main thread
/// smoothed (quick to rise, slower to fall), so the drawing doesn't flicker.
final class AudioLevel: @unchecked Sendable {
    private let lock = NSLock()
    private var signal = false
    var hasSignal: Bool {
        lock.lock(); defer { lock.unlock() }
        return signal
    }
    private var target = 0.0
    private var value = 0.0
    private var last: Date?

    func measure(_ buffer: AVAudioPCMBuffer) { set(Self.loudness(buffer)) }

    func set(_ v: Double) {
        lock.lock(); target = v; signal = signal || v > 0; lock.unlock()
    }

    func reset() {
        lock.lock(); signal = false; target = 0; value = 0; last = nil; lock.unlock()
    }

    /// The latest buffer's level, unsmoothed (barge-in's detector).
    var latest: Double {
        lock.lock(); defer { lock.unlock() }
        return target
    }

    /// The level now, eased toward the latest buffer's.
    func smoothed(at now: Date = Date()) -> Double {
        lock.lock(); defer { lock.unlock() }
        let dt = last.map { max(0, now.timeIntervalSince($0)) } ?? 0
        if last == nil || now > last! { last = now }
        let tau = target > value ? 0.05 : 0.2
        value += (target - value) * (1 - exp(-dt / tau))
        return value
    }

    /// A buffer's RMS in dB, -55 dB (a quiet room) to -15 dB (speech close
    /// by) mapped to 0...1.
    static func loudness(_ b: AVAudioPCMBuffer) -> Double {
        let n = Int(b.frameLength)
        guard n > 0 else { return 0 }
        var sum = 0.0
        if let f = b.floatChannelData {
            let c = f[0]
            for i in 0..<n { let x = Double(c[i]); sum += x * x }
        } else if let s = b.int16ChannelData {
            let c = s[0]
            for i in 0..<n { let x = Double(c[i]) / 32768; sum += x * x }
        } else {
            return 0
        }
        let db = 20 * log10(max((sum / Double(n)).squareRoot(), 1e-7))
        return min(1, max(0, (db + 55) / 40))
    }
}

/// Where the microphone's buffers go: the current recognition request, or
/// nowhere (between turns and while the phone talks). Touched from the
/// audio thread, so it is a lock, not an actor. Every buffer is also
/// measured, so the orb follows the voice.
///
/// With barge-in, while no request is open it also keeps the last
/// `prerollSeconds` of audio: when he talks over a reply, the request that
/// opens next gets those first, so the words said before the detector
/// fired are recognised too.
///
/// While barge-in's probe listens (a loud stretch over a reply: is it
/// words?), the probe's request gets the pre-roll and then every buffer,
/// and the pre-roll stops being trimmed, so if the probe cuts the reply,
/// the turn's request gets everything the probe heard.
final class Gate: @unchecked Sendable {
    private let lock = NSLock()
    private var request: SFSpeechAudioBufferRecognitionRequest?
    private var hostRecognition: HostRecognition?
    private var probe: SFSpeechAudioBufferRecognitionRequest?
    private var lastVoice: Date?
    let level = AudioLevel()
    static let prerollSeconds = 0.7
    /// The most kept while a probe listens or hands over (its window and
    /// the pre-roll, with room to spare).
    static let probeSeconds = 3.0
    private var keepsPreroll = false
    private var preroll: [AVAudioPCMBuffer] = []
    private var prerollNext = false

    func open(_ r: SFSpeechAudioBufferRecognitionRequest?, hostRecognition: HostRecognition? = nil) {
        lock.lock(); defer { lock.unlock() }
        request = r
        self.hostRecognition = r == nil ? nil : hostRecognition
        lastVoice = nil
        Diag.shared.gate(r == nil ? nil : "turn")
        guard let r else { return }
        // Under the lock: no newer buffer can get in ahead of these.
        if prerollNext {
            for buffer in preroll {
                r.append(buffer)
                hostRecognition?.append(buffer)
            }
        }
        prerollNext = false
        preroll = []
    }

    /// Keep the pre-roll (barge-in is possible on this call).
    func keepPreroll(_ on: Bool) {
        lock.lock(); keepsPreroll = on; preroll = []; prerollNext = false; lock.unlock()
    }

    /// The next request starts with the pre-roll (he barged in).
    func usePrerollNext() {
        lock.lock(); prerollNext = keepsPreroll; lock.unlock()
    }

    /// Barge-in's probe: gets the pre-roll now, then the live buffers.
    func openProbe(_ r: SFSpeechAudioBufferRecognitionRequest) {
        lock.lock(); defer { lock.unlock() }
        probe = r
        Diag.shared.gate("probe")
        preroll.forEach(r.append)
    }

    /// The probe is done; `handOver`: it cut the reply, so the next request
    /// starts with everything it heard.
    func closeProbe(handOver: Bool) {
        lock.lock(); defer { lock.unlock() }
        probe = nil
        if request == nil { Diag.shared.gate(nil) }
        if handOver { prerollNext = keepsPreroll }
    }

    /// Buffers the microphone has delivered so far (a listen with none for
    /// a while: the engine or its tap is dead).
    var received: Int {
        lock.lock(); defer { lock.unlock() }
        return count
    }
    private var count = 0

    func voiceQuiet(at now: Date) -> TimeInterval {
        lock.lock(); defer { lock.unlock() }
        return lastVoice.map { now.timeIntervalSince($0) } ?? .infinity
    }

    func append(_ buffer: AVAudioPCMBuffer) {
        level.measure(buffer)
        let volume = level.latest
        Diag.shared.micBuffer(volume)
        lock.lock()
        count &+= 1
        if let request {
            if volume >= Self.voiceFloor { lastVoice = Date() }
            // Closing the gate waits for both appends before final recognition starts.
            request.append(buffer)
            hostRecognition?.append(buffer)
            lock.unlock()
            return
        }
        let p = probe
        if keepsPreroll, let copy = Self.copy(buffer) {
            preroll.append(copy)
            let limit = p != nil || prerollNext ? Self.probeSeconds : Self.prerollSeconds
            var kept = preroll.reduce(0.0) { $0 + Self.seconds($1) }
            while preroll.count > 1, kept - Self.seconds(preroll[0]) >= limit {
                kept -= Self.seconds(preroll.removeFirst())
            }
        }
        lock.unlock()
        p?.append(buffer)
    }

    /// Same RMS floor as the call's barge-in detector, about -35 dB.
    private static let voiceFloor = 0.5

    /// How much audio the pre-roll holds (tests).
    var prerollHeld: TimeInterval {
        lock.lock(); defer { lock.unlock() }
        return preroll.reduce(0.0) { $0 + Self.seconds($1) }
    }

    private static func seconds(_ b: AVAudioPCMBuffer) -> Double {
        Double(b.frameLength) / b.format.sampleRate
    }

    /// The tap reuses its buffers: the pre-roll keeps copies.
    static func copy(_ b: AVAudioPCMBuffer) -> AVAudioPCMBuffer? {
        guard b.frameLength > 0, let out = AVAudioPCMBuffer(pcmFormat: b.format, frameCapacity: b.frameLength) else { return nil }
        out.frameLength = b.frameLength
        let from = UnsafeMutableAudioBufferListPointer(UnsafeMutablePointer(mutating: b.audioBufferList))
        let to = UnsafeMutableAudioBufferListPointer(out.mutableAudioBufferList)
        for (src, var dst) in zip(from, to) {
            guard let s = src.mData, let d = dst.mData else { return nil }
            let n = min(src.mDataByteSize, dst.mDataByteSize)
            memcpy(d, s, Int(n))
            dst.mDataByteSize = n
        }
        return out
    }
}

@MainActor
final class CallAudio {
    let gate = Gate()
    /// What the phone plays (speech and tones), measured at the mixer.
    let outLevel = AudioLevel()
    /// The microphone (or the recorded questions), measured at the gate.
    var micLevel: AudioLevel { gate.level }
    private let engine = AVAudioEngine()
    private let player = AVAudioPlayerNode()
    /// Speech, rendered by the synthesizer and played here, not by the
    /// synthesizer itself, so its level can be read.
    private let speechPlayer = AVAudioPlayerNode()
    private var speechFormat: AVAudioFormat?
    private var hostSpeech: HostSpeechPlayback?
    private var hostPrewarm: Task<Void, Never>?
    private var speechDone: ((Bool) -> Void)?
    /// Which speech is current: a cut one's late buffers are dropped.
    private var speechGen = 0
    private var speechHeard = false
    /// When the reply's first buffer was scheduled, and how much it holds.
    private var speechStarted: Date?
    private var speechSeconds: TimeInterval = 0
    private let toneFormat = AVAudioFormat(standardFormatWithSampleRate: 44_100, channels: 1)!
    /// Recorded questions instead of the microphone (SB_CALL_FILES).
    private(set) var files: [URL]
    private var observers: [NSObjectProtocol] = []
    var onInterruption: ((Bool) -> Void)?
    /// The engine restarted (a route or configuration change): the call
    /// opens a fresh recognition request (CallController.audioRestarted).
    var onRestart: (() -> Void)?
    /// An interruption began and hasn't ended yet.
    private var interrupted = false
    /// Restarts in a row that didn't bring the microphone back.
    private var restartTries = 0
    private var restartScheduled = false
    private var inputTapped = false
    private(set) var running = false

    /// False: neither the microphone nor recorded files (SB_CALL_SAY).
    let usesMicrophone: Bool
    /// The setting last requested from the stopped engine. A rejected setting
    /// is tried again when the next route requests a different configuration.
    private var requestedVoiceProcessing = false
    /// The engine's voice processing is on: what it plays is cancelled from
    /// the microphone, so he can talk over a reply (BargeIn.swift).
    private(set) var echoCancelled = false

    /// The audio session's configuration, and route changes (earbuds in or
    /// out) applied to it.
    let router: AudioRouter

    init(files: [URL] = [], microphone: Bool = true, echoCancel: Bool = false) {
        self.files = files
        usesMicrophone = microphone && files.isEmpty
        router = AudioRouter(session: SystemAudioSession(), echoCancel: microphone && files.isEmpty && echoCancel,
                             choice: usesMicrophone ? .saved : .automatic)
    }

    // Voice processing would force the phone mic + A2DP route back to HFP.
    // Check the actual output, including immediately after disconnection.
    nonisolated static func canInterrupt(echoCancelled: Bool, outputs: [AVAudioSession.Port]) -> Bool {
        echoCancelled || (!outputs.isEmpty && outputs.allSatisfy {
            $0 == .headphones || $0 == .bluetoothA2DP || $0 == .bluetoothHFP || $0 == .bluetoothLE
        })
    }

    var canInterrupt: Bool {
        Self.canInterrupt(echoCancelled: echoCancelled, outputs: router.session.outputPorts)
    }

    func duckReply(_ ducked: Bool) {
        speechPlayer.volume = ducked ? 0.15 : 1
    }

    /// Both host speech and rendered iPhone speech use this player.
    var playingThroughEngine: Bool { hostSpeech?.isPlaying == true || (speechDone != nil && speechHeard) }

    func start() throws {
        // Where the sound goes, from the ports there are (AudioRoute.swift).
        let plan = try router.start()
        configureVoiceProcessing(plan.voiceProcessing)
        engine.attach(player)
        engine.connect(player, to: engine.mainMixerNode, format: toneFormat)
        engine.attach(speechPlayer)
        speechFormat = nil
        if usesMicrophone {
            let format = engine.inputNode.outputFormat(forBus: 0)
            guard format.sampleRate > 0, format.channelCount > 0 else {
                Diag.log("mic.unavailable", ["rate": format.sampleRate, "channels": Int(format.channelCount)])
                throw APIError(message: "No microphone is available.")
            }
            Self.tap(engine.inputNode, format: format, into: gate)
            inputTapped = true
            Diag.log("mic.tap", ["rate": format.sampleRate, "channels": Int(format.channelCount)])
        }
        engine.prepare()
        try engine.start()
        Diag.log("audio.engine.start", ["echo_cancelled": echoCancelled, "mic": usesMicrophone])
        Self.meter(engine.mainMixerNode, into: outLevel)
        running = true
        watch()
    }

    func stop() {
        Diag.log("audio.stop", ["running": running])
        cancelHostPrewarm()
        observers.forEach(NotificationCenter.default.removeObserver)
        observers = []
        router.onDeviceChange = nil
        gate.open(nil)
        removeInputTap()
        engine.mainMixerNode.removeTap(onBus: 0)
        stopSpeech()
        player.stop()
        engine.stop()
        if echoCancelled { try? engine.inputNode.setVoiceProcessingEnabled(false) }
        echoCancelled = false
        gate.keepPreroll(false)
        running = false
        gate.level.reset()
        outLevel.reset()
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }

    /// AirPods in or out change the input format: a tap with the old one
    /// crashes, so it is put back. A phone call or Siri pauses the call.
    private func watch() {
        let nc = NotificationCenter.default
        observers.append(nc.addObserver(forName: MicrophoneChoice.changed, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self, self.usesMicrophone, self.running else { return }
                self.pendingInput = .saved
                // Wake an empty listen. A partial transcript or playing
                // reply gets to finish before the route changes.
                self.onRestart?()
            }
        })
        observers.append(nc.addObserver(forName: .AVAudioEngineConfigurationChange, object: engine, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.scheduleRestart() }
        })
        // Earbuds in or out: the router re-applies the microphone and output
        // for the new ports and, for a device change, restarts the engine.
        router.onDeviceChange = { [weak self] _ in self?.scheduleRestart() }
        observers.append(nc.addObserver(forName: AVAudioSession.routeChangeNotification, object: nil, queue: .main) { [weak self] note in
            let raw = note.userInfo?[AVAudioSessionRouteChangeReasonKey] as? UInt
            MainActor.assumeIsolated {
                guard let self, self.running, let reason = raw.flatMap(AVAudioSession.RouteChangeReason.init) else { return }
                self.router.routeChanged(reason)
            }
        })
        observers.append(nc.addObserver(forName: AVAudioSession.interruptionNotification, object: nil, queue: .main) { [weak self] note in
            let began = (note.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt) == AVAudioSession.InterruptionType.began.rawValue
            MainActor.assumeIsolated {
                self?.interrupted = began
                if !began { self?.recover() }
                self?.onInterruption?(began)
            }
        })
        // iOS doesn't always send the end of an interruption (a phone call
        // answered and hung up, Siri dismissed while the app was behind):
        // back in the front, the call takes the audio again.
        observers.append(nc.addObserver(forName: UIApplication.didBecomeActiveNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self, self.interrupted else { return }
                Diag.log("audio.interruption.assumed_ended")
                self.interrupted = false
                self.recover()
                self.onInterruption?(false)
            }
        })
        observers.append(nc.addObserver(forName: AVAudioSession.mediaServicesWereResetNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.stop()
                do { try self.start(); Diag.log("audio.restarted_after_reset") } catch { Diag.log("audio.restart_failed", Diag.error(error)) }
            }
        })
    }

    /// The audio again after an interruption or a dead microphone: the
    /// session back on, the engine and its tap restarted.
    func recover() {
        guard running else { return }
        // The whole configuration again, not only the session back on: the
        // interruption may have left the route elsewhere (TN-491).
        do { try router.configure(activate: true, trigger: "recover") } catch { Diag.log("audio.reactivate_failed", Diag.error(error)) }
        restartEngine()
    }

    private(set) var pendingInput: MicrophoneChoice?

    func switchMic(to choice: MicrophoneChoice? = nil) throws {
        guard running, !interrupted else { throw APIError(message: "Audio interrupted.") }
        gate.open(nil)
        removeInputTap()
        engine.stop()
        configureVoiceProcessing(false)
        defer { restartEngine() }
        if let choice {
            pendingInput = nil
            try router.select(choice)
        } else {
            try router.usePhoneMic()
        }
        gate.level.reset()
    }

    private func restartEngine() {
        guard running, !interrupted else { return }
        removeInputTap()
        engine.mainMixerNode.removeTap(onBus: 0)
        if let desired = router.plan?.voiceProcessing, desired != requestedVoiceProcessing {
            // The I/O unit can only switch processing while stopped. Its
            // players can lose queued speech, so let the synthesizer replay
            // the current reply on the new route.
            finishSpeech(false, gen: speechGen)
            hostSpeech?.playbackFailed()
            speechPlayer.stop()
            engine.stop()
            configureVoiceProcessing(desired)
        }
        var tapped = !usesMicrophone
        if usesMicrophone {
            let format = engine.inputNode.outputFormat(forBus: 0)
            // Mid-switch (AirPods coming or going) the input can report no
            // format for a moment: then the tap goes back on a moment later.
            if format.sampleRate > 0, format.channelCount > 0 {
                Self.tap(engine.inputNode, format: format, into: gate)
                inputTapped = true
                tapped = true
            }
        }
        Self.meter(engine.mainMixerNode, into: outLevel)
        if !engine.isRunning { try? engine.start() }
        Diag.log("audio.engine.restart", ["running": engine.isRunning, "speech": speechDone != nil,
                                          "rate": usesMicrophone ? engine.inputNode.outputFormat(forBus: 0).sampleRate : 0])
        // Stopping the engine stops its players, and a stopped player never
        // finishes what it holds: start them again, or a tone or reply
        // waits forever (the call stuck on "Connecting"). Voice processing
        // (barge-in) changes the configuration right after the start.
        if engine.isRunning {
            player.play()
            if speechDone != nil || hostSpeech?.isPlaying == true { speechPlayer.play() }
        }
        if let wait = Self.retryAfter(tapped: tapped, running: engine.isRunning, tries: restartTries) {
            restartTries += 1
            Diag.log("audio.engine.retry", ["tries": restartTries])
            Task { [weak self] in
                try? await Task.sleep(for: wait)
                self?.restartEngine()
            }
        } else {
            restartTries = 0
        }
        onRestart?()
    }

    private func scheduleRestart() {
        guard running, !restartScheduled else { return }
        restartScheduled = true
        Task { @MainActor [weak self] in
            guard let self else { return }
            restartScheduled = false
            restartEngine()
        }
    }

    private func removeInputTap() {
        guard inputTapped else { return }
        engine.inputNode.removeTap(onBus: 0)
        inputTapped = false
    }

    private func configureVoiceProcessing(_ enabled: Bool) {
        guard usesMicrophone else { return }
        requestedVoiceProcessing = enabled
        let input = engine.inputNode
        do {
            if input.isVoiceProcessingEnabled != enabled {
                try input.setVoiceProcessingEnabled(enabled)
            }
            if enabled {
                input.voiceProcessingOtherAudioDuckingConfiguration =
                    .init(enableAdvancedDucking: false, duckingLevel: .min)
            }
            Diag.log("audio.voice_processing", ["on": enabled])
        } catch {
            Diag.log("audio.voice_processing", Diag.error(error, ["requested": enabled]))
        }
        echoCancelled = input.isVoiceProcessingEnabled
        gate.keepPreroll(router.echoCancel)
    }

    /// After a restart that didn't bring the microphone back (no input
    /// format yet, or the engine wouldn't start): how long until the next
    /// try; nil when it worked, or after 6 tries (≈ 8 s).
    nonisolated static func retryAfter(tapped: Bool, running: Bool, tries: Int) -> Duration? {
        guard !(tapped && running), tries < 6 else { return nil }
        return .milliseconds(250 << min(tries, 3))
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
        while !Task.isCancelled, let buf = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: chunk),
              (try? file.read(into: buf, frameCount: chunk)) != nil, buf.frameLength > 0 {
            guard !Task.isCancelled else { return }
            gate.append(buf)
            try? await Task.sleep(for: .seconds(Double(buf.frameLength) / format.sampleRate))
        }
        for _ in 0..<30 { // 3 s of silence: the pause that ends the turn
            guard !Task.isCancelled,
                  let quiet = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(format.sampleRate / 10)) else { return }
            quiet.frameLength = quiet.frameCapacity // zero-filled
            gate.append(quiet)
            try? await Task.sleep(for: .milliseconds(100))
        }
    }

    nonisolated private static func tap(_ input: AVAudioInputNode, format: AVAudioFormat, into gate: Gate) {
        input.installTap(onBus: 0, bufferSize: 1024, format: format) { buffer, _ in
            gate.append(buffer)
        }
    }

    nonisolated private static func meter(_ mixer: AVAudioMixerNode, into level: AudioLevel) {
        mixer.installTap(onBus: 0, bufferSize: 1024, format: nil) { buffer, _ in
            level.measure(buffer)
        }
    }

    // MARK: speech

    func cancelHostPrewarm() {
        hostPrewarm?.cancel()
        hostPrewarm = nil
    }

    func prewarmHostSpeech(_ api: API, locale: String, afterInterruption: Bool = false) {
        cancelHostPrewarm()
        Diag.log("tts.host_prewarm_start", ["locale": locale])
        hostPrewarm = Task.detached(priority: .userInitiated) {
            let start = Date()
            do {
                if afterInterruption { try await Task.sleep(for: .milliseconds(250)) }
                for attempt in 1...4 {
                    try Task.checkCancellation()
                    do {
                        let ready = try await api.prewarmHostSpeech(locale: locale)
                        try Task.checkCancellation()
                        Diag.log(ready ? "tts.host_ready" : "tts.host_prewarm_requested",
                                 ["locale": locale, "attempt": attempt,
                                  "ms": Int(Date().timeIntervalSince(start) * 1000)])
                        return
                    } catch let error as APIError where error.status == 429 && attempt < 4 {
                        // A previous stream may still be releasing the worker.
                        try await Task.sleep(for: .milliseconds(250 * attempt))
                    }
                }
            } catch {
                if !Task.isCancelled { Diag.log("tts.host_prewarm_failed", Diag.error(error)) }
            }
        }
    }

    func speakOnHost(_ text: String, locale: String, api: API) async -> HostSpeechPlayback.Outcome {
        guard running, !text.isEmpty else { return .fallback }
        stopSpeech()
        let playback = HostSpeechPlayback()
        hostSpeech = playback
        let outcome = await playback.play { consume in
            try await api.readHostSpeech(text, locale: locale, consume: consume)
        } schedule: { [weak self] pcm, played in
            guard let self, engine.isRunning, let buffer = Self.hostBuffer(pcm) else { return false }
            connectSpeechPlayer(to: buffer.format)
            Self.schedule(buffer, on: speechPlayer, then: played)
            if !speechPlayer.isPlaying { speechPlayer.play() }
            return true
        }
        if hostSpeech === playback {
            hostSpeech = nil
            speechPlayer.stop()
        }
        // A barge-in can retire the synthesis process. Start its replacement
        // during the next listen, unless the call ended or another reply began.
        if outcome == .cancelled, running, hostSpeech == nil {
            prewarmHostSpeech(api, locale: locale, afterInterruption: true)
        }
        return outcome
    }

    private static let hostFormat = AVAudioFormat(standardFormatWithSampleRate: 24_000, channels: 1)!

    private static func hostBuffer(_ pcm: Data) -> AVAudioPCMBuffer? {
        let samples = AVAudioFrameCount(pcm.count / 2)
        guard let buffer = AVAudioPCMBuffer(pcmFormat: hostFormat, frameCapacity: samples),
              let channel = buffer.floatChannelData?[0] else { return nil }
        buffer.frameLength = samples
        pcm.withUnsafeBytes { (bytes: UnsafeRawBufferPointer) in
            for i in 0..<Int(samples) {
                let bits = UInt16(bytes[2 * i]) | (UInt16(bytes[2 * i + 1]) << 8)
                channel[i] = Float(Int16(bitPattern: bits)) / 32_768
            }
        }
        return buffer
    }

    /// Renders the utterance with the synthesizer and plays it through the
    /// engine; returns when it has been heard (true), or false if nothing
    /// could be rendered (the caller then lets the synthesizer speak).
    func speak(_ u: AVSpeechUtterance, with synth: AVSpeechSynthesizer) async -> Bool {
        guard running else { return false }
        stopSpeech()
        speechGen += 1
        let gen = speechGen
        speechHeard = false
        speechStarted = nil
        speechSeconds = 0
        return await withCheckedContinuation { (c: CheckedContinuation<Bool, Never>) in
            speechDone = { c.resume(returning: $0) }
            let chunks = AsyncStream<SpeechChunk> { cont in Self.render(u, with: synth, into: cont) }
            Task { await self.play(chunks, gen: gen) }
            // Nothing at all within a few seconds: give up on rendering.
            Task { [weak self] in
                try? await Task.sleep(for: .seconds(4))
                guard let self, self.speechGen == gen, !self.speechHeard else { return }
                Diag.log("tts.render_timeout")
                self.finishSpeech(false, gen: gen)
            }
        }
    }

    /// Cuts the speech now (the call's `stop()`).
    func stopSpeech() {
        hostSpeech?.stop()
        hostSpeech = nil
        speechPlayer.stop()
        finishSpeech(true, gen: speechGen)
    }

    private func finishSpeech(_ played: Bool, gen: Int) {
        guard gen == speechGen, let done = speechDone else { return }
        speechDone = nil
        done(played)
    }

    private func play(_ chunks: AsyncStream<SpeechChunk>, gen: Int) async {
        var held: AVAudioPCMBuffer?
        func current() -> Bool { gen == speechGen && speechDone != nil }
        for await chunk in chunks {
            guard current() else { return } // cut, or a newer one
            guard let buffer = chunk.buffer.flatMap(Self.playable) else { continue }
            speechHeard = true
            if let h = held { schedule(h, last: false, gen: gen) }
            held = buffer
        }
        guard current() else { return }
        guard let last = held else { return finishSpeech(false, gen: gen) }
        schedule(last, last: true, gen: gen)
        // Its end is reported when the last buffer has played. If the engine
        // stalls for good (a restart that failed), that never comes and the
        // call would sit on "speaking": go on once it should long be over.
        let left = speechSeconds - Date().timeIntervalSince(speechStarted ?? Date())
        Task { [weak self] in
            try? await Task.sleep(for: .seconds(max(0, left) + Self.playbackSlack))
            guard let self, self.speechGen == gen, self.speechDone != nil else { return }
            Diag.log("tts.playback_timeout", ["seconds": self.speechSeconds])
            self.finishSpeech(true, gen: gen)
        }
    }

    /// How late a reply's end may come before the call goes on without it.
    static let playbackSlack: TimeInterval = 5

    private func schedule(_ buffer: AVAudioPCMBuffer, last: Bool, gen: Int) {
        if speechStarted == nil { speechStarted = Date() }
        speechSeconds += Double(buffer.frameLength) / buffer.format.sampleRate
        connectSpeechPlayer(to: buffer.format)
        if last {
            Self.schedule(buffer, on: speechPlayer) { [weak self] in self?.finishSpeech(true, gen: gen) }
        } else {
            speechPlayer.scheduleBuffer(buffer)
        }
        if !speechPlayer.isPlaying { speechPlayer.play() }
    }

    private func connectSpeechPlayer(to format: AVAudioFormat) {
        guard speechFormat != format else { return }
        engine.disconnectNodeOutput(speechPlayer)
        engine.connect(speechPlayer, to: engine.mainMixerNode, format: format)
        speechFormat = format
    }

    nonisolated private static func schedule(_ buffer: AVAudioPCMBuffer, on player: AVAudioPlayerNode,
                                             then: @escaping @MainActor () -> Void) {
        player.scheduleBuffer(buffer, completionCallbackType: .dataPlayedBack) { _ in
            Task { @MainActor in then() }
        }
    }

    /// Calls back from the synthesizer's own thread; the last chunk is empty.
    nonisolated private static func render(_ u: AVSpeechUtterance, with synth: AVSpeechSynthesizer,
                                           into cont: AsyncStream<SpeechChunk>.Continuation) {
        synth.write(u) { buffer in
            let pcm = buffer as? AVAudioPCMBuffer
            if let pcm, pcm.frameLength > 0 {
                cont.yield(SpeechChunk(buffer: pcm))
            } else {
                cont.finish()
            }
        }
    }

    /// The synthesizer may hand 16-bit samples; the player takes floats.
    nonisolated private static func playable(_ b: AVAudioPCMBuffer) -> AVAudioPCMBuffer? {
        if b.format.commonFormat == .pcmFormatFloat32 && !b.format.isInterleaved { return b }
        guard let to = AVAudioFormat(standardFormatWithSampleRate: b.format.sampleRate, channels: b.format.channelCount),
              let conv = AVAudioConverter(from: b.format, to: to),
              let out = AVAudioPCMBuffer(pcmFormat: to, frameCapacity: b.frameLength) else { return nil }
        do { try conv.convert(to: out, from: b) } catch { return nil }
        return out
    }

    // MARK: tones

    func cue(_ cue: Cue) async {
        guard running else { Diag.log("cue.skipped", ["cue": "\(cue)", "reason": "audio_not_running"]); return }
        Diag.shared.mark("cue")
        let notes: [(Double, Double)] = switch cue {
        case .yourTurn: [(660, 0.07), (990, 0.09)]
        case .sent: [(990, 0.06), (740, 0.08)]
        case .problem: [(330, 0.18)]
        }
        guard let buffer = tone(notes) else { return }
        if !player.isPlaying { player.play() }
        // A tone never holds the call up: if the engine stalls and the
        // buffer is never played back, go on after its length plus a second.
        let limit = Double(buffer.frameLength) / toneFormat.sampleRate + 1
        await withCheckedContinuation { (c: CheckedContinuation<Void, Never>) in
            let once = ResumeOnce(c)
            player.scheduleBuffer(buffer, completionCallbackType: .dataPlayedBack) { _ in once.resume() }
            DispatchQueue.main.asyncAfter(deadline: .now() + limit) {
                if once.resume() { print("switchboard: call: a tone was never played back, going on"); Diag.log("cue.timeout", ["cue": "\(cue)"]) }
            }
        }
        Diag.log("cue.done", ["cue": "\(cue)", "ms": Diag.shared.elapsed("cue"), "engine": engine.isRunning, "player": player.isPlaying])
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
    var recognitionTarget: @MainActor () -> VocabTarget? = { nil }
    private let hostRecognitionAPI: API?
    var feedback: (String?) -> Void = { _ in }
    private var triedPhone = false
    private var lastInput: AVAudioSession.Port?

    nonisolated static func needsPhoneMic(bluetooth: Bool, tried: Bool, hasSignal: Bool,
                                          elapsed: TimeInterval, buffers: Int, transcript: String) -> Bool {
        bluetooth && !tried && transcript.isEmpty && (buffers == 0 || !hasSignal)
            && elapsed >= (buffers == 0 ? noSoundAfter : 3)
    }
    var pause: TimeInterval = 1.2
    var window: TimeInterval = 45
    private(set) var onDevice = false
    /// The words to hint the recognizer with, read at each listen's start
    /// (docs/vocab.md): never waited for; a new list counts from the next listen.
    var hints: @MainActor () -> [String] = { [] }

    private var stopped = false
    private var listening = false
    private var wantsTurn = false
    private var refinement: (task: Task<Void, Never>, result: AsyncStream<String>.Continuation)?

    init(audio: CallAudio, language: String, hostRecognitionAPI: API? = nil) {
        self.audio = audio
        self.language = language
        self.hostRecognitionAPI = hostRecognitionAPI
    }

    func stop() {
        guard listening else { return }
        stopped = true
        audio.gate.open(nil)
        refinement?.task.cancel()
        refinement?.result.finish()
    }

    func yieldWhenQuiet() {
        if listening { wantsTurn = true }
    }

    func listen(onPartial: @escaping @MainActor (String) -> Void) async -> Heard {
        guard !listening, !Task.isCancelled else { return .cancelled }
        if let input = audio.pendingInput {
            do {
                try audio.switchMic(to: input)
                triedPhone = false
                feedback(nil)
            } catch {
                return .failed("Couldn’t change the microphone. Check your connection and try again.")
            }
        }
        if let selected = audio.router.choice.port, !audio.router.phoneFallback,
           selected != audio.router.plan?.preferredInput {
            feedback("Selected microphone unavailable. Using the iPhone mic.")
        }
        stopped = false
        wantsTurn = false
        listening = true
        defer { listening = false; stopped = false }

        guard let (rec, req) = Self.recognizer(language) else {
            Diag.log("asr.unavailable", ["language": language])
            try? await Task.sleep(for: .seconds(1))
            if stopped || Task.isCancelled { return .cancelled }
            return .failed("speech recognition isn't available right now.")
        }
        onDevice = req.requiresOnDeviceRecognition
        let words = hints()
        if !words.isEmpty { req.contextualStrings = words }
        let hostRecognition = hostRecognitionAPI.flatMap { api in
            HostRecognition.enabled(api: api, locale: rec.locale.identifier.replacingOccurrences(of: "_", with: "-"),
                                    hints: words, target: recognitionTarget())
        }
        Diag.shared.asrStart(["on_device": onDevice, "language": language, "pause": pause, "window": window,
                              "hints": words.count])

        let box = Heard.Box()
        let task = Self.recognize(rec, req, into: box)
        // Ignore setup noise and the opening cue. After a working turn,
        // normal pauses on the same microphone must not switch the route.
        let input = audio.router.plan?.preferredInput
        if input != lastInput {
            audio.gate.level.reset()
            lastInput = input
        }
        audio.gate.open(req, hostRecognition: hostRecognition)
        let feeding = audio.playNextFile()

        let heard = await waitForEndpoint(box, replaying: feeding?.url, onPartial: onPartial)
        audio.gate.open(nil)
        req.endAudio()
        task.cancel()
        feeding?.task.cancel()

        if Task.isCancelled { return .cancelled }
        guard case let .said(fallback) = heard else { return heard }
        guard !stopped else { return .cancelled }
        guard let hostRecognition else { return heard }
        return await refine(fallback, with: hostRecognition)
    }

    private func refine(_ fallback: String, with hostRecognition: HostRecognition) async -> Heard {
        guard !stopped, !Task.isCancelled else { return .cancelled }
        let (results, result) = AsyncStream<String>.makeStream(bufferingPolicy: .bufferingNewest(1))
        // Each turn owns its result. Stop can release the listener even if the host is still replying.
        let task = Task {
            defer { result.finish() }
            guard !Task.isCancelled else { return }
            let text = await hostRecognition.finish(fallback: fallback) { [weak self] in
                self?.feedback(HostRecognition.fallbackMessage)
            }
            if !Task.isCancelled { result.yield(text) }
        }
        refinement = (task, result)
        defer {
            task.cancel()
            result.finish()
            refinement = nil
        }
        var iterator = results.makeAsyncIterator()
        guard let text = await iterator.next(), !stopped, !Task.isCancelled else { return .cancelled }
        return .said(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? fallback : text)
    }

    private func waitForEndpoint(_ box: Heard.Box, replaying file: URL?,
                                 onPartial: @MainActor (String) -> Void) async -> Heard {
        let started = Date()
        let firstBuffer = audio.gate.received
        var warned = false
        var transcript = ""
        var lastChange = Date()
        while true {
            try? await Task.sleep(for: .milliseconds(100))
            if stopped || Task.isCancelled {
                if transcript.isEmpty, let file { audio.replay(file) }
                return .cancelled
            }
            let (text, done) = box.read()
            if !text.isEmpty, text != transcript {
                transcript = text
                lastChange = Date()
                feedback(nil)
                Diag.shared.asrPartial()
                onPartial(text)
            }
            let failure = box.failure
            // Recorded files start after a moment of their own: only the
            // microphone is expected to deliver at once.
            let buffers = audio.usesMicrophone ? audio.gate.received &- firstBuffer : 1
            let now = Date()
            let poll = Poll(transcript: transcript, quiet: now.timeIntervalSince(lastChange),
                            speechQuiet: audio.gate.voiceQuiet(at: now),
                            elapsed: now.timeIntervalSince(started), done: done,
                            error: failure?.code, errorText: failure?.text ?? "", buffers: buffers,
                            wantsTurn: wantsTurn)
            if audio.usesMicrophone, transcript.isEmpty, !wantsTurn {
                let bluetooth = audio.router.plan?.preferredInput == .bluetoothHFP
                if Self.needsPhoneMic(bluetooth: bluetooth, tried: triedPhone,
                                      hasSignal: audio.gate.level.hasSignal, elapsed: poll.elapsed,
                                      buffers: buffers, transcript: transcript) {
                    triedPhone = true
                    Diag.log("asr.mic_fallback", ["buffers": buffers, "elapsed": poll.elapsed])
                    do {
                        try audio.switchMic()
                        feedback("No sound from Bluetooth. Please repeat into the iPhone mic.")
                        return .cancelled
                    } catch {
                        Diag.log("asr.mic_fallback_failed", Diag.error(error))
                        return .failed("Couldn’t switch microphones. Disconnect Bluetooth and try again.")
                    }
                }
                if !warned, poll.speechQuiet.isFinite, poll.speechQuiet >= 3 {
                    warned = true
                    feedback("I heard sound but couldn’t recognize the words. Please repeat.")
                    Diag.log("asr.no_words", ["buffers": buffers])
                }
                if !warned, poll.elapsed >= 6, !audio.gate.level.hasSignal {
                    warned = true
                    feedback("No microphone signal. Check your mic and try speaking again.")
                    Diag.log("asr.no_signal", ["buffers": buffers])
                }
            }
            if let heard = Self.verdict(poll, pause: pause, window: window) {
                if heard == .cancelled, let file { audio.replay(file) }
                if buffers == 0 {
                    // The engine or its tap is dead (a route change it didn't
                    // survive, the session switched off under it): restart.
                    Diag.log("asr.no_buffers", ["elapsed": poll.elapsed])
                    audio.recover()
                }
                return heard
            }
        }
    }

    /// One look at a listen in progress.
    struct Poll: Equatable, Sendable {
        var transcript = ""
        /// Since the words last changed.
        var quiet: TimeInterval = 0
        /// Since the last speech-level microphone buffer.
        var speechQuiet: TimeInterval = .infinity
        /// Since the listen started.
        var elapsed: TimeInterval = 0
        /// The recognizer ended (a final result or an error).
        var done = false
        /// Its error code, if it ended with one.
        var error: Int?
        var errorText = ""
        /// Microphone buffers that reached the gate since the listen started.
        var buffers = 1
        var wantsTurn = false
    }

    /// What a listen comes to at this poll; nil: keep listening.
    nonisolated static func verdict(_ p: Poll, pause: TimeInterval, window: TimeInterval) -> Heard? {
        // A recognizer can lag behind the mic. A pause needs both the words
        // and the microphone to have gone quiet.
        let audioPaused = p.speechQuiet >= pause
        if !p.transcript.isEmpty {
            return p.done || (p.quiet >= pause && audioPaused) ? .said(p.transcript) : nil
        }
        if p.buffers == 0 && p.elapsed >= noSoundAfter { return .failed("The microphone isn't sending any sound.") }
        // A recognizer that gives up at once is not let to spin: 1 s at least.
        if p.done && p.elapsed >= 1 {
            if let code = p.error, !quietErrors.contains(code) { return .failed(p.errorText) }
            return .silence
        }
        // A newly opened turn reserves enough time for speech to reach the
        // microphone, even when a server event arrives immediately.
        if p.wantsTurn && p.elapsed >= pause && audioPaused { return .cancelled }
        if p.elapsed >= window && audioPaused { return .silence }
        return nil
    }

    /// Errors that only mean nothing was said: no speech (1110), cancelled
    /// (216, 301), retry (203).
    nonisolated static let quietErrors: Set<Int> = [1110, 216, 301, 203]
    /// A microphone that has delivered nothing for this long is dead.
    nonisolated static let noSoundAfter: TimeInterval = 2

    /// The call's recognizer for `language` (or US English) and a request
    /// for it: on-device when it can be, partial results, punctuation. Also
    /// barge-in's probe (BargeIn.swift).
    static func recognizer(_ language: String) -> (SFSpeechRecognizer, SFSpeechAudioBufferRecognitionRequest)? {
        let locale = language.isEmpty ? Locale.current : Locale(identifier: language)
        guard let rec = SFSpeechRecognizer(locale: locale) ?? SFSpeechRecognizer(locale: Locale(identifier: "en-US")),
              rec.isAvailable else { return nil }
        var onDevice = rec.supportsOnDeviceRecognition
        #if targetEnvironment(simulator)
        onDevice = false // claimed, but its on-device recognizer fails to start
        #endif
        let req = SFSpeechAudioBufferRecognitionRequest()
        req.shouldReportPartialResults = true
        req.requiresOnDeviceRecognition = onDevice // Apple live recognition, independent of host finalization
        req.addsPunctuation = true
        return (rec, req)
    }

    /// Results arrive on Speech's own thread; they are kept in the box.
    nonisolated private static func recognize(_ rec: SFSpeechRecognizer, _ req: SFSpeechAudioBufferRecognitionRequest,
                                              into box: Heard.Box) -> SFSpeechRecognitionTask {
        rec.recognitionTask(with: req) { result, error in
            if let error { print("switchboard: call recognition: \(error.localizedDescription)"); Diag.log("asr.error", Diag.error(error)) }
            if let result, result.isFinal { Diag.log("asr.final", ["len": result.bestTranscription.formattedString.count]) }
            // No speech (1110), cancelled (301, 216): a quiet turn, not a problem.
            box.write(result?.bestTranscription.formattedString, done: (result?.isFinal ?? false) || error != nil,
                      error: error as NSError?)
        }
    }
}

extension Heard {
    /// The latest words and whether recognition ended, written from Speech's thread.
    final class Box: @unchecked Sendable {
        private let lock = NSLock()
        private var text = ""
        private var done = false
        private var error: (code: Int, text: String)?

        func write(_ t: String?, done d: Bool, error e: NSError? = nil) {
            lock.lock()
            if let t, !t.isEmpty { text = t }
            if d { done = true }
            if let e, error == nil { error = (e.code, e.localizedDescription) }
            lock.unlock()
        }

        func read() -> (String, Bool) {
            lock.lock(); defer { lock.unlock() }
            return (text, done)
        }

        var failure: (code: Int, text: String)? {
            lock.lock(); defer { lock.unlock() }
            return error
        }
    }
}

/// One buffer from the synthesizer, handed across threads.
struct SpeechChunk: @unchecked Sendable {
    let buffer: AVAudioPCMBuffer?
}

// MARK: - mouth

/// Start on the first frame and keep enough audio scheduled to cover Bluetooth
/// latency. dataPlayedBack includes output latency, so a two-frame queue
/// (160 ms) can drain long before the first completion reaches the app.
@MainActor
final class HostSpeechPlayback {
    enum Outcome: Equatable {
        case fallback
        /// Playback was committed, including when the host failed partway through.
        case played
        case cancelled
    }

    private static let bytesPerSecond = 24_000 * 2 // mono Int16
    private static let highWaterBytes = bytesPerSecond * 3 / 2
    private static let maxBuffers = 64 // also bound tiny frames
    private var queuedBytes = 0
    private var totalBytes = 0
    private var peakBytes = 0
    private var emptyDuringStream = 0
    private var firstScheduled: Date?
    private let firstAudioTimeout: Duration
    private var transfer: Task<Void, Never>?
    private var firstAudioTimer: Task<Void, Never>?
    private var playbackTimer: Task<Void, Never>?
    private var done: CheckedContinuation<Outcome, Never>?
    private var slot: CheckedContinuation<Void, Never>?
    private var pending = 0
    private var started = false
    private var inputEnded = false
    private(set) var framesPlayed = 0

    var isPlaying: Bool { pending > 0 }

    // A cold Pocket worker can take four seconds. A ready worker starts
    // immediately and stream failures still fall back without waiting.
    init(firstAudioTimeout: Duration = .seconds(5)) {
        self.firstAudioTimeout = firstAudioTimeout
    }

    func play(
        _ stream: @escaping @Sendable (@escaping HostSpeechFrames.Consumer) async throws -> Void,
        schedule: @escaping @MainActor (Data, @escaping @MainActor () -> Void) -> Bool
    ) async -> Outcome {
        guard !Task.isCancelled else { return .cancelled }
        let clock = ContinuousClock()
        let deadline = clock.now.advanced(by: firstAudioTimeout)
        return await withTaskCancellationHandler {
            await withCheckedContinuation { result in
                done = result
                firstAudioTimer = Task { [weak self] in
                    do { try await clock.sleep(until: deadline) } catch { return }
                    self?.firstAudioExpired()
                }
                transfer = Task { [weak self] in
                    do {
                        try await stream { [weak self] pcm in
                            guard let self else { throw CancellationError() }
                            try await self.enqueue(pcm, deadline: deadline, schedule: schedule)
                        }
                    } catch {
                        if !Task.isCancelled { Diag.log("tts.host_stream_failed", Diag.error(error)) }
                    }
                    self?.endInput()
                }
            }
        } onCancel: {
            Task { @MainActor in self.stop() }
        }
    }

    func stop() { finish(.cancelled) }

    func playbackFailed() {
        guard done != nil else { return }
        Diag.log("tts.host_playback_failed", ["started": started, "frames": framesPlayed])
        finish(started ? .played : .fallback)
    }

    private func enqueue(_ pcm: Data, deadline: ContinuousClock.Instant,
                         schedule: @MainActor (Data, @escaping @MainActor () -> Void) -> Bool) async throws {
        try Task.checkCancellation()
        guard done != nil else { throw CancellationError() }
        if !started, ContinuousClock.now >= deadline {
            firstAudioExpired()
            throw CancellationError()
        }
        let bytes = pcm.count
        guard schedule(pcm, { [weak self] in self?.framePlayed(bytes: bytes) }) else {
            playbackFailed()
            throw CancellationError()
        }
        if !started {
            started = true
            firstScheduled = Date()
            Diag.log("tts.host_first_frame", ["ms": Diag.shared.elapsed("tts")])
            firstAudioTimer?.cancel()
        }
        pending += 1
        if pending == 1 { watchPlayback() }
        queuedBytes += bytes
        totalBytes += bytes
        peakBytes = max(peakBytes, queuedBytes)
        while queuedBytes >= Self.highWaterBytes || pending >= Self.maxBuffers {
            await withCheckedContinuation { slot = $0 }
            try Task.checkCancellation()
        }
    }

    private func firstAudioExpired() {
        guard done != nil, !started else { return }
        Diag.log("tts.host_first_audio_timeout")
        finish(.fallback)
    }

    private func endInput() {
        guard done != nil else { return }
        inputEnded = true
        if pending == 0 { finish(started ? .played : .fallback) }
    }

    private func framePlayed(bytes: Int) {
        guard done != nil, pending > 0 else { return }
        framesPlayed += 1
        if framesPlayed == 1 {
            Diag.log("tts.host_played", ["ms": Diag.shared.elapsed("tts")])
        }
        pending -= 1
        queuedBytes -= bytes
        if pending == 0 && !inputEnded { emptyDuringStream += 1 }
        let waiter = slot
        slot = nil
        waiter?.resume()
        if inputEnded, pending == 0 {
            finish(.played)
        } else {
            watchPlayback()
        }
    }

    private func watchPlayback() {
        playbackTimer?.cancel()
        guard pending > 0 else { return }
        playbackTimer = Task { [weak self] in
            // Even a maximum-size frame plays in under 700 ms at 24 kHz.
            do { try await Task.sleep(for: .seconds(CallAudio.playbackSlack + 0.7)) } catch { return }
            guard !Task.isCancelled, let self else { return }
            Diag.log("tts.host_playback_timeout")
            self.playbackFailed()
        }
    }

    private func finish(_ outcome: Outcome) {
        guard let result = done else { return }
        done = nil
        if let firstScheduled {
            Diag.log("tts.host_queue", ["audio_ms": totalBytes * 1000 / Self.bytesPerSecond,
                                        "elapsed_ms": Int(Date().timeIntervalSince(firstScheduled) * 1000),
                                        "peak_ms": peakBytes * 1000 / Self.bytesPerSecond,
                                        "empty": emptyDuringStream, "frames": framesPlayed,
                                        "outcome": String(describing: outcome)])
        }
        pending = 0
        firstAudioTimer?.cancel()
        playbackTimer?.cancel()
        transfer?.cancel()
        let waiter = slot
        slot = nil
        waiter?.resume()
        result.resume(returning: outcome)
    }
}

@MainActor
final class SpeechMouth: Mouth {
    private let audio: CallAudio
    private let hostSpeechAPI: API?
    private let hostLocale: String
    private let synth = AVSpeechSynthesizer()
    private let delegate = SynthDelegate()
    private var waiting: [ObjectIdentifier: CheckedContinuation<Void, Never>] = [:]
    /// Cut by stop(): he is talking, so no echo wait.
    private var cut = false

    init(audio: CallAudio, hostSpeechAPI: API? = nil, language: String = "") {
        self.audio = audio
        self.hostSpeechAPI = hostSpeechAPI
        hostLocale = Self.hostSpeechLocale(language)
        synth.usesApplicationAudioSession = true
        synth.delegate = delegate
        delegate.onEnd = { [weak self] id in
            Task { @MainActor in self?.finished(id) }
        }
    }

    /// The first utterance after launch is slow to start: say nothing once.
    func warmUpLocalVoice() {
        let u = AVSpeechUtterance(string: " ")
        u.volume = 0
        synth.speak(u)
    }

    func say(_ text: String) async {
        cut = false
        Diag.shared.mark("tts")
        Diag.log("tts.start", ["requested": hostSpeechAPI == nil ? "iphone" : "host"], text: text)
        if let hostSpeechAPI {
            let locale = switch Voice.languageCode(of: text) {
            case "pt-BR": "pt-BR"
            case "en-US": "en-US"
            default: hostLocale
            }
            Diag.log("tts.host_request", ["locale": locale])
            switch await audio.speakOnHost(text, locale: locale, api: hostSpeechAPI) {
            case .played:
                await finishSpeaking()
                return
            case .cancelled:
                return
            case .fallback:
                guard !cut, !Task.isCancelled else { return }
                Diag.log("tts.host_fallback", ["ms": Diag.shared.elapsed("tts")])
                // Cancelling an in-flight reply can retire the worker. Warm its
                // replacement while Apple speaks, outside the next turn's deadline.
                audio.prewarmHostSpeech(hostSpeechAPI, locale: locale)
            }
        }
        // Through the call's engine, so the orb can follow the voice; if the
        // synthesizer renders nothing, it speaks it itself as before.
        let local = utterance(text)
        Diag.log("tts.iphone", ["reason": hostSpeechAPI == nil ? "setting" : "fallback",
                                "voice": local.voice?.name ?? "default"])
        if await !audio.speak(local, with: synth), !cut {
            synth.stopSpeaking(at: .immediate)
            print("switchboard: engine playback didn't finish; the synthesizer speaks it")
            Diag.log("tts.fallback", ["ms": Diag.shared.elapsed("tts")])
            let u = utterance(text)
            let id = ObjectIdentifier(u)
            await withCheckedContinuation { c in
                waiting[id] = c
                synth.speak(u)
            }
        }
        await finishSpeaking()
    }

    private func finishSpeaking() async {
        // The room's echo of the last word, before the microphone opens
        // (not when cut: he is already talking).
        Diag.log("tts.end", ["cut": cut, "ms": Diag.shared.elapsed("tts")])
        if !cut { try? await Task.sleep(for: .milliseconds(250)) }
    }

    static func hostSpeechLocale(_ language: String) -> String {
        let identifier = language.isEmpty ? Locale.current.identifier : language
        switch identifier.lowercased().split(whereSeparator: { $0 == "-" || $0 == "_" }).first {
        case "pt", "portuguese": return "pt-BR"
        default: return "en-US"
        }
    }

    private func utterance(_ text: String) -> AVSpeechUtterance {
        let u = AVSpeechUtterance(string: text)
        u.voice = Voice.bestVoice(for: Voice.languageCode(of: text) ?? hostLocale, preferFemale: true)
        u.prefersAssistiveTechnologySettings = false
        return u
    }

    func stop() {
        Diag.log("tts.stop", ["waiting": waiting.count, "playing": audio.playingThroughEngine])
        cut = true
        audio.stopSpeech()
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

// MARK: - scripted calls (tests)

/// Simulates the speaking phase without opening an audio device.
@MainActor
final class SilentMouth: Mouth {
    private var playback: Task<Void, Never>?

    func say(_ text: String) async {
        let playback = Task<Void, Never> { try? await Task.sleep(for: .seconds(1)) }
        self.playback = playback
        await playback.value
        self.playback = nil
    }

    func stop() { playback?.cancel() }
    func cue(_ cue: Cue) async {}
}

/// SB_CALL_SAY="first|second|end call": says these turns, one per listen,
/// without using a microphone or speaker. The call still sends its turns
/// to the paired test server.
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

    func yieldWhenQuiet() {
        if parked != nil { stop() }
    }

    func stop() {
        if let p = parked {
            parked = nil
            p.resume(returning: .cancelled)
        } else if listening {
            stoppedEarly = true
        }
    }
}

/// Resumes a continuation once, from whichever side gets there first.
final class ResumeOnce: @unchecked Sendable {
    private let lock = NSLock()
    private var cont: CheckedContinuation<Void, Never>?
    init(_ c: CheckedContinuation<Void, Never>) { cont = c }
    /// true if this call resumed it.
    @discardableResult func resume() -> Bool {
        lock.lock(); let c = cont; cont = nil; lock.unlock()
        c?.resume()
        return c != nil
    }
}
