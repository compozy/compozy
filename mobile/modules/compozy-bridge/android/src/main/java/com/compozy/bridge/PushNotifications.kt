package com.compozy.bridge

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock

/**
 * Draws the notifications of the app (US-020, US-022, US-023). One notification shows for each
 * computer and session: the tag is the group key of the cloud. A newer event replaces the older one.
 *
 * The notifications of one channel are one Android group. Android makes a group by itself when the
 * app makes none. A tap on that group opens no screen and removes every notification.
 *
 * It never logs: the payload, the text, and the key are private.
 */
object PushNotifications {
  private const val CHANNEL_NEEDS_YOU = "needs_you"
  private const val CHANNEL_FINISHED = "finished"
  private const val CHANNEL_NOTICE = "notice"
  /** The tag separates the notifications, so one number is enough. */
  private const val NOTIFICATION_ID = 1
  /** The summary of a group. Its tag is the group, which is the ID of the channel. */
  private const val SUMMARY_ID = 2
  private const val EXTRA_SEQ = "com.compozy.app.push.seq"
  private const val EXTRA_REQUEST = "com.compozy.app.push.request_id"
  /** The [LINK_FIELDS] of the notification. */
  private const val EXTRA_LINK = "com.compozy.app.push.link"
  /** The fields that the app needs to open the exact screen. They are IDs, never content. */
  private val LINK_FIELDS = listOf("event_id", "kind", "computer_id", "workspace_id", "session_id", "request_id")
  /** The kind in the link of a summary: `needs_you_list`, `finished_list` or `notice_list`. */
  private const val LIST_SUFFIX = "_list"

  /** The kinds with their own words in [AlertText]. Each other kind uses the words of `needs_you`. */
  private val KNOWN_KINDS = setOf("finished", "notice", "reminder", "test")

  /** Android applies a change much sooner than this. */
  private const val SETTLE_MS = 5_000L

  /** The last change of a tag. [notification] is null after a removal, which keeps its [seq]. */
  private class Change(val notification: Notification?, val seq: Long) {
    val at = SystemClock.elapsedRealtime()
  }

  /**
   * The last changes by tag. Android applies a change later. Until then its own list can hold a
   * removed notification, and can miss a new one.
   */
  private val changes = HashMap<String, Change>()

  /**
   * Android keeps the user's settings of a channel. A repeated call changes only the names, so it
   * also applies a new language of the app.
   */
  fun createChannels(context: Context, words: AlertText = AlertText(context)) {
    val needsYou =
      NotificationChannel(CHANNEL_NEEDS_YOU, words.needsYouChannel, NotificationManager.IMPORTANCE_HIGH)
    val finished =
      NotificationChannel(CHANNEL_FINISHED, words.finishedChannel, NotificationManager.IMPORTANCE_DEFAULT)
    val notice =
      NotificationChannel(CHANNEL_NOTICE, words.noticeChannel, NotificationManager.IMPORTANCE_DEFAULT)
    manager(context).createNotificationChannels(listOf(needsYou, finished, notice))
  }

  /** An unknown kind comes from a newer cloud. It shows as a request, so no push is lost. */
  private fun channelOf(kind: String?): String = when (kind) {
    "finished" -> CHANNEL_FINISHED
    "notice" -> CHANNEL_NOTICE
    else -> CHANNEL_NEEDS_YOU
  }

  @Synchronized
  fun clear(context: Context) {
    changes.clear()
    manager(context).cancelAll()
  }

  @Synchronized
  fun receive(context: Context, data: Map<String, String>) {
    // Token deletion can fail offline. Drop even a generic alert for an old sign-in.
    if (SignOutMark(context).isSet) return
    val active = runCatching { SecureStore(context).loadSession()?.deviceId }.getOrNull() ?: return
    if (data["device_id"]?.let { it != active } == true) return
    val tag = data["group_key"]?.takeIf { it.isNotEmpty() } ?: return
    if (data["kind"] == "resolved") {
      dismiss(context, tag, data["request_id"])
      return
    }
    if (VisibleSession.shows(data["computer_id"], data["session_id"])) return
    val seq = data["seq"]?.toLongOrNull() ?: 0
    // FCM does not keep the order. An older event must not replace a newer one.
    val previous = current(context, tag)
    if (seq < (changes[tag]?.seq ?: previous?.extras?.getLong(EXTRA_SEQ) ?: 0)) return
    val words = AlertText(context)
    createChannels(context, words)
    val channel = channelOf(data["kind"])
    val next = build(context, channel, seq, data, words)
    manager(context).notify(tag, NOTIFICATION_ID, next)
    changes[tag] = Change(next, seq)
    manager(context).notify(channel, SUMMARY_ID, summary(context, channel, data["event_id"], words))
    // A session that finished its turn left the group of the requests.
    if (previous != null && previous.group != channel) removeEmptySummary(context, previous.group)
  }

