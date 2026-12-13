import Security
import XCTest
@testable import Switchboard

// The phone trusts exactly the server key it paired with (TN-494), and a
// different key is its own state, "the server's certificate changed, pair
// again", not a generic network error.
final class ServerTrustTests: XCTestCase {
    /// A self-signed P-256 certificate made by Go, and its pin computed by Go
    /// the way internal/tlsx does: both sides must agree.
    static let certDER = Data(base64Encoded: "MIIBWTCCAQCgAwIBAgIBATAKBggqhkjOPQQDAjAWMRQwEgYDVQQDEwtzd2l0Y2hib2FyZDAgFw0yNjEyMTMxMTQ2MzVaGA8yMDU2MTIxMzEyNDYzNVowFjEUMBIGA1UEAxMLc3dpdGNoYm9hcmQwWTATBgcqhkjOPQIBBggqhkjOPQMBBwNCAATIsw8TvQocZgAGMMUXowj0SZ/H+LUajm5sUJCMgHSB8P38o2hIXiD0LuC2+MC/qXlJOKz5gCAYggdEep/kZOPVoz0wOzAOBgNVHQ8BAf8EBAMCB4AwEwYDVR0lBAwwCgYIKwYBBQUHAwEwFAYDVR0RBA0wC4IJbG9jYWxob3N0MAoGCCqGSM49BAMCA0cAMEQCICgcfKM/fU/3RebOJpvKCVAX+dy/On1jSRshp/lxj94LAiAXw0oanGHJdHL8Ml1dOseYyLpJvnQdM5WDyS+pu6HjkA==")!
    static let goPin = "RsC1LYsFvWRoGYULj6N22gqvlWPhlBLT5twcNbpnZo4"

    func trust() throws -> SecTrust {
        let cert = try XCTUnwrap(SecCertificateCreateWithData(nil, Self.certDER as CFData))
        var trust: SecTrust?
        XCTAssertEqual(SecTrustCreateWithCertificates(cert, SecPolicyCreateBasicX509(), &trust), errSecSuccess)
        return try XCTUnwrap(trust)
    }

    func testPinMatchesGo() throws {
        XCTAssertTrue(PinCheck.matches(try trust(), pin: Self.goPin))
        XCTAssertFalse(PinCheck.matches(try trust(), pin: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"))
    }

    func testAnotherKeyIsReportedOnce() throws {
        let reports = Counter()
        let check = PinCheck(pin: "not-this-key", onMismatch: { reports.add() })
        XCTAssertFalse(check.evaluate(try trust()))
        XCTAssertTrue(check.mismatched)
        XCTAssertEqual(reports.value, 1)

        let good = PinCheck(pin: Self.goPin, onMismatch: { reports.add() })
        XCTAssertTrue(good.evaluate(try trust()))
        XCTAssertFalse(good.mismatched)
        XCTAssertEqual(reports.value, 1)
    }

    /// A refused key is "the certificate changed"; a request cancelled for
    /// any other reason stays a cancellation (it used to read as a key error).
    func testErrorsSayWhatHappened() {
        let changed = Connection.explain(URLError(.cancelled), keyMismatch: true)
        XCTAssertTrue((changed as? APIError)?.keyChanged == true)
        XCTAssertTrue((changed as? APIError)?.message.contains("certificate changed") == true)
        let cancelled = Connection.explain(URLError(.cancelled), keyMismatch: false)
        XCTAssertEqual((cancelled as? URLError)?.code, .cancelled)
        let offline = Connection.explain(URLError(.notConnectedToInternet), keyMismatch: false)
        XCTAssertEqual((offline as? URLError)?.code, .notConnectedToInternet)
    }

    /// No plain HTTP anywhere: a pairing link or a server address without
    /// https is refused before any request is made.
    func testNoPlainHTTP() async {
        XCTAssertNil(PairLink("switchboard://pair?url=http%3A%2F%2F192.168.1.2%3A7317&pin=x&code=ABCD2345"))
        XCTAssertNotNil(PairLink("switchboard://pair?url=https%3A%2F%2F192.168.1.2%3A7317&pin=x&code=ABCD2345"))
        let conn = Connection(base: "http://127.0.0.1:9", pin: "x")
        do {
            let _: [String: String] = try await conn.call("GET", "/health", token: nil)
            XCTFail("a plain-HTTP call was made")
        } catch {
            XCTAssertTrue("\(error.localizedDescription)".contains("Bad server address"))
        }
    }

    @MainActor
    func testKeyChangedStateAndReset() {
        let t = ServerTrust()
        XCTAssertFalse(t.keyChanged)
        t.report()
        XCTAssertTrue(t.keyChanged)
        t.reset()
        XCTAssertFalse(t.keyChanged)
    }
}

final class Counter: @unchecked Sendable {
    private let lock = NSLock()
    private var n = 0
    func add() { lock.lock(); n += 1; lock.unlock() }
    var value: Int { lock.lock(); defer { lock.unlock() }; return n }
}

/// Against a real test server (never the live one): TEST_RUNNER_SB_TLS_URL
/// and TEST_RUNNER_SB_TLS_PIN, e.g. a `switchboard serve --no-sandbox` on
/// its own state and port. Skipped without them.
final class ServerTrustLiveTests: XCTestCase {
    func testRightKeyConnectsWrongKeyIsKeyChanged() async throws {
        let env = ProcessInfo.processInfo.environment
        guard let url = env["SB_TLS_URL"], let pin = env["SB_TLS_PIN"] else {
            throw XCTSkip("no test server")
        }
        struct Health: Decodable { let ok: Bool? }
        let _: Health = try await Connection(base: url, pin: pin).call("GET", "/health", token: nil)

        await MainActor.run { ServerTrust.shared.reset() }
        do {
            let _: Health = try await Connection(base: url, pin: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA").call("GET", "/health", token: nil)
            XCTFail("connected to a server with another key")
        } catch let e as APIError {
            XCTAssertTrue(e.keyChanged, "\(e)")
        }
        try await Task.sleep(for: .milliseconds(100))
        let changed = await MainActor.run { ServerTrust.shared.keyChanged }
        XCTAssertTrue(changed)
        await MainActor.run { ServerTrust.shared.reset() }
    }
}
