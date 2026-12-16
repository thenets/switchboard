import Network
import SwiftUI

@MainActor @Observable
final class ServerConnectivity {
    private(set) var opened = false
    private(set) var failure: Connection.Report?
    private(set) var checking = false

    func check(_ connection: Connection) async {
        guard !checking else { return }
        checking = true
        defer { checking = false }
        let report = await connection.connectionReport()
        guard !Task.isCancelled else { return }
        switch report.result {
        case .found:
            opened = true
            failure = nil
        case .otherKey:
            ServerTrust.shared.report()
        case .unauthorized, .unreachable:
            failure = report
        }
    }
}

struct ServerGate<Content: View>: View {
    let connection: Connection
    let bypass: Bool
    let unpair: () -> Void
    @ViewBuilder let content: () -> Content
    @Environment(\.scenePhase) private var phase
    @State private var status = ServerConnectivity()
    @State private var attempt = 0

    var body: some View {
        Group {
            if bypass {
                content()
            } else {
                Group {
                    if status.opened {
                        // Keep navigation, sheets and drafts alive across an outage.
                        content()
                            .disabled(status.failure != nil)
                            .accessibilityHidden(status.failure != nil)
                            .background {
                                if status.failure != nil { ConnectionCover(screen: screen) }
                            }
                    } else {
                        screen
                    }
                }
                .task(id: attempt) {
                    await status.check(connection)
                }
                .task(id: phase) {
                    guard phase == .active else { return }
                    let monitor = NWPathMonitor()
                    let (paths, events) = AsyncStream<Void>.makeStream(bufferingPolicy: .bufferingNewest(1))
                    // The initial path also rechecks on every foreground transition.
                    monitor.pathUpdateHandler = { _ in events.yield(()) }
                    monitor.start(queue: DispatchQueue(label: "Switchboard.network"))
                    defer { monitor.cancel() }
                    for await _ in paths { retry() }
                }
                .onReceive(NotificationCenter.default.publisher(for: Connection.needsCheck).receive(on: DispatchQueue.main)) { note in
                    if note.object as? Connection === connection, status.failure == nil { retry() }
                }
                .task(id: phase) {
                    guard phase == .active else { return }
                    while !Task.isCancelled {
                        do { try await Task.sleep(for: .seconds(15)) } catch { return }
                        if status.failure?.result != .unauthorized { retry() }
                    }
                }
            }
        }
    }

    private func retry() {
        if !status.checking && phase == .active { attempt += 1 }
    }

    private var screen: ServerUnavailableView {
        ServerUnavailableView(bases: connection.bases, status: status, retry: retry, unpair: unpair)
    }
}

// A SwiftUI overlay sits behind presented sheets and full-screen covers.
// Use the shell's own scene so even a presented editor is covered intact.
private struct ConnectionCover: UIViewRepresentable {
    let screen: ServerUnavailableView

    final class Anchor: UIView {
        var cover: UIWindow?
        var screen: ServerUnavailableView?
        override func didMoveToWindow() {
            super.didMoveToWindow()
            cover?.isHidden = true
            cover = nil
            guard let scene = window?.windowScene, let screen else { return }
            window?.endEditing(true)
            let overlay = UIWindow(windowScene: scene)
            overlay.windowLevel = .normal + 1
            overlay.rootViewController = UIHostingController(rootView: screen)
            overlay.isHidden = false
            cover = overlay
        }
    }

    func makeUIView(context: Context) -> Anchor {
        let anchor = Anchor()
        anchor.screen = screen
        return anchor
    }

    func updateUIView(_ uiView: Anchor, context: Context) {}
}
