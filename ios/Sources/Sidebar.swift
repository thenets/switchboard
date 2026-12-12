import SwiftUI

// OWNER: agent "sidebar" (docs/duet-ui.md). The channel sidebar, the
// channel long-press menu, Instructions and Customize sheets, and the
// access sheet behind the logo.

struct SidebarView: View {
    let api: API
    @Binding var selected: Channel?
    let close: () -> Void

    var body: some View {
        VStack(alignment: .leading) {
            Button("Everything") { selected = nil; close() }
            Spacer()
        }
        .frame(width: 300)
        .frame(maxHeight: .infinity)
        .background(Theme.background)
    }
}

struct AccessSheet: View {
    var body: some View { Text("What Switchboard has access to") }
}
