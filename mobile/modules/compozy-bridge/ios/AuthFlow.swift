import AuthenticationServices
import Foundation
import UIKit

/// Provider sign-in for the phone (ADR-005): PKCE through the system authentication browser for
/// Google, GitHub, and Apple on the web, and the native Apple sheet on iOS. The PKCE verifier, the
/// Apple nonce, and every token stay in native memory. All state lives on the main actor, which
/// AuthenticationServices also needs for its sheets.
@MainActor
final class AuthFlow: NSObject {
  static let shared = AuthFlow()

  private struct Attempt: CustomStringConvertible, CustomReflectable {
    let purpose: String
    let verifier: String
    let state: String
    let createdAt: Date

    nonisolated var description: String { "Attempt(redacted)" }
    nonisolated var customMirror: Mirror { Mirror(self, children: [:]) }
  }

  private let config = BridgeConfig.current
  private var attempt: Attempt?
  private var webSession: ASWebAuthenticationSession?
  private var webResult: OneShot<[String: String]>?
  private var appleSheet: AppleSignInSheet?

  // MARK: Web flow (Google, GitHub, Apple on the web)

  func beginAuthorize(provider: String, purpose: String) throws -> [String: String] {
    guard ["github", "google", "apple"].contains(provider) else {
      throw BridgeFailure("invalid_request", "Unknown sign-in provider.")
    }
    try Self.checkPurpose(purpose)
    let verifier = JWS.randomToken(bytes: 32)
    let state = JWS.randomToken(bytes: 16)
    let challenge = JWS.base64URL(JWS.sha256(Data(verifier.utf8)))
    var components = URLComponents(
      url: config.cloudOrigin.appendingPathComponent("v1/mobile/authorize"), resolvingAgainstBaseURL: false)!
    components.queryItems = [
      URLQueryItem(name: "provider", value: provider),
      URLQueryItem(name: "purpose", value: purpose),
      URLQueryItem(name: "redirect_uri", value: config.redirectURI.absoluteString),
      URLQueryItem(name: "code_challenge", value: challenge),
      URLQueryItem(name: "code_challenge_method", value: "S256"),
      URLQueryItem(name: "state", value: state),
    ]
    attempt = Attempt(purpose: purpose, verifier: verifier, state: state, createdAt: Date())
    return ["url": components.url!.absoluteString, "state": state]
  }

  /// Ends the attempt and closes the browser sheet. The system does not promise a completion call
  /// after `cancel()`, so this method also ends the wait.
  func cancel() {
    attempt = nil
    webSession?.cancel()
    webSession = nil
    webResult?.resume(returning: ["type": "cancel"])
    webResult = nil
  }

  /// Opens the system authentication browser on the universal-link callback. `ephemeral`
  /// shares no cookies with Safari (always true for `reauth`, Business Rule 5).
  func openAuthSession(url: URL, ephemeral: Bool) async throws -> [String: String] {
    guard let host = config.redirectURI.host else {
      throw BridgeFailure("invalid_request", "The sign-in redirect URI has no host.")
    }
    guard webResult == nil else { throw Self.inProgress }
    let path = config.redirectURI.path
    var current: OneShot<[String: String]>?
    // After `cancel()` a newer session can be open. This call then leaves it alone.
    defer {
      if webResult === current {
        webSession = nil
        webResult = nil
      }
    }
    return try await withCheckedThrowingContinuation { continuation in
      let result = OneShot(continuation)
      current = result
      let session = ASWebAuthenticationSession(url: url, callback: .https(host: host, path: path)) { callback, error in
        if let callback {
          result.resume(returning: ["type": "success", "url": callback.absoluteString])
        } else if (error as? ASWebAuthenticationSessionError)?.code == .canceledLogin {
          result.resume(returning: ["type": "cancel"])
        } else {
          result.resume(
            throwing: BridgeFailure("auth_session_failed", error?.localizedDescription ?? "Sign-in failed."))
        }
      }
      session.prefersEphemeralWebBrowserSession = ephemeral
      session.presentationContextProvider = self
      webSession = session
      webResult = result
      if !session.start() {
        result.resume(throwing: BridgeFailure("auth_session_failed", "Can't open the sign-in page."))
      }
    }
  }

