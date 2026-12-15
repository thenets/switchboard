#if DEBUG
import Foundation
import os
import SwiftUI
import UIKit

/// Only present in builds made with SB_PERF=1. The wire values come from the
/// Go workload generator, so the app reads the same JSON shapes as the server.
struct SessionPerfFixture: Sendable {
    static let profiles = ["small", "representative", "large", "stress"]

    let initial: Data
    let snapshot: Data
    let ops: [Data]
    let live: [Data]
    let final: Data
    let initialSeq: Int64
    let snapshotSeq: Int64
    let finalSeq: Int64

    private struct Delivery: Sendable {
        let task: String
        let text: String
    }
    private let deliveries: [Delivery]

    static func load(profile: String) throws -> Self {
        guard profiles.contains(profile),
              let url = Bundle.main.url(forResource: profile, withExtension: "json", subdirectory: "SessionPerf")
        else { throw APIError(message: "Missing performance fixture for \(profile). Build with SB_PERF=1.") }
        // Parse the envelope once with system JSON serialization. Leave the
        // Swift model decoder to the path being measured.
        return try autoreleasepool {
            let payload = try JSONSerialization.jsonObject(with: Data(contentsOf: url))
            guard let raw = payload as? [String: Any],
                  let initial = raw["initial"] as? [String: Any],
                  let snapshot = raw["snapshot"] as? [String: Any],
                  let final = raw["final"] as? [String: Any],
                  let initialSeq = initial["seq"] as? Int64,
                  let snapshotSeq = snapshot["seq"] as? Int64,
                  let finalSeq = final["seq"] as? Int64,
                  let ops = raw["ops"] as? [[String: Any]],
                  let live = raw["live"] as? [[String: Any]],
                  let items = final["items"] as? [[String: Any]],
                  snapshotSeq - initialSeq == ops.count, finalSeq - snapshotSeq == live.count
            else { throw APIError(message: "Invalid performance fixture for \(profile).") }
            let deliveries = items.compactMap { item -> Delivery? in
                guard item["type"] as? String == "user_message", let task = item["task"] as? String
                else { return nil }
                return Delivery(task: task, text: item["text"] as? String ?? "")
            }
            func data(_ json: Any) throws -> Data {
                try JSONSerialization.data(withJSONObject: json, options: .withoutEscapingSlashes)
            }
            return try Self(initial: data(initial), snapshot: data(snapshot), ops: ops.map(data),
                            live: live.map(data), final: data(final), initialSeq: initialSeq,
                            snapshotSeq: snapshotSeq, finalSeq: finalSeq, deliveries: deliveries)
        }
    }

    func taskMessages(worker: String) -> [PlanMessage] {
        // A task shares its worker with other deliveries. Include the most
        // recent deliveries and intersperse messages that belong elsewhere.
        let recent = deliveries.suffix(12)
        return recent.enumerated().compactMap { index, delivery in
            guard index.isMultiple(of: 2) || index == recent.count - 1 else { return nil }
            return PlanMessage(id: delivery.task, text: delivery.text,
                               status: delivery.task == recent.last?.task ? "running" : "done",
                               session: worker)
        }
    }
}

