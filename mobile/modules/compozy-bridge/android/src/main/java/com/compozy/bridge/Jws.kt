package com.compozy.bridge

import android.util.Base64
import expo.modules.kotlin.exception.CodedException
import java.math.BigInteger
import java.net.URI
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.interfaces.ECPublicKey
import org.json.JSONObject

/** A stable error crossing to JavaScript. `code` is a snake_case identifier. */
class BridgeFailure(code: String, message: String) : CodedException(code, message, null) {
  companion object {
    private val CODE = Regex("^([a-z][a-z0-9_]*): ?(.*)$", RegexOption.DOT_MATCHES_ALL)

    /** Parses a Go error of the form "<code>: <message>". */
    fun fromGo(error: Throwable): BridgeFailure {
      if (error is BridgeFailure) return error
      val text = error.message ?: error.toString()
      val match = CODE.matchEntire(text) ?: return BridgeFailure("bridge_failed", text)
      return BridgeFailure(match.groupValues[1], match.groupValues[2])
    }

    private val CODE_ONLY = Regex("^[a-z][a-z0-9_]{0,63}$")

    fun isCode(text: String): Boolean = CODE_ONLY.matches(text)

    val unreachable get() = BridgeFailure("cloud_unreachable", "Can't reach CompozyOS. Check your connection and try again.")
    val signedOut get() = BridgeFailure("signed_out", "This phone was signed out.")
  }
}

/** Encoding helpers for ES256 compact JWS (DPoP proofs, push key attestations). */
object Jws {
  private val random = SecureRandom()

  fun base64Url(bytes: ByteArray): String =
    Base64.encodeToString(bytes, Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP)

  fun base64UrlDecode(text: String): ByteArray = Base64.decode(text, Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP)

  fun sha256(bytes: ByteArray): ByteArray = MessageDigest.getInstance("SHA-256").digest(bytes)

  fun randomToken(bytes: Int): String = ByteArray(bytes).also(random::nextBytes).let(::base64Url)

  fun publicJwk(key: ECPublicKey, use: String? = null): JSONObject {
    val jwk = JSONObject()
      .put("kty", "EC")
      .put("crv", "P-256")
      .put("x", base64Url(unsigned32(key.w.affineX)))
      .put("y", base64Url(unsigned32(key.w.affineY)))
    if (use != null) jwk.put("use", use)
    return jwk
  }

  private fun unsigned32(value: BigInteger): ByteArray {
    val raw = value.toByteArray()
    return when {
      raw.size == 32 -> raw
      raw.size > 32 -> raw.copyOfRange(raw.size - 32, raw.size)
      else -> ByteArray(32 - raw.size) + raw
    }
  }

  /** Converts an ASN.1 DER ECDSA signature to raw r || s (64 bytes). */
  fun rawSignature(der: ByteArray): ByteArray {
    var index = 0
    fun readLength(): Int {
      var length = der[index++].toInt() and 0xff
      if (length and 0x80 != 0) {
        val count = length and 0x7f
        require(count <= 2) { "invalid DER length" }
        length = 0
        repeat(count) { length = (length shl 8) or (der[index++].toInt() and 0xff) }
      }
      return length
    }
    fun readInteger(): ByteArray {
      require(der[index++] == 0x02.toByte()) { "invalid DER integer" }
      val length = readLength()
      val value = der.copyOfRange(index, index + length)
      index += length
      return unsigned32(BigInteger(1, value))
    }
    try {
      require(der[index++] == 0x30.toByte()) { "invalid DER sequence" }
      readLength()
      return readInteger() + readInteger()
    } catch (error: Exception) {
      throw BridgeFailure("signer_invalid", "The device key returned an invalid signature.")
    }
  }

  /** Builds `base64url(header).base64url(payload).base64url(r||s)`. */
  fun sign(header: JSONObject, payload: JSONObject, signer: (ByteArray) -> ByteArray): String {
    val input = base64Url(header.toString().toByteArray()) + "." + base64Url(payload.toString().toByteArray())
    return input + "." + base64Url(signer(sha256(input.toByteArray())))
  }

  /** RFC 9449 `htu`: scheme, lower-case host, path; no query or fragment; default port dropped. */
  fun proofUrl(url: String): String {
    val uri = URI(url)
    val defaultPort = (uri.scheme == "https" && uri.port == 443) || (uri.scheme == "http" && uri.port == 80)
    val port = if (uri.port == -1 || defaultPort) "" else ":${uri.port}"
    val path = uri.rawPath?.ifEmpty { "/" } ?: "/"
    return "${uri.scheme}://${uri.host.lowercase()}$port$path"
  }

  /** Reads the `exp` claim of a JWT without verifying it (expiry scheduling only). */
  fun expiry(jwt: String): Long? {
    val parts = jwt.split(".")
    if (parts.size != 3) return null
    return try {
      JSONObject(String(base64UrlDecode(parts[1]))).optLong("exp").takeIf { it > 0 }
    } catch (error: Exception) {
      null
    }
  }
}
