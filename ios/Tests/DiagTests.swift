import Foundation
import XCTest
@testable import Switchboard

// Voice diagnostics (Diag.swift, docs/diagnostics.md): the rotating file,
// batched posts and their retry, the setting, and what never reaches a log.
// Each test has its own folder, settings and clock; nothing is posted.

/// A post that records the batches, failing while `failing` is set.
final class FakeUpload: @unchecked Sendable {
    private let lock = NSLock()
    private var _bodies: [Data] = []
    private var _failing = false

    var failing: Bool {
        get { lock.lock(); defer { lock.unlock() }; return _failing }
        set { lock.lock(); _failing = newValue; lock.unlock() }
    }

    var bodies: [Data] { lock.lock(); defer { lock.unlock() }; return _bodies }

    func post(_ body: Data) throws {
        lock.lock(); defer { lock.unlock() }
        if _failing { throw APIError(message: "offline") }
        _bodies.append(body)
    }

    /// The events of every batch posted.
    func events() -> [[String: Any]] {
        bodies.flatMap { body -> [[String: Any]] in
            let obj = try? JSONSerialization.jsonObject(with: body) as? [String: Any]
            return obj?["events"] as? [[String: Any]] ?? []
        }
    }
}

/// A clock the test moves.
final class FakeUptime: @unchecked Sendable {
    private let lock = NSLock()
    private var t: TimeInterval = 100
    var now: TimeInterval { lock.lock(); defer { lock.unlock() }; return t }
    func advance(_ s: TimeInterval) { lock.lock(); t += s; lock.unlock() }
}

final class DiagTests: XCTestCase {
    private var dir: URL!
    private var defaults: UserDefaults!
    private var suite: String!

    override func setUp() {
        dir = FileManager.default.temporaryDirectory.appendingPathComponent("diag-\(UUID().uuidString)")
        suite = "diag-tests-\(UUID().uuidString)"
        defaults = UserDefaults(suiteName: suite)
    }

    override func tearDown() {
        try? FileManager.default.removeItem(at: dir)
        defaults.removePersistentDomain(forName: suite)
    }

    private func make(_ limits: Diag.Limits = Diag.Limits(), uptime: FakeUptime = FakeUptime(),
                      upload: FakeUpload? = nil) -> Diag {
        let d = Diag(dir: dir, defaults: defaults, limits: limits, uptime: { uptime.now })
        if let upload { d.setUploader { try upload.post($0) } }
        return d
    }

    private func lines(_ d: Diag, _ url: URL? = nil) -> [[String: Any]] {
        d.drain()
        guard let data = try? Data(contentsOf: url ?? d.fileURL) else { return [] }
        return data.split(separator: UInt8(ascii: "\n")).compactMap {
            try? JSONSerialization.jsonObject(with: Data($0)) as? [String: Any]
        }
    }

    private func flush(_ d: Diag) {
        let done = expectation(description: "flushed")
        d.flush { done.fulfill() }
        wait(for: [done], timeout: 5)
    }

    func testSecretsStayOutOfFile() throws {
        let d = make()
        d.log("sbt_hidden5", ["nested": ["api_key": "hidden1", "sba_hidden6":"ok"], "sbt_hidden7":"ok", "note": "sba_hidden2.mac",
                       "detail": "-----BEGIN PRIVATE KEY-----hidden3"], text: "sk-ant-hidden4")
        d.drain()
        let file = try String(contentsOf: d.fileURL, encoding: .utf8)
        XCTAssertTrue(file.contains("redacted"))
        XCTAssertFalse(file.contains("hidden"))
    }

