import Foundation

/// Cloud routes that JavaScript may call through `cloudFetch`. The list is the cloud's mobile
/// operation set without the routes that return or consume a credential: sign-in, session
/// refresh and logout, re-authentication, and computer grants. Native code calls those itself.
enum CloudRoutes {
  private static let allowed: [(method: String, segments: [String])] = [
    ("GET", ["v1", "account"]),
    ("DELETE", ["v1", "account"]),
    ("GET", ["v1", "devices"]),
    ("GET", ["v1", "devices", "{id}"]),
    ("DELETE", ["v1", "devices", "{id}"]),
    ("PUT", ["v1", "devices", "self", "push"]),
    ("DELETE", ["v1", "devices", "self", "push"]),
    ("GET", ["v1", "computers"]),
    ("POST", ["v1", "billing", "store-purchase-intent"]),
    ("POST", ["v1", "billing", "store-sync"]),
  ]

  /// True for an exact route match. The path has only plain segments, so a dot segment, an empty
  /// segment, or a percent escape cannot reach another route after URL normalization.
  static func allowsJavaScript(method: String, path: String) -> Bool {
    guard !path.contains("#"), path.hasPrefix("/") else { return false }
    let route = path.split(separator: "?", maxSplits: 1, omittingEmptySubsequences: false)[0]
    let segments = route.dropFirst().split(separator: "/", omittingEmptySubsequences: false).map(String.init)
    guard segments.allSatisfy(isPlainSegment) else { return false }
    return allowed.contains { candidate in
      candidate.method == method && candidate.segments.count == segments.count
        && zip(candidate.segments, segments).allSatisfy { $0 == "{id}" || $0 == $1 }
    }
  }

  private static func isPlainSegment(_ segment: String) -> Bool {
    segment != "." && segment != ".."
      && segment.range(of: "^[A-Za-z0-9._~-]+$", options: .regularExpression) != nil
  }
}
