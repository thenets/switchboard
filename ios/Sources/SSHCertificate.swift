import CryptoKit
import Foundation

enum SSHCertificate {
    enum Failure: Error { case invalid }
    static let algorithm = "ssh-ed25519-cert-v01@openssh.com"
    static let ca = "ecdsa-sha2-nistp256"

    private static func number<T: FixedWidthInteger>(_ n: T) -> Data {
        withUnsafeBytes(of: n.bigEndian) { Data($0) }
    }

    private static func field(_ data: Data) -> Data { number(UInt32(data.count)) + data }
    private static func field(_ text: String) -> Data { field(Data(text.utf8)) }

    static func caBlob(_ point: Data) -> Data {
        field(ca) + field("nistp256") + field(point)
    }

    static func fingerprint(_ blob: Data) -> String {
        "SHA256:" + Data(SHA256.hash(data: blob)).base64EncodedString().replacingOccurrences(of: "=", with: "")
    }

    static func keyFingerprint(_ key: Data) -> String {
        fingerprint(field("ssh-ed25519") + field(key))
    }

    // A P-256 signature fits in short-form DER. A canonical positive
    // INTEGER already has exactly the sign padding SSH mpint requires.
    static func signature(_ der: Data) throws -> Data {
        var bytes = der[...]
        guard bytes.popFirst() == 0x30, let length = bytes.popFirst(),
              length < 128, Int(length) == bytes.count else { throw Failure.invalid }
        func integer() throws -> Data {
            guard bytes.popFirst() == 2, let size = bytes.popFirst(), (1...33).contains(size),
                  bytes.count >= Int(size) else { throw Failure.invalid }
            let value = Data(bytes.prefix(Int(size)))
            bytes = bytes.dropFirst(Int(size))
            guard value[0] < 128, value[0] != 0 || (size > 1 && value[1] >= 128) else {
                throw Failure.invalid
            }
            let magnitude = value.drop(while: { $0 == 0 })
            let order: [UInt8] = [
                0xff,0xff,0xff,0xff,0,0,0,0,0xff,0xff,0xff,0xff,0xff,0xff,0xff,0xff,
                0xbc,0xe6,0xfa,0xad,0xa7,0x17,0x9e,0x84,0xf3,0xb9,0xca,0xc2,0xfc,0x63,0x25,0x51
            ]
            guard magnitude.count < 32 || (magnitude.count == 32 && magnitude.lexicographicallyPrecedes(order))
            else { throw Failure.invalid }
            return field(value)
        }
        let pair = try integer() + integer()
        guard bytes.isEmpty else { throw Failure.invalid }
        return field(field(ca) + field(pair))
    }

    static func issue(server: String, serial: UInt64, key: Data, point: Data, start: UInt64,
                      sign: (Data) throws -> Data) throws -> String {
        guard UUID(uuidString: server)?.uuidString.lowercased() == server, serial > 0,
              key.count == 32, start <= UInt64.max - 86400 else { throw Failure.invalid }
        _ = try P256.Signing.PublicKey(x963Representation: point)
        var rng = SystemRandomNumberGenerator()
        let nonce = Data((0..<32).map { _ in UInt8.random(in: .min ... .max, using: &rng) })
        var wire = field(algorithm) + field(nonce) + field(key)
        wire += number(serial) + number(UInt32(1))
        wire += field("sb/\(server)/\(serial)") + field(field("sb-\(server)"))
        wire += number(start) + number(start + 86400)
        wire += field("") + field("") + field("") + field(caBlob(point))
        let der = try sign(wire)
        wire += try signature(der)
        return algorithm + " " + wire.base64EncodedString()
    }
}
