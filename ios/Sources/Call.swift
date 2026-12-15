import Foundation
import Observation

// A hands-free call with the main session: listen, send, wait, speak the
// reply, listen again. See docs/voice-call.md.
//
// The controller only knows three small interfaces, so it is tested with
// fakes (SwitchboardTests) and runs on the phone with the real ones
// (CallAudio.swift, CallLine.swift).

/// What one turn of listening came to.
enum Heard: Equatable, Sendable {
    case said(String)
    /// Nothing said for a while (the ear restarts itself; the call goes on).
    case silence
    /// `stop()` was called (an event wants the turn).
    case cancelled
    /// The microphone or the recognizer couldn't listen (the reason, for
    /// the screen): the call waits a moment and tries again.
    case failed(String)
}

@MainActor protocol Ear: AnyObject {
    /// One utterance: returns after a pause that follows speech, after a
    /// stretch with nothing said, or when stopped.
    func listen(onPartial: @escaping @MainActor (String) -> Void) async -> Heard
    /// Hand the turn to a queued reply or approval once the mic is quiet.
    func yieldWhenQuiet()
    func stop()
}

enum Cue: Sendable { case sent, yourTurn, problem }

@MainActor protocol Mouth: AnyObject {
    /// Returns when the text has been spoken, or cut by `stop()`.
    func say(_ text: String) async
    func stop()
    func cue(_ cue: Cue) async
}

/// The server, as the call sees it.
enum LineEvent: Equatable, Sendable {
    /// The main session said something (an answer, or on its own).
    case reply(task: String, text: String)
    /// A main-session task is open (queued or running).
    case taskOpened(task: String)
    /// It ended. The reply can still arrive separately as `speak`.
    case taskClosed(task: String, status: String, note: String, spoken: Bool)
    /// The main session itself is working (its screen shows busy).
    case mainBusy(Bool)
    case permissions([AgentSession])
    case projectApprovals([ActionRequest])
    case channelApprovals([ActionRequest])
    case starts([CallRequest])
    case startPending(CallRequest)
    case startResolved(session: String)
    case connected(Bool)
    /// Luiz said goodbye (`voice.end`): the server's closing line is the
    /// last reply; once it has been heard, the conversation ends.
    case goodbye(task: String)
    /// Pacing (docs/voice-call.md, "Pacing"): the server's instant
    /// acknowledgment of his turn (`voice.ack`); a job opens with it.
    case ack(task: String, text: String)
    /// A progress update of the job that turn set off (`voice.progress`).
    case progress(task: String, text: String)
    /// The main session ended that turn with wait_for_result (`voice.later`):
    /// no reply now, the result comes later as a line of its own.
    case later(task: String)
    /// The job is over: its result was spoken, or it timed out (`voice.job`).
    case jobDone(task: String)
}

/// One line to say, and what it is: the queue treats them differently.
struct Utterance: Equatable, Sendable {
    enum Kind: String, Sendable { case reply, ack, progress, note, noAnswer }
    let text: String
    var task: String? = nil
    var kind: Kind = .note
    /// The starts it talks about ("tap Allow"): pending when it came, and
    /// it asks about approving. Dropped once they are answered (TN-496).
    var aboutStarts: Set<String> = []
}

struct CallRequest: Equatable, Sendable {
    let session: String
    let name: String
    let agent: String
    let folder: String
    var permission: WorkerPermission? = nil
    var projectApproval: ActionRequest? = nil
    var key: String { projectApproval?.id ?? permission.map { "\(session)/\($0.request)" } ?? session }
}

@MainActor protocol Line: AnyObject {
    var allowsConcurrentTurns: Bool { get }
    func events() -> AsyncStream<LineEvent>
    /// Sends what Luiz said; returns the new task's id. `interrupted`: the
    /// turn he began by talking over a reply (the server tells the main
    /// session the replies to his earlier messages weren't read aloud).
    func send(_ text: String, interrupted: Bool) async throws -> String
    func answer(_ request: CallRequest, allow: Bool) async throws
}

extension Line {
    var allowsConcurrentTurns: Bool { false }
}

@MainActor @Observable
final class CallController {
    enum Phase: Equatable {
        case connecting, listening, sending, waiting, speaking, asking, muted, ended
    }

