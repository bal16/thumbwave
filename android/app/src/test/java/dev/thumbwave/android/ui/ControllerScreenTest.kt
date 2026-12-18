package dev.thumbwave.android.ui

import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import dev.thumbwave.android.input.ButtonShape
import dev.thumbwave.android.input.ControlGroup
import dev.thumbwave.android.input.ControllerInputMapper
import dev.thumbwave.android.input.ControllerLayoutBuilder
import dev.thumbwave.android.input.ControllerSnapshot
import dev.thumbwave.android.input.LayoutOverrides
import dev.thumbwave.android.input.SafeInsets
import dev.thumbwave.android.input.isPressed
import dev.thumbwave.android.session.HostAddress
import dev.thumbwave.android.session.HostEndpoint
import dev.thumbwave.android.session.LayoutEditState
import dev.thumbwave.android.session.SessionState
import dev.thumbwave.android.ui.theme.ThumbwaveTheme
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w800dp-h600dp")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ControllerScreenTest {

    @get:Rule
    val composeRule = createComposeRule()

    private fun activeState(switching: Boolean = false, fallbackReason: String? = null) = SessionState.Active(
        host = HostEndpoint(
            hostId = "host1",
            hostName = "Desk PC",
            addresses = listOf(HostAddress("192.168.1.10", 54321)),
            hostStaticPub = ByteArray(32),
        ),
        slotIndex = 0,
        activeMode = "generic",
        sessionId = 7u,
        rttMs = 12,
        switching = switching,
        fallbackReason = fallbackReason,
    )

    private fun setController(
        sessionState: SessionState,
        layoutEditState: LayoutEditState = LayoutEditState(),
        onSnapshotChanged: (ControllerSnapshot) -> Unit = {},
        onDismissFallback: () -> Unit = {},
        onResetEditLayout: () -> Unit = {},
        onDiscardEditLayout: () -> Unit = {},
        onSaveEditLayout: () -> Unit = {},
    ) {
        val snapshotState = mutableStateOf(ControllerSnapshot.NEUTRAL)
        composeRule.setContent {
            ThumbwaveTheme {
                ControllerScreen(
                    mapper = ControllerInputMapper(),
                    snapshotState = snapshotState,
                    sessionStateFlow = MutableStateFlow(sessionState),
                    onSnapshotChanged = onSnapshotChanged,
                    onDismissFallback = onDismissFallback,
                    layoutEditState = layoutEditState,
                    onResetEditLayout = onResetEditLayout,
                    onDiscardEditLayout = onDiscardEditLayout,
                    onSaveEditLayout = onSaveEditLayout,
                )
            }
        }
    }

    @Test
    fun activeSession_rendersGamepadSurfaceAndHudSummary() {
        setController(activeState())

        composeRule.onNodeWithContentDescription("Gamepad controller surface").assertExists()
        composeRule.onNodeWithText("P1 · generic · 12 ms").assertExists()
    }

    @Test
    fun disconnectedSession_hudShowsTestMode() {
        setController(SessionState.Disconnected())

        composeRule.onNodeWithContentDescription("Gamepad controller surface").assertExists()
        composeRule.onNodeWithText("Test mode").assertExists()
    }

    @Test
    fun switchingSession_hudShowsSwitchingLabel() {
        setController(activeState(switching = true))

        composeRule.onNodeWithText("Switching... · generic · 12 ms").assertExists()
    }

    @Test
    fun fallbackReason_showsBannerAndDismissFires() {
        var dismissed = false
        setController(
            sessionState = activeState(fallbackReason = "backend_unavailable"),
            onDismissFallback = { dismissed = true },
        )

        composeRule.onNodeWithText(
            "DualSense unavailable (backend_unavailable). Using Generic mode. " +
                "Run thumbwavectl doctor on your PC.",
        ).assertExists()
        composeRule.onNodeWithText("Dismiss").performClick()
        assertTrue(dismissed)
    }

    @Test
    fun editMode_showsEditBarScaleAndButtonsFireHudHidden() {
        var reset = false
        var discarded = false
        var saved = false
        setController(
            sessionState = activeState(),
            layoutEditState = LayoutEditState(
                isEditing = true,
                activeProfileId = "default-generic",
                selectedGroup = ControlGroup.LEFT_STICK,
            ),
            onResetEditLayout = { reset = true },
            onDiscardEditLayout = { discarded = true },
            onSaveEditLayout = { saved = true },
        )

        composeRule.onNodeWithText("≡ Left Stick").assertExists()
        composeRule.onNodeWithText("Scale 1.00x").assertExists()
        composeRule.onNodeWithText("P1 · generic · 12 ms").assertDoesNotExist()

        composeRule.onNodeWithText("Reset").performClick()
        composeRule.onNodeWithText("Discard").performClick()
        composeRule.onNodeWithText("Save").performClick()
        assertTrue(reset)
        assertTrue(discarded)
        assertTrue(saved)
    }

    @Test
    fun touchingFaceButton_reportsPressedSnapshot() {
        val captured = mutableListOf<ControllerSnapshot>()
        setController(activeState(), onSnapshotChanged = { captured.add(it) })

        val surface = composeRule.onNodeWithContentDescription("Gamepad controller surface")
        val size = surface.fetchSemanticsNode().boundsInRoot.size
        val layout = ControllerLayoutBuilder.build(
            size.width,
            size.height,
            SafeInsets.ZERO,
            "generic",
            LayoutOverrides.DEFAULT,
        )
        val button = layout.buttons.first { it.shape == ButtonShape.CIRCLE }

        surface.performTouchInput {
            down(Offset(button.cx, button.cy))
            up()
        }

        assertTrue(
            "expected a pressed snapshot for ${button.label}, got $captured",
            captured.any { it.isPressed(button.bit) },
        )
    }

    @Test
    fun editModeWithoutSelection_showsProfileIdAndNoScale() {
        setController(
            sessionState = activeState(),
            layoutEditState = LayoutEditState(isEditing = true, activeProfileId = "eden-motion"),
        )

        composeRule.onNodeWithText("≡ eden-motion").assertExists()
        composeRule.onAllNodesWithText("Scale 1.00x").assertCountEquals(0)
    }
}
