package com.compozy.bridge

import android.content.Context
import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.security.KeyFactory
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PrivateKey
import java.security.ProviderException
import java.security.Signature
import java.security.interfaces.ECPublicKey
import java.security.spec.ECGenParameterSpec
import java.security.spec.PKCS8EncodedKeySpec
import java.security.spec.X509EncodedKeySpec
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import org.json.JSONObject

internal const val ANDROID_KEYSTORE = "AndroidKeyStore"

internal fun keyStore(): KeyStore = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }

/** Go reads the "<code>: <message>" form from the exception message. */
internal fun goError(code: String, message: String) = Exception("$code: $message")

/**
 * The device signing key: a non-exportable P-256 key in the Android Keystore (StrongBox when the
 * phone has one). One key per enrollment: sign-out deletes it (Business Rule 1). No user
 * authentication is bound, so background re-mints work. It signs every DPoP proof.
 */
class DeviceKey private constructor(private val privateKey: PrivateKey, val publicKey: ECPublicKey) :
  mobilebridge.Signer {
  val jwk: JSONObject get() = Jws.publicJwk(publicKey)

  /** Signs a SHA-256 digest and returns raw r || s. */
  fun sign(digest: ByteArray): ByteArray {
    val signature = Signature.getInstance("NONEwithECDSA")
    signature.initSign(privateKey)
    signature.update(digest)
    return Jws.rawSignature(signature.sign())
  }

  /** A DPoP proof (RFC 9449). `credential` binds `ath` when it is not null. */
  fun dpop(method: String, url: String, credential: String?): String {
    val payload = JSONObject()
      .put("htm", method.uppercase())
      .put("htu", Jws.proofUrl(url))
      .put("iat", System.currentTimeMillis() / 1000)
      .put("jti", Jws.randomToken(16))
    if (credential != null) payload.put("ath", Jws.base64Url(Jws.sha256(credential.toByteArray())))
    val header = JSONObject().put("typ", "dpop+jwt").put("alg", "ES256").put("jwk", jwk)
    return Jws.sign(header, payload, ::sign)
  }

  // mobilebridge.Signer, called by Go on its own threads.
  override fun publicJWK(): String = jwk.toString()

  override fun signES256(digest: ByteArray?): ByteArray {
    if (digest == null || digest.size != 32) throw goError("signer_invalid", "The digest must be 32 bytes.")
    try {
      return sign(digest)
    } catch (error: Exception) {
      throw goError("signer_invalid", "The device key can't sign (${error.javaClass.simpleName}).")
    }
  }

  companion object {
    private const val ALIAS = "com.compozy.app.device-signing"

    fun load(): DeviceKey? {
      val store = keyStore()
      val entry = store.getEntry(ALIAS, null) as? KeyStore.PrivateKeyEntry ?: return null
      val publicKey = entry.certificate.publicKey as? ECPublicKey ?: return null
      return DeviceKey(entry.privateKey, publicKey)
    }

    /** Deletes any previous key and creates a new one. */
    fun create(): DeviceKey {
      delete()
      try {
        generate(strongBox = Build.VERSION.SDK_INT >= Build.VERSION_CODES.P)
      } catch (_: ProviderException) {
        // No StrongBox (StrongBoxUnavailableException is a ProviderException on API 28+), or a
        // StrongBox that fails. The key is then in the trusted execution environment.
        delete()
        generate(strongBox = false)
      }
      return load() ?: throw BridgeFailure("signer_invalid", "Can't create the device key.")
    }

    fun delete() {
      runCatching { keyStore().deleteEntry(ALIAS) }
    }

    private fun generate(strongBox: Boolean) {
      val spec = KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_SIGN)
        .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
        .setDigests(KeyProperties.DIGEST_NONE, KeyProperties.DIGEST_SHA256)
        .setUserAuthenticationRequired(false)
      if (strongBox && Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) spec.setIsStrongBoxBacked(true)
      KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, ANDROID_KEYSTORE).run {
        initialize(spec.build())
        generateKeyPair()
      }
    }
  }
}

/**
 * The P-256 ECDH key that decrypts notification text (ADR-004). Android Keystore keys cannot do
 * ECDH on API 26, so this is a software key wrapped by a Keystore AES-GCM key and readable after
 * first unlock. Slice S8 registers it, and its FirebaseMessagingService calls [loadPrivateKey].
 */
object PushKey {
  private const val WRAP_ALIAS = "com.compozy.app.push-wrap"
  private const val PREFS = "compozy_bridge_push"

  fun publicJwk(context: Context): JSONObject? {
    val encoded = prefs(context).getString("public", null) ?: return null
    val key = KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(Jws.base64UrlDecode(encoded)))
    return Jws.publicJwk(key as ECPublicKey, use = "enc")
  }

  /** Creates a new push key, replacing any previous one, and returns its public JWK. */
  fun generate(context: Context): JSONObject {
    delete(context)
    val pair = KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair()
    val cipher = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.ENCRYPT_MODE, wrapKey(create = true)) }
    val sealed = cipher.doFinal(pair.private.encoded)
    prefs(context).edit()
      .putString("public", Jws.base64Url(pair.public.encoded))
      .putString("iv", Jws.base64Url(cipher.iv))
      .putString("sealed", Jws.base64Url(sealed))
      .commit()
      .also { if (!it) throw BridgeFailure("keystore_failed", "Can't save the notification key on this phone.") }
    return Jws.publicJwk(pair.public as ECPublicKey, use = "enc")
  }

  /** Unwraps the push private key. Used by the notification receiver (S8). */
  @JvmStatic
  fun loadPrivateKey(context: Context): PrivateKey? {
    val prefs = prefs(context)
    val iv = prefs.getString("iv", null) ?: return null
    val sealed = prefs.getString("sealed", null) ?: return null
    val key = wrapKey(create = false) ?: return null
    val cipher = Cipher.getInstance("AES/GCM/NoPadding")
    cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, Jws.base64UrlDecode(iv)))
    val encoded = cipher.doFinal(Jws.base64UrlDecode(sealed))
    return KeyFactory.getInstance("EC").generatePrivate(PKCS8EncodedKeySpec(encoded))
  }

  fun delete(context: Context) {
    prefs(context).edit().clear().commit()
    runCatching { keyStore().deleteEntry(WRAP_ALIAS) }
  }

  /** Compact JWS signed by the device key: header {typ, alg, jwk}, payload {push_jwk, device_id, iat}. */
  fun attestation(context: Context, deviceKey: DeviceKey, deviceId: String): String {
    val pushJwk = publicJwk(context) ?: throw BridgeFailure("push_key_missing", "Generate a push key before signing its attestation.")
    val header = JSONObject().put("typ", "compozy-push-key+jwt").put("alg", "ES256").put("jwk", deviceKey.jwk)
    val payload = JSONObject()
      .put("push_jwk", pushJwk)
      .put("device_id", deviceId)
      .put("iat", System.currentTimeMillis() / 1000)
    return Jws.sign(header, payload, deviceKey::sign)
  }

  private fun prefs(context: Context) = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

  private fun wrapKey(create: Boolean): SecretKey? {
    val store = keyStore()
    (store.getEntry(WRAP_ALIAS, null) as? KeyStore.SecretKeyEntry)?.let { return it.secretKey }
    if (!create) return null
    val spec = KeyGenParameterSpec.Builder(WRAP_ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
      .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
      .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
      .setKeySize(256)
      .setUserAuthenticationRequired(false)
      .build()
    return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE).run {
      init(spec)
      generateKey()
    }
  }
}