    private(set) var phase: Phase = .connecting {
        didSet { if phase != oldValue { print("switchboard: call: \(phase)"); Diag.shared.phase("\(phase)", from: "\(oldValue)") } }
    }
    /// Live words while Luiz speaks.
    private(set) var partial = ""
    private(set) var lastSaid = ""
    private(set) var replyNumber = 0
    private(set) var lastReply = ""
    private(set) var problem: String?
    private(set) var online = false
    var muted = false {
        didSet { Diag.log("call.muted", ["on": muted, "phase": "\(phase)"]); if muted { ear.stop() } else { wake() } }
    }
    var approveByVoice = true
    /// Called once when the conversation ends, however it ended (VoiceMode
    /// stops the audio and shows "Conversation ended" from it).
    var onEnd: (@MainActor () -> Void)?
    /// A goodbye arrived: end once everything queued has been said.
    private(set) var closing = false

    /// Nothing heard, said or in flight for this long: hang up.
    var idleLimit: TimeInterval = 300
    /// After a listen that failed, wait this long before the next.
    var retryDelay: Duration = .seconds(1)

    private let ear: Ear
    private let mouth: Mouth
    private let line: Line
    private let now: () -> Date

    /// What waits to be said, read only at a pause (the loop's top): a line
    /// never cuts the one playing, and while he talks it waits for his turn.
    private var toSay: [Utterance] = []
    /// The reply being read right now (read again after an interruption).
    private var speakingNow: Utterance?
    /// Listens in a row that failed (the microphone or the recognizer).
    private var failures = 0
    /// The problem shown is a hearing one (cleared once it hears again).
    private var hearingProblem = false
    /// Tasks whose reply is not to be read: read already, or stale (a
    /// barge-in cut the conversation after them).
    private var spokenTasks: Set<String> = []
    /// The tasks his turns in this call became.
    private var sentTasks: Set<String> = []
    /// He barged in and his next turn hasn't been sent yet: it goes with
    /// `interrupted`.
    private var interrupting = false
    private var openTasks: Set<String> = []
    /// Tasks the server acknowledged aloud: they don't keep the microphone
    /// closed (he may talk while the machine works).
    private var acked: Set<String> = []
    /// Tasks stale after a barge-in: their acknowledgments and updates are
    /// never read either.
    private var staleTasks: Set<String> = []
    /// Tasks the main session closed with wait_for_result.
    private var laterTasks: Set<String> = []
    /// A fallback isn't an answer. Even after it plays, accept a late
    /// reply once, without letting a replayed open event trigger another fallback.
    private var closedWithoutReply: Set<String> = []
    /// Open jobs (acknowledged work), by task, with when they opened.
    private var jobs: [String: Date] = [:]
    /// A job older than this doesn't hold the idle hang-up off.
    var jobLimit: TimeInterval = 1800
    private var mainBusy = false
    private var requests: [CallRequest] = []
    private var screenApprovals: Set<String> = []
    private var refreshingApprovals = false
    private var askedRequests: Set<String> = []
    /// The request `ask()` is asking about now.
    private var askingNow: String?
    private var lastActivity: Date
    private var listenNow = false
    /// He talked over a reply: the next turn is his, at once and whole.
    private var bargedIn = false
    private var waker: CheckedContinuation<Void, Never>?
    private var run: Task<Void, Never>?
    private var feed: Task<Void, Never>?

    init(ear: Ear, mouth: Mouth, line: Line, now: @escaping () -> Date = Date.init) {
        self.ear = ear
        self.mouth = mouth
        self.line = line
        self.now = now
        lastActivity = now()
    }

    /// The microphone stays closed: a turn nobody acknowledged is open, or
    /// the main session is busy with no acknowledged job (pacing: after an
    /// acknowledgment he may talk while the machine works).
    var working: Bool {
        (inFlight > 0 && !ackedInFlight) || (!line.allowsConcurrentTurns && !openTasks.subtracting(acked).isEmpty) || (mainBusy && activeJobs == 0)
    }

    var pendingChannelTurns: Int { line.allowsConcurrentTurns ? openTasks.count : 0 }

    /// Turns being sent (the POST in flight), and whether an
    /// acknowledgment for one of them came already.
    private var inFlight = 0
    private var ackedInFlight = false
    /// Barge-ins so far: a turn in flight across one is stale.
    private var cuts = 0

