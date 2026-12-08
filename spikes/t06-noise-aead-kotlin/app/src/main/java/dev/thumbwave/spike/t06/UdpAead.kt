package dev.thumbwave.spike.t06

import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.security.NoSuchAlgorithmException
import javax.crypto.Cipher
import javax.crypto.Mac
import javax.crypto.spec.IvParameterSpec
import javax.crypto.spec.SecretKeySpec

data class UdpKeys(val c2h: ByteArray, val h2c: ByteArray)

data class OpenedUdpPacket(
    val msgType: Byte,
    val counter: ULong,
    val plaintext: ByteArray,
)

class ReplayWindow {
    private var initialized = false
    private var maxCounter: ULong = 0UL
    private var bitmapLo: ULong = 0UL
    private var bitmapHi: ULong = 0UL

    fun checkReadOnly(counter: ULong): Boolean {
        if (!initialized) return true
        if (counter > maxCounter) return true
        val diff = maxCounter - counter
        if (diff >= WINDOW_SIZE.toULong()) return false
        val d = diff.toInt()
        return if (d < 64) {
            (bitmapLo and (1UL shl d)) == 0UL
        } else {
            (bitmapHi and (1UL shl (d - 64))) == 0UL
        }
    }

    fun accept(counter: ULong) {
        if (!initialized) {
            initialized = true
            maxCounter = counter
            bitmapLo = 1UL
            bitmapHi = 0UL
            return
        }
        if (counter > maxCounter) {
            val shift = counter - maxCounter
            when {
                shift >= WINDOW_SIZE.toULong() -> {
                    bitmapLo = 1UL
                    bitmapHi = 0UL
                }
                shift >= 64UL -> {
                    bitmapHi = bitmapLo shl (shift.toInt() - 64)
                    bitmapLo = 1UL
                }
                else -> {
                    val s = shift.toInt()
                    bitmapHi = (bitmapHi shl s) or (bitmapLo shr (64 - s))
                    bitmapLo = (bitmapLo shl s) or 1UL
                }
            }
            maxCounter = counter
            return
        }
        val d = (maxCounter - counter).toInt()
        if (d < 64) {
            bitmapLo = bitmapLo or (1UL shl d)
        } else if (d < WINDOW_SIZE) {
            bitmapHi = bitmapHi or (1UL shl (d - 64))
        }
    }

    companion object {
        const val WINDOW_SIZE = 128
    }
}

object UdpAead {
    private const val MAGIC_0: Byte = 'T'.code.toByte()
    private const val MAGIC_1: Byte = 'W'.code.toByte()
    private const val VERSION: Byte = 0
    private const val HEADER_LEN = 16
    private const val TAG_LEN = 16
    private const val NONCE_LEN = 12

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
        require(masterSecret.size == 32) { "masterSecret must be 32 bytes" }
        require(handshakeHash.size == 32) { "handshakeHash must be 32 bytes" }
        return UdpKeys(
            c2h = hkdfSha256SingleBlock(ikm = masterSecret, salt = handshakeHash, info = INFO_C2H),
            h2c = hkdfSha256SingleBlock(ikm = masterSecret, salt = handshakeHash, info = INFO_H2C),
        )
    }

    fun seal(
        key: ByteArray,
        msgType: Byte,
        sessionId: UInt,
        counter: ULong,
        plaintext: ByteArray,
    ): ByteArray {
        val header = ByteArray(HEADER_LEN)
        header[0] = MAGIC_0
        header[1] = MAGIC_1
        header[2] = VERSION
        header[3] = msgType
        ByteBuffer.wrap(header, 4, 12).order(ByteOrder.LITTLE_ENDIAN).apply {
            putInt(sessionId.toInt())
            putLong(counter.toLong())
        }

        val cipher = newCipher(Cipher.ENCRYPT_MODE, key, buildNonce(counter))
        cipher.updateAAD(header)
        val ctAndTag = cipher.doFinal(plaintext)

        return ByteArray(HEADER_LEN + ctAndTag.size).also { out ->
            header.copyInto(out, 0)
            ctAndTag.copyInto(out, HEADER_LEN)
        }
    }

    fun open(
        key: ByteArray,
        expectedSessionId: UInt,
        expectedLen: Int,
        window: ReplayWindow,
        packet: ByteArray,
    ): OpenedUdpPacket {
        require(packet.size >= HEADER_LEN + TAG_LEN) { "Packet too short: ${packet.size}" }
        require(packet[0] == MAGIC_0 && packet[1] == MAGIC_1) { "Bad magic" }
        require(packet[2] == VERSION) { "Unsupported version: ${packet[2]}" }

        val msgType = packet[3]
        val hdrBuf = ByteBuffer.wrap(packet, 4, 12).order(ByteOrder.LITTLE_ENDIAN)
        val sessionId = hdrBuf.int.toUInt()
        val counter = hdrBuf.long.toULong()

        // Step 1: check session_id and anti-replay window read-only.
        require(sessionId != 0U && sessionId == expectedSessionId) { "Unknown session_id: $sessionId" }
        require(window.checkReadOnly(counter)) { "Replayed or stale counter: $counter" }

        // Step 2: AEAD decrypt & authenticate (AAD = 16-byte header).
        val cipher = newCipher(Cipher.DECRYPT_MODE, key, buildNonce(counter))
        cipher.updateAAD(packet, 0, HEADER_LEN)
        val plaintext = cipher.doFinal(packet, HEADER_LEN, packet.size - HEADER_LEN)

        // Step 3: advance anti-replay window only after authentication succeeds.
        window.accept(counter)

        // Step 4: validate decrypted payload length.
        if (expectedLen >= 0) {
            require(plaintext.size == expectedLen) {
                "Unexpected payload len ${plaintext.size} (want $expectedLen)"
            }
        }
        return OpenedUdpPacket(msgType = msgType, counter = counter, plaintext = plaintext)
    }

    private fun buildNonce(counter: ULong): ByteArray {
        val nonce = ByteArray(NONCE_LEN)
        ByteBuffer.wrap(nonce, 4, 8).order(ByteOrder.LITTLE_ENDIAN).putLong(counter.toLong())
        return nonce
    }

    private fun newCipher(mode: Int, key: ByteArray, nonce: ByteArray): Cipher {
        val cipher = Cipher.getInstance(cipherTransformation)
        cipher.init(mode, SecretKeySpec(key, "ChaCha20"), IvParameterSpec(nonce))
        return cipher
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
