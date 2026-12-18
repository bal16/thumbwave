package dev.thumbwave.android.ui

import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import dev.thumbwave.android.net.DiscoveredHost
import dev.thumbwave.android.session.HostAddress
import dev.thumbwave.android.session.HostEndpoint
import dev.thumbwave.android.session.SessionState
import dev.thumbwave.android.ui.theme.ThumbwaveTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h1400dp")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ConnectScreenTest {

    @get:Rule
    val composeRule = createComposeRule()

    private fun host(id: String, name: String) = HostEndpoint(
        hostId = id,
        hostName = name,
        addresses = listOf(HostAddress("192.168.1.10", 54321)),
        hostStaticPub = ByteArray(32),
    )

    private fun activeState(fallbackReason: String? = null) = SessionState.Active(
        host = host("host1", "Desk PC"),
        slotIndex = 0,
        activeMode = "generic",
        sessionId = 7u,
        fallbackReason = fallbackReason,
    )

    @Test
    fun disconnectedEmptyState_rendersHeaderBannerAndEmptyLists() {
        var openedSettings = false
        var openedDiagnostics = false
        composeRule.setContent {
            ThumbwaveTheme {
                ConnectScreen(
                    sessionState = SessionState.Disconnected(),
                    pairedHosts = emptyList(),
                    discoveredHosts = emptyList(),
                    pairingError = null,
                    onScanQr = {},
                    onPairUri = {},
                    onConnectHost = {},
                    onForgetHost = {},
                    onDisconnect = {},
                    onOpenController = {},
                    onOpenSettings = { openedSettings = true },
                    onOpenDiagnostics = { openedDiagnostics = true },
                )
            }
        }

        composeRule.onNodeWithText("Thumbwave").assertExists()
        composeRule.onNodeWithText("Not connected").assertExists()
        composeRule.onNodeWithText("Paired Hosts (0)").assertExists()
        composeRule.onNodeWithText("No paired Hosts yet. Run thumbwavectl pair on your PC.").assertExists()
        composeRule.onNodeWithText("Discovered on LAN (0)").assertExists()
        composeRule.onNodeWithText("Scanning _thumbwave._tcp on local network...").assertExists()

        composeRule.onNodeWithText("Settings").performClick()
        composeRule.onNodeWithText("Diagnostics").performClick()
        assertTrue(openedSettings)
        assertTrue(openedDiagnostics)
    }

    @Test
    fun pairedAndDiscoveredHosts_renderAndConnectForgetFire() {
        val paired = host("host1", "Desk PC")
        val discovered = listOf(
            DiscoveredHost(
                serviceName = "desk",
                hostName = "Desk PC",
                pkFingerprint = "host1",
                addresses = listOf(HostAddress("192.168.1.10", 54321)),
            ),
            DiscoveredHost(
                serviceName = "lab",
                hostName = "Lab PC",
                pkFingerprint = "host2",
                addresses = listOf(HostAddress("192.168.1.20", 54321)),
            ),
        )
        var connectedId: String? = null
        var forgottenId: String? = null
        composeRule.setContent {
            ThumbwaveTheme {
                ConnectScreen(
                    sessionState = SessionState.Disconnected(),
                    pairedHosts = listOf(paired),
                    discoveredHosts = discovered,
                    pairingError = null,
                    onScanQr = {},
                    onPairUri = {},
                    onConnectHost = { connectedId = it.hostId },
                    onForgetHost = { forgottenId = it },
                    onDisconnect = {},
                    onOpenController = {},
                    onOpenSettings = {},
                )
            }
        }

        composeRule.onNodeWithText("Desk PC").assertExists()
        composeRule.onNodeWithText("LAN").assertExists()
        composeRule.onNodeWithText("Lab PC").assertExists()

        composeRule.onNodeWithText("Connect").performClick()
        composeRule.onNodeWithText("Forget").performClick()
        assertEquals("host1", connectedId)
        assertEquals("host1", forgottenId)
    }

    @Test
    fun manualUriInput_pairButtonForwardsEnteredUri() {
        var pairedUri: String? = null
        composeRule.setContent {
            ThumbwaveTheme {
                ConnectScreen(
                    sessionState = SessionState.Disconnected(),
                    pairedHosts = emptyList(),
                    discoveredHosts = emptyList(),
                    pairingError = null,
                    onScanQr = {},
                    onPairUri = { pairedUri = it },
                    onConnectHost = {},
                    onForgetHost = {},
                    onDisconnect = {},
                    onOpenController = {},
                    onOpenSettings = {},
                )
            }
        }

        composeRule.onNode(hasSetTextAction()).performTextInput("thumbwave://pair?token=abc")
        composeRule.onNodeWithText("Pair").assertIsEnabled().performClick()
        assertEquals("thumbwave://pair?token=abc", pairedUri)
    }

    @Test
    fun pairingErrorAndFallbackBanner_renderAndDismissFires() {
        var dismissed = false
        composeRule.setContent {
            ThumbwaveTheme {
                ConnectScreen(
                    sessionState = activeState(fallbackReason = "backend_unavailable"),
                    pairedHosts = emptyList(),
                    discoveredHosts = emptyList(),
                    pairingError = "pairing token expired",
                    onScanQr = {},
                    onPairUri = {},
                    onConnectHost = {},
                    onForgetHost = {},
                    onDisconnect = {},
                    onOpenController = {},
                    onOpenSettings = {},
                    onDismissFallback = { dismissed = true },
                )
            }
        }

        composeRule.onNodeWithText("pairing token expired").assertExists()
        composeRule.onNodeWithText(
            "DualSense unavailable (backend_unavailable). Using Generic mode. " +
                "Run thumbwavectl doctor on your PC.",
        ).assertExists()

        composeRule.onNodeWithText("Dismiss").performClick()
        assertTrue(dismissed)
    }
}
