import Foundation
import Security

/// The words of a notification in the language of the app. The config plugin copies them from the
/// message catalog into the Info.plist (`plugin/alertText.js`). `AlertText.kt` is the Android copy.
struct AlertText {
  private let words: [String: String]

  /// `group` is the Keychain access group that the app and the extension share.
  init(group: String?) {
    let tables = Bundle.main.object(forInfoDictionaryKey: "CompozyAlertText") as? [String: [String: String]] ?? [:]
    let locale = group.flatMap(Self.selected) ?? Self.preferred(Array(tables.keys))
    words = tables[locale] ?? tables["en"] ?? [:]
  }

  /// The title without the session. An empty computer name means that the title must not show one.
  func title(kind: String, computer: String) -> String? {
    computer.isEmpty
      ? words["alert_\(kind)_anonymous"]
      : words["alert_\(kind)"]?.replacingOccurrences(of: "{computer}", with: computer)
  }

  /// The body when the computer sends no text of the request.
  func body(kind: String) -> String? { words["alert_\(kind)_body"] }

  /// The language that `ios/AppLocale.swift` stores.
  private static func selected(in group: String) -> String? {
    let query: [String: Any] = [
      kSecClass as String: kSecClassGenericPassword,
      kSecAttrService as String: "com.compozy.app.bridge",
      kSecAttrAccount as String: "compozy.locale",
      kSecAttrAccessGroup as String: group,
      kSecReturnData as String: true,
      kSecMatchLimit as String: kSecMatchLimitOne,
    ]
    var result: AnyObject?
    guard SecItemCopyMatching(query as CFDictionary, &result) == errSecSuccess, let data = result as? Data
    else { return nil }
    return String(data: data, encoding: .utf8)
  }

  /// The language of the phone, with the rule of `resolveLocale` in `packages/i18n`.
  private static func preferred(_ locales: [String]) -> String {
    let primary = { (tag: String) in tag.lowercased().split(separator: "-").first }
    for language in Locale.preferredLanguages {
      let exact = locales.first { $0.lowercased() == language.lowercased() }
      if let match = exact ?? locales.sorted().first(where: { primary($0) == primary(language) }) { return match }
    }
    return "en"
  }
}