/// In-process fixture server for the three ordinary Connection entry points.
/// Any request from this launch stays on this transport, including errors.
actor SessionPerfTransport {
    static let base = "https://session-perf.invalid"
    static let primary = "perf-session"
    static let alternate = "perf-alternate"
    static let worker = "perf-task-worker"
    static let plan = "perf-plan"
    static let cycleSessions = (1...5).map { (id: "perf-cycle-\($0)", title: "Cycle session \($0)") }
    static let cycleMode = ProcessInfo.processInfo.environment["SB_PERF_CYCLES"] == "1"
    private static let pauseCatchup = ProcessInfo.processInfo.environment["SB_PERF_PAUSE_CATCHUP"] == "1"

    static let profile = ProcessInfo.processInfo.environment["SB_PERF_PROFILE"]
    static let result: Result<SessionPerfTransport, Error>? = profile.map { profile in
        Result { try SessionPerfTransport(profile: profile, fixture: SessionPerfFixture.load(profile: profile)) }
    }

    static func forBase(_ base: String) -> SessionPerfTransport? {
        guard base == Self.base, case .success(let transport) = result else { return nil }
        return transport
    }

    private let initial: Data
    private let snapshot: Data
    private let final: Data
    private let sessions: Data
    private let planMessages: Data
    private let initialSeq: Int64
    private let snapshotSeq: Int64
    private let finalSeq: Int64
    private let replay: [String]
    private let live: [String]
    private let useSnapshotHint: Bool

    private var foreground = true
    private var connectionEpoch = 0
    private var stage = 0
    private var missedLive = 0
    private var latest: [String: Int64] = [:]

    init(profile: String, fixture: SessionPerfFixture) throws {
        initial = fixture.initial
        snapshot = fixture.snapshot
        final = fixture.final
        initialSeq = fixture.initialSeq
        snapshotSeq = fixture.snapshotSeq
        finalSeq = fixture.finalSeq
        useSnapshotHint = profile == "representative"
        replay = fixture.ops.map { "data: " + String(decoding: $0, as: UTF8.self) }
        live = fixture.live.map { "data: " + String(decoding: $0, as: UTF8.self) }
        let messages = fixture.taskMessages(worker: Self.worker)
        planMessages = try JSONSerialization.data(withJSONObject: messages.map {
            ["id": $0.id, "session": Self.worker, "text": $0.text, "status": $0.status]
        })
        var rows = [
            ["id": Self.primary, "name": "Performance session"],
            ["id": Self.alternate, "name": "Alternate session"],
            ["id": Self.worker, "name": "Performance task worker"]
        ]
        if Self.cycleMode { rows += Self.cycleSessions.map { ["id": $0.id, "name": $0.title] } }
        sessions = try JSONSerialization.data(withJSONObject: rows.map {
            $0.merging(["status": "idle", "mode": "structured", "agent": "opencode", "dir": "/synthetic"]) { first, _ in first }
        })
    }

    func setForeground(_ value: Bool, background: Bool) {
        if background, stage == 1 {
            missedLive = live.count * 85 / 100
        }
        guard foreground != value else { return }
        foreground = value
        connectionEpoch += 1
    }

    func release(_ next: Int) {
        stage = max(stage, next)
    }

    func readEvents() async throws {
        // Nothing in the synthetic task metadata changes during a run.
        try await Task.sleep(for: .seconds(3600))
    }

    private static let planJSON = #"{"id":"perf-plan","channel":"perf-channel","title":"Performance task","trigger":{"kind":"now"}}"#

    func response(_ method: String, _ path: String) throws -> Data {
        guard method == "GET" else { throw APIError(message: "Unexpected benchmark request \(method) \(path)") }
        let parts = path.split(separator: "?", maxSplits: 1)
        let endpoint = String(parts.first ?? "")
        switch endpoint {
        case "/sessions": return sessions
        case "/tasks", "/channels", "/machines": return Data("[]".utf8)
        case "/plans": return Data(("[\(Self.planJSON)]").utf8)
        case "/plans/perf-plan": return Data(Self.planJSON.utf8)
        case "/plans/perf-plan/messages": return planMessages
        default:
            let id = try sessionID(path, endpoint: "items")
            SessionPerfStats.increment(id, "snapshots")
            switch latest[id, default: initialSeq] {
            case finalSeq: return final
            case snapshotSeq: return snapshot
            default: return initial
            }
        }
    }

    private func sessionID(_ path: String, endpoint: String) throws -> String {
        let segments = path.split(whereSeparator: { $0 == "/" || $0 == "?" })
        guard segments.count >= 3, segments[0] == "sessions", segments[2] == Substring(endpoint)
        else { throw APIError(message: "Unexpected benchmark endpoint \(path)") }
        let id = String(segments[1])
        guard [Self.primary, Self.alternate, Self.worker].contains(id)
              || (Self.cycleMode && Self.cycleSessions.contains { $0.id == id })
        else { throw APIError(message: "Unexpected benchmark session \(id)") }
        return id
    }

    func readStream(_ path: String, consume: @Sendable (String) async throws -> Void) async throws {
        let id = try sessionID(path, endpoint: "stream")
        let query = URLComponents(string: path)?.queryItems ?? []
        let after = Int64(query.first { $0.name == "after" }?.value ?? "") ?? 0
        let batch = query.contains { $0.name == "batch" && $0.value == "1" }
            && ProcessInfo.processInfo.environment["SB_PERF_LEGACY"] != "1"
        let forceReplay = query.contains { $0.name == "replay" && $0.value == "1" }
        SessionPerfStats.increment(id, "connections")
        SessionPerfStats.maximum(id, "afterSeq", value: after)
        guard foreground else { throw URLError(.networkConnectionLost) }
        let epoch = connectionEpoch
        var cursor = max(after, initialSeq)
        if batch, !forceReplay, useSnapshotHint, snapshotSeq - cursor > 32 {
            latest[id] = max(latest[id, default: 0], snapshotSeq)
            SessionPerfStats.increment(id, "snapshotHints")
            try await consume(#"data: {"op":"snapshot","seq":\#(snapshotSeq)}"#)
            return
        }
        if cursor < snapshotSeq {
            let lines = replay.dropFirst(Int(cursor - initialSeq))
            try await sendReplay(lines, after: cursor, batch: batch, epoch: epoch,
                                 pause: Self.pauseCatchup ? id : nil, consume: consume)
            cursor = snapshotSeq
        }
        if cursor >= snapshotSeq { latest[id] = max(latest[id, default: 0], snapshotSeq) }
        let missedUntil = snapshotSeq + Int64(missedLive)
        if cursor < missedUntil {
            let lines = live[Int(cursor - snapshotSeq)..<missedLive]
            try await sendReplay(lines, after: cursor, batch: batch, epoch: epoch, consume: consume)
            SessionPerfStats.increment(id, "offlineReplayOps", by: Int64(lines.count))
            cursor = missedUntil
        }
        while foreground, connectionEpoch == epoch, !Task.isCancelled {
            let next = Int(cursor - snapshotSeq)
            let limit = stage == 2 ? live.count : stage == 1 ? live.count * 7 / 10 : 0
            if next >= 0 && next < limit {
                try await consume(live[next])
                cursor += 1
                if cursor == finalSeq { latest[id] = finalSeq }
                try await Task.sleep(for: .milliseconds(32))
            } else {
                try await Task.sleep(for: .milliseconds(30))
            }
        }
        throw URLError(.networkConnectionLost)
    }

    private func sendReplay(_ lines: ArraySlice<String>, after: Int64, batch: Bool, epoch: Int, pause: String? = nil,
                            consume: @Sendable (String) async throws -> Void) async throws {
        let batch = batch && lines.count > 32
        var index = lines.startIndex
        var cursor = after
        while index < lines.endIndex {
            try Task.checkCancellation()
            guard foreground, connectionEpoch == epoch else { throw URLError(.networkConnectionLost) }
            var upper = index + 1
            let firstBytes = lines[index].utf8.count + 64
            var bytes = firstBytes
            if batch {
                while upper < lines.endIndex, upper - index < 128 {
                    bytes += lines[upper].utf8.count
                    guard bytes <= 128 * 1024 else { break }
                    upper += 1
                }
            }
            let slice = lines[index..<upper]
            try await consume(frame(slice, after: cursor, batch: batch && firstBytes <= 128 * 1024))
            cursor += Int64(slice.count)
            index = upper
            if let pause, stage == 0, index < lines.endIndex {
                SessionPerfStats.increment(pause, "catchupPaused")
                while stage == 0, foreground, connectionEpoch == epoch {
                    try await Task.sleep(for: .milliseconds(30))
                }
            }
        }
    }

    private func frame(_ lines: ArraySlice<String>, after: Int64, batch: Bool) -> String {
        if !batch { return lines[lines.startIndex] }
        let ops = lines.map { String($0.dropFirst("data: ".count)) }.joined(separator: ",")
        return #"data: {"op":"batch","from":\#(after + 1),"seq":\#(after + Int64(lines.count)),"ops":[\#(ops)]}"#
    }
}

enum SessionPerfStats {
    struct State: Sendable {
        var numbers: [String: Int64] = [:]
    }

    private static let state = OSAllocatedUnfairLock(initialState: State())
    static var enabled: Bool { SessionPerfTransport.profile != nil }

    static func increment(_ scope: String, _ key: String, by amount: Int64 = 1) {
        guard enabled else { return }
        state.withLock { $0.numbers["\(scope).\(key)", default: 0] += amount }
    }

    static func publish(_ scope: String, _ seq: Int64, kind: String = "publications") {
        guard enabled else { return }
        state.withLock {
            $0.numbers["\(scope).\(kind)", default: 0] += 1
            $0.numbers["\(scope).\(kind)Seq"] = seq
        }
    }

    static func maximum(_ scope: String, _ key: String, value: Int64) {
        guard enabled else { return }
        state.withLock { $0.numbers["\(scope).\(key)"] = max($0.numbers["\(scope).\(key)", default: 0], value) }
    }

    static func footprint() -> Int64 {
        var info = task_vm_info_data_t()
        var count = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.size / MemoryLayout<integer_t>.size)
        let status = withUnsafeMutablePointer(to: &info) {
            $0.withMemoryRebound(to: integer_t.self, capacity: Int(count)) {
                task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &count)
            }
        }
        return status == KERN_SUCCESS ? Int64(info.phys_footprint) : 0
    }

    static func report() -> String {
        let bytes = footprint()
        maximum("ui", "peakBytes", value: bytes)
        var result = state.withLock { $0.numbers }
        result["ui.bytes"] = bytes
        return result.keys.sorted().map { "\($0)=\(result[$0, default: 0])" }.joined(separator: " ")
    }
}

