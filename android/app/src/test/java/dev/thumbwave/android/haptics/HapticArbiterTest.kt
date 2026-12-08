package dev.thumbwave.android.haptics

import org.junit.Assert.assertEquals
import org.junit.Test

class HapticArbiterTest {

    @Test
    fun idleGamePlanPlaysUiOnly() {
        assertEquals(
            UiArbitrationDecision.PlayUiOnly,
            HapticArbiter.decideUiClick(GameHapticPlan.Stop),
        )
    }

    @Test
    fun suppressOverThresholdSuppressesAtOrAbove64AndReassertsBelow() {
        val strongPlan = GameHapticPlan.Continuous(64)
        assertEquals(
            UiArbitrationDecision.SuppressUi,
            HapticArbiter.decideUiClick(strongPlan, HapticArbitrationPolicy.SUPPRESS_UI_OVER_THRESHOLD),
        )

        val lightPlan = GameHapticPlan.PulsedWaveform(18L, 14L, 63)
        assertEquals(
            UiArbitrationDecision.PlayUiThenReassert(resumePlan = lightPlan, reassertDelayMs = 25L),
            HapticArbiter.decideUiClick(lightPlan, HapticArbitrationPolicy.SUPPRESS_UI_OVER_THRESHOLD),
        )

        // DEFAULT_AMPLITUDE on non-amplitude-control devices is treated as full strength (255 >= 64).
        val defaultAmpPlan = GameHapticPlan.PulsedWaveform(40L, 10L, UiHapticCommand.DEFAULT_AMPLITUDE)
        assertEquals(
            UiArbitrationDecision.SuppressUi,
            HapticArbiter.decideUiClick(defaultAmpPlan, HapticArbitrationPolicy.SUPPRESS_UI_OVER_THRESHOLD),
        )
    }

    @Test
    fun playAndReassertPolicyAlwaysReassertsActiveRumble() {
        val strongPlan = GameHapticPlan.Continuous(255)
        assertEquals(
            UiArbitrationDecision.PlayUiThenReassert(resumePlan = strongPlan, reassertDelayMs = 25L),
            HapticArbiter.decideUiClick(strongPlan, HapticArbitrationPolicy.PLAY_UI_AND_REASSERT_RUMBLE),
        )
    }
}
