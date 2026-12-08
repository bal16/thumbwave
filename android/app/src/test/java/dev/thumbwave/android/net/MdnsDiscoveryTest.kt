package dev.thumbwave.android.net

import java.util.Base64
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class MdnsDiscoveryTest {

    @Test
    fun parsesValidThumbwaveTxtRecord() {
        val fpBytes = byteArrayOf(1, 2, 3, 4, 5, 6, 7, 8)
        val fpB64 = Base64.getUrlEncoder().withoutPadding().encodeToString(fpBytes)
        val attrs = mapOf(
            "v" to "0".toByteArray(),
            "name" to "gaming-pc".toByteArray(),
            "pk" to fpB64.toByteArray(),
        )

        val parsed = MdnsTxtParser.parse(attrs)
        assertEquals(0, parsed?.protocolVersion)
        assertEquals("gaming-pc", parsed?.hostName)
        assertEquals(fpB64, parsed?.pkFingerprint)
    }

    @Test
    fun rejectsMalformedOrWrongVersionTxtRecords() {
        val validPk = Base64.getUrlEncoder().withoutPadding().encodeToString(ByteArray(8) { 7 })

        // Wrong version
        assertNull(
            MdnsTxtParser.parse(
                mapOf(
                    "v" to "1".toByteArray(),
                    "name" to "pc".toByteArray(),
                    "pk" to validPk.toByteArray(),
                ),
            ),
        )
        // Missing name
        assertNull(
            MdnsTxtParser.parse(
                mapOf(
                    "v" to "0".toByteArray(),
                    "pk" to validPk.toByteArray(),
                ),
            ),
        )
        // Short pk fingerprint (< 8 bytes)
        val shortPk = Base64.getUrlEncoder().withoutPadding().encodeToString(ByteArray(4) { 7 })
        assertNull(
            MdnsTxtParser.parse(
                mapOf(
                    "v" to "0".toByteArray(),
                    "name" to "pc".toByteArray(),
                    "pk" to shortPk.toByteArray(),
                ),
            ),
        )
        // Invalid base64url
        assertNull(
            MdnsTxtParser.parse(
                mapOf(
                    "v" to "0".toByteArray(),
                    "name" to "pc".toByteArray(),
                    "pk" to "!!!not-b64!!!".toByteArray(),
                ),
            ),
        )
    }

    @Test
    fun serializedResolveQueueRunsExactlyOneResolveAtATime() {
        val started = mutableListOf<String>()
        val queue = SerializedResolveQueue<String>(
            keyOf = { it },
            dispatch = { started.add(it) },
        )

        queue.enqueue("host-a")
        queue.enqueue("host-b")
        queue.enqueue("host-b") // duplicate while queued -> ignored
        queue.enqueue("host-c")

        assertEquals(listOf("host-a"), started)

        queue.onFinished("host-a")
        assertEquals(listOf("host-a", "host-b"), started)

        queue.onFinished("host-b")
        assertEquals(listOf("host-a", "host-b", "host-c"), started)

        queue.onFinished("host-c")
        assertEquals(listOf("host-a", "host-b", "host-c"), started)
        assertTrue(!queue.isBusy)
    }
}
