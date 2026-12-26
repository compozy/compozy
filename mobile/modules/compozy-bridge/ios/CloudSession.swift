import Foundation
import UIKit
import UserNotifications

/// Cloud device session persisted in the Keychain. Tokens never leave native code, and the
/// string forms of this type never show them.
struct StoredSession: Codable, Sendable, CustomStringConvertible, CustomDebugStringConvertible, CustomReflectable {
  static let account = "cloud-session"

  var accessToken: String
  var refreshToken: String
  var deviceID: String
  var accountID: String
  /// The account summary JSON from the last enrollment (`/v1/mobile/token` `account`).
  var accountJSON: String?
  /// The rotation ID of a refresh whose result is unknown. See `CloudSession.performRefresh`.
  var pendingRotationID: String?

  static func load() throws -> StoredSession? {
    guard let data = try Keychain.read(account) else { return nil }
    return try? JSONDecoder().decode(StoredSession.self, from: data)
  }

  func save() throws {
    try Keychain.write(Self.account, JSONEncoder().encode(self))
  }

  static func delete() { Keychain.delete(account) }

  var description: String { "StoredSession(redacted)" }
  var debugDescription: String { description }
  var customMirror: Mirror { Mirror(self, children: [:]) }
}

enum CloudAuth {
  /// DPoP proof of a new key, no access token (enrollment).
  case proof(DeviceKey)
  /// Access token + DPoP with `ath`; refreshes once when the cloud says the session expired.
  case device
}

