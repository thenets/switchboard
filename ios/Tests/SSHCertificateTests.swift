import CryptoKit
import Foundation
#if os(iOS)
import XCTest
@testable import Switchboard
#endif

private func fixture() throws -> String {
    let signer = P256.Signing.PrivateKey()
    var calls = 0
    let line = try SSHCertificate.issue(server: "00112233-4455-4677-8899-aabbccddeeff", serial: 42,
                                        key: Data(0..<32), point: signer.publicKey.x963Representation,
                                        start: 1800000000) { message in
        calls += 1
        return try signer.signature(for: message).derRepresentation
    }
    precondition(calls == 1)
    return line
}

#if os(macOS)
// Run with the encoder alone to regenerate the public interoperability fixture.
@main enum ExportSSHFixture {
    static func main() throws { print(try fixture()) }
}
#else
final class SSHCertificateTests: XCTestCase {
    func testForegroundGate() {
        var gate = SSHOpenGate()
        XCTAssertFalse(gate.open(.inactive))
        XCTAssertTrue(gate.open(.active))
        XCTAssertFalse(gate.open(.active))
        XCTAssertFalse(gate.open(.inactive))
        XCTAssertFalse(gate.open(.active))
        XCTAssertFalse(gate.open(.background))
        XCTAssertFalse(gate.open(.inactive))
        XCTAssertTrue(gate.open(.active))
    }

    func testSoftwareSigner() throws {
        XCTAssertTrue(try fixture().hasPrefix("ssh-ed25519-cert-v01@openssh.com "))
    }

    func testSignPadding() throws {
        let encoded = try SSHCertificate.signature(Data([48,7,2,2,0,128,2,1,127]))
        XCTAssertEqual(Data(encoded.suffix(11)), Data([0,0,0,2,0,128,0,0,0,1,127]))
        let invalid: [[UInt8]] = [
            [48,6,2,1,128,2,1,1], [48,6,2,1,0,2,1,1], [48,7,2,2,0,1,2,1,1],
            [48,6,2,1,1,2,1,1,0], [48,7,2,1,1,2,1,1,0], [48,6,2,1,1,2,1],
            [48,38,2,33,0] + Array(repeating: 255, count: 32) + [2,1,1]
        ]
        for der in invalid {
            XCTAssertThrowsError(try SSHCertificate.signature(Data(der)))
        }
    }
}
#endif
