import SwiftUI

struct ServerAddress {
    let endpoint: String
    let network: String

    init(_ base: String) {
        let url = URL(string: base)
        endpoint = String(base.dropFirst("https://".count))
        let host = url?.host?.lowercased().trimmingCharacters(in: CharacterSet(charactersIn: "[]")) ?? ""
        let ip = host.split(separator: ".").compactMap { Int($0) }
        if host.hasSuffix(".ts.net") || host.hasPrefix("fd7a:115c:a1e0:")
            || (ip.count == 4 && ip[0] == 100 && (64...127).contains(ip[1])) {
            network = "Tailscale"
        } else if ip.count == 4 && (ip[0] == 10 || (ip[0] == 192 && ip[1] == 168)
            || (ip[0] == 172 && (16...31).contains(ip[1]))) || host.hasSuffix(".local") {
            network = "Local network"
        } else {
            network = "Server"
        }
    }
}

struct ServerUnavailableView: View {
    let bases: [String]
    let status: ServerConnectivity
    let retry: () -> Void
    let unpair: () -> Void
    @State private var confirm = false

    var body: some View {
        ZStack {
            Theme.brandVoid.ignoresSafeArea()
            if let report = status.failure {
                ScrollView {
                    VStack(spacing: 22) {
                        VoicePromptMark(animated: false).frame(width: 60, height: 60)
                        if report.result == .unauthorized {
                            Text("Pairing no longer valid").font(.title.bold())
                            Text("Switchboard answered but didn’t accept this iPhone’s pairing. Pair again to restore access.")
                        } else {
                            Text("Can’t reach Switchboard").font(.title.bold())
                            addresses(report)
                            tips
                            Text("Trying again every 15 seconds.").font(.footnote).foregroundStyle(.secondary)
                        }
                        Button(action: retry) {
                            HStack {
                                if status.checking { ProgressView().tint(Theme.brandVoid) }
                                Text(status.checking ? "Connecting…" : "Retry").bold()
                            }
                            .frame(maxWidth: .infinity, minHeight: 52)
                            .foregroundStyle(Theme.brandVoid)
                            .background(Theme.brandLime, in: Capsule())
                        }
                        .disabled(status.checking)
                        Button("Pair again") { confirm = true }
                            .foregroundStyle(Theme.brandPaper)
                            .confirmationDialog("Forget this pairing on this iPhone?", isPresented: $confirm,
                                                titleVisibility: .visible) {
                                Button("Forget and pair again", role: .destructive, action: unpair)
                            }
                    }
                    .multilineTextAlignment(.center)
                    .padding(24)
                }
                .defaultScrollAnchor(.center, for: .alignment)
            } else {
                VStack(spacing: 16) {
                    VoicePromptMark(state: .working).frame(width: 76, height: 76)
                    ProgressView("Connecting to Switchboard…")
                }
            }
        }
        .preferredColorScheme(.dark)
        .foregroundStyle(Theme.brandPaper)
    }

    private func addresses(_ report: Connection.Report) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            ForEach(bases, id: \.self) { base in
                let address = ServerAddress(base)
                if base != bases.first { Divider() }
                VStack(alignment: .leading, spacing: 5) {
                    Text(address.network).font(.subheadline.bold())
                    ViewThatFits(in: .horizontal) {
                        HStack { endpoint(address); Spacer(); reason(report.attempts[base]) }
                        VStack(alignment: .leading) { endpoint(address); reason(report.attempts[base]) }
                    }
                }
            }
        }
        .multilineTextAlignment(.leading)
        .padding().background(Theme.card, in: RoundedRectangle(cornerRadius: 18))
    }

    private func endpoint(_ address: ServerAddress) -> some View {
        Text(verbatim: address.endpoint).font(.footnote.monospaced()).foregroundStyle(Theme.brandMist)
    }

    private func reason(_ probe: Connection.Probe?) -> some View {
        Text(probe == .timedOut ? "Timed out" : "Unreachable").font(.footnote).foregroundStyle(Theme.accentBright)
    }

    private var tips: some View {
        let networks = bases.map { ServerAddress($0).network }
        return VStack(alignment: .leading, spacing: 14) {
            Label("Check that Switchboard is running on the server.", systemImage: "desktopcomputer")
            if networks.contains("Tailscale") {
                Label("Check that Tailscale is connected on both devices.", systemImage: "network")
            }
            if networks.contains("Local network") {
                Label("For local access, join the server’s network and allow Local Network access in Settings.", systemImage: "wifi")
            }
        }
        .font(.subheadline).multilineTextAlignment(.leading)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
