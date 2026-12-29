package com.compozy.bridge

import android.content.Context
import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_STRONG
import androidx.biometric.BiometricPrompt
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import java.security.KeyPairGenerator
import java.security.PrivateKey
import java.security.ProviderException
import java.security.Signature
import java.security.UnrecoverableKeyException
import java.security.interfaces.ECPublicKey
import java.security.spec.ECGenParameterSpec
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import org.json.JSONObject

/**
 * The P-256 keys that approve the use of a 1Password item, one for each computer registration. They
 * are not the device key: each signature needs a new check with a strong biometric, the screen lock
 * is not sufficient, and a new enrolled biometric makes the key invalid.
 */
object ApprovalKey {
  private const val PREFIX = "com.compozy.app.password-approval."

  /** Creates the key of a new registration and returns its public JWK. */
  fun create(context: Context, ref: String): JSONObject {
    requireBiometrics(context)
    val alias = PREFIX + ref
    try {
      try {
        generate(alias, strongBox = Build.VERSION.SDK_INT >= Build.VERSION_CODES.P)
      } catch (_: ProviderException) {
        // No StrongBox, or a StrongBox that fails. See [DeviceKey.create].
        delete(ref)
        generate(alias, strongBox = false)
      }
      val certificate = keyStore().getCertificate(alias)
      return Jws.publicJwk(certificate.publicKey as ECPublicKey)
    } catch (error: Exception) {
      delete(ref)
      throw BridgeFailure("signer_invalid", "Can't create the approval key (${error.javaClass.simpleName}).")
    }
  }

  /** Tells whether the key can still sign: `ready`, `missing` or `invalid`. No system check shows. */
  fun state(ref: String): String =
    try {
      if (signer(ref) == null) "missing" else "ready"
    } catch (error: Exception) {
      if (!isInvalid(error)) throw BridgeFailure("keystore_failed", "Can't read the approval key (${error.javaClass.simpleName}).")
      "invalid"
    }

  /**
   * Signs the ASCII signing input of a compact JWS and returns `base64url(r || s)`. The system check
   * shows [reason], and its button [cancel] stops it.
   */
  suspend fun sign(activity: FragmentActivity, ref: String, input: String, reason: String, cancel: String): String {
    try {
      val signature = signer(ref)
        ?: throw BridgeFailure("approval_key_missing", "This phone has no approval key for this computer.")
      val checked = withContext(Dispatchers.Main) { check(activity, signature, reason, cancel) }
      checked.update(input.toByteArray(Charsets.US_ASCII))
      return Jws.base64Url(Jws.rawSignature(checked.sign()))
    } catch (error: BridgeFailure) {
      throw error
    } catch (error: Exception) {
      if (isInvalid(error)) {
        throw BridgeFailure("approval_key_invalid", "The biometrics of this phone changed. Set up approvals again.")
      }
      throw BridgeFailure("signer_invalid", "The approval key can't sign (${error.javaClass.simpleName}).")
    }
  }

  fun delete(ref: String) {
    runCatching { keyStore().deleteEntry(PREFIX + ref) }
  }

  fun deleteAll() {
    runCatching {
      val store = keyStore()
      store.aliases().toList().filter { it.startsWith(PREFIX) }.forEach { runCatching { store.deleteEntry(it) } }
    }
  }

  private suspend fun check(
    activity: FragmentActivity,
    signature: Signature,
    reason: String,
    cancel: String,
  ): Signature = suspendCancellableCoroutine { continuation ->
    val callback = object : BiometricPrompt.AuthenticationCallback() {
      override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
        val checked = result.cryptoObject?.signature
        if (checked != null) continuation.resume(checked)
        else continuation.resumeWithException(BridgeFailure("signer_invalid", "The biometric check returned no key."))
      }

      override fun onAuthenticationError(code: Int, message: CharSequence) {
        continuation.resumeWithException(failure(code))
      }
    }
    val prompt = BiometricPrompt(activity, ContextCompat.getMainExecutor(activity), callback)
    val info = BiometricPrompt.PromptInfo.Builder()
      .setTitle(reason)
      .setNegativeButtonText(cancel)
      .setAllowedAuthenticators(BIOMETRIC_STRONG)
      .build()
    prompt.authenticate(info, BiometricPrompt.CryptoObject(signature))
    continuation.invokeOnCancellation { activity.runOnUiThread { prompt.cancelAuthentication() } }
  }

  /** Null when the key does not exist. The initialization fails when the biometrics changed. */
  private fun signer(ref: String): Signature? {
    val key = keyStore().getKey(PREFIX + ref, null) as? PrivateKey ?: return null
    return Signature.getInstance("SHA256withECDSA").apply { initSign(key) }
  }

  private fun isInvalid(error: Exception) =
    error is KeyPermanentlyInvalidatedException || error is UnrecoverableKeyException

  private fun requireBiometrics(context: Context) {
    val answer = BiometricManager.from(context).canAuthenticate(BIOMETRIC_STRONG)
    if (answer != BiometricManager.BIOMETRIC_SUCCESS && answer != BiometricManager.BIOMETRIC_STATUS_UNKNOWN) throw noBiometrics()
  }

  private fun noBiometrics() =
    BridgeFailure("approval_biometrics_missing", "This phone has no biometrics that it can use.")

  private fun failure(code: Int): BridgeFailure = when (code) {
    BiometricPrompt.ERROR_NEGATIVE_BUTTON,
    BiometricPrompt.ERROR_USER_CANCELED,
    BiometricPrompt.ERROR_CANCELED,
    BiometricPrompt.ERROR_TIMEOUT -> BridgeFailure("approval_cancelled", "The biometric check did not finish.")
    BiometricPrompt.ERROR_LOCKOUT,
    BiometricPrompt.ERROR_LOCKOUT_PERMANENT ->
      BridgeFailure("approval_biometrics_locked", "Biometrics are locked on this phone.")
    BiometricPrompt.ERROR_NO_BIOMETRICS,
    BiometricPrompt.ERROR_NO_DEVICE_CREDENTIAL,
    BiometricPrompt.ERROR_HW_NOT_PRESENT,
    BiometricPrompt.ERROR_HW_UNAVAILABLE,
    BiometricPrompt.ERROR_SECURITY_UPDATE_REQUIRED -> noBiometrics()
    else -> BridgeFailure("signer_invalid", "The biometric check failed ($code).")
  }

  private fun generate(alias: String, strongBox: Boolean) {
    val spec = KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_SIGN)
      .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
      .setDigests(KeyProperties.DIGEST_SHA256)
      .setUserAuthenticationRequired(true)
      .setInvalidatedByBiometricEnrollment(true)
    // Before Android 11, a key without a validity time needs a strong biometric for each signature.
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
      spec.setUserAuthenticationParameters(0, KeyProperties.AUTH_BIOMETRIC_STRONG)
    }
    if (strongBox && Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) spec.setIsStrongBoxBacked(true)
    KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, ANDROID_KEYSTORE).run {
      initialize(spec.build())
      generateKeyPair()
    }
  }
}
