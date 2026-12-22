import Foundation
import Security

/// The P-256 ECDH key that decrypts notification text (ADR-004, Business Rule 28). It is
/// separate from the signing key and lives in the Secure Enclave under the Keychain access
/// group shared with the Notification Service Extension, readable after first unlock with no
/// user-presence check. `notification-service/NotificationService.swift`
/// finds it by the same tag and group.
enum PushKey {
  static let tag = "com.compozy.app.push-key"

  private static var accessGroup: String? { BridgeConfig.current.sharedAccessGroup }

  static func publicJWK() throws -> [String: String]? {
    guard let key = try HardwareKey.load(tag: tag, accessGroup: accessGroup) else { return nil }
    return try JWS.publicJWK(fromX963: HardwareKey.publicPoint(key), use: "enc")
  }

  /// Creates a new push key, replacing any previous one, and returns its public JWK.
  static func generate() throws -> [String: String] {
    delete()
    let key = try HardwareKey.create(tag: tag, accessGroup: accessGroup)
    return try JWS.publicJWK(fromX963: HardwareKey.publicPoint(key), use: "enc")
  }

  static func delete() {
    HardwareKey.delete(tag: tag, accessGroup: accessGroup)
  }

  /// Compact JWS signed by the device key:
  /// header {typ: "compozy-push-key+jwt", alg: "ES256", jwk: <device signing key>},
  /// payload {push_jwk, device_id, iat}.
  static func attestation(deviceKey: DeviceKey, deviceID: String) throws -> String {
    guard let pushJWK = try publicJWK() else {
      throw BridgeFailure("push_key_missing", "Generate a push key before signing its attestation.")
    }
    let header: [String: Any] = ["typ": "compozy-push-key+jwt", "alg": "ES256", "jwk": deviceKey.jwk]
    let payload: [String: Any] = [
      "push_jwk": pushJWK,
      "device_id": deviceID,
      "iat": Int(Date().timeIntervalSince1970),
    ]
    return try JWS.sign(header: header, payload: payload) { try deviceKey.sign(digest: $0) }
  }
}
