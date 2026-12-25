import Foundation
import Mobilebridge
import UIKit

/// Issues computer grants with the native cloud session. Go calls it on its own threads and may
/// start a second call for a computer while the first one still runs, so it keeps no state.
///
/// gomobile returns a Go string as `NSString * _Nonnull`, and Swift imports an Objective-C method
/// as `throws` only when its result is nullable. So this method reports a failure through `error`.
final class CloudGrantSource: NSObject, MobilebridgeGrantSourceProtocol {
  /// Go stops waiting after 45 seconds and ignores a late result.
  private static let deadline: DispatchTimeInterval = .seconds(45)

  func grant(_ computerID: String?, error: NSErrorPointer) -> String {
    switch request(computerID ?? "") {
    case .success(let grant):
      return grant
    case .failure(let failure):
      // mobilebridge reads "<code>: <message>" from the error text.
      error?.pointee = NSError(
        domain: "compozy.bridge", code: 1,
        userInfo: [NSLocalizedDescriptionKey: "\(failure.code): \(failure.reason)"])
      return ""
    }
  }

  private func request(_ computerID: String) -> Result<String, BridgeFailure> {
    guard computerID.range(of: "^[A-Za-z0-9_-]+$", options: .regularExpression) != nil else {
      return .failure(BridgeFailure("invalid_request", "A computer ID is required."))
    }
    let done = DispatchSemaphore(value: 0)
    let box = GrantResultBox()
    let task = Task.detached {
      box.result = await Self.issue(computerID)
      done.signal()
    }
    guard done.wait(timeout: .now() + Self.deadline) == .success else {
      task.cancel()
      return .failure(BridgeFailure("grant_unavailable", "Compozy Cloud did not answer in time."))
    }
    return box.result
  }

  private static func issue(_ computerID: String) async -> Result<String, BridgeFailure> {
    do {
      let body = try JSONSerialization.data(withJSONObject: ["route": "cloud"])
      let response = try await CloudSession.shared.send(
        method: "POST", path: "/v1/computers/\(computerID)/grants", body: body, auth: .device)
      guard (200..<300).contains(response.status), let grant = response.json?["grant"] as? String, !grant.isEmpty
      else { return .failure(response.failure()) }
      return .success(grant)
    } catch {
      return .failure(BridgeFailure.fromGo(error))
    }
  }
}

/// Carries one result across the semaphore. The reader reads it only after `signal`.
private final class GrantResultBox: @unchecked Sendable {
  var result: Result<String, BridgeFailure> = .failure(CloudHTTP.unreachable)
}

/// Forwards Go stream callbacks to JavaScript events, tagged with the JavaScript stream ID. Go
/// makes every call of one stream on one goroutine, and Expo queues events to the JavaScript
/// thread in call order, so the order holds.
final class StreamForwarder: NSObject, MobilebridgeStreamSinkProtocol {
  private let streamID: Int
  private let emit: (String, [String: Any]) -> Void

  init(streamID: Int, emit: @escaping (String, [String: Any]) -> Void) {
    self.streamID = streamID
    self.emit = emit
  }

  func onEvent(_ id: String?, event: String?, data: Data?) {
    emit("streamEvent", [
      "streamId": streamID,
      "id": id ?? "",
      "event": event ?? "message",
      "data": data.map { String(decoding: $0, as: UTF8.self) } ?? "",
    ])
  }

  func onError(_ code: String?, message: String?) {
    emit("streamError", ["streamId": streamID, "code": code ?? "stream_failed", "message": message ?? ""])
  }

  func onClose() {
    BridgeClientHolder.shared.streamEnded(streamID)
    emit("streamClose", ["streamId": streamID])
  }
}

/// One request to iOS to keep the app running after it leaves the screen. iOS can take the time back.
@MainActor
private final class BackgroundTime {
  private var task = UIBackgroundTaskIdentifier.invalid

  init() {
    task = UIApplication.shared.beginBackgroundTask(withName: "compozy.bridge.drain") { [weak self] in
      self?.end()
    }
  }

  func end() {
    guard task != .invalid else { return }
    UIApplication.shared.endBackgroundTask(task)
    task = .invalid
  }
}

/// Owns the gomobile client. It is created for the current device key and dropped on sign-out.
/// The lock guards the two fields only. No Go call runs while the lock is held, except the
/// constructor, because Go may call back into this type.
final class BridgeClientHolder: @unchecked Sendable {
  static let shared = BridgeClientHolder()

  private enum Slot {
    /// Reserved: Go is opening the stream.
    case opening
    case open(MobilebridgeStream)
  }

  private let lock = NSLock()
  private var client: MobilebridgeClient?
  private var streams: [Int: Slot] = [:]
  private let grants = CloudGrantSource()

  /// Returns the client for the current device key, or throws `signed_out`.
  func current() throws -> MobilebridgeClient {
    try lock.withLock { try currentLocked() }
  }

  private func currentLocked() throws -> MobilebridgeClient {
    if let client { return client }
    guard let key = try DeviceKey.load(), let created = MobilebridgeNewClient(key, grants) else {
      throw CloudSession.signedOut
    }
    client = created
    return created
  }

  /// Opens a stream and keeps it until it ends. The ID is reserved before the Go call, so an
  /// `onClose` or a `forget()` that runs during the call is not lost: the stream is then closed.
  func openStream(_ id: Int, computerID: String, path: String, lastEventID: String, sink: StreamForwarder) throws {
    let client = try lock.withLock {
      let client = try currentLocked()
      streams[id] = .opening
      return client
    }
    let stream: MobilebridgeStream
    do {
      stream = try client.stream(computerID, path: path, lastEventID: lastEventID, sink: sink)
    } catch {
      streamEnded(id)
      throw error
    }
    let kept = lock.withLock {
      guard case .opening? = streams[id] else { return false }
      streams[id] = .open(stream)
      return true
    }
    if !kept { stream.close() }
  }

  func closeStream(_ id: Int) {
    if case .open(let stream)? = lock.withLock({ streams.removeValue(forKey: id) }) { stream.close() }
  }

  func streamEnded(_ id: Int) {
    _ = lock.withLock { streams.removeValue(forKey: id) }
  }

  /// Closes every stream of a JavaScript runtime that ended (reload).
  func closeStreams() {
    let open = lock.withLock {
      defer { streams.removeAll() }
      return Array(streams.values)
    }
    Self.close(open)
  }

  /// Go ends reads and streams at once and gives a write in progress, such as a prompt or an approval,
  /// some seconds to finish. iOS stops the app soon after it leaves the screen, so the app asks for
  /// that time.
  func suspend() {
    guard let active = lock.withLock({ client }) else { return }
    active.suspend()
    Task { @MainActor in
      let time = BackgroundTime()
      await Self.awaitDrain(active)
      time.end()
    }
  }

  /// The Go call blocks until the writes are complete, so it runs off the main thread.
  private static func awaitDrain(_ client: MobilebridgeClient) async {
    await withCheckedContinuation { (done: CheckedContinuation<Void, Never>) in
      DispatchQueue.global(qos: .userInitiated).async {
        client.awaitDrain()
        done.resume()
      }
    }
  }

  func resume() { lock.withLock { client }?.resume() }

  /// Drops tunnels, credentials, and streams. Go discards completions that started before. Go
  /// reports `forgotten` to each open stream before `onClose`, so Go closes the streams.
  func forget() {
    let old = lock.withLock {
      defer {
        client = nil
        streams.removeAll()
      }
      return client
    }
    old?.forget()
  }

  private static func close(_ slots: [Slot]) {
    for case .open(let stream) in slots { stream.close() }
  }
}
