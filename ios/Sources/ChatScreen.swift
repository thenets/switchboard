import SwiftUI

// OWNER: agent "chat" (docs/duet-ui.md). The main / channel conversation,
// with the floating "needs you" card over it and the Composer under it.

struct ChatScreen: View {
    let api: API
    /// nil: Everything (the main session's conversation).
    let channel: Channel?

    var body: some View {
        VStack {
            Spacer()
            Composer(api: api, sessionID: nil, channelID: channel?.id, placeholder: "Message Switchboard") {}
        }
    }
}
