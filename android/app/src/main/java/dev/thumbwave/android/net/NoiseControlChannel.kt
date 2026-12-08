package dev.thumbwave.android.net

import com.southernstorm.noise.protocol.CipherStatePair
import com.southernstorm.noise.protocol.HandshakeState
import java.io.Closeable
import java.io.DataInputStream
import java.io.DataOutputStream
import java.io.InputStream
import java.io.OutputStream

class NoiseTransport internal constructor(
    val handshakeHash: ByteArray,
    private val pair: CipherStatePair,
) : Closeable {

    fun encrypt(plaintext: ByteArray): ByteArray {
        val out = ByteArray(plaintext.size + pair.sender.macLength)
        val n = pair.sender.encryptWithAd(null, plaintext, 0, out, 0, plaintext.size)
        return out.copyOf(n)
    }

    fun decrypt(ciphertext: ByteArray): ByteArray {
        if (ciphertext.size < pair.receiver.macLength) {
            throw ProtocolException("Noise ciphertext too short: ${ciphertext.size}")
        }
        return try {
            val out = ByteArray(ciphertext.size - pair.receiver.macLength)
            val n = pair.receiver.decryptWithAd(null, ciphertext, 0, out, 0, ciphertext.size)
            out.copyOf(n)
        } catch (e: Exception) {
            throw ProtocolException("Noise decrypt failed", e)
        }
    }

    override fun close() {
        pair.destroy()
    }
}

class NoiseControlChannel private constructor(
    private val hs: HandshakeState,
) : Closeable {
    fun completeHandshake(msg2: ByteArray): NoiseTransport {
        try {
            val payloadBuf = ByteArray(msg2.size)
            val payloadLen = hs.readMessage(msg2, 0, msg2.size, payloadBuf, 0)
            if (payloadLen != 0) {
                throw ProtocolException("Expected empty Noise msg2 payload, got $payloadLen bytes")
            }
            val hash = hs.handshakeHash.copyOf()
            val pair = hs.split()
            return NoiseTransport(hash, pair)
        } catch (e: ProtocolException) {
            throw e
        } catch (e: Exception) {
            throw ProtocolException("Noise handshake msg2 failed", e)
        } finally {
            hs.destroy()
        }
    }

    override fun close() {
        hs.destroy()
    }

    companion object {
        const val PROTOCOL_NAME = "Noise_IK_25519_ChaChaPoly_SHA256"
        val DEFAULT_PROLOGUE: ByteArray = "thumbwave-v0".toByteArray(Charsets.UTF_8)
        const val MAX_NOISE_MSG_LEN = 65535

        fun startInitiator(
            clientStaticPriv: ByteArray,
            hostStaticPub: ByteArray,
            prologue: ByteArray = DEFAULT_PROLOGUE,
        ): Pair<NoiseControlChannel, ByteArray> = startInitiatorInternal(
            clientStaticPriv = clientStaticPriv,
            hostStaticPub = hostStaticPub,
            prologue = prologue,
            fixedEphemeralPriv = null,
        )

        internal fun startInitiatorWithFixedEphemeral(
            clientStaticPriv: ByteArray,
            hostStaticPub: ByteArray,
            prologue: ByteArray = DEFAULT_PROLOGUE,
            fixedEphemeralPriv: ByteArray,
        ): Pair<NoiseControlChannel, ByteArray> = startInitiatorInternal(
            clientStaticPriv = clientStaticPriv,
            hostStaticPub = hostStaticPub,
            prologue = prologue,
            fixedEphemeralPriv = fixedEphemeralPriv,
        )

        private fun startInitiatorInternal(
            clientStaticPriv: ByteArray,
            hostStaticPub: ByteArray,
            prologue: ByteArray,
            fixedEphemeralPriv: ByteArray?,
        ): Pair<NoiseControlChannel, ByteArray> {
            val hs = HandshakeState(PROTOCOL_NAME, HandshakeState.INITIATOR)
            try {
                hs.setPrologue(prologue, 0, prologue.size)
                hs.localKeyPair.setPrivateKey(clientStaticPriv, 0)
                hs.remotePublicKey.setPublicKey(hostStaticPub, 0)
                if (fixedEphemeralPriv != null) {
                    hs.fixedEphemeralKey.setPrivateKey(fixedEphemeralPriv, 0)
                }
                hs.start()

                val buf = ByteArray(MAX_NOISE_MSG_LEN)
                val n = hs.writeMessage(buf, 0, null, 0, 0)
                return NoiseControlChannel(hs) to buf.copyOf(n)
            } catch (t: Throwable) {
                hs.destroy()
                throw if (t is ProtocolException) t else ProtocolException("Noise handshake msg1 failed", t)
            }
        }

        fun writeFrame(out: OutputStream, payload: ByteArray) {
            if (payload.size > MAX_NOISE_MSG_LEN) {
                throw ProtocolException("TCP Noise frame too large: ${payload.size}")
            }
            val dos = DataOutputStream(out)
            dos.writeShort(payload.size)
            dos.write(payload)
            dos.flush()
        }

        fun readFrame(input: InputStream): ByteArray {
            val dis = DataInputStream(input)
            val len = dis.readUnsignedShort()
            val buf = ByteArray(len)
            dis.readFully(buf)
            return buf
        }
    }
}