  /// Redeems the callback code. `enroll` creates a new device key and stores tokens; `reauth`
  /// proves a fresh login for this device's account (no enrollment).
  func completeAuthorize(callbackURL: URL, device: [String: String]) async throws -> [String: Any] {
    // One callback consumes the attempt, so a replayed callback finds none.
    guard let attempt else { throw BridgeFailure("invalid_grant", "No sign-in is in progress.") }
    self.attempt = nil
    guard Date().timeIntervalSince(attempt.createdAt) < 600 else {
      throw BridgeFailure("invalid_grant", "The sign-in took too long. Try again.")
    }
    let items = URLComponents(url: callbackURL, resolvingAgainstBaseURL: false)?.queryItems ?? []
    func item(_ name: String) -> String? { items.first { $0.name == name }?.value }
    guard item("state") == attempt.state else {
      throw BridgeFailure("invalid_grant", "The sign-in response does not match this attempt.")
    }
    if let error = item("error") {
      throw BridgeFailure(BridgeFailure.isCode(error) ? error : "sign_in_failed", "Sign-in failed.")
    }
    guard let code = item("code"), !code.isEmpty else {
      throw BridgeFailure("invalid_grant", "The sign-in response has no code.")
    }
    let redeem: [String: Any] = [
      "code": code, "code_verifier": attempt.verifier, "redirect_uri": config.redirectURI.absoluteString,
    ]
    if attempt.purpose == "reauth" {
      let response = try await CloudSession.shared.send(
        method: "POST", path: "/v1/mobile/reauth", body: try JSONSerialization.data(withJSONObject: redeem),
        auth: .device)
      return try Self.reauthResult(response)
    }
    return try await enroll(path: "/v1/mobile/token", body: redeem, device: device)
  }

  func submitEmailCode(_ code: String) async throws {
    let response = try await CloudSession.shared.send(
      method: "POST", path: "/v1/mobile/reauth/email-code",
      body: try JSONSerialization.data(withJSONObject: ["code": code]), auth: .device)
    guard (200..<300).contains(response.status) else { throw response.failure() }
  }

  // MARK: Native Apple sheet

  func signInWithApple(purpose: String, device: [String: String]) async throws -> [String: Any] {
    try Self.checkPurpose(purpose)
    guard appleSheet == nil else { throw Self.inProgress }
    let rawNonce = JWS.randomToken(bytes: 32)
    let request = ASAuthorizationAppleIDProvider().createRequest()
    request.requestedScopes = purpose == "enroll" ? [.fullName, .email] : []
    // Apple puts this value in the identity token. The cloud compares it with SHA-256 of `nonce`.
    request.nonce = JWS.sha256(Data(rawNonce.utf8)).map { String(format: "%02x", $0) }.joined()
    let sheet = AppleSignInSheet(request: request, anchor: Self.presentationAnchor())
    appleSheet = sheet
    defer { appleSheet = nil }
    let credential = try await sheet.present()
    guard let identityData = credential.identityToken, let identityToken = String(data: identityData, encoding: .utf8),
      let codeData = credential.authorizationCode, let authorizationCode = String(data: codeData, encoding: .utf8)
    else { throw BridgeFailure("apple_token_invalid", "Apple did not return a sign-in token.") }
    var body: [String: Any] = [
      "identity_token": identityToken, "authorization_code": authorizationCode, "nonce": rawNonce,
    ]
    if purpose == "reauth" {
      let response = try await CloudSession.shared.send(
        method: "POST", path: "/v1/mobile/sign-in/apple", headers: ["X-Compozy-Purpose": "reauth"],
        body: try JSONSerialization.data(withJSONObject: body), auth: .device)
      return try Self.reauthResult(response)
    }
    if let name = credential.fullName, name.givenName != nil || name.familyName != nil {
      body["full_name"] = ["given": name.givenName ?? "", "family": name.familyName ?? ""]
    }
    return try await enroll(path: "/v1/mobile/sign-in/apple", body: body, device: device)
  }

  // MARK: Shared

