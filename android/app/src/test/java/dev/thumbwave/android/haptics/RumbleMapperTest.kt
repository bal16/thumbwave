package dev.thumbwave.android.haptics

import org.junit.Assert.assertEquals
import org.junit.Test

class RumbleMapperTest {

    @Test
    fun zeroMagnitudesAlwaysMapToStop() {
        for (strategy in RumbleStrategy.entries) {
            assertEquals(
                GameHapticPlan.Stop,
                RumbleMapper.map(0, 0, strategy, hasAmplitudeControl = true),
            )
            assertEquals(
                GameHapticPlan.Stop,
                RumbleMapper.map(0, 0, strategy, hasAmplitudeControl = false),
            )
        }
    }

    @Test
    fun splitByCharacterDifferentiatesStrongWeakAndBoth() {
        val strongOnly = RumbleMapper.map(
            strong = 65535,
            weak = 0,
            strategy = RumbleStrategy.SPLIT_BY_CHARACTER,
            hasAmplitudeControl = true,
        )
        assertEquals(GameHapticPlan.Continuous(255), strongOnly)

        val weakOnly = RumbleMapper.map(
            strong = 0,
            weak = 32768,
            strategy = RumbleStrategy.SPLIT_BY_CHARACTER,
            hasAmplitudeControl = true,
        )
        assertEquals(GameHapticPlan.PulsedWaveform(onMs = 18L, offMs = 14L, amplitude = 128), weakOnly)

        val both = RumbleMapper.map(
            strong = 32768,
            weak = 65535,
            strategy = RumbleStrategy.SPLIT_BY_CHARACTER,
            hasAmplitudeControl = true,
        )
        assertEquals(GameHapticPlan.PulsedWaveform(onMs = 40L, offMs = 10L, amplitude = 255), both)
    }

    @Test
    fun combinedAndDominantStrategiesMapExpectedPlans() {
        val combined = RumbleMapper.map(
            strong = 65535,
            weak = 0,
            strategy = RumbleStrategy.COMBINED,
            hasAmplitudeControl = true,
        )
        // 0.7 * 65535 / 65535 * 255 = 178.5 -> 179
        assertEquals(GameHapticPlan.Continuous(179), combined)

        val dominantStrong = RumbleMapper.map(
            strong = 40000,
            weak = 20000,
            strategy = RumbleStrategy.DOMINANT,
            hasAmplitudeControl = true,
        )
        assertEquals(GameHapticPlan.Continuous(156), dominantStrong)

        val dominantWeak = RumbleMapper.map(
            strong = 10000,
            weak = 50000,
            strategy = RumbleStrategy.DOMINANT,
            hasAmplitudeControl = true,
        )
        assertEquals(GameHapticPlan.PulsedWaveform(onMs = 18L, offMs = 14L, amplitude = 195), dominantWeak)
    }

    @Test
    fun noAmplitudeControlPreservesTimingDifferentiationWithDefaultAmplitude() {
        val strong = RumbleMapper.map(
            strong = 40000,
            weak = 0,
            strategy = RumbleStrategy.SPLIT_BY_CHARACTER,
            hasAmplitudeControl = false,
        )
        assertEquals(GameHapticPlan.Continuous(UiHapticCommand.DEFAULT_AMPLITUDE), strong)

        val weak = RumbleMapper.map(
            strong = 0,
            weak = 40000,
            strategy = RumbleStrategy.SPLIT_BY_CHARACTER,
            hasAmplitudeControl = false,
        )
        assertEquals(
            GameHapticPlan.PulsedWaveform(18L, 14L, UiHapticCommand.DEFAULT_AMPLITUDE),
            weak,
        )

        val both = RumbleMapper.map(
            strong = 40000,
            weak = 40000,
            strategy = RumbleStrategy.SPLIT_BY_CHARACTER,
            hasAmplitudeControl = false,
        )
        assertEquals(
            GameHapticPlan.PulsedWaveform(40L, 10L, UiHapticCommand.DEFAULT_AMPLITUDE),
            both,
        )
    }

    @Test
    fun zeroOrNanIntensityMapsToStop() {
        assertEquals(
            GameHapticPlan.Stop,
            RumbleMapper.map(65535, 65535, RumbleStrategy.SPLIT_BY_CHARACTER, true, intensity = 0f),
        )
        assertEquals(
            GameHapticPlan.Stop,
            RumbleMapper.map(65535, 65535, RumbleStrategy.SPLIT_BY_CHARACTER, true, intensity = Float.NaN),
        )
    }
}
