package dev.thumbwave.spike.t06

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.json.JSONObject
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.Socket

@RunWith(AndroidJUnit4::class)
class LiveInteropInstrumentedTest {

    private fun String.hexToBytes(): ByteArray =
        ByteArray(length / 2) { i -> substring(i * 2, i * 2 + 2).toInt(16).toByte() }

    @Test
    fun fixedVectorsMatchOnAndroidCryptoProvider() {
        val clientStaticPriv = "303132333435363738393a3b3c3d3e3f404142434445464748494a4b4c4d4e4f".hexToBytes()
        val hostStaticPub = "d89e3bad79437dbed9f843418304f460ff05c7fe81fe4a9577a804cb9367ff66".hexToBytes()
        val clientEphPriv = "505152535455565758595a5b5c5d5e5f606162636465666768696a6b6c6d6e6f".hexToBytes()
        val expectedMsg1 = (
            "392d174a38b3b1beafaf1fe824870841c5fa531bc6eafdb6402c124664488c1c" +
                "f9571a24ae2364cb40b710b4e21adbca20d1a4f74e79156c524811edf9c8f67c" +
                "f0ac9e1e3fc1d4d5b2c644df73a62e081156b5db879216edf00e903e46ad16cd"
            ).hexToBytes()
        val msg2 = (
            "23b7bb8c91ae008711fb12846780bcdf1e065f821bdfec49f57e7c7dcd4c4823" +
                "35b3062d1cfbb8a67fc13e1a911046be"
            ).hexToBytes()
        val expectedHash = "cade7cf5d2512328be83f7e53b49714a2be718f2991dfefadb9c089b37d44c20".hexToBytes()
        val masterSecret = "909192939495969798999a9b9c9d9e9fa0a1a2a3a4a5a6a7a8a9aaabacadaeaf".hexToBytes()
        val expectedKC2H = "d08f711a3413b626480770045ffacd38a68a3bbc35d46f7ae3842f3d140224e5".hexToBytes()
        val expectedKH2C = "76833c12475c2651aa621516bd9d498e10877261c97ac76f0c0dbf527091e9b3".hexToBytes()
        val c2hPlain = "010001000000004000c00000000080ff".hexToBytes()
        val expectedC2HWire = "545700014433221100000000000000009f28be08f683b6f96ced196a18400a33b83b103685d1a19bc6d43e2516ba0e2a".hexToBytes()
        val h2cPlain = "0100070001ffff0080f4010000".hexToBytes()
        val expectedH2CWire = "5457001044332211000000000000000051981bdbc8aa2882bda67f1e6a9effd413ebf3f34eb459bf61c6b0f8cc".hexToBytes()

        val (session, msg1) = NoiseIkSession.startInitiator(
            clientStaticPriv = clientStaticPriv,
            hostStaticPub = hostStaticPub,
            fixedEphemeralPriv = clientEphPriv,
        )
        assertArrayEquals(expectedMsg1, msg1)

        val transport = session.completeHandshake(msg2)
        try {
            assertArrayEquals(expectedHash, transport.handshakeHash)
            val keys = UdpAead.deriveKeys(masterSecret, transport.handshakeHash)
            assertArrayEquals(expectedKC2H, keys.c2h)
            assertArrayEquals(expectedKH2C, keys.h2c)

            val sessionId = 0x11223344U
            val c2hWire = UdpAead.seal(keys.c2h, 0x01, sessionId, 0UL, c2hPlain)
            assertArrayEquals(expectedC2HWire, c2hWire)

            val openedH2C = UdpAead.open(keys.h2c, sessionId, h2cPlain.size, ReplayWindow(), expectedH2CWire)
            assertEquals(0x10.toByte(), openedH2C.msgType)
            assertArrayEquals(h2cPlain, openedH2C.plaintext)
        } finally {
            transport.close()
        }
    }

    @Test
    fun liveRoundTripWithGoHost() {
        val args = InstrumentationRegistry.getArguments()
        val hostIp = args.getString("hostIp").orEmpty()
        assumeTrue("Pass -Pandroid.testInstrumentationRunnerArguments.hostIp=<ip> to run live test", hostIp.isNotBlank())
        val tcpPort = args.getString("tcpPort")?.toIntOrNull() ?: 47800

        val clientStaticPriv = "303132333435363738393a3b3c3d3e3f404142434445464748494a4b4c4d4e4f".hexToBytes()
        val hostStaticPub = "d89e3bad79437dbed9f843418304f460ff05c7fe81fe4a9577a804cb9367ff66".hexToBytes()

        Socket().use { tcp ->
            tcp.connect(InetSocketAddress(hostIp, tcpPort), 5000)
            tcp.soTimeout = 5000

            val (session, msg1) = NoiseIkSession.startInitiator(
                clientStaticPriv = clientStaticPriv,
                hostStaticPub = hostStaticPub,
            )
            NoiseIkSession.writeFrame(tcp.getOutputStream(), msg1)

            val msg2 = NoiseIkSession.readFrame(tcp.getInputStream())
            session.completeHandshake(msg2).use { transport ->
                // Send encrypted ClientHello (0x01 + UTF-8 JSON).
                val helloJson = """{"version":0,"device":"t06-android-device"}""".toByteArray(Charsets.UTF_8)
                val helloPlain = ByteArray(1 + helloJson.size).apply {
                    this[0] = 0x01
                    helloJson.copyInto(this, 1)
                }
                NoiseIkSession.writeFrame(tcp.getOutputStream(), transport.encrypt(helloPlain))

                // Receive encrypted SlotAssigned (0x05 + UTF-8 JSON).
                val saPlain = transport.decrypt(NoiseIkSession.readFrame(tcp.getInputStream()))
                assertTrue("SlotAssigned too short", saPlain.size > 1)
                assertEquals(0x05.toByte(), saPlain[0])

                val sa = JSONObject(String(saPlain, 1, saPlain.size - 1, Charsets.UTF_8))
                val sessionId = sa.getLong("session_id").toUInt()
                val udpPort = sa.getInt("udp_port")
                val masterSecret = sa.getString("udp_master_secret").hexToBytes()

                val keys = UdpAead.deriveKeys(masterSecret, transport.handshakeHash)

                // Encrypted UDP round-trip: INPUT_STATE (C->H) then RUMBLE (H->C).
                val inputPayload = "010001000000004000c00000000080ff".hexToBytes()
                val expectedRumble = "0100070001ffff0080f4010000".hexToBytes()

                DatagramSocket().use { udp ->
                    udp.soTimeout = 5000
                    val c2hPkt = UdpAead.seal(keys.c2h, 0x01, sessionId, 0UL, inputPayload)
                    val hostAddr = InetAddress.getByName(hostIp)
                    udp.send(DatagramPacket(c2hPkt, c2hPkt.size, hostAddr, udpPort))

                    val rxBuf = ByteArray(512)
                    val rxPkt = DatagramPacket(rxBuf, rxBuf.size)
                    udp.receive(rxPkt)

                    val opened = UdpAead.open(
                        key = keys.h2c,
                        expectedSessionId = sessionId,
                        expectedLen = expectedRumble.size,
                        window = ReplayWindow(),
                        packet = rxBuf.copyOf(rxPkt.length),
                    )
                    assertEquals(0x10.toByte(), opened.msgType)
                    assertEquals(0UL, opened.counter)
                    assertArrayEquals(expectedRumble, opened.plaintext)
                }
            }
        }
    }
}
