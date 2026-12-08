package dev.thumbwave.android.net

import com.southernstorm.noise.protocol.HandshakeState
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class NoiseAndUdpCipherTest {

    private fun loadVectors(): JsonObject {
        val file = File("../../protocol/testdata/noise_aead_vectors.json")
        require(file.exists()) { "Missing test vectors at ${file.absolutePath}" }
        return Json.parseToJsonElement(file.readText()).jsonObject
    }

    private fun String.hexToBytes(): ByteArray {
        require(length % 2 == 0) { "Odd hex length: $length" }
        return ByteArray(length / 2) { i -> substring(i * 2, i * 2 + 2).toInt(16).toByte() }
    }

    @Test
    fun noiseIkAndDerivedUdpAeadMatchSharedVectorsBitForBit() {
        val v = loadVectors()
        val prologue = v.getValue("prologue").jsonPrimitive.content.toByteArray(Charsets.UTF_8)
        val clientStaticPriv = v.getValue("client_static_seed_hex").jsonPrimitive.content.hexToBytes()
        val hostStaticPub = v.getValue("host_static_pub_hex").jsonPrimitive.content.hexToBytes()
        val clientEphPriv = v.getValue("client_eph_rng_hex").jsonPrimitive.content.hexToBytes()

        val (handshake, msg1) = NoiseControlChannel.startInitiatorWithFixedEphemeral(
            clientStaticPriv = clientStaticPriv,
            hostStaticPub = hostStaticPub,
            prologue = prologue,
            fixedEphemeralPriv = clientEphPriv,
        )
        assertArrayEquals(v.getValue("noise_msg1_hex").jsonPrimitive.content.hexToBytes(), msg1)

        val msg2 = v.getValue("noise_msg2_hex").jsonPrimitive.content.hexToBytes()
        handshake.completeHandshake(msg2).use { transport ->
            val expectedHash = v.getValue("handshake_hash_hex").jsonPrimitive.content.hexToBytes()
            assertArrayEquals(expectedHash, transport.handshakeHash)

            val masterSecret = v.getValue("udp_master_secret_hex").jsonPrimitive.content.hexToBytes()
            val keys = UdpCipher.deriveKeys(masterSecret, transport.handshakeHash)
            assertArrayEquals(v.getValue("k_c2h_hex").jsonPrimitive.content.hexToBytes(), keys.c2h)
            assertArrayEquals(v.getValue("k_h2c_hex").jsonPrimitive.content.hexToBytes(), keys.h2c)

            val sessionId = v.getValue("session_id").jsonPrimitive.long.toUInt()
            val c2hCipher = UdpCipher(keys.c2h)
            val h2cCipher = UdpCipher(keys.h2c)

            val c2hType = v.getValue("udp_c2h_0_type").jsonPrimitive.int.toUByte()
            val c2hPlain = v.getValue("udp_c2h_0_plaintext_hex").jsonPrimitive.content.hexToBytes()
            val expectedC2HWire = v.getValue("udp_c2h_0_wire_hex").jsonPrimitive.content.hexToBytes()
            val c2hWire = c2hCipher.seal(c2hType, sessionId, 0UL, c2hPlain)
            assertArrayEquals(expectedC2HWire, c2hWire)

            val c2hOpened = c2hCipher.open(sessionId, ReplayWindow(), c2hWire)
            assertEquals(c2hType, c2hOpened.header.type)
            assertEquals(0UL, c2hOpened.header.counter)
            assertArrayEquals(c2hPlain, c2hOpened.plaintext)

            val h2cType = v.getValue("udp_h2c_0_type").jsonPrimitive.int.toUByte()
            val h2cPlain = v.getValue("udp_h2c_0_plaintext_hex").jsonPrimitive.content.hexToBytes()
            val expectedH2CWire = v.getValue("udp_h2c_0_wire_hex").jsonPrimitive.content.hexToBytes()
            val h2cWire = h2cCipher.seal(h2cType, sessionId, 0UL, h2cPlain)
            assertArrayEquals(expectedH2CWire, h2cWire)

            val h2cOpened = h2cCipher.open(sessionId, ReplayWindow(), h2cWire)
            assertEquals(h2cType, h2cOpened.header.type)
            assertEquals(0UL, h2cOpened.header.counter)
            assertArrayEquals(h2cPlain, h2cOpened.plaintext)
        }
    }

    @Test
    fun rejectsTamperedReplayedAndWrongKeyWithoutMutatingReplayWindow() {
        val v = loadVectors()
        val keys = UdpCipher.deriveKeys(
            masterSecret = v.getValue("udp_master_secret_hex").jsonPrimitive.content.hexToBytes(),
            handshakeHash = v.getValue("handshake_hash_hex").jsonPrimitive.content.hexToBytes(),
        )
        val sessionId = v.getValue("session_id").jsonPrimitive.long.toUInt()
        val c2hType = v.getValue("udp_c2h_0_type").jsonPrimitive.int.toUByte()
        val c2hPlain = v.getValue("udp_c2h_0_plaintext_hex").jsonPrimitive.content.hexToBytes()

        val c2hCipher = UdpCipher(keys.c2h)
        val h2cCipher = UdpCipher(keys.h2c)
        val win = ReplayWindow()

        val pkt0 = c2hCipher.seal(c2hType, sessionId, 0UL, c2hPlain)
        c2hCipher.open(sessionId, win, pkt0)

        val pkt1 = c2hCipher.seal(c2hType, sessionId, 1UL, c2hPlain)

        val tamperedCt = pkt1.copyOf().also {
            it[UdpCodec.HEADER_SIZE] =
                (it[UdpCodec.HEADER_SIZE].toInt() xor 0x01).toByte()
        }
        assertThrows(ProtocolException::class.java) {
            c2hCipher.open(sessionId, win, tamperedCt)
        }

        val tamperedAad = pkt1.copyOf().also { it[3] = (it[3].toInt() xor 0x01).toByte() }
        assertThrows(ProtocolException::class.java) {
            c2hCipher.open(sessionId, win, tamperedAad)
        }

        // Wrong directional key must fail without mutating replay window.
        assertThrows(ProtocolException::class.java) {
            h2cCipher.open(sessionId, win, pkt1)
        }

        // Counter 1 must still succeed after all failed auth attempts above.
        val opened1 = c2hCipher.open(sessionId, win, pkt1)
        assertEquals(1UL, opened1.header.counter)

        // Replay of counter 0 must be rejected.
        assertThrows(ProtocolException::class.java) {
            c2hCipher.open(sessionId, win, pkt0)
        }
    }

    @Test
    fun tcpNoiseFramingUses2ByteBigEndianLength() {
        val payload = byteArrayOf(0x01, 0x02, 0x03, 0x04, 0x05)
        val out = ByteArrayOutputStream()
        NoiseControlChannel.writeFrame(out, payload)
        val framed = out.toByteArray()
        assertEquals(7, framed.size)
        assertEquals(0x00.toByte(), framed[0])
        assertEquals(0x05.toByte(), framed[1])
        assertArrayEquals(payload, NoiseControlChannel.readFrame(ByteArrayInputStream(framed)))
    }

    @Test
    fun noiseTransportEncryptsDecryptsAndRejectsTamperedFrames() {
        val v = loadVectors()
        val prologue = v.getValue("prologue").jsonPrimitive.content.toByteArray(Charsets.UTF_8)
        val hostStaticPriv = v.getValue("host_static_seed_hex").jsonPrimitive.content.hexToBytes()
        val hostStaticPub = v.getValue("host_static_pub_hex").jsonPrimitive.content.hexToBytes()
        val clientStaticPriv = v.getValue("client_static_seed_hex").jsonPrimitive.content.hexToBytes()

        val (initiator, msg1) = NoiseControlChannel.startInitiator(
            clientStaticPriv = clientStaticPriv,
            hostStaticPub = hostStaticPub,
            prologue = prologue,
        )

        val responder = HandshakeState(NoiseControlChannel.PROTOCOL_NAME, HandshakeState.RESPONDER)
        try {
            responder.setPrologue(prologue, 0, prologue.size)
            responder.localKeyPair.setPrivateKey(hostStaticPriv, 0)
            responder.start()

            assertEquals(0, responder.readMessage(msg1, 0, msg1.size, ByteArray(msg1.size), 0))
            val msg2Buf = ByteArray(128)
            val msg2Len = responder.writeMessage(msg2Buf, 0, null, 0, 0)
            val responderPair = responder.split()
            try {
                initiator.completeHandshake(msg2Buf.copyOf(msg2Len)).use { clientTransport ->
                    val hello = ControlCodec.encode(ControlMessage.StopAll(rumbleSeq = 7))
                    val c2hCiphertext = clientTransport.encrypt(hello)
                    val hostPlainBuf = ByteArray(c2hCiphertext.size)
                    val hostPlainLen = responderPair.receiver.decryptWithAd(
                        null,
                        c2hCiphertext,
                        0,
                        hostPlainBuf,
                        0,
                        c2hCiphertext.size,
                    )
                    assertArrayEquals(hello, hostPlainBuf.copyOf(hostPlainLen))

                    val h2cReply = ControlCodec.encode(ControlMessage.PairResult(ok = true))
                    val h2cCiphertext = ByteArray(h2cReply.size + responderPair.sender.macLength)
                    val h2cLen = responderPair.sender.encryptWithAd(
                        null,
                        h2cReply,
                        0,
                        h2cCiphertext,
                        0,
                        h2cReply.size,
                    )
                    val wireH2C = h2cCiphertext.copyOf(h2cLen)
                    assertArrayEquals(h2cReply, clientTransport.decrypt(wireH2C))

                    val tampered = wireH2C.copyOf().also { it[0] = (it[0].toInt() xor 0x01).toByte() }
                    assertThrows(ProtocolException::class.java) {
                        clientTransport.decrypt(tampered)
                    }
                }
            } finally {
                responderPair.destroy()
            }
        } finally {
            responder.destroy()
        }
    }

    @Test
    fun enforcesMtuCapCounterExhaustionAndKnownPayloadSize() {
        val cipher = UdpCipher(ByteArray(UdpCipher.KEY_SIZE) { it.toByte() })
        val sessionId = 42u

        // Counter exhaustion (2^64 - 1) must be rejected before sealing.
        assertThrows(ProtocolException::class.java) {
            cipher.seal(UdpMsgType.PING, sessionId, ULong.MAX_VALUE, ByteArray(16))
        }

        // Oversized datagram (> 512 bytes) must be rejected by both seal() and open().
        val maxPlain = UdpCipher.MAX_DATAGRAM_SIZE - UdpCodec.HEADER_SIZE - UdpCipher.TAG_SIZE
        assertThrows(ProtocolException::class.java) {
            cipher.seal(0xFEu, sessionId, 0UL, ByteArray(maxPlain + 1))
        }
        assertThrows(ProtocolException::class.java) {
            cipher.open(sessionId, ReplayWindow(), ByteArray(UdpCipher.MAX_DATAGRAM_SIZE + 1))
        }

        // Known message type with mismatched payload length must be rejected automatically in Step 4.
        val badPing = cipher.seal(UdpMsgType.PING, sessionId, 1UL, ByteArray(8))
        assertThrows(ProtocolException::class.java) {
            cipher.open(sessionId, ReplayWindow(), badPing)
        }

        // Unknown message type skips known-size check (forward compatibility).
        val unknownType = cipher.seal(0xFEu, sessionId, 2UL, ByteArray(7))
        val opened = cipher.open(sessionId, ReplayWindow(), unknownType)
        assertEquals(0xFEu.toUByte(), opened.header.type)
        assertEquals(7, opened.plaintext.size)
    }
}
