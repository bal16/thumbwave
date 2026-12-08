package dev.thumbwave.spike.t04

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class LatencyPacketCodecTest {

    @Test
    fun encodeRequestMatchesT04GoHostWireFormat() {
        val wire = LatencyPacketCodec.encodeRequest(
            seq = 0x01020304U,
            clientTxNs = 0x0807060504030201L,
            btn = 1,
            lx = (-16384).toShort(),
        )
        val expected = byteArrayOf(
            0x04, 0x03, 0x02, 0x01,
            0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08,
            0x01,
            0x00, 0xC0.toByte(),
        )
        assertEquals(15, wire.size)
        assertArrayEquals(expected, wire)
    }

    @Test
    fun decodeEchoParses20ByteLittleEndianAndRejectsShort() {
        val wire = byteArrayOf(
            0x07, 0x00, 0x00, 0x00,
            0x88.toByte(), 0x13, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
            0xE8.toByte(), 0x03, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
        )
        assertEquals(LatencyEcho(seq = 7U, clientTxNs = 5_000L, hostUinputNs = 1_000L), LatencyPacketCodec.decodeEcho(wire, 20))
        assertNull(LatencyPacketCodec.decodeEcho(ByteArray(19), 19))
    }
}
