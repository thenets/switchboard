import AVFoundation
import XCTest
@testable import Switchboard

// Where a call's audio goes (TN-491, docs/voice-call.md "Audio: where the
// sound goes"): the configuration chosen for the ports there are, and the
// route-change handling, against a fake audio session.

/// A small model of the phone's audio session: which ports it lists and
/// where it sends the sound, for the category options, preferred input and
/// override it was given.
@MainActor
final class FakeAudioSession: AudioSessionControl {
    enum Earbuds { case hfp, a2dpOnly }
    var earbuds: Earbuds?
    var wired = false
    private(set) var options: AVAudioSession.CategoryOptions = []
    private(set) var override: AVAudioSession.PortOverride = .none
    var preferredInputPort: AVAudioSession.Port?
    private(set) var calls: [String] = []

    var availableInputPorts: [AVAudioSession.Port] {
        var ports: [AVAudioSession.Port] = [.builtInMic]
        if wired { ports.append(.headsetMic) }
        if earbuds == .hfp && options.contains(.allowBluetoothHFP) { ports.append(.bluetoothHFP) }
        return ports
    }

    var outputPorts: [AVAudioSession.Port] {
        if override == .speaker { return [.builtInSpeaker] }
        if wired { return [.headphones] }
        if let earbuds {
            if preferredInputPort == .bluetoothHFP && earbuds == .hfp { return [.bluetoothHFP] }
            if options.contains(.allowBluetoothA2DP) { return [.bluetoothA2DP] }
            if options.contains(.allowBluetoothHFP) && earbuds == .hfp { return [.bluetoothHFP] }
        }
        return options.contains(.defaultToSpeaker) ? [.builtInSpeaker] : [.builtInReceiver]
    }

    func setCategory(_ category: AVAudioSession.Category, mode: AVAudioSession.Mode,
                     options: AVAudioSession.CategoryOptions) throws {
        self.options = options
        calls.append("category")
    }

    func setActive(_ active: Bool) throws { calls.append("active") }

    func setPreferredInput(_ port: AVAudioSession.Port?) throws {
        preferredInputPort = port.flatMap { availableInputPorts.contains($0) ? $0 : nil }
        calls.append("input:\(port?.rawValue ?? "-")")
    }

    func overrideOutputAudioPort(_ override: AVAudioSession.PortOverride) throws {
        self.override = override
        calls.append(override == .speaker ? "override:speaker" : "override:none")
    }

    func describe() -> [String: any Sendable] { ["fake": true] }

    func forget() { calls = [] }
}

final class AudioRouteTests: XCTestCase {
    @MainActor
    func testSilentHeadsetRetriesOnPhoneAndKeepsBluetoothOutput() async throws {
        let session = FakeAudioSession()
        session.earbuds = .hfp
        let router = AudioRouter(session: session, echoCancel: true)
        _ = try router.start()
        XCTAssertEqual(session.preferredInputPort, .bluetoothHFP)
        try router.usePhoneMic()
        router.routeChanged(.categoryChange)
        try router.configure(activate: true, trigger: "recover")
        XCTAssertEqual(session.preferredInputPort, .builtInMic)
        XCTAssertEqual(session.outputPorts, [.bluetoothA2DP])
        XCTAssertEqual(router.plan?.voiceProcessing, false)
    }

    @MainActor
    func testChoosePhoneThenBluetoothWithoutBargeInAndRecoverFromDisconnect() async throws {
        let session = FakeAudioSession()
        session.earbuds = .hfp
        let router = AudioRouter(session: session, echoCancel: false, choice: .phone)
        _ = try router.start()
        XCTAssertEqual(session.preferredInputPort, .builtInMic)
        XCTAssertEqual(session.outputPorts, [.bluetoothA2DP])
        try router.select(.bluetooth)
        XCTAssertEqual(session.preferredInputPort, .bluetoothHFP)
        XCTAssertEqual(router.plan?.voiceProcessing, false)
        session.earbuds = nil
        router.routeChanged(.oldDeviceUnavailable)
        XCTAssertEqual(session.preferredInputPort, .builtInMic)
        session.earbuds = .hfp
        router.routeChanged(.newDeviceAvailable)
        XCTAssertEqual(session.preferredInputPort, .bluetoothHFP)
        try router.select(.automatic)
        XCTAssertEqual(session.preferredInputPort, .builtInMic)
    }

    @MainActor
    func testExplicitChoiceOverridesSilentHeadsetFallback() async throws {
        let session = FakeAudioSession()
        session.earbuds = .hfp
        let router = AudioRouter(session: session, echoCancel: true)
        _ = try router.start()
        try router.usePhoneMic()
        try router.select(.bluetooth)
        XCTAssertFalse(router.phoneFallback)
        XCTAssertEqual(session.preferredInputPort, .bluetoothHFP)
        XCTAssertEqual(router.plan?.voiceProcessing, true)
        try router.select(.phone)
        XCTAssertEqual(session.preferredInputPort, .builtInMic)
        XCTAssertEqual(router.plan?.voiceProcessing, false)
    }

