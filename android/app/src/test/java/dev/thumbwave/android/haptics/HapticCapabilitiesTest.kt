package dev.thumbwave.android.haptics

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class HapticCapabilitiesTest {

    @Test
    fun toClientCapsPayloadPopulatesHapticFieldsAccurately() {
        val all8Mask = (1L shl 0) or (1L shl 1) or (1L shl 2) or (1L shl 3) or
            (1L shl 4) or (1L shl 5) or (1L shl 6) or (1L shl 7)
        val caps = HapticCapabilities.fromProbe(
            hasVibrator = true,
            hasAmplitudeControl = true,
            primitivesMask = all8Mask,
            vibratorCount = 1,
        )

        assertTrue(caps.hasVibrator)
        assertTrue(caps.hasAmplitudeControl)
        assertEquals(0xFFL, caps.primitivesMask)
        assertTrue(caps.supportsPrimitive(HapticPrimitives.CLICK))
        assertTrue(caps.supportsPrimitive(HapticPrimitives.LOW_TICK))

        val payload = caps.toClientCapsPayload(
            sensors = 3L,
            maxSensorHz = 200,
            androidSdk = 35,
            batteryPercent = 85,
        )
        assertTrue(payload.hasVibrator)
        assertTrue(payload.hasAmplitudeControl)
        assertEquals(0xFFL, payload.primitives)
        assertEquals(3L, payload.sensors)
        assertEquals(200, payload.maxSensorHz)
        assertEquals(35, payload.androidSdk)
        assertEquals(85, payload.batteryPercent)
    }

    @Test
    fun noVibratorNormalizesAmplitudeAndPrimitivesToZero() {
        val caps = HapticCapabilities.fromProbe(
            hasVibrator = false,
            hasAmplitudeControl = true,
            primitivesMask = 0xFFL,
            vibratorCount = 2,
        )

        assertFalse(caps.hasVibrator)
        assertFalse(caps.hasAmplitudeControl)
        assertEquals(0L, caps.primitivesMask)
        assertEquals(0, caps.vibratorCount)

        val payload = caps.toClientCapsPayload(androidSdk = 30)
        assertFalse(payload.hasVibrator)
        assertFalse(payload.hasAmplitudeControl)
        assertEquals(0L, payload.primitives)
        assertEquals(255, payload.batteryPercent)
    }

    @Test
    fun primitiveMaskMatchesExpectedBitPositions() {
        assertEquals(1L shl 0, HapticPrimitives.CLICK)
        assertEquals(1L shl 1, HapticPrimitives.TICK)
        assertEquals(1L shl 2, HapticPrimitives.QUICK_RISE)
        assertEquals(1L shl 3, HapticPrimitives.SLOW_RISE)
        assertEquals(1L shl 4, HapticPrimitives.QUICK_FALL)
        assertEquals(1L shl 5, HapticPrimitives.THUD)
        assertEquals(1L shl 6, HapticPrimitives.SPIN)
        assertEquals(1L shl 7, HapticPrimitives.LOW_TICK)
    }
}
