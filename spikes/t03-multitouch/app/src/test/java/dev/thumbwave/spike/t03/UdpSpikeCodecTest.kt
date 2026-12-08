package dev.thumbwave.spike.t03

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class UdpSpikeCodecTest {

    @Test
    fun encodeInputMatchesT04HostWireFormat() {
        val pkt = UdpSpikeCodec.encodeInput(
            seq = 0x01020304U,
            clientTxNs = 0x0807060504030201L,
            btnMask = 0x01,
            lx = (-16384).toShort(), // 0xC000 LE -> 0x00, 0xC0
        )

        val expected = byteArrayOf(
            0x04, 0x03, 0x02, 0x01, // seq u32 LE
            0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, // client_tx_ns u64 LE
            0x01, // btn u8
            0x00, 0xC0.toByte(), // lx i16 LE
        )
        assertEquals(15, pkt.size)
        assertArrayEquals(expected, pkt)
    }

    @Test
    fun decodeEchoParses20ByteLittleEndianPacket() {
        val wire = byteArrayOf(
            0x2A, 0x00, 0x00, 0x00, // seq = 42
            0x10, 0x27, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // client_tx_ns = 10000
            0xB8.toByte(), 0x0B, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // host_uinput_ns = 3000
        )

        val echo = UdpSpikeCodec.decodeEcho(wire, wire.size)
        assertEquals(EchoPacket(seq = 42U, clientTxNs = 10_000L, hostUinputNs = 3_000L), echo)
    }

    @Test
    fun decodeEchoReturnsNullOnShortPacket() {
        assertNull(UdpSpikeCodec.decodeEcho(ByteArray(19), 19))
    }
}
