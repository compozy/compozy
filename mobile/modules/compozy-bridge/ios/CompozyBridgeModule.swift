import ExpoModulesCore
import Foundation

/// JavaScript surface of the compozy-bridge module. See src/CompozyBridge.types.ts.
public final class CompozyBridgeModule: Module {
  private let blockingQueue = DispatchQueue(label: "com.compozy.bridge.go", qos: .userInitiated, attributes: .concurrent)

  public func definition() -> ModuleDefinition {
    Name("CompozyBridge")
    // iOS never sends "pushToken": expo-notifications reports a new APNs token.
    Events("sessionChange", "streamEvent", "streamError", "streamClose", "pushToken")

    OnCreate {
      Keychain.purgeAfterReinstall()
      let emit: @Sendable () -> Void = { [weak self] in
        self?.sendEvent("sessionChange", ["signedIn": false, "reason": "revoked"])
      }
      Task { await CloudSession.shared.setRevokedHandler(emit) }
    }

    // A new JavaScript runtime numbers its streams from 1 again, so the old ones must end first.
    OnDestroy {
      BridgeClientHolder.shared.closeStreams()
    }

    // Throws `credentials_locked` before the first unlock after a restart. That is not signed out.
    AsyncFunction("getSession") { () -> [String: Any] in
      guard let session = try StoredSession.load(), try DeviceKey.load() != nil else {
        return ["signedIn": false, "deviceId": NSNull(), "accountId": NSNull(), "account": NSNull()]
      }
      let account: Any = session.accountJSON
        .flatMap { try? JSONSerialization.jsonObject(with: Data($0.utf8)) } ?? NSNull()
      return ["signedIn": true, "deviceId": session.deviceID, "accountId": session.accountID, "account": account]
    }

    AsyncFunction("beginAuthorize") { (provider: String, purpose: String) async throws -> [String: String] in
      try await AuthFlow.shared.beginAuthorize(provider: provider, purpose: purpose)
    }

    AsyncFunction("openAuthSession") { (url: URL, ephemeral: Bool) async throws -> [String: String] in
      try await AuthFlow.shared.openAuthSession(url: url, ephemeral: ephemeral)
    }

    AsyncFunction("completeAuthorize") { (callbackUrl: URL, device: [String: String]) async throws -> [String: Any] in
      let result = try await AuthFlow.shared.completeAuthorize(callbackURL: callbackUrl, device: device)
      self.emitSignedInIfEnrolled(result)
      return result
    }

    AsyncFunction("cancelAuthorize") { () async in
      await AuthFlow.shared.cancel()
    }

    AsyncFunction("signInWithApple") { (purpose: String, device: [String: String]) async throws -> [String: Any] in
      let result = try await AuthFlow.shared.signInWithApple(purpose: purpose, device: device)
      self.emitSignedInIfEnrolled(result)
      return result
    }

    AsyncFunction("submitReauthEmailCode") { (code: String) async throws in
      try await AuthFlow.shared.submitEmailCode(code)
    }

    AsyncFunction("cloudFetch") { (request: [String: Any]) async throws -> [String: Any] in
      let method = (request["method"] as? String ?? "GET").uppercased()
      let path = request["path"] as? String ?? ""
      guard CloudRoutes.allowsJavaScript(method: method, path: path) else {
        throw BridgeFailure("invalid_request", "This cloud route is not available to JavaScript.")
      }
      var headers = request["headers"] as? [String: String] ?? [:]
      for name in headers.keys where ["authorization", "dpop", "cookie"].contains(name.lowercased()) {
        headers.removeValue(forKey: name)
      }
      let body = (request["body"] as? String).map { Data($0.utf8) }
      let response = try await CloudSession.shared.send(
        method: method, path: path, headers: headers, body: body, auth: .device)
      return [
        "status": response.status, "headers": response.headers,
        "body": String(decoding: response.body, as: UTF8.self),
      ]
    }

    AsyncFunction("connectComputer") { (computerId: String, origin: String, rootPin: String) async throws in
      try await self.runBlocking {
        try BridgeClientHolder.shared.current().connect(computerId, origin: origin, rootPin: rootPin)
      }
    }

    AsyncFunction("bridgeRequest") { (computerId: String, requestJson: String) async throws -> String in
      try await self.runBlocking {
        let data = try BridgeClientHolder.shared.current().request(computerId, requestJSON: Data(requestJson.utf8))
        return String(decoding: data, as: UTF8.self)
      }
    }

    AsyncFunction("openStream") {
      (streamId: Int, computerId: String, path: String, lastEventId: String?) async throws in
      try await self.runBlocking {
        let sink = StreamForwarder(streamID: streamId) { [weak self] name, body in self?.sendEvent(name, body) }
        try BridgeClientHolder.shared.openStream(
          streamId, computerID: computerId, path: path, lastEventID: lastEventId ?? "", sink: sink)
      }
    }

    Function("closeStream") { (streamId: Int) in
      BridgeClientHolder.shared.closeStream(streamId)
    }

    Function("suspend") {
      BridgeClientHolder.shared.suspend()
    }

    Function("resume") {
      BridgeClientHolder.shared.resume()
    }

    AsyncFunction("generatePushKey") { () -> [String: String] in
      try PushKey.generate()
    }

    AsyncFunction("pushPublicKey") { () -> [String: String]? in
      try PushKey.publicJWK()
    }

    AsyncFunction("signPushAttestation") { () -> String in
      guard let key = try DeviceKey.load(), let session = try StoredSession.load() else { throw CloudSession.signedOut }
      return try PushKey.attestation(deviceKey: key, deviceID: session.deviceID)
    }

    AsyncFunction("deletePushKey") {
      PushKey.delete()
    }

    Function("setVisibleSession") { (_: String?, _: String?) in
      // iOS asks the notification handler in JavaScript before it shows a banner in the open app.
    }

    Function("setLocale") { (locale: String) in
      AppLocale.set(locale)
    }

    AsyncFunction("signOut") { () async -> [String: Any] in
      let revoked = await self.revokeSelf()
      // Local cleanup runs whatever the revoke result is (Business Rule 1).
      await CloudSession.shared.wipe()
      self.sendEvent("sessionChange", ["signedIn": false, "reason": "signed_out"])
      return ["revoked": revoked]
    }

    AsyncFunction("storageKey") { () -> String in
      try StorageKey.current()
    }

    Function("setSecureRecents") { (_: Bool) in
      // iOS takes the app-switcher snapshot from the UI; the JavaScript cover handles it.
    }
  }

  /// `DELETE /v1/devices/{self}` revokes the device, its keys, its sessions, and its push
  /// registration. No logout call follows it (Business Rule 1).
  private func revokeSelf() async -> Bool {
    do {
      guard let session = try StoredSession.load() else { return false }
      let id = session.deviceID.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? session.deviceID
      let response = try await CloudSession.shared.send(method: "DELETE", path: "/v1/devices/\(id)", auth: .device)
      return (200..<300).contains(response.status) || response.status == 404
    } catch let failure as BridgeFailure where failure.code == "signed_out" {
      return true
    } catch {
      return false
    }
  }

  private func emitSignedInIfEnrolled(_ result: [String: Any]) {
    if result["kind"] as? String == "enrolled" {
      sendEvent("sessionChange", ["signedIn": true, "reason": "signed_in"])
    }
  }

  /// Go calls block for up to the request timeout; keep them off the module queue.
  private func runBlocking<T>(_ body: @escaping () throws -> T) async throws -> T {
    try await withCheckedThrowingContinuation { continuation in
      blockingQueue.async {
        do {
          continuation.resume(returning: try body())
        } catch {
          continuation.resume(throwing: BridgeFailure.fromGo(error))
        }
      }
    }
  }
}
