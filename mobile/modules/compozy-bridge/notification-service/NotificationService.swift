import Foundation
import Security
import UserNotifications

/// Puts the decrypted text into a notification before iOS shows it (US-022). It runs without the
/// app, also on a locked phone after the first unlock.
///
/// When a step fails, a generic title shows, and the tap still opens the right screen (US-022.AC-2).
/// It never logs: the payload, the text, and the key are private.
final class NotificationService: UNNotificationServiceExtension {
  private let lock = NSLock()
  private var pending: (deliver: (UNNotificationContent) -> Void, original: UNNotificationContent)?

  override func didReceive(
    _ request: UNNotificationRequest,
    withContentHandler contentHandler: @escaping (UNNotificationContent) -> Void
  ) {
    lock.withLock { pending = (contentHandler, request.content) }
    finish(with: Self.localized(request.content))
  }

  /// iOS ends the extension. The title of the cloud shows in the language of the phone.
  override func serviceExtensionTimeWillExpire() {
    finish(with: nil)
  }

  /// Delivers once. The two callers run on different threads.
  private func finish(with content: UNNotificationContent?) {
    let current = lock.withLock {
      defer { pending = nil }
      return pending
    }
    guard let current else { return }
    current.deliver(content ?? current.original)
  }

  private static func localized(_ original: UNNotificationContent) -> UNNotificationContent? {
    guard let routing = original.userInfo["compozy"] as? [String: Any],
      let kind = routing["kind"] as? String,
      let content = original.mutableCopy() as? UNMutableNotificationContent
    else { return nil }
    let words = AlertText(group: sharedGroup)
    if let title = words.title(kind: kind, computer: computerName(original)) { content.title = title }
    // A test holds no text of a session, so the title of the app is complete.
    guard kind != "test", let envelope = routing["jwe"] as? String, let key = pushKey(),
      let text = try? PushEnvelope.open(envelope, with: key)
    else { return content }
    content.title = text.title
    content.body = text.body.isEmpty ? words.body(kind: kind) ?? "" : text.body
    return content
  }

  /// The argument of the title that the cloud sends. It is empty when the title must name no computer.
  private static func computerName(_ content: UNNotificationContent) -> String {
    let aps = content.userInfo["aps"] as? [String: Any]
    let alert = aps?["alert"] as? [String: Any]
    return (alert?["title-loc-args"] as? [String])?.first ?? ""
  }

  /// The config plugin writes the group into both Info.plist files.
  private static var sharedGroup: String? {
    guard let group = Bundle.main.object(forInfoDictionaryKey: "CompozyKeychainAccessGroup") as? String,
      !group.isEmpty
    else { return nil }
    return group
  }

  /// The key that `PushKey.swift` of the app creates. The app and the extension share its Keychain
  /// access group.
  private static func pushKey() -> SecKey? {
    guard let group = sharedGroup else { return nil }
    let query: [String: Any] = [
      kSecClass as String: kSecClassKey,
      kSecAttrApplicationTag as String: Data("com.compozy.app.push-key".utf8),
      kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
      kSecAttrAccessGroup as String: group,
      kSecReturnRef as String: true,
    ]
    var result: AnyObject?
    guard SecItemCopyMatching(query as CFDictionary, &result) == errSecSuccess, let result else { return nil }
    return (result as! SecKey)  // swiftlint:disable:this force_cast
  }
}