  private func enroll(path: String, body: [String: Any], device: [String: String]) async throws -> [String: Any] {
    let enrollment = try await CloudSession.shared.beginEnrollment()
    var payload = body
    payload["public_jwk"] = enrollment.key.jwk
    payload["name"] = device["name"] ?? "iPhone"
    payload["model"] = device["model"] ?? "iPhone"
    payload["platform"] = "ios"
    do {
      let response = try await CloudSession.shared.send(
        method: "POST", path: path, body: try JSONSerialization.data(withJSONObject: payload),
        auth: .proof(enrollment.key))
      guard response.status == 200, let json = response.json else { throw response.failure() }
      let session = try await CloudSession.shared.adopt(json, for: enrollment)
      return [
        "kind": "enrolled", "deviceId": session.deviceID,
        "account": json["account"] as? [String: Any] ?? [:],
      ]
    } catch {
      await CloudSession.shared.abandon(enrollment)
      throw error
    }
  }

  private static func reauthResult(_ response: CloudResponse) throws -> [String: Any] {
    switch response.status {
    case 204, 200:
      return ["kind": "fresh"]
    case 202:
      return ["kind": "email_code", "sentTo": response.json?["sent_to"] as? String ?? ""]
    default:
      throw response.failure()
    }
  }

  private static func checkPurpose(_ purpose: String) throws {
    guard ["enroll", "reauth"].contains(purpose) else {
      throw BridgeFailure("invalid_request", "Unknown sign-in purpose.")
    }
  }

  private static var inProgress: BridgeFailure {
    BridgeFailure("sign_in_in_progress", "Another sign-in is in progress.")
  }

  private static func presentationAnchor() -> ASPresentationAnchor {
    let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
    return scenes.flatMap(\.windows).first { $0.isKeyWindow } ?? ASPresentationAnchor()
  }
}

extension AuthFlow: ASWebAuthenticationPresentationContextProviding {
  // AuthenticationServices calls this method on the main thread.
  nonisolated func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor {
    MainActor.assumeIsolated { Self.presentationAnchor() }
  }
}

/// Resumes a continuation once. A second resume of a checked continuation is a crash, and both the
/// system and `cancel()` can end the same wait.
private final class OneShot<Value: Sendable>: @unchecked Sendable {
  private let lock = NSLock()
  private var continuation: CheckedContinuation<Value, Error>?

  init(_ continuation: CheckedContinuation<Value, Error>) { self.continuation = continuation }

  func resume(returning value: Value) { take()?.resume(returning: value) }
  func resume(throwing error: Error) { take()?.resume(throwing: error) }

  private func take() -> CheckedContinuation<Value, Error>? {
    lock.withLock {
      defer { continuation = nil }
      return continuation
    }
  }
}

/// One presentation of the native Apple sheet. It holds the controller until the sheet ends.
@MainActor
private final class AppleSignInSheet: NSObject, ASAuthorizationControllerDelegate,
  ASAuthorizationControllerPresentationContextProviding
{
  private let controller: ASAuthorizationController
  private let anchor: ASPresentationAnchor
  private var continuation: CheckedContinuation<ASAuthorizationAppleIDCredential, Error>?

  init(request: ASAuthorizationAppleIDRequest, anchor: ASPresentationAnchor) {
    self.controller = ASAuthorizationController(authorizationRequests: [request])
    self.anchor = anchor
    super.init()
    controller.delegate = self
    controller.presentationContextProvider = self
  }

  func present() async throws -> ASAuthorizationAppleIDCredential {
    try await withCheckedThrowingContinuation { continuation in
      self.continuation = continuation
      controller.performRequests()
    }
  }

  func presentationAnchor(for controller: ASAuthorizationController) -> ASPresentationAnchor { anchor }

  func authorizationController(
    controller: ASAuthorizationController, didCompleteWithAuthorization authorization: ASAuthorization
  ) {
    guard let credential = authorization.credential as? ASAuthorizationAppleIDCredential else {
      finish(.failure(BridgeFailure("apple_token_invalid", "Apple returned an unexpected credential.")))
      return
    }
    finish(.success(credential))
  }

  func authorizationController(controller: ASAuthorizationController, didCompleteWithError error: Error) {
    let cancelled = (error as? ASAuthorizationError)?.code == .canceled
    finish(
      .failure(
        cancelled
          ? BridgeFailure("auth_cancelled", "Sign-in was cancelled.")
          : BridgeFailure("apple_sign_in_failed", error.localizedDescription)))
  }

  private func finish(_ result: Result<ASAuthorizationAppleIDCredential, Error>) {
    continuation?.resume(with: result)
    continuation = nil
  }
}
