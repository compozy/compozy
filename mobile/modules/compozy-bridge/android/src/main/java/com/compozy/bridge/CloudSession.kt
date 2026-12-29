package com.compozy.bridge

import android.content.Context
import android.net.Uri
import com.google.firebase.messaging.FirebaseMessaging
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONObject

sealed interface CloudAuth {
  /** DPoP proof of a new key, no access token (enrollment). */
  class Proof(val key: DeviceKey) : CloudAuth

  /** Access token + DPoP with `ath`; refreshes once when the cloud says the session expired. */
  data object Device : CloudAuth
}

/**
 * Owns the cloud tokens: storage, single-flight refresh, and authenticated requests. The app
 * process has one instance, so a JavaScript reload cannot start a second refresh beside a running
 * one.
 *
 * [generation] identifies one device session. Enrollment, sign-out, and revocation advance it.
 * Work that started in an older generation can no longer save tokens or wipe credentials. [lock]
 * guards the generation, the running refresh, and every credential write.
 */
class CloudSession private constructor(private val context: Context) {
  companion object {
    /** The user waits for the revoke of a sign-out, so it gets 10 seconds in total. */
    private const val REVOKE_LIMIT_MS = 10_000L

    @Volatile private var instance: CloudSession? = null

    fun get(context: Context): CloudSession = instance ?: synchronized(this) {
      instance ?: CloudSession(context.applicationContext).also { instance = it }
    }
  }

  class Enrollment(val key: DeviceKey, val generation: Int)

  private class Current(val session: StoredSession, val generation: Int)

  val config = BridgeConfig.read(context)

  /** Called after the cloud ended this device's session and native code wiped the credentials. */
  @Volatile var onRevoked: () -> Unit = {}

  private val store = SecureStore(context)
  private val signOutMark = SignOutMark(context)
  private val http = CloudHttp(context)
  private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
  private val lock = Any()
  private var generation = 0
  private var inflight: Deferred<StoredSession>? = null

  fun session(): StoredSession? = synchronized(lock) { store.loadSession() }

  fun storageKey(): String = store.storageKey()

  suspend fun send(
    method: String, path: String, headers: Map<String, String> = emptyMap(), body: String? = null, auth: CloudAuth,
  ): CloudResponse {
    if (!path.startsWith("/v1/")) throw BridgeFailure("invalid_request", "Cloud paths start with /v1/.")
    val url = config.cloudOrigin + path
    return when (auth) {
      is CloudAuth.Proof -> http.send(url, method, headers + ("DPoP" to auth.key.dpop(method, url, null)), body)
      CloudAuth.Device -> {
        val current = usableSession()
        val first = sendDevice(url, method, headers, body, current)
        if (first.verdict != CloudResponse.Verdict.EXPIRED) return first
        sendDevice(url, method, headers, body, refresh(current))
      }
    }
  }

  // Device session lifecycle

  /**
   * Starts a new device session: drops the old credentials and creates the new key as one step
   * (Business Rule 1: a new sign-in is a new device with a new key).
   */
  fun beginEnrollment(): Enrollment = synchronized(lock) {
    endSession()
    DeviceKey.delete()
    PushKey.delete(context)
    ApprovalKey.deleteAll()
    BridgeClientHolder.forget()
    val key = DeviceKey.create()
    // The mark belongs to the former session, and the next start must keep the new one.
    signOutMark.clear()
    Enrollment(key, generation)
  }

  /** Stores tokens from an enrollment response (`/v1/mobile/token`). */
  fun adopt(json: JSONObject, enrollment: Enrollment): StoredSession = synchronized(lock) {
    if (enrollment.generation != generation) throw BridgeFailure.signedOut
    val account = json.optJSONObject("account") ?: JSONObject()
    fun required(name: String) = json.optString(name).ifEmpty {
      throw BridgeFailure("invalid_response", "The sign-in response is missing the device session.")
    }
    StoredSession(
      accessToken = required("access_token"),
      refreshToken = required("refresh_token"),
      deviceId = required("device_id"),
      accountId = account.optString("id"),
      accountJson = account.toString(),
    ).also {
      store.saveSession(it)
      runCatching { FirebaseMessaging.getInstance().isAutoInitEnabled = true }
    }
  }

