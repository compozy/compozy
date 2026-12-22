package com.compozy.mobilebridge.interop

import android.util.Base64
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.compozy.bridge.PushEnvelope
import com.compozy.bridge.PushText
import java.math.BigInteger
import java.security.AlgorithmParameters
import java.security.KeyFactory
import java.security.PrivateKey
import java.security.spec.ECGenParameterSpec
import java.security.spec.ECParameterSpec
import java.security.spec.ECPrivateKeySpec
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The Android messaging service opens the envelopes that a computer seals (US-022). The Go suite of
 * `internal/mobilepush` and the iOS harness read the same file.
 */
@RunWith(AndroidJUnit4::class)
class PushEnvelopeTest {
    private val vector = JSONObject(
        InstrumentationRegistry.getInstrumentation().context.assets
            .open("push-envelope.json").bufferedReader().use { it.readText() },
    )

    /** `PushKey` of the app also gives a software key, because it unwraps it before use. */
    private val key: PrivateKey = run {
        val curve = AlgorithmParameters.getInstance("EC")
            .apply { init(ECGenParameterSpec("secp256r1")) }
            .getParameterSpec(ECParameterSpec::class.java)
        val secret = Base64.decode(vector.getJSONObject("private_jwk").getString("d"), Base64.URL_SAFE)
        KeyFactory.getInstance("EC").generatePrivate(ECPrivateKeySpec(BigInteger(1, secret), curve))
    }

    @Test
    fun opensTheTextOfAComputer() {
        val want = PushText(vector.getString("title"), vector.getString("body"))
        assertEquals(want, PushEnvelope.open(vector.getString("envelope"), key))
    }

    @Test
    fun refusesEveryOtherEnvelope() {
        val unreadable = vector.getJSONObject("unreadable")
        assertTrue(unreadable.length() > 0)
        for (name in unreadable.keys()) {
            assertThrows(name, Exception::class.java) { PushEnvelope.open(unreadable.getString(name), key) }
        }
    }
}
