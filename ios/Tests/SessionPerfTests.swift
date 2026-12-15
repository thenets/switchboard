#if DEBUG
import XCTest
@testable import Switchboard

final class SessionPerfTests: XCTestCase {
    @MainActor
    func testSnapshotReplayPresentationAndCache() throws {
        for profile in SessionPerfFixture.profiles {
            try autoreleasepool { try benchmark(profile) }
        }
    }

    @MainActor
    func testFramedReplayAndLivePublications() async throws {
        for profile in SessionPerfFixture.profiles {
            let fixture = try SessionPerfFixture.load(profile: profile)
            let decoder = JSONDecoder()
            let initial = try decoder.decode(NativeSnapshot.self, from: fixture.initial)
            let snapshot = NativeTranscript(snapshot: try decoder.decode(NativeSnapshot.self, from: fixture.snapshot))
            let final = NativeTranscript(snapshot: try decoder.decode(NativeSnapshot.self, from: fixture.final))
            let replay = try await Self.replayFrames(profile, fixture: fixture)
            let replayBoundaries = replay.map(\.seq)
            let greeting = Data(": connected\n\n".utf8)
            let heartbeat = Data(": ping\n\n".utf8)
            let hint = Data("data: {\"op\":\"snapshot\",\"seq\":\(snapshot.seq)}\n\n".utf8)
            let live = fixture.live.map { Data("data: ".utf8) + $0 + Data("\n\n".utf8) }
            let forced = [greeting] + replay.map(\.wire) + [heartbeat] + live

            let source = NativeTranscriptSync.Source(snapshot: { initial }, stream: { after, forceReplay, consume in
                guard after == initial.seq else { throw NativeSyncError.gap }
                var reader = SessionEventReader()
                for chunk in forceReplay ? forced : [greeting, hint] {
                    for byte in chunk {
                        if let event = try reader.read(byte) { try await consume(event) }
                    }
                }
                try reader.finish()
                throw NativeSyncError.finished
            })
            var sequences: [Int64] = []
            var replayed: NativeTranscript?
            var latest: NativeTranscript?
            let started = ContinuousClock.now
            await NativeTranscriptSync().follow(source, project: { $0 }, publish: { transcript, _ in
                sequences.append(transcript.seq)
                if transcript.seq == snapshot.seq { replayed = transcript }
                latest = transcript
                return true
            }, sleep: { _ in throw NativeSyncError.finished })
            let elapsed = (ContinuousClock.now - started).components
            let milliseconds = Double(elapsed.seconds) * 1_000 + Double(elapsed.attoseconds) / 1e15
            let expected = [initial.seq] + replayBoundaries + Array((snapshot.seq + 1)...final.seq)
            XCTAssertEqual(sequences, expected, profile)
            assertSame(try XCTUnwrap(replayed), snapshot)
            assertSame(try XCTUnwrap(latest), final)
            let wireBytes = greeting.count + hint.count + forced.reduce(0) { $0 + $1.count }
            print("SB_PERF profile=\(profile) phase=framedReplayAndLive ms=\(String(format: "%.3f", milliseconds)) wireBytes=\(wireBytes) replayFrames=\(replay.count) publications=\(sequences.count)")
        }
    }

    private static func replayFrames(_ profile: String, fixture: SessionPerfFixture) async throws -> [ReplayFrame] {
        let transport = try SessionPerfTransport(profile: profile, fixture: fixture)
        let frames = ReplayFrames(after: fixture.initialSeq, head: fixture.snapshotSeq)
        await transport.release(2)
        let path = "/sessions/\(SessionPerfTransport.primary)/stream?after=\(fixture.initialSeq)&batch=1&replay=1"
        do {
            try await transport.readStream(path) { line in try await frames.append(line) }
        } catch NativeSyncError.finished {}
        let result = await frames.values
        XCTAssertEqual(result.last?.seq, fixture.snapshotSeq, profile)
        return result
    }

    private struct ReplayFrame: Sendable {
        let seq: Int64
        let wire: Data
    }

    private actor ReplayFrames {
        struct Batch: Decodable {
            struct Op: Decodable { let seq: Int64 }
            let op: String
            let from: Int64
            let seq: Int64
            let ops: [Op]
        }

        private var cursor: Int64
        private let head: Int64
        private(set) var values: [ReplayFrame] = []

        init(after: Int64, head: Int64) {
            cursor = after
            self.head = head
        }

        func append(_ line: String) throws {
            guard let body = try SessionEventReader.payload(line.utf8) else { throw NativeSyncError.malformed }
            let batch = try JSONDecoder().decode(Batch.self, from: body)
            let wire = Data((line + "\n\n").utf8)
            guard batch.op == "batch", wire.count <= 128 << 10, (1...128).contains(batch.ops.count),
                  batch.from == cursor + 1, batch.seq <= head, batch.from <= batch.seq,
                  batch.seq - batch.from + 1 == Int64(batch.ops.count),
                  batch.ops.map(\.seq) == Array(batch.from...batch.seq)
            else { throw NativeSyncError.malformed }
            values.append(ReplayFrame(seq: batch.seq, wire: wire))
            cursor = batch.seq
            if cursor == head { throw NativeSyncError.finished }
        }
    }

