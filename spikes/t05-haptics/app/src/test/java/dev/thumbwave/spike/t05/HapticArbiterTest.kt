package dev.thumbwave.spike.t05

import org.junit.Assert.assertEquals
import org.junit.Test

class HapticArbiterTest {

    @Test
    fun playsUiClickNormallyWhenGameRumbleIsStopped() {
        for (policy in ArbitrationPolicy.entries) {
            assertEquals(
                UiHapticAction.PlayUiOnly,
                HapticArbiter.decideUiClick(HapticPlan.Stop, policy),
            )
        }
    }

    @Test
    fun suppressPolicySuppressesUiAboveThresholdAndReassertsBelowThreshold() {
        val strongGame = HapticPlan.Continuous(180)
        assertEquals(
            UiHapticAction.SuppressUi,
            HapticArbiter.decideUiClick(strongGame, ArbitrationPolicy.SUPPRESS_UI_OVER_THRESHOLD, suppressThreshold = 64),
        )

        val lightGame = HapticPlan.Continuous(40)
        assertEquals(
            UiHapticAction.PlayUiThenReassert(lightGame, HapticArbiter.DEFAULT_REASSERT_DELAY_MS),
            HapticArbiter.decideUiClick(lightGame, ArbitrationPolicy.SUPPRESS_UI_OVER_THRESHOLD, suppressThreshold = 64),
        )
    }

    @Test
    fun reassertPolicyAlwaysPlaysUiAndReassertsActiveRumble() {
        val activeGame = HapticPlan.PulsedWaveform(onMs = 40L, offMs = 10L, amplitude = 200)
        assertEquals(
            UiHapticAction.PlayUiThenReassert(activeGame, HapticArbiter.DEFAULT_REASSERT_DELAY_MS),
            HapticArbiter.decideUiClick(activeGame, ArbitrationPolicy.PLAY_UI_AND_REASSERT_RUMBLE),
        )
    }

    @Test
    fun defaultAmplitudeMotorsTreatActiveRumbleAsAboveThresholdUnderSuppress() {
        val fallbackGame = HapticPlan.Continuous(RumbleMapper.DEFAULT_AMPLITUDE)
        assertEquals(
            UiHapticAction.SuppressUi,
            HapticArbiter.decideUiClick(fallbackGame, ArbitrationPolicy.SUPPRESS_UI_OVER_THRESHOLD, suppressThreshold = 64),
        )
    }
}
