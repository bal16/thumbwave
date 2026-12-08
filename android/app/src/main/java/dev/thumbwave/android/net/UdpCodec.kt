package dev.thumbwave.android.net

import java.nio.ByteBuffer
import java.nio.ByteOrder

open class ProtocolException(message: String, cause: Throwable? = null) : Exception(message, cause)

object RumbleOp {
    const val PLAY: UByte = 1u
    const val STOP: UByte = 2u
    const val STOP_ALL: UByte = 3u
}

object UdpMsgType {
    const val INPUT_STATE: UByte = 0x01u
    const val MOTION: UByte = 0x02u
    const val RUMBLE: UByte = 0x10u
    const val LIGHTBAR: UByte = 0x11u
    const val PING: UByte = 0x20u
    const val PONG: UByte = 0x21u

    fun expectedPayloadSize(type: UByte): Int? = when (type) {
        INPUT_STATE -> UdpCodec.INPUT_STATE_SIZE
        MOTION -> UdpCodec.MOTION_SIZE
        RUMBLE -> UdpCodec.RUMBLE_SIZE
        LIGHTBAR -> UdpCodec.LIGHTBAR_SIZE
        PING -> UdpCodec.PING_SIZE
        PONG -> UdpCodec.PONG_SIZE
        else -> null
    }
}

data class UdpHeader(
    val version: UByte,
    val type: UByte,
    val sessionId: UInt,
    val counter: ULong,
)

sealed interface UdpMessage {
    val msgType: UByte

    data class InputState(
        val seq: UShort,
        val buttons: UInt,
        val lx: Short,
        val ly: Short,
        val rx: Short,
        val ry: Short,
        val lt: UByte,
        val rt: UByte,
    ) : UdpMessage {
        override val msgType: UByte get() = UdpMsgType.INPUT_STATE
    }

    data class Motion(
        val tsUs: ULong,
        val accelX: Float,
        val accelY: Float,
        val accelZ: Float,
        val gyroX: Float,
        val gyroY: Float,
        val gyroZ: Float,
        val rotation: UByte,
    ) : UdpMessage {
        override val msgType: UByte get() = UdpMsgType.MOTION
    }

    data class Rumble(
        val rumbleSeq: UShort,
        val effectId: UShort,
        val op: UByte,
        val strong: UShort,
        val weak: UShort,
        val durationMs: UShort,
        val delayMs: UShort,
    ) : UdpMessage {
        override val msgType: UByte get() = UdpMsgType.RUMBLE
    }

    data class Lightbar(
        val r: UByte,
        val g: UByte,
        val b: UByte,
        val playerLed: UByte,
    ) : UdpMessage {
        override val msgType: UByte get() = UdpMsgType.LIGHTBAR
    }

    data class Ping(
        val token: UInt,
        val tsUs: ULong,
    ) : UdpMessage {
        override val msgType: UByte get() = UdpMsgType.PING
    }

    data class Pong(
        val token: UInt,
        val tsUs: ULong,
        val peerTsUs: ULong,
    ) : UdpMessage {
        override val msgType: UByte get() = UdpMsgType.PONG
    }
}

object UdpCodec {
    const val MAGIC_0: Byte = 'T'.code.toByte()
    const val MAGIC_1: Byte = 'W'.code.toByte()
    const val PROTOCOL_VERSION: UByte = 0u
    const val HEADER_SIZE = 16
    const val INPUT_STATE_SIZE = 16
    const val MOTION_SIZE = 33
    const val RUMBLE_SIZE = 13
    const val LIGHTBAR_SIZE = 4
    const val PING_SIZE = 12
    const val PONG_SIZE = 20

    fun encodeHeader(header: UdpHeader): ByteArray {
        if (header.sessionId == 0u) throw ProtocolException("session_id must be non-zero")
        val buf = ByteBuffer.allocate(HEADER_SIZE).order(ByteOrder.LITTLE_ENDIAN)
        buf.put(MAGIC_0)
        buf.put(MAGIC_1)
        buf.put(header.version.toByte())
        buf.put(header.type.toByte())
        buf.putInt(header.sessionId.toInt())
        buf.putLong(header.counter.toLong())
        return buf.array()
    }

    fun decodeHeader(bytes: ByteArray, offset: Int = 0, length: Int = bytes.size - offset): UdpHeader {
        if (length < HEADER_SIZE) throw ProtocolException("UDP header too short: $length")
        if (bytes[offset] != MAGIC_0 || bytes[offset + 1] != MAGIC_1) {
            throw ProtocolException("Bad UDP magic")
        }
        val version = bytes[offset + 2].toUByte()
        if (version != PROTOCOL_VERSION) {
            throw ProtocolException("Unsupported UDP protocol version: $version")
        }
        val type = bytes[offset + 3].toUByte()
        val buf = ByteBuffer.wrap(bytes, offset + 4, 12).order(ByteOrder.LITTLE_ENDIAN)
        val sessionId = buf.int.toUInt()
        if (sessionId == 0u) throw ProtocolException("Zero session_id")
        val counter = buf.long.toULong()
        return UdpHeader(version = version, type = type, sessionId = sessionId, counter = counter)
    }

