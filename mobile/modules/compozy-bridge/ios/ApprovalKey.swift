import Foundation
import LocalAuthentication
import Security

/// The P-256 keys that approve the use of a 1Password item, one for each computer registration.
/// They are not the device key: each signature needs a new Face ID or Touch ID check, the passcode
/// is not sufficient, and a change of the enrolled biometrics makes the key invalid.
///
/// The simulator has no Secure Enclave. Its software key signs without a system check.
enum ApprovalKey {
  enum State: String {
    case ready, missing, invalid
  }

  private static let label = "com.compozy.app.password-approval"
  private static let account = "approval-keys"
  private static let lock = NSLock()

  private static let accessible = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
  private static let flags: SecAccessControlCreateFlags = [.privateKeyUsage, .biometryCurrentSet]

  /// Creates the key of a new registration and returns its public JWK.
  static func create(_ ref: String) throws -> [String: String] {
    let context = LAContext()
    #if !targetEnvironment(simulator)
      var error: NSError?
      guard context.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: &error) else {
        throw failure(error)
      }
    #endif
    return try lock.withLock {
      // The record goes first, so a crash leaves no key without one.
      var records = try readRecords()
      records[ref] = context.evaluatedPolicyDomainState ?? Data()
      try writeRecords(records)
      do {
        let key = try HardwareKey.create(
          tag: tag(ref), accessGroup: nil, label: label, accessible: accessible, flags: flags)
        return try JWS.publicJWK(fromX963: HardwareKey.publicPoint(key))
      } catch {
        remove(ref)
        throw error
      }
    }
  }

  /// Tells whether the key can still sign. No system check shows. A state that iOS does not tell now,
  /// for example while Face ID is locked, counts as ready: the next signature then gives the answer.
  static func state(_ ref: String) throws -> State {
    try lock.withLock {
      guard try HardwareKey.load(tag: tag(ref), accessGroup: nil, context: silentContext()) != nil else {
        return .missing
      }
      #if targetEnvironment(simulator)
        return .ready
      #else
        let context = LAContext()
        var error: NSError?
        let available = context.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: &error)
        if !available, let code = error.flatMap({ LAError.Code(rawValue: $0.code) }),
          code == .biometryNotEnrolled || code == .passcodeNotSet
        {
          return .invalid
        }
        guard available, let current = context.evaluatedPolicyDomainState,
          let saved = try readRecords()[ref], !saved.isEmpty
        else { return .ready }
        return saved == current ? .ready : .invalid
      #endif
    }
  }

  /// Signs the ASCII signing input of a compact JWS and returns `base64url(r || s)`. `reason` is the
  /// text of the system check.
  static func sign(_ ref: String, input: String, reason: String) async throws -> String {
    let context = LAContext()
    // An empty title removes the button that offers the passcode.
    context.localizedFallbackTitle = ""
    defer { context.invalidate() }
    #if !targetEnvironment(simulator)
      switch try state(ref) {
      case .ready: break
      case .missing: throw missing()
      case .invalid: throw invalid()
      }
      try await check(context, reason: reason)
    #endif
    guard let key = try HardwareKey.load(tag: tag(ref), accessGroup: nil, context: context) else {
      throw missing()
    }
    var error: Unmanaged<CFError>?
    guard
      let der = SecKeyCreateSignature(
        key, .ecdsaSignatureMessageX962SHA256, Data(input.utf8) as CFData, &error) as Data?
    else { throw failure(error?.takeRetainedValue() as Error?) }
    return try JWS.base64URL(JWS.rawSignature(fromDER: der))
  }

  static func delete(_ ref: String) {
    lock.withLock { remove(ref) }
  }

  static func deleteAll() {
    lock.withLock {
      SecItemDelete([kSecClass as String: kSecClassKey, kSecAttrLabel as String: label] as CFDictionary)
      Keychain.delete(account)
    }
  }

  private static func check(_ context: LAContext, reason: String) async throws {
    guard let access = SecAccessControlCreateWithFlags(nil, accessible, flags, nil) else {
      throw BridgeFailure("signer_invalid", "Can't create the key access policy.")
    }
    try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
      context.evaluateAccessControl(access, operation: .useKeySign, localizedReason: reason) { passed, error in
        if passed { continuation.resume() } else { continuation.resume(throwing: failure(error)) }
      }
    }
  }

  /// A read of the key must not show a system check.
  private static func silentContext() -> LAContext {
    let context = LAContext()
    context.interactionNotAllowed = true
    return context
  }

  private static func tag(_ ref: String) -> String { "\(label).\(ref)" }

  private static func remove(_ ref: String) {
    HardwareKey.delete(tag: tag(ref), accessGroup: nil)
    guard var records = try? readRecords(), records.removeValue(forKey: ref) != nil else { return }
    try? writeRecords(records)
  }

  /// The biometric state of the phone at the creation of each key. It is an opaque value of iOS.
  private static func readRecords() throws -> [String: Data] {
    guard let data = try Keychain.read(account) else { return [:] }
    return (try? JSONDecoder().decode([String: Data].self, from: data)) ?? [:]
  }

  private static func writeRecords(_ records: [String: Data]) throws {
    try Keychain.write(account, JSONEncoder().encode(records))
  }

  private static func missing() -> BridgeFailure {
    BridgeFailure("approval_key_missing", "This phone has no approval key for this computer.")
  }

  private static func invalid() -> BridgeFailure {
    BridgeFailure("approval_key_invalid", "The biometrics of this phone changed. Set up approvals again.")
  }

  private static func failure(_ error: Error?) -> BridgeFailure {
    if let failure = error as? BridgeFailure { return failure }
    guard let error = error as NSError? else {
      return BridgeFailure("signer_invalid", "The approval key can't sign.")
    }
    if error.domain == LAError.errorDomain, let code = LAError.Code(rawValue: error.code) {
      switch code {
      case .userCancel, .appCancel, .systemCancel, .userFallback, .authenticationFailed:
        return BridgeFailure("approval_cancelled", "The biometric check did not finish.")
      case .biometryLockout:
        return BridgeFailure("approval_biometrics_locked", "Biometrics are locked on this phone.")
      case .biometryNotAvailable, .biometryNotEnrolled, .passcodeNotSet:
        return BridgeFailure("approval_biometrics_missing", "This phone has no biometrics that it can use.")
      default: break
      }
    }
    // The check passed and the key still refuses it: the enrolled biometrics are not the ones of the key.
    if error.domain == NSOSStatusErrorDomain, error.code == Int(errSecAuthFailed) { return invalid() }
    return BridgeFailure("signer_invalid", "The approval key can't sign (\(error.code)).")
  }
}
