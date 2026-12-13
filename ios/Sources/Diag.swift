import AVFoundation
import Foundation
import SwiftUI
import UIKit

// Voice diagnostics (docs/diagnostics.md): what voice mode did, event by
// event, so a small voice bug Luiz just hit can be read back from the
// server with `switchboard diag`.
//
// Each event is one JSON line: `t` (ISO time, ms), `mono` (seconds since
// launch), `conv` (the voice conversation, if one is on), `ev` and fields.
// Lines go to a rotating file in the caches folder and to an outbox that is
// posted to the server (POST /diag) every ~10 s, when a conversation ends
// and when the app goes to the background; a failed post is tried again
// later. The `diagnostics` setting (on by default) turns all of it off.
//
// Only metadata: never audio samples, tokens, keys or the pairing link. A
// text is logged as its length and first `headLength` characters.
final class Diag: @unchecked Sendable {
    /// "Diagnostics", on by default.
    static let settingKey = "diagnostics"
    static let headLength = 40
    /// Longest string field kept (anything longer is cut).
    static let maxString = 200

    struct Limits: Sendable {
        var fileBytes = 2_000_000
        /// The current file and the rotated ones.
        var files = 3
        /// Most events waiting to be posted; the oldest go first.
        var outbox = 5000
        /// Most events in one post.
        var batch = 500
        /// A post every this many ticks (of a second).
        var uploadEvery = 10
    }

    static let shared = Diag()

    let dir: URL
    let limits: Limits
    private let defaults: UserDefaults
    private let clock: @Sendable () -> Date
    private let uptime: @Sendable () -> TimeInterval
    private let launch: TimeInterval
    private let lock = NSLock()
    private let io = DispatchQueue(label: "org.thenets.switchboard.diag")
    private let stamp: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()

    // Under lock.
    private var conv: String?
    private var endReason: String?
    private var outbox: [Data] = []
    private var inFlight = 0
    private var uploader: (@Sendable (Data) async throws -> Void)?
    private var failures = 0
    private var marks: [String: TimeInterval] = [:]
    private var sentAt: [String: TimeInterval] = [:]
    private var ticks = 0
    private var size = -1
    // The microphone, while a recognition request (or barge-in's probe) is open.
    private var gateKind: String?
    private var micN = 0, micMin = 1.0, micMax = 0.0, micSum = 0.0
    private var lastBuffer: TimeInterval = 0
    private var stalled = false
    // Speech recognition, per listen.
    private var asrPartials = 0
    private var asrFirst: Int?
    private var timer: DispatchSourceTimer?
    private var observers: [NSObjectProtocol] = []

    init(dir: URL? = nil, defaults: UserDefaults = .standard, limits: Limits = Limits(),
         clock: @escaping @Sendable () -> Date = Date.init,
         uptime: @escaping @Sendable () -> TimeInterval = { ProcessInfo.processInfo.systemUptime }) {
        self.dir = dir ?? FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("diag", isDirectory: true)
        self.defaults = defaults
        self.limits = limits
        self.clock = clock
        self.uptime = uptime
        launch = uptime()
        try? FileManager.default.createDirectory(at: self.dir, withIntermediateDirectories: true)
        // What was still waiting when the app last went away.
        if let saved = try? Data(contentsOf: outboxURL) {
            outbox = saved.split(separator: UInt8(ascii: "\n")).map { Data($0) }
            try? FileManager.default.removeItem(at: outboxURL)
        }
    }

    var enabled: Bool { defaults.object(forKey: Self.settingKey) as? Bool ?? true }

    var fileURL: URL { dir.appendingPathComponent("diag.jsonl") }
    private var outboxURL: URL { dir.appendingPathComponent("outbox.jsonl") }
    private func rotated(_ i: Int) -> URL { dir.appendingPathComponent("diag.\(i).jsonl") }

    // MARK: logging

