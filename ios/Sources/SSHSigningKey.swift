import Foundation
import LocalAuthentication
import Security

/// Only a public point leaves the enclave. Key lookup on renewal never
/// creates a replacement when the biometric set changes.
enum SSHSigningKey {
    enum Failure: LocalizedError {
        case unavailable, cancelled
        var errorDescription: String? {
            switch self {
            case .unavailable: "SSH signing key unavailable. Check Face ID or recover the signing CA."
            case .cancelled: "SSH renewal cancelled or signing failed."
            }
        }
    }

    private static func tag(_ pin: String) -> Data { Data("org.thenets.switchboard.ssh.\(pin)".utf8) }

    private static func lookup(_ pin: String, context: LAContext) throws -> SecKey? {
        let query: [CFString: Any] = [
            kSecClass: kSecClassKey, kSecAttrApplicationTag: tag(pin),
            kSecAttrKeyType: kSecAttrKeyTypeECSECPrimeRandom, kSecAttrKeyClass: kSecAttrKeyClassPrivate,
            kSecAttrTokenID: kSecAttrTokenIDSecureEnclave,
            kSecUseAuthenticationContext: context, kSecReturnRef: true
        ]
        var item: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &item)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess, let item else { throw Failure.unavailable }
        return (item as! SecKey)
    }

    private static func point(_ key: SecKey) throws -> Data {
        guard let pub = SecKeyCopyPublicKey(key),
              let bytes = SecKeyCopyExternalRepresentation(pub, nil) else { throw Failure.unavailable }
        return bytes as Data
    }

    static func enroll(pin: String) throws -> Data {
        let context = LAContext()
        context.interactionNotAllowed = true
        if let existing = try lookup(pin, context: context) { return try point(existing) }
        guard let acl = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleWhenUnlockedThisDeviceOnly,
                                                        [.privateKeyUsage, .biometryCurrentSet], nil)
        else { throw Failure.unavailable }
        let attributes: [CFString: Any] = [
            kSecAttrKeyType: kSecAttrKeyTypeECSECPrimeRandom, kSecAttrKeySizeInBits: 256,
            kSecAttrTokenID: kSecAttrTokenIDSecureEnclave,
            kSecPrivateKeyAttrs: [
                kSecAttrIsPermanent: true, kSecAttrApplicationTag: tag(pin), kSecAttrAccessControl: acl
            ] as [CFString: Any]
        ]
        guard let key = SecKeyCreateRandomKey(attributes as CFDictionary, nil) else { throw Failure.unavailable }
        return try point(key)
    }

    @MainActor
    static func authorize(pin: String, expected: Data, context: LAContext, reason: String) async throws -> SecKey {
        context.localizedFallbackTitle = ""
        context.touchIDAuthenticationAllowableReuseDuration = 0
        guard let key = try lookup(pin, context: context), try point(key) == expected,
              let attrs = SecKeyCopyAttributes(key) as? [CFString: Any],
              let acl = attrs[kSecAttrAccessControl] else { throw Failure.unavailable }
        try await context.evaluateAccessControl(acl as! SecAccessControl, operation: .useKeySign,
                                                localizedReason: reason)
        // The same context authorizes exactly this operation. Never let
        // SecKeyCreateSignature bring up a second prompt.
        context.interactionNotAllowed = true
        return key
    }

    static func sign(_ message: Data, with key: SecKey) throws -> Data {
        guard let signature = SecKeyCreateSignature(key, .ecdsaSignatureMessageX962SHA256,
                                                    message as CFData, nil) else { throw Failure.cancelled }
        return signature as Data
    }
}
