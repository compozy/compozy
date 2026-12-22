package com.compozy.bridge

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle

/**
 * Draws the notifications of the app (US-020, US-022, US-023). One notification shows for each
 * computer and session: the tag is the group key of the cloud. A newer event replaces the older one.
 *
 * It never logs: the payload, the text, and the key are private.
 */
object PushNotifications {
  private const val CHANNEL_NEEDS_YOU = "needs_you"
  private const val CHANNEL_FINISHED = "finished"
  /** The tag separates the notifications, so one number is enough. */
  private const val NOTIFICATION_ID = 1
  private const val EXTRA_SEQ = "com.compozy.app.push.seq"
  private const val EXTRA_REQUEST = "com.compozy.app.push.request_id"
  /** The fields that the app needs to open the exact screen. They are IDs, never content. */
  private val LINK_FIELDS = listOf("event_id", "kind", "computer_id", "workspace_id", "session_id", "request_id")

  /**
   * Android keeps the user's settings of a channel. A repeated call changes only the names, so it
   * also applies a new language of the app.
   */
  fun createChannels(context: Context, words: AlertText = AlertText(context)) {
    val needsYou =
      NotificationChannel(CHANNEL_NEEDS_YOU, words.needsYouChannel, NotificationManager.IMPORTANCE_HIGH)
    val finished =
      NotificationChannel(CHANNEL_FINISHED, words.finishedChannel, NotificationManager.IMPORTANCE_DEFAULT)
    manager(context).createNotificationChannels(listOf(needsYou, finished))
  }

  @Synchronized
  fun receive(context: Context, data: Map<String, String>) {
    val group = data["group_key"]?.takeIf { it.isNotEmpty() } ?: return
    if (data["kind"] == "resolved") {
      dismiss(context, group, data["request_id"])
      return
    }
    if (VisibleSession.shows(data["computer_id"], data["session_id"])) return
    val seq = data["seq"]?.toLongOrNull() ?: 0
    // FCM does not keep the order. An older event must not replace a newer one.
    if (seq < (shown(context, group)?.extras?.getLong(EXTRA_SEQ) ?: 0)) return
    val words = AlertText(context)
    createChannels(context, words)
    manager(context).notify(group, NOTIFICATION_ID, build(context, group, seq, data, words))
  }

  /** Removes the notification only when it still shows the answered request. */
  private fun dismiss(context: Context, group: String, requestId: String?) {
    if (requestId.isNullOrEmpty()) return
    if (shown(context, group)?.extras?.getString(EXTRA_REQUEST) != requestId) return
    manager(context).cancel(group, NOTIFICATION_ID)
  }

  private fun shown(context: Context, group: String): Notification? =
    manager(context).activeNotifications.firstOrNull { it.tag == group && it.id == NOTIFICATION_ID }?.notification

  private fun build(
    context: Context, group: String, seq: Long, data: Map<String, String>, words: AlertText,
  ): Notification {
    val kind = data["kind"].takeIf { it == "finished" || it == "test" } ?: "needs_you"
    val channel = if (kind == "finished") CHANNEL_FINISHED else CHANNEL_NEEDS_YOU
    val generic = words.title(kind, data["computer"])
    // A test holds no text of a session, so the title of the app is complete.
    val text = if (kind == "test") null else decrypt(context, data["jwe"])
    val body = text?.body?.ifEmpty { words.body(kind) }
    val extras = Bundle().apply {
      putLong(EXTRA_SEQ, seq)
      putString(EXTRA_REQUEST, data["request_id"])
    }
    // The public version shows on a lock screen that hides private text.
    val publicVersion = base(context, channel, generic).build()
    val builder = base(context, channel, text?.title ?: generic)
      .setVisibility(Notification.VISIBILITY_PRIVATE)
      .setPublicVersion(publicVersion)
      .setContentIntent(openApp(context, data))
      .setAutoCancel(true)
      .addExtras(extras)
    if (!body.isNullOrEmpty()) {
      builder.setContentText(body).setStyle(Notification.BigTextStyle().bigText(body))
    }
    if (data["silent"] == "1") {
      // The alert belongs to a group summary that does not exist, so no sound and no vibration.
      builder.setGroup(group).setGroupAlertBehavior(Notification.GROUP_ALERT_SUMMARY)
    }
    return builder.build()
  }

  private fun base(context: Context, channel: String, title: String): Notification.Builder =
    Notification.Builder(context, channel)
      .setSmallIcon(R.drawable.compozy_notification)
      .setColor(context.getColor(R.color.compozy_notification))
      .setContentTitle(title)

  /** Null keeps the generic title (US-022.AC-2). */
  private fun decrypt(context: Context, envelope: String?): PushText? {
    if (envelope.isNullOrEmpty()) return null
    return runCatching { PushKey.loadPrivateKey(context)?.let { PushEnvelope.open(envelope, it) } }.getOrNull()
  }

  /** `notification-open.ts` reads this link, also after a cold start. */
  private fun openApp(context: Context, data: Map<String, String>): PendingIntent? {
    val activity = context.packageManager.getLaunchIntentForPackage(context.packageName)?.component ?: return null
    val link = Uri.Builder().scheme("compozy").authority("notification")
    for (field in LINK_FIELDS) data[field]?.let { link.appendQueryParameter(field, it) }
    val intent = Intent(Intent.ACTION_VIEW, link.build())
      .setComponent(activity)
      .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
    return PendingIntent.getActivity(
      context, 0, intent, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
    )
  }

  private fun manager(context: Context): NotificationManager =
    context.getSystemService(NotificationManager::class.java)
}
