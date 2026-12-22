package com.compozy.bridge

import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage

/**
 * Receives every push of the app, also when the app does not run. It takes the place of the service
 * of `expo-notifications`, which declares a lower priority. The messages carry data only, so
 * Android shows nothing by itself.
 */
class PushMessagingService : FirebaseMessagingService() {
  override fun onMessageReceived(message: RemoteMessage) = PushNotifications.receive(applicationContext, message.data)

  override fun onNewToken(token: String) = PushTokens.changed(token)
}

/** Tells a running app about a new token. An app that does not run reads the token at its next start. */
object PushTokens {
  @Volatile var listener: ((String) -> Unit)? = null

  fun changed(token: String) {
    listener?.invoke(token)
  }
}

/** The session on the screen (US-020.AC-3). JavaScript sets it, and the activity state limits it. */
object VisibleSession {
  @Volatile var foreground = false
  @Volatile private var current: Pair<String, String>? = null

  fun set(computerId: String?, sessionId: String?) {
    current = if (computerId != null && sessionId != null) computerId to sessionId else null
  }

  fun shows(computerId: String?, sessionId: String?): Boolean =
    foreground && current?.let { it.first == computerId && it.second == sessionId } == true
}
