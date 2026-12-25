import Foundation

struct CloudResponse: Sendable {
  let status: Int
  let headers: [String: String]
  let body: Data

  var json: [String: Any]? { (try? JSONSerialization.jsonObject(with: body)) as? [String: Any] }

  /// Maps an error body (`{"code","error","reason"}`) to a BridgeFailure.
  func failure() -> BridgeFailure {
    let object = json ?? [:]
    let message = (object["message"] as? String) ?? (object["error"] as? String) ?? ""
    if let code = object["code"] as? String, BridgeFailure.isCode(code) { return BridgeFailure(code, message) }
    if status == 429 { return BridgeFailure("rate_limited", "Too many requests. Try again in a few minutes.") }
    if status >= 500 { return CloudHTTP.unreachable }
    return BridgeFailure("cloud_request_failed", "Compozy Cloud rejected the request (\(status)).")
  }

  /// What the cloud says about this device's session. Only a definitive cloud code ends the
  /// session on this phone: a proxy 403, a wrong clock (`dpop_invalid`), or an outage does not.
  enum Verdict { case usable, expired, suspended, ended }

  var verdict: Verdict {
    guard status == 401 || status == 403 else { return .usable }
    let object = json ?? [:]
    switch object["code"] as? String {
    case "device_revoked": return .ended
    case "account_suspended": return .suspended
    case "reauth_required":
      switch object["reason"] as? String {
      case "device_revoked", "account_deleted": return .ended
      case "account_suspended": return .suspended
      default: return .expired
      }
    default: return .usable
    }
  }
}

/// Sends one request to Compozy Cloud without cookies, cache, or redirects.
struct CloudHTTP: Sendable {
  static var unreachable: BridgeFailure {
    BridgeFailure("cloud_unreachable", "Can't reach CompozyOS. Check your connection and try again.")
  }

  private let session: URLSession = {
    let configuration = URLSessionConfiguration.ephemeral
    configuration.timeoutIntervalForRequest = 15
    configuration.timeoutIntervalForResource = 30
    configuration.httpCookieAcceptPolicy = .never
    configuration.httpShouldSetCookies = false
    configuration.urlCache = nil
    return URLSession(configuration: configuration)
  }()

  func send(url: URL, method: String, headers: [String: String], body: Data?) async throws -> CloudResponse {
    var request = URLRequest(url: url)
    request.httpMethod = method
    request.httpBody = body
    request.setValue("application/json", forHTTPHeaderField: "Accept")
    if body != nil { request.setValue("application/json", forHTTPHeaderField: "Content-Type") }
    for (name, value) in headers { request.setValue(value, forHTTPHeaderField: name) }
    let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String
    request.setValue("ios", forHTTPHeaderField: "X-Compozy-Platform")
    request.setValue(version, forHTTPHeaderField: "X-Compozy-Version")
    let data: Data
    let response: URLResponse
    do {
      (data, response) = try await session.data(for: request, delegate: RedirectRefuser())
    } catch {
      throw Self.unreachable
    }
    guard let http = response as? HTTPURLResponse else { throw Self.unreachable }
    var out: [String: String] = [:]
    for (name, value) in http.allHeaderFields {
      if let name = name as? String, let value = value as? String { out[name.lowercased()] = value }
    }
    return CloudResponse(status: http.statusCode, headers: out, body: data)
  }
}

/// The cloud API never redirects. A followed redirect could carry the Authorization and DPoP
/// headers to another host, so the 3xx response is returned as it is.
private final class RedirectRefuser: NSObject, URLSessionTaskDelegate {
  func urlSession(
    _ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
    newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void
  ) {
    completionHandler(nil)
  }
}
