package dev.thumbwave.android.session

import java.util.Base64
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PairingUriParserTest {

    private val pubKey = ByteArray(32) { (it + 1).toByte() }
    private val pubKeyB64 = Base64.getUrlEncoder().withoutPadding().encodeToString(pubKey)
    private val expectedHostId = Base64.getUrlEncoder().withoutPadding().encodeToString(pubKey.copyOf(8))

    @Test
    fun parsesMultiCandidateIpv4AndIpv6PairingUriAndRedactsSecrets() {
        val uri = "thumbwave://pair?v=0&host=192.168.1.10%3A47800%2C%5Bfe80%3A%3A1%5D%3A47800%2C192.168.42.10%3A47800" +
            "&pk=$pubKeyB64&tok=secretToken123456&name=My+Linux+PC"

        val parsed = PairingUriParser.parse(uri).getOrThrow()

        assertEquals(expectedHostId, parsed.endpoint.hostId)
        assertEquals("My Linux PC", parsed.endpoint.hostName)
        assertArrayEquals(pubKey, parsed.endpoint.hostStaticPub)
        assertEquals("secretToken123456", parsed.token)
        assertEquals(
            listOf(
                HostAddress("192.168.1.10", 47800),
                HostAddress("fe80::1", 47800),
                HostAddress("192.168.42.10", 47800),
            ),
            parsed.endpoint.addresses,
        )

        val text = parsed.toString()
        assertFalse("token must never appear in toString()", text.contains("secretToken123456"))
        assertFalse("full pubkey must never appear in toString()", text.contains(pubKeyB64))
    }

    @Test
    fun defaultsHostNameToFirstCandidateWhenNameMissing() {
        val uri = "thumbwave://pair?v=0&host=10.0.0.5:47800&pk=$pubKeyB64&tok=abc123"
        val parsed = PairingUriParser.parse(uri).getOrThrow()
        assertEquals("10.0.0.5", parsed.endpoint.hostName)
    }

    @Test
    fun parsesUnencodedIpv6BracketsAndNeverLeaksTokenInErrors() {
        val ipv6Uri = "thumbwave://pair?v=0&host=[fe80::1]:47800&pk=$pubKeyB64&tok=abc123"
        val parsed = PairingUriParser.parse(ipv6Uri).getOrThrow()
        assertEquals(listOf(HostAddress("fe80::1", 47800)), parsed.endpoint.addresses)

        val badWithWhitespace = "thumbwave://pair?v=0&host=10.0.0.1:47800 bad&pk=$pubKeyB64&tok=SUPER_SECRET_TOKEN"
        val err = PairingUriParser.parse(badWithWhitespace).exceptionOrNull()!!
        assertFalse("error must not echo token", err.message.orEmpty().contains("SUPER_SECRET_TOKEN"))
    }

    @Test
    fun rejectsMalformedOrUnsupportedPairingUris() {
        val badUris = listOf(
            "",
            "https://pair?v=0&host=10.0.0.1:47800&pk=$pubKeyB64&tok=abc",
            "thumbwave://other?v=0&host=10.0.0.1:47800&pk=$pubKeyB64&tok=abc",
            "thumbwave://pair?v=1&host=10.0.0.1:47800&pk=$pubKeyB64&tok=abc",
            "thumbwave://pair?v=0&host=&pk=$pubKeyB64&tok=abc",
            "thumbwave://pair?v=0&host=10.0.0.1:0&pk=$pubKeyB64&tok=abc",
            "thumbwave://pair?v=0&host=10.0.0.1:70000&pk=$pubKeyB64&tok=abc",
            "thumbwave://pair?v=0&host=[fe80::1&pk=$pubKeyB64&tok=abc",
            "thumbwave://pair?v=0&host=10.0.0.1:47800&pk=short&tok=abc",
            "thumbwave://pair?v=0&host=10.0.0.1:47800&pk=$pubKeyB64&tok=",
        )
        for (bad in badUris) {
            val result = PairingUriParser.parse(bad)
            assertTrue("expected failure for: $bad", result.isFailure)
        }
    }
}
