package dev.thumbwave.spike.t05

import kotlin.math.roundToInt

enum class MappingStrategy {
    COMBINED,
    SPLIT_BY_CHARACTER,
    DOMINANT,
}

sealed interface HapticPlan {
    data object Stop : HapticPlan
    data class Continuous(val amplitude: Int) : HapticPlan
    data class PulsedWaveform(val onMs: Long, val offMs: Long, val amplitude: Int) : HapticPlan
}

object RumbleMapper {
    const val DEFAULT_AMPLITUDE = -1
    private const val MAX_U16 = 65535.0

    fun map(
        strong: Int,
        weak: Int,
        strategy: MappingStrategy,
        hasAmplitudeControl: Boolean,
    ): HapticPlan {
        val s = strong.coerceIn(0, 65535)
        val w = weak.coerceIn(0, 65535)
        if (s == 0 && w == 0) return HapticPlan.Stop
        if (!hasAmplitudeControl) return HapticPlan.Continuous(DEFAULT_AMPLITUDE)

        return when (strategy) {
            MappingStrategy.COMBINED -> {
                val blended = (0.7 * s + 0.3 * w)
                HapticPlan.Continuous(scaleToAmplitude(blended))
            }
            MappingStrategy.SPLIT_BY_CHARACTER -> when {
                s > 0 && w == 0 -> HapticPlan.Continuous(scaleToAmplitude(s.toDouble()))
                s == 0 -> HapticPlan.PulsedWaveform(onMs = 18L, offMs = 14L, amplitude = scaleToAmplitude(w.toDouble()))
                else -> HapticPlan.PulsedWaveform(onMs = 40L, offMs = 10L, amplitude = scaleToAmplitude(maxOf(s, w).toDouble()))
            }
            MappingStrategy.DOMINANT -> {
                if (s >= w) {
                    HapticPlan.Continuous(scaleToAmplitude(s.toDouble()))
                } else {
                    HapticPlan.PulsedWaveform(onMs = 18L, offMs = 14L, amplitude = scaleToAmplitude(w.toDouble()))
                }
            }
        }
    }

    private fun scaleToAmplitude(value: Double): Int =
        ((value / MAX_U16) * 255.0).roundToInt().coerceIn(1, 255)
}
