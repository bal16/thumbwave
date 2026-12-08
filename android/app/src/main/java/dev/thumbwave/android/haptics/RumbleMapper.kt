package dev.thumbwave.android.haptics

import kotlin.math.roundToInt

enum class RumbleStrategy {
    SPLIT_BY_CHARACTER,
    COMBINED,
    DOMINANT,
}

sealed interface GameHapticPlan {
    data object Stop : GameHapticPlan
    data class Continuous(val amplitude: Int) : GameHapticPlan
    data class PulsedWaveform(val onMs: Long, val offMs: Long, val amplitude: Int) : GameHapticPlan
}

/**
 * Translates dual-motor rumble magnitudes (0..65535) into a single-motor Android vibration plan.
 *
 * Per T0.5 findings, devices without amplitude control preserve timing-based [PulsedWaveform]
 * differentiation using [UiHapticCommand.DEFAULT_AMPLITUDE].
 */
object RumbleMapper {
    private const val MAX_U16 = 65535.0
    private const val WEAK_ON_MS = 18L
    private const val WEAK_OFF_MS = 14L
    private const val BOTH_ON_MS = 40L
    private const val BOTH_OFF_MS = 10L

    fun map(
        strong: Int,
        weak: Int,
        strategy: RumbleStrategy = RumbleStrategy.SPLIT_BY_CHARACTER,
        hasAmplitudeControl: Boolean,
        intensity: Float = 1.0f,
    ): GameHapticPlan {
        val scale = if (intensity.isNaN()) 0f else intensity.coerceIn(0f, 1f)
        if (!(scale > 0f)) return GameHapticPlan.Stop

        val s = strong.coerceIn(0, 65535)
        val w = weak.coerceIn(0, 65535)
        if (s == 0 && w == 0) return GameHapticPlan.Stop

        fun amplitudeFor(raw: Double): Int =
            if (hasAmplitudeControl) {
                (((raw / MAX_U16) * 255.0) * scale).roundToInt().coerceIn(1, 255)
            } else {
                UiHapticCommand.DEFAULT_AMPLITUDE
            }

        return when (strategy) {
            RumbleStrategy.COMBINED -> {
                val blended = 0.7 * s + 0.3 * w
                GameHapticPlan.Continuous(amplitudeFor(blended))
            }
            RumbleStrategy.SPLIT_BY_CHARACTER -> when {
                s > 0 && w == 0 -> GameHapticPlan.Continuous(amplitudeFor(s.toDouble()))
                s == 0 -> GameHapticPlan.PulsedWaveform(
                    onMs = WEAK_ON_MS,
                    offMs = WEAK_OFF_MS,
                    amplitude = amplitudeFor(w.toDouble()),
                )
                else -> GameHapticPlan.PulsedWaveform(
                    onMs = BOTH_ON_MS,
                    offMs = BOTH_OFF_MS,
                    amplitude = amplitudeFor(maxOf(s, w).toDouble()),
                )
            }
            RumbleStrategy.DOMINANT -> {
                if (s >= w) {
                    GameHapticPlan.Continuous(amplitudeFor(s.toDouble()))
                } else {
                    GameHapticPlan.PulsedWaveform(
                        onMs = WEAK_ON_MS,
                        offMs = WEAK_OFF_MS,
                        amplitude = amplitudeFor(w.toDouble()),
                    )
                }
            }
        }
    }
}