/// Owns the cloud tokens: storage, single-flight refresh, and authenticated requests.
///
/// `generation` identifies one device session. Enrollment, sign-out, and revocation advance it.
/// Work that started in an older generation can no longer save tokens or wipe credentials.
actor CloudSession {
  static let shared = CloudSession()
  /// The user waits for the revoke of a sign-out, so it gets 10 seconds in total.
  private static let revokeLimit: UInt64 = 10_000_000_000
  static var signedOut: BridgeFailure { BridgeFailure("signed_out", "This phone was signed out.") }

  struct Enrollment: Sendable {
    let key: DeviceKey
    let generation: Int
  }

  private let config = BridgeConfig.current
  private let http = CloudHTTP()
  private var generation = 0
  private var refreshTask: Task<StoredSession, Error>?
  private var onRevoked: (@Sendable () -> Void)?

  func setRevokedHandler(_ handler: @escaping @Sendable () -> Void) {
    onRevoked = handler
  }

  func send(
    method: String, path: String, headers: [String: String] = [:], body: Data? = nil, auth: CloudAuth
  ) async throws -> CloudResponse {
    guard path.hasPrefix("/v1/"), let url = URL(string: path, relativeTo: config.cloudOrigin)?.absoluteURL else {
      throw BridgeFailure("invalid_request", "Cloud paths start with /v1/.")
    }
    switch auth {
    case .proof(let key):
      var signed = headers
      signed["DPoP"] = try key.dpop(method: method, url: url, credential: nil)
      return try await http.send(url: url, method: method, headers: signed, body: body)
    case .device:
      let started = generation
      let session = try await usableSession()
      let first = try await sendDevice(url, method, headers, body, session, started)
      guard first.verdict == .expired else { return first }
      let refreshed = try await refresh(rejected: session.accessToken)
      return try await sendDevice(url, method, headers, body, refreshed, started)
    }
  }

  // MARK: Device session lifecycle

  /// Starts a new device session: drops the old credentials and creates the new key as one step
  /// (Business Rule 1: a new sign-in is a new device with a new key).
  func beginEnrollment() throws -> Enrollment {
    endSession()
    DeviceKey.delete()
    PushKey.delete()
    ApprovalKey.deleteAll()
    BridgeClientHolder.shared.forget()
    let key = try DeviceKey.create()
    // The mark belongs to the former session, and the next start must keep the new one.
    SignOutMark.delete()
    return Enrollment(key: key, generation: generation)
  }

  /// Stores tokens from an enrollment response (`/v1/mobile/token`, `/v1/mobile/sign-in/apple`).
  func adopt(_ json: [String: Any], for enrollment: Enrollment) throws -> StoredSession {
    guard enrollment.generation == generation else { throw Self.signedOut }
    guard let deviceID = json["device_id"] as? String,
      let access = json["access_token"] as? String,
      let refresh = json["refresh_token"] as? String
    else { throw BridgeFailure("invalid_response", "The sign-in response is missing the device session.") }
    let account = json["account"] as? [String: Any] ?? [:]
    let accountJSON = (try? JSONSerialization.data(withJSONObject: account)).map { String(decoding: $0, as: UTF8.self) }
    let session = StoredSession(
      accessToken: access, refreshToken: refresh, deviceID: deviceID,
      accountID: account["id"] as? String ?? "", accountJSON: accountJSON, pendingRotationID: nil)
    try session.save()
    return session
  }

  /// Deletes the key of an enrollment that failed. A newer enrollment keeps its key.
  func abandon(_ enrollment: Enrollment) {
    guard enrollment.generation == generation else { return }
    endSession()
    DeviceKey.delete()
    BridgeClientHolder.shared.forget()
  }

  /// Signs this phone out and returns false when the revoke failed. The local cleanup runs whatever
  /// the revoke result is (Business Rule 1). The mark comes first, so the next start of the app
  /// finishes a sign-out that stopped halfway.
  func signOut() async -> Bool {
    SignOutMark.set()
    stopPush()
    // The revoke does not need this key. Without it, a notification shows no text of a session.
    PushKey.delete()
    let revoked = await finishSignOut()
    StorageKey.delete()
    return revoked
  }

  /// Returns true when the app stopped during a sign-out. The phone then is signed out, and the
  /// rest of the sign-out runs in the background.
  func resumeSignOut() throws -> Bool {
    guard try SignOutMark.isSet() else { return false }
    stopPush()
    // JavaScript empties its store after this answer and asks for a key. A later deletion would
    // take the key of a store in use.
    StorageKey.delete()
    Task { _ = await self.finishSignOut() }
    return true
  }

  /// Stop delivery even if the cloud cannot revoke the old device.
  private func stopPush() {
    Task { @MainActor in
      // An enrollment that completed before this task ran owns its own registration.
      if let _ = try? StoredSession.load(), (try? SignOutMark.isSet()) != true { return }
      UIApplication.shared.unregisterForRemoteNotifications()
      UNUserNotificationCenter.current().removeAllDeliveredNotifications()
    }
  }

  private func finishSignOut() async -> Bool {
    let started = generation
    let revoked = await revokeSelf()
    // A new sign-in, or the answer that the device is revoked, already deleted these credentials.
    if started == generation { wipe() }
    return revoked
  }

  /// Ends the wait after `revokeLimit`. A cancelled task still waits for a shared refresh, so the
  /// first answer ends the wait, and not the end of both tasks.
  private func revokeSelf() async -> Bool {
    let (answers, answer) = AsyncStream<Bool>.makeStream()
    let request = Task {
      let revoked = await self.requestRevoke()
      answer.yield(revoked)
    }
    let limit = Task {
      try await Task.sleep(nanoseconds: Self.revokeLimit)
      answer.yield(false)
    }
    defer {
      request.cancel()
      limit.cancel()
    }
    for await revoked in answers { return revoked }
    return false
  }

  /// `DELETE /v1/devices/{self}` revokes the device, its keys, its sessions, and its push
  /// registration. No logout call follows it (Business Rule 1).
  private func requestRevoke() async -> Bool {
    do {
      guard let session = try StoredSession.load() else { return false }
      let id = session.deviceID.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? session.deviceID
      let response = try await send(method: "DELETE", path: "/v1/devices/\(id)", auth: .device)
      return (200..<300).contains(response.status) || response.status == 404
    } catch let failure as BridgeFailure where failure.code == "signed_out" {
      return true
    } catch {
      return false
    }
  }

  /// Deletes every credential of this phone. The session goes first, because it opens the account.
  private func wipe() {
    endSession()
    LocalCredentials.wipeKeys()
    SignOutMark.clear()
  }

  /// The cloud no longer accepts this device: wipe local credentials and tell JavaScript.
  private func revokeLocally(_ started: Int) {
    guard started == generation else { return }
    let signingOut = (try? SignOutMark.isSet()) ?? false
    wipe()
    // JavaScript already knows that this phone signs out.
    if signingOut { return }
    stopPush()
    StorageKey.delete()
    onRevoked?()
  }

  private func endSession() {
    generation += 1
    refreshTask = nil
    StoredSession.delete()
  }

  // MARK: Refresh

  private func usableSession() async throws -> StoredSession {
    guard let session = try StoredSession.load() else { throw Self.signedOut }
    if let expiry = JWS.expiry(ofJWT: session.accessToken), expiry > Date().addingTimeInterval(60) {
      return session
    }
    return try await refresh(rejected: session.accessToken)
  }

  /// Single-flight refresh. Concurrent callers await the same request. A caller whose rejected
  /// token was already replaced gets the newer session without a second refresh.
  private func refresh(rejected: String) async throws -> StoredSession {
    guard let current = try StoredSession.load() else { throw Self.signedOut }
    if current.accessToken != rejected { return current }
    if let running = refreshTask { return try await running.value }
    let started = generation
    // The task is unstructured, so a cancelled caller does not cancel the other waiters.
    let task = Task { () async throws -> StoredSession in
      defer { if self.generation == started { self.refreshTask = nil } }
      return try await self.performRefresh(current, started)
    }
    refreshTask = task
    return try await task.value
  }

  /// The cloud rotates the refresh token on each refresh. An old token with a different rotation
  /// ID counts as token theft and revokes the device, while the same rotation ID returns the same
  /// tokens again. So the rotation ID is saved before the request and reused until its result is
  /// saved, also after a crash or a lost response.
  private func performRefresh(_ stored: StoredSession, _ started: Int) async throws -> StoredSession {
    guard started == generation else { throw Self.signedOut }
    guard let key = try DeviceKey.load() else {
      revokeLocally(started)
      throw Self.signedOut
    }
    var current = stored
    // The cloud requires 32 random bytes (43 base64url characters).
    let rotationID = current.pendingRotationID ?? JWS.randomToken(bytes: 32)
    if current.pendingRotationID == nil {
      current.pendingRotationID = rotationID
      try current.save()
    }
    let url = config.cloudOrigin.appendingPathComponent("v1/session/refresh")
    let body = try JSONSerialization.data(withJSONObject: ["rotation_id": rotationID])
    var lastError = CloudHTTP.unreachable
    for attempt in 0..<3 {
      if attempt > 0 { try await Task.sleep(nanoseconds: UInt64(attempt) * 500_000_000) }
      let headers = [
        "Authorization": "DPoP \(current.refreshToken)",
        "DPoP": try key.dpop(method: "POST", url: url, credential: nil),
      ]
      let response: CloudResponse
      do {
        response = try await http.send(url: url, method: "POST", headers: headers, body: body)
      } catch let failure as BridgeFailure {
        lastError = failure
        continue
      }
      guard started == generation else { throw Self.signedOut }
      if response.status == 200, let json = response.json,
        let access = json["access_token"] as? String, let refresh = json["refresh_token"] as? String
      {
        current.accessToken = access
        current.refreshToken = refresh
        current.pendingRotationID = nil
        try current.save()
        return current
      }
      switch response.verdict {
      case .ended, .expired:
        revokeLocally(started)
        throw Self.signedOut
      case .suspended:
        throw BridgeFailure("account_suspended", "This account is suspended.")
      case .usable:
        lastError = response.failure()
        if response.status < 500 { throw lastError }
      }
    }
    throw lastError
  }

  // MARK: Requests

  private func sendDevice(
    _ url: URL, _ method: String, _ headers: [String: String], _ body: Data?, _ session: StoredSession,
    _ started: Int
  ) async throws -> CloudResponse {
    guard started == generation else { throw Self.signedOut }
    guard let key = try DeviceKey.load() else {
      revokeLocally(started)
      throw Self.signedOut
    }
    var signed = headers
    signed["Authorization"] = "DPoP \(session.accessToken)"
    signed["DPoP"] = try key.dpop(method: method, url: url, credential: session.accessToken)
    let response = try await http.send(url: url, method: method, headers: signed, body: body)
    if response.verdict == .ended {
      revokeLocally(started)
      throw Self.signedOut
    }
    return response
  }
}

/// Local credential cleanup shared by sign-out and remote revocation.
enum LocalCredentials {
  /// Deletes the key before the client: a call that runs in between finds no key, so it cannot
  /// cache a client that signs with the deleted one.
  static func wipeKeys() {
    DeviceKey.delete()
    PushKey.delete()
    ApprovalKey.deleteAll()
    BridgeClientHolder.shared.forget()
  }
}

/// A sign-out that started and did not finish. It is in the Keychain, so it stays after the end of
/// the process.
enum SignOutMark {
  static let account = "sign-out-pending"

  static func set() { try? Keychain.write(account, Data([1])) }

  static func isSet() throws -> Bool { try Keychain.read(account) != nil }

  /// Keeps the mark while the session is still on the phone, so the next start tries again.
  static func clear() {
    guard let removed = try? Keychain.read(StoredSession.account) == nil, removed else { return }
    delete()
  }

  static func delete() { Keychain.delete(account) }
}
