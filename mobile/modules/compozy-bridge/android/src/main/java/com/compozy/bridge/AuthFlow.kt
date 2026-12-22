package com.compozy.bridge

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.browser.customtabs.CustomTabsIntent
import androidx.browser.customtabs.ExperimentalEphemeralBrowsing
import java.util.concurrent.atomic.AtomicReference
import org.json.JSONObject

/**
 * Provider sign-in on Android (ADR-005): Google, GitHub, and Apple through a Custom Tab with PKCE.
 * The universal-link callback reaches the app as an App Link, and JavaScript passes it to
 * [complete]. The PKCE verifier and every token stay in native memory.
 */
class AuthFlow(private val context: Context, private val cloud: CloudSession) {
  private data class Attempt(val purpose: String, val verifier: String, val state: String, val createdAt: Long) {
    override fun toString() = "Attempt(redacted)"
  }

  /** One callback consumes the attempt, so a replayed callback finds none. */
  private val attempt = AtomicReference<Attempt?>()

  fun begin(provider: String, purpose: String): Map<String, String> {
    if (provider !in setOf("github", "google", "apple")) throw BridgeFailure("invalid_request", "Unknown sign-in provider.")
    if (purpose !in setOf("enroll", "reauth")) throw BridgeFailure("invalid_request", "Unknown sign-in purpose.")
    val verifier = Jws.randomToken(32)
    val state = Jws.randomToken(16)
    val challenge = Jws.base64Url(Jws.sha256(verifier.toByteArray()))
    val url = Uri.parse(cloud.config.cloudOrigin + "/v1/mobile/authorize").buildUpon()
      .appendQueryParameter("provider", provider)
      .appendQueryParameter("purpose", purpose)
      .appendQueryParameter("redirect_uri", cloud.config.redirectUri)
      .appendQueryParameter("code_challenge", challenge)
      .appendQueryParameter("code_challenge_method", "S256")
      .appendQueryParameter("state", state)
      .build()
    attempt.set(Attempt(purpose, verifier, state, System.currentTimeMillis()))
    return mapOf("url" to url.toString(), "state" to state)
  }

  fun cancel() {
    attempt.set(null)
  }

  /** Opens a Custom Tab, ephemeral where the browser supports it (Business Rule 5). */
  @androidx.annotation.OptIn(ExperimentalEphemeralBrowsing::class)
  fun open(activity: Activity?, url: String, ephemeral: Boolean) {
    val builder = CustomTabsIntent.Builder().setShowTitle(true)
    if (ephemeral) {
      runCatching { builder.setEphemeralBrowsingEnabled(true) }
    }
    val intent = builder.build()
    if (activity != null) {
      intent.launchUrl(activity, Uri.parse(url))
    } else {
      intent.intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
      intent.launchUrl(context, Uri.parse(url))
    }
  }

  suspend fun complete(callbackUrl: String, device: Map<String, String>): Map<String, Any> {
    val current = attempt.getAndSet(null) ?: throw BridgeFailure("invalid_grant", "No sign-in is in progress.")
    if (System.currentTimeMillis() - current.createdAt > 600_000) {
      throw BridgeFailure("invalid_grant", "The sign-in took too long. Try again.")
    }
    val uri = Uri.parse(callbackUrl)
    if (uri.getQueryParameter("state") != current.state) {
      throw BridgeFailure("invalid_grant", "The sign-in response does not match this attempt.")
    }
    uri.getQueryParameter("error")?.let { error ->
      throw BridgeFailure(if (BridgeFailure.isCode(error)) error else "sign_in_failed", "Sign-in failed.")
    }
    val code = uri.getQueryParameter("code")?.ifEmpty { null } ?: throw BridgeFailure("invalid_grant", "The sign-in response has no code.")
    val redeem = JSONObject()
      .put("code", code)
      .put("code_verifier", current.verifier)
      .put("redirect_uri", cloud.config.redirectUri)
    if (current.purpose == "reauth") {
      val response = cloud.send("POST", "/v1/mobile/reauth", body = redeem.toString(), auth = CloudAuth.Device)
      return reauthResult(response)
    }
    return enroll(redeem, device)
  }

  suspend fun submitEmailCode(code: String) {
    val response = cloud.send(
      "POST", "/v1/mobile/reauth/email-code", body = JSONObject().put("code", code).toString(), auth = CloudAuth.Device,
    )
    if (response.status !in 200..299) throw response.failure()
  }

  private suspend fun enroll(body: JSONObject, device: Map<String, String>): Map<String, Any> {
    val enrollment = cloud.beginEnrollment()
    body.put("public_jwk", enrollment.key.jwk)
      .put("name", device["name"] ?: android.os.Build.MODEL)
      .put("model", device["model"] ?: android.os.Build.MODEL)
      .put("platform", "android")
    try {
      val response = cloud.send("POST", "/v1/mobile/token", body = body.toString(), auth = CloudAuth.Proof(enrollment.key))
      val json = response.json
      if (response.status != 200 || json == null) throw response.failure()
      val session = cloud.adopt(json, enrollment)
      return mapOf("kind" to "enrolled", "deviceId" to session.deviceId, "account" to jsonToMap(json.optJSONObject("account") ?: JSONObject()))
    } catch (error: Throwable) {
      cloud.abandon(enrollment)
      throw error
    }
  }

  private fun reauthResult(response: CloudResponse): Map<String, Any> = when (response.status) {
    200, 204 -> mapOf("kind" to "fresh")
    202 -> mapOf("kind" to "email_code", "sentTo" to (response.json?.optString("sent_to") ?: ""))
    else -> throw response.failure()
  }
}

/** Converts a JSONObject to plain maps and lists for the Expo bridge. */
fun jsonToMap(obj: JSONObject): Map<String, Any?> = obj.keys().asSequence().associateWith { key -> jsonValue(obj.get(key)) }

private fun jsonValue(value: Any?): Any? = when (value) {
  JSONObject.NULL -> null
  is JSONObject -> jsonToMap(value)
  is org.json.JSONArray -> (0 until value.length()).map { jsonValue(value.get(it)) }
  else -> value
}
