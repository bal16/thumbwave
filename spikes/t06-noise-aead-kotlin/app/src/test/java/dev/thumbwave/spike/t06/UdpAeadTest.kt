package dev.thumbwave.spike.t06

import org.json.JSONObject
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test
import java.io.File

class UdpAeadTest {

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
    fun deriveUdpKeysReproducesGoFixedVectors() {
        val v = loadVectors()
        val masterSecret = v.getString("udp_master_secret_hex").hexToBytes()
        val handshakeHash = v.getString("handshake_hash_hex").hexToBytes()

        val keys = UdpAead.deriveKeys(masterSecret, handshakeHash)

        assertArrayEquals(v.getString("k_c2h_hex").hexToBytes(), keys.c2h)
        assertArrayEquals(v.getString("k_h2c_hex").hexToBytes(), keys.h2c)
    }

    @Test
    fun sealAndOpenReproduceGoUdpFixedVectors() {
        val v = loadVectors()
        val keys = UdpAead.deriveKeys(
            masterSecret = v.getString("udp_master_secret_hex").hexToBytes(),
            handshakeHash = v.getString("handshake_hash_hex").hexToBytes(),
        )
        val sessionId = v.getLong("session_id").toUInt()

        val c2hType = v.getInt("udp_c2h_0_type").toByte()
        val c2hPlain = v.getString("udp_c2h_0_plaintext_hex").hexToBytes()
        val c2hExpectedWire = v.getString("udp_c2h_0_wire_hex").hexToBytes()

        val c2hWire = UdpAead.seal(keys.c2h, c2hType, sessionId, 0UL, c2hPlain)
        assertArrayEquals(c2hExpectedWire, c2hWire)

        val c2hWin = ReplayWindow()
        val c2hOpened = UdpAead.open(keys.c2h, sessionId, c2hPlain.size, c2hWin, c2hWire)
        assertEquals(c2hType, c2hOpened.msgType)
        assertEquals(0UL, c2hOpened.counter)
        assertArrayEquals(c2hPlain, c2hOpened.plaintext)

        val h2cType = v.getInt("udp_h2c_0_type").toByte()
        val h2cPlain = v.getString("udp_h2c_0_plaintext_hex").hexToBytes()
        val h2cExpectedWire = v.getString("udp_h2c_0_wire_hex").hexToBytes()

        val h2cWire = UdpAead.seal(keys.h2c, h2cType, sessionId, 0UL, h2cPlain)
        assertArrayEquals(h2cExpectedWire, h2cWire)

        val h2cWin = ReplayWindow()
        val h2cOpened = UdpAead.open(keys.h2c, sessionId, h2cPlain.size, h2cWin, h2cWire)
        assertEquals(h2cType, h2cOpened.msgType)
        assertEquals(0UL, h2cOpened.counter)
        assertArrayEquals(h2cPlain, h2cOpened.plaintext)
    }

    @Test
    fun rejectsTamperedReplayedAndWrongKeyWithoutMutatingReplayWindow() {
        val v = loadVectors()
        val keys = UdpAead.deriveKeys(
            masterSecret = v.getString("udp_master_secret_hex").hexToBytes(),
            handshakeHash = v.getString("handshake_hash_hex").hexToBytes(),
        )
        val sessionId = v.getLong("session_id").toUInt()
        val c2hType = v.getInt("udp_c2h_0_type").toByte()
        val c2hPlain = v.getString("udp_c2h_0_plaintext_hex").hexToBytes()

        val win = ReplayWindow()
        val pkt0 = UdpAead.seal(keys.c2h, c2hType, sessionId, 0UL, c2hPlain)
        UdpAead.open(keys.c2h, sessionId, c2hPlain.size, win, pkt0)

        val pkt1 = UdpAead.seal(keys.c2h, c2hType, sessionId, 1UL, c2hPlain)

        val tamperedCt = pkt1.copyOf().also { it[16] = (it[16].toInt() xor 0x01).toByte() }
        assertThrows(Exception::class.java) {
            UdpAead.open(keys.c2h, sessionId, c2hPlain.size, win, tamperedCt)
        }

        val tamperedAad = pkt1.copyOf().also { it[3] = (it[3].toInt() xor 0x01).toByte() }
        assertThrows(Exception::class.java) {
            UdpAead.open(keys.c2h, sessionId, c2hPlain.size, win, tamperedAad)
        }

        // Valid counter=1 must still succeed (window was not mutated by failed auth above).
        val opened1 = UdpAead.open(keys.c2h, sessionId, c2hPlain.size, win, pkt1)
        assertEquals(1UL, opened1.counter)

        // Replay of counter=0 must be rejected.
        assertThrows(Exception::class.java) {
            UdpAead.open(keys.c2h, sessionId, c2hPlain.size, win, pkt0)
        }

        // Wrong directional key must be rejected.
        val pkt2 = UdpAead.seal(keys.c2h, c2hType, sessionId, 2UL, c2hPlain)
        assertThrows(Exception::class.java) {
            UdpAead.open(keys.h2c, sessionId, c2hPlain.size, win, pkt2)
        }
    }
}
