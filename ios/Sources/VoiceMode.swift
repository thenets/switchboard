import SwiftUI
import UIKit

/// The hands-free conversation with the main session, inside the chat:
/// no call screen. The input bar shows it listening (his words fill the
/// field), sending, the main session thinking and the reply being read;
/// what was said and answered lands in the chat like typed messages.
/// The engine is CallController (Call.swift), unchanged.
@MainActor @Observable
final class VoiceMode {
    private(set) var call: CallController?
    private(set) var problem: String?
    private var audio: CallAudio?

    var active: Bool { call != nil && call?.phase != .ended }

    func start(api: API, mainID: String, language: String) async {
        guard call == nil else { return }
        problem = nil
        let env = ProcessInfo.processInfo.environment
        // Relative paths are in the app's own folder (copied there with
        // `devicectl device copy to --domain-type appDataContainer`).
        let files = (env["SB_CALL_FILES"] ?? "").split(separator: ",").map { p in
            p.hasPrefix("/") ? URL(fileURLWithPath: String(p))
                : URL(fileURLWithPath: NSHomeDirectory()).appendingPathComponent(String(p))
        }
        let script = env["SB_CALL_SAY"].map { $0.split(separator: "|").map(String.init) }
        let audio = CallAudio(files: files, microphone: script == nil)
        do {
            if audio.usesMicrophone {
                let voice = Voice()
                guard await voice.authorize() else {
                    problem = voice.problem
                    return
                }
            } else if script == nil, await !Voice.speechAuthorized() {
                problem = "Speech recognition is off for Switchboard (Settings → Privacy → Speech Recognition)."
                return
            }
            try audio.start()
        } catch {
            problem = "Couldn't start the audio: \(error.localizedDescription)"
            return
        }
        let mouth = SpeechMouth(audio: audio)
        mouth.warmUp()
        let ear: Ear = script.map { ScriptEar($0) } ?? MicEar(audio: audio, language: language)
        let call = CallController(ear: ear, mouth: mouth, line: ServerLine(api: api, mainID: mainID))
        audio.onInterruption = { began in call.muted = began }
        self.audio = audio
        self.call = call
        UIApplication.shared.isIdleTimerDisabled = true
        call.start()
        print("switchboard: voice mode started (microphone: \(audio.usesMicrophone), files: \(files.count))")
    }

    func stop() {
        call?.end()
        audio?.stop()
        audio = nil
        call = nil
        UIApplication.shared.isIdleTimerDisabled = false
    }
}

/// The input bar while voice mode is on: a status line (recording dot,
/// what is happening, a live level), the field filling with his words,
/// and mute / stop where the send button was.
struct VoiceBar: View {
    let call: CallController
    let onStop: () -> Void

    var body: some View {
        HStack(alignment: .bottom, spacing: 8) {
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 6) {
                    Circle().fill(dotColor).frame(width: 8, height: 8)
                        .opacity(call.phase == .listening ? 1 : 0.8)
                        .modifier(Pulse(on: call.phase == .listening))
                    Text(status).font(.caption.weight(.semibold)).foregroundStyle(dotColor)
                        .accessibilityIdentifier("voiceStatus")
                    Spacer(minLength: 0)
                    Bars(active: call.phase == .listening || call.phase == .speaking, color: dotColor)
                }
                Text(field.isEmpty ? placeholder : field)
                    .foregroundStyle(field.isEmpty || call.phase != .listening ? .secondary : .primary)
                    .frame(maxWidth: .infinity, minHeight: 22, alignment: .leading)
                    .lineLimit(1...5)
                    .animation(.easeOut(duration: 0.15), value: field)
                    .accessibilityIdentifier("voiceField")
            }
            .padding(.horizontal, 14).padding(.vertical, 10)
            .background(.quaternary, in: RoundedRectangle(cornerRadius: 22))
            .overlay(RoundedRectangle(cornerRadius: 22).strokeBorder(dotColor.opacity(0.5), lineWidth: 1))
            .contentShape(Rectangle())
            // A tap cuts a reply short, or (while it thinks) opens the mic.
            .onTapGesture { call.interrupt() }

            Button { call.muted.toggle() } label: {
                Image(systemName: call.muted ? "mic.slash.fill" : "mic.fill")
                    .font(.system(size: 17, weight: .semibold))
                    .frame(width: 40, height: 40)
                    .foregroundStyle(call.muted ? Color.white : Color.primary)
                    .background(call.muted ? Color.gray : Color.secondary.opacity(0.18), in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(call.muted ? "Unmute" : "Mute")
            Button(action: onStop) {
                Image(systemName: "stop.fill")
                    .font(.system(size: 15, weight: .bold))
                    .frame(width: 40, height: 40)
                    .foregroundStyle(Color(uiColor: .systemBackground))
                    .background(Color(uiColor: .label), in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("End voice conversation")
        }
        .sensoryFeedback(.impact(weight: .light), trigger: call.lastSaid)
    }

    /// What the field shows: his words as he speaks, then what was sent.
    private var field: String {
        switch call.phase {
        case .listening, .asking: call.partial
        case .sending, .waiting: call.lastSaid
        default: ""
        }
    }

    private var placeholder: String {
        switch call.phase {
        case .connecting: "Connecting…"
        case .listening: "Go ahead, I'm listening"
        case .speaking: "Tap to cut it short"
        case .muted: "Muted"
        case .waiting: "Tap to add something"
        default: ""
        }
    }

    private var status: String {
        switch call.phase {
        case .connecting: "Starting"
        case .listening: "Listening"
        case .sending: "Sending"
        case .waiting: "Thinking…"
        case .speaking: "Reading the answer"
        case .asking: "Approve or deny?"
        case .muted: "Muted"
        case .ended: "Ended"
        }
    }

    private var dotColor: Color {
        switch call.phase {
        case .listening, .asking: .red
        case .speaking: .blue
        case .waiting, .sending: .purple
        default: .gray
        }
    }
}

private struct Pulse: ViewModifier {
    let on: Bool
    @State private var big = false
    func body(content: Content) -> some View {
        content
            .scaleEffect(on && big ? 1.35 : 1)
            .animation(on ? .easeInOut(duration: 0.7).repeatForever(autoreverses: true) : .default, value: big)
            .onAppear { big = true }
    }
}

/// A small moving level, like a voice memo's: alive while listening or speaking.
private struct Bars: View {
    let active: Bool
    let color: Color
    var body: some View {
        TimelineView(.animation(minimumInterval: 0.12, paused: !active)) { ctx in
            let t = ctx.date.timeIntervalSinceReferenceDate
            HStack(spacing: 2) {
                ForEach(0..<5, id: \.self) { i in
                    let h = active ? 4 + 10 * abs(sin(t * 3.1 + Double(i) * 1.3)) : 4
                    Capsule().fill(color.opacity(0.8)).frame(width: 3, height: h)
                }
            }
            .frame(height: 14)
            .animation(.easeOut(duration: 0.12), value: active)
        }
        .accessibilityHidden(true)
    }
}
