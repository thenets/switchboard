import AVFoundation

// Where a call's audio goes (TN-491): the audio session's configuration,
// decided from the ports there are, and kept right when earbuds come or go
// mid-call. docs/voice-call.md, "Audio: where the sound goes".

/// The audio session a call wants, for the ports available now.
struct AudioPlan: Equatable {
    var category: AVAudioSession.Category
    var mode: AVAudioSession.Mode
    var options: AVAudioSession.CategoryOptions
    /// The microphone to ask for; nil leaves it to the system (the phone's).
    var preferredInput: AVAudioSession.Port?
    /// Never `.speaker`: with nothing plugged in, `.defaultToSpeaker` already
    /// picks the loudspeaker over the receiver, and forcing it would take the
    /// sound off a headset.
    var override: AVAudioSession.PortOverride
    /// Echo cancellation on the engine's input (barge-in needs it).
    var voiceProcessing: Bool
    /// Where the sound should end up: bluetooth_hfp, bluetooth_a2dp, wired or speaker.
    var output: String
    /// Why, for diagnostics.
    var why: String

    var diag: [String: any Sendable] {
        ["output": output, "why": why, "preferred_input": preferredInput?.rawValue ?? "-",
         "voice_processing": voiceProcessing, "hfp": options.contains(.allowBluetoothHFP),
         "a2dp": options.contains(.allowBluetoothA2DP), "speaker_default": options.contains(.defaultToSpeaker)]
    }
}

/// A saved preference survives disconnects. iOS may hide HFP until the
/// category allows it, so Bluetooth must be selectable before activation.
enum MicrophoneChoice: String, CaseIterable {
    case automatic, phone, bluetooth, wired, usb
    static let key = "microphoneInput"
    static let changed = Notification.Name("switchboard.microphoneInputChanged")
    static var saved: Self { UserDefaults.standard.string(forKey: key).flatMap(Self.init) ?? .automatic }

    var port: AVAudioSession.Port? {
        switch self {
        case .automatic: nil
        case .phone: .builtInMic
        case .bluetooth: .bluetoothHFP
        case .wired: .headsetMic
        case .usb: .usbAudio
        }
    }

    var title: String {
        switch self {
        case .automatic: "Automatic"
        case .phone: "iPhone microphone"
        case .bluetooth: "Bluetooth microphone"
        case .wired: "Wired headset"
        case .usb: "USB microphone"
        }
    }

    var display: String {
        guard self != .phone, let port else { return title }
        return AVAudioSession.sharedInstance().availableInputs?.first { $0.portType == port }?.portName ?? title
    }

    func plan(echoCancel: Bool, inputs: [AVAudioSession.Port], outputs: [AVAudioSession.Port]) -> AudioPlan {
        guard let port else { return AudioRoute.plan(echoCancel: echoCancel, inputs: inputs, outputs: outputs) }
        let wanted: AVAudioSession.Port = inputs.contains(port) ? port : .builtInMic
        var plan = AudioRoute.plan(echoCancel: false, inputs: [], outputs: outputs)
        plan.preferredInput = wanted
        plan.why = wanted == port ? "selected microphone" : "selected microphone unavailable"
        if self == .bluetooth { plan.options.insert(.allowBluetoothHFP) }
        if wanted == .bluetoothHFP { plan.output = "bluetooth_hfp" }
        if wanted == .headsetMic || wanted == .usbAudio { plan.output = "wired" }
        // Voice processing couples input and output. Keep it off when
        // Bluetooth playback must coexist with the built-in microphone.
        plan.voiceProcessing = echoCancel && (wanted != .builtInMic || plan.output == "speaker")
        return plan
    }
}

enum AudioRoute {
    static let bluetoothOutputs: Set<AVAudioSession.Port> = [.bluetoothA2DP, .bluetoothHFP, .bluetoothLE]
    static let wiredOutputs: Set<AVAudioSession.Port> = [.headphones, .usbAudio]

