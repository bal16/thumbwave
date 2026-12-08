package dev.thumbwave.spike.t06

import org.json.JSONObject
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Test
import java.io.File

class NoiseIkSessionTest {

    private fun loadVectors(): JSONObject {
        val file = File("../../../protocol/testdata/noise_aead_vectors.json")
        require(file.exists()) { "Missing test vectors at ${file.absolutePath}" }
        return JSONObject(file.readText())
    }

    private fun String.hexToBytes(): ByteArray {
        require(length % 2 == 0) { "Odd hex length: $length" }
        return ByteArray(length / 2) { i ->
            substring(i * 2, i * 2 + 2).toInt(16).toByte()
        }
    }

    @Test
    fun initiatorReproducesGoFixedVectors() {
        val v = loadVectors()
        val prologue = v.getString("prologue").toByteArray(Charsets.UTF_8)
        val clientStaticPriv = v.getString("client_static_seed_hex").hexToBytes()
        val hostStaticPub = v.getString("host_static_pub_hex").hexToBytes()
        val clientEphPriv = v.getString("client_eph_rng_hex").hexToBytes()

        val (session, msg1) = NoiseIkSession.startInitiator(
            clientStaticPriv = clientStaticPriv,
            hostStaticPub = hostStaticPub,
            prologue = prologue,
            fixedEphemeralPriv = clientEphPriv,
        )

        val expectedMsg1 = v.getString("noise_msg1_hex").hexToBytes()
        assertEquals(96, msg1.size)
        assertArrayEquals(expectedMsg1, msg1)

        val msg2 = v.getString("noise_msg2_hex").hexToBytes()
        val transport = session.completeHandshake(msg2)
        try {
            val expectedHash = v.getString("handshake_hash_hex").hexToBytes()
            assertArrayEquals(expectedHash, transport.handshakeHash)
        } finally {
            transport.close()
        }
    }
}
