package com.compozy.bridge

import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.json.JSONObject

/**
 * Issues computer grants with the native cloud session. Go calls it on its own threads and may
 * start a second call for a computer while the first one still runs, so it keeps no state.
 */
class CloudGrantSource(private val cloud: () -> CloudSession) : mobilebridge.GrantSource {
  override fun grant(computerID: String?): String {
    if (computerID == null || !COMPUTER_ID.matches(computerID)) {
      throw goError("invalid_request", "A computer ID is required.")
    }
    try {
      val response = runBlocking {
        withTimeout(DEADLINE_MS) {
          cloud().send(
            method = "POST",
            path = "/v1/computers/$computerID/grants",
            body = JSONObject().put("route", "cloud").toString(),
            auth = CloudAuth.Device,
          )
        }
      }
      val grant = response.json?.optString("grant").orEmpty()
      if (response.status in 200..299 && grant.isNotEmpty()) return grant
      throw response.failure()
    } catch (error: BridgeFailure) {
      throw goError(error.code, error.message.orEmpty())
    } catch (_: TimeoutCancellationException) {
      throw goError("grant_unavailable", "Compozy Cloud did not answer in time.")
    } catch (error: Exception) {
      throw goError("grant_unavailable", "Can't get access to this computer (${error.javaClass.simpleName}).")
    }
  }

  private companion object {
    val COMPUTER_ID = Regex("^[A-Za-z0-9_-]+$")

    /** Go stops waiting after 45 seconds and ignores a late result. */
    const val DEADLINE_MS = 45_000L
  }
}

/**
 * Forwards Go stream callbacks to JavaScript events, tagged with the JavaScript stream ID. Go
 * makes every call of one stream on one goroutine, and Expo queues events to the JavaScript
 * thread in call order, so the order holds.
 */
class StreamForwarder(
  private val streamId: Int,
  private val emit: (String, Map<String, Any>) -> Unit,
) : mobilebridge.StreamSink {
  override fun onEvent(id: String?, event: String?, data: ByteArray?) {
    emit(
      "streamEvent",
      mapOf("streamId" to streamId, "id" to (id ?: ""), "event" to (event ?: "message"), "data" to (data?.toString(Charsets.UTF_8) ?: "")),
    )
  }

  override fun onError(code: String?, message: String?) {
    emit("streamError", mapOf("streamId" to streamId, "code" to (code ?: "stream_failed"), "message" to (message ?: "")))
  }

  override fun onClose() {
    BridgeClientHolder.streamEnded(streamId)
    emit("streamClose", mapOf("streamId" to streamId))
  }
}

/**
 * Owns the gomobile client. It is created for the current device key and dropped on sign-out.
 * The lock guards the fields only. No Go call runs while the lock is held, except the
 * constructor, because Go may call back into this object.
 */
object BridgeClientHolder {
  private val lock = Any()
  private var client: mobilebridge.Client? = null

  /** A null value is a reserved ID: Go is opening the stream. */
  private val streams = mutableMapOf<Int, mobilebridge.Stream?>()

  @Volatile var grants: mobilebridge.GrantSource? = null

  /** Returns the client for the current device key, or throws `signed_out`. */
  fun current(): mobilebridge.Client = synchronized(lock) { client ?: create().also { client = it } }

  private fun create(): mobilebridge.Client {
    val key = DeviceKey.load() ?: throw BridgeFailure.signedOut
    val source = grants ?: throw BridgeFailure.signedOut
    return mobilebridge.Mobilebridge.newClient(key, source)
  }

  /**
   * Opens a stream and keeps it until it ends. The ID is reserved before the Go call, so an
   * `onClose` or a [forget] that runs during the call is not lost: the stream is then closed.
   */
  fun openStream(id: Int, computerId: String, path: String, lastEventId: String, sink: StreamForwarder) {
    val client = synchronized(lock) { current().also { streams[id] = null } }
    val stream = try {
      client.stream(computerId, path, lastEventId, sink)
    } catch (error: Throwable) {
      streamEnded(id)
      throw error
    }
    val kept = synchronized(lock) {
      val reserved = streams.containsKey(id)
      if (reserved) streams[id] = stream
      reserved
    }
    if (!kept) stream.close()
  }

  fun closeStream(id: Int) {
    synchronized(lock) { streams.remove(id) }?.close()
  }

  fun streamEnded(id: Int) {
    synchronized(lock) { streams.remove(id) }
  }

  /** Closes every stream of a JavaScript runtime that ended (reload). */
  fun closeStreams() {
    val open = synchronized(lock) { streams.values.toList().also { streams.clear() } }
    open.forEach { it?.close() }
  }

  /** Go ends reads and streams at once and gives a write in progress some seconds to finish. */
  fun suspend() {
    synchronized(lock) { client }?.suspend()
  }

  fun resume() {
    synchronized(lock) { client }?.resume()
  }

  /**
   * Drops tunnels, credentials, and streams. Go discards completions that started before. Go
   * reports `forgotten` to each open stream before `onClose`, so Go closes the streams.
   */
  fun forget() {
    val old = synchronized(lock) {
      streams.clear()
      client.also { client = null }
    }
    old?.forget()
  }
}
