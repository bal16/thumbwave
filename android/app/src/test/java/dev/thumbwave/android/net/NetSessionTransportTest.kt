package dev.thumbwave.android.net

import com.southernstorm.noise.protocol.HandshakeState
import dev.thumbwave.android.session.ClientIdentity
import dev.thumbwave.android.session.HostAddress
import dev.thumbwave.android.session.HostEndpoint
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.ServerSocket
import java.util.Base64
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Test

class NetSessionTransportTest {

    @Test
    fun noiseTcpControlAndAeadUdpRoundTripOverLoopback() = runBlocking {
        val hostPriv = ByteArray(32) { (0x10 + it).toByte() }
        val hostPub = deriveX25519Pub(hostPriv)
        val clientPriv = ByteArray(32) { (0x50 + it).toByte() }
        val udpSecret = ByteArray(32) { (0x90 + it).toByte() }
        val sessionId = 0x12345678u

        val serverSocket = ServerSocket(0, 1, InetAddress.getLoopbackAddress())
        val hostUdp = DatagramSocket(0, InetAddress.getLoopbackAddress()).apply { soTimeout = 3000 }

        try {
            val serverJob = async(Dispatchers.IO) {
                serverSocket.accept().use { sock ->
                    val input = sock.getInputStream()
                    val output = sock.getOutputStream()

                    // Noise_IK responder handshake
                    val hs = HandshakeState(NoiseControlChannel.PROTOCOL_NAME, HandshakeState.RESPONDER)
                    hs.setPrologue(NoiseControlChannel.DEFAULT_PROLOGUE, 0, NoiseControlChannel.DEFAULT_PROLOGUE.size)
                    hs.localKeyPair.setPrivateKey(hostPriv, 0)
                    hs.start()

                    val msg1 = NoiseControlChannel.readFrame(input)
                    val p1 = ByteArray(msg1.size)
                    assertEquals(0, hs.readMessage(msg1, 0, msg1.size, p1, 0))

                    val msg2Buf = ByteArray(NoiseControlChannel.MAX_NOISE_MSG_LEN)
                    val msg2Len = hs.writeMessage(msg2Buf, 0, null, 0, 0)
                    NoiseControlChannel.writeFrame(output, msg2Buf.copyOf(msg2Len))

                    val hash = hs.handshakeHash.copyOf()
                    val pair = hs.split()
                    hs.destroy()

                    NoiseTransport(hash, pair).use { nt ->
                        // Receive ClientHello
                        val helloFrame = nt.decrypt(NoiseControlChannel.readFrame(input))
                        val hello = ControlCodec.decode(helloFrame) as ControlMessage.ClientHello
                        assertEquals("Pixel 6a", hello.deviceName)

                        // Send ServerHello + SlotAssigned
                        val sh = ControlCodec.encode(
                            ControlMessage.ServerHello(
                                protocolVersion = 0,
                                hostName = "loopback-host",
                                supportedModes = listOf("generic"),
                                udpPort = hostUdp.localPort,
                            ),
                        )
                        NoiseControlChannel.writeFrame(output, nt.encrypt(sh))

                        val sa = ControlCodec.encode(
                            ControlMessage.SlotAssigned(
                                slotIndex = 0,
                                activeMode = "generic",
                                sessionId = sessionId.toLong(),
                                udpMasterSecret = Base64.getUrlEncoder().withoutPadding().encodeToString(udpSecret),
                            ),
                        )
                        NoiseControlChannel.writeFrame(output, nt.encrypt(sa))

                        // Derive UDP keys and verify client -> host INPUT_STATE
                        val keys = UdpCipher.deriveKeys(udpSecret, hash)
                        val rxCipher = UdpCipher(keys.c2h)
                        val txCipher = UdpCipher(keys.h2c)
                        val replay = ReplayWindow()

                        val rxBuf = ByteArray(UdpCipher.MAX_DATAGRAM_SIZE)
                        val dp = DatagramPacket(rxBuf, rxBuf.size)
                        hostUdp.receive(dp)
                        val opened = rxCipher.open(sessionId, replay, dp.data, dp.length)
                        val inputMsg = UdpCodec.decode(opened.header.type, opened.plaintext) as UdpMessage.InputState
                        assertEquals(0x05u, inputMsg.buttons)

                        // Send short garbage packet, then tampered datagram (both silently dropped),
                        // then short PING (12B) followed by larger PONG (20B) + RUMBLE (13B) to verify
                        // DatagramPacket length is reset on every receive().
                        val garbage = byteArrayOf(0x01, 0x02, 0x03)
                        hostUdp.send(DatagramPacket(garbage, garbage.size, dp.address, dp.port))

                        val validPing = txCipher.seal(
                            msgType = UdpMsgType.PING,
                            sessionId = sessionId,
                            counter = 0UL,
                            plaintext = UdpCodec.encode(UdpMessage.Ping(token = 7u, tsUs = 1234UL)),
                        )
                        val validPong = txCipher.seal(
                            msgType = UdpMsgType.PONG,
                            sessionId = sessionId,
                            counter = 1UL,
                            plaintext = UdpCodec.encode(UdpMessage.Pong(token = 7u, tsUs = 1234UL, peerTsUs = 5678UL)),
                        )
                        val validRumble = txCipher.seal(
                            msgType = UdpMsgType.RUMBLE,
                            sessionId = sessionId,
                            counter = 2UL,
                            plaintext = UdpCodec.encode(
                                UdpMessage.Rumble(
                                    rumbleSeq = 1u,
                                    effectId = 3u,
                                    op = RumbleOp.PLAY,
                                    strong = 30000u,
                                    weak = 5000u,
                                    durationMs = 250u,
                                    delayMs = 0u,
                                ),
                            ),
                        )
                        val tampered = validRumble.copyOf().also {
                            it[it.lastIndex] =
                                (it[it.lastIndex].toInt() xor 0xFF).toByte()
                        }
                        hostUdp.send(DatagramPacket(tampered, tampered.size, dp.address, dp.port))
                        hostUdp.send(DatagramPacket(validPing, validPing.size, dp.address, dp.port))
                        hostUdp.send(DatagramPacket(validPong, validPong.size, dp.address, dp.port))
                        hostUdp.send(DatagramPacket(validRumble, validRumble.size, dp.address, dp.port))
                    }
                }
            }

            val transport = NetSessionTransport()
            val host = HostEndpoint(
                hostId = "loopback",
                hostName = "loopback-host",
                addresses = listOf(HostAddress("127.0.0.1", serverSocket.localPort)),
                hostStaticPub = hostPub,
            )
            val identity = ClientIdentity(
                staticPriv = clientPriv,
                deviceName = "Pixel 6a",
                caps = ClientCapsPayload(
                    hasVibrator = true,
                    hasAmplitudeControl = true,
                    primitives = 0xFF,
                    sensors = 0,
                    maxSensorHz = 0,
                    androidSdk = 35,
                    batteryPercent = 100,
                ),
            )

            transport.connect(host, identity).use { conn ->
                conn.sendControl(
                    ControlMessage.ClientHello(
                        protocolVersion = 0,
                        deviceName = identity.deviceName,
                        platform = "android",
                        caps = identity.caps,
                    ),
                )
                val sh = conn.receiveControl() as ControlMessage.ServerHello
                assertEquals("loopback-host", sh.hostName)
                val sa = conn.receiveControl() as ControlMessage.SlotAssigned
                assertEquals(sessionId.toLong(), sa.sessionId)

                conn.startUdp(
                    udpPort = sh.udpPort,
                    sessionId = sessionId,
                    udpMasterSecret = Base64.getUrlDecoder().decode(sa.udpMasterSecret!!),
                )
                conn.sendUdp(
                    UdpMessage.InputState(
                        seq = 1u,
                        buttons = 0x05u,
                        lx = 1000,
                        ly = -2000,
                        rx = 0,
                        ry = 0,
                        lt = 0u,
                        rt = 255u,
                    ),
                )

                val receivedPing = conn.receiveUdp() as UdpMessage.Ping
                assertEquals(7u, receivedPing.token)
                val receivedPong = conn.receiveUdp() as UdpMessage.Pong
                assertEquals(5678UL, receivedPong.peerTsUs)
                val received = conn.receiveUdp() as UdpMessage.Rumble
                assertEquals(3u.toUShort(), received.effectId)
                assertEquals(30000u.toUShort(), received.strong)
            }

            serverJob.await()
        } finally {
            hostUdp.close()
            serverSocket.close()
        }
    }

    private fun deriveX25519Pub(priv: ByteArray): ByteArray {
        val hs = HandshakeState(NoiseControlChannel.PROTOCOL_NAME, HandshakeState.RESPONDER)
        return try {
            hs.localKeyPair.setPrivateKey(priv, 0)
            ByteArray(32).also { hs.localKeyPair.getPublicKey(it, 0) }
        } finally {
            hs.destroy()
        }
    }
}