    func testEventShape() {
        let up = FakeUptime()
        let d = make(uptime: up)
        up.advance(1.5)
        d.log("call.phase", ["to": "listening", "ms": 412, "gone": Optional<String>.none])
        let e = lines(d).first ?? [:]
        XCTAssertEqual(e["ev"] as? String, "call.phase")
        XCTAssertEqual(e["to"] as? String, "listening")
        XCTAssertEqual(e["ms"] as? Int, 412)
        XCTAssertEqual(e["mono"] as? Double, 1.5)
        XCTAssertTrue(e["gone"] is NSNull)
        XCTAssertNil(e["conv"], "no conversation, no conv")
        let t = e["t"] as? String ?? ""
        XCTAssertNotNil(t.range(of: #"^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$"#, options: .regularExpression), t)
    }

    func testRotation() {
        var limits = Diag.Limits()
        limits.fileBytes = 1000
        limits.files = 3
        let d = make(limits)
        for i in 0..<100 { d.log("e", ["i": i, "pad": String(repeating: "x", count: 50)]) }
        d.drain()
        let fm = FileManager.default
        let rotated = (1...3).map { dir.appendingPathComponent("diag.\($0).jsonl") }
        XCTAssertTrue(fm.fileExists(atPath: d.fileURL.path))
        XCTAssertTrue(fm.fileExists(atPath: rotated[0].path))
        XCTAssertTrue(fm.fileExists(atPath: rotated[1].path))
        XCTAssertFalse(fm.fileExists(atPath: rotated[2].path), "only 3 files are kept")
        for url in [d.fileURL] + rotated.prefix(2) {
            let size = (try? fm.attributesOfItem(atPath: url.path)[.size] as? Int) ?? 0
            XCTAssertLessThanOrEqual(size, 1000, url.lastPathComponent)
        }
        // The newest event is in the current file, older ones in diag.1.
        XCTAssertEqual(lines(d).last?["i"] as? Int, 99)
        let older = lines(d, rotated[0]).last?["i"] as? Int ?? 99
        XCTAssertLessThan(older, lines(d).first?["i"] as? Int ?? 0)
    }

    func testBatchesAndRetry() {
        var limits = Diag.Limits()
        limits.batch = 3
        let upload = FakeUpload()
        let d = make(limits, upload: upload)
        for i in 0..<7 { d.log("e", ["i": i]) }
        XCTAssertEqual(d.pending, 7)

        upload.failing = true
        flush(d)
        XCTAssertEqual(d.pending, 7, "a failed post keeps its events")
        XCTAssertEqual(d.uploadFailures, 1)
        XCTAssertTrue(upload.bodies.isEmpty)

        upload.failing = false
        flush(d)
        flush(d)
        flush(d)
        XCTAssertEqual(d.pending, 0)
        XCTAssertEqual(d.uploadFailures, 0)
        XCTAssertEqual(upload.bodies.count, 3, "batches of at most 3")
        XCTAssertEqual(upload.events().map { $0["i"] as? Int }, [0, 1, 2, 3, 4, 5, 6], "in order, each once")
        flush(d)
        XCTAssertEqual(upload.bodies.count, 3, "nothing to post: no post")
    }

    func testTickPostsEveryTenSeconds() {
        let upload = FakeUpload()
        let d = make(upload: upload)
        d.log("e")
        for _ in 0..<9 { d.tick() }
        XCTAssertTrue(upload.bodies.isEmpty)
        d.tick()
        let posted = expectation(description: "posted")
        Task.detached {
            for _ in 0..<100 where upload.bodies.isEmpty { try? await Task.sleep(for: .milliseconds(20)) }
            posted.fulfill()
        }
        wait(for: [posted], timeout: 5)
        XCTAssertEqual(upload.events().count, 1)
    }

    func testOutboxSurvivesARestart() {
        let d = make()
        d.log("before")
        d.saveOutbox()
        d.drain()
        let again = make(upload: FakeUpload())
        XCTAssertEqual(again.pending, 1)
    }

    func testSettingOff() {
        defaults.set(false, forKey: Diag.settingKey)
        let upload = FakeUpload()
        let d = make(upload: upload)
        d.log("e", ["x": 1])
        d.beginConversation()
        d.tick()
        flush(d)
        XCTAssertTrue(lines(d).isEmpty)
        XCTAssertEqual(d.pending, 0)
        XCTAssertTrue(upload.bodies.isEmpty)

        defaults.set(true, forKey: Diag.settingKey)
        d.log("on again")
        XCTAssertEqual(lines(d).count, 1)
    }

    func testNothingSensitive() {
        let upload = FakeUpload()
        let d = make(upload: upload)
        let reply = String(repeating: "The build is green and the deploy went out. ", count: 10)
        d.log("secrets", ["token": "abc123", "api_key": "k-999", "pairing": "anything",
                          "note": "switchboard://pair?url=https://1.2.3.4&pin=P&code=C",
                          "header": "Bearer sbt_supersecret", "other": "sbt_abc",
                          "long": String(repeating: "y", count: 1000)], text: reply)
        flush(d)
        d.drain()
        let file = String(decoding: (try? Data(contentsOf: d.fileURL)) ?? Data(), as: UTF8.self)
        let posted = String(decoding: upload.bodies.first ?? Data(), as: UTF8.self)
        for out in [file, posted] {
            XCTAssertFalse(out.isEmpty)
            for secret in ["abc123", "k-999", "anything", "switchboard://", "sbt_", "Bearer", "pin=P", "deploy went out. The build"] {
                XCTAssertFalse(out.contains(secret), "\(secret) leaked: \(out)")
            }
        }
        let e = lines(d).first ?? [:]
        XCTAssertEqual(e["len"] as? Int, reply.count)
        XCTAssertEqual(e["head"] as? String, String(reply.prefix(40)))
        XCTAssertEqual((e["long"] as? String)?.count, Diag.maxString)
    }

    func testConversation() {
        let upload = FakeUpload()
        let d = make(upload: upload)
        let id = d.beginConversation(["language": "en-US"])
        d.log("call.end", ["reason": "goodbye"])
        d.log("call.end", ["reason": "later"])
        let ended = expectation(description: "posted at the end")
        d.endConversation("stop", ["lasted_s": 12.5])
        Task.detached {
            for _ in 0..<100 where upload.bodies.isEmpty { try? await Task.sleep(for: .milliseconds(20)) }
            ended.fulfill()
        }
        wait(for: [ended], timeout: 5)
        d.log("after")
        let all = lines(d)
        XCTAssertEqual(all.map { $0["ev"] as? String }, ["conv.start", "call.end", "call.end", "conv.end", "after"])
        XCTAssertEqual(all.prefix(4).map { $0["conv"] as? String }, Array(repeating: id, count: 4))
        XCTAssertNil(all.last?["conv"])
        XCTAssertEqual(all[3]["reason"] as? String, "goodbye", "the first reason given wins")
        XCTAssertEqual(upload.events().count, 4, "the end posts at once")
        d.endConversation("again")
        XCTAssertEqual(lines(d).count, 5, "no conversation, nothing to end")
    }

    func testPhaseAndLatency() {
        let up = FakeUptime()
        let d = make(uptime: up)
        d.beginConversation()
        up.advance(0.25)
        d.phase("listening", from: "connecting")
        d.sent(task: "t1")
        up.advance(1.2)
        XCTAssertEqual(d.sinceSent("t1"), 1200)
        XCTAssertNil(d.sinceSent("t2"))
        let p = lines(d).last ?? [:]
        XCTAssertEqual(p["from"] as? String, "connecting")
        XCTAssertEqual(p["ms"] as? Int, 250)
    }

    func testMicLevelAndStall() {
        let up = FakeUptime()
        let d = make(uptime: up)
        d.beginConversation()
        d.micBuffer(0.9) // gate closed: not counted
        d.gate("turn")
        d.micBuffer(0.2)
        d.micBuffer(0.6)
        d.tick()
        up.advance(1)
        d.tick() // nothing for a second: not yet a stall
        up.advance(1)
        d.tick() // 2 s: a stall, once
        up.advance(1)
        d.tick()
        d.micBuffer(0.4)
        d.tick()
        d.gate(nil)
        d.micBuffer(0.4)
        d.tick()
        let evs = lines(d).filter { ($0["ev"] as? String)?.hasPrefix("mic.") == true }
        XCTAssertEqual(evs.map { $0["ev"] as? String }, ["mic.level", "mic.stall", "mic.level"])
        XCTAssertEqual(evs.first?["n"] as? Int, 2)
        XCTAssertEqual(evs.first?["min"] as? Double, 0.2)
        XCTAssertEqual(evs.first?["max"] as? Double, 0.6)
        XCTAssertEqual(evs.first?["avg"] as? Double, 0.4)
        XCTAssertEqual(evs.first?["gate"] as? String, "turn")
        let gates = lines(d).compactMap { $0["ev"] as? String }.filter { $0.hasPrefix("gate.") }
        XCTAssertEqual(gates, ["gate.open", "gate.close"])
    }

    func testRecognitionSummary() {
        let up = FakeUptime()
        let d = make(uptime: up)
        d.asrStart(["on_device": true])
        up.advance(0.5)
        d.asrPartial()
        up.advance(0.3)
        d.asrPartial()
        d.asrPartial()
        up.advance(1.2)
        d.heard("said", text: "hello there")
        let evs = lines(d)
        XCTAssertEqual(evs.map { $0["ev"] as? String }, ["asr.start", "asr.first_partial", "call.heard"])
        let end = evs.last ?? [:]
        XCTAssertEqual(end["partials"] as? Int, 3)
        XCTAssertEqual(end["first_ms"] as? Int, 500)
        XCTAssertEqual(end["ms"] as? Int, 2000)
        XCTAssertEqual(end["result"] as? String, "said")
        XCTAssertEqual(end["len"] as? Int, 11)
    }

    func testErrorsKeepTheirCode() {
        let d = make()
        d.log("asr.error", Diag.error(NSError(domain: "kAFAssistantErrorDomain", code: 1110)))
        let e = lines(d).first ?? [:]
        XCTAssertEqual(e["domain"] as? String, "kAFAssistantErrorDomain")
        XCTAssertEqual(e["code"] as? Int, 1110)
    }

    func testHeardKindHasNoWords() {
        XCTAssertEqual(Diag.kind(.said("my secret plan")), "said")
        XCTAssertEqual(Diag.kind(.silence), "silence")
    }
}

final class BugReportTests: XCTestCase {
    func testReportWithCallAndTurnEvidence() throws {
        let json = """
        {"id":"b123","source":"server","title":"Worker error","last":"2026-12-15T12:00:00.123456789Z","count":2,
         "timeline":[{"id":"t12","at":"2026-12-15T12:00:00Z","status":"failed","result":"No connection"}],
         "trace":[{"at":"2026-12-15T12:00:00Z","event":"Call connection interrupted"}]}
        """
        let report = try JSONDecoder().decode(SessionBug.self, from: Data(json.utf8))
        XCTAssertEqual(report.timeline?.first?.result, "No connection")
        XCTAssertEqual(report.trace?.count, 1)
        XCTAssertNotEqual(SessionBug.timestamp(report.last), report.last)
    }
}