    /// Open jobs still young enough to count.
    var activeJobs: Int { jobs.values.filter { now().timeIntervalSince($0) < jobLimit }.count }

    func start() {
        guard run == nil else { return }
        let stream = line.events()
        feed = Task { [weak self] in
            for await e in stream {
                guard let self else { return }
                self.handle(e)
            }
        }
        run = Task { [weak self] in await self?.loop() }
    }

    func end() {
        guard phase != .ended else { return }
        phase = .ended
        closedWithoutReply.removeAll()
        feed?.cancel()
        ear.stop()
        mouth.stop()
        wake()
        onEnd?()
    }

    /// A tap on the call screen: cut the reply being read, or (while the
    /// main session works) open the microphone to add something.
    func interrupt() {
        Diag.log("call.interrupt", ["phase": "\(phase)", "queued": toSay.count])
        switch phase {
        case .speaking:
            toSay.removeAll()
            mouth.stop()
        case .waiting:
            listenNow = true
            wake()
        default:
            break
        }
    }

    /// He started talking over the reply (BargeIn.swift): cut it and
    /// everything queued, and listen at once, with no "your turn" tone.
    /// Replies to anything he said before are stale from now on: the queued
    /// ones are dropped, and ones still to come are never read (they stay
    /// in the chat). Only replies to his new turn, and later, are spoken.
    func bargeIn() {
        Diag.log("call.barge_in", ["phase": "\(phase)", "dropped": toSay.count, "open": openTasks.count])
        guard phase == .speaking else { return }
        toSay.removeAll()
        spokenTasks.formUnion(closedWithoutReply)
        closedWithoutReply.removeAll()
        // Cutting a channel answer must not discard an unrelated worker's
        // eventual result. Completed replies are already in spokenTasks.
        if !line.allowsConcurrentTurns {
            spokenTasks.formUnion(sentTasks)
            spokenTasks.formUnion(openTasks)
            staleTasks.formUnion(sentTasks)
            staleTasks.formUnion(openTasks)
        }
        cuts += 1
        interrupting = true
        bargedIn = true
        phase = .listening
        mouth.stop() // the loop is in its say(): it returns now
    }

    /// A phone call, Siri or another app has the audio: the call pauses
    /// (shown as muted). His own mute is separate: the end of a phone call
    /// never unmutes him.
    private(set) var interrupted = false

    /// A phone call, Siri or another app took the audio (`began`), or gave
    /// it back. A reply being read is cut and read again from the start
    /// afterwards; a listen is closed and opens again with a tone. An end
    /// with no begin (the app coming back to the front) changes nothing.
    func interruption(began: Bool) {
        guard began != interrupted else { return }
        interrupted = began
        Diag.log("call.interruption", ["began": began, "phase": "\(phase)"])
        if began {
            if phase == .speaking, let current = speakingNow {
                toSay.insert(current, at: 0)
                mouth.stop()
            }
            ear.stop()
        } else {
            wake()
        }
    }

    /// The audio engine restarted (AirPods in or out, a configuration
    /// change): the input may have a new format, and a request opened on the
    /// old one may never hear anything again. A listen that has heard nothing
    /// yet starts over on a fresh request (same turn, no tone); one with
    /// words in it ends on its own pause. A reply plays on.
    func audioRestarted() {
        Diag.log("call.audio_restarted", ["phase": "\(phase)", "heard": !partial.isEmpty])
        if phase == .listening, partial.isEmpty, !bargedIn { ear.stop() }
    }

    // MARK: events

