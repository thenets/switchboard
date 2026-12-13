import XCTest
@testable import Switchboard

// The word list on the phone (docs/vocab.md): a listen never waits for it;
// it starts with the cached list and the new one counts from the next listen.

/// A server whose answers are held until released.
actor HeldVocab: VocabSource {
    private var lists: [String: VocabList] = [:]
    private var waiting: [CheckedContinuation<Void, Never>] = []
    private var held = true
    private(set) var callCount = 0
    private var fail = false

    func set(_ target: VocabTarget, _ list: VocabList) { lists[target.key] = list }
    func failing(_ on: Bool) { fail = on }
    func hold() { held = true }

    func release() {
        held = false
        let w = waiting
        waiting = []
        w.forEach { $0.resume() }
    }

    func vocab(_ target: VocabTarget) async throws -> VocabList {
        callCount += 1
        if held {
            await withCheckedContinuation { waiting.append($0) }
        }
        if fail { throw APIError(message: "offline") }
        return lists[target.key] ?? VocabList(project: "?", version: 0, words: [])
    }
}

@MainActor
final class VocabTests: XCTestCase {
    var defaults: UserDefaults!
    let suite = "VocabTests"

    override func setUp() async throws {
        UserDefaults().removePersistentDomain(forName: suite)
        defaults = UserDefaults(suiteName: suite)
    }

    override func tearDown() async throws {
        UserDefaults().removePersistentDomain(forName: suite)
    }

    let main = VocabTarget.session("m1")
    func list(_ v: Int, _ words: [String], project: String = "main") -> VocabList {
        VocabList(project: project, version: v, words: words)
    }

    // The first listen has nothing cached: it starts at once with no hints,
    // and the download, slow as it is, doesn't hold it.
    func testFirstListenDoesNotWait() async {
        let server = HeldVocab()
        await server.set(main, list(1, ["Tailscale", "opencode"]))
        let cache = VocabCache(defaults: defaults)
        let started = Date()
        let hints = cache.beginListen(main, source: server)
        XCTAssertEqual(hints, [])
        XCTAssertLessThan(Date().timeIntervalSince(started), 0.05)
        // The download is still held; the next listen still uses what it has.
        XCTAssertEqual(cache.beginListen(main), [])
        await server.release()
        await cache.refresh(main)?.value
        XCTAssertEqual(cache.words(for: main), ["Tailscale", "opencode"])
    }

    // A listen in progress keeps the list it started with; the new one is
    // used from the next listen on.
    func testNewListAtTheNextListen() async {
        let server = HeldVocab()
        await server.set(main, list(1, ["Tailscale"]))
        await server.release()
        let cache = VocabCache(defaults: defaults)
        cache.source = server
        await cache.refresh(main)?.value
        XCTAssertEqual(cache.words(for: main), ["Tailscale"])

        await server.hold()
        await server.set(main, list(2, ["Tailscale", "Headscale"]))
        let thisListen = cache.beginListen(main, source: server) // kicks the download
        XCTAssertEqual(thisListen, ["Tailscale"]) // the cached one, at once
        await server.release()
        await cache.refresh(main)?.value
        XCTAssertEqual(thisListen, ["Tailscale"]) // unchanged mid-listen: it's a copy
        XCTAssertEqual(cache.beginListen(main), ["Tailscale", "Headscale"])
    }

    // A failed download keeps the cached list; downloads for one target
    // don't pile up.
    func testFailureKeepsTheListAndDownloadsDontPileUp() async {
        let server = HeldVocab()
        await server.set(main, list(1, ["Forgejo"]))
        await server.release()
        let cache = VocabCache(defaults: defaults)
        cache.source = server
        await cache.refresh(main)?.value

        await server.hold()
        _ = cache.beginListen(main)
        _ = cache.beginListen(main)
        _ = cache.beginListen(main)
        for _ in 0..<100 { if await server.callCount >= 2 { break }; try? await Task.sleep(for: .milliseconds(5)) }
        try? await Task.sleep(for: .milliseconds(30))
        let calls = await server.callCount
        XCTAssertEqual(calls, 2, "one download in flight per target")
        await server.failing(true)
        await server.release()
        await cache.refresh(main)?.value
        XCTAssertEqual(cache.words(for: main), ["Forgejo"])
    }

    // The cache outlives the app: a new start hints with the last list
    // before anything is downloaded.
    func testCachePersists() async {
        let server = HeldVocab()
        await server.set(main, list(3, ["CallAudio"]))
        await server.release()
        let cache = VocabCache(defaults: defaults)
        cache.source = server
        await cache.refresh(main)?.value

        let restarted = VocabCache(defaults: defaults)
        XCTAssertEqual(restarted.beginListen(main), ["CallAudio"])
    }

    // The server's "vocab" event downloads again every target cached under
    // that project, and no other.
    func testChangedEventRefreshesItsProject() async {
        let server = HeldVocab()
        let docs = VocabTarget.channel("c1")
        await server.set(main, list(1, ["Tailscale"]))
        await server.set(docs, list(1, ["SwiftUI"], project: "/p/docs"))
        await server.release()
        let cache = VocabCache(defaults: defaults)
        cache.source = server
        await cache.refresh(main)?.value
        await cache.refresh(docs)?.value
        let before = await server.callCount

        await server.set(docs, list(2, ["SwiftUI", "MicEar"], project: "/p/docs"))
        cache.changed(project: "/p/docs")
        await cache.refresh(docs)?.value
        let after = await server.callCount
        XCTAssertEqual(after, before + 1)
        XCTAssertEqual(cache.words(for: docs), ["SwiftUI", "MicEar"])
        XCTAssertEqual(cache.words(for: main), ["Tailscale"])
    }

    // Never more than the hundred words Apple's hints are good for.
    func testCappedAtAHundred() async {
        let server = HeldVocab()
        await server.set(main, list(1, (0..<150).map { "w\($0)" }))
        await server.release()
        let cache = VocabCache(defaults: defaults)
        cache.source = server
        await cache.refresh(main)?.value
        XCTAssertEqual(cache.beginListen(main).count, 100)
    }
}
