import XCTest
import SwiftUI
@testable import Switchboard

/// The chat's pure parts: line spacing, the builder, permission-card
/// summaries, session links and the floating card's preview and anchor
/// (docs/design/chat.md).
final class ChatTests: XCTestCase {
    func testStructuredReplyKeepsTablesOutOfProse() {
        let blocks = ReplyCard.blocks("Check `main`.\n\n| Name | Status |\n| --- | --- |\n| build | OK |\n\n1. Retry\n\nWait for review.")
        let prose = blocks.compactMap { if case .para(let line) = $0 { return line }; return nil }
        XCTAssertEqual(prose, ["Check `main`.", "Wait for review."], "Structured data leaked into spoken paragraphs")
    }

    func testDataOnlyReplyShowsTheSpokenCueOnce() throws {
        let data = Data(#"{"id":"one","session":"worker","text":"Show results","status":"done","reply":"- Passed","spoken":"The details are in the chat."}"#.utf8)
        let task = try JSONDecoder().decode(ChatTask.self, from: data)
        XCTAssertEqual(task.shownReply, "The details are in the chat.\n\n- Passed")
    }

    func testVisualGroupsKeepWarningsAndExactValues() {
        XCTAssertEqual(ReplyCard.groups("Check `main`.\n\n### Status\nName | Status\n:--- | ---:\nbuild | OK\n1. Retry\n```sh\nmake build\n```\nWait."), [
            [.para("Check `main`.")],
            [.heading("Status"), .table([["Name", "Status"], ["build", "OK"]]), .numbered("1. Retry"), .code("make build")],
            [.para("Wait.")]
        ])
        XCTAssertEqual(ReplyCard.groups("## Build log\n\nFAIL at 12\n\nDo not ship."), [
            [.heading("Build log"), .code("FAIL at 12")], [.para("Do not ship.")]
        ])
    }

    func testChannelDelegationShowsItsStateAndWorker() throws {
        let json = #"{"id":"t1","session":"","text":"Update the docs","status":"waiting","channel":"docs","assistant":true,"delegation":{"state":"awaiting_approval","objective":"Fix installation instructions","worker":"codex"}}"#
        let data = Data(json.utf8)
        let chat = try JSONDecoder().decode(ChatTask.self, from: data)
        let task = try JSONDecoder().decode(AgentTask.self, from: data)
        XCTAssertEqual(chat.delegation?.objective, "Fix installation instructions")
        XCTAssertEqual(task.channelActivity, "Switchboard · Delegation awaiting approval · codex")
        XCTAssertEqual(ChatBuilder.channel(tasks: [chat], sessions: [:]), [
            .user(id: "u-t1", text: "Update the docs", voice: false),
            .label(id: "assistant-t1", text: "Switchboard"),
            .status(id: "delegation-t1", text: "Delegation awaiting approval · codex", busy: false),
        ])
        let main = ChatBuilder.main(tasks: [], routed: [chat], channels: ["docs": "docs"], sessions: [:])
        XCTAssertTrue(main.contains(.status(id: "delegation-t1", text: "Delegation awaiting approval · codex", busy: false)))
    }

    @MainActor
    func testChannelProposalAcknowledgmentKeepsItsWorkerReplyAvailable() async throws {
        let data = Data(#"{"id":"t1","session":"","text":"Update the docs","status":"waiting","channel":"docs","assistant":true,"delegation":{"state":"awaiting_approval","objective":"Fix installation instructions"}}"#.utf8)
        let task = try JSONDecoder().decode(AgentTask.self, from: data)
        XCTAssertEqual(ServerLine.channelTaskEvents(task), [
            .taskOpened(task: "t1"), .ack(task: "t1", text: "Review the delegation on screen."),
        ])
        let event = ServerEvent(seq: 1, type: "voice.ack", session: nil, task: "t1", status: nil,
                                text: "Review the delegation on screen.", channel: "docs")
        XCTAssertTrue(ServerLine.taskEvents(event, mine: ["elsewhere"]).isEmpty)
        XCTAssertEqual(ServerLine.taskEvents(event, mine: ["t1"]), [.ack(task: "t1", text: "Review the delegation on screen.")])
    }

    private func session(_ id: String, status: String = "idle", prompt: String? = nil, promptText: String? = nil,
                         title: String? = nil, channel: String? = nil) -> AgentSession {
        var json: [String: Any] = ["id": id, "agent": "opencode", "dir": "/work/x", "status": status]
        if let prompt { json["prompt"] = prompt }
        if let promptText { json["prompt_text"] = promptText }
        if let title { json["title"] = title }
        if let channel { json["channel"] = channel }
        let data = try! JSONSerialization.data(withJSONObject: json)
        return try! JSONDecoder().decode(AgentSession.self, from: data)
    }

    func testMainTurnVisibleInChannelCall() {
        let target = CallTarget.main("s615360")
        let start = ChatVoice(channelID: "dedotp", target: target)
        XCTAssertEqual(start, .returnToMain)
        let everything = ChatVoice(channelID: nil, target: target)
        XCTAssertEqual(everything.transcriptID, "s615360")
        let turn = ChatTask(id: "t2b6fbe", session: "s615360", text: "Which project?", status: "done",
                            reply: "DedOTP.", voice: true)
        let lines = ChatBuilder.main(tasks: [turn].filter { $0.session == everything.transcriptID },
                                     routed: [], channels: [:], sessions: [:])
        XCTAssertEqual(lines.map(\.id), ["u-t2b6fbe", "c-t2b6fbe"])
    }

    func testBrowsingChannelDuringMainCallKeepsMainOutOfChannel() {
        let browsing = ChatVoice(channelID: "dedotp", target: .main("m"))
        XCTAssertEqual(browsing, .returnToMain)
        XCTAssertNil(browsing.transcriptID)
        XCTAssertEqual(ChatVoice(channelID: "dedotp", target: nil), .idle)
        XCTAssertEqual(ChatVoice(channelID: "dedotp", target: .task(plan: "p", channel: "dedotp")), .idle)
    }

    func testChannelCallStaysWithOriginatingChat() {
        let target = CallTarget.channel("dedotp")
        XCTAssertEqual(target.vocab, .channel("dedotp"))
        XCTAssertEqual(ChatVoice(channelID: "dedotp", target: target), .inChannel)
        XCTAssertEqual(ChatVoice(channelID: "atreonova", target: target), .inAnotherChannel)
        XCTAssertEqual(ChatVoice(channelID: nil, target: target), .inAnotherChannel)
        XCTAssertNil(ChatVoice(channelID: "dedotp", target: target).transcriptID)
    }

    @MainActor
    func testChannelCallReadsACompletedAnswerAndKeepsNotesSilent() {
        let answer = AgentTask(id: "t1", session: "s1", text: "Build it", status: "done", reply: "Built.", note: nil)
        XCTAssertEqual(ServerLine.channelTaskEvents(answer), [
            .reply(task: "t1", text: "Built."), .taskClosed(task: "t1", status: "done", note: "", spoken: true)
        ])
        let note = AgentTask(id: "t2", session: "s1", text: "Build it", status: "done", reply: nil, note: "Stopped.")
        XCTAssertEqual(ServerLine.channelTaskEvents(note), [
            .taskClosed(task: "t2", status: "done", note: "Stopped.", spoken: false)
        ])
    }

    @MainActor
    func testChannelCatchUpReadsTheEntireDisplayedReply() throws {
        let data = Data(#"{"id":"turn","session":"","channel":"ch","status":"done","text":"Restart?","reply":"I cannot restart it. The worker is idle. Nothing was sent."}"#.utf8)
        let task = try JSONDecoder().decode(AgentTask.self, from: data)
        let chat = try JSONDecoder().decode(ChatTask.self, from: data)
        let visible = try XCTUnwrap(chat.shownReply)
        XCTAssertEqual(ServerLine.channelTaskEvents(task), [
            .reply(task: "turn", text: visible),
            .taskClosed(task: "turn", status: "done", note: "", spoken: true)
        ])
    }

    // MARK: gaps (chat.md §3.10)

    func testGapsFollowTheMeasurements() {
        XCTAssertEqual(ChatLine.user(id: "b", text: "", voice: false).gap(after: .user), Theme.gapRun)
        XCTAssertEqual(ChatLine.card(id: "c", text: "", voice: false).gap(after: .user), Theme.space16)
        XCTAssertEqual(ChatLine.user(id: "b", text: "", voice: false).gap(after: .card), Theme.space24)
        XCTAssertEqual(ChatLine.card(id: "c", text: "", voice: false).gap(after: .card), Theme.gapMessages)
        XCTAssertEqual(ChatLine.chips(id: "x", session: "s", start: false).gap(after: .card), Theme.space16)
        XCTAssertEqual(ChatLine.card(id: "c", text: "", voice: false).gap(after: .tag), 7)
        XCTAssertEqual(ChatLine.tag(id: "t", channel: "infra", channelID: nil).gap(after: .user), Theme.space16)
    }

    // MARK: builder

    func testVoiceTasksMarkTheirBubbleAndReply() {
        let t = ChatTask(id: "1", session: "m", text: "right?", status: "done", reply: "Yes.", voice: true)
        let lines = ChatBuilder.main(tasks: [t], routed: [], channels: [:], sessions: [:])
        XCTAssertEqual(lines, [.user(id: "u-1", text: "right?", voice: true), .card(id: "c-1", text: "Yes.", voice: true)])
    }

    func testMainTagCarriesTheChannelID() {
        let t = ChatTask(id: "1", session: "w", text: "go", status: "done", reply: "Done.", channel: "c9", origin: "main")
        let lines = ChatBuilder.main(tasks: [], routed: [t], channels: ["c9": "infra"], sessions: [:])
        XCTAssertEqual(lines.first, .tag(id: "tag-1", channel: "infra", channelID: "c9"))
    }

    func testWaitingChannelTaskShowsTheSummaryCard() {
        let w = session("w1", status: "waiting", prompt: "permission", promptText: claudePrompt, title: "Probe")
        let t = ChatTask(id: "1", session: "w1", text: "", status: "waiting", channel: "c")
        let lines = ChatBuilder.channel(tasks: [t], sessions: ["w1": w])
        XCTAssertEqual(lines.map(\.kind), [.needs, .card, .chips])
        if case .card(_, let text, _) = lines[1] {
            XCTAssertTrue(text.contains("Creating empty probe file"), text)
        }
    }

    func testSentRowCarriesTheMessage() {
        let w = session("w0", title: "Token")
        let t = ChatTask(id: "1", session: "w0", text: "make a token", status: "done", reply: "Made.", channel: "c")
        let lines = ChatBuilder.channel(tasks: [t], sessions: ["w0": w])
        guard case .sent(_, let agent, let title, let s, let detail) = lines[1] else { return XCTFail("\(lines)") }
        XCTAssertEqual(agent, "opencode")
        XCTAssertEqual(title, "Token")
        XCTAssertEqual(s, "w0")
        XCTAssertEqual(detail.text, "make a token")
        XCTAssertEqual(detail.folder, "x")
    }

    // MARK: permission-card summaries (chat.md §7.5 item 3)

    private let claudePrompt = """
    ❯ Run this exact shell command with Bash: touch probe-made-this.txt
    ⏺ Creating empty probe file
      ⎿  $ touch probe-made-this.txt
    ────────────────────────────────────────────────────────────────────────────────
     Bash command
     Create empty probe file
     touch probe-made-this.txt
     Do you want to proceed?
     ❯ 1. Yes
       2. Yes, and always allow access to /tmp/probe from this project
       4. No
     tab to amend · ctrl+x r to report unwanted prompt · esc to cancel
    """

    func testSummaryIsTheAgentsLinesAboveTheRule() {
        XCTAssertEqual(PromptSummary.text(claudePrompt), "Creating empty probe file\n$ touch probe-made-this.txt")
    }

    func testSummaryWithoutARuleDropsAnswersAndHints() {
        let s = "I built the OAuth flow.\nPush it to main?\n❯ 1. Yes\n  2. No\nesc to cancel"
        XCTAssertEqual(PromptSummary.text(s), "I built the OAuth flow.")
    }

    func testSummaryFallsBackToTheQuestion() {
        XCTAssertEqual(PromptSummary.text("Do you trust this folder?\n❯ 1. Yes\n  2. No"), "Do you trust this folder?")
        XCTAssertNil(PromptSummary.text(nil))
        XCTAssertNil(PromptSummary.text(""))
    }

    func testSummaryIsAtMost200Characters() {
        let long = (0..<12).map { "Line \($0) says something fairly long about the change it made here." }.joined(separator: "\n")
        let s = PromptSummary.text(long + "\n────\nAllow?") ?? ""
        XCTAssertLessThanOrEqual(s.count, PromptSummary.limit)
        XCTAssertTrue(s.hasSuffix("Line 11 says something fairly long about the change it made here."), s)
        let one = PromptSummary.text(String(repeating: "x", count: 500) + "\n────\nAllow?") ?? ""
        XCTAssertEqual(one.count, PromptSummary.limit)
        XCTAssertTrue(one.hasPrefix("…"))
    }

    // MARK: session links (chat.md §7.5 item 4)

    func testSessionLinksByURLOrTitle() {
        let w = session("s1", status: "waiting", title: "Connect forge")
        let links = ChatSessions(byID: ["s1": w])
        XCTAssertEqual(links.session(url: URL(string: "switchboard://session/s1"), text: "anything")?.id, "s1")
        XCTAssertEqual(links.session(url: URL(string: "https://forge.example"), text: "Connect forge")?.id, "s1")
        XCTAssertNil(links.session(url: URL(string: "https://forge.example"), text: "Somewhere else"))
        XCTAssertEqual(ChatSessions.id(in: URL(string: "switchboard://session/s1")!), "s1")
        XCTAssertNil(ChatSessions.id(in: URL(string: "switchboard://pair?code=1")!))
        XCTAssertEqual(ReplyCard.linkDot(w), Theme.accentDot)
        XCTAssertEqual(ReplyCard.linkDot(session("s2", status: "busy")), Theme.running)
        XCTAssertNil(ReplyCard.linkDot(session("s3")))
    }

    // MARK: the floating card

    func testPreviewIsTheTranscriptThenTheSummary() {
        let w = session("w", status: "waiting", promptText: "Pushing deploys it.\n────\nPush?")
        let tasks = [ChatTask(id: "1", session: "w", text: "build it", status: "done", reply: "Built."),
                     ChatTask(id: "2", session: "w", text: "", status: "waiting")]
        XCTAssertEqual(CardPreview.items(tasks: tasks, worker: w), [
            PreviewItem(kind: .user, text: "build it"),
            PreviewItem(kind: .reply, text: "Built."),
            PreviewItem(kind: .summary, text: "Pushing deploys it."),
        ])
        let many = (0..<9).map { ChatTask(id: "\($0)", session: "w", text: "t\($0)", status: "done") }
        XCTAssertEqual(CardPreview.items(tasks: many, worker: session("w")).map(\.text), ["t5", "t6", "t7", "t8"])
    }

    func testCardRestsUnderTheHeader() {
        let size = FloatingSessions.cardSize, area = CGSize(width: 402, height: 600)
        // The area starts at y 130; the main chat's anchor is 152.
        let p = FloatLayout.anchored(trailing: true, side: .none, top: 22, dy: 0, size: size, area: area)
        XCTAssertEqual(p.x, 402 - 16 - 72)
        XCTAssertEqual(p.y - size.height / 2, 22)
        // Above the area (a channel's 122): allowed, not pulled down to the margin.
        let q = FloatLayout.anchored(trailing: false, side: .none, top: -8, dy: 0, size: size, area: area)
        XCTAssertEqual(q.x, 16 + 72)
        XCTAssertEqual(q.y - size.height / 2, -8)
        // A drag's offset holds, but the card stays on screen.
        XCTAssertEqual(FloatLayout.anchored(trailing: true, side: .none, top: 22, dy: 100, size: size, area: area).y - 108, 122)
        XCTAssertEqual(FloatLayout.anchored(trailing: true, side: .none, top: 22, dy: 9999, size: size, area: area).y, 600 - 16 - 108)
        XCTAssertEqual(FloatLayout.anchored(trailing: true, side: .none, top: 22, dy: .nan, size: size, area: area).y, 22 + 108)
        // Tucked: all but the strip off the side.
        let t = FloatLayout.anchored(trailing: true, side: .trailing, top: 22, dy: 0, size: size, area: area)
        XCTAssertEqual(t.x - size.width / 2, 402 - FloatLayout.strip)
    }

    func testStatusLineNamesTheState() {
        XCTAssertEqual(NeedsYou.title(session("a", status: "busy")), "Working")
        XCTAssertTrue(NeedsYou.isWorking(session("a", status: "busy")))
        XCTAssertFalse(NeedsYou.isWorking(session("a", status: "waiting")))
        XCTAssertNil(NeedsYou.workingSince(session("a", status: "idle")))
    }

    func testChannelBubbleIsADeepTintOfItsColour() {
        // dednets pink (#E56E9A) → ≈#431325 (chat.md §3.4).
        let c = UIColor(Theme.bubbleUser(for: Color(sidebarHex: "E56E9A")))
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
        c.getRed(&r, green: &g, blue: &b, alpha: &a)
        XCTAssertEqual(r * 255, 0x43, accuracy: 6)
        XCTAssertEqual(g * 255, 0x13, accuracy: 7) // the formula gives #431925
        XCTAssertEqual(b * 255, 0x25, accuracy: 6)
    }
}
