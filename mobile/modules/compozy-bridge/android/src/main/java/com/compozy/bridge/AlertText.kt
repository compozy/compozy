package com.compozy.bridge

import android.content.Context
import org.json.JSONObject

/**
 * The words of a notification in the language of the app. The config plugin copies them from the
 * message catalog into an asset (`plugin/alertText.js`). `AlertText.swift` is the iOS copy.
 */
class AlertText(context: Context) {
  private val words: JSONObject = run {
    val tables = context.assets.open(ASSET).bufferedReader().use { JSONObject(it.readText()) }
    val locale = stored(context)?.takeIf(tables::has) ?: preferred(context, tables.keys().asSequence().toList())
    tables.getJSONObject(locale)
  }

  val needsYouChannel: String get() = words.getString("channel_needs_you")
  val finishedChannel: String get() = words.getString("channel_finished")
  val noticeChannel: String get() = words.getString("channel_notice")

  /** The title without the session. No computer name means that the title must not show one. */
  fun title(kind: String, computer: String?): String =
    if (computer.isNullOrEmpty()) {
      words.getString("alert_${kind}_anonymous")
    } else {
      words.getString("alert_$kind").replace("{computer}", computer)
    }

  /** The body when the computer sends no text of the request. */
  fun body(kind: String): String = words.optString("alert_${kind}_body")

  companion object {
    private const val ASSET = "compozy_alert_text.json"
    private const val PREFERENCES = "com.compozy.bridge.notifications"
    private const val KEY_LOCALE = "compozy.locale"
    private const val BASE = "en"

    /** Stores the language that the user selected in the app: `en` or `pt-BR`. */
    fun setLocale(context: Context, locale: String) =
      preferences(context).edit().putString(KEY_LOCALE, locale).apply()

    private fun stored(context: Context): String? = preferences(context).getString(KEY_LOCALE, null)

    private fun preferences(context: Context) = context.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE)

    /** The language of the phone, with the rule of `resolveLocale` in `packages/i18n`. */
    private fun preferred(context: Context, locales: List<String>): String {
      val languages = context.resources.configuration.locales
      for (index in 0 until languages.size()) {
        val language = languages[index].toLanguageTag()
        val match = locales.firstOrNull { it.equals(language, ignoreCase = true) }
          ?: locales.sorted().firstOrNull { primary(it) == primary(language) }
        if (match != null) return match
      }
      return BASE
    }

    private fun primary(tag: String) = tag.substringBefore('-').lowercase()
  }
}
