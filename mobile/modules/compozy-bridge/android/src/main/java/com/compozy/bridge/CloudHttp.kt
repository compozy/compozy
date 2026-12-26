package com.compozy.bridge

import android.content.Context
import android.content.pm.PackageManager
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.CookieJar
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject

/** Build-time settings written into AndroidManifest meta-data by the config plugin. */
data class BridgeConfig(val cloudOrigin: String, val redirectUri: String) {
  companion object {
    fun read(context: Context): BridgeConfig {
      val info = context.packageManager.getApplicationInfo(context.packageName, PackageManager.GET_META_DATA)
      val meta = info.metaData
      return BridgeConfig(
        cloudOrigin = (meta?.getString("com.compozy.bridge.CLOUD_ORIGIN") ?: "https://cloud.compozy.com").trimEnd('/'),
        redirectUri = meta?.getString("com.compozy.bridge.AUTH_REDIRECT_URI") ?: "https://app.compozy.com/auth/callback",
      )
    }
  }
}

class CloudResponse(val status: Int, val headers: Map<String, String>, val body: String) {
  val json: JSONObject? get() = runCatching { JSONObject(body) }.getOrNull()

  /** Maps an error body (`{"code","error","reason"}`) to a BridgeFailure. */
  fun failure(): BridgeFailure {
    val obj = json
    val code = obj?.optString("code").orEmpty()
    val message = obj?.optString("message")?.ifEmpty { null } ?: obj?.optString("error").orEmpty()
    return when {
      BridgeFailure.isCode(code) -> BridgeFailure(code, message)
      status == 429 -> BridgeFailure("rate_limited", "Too many requests. Try again in a few minutes.")
      status >= 500 -> BridgeFailure.unreachable
      else -> BridgeFailure("cloud_request_failed", "Compozy Cloud rejected the request ($status).")
    }
  }

  /**
   * What the cloud says about this device's session. Only a definitive cloud code ends the
   * session on this phone: a proxy 403, a wrong clock (`dpop_invalid`), or an outage does not.
   */
  enum class Verdict { USABLE, EXPIRED, SUSPENDED, ENDED }

  val verdict: Verdict
    get() {
      if (status != 401 && status != 403) return Verdict.USABLE
      val obj = json ?: return Verdict.USABLE
      return when (obj.optString("code")) {
        "device_revoked" -> Verdict.ENDED
        "account_suspended" -> Verdict.SUSPENDED
        "reauth_required" -> when (obj.optString("reason")) {
          "device_revoked", "account_deleted" -> Verdict.ENDED
          "account_suspended" -> Verdict.SUSPENDED
          else -> Verdict.EXPIRED
        }
        else -> Verdict.USABLE
      }
    }
}

/**
 * Sends one request to Compozy Cloud without cookies or redirects. The cloud API never redirects,
 * and a followed redirect could carry the Authorization and DPoP headers to another host.
 */
class CloudHttp(context: Context) {
  private val appVersion = context.packageManager.getPackageInfo(context.packageName, 0).versionName.orEmpty()

  private val client = OkHttpClient.Builder()
    .callTimeout(15, TimeUnit.SECONDS)
    .followRedirects(false)
    .followSslRedirects(false)
    .cookieJar(CookieJar.NO_COOKIES)
    .build()

  suspend fun send(url: String, method: String, headers: Map<String, String>, body: String?): CloudResponse =
    withContext(Dispatchers.IO) {
      val requestBody = body?.toRequestBody(JSON)
        ?: if (method in BODY_METHODS) ByteArray(0).toRequestBody(JSON) else null
      val builder = Request.Builder().url(url).method(method, requestBody).header("Accept", "application/json")
      for ((name, value) in headers) builder.header(name, value)
      builder.header("X-Compozy-Platform", "android")
      builder.header("X-Compozy-Version", appVersion)
      try {
        client.newCall(builder.build()).execute().use { response ->
          val out = response.headers.names().associate { it.lowercase() to response.headers.values(it).joinToString(", ") }
          CloudResponse(response.code, out, response.body?.string().orEmpty())
        }
      } catch (_: IOException) {
        throw BridgeFailure.unreachable
      }
    }

  private companion object {
    val JSON = "application/json".toMediaType()
    val BODY_METHODS = setOf("POST", "PUT", "PATCH")
  }
}
