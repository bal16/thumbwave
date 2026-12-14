package dev.thumbwave.android.session

import dev.thumbwave.android.net.ControlMessage
import org.junit.Assert.assertEquals
import org.junit.Test

class ControllerHudMapperTest {

    private val host = HostEndpoint(
        hostId = "host-1",
        hostName = "linux-pc",
        addresses = listOf(HostAddress("192.168.1.10", 47800)),
        hostStaticPub = ByteArray(32) { 1 },
    )

    @Test
    fun mapsActiveSessionWithAndWithoutRttAndFailsafe() {
        val withRtt = ControllerHudMapper.from(
            SessionState.Active(
                host = host,
                slotIndex = 0,
                activeMode = "generic",
                sessionId = 1u,
                failsafeTripped = false,
                rttMs = 12,
            ),
        )
        assertEquals(ControllerHudState("P1", "generic", "12 ms", HudSeverity.NORMAL), withRtt)

        val withoutRtt = ControllerHudMapper.from(
            SessionState.Active(
                host = host,
                slotIndex = 1,
                activeMode = "generic",
                sessionId = 2u,
                failsafeTripped = false,
                rttMs = null,
            ),
        )
        assertEquals(ControllerHudState("P2", "generic", "-- ms", HudSeverity.NORMAL), withoutRtt)

        val failsafe = ControllerHudMapper.from(
            SessionState.Active(
                host = host,
                slotIndex = 0,
                activeMode = "generic",
                sessionId = 1u,
                failsafeTripped = true,
                rttMs = 12,
            ),
        )
        assertEquals(ControllerHudState("Link lost", "generic", "-- ms", HudSeverity.WARNING), failsafe)
    }

    @Test
    fun mapsNonActiveStatesToClearLabels() {
        assertEquals(
            ControllerHudState("Reconnecting (3)", null, null, HudSeverity.WARNING),
            ControllerHudMapper.from(SessionState.Reconnecting(host, attempt = 3)),
        )

        val connecting = ControllerHudState("Connecting", null, null, HudSeverity.NEUTRAL)
        assertEquals(connecting, ControllerHudMapper.from(SessionState.Handshaking(host)))
        assertEquals(connecting, ControllerHudMapper.from(SessionState.Pairing(host)))
        assertEquals(
            connecting,
            ControllerHudMapper.from(
                SessionState.Connected(
                    host,
                    ControlMessage.ServerHello(0, "linux-pc", listOf("generic"), 47801),
                ),
            ),
        )

        val testMode = ControllerHudState("Test mode", null, null, HudSeverity.NEUTRAL)
        assertEquals(testMode, ControllerHudMapper.from(SessionState.Disconnected()))
        assertEquals(testMode, ControllerHudMapper.from(SessionState.PairingRequired(host, "revoked")))
    }

    @Test
    fun exposesPlayerLedMaskOnlyInDualSenseMode() {
        val ds = ControllerHudMapper.from(
            SessionState.Active(
                host = host,
                slotIndex = 0,
                activeMode = "dualsense",
                sessionId = 1u,
                playerLedMask = 0x05u,
            ),
        )
        assertEquals(0x05u.toUByte(), ds.playerLedMask)

        val gen = ControllerHudMapper.from(
            SessionState.Active(
                host = host,
                slotIndex = 0,
                activeMode = "generic",
                sessionId = 1u,
                playerLedMask = 0x05u,
            ),
        )
        assertEquals(null, gen.playerLedMask)
    }

    @Test
    fun mapsSwitchingStateToSwitchingLabel() {
        val switching = ControllerHudMapper.from(
            SessionState.Active(
                host = host,
                slotIndex = 0,
                activeMode = "generic",
                sessionId = 1u,
                switching = true,
            ),
        )
        assertEquals("Switching...", switching.statusLabel)
    }
}
