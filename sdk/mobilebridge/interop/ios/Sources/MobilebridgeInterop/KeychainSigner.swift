import Foundation
import Mobilebridge
import Security

/// A Security-framework P-256 signer that follows the production bridge contract:
/// `publicJWK` returns the public JWK and `signES256` returns raw r||s over a SHA-256 digest.
/// The simulator has no Secure Enclave, so the key is a non-permanent software SecKey.
public final class KeychainSigner: NSObject, MobilebridgeSignerProtocol {
    private let privateKey: SecKey
    private let jwk: String

    private init(key: SecKey, jwk: String) {
        privateKey = key
        self.jwk = jwk
    }

    /// NSObject has a non-throwing `init()`, so a throwing one cannot override it.
    public static func generate() throws -> KeychainSigner {
        let attributes: [String: Any] = [
            kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
            kSecAttrKeySizeInBits as String: 256,
        ]
        var error: Unmanaged<CFError>?
        guard let key = SecKeyCreateRandomKey(attributes as CFDictionary, &error) else {
            throw error!.takeRetainedValue() as Error
        }
        guard let publicKey = SecKeyCopyPublicKey(key),
              let point = SecKeyCopyExternalRepresentation(publicKey, &error) as Data? else {
            throw error!.takeRetainedValue() as Error
        }
        return KeychainSigner(key: key, jwk: jwk(point: point))
    }

    public func publicJWK() -> String { jwk }

    public func signES256(_ digest: Data?) throws -> Data {
        var error: Unmanaged<CFError>?
        guard let digest,
              let der = SecKeyCreateSignature(
                  privateKey, .ecdsaSignatureDigestX962SHA256, digest as CFData, &error
              ) as Data? else {
            throw error?.takeRetainedValue() as Error? ?? InteropError.signature
        }
        return try Self.rawSignature(der: der)
    }

    static func jwk(point: Data) -> String {
        let x = point.subdata(in: 1..<33)
        let y = point.subdata(in: 33..<65)
        return #"{"kty":"EC","crv":"P-256","x":"\#(x.base64URL)","y":"\#(y.base64URL)"}"#
    }

    /// Converts an X9.62 DER ECDSA signature to raw r||s with 32-byte halves.
    static func rawSignature(der: Data) throws -> Data {
        let bytes = [UInt8](der)
        var index = 0
        func readInteger() throws -> [UInt8] {
            guard index + 2 <= bytes.count, bytes[index] == 0x02 else { throw InteropError.signature }
            let length = Int(bytes[index + 1])
            index += 2
            guard index + length <= bytes.count else { throw InteropError.signature }
            var value = Array(bytes[index..<index + length])
            index += length
            while value.count > 32, value.first == 0 { value.removeFirst() }
            guard value.count <= 32 else { throw InteropError.signature }
            return [UInt8](repeating: 0, count: 32 - value.count) + value
        }
        guard bytes.count > 2, bytes[0] == 0x30 else { throw InteropError.signature }
        index = bytes[1] & 0x80 == 0 ? 2 : 2 + Int(bytes[1] & 0x7f)
        let r = try readInteger()
        let s = try readInteger()
        return Data(r + s)
    }
}

/// Returns one static fixture grant, like the native cloud GrantSource returns a cloud grant.
public final class StaticGrantSource: NSObject, MobilebridgeGrantSourceProtocol {
    private let grant: String

    public init(grant: String) { self.grant = grant }

    /// gomobile maps `(string, error)` to an error pointer, not to `throws`: the string is not optional.
    public func grant(_ computerID: String?, error: NSErrorPointer) -> String { grant }
}

public enum InteropError: Error {
    case signature
}

extension Data {
    var base64URL: String {
        base64EncodedString()
            .replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
    }
}
