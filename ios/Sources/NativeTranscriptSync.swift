import Foundation

/// Incremental SSE framing with a bound that also permits large legacy ops.
struct SessionEventReader {
    static let maxBytes = 16 << 20
    private var line: [UInt8] = []
    private var event: Data?

    mutating func read(_ byte: UInt8) throws -> Data? {
        if byte != 0x0A {
            guard line.count < Self.maxBytes else { throw NativeSyncError.oversized }
            line.append(byte)
            return nil
        }
        if line.last == 0x0D { line.removeLast() }
        defer { line.removeAll(keepingCapacity: true) }
        if line.isEmpty {
            let finished = event
            event = nil
            return finished
        }
        if let data = try Self.payload(line) {
            if let count = event?.count {
                guard count + data.count + 1 <= Self.maxBytes else { throw NativeSyncError.oversized }
                event?.append(0x0A)
                event?.append(data)
            } else {
                event = data
            }
        }
        return nil
    }

    func finish() throws {
        guard line.isEmpty, event == nil else { throw NativeSyncError.interrupted }
    }

    static func payload(_ line: some Collection<UInt8>) throws -> Data? {
        guard line.count <= maxBytes else { throw NativeSyncError.oversized }
        guard line.starts(with: "data:".utf8) else { return nil }
        let value = line.dropFirst(5)
        return Data(value.first == 0x20 ? value.dropFirst() : value)
    }
}

enum NativeSyncError: Error, Equatable {
    case oversized, interrupted, malformed, gap, staleSnapshot
    case snapshotHint, reset, finished
}

enum NativeStreamEvent: Decodable, Sendable {
    case operations([NativeOp])
    case snapshotHint
    case reset

    enum CodingKeys: CodingKey { case op, seq, from, ops }

    init(from decoder: Decoder) throws {
        let fields = try decoder.container(keyedBy: CodingKeys.self)
        let name = try fields.decode(String.self, forKey: .op)
        let seq = try fields.decode(Int64.self, forKey: .seq)
        switch name {
        case "batch":
            let first = try fields.decode(Int64.self, forKey: .from)
            // Cap the number of operations independently of the byte limit.
            var list = try fields.nestedUnkeyedContainer(forKey: .ops)
            guard first > 0, first <= seq, let count = list.count,
                  count > 0, count <= 128, seq - first == Int64(count - 1)
            else { throw NativeSyncError.malformed }
            var operations: [NativeOp] = []
            operations.reserveCapacity(count)
            for offset in 0..<count {
                let op = try list.decode(NativeOp.self)
                guard op.seq == first + Int64(offset), op.isTranscriptOp else { throw NativeSyncError.malformed }
                operations.append(op)
            }
            self = .operations(operations)
        case "snapshot":
            guard seq > 0 else { throw NativeSyncError.malformed }
            self = .snapshotHint
        case "reset":
            self = .reset
        default:
            let op = try NativeOp(from: decoder)
            guard op.seq > 0, op.isTranscriptOp else { throw NativeSyncError.malformed }
            self = .operations([op])
        }
    }
}

private extension NativeOp {
    var isTranscriptOp: Bool {
        switch op {
        case "add", "done":
            guard let fields = item?.object, let id = fields["id"]?.string, !id.isEmpty,
                  let type = fields["type"]?.string, !type.isEmpty else { return false }
            return true
        case "delta":
            return id?.isEmpty == false && field?.isEmpty == false
        case "update":
            return id?.isEmpty == false
        case "state":
            return session != nil
        case "noop":
            return true
        default:
            return false
        }
    }
}

