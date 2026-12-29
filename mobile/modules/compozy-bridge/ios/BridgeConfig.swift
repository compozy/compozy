import ExpoModulesCore
import Foundation

/// A stable error crossing to JavaScript. `code` is a snake_case identifier.
final class BridgeFailure: Exception, @unchecked Sendable {
  private let failureCode: String
  private let failureMessage: String

  init(_ code: String, _ message: String) {
    failureCode = code
    failureMessage = message
    super.init()
  }

  override var code: String { failureCode }
  override var reason: String { failureMessage }

  /// Parses a Go error of the form "<code>: <message>".
  static func fromGo(_ error: Error) -> BridgeFailure {
    if let failure = error as? BridgeFailure { return failure }
    let text = (error as NSError).localizedDescription
    if let separator = text.range(of: ": ") {
      let code = String(text[..<separator.lowerBound])
      if isCode(code) { return BridgeFailure(code, String(text[separator.upperBound...])) }
    }
    return BridgeFailure("bridge_failed", text)
  }

  static func isCode(_ text: String) -> Bool {
    text.range(of: "^[a-z][a-z0-9_]{0,63}$", options: .regularExpression) != nil
  }
}

/// Build-time settings written into Info.plist by the config plugin (plugin/withCompozyBridge.js).
struct BridgeConfig {
  let cloudOrigin: URL
  let redirectURI: URL
  /// Keychain access group shared with the Notification Service Extension (push key and language).
  let sharedAccessGroup: String?

  static let current: BridgeConfig = {
    let info = Bundle.main.infoDictionary ?? [:]
    let origin = (info["CompozyCloudOrigin"] as? String).flatMap(URL.init(string:))
      ?? URL(string: "https://cloud.compozy.com")!
    let redirect = (info["CompozyAuthRedirectURI"] as? String).flatMap(URL.init(string:))
      ?? URL(string: "https://app.compozy.com/auth/callback")!
    let group = (info["CompozyKeychainAccessGroup"] as? String).flatMap { $0.isEmpty ? nil : $0 }
    return BridgeConfig(cloudOrigin: origin, redirectURI: redirect, sharedAccessGroup: group)
  }()
}

/// Generic-password Keychain storage for small JSON records. Items are readable after first
/// unlock and never migrate to another device or a backup.
enum Keychain {
  static let service = "com.compozy.app.bridge"

  /// Returns nil only when the item does not exist. Every other status throws: before the first
  /// unlock after a restart the item exists but is unreadable, and a caller that takes that for
  /// "signed out" would delete a valid device.
  static func read(_ account: String) throws -> Data? {
    var query = item(account)
    query[kSecReturnData as String] = true
    query[kSecMatchLimit as String] = kSecMatchLimitOne
    var result: AnyObject?
    let status = SecItemCopyMatching(query as CFDictionary, &result)
    switch status {
    case errSecSuccess: return result as? Data
    case errSecItemNotFound: return nil
    default: throw failure(status)
    }
  }

  /// Updates in place, so a crash between two steps cannot lose the previous value.
  static func write(_ account: String, _ data: Data) throws {
    let values: [String: Any] = [
      kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
      kSecValueData as String: data,
    ]
    var status = SecItemUpdate(item(account) as CFDictionary, values as CFDictionary)
    if status == errSecItemNotFound {
      status = SecItemAdd(item(account).merging(values) { $1 } as CFDictionary, nil)
    }
    guard status == errSecSuccess else { throw failure(status) }
  }

  static func delete(_ account: String) {
    SecItemDelete(item(account) as CFDictionary)
  }

  static func failure(_ status: OSStatus) -> BridgeFailure {
    if status == errSecInteractionNotAllowed {
      return BridgeFailure("credentials_locked", "Unlock this phone to use CompozyOS.")
    }
    return BridgeFailure("keychain_failed", "Can't use the credentials on this phone (\(status)).")
  }

  private static func item(_ account: String) -> [String: Any] {
    [
      kSecClass as String: kSecClassGenericPassword,
      kSecAttrService as String: service,
      kSecAttrAccount as String: account,
    ]
  }

  /// iOS keeps Keychain items after an uninstall. A reinstall must start signed out with new
  /// keys (Business Rule 1), so the first launch of an install deletes everything this module owns.
  ///
  /// The marker is a file and not a UserDefaults value: UserDefaults reads as empty before the
  /// first unlock, and a background launch at that time would sign the phone out. A file's
  /// existence is always readable, and iOS deletes the file with the app.
  static func purgeAfterReinstall() {
    let files = FileManager.default
    guard
      let directory = try? files.url(
        for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
    else { return }
    var marker = directory.appendingPathComponent("compozy-bridge-installed")
    guard !files.fileExists(atPath: marker.path) else { return }
    for account in [StoredSession.account, StorageKey.account, SignOutMark.account] { delete(account) }
    DeviceKey.delete()
    PushKey.delete()
    ApprovalKey.deleteAll()
    AppLocale.delete()
    files.createFile(atPath: marker.path, contents: Data(), attributes: [.protectionKey: FileProtectionType.none])
    // A backup restored after a reinstall must not carry the marker.
    var values = URLResourceValues()
    values.isExcludedFromBackup = true
    try? marker.setResourceValues(values)
  }
}

/// Random key for the encrypted MMKV instance (session-list snapshot, Business Rule 35).
/// It is not a credential, so JavaScript may hold it.
enum StorageKey {
  static let account = "storage-key"

  static func current() throws -> String {
    if let data = try Keychain.read(account), let key = String(data: data, encoding: .utf8) { return key }
    // 24 random bytes are 32 characters: the full AES-256 key length that MMKV accepts.
    let key = JWS.randomToken(bytes: 24)
    try Keychain.write(account, Data(key.utf8))
    return key
  }

  static func delete() { Keychain.delete(account) }
}
