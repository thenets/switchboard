import SwiftUI

/// The call screen: hands-free conversation with the main session. Tap
/// anywhere to cut a reply short (or, while it works, to add something).
struct CallView: View {
    let api: API
    let mainID: String
    let language: String
    let onEnd: () -> Void

    @State private var call: CallController?
    @State private var audio: CallAudio?
    @State private var setupProblem: String?

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()
            VStack(spacing: 28) {
                Text("Main session").font(.headline).foregroundStyle(.white.opacity(0.7))
                    .padding(.top, 24)
                Spacer()
                orb
                Text(label).font(.title2.weight(.semibold)).foregroundStyle(.white)
                Text(caption)
                    .font(.title3)
                    .foregroundStyle(.white.opacity(0.85))
                    .multilineTextAlignment(.center)
                    .lineLimit(6)
                    .padding(.horizontal, 28)
                    .frame(minHeight: 120, alignment: .top)
                if let problem = setupProblem ?? call?.problem {
                    Text(problem).font(.footnote).foregroundStyle(.orange).padding(.horizontal)
                }
                Spacer()
                controls
            }
            .padding(.bottom, 32)
        }
        .contentShape(Rectangle())
        .onTapGesture { call?.interrupt() }
        .sensoryFeedback(.impact(weight: .light), trigger: call?.lastSaid)
        .task { await begin() }
        .onDisappear { finish() }
        .onChange(of: call?.phase) { _, phase in
            if phase == .ended { finish(); onEnd() }
        }
    }

    private var orb: some View {
        let phase = call?.phase ?? .connecting
        let color: Color = switch phase {
        case .listening, .asking: .green
        case .speaking: .blue
        case .waiting, .sending: .purple
        case .muted: .gray
        default: .gray.opacity(0.5)
        }
        return Circle()
            .fill(color.gradient)
            .frame(width: 160, height: 160)
            .scaleEffect(phase == .listening && !(call?.partial ?? "").isEmpty ? 1.08 : 1)
            .shadow(color: color.opacity(0.6), radius: 30)
            .overlay {
                if phase == .waiting || phase == .sending { ProgressView().tint(.white).scaleEffect(1.6) }
            }
            .animation(.easeInOut(duration: 0.3), value: phase)
            .animation(.easeInOut(duration: 0.2), value: call?.partial)
    }

    private var label: String {
        switch call?.phase ?? .connecting {
        case .connecting: "Connecting…"
        case .listening: "Listening"
        case .sending: "Sent"
        case .waiting: "Working on it…"
        case .speaking: "Speaking"
        case .asking: "Approve or deny?"
        case .muted: "Muted"
        case .ended: "Call ended"
        }
    }

    private var caption: String {
        guard let call else { return "" }
        switch call.phase {
        case .listening, .asking: return call.partial.isEmpty ? "Go ahead." : call.partial
        case .sending, .waiting: return call.lastSaid
        case .speaking: return call.lastReply
        default: return ""
        }
    }

    private var controls: some View {
        HStack(spacing: 60) {
            Button {
                call?.muted.toggle()
            } label: {
                Image(systemName: call?.muted == true ? "mic.slash.fill" : "mic.fill")
                    .font(.title)
                    .frame(width: 72, height: 72)
                    .background(.white.opacity(call?.muted == true ? 0.9 : 0.2), in: Circle())
                    .foregroundStyle(call?.muted == true ? .black : .white)
            }
            .accessibilityLabel(call?.muted == true ? "Unmute" : "Mute")
            Button {
                call?.end()
            } label: {
                Image(systemName: "phone.down.fill")
                    .font(.title)
                    .frame(width: 72, height: 72)
                    .background(.red, in: Circle())
                    .foregroundStyle(.white)
            }
            .accessibilityLabel("End call")
        }
    }

    private func begin() async {
        guard call == nil else { return }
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
                    setupProblem = voice.problem
                    return
                }
            } else if script == nil, await !Voice.speechAuthorized() {
                setupProblem = "Speech recognition is off for Switchboard (Settings → Privacy → Speech Recognition)."
                return
            }
            try audio.start()
        } catch {
            setupProblem = "Couldn't start the audio: \(error.localizedDescription)"
            return
        }
        let mouth = SpeechMouth(audio: audio)
        mouth.warmUp()
        let ear: Ear = script.map { ScriptEar($0) } ?? MicEar(audio: audio, language: language)
        let call = CallController(ear: ear, mouth: mouth,
                                  line: ServerLine(api: api, mainID: mainID))
        audio.onInterruption = { began in call.muted = began }
        self.audio = audio
        self.call = call
        UIApplication.shared.isIdleTimerDisabled = true
        call.start()
        print("switchboard: call started (microphone: \(audio.usesMicrophone), files: \(files.count))")
    }

    private func finish() {
        call?.end()
        audio?.stop()
        audio = nil
        UIApplication.shared.isIdleTimerDisabled = false
    }
}
