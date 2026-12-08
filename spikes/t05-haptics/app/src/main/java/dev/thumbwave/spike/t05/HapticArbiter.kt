package dev.thumbwave.spike.t05

enum class ArbitrationPolicy {
    SUPPRESS_UI_OVER_THRESHOLD,
    PLAY_UI_AND_REASSERT_RUMBLE,
}

sealed interface UiHapticAction {
    data object PlayUiOnly : UiHapticAction
    data object SuppressUi : UiHapticAction
    data class PlayUiThenReassert(val resumePlan: HapticPlan, val reassertDelayMs: Long) : UiHapticAction
}

object HapticArbiter {
    const val DEFAULT_SUPPRESS_THRESHOLD = 64
    const val DEFAULT_REASSERT_DELAY_MS = 25L

    fun decideUiClick(
        activeGamePlan: HapticPlan,
        policy: ArbitrationPolicy,
        suppressThreshold: Int = DEFAULT_SUPPRESS_THRESHOLD,
    ): UiHapticAction {
        if (activeGamePlan is HapticPlan.Stop) return UiHapticAction.PlayUiOnly

        val activeAmp = when (activeGamePlan) {
            is HapticPlan.Continuous ->
                if (activeGamePlan.amplitude == RumbleMapper.DEFAULT_AMPLITUDE) 255 else activeGamePlan.amplitude
            is HapticPlan.PulsedWaveform ->
                if (activeGamePlan.amplitude == RumbleMapper.DEFAULT_AMPLITUDE) 255 else activeGamePlan.amplitude
            HapticPlan.Stop -> 0
        }

        return when (policy) {
            ArbitrationPolicy.SUPPRESS_UI_OVER_THRESHOLD ->
                if (activeAmp >= suppressThreshold) {
                    UiHapticAction.SuppressUi
                } else {
                    UiHapticAction.PlayUiThenReassert(activeGamePlan, DEFAULT_REASSERT_DELAY_MS)
                }
            ArbitrationPolicy.PLAY_UI_AND_REASSERT_RUMBLE ->
                UiHapticAction.PlayUiThenReassert(activeGamePlan, DEFAULT_REASSERT_DELAY_MS)
        }
    }
}