    /// One event. `text`: logged as its length and first characters.
    func log(_ ev: String, _ fields: [String: any Sendable] = [:], text: String? = nil) {
        guard enabled else { return }
        var obj: [String: Any] = [:]
        for (k, v) in fields { obj[Self.redact(k)] = Self.clean(key: k, v) }
        if let text {
            obj["len"] = text.count
            obj["head"] = Self.redact(String(text.prefix(Self.headLength)))
        }
        let now = uptime()
        lock.lock()
        if ev == "call.end" || ev == "tap.end", endReason == nil, conv != nil {
            endReason = (fields["reason"] as? String) ?? ev
        }
        obj["conv"] = conv
        lock.unlock()
        obj["t"] = stamp.string(from: clock())
        obj["mono"] = (((now - launch) * 1000).rounded()) / 1000
        obj["ev"] = Self.redact(ev)
        guard JSONSerialization.isValidJSONObject(obj),
              let line = try? JSONSerialization.data(withJSONObject: obj, options: [.sortedKeys, .withoutEscapingSlashes])
        else { return }
        lock.lock()
        outbox.append(line)
        if outbox.count > limits.outbox {
            let drop = outbox.count - limits.outbox
            outbox.removeFirst(drop)
            inFlight = max(0, inFlight - drop)
        }
        lock.unlock()
        io.async { self.write(line) }
    }

    /// Values JSON can hold; nil becomes null, anything else its description.
    private static func clean(key: String, _ v: Any) -> Any {
        let k = key.lowercased()
        if ["token", "key", "secret", "password", "authorization", "pin", "link", "pairing", "pair_code"].contains(where: { k == $0 || k.hasSuffix("_" + $0) }) {
            return "[redacted]"
        }
        return value(v)
    }

    private static func value(_ v: Any) -> Any {
        let m = Mirror(reflecting: v)
        if m.displayStyle == .optional {
            guard let inner = m.children.first?.value else { return NSNull() }
            return value(inner)
        }
        switch v {
        case let b as Bool: return b
        case let i as Int: return i
        case let d as Double: return d.isFinite ? (d * 1000).rounded() / 1000 : String(d)
        case let f as Float: return value(Double(f))
        case let s as String: return redact(String(s.prefix(maxString)))
        case let a as [Any]: return a.prefix(50).map { value($0) }
        case let d as [String: Any]: return d.reduce(into: [String: Any]()) { $0[redact($1.key)] = clean(key: $1.key, $1.value) }
        default: return redact(String(String(describing: v).prefix(maxString)))
        }
    }

    /// A pairing link or a token never reaches a log, whatever field it is in.
    static func redact(_ s: String) -> String {
        let lower = s.lowercased()
        if ["switchboard://", "sbt_", "sba_", "sk-ant-", "bearer ", "bearer\t", "-----begin "].contains(where: { lower.contains($0) }) {
            return "[redacted]"
        }
        return s
    }

    private func write(_ line: Data) {
        let fm = FileManager.default
        if size < 0 { size = (try? fm.attributesOfItem(atPath: fileURL.path)[.size] as? Int) ?? 0 }
        if size + line.count + 1 > limits.fileBytes, size > 0 {
            // diag.jsonl → diag.1.jsonl → … ; the oldest goes.
            try? fm.removeItem(at: rotated(limits.files - 1))
            if limits.files > 2 {
                for i in stride(from: limits.files - 2, through: 1, by: -1) {
                    try? fm.moveItem(at: rotated(i), to: rotated(i + 1))
                }
            }
            if limits.files > 1 { try? fm.moveItem(at: fileURL, to: rotated(1)) } else { try? fm.removeItem(at: fileURL) }
            size = 0
        }
        if !fm.fileExists(atPath: fileURL.path) { fm.createFile(atPath: fileURL.path, contents: nil) }
        guard let h = try? FileHandle(forWritingTo: fileURL) else { return }
        defer { try? h.close() }
        _ = try? h.seekToEnd()
        try? h.write(contentsOf: line + Data("\n".utf8))
        size += line.count + 1
    }

    /// Waits until every line logged so far is in the file (tests).
    func drain() { io.sync {} }

    // MARK: conversations

    /// A new voice conversation: every event until `endConversation` carries its id.
    @discardableResult
    func beginConversation(_ fields: [String: any Sendable] = [:]) -> String {
        let id = String(UUID().uuidString.lowercased().replacingOccurrences(of: "-", with: "").prefix(12))
        lock.lock()
        conv = id
        endReason = nil
        marks["phase"] = uptime()
        lock.unlock()
        log("conv.start", fields)
        return id
    }

    /// The conversation ended: why (the first `call.end` or `tap.end`
    /// reason, else `reason`), then a post right away.
    func endConversation(_ reason: String, _ fields: [String: any Sendable] = [:]) {
        lock.lock()
        let open = conv != nil
        let why = endReason ?? reason
        lock.unlock()
        guard open else { return }
        var f = fields
        f["reason"] = why
        log("conv.end", f)
        lock.lock()
        conv = nil
        endReason = nil
        gateKind = nil
        lock.unlock()
        flush()
    }

