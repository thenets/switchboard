#!/bin/bash
# Standalone Swift state test, intentionally red. No simulator, pairing or audio.
# The private methods live inside SwiftUI views. Compile their bodies
# unchanged against plain stored state and an in-memory API, outside Xcode.
set -eu
cd "$(dirname "$0")/Sources"
work=$(mktemp -d /private/tmp/sb-chat.XXXXXXXX)
trap 'rm -rf -- "$work"' EXIT
export HOME=$work CFFIXED_USER_HOME=$work CLANG_MODULE_CACHE_PATH=$work/modules
unset SB_MAIN
{
echo 'import Foundation'
sed -n '/^struct AgentSession:/,/^}/p' API.swift
sed -n '/^enum ServerTime {/,/^}/p' Channels.swift
sed -n '/^struct ChatTask:/,/^}/p; /^struct SentDetail:/,/^}/p; /^enum ChatLine:/,/^}/p; /^enum ChatBuilder {/,/^}/p; /^enum PromptSummary {/,/^}/p' ChatScreen.swift
sed -n '/^enum ComposerCall:/,/^}/p' Composer.swift
cat <<'SWIFT'
enum Theme { static let space8: CGFloat = 8, gapRun: CGFloat = 0, space16: CGFloat = 16, space24: CGFloat = 24, gapMessages: CGFloat = 0 }
struct Channel {
    let id: String, name: String
    let isPending = false, isArchived = false
}
let dedotp = Channel(id: "c1", name: "dedotp")
struct API {
    func sessions() async throws -> [AgentSession] {
        [AgentSession(id: "s615360", name: nil, agent: "main", dir: "/", status: "idle", prompt: nil, prompt_text: nil),
         AgentSession(id: "s20ba18", name: "dedotp", agent: "claude", dir: "/DedOTP", status: "busy", prompt: nil, prompt_text: nil)]
    }
    func channels() async throws -> [Channel] { [dedotp] }
    func actionRequests() async throws -> [String] { [] }
    var tasks: [ChatTask] = []
    func chatTasks(session: String) async throws -> [ChatTask] {
        tasks.filter { $0.session == session }
    }
    func chatChannelTasks(_ id: String) async throws -> [ChatTask] {
        tasks.filter { $0.channel != nil && (id == "all" || $0.channel == id) }
    }
}
struct ChatSessions { let byID: [String: AgentSession] }
enum StopRequests { static func pending(_ s: [AgentSession]) -> [String] { [] } }
enum ActionRequests { static func pending(_ a: [String]) -> [String] { [] } }
enum ChatDemo {
    static let floating = false, answersStage: Int? = nil
    static let channel = Channel(id: "demo", name: "demo")
    static let tasks: [ChatTask] = [], sessions: [String: AgentSession] = [:], floatWorkers: [AgentSession] = []
    static func answers(_ n: Int) -> [ChatLine] { [] }
}
enum CallTarget: Equatable { case main(String) }
enum Diag { static func log(_ name: String, _ fields: [String: String]) {} }
final class Voice {
    var target: CallTarget?
    var active: Bool { target != nil }
    let language = ""
    func stopSpeaking() {}
    func start(api: API, target: CallTarget, language: String) async { self.target = target }
    func start(api: API, mainID: String, language: String) async { target = .main(mainID) }
}
@main final class EmptyChannelCall {
    var api = API(), current: Channel? = dedotp
    var lines: [ChatLine] = [], sessions = ChatSessions(byID: [:])
    var workers: [AgentSession] = [], asks: [AgentSession] = [], pendingChannels: [Channel] = []
    var stops: [String] = [], actions: [String] = []
    var loaded = false, focused = false, error: String?, agent: String?, mainID: String?
    let voiceMode = Voice(), voice = Voice()
    var sessionID: String? { current == nil ? mainID : nil }
    var channelID: String? { current?.id }
SWIFT
# AppShell.chatScreen and the empty-state predicate in ChatScreen.body.
sed -En '/private var chatScreen: some View \{/,/^    }/s/.*voiceInComposer, (true|false)\).*/    let voiceHere = \1/p' AppShell.swift
sed -n 's/^ *if \(loaded .*lines.isEmpty.*\) {$/    var showsEmpty: Bool { \1 }/p' ChatScreen.swift
sed -n '/^    var call: ComposerCall =/p; /^    private func resolve() async {/,/^    }/p; /^    private func startConversation() async {/,/^    }/p; /^    private var conversation: Bool {/,/^    }/p; /^    private var talkingHere: Bool {/,/^    }/p' Composer.swift
sed -n '/^    private func load() async {/,/^    }/p' ChatScreen.swift
cat <<'SWIFT'
    static func main() async {
        var failed = false
        for startInChannel in [true, false] {
            let test = EmptyChannelCall()
            print(startInChannel ? "Call from dedotp" : "Open dedotp during a call from Everything")
            if !startInChannel { test.current = nil }
            if await !test.testMainTurnVisibleInChannelCall() { failed = true }
        }
        if failed { exit(1) }
    }

    func testMainTurnVisibleInChannelCall() async -> Bool {
        await load()
        precondition(showsEmpty && error == nil)
        await startConversation()
        guard case let .main(id) = voiceMode.target, id == "s615360", conversation else {
            fatalError("Expected the channel composer to be in a Main call")
        }
        current = dedotp
        // A successful spoken turn on that session. No channel dispatch.
        api.tasks = [ChatTask(id: "t2b6fbe", session: id, text: "Which project?", status: "done",
                              reply: "DedOTP.", voice: true)]
        await load()
        precondition(loaded && error == nil && conversation)
        let visible = lines, empty = showsEmpty
        current = nil // Control: switch to Everything without ending the call.
        await load()
        precondition(error == nil && lines.map(\.kind) == [.user, .card])
        print("Everything:", lines.map(\.id), "dedotp:", visible.map(\.id), "Nothing here yet:", empty)
        if empty || visible != lines {
            print("FAIL testMainTurnVisibleInChannelCall: the active call's question and reply are missing")
            return false
        }
        return true
    }
}
SWIFT
} > "$work/test.swift"
swiftc -parse-as-library -module-cache-path "$work/modules" "$work/test.swift" -o "$work/test"
"$work/test"