  /** Removes the notification only when it still shows the answered request. */
  private fun dismiss(context: Context, tag: String, requestId: String?) {
    if (requestId.isNullOrEmpty()) return
    val shown = current(context, tag) ?: return
    if (shown.extras.getString(EXTRA_REQUEST) != requestId) return
    remove(context, tag, shown)
  }

  private fun remove(context: Context, tag: String, shown: Notification) {
    manager(context).cancel(tag, NOTIFICATION_ID)
    changes[tag] = Change(null, shown.extras.getLong(EXTRA_SEQ))
    removeEmptySummary(context, shown.group)
  }

  /** The [LINK_FIELDS] of each notification that shows now. */
  @Synchronized
  fun delivered(context: Context): List<Map<String, String>> =
    shownTags(context).mapNotNull { tag -> current(context, tag)?.let { linkFields(it) } }

  /** Removes the notifications of these events. A newer event of the same session stays. */
  @Synchronized
  fun dismissEvents(context: Context, eventIds: List<String>) {
    for (tag in shownTags(context)) {
      val shown = current(context, tag) ?: continue
      val eventId = linkFields(shown)["event_id"] ?: continue
      if (eventId in eventIds) remove(context, tag, shown)
    }
  }

  private fun shownTags(context: Context): List<String> =
    manager(context).activeNotifications.filter { it.id == NOTIFICATION_ID }.mapNotNull { it.tag }

  private fun linkFields(shown: Notification): Map<String, String> {
    val link = shown.extras.getBundle(EXTRA_LINK) ?: return emptyMap()
    return LINK_FIELDS.mapNotNull { field -> link.getString(field)?.let { field to it } }.toMap()
  }

  /**
   * Android shows a summary without notifications as a notification. The removal of a summary also
   * removes its notifications, so a new one that Android did not list yet must count. The user can
   * swipe that new one away, so a second check runs when the list of Android is correct.
   */
  @Synchronized
  private fun removeEmptySummary(context: Context, group: String?) {
    if (group == null) return
    forgetSettled()
    val settled = manager(context).activeNotifications.filter { it.id == NOTIFICATION_ID && it.tag !in changes }
    if (settled.any { it.notification.group == group }) return
    if (changes.values.any { it.notification?.group == group }) {
      Handler(Looper.getMainLooper()).postDelayed({ removeEmptySummary(context, group) }, SETTLE_MS)
      return
    }
    manager(context).cancel(group, SUMMARY_ID)
  }

  /** The notification of a tag now: the last change, or the list of Android when no change is recent. */
  private fun current(context: Context, tag: String): Notification? {
    forgetSettled()
    changes[tag]?.let { return it.notification }
    return manager(context).activeNotifications.firstOrNull { it.tag == tag && it.id == NOTIFICATION_ID }?.notification
  }

  private fun forgetSettled() {
    val now = SystemClock.elapsedRealtime()
    changes.values.removeAll { now - it.at >= SETTLE_MS }
  }

  /**
   * The parent of a group. Android shows it only for two or more notifications, and writes most of
   * its text from them. A tap opens the list and removes the group: the list shows the same items.
   */
  private fun summary(context: Context, channel: String, eventId: String?, words: AlertText): Notification {
    val title = when (channel) {
      CHANNEL_FINISHED -> words.finishedChannel
      CHANNEL_NOTICE -> words.noticeChannel
      else -> words.needsYouChannel
    }
    // The app opens an event one time, so the summary needs an ID that no notification has.
    val link = mapOf("event_id" to "list:$eventId", "kind" to channel + LIST_SUFFIX)
    return base(context, channel, title)
      // The name of the channel is not private.
      .setVisibility(Notification.VISIBILITY_PUBLIC)
      .setGroupSummary(true)
      // The notifications make the sound, never the summary.
      .setGroupAlertBehavior(Notification.GROUP_ALERT_CHILDREN)
      .setContentIntent(openApp(context, link))
      .setAutoCancel(true)
      .build()
  }

  private fun build(
    context: Context, channel: String, seq: Long, data: Map<String, String>, words: AlertText,
  ): Notification {
    val kind = data["kind"].takeIf { it in KNOWN_KINDS } ?: "needs_you"
    val generic = words.title(kind, data["computer"])
    // A test holds no text of a session, so the title of the app is complete.
    val text = if (kind == "test") null else decrypt(context, data["jwe"])
    val body = text?.body?.ifEmpty { words.body(kind) }
    val extras = Bundle().apply {
      putLong(EXTRA_SEQ, seq)
      putString(EXTRA_REQUEST, data["request_id"])
      putBundle(EXTRA_LINK, Bundle().apply { for (field in LINK_FIELDS) putString(field, data[field]) })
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
      // This gives the alert to the summary, which makes none. So no sound and no vibration.
      builder.setGroupAlertBehavior(Notification.GROUP_ALERT_SUMMARY)
    }
    return builder.build()
  }

  private fun base(context: Context, channel: String, title: String): Notification.Builder =
    Notification.Builder(context, channel)
      .setSmallIcon(R.drawable.compozy_notification)
      .setColor(context.getColor(R.color.compozy_notification))
      .setGroup(channel)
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
