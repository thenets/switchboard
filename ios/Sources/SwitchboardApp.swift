import SwiftUI

@main
struct SwitchboardApp: App {
    var body: some Scene {
        WindowGroup {
            RootView()
        }
    }
}

/// Pairs first, then shows the sessions. A switchboard://pair link (from
/// the Camera app) always asks before it pairs, so another app can't quietly
/// point this iPhone at another server.
struct RootView: View {
    @State private var api: API? = Pairing.load().map { API(conn: Connection(base: $0.0.url, pin: $0.0.pin), token: $0.1) }
    @State private var pairing: Pairing? = Pairing.load()?.0
    @State private var incoming: PairLink?

    var body: some View {
        Group {
            if let api, let pairing {
                SessionsView(api: api, pairing: pairing) {
                    Pairing.forget()
                    self.api = nil
                    self.pairing = nil
                }
            } else {
                PairView(incoming: incoming) { p, token in
                    pairing = p
                    api = API(conn: Connection(base: p.url, pin: p.pin), token: token)
                    incoming = nil
                }
            }
        }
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