  /** Deletes the key of an enrollment that failed. A newer enrollment keeps its key. */
  fun abandon(enrollment: Enrollment) {
    synchronized(lock) {
      if (enrollment.generation != generation) return
      endSession()
      DeviceKey.delete()
      BridgeClientHolder.forget()
    }
  }

  /**
   * Signs this phone out and returns false when the revoke failed. The local cleanup runs whatever
   * the revoke result is (Business Rule 1). The mark comes first, so the next start of the app
   * finishes a sign-out that stopped halfway.
   */
  suspend fun signOut(): Boolean {
    signOutMark.set()
    stopPush()
    // The revoke does not need this key. Without it, a notification shows no text of a session.
    runCatching { PushKey.delete(context) }
    val revoked = finishSignOut()
    runCatching { store.clearStorageKey() }
    return revoked
  }

  /**
   * Returns true when the app stopped during a sign-out. The phone then is signed out, and the rest
   * of the sign-out runs in the background.
   */
  fun resumeSignOut(): Boolean {
    if (!signOutMark.isSet) return false
    stopPush()
    // JavaScript empties its store after this answer and asks for a key. A later deletion would
    // take the key of a store in use.
    runCatching { store.clearStorageKey() }
    scope.launch { finishSignOut() }
    return true
  }

  /** The network must never delay local sign-out. The receiver also checks the session. */
  private fun stopPush() {
    runCatching {
      val messaging = FirebaseMessaging.getInstance()
      messaging.isAutoInitEnabled = false
      messaging.deleteToken()
    }
    runCatching { PushNotifications.clear(context) }
  }

  private suspend fun finishSignOut(): Boolean {
    val started = synchronized(lock) { generation }
    try {
      return revokeSelf()
    } finally {
      // A new sign-in, or the answer that the device is revoked, already deleted these credentials.
      synchronized(lock) { if (started == generation) wipe() }
    }
  }

  /**
   * Ends the wait after [REVOKE_LIMIT_MS]. The request runs in the scope of this object, because a
   * limit cannot stop a call that blocks its thread.
   */
  private suspend fun revokeSelf(): Boolean {
    val request = scope.async { requestRevoke() }
    return withTimeoutOrNull(REVOKE_LIMIT_MS) { request.await() } ?: false
  }

  /**
   * `DELETE /v1/devices/{self}` revokes the device, its keys, its sessions, and its push
   * registration. No logout call follows it (Business Rule 1).
   */
  private suspend fun requestRevoke(): Boolean {
    try {
      val session = session() ?: return false
      val response = send("DELETE", "/v1/devices/${Uri.encode(session.deviceId)}", auth = CloudAuth.Device)
      return response.status in 200..299 || response.status == 404
    } catch (error: BridgeFailure) {
      return error.code == "signed_out"
    } catch (_: Exception) {
      // The Keystore can fail with many exceptions, and none of them stops the cleanup.
      return false
    }
  }

  /**
   * Deletes every credential of this phone. The session goes first, because it opens the account,
   * and a step that fails does not stop the next one. Keys go before the client: a call that runs in
   * between finds no key, so it cannot cache a client that signs with the deleted one. The mark
   * stays while the session is still on the phone, so the next start tries again.
   */
  private fun wipe() {
    synchronized(lock) {
      val ended = runCatching { endSession() }.isSuccess
      DeviceKey.delete()
      runCatching { PushKey.delete(context) }
      ApprovalKey.deleteAll()
      runCatching { BridgeClientHolder.forget() }
      if (ended) signOutMark.clear()
    }
  }

  /** The cloud no longer accepts this device: wipe local credentials and tell JavaScript. */
  private fun revokeLocally(started: Int) {
    synchronized(lock) {
      if (started != generation) return
      val signingOut = signOutMark.isSet
      if (!signingOut) stopPush()
      wipe()
      // JavaScript already knows that this phone signs out.
      if (signingOut) return
      runCatching { store.clearStorageKey() }
    }
    onRevoked()
  }

  private fun endSession() {
    generation++
    inflight = null
    store.clearSession()
  }

  // Refresh

