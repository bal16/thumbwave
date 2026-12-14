package dev.thumbwave.android.net

import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.double
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class UdpCodecTest {

    private fun loadVectors(): JsonObject {
        val file = File("../../protocol/testdata/udp_vectors.json")
        require(file.exists()) { "Missing test vectors at ${file.absolutePath}" }
        return Json.parseToJsonElement(file.readText()).jsonObject
    }

    private fun String.hexToBytes(): ByteArray {
        require(length % 2 == 0) { "Odd hex length: $length" }
        return ByteArray(length / 2) { i -> substring(i * 2, i * 2 + 2).toInt(16).toByte() }
    }

    @Test
    fun headerVectorsEncodeAndDecodeBitForBit() {
        val v = loadVectors()
        for (item in v.getValue("headers").jsonArray) {
            val obj = item.jsonObject
            val expectedHex = obj.getValue("hex").jsonPrimitive.content.hexToBytes()
            val header = UdpHeader(
                version = obj.getValue("version").jsonPrimitive.int.toUByte(),
                type = obj.getValue("type").jsonPrimitive.int.toUByte(),
                sessionId = obj.getValue("session_id").jsonPrimitive.long.toUInt(),
                counter = obj.getValue("counter").jsonPrimitive.long.toULong(),
            )
            assertArrayEquals(expectedHex, UdpCodec.encodeHeader(header))
            assertEquals(header, UdpCodec.decodeHeader(expectedHex))
        }

        for (item in v.getValue("invalid_headers").jsonArray) {
            val obj = item.jsonObject
            val bad = obj.getValue("hex").jsonPrimitive.content.hexToBytes()
            assertThrows(obj.getValue("name").jsonPrimitive.content, ProtocolException::class.java) {
                UdpCodec.decodeHeader(bad)
            }
        }
    }

    @Test
    fun inputStateVectorsEncodeAndDecodeBitForBit() {
        val v = loadVectors()
        for (item in v.getValue("input_states").jsonArray) {
            val obj = item.jsonObject
            val expected = obj.getValue("hex").jsonPrimitive.content.hexToBytes()
            val msg = UdpMessage.InputState(
                seq = obj.getValue("seq").jsonPrimitive.int.toUShort(),
                buttons = obj.getValue("buttons").jsonPrimitive.long.toUInt(),
                lx = obj.getValue("lx").jsonPrimitive.int.toShort(),
                ly = obj.getValue("ly").jsonPrimitive.int.toShort(),
                rx = obj.getValue("rx").jsonPrimitive.int.toShort(),
                ry = obj.getValue("ry").jsonPrimitive.int.toShort(),
                lt = obj.getValue("lt").jsonPrimitive.int.toUByte(),
                rt = obj.getValue("rt").jsonPrimitive.int.toUByte(),
            )
            assertArrayEquals(expected, UdpCodec.encode(msg))
            assertEquals(msg, UdpCodec.decode(UdpMsgType.INPUT_STATE, expected))
        }
    }

    @Test
    fun motionVectorsEncodeDecodeAndRejectInvalid() {
        val v = loadVectors()
        for (item in v.getValue("motions").jsonArray) {
            val obj = item.jsonObject
            val expected = obj.getValue("hex").jsonPrimitive.content.hexToBytes()
            val accel = obj.getValue("accel").jsonArray.map { it.jsonPrimitive.double.toFloat() }
            val gyro = obj.getValue("gyro").jsonArray.map { it.jsonPrimitive.double.toFloat() }
            val msg = UdpMessage.Motion(
                tsUs = obj.getValue("ts_us").jsonPrimitive.long.toULong(),
                accelX = accel[0],
                accelY = accel[1],
                accelZ = accel[2],
                gyroX = gyro[0],
                gyroY = gyro[1],
                gyroZ = gyro[2],
                rotation = obj.getValue("rotation").jsonPrimitive.int.toUByte(),
            )
            assertArrayEquals(expected, UdpCodec.encode(msg))
            assertEquals(msg, UdpCodec.decode(UdpMsgType.MOTION, expected))
        }

        for (item in v.getValue("invalid_motions").jsonArray) {
            val obj = item.jsonObject
            val bad = obj.getValue("hex").jsonPrimitive.content.hexToBytes()
            assertThrows(obj.getValue("name").jsonPrimitive.content, ProtocolException::class.java) {
                UdpCodec.decode(UdpMsgType.MOTION, bad)
            }
        }
    }

    @Test
    fun rumbleLightbarPingPongVectorsEncodeDecodeAndRejectInvalid() {
        val v = loadVectors()
        for (item in v.getValue("rumbles").jsonArray) {
            val obj = item.jsonObject
            val expected = obj.getValue("hex").jsonPrimitive.content.hexToBytes()
            val msg = UdpMessage.Rumble(
                rumbleSeq = obj.getValue("rumble_seq").jsonPrimitive.int.toUShort(),
                effectId = obj.getValue("effect_id").jsonPrimitive.int.toUShort(),
                op = obj.getValue("op").jsonPrimitive.int.toUByte(),
                strong = obj.getValue("strong").jsonPrimitive.int.toUShort(),
                weak = obj.getValue("weak").jsonPrimitive.int.toUShort(),
                durationMs = obj.getValue("duration_ms").jsonPrimitive.int.toUShort(),
                delayMs = obj.getValue("delay_ms").jsonPrimitive.int.toUShort(),
            )
            assertArrayEquals(expected, UdpCodec.encode(msg))
            assertEquals(msg, UdpCodec.decode(UdpMsgType.RUMBLE, expected))
        }

        for (item in v.getValue("invalid_rumbles").jsonArray) {
            val obj = item.jsonObject
            val bad = obj.getValue("hex").jsonPrimitive.content.hexToBytes()
            assertThrows(obj.getValue("name").jsonPrimitive.content, ProtocolException::class.java) {
                UdpCodec.decode(UdpMsgType.RUMBLE, bad)
            }
        }

        for (item in v.getValue("lightbars").jsonArray) {
            val obj = item.jsonObject
            val expected = obj.getValue("hex").jsonPrimitive.content.hexToBytes()
            val msg = UdpMessage.Lightbar(
                r = obj.getValue("r").jsonPrimitive.int.toUByte(),
                g = obj.getValue("g").jsonPrimitive.int.toUByte(),
                b = obj.getValue("b").jsonPrimitive.int.toUByte(),
                playerLed = obj.getValue("player_led").jsonPrimitive.int.toUByte(),
            )
            assertArrayEquals(expected, UdpCodec.encode(msg))
            assertEquals(msg, UdpCodec.decode(UdpMsgType.LIGHTBAR, expected))
        }

        for (item in v.getValue("pings").jsonArray) {
            val obj = item.jsonObject
            val expected = obj.getValue("hex").jsonPrimitive.content.hexToBytes()
            val msg = UdpMessage.Ping(
                token = obj.getValue("token").jsonPrimitive.long.toUInt(),
                tsUs = obj.getValue("ts_us").jsonPrimitive.long.toULong(),
            )
            assertArrayEquals(expected, UdpCodec.encode(msg))
            assertEquals(msg, UdpCodec.decode(UdpMsgType.PING, expected))
        }

        for (item in v.getValue("pongs").jsonArray) {
            val obj = item.jsonObject
            val expected = obj.getValue("hex").jsonPrimitive.content.hexToBytes()
            val msg = UdpMessage.Pong(
                token = obj.getValue("token").jsonPrimitive.long.toUInt(),
                tsUs = obj.getValue("ts_us").jsonPrimitive.long.toULong(),
                peerTsUs = obj.getValue("peer_ts_us").jsonPrimitive.long.toULong(),
            )
            assertArrayEquals(expected, UdpCodec.encode(msg))
            assertEquals(msg, UdpCodec.decode(UdpMsgType.PONG, expected))
        }
    }

    @Test
    fun touchpadVectorsEncodeDecodeAndRejectInvalid() {
        assertEquals(10, UdpMsgType.expectedPayloadSize(UdpMsgType.TOUCHPAD))
        val v = loadVectors()
        for (item in v.getValue("touchpads").jsonArray) {
            val obj = item.jsonObject
            val expected = obj.getValue("hex").jsonPrimitive.content.hexToBytes()
            val contacts = obj.getValue("contacts").jsonArray.map { c ->
                val co = c.jsonObject
                TouchpadContact(
                    active = co.getValue("active").jsonPrimitive.boolean,
                    trackingId = co.getValue("tracking_id").jsonPrimitive.int.toUByte(),
                    x = co.getValue("x").jsonPrimitive.int.toUShort(),
                    y = co.getValue("y").jsonPrimitive.int.toUShort(),
                )
            }
            val msg = UdpMessage.Touchpad(finger0 = contacts[0], finger1 = contacts[1])
            assertArrayEquals(expected, UdpCodec.encode(msg))
            assertEquals(msg, UdpCodec.decode(UdpMsgType.TOUCHPAD, expected))
        }

        for (item in v.getValue("invalid_touchpads").jsonArray) {
            val obj = item.jsonObject
            val bad = obj.getValue("hex").jsonPrimitive.content.hexToBytes()
            assertThrows(obj.getValue("name").jsonPrimitive.content, ProtocolException::class.java) {
                UdpCodec.decode(UdpMsgType.TOUCHPAD, bad)
            }
        }
    }
}
