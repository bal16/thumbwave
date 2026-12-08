package dev.thumbwave.android.net

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test
import java.io.File

class ControlCodecTest {

    private fun loadVectors(): JsonObject {
        val file = File("../../protocol/testdata/control_vectors.json")
        require(file.exists()) { "Missing test vectors at ${file.absolutePath}" }
        return Json.parseToJsonElement(file.readText()).jsonObject
    }

    @Test
    fun allControlVectorMessagesRoundTripWithExactJsonAndType() {
        val v = loadVectors()
        val messages = v.getValue("messages").jsonArray
        assertEquals(12, messages.size)

        for (item in messages) {
            val obj = item.jsonObject
            val name = obj.getValue("name").jsonPrimitive.content
            val type = obj.getValue("type").jsonPrimitive.int.toUByte()
            val expectedJson = obj.getValue("json")
            val jsonBytes = expectedJson.toString().toByteArray(Charsets.UTF_8)
            val wire = ByteArray(1 + jsonBytes.size).apply {
                this[0] = type.toByte()
                jsonBytes.copyInto(this, 1)
            }

            val decoded = ControlCodec.decode(wire)
            assertEquals("type mismatch for $name", type, decoded.controlType)

            val reencoded = ControlCodec.encode(decoded)
            assertEquals("reencoded type mismatch for $name", type, reencoded[0].toUByte())
            val actualJson = Json.parseToJsonElement(String(reencoded, 1, reencoded.size - 1, Charsets.UTF_8))
            assertEquals("JSON mismatch for $name", expectedJson, actualJson)
        }
    }

    @Test
    fun forwardCompatIgnoresUnknownJsonFields() {
        val v = loadVectors()
        for (item in v.getValue("forward_compat").jsonArray) {
            val obj = item.jsonObject
            val type = obj.getValue("type").jsonPrimitive.int.toUByte()
            val jsonBytes = obj.getValue("json").toString().toByteArray(Charsets.UTF_8)
            val wire = ByteArray(1 + jsonBytes.size).apply {
                this[0] = type.toByte()
                jsonBytes.copyInto(this, 1)
            }

            val decoded = ControlCodec.decode(wire)
            assertEquals(ControlMessage.StopAll(rumbleSeq = 99), decoded)
        }
    }

    @Test
    fun rejectsEmptyOversizedAndUnknownControlType() {
        val maxPayload = loadVectors().getValue("max_payload_bytes").jsonPrimitive.int
        assertEquals(65000, maxPayload)

        assertThrows(ProtocolException::class.java) { ControlCodec.decode(ByteArray(0)) }
        assertThrows(ProtocolException::class.java) { ControlCodec.decode(byteArrayOf(0x01)) }

        val oversized = ByteArray(1 + maxPayload + 1).apply { this[0] = 0x09 }
        assertThrows(ProtocolException::class.java) { ControlCodec.decode(oversized) }

        val unknownType = byteArrayOf(0x7F, '{'.code.toByte(), '}'.code.toByte())
        assertThrows(UnknownControlTypeException::class.java) { ControlCodec.decode(unknownType) }
    }
}
