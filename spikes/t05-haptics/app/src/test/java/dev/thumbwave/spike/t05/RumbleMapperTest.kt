package dev.thumbwave.spike.t05

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class RumbleMapperTest {

    @Test
    fun zeroMagnitudesAlwaysMapToStop() {
        for (strategy in MappingStrategy.entries) {
            assertEquals(
                HapticPlan.Stop,
                RumbleMapper.map(strong = 0, weak = 0, strategy = strategy, hasAmplitudeControl = true),
            )
            assertEquals(
                HapticPlan.Stop,
                RumbleMapper.map(strong = 0, weak = 0, strategy = strategy, hasAmplitudeControl = false),
            )
        }
    }

    @Test
    fun combinedBlendsStrongAndWeakWith70To30Weight() {
        // 0.7 * 65535 + 0.3 * 0 = 45874.5 -> ~179/255
        val strongOnly = RumbleMapper.map(65535, 0, MappingStrategy.COMBINED, hasAmplitudeControl = true)
        assertEquals(HapticPlan.Continuous(179), strongOnly)

        // 0.7 * 0 + 0.3 * 65535 = 19660.5 -> ~77/255
        val weakOnly = RumbleMapper.map(0, 65535, MappingStrategy.COMBINED, hasAmplitudeControl = true)
        assertEquals(HapticPlan.Continuous(77), weakOnly)

        val bothMax = RumbleMapper.map(65535, 65535, MappingStrategy.COMBINED, hasAmplitudeControl = true)
        assertEquals(HapticPlan.Continuous(255), bothMax)
    }

    @Test
    fun splitByCharacterDifferentiatesStrongWeakAndBoth() {
        val strongOnly = RumbleMapper.map(65535, 0, MappingStrategy.SPLIT_BY_CHARACTER, hasAmplitudeControl = true)
        assertEquals(HapticPlan.Continuous(255), strongOnly)

        val weakOnly = RumbleMapper.map(0, 32768, MappingStrategy.SPLIT_BY_CHARACTER, hasAmplitudeControl = true)
        assertTrue(weakOnly is HapticPlan.PulsedWaveform)
        weakOnly as HapticPlan.PulsedWaveform
        assertEquals(18L, weakOnly.onMs)
        assertEquals(14L, weakOnly.offMs)
        assertEquals(128, weakOnly.amplitude)

        val both = RumbleMapper.map(50000, 30000, MappingStrategy.SPLIT_BY_CHARACTER, hasAmplitudeControl = true)
        assertTrue(both is HapticPlan.PulsedWaveform)
        both as HapticPlan.PulsedWaveform
        assertEquals(40L, both.onMs)
        assertEquals(10L, both.offMs)
    }

    @Test
    fun dominantPicksStrongerMotorProfile() {
        val strongDominant = RumbleMapper.map(50000, 10000, MappingStrategy.DOMINANT, hasAmplitudeControl = true)
        assertTrue(strongDominant is HapticPlan.Continuous)

        val weakDominant = RumbleMapper.map(10000, 50000, MappingStrategy.DOMINANT, hasAmplitudeControl = true)
        assertTrue(weakDominant is HapticPlan.PulsedWaveform)
    }

    @Test
    fun noAmplitudeControlFallsBackToDefaultAmplitude() {
        val fallback = RumbleMapper.map(32768, 0, MappingStrategy.COMBINED, hasAmplitudeControl = false)
        assertEquals(HapticPlan.Continuous(RumbleMapper.DEFAULT_AMPLITUDE), fallback)
    }
}