    var conversation: String? {
        lock.lock(); defer { lock.unlock() }
        return conv
    }

    // MARK: timing

    /// Remembers now under `key`, for `elapsed`.
    func mark(_ key: String) {
        lock.lock(); marks[key] = uptime(); lock.unlock()
    }

    /// Milliseconds since `mark(key)`, or nil.
    func elapsed(_ key: String) -> Int? {
        lock.lock(); defer { lock.unlock() }
        return marks[key].map { Int(((uptime() - $0) * 1000).rounded()) }
    }

    /// The call's phase changed: from what, and how long that lasted.
    func phase(_ to: String, from: String) {
        let ms = elapsed("phase")
        mark("phase")
        log("call.phase", ["to": to, "from": from, "ms": ms])
    }

    /// A turn was sent and became `task`: server events about it get a latency.
    func sent(task: String) {
        lock.lock()
        sentAt[task] = uptime()
        if sentAt.count > 100, let oldest = sentAt.min(by: { $0.value < $1.value })?.key { sentAt[oldest] = nil }
        lock.unlock()
    }

    /// Milliseconds since `task` was sent (nil: not sent from here).
    func sinceSent(_ task: String?) -> Int? {
        guard let task else { return nil }
        lock.lock(); defer { lock.unlock() }
        return sentAt[task].map { Int(((uptime() - $0) * 1000).rounded()) }
    }

    // MARK: the microphone

    /// One buffer's level (0...1), from the audio thread.
    func micBuffer(_ level: Double) {
        lock.lock()
        lastBuffer = uptime()
        if gateKind != nil {
            micN += 1
            micSum += level
            micMin = min(micMin, level)
            micMax = max(micMax, level)
        }
        lock.unlock()
    }

    /// The gate opened for a recognition request ("turn"), barge-in's
    /// probe ("probe"), or closed (nil).
    func gate(_ kind: String?) {
        lock.lock()
        let was = gateKind
        gateKind = kind
        if kind != was { resetMicLocked(); stalled = false; if kind != nil { lastBuffer = max(lastBuffer, uptime()) } }
        lock.unlock()
        if kind != was { log(kind == nil ? "gate.close" : "gate.open", ["kind": kind ?? was]) }
    }

    private func resetMicLocked() {
        micN = 0; micMin = 1; micMax = 0; micSum = 0
    }

    /// Once a second: the microphone's level while the gate is open, or a
    /// stall when no buffer came for over 1.5 s; every `uploadEvery`, a post.
    func tick() {
        lock.lock()
        ticks += 1
        let upload = ticks % max(1, limits.uploadEvery) == 0
        var event: (String, [String: any Sendable])?
        if let kind = gateKind {
            if micN > 0 {
                event = ("mic.level", ["gate": kind, "n": micN, "min": micMin, "max": micMax, "avg": micSum / Double(micN)])
                stalled = false
            } else if !stalled, uptime() - lastBuffer > 1.5 {
                stalled = true
                event = ("mic.stall", ["gate": kind, "ms": Int((uptime() - lastBuffer) * 1000)])
            }
            resetMicLocked()
        }
        lock.unlock()
        if let event { log(event.0, event.1) }
        if upload { flush() }
    }

    // MARK: speech recognition

    func asrStart(_ fields: [String: any Sendable] = [:]) {
        lock.lock(); asrPartials = 0; asrFirst = nil; lock.unlock()
        mark("asr")
        log("asr.start", fields)
    }

    /// A partial result changed the words: counted; the first is logged.
    func asrPartial() {
        let ms = elapsed("asr")
        lock.lock()
        asrPartials += 1
        let first = asrFirst == nil
        if first { asrFirst = ms }
        lock.unlock()
        if first { log("asr.first_partial", ["ms": ms]) }
    }

    /// The listen ended (`call.heard`): how, with the partials' count and timing.
    func heard(_ result: String, _ fields: [String: any Sendable] = [:], text: String? = nil) {
        lock.lock()
        var f = fields
        f["result"] = result
        f["partials"] = asrPartials
        f["first_ms"] = asrFirst
        lock.unlock()
        f["ms"] = elapsed("asr")
        log("call.heard", f, text: text)
    }

