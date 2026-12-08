package dev.thumbwave.android.haptics

enum class HapticArbitrationPolicy {
    SUPPRESS_UI_OVER_THRESHOLD,
    PLAY_UI_AND_REASSERT_RUMBLE,
}

sealed interface UiArbitrationDecision {
    data object PlayUiOnly : UiArbitrationDecision
    data object SuppressUi : UiArbitrationDecision
    data class PlayUiThenReassert(
        val resumePlan: GameHapticPlan,
        val reassertDelayMs: Long,
    ) : UiArbitrationDecision
}

/**
 * Single-vibrator arbitration between local UI Haptics and active Game Haptics (Rumble).
 *
 * Defaults locked by T0.5: [HapticArbitrationPolicy.SUPPRESS_UI_OVER_THRESHOLD] at amplitude
 * 64/255 (~25%) with a 25 ms rumble reassert below threshold.
 */
object HapticArbiter {
    const val DEFAULT_SUPPRESS_THRESHOLD = 64
    const val DEFAULT_REASSERT_DELAY_MS = 25L

    fun decideUiClick(
        activeGamePlan: GameHapticPlan,
        policy: HapticArbitrationPolicy = HapticArbitrationPolicy.SUPPRESS_UI_OVER_THRESHOLD,
        suppressThreshold: Int = DEFAULT_SUPPRESS_THRESHOLD,
    ): UiArbitrationDecision {
        if (activeGamePlan is GameHapticPlan.Stop) return UiArbitrationDecision.PlayUiOnly

        val activeAmp = when (activeGamePlan) {
            is GameHapticPlan.Continuous ->
                if (activeGamePlan.amplitude == UiHapticCommand.DEFAULT_AMPLITUDE) 255 else activeGamePlan.amplitude
            is GameHapticPlan.PulsedWaveform ->
                if (activeGamePlan.amplitude == UiHapticCommand.DEFAULT_AMPLITUDE) 255 else activeGamePlan.amplitude
            GameHapticPlan.Stop -> 0
        }

        return when (policy) {
            HapticArbitrationPolicy.SUPPRESS_UI_OVER_THRESHOLD ->
                if (activeAmp >= suppressThreshold) {
                    UiArbitrationDecision.SuppressUi
                } else {
                    UiArbitrationDecision.PlayUiThenReassert(activeGamePlan, DEFAULT_REASSERT_DELAY_MS)
                }
            HapticArbitrationPolicy.PLAY_UI_AND_REASSERT_RUMBLE ->
                UiArbitrationDecision.PlayUiThenReassert(activeGamePlan, DEFAULT_REASSERT_DELAY_MS)
        }
    }
}