    fun encode(msg: UdpMessage): ByteArray = when (msg) {
        is UdpMessage.InputState -> ByteBuffer.allocate(INPUT_STATE_SIZE).order(ByteOrder.LITTLE_ENDIAN).apply {
            putShort(msg.seq.toShort())
            putInt(msg.buttons.toInt())
            putShort(msg.lx)
            putShort(msg.ly)
            putShort(msg.rx)
            putShort(msg.ry)
            put(msg.lt.toByte())
            put(msg.rt.toByte())
        }.array()

        is UdpMessage.Motion -> {
            validateMotion(msg)
            ByteBuffer.allocate(MOTION_SIZE).order(ByteOrder.LITTLE_ENDIAN).apply {
                putLong(msg.tsUs.toLong())
                putFloat(msg.accelX)
                putFloat(msg.accelY)
                putFloat(msg.accelZ)
                putFloat(msg.gyroX)
                putFloat(msg.gyroY)
                putFloat(msg.gyroZ)
                put(msg.rotation.toByte())
            }.array()
        }

        is UdpMessage.Rumble -> {
            if (msg.op !in RumbleOp.PLAY..RumbleOp.STOP_ALL) {
                throw ProtocolException("Invalid rumble op: ${msg.op}")
            }
            ByteBuffer.allocate(RUMBLE_SIZE).order(ByteOrder.LITTLE_ENDIAN).apply {
                putShort(msg.rumbleSeq.toShort())
                putShort(msg.effectId.toShort())
                put(msg.op.toByte())
                putShort(msg.strong.toShort())
                putShort(msg.weak.toShort())
                putShort(msg.durationMs.toShort())
                putShort(msg.delayMs.toShort())
            }.array()
        }

        is UdpMessage.Lightbar -> byteArrayOf(
            msg.r.toByte(),
            msg.g.toByte(),
            msg.b.toByte(),
            msg.playerLed.toByte(),
        )

        is UdpMessage.Ping -> ByteBuffer.allocate(PING_SIZE).order(ByteOrder.LITTLE_ENDIAN).apply {
            putInt(msg.token.toInt())
            putLong(msg.tsUs.toLong())
        }.array()

        is UdpMessage.Pong -> ByteBuffer.allocate(PONG_SIZE).order(ByteOrder.LITTLE_ENDIAN).apply {
            putInt(msg.token.toInt())
            putLong(msg.tsUs.toLong())
            putLong(msg.peerTsUs.toLong())
        }.array()
    }

    fun decode(type: UByte, payload: ByteArray): UdpMessage? = when (type) {
        UdpMsgType.INPUT_STATE -> {
            requireLen(payload, INPUT_STATE_SIZE, "INPUT_STATE")
            val buf = ByteBuffer.wrap(payload).order(ByteOrder.LITTLE_ENDIAN)
            UdpMessage.InputState(
                seq = buf.short.toUShort(),
                buttons = buf.int.toUInt(),
                lx = buf.short,
                ly = buf.short,
                rx = buf.short,
                ry = buf.short,
                lt = buf.get().toUByte(),
                rt = buf.get().toUByte(),
            )
        }

        UdpMsgType.MOTION -> {
            requireLen(payload, MOTION_SIZE, "MOTION")
            val buf = ByteBuffer.wrap(payload).order(ByteOrder.LITTLE_ENDIAN)
            val msg = UdpMessage.Motion(
                tsUs = buf.long.toULong(),
                accelX = buf.float,
                accelY = buf.float,
                accelZ = buf.float,
                gyroX = buf.float,
                gyroY = buf.float,
                gyroZ = buf.float,
                rotation = buf.get().toUByte(),
            )
            validateMotion(msg)
            msg
        }

        UdpMsgType.RUMBLE -> {
            requireLen(payload, RUMBLE_SIZE, "RUMBLE")
            val buf = ByteBuffer.wrap(payload).order(ByteOrder.LITTLE_ENDIAN)
            val rumbleSeq = buf.short.toUShort()
            val effectId = buf.short.toUShort()
            val op = buf.get().toUByte()
            if (op !in RumbleOp.PLAY..RumbleOp.STOP_ALL) {
                throw ProtocolException("Invalid rumble op: $op")
            }
            UdpMessage.Rumble(
                rumbleSeq = rumbleSeq,
                effectId = effectId,
                op = op,
                strong = buf.short.toUShort(),
                weak = buf.short.toUShort(),
                durationMs = buf.short.toUShort(),
                delayMs = buf.short.toUShort(),
            )
        }

        UdpMsgType.LIGHTBAR -> {
            requireLen(payload, LIGHTBAR_SIZE, "LIGHTBAR")
            UdpMessage.Lightbar(
                r = payload[0].toUByte(),
                g = payload[1].toUByte(),
                b = payload[2].toUByte(),
                playerLed = payload[3].toUByte(),
            )
        }

        UdpMsgType.PING -> {
            requireLen(payload, PING_SIZE, "PING")
            val buf = ByteBuffer.wrap(payload).order(ByteOrder.LITTLE_ENDIAN)
            UdpMessage.Ping(token = buf.int.toUInt(), tsUs = buf.long.toULong())
        }

        UdpMsgType.PONG -> {
            requireLen(payload, PONG_SIZE, "PONG")
            val buf = ByteBuffer.wrap(payload).order(ByteOrder.LITTLE_ENDIAN)
            UdpMessage.Pong(
                token = buf.int.toUInt(),
                tsUs = buf.long.toULong(),
                peerTsUs = buf.long.toULong(),
            )
        }

        // Unknown UDP message types are silently ignored per docs/PROTOCOL.md Section 3.2.
        else -> null
    }

    private fun requireLen(payload: ByteArray, expected: Int, name: String) {
        if (payload.size != expected) {
            throw ProtocolException("$name payload len ${payload.size} != $expected")
        }
    }

    private fun validateMotion(msg: UdpMessage.Motion) {
        if (!msg.accelX.isFinite() || !msg.accelY.isFinite() || !msg.accelZ.isFinite() ||
            !msg.gyroX.isFinite() || !msg.gyroY.isFinite() || !msg.gyroZ.isFinite()
        ) {
            throw ProtocolException("Non-finite float in MOTION payload")
        }
        if (msg.rotation > 3u) {
            throw ProtocolException("Invalid MOTION rotation: ${msg.rotation}")
        }
    }
}
