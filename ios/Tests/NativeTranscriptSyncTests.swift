import XCTest
@testable import Switchboard

@MainActor
final class NativeTranscriptSyncTests: XCTestCase {
    func testLegacyReplayDuplicatesBatchOverlapAndLiveHandoff() async {
        let script = Script(snapshots: [.success(snapshot(1, "A"))], streams: [
            .init([delta(2, "B")]),
            .init([delta(2, "B"), batch(2, 4, [delta(2, "B"), delta(3, "C"), delta(4, "D")])]),
            .init([state(5)], finish: true)
        ])
        let seen = await follow(script)
        XCTAssertEqual(seen.sequences, [1, 2, 4, 5])
        XCTAssertEqual(seen.text, "ABCD")
        XCTAssertEqual(seen.transcripts.last?.state.busy, true)
        let requests = await script.requests
        XCTAssertEqual(requests, [.init(1), .init(2), .init(4)])
        let loads = await script.loads
        XCTAssertEqual(loads, 1)
    }

    func testMalformedAndGappedFramesNeverCommitTheirPrefixes() async {
        let badReference = #"{"op":"delta","seq":3,"id":"missing","field":"text","append":"X"}"#
        let script = Script(snapshots: Array(repeating: .success(snapshot(1, "A")), count: 4), streams: [
            .init([batch(2, 3, [delta(2, "X"), delta(4, "X")])]),
            .init([batch(2, 3, [delta(2, "X"), badReference])]),
            .init([delta(3, "X")]),
            .init([batch(2, 3, [delta(2, "B"), delta(3, "C")])], finish: true)
        ])
        let seen = await follow(script)
        XCTAssertEqual(seen.sequences, [1, 3])
        XCTAssertEqual(seen.text, "ABC")
        let requests = await script.requests
        XCTAssertEqual(requests, Array(repeating: .init(1), count: 4))
        let loads = await script.loads
        XCTAssertEqual(loads, 4)
    }