  private fun current(): Current = synchronized(lock) {
    Current(store.loadSession() ?: throw BridgeFailure.signedOut, generation)
  }

  private suspend fun usableSession(): Current {
    val current = current()
    val expiry = Jws.expiry(current.session.accessToken)
    if (expiry != null && expiry * 1000 > System.currentTimeMillis() + 60_000) return current
    return refresh(current)
  }

  /**
   * Single-flight refresh. Concurrent callers await the same request. A caller whose rejected
   * token was already replaced gets the newer session without a second refresh. The refresh runs
   * in this object's scope, so a cancelled caller does not cancel the other waiters.
   */
  private suspend fun refresh(rejected: Current): Current {
    val running = synchronized(lock) {
      if (rejected.generation != generation) throw BridgeFailure.signedOut
      val latest = store.loadSession() ?: throw BridgeFailure.signedOut
      if (latest.accessToken != rejected.session.accessToken) return Current(latest, generation)
      inflight ?: scope.async { performRefresh(latest, rejected.generation) }.also { inflight = it }
    }
    return Current(running.await(), rejected.generation)
  }

  /**
   * The cloud rotates the refresh token on each refresh. An old token with a different rotation
   * ID counts as token theft and revokes the device, while the same rotation ID returns the same
   * tokens again. So the rotation ID is saved before the request and reused until its result is
   * saved, also after a crash or a lost response.
   */
  private suspend fun performRefresh(stored: StoredSession, started: Int): StoredSession {
    try {
      val key = DeviceKey.load() ?: run {
        revokeLocally(started)
        throw BridgeFailure.signedOut
      }
      // The cloud requires 32 random bytes (43 base64url characters).
      val rotationId = stored.pendingRotationId ?: Jws.randomToken(32)
      val pending = stored.copy(pendingRotationId = rotationId)
      if (stored.pendingRotationId == null) save(pending, started)
      val url = config.cloudOrigin + "/v1/session/refresh"
      val body = JSONObject().put("rotation_id", rotationId).toString()
      var lastError = BridgeFailure.unreachable
      for (attempt in 0 until 3) {
        if (attempt > 0) delay(500L * attempt)
        val headers = mapOf("Authorization" to "DPoP ${pending.refreshToken}", "DPoP" to key.dpop("POST", url, null))
        val response = try {
          http.send(url, "POST", headers, body)
        } catch (error: BridgeFailure) {
          lastError = error
          continue
        }
        val access = response.json?.optString("access_token").orEmpty()
        val refresh = response.json?.optString("refresh_token").orEmpty()
        if (response.status == 200 && access.isNotEmpty() && refresh.isNotEmpty()) {
          val next = pending.copy(accessToken = access, refreshToken = refresh, pendingRotationId = null)
          save(next, started)
          return next
        }
        when (response.verdict) {
          CloudResponse.Verdict.ENDED, CloudResponse.Verdict.EXPIRED -> {
            revokeLocally(started)
            throw BridgeFailure.signedOut
          }
          CloudResponse.Verdict.SUSPENDED -> throw BridgeFailure("account_suspended", "This account is suspended.")
          CloudResponse.Verdict.USABLE -> {
            lastError = response.failure()
            if (response.status < 500) throw lastError
          }
        }
      }
      throw lastError
    } finally {
      synchronized(lock) { if (started == generation) inflight = null }
    }
  }

  private fun save(session: StoredSession, started: Int) = synchronized(lock) {
    if (started != generation) throw BridgeFailure.signedOut
    store.saveSession(session)
  }

  // Requests

  private suspend fun sendDevice(
    url: String, method: String, headers: Map<String, String>, body: String?, current: Current,
  ): CloudResponse {
    val key = DeviceKey.load() ?: run {
      revokeLocally(current.generation)
      throw BridgeFailure.signedOut
    }
    val token = current.session.accessToken
    val signed = headers + mapOf("Authorization" to "DPoP $token", "DPoP" to key.dpop(method, url, token))
    val response = http.send(url, method, signed, body)
    if (response.verdict == CloudResponse.Verdict.ENDED) {
      revokeLocally(current.generation)
      throw BridgeFailure.signedOut
    }
    return response
  }
}
