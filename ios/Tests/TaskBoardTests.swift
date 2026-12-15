import XCTest
@testable import Switchboard

/// The Tasks tab's model (TN-502): the server's plans decoded tolerantly,
/// sorted into Needs you, Running, Scheduled and Finished by day; locked
/// steps, Undo, the rows' words, the events that refresh, and a live
/// conversation with a task.
final class TaskBoardTests: XCTestCase {
    private let now = ServerTime.parse("2026-12-12T12:00:00Z")!
    private var utc: Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = TimeZone(identifier: "UTC")!
        c.locale = Locale(identifier: "en_US_POSIX")
        return c
    }

    private func decodePlan(_ json: String) throws -> Plan {
        try JSONDecoder().decode(Plan.self, from: Data(json.utf8))
    }

    /// A plan with only what the test sets; the rest as the server leaves it out.
    private func plan(_ id: String, trigger: String = #"{"kind": "now"}"#, runs: String = "null",
                      extra: String = "", updated: String = "2026-12-12T10:00:00Z") throws -> Plan {
        try decodePlan("""
        {"id": "\(id)", "channel": "c1", "title": "Task \(id)",
         "steps": [{"id": "s1", "text": "one", "author": "luiz", "rev": 2},
                   {"id": "s2", "text": "two", "needs_approval": true, "depends_on": ["s1"], "author": "channel",
                    "why": "ask first", "rev": 3}],
         "revisions": [{"n": 1, "author": "luiz", "op": "create"}, {"n": 2, "author": "luiz", "op": "add", "step": "s1"},
                       {"n": 3, "author": "channel", "why": "ask first", "op": "add", "step": "s2"}],
         "step_seq": 2, "trigger": \(trigger), "runs": \(runs), "failures": 0, "max_retries": 2, "limit_min": 0,
         "created": "2026-12-10T10:00:00.123456789+00:00", "updated": "\(updated)"\(extra)}
        """)
    }

    // MARK: decoding

    func testDecodesWhatTheServerLeavesOutOrSendsNull() throws {
        let p = try decodePlan(#"{"id": "p1", "channel": "c1", "title": "t", "steps": null, "revisions": null, "trigger": {"kind": "now"}}"#)
        XCTAssertEqual(p.steps, [])
        XCTAssertEqual(p.revisions, [])
        XCTAssertEqual(p.runs, [])
        XCTAssertEqual(p.log, [])
        XCTAssertFalse(p.paused)
        XCTAssertNil(p.openRun)

        let full = try plan("p2", runs: """
        [{"id": "r1", "n": 1, "status": "waiting", "origin": "luiz", "rev": 3, "started": "2026-12-12T11:00:00.5-03:00",
          "steps": [{"step": "s1", "state": "done", "result": "ok"}, {"step": "s2", "state": "waiting", "request": "rq1"}]}]
        """, extra: #", "log": [{"time": "2026-12-12T11:00:00Z", "kind": "skip", "text": "skipped"}], "paused": true, "paused_why": "x""#)
        XCTAssertEqual(full.steps.map(\.id), ["s1", "s2"])
        XCTAssertTrue(full.steps[1].needsApproval)
        XCTAssertEqual(full.steps[1].dependsOn, ["s1"])
        XCTAssertEqual(full.openRun?.id, "r1")
        XCTAssertEqual(full.waitingApprovals.map(\.request), ["rq1"])
        XCTAssertEqual(full.log.first?.kind, "skip")
        XCTAssertNotNil(ServerTime.parse(full.created), "fractional seconds and an offset")
        XCTAssertNotNil(ServerTime.parse(full.openRun?.started))
    }

    func testDecodesAnEditResultAndMessages() throws {
        let json = #"{"rev": 7, "step": "s3", "new_step": true, "note": "step s1 is already done in this run, so the change is a new step, s3", "plan": {"id": "p1", "channel": "c1", "title": "t", "steps": [], "revisions": [], "trigger": {"kind": "now"}}}"#
        let r = try JSONDecoder().decode(PlanEditResult.self, from: Data(json.utf8))
        XCTAssertEqual(r.note, "step s1 is already done in this run, so the change is a new step, s3")
        XCTAssertEqual(r.new_step, true)

        let msgs = try JSONDecoder().decode([PlanMessage].self, from: Data("""
        [{"id": "t1", "session": "s", "text": "plan it", "status": "done", "reply": "ok", "created": "2026-12-12T10:00:00Z", "plan": "p1"},
         {"id": "t2", "session": "s", "text": "step", "status": "running", "plan": "p1", "run": "r1", "step": "s1"}]
        """.utf8))
        XCTAssertEqual(msgs.filter(\.isPlanning).map(\.id), ["t1"])
        XCTAssertTrue(msgs[1].isOpen)
    }

    // MARK: groups

    func testGroups() throws {
        let approval = try plan("approve", runs: """
        [{"id": "r1", "n": 1, "status": "waiting", "rev": 3, "steps": [{"step": "s1", "state": "done"}, {"step": "s2", "state": "waiting", "request": "rq1"}]}]
        """)
        let neverRun = try plan("new")
        let running = try plan("run", runs: """
        [{"id": "r1", "n": 1, "status": "running", "rev": 3, "steps": [{"step": "s1", "state": "running"}, {"step": "s2", "state": "pending"}]}]
        """)
        // A waiting step without a request yet is not his to answer.
        let waitingNoRequest = try plan("wait", runs: """
        [{"id": "r1", "n": 1, "status": "waiting", "rev": 3, "steps": [{"step": "s2", "state": "waiting"}]}]
        """)
        let every = try plan("every", trigger: #"{"kind": "every", "every": "6h0m0s", "next_run": "2026-12-12T18:00:00Z"}"#)
        let event = try plan("event", trigger: #"{"kind": "event", "event": "done:c2"}"#)
        let onLater = try plan("on", trigger: #"{"kind": "on", "at": "2026-12-14T09:00:00Z", "next_run": "2026-12-14T09:00:00Z"}"#)
        let onFired = try plan("fired", trigger: #"{"kind": "on", "at": "2026-12-11T09:00:00Z"}"#, runs: """
        [{"id": "r1", "n": 1, "status": "done", "rev": 3, "started": "2026-12-11T09:00:00Z", "ended": "2026-12-11T09:05:00Z", "steps": []}]
        """)
        let doneToday = try plan("today", runs: """
        [{"id": "r1", "n": 1, "status": "done", "rev": 3, "started": "2026-12-12T09:00:00Z", "ended": "2026-12-12T09:30:00Z", "steps": []}]
        """)
        // A timed task's run going: Running, not Scheduled.
        let everyRunning = try plan("every-run", trigger: #"{"kind": "every", "every": "1h0m0s"}"#, runs: """
        [{"id": "r1", "n": 1, "status": "running", "rev": 3, "steps": [{"step": "s1", "state": "running"}]}]
        """)

        XCTAssertEqual(TaskBoard.group(approval), .needsYou)
        XCTAssertEqual(TaskBoard.group(neverRun), .needsYou)
        XCTAssertEqual(TaskBoard.group(running), .running)
        XCTAssertEqual(TaskBoard.group(waitingNoRequest), .running)
        XCTAssertEqual(TaskBoard.group(every), .scheduled)
        XCTAssertEqual(TaskBoard.group(event), .scheduled)
        XCTAssertEqual(TaskBoard.group(onLater), .scheduled)
        XCTAssertEqual(TaskBoard.group(onFired), .finished)
        XCTAssertEqual(TaskBoard.group(doneToday), .finished)
        XCTAssertEqual(TaskBoard.group(everyRunning), .running)

        let board = TaskBoard.build([approval, neverRun, running, every, event, onLater, onFired, doneToday],
                                    now: now, calendar: utc)
        XCTAssertEqual(Set(board.needsYou.map(\.id)), ["approve", "new"])
        XCTAssertEqual(board.running.map(\.id), ["run"])
        XCTAssertEqual(board.finished.map(\.title), ["Today", "Yesterday"])
        XCTAssertEqual(board.finished.map { $0.plans.map(\.id) }, [["today"], ["fired"]])
        XCTAssertEqual(board.finishedCount, 2)
    }

    func testScheduledNextFirstAndPausedLast() throws {
        let later = try plan("later", trigger: #"{"kind": "every", "every": "6h0m0s", "next_run": "2026-12-12T18:00:00Z"}"#)
        let sooner = try plan("sooner", trigger: #"{"kind": "every", "every": "1h0m0s", "next_run": "2026-12-12T13:00:00Z"}"#)
        let paused = try plan("paused", trigger: #"{"kind": "every", "every": "1h0m0s", "next_run": "2026-12-12T12:30:00Z"}"#,
                              extra: #", "paused": true, "paused_why": "failed 3 times in a row""#)
        let event = try plan("event", trigger: #"{"kind": "event", "event": "done:c2"}"#)
        let board = TaskBoard.build([paused, later, event, sooner], now: now, calendar: utc)
        XCTAssertEqual(board.scheduled.map(\.id), ["sooner", "later", "event", "paused"])
    }

    // MARK: locked steps and undo

    func testLockedStepsAreTheOnesTheOpenRunFinished() throws {
        let p = try plan("p", runs: """
        [{"id": "r0", "n": 1, "status": "done", "rev": 3, "steps": [{"step": "s2", "state": "done"}]},
         {"id": "r1", "n": 2, "status": "running", "rev": 3, "steps": [{"step": "s1", "state": "done"}, {"step": "s2", "state": "running"}]}]
        """)
        XCTAssertTrue(p.isLocked("s1"), "done in the open run")
        XCTAssertFalse(p.isLocked("s2"), "running: an edit reaches the channel as a note")
        for state in ["failed", "skipped"] {
            XCTAssertTrue(RunStep(step: "x", state: state).isLocked, state)
        }
        for state in ["pending", "running", "waiting", "redone", "approved"] {
            XCTAssertFalse(RunStep(step: "x", state: state).isLocked, state)
        }
        // No run going: nothing is locked, even what the last run did.
        let idle = try plan("idle", runs: """
        [{"id": "r0", "n": 1, "status": "done", "rev": 3, "steps": [{"step": "s1", "state": "done"}]}]
        """)
        XCTAssertFalse(idle.isLocked("s1"))
        XCTAssertNil(idle.runState("s1"))
    }

    func testUndoGoesToTheChannelsChangesNotYetUndone() throws {
        var p = try plan("p")
        XCTAssertNil(p.otherAuthorsChange(p.steps[0]), "Luiz's own step")
        XCTAssertEqual(p.otherAuthorsChange(p.steps[1])?.n, 3, "the channel's step: its revision")
        XCTAssertFalse(p.canUndo(1), "the task's creation")
        XCTAssertTrue(p.canUndo(3))

        // Undone: no Undo on it any more; the undo itself can be undone.
        p.revisions.append(PlanRevision(n: 4, author: "luiz", op: "undo", step: "s2", undoes: 3))
        XCTAssertFalse(p.canUndo(3))
        XCTAssertTrue(p.canUndo(4))
        XCTAssertNil(p.otherAuthorsChange(p.steps[1]))
        // Undoing the undo brings it back.
        p.revisions.append(PlanRevision(n: 5, author: "luiz", op: "undo", undoes: 4))
        XCTAssertTrue(p.canUndo(3))
        XCTAssertFalse(p.canUndo(4))
    }

    // MARK: words

    func testRowDetails() throws {
        let name: (String) -> String = { $0 == "c2" ? "dednets" : $0 }
        let approval = try plan("a", runs: """
        [{"id": "r1", "n": 1, "status": "waiting", "rev": 3, "steps": [{"step": "s1", "state": "done"}, {"step": "s2", "state": "waiting", "request": "rq1"}]}]
        """)
        XCTAssertEqual(TaskBoard.detail(approval, channelName: name, now: now), "Approve step 2: two")
        let running = try plan("r", runs: """
        [{"id": "r1", "n": 1, "status": "running", "rev": 3, "steps": [{"step": "s1", "state": "done"}, {"step": "s2", "state": "running"}]}]
        """)
        XCTAssertEqual(TaskBoard.detail(running, channelName: name, now: now), "Running step 2 of 2")
        XCTAssertEqual(TaskBoard.detail(try plan("n"), channelName: name, now: now), "Not run yet · 2 steps")
        let paused = try plan("p", trigger: #"{"kind": "every", "every": "6h0m0s", "next_run": "2026-12-12T18:00:00Z"}"#,
                              extra: #", "paused": true"#)
        XCTAssertEqual(TaskBoard.detail(paused, channelName: name, now: now), "Every 6 hours · paused")
        let event = try plan("e", trigger: #"{"kind": "event", "event": "failed:c2"}"#)
        XCTAssertEqual(TaskBoard.detail(event, channelName: name, now: now), "When a task in #dednets fails")
        let done = try plan("d", runs: """
        [{"id": "r1", "n": 1, "status": "failed", "rev": 3, "ended": "2026-12-12T11:48:00Z", "steps": []}]
        """)
        XCTAssertEqual(TaskBoard.detail(done, channelName: name, now: now), "Failed 12 min ago")
        XCTAssertEqual(PlanText.humanDuration("24h0m0s"), "day")
        XCTAssertEqual(PlanText.humanDuration("30m0s"), "30 minutes")
    }

    func testSearchAndEvents() throws {
        let p = try plan("p")
        XCTAssertTrue(TaskBoard.matches(p, "TWO", channelName: "infra"), "a step's text")
        XCTAssertTrue(TaskBoard.matches(p, "infra", channelName: "infra"))
        XCTAssertFalse(TaskBoard.matches(p, "zzqx", channelName: "infra"))

        func event(_ type: String) -> ServerEvent { ServerEvent(seq: 1, type: type, session: nil, task: nil, status: nil, text: nil) }
        for t in ["plan.created", "plan.edited", "plan.run", "plan.step", "request.filed", "request.answered",
                  "schedule.paused", "schedule.skipped"] {
            XCTAssertTrue(TaskBoard.refreshes(on: event(t)), t)
        }
        XCTAssertFalse(TaskBoard.refreshes(on: event("speak")))
        XCTAssertFalse(TaskBoard.refreshes(on: event("session.status")))

        let e = try JSONDecoder().decode(ServerEvent.self, from: Data(#"{"seq": 3, "type": "plan.step", "plan": "p1", "channel": "c1"}"#.utf8))
        XCTAssertEqual(e.plan, "p1")
        XCTAssertEqual(e.channel, "c1")
    }

    // MARK: a live conversation with a task

    /// Only the channel's events about his turns reach the call.
    @MainActor
    func testTaskConversationHearsOnlyItsOwnTurns() {
        func event(_ type: String, task: String?, text: String? = nil) -> ServerEvent {
            ServerEvent(seq: 1, type: type, session: "chan-session", task: task, status: "done", text: text)
        }
        let mine: Set<String> = ["t1"]
        XCTAssertEqual(ServerLine.taskEvents(event("speak", task: "t1", text: "Planned."), mine: mine),
                       [.reply(task: "t1", text: "Planned.")])
        XCTAssertEqual(ServerLine.taskEvents(event("task.queued", task: "t1"), mine: mine), [.taskOpened(task: "t1")])
        XCTAssertEqual(ServerLine.taskEvents(event("speak", task: "other"), mine: mine), [], "another message of the channel")
        XCTAssertEqual(ServerLine.taskEvents(event("voice.end", task: "t1"), mine: mine), [.goodbye(task: "t1")])
        XCTAssertEqual(ServerLine.taskEvents(event("voice.end", task: "other"), mine: mine), [])
        XCTAssertEqual(ServerLine.taskEvents(event("session.status", task: nil), mine: mine), [])
        XCTAssertEqual(CallTarget.task(plan: "p1", channel: "c1").vocab, .channel("c1"))
        XCTAssertEqual(CallTarget.main("m").vocab, .session("m"))
    }

    @MainActor
    func testClosingTurnSpeaksBeforeEndingTheCallOnReconnect() throws {
        let data = Data(#"{"id":"closing","session":"","text":"hang up","status":"done","reply":"Okay, bye.","hung_up":true}"#.utf8)
        let task = try JSONDecoder().decode(AgentTask.self, from: data)
        XCTAssertEqual(ServerLine.channelTaskEvents(task), [
            .reply(task: "closing", text: "Okay, bye."),
            .taskClosed(task: "closing", status: "done", note: "", spoken: true),
            .goodbye(task: "closing"),
        ])
    }

    // MARK: the UI tests' fixture

    @MainActor
    func testDemoFixtureFillsEveryGroup() {
        let demo = DemoTasks(now: now)
        let board = TaskBoard.build(demo.all, now: now)
        XCTAssertFalse(board.needsYou.isEmpty)
        XCTAssertFalse(board.running.isEmpty)
        XCTAssertFalse(board.scheduled.isEmpty)
        XCTAssertGreaterThan(board.finished.count, 1, "more than one day")
        XCTAssertTrue(board.scheduled.contains { $0.paused })
        XCTAssertTrue(demo.all.contains { p in p.steps.contains { p.isLocked($0.id) } }, "a locked step")
    }
}