    /// The call's configuration. `inputs` are the session's available inputs
    /// and `outputs` its current route's outputs, read after the category is
    /// set (Bluetooth HFP inputs are only listed once it allows them).
    ///
    /// - Always `.playAndRecord`, mode `.default`, never an override to the
    ///   speaker: `.defaultToSpeaker` only decides speaker over receiver when
    ///   nothing is plugged in, a headset still wins.
    /// - With echo cancellation (barge-in) the category also allows Bluetooth
    ///   HFP: voice processing needs input and output on the same device, and
    ///   with A2DP alone iOS moved the sound to the speaker (TN-491). The
    ///   earbuds' HFP microphone is asked for, and the output follows it.
    /// - Without echo cancellation, A2DP only: wide-band sound on the earbuds,
    ///   the phone's microphone.
    /// - Bluetooth output with no microphone of its own (A2DP only, no HFP
    ///   input): voice processing off, or it would pull the sound off them.
    static func plan(echoCancel: Bool, inputs: [AVAudioSession.Port], outputs: [AVAudioSession.Port]) -> AudioPlan {
        var options: AVAudioSession.CategoryOptions = [.defaultToSpeaker, .allowBluetoothA2DP]
        if echoCancel { options.insert(.allowBluetoothHFP) }
        var plan = AudioPlan(category: .playAndRecord, mode: .default, options: options,
                             preferredInput: .builtInMic, override: .none,
                             voiceProcessing: echoCancel, output: "speaker", why: "no headset")
        let bluetooth = outputs.contains(where: bluetoothOutputs.contains)
        if echoCancel && inputs.contains(.bluetoothHFP) {
            plan.preferredInput = .bluetoothHFP
            plan.output = "bluetooth_hfp"
            plan.why = "bluetooth headset with a microphone: HFP, so echo cancellation works on it"
        } else if inputs.contains(.headsetMic) {
            plan.preferredInput = .headsetMic
            plan.output = "wired"
            plan.why = "wired headset with a microphone"
        } else if outputs.contains(.usbAudio) && inputs.contains(.usbAudio) {
            plan.preferredInput = .usbAudio
            plan.output = "wired"
            plan.why = "USB headset with a microphone"
        } else if bluetooth {
            plan.voiceProcessing = false
            plan.output = "bluetooth_a2dp"
            plan.why = echoCancel
                ? "bluetooth output without a microphone: no voice processing, it would move the sound to the speaker"
                : "bluetooth, no echo cancellation: A2DP and the phone's microphone"
        } else if outputs.contains(where: wiredOutputs.contains) {
            plan.output = "wired"
            plan.why = "wired headphones without a microphone"
        }
        return plan
    }
}

/// The few calls the call makes on the audio session, so the configuration
/// and the route-change handling can be tested with a fake.
@MainActor
protocol AudioSessionControl: AnyObject {
    var availableInputPorts: [AVAudioSession.Port] { get }
    var outputPorts: [AVAudioSession.Port] { get }
    var preferredInputPort: AVAudioSession.Port? { get }
    func setCategory(_ category: AVAudioSession.Category, mode: AVAudioSession.Mode,
                     options: AVAudioSession.CategoryOptions) throws
    func setActive(_ active: Bool) throws
    func setPreferredInput(_ port: AVAudioSession.Port?) throws
    func overrideOutputAudioPort(_ override: AVAudioSession.PortOverride) throws
    /// The session as it is now, for diagnostics (Diag.session()).
    func describe() -> [String: any Sendable]
}

/// The phone's own audio session.
@MainActor
final class SystemAudioSession: AudioSessionControl {
    private var s: AVAudioSession { .sharedInstance() }

    var availableInputPorts: [AVAudioSession.Port] { (s.availableInputs ?? []).map(\.portType) }
    var outputPorts: [AVAudioSession.Port] { s.currentRoute.outputs.map(\.portType) }
    var preferredInputPort: AVAudioSession.Port? { s.preferredInput?.portType }

    func setCategory(_ category: AVAudioSession.Category, mode: AVAudioSession.Mode,
                     options: AVAudioSession.CategoryOptions) throws {
        try s.setCategory(category, mode: mode, options: options)
    }

    func setActive(_ active: Bool) throws { try s.setActive(active) }

    func setPreferredInput(_ port: AVAudioSession.Port?) throws {
        let input = port.flatMap { p in s.availableInputs?.first { $0.portType == p } }
        try s.setPreferredInput(input)
    }

