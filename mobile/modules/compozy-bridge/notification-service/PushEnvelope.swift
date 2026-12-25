import CryptoKit
import Foundation
import Security

/// The clear text of one notification.
struct PushText {
  let title: String
  let body: String
}

/// Opens the encrypted text of a notification (ADR-004): JWE compact, `ECDH-ES` with `A256GCM`.
/// The computer seals it in `internal/mobilepush/seal.go`. `PushEnvelope.kt` is the Android copy.
///
/// It uses system frameworks only, because the Notification Service Extension links no pod.
enum PushEnvelope {
  /// It carries no detail: a reason could tell something about the text.
  struct Unreadable: Error {}

  private static let algorithm = "A256GCM"

  static func open(_ compact: String, with key: SecKey) throws -> PushText {
    let parts = compact.split(separator: ".", omittingEmptySubsequences: false).map(String.init)
    // Direct key agreement: the encrypted-key part is empty.
    guard parts.count == 5, parts[1].isEmpty,
      let header = decode(parts[0]), let iv = decode(parts[2]),
      let ciphertext = decode(parts[3]), let tag = decode(parts[4]),
      let fields = try JSONSerialization.jsonObject(with: header) as? [String: Any],
      fields["alg"] as? String == "ECDH-ES", fields["enc"] as? String == algorithm,
      let sender = fields["epk"] as? [String: Any]
    else { throw Unreadable() }

    let shared = try agree(key, with: publicKey(sender))
    let box = try AES.GCM.SealedBox(nonce: AES.GCM.Nonce(data: iv), ciphertext: ciphertext, tag: tag)
    let clear = try AES.GCM.open(box, using: contentKey(shared), authenticating: Data(parts[0].utf8))

    guard let payload = try JSONSerialization.jsonObject(with: clear) as? [String: Any],
      payload["v"] as? Int == 1, let title = payload["title"] as? String, !title.isEmpty
    else { throw Unreadable() }
    return PushText(title: title, body: payload["body"] as? String ?? "")
  }

  private static func publicKey(_ jwk: [String: Any]) throws -> SecKey {
    guard jwk["kty"] as? String == "EC", jwk["crv"] as? String == "P-256",
      let x = (jwk["x"] as? String).flatMap(decode), x.count == 32,
      let y = (jwk["y"] as? String).flatMap(decode), y.count == 32
    else { throw Unreadable() }
    let attributes: [String: Any] = [
      kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
      kSecAttrKeyClass as String: kSecAttrKeyClassPublic,
      kSecAttrKeySizeInBits as String: 256,
    ]
    // An X9.62 uncompressed point: 0x04 || X || Y.
    let point = Data([0x04]) + x + y
    guard let key = SecKeyCreateWithData(point as CFData, attributes as CFDictionary, nil) else {
      throw Unreadable()
    }
    return key
  }

  /// The raw ECDH secret. The private key stays in the Secure Enclave.
  private static func agree(_ key: SecKey, with peer: SecKey) throws -> Data {
    let parameters = [String: Any]() as CFDictionary
    guard
      let secret = SecKeyCopyKeyExchangeResult(key, .ecdhKeyExchangeStandard, peer, parameters, nil) as Data?
    else { throw Unreadable() }
    return secret
  }

  /// Concat KDF of RFC 7518 §4.6.2 with empty party data. One SHA-256 round gives the 256 bits.
  private static func contentKey(_ secret: Data) -> SymmetricKey {
    var input = bigEndian(1) + secret
    input += bigEndian(UInt32(algorithm.utf8.count)) + Data(algorithm.utf8)
    input += bigEndian(0) + bigEndian(0) + bigEndian(256)
    return SymmetricKey(data: SHA256.hash(data: input))
  }

  private static func bigEndian(_ value: UInt32) -> Data {
    withUnsafeBytes(of: value.bigEndian) { Data($0) }
  }

  private static func decode(_ text: String) -> Data? {
    var value = text.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
    while value.count % 4 != 0 { value += "=" }
    return Data(base64Encoded: value)
  }
}
