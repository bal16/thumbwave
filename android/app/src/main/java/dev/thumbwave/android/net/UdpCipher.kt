package dev.thumbwave.android.net

import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.security.NoSuchAlgorithmException
import javax.crypto.Cipher
import javax.crypto.Mac
import javax.crypto.spec.IvParameterSpec
import javax.crypto.spec.SecretKeySpec

class UdpKeys(val c2h: ByteArray, val h2c: ByteArray)

data class OpenedDatagram(
    val header: UdpHeader,
    val plaintext: ByteArray,
) {
    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is OpenedDatagram) return false
        return header == other.header && plaintext.contentEquals(other.plaintext)
    }

    override fun hashCode(): Int = 31 * header.hashCode() + plaintext.contentHashCode()
}

class UdpCipher(key: ByteArray) {
    private val keySpec: SecretKeySpec

    init {
        if (key.size != KEY_SIZE) {
            throw ProtocolException("UDP AEAD key must be $KEY_SIZE bytes, got ${key.size}")
        }
        keySpec = SecretKeySpec(key.copyOf(), "ChaCha20")
    }

    fun seal(
        msgType: UByte,
        sessionId: UInt,
        counter: ULong,
        plaintext: ByteArray,
    ): ByteArray {
        if (counter == ULong.MAX_VALUE) {
            throw ProtocolException("UDP counter exhausted (reached 2^64 - 1)")
        }
        val totalLen = UdpCodec.HEADER_SIZE + plaintext.size + TAG_SIZE
        if (totalLen > MAX_DATAGRAM_SIZE) {
            throw ProtocolException("UDP datagram exceeds MTU cap $MAX_DATAGRAM_SIZE: $totalLen")
        }
        val header = UdpCodec.encodeHeader(
            UdpHeader(
                version = UdpCodec.PROTOCOL_VERSION,
                type = msgType,
                sessionId = sessionId,
                counter = counter,
            ),
        )
        val cipher = newCipher(Cipher.ENCRYPT_MODE, buildNonce(counter))
        cipher.updateAAD(header)
        val ctAndTag = cipher.doFinal(plaintext)
        return ByteArray(UdpCodec.HEADER_SIZE + ctAndTag.size).also { out ->
            header.copyInto(out, 0)
            ctAndTag.copyInto(out, UdpCodec.HEADER_SIZE)
        }
    }

    fun open(
        expectedSessionId: UInt,
        replayWindow: ReplayWindow,
        packet: ByteArray,
        length: Int = packet.size,
        expectedPayloadLen: Int? = null,
    ): OpenedDatagram {
        if (length < UdpCodec.HEADER_SIZE + TAG_SIZE || length > packet.size) {
            throw ProtocolException("UDP datagram too short: $length")
        }
        if (length > MAX_DATAGRAM_SIZE) {
            throw ProtocolException("UDP datagram exceeds MTU cap $MAX_DATAGRAM_SIZE: $length")
        }
        val header = UdpCodec.decodeHeader(packet, 0, UdpCodec.HEADER_SIZE)

        // Step 1: validate session_id and anti-replay window read-only (never mutate before auth).
        if (expectedSessionId == 0u || header.sessionId != expectedSessionId) {
            throw ProtocolException("Unexpected session_id")
        }
        if (!replayWindow.check(header.counter)) {
            throw ProtocolException("Replayed or stale counter: ${header.counter}")
        }

        // Step 2: AEAD decrypt & authenticate with 16-byte header as AAD.
        val plaintext = try {
            val cipher = newCipher(Cipher.DECRYPT_MODE, buildNonce(header.counter))
            cipher.updateAAD(packet, 0, UdpCodec.HEADER_SIZE)
            cipher.doFinal(packet, UdpCodec.HEADER_SIZE, length - UdpCodec.HEADER_SIZE)
        } catch (e: Exception) {
            throw ProtocolException("UDP AEAD authentication failed", e)
        }

        // Step 3: advance anti-replay window only after authentication succeeds.
        replayWindow.accept(header.counter)

        // Step 4: validate decrypted payload length for known message types.
        val requiredLen = expectedPayloadLen ?: UdpMsgType.expectedPayloadSize(header.type)
        if (requiredLen != null && plaintext.size != requiredLen) {
            throw ProtocolException("Unexpected UDP payload len ${plaintext.size} != $requiredLen")
        }
        return OpenedDatagram(header = header, plaintext = plaintext)
    }

    private fun newCipher(mode: Int, nonce: ByteArray): Cipher {
        val cipher = Cipher.getInstance(cipherTransformation)
        cipher.init(mode, keySpec, IvParameterSpec(nonce))
        return cipher
    }

    companion object {
        const val KEY_SIZE = 32
        const val NONCE_SIZE = 12
        const val TAG_SIZE = 16
        const val MAX_DATAGRAM_SIZE = 512

        private val INFO_C2H = "thumbwave-udp-c2h-v0".toByteArray(Charsets.UTF_8)
        private val INFO_H2C = "thumbwave-udp-h2c-v0".toByteArray(Charsets.UTF_8)

        private val cipherTransformation: String by lazy {
            try {
                Cipher.getInstance("ChaCha20-Poly1305")
                "ChaCha20-Poly1305"
            } catch (_: NoSuchAlgorithmException) {
                "ChaCha20/Poly1305/NoPadding"
            }
        }

        fun deriveKeys(masterSecret: ByteArray, handshakeHash: ByteArray): UdpKeys {
            if (masterSecret.size != KEY_SIZE) {
                throw ProtocolException("udp_master_secret must be $KEY_SIZE bytes")
            }
            if (handshakeHash.size != KEY_SIZE) {
                throw ProtocolException("handshake_hash must be $KEY_SIZE bytes")
            }
            return UdpKeys(
                c2h = hkdfSha256SingleBlock(ikm = masterSecret, salt = handshakeHash, info = INFO_C2H),
                h2c = hkdfSha256SingleBlock(ikm = masterSecret, salt = handshakeHash, info = INFO_H2C),
            )
        }

        private fun buildNonce(counter: ULong): ByteArray {
            val nonce = ByteArray(NONCE_SIZE)
            ByteBuffer.wrap(nonce, 4, 8).order(ByteOrder.LITTLE_ENDIAN).putLong(counter.toLong())
            return nonce
        }

        // RFC 5869 HKDF-SHA256 for L=32 (single T(1) block).
        private fun hkdfSha256SingleBlock(ikm: ByteArray, salt: ByteArray, info: ByteArray): ByteArray {
            val prk = hmacSha256(key = salt, data = ikm)
            val expandInput = ByteArray(info.size + 1)
            info.copyInto(expandInput, 0)
            expandInput[info.size] = 0x01
            return hmacSha256(key = prk, data = expandInput)
        }

        private fun hmacSha256(key: ByteArray, data: ByteArray): ByteArray {
            val mac = Mac.getInstance("HmacSHA256")
            mac.init(SecretKeySpec(key, "HmacSHA256"))
            return mac.doFinal(data)
        }
    }
}