/// Measures display-link gaps while the benchmark is active. A long gap is
/// a main-run-loop frame delay, including any delay from running on a simulator.
@MainActor
private final class SessionPerfFrames: NSObject {
    private var link: CADisplayLink?
    private var previous: CFTimeInterval = 0
    private var lastMemorySample: CFTimeInterval = 0

    func setActive(_ active: Bool) {
        if active, link == nil {
            let link = CADisplayLink(target: self, selector: #selector(frame(_:)))
            link.preferredFrameRateRange = CAFrameRateRange(minimum: 60, maximum: 60, preferred: 60)
            link.add(to: .main, forMode: .common)
            self.link = link
        } else if !active {
            link?.invalidate()
            link = nil
            previous = 0
        }
    }

    @objc private func frame(_ link: CADisplayLink) {
        let elapsed = link.timestamp - previous
        SessionPerfStats.increment("ui", "frames")
        if previous > 0 {
            let frame = 1.0 / 60
            SessionPerfStats.maximum("ui", "maxFrameGapUS", value: Int64(elapsed * 1_000_000))
            if elapsed > frame * 1.5 {
                SessionPerfStats.increment("ui", "hitches")
                SessionPerfStats.increment("ui", "hitchUS", by: Int64((elapsed - frame) * 1_000_000))
            }
        }
        if link.timestamp - lastMemorySample > 0.25 {
            lastMemorySample = link.timestamp
            SessionPerfStats.maximum("ui", "peakBytes", value: SessionPerfStats.footprint())
        }
        previous = link.timestamp
    }
}

/// Launches the production pages in a navigation stack with controls for the
/// fixture server. The controls reserve space and issue no app requests.
struct SessionPerfHome: View {
    private enum Destination: Hashable {
        case primary, alternate, task, cycle(String)
    }

