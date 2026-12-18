package dev.thumbwave.android.ui

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.thumbwave.android.haptics.HapticCapabilities
import dev.thumbwave.android.haptics.HapticPrimitives
import dev.thumbwave.android.session.HostAddress
import dev.thumbwave.android.session.HostEndpoint
import dev.thumbwave.android.session.SessionState
import dev.thumbwave.android.session.SessionStats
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
class DiagnosticsScreenTest {

    @get:Rule
    val composeRule = createComposeRule()

    private val capabilities = HapticCapabilities(
        hasVibrator = true,
        hasAmplitudeControl = true,
        primitivesMask = HapticPrimitives.CLICK or HapticPrimitives.TICK,
        vibratorCount = 2,
    )

    private fun setDiagnostics(
        caps: HapticCapabilities = capabilities,
        sessionState: SessionState = SessionState.Disconnected(),
        sessionStats: SessionStats = SessionStats(
            sessionsStarted = 7,
            cleanDisconnects = 5,
            unexpectedDrops = 1,
            crashedSessions = 1,
            sessionInFlight = true,
        ),
        profileId: String? = null,
        onBack: () -> Unit = {},
        onTestPulse: (Int, Int, Long) -> Unit = { _, _, _ -> },
        onTestUiClick: () -> Unit = {},
        onResetStats: () -> Unit = {},
    ) {
        composeRule.setContent {
            ThumbwaveTheme {
                DiagnosticsScreen(
                    capabilities = caps,
                    hasGyro = true,
                    hasAccel = false,
                    sessionState = sessionState,
                    sessionStats = sessionStats,
                    profileId = profileId,
                    onBack = onBack,
                    onTestPulse = onTestPulse,
                    onTestUiClick = onTestUiClick,
                    onResetStats = onResetStats,
                )
            }
        }
    }

    @Test
    fun capabilitiesAndStats_render() {
        setDiagnostics()

        composeRule.onNodeWithText("Device Capabilities").assertExists()
        composeRule.onNodeWithText("Present").assertExists()
        composeRule.onNodeWithText("Click, Tick").assertExists()
        composeRule.onNodeWithText("2").assertExists()
        // Amplitude control, gyroscope, and session-in-flight all report "Yes".
        composeRule.onAllNodesWithText("Yes").assertCountEquals(3)
        composeRule.onNodeWithText("Session Stats").assertExists()
        composeRule.onNodeWithText("Sessions started").assertExists()
        composeRule.onNodeWithText("7").assertExists()
        composeRule.onNodeWithText("Crashed sessions").assertExists()
        composeRule.onNodeWithText("Not connected. Connect a host to see live session telemetry.").assertExists()
    }

    @Test
    fun testBenchButtons_firePulsesAndUiClick() {
        val pulses = mutableListOf<Triple<Int, Int, Long>>()
        var uiClick = false
        setDiagnostics(
            onTestPulse = { strong, weak, duration -> pulses.add(Triple(strong, weak, duration)) },
            onTestUiClick = { uiClick = true },
        )

        composeRule.onNodeWithText("Strong").performClick()
        composeRule.onNodeWithText("Weak").performClick()
        composeRule.onNodeWithText("Both").performClick()
        composeRule.onNodeWithText("UI Click").performClick()

        assertEquals(
            listOf(
                Triple(65535, 0, 500L),
                Triple(0, 65535, 500L),
                Triple(65535, 65535, 600L),
            ),
            pulses,
        )
        assertTrue(uiClick)
    }

    @Test
    fun testBenchButtons_disabledWithoutVibrator() {
        setDiagnostics(caps = capabilities.copy(hasVibrator = false, vibratorCount = 0))

        composeRule.onNodeWithText("Strong").assertIsNotEnabled()
        composeRule.onNodeWithText("Missing").assertExists()
    }

    @Test
    fun liveSessionActive_rendersTelemetryAndResetFires() {
        var reset = false
        val active = SessionState.Active(
            host = HostEndpoint(
                hostId = "host1",
                hostName = "Desk PC",
                addresses = listOf(HostAddress("192.168.1.10", 54321)),
                hostStaticPub = ByteArray(32),
            ),
            slotIndex = 1,
            activeMode = "generic_dsu",
            sessionId = 3u,
            rttMs = 12,
            packetLossPercent = 1.5f,
        )
        setDiagnostics(sessionState = active, profileId = "eden-motion", onResetStats = { reset = true })

        composeRule.onNodeWithText("Live Session").assertExists()
        composeRule.onNodeWithText("generic_dsu").assertExists()
        composeRule.onNodeWithText("eden-motion").assertExists()
        composeRule.onNodeWithText("12 ms").assertExists()
        composeRule.onNodeWithText("1.5%").assertExists()
        composeRule.onNodeWithText("None").assertExists()

        composeRule.onNodeWithText("Reset Stats").performClick()
        assertTrue(reset)
    }
}
