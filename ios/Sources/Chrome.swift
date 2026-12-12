import SwiftUI

// OWNER: agent "chat" (docs/duet-ui.md). Top bar and bottom tab bar.

struct TopBar: View {
    let tab: DuetTab
    let channel: Channel?
    let pairing: Pairing
    let onMenu: () -> Void
    let onLogo: () -> Void
    let onUnpair: () -> Void

    var body: some View {
        HStack {
            Button(action: onMenu) { Image(systemName: "line.3.horizontal") }
            Spacer()
            Button(action: onLogo) { Circle().fill(Theme.accent).frame(width: 28, height: 28) }
            Spacer()
            Menu {
                Text(pairing.url)
                Button("Unpair", role: .destructive, action: onUnpair)
            } label: { Text("L") }
        }
        .padding(.horizontal)
        .frame(height: 52)
    }
}

struct TabBar: View {
    @Binding var tab: DuetTab
    let onSessions: () -> Void

    var body: some View {
        HStack {
            Button { tab = .chat } label: { Image(systemName: "bubble.left.fill") }
            Button { tab = .tasks } label: { Image(systemName: "checklist") }
            Button { tab = .make } label: { Image(systemName: "square.and.pencil") }
            Spacer()
            Button(action: onSessions) { Image(systemName: "laptopcomputer") }
        }
        .padding()
    }
}