    /// An error's domain and code (the message is often vague).
    static func error(_ e: Error, _ extra: [String: any Sendable] = [:]) -> [String: any Sendable] {
        let n = e as NSError
        var f: [String: any Sendable] = ["domain": n.domain, "code": n.code, "error": String(n.localizedDescription.prefix(120))]
        for (k, v) in extra { f[k] = v }
        return f
    }

    // MARK: posting

    /// Where batches go: `configure(api:)` on the phone, a fake in tests.
    func setUploader(_ u: (@Sendable (Data) async throws -> Void)?) {
        lock.lock(); uploader = u; lock.unlock()
    }

    var pending: Int {
        lock.lock(); defer { lock.unlock() }
        return outbox.count
    }

    var uploadFailures: Int {
        lock.lock(); defer { lock.unlock() }
        return failures
    }

    /// Posts the oldest waiting events (one batch), unless a post is under
    /// way, the setting is off, or there is nowhere to post. A failure
    /// keeps them for the next try. `done` runs when it is over.
    func flush(done: (@Sendable () -> Void)? = nil) {
        lock.lock()
        guard enabled, inFlight == 0, !outbox.isEmpty, let uploader else {
            if !enabled { outbox.removeAll() }
            lock.unlock()
            done?()
            return
        }
        let batch = Array(outbox.prefix(limits.batch))
        inFlight = batch.count
        lock.unlock()
        var body = Data(#"{"events":["#.utf8)
        for (i, line) in batch.enumerated() {
            if i > 0 { body.append(UInt8(ascii: ",")) }
            body.append(line)
        }
        body.append(contentsOf: Array("]}".utf8))
        Task.detached {
            var ok = true
            do { try await uploader(body) } catch { ok = false }
            self.uploaded(ok)
            done?()
        }
    }

    private func uploaded(_ ok: Bool) {
        lock.lock()
        if ok {
            outbox.removeFirst(min(inFlight, outbox.count))
            failures = 0
        } else {
            failures += 1
        }
        inFlight = 0
        lock.unlock()
    }

    /// Keeps what is still waiting in a file, for the next launch.
    func saveOutbox() {
        lock.lock()
        let lines = outbox
        lock.unlock()
        io.async {
            if lines.isEmpty { try? FileManager.default.removeItem(at: self.outboxURL); return }
            try? Data(lines.joined(separator: Data("\n".utf8))).write(to: self.outboxURL, options: .atomic)
        }
    }

    /// The once-a-second tick.
    func startTicking() {
        lock.lock(); defer { lock.unlock() }
        guard timer == nil else { return }
        let t = DispatchSource.makeTimerSource(queue: DispatchQueue.global(qos: .utility))
        t.schedule(deadline: .now() + 1, repeating: 1, leeway: .milliseconds(100))
        t.setEventHandler { [weak self] in self?.tick() }
        t.resume()
        timer = t
    }
}

// MARK: - the app's wiring

extension Diag {
    static func log(_ ev: String, _ fields: [String: any Sendable] = [:], text: String? = nil) {
        shared.log(ev, fields, text: text)
    }

    /// The app is on its server: posts go there, the tick runs, and the
    /// system's audio and app events are watched.
    @MainActor static func configure(api: API?) {
        let d = shared
        if let api {
            d.setUploader { body in try await api.postDiag(body) }
        } else {
            d.setUploader(nil)
        }
        d.startTicking()
        d.watchSystem()
        log("app.configured", ["paired": api != nil, "version": Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String])
    }