/// A single backpressured reader owns the cursor and the snapshot. Session
/// metadata polls remain independent of the transcript.
actor NativeTranscriptSync {
    typealias Receiver = @Sendable (Data) async throws -> Void

    struct Source: Sendable {
        var snapshot: @Sendable () async throws -> NativeSnapshot
        var stream: @Sendable (Int64, Bool, Receiver) async throws -> Void
    }

    private var current: NativeTranscript?

    init(full: NativeTranscript? = nil) {
        current = full
    }

    /// Projects once off the main actor, then delivers one value on the main
    /// actor. Returning false stops the reader for a finished plan turn.
    func follow<Display: Sendable>(
        _ source: Source,
        project: @Sendable @escaping (NativeTranscript) async -> Display,
        publish: @MainActor @Sendable @escaping (Display, Bool) -> Bool,
        sleep: @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }
    ) async {
        var refresh = current == nil
        var forceReset = false
        var forceReplay = false
        var failures = 0
        while !Task.isCancelled {
            if refresh {
                do {
                    let snapshot = try await source.snapshot()
                    try Task.checkCancellation()
                    guard snapshot.seq >= 0, forceReset || snapshot.seq >= (current?.seq ?? 0)
                    else { throw NativeSyncError.staleSnapshot }
                    let next = NativeTranscript(snapshot: snapshot)
                    if forceReset || next != current {
                        current = next
                        try await display(next, reset: forceReset, project: project, publish: publish)
                    }
                    refresh = false
                    forceReset = false
                } catch NativeSyncError.finished {
                    return
                } catch {
                    if Task.isCancelled { return }
                    if forceReplay, !forceReset, current != nil {
                        // A hinted refresh can fail or arrive stale. Our cursor
                        // is still valid, so force replay from there instead.
                        refresh = false
                        continue
                    }
                    failures = min(failures + 1, 5)
                    do { try await sleep(Self.delay(failures)) } catch { return }
                    continue
                }
            }
            guard let after = current?.seq, !Task.isCancelled else { return }
            var immediate = false
            do {
                try await source.stream(after, forceReplay) { data in
                    try await self.consume(data, project: project, publish: publish)
                }
            } catch NativeSyncError.finished {
                return
            } catch NativeSyncError.reset {
                refresh = true
                forceReset = true
                forceReplay = false
                immediate = true
            } catch NativeSyncError.snapshotHint {
                refresh = true
                forceReplay = true
                immediate = true
            } catch NativeSyncError.gap, NativeSyncError.malformed, NativeSyncError.oversized, is DecodingError {
                refresh = true
                immediate = true
            } catch {
                // A disconnected or truncated event leaves the last accepted
                // cursor intact. The next stream replays after that cursor.
            }
            if Task.isCancelled { return }
            if current?.seq != after {
                failures = 0
                if !refresh { forceReplay = false }
            }
            failures = min(failures + 1, 5)
            if !immediate || failures > 1 {
                do { try await sleep(Self.delay(failures)) } catch { return }
            }
        }
    }

    private func consume<Display: Sendable>(
        _ data: Data,
        project: @Sendable (NativeTranscript) async -> Display,
        publish: @MainActor @Sendable (Display, Bool) -> Bool
    ) async throws {
        try Task.checkCancellation()
        let event = try JSONDecoder().decode(NativeStreamEvent.self, from: data)
        switch event {
        case .reset: throw NativeSyncError.reset
        case .snapshotHint: throw NativeSyncError.snapshotHint
        case .operations(let ops):
            guard let cursor = current?.seq else { throw NativeSyncError.gap }
            let next = ops.drop(while: { $0.seq <= cursor })
            guard let first = next.first else { return }
            // The envelope already verified the entire frame's sequence range.
            guard first.seq - 1 == cursor else { throw NativeSyncError.gap }
            var added: Set<String> = []
            for op in next {
                switch op.op {
                case "add", "done":
                    if let id = op.item?.object?["id"]?.string { added.insert(id) }
                case "delta", "update":
                    if op.op == "delta", op.append?.isEmpty != false { continue }
                    if op.op == "update", op.patch?.isEmpty != false { continue }
                    guard let id = op.id, current?.raw[id] != nil || added.contains(id)
                    else { throw NativeSyncError.malformed }
                default:
                    break
                }
            }
            for op in next { current?.apply(op) }
            if let current { try await display(current, reset: false, project: project, publish: publish) }
        }
    }

    private func display<Display: Sendable>(
        _ transcript: NativeTranscript,
        reset: Bool,
        project: @Sendable (NativeTranscript) async -> Display,
        publish: @MainActor @Sendable (Display, Bool) -> Bool
    ) async throws {
        let value = await project(transcript)
        try Task.checkCancellation()
        guard await publish(value, reset) else { throw NativeSyncError.finished }
    }

    private static func delay(_ failures: Int) -> Duration {
        .milliseconds(min(2_000, 125 << failures))
    }
}
