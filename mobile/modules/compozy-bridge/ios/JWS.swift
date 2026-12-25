import CryptoKit
import Foundation
import Security

/// Encoding helpers for ES256 compact JWS (DPoP proofs, push key attestations).
enum JWS {
  static func base64URL(_ data: Data) -> String {
    data.base64EncodedString()
      .replacingOccurrences(of: "+", with: "-")
      .replacingOccurrences(of: "/", with: "_")
      .replacingOccurrences(of: "=", with: "")
  }

  static func base64URLDecode(_ text: String) -> Data? {
    var value = text.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
    while value.count % 4 != 0 { value += "=" }
    return Data(base64Encoded: value)
  }

  static func sha256(_ data: Data) -> Data {
    Data(SHA256.hash(data: data))
  }

  static func randomToken(bytes count: Int) -> String {
    var bytes = [UInt8](repeating: 0, count: count)
    let status = SecRandomCopyBytes(kSecRandomDefault, count, &bytes)
    precondition(status == errSecSuccess, "SecRandomCopyBytes failed")
    return base64URL(Data(bytes))
  }

  /// Converts an X9.62 uncompressed point (0x04 || X || Y) to a P-256 JWK.
  static func publicJWK(fromX963 point: Data, use: String? = nil) throws -> [String: String] {
    guard point.count == 65, point.first == 0x04 else {
      throw BridgeFailure("signer_invalid", "The device key has an unexpected public key format.")
    }
    var jwk = [
      "kty": "EC",
      "crv": "P-256",
      "x": base64URL(point.subdata(in: 1..<33)),
      "y": base64URL(point.subdata(in: 33..<65)),
    ]
    if let use { jwk["use"] = use }
    return jwk
  }

  /// Converts an ASN.1 DER ECDSA signature to raw r || s (64 bytes).
  static func rawSignature(fromDER der: Data) throws -> Data {
    let bytes = [UInt8](der)
    var index = 0
    func readLength() throws -> Int {
      guard index < bytes.count else { throw invalid() }
      var length = Int(bytes[index]); index += 1
      if length & 0x80 != 0 {
        let count = length & 0x7f
        guard count <= 2, index + count <= bytes.count else { throw invalid() }
        length = 0
        for _ in 0..<count { length = (length << 8) | Int(bytes[index]); index += 1 }
      }
      return length
    }
    func readInteger() throws -> Data {
      guard index < bytes.count, bytes[index] == 0x02 else { throw invalid() }
      index += 1
      let length = try readLength()
      guard index + length <= bytes.count else { throw invalid() }
      var value = Array(bytes[index..<(index + length)]); index += length
      while value.count > 32, value.first == 0 { value.removeFirst() }
      guard value.count <= 32 else { throw invalid() }
      return Data(repeating: 0, count: 32 - value.count) + Data(value)
    }
    guard bytes.first == 0x30 else { throw invalid() }
    index = 1
    _ = try readLength()
    return try readInteger() + readInteger()
  }

  /// Builds `base64url(header).base64url(payload).base64url(r||s)`.
  static func sign(
    header: [String: Any], payload: [String: Any], signer: (Data) throws -> Data
  ) throws -> String {
    let headerData = try JSONSerialization.data(withJSONObject: header, options: [.sortedKeys])
    let payloadData = try JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys])
    let input = base64URL(headerData) + "." + base64URL(payloadData)
    let signature = try signer(sha256(Data(input.utf8)))
    return input + "." + base64URL(signature)
  }

  /// RFC 9449 `htu`: scheme, lower-case host, path; no query or fragment; default port dropped.
  static func proofURL(_ url: URL) -> String {
    var components = URLComponents()
    components.scheme = url.scheme
    components.host = url.host?.lowercased()
    if let port = url.port, !((url.scheme == "https" && port == 443) || (url.scheme == "http" && port == 80)) {
      components.port = port
    }
    components.percentEncodedPath = url.path.isEmpty ? "/" : (URLComponents(url: url, resolvingAgainstBaseURL: false)?.percentEncodedPath ?? url.path)
    return components.string ?? url.absoluteString
  }

  /// Reads the `exp` claim of a JWT without verifying it (expiry scheduling only).
  static func expiry(ofJWT token: String) -> Date? {
    let parts = token.split(separator: ".")
    guard parts.count == 3, let data = base64URLDecode(String(parts[1])),
      let claims = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
      let exp = claims["exp"] as? NSNumber
    else { return nil }
    return Date(timeIntervalSince1970: exp.doubleValue)
  }

  private static func invalid() -> BridgeFailure {
    BridgeFailure("signer_invalid", "The device key returned an invalid signature.")
  }
}
