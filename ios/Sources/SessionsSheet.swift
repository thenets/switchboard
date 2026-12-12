import SwiftUI

// OWNER: agent "sessions" (docs/duet-ui.md). The Sessions sheet, a
// session's page and its More sheet.

struct SessionsSheet: View {
    let api: API
    let open: (AgentSession) -> Void
    var body: some View { Text("Sessions") }
}

struct SessionPage: View {
    let api: API
    let sessionID: String
    var body: some View { SessionView(api: api, sessionID: sessionID) }
}