    let profile: String
    @State private var voice = VoiceMode()
    @State private var frames = SessionPerfFrames()
    @Environment(\.scenePhase) private var phase

    private let api = API(conn: Connection(base: SessionPerfTransport.base, pin: "perf"), token: "perf")

    var body: some View {
        if case .success(let transport) = SessionPerfTransport.result {
            NavigationStack {
                VStack(spacing: 22) {
                    NavigationLink("Performance session", value: Destination.primary)
                    NavigationLink("Alternate session", value: Destination.alternate)
                    NavigationLink("Performance task", value: Destination.task)
                    if SessionPerfTransport.cycleMode {
                        ForEach(SessionPerfTransport.cycleSessions, id: \.id) { session in
                            NavigationLink(session.title, value: Destination.cycle(session.id))
                        }
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Theme.bg)
                .toolbar(.hidden, for: .navigationBar)
                .navigationDestination(for: Destination.self) { destination in
                    switch destination {
                    case .primary:
                        SessionPage(api: api, sessionID: SessionPerfTransport.primary)
                    case .alternate:
                        SessionPage(api: api, sessionID: SessionPerfTransport.alternate)
                    case .task:
                        TaskPage(api: api, planID: SessionPerfTransport.plan)
                    case .cycle(let id):
                        SessionPage(api: api, sessionID: id)
                    }
                }
            }
            .environment(voice)
            .preferredColorScheme(.dark)
            .safeAreaInset(edge: .top, spacing: 0) { SessionPerfControls(transport: transport, profile: profile) }
            .onChange(of: phase, initial: true) { _, phase in
                frames.setActive(phase == .active)
                Task { await transport.setForeground(phase == .active, background: phase == .background) }
            }
            .onDisappear { frames.setActive(false) }
        } else {
            Text("Performance fixture unavailable for \(profile).")
        }
    }
}

private struct SessionPerfControls: View {
    let transport: SessionPerfTransport
    let profile: String
    @State private var report = ""

    var body: some View {
        HStack(spacing: 24) {
            Button("Stream 1") { Task { await transport.release(1) } }
            Button("Stream 2") { Task { await transport.release(2) } }
            Button("Sample") { report = SessionPerfStats.report() }
            Button("Hide keyboard", systemImage: "keyboard.chevron.compact.down") {
                UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
            }
            .labelStyle(.iconOnly)
            Text(profile)
                .accessibilityIdentifier("perfStats")
                .accessibilityValue(report)
        }
        .font(.caption)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity)
        .background(.black)
    }
}
#endif