    @MainActor
    private func benchmark(_ profile: String) throws {
        let fixture = try SessionPerfFixture.load(profile: profile)
        let decoder = JSONDecoder()
        let snapshotBytes = fixture.snapshot
        let replayBytes = fixture.ops
        let live = try autoreleasepool { try fixture.live.map { try decoder.decode(NativeOp.self, from: $0) } }
        let initial = try autoreleasepool {
            NativeTranscript(snapshot: try decoder.decode(NativeSnapshot.self, from: fixture.initial))
        }
        let final = try autoreleasepool {
            NativeTranscript(snapshot: try decoder.decode(NativeSnapshot.self, from: fixture.final))
        }
        let messages = fixture.taskMessages(worker: "worker")
        let prefix = "SB_PERF profile=\(profile)"
        let before = SessionPerfStats.footprint()

        let snapshot = try sample(prefix, "snapshotDecode") {
            try decoder.decode(NativeSnapshot.self, from: snapshotBytes)
        }
        let transcript = sample(prefix, "snapshotFold") { NativeTranscript(snapshot: snapshot) }
        let replay = try sample(prefix, "opDecode") {
            try replayBytes.map { try decoder.decode(NativeOp.self, from: $0) }
        }
        var folded = sample(prefix, "catchupFold") {
            var result = initial
            for op in replay { result.apply(op) }
            return result
        }
        assertSame(folded, transcript)
        XCTAssertEqual(replay.first?.seq, initial.seq + 1)
        XCTAssertEqual(replay.last?.seq, transcript.seq)
        for op in live { folded.apply(op) }
        assertSame(folded, final)

        let items = sample(prefix, "itemDecode") { transcript.items }
        XCTAssertEqual(items.map(\.id), transcript.order)
        let rows = sample(prefix, "rows") { NativeRow.build(items) }
        XCTAssertFalse(rows.isEmpty)
        XCTAssertEqual(rows, autoreleasepool { transcript.rows })

        let turns = sample(prefix, "taskTurns") {
            PlanTurn.map(messages, transcripts: ["worker": folded])
        }
        XCTAssertEqual(turns.map(\.id), messages.map(\.id))
        for turn in turns {
            XCTAssertFalse(turn.items.contains { $0.type == "user_message" })
            XCTAssertTrue(turn.items.contains { $0.id == "assistant_text-\(turn.id)" })
        }
        XCTAssertEqual(turns.flatMap(\.items).count, Set(turns.flatMap(\.items).map(\.id)).count)

        let full = NativeCache.Entry(transcript: folded, full: true)
        let tail = NativeCache.Entry(transcript: initial, full: false)
        let entry = sample(prefix, "cacheMerge") { NativeCache.merged(full, tail) }
        XCTAssertEqual(entry, full)
        let retained = SessionPerfStats.footprint()
        print("\(prefix) snapshotBytes=\(snapshotBytes.count) replayBytes=\(replayBytes.reduce(0) { $0 + $1.count }) items=\(items.count) rows=\(rows.count) turns=\(turns.count) footprintBeforeBytes=\(before) footprintAfterBytes=\(retained)")
    }

    private func assertSame(_ actual: NativeTranscript, _ expected: NativeTranscript,
                            file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertEqual(actual.seq, expected.seq, file: file, line: line)
        XCTAssertEqual(actual.order, expected.order, file: file, line: line)
        XCTAssertEqual(actual.state, expected.state, file: file, line: line)
        XCTAssertTrue(actual.raw == expected.raw, "folded items differ from snapshot", file: file, line: line)
    }

    /// Use the same number of warm repetitions for each operation and log the
    /// range as well as the median. No simulator timing assertion.
    private func sample<T>(_ prefix: String, _ phase: String, _ body: () throws -> T) rethrows -> T {
        _ = try autoreleasepool(invoking: body)
        var times: [Double] = []
        var result: T?
        var peakBytes: Int64 = 0
        for _ in 0..<5 {
            result = nil
            result = try autoreleasepool {
                let start = ContinuousClock.now
                let value = try body()
                let elapsed = (ContinuousClock.now - start).components
                times.append(Double(elapsed.seconds) * 1_000 + Double(elapsed.attoseconds) / 1e15)
                peakBytes = max(peakBytes, SessionPerfStats.footprint())
                return value
            }
        }
        let ordered = times.sorted()
        let median = String(format: "%.3f", ordered[2])
        let min = String(format: "%.3f", ordered[0])
        let max = String(format: "%.3f", ordered[4])
        print("\(prefix) phase=\(phase) medianMS=\(median) minMS=\(min) maxMS=\(max) samples=5 peakBytes=\(peakBytes)")
        return result!
    }
}
#endif
