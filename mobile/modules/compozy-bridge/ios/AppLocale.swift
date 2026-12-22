import Foundation
import Security

/// The language that the user selected in the app: `en` or `pt-BR`. The Notification Service
/// Extension reads it (`notification-service/AlertText.swift`), so it is in the shared group.
enum AppLocale {
  private static let account = "compozy.locale"

  /// A failure changes nothing: before the first unlock the item is not writable, and the app writes
  /// it again at its next start. The extension then uses the last language or the one of the phone.
  static func set(_ locale: String) {
    guard let query = item() else { return }
    let values: [String: Any] = [
      kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
      kSecValueData as String: Data(locale.utf8),
    ]
    if SecItemUpdate(query as CFDictionary, values as CFDictionary) == errSecItemNotFound {
      SecItemAdd(query.merging(values) { $1 } as CFDictionary, nil)
    }
  }

  static func delete() {
    if let query = item() { SecItemDelete(query as CFDictionary) }
  }

  private static func item() -> [String: Any]? {
    guard let group = BridgeConfig.current.sharedAccessGroup else { return nil }
    return [
      kSecClass as String: kSecClassGenericPassword,
      kSecAttrService as String: Keychain.service,
      kSecAttrAccount as String: account,
      kSecAttrAccessGroup as String: group,
    ]
  }
}
