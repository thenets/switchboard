import SwiftUI

@main
struct SwitchboardApp: App {
    init() { Diag.log("app.launch") } // mono counts from here

    var body: some Scene {
        WindowGroup {
            #if DEBUG
            if let profile = ProcessInfo.processInfo.environment["SB_PERF_PROFILE"] {
                SessionPerfHome(profile: profile)
            } else {
                RootView()
            }
            #else
            RootView()
            #endif
        }
    }
}

/// Pairs first, then shows the sessions. A switchboard://pair link (from
/// the Camera app) always asks before it pairs, so another app can't quietly
/// point this iPhone at another server.
struct RootView: View {
    @Environment(\.scenePhase) private var phase
    @State private var ssh = SSHRenewal()
    @State private var api: API? = RootView.offline.map { API(conn: Connection(base: $0.url, pin: $0.pin), token: "offline") }
        ?? Pairing.load().map { API(conn: Connection(pairing: $0.0, token: $0.1), token: $0.1) }
    @State private var pairing: Pairing? = RootView.offline ?? Pairing.load()?.0

    /// SB_OFFLINE=1 (DEBUG): a dead address in place of the paired server, so
    /// screenshots and UI tests on sample data reach no server at all. The
    /// saved pairing is left alone.
    private static var offline: Pairing? {
        #if DEBUG
        if ProcessInfo.processInfo.environment["SB_OFFLINE"] == "1" {
            return Pairing(url: "https://127.0.0.1:9", pin: "offline", device: "offline")
        }
        #endif
        return nil
    }
    private static var demo: Bool {
        offline != nil && ProcessInfo.processInfo.environment["SB_CHECK_CONNECTION"] != "1"
    }

    private func unpair() {
        Pairing.forget()
        api = nil
        pairing = nil
    }

    @State private var incoming: PairLink?
    /// The paired server's key changed (switchboard cert rotate, or not our server).
    private var trust: ServerTrust { ServerTrust.shared }

    var body: some View {
        Group {
            if api != nil, let pairing, trust.keyChanged {
                KeyChangedView(pairing: pairing, onPairAgain: {
                    unpair()
                    trust.reset()
                }, onRetry: { trust.reset() })
            } else if let api, let pairing {
                ServerGate(connection: api.conn, bypass: Self.demo, unpair: unpair) {
                    AppShell(api: api, pairing: pairing, onUnpair: unpair)
                    .environment(ssh)
                    .overlay(alignment: .bottom) {
                        if let error = ssh.errorMessage {
                            HStack(spacing: Theme.space12) {
                                Label(error, systemImage: "exclamationmark.circle")
                                    .font(.callout)
                                Button("Dismiss SSH error", systemImage: "xmark") { ssh.dismissError() }
                                    .labelStyle(.iconOnly)
                                    .padding(Theme.space4)
                            }
                            .padding()
                            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 16))
                            .padding()
                            .accessibilityIdentifier("sshRenewalError")
                        }
                    }
                    .onChange(of: phase, initial: true) { _, value in
                        ssh.scene(value, api: api, pairing: pairing)
                    }
                }
                .id(pairing.device)
            } else {
                PairView(incoming: incoming) { p, token in
                    pairing = p
                    api = API(conn: Connection(pairing: p, token: token), token: token)
                    incoming = nil
                }
            }
        }
        .onChange(of: pairing?.device) { _, device in
            if device == nil {
                ssh.stop()
                ssh = SSHRenewal()
            }
        }
        .onChange(of: trust.keyChanged) { _, changed in
            if changed { ssh.stop() }
        }
        // Diagnostics go to the paired server (Diag.swift).
        .task(id: api?.conn.base) { Diag.configure(api: api) }
        .onOpenURL { url in
            if let link = PairLink(url.absoluteString) {
                if api != nil {
                    // Already paired: re-pairing starts from the gear menu.
                    return
                }
                incoming = link
            }
        }
    }
}

/// Runs `body` now and then every `seconds` until the view goes away.
func poll(every seconds: Double, _ body: @MainActor () async -> Void) async {
    while !Task.isCancelled {
        await body()
        try? await Task.sleep(for: .seconds(seconds))
    }
}

struct StatusBadge: View {
    let status: String

    var body: some View {
        Text(label)
            .font(.caption.weight(.semibold))
            .padding(.horizontal, 8).padding(.vertical, 3)
            .background(color.opacity(0.18), in: Capsule())
            .foregroundStyle(color)
    }

    private var label: String { status == "waiting" ? "needs you" : status }

    private var color: Color {
        switch status {
        case "idle", "done": .green
        case "busy", "running", "queued", "starting": .blue
        case "waiting": .orange
        case "failed", "lost", "exited": .red
        default: .secondary
        }
    }
}
