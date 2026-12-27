import Foundation
import LocalAuthentication
import Mobilebridge
import Security

/// P-256 keys that never leave the phone. On a device they live in the Secure Enclave. The iOS
/// simulator has no Secure Enclave, so simulator builds (CI E2E) use a permanent software key.
enum HardwareKey {
  /// By default the key signs without a person: background re-mints and the NSE must use it while
  /// the phone is locked. `ApprovalKey` gives its own access rule and a label for all its keys.
  static func create(
    tag: String, accessGroup: String?, label: String? = nil,
    accessible: CFString = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
    flags: SecAccessControlCreateFlags = .privateKeyUsage
  ) throws -> SecKey {
    var privateAttributes: [String: Any] = [
      kSecAttrIsPermanent as String: true,
      kSecAttrApplicationTag as String: Data(tag.utf8),
    ]
    if let label { privateAttributes[kSecAttrLabel as String] = label }
    if let accessGroup { privateAttributes[kSecAttrAccessGroup as String] = accessGroup }
    var attributes: [String: Any] = [
      kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
      kSecAttrKeySizeInBits as String: 256,
    ]
    #if targetEnvironment(simulator)
      privateAttributes[kSecAttrAccessible as String] = accessible
    #else
      guard let access = SecAccessControlCreateWithFlags(nil, accessible, flags, nil) else {
        throw BridgeFailure("signer_invalid", "Can't create the key access policy.")
      }
      privateAttributes[kSecAttrAccessControl as String] = access
      attributes[kSecAttrTokenID as String] = kSecAttrTokenIDSecureEnclave
    #endif
    attributes[kSecPrivateKeyAttrs as String] = privateAttributes
    var error: Unmanaged<CFError>?
    guard let key = SecKeyCreateRandomKey(attributes as CFDictionary, &error) else {
      let reason = error?.takeRetainedValue().localizedDescription ?? "unknown error"
      throw BridgeFailure("signer_invalid", "Can't create a hardware key: \(reason)")
    }
    return key
  }

  /// Returns nil only when the key does not exist. See `Keychain.read`.
  /// `context` carries a finished system check to a key that needs one.
  static func load(tag: String, accessGroup: String?, context: LAContext? = nil) throws -> SecKey? {
    var query: [String: Any] = [
      kSecClass as String: kSecClassKey,
      kSecAttrApplicationTag as String: Data(tag.utf8),
      kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
      kSecReturnRef as String: true,
    ]
    if let accessGroup { query[kSecAttrAccessGroup as String] = accessGroup }
    if let context { query[kSecUseAuthenticationContext as String] = context }
    var result: AnyObject?
    let status = SecItemCopyMatching(query as CFDictionary, &result)
    if status == errSecItemNotFound { return nil }
    guard status == errSecSuccess, let result else { throw Keychain.failure(status) }
    return (result as! SecKey)  // swiftlint:disable:this force_cast
  }

  static func delete(tag: String, accessGroup: String?) {
    var query: [String: Any] = [
      kSecClass as String: kSecClassKey,
      kSecAttrApplicationTag as String: Data(tag.utf8),
    ]
    if let accessGroup { query[kSecAttrAccessGroup as String] = accessGroup }
    SecItemDelete(query as CFDictionary)
  }

  static func publicPoint(_ key: SecKey) throws -> Data {
    guard let publicKey = SecKeyCopyPublicKey(key),
      let data = SecKeyCopyExternalRepresentation(publicKey, nil) as Data?
    else { throw BridgeFailure("signer_invalid", "Can't read the device public key.") }
    return data
  }
}

/// The device signing key. One key per enrollment: sign-out deletes it and the next sign-in
/// creates a new one (Business Rule 1). It signs every DPoP proof, cloud and computer.
///
/// It is immutable, and Security-framework signing is thread-safe, so Go and Swift may sign at
/// the same time.
final class DeviceKey: NSObject, MobilebridgeSignerProtocol, @unchecked Sendable {
  static let tag = "com.compozy.app.device-signing"

  private let key: SecKey
  let jwk: [String: String]

  private init(key: SecKey) throws {
    self.key = key
    self.jwk = try JWS.publicJWK(fromX963: HardwareKey.publicPoint(key))
  }

  static func load() throws -> DeviceKey? {
    guard let key = try HardwareKey.load(tag: tag, accessGroup: nil) else { return nil }
    return try DeviceKey(key: key)
  }

  /// Deletes any previous key and creates a new one.
  static func create() throws -> DeviceKey {
    delete()
    return try DeviceKey(key: HardwareKey.create(tag: tag, accessGroup: nil))
  }

  static func delete() {
    HardwareKey.delete(tag: tag, accessGroup: nil)
  }

  /// Signs a SHA-256 digest and returns raw r || s.
  func sign(digest: Data) throws -> Data {
    var error: Unmanaged<CFError>?
    guard
      let der = SecKeyCreateSignature(key, .ecdsaSignatureDigestX962SHA256, digest as CFData, &error) as Data?
    else {
      let reason = error?.takeRetainedValue().localizedDescription ?? "unknown error"
      throw BridgeFailure("signer_invalid", "The device key can't sign: \(reason)")
    }
    return try JWS.rawSignature(fromDER: der)
  }

  /// A DPoP proof (RFC 9449). `credential` binds `ath` when it is not nil.
  func dpop(method: String, url: URL, credential: String?, audience: String? = nil) throws -> String {
    var payload: [String: Any] = [
      "htm": method.uppercased(),
      "htu": JWS.proofURL(url),
      "iat": Int(Date().timeIntervalSince1970),
      "jti": JWS.randomToken(bytes: 16),
    ]
    if let credential { payload["ath"] = JWS.base64URL(JWS.sha256(Data(credential.utf8))) }
    if let audience { payload["aud"] = audience }
    let header: [String: Any] = ["typ": "dpop+jwt", "alg": "ES256", "jwk": jwk]
    return try JWS.sign(header: header, payload: payload) { try self.sign(digest: $0) }
  }

  // MARK: MobilebridgeSignerProtocol (called by Go on its own threads)

  func publicJWK() -> String {
    guard let data = try? JSONSerialization.data(withJSONObject: jwk, options: [.sortedKeys]) else { return "" }
    return String(decoding: data, as: UTF8.self)
  }

  func signES256(_ digest: Data?) throws -> Data {
    guard let digest, digest.count == 32 else {
      throw BridgeFailure("signer_invalid", "The digest must be 32 bytes.")
    }
    return try sign(digest: digest)
  }
}
