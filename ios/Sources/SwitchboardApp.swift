import SwiftUI

@main
struct SwitchboardApp: App {
    var body: some Scene {
        WindowGroup {
            SessionsView()
        }
    }
}

/// The server address, kept between launches. SB_SERVER in the launch
/// environment overrides it (for the simulator).
enum Server {
    static let key = "server"
    static var initial: String {
        ProcessInfo.processInfo.environment["SB_SERVER"]
            ?? UserDefaults.standard.string(forKey: key)
            ?? defaultServer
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
