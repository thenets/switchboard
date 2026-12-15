import XCTest
@testable import Switchboard

final class ChannelFailureTests: XCTestCase {
    func testDeclinedDelegationStaysInTheTranscript() {
        let task = ChatTask(id: "t1", session: "", text: "Update the docs", status: "failed",
                            note: "Assignment declined.", assistant: true,
                            delegation: TaskDelegation(state: "superseded", objective: "Fix the docs", worker: "codex"))
        XCTAssertNil(ChannelFailure.current(tasks: [task], sessions: []))
        let lines = ChatBuilder.channel(tasks: [task], sessions: [:])
        XCTAssertTrue(lines.contains(.status(id: "delegation-t1", text: "Delegation superseded · codex", busy: false)))
        XCTAssertTrue(lines.contains(.status(id: "st-t1", text: "Assignment declined.", busy: false)))
    }

    func testDismissedProblemStaysDismissedDuringPolling() {
        let blocked = ChannelFailure(source: .task("t1"), title: "Task waiting to start", message: "waiting for arodef-sandbox")
        let failed = ChannelFailure(source: .task("t1"), title: "Task failed", message: "agent exited (127)")
        var state = ChannelFailureState()
        state.refresh(blocked)
        XCTAssertEqual(state.visible, blocked)
        state.dismiss()
        state.refresh(blocked)
        XCTAssertNil(state.visible)
        state.refresh(failed)
        XCTAssertEqual(state.visible, failed)
    }

    func testSendErrorSurvivesAHealthyRefresh() {
        let failure = ChannelFailure(source: .send, title: "Couldn’t send message", message: "channel is archived")
        var state = ChannelFailureState()
        state.action = failure
        state.refresh(nil)
        XCTAssertEqual(state.visible, failure)
        state.dismiss()
        XCTAssertNil(state.visible)
    }

    func testOfflineQueueShowsTheServerNote() {
        let note = "waiting for arodef-sandbox"
        let task = ChatTask(id: "t1", session: "", text: "Build the app", status: "queued", note: note)
        let failure = ChannelFailure.current(tasks: [task], sessions: [])
        XCTAssertEqual(failure?.source, .task("t1"))
        XCTAssertEqual(failure?.message, note)
        XCTAssertEqual(ChatBuilder.channel(tasks: [task], sessions: [:]).last,
                       .status(id: "st-t1", text: note, busy: false))
    }

    func testNormalQueueDoesNotShowAFailure() {
        let task = ChatTask(id: "t1", session: "", text: "Build the app", status: "queued", note: "  ")
        XCTAssertNil(ChannelFailure.current(tasks: [task], sessions: []))
        XCTAssertEqual(ChatBuilder.channel(tasks: [task], sessions: [:]).last,
                       .status(id: "st-t1", text: "Queued", busy: false))
    }

    func testFailedLaunchKeepsItsNoteEvenWithPartialOutput() {
        let note = "could not start: agent exited (127)"
        let task = ChatTask(id: "t1", session: "s1", text: "Build the app", status: "failed",
                            reply: "Partial output", note: note)
        XCTAssertEqual(ChannelFailure.current(tasks: [task], sessions: [])?.message, note)
        let lines = ChatBuilder.channel(tasks: [task], sessions: [:])
        XCTAssertTrue(lines.contains(.card(id: "c-t1", text: "Partial output", voice: false)))
        XCTAssertEqual(lines.last, .status(id: "st-t1", text: note, busy: false))
    }

    func testNewActivityLeavesOldFailureInTheTranscript() {
        let old = ChatTask(id: "t1", session: "s1", text: "Build the app", status: "failed", note: "agent exited")
        let new = ChatTask(id: "t2", session: "s2", text: "Try again", status: "running")
        XCTAssertNil(ChannelFailure.current(tasks: [old, new], sessions: []))
        XCTAssertTrue(ChatBuilder.channel(tasks: [old, new], sessions: [:]).contains(
            .status(id: "st-t1", text: "agent exited", busy: false)
        ))
    }

    func testDeliberatelyStoppingWorkDoesNotShowAFailureBanner() {
        let task = ChatTask(id: "t1", session: "s1", text: "Build the app", status: "failed", note: "stopped by Luiz")
        XCTAssertNil(ChannelFailure.current(tasks: [task], sessions: []))
    }

    func testStartupErrorWithoutTaskAndSuccessfulReplacement() {
        let failed = AgentSession(id: "s1", name: nil, agent: "codex", dir: "/work", status: "exited",
                                  prompt: nil, prompt_text: nil, start_error: "Codex failed on lab (exit 127)")
        let live = AgentSession(id: "s2", name: nil, agent: "claude", dir: "/work", status: "idle",
                                prompt: nil, prompt_text: nil)
        XCTAssertEqual(ChannelFailure.current(tasks: [], sessions: [failed])?.message, failed.start_error)
        let task = ChatTask(id: "t1", session: "s1", text: "Hello", status: "failed", note: failed.start_error)
        XCTAssertNil(ChannelFailure.current(tasks: [task], sessions: [live, failed]))
    }

    func testCurrentStaleSessionShowsSSHError() {
        let session = AgentSession(id: "s1", name: nil, agent: "codex", dir: "/work", status: "idle",
                                   prompt: nil, prompt_text: nil, machine: "arodef-sandbox", stale: true,
                                   ssh_error: "SSH credential expired")
        let failure = ChannelFailure.current(tasks: [], sessions: [session])
        XCTAssertEqual(failure?.source, .session("s1"))
        XCTAssertEqual(failure?.message, "SSH credential expired")
    }

    func testRecoveryFailureDisappearsWhenReplacementIsLive() {
        let lost = AgentSession(id: "s1", name: nil, agent: "codex", dir: "/work", status: "lost",
                                prompt: nil, prompt_text: nil, mode_note: "recovery failed: directory missing")
        let live = AgentSession(id: "s2", name: nil, agent: "codex", dir: "/work", status: "idle",
                                prompt: nil, prompt_text: nil)
        XCTAssertEqual(ChannelFailure.current(tasks: [], sessions: [lost])?.message,
                       "recovery failed: directory missing")
        XCTAssertNil(ChannelFailure.current(tasks: [], sessions: [live, lost]))
    }
}
