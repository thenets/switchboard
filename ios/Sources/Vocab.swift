import Foundation

/// The recognizer's word list (docs/vocab.md): per project the server ranks
/// code words and the words Luiz says, and the phone gives the top ones to
/// speech recognition as `contextualStrings`.
///
/// The rules here: listening never waits for the list. Each listen starts
/// with the list already cached for its target (even one or two turns old,
/// or none at all), and starts a download in the background; what comes
/// back is used from the next listen on, never in the middle of one. The
/// server's `vocab` event (a list changed) also starts a download.

/// Where the words go: a session (the main session, a worker) or a channel.
struct VocabTarget: Hashable, Sendable {
    let session: String?
    let channel: String?
    var plan: String? = nil

    /// Plans share vocabulary with the channel, but have their own recent turns.
    var recognitionQuery: String {
        guard let plan else { return query }
        return query + "&plan=" + plan
    }

    static func session(_ id: String) -> VocabTarget { VocabTarget(session: id, channel: nil) }
    static func channel(_ id: String) -> VocabTarget { VocabTarget(session: nil, channel: id) }

    /// The cache's key.
    var key: String { channel.map { "c:" + $0 } ?? "s:" + (session ?? "") }
    var query: String {
        if let channel { return "channel=\(channel)" }
        return "session=\(session ?? "")"
    }
}

/// `GET /vocab`: the list as the server ranked it.
struct VocabList: Codable, Sendable, Equatable {
    let project: String
    let version: Int
    let words: [String]
}

/// Where lists come from (the server; a fake in tests).
protocol VocabSource: Sendable {
    func vocab(_ target: VocabTarget) async throws -> VocabList
}

extension API: VocabSource {
    func vocab(_ target: VocabTarget) async throws -> VocabList {
        try await call("GET", "/vocab?\(target.query)")
    }
}

@MainActor
final class VocabCache {
    static let shared = VocabCache()

    /// Apple's hints help for about this many words.
    static let maxWords = 100

    private let defaults: UserDefaults
    private let storeKey: String
    private var lists: [String: VocabList] = [:]
    private var inFlight: [String: Task<Void, Never>] = [:]
    /// Where downloads go; set by whoever starts a listen with a server.
    var source: VocabSource?

    init(defaults: UserDefaults = .standard, storeKey: String = "vocabLists") {
        self.defaults = defaults
        self.storeKey = storeKey
        if let data = defaults.data(forKey: storeKey),
           let saved = try? JSONDecoder().decode([String: VocabList].self, from: data) {
            lists = saved
        }
    }

    /// The cached words for a target, now (empty if none yet).
    func words(for target: VocabTarget) -> [String] {
        Array((lists[target.key]?.words ?? []).prefix(Self.maxWords))
    }

    /// A listen starts: the words to hint with, from the cache at once, and
    /// a download in the background for the next listen.
    func beginListen(_ target: VocabTarget, source: VocabSource? = nil) -> [String] {
        if let source { self.source = source }
        let words = words(for: target)
        refresh(target)
        Diag.log("vocab.listen", ["target": target.key, "words": words.count,
                                  "version": lists[target.key]?.version ?? 0])
        return words
    }

    /// Downloads a target's list in the background (one at a time per
    /// target); a failure keeps the cached one.
    @discardableResult
    func refresh(_ target: VocabTarget) -> Task<Void, Never>? {
        guard let source else { return nil }
        if let running = inFlight[target.key] { return running }
        let task = Task { @MainActor in
            defer { self.inFlight[target.key] = nil }
            do {
                let list = try await source.vocab(target)
                self.store(list, for: target)
            } catch {
                Diag.log("vocab.fetch_failed", Diag.error(error, ["target": target.key]))
            }
        }
        inFlight[target.key] = task
        return task
    }

    /// The server's `vocab` event: the project's list changed. Every
    /// target cached under that project downloads it again.
    func changed(project: String) {
        for (key, list) in lists where list.project == project {
            if let t = Self.target(key) { refresh(t) }
        }
    }

    private func store(_ list: VocabList, for target: VocabTarget) {
        guard lists[target.key] != list else { return }
        lists[target.key] = list
        Diag.log("vocab.updated", ["target": target.key, "version": list.version, "words": list.words.count])
        if let data = try? JSONEncoder().encode(lists) {
            defaults.set(data, forKey: storeKey)
        }
    }

    private static func target(_ key: String) -> VocabTarget? {
        if key.hasPrefix("c:") { return .channel(String(key.dropFirst(2))) }
        if key.hasPrefix("s:") { return .session(String(key.dropFirst(2))) }
        return nil
    }
}
