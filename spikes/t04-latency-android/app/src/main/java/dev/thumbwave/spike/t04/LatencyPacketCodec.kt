package dev.thumbwave.spike.t04

import java.nio.ByteBuffer
import java.nio.ByteOrder

data class LatencyEcho(
    val seq: UInt,
    val clientTxNs: Long,
    val hostUinputNs: Long,
)

object LatencyPacketCodec {
    const val REQ_SIZE = 15
    const val ECHO_SIZE = 20

    fun encodeRequest(seq: UInt, clientTxNs: Long, btn: Int, lx: Short): ByteArray {
        val buf = ByteBuffer.allocate(REQ_SIZE).order(ByteOrder.LITTLE_ENDIAN)
        buf.putInt(seq.toInt())
        buf.putLong(clientTxNs)
        buf.put((btn and 0xFF).toByte())
        buf.putShort(lx)
        return buf.array()
    }

    fun decodeEcho(packet: ByteArray, length: Int = packet.size): LatencyEcho? {
        if (length < ECHO_SIZE || packet.size < ECHO_SIZE) return null
        val buf = ByteBuffer.wrap(packet, 0, ECHO_SIZE).order(ByteOrder.LITTLE_ENDIAN)
        return LatencyEcho(
            seq = buf.int.toUInt(),
            clientTxNs = buf.long,
            hostUinputNs = buf.long,
        )
    }
}
