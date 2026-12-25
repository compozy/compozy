package com.compozy.bridge

import android.content.Context
import android.content.SharedPreferences
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey
import java.io.IOException
import java.security.GeneralSecurityException
import java.security.KeyStore

/**
 * Cloud device session in EncryptedSharedPreferences. Tokens never leave native code, and the
 * string form of this type never shows them.
 */
data class StoredSession(
  val accessToken: String,
  val refreshToken: String,
  val deviceId: String,
  val accountId: String,
  val accountJson: String?,
  /** The rotation ID of a refresh whose result is unknown. See [CloudSession]. */
  val pendingRotationId: String? = null,
) {
  override fun toString() = "StoredSession(redacted)"
}

/** Encrypted storage for the device session and the MMKV key. The Keystore holds the master key. */
class SecureStore(context: Context) {
  private val prefs: SharedPreferences = open(context.applicationContext)

  fun loadSession(): StoredSession? {
    val access = prefs.getString("access_token", null) ?: return null
    val refresh = prefs.getString("refresh_token", null) ?: return null
    val device = prefs.getString("device_id", null) ?: return null
    return StoredSession(
      accessToken = access,
      refreshToken = refresh,
      deviceId = device,
      accountId = prefs.getString("account_id", "") ?: "",
      accountJson = prefs.getString("account_json", null),
      pendingRotationId = prefs.getString("pending_rotation_id", null),
    )
  }

  /** Writes to disk before it returns, and throws when the write fails. */
  fun saveSession(session: StoredSession) = write {
    putString("access_token", session.accessToken)
    putString("refresh_token", session.refreshToken)
    putString("device_id", session.deviceId)
    putString("account_id", session.accountId)
    putString("account_json", session.accountJson)
    putString("pending_rotation_id", session.pendingRotationId)
  }

  fun clearSession() = write {
    remove("access_token")
    remove("refresh_token")
    remove("device_id")
    remove("account_id")
    remove("account_json")
    remove("pending_rotation_id")
  }

  /** Random key for the encrypted MMKV instance (Business Rule 35). Not a credential. */
  @Synchronized
  fun storageKey(): String {
    prefs.getString("storage_key", null)?.let { return it }
    // 24 random bytes are 32 characters: the full AES-256 key length that MMKV accepts.
    val key = Jws.randomToken(24)
    write { putString("storage_key", key) }
    return key
  }

  fun clearStorageKey() = write { remove("storage_key") }

  private fun write(edit: SharedPreferences.Editor.() -> Unit) {
    if (!prefs.edit().apply(edit).commit()) {
      throw BridgeFailure("keystore_failed", "Can't save credentials on this phone.")
    }
  }

  private companion object {
    const val FILE = "compozy_bridge_secure"

    /**
     * Opens the store. A file whose Keystore key is gone (a device transfer, or a Keystore reset)
     * can never be read again, so after a second failure the store starts empty: signed out.
     */
    fun open(context: Context): SharedPreferences {
      repeat(2) {
        try {
          return create(context)
        } catch (_: GeneralSecurityException) {
        } catch (_: IOException) {
        }
      }
      context.deleteSharedPreferences(FILE)
      runCatching {
        KeyStore.getInstance("AndroidKeyStore").apply { load(null) }.deleteEntry(MasterKey.DEFAULT_MASTER_KEY_ALIAS)
      }
      return create(context)
    }

    fun create(context: Context): SharedPreferences = EncryptedSharedPreferences.create(
      context,
      FILE,
      MasterKey.Builder(context).setKeyScheme(MasterKey.KeyScheme.AES256_GCM).build(),
      EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
      EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM,
    )
  }
}

/**
 * A sign-out that started and did not finish. The mark is on the disk, so it stays after the end of
 * the process. It holds no secret, and its file works also when the Keystore fails.
 */
class SignOutMark(context: Context) {
  private val prefs = context.applicationContext.getSharedPreferences("compozy_bridge_sign_out", Context.MODE_PRIVATE)

  val isSet: Boolean get() = prefs.getBoolean(PENDING, false)

  fun set() {
    prefs.edit().putBoolean(PENDING, true).commit()
  }

  fun clear() {
    prefs.edit().remove(PENDING).commit()
  }

  private companion object {
    const val PENDING = "pending"
  }
}