    func handle(_ e: LineEvent) {
        switch e {
        case let .reply(task, text):
            Diag.log("call.reply", ["task": task, "skipped": spokenTasks.contains(task) || text.isEmpty, "queued": toSay.count, "phase": "\(phase)"], text: text)
            guard !spokenTasks.contains(task), !text.isEmpty else { return }
            cancelNoAnswer(task)
            spokenTasks.insert(task)
            // A reply finishes its task on the server (`speak`), so the call
            // doesn't wait for a `task.done` a dropped stream may never bring.
            openTasks.remove(task)
            jobs[task] = nil
            // The answer supersedes queued updates, and its own
            // acknowledgment if that hasn't been said yet.
            toSay.removeAll { $0.kind == .progress || ($0.kind == .ack && $0.task == task) }
            let about = Self.mentionsApproval(text)
                ? Set(requests.filter { $0.permission == nil && $0.projectApproval == nil }.map(\.session)) : []
            toSay.append(Utterance(text: text, task: task, kind: .reply, aboutStarts: about))
            lastActivity = now()
        case let .ack(task, text):
            let skip = spokenTasks.contains(task) || staleTasks.contains(task) || acked.contains(task) || text.isEmpty
            Diag.log("call.ack", ["task": task, "skipped": skip, "queued": toSay.count, "phase": "\(phase)",
                                  "since_send_ms": Diag.shared.elapsed("send")], text: text)
            guard !skip else { return }
            acked.insert(task)
            jobs[task] = now()
            // His turn's POST may not have returned yet (its id unknown
            // here): the acknowledgment frees the microphone all the same.
            if inFlight > 0, !sentTasks.contains(task) { ackedInFlight = true }
            toSay.append(Utterance(text: text, task: task, kind: .ack))
            lastActivity = now()
        case let .progress(task, text):
            let skip = staleTasks.contains(task) || text.isEmpty || (acked.contains(task) && jobs[task] == nil)
            Diag.log("call.progress", ["task": task, "skipped": skip, "queued": toSay.count, "phase": "\(phase)"], text: text)
            guard !skip else { return }
            // Only the latest update is worth saying.
            toSay.removeAll { $0.kind == .progress }
            toSay.append(Utterance(text: text, task: task, kind: .progress))
        case let .later(task):
            expectResult(task)
        case let .jobDone(task):
            jobs[task] = nil
            toSay.removeAll { $0.kind == .progress && $0.task == task }
        case let .taskOpened(task):
            markOpen(task)
        case let .taskClosed(task, status, note, spoken):
            let wasOpen = openTasks.remove(task) != nil
            if status == "done", note.hasPrefix("result follows:") {
                expectResult(task)
            } else if !spoken, wasOpen, !spokenTasks.contains(task), !laterTasks.contains(task) {
                if status == "done" {
                    waitForReply(task)
                } else {
                    spokenTasks.insert(task)
                    jobs[task] = nil
                    toSay.append(Utterance(text: "That didn't work: \(note)", task: task, kind: .reply))
                }
            }
        case let .mainBusy(busy):
            mainBusy = busy
        case let .permissions(workers):
            let pending = workers.flatMap { worker in
                worker.pendingPermissions.map {
                    CallRequest(session: worker.id, name: worker.label, agent: worker.agent,
                                 folder: worker.folder, permission: $0)
                }
            }
            let keys = Set(pending.map(\.key))
            for req in requests where req.permission != nil && !keys.contains(req.key) {
                resolve(req.key)
            }
            for req in pending where !requests.contains(where: { $0.key == req.key }) {
                requests.append(req)
            }
        case let .projectApprovals(pending):
            let project = pending.count == 1 ? pending.first.flatMap { $0.isProjectPermission ? $0 : nil } : nil
            screenApprovals = Set(pending.filter {
                $0.isChannelDelegation || $0.isProjectReview || ($0.isProjectPermission && $0.id != project?.id)
            }.map(\.id))
            for req in requests where req.projectApproval != nil && req.key != project?.id {
                resolve(req.key)
            }
            if let project, !requests.contains(where: { $0.key == project.id }) {
                requests.append(CallRequest(session: "", name: project.label, agent: "", folder: "",
                                            projectApproval: project))
            }
        case let .channelApprovals(pending):
            screenApprovals = Set(pending.filter(\.isChannelDelegation).map(\.id))
        case let .starts(pending):
            let keys = Set(pending.map(\.key))
            for req in requests where req.permission == nil && req.projectApproval == nil && !keys.contains(req.key) {
                resolve(req.key)
            }
            for req in pending where !requests.contains(where: { $0.key == req.key }) { requests.append(req) }
        case let .startPending(req):
            if !requests.contains(where: { $0.key == req.key }) { requests.append(req) }
        case let .startResolved(session):
            for req in requests where req.session == session && req.permission != nil { resolve(req.key) }
            resolve(session)
        case let .connected(up):
            online = up
            problem = up ? nil : "Reconnecting to the server…"
            hearingProblem = false
            refreshingApprovals = !up
            if !up {
                for req in requests { resolve(req.key) }
            }
        case let .goodbye(task):
            // Its line came first (`speak`), so it is queued already.
            closing = true
            openTasks.remove(task)
        }
        resumeIfNeeded()
    }

