package dev.thumbwave.android.session

import dev.thumbwave.android.net.ControlMessage
import dev.thumbwave.android.net.DiscoveredHost
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ConnectUiMapperTest {

    @Test
    fun correlatesMdnsHostsWithPairedHostsAndMergesAddresses() {
        val pubA = ByteArray(32) { 1 }
        val pubB = ByteArray(32) { 2 }
        val idA = PairingUriParser.fingerprintFor(pubA)
        val idB = PairingUriParser.fingerprintFor(pubB)

        val pairedA = HostEndpoint(
            hostId = idA,
            hostName = "Desk PC",
            addresses = listOf(HostAddress("192.168.1.10", 47800)),
            hostStaticPub = pubA,
        )
        val pairedB = HostEndpoint(
            hostId = idB,
            hostName = "Living Room",
            addresses = listOf(HostAddress("192.168.1.50", 47800)),
            hostStaticPub = pubB,
        )

        val mdnsA = DiscoveredHost(
            serviceName = "Desk PC",
            hostName = "Desk PC",
            pkFingerprint = idA,
            addresses = listOf(HostAddress("192.168.1.25", 47800), HostAddress("192.168.1.10", 47800)),
        )
        val mdnsNew = DiscoveredHost(
            serviceName = "Laptop",
            hostName = "Laptop",
            pkFingerprint = "AAAAAAAAAAA",
            addresses = listOf(HostAddress("192.168.1.88", 47800)),
        )

        val view = ConnectUiMapper.mergeHosts(
            paired = listOf(pairedA, pairedB),
            discovered = listOf(mdnsA, mdnsNew),
        )

        assertEquals(2, view.pairedItems.size)
        val itemA = view.pairedItems.first { it.endpoint.hostId == idA }
        assertTrue(itemA.isOnline)
        assertEquals(
            listOf(HostAddress("192.168.1.25", 47800), HostAddress("192.168.1.10", 47800)),
            itemA.endpoint.addresses,
        )

        val itemB = view.pairedItems.first { it.endpoint.hostId == idB }
        assertFalse(itemB.isOnline)

        assertEquals(listOf(mdnsNew), view.unpairedDiscovered)
    }

    @Test
    fun mapsPairingAndConnectionErrorsToClearBannerMessages() {
        val pub = ByteArray(32) { 9 }
        val host = HostEndpoint(
            hostId = PairingUriParser.fingerprintFor(pub),
            hostName = "Desk",
            addresses = listOf(HostAddress("192.168.1.10", 47800)),
            hostStaticPub = pub,
        )

        val pairingFailed = ConnectUiMapper.statusBanner(SessionState.Disconnected(DisconnectReason.PAIRING_FAILED))
        assertTrue(pairingFailed.isError)
        assertTrue(pairingFailed.message.contains("token", ignoreCase = true))

        val revoked = ConnectUiMapper.statusBanner(SessionState.PairingRequired(host, "not_paired"))
        assertTrue(revoked.isError)
        assertTrue(revoked.message.contains("re-pair", ignoreCase = true))

        val reconnecting = ConnectUiMapper.statusBanner(SessionState.Reconnecting(host, attempt = 3))
        assertFalse(reconnecting.isError)
        assertTrue(reconnecting.message.contains("3"))

        val active = ConnectUiMapper.statusBanner(
            SessionState.Active(host = host, slotIndex = 0, activeMode = "generic", sessionId = 42u),
        )
        assertFalse(active.isError)
        assertTrue(active.message.contains("Desk"))
    }

    @Test
    fun offersDisconnectOnlyWhileSessionExistsOrIsStarting() {
        val pub = ByteArray(32) { 7 }
        val host = HostEndpoint(
            hostId = PairingUriParser.fingerprintFor(pub),
            hostName = "Desk",
            addresses = listOf(HostAddress("192.168.1.10", 47800)),
            hostStaticPub = pub,
        )
        val hello = ControlMessage.ServerHello(
            hostName = "Desk",
            supportedModes = listOf("generic"),
            udpPort = 47801,
        )

        val withoutDisconnect = listOf(
            SessionState.Disconnected(DisconnectReason.NONE),
            SessionState.PairingRequired(host, "not_paired"),
        )
        val withDisconnect = listOf(
            SessionState.Handshaking(host),
            SessionState.Pairing(host),
            SessionState.Connected(host, hello),
            SessionState.Active(host, slotIndex = 0, activeMode = "generic", sessionId = 1u),
            SessionState.Reconnecting(host, attempt = 1),
        )

        withoutDisconnect.forEach { assertFalse(ConnectUiMapper.canDisconnect(it)) }
        withDisconnect.forEach { assertTrue(ConnectUiMapper.canDisconnect(it)) }
    }

    @Test
    fun formatsSwitchingStatusAndFallbackBannerMessage() {
        val pub = ByteArray(32) { 7 }
        val host = HostEndpoint(
            hostId = PairingUriParser.fingerprintFor(pub),
            hostName = "Desk",
            addresses = listOf(HostAddress("192.168.1.10", 47800)),
            hostStaticPub = pub,
        )
        val switching = ConnectUiMapper.statusBanner(
            SessionState.Active(host = host, slotIndex = 0, activeMode = "generic", sessionId = 1u, switching = true),
        )
        assertFalse(switching.isError)
        assertTrue(switching.message.contains("Switching", ignoreCase = true))

        val msg = ConnectUiMapper.fallbackBannerMessage("/dev/uhid: permission denied")
        assertTrue(msg.contains("/dev/uhid: permission denied"))
        assertTrue(msg.contains("thumbwavectl doctor"))
    }
}
