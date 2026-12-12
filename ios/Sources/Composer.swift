import SwiftUI

// OWNER: agent "composer" (docs/duet-ui.md). The input bar and all its
// states (typing, dictation, voice conversation, conversation ended), and
// the "Add to chat" sheet behind its +.

struct Composer: View {
    let api: API
    /// The session messages go to (the main session for Everything).
    let sessionID: String?
    /// Or a channel's queue.
    let channelID: String?
    let placeholder: String
    /// Called after something was sent, to refresh the conversation.
    let onSent: () async -> Void

    @State private var draft = ""

    var body: some View {
        HStack {
            TextField(placeholder, text: $draft)
        }
        .padding()
    }
}