    private func markOpen(_ task: String) {
        // A delayed send response or resync must not reopen a closed turn.
        if !spokenTasks.contains(task), !laterTasks.contains(task), !closedWithoutReply.contains(task) {
            openTasks.insert(task)
        }
    }

    private func expectResult(_ task: String) {
        cancelNoAnswer(task)
        openTasks.remove(task)
        if laterTasks.insert(task).inserted, jobs[task] == nil, acked.contains(task) { jobs[task] = now() }
    }

    private func cancelNoAnswer(_ task: String) {
        closedWithoutReply.remove(task)
        toSay.removeAll { $0.kind == .noAnswer && $0.task == task }
    }

    private func waitForReply(_ task: String) {
        closedWithoutReply.insert(task)
        Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(750))
            guard let self, closedWithoutReply.contains(task), !spokenTasks.contains(task), phase != .ended else { return }
            jobs[task] = nil
            // Keep it replaceable while the microphone or another line holds the turn.
            toSay.append(Utterance(text: "No spoken answer came back.", task: task, kind: .noAnswer))
            resumeIfNeeded()
        }
    }

    private func resumeIfNeeded() {
        // The mic can already hear Luiz before Speech returns any words.
        // Let the ear decide when it's safe to take the turn.
        if phase == .listening, partial.isEmpty, !bargedIn, !toSay.isEmpty || pendingRequest != nil || closing {
            ear.yieldWhenQuiet()
        }
        wake()
    }

    /// Stop speaking or listening only for the question that was answered.
    /// Drop queued reminders about an already resolved start (TN-496).
    private func resolve(_ key: String) {
        requests.removeAll { $0.key == key }
        if phase == .asking, askingNow == key {
            mouth.stop()
            ear.stop()
        }
        let before = toSay.count
        toSay.removeAll { $0.aboutStarts.contains(key) }
        if toSay.count != before { Diag.log("call.stale_dropped", ["session": key, "dropped": before - toSay.count]) }
    }

    private var pendingRequest: CallRequest? {
        approveByVoice ? requests.first { !askedRequests.contains($0.key) && ($0.projectApproval == nil || requests.count == 1) } : nil
    }

    private var hasApprovals: Bool { !requests.isEmpty || !screenApprovals.isEmpty || refreshingApprovals }

    private static let reviewOnScreen = "Review the pending approval on screen."

    // MARK: the loop

    private func loop() async {
        while phase != .ended {
            if interrupted {
                phase = .muted
                await sleepUntilWoken()
                continue
            }
            if bargedIn {
                await listenOnce()
                continue
            }
            if !toSay.isEmpty {
                let next = toSay.removeFirst()
                let text = next.text
                phase = .speaking
                replyNumber &+= 1
                lastReply = text
                print("switchboard: call: saying \"\(text)\"")
                var f: [String: any Sendable] = ["left": toSay.count, "kind": next.kind.rawValue]
                // The real time to the acknowledgment: from his turn's send starting
                // (the ack usually comes before the POST returns) to its sound.
                if next.kind == .ack { f["since_send_ms"] = Diag.shared.elapsed("send") }
                Diag.log("call.say", f, text: text)
                speakingNow = next
                await mouth.say(text)
                speakingNow = nil
                continue
            }
            if closing {
                // The goodbye line has been heard: end as the × does.
                Diag.log("call.end", ["reason": "goodbye"])
                end()
                break
            }
            if let req = pendingRequest {
                await ask(req)
                continue
            }
            if muted {
                phase = .muted
                await sleepUntilWoken()
                continue
            }
            if working && !listenNow {
                phase = .waiting
                await sleepUntilWoken()
                continue
            }
            await listenOnce()
        }
        phase = .ended
    }

    private func listenOnce() async {
        listenNow = false
        if phase != .listening {
            await mouth.cue(.yourTurn)
            guard phase != .ended else { return }
        }
        phase = .listening
        partial = ""
        let hadApprovals = hasApprovals
        let heard = await ear.listen { [weak self] words in self?.partial = words }
        Diag.shared.heard(Diag.kind(heard), ["working": working, "queued": toSay.count, "idle_s": Int(now().timeIntervalSince(lastActivity))])
        partial = ""
        bargedIn = false
        guard phase != .ended else { return }
        if case let .failed(why) = heard {
            await failed(why)
            return
        }
        if heard != .cancelled { heardAgain() }
        switch heard {
        case let .said(text):
            lastActivity = now()
            if await handleCallEnding(text) { return }
            if (hadApprovals || hasApprovals) && Self.isApprovalResponse(text) {
                await mouth.say(Self.reviewOnScreen)
            } else {
                await send(text)
            }
        case .silence:
            if !working && (!line.allowsConcurrentTurns || openTasks.isEmpty) && toSay.isEmpty && activeJobs == 0 && now().timeIntervalSince(lastActivity) >= idleLimit {
                Diag.log("call.end", ["reason": "idle_limit"])
                await mouth.say("Ending the call.")
                end()
            }
        case .cancelled, .failed:
            break
        }
    }

    private func handleCallEnding(_ text: String) async -> Bool {
        if Self.isEndPhrase(text) {
            Diag.log("call.end", ["reason": "end_phrase"])
            await mouth.say("Ending the call.")
            end()
            return true
        }
        if let question = Self.callEndClarification(text) {
            toSay.insert(Utterance(text: question), at: 0)
            listenNow = true
            return true
        }
        return false
    }

    /// Show the first error immediately. Only repeated failures need a tone.
    private func failed(_ why: String) async {
        failures += 1
        problem = "Can't hear you: \(why)"
        hearingProblem = true
        if failures == 2 { await mouth.cue(.problem) }
        try? await Task.sleep(for: retryDelay)
    }

    /// A listen worked (words, or a quiet room): any hearing problem is over.
    private func heardAgain() {
        failures = 0
        if hearingProblem {
            hearingProblem = false
            problem = nil
        }
    }

    /// Sends his turn without holding the loop: an acknowledgment that
    /// arrives while the POST is still in flight (the server words it in
    /// parallel with the voice cleanup) is said at once, not after the
    /// response. Until then the call waits, as before.
    private func send(_ text: String) async {
        print("switchboard: call: heard \"\(text)\"")
        phase = .sending
        lastSaid = text
        let wasInterrupting = interrupting
        interrupting = false
        let cutsBefore = cuts
        inFlight += 1
        Task { [weak self] in
            guard let self, self.phase != .ended else { return }
            do {
                let task = try await line.send(text, interrupted: wasInterrupting)
                sentTasks.insert(task)
                if cuts != cutsBefore && !line.allowsConcurrentTurns {
                    // He talked over a line while this was in flight: like
                    // every turn before the cut, its replies are stale.
                    spokenTasks.insert(task)
                    staleTasks.insert(task)
                } else {
                    markOpen(task)
                }
                problem = nil
            } catch {
                if cuts == cutsBefore { interrupting = interrupting || wasInterrupting }
                problem = error.localizedDescription
                Diag.log("call.send_failed", Diag.error(error))
                await mouth.cue(.problem)
                toSay.append(Utterance(text: "I couldn't send that. \(error.localizedDescription)"))
            }
            inFlight -= 1
            if inFlight == 0 { ackedInFlight = false }
            wake()
        }
        // The loop holds replies until the tone finishes. Dispatch can
        // start during the tone, even if the audio engine stalls.
        await mouth.cue(.sent)
    }

    /// Exact decision words can answer the request just read aloud. Short
    /// ambiguous answers stay on the phone because dispatch can interpret
    /// them as approvals. Other speech remains an ordinary turn.
    private func ask(_ req: CallRequest) async {
        askedRequests.insert(req.key)
        askingNow = req.key
        defer { askingNow = nil }
        phase = .asking
        let what = req.name == req.folder ? req.name : "\(req.name), in \(req.folder),"
        if let project = req.projectApproval {
            await mouth.say("\(project.title) \(project.detail ?? "") \(project.why ?? ""). Say allow or deny for this request.")
        } else if let permission = req.permission {
            let summary = permission.text.components(separatedBy: "\n\n").first ?? permission.name
            await mouth.say("\(req.agent) for \(what) asks for permission. \(summary). Say allow or deny.")
        } else {
            await mouth.say("The main session wants to start \(req.agent) for \(what). Say allow or deny.")
        }
        guard phase != .ended, requests.contains(where: { $0.key == req.key }) else { return }
        phase = .asking
        partial = ""
        let heard = await ear.listen { [weak self] words in self?.partial = words }
        Diag.shared.heard(Diag.kind(heard), ["asking": req.session], text: { if case let .said(t) = heard { t } else { nil } }())
        partial = ""
        guard phase != .ended else { return }
        // The onscreen decision can arrive before recognition finishes.
        let open = requests.contains { $0.key == req.key }
        guard case let .said(text) = heard else {
            if heard == .silence, open { await mouth.say("I'll leave it on the screen.") }
            return
        }
        lastActivity = now()
        if await handleCallEnding(text) { return }
        if let allow = Self.decision(text) {
            guard open else {
                Diag.log("call.decision_moot", ["session": req.session])
                return
            }
            guard approveByVoice, !refreshingApprovals else {
                await mouth.say(Self.reviewOnScreen)
                return
            }
            if req.projectApproval != nil && (requests.count != 1 || !screenApprovals.isEmpty) {
                await mouth.say("Several requests are waiting. Select the request on screen.")
                return
            }
            do {
                try await line.answer(req, allow: allow)
                resolve(req.key)
                await mouth.say(allow ? "Approved." : "Denied.")
            } catch {
                await mouth.say("That didn't go through: \(error.localizedDescription)")
            }
            return
        }
        if Self.isApprovalResponse(text) {
            if open { await mouth.say(Self.reviewOnScreen) }
            return
        }
        await send(text)
    }

    private var woken = false

    private func sleepUntilWoken() async {
        if woken { woken = false; return }
        await withCheckedContinuation { c in waker = c }
        woken = false
    }

    /// Wakes the loop; a wake while it isn't asleep is kept for its next sleep.
    private func wake() {
        if let w = waker {
            waker = nil
            w.resume()
        } else {
            woken = true
        }
    }

    // MARK: words

    nonisolated static func normalized(_ text: String) -> String {
        text.lowercased()
            .folding(options: .diacriticInsensitive, locale: nil)
            .components(separatedBy: CharacterSet.letters.inverted)
            .filter { !$0.isEmpty }.joined(separator: " ")
    }

    /// The text talks about approving something ("tap Allow", "waiting
    /// for your approval").
    static func mentionsApproval(_ text: String) -> Bool {
        let words = Set(normalized(text).split(separator: " ").map(String.init))
        return !words.isDisjoint(with: ["allow", "approve", "approval", "approved", "aprovar", "aprovacao", "permitir"])
    }

    private static func callWords(_ text: String) -> String {
        normalized(text.components(separatedBy: CharacterSet(charactersIn: "'’‘`")).joined())
    }

    private static let callEndFiller =
        "ok|okay|um|uh|well|so|alright|all right|thanks|thank you|thanks a lot|thank you so much|" +
        "thats fine|thats ok|thats okay|its fine(?: that)?|it is fine(?: that)?|please|now|then|" +
        "valeu|obrigado|obrigada|muito obrigado|muito obrigada|por favor|tudo bem(?: que)?|tudo certo|agora|entao"

    private static let callEndCore =
        "end call|hang up|encerrar chamada|desliga|" +
        "(?:(?:lets|we can|you can|can you|could you) )?(?:(?:end|finish|stop|wrap up) (?:the|this) call|hang up)|" +
        "(?:(?:vamos|podemos|pode) )?(?:(?:encerrar|terminar|desligar) a (?:chamada|ligacao)|encerrar|desligar)|" +
        "(?:encerra|desliga)(?: a chamada)?"

    private static let callEndPattern = callPattern(callEndCore)
    private static let ambiguousCallEndEnglish = callPattern("we cant (?:(?:finish|end) (?:the|this) call|hang up)")
    private static let ambiguousCallEndPortuguese = callPattern("nao podemos (?:(?:encerrar|terminar) a chamada|encerrar a ligacao)")

    private static func callPattern(_ core: String) -> String {
        "^(?:(?:\(callEndFiller)) )*(?:\(core))(?: (?:\(callEndFiller)))*$"
    }

    private static func callPhrase(_ text: String) -> String {
        let boundaries = CharacterSet(charactersIn: ",.;:!?—–")
        let clauses = text.components(separatedBy: boundaries).map(callWords).filter { !$0.isEmpty }
        return clauses.drop(while: { $0 == "no" || $0 == "nao" }).joined(separator: " ")
    }

    static func isEndPhrase(_ text: String) -> Bool {
        guard text.rangeOfCharacter(from: .decimalDigits) == nil else { return false }
        return callPhrase(text).range(of: callEndPattern, options: .regularExpression) != nil
    }

    static func callEndClarification(_ text: String) -> String? {
        guard text.rangeOfCharacter(from: .decimalDigits) == nil else { return nil }
        let phrase = callPhrase(text)
        if phrase.range(of: ambiguousCallEndEnglish, options: .regularExpression) != nil {
            return "Did you mean to end the call? Say ‘end the call’ to hang up."
        }
        if phrase.range(of: ambiguousCallEndPortuguese, options: .regularExpression) != nil {
            return "Você quis encerrar a chamada? Diga ‘encerrar a chamada’ para desligar."
        }
        return nil
    }

    /// true allow/approve, false deny, nil anything else. "Allow" is the
    /// word the main session and the prompt use (TN-497). Bare "yes"/"sim" don't
    /// count: too easy to pick up from the room.
    static func decision(_ text: String) -> Bool? {
        guard text.rangeOfCharacter(from: .decimalDigits) == nil else { return nil }
        return switch normalized(text) {
        case "allow", "allowed", "approve", "approved", "permitir", "permitido", "permito", "permite",
             "aprovar", "aprovado", "aprova", "aprovo": true
        case "deny", "denied", "negar", "nega", "negado", "nego": false
        default: nil
        }
    }

    static func isApprovalResponse(_ text: String) -> Bool {
        if decision(text) != nil { return true }
        let normalized = normalized(text)
        if normalized.hasPrefix("approve request ") || normalized.hasPrefix("deny request ") { return true }
        let filler: Set = ["please", "ok", "okay", "um", "uh", "oh", "well", "so", "just", "now", "then",
                           "sure", "thanks", "thank", "you", "por", "favor", "gentileza", "obrigado", "obrigada", "agora"]
        let tokens = normalized.split(separator: " ").map(String.init)
        let words = tokens.filter { !filler.contains($0) }
        if words.isEmpty { return !Set(tokens).isDisjoint(with: ["ok", "okay", "sure", "please", "favor", "gentileza"]) }
        let phrase = words.joined(separator: " ")
        if ["go ahead", "do it", "not", "never mind", "of course", "pode sim", "pode ser", "pode fazer",
            "pode seguir", "pode ir", "pode mandar", "vai em frente", "em frente", "manda ver", "com certeza", "de acordo"].contains(phrase) {
            return true
        }
        let decisions: Set = ["yes", "yeah", "yep", "confirm", "confirmed", "no", "nope", "reject", "decline", "cancel",
                              "sim", "nao", "pode", "claro", "confirmo", "confirma", "confirmar", "aceito", "aceita",
                              "autorizo", "autoriza", "autorizar", "beleza", "certo", "fechado", "recuso", "recusar"]
        let objects: Set = ["all", "them", "it", "both", "everything", "these", "those", "the", "sessions", "close", "and",
                            "stop", "do", "go", "ahead", "channel", "channels", "archive", "delete", "remove", "task",
                            "tasks", "schedule", "schedules", "isso", "ele", "ela", "eles", "elas", "tudo", "todos",
                            "todas", "o", "a", "os", "as", "canal", "canais", "sessao", "sessoes", "tarefa", "tarefas",
                            "fechar", "fecha", "parar", "pare", "cancelar", "arquivar", "excluir", "deletar", "fazer"]
        let cues = words.map { decision($0) != nil || decisions.contains($0) }
        let phrases = zip(words, words.dropFirst()).contains { ["go ahead", "do it"].contains("\($0.0) \($0.1)") }
        return (phrases || cues.contains(true)) && zip(words, cues).allSatisfy { objects.contains($0.0) || $0.1 }
    }
}
