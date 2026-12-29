package com.compozy.bridge

import android.app.Activity
import android.os.Build
import android.view.WindowManager
import androidx.fragment.app.FragmentActivity
import expo.modules.kotlin.functions.Coroutine
import expo.modules.kotlin.functions.Queues
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject

/** JavaScript surface of the compozy-bridge module. See src/CompozyBridge.types.ts. */
class CompozyBridgeModule : Module() {
  private val context get() = requireNotNull(appContext.reactContext) { "React context is not ready" }

  private val cloud by lazy {
    CloudSession.get(context).also {
      it.onRevoked = { sendEvent("sessionChange", mapOf("signedIn" to false, "reason" to "revoked")) }
    }
  }
  private val auth by lazy { AuthFlow(context, cloud) }

  /** The app starts covered: the lock state is known only after JavaScript reads it. */
  @Volatile private var hideRecents = true

  /** One value for each JavaScript runtime, so an old runtime cannot remove the listener of a new one. */
  private val pushToken: (String) -> Unit = { sendEvent("pushToken", mapOf("token" to it)) }

  override fun definition() = ModuleDefinition {
    Name("CompozyBridge")
    Events("sessionChange", "streamEvent", "streamError", "streamClose", "pushToken")

    OnCreate {
      // Lazy: the first use opens the Keystore, which must not delay the app start.
      BridgeClientHolder.grants = CloudGrantSource { cloud }
      // The channels show in the system settings before the first notification.
      PushNotifications.createChannels(context)
      PushTokens.listener = pushToken
    }

    // A new JavaScript runtime numbers its streams from 1 again, so the old ones must end first.
    OnDestroy {
      BridgeClientHolder.closeStreams()
      if (PushTokens.listener === pushToken) PushTokens.listener = null
      VisibleSession.set(null, null)
    }

    // The setting belongs to the window, and Android creates a new one with each activity.
    OnActivityEntersForeground {
      applyRecents()
      VisibleSession.foreground = true
    }

    OnActivityEntersBackground { VisibleSession.foreground = false }

    AsyncFunction("getSession") {
      val session = if (cloud.resumeSignOut()) null else cloud.session()
      if (session == null || DeviceKey.load() == null) {
        mapOf("signedIn" to false, "deviceId" to null, "accountId" to null, "account" to null)
      } else {
        mapOf(
          "signedIn" to true,
          "deviceId" to session.deviceId,
          "accountId" to session.accountId,
          "account" to session.accountJson?.let { runCatching { jsonToMap(JSONObject(it)) }.getOrNull() },
        )
      }
    }

    AsyncFunction("beginAuthorize") { provider: String, purpose: String -> auth.begin(provider, purpose) }

    // The Custom Tab cannot report its result. JavaScript waits for the App Link callback or for
    // the app to return to the foreground without one (cancel).
    AsyncFunction("openAuthSession") { url: String, ephemeral: Boolean ->
      auth.open(appContext.currentActivity, url, ephemeral)
      mapOf("type" to "opened")
    }.runOnQueue(Queues.MAIN)

    AsyncFunction("completeAuthorize") Coroutine { callbackUrl: String, device: Map<String, String> ->
      val result = auth.complete(callbackUrl, device)
      if (result["kind"] == "enrolled") sendEvent("sessionChange", mapOf("signedIn" to true, "reason" to "signed_in"))
      result
    }

    AsyncFunction("cancelAuthorize") { auth.cancel() }

    AsyncFunction("signInWithApple") { _: String, _: Map<String, String> -> nativeAppleSignIn() }

    AsyncFunction("submitReauthEmailCode") Coroutine { code: String -> auth.submitEmailCode(code) }

    AsyncFunction("cloudFetch") Coroutine { request: Map<String, Any?> ->
      val method = (request["method"] as? String ?: "GET").uppercase()
      val path = request["path"] as? String ?: ""
      if (!CloudRoutes.allowsJavaScript(method, path)) {
        throw BridgeFailure("invalid_request", "This cloud route is not available to JavaScript.")
      }
      @Suppress("UNCHECKED_CAST")
      val headers = (request["headers"] as? Map<String, String> ?: emptyMap())
        .filterKeys { it.lowercase() !in setOf("authorization", "dpop", "cookie") }
      val response = cloud.send(method, path, headers, request["body"] as? String, CloudAuth.Device)
      mapOf("status" to response.status, "headers" to response.headers, "body" to response.body)
    }

    AsyncFunction("connectComputer") Coroutine { computerId: String, origin: String, rootPin: String ->
      blocking { BridgeClientHolder.current().connect(computerId, origin, rootPin) }
    }

    AsyncFunction("bridgeRequest") Coroutine { computerId: String, requestJson: String ->
      blocking { BridgeClientHolder.current().request(computerId, requestJson.toByteArray()).toString(Charsets.UTF_8) }
    }

    AsyncFunction("openStream") Coroutine { streamId: Int, computerId: String, path: String, lastEventId: String? ->
      blocking {
        val sink = StreamForwarder(streamId) { name, body -> sendEvent(name, body) }
        BridgeClientHolder.openStream(streamId, computerId, path, lastEventId ?: "", sink)
      }
    }

    Function("closeStream") { streamId: Int -> BridgeClientHolder.closeStream(streamId) }

    Function("suspend") { BridgeClientHolder.suspend() }

    Function("resume") { BridgeClientHolder.resume() }

    AsyncFunction("generatePushKey") { jsonToMap(PushKey.generate(context)) }

    AsyncFunction("pushPublicKey") { PushKey.publicJwk(context)?.let(::jsonToMap) }

    AsyncFunction("signPushAttestation") {
      val key = DeviceKey.load() ?: throw BridgeFailure.signedOut
      val session = cloud.session() ?: throw BridgeFailure.signedOut
      PushKey.attestation(context, key, session.deviceId)
    }

    AsyncFunction("deletePushKey") { PushKey.delete(context) }

    AsyncFunction("createApprovalKey") { ref: String -> jsonToMap(ApprovalKey.create(context, ref)) }

    AsyncFunction("approvalKeyState") { ref: String -> ApprovalKey.state(ref) }

    AsyncFunction("signWithApprovalKey") Coroutine
      { ref: String, signingInput: String, reason: String, cancelLabel: String ->
        val activity = appContext.currentActivity as? FragmentActivity
          ?: throw BridgeFailure("approval_cancelled", "The app has no window for the biometric check.")
        ApprovalKey.sign(activity, ref, signingInput, reason, cancelLabel)
      }

    AsyncFunction("deleteApprovalKey") { ref: String -> ApprovalKey.delete(ref) }

    Function("setVisibleSession") { computerId: String?, sessionId: String? ->
      VisibleSession.set(computerId, sessionId)
    }

    AsyncFunction("deliveredNotifications") { PushNotifications.delivered(context) }

    AsyncFunction("dismissNotifications") { eventIds: List<String> -> PushNotifications.dismissEvents(context, eventIds) }

    Function("setLocale") { locale: String ->
      AlertText.setLocale(context, locale)
      PushNotifications.createChannels(context)
    }

    AsyncFunction("signOut") Coroutine { ->
      val revoked = cloud.signOut()
      sendEvent("sessionChange", mapOf("signedIn" to false, "reason" to "signed_out"))
      mapOf("revoked" to revoked)
    }

    AsyncFunction("storageKey") { cloud.storageKey() }

    Function("setSecureRecents") { enabled: Boolean ->
      hideRecents = enabled
      applyRecents()
    }
  }

  /**
   * Hides app content from the recent-apps thumbnail (Business Rule 34). Android 13 has a setting
   * for it. Older versions take the thumbnail before a JavaScript cover can draw, so they need
   * FLAG_SECURE, which also blocks screenshots while app lock is on.
   */
  private fun applyRecents() {
    val activity: Activity = appContext.currentActivity ?: return
    val hidden = hideRecents
    activity.runOnUiThread {
      if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
        activity.setRecentsScreenshotEnabled(!hidden)
      } else if (hidden) {
        activity.window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
      } else {
        activity.window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
      }
    }
  }

  /**
   * Android uses the web flow: beginAuthorize("apple", purpose). The declared return type matters:
   * a lambda that only throws has the type Nothing, which Expo's reified functions do not accept.
   */
  private fun nativeAppleSignIn(): Map<String, Any?> =
    throw BridgeFailure("unsupported_platform", "Sign in with Apple uses the web flow on Android.")

  /** Go calls block for up to the request timeout; keep them on the IO pool. */
  private suspend fun <T> blocking(body: () -> T): T = withContext(Dispatchers.IO) {
    try {
      body()
    } catch (error: Throwable) {
      throw BridgeFailure.fromGo(error)
    }
  }
}