    func testSpecificExternalInputWins() {
        let ports: [AVAudioSession.Port] = [.builtInMic, .bluetoothHFP, .headsetMic, .usbAudio]
        for choice in [MicrophoneChoice.wired, .usb, .bluetooth, .phone] {
            let plan = choice.plan(echoCancel: true, inputs: ports, outputs: [.bluetoothA2DP])
            XCTAssertEqual(plan.preferredInput, choice.port)
        }
    }

    // MARK: the decision

    /// The bug: Bluetooth earbuds connected (they offer HFP and A2DP), barge-in
    /// on. The call must keep the sound on the earbuds, not the speaker.
    func testBluetoothEarbudsWithEchoCancellationStayOnTheEarbuds() {
        let plan = AudioRoute.plan(echoCancel: true, inputs: [.builtInMic, .bluetoothHFP], outputs: [.bluetoothA2DP])
        XCTAssertTrue(plan.options.contains(.allowBluetoothHFP),
                      "voice processing needs a two-way Bluetooth route; without HFP iOS falls back to the speaker")
        XCTAssertEqual(plan.preferredInput, .bluetoothHFP, "the earbuds' microphone, so the output follows to them")
        XCTAssertNotEqual(plan.override, .speaker)
        XCTAssertTrue(plan.voiceProcessing, "barge-in keeps its echo cancellation")
        XCTAssertEqual(plan.output, "bluetooth_hfp")
    }

    func testNoHeadsetUsesTheLoudspeakerAndTheBuiltInMicrophone() {
        let plan = AudioRoute.plan(echoCancel: true, inputs: [.builtInMic], outputs: [.builtInSpeaker])
        XCTAssertEqual(plan.category, .playAndRecord)
        XCTAssertEqual(plan.mode, .default)
        XCTAssertTrue(plan.options.contains(.defaultToSpeaker), "the loudspeaker, not the receiver")
        XCTAssertEqual(plan.preferredInput, .builtInMic)
        XCTAssertEqual(plan.override, .none)
        XCTAssertTrue(plan.voiceProcessing)
        XCTAssertEqual(plan.output, "speaker")
    }

    func testWiredHeadsetUsesItsMicrophone() {
        let plan = AudioRoute.plan(echoCancel: true, inputs: [.builtInMic, .headsetMic], outputs: [.headphones])
        XCTAssertEqual(plan.preferredInput, .headsetMic)
        XCTAssertEqual(plan.override, .none)
        XCTAssertTrue(plan.voiceProcessing)
        XCTAssertEqual(plan.output, "wired")
    }

    func testUSBHeadsetUsesItsMicrophoneWhenAvailable() {
        let headset = AudioRoute.plan(echoCancel: true, inputs: [.builtInMic, .usbAudio], outputs: [.usbAudio])
        XCTAssertEqual(headset.preferredInput, .usbAudio)
        XCTAssertEqual(headset.output, "wired")
        XCTAssertTrue(headset.voiceProcessing)

        let headphones = AudioRoute.plan(echoCancel: true, inputs: [.builtInMic], outputs: [.usbAudio])
        XCTAssertEqual(headphones.preferredInput, .builtInMic)
        XCTAssertEqual(headphones.output, "wired")
    }

    /// Bluetooth output with no microphone of its own (A2DP only): voice
    /// processing would pull the sound off it, so it stays off.
    func testA2DPOnlyHeadphonesKeepTheSoundWithoutVoiceProcessing() {
        let plan = AudioRoute.plan(echoCancel: true, inputs: [.builtInMic], outputs: [.bluetoothA2DP])
        XCTAssertFalse(plan.voiceProcessing)
        XCTAssertEqual(plan.preferredInput, .builtInMic)
        XCTAssertEqual(plan.override, .none)
        XCTAssertEqual(plan.output, "bluetooth_a2dp")
    }

    /// Barge-in off: no voice processing, so no reason for narrow-band HFP;
    /// the earbuds play in A2DP and the phone's microphone listens.
    func testWithoutBargeInBluetoothStaysA2DP() {
        let plan = AudioRoute.plan(echoCancel: false, inputs: [.builtInMic], outputs: [.bluetoothA2DP])
        XCTAssertFalse(plan.options.contains(.allowBluetoothHFP))
        XCTAssertTrue(plan.options.contains(.allowBluetoothA2DP))
        XCTAssertFalse(plan.voiceProcessing)
        XCTAssertEqual(plan.preferredInput, .builtInMic)
        XCTAssertEqual(plan.output, "bluetooth_a2dp")
    }

    // MARK: the router, on a fake session

