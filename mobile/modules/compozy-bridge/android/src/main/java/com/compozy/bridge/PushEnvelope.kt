package com.compozy.bridge

import android.util.Base64
import java.math.BigInteger
import java.security.AlgorithmParameters
import java.security.KeyFactory
import java.security.MessageDigest
import java.security.PrivateKey
import java.security.PublicKey
import java.security.spec.ECGenParameterSpec
import java.security.spec.ECParameterSpec
import java.security.spec.ECPoint
import java.security.spec.ECPublicKeySpec
import javax.crypto.Cipher
import javax.crypto.KeyAgreement
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import org.json.JSONObject

/** The clear text of one notification. */
data class PushText(val title: String, val body: String) {
  /** The text is private, so it stays out of a log. */
  override fun toString() = "PushText"
}

/**
 * Opens the encrypted text of a notification (ADR-004): JWE compact, `ECDH-ES` with `A256GCM`. The
 * computer seals it in `internal/mobilepush/seal.go`. `PushEnvelope.swift` is the iOS copy.
 */
object PushEnvelope {
  private const val ALGORITHM = "A256GCM"
  private const val TAG_BITS = 128

  /** Throws when the text is not readable with this key. */
  fun open(compact: String, key: PrivateKey): PushText {
    val parts = compact.split(".")
    // Direct key agreement: the encrypted-key part is empty.
    require(parts.size == 5 && parts[1].isEmpty()) { "unreadable" }
    val header = JSONObject(String(decode(parts[0])))
    require(header.getString("alg") == "ECDH-ES" && header.getString("enc") == ALGORITHM) { "unreadable" }

    val secret = KeyAgreement.getInstance("ECDH").run {
      init(key)
      doPhase(publicKey(header.getJSONObject("epk")), true)
      generateSecret()
    }
    val cipher = Cipher.getInstance("AES/GCM/NoPadding").apply {
      init(Cipher.DECRYPT_MODE, contentKey(secret), GCMParameterSpec(TAG_BITS, decode(parts[2])))
      updateAAD(parts[0].toByteArray(Charsets.US_ASCII))
    }
    val clear = cipher.doFinal(decode(parts[3]) + decode(parts[4]))

    val payload = JSONObject(String(clear))
    val title = payload.getString("title")
    require(payload.getInt("v") == 1 && title.isNotEmpty()) { "unreadable" }
    return PushText(title, payload.optString("body"))
  }

  private fun publicKey(jwk: JSONObject): PublicKey {
    require(jwk.getString("kty") == "EC" && jwk.getString("crv") == "P-256") { "unreadable" }
    val curve = AlgorithmParameters.getInstance("EC")
      .apply { init(ECGenParameterSpec("secp256r1")) }
      .getParameterSpec(ECParameterSpec::class.java)
    val point = ECPoint(BigInteger(1, decode(jwk.getString("x"))), BigInteger(1, decode(jwk.getString("y"))))
    return KeyFactory.getInstance("EC").generatePublic(ECPublicKeySpec(point, curve))
  }

  /** Concat KDF of RFC 7518 §4.6.2 with empty party data. One SHA-256 round gives the 256 bits. */
  private fun contentKey(secret: ByteArray): SecretKeySpec {
    val digest = MessageDigest.getInstance("SHA-256").run {
      update(bigEndian(1))
      update(secret)
      update(bigEndian(ALGORITHM.length))
      update(ALGORITHM.toByteArray(Charsets.US_ASCII))
      update(bigEndian(0))
      update(bigEndian(0))
      digest(bigEndian(256))
    }
    return SecretKeySpec(digest, "AES")
  }

  private fun bigEndian(value: Int): ByteArray =
    byteArrayOf((value ushr 24).toByte(), (value ushr 16).toByte(), (value ushr 8).toByte(), value.toByte())

  private fun decode(text: String): ByteArray =
    Base64.decode(text, Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP)
}
