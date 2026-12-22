import ExpoModulesCore
import UIKit
import UserNotifications

/// Removes the notification of a request that was answered on another device (US-023.AC-1). The cloud
/// sends a background push with the kind `resolved`. iOS decides whether it wakes the app for it.
public final class PushDismissalSubscriber: ExpoAppDelegateSubscriber {
  public func application(
    _ application: UIApplication,
    didReceiveRemoteNotification userInfo: [AnyHashable: Any],
    fetchCompletionHandler completionHandler: @escaping (UIBackgroundFetchResult) -> Void
  ) {
    guard let routing = userInfo["compozy"] as? [String: Any],
      routing["kind"] as? String == "resolved",
      let requestID = routing["request_id"] as? String, !requestID.isEmpty
    else {
      completionHandler(.noData)
      return
    }
    let center = UNUserNotificationCenter.current()
    center.getDeliveredNotifications { delivered in
      // A newer request of the same session has another ID, so its notification stays.
      let answered = delivered.map(\.request).filter { request in
        let shown = request.content.userInfo["compozy"] as? [String: Any]
        return shown?["request_id"] as? String == requestID
      }
      center.removeDeliveredNotifications(withIdentifiers: answered.map(\.identifier))
      // The removal runs in the background. This second read ends after it, so iOS does not suspend
      // the app too early.
      center.getDeliveredNotifications { _ in
        completionHandler(answered.isEmpty ? .noData : .newData)
      }
    }
  }
}
