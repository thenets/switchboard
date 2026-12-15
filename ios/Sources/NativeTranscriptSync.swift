import Darwin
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

/// Frame each value in the snapshot's items array before decoding. Keep the
/// JSON envelope so the existing decoder still validates the cursor and state.
struct NativeSnapshotReader {
    private var envelope: [UInt8] = []
    private var item: [UInt8] = []
    private var itemFile: ItemFile?
    private var items: [JSONValue] = []
    private var envelopeBoundary = JSONBoundary()
    private var itemBoundary = JSONBoundary()
    private var readingItems = false
    private var readItems = false
    private var needsItem = false
    private let decoder = JSONDecoder()
    private let bufferBytes: Int

    init(bufferBytes: Int = 1 << 20) {
        precondition(bufferBytes > 0)
        self.bufferBytes = bufferBytes
    }

    mutating func read(_ byte: UInt8) throws {
        if readingItems {
            try readItem(byte)
            return
        }
        if byte == 0x5B, envelopeBoundary.depth == 1, !envelopeBoundary.quoted,
           let colon = envelope.lastIndex(where: { !Self.whitespace($0) }), envelope[colon] == 0x3A,
           envelope[..<colon].reversed().drop(while: Self.whitespace).starts(with: "\"items\"".utf8.reversed()) {
            guard !readItems else { throw NativeSyncError.malformed }
            readingItems = true
        } else {
            try envelopeBoundary.read(byte)
        }
        guard envelope.count < SessionEventReader.maxBytes else { throw NativeSyncError.oversized }
        envelope.append(byte)
    }

    private mutating func readItem(_ byte: UInt8) throws {
        if itemBoundary.depth == 0, !itemBoundary.quoted, byte == 0x2C || byte == 0x5D {
            if !item.isEmpty || itemFile != nil {
                let data = try itemFile?.read(lastChunk: item) ?? Data(item)
                items.append(try decoder.decode(JSONValue.self, from: data))
                item.removeAll(keepingCapacity: true)
                itemFile = nil
            } else if needsItem || byte == 0x2C {
                throw NativeSyncError.malformed
            }
            needsItem = byte == 0x2C
            if !needsItem {
                readingItems = false
                readItems = true
                envelope.append(byte)
            }
            return
        }
        if item.isEmpty, itemFile == nil, Self.whitespace(byte) { return }
        try itemBoundary.read(byte)
        item.append(byte)
        if item.count == bufferBytes {
            if itemFile == nil { itemFile = try ItemFile() }
            try itemFile?.append(item)
            item.removeAll(keepingCapacity: true)
        }
    }

    func finish() throws -> NativeSnapshot {
        guard readItems, !readingItems, envelopeBoundary.depth == 0, !envelopeBoundary.quoted else {
            throw NativeSyncError.interrupted
        }
        var snapshot = try decoder.decode(NativeSnapshot.self, from: Data(envelope))
        snapshot.items = items
        return snapshot
    }

    private static func whitespace(_ byte: UInt8) -> Bool {
        byte == 0x20 || byte == 0x09 || byte == 0x0A || byte == 0x0D
    }

    /// Tool results from older journals can exceed the in-memory record budget.
    private final class ItemFile {
        private let handle: FileHandle

        init() throws {
            let path = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString).path
            let fd = open(path, O_CREAT | O_EXCL | O_RDWR | O_CLOEXEC, 0o600)
            guard fd >= 0 else { throw Self.fileError() }
            // The data stays accessible via the descriptor and is reclaimed
            // even if the app exits during a snapshot.
            guard unlink(path) == 0 else {
                let error = Self.fileError()
                close(fd)
                throw error
            }
            handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        }

        private static func fileError() -> POSIXError {
            POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
        }

        func append(_ bytes: [UInt8]) throws {
            try handle.write(contentsOf: Data(bytes))
        }

        func read(lastChunk: [UInt8]) throws -> Data {
            try append(lastChunk)
            let length = Int(try handle.offset())
            guard let bytes = mmap(nil, length, PROT_READ, MAP_PRIVATE, handle.fileDescriptor, 0), bytes != MAP_FAILED
            else { throw Self.fileError() }
            return Data(bytesNoCopy: bytes, count: length, deallocator: .unmap)
        }
    }

    private struct JSONBoundary {
        var depth = 0
        var quoted = false
        private var escaped = false

        mutating func read(_ byte: UInt8) throws {
            if quoted {
                if escaped { escaped = false }
                else if byte == 0x5C { escaped = true }
                else if byte == 0x22 { quoted = false }
                return
            }
            switch byte {
            case 0x22: quoted = true
            case 0x7B, 0x5B: depth += 1
            case 0x7D, 0x5D:
                guard depth > 0 else { throw NativeSyncError.malformed }
                depth -= 1
            default: break
            }
        }
    }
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
