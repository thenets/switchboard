import XCTest
@testable import Switchboard

/// TN-492: the main chat shows one answer per question. Each channel's
/// answer is a card under its tag, open while it is the latest item and
/// folded to one line once a newer bubble is below it; while main waits on
/// channels, one status line names them; replies show their written form.
final class ChatAnswersTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)
    private func at(_ s: Double) -> String { ISO8601DateFormatter().string(from: t0.addingTimeInterval(s)) }

    private func ask() -> ChatTask {
        ChatTask(id: "m1", session: "main", text: "What's the latest commit on vita and atreonova?", status: "done",
                 note: "result follows: both channels reporting", created: at(0), voice: true)
    }
    private func routed(_ id: String, _ ch: String, status: String = "done", reply: String? = nil, _ s: Double) -> ChatTask {
        ChatTask(id: id, session: "w-\(ch)", text: "latest commit?", status: status, reply: reply,
                 created: at(s), channel: ch, origin: "main")
    }
    private let names = ["cv": "vita", "ca": "atreonova"]
    private let vita = "On branch sb/vita, the latest commit is 26dce8a, by Luiz Felipe Costa on November 16th."
    private let atreo = "On branch sb/atreonova, the latest commit is 6cf97dd, by Luiz Costa on November 26th."

    private func answers(_ lines: [ChatLine]) -> [(String, Bool)] {
        lines.compactMap { if case .answer(let id, _, let open) = $0 { (id, open) } else { nil } }
    }

    /// While both channels work: no tags yet, one status line naming them,
    /// and no note of main's anywhere.
    func testWaitingIsOneStatusLine() {
        let lines = ChatBuilder.main(tasks: [ask()], routed: [routed("v", "cv", status: "running", 1),
                                                             routed("a", "ca", status: "queued", 2)],
                                     channels: names, sessions: [:])
        XCTAssertEqual(lines.last, .status(id: "waiting", text: "Waiting on #vita and #atreonova", busy: true))
        XCTAssertFalse(lines.contains { $0.kind == .tag }, "\(lines)")
        XCTAssertEqual(lines.filter { $0.kind == .status }.count, 1, "\(lines)")
    }

    /// One answer in: its card is the latest and open; the status line
    /// names only the channel still working.
    func testLatestAnswerIsOpenAndTheOtherStillWaits() {
        let lines = ChatBuilder.main(tasks: [ask()], routed: [routed("v", "cv", reply: vita, 1),
                                                             routed("a", "ca", status: "running", 2)],
                                     channels: names, sessions: [:])
        XCTAssertEqual(answers(lines).map(\.0), ["a-v"])
        XCTAssertEqual(answers(lines).map(\.1), [true])
        XCTAssertEqual(lines.last, .status(id: "waiting", text: "Waiting on #atreonova", busy: true))
    }

    /// Both answers, then main's summary, then a newer bubble: every card
    /// folds as soon as a bubble is below it; only the latest is open.
    func testCardsFoldWhenANewerBubbleArrives() {
        var routedTasks = [routed("v", "cv", reply: vita, 1), routed("a", "ca", reply: atreo, 2)]
        var lines = ChatBuilder.main(tasks: [ask()], routed: routedTasks, channels: names, sessions: [:])
        XCTAssertEqual(answers(lines).map(\.1), [false, true], "the atreonova card is the latest")
        XCTAssertFalse(lines.contains { $0.kind == .status }, "nothing waits now")

        let summary = ChatTask(id: "m2", session: "main", text: "", status: "done",
                               reply: "Vita's latest is 26dce8a and AtreoNova's is 6cf97dd.", created: at(5))
        lines = ChatBuilder.main(tasks: [ask(), summary], routed: routedTasks, channels: names, sessions: [:])
        XCTAssertEqual(answers(lines).map(\.1), [false, false])
        XCTAssertEqual(lines.map(\.kind), [.day, .user, .tag, .answer, .tag, .answer, .card])

        routedTasks.append(routed("v2", "cv", reply: "Pushed.", 9))
        lines = ChatBuilder.main(tasks: [ask(), summary], routed: routedTasks, channels: names, sessions: [:])
        XCTAssertEqual(answers(lines).map(\.1), [false, false, true])
    }

    /// The card's folded line: the answer's first line, no Markdown marks.
    func testFoldedLineIsTheFirstLine() {
        XCTAssertEqual(AnswerCard.folded("**On sb/vita**, `26dce8a` is the latest.\n\nMore here."),
                       "On sb/vita, 26dce8a is the latest.")
    }

    func testAnswerSpacingIsACards() {
        XCTAssertEqual(ChatLine.answer(id: "a", text: "", open: true).gap(after: .tag), 7)
        XCTAssertEqual(ChatLine.user(id: "b", text: "", voice: false).gap(after: .answer), Theme.space24)
        XCTAssertEqual(ChatLine.card(id: "c", text: "", voice: false).gap(after: .answer), Theme.gapMessages)
    }

    /// The screen shows the written form; speech (and the call's catch-up
    /// after a reconnect) the spoken one.
    func testRepliesCarryTheirSpokenForm() throws {
        let json = #"{"id":"t1","session":"m","text":"","status":"done","reply":"Vita is at 26dce8a.","spoken":"Vita is at two six d c e eight a."}"#
        let t = try JSONDecoder().decode(AgentTask.self, from: Data(json.utf8))
        XCTAssertEqual(t.reply, "Vita is at 26dce8a.")
        XCTAssertEqual(t.said, "Vita is at two six d c e eight a.")
        let c = try JSONDecoder().decode(ChatTask.self, from: Data(json.utf8))
        XCTAssertEqual(c.shownReply, "Vita is at 26dce8a.")
        let plain = try JSONDecoder().decode(AgentTask.self, from: Data(#"{"id":"t2","session":"m","text":"","status":"done","reply":"Done."}"#.utf8))
        XCTAssertEqual(plain.said, "Done.")
    }
}
