package dev.thumbwave.android.ui

import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isToggleable
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.thumbwave.android.haptics.RumbleStrategy
import dev.thumbwave.android.motion.MotionActivationMode
import dev.thumbwave.android.session.ActiveProfile
import dev.thumbwave.android.session.HapticSettings
import dev.thumbwave.android.session.ProfileSummary
import dev.thumbwave.android.session.ProfileSyncState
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
class SettingsScreenTest {

    @get:Rule
    val composeRule = createComposeRule()

    private class Capture(val base: HapticSettings) {
        var updated: HapticSettings? = null
        val onUpdateSettings: ((HapticSettings) -> HapticSettings) -> Unit = { transform ->
            updated = transform(base)
        }
    }

    private fun setSettings(
        capture: Capture,
        onBack: () -> Unit = {},
        onCalibrateGyro: () -> Unit = {},
        onEditLayout: () -> Unit = {},
        onOpenDiagnostics: () -> Unit = {},
        profileState: ProfileSyncState? = null,
    ) {
        composeRule.setContent {
            ThumbwaveTheme {
                SettingsScreen(
                    settings = capture.base,
                    onUpdateSettings = capture.onUpdateSettings,
                    onBack = onBack,
                    profileState = profileState,
                    onCalibrateGyro = onCalibrateGyro,
                    onEditLayout = onEditLayout,
                    onOpenDiagnostics = onOpenDiagnostics,
                )
            }
        }
    }

    @Test
    fun sections_renderWithCurrentValues() {
        val capture = Capture(HapticSettings(rumbleIntensity = 0.5f))
        setSettings(capture)

        composeRule.onNodeWithText("Settings").assertExists()
        composeRule.onNodeWithText("UI Haptics").assertExists()
        composeRule.onNodeWithText("Game Haptics").assertExists()
        composeRule.onNodeWithText("Adaptive Trigger Haptics").assertExists()
        composeRule.onNodeWithText("Rumble Intensity").assertExists()
        composeRule.onNodeWithText("50%").assertExists()
        composeRule.onNodeWithText("Rumble Mapping Strategy").assertExists()
        composeRule.onNodeWithText("Split by character (Default)").assertExists()
        composeRule.onNodeWithText("Motion Activation").assertExists()
        composeRule.onNodeWithText("Motion Sensitivity").assertExists()
        composeRule.onNodeWithText("Gyro Calibration").assertExists()
        composeRule.onNodeWithText("Place phone flat and tap Calibrate Gyro (1s)").assertExists()
        composeRule.onNodeWithText("Host Profile").assertDoesNotExist()
    }

    @Test
    fun firstToggle_updatesUiHapticsSetting() {
        val capture = Capture(HapticSettings(uiHapticsEnabled = true))
        setSettings(capture)

        // First toggleable node is the UI Haptics switch at the top of the screen.
        composeRule.onAllNodes(isToggleable())[0].assertIsOn().performClick()

        assertEquals(false, capture.updated?.uiHapticsEnabled)
    }

    @Test
    fun strategyRadioRow_updatesRumbleStrategy() {
        val capture = Capture(HapticSettings())
        setSettings(capture)

        composeRule.onNode(
            hasAnyDescendant(hasText("Combined")) and hasClickAction(),
            useUnmergedTree = true,
        ).performClick()

        assertEquals(RumbleStrategy.COMBINED, capture.updated?.rumbleStrategy)
    }

    @Test
    fun motionRadioRow_updatesMotionActivation() {
        val capture = Capture(HapticSettings())
        setSettings(capture)

        composeRule.onNode(
            hasAnyDescendant(hasText("Hold LT")) and hasClickAction(),
            useUnmergedTree = true,
        ).performClick()

        assertEquals(MotionActivationMode.HOLD_LT, capture.updated?.motionActivationMode)
    }

    @Test
    fun headerAndActionButtons_fireCallbacks() {
        val capture = Capture(HapticSettings())
        var back = false
        var calibrated = false
        var editLayout = false
        var diagnostics = false
        setSettings(
            capture = capture,
            onBack = { back = true },
            onCalibrateGyro = { calibrated = true },
            onEditLayout = { editLayout = true },
            onOpenDiagnostics = { diagnostics = true },
        )

        composeRule.onNodeWithText("Back").performClick()
        composeRule.onNodeWithText("Calibrate Gyro").performClick()
        composeRule.onNodeWithText("Customize Layout").performClick()
        composeRule.onNodeWithText("Open Diagnostics").performClick()

        assertTrue(back)
        assertTrue(calibrated)
        assertTrue(editLayout)
        assertTrue(diagnostics)
    }

    @Test
    fun profileSelector_showsWhenProfileStatePresent() {
        val capture = Capture(HapticSettings())
        setSettings(
            capture = capture,
            profileState = ProfileSyncState(
                active = ActiveProfile(id = "default-generic", name = "Default", mode = "generic"),
                profiles = listOf(ProfileSummary(id = "default-generic", name = "Default", mode = "generic")),
            ),
        )

        composeRule.onNodeWithText("Host Profile").assertExists()
    }
}