    @MainActor
    func testCallStartingWithEarbudsLandsOnThem() throws {
        let s = FakeAudioSession()
        s.earbuds = .hfp
        let router = AudioRouter(session: s, echoCancel: true)
        let plan = try router.configure(activate: true, trigger: "start")
        XCTAssertEqual(s.outputPorts, [.bluetoothHFP], "the sound on the earbuds, not \(s.outputPorts)")
        XCTAssertEqual(s.preferredInputPort, .bluetoothHFP)
        XCTAssertTrue(plan.voiceProcessing)
        XCTAssertEqual(s.calls.prefix(2), ["category", "active"])
        XCTAssertFalse(s.calls.contains("override:speaker"))
    }

    @MainActor
    func testEarbudsConnectedMidCallMoveTheSound() throws {
        let s = FakeAudioSession()
        let router = AudioRouter(session: s, echoCancel: true)
        var restarts = 0
        router.onDeviceChange = { _ in restarts += 1 }
        try router.configure(activate: true, trigger: "start")
        XCTAssertEqual(s.outputPorts, [.builtInSpeaker])

        s.earbuds = .hfp
        s.forget()
        router.routeChanged(.newDeviceAvailable)
        XCTAssertEqual(s.outputPorts, [.bluetoothHFP])
        XCTAssertEqual(router.plan?.output, "bluetooth_hfp")
        XCTAssertEqual(restarts, 1, "the engine restarts on the new route")
        XCTAssertFalse(s.calls.contains("active"), "the call isn't restarted")
    }

    @MainActor
    func testEarbudsDisconnectedMidCallFallBackToThePhone() throws {
        let s = FakeAudioSession()
        s.earbuds = .hfp
        let router = AudioRouter(session: s, echoCancel: true)
        var restarts = 0
        router.onDeviceChange = { _ in restarts += 1 }
        try router.configure(activate: true, trigger: "start")

        s.earbuds = nil
        s.preferredInputPort = nil // iOS drops a preferred input that's gone
        router.routeChanged(.oldDeviceUnavailable)
        XCTAssertEqual(s.outputPorts, [.builtInSpeaker])
        XCTAssertEqual(s.preferredInputPort, .builtInMic)
        XCTAssertEqual(router.plan?.output, "speaker")
        XCTAssertEqual(restarts, 1)
    }

    /// Turning on voice processing changes the route's configuration: if that
    /// left the earbuds, the microphone is asked for again; the engine isn't
    /// restarted for it, and an unchanged route touches nothing (no loop).
    @MainActor
    func testConfigurationChangeReappliesOnlyWhatDrifted() throws {
        let s = FakeAudioSession()
        s.earbuds = .hfp
        let router = AudioRouter(session: s, echoCancel: true)
        var restarts = 0
        router.onDeviceChange = { _ in restarts += 1 }
        try router.configure(activate: true, trigger: "start")

        s.forget()
        router.routeChanged(.categoryChange)
        router.routeChanged(.routeConfigurationChange)
        XCTAssertEqual(s.calls, [], "nothing drifted, nothing applied")

        s.preferredInputPort = nil
        router.routeChanged(.routeConfigurationChange)
        XCTAssertEqual(s.preferredInputPort, .bluetoothHFP)
        XCTAssertEqual(s.outputPorts, [.bluetoothHFP])
        XCTAssertEqual(restarts, 0)
    }

    @MainActor
    func testVoiceProcessingFollowsOutputOnlyBluetoothAcrossDeviceChanges() throws {
        let s = FakeAudioSession()
        let router = AudioRouter(session: s, echoCancel: true)
        var restarts: [Bool] = []
        router.onDeviceChange = { restarts.append($0.voiceProcessing) }
        XCTAssertTrue(try router.start().voiceProcessing)
        s.earbuds = .a2dpOnly
        router.routeChanged(.newDeviceAvailable)
        XCTAssertEqual(router.plan?.output, "bluetooth_a2dp")
        XCTAssertEqual(router.plan?.voiceProcessing, false)
        router.routeChanged(.routeConfigurationChange)
        XCTAssertEqual(restarts, [false])
        s.earbuds = nil
        router.routeChanged(.oldDeviceUnavailable)
        XCTAssertEqual(router.plan?.output, "speaker")
        XCTAssertEqual(restarts, [false, true])
        XCTAssertFalse(s.calls.contains("override:speaker"))
    }

    @MainActor
    func testAudioRecoveryRechecksVoiceProcessingAfterRouteChanged() throws {
        let s = FakeAudioSession()
        let router = AudioRouter(session: s, echoCancel: true)
        s.earbuds = .a2dpOnly
        XCTAssertFalse(try router.start().voiceProcessing)
        s.earbuds = .hfp
        let recovered = try router.configure(activate: true, trigger: "recover")
        XCTAssertEqual(recovered.preferredInput, .bluetoothHFP)
        XCTAssertTrue(recovered.voiceProcessing)
    }
}
