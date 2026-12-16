import XCTest
@testable import Switchboard

// A pairing link names every address of the server (LAN, tailnet, VPN;
// TN-472). The phone tries them all at once, uses the first that answers
// with the pinned key, remembers it, and races them again when it stops
// answering.
final class AddressesTests: XCTestCase {
    let lan = "https://192.168.50.16:7317"
    let tailnet = "https://100.80.0.7:7317"
    let vpn = "https://10.8.0.2:7317"

    func testLinkWithEveryAddress() throws {
        let link = try XCTUnwrap(PairLink("switchboard://pair?code=ABCD2345&pin=P&url=https%3A%2F%2F192.168.50.16%3A7317&url=https%3A%2F%2F100.80.0.7%3A7317"))
        XCTAssertEqual(link.urls, [lan, tailnet])
        XCTAssertEqual(link.url, lan)
        // The link of before: one url.
        let old = try XCTUnwrap(PairLink("switchboard://pair?code=ABCD2345&pin=P&url=https%3A%2F%2F192.168.50.16%3A7317"))
        XCTAssertEqual(old.urls, [lan])
        // One plain-HTTP address refuses the whole link.
        XCTAssertNil(PairLink("switchboard://pair?code=ABCD2345&pin=P&url=https%3A%2F%2F192.168.50.16%3A7317&url=http%3A%2F%2F10.0.0.2%3A7317"))
    }

    /// The pairing the iPhone saved before TN-472 (no `urls`) still loads:
    /// its one address is all it has.
    func testOldPairingStillDecodes() throws {
        let old = #"{"url":"https://192.168.50.16:7317","pin":"P","device":"d1"}"#
        let p = try JSONDecoder().decode(Pairing.self, from: Data(old.utf8))
        XCTAssertEqual(p.addresses, [lan])
        XCTAssertEqual(p.url, lan)
    }

    /// The address that answered last goes first; the others stay.
    func testRememberingAnAddress() {
        let p = Pairing(url: lan, pin: "P", device: "d1", urls: [lan, tailnet, vpn])
        XCTAssertEqual(p.addresses, [lan, tailnet, vpn])
        let q = p.remembering(tailnet)
        XCTAssertEqual(q.url, tailnet)
        XCTAssertEqual(q.addresses, [tailnet, lan, vpn])
        XCTAssertEqual(q.pin, "P")
        XCTAssertEqual(q.device, "d1")
        XCTAssertEqual(p.remembering("https://elsewhere:1"), p, "an address it never had is not taken")
    }

    func testRaceTakesTheFirstToAnswer() async {
        let slow = lan, fast = tailnet
        let got = await Connection.race([slow, fast, vpn]) { base in
            switch base {
            case slow: try? await Task.sleep(for: .milliseconds(400)); return .answered
            case fast: try? await Task.sleep(for: .milliseconds(20)); return .answered
            default: return .unreachable
            }
        }
        XCTAssertEqual(got, .found(fast))
    }

    func testRacePassesOverAnotherKey() async {
        let lan = self.lan, tailnet = self.tailnet
        let got = await Connection.race([lan, tailnet]) { base in
            base == lan ? .otherKey : .answered
        }
        XCTAssertEqual(got, .found(tailnet))
        let none = await Connection.race([lan, tailnet]) { base in
            base == lan ? .otherKey : .unreachable
        }
        XCTAssertEqual(none, .otherKey, "only another key answered: the certificate changed")
        let down = await Connection.race([lan, tailnet]) { _ in .unreachable }
        XCTAssertEqual(down, .unreachable)
    }

    /// A connection moves to the address that answers, and says so (the
    /// app saves it for the next launch).
    func testConnectionMovesToTheAddressThatAnswers() async {
        let picked = Box()
        let lan = self.lan, tailnet = self.tailnet
        let conn = Connection(bases: [lan, tailnet], pin: "P",
                              probe: { base in base == tailnet ? .answered : .unreachable },
                              onPicked: { picked.set($0) })
        XCTAssertEqual(conn.base, lan, "the remembered one first")
        let got = await conn.repick()
        XCTAssertEqual(got, .found(tailnet))
        XCTAssertEqual(conn.base, tailnet)
        XCTAssertEqual(picked.value, tailnet)
    }