    func overrideOutputAudioPort(_ override: AVAudioSession.PortOverride) throws {
        try s.overrideOutputAudioPort(override)
    }

    func describe() -> [String: any Sendable] { Diag.session() }
}

/// Applies the plan when the call's audio starts, and again when the route
/// changes under it.
@MainActor
final class AudioRouter {
    let session: AudioSessionControl
    let echoCancel: Bool
    private(set) var phoneFallback = false
    private(set) var choice: MicrophoneChoice
    private(set) var plan: AudioPlan?
    /// Earbuds came or went: the engine has to restart on the new route
    /// (CallAudio.restartEngine).
    var onDeviceChange: ((AudioPlan) -> Void)?

    init(session: AudioSessionControl, echoCancel: Bool, choice: MicrophoneChoice = .automatic) {
        self.choice = choice
        self.session = session
        self.echoCancel = echoCancel
    }

    /// The call's audio starting: a fresh plan, voice processing included.
    func start() throws -> AudioPlan {
        plan = nil
        return try configure(activate: true, trigger: "start")
    }

    func select(_ next: MicrophoneChoice) throws {
        let old = (choice, phoneFallback)
        choice = next
        phoneFallback = false
        do {
            try configure(activate: true, trigger: "mic_selection")
        } catch {
            (choice, phoneFallback) = old
            _ = try? configure(activate: true, trigger: "mic_restore")
            throw error
        }
    }

    /// Keep the phone mic for the rest of this call, even if iOS sends
    /// another category-change notification while switching out of HFP.
    func usePhoneMic() throws {
        phoneFallback = true
        do {
            try configure(activate: true, trigger: "silent_headset")
        } catch {
            phoneFallback = false
            throw error
        }
    }

    /// The category, the session on, then the microphone and output for the
    /// ports that shows. Logged as `audio.session`.
    @discardableResult
    func configure(activate: Bool, trigger: String) throws -> AudioPlan {
        let first = decide()
        try session.setCategory(first.category, mode: first.mode, options: first.options)
        if activate { try session.setActive(true) }
        return apply(decide(), trigger: trigger, force: true)
    }

    /// A route change (AVAudioSession.routeChangeNotification). Earbuds in or
    /// out: the microphone and output for the new ports, then the engine
    /// restarted on them; the session stays on, so the call goes on. Any
    /// other change (the category, voice processing reconfiguring the route,
    /// our own override): only what drifted from the plan is put back, and
    /// an unchanged route touches nothing, so our own changes can't loop.
    func routeChanged(_ reason: AVAudioSession.RouteChangeReason) {
        guard let plan else { return }
        let device = reason == .newDeviceAvailable || reason == .oldDeviceUnavailable
        var desired = decide()
        if !device { desired.voiceProcessing = plan.voiceProcessing }
        let next = apply(desired, trigger: Diag.name(reason), force: device)
        if device { onDeviceChange?(next) }
    }

    private func decide() -> AudioPlan {
        (phoneFallback ? MicrophoneChoice.phone : choice).plan(
            echoCancel: echoCancel && !phoneFallback, inputs: session.availableInputPorts,
            outputs: session.outputPorts)
    }

    @discardableResult
    private func apply(_ next: AudioPlan, trigger: String, force: Bool) -> AudioPlan {
        // Only a microphone that is there can be asked for (none listed, as
        // in the Simulator: the system's choice stands, and isn't retried).
        let wanted = next.preferredInput.flatMap { session.availableInputPorts.contains($0) ? $0 : nil }
        let drifted = wanted != nil && wanted != session.preferredInputPort
        let changed = next != plan
        plan = next
        guard force || drifted || changed else { return next }
        do {
            if drifted { try session.setPreferredInput(wanted) }
            try session.overrideOutputAudioPort(next.override)
        } catch {
            Diag.log("audio.route_failed", Diag.error(error, ["trigger": trigger]))
        }
        Diag.log("audio.session", session.describe().merging(next.diag) { a, _ in a }.merging(["trigger": trigger]) { a, _ in a })
        return next
    }
}