    func testSnapshotHintUsesActualSnapshotCursorAndResetCanLowerIt() async {
        let script = Script(snapshots: [
            .success(snapshot(1, "A")), .success(snapshot(9, "snap")), .success(snapshot(0, "reset"))
        ], streams: [
            .init([#"{"op":"snapshot","seq":20}"#]),
            .init([delta(10, "!"), #"{"op":"reset","seq":0}"#]),
            .init([delta(1, "!")], finish: true)
        ])
        let seen = await follow(script)
        XCTAssertEqual(seen.sequences, [1, 9, 10, 0, 1])
        XCTAssertEqual(seen.resets, [false, false, false, true, false])
        XCTAssertEqual(seen.text, "reset!")
        let requests = await script.requests
        XCTAssertEqual(requests, [.init(1), .init(9, replay: true), .init(0)])
    }

    func testUnavailableOrStaleHintRefreshForcesReplayFromAcceptedCursor() async {
        for outcome: Result<NativeSnapshot, NativeSyncError> in [.success(snapshot(1, "old")), .failure(.interrupted)] {
            let cached = NativeTranscript(snapshot: snapshot(3, "cached"))
            let script = Script(snapshots: [outcome], streams: [
                .init([#"{"op":"snapshot","seq":9}"#]),
                .init([delta(4, "!")], finish: true)
            ])
            let seen = await follow(script, full: cached)
            XCTAssertEqual(seen.sequences, [4])
            XCTAssertEqual(seen.text, "cached!")
            let requests = await script.requests
            XCTAssertEqual(requests, [.init(3), .init(3, replay: true)])
        }
    }

    func testInterruptedFrameReconnectAndEmptyLegacyPayloads() async {
        let emptyDelta = #"{"op":"delta","seq":2,"id":"text","field":"text"}"#
        let emptyUpdate = #"{"op":"update","seq":3,"id":"text"}"#
        let script = Script(snapshots: [.success(snapshot(1, "A"))], streams: [
            .init([], interrupt: true),
            .init([batch(2, 4, [emptyDelta, emptyUpdate, delta(4, "B")])], finish: true)
        ])
        let seen = await follow(script)
        XCTAssertEqual(seen.sequences, [1, 4])
        XCTAssertEqual(seen.text, "AB")
        let requests = await script.requests
        XCTAssertEqual(requests, [.init(1), .init(1)])
    }

    func testRepeatedDisconnectsUseBoundedBackoffAndConsumerCanStop() async {
        let cached = NativeTranscript(snapshot: snapshot(1, "A"))
        let script = Script(snapshots: [], streams: Array(repeating: .init([], interrupt: true), count: 7)
                            + [.init([delta(2, "B"), delta(3, "C")])])
        let seen = await follow(script, full: cached, stopAt: 2)
        XCTAssertEqual(seen.sequences, [2])
        XCTAssertEqual(seen.text, "AB")
        let requests = await script.requests
        XCTAssertEqual(requests, Array(repeating: .init(1), count: 8))
        let delays = await script.delays
        XCTAssertEqual(delays, [.milliseconds(250), .milliseconds(500), .seconds(1),
                                .seconds(2), .seconds(2), .seconds(2), .seconds(2)])
    }

    func testEventReaderOnlyDeliversCompleteEventsAndBoundsLines() throws {
        let event = batch(2, 3, [delta(2, "B"), delta(3, "C")])
        var reader = SessionEventReader()
        for byte in ": connected\r\n\r\ndata: \(event)\r\n".utf8 {
            XCTAssertNil(try reader.read(byte))
        }
        XCTAssertThrowsError(try reader.finish()) { XCTAssertEqual($0 as? NativeSyncError, .interrupted) }
        XCTAssertNil(try reader.read(0x0D))
        XCTAssertEqual(try reader.read(0x0A), Data(event.utf8))
        XCTAssertNoThrow(try reader.finish())
        let oversized = String(repeating: "A", count: SessionEventReader.maxBytes + 1)
        XCTAssertThrowsError(try SessionEventReader.payload(oversized.utf8)) {
            XCTAssertEqual($0 as? NativeSyncError, .oversized)
        }
    }

    func testSnapshotReaderMatchesLegacyJSONAndRejectsIncompleteSnapshots() throws {
        let json = #"""
        {"state":{"busy":true,"activity":"a string with [ ]"}, "unknown":["items",{"items":[]}],
         "items" : [{"id":"first","type":"assistant_text","text":"braces [}], escaped quote \" and 🚀"},
                    {"id":"second","type":"tool_call","output":{"text":"more, [nested] content"}}],
         "seq":42}
        """#
        let expected = try JSONDecoder().decode(NativeSnapshot.self, from: Data(json.utf8))
        let bytes = Array(json.utf8)
        var reader = NativeSnapshotReader(bufferBytes: 32)
        for byte in bytes.dropLast() { try reader.read(byte) }
        XCTAssertThrowsError(try reader.finish())
        try reader.read(try XCTUnwrap(bytes.last))
        XCTAssertEqual(NativeTranscript(snapshot: try reader.finish()), NativeTranscript(snapshot: expected))

        for malformed in [#"{"seq":0,"items":[{},]}"#, #"{"seq":0,"items":[,{}]}"#,
                          #"{"seq":0,"items":[],"items":[]}"#, #"{"seq":0,"items":[{} {}]}"#] {
            XCTAssertThrowsError(try {
                var reader = NativeSnapshotReader()
                for byte in malformed.utf8 { try reader.read(byte) }
                return try reader.finish()
            }())
        }
    }

    func testStreamedSnapshotsAgainstPinnedHTTPSFixture() async throws {
        let env = ProcessInfo.processInfo.environment
        guard let url = env["SB_SNAPSHOT_FIXTURE_URL"], let pin = env["SB_SNAPSHOT_FIXTURE_PIN"] else {
            throw XCTSkip("Set SB_SNAPSHOT_FIXTURE_URL and SB_SNAPSHOT_FIXTURE_PIN for a local session fixture server.")
        }
        let connection = Connection(base: url, pin: pin)
        let clock = ContinuousClock()
        for profile in ["representative", "stress"] {
            let path = "/snapshots/\(profile)"
            let expected: NativeSnapshot = try await connection.call("GET", path, token: "fixture")
            _ = try await connection.readSnapshot(path, token: "fixture")
            var full: [Duration] = []
            var streamed: [Duration] = []
            for _ in 0..<5 {
                let fullStart = clock.now
                let legacy: NativeSnapshot = try await connection.call("GET", path, token: "fixture")
                full.append(fullStart.duration(to: clock.now))
                let streamedStart = clock.now
                let actual = try await connection.readSnapshot(path, token: "fixture")
                streamed.append(streamedStart.duration(to: clock.now))
                XCTAssertEqual(legacy.seq, expected.seq)
                XCTAssertEqual(actual.seq, expected.seq)
                XCTAssertEqual(actual.state, expected.state)
                XCTAssertEqual(actual.items, expected.items)
            }
            print("SB_SNAPSHOT_HTTPS \(profile) items=\(expected.items.count) whole=\(full.sorted()[2]) streamed=\(streamed.sorted()[2])")
        }
    }

    func testCancellationDiscardsSnapshotThatArrivesAfterTheViewCloses() async {
        let loader = PausedSnapshot()
        let seen = Seen()
        let sync = NativeTranscriptSync()
        let source = NativeTranscriptSync.Source(
            snapshot: { await loader.load() },
            stream: { _, _, _ in XCTFail("cancelled reader opened a stream") }
        )
        let task = Task {
            await sync.follow(source, project: { $0 }, publish: { transcript, _ in
                seen.transcripts.append(transcript)
                return false
            })
        }
        await loader.waitForRequest()
        task.cancel()
        await loader.complete(snapshot(1, "too late"))
        await task.value
        XCTAssertTrue(seen.transcripts.isEmpty)
    }

    func testSessionProjectionReusesUnchangedItemsAndDropsResetRows() async throws {
        let projection = NativeSessionProjection()
        var first = NativeTranscript(snapshot: snapshot(1, "A"))
        let a = await projection.display(first)
        let op = try JSONDecoder().decode(NativeOp.self, from: Data(delta(2, "B").utf8))
        first.apply(op)
        let b = await projection.display(first)
        let reset = NativeTranscript(snapshot: NativeSnapshot(seq: 0, items: [], state: nil))
        let c = await projection.display(reset)
        XCTAssertEqual(a.rows, a.transcript.rows)
        XCTAssertEqual(b.rows, b.transcript.rows)
        XCTAssertTrue(c.rows.isEmpty)
    }

    private func follow(_ script: Script, full: NativeTranscript? = nil, stopAt: Int64? = nil) async -> Seen {
        let seen = Seen()
        let sync = NativeTranscriptSync(full: full)
        await sync.follow(script.source, project: { $0 }, publish: { transcript, reset in
            seen.transcripts.append(transcript)
            seen.resets.append(reset)
            return transcript.seq != stopAt
        }, sleep: { delay in await script.wait(delay) })
        return seen
    }

    private func snapshot(_ seq: Int64, _ text: String) -> NativeSnapshot {
        NativeSnapshot(seq: seq, items: [.object(["id": .string("text"), "type": .string("assistant_text"),
                                                 "text": .string(text)])], state: nil)
    }

    private func delta(_ seq: Int64, _ text: String) -> String {
        #"{"op":"delta","seq":\#(seq),"id":"text","field":"text","append":"\#(text)"}"#
    }

    private func batch(_ first: Int64, _ last: Int64, _ ops: [String]) -> String {
        #"{"op":"batch","from":\#(first),"seq":\#(last),"ops":[\#(ops.joined(separator: ","))]}"#
    }

    private func state(_ seq: Int64) -> String {
        #"{"op":"state","seq":\#(seq),"session":{"busy":true}}"#
    }

    @MainActor
    private final class Seen {
        var transcripts: [NativeTranscript] = []
        var resets: [Bool] = []
        var sequences: [Int64] { transcripts.map(\.seq) }
        var text: String? { transcripts.last?.items.first?.text }
    }

    private actor PausedSnapshot {
        var pending: CheckedContinuation<NativeSnapshot, Never>?
        var requested: CheckedContinuation<Void, Never>?

        func load() async -> NativeSnapshot {
            await withCheckedContinuation { continuation in
                pending = continuation
                requested?.resume()
                requested = nil
            }
        }

        func waitForRequest() async {
            if pending == nil {
                await withCheckedContinuation { requested = $0 }
            }
        }

        func complete(_ snapshot: NativeSnapshot) {
            pending?.resume(returning: snapshot)
            pending = nil
        }
    }

    private actor Script {
        struct Request: Equatable, Sendable {
            var after: Int64
            var replay: Bool

            init(_ after: Int64, replay: Bool = false) {
                self.after = after
                self.replay = replay
            }
        }

        struct Stream: Sendable {
            var frames: [String]
            var finish: Bool
            var interrupt: Bool

            init(_ frames: [String], finish: Bool = false, interrupt: Bool = false) {
                self.frames = frames
                self.finish = finish
                self.interrupt = interrupt
            }
        }

        var requests: [Request] = []
        var loads = 0
        var delays: [Duration] = []
        private var snapshots: [Result<NativeSnapshot, NativeSyncError>]
        private var streams: [Stream]

        init(snapshots: [Result<NativeSnapshot, NativeSyncError>], streams: [Stream]) {
            self.snapshots = snapshots
            self.streams = streams
        }

        nonisolated var source: NativeTranscriptSync.Source {
            NativeTranscriptSync.Source(
                snapshot: { try await self.snapshot() },
                stream: { after, replay, consume in
                    try await self.stream(after, replay: replay, consume: consume)
                }
            )
        }

        private func snapshot() throws -> NativeSnapshot {
            loads += 1
            guard !snapshots.isEmpty else { throw NativeSyncError.finished }
            return try snapshots.removeFirst().get()
        }

        private func stream(_ after: Int64, replay: Bool, consume: NativeTranscriptSync.Receiver) async throws {
            requests.append(Request(after, replay: replay))
            guard !streams.isEmpty else { throw NativeSyncError.finished }
            let stream = streams.removeFirst()
            for frame in stream.frames { try await consume(Data(frame.utf8)) }
            if stream.finish { throw NativeSyncError.finished }
            if stream.interrupt { throw NativeSyncError.interrupted }
        }

        func wait(_ delay: Duration) {
            delays.append(delay)
        }
    }
}