    /// Only "can't reach it" errors try the other addresses; a server
    /// that answered (401, 500...) or a cancelled request does not.
    func testWhichErrorsTryAnotherAddress() {
        XCTAssertTrue(Connection.unreachable(URLError(.cannotConnectToHost)))
        XCTAssertTrue(Connection.unreachable(URLError(.timedOut)))
        XCTAssertTrue(Connection.unreachable(URLError(.networkConnectionLost)))
        XCTAssertTrue(Connection.unreachable(URLError(.cannotFindHost)))
        XCTAssertFalse(Connection.unreachable(URLError(.cancelled)))
        XCTAssertFalse(Connection.unreachable(APIError(message: "Server answered 401", unauthorized: true, status: 401)))
    }
}

final class Box: @unchecked Sendable {
    private let lock = NSLock()
    private var v: String?
    func set(_ s: String) { lock.lock(); v = s; lock.unlock() }
    var value: String? { lock.lock(); defer { lock.unlock() }; return v }
}

// A dropped event stream resumes after the last event seen (TN-472).
final class EventsResumeTests: XCTestCase {
    func testEventsPath() {
        XCTAssertEqual(API.eventsPath(after: nil), "/events")
        XCTAssertEqual(API.eventsPath(after: 0), "/events")
        XCTAssertEqual(API.eventsPath(after: 42), "/events?after=42")
    }
}

final class EventFeedTests: XCTestCase {
    func testSecureUpgrade() throws {
        let req = try Connection.eventRequest(base: "https://10.8.0.2:8123", after: 7, token: "synthetic")
        XCTAssertEqual(req.url?.absoluteString, "wss://10.8.0.2:8123/events?after=7")
        XCTAssertEqual(req.value(forHTTPHeaderField: "Authorization"), "Bearer synthetic")
        XCTAssertThrowsError(try Connection.eventRequest(base: "http://example.invalid", after: nil, token: "x"))
    }

    @MainActor
    func testOneReaderForTwoViewsAndResume() async throws {
        let feed = EventFeed()
        let event = try JSONDecoder().decode(ServerEvent.self, from: Data(#"{"seq":42,"type":"speak"}"#.utf8))
        var starts: [Int64?] = []
        let first = feed.subscribe { after, send in
            starts.append(after)
            send(event)
        }
        let second = feed.subscribe { _, _ in XCTFail("second socket") }
        var received: [ServerEvent] = []
        for try await e in first { received.append(e) }
        for try await e in second { received.append(e) }
        XCTAssertEqual(received, [event, event])
        let retry = feed.subscribe { after, _ in starts.append(after) }
        for try await _ in retry {}
        XCTAssertEqual(starts, [nil, 42])
    }
}

@MainActor
final class ServerConnectivityTests: XCTestCase {
    func testLaunchRetryOutageAndRecovery() async {
        let lan = "https://192.168.1.5:7317"
        let tail = "https://100.70.1.1:7317"
        let live = Box()
        let connection = Connection(bases: [lan, tail], pin: "test", probe: { base in
            if base == live.value { return .answered }
            return base == tail ? .timedOut : .unreachable
        })
        let gate = ServerConnectivity()
        await gate.check(connection)
        XCTAssertFalse(gate.opened)
        XCTAssertEqual(gate.failure?.attempts, [lan: .unreachable, tail: .timedOut])
        live.set(tail)
        await gate.check(connection)
        XCTAssertTrue(gate.opened)
        XCTAssertNil(gate.failure)
        XCTAssertEqual(connection.base, tail)
        live.set("")
        await gate.check(connection)
        XCTAssertTrue(gate.opened, "Keep the mounted shell and drafts behind the cover")
        XCTAssertEqual(gate.failure?.result, .unreachable)
        live.set(lan)
        await gate.check(connection)
        XCTAssertNil(gate.failure)
        XCTAssertEqual(connection.base, lan)
    }

    func testRejectedPairingAndDegradedHealth() async {
        XCTAssertEqual(Connection.healthResponse(503, authenticated: true), .answered)
        XCTAssertEqual(Connection.healthResponse(401, authenticated: false), .answered)
        let gate = ServerConnectivity()
        await gate.check(Connection(bases: ["https://server.test"], pin: "test",
                                    probe: { _ in Connection.healthResponse(401, authenticated: true) }))
        XCTAssertFalse(gate.opened)
        XCTAssertEqual(gate.failure?.result, .unauthorized)
    }

    func testNetworkHints() {
        XCTAssertEqual(ServerAddress("https://100.70.1.1:7317").network, "Tailscale")
        XCTAssertEqual(ServerAddress("https://[fd7a:115c:a1e0::7]:7317").network, "Tailscale")
        XCTAssertEqual(ServerAddress("https://192.168.1.2:7317").network, "Local network")
        XCTAssertEqual(ServerAddress("https://server.test:7317").network, "Server")
    }
}
