package com.compozy.mobilebridge.interop

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import android.util.Log
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.math.BigInteger
import java.security.KeyPair
import java.security.KeyPairGenerator
import java.security.Signature
import java.security.interfaces.ECPublicKey
import java.security.spec.ECGenParameterSpec
import java.util.UUID
import mobilebridge.Client
import mobilebridge.GrantSource
import mobilebridge.Mobilebridge
import mobilebridge.Signer
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith

/**
 * IT-031 (Android): the bound AAR mints with an Android Keystore signer and calls
 * GET /api/sessions on the CI tunnel fixture. It also logs the S2 gate timings.
 */
@RunWith(AndroidJUnit4::class)
class MobilebridgeInteropTest {
    private data class Fixture(val origin: String, val pin: String, val computer: String, val grant: String)

    private fun fixture(): Fixture =
        Fixture(argument("fixtureOrigin"), argument("fixturePin"), argument("fixtureComputer"), argument("fixtureGrant"))

    /** Fails on a missing argument, because a skip would let CI pass without IT-031. */
    private fun argument(name: String): String =
        requireNotNull(InstrumentationRegistry.getArguments().getString(name)) { "Pass the $name runner argument" }

    private fun newClient(fixture: Fixture): Client =
        Mobilebridge.newClient(KeystoreSigner(), StaticGrantSource(fixture.grant))

    private fun listSessions(client: Client, fixture: Fixture): Int {
        val request = JSONObject().put("method", "GET").put("path", "/api/sessions")
        val result = JSONObject(String(client.request(fixture.computer, request.toString().toByteArray())))
        return result.getInt("status")
    }

    @Test
    fun mintAndListSessions() {
        val fixture = fixture()
        val client = newClient(fixture)
        try {
            client.connect(fixture.computer, fixture.origin, fixture.pin)
            assertEquals(200, listSessions(client, fixture))
        } finally {
            client.forget()
        }
    }

    @Test
    fun gateTimings() {
        val fixture = fixture()
        val cold = mutableListOf<Double>()
        repeat(10) {
            val client = newClient(fixture)
            val start = System.nanoTime()
            client.connect(fixture.computer, fixture.origin, fixture.pin)
            cold += (System.nanoTime() - start) / 1e6
            client.forget()
        }
        val client = newClient(fixture)
        val resume = mutableListOf<Double>()
        try {
            client.connect(fixture.computer, fixture.origin, fixture.pin)
            repeat(10) {
                client.suspend()
                val start = System.nanoTime()
                assertEquals(200, listSessions(client, fixture))
                resume += (System.nanoTime() - start) / 1e6
            }
        } finally {
            client.forget()
        }
        Log.i(GATE_TAG, "MOBILEBRIDGE_GATE platform=android metric=cold_connect_ms p50=${median(cold)}")
        Log.i(GATE_TAG, "MOBILEBRIDGE_GATE platform=android metric=resume_ms p50=${median(resume)}")
    }

    private fun median(values: List<Double>): String = "%.1f".format(values.sorted()[values.size / 2])

    companion object {
        const val GATE_TAG = "MobilebridgeGate"
    }
}

/** An Android Keystore P-256 signer that returns raw r||s over a SHA-256 digest. */
class KeystoreSigner : Signer {
    private val keys: KeyPair

    init {
        val alias = "mobilebridge-interop-" + UUID.randomUUID()
        val generator = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore")
        generator.initialize(
            KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_SIGN)
                .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
                .setDigests(KeyProperties.DIGEST_NONE, KeyProperties.DIGEST_SHA256)
                .build(),
        )
        keys = generator.generateKeyPair()
    }

    override fun publicJWK(): String {
        val point = (keys.public as ECPublicKey).w
        return JSONObject()
            .put("kty", "EC")
            .put("crv", "P-256")
            .put("x", base64Url(fixed(point.affineX)))
            .put("y", base64Url(fixed(point.affineY)))
            .toString()
    }

    override fun signES256(digest: ByteArray?): ByteArray {
        val signature = Signature.getInstance("NONEwithECDSA")
        signature.initSign(keys.private)
        signature.update(requireNotNull(digest))
        return raw(signature.sign())
    }

    private fun fixed(value: BigInteger): ByteArray {
        val bytes = value.toByteArray().dropWhile { it == 0.toByte() }.toByteArray()
        return ByteArray(32 - bytes.size) + bytes
    }

    /** Converts an ASN.1 DER ECDSA signature to raw r||s with 32-byte halves. */
    private fun raw(der: ByteArray): ByteArray {
        var index = if (der[1].toInt() and 0x80 == 0) 2 else 2 + (der[1].toInt() and 0x7f)
        fun integer(): ByteArray {
            require(der[index] == 0x02.toByte()) { "invalid DER signature" }
            val length = der[index + 1].toInt()
            val value = der.copyOfRange(index + 2, index + 2 + length)
            index += 2 + length
            return fixed(BigInteger(1, value))
        }
        val r = integer()
        val s = integer()
        return r + s
    }

    private fun base64Url(bytes: ByteArray): String =
        Base64.encodeToString(bytes, Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP)
}

/** Returns one static fixture grant, like the native cloud GrantSource returns a cloud grant. */
class StaticGrantSource(private val grant: String) : GrantSource {
    override fun grant(computerID: String?): String = grant
}