    @MainActor private func watchSystem() {
        lock.lock()
        let watching = !observers.isEmpty
        lock.unlock()
        guard !watching else { return }
        let nc = NotificationCenter.default
        var obs: [NSObjectProtocol] = []
        obs.append(nc.addObserver(forName: AVAudioSession.routeChangeNotification, object: nil, queue: nil) { note in
            let reason = (note.userInfo?[AVAudioSessionRouteChangeReasonKey] as? UInt)
                .flatMap(AVAudioSession.RouteChangeReason.init).map(Self.name) ?? "unknown"
            let old = note.userInfo?[AVAudioSessionRouteChangePreviousRouteKey] as? AVAudioSessionRouteDescription
            Diag.log("audio.route", ["reason": reason, "old": old.map(Self.route), "new": Self.route(AVAudioSession.sharedInstance().currentRoute)])
        })
        obs.append(nc.addObserver(forName: AVAudioSession.interruptionNotification, object: nil, queue: nil) { note in
            let info = note.userInfo ?? [:]
            let began = (info[AVAudioSessionInterruptionTypeKey] as? UInt) == AVAudioSession.InterruptionType.began.rawValue
            let resume = ((info[AVAudioSessionInterruptionOptionKey] as? UInt) ?? 0) & AVAudioSession.InterruptionOptions.shouldResume.rawValue != 0
            let reason = (info[AVAudioSessionInterruptionReasonKey] as? UInt).map(String.init) ?? "-"
            Diag.log(began ? "audio.interruption.began" : "audio.interruption.ended", ["should_resume": resume, "reason": reason])
        })
        obs.append(nc.addObserver(forName: AVAudioSession.mediaServicesWereResetNotification, object: nil, queue: nil) { _ in
            Diag.log("audio.media_reset")
        })
        obs.append(nc.addObserver(forName: AVAudioSession.mediaServicesWereLostNotification, object: nil, queue: nil) { _ in
            Diag.log("audio.media_lost")
        })
        obs.append(nc.addObserver(forName: .AVAudioEngineConfigurationChange, object: nil, queue: nil) { note in
            let e = note.object as? AVAudioEngine
            Diag.log("audio.engine.config_change", ["running": e?.isRunning])
        })
        obs.append(nc.addObserver(forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main) { _ in
            Diag.log("app.background", ["conversation": Diag.shared.conversation != nil])
            MainActor.assumeIsolated { Diag.shared.flushInBackground() }
        })
        obs.append(nc.addObserver(forName: UIApplication.willEnterForegroundNotification, object: nil, queue: .main) { _ in
            Diag.log("app.foreground")
        })
        obs.append(nc.addObserver(forName: UIApplication.willTerminateNotification, object: nil, queue: .main) { _ in
            Diag.log("app.terminate")
            Diag.shared.saveOutbox()
        })
        lock.lock()
        observers = obs
        lock.unlock()
    }

    /// A post with background time to finish, then what is left goes to disk.
    @MainActor private func flushInBackground() {
        let task = BackgroundTime()
        task.id = UIApplication.shared.beginBackgroundTask(withName: "diagnostics") { task.end() }
        flush { [self] in
            saveOutbox()
            drain()
            Task { @MainActor in task.end() }
        }
    }

    /// "Built-In Speaker", "AirPods Pro (BluetoothA2DPOutput)": inputs → outputs.
    static func route(_ r: AVAudioSessionRouteDescription) -> String {
        let ins = r.inputs.map { "\($0.portName) (\($0.portType.rawValue))" }.joined(separator: ", ")
        let outs = r.outputs.map { "\($0.portName) (\($0.portType.rawValue))" }.joined(separator: ", ")
        return "\(ins.isEmpty ? "-" : ins) → \(outs.isEmpty ? "-" : outs)"
    }

    /// The audio session as it is now.
    static func session() -> [String: any Sendable] {
        let s = AVAudioSession.sharedInstance()
        return ["category": s.category.rawValue, "mode": s.mode.rawValue, "route": route(s.currentRoute),
                "rate": s.sampleRate, "input_available": s.isInputAvailable]
    }

    static func name(_ r: AVAudioSession.RouteChangeReason) -> String {
        switch r {
        case .newDeviceAvailable: "new_device"
        case .oldDeviceUnavailable: "old_device_gone"
        case .categoryChange: "category_change"
        case .override: "override"
        case .wakeFromSleep: "wake"
        case .noSuitableRouteForCategory: "no_suitable_route"
        case .routeConfigurationChange: "config_change"
        default: "unknown(\(r.rawValue))"
        }
    }
}

extension Diag {
    /// How a listen ended, without the words.
    static func kind(_ h: Heard) -> String {
        if case .said = h { return "said" }
        return "\(h)"
    }
}

/// Background time for the last post, ended once.
@MainActor
private final class BackgroundTime {
    var id = UIBackgroundTaskIdentifier.invalid
    func end() {
        guard id != .invalid else { return }
        UIApplication.shared.endBackgroundTask(id)
        id = .invalid
    }
}

/// "Diagnostics", for menus (next to "Interrupt by talking").
struct DiagToggle: View {
    @AppStorage(Diag.settingKey) private var on = true

    var body: some View {
        Toggle(isOn: $on) {
            Text("Diagnostics")
            Text("Send voice events (no audio, no keys) to your server, to troubleshoot.")
        }
        .onChange(of: on) { _, now in
            Diag.shared.log("diag.setting", ["on": now])
        }
    }
}
