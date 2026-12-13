package dev.thumbwave.android.motion

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class MotionProcessorTest {
    @Test
    fun motionConfigClampsTargetHz() {
        assertEquals(1, MotionConfig(enabled = true, targetHz = 0).clampedTargetHz())
        assertEquals(1, MotionConfig(enabled = true, targetHz = -10).clampedTargetHz())
        assertEquals(100, MotionConfig(enabled = true, targetHz = 100).clampedTargetHz())
        assertEquals(200, MotionConfig(enabled = true, targetHz = 500).clampedTargetHz())
        assertEquals(MotionConfig.DEFAULT_HZ, MotionConfig().targetHz)
    }

    @Test
    fun rejectsNonFiniteFloatsAndNegativeTimestamp() {
        val processor = MotionProcessor()

        assertNull(
            processor.processSample(
                tsUs = -1L,
                accelX = 0f,
                accelY = 0f,
                accelZ = 9.8f,
                gyroX = 0.1f,
                gyroY = 0.2f,
                gyroZ = 0.3f,
                rotation = 0,
                ltPressed = false,
                nowMs = 100L,
            ),
        )
        assertNull(
            processor.processSample(
                tsUs = 1000L,
                accelX = Float.NaN,
                accelY = 0f,
                accelZ = 9.8f,
                gyroX = 0.1f,
                gyroY = 0.2f,
                gyroZ = 0.3f,
                rotation = 0,
                ltPressed = false,
                nowMs = 100L,
            ),
        )
        assertNull(
            processor.processSample(
                tsUs = 1000L,
                accelX = 0f,
                accelY = 0f,
                accelZ = 9.8f,
                gyroX = Float.POSITIVE_INFINITY,
                gyroY = 0.2f,
                gyroZ = 0.3f,
                rotation = 0,
                ltPressed = false,
                nowMs = 100L,
            ),
        )
    }

    @Test
    fun clampsRotationToValidRange() {
        val processor = MotionProcessor()

        val low = processor.processSample(
            tsUs = 1000L,
            accelX = 0f,
            accelY = 0f,
            accelZ = 9.8f,
            gyroX = 0.5f,
            gyroY = 0f,
            gyroZ = 0f,
            rotation = -2,
            ltPressed = false,
            nowMs = 100L,
        )
        val high = processor.processSample(
            tsUs = 2000L,
            accelX = 0f,
            accelY = 0f,
            accelZ = 9.8f,
            gyroX = 0.5f,
            gyroY = 0f,
            gyroZ = 0f,
            rotation = 9,
            ltPressed = false,
            nowMs = 110L,
        )

        assertNotNull(low)
        assertEquals(0.toUByte(), low!!.rotation)
        assertNotNull(high)
        assertEquals(3.toUByte(), high!!.rotation)
    }

    @Test
    fun gatesByActivationMode() {
        val processor = MotionProcessor()

        processor.updateSettings(MotionSettings(activationMode = MotionActivationMode.OFF))
        assertNull(
            processor.processSample(1000L, 0f, 0f, 9.8f, 1f, 0f, 0f, 0, ltPressed = true, nowMs = 100L),
        )

        processor.updateSettings(MotionSettings(activationMode = MotionActivationMode.HOLD_LT))
        assertNull(
            processor.processSample(2000L, 0f, 0f, 9.8f, 1f, 0f, 0f, 0, ltPressed = false, nowMs = 110L),
        )
        assertNotNull(
            processor.processSample(3000L, 0f, 0f, 9.8f, 1f, 0f, 0f, 0, ltPressed = true, nowMs = 120L),
        )

        processor.updateSettings(MotionSettings(activationMode = MotionActivationMode.ALWAYS_ON))
        assertNotNull(
            processor.processSample(4000L, 0f, 0f, 9.8f, 1f, 0f, 0f, 0, ltPressed = false, nowMs = 130L),
        )
    }

    @Test
    fun calibrationAccumulatesBiasAndCancelPreservesPreviousBias() {
        val processor = MotionProcessor(
            MotionSettings(deadzoneRadPerSec = 0f, sensitivity = 1.0f),
        )

        processor.startCalibration(nowMs = 1000L)
        assertTrue(processor.isCalibrating)

        // Samples during calibration window return null
        assertNull(
            processor.processSample(1000L, 0f, 0f, 9.8f, 0.10f, -0.20f, 0.30f, 0, false, nowMs = 1200L),
        )
        assertTrue(processor.isCalibrating)

        // Finalizing sample at >= 1000ms elapsed
        assertNull(
            processor.processSample(2000L, 0f, 0f, 9.8f, 0.30f, -0.40f, 0.50f, 0, false, nowMs = 2000L),
        )
        assertFalse(processor.isCalibrating)

        // Mean bias is (0.20, -0.30, 0.40)
        val after = processor.processSample(
            3000L,
            1f,
            2f,
            9.8f,
            0.50f,
            -0.30f,
            0.40f,
            1,
            false,
            nowMs = 2100L,
        )
        assertNotNull(after)
        assertEquals(0.30f, after!!.gyroX, 1e-5f)
        assertEquals(0.0f, after.gyroY, 1e-5f)
        assertEquals(0.0f, after.gyroZ, 1e-5f)
        assertEquals(1f, after.accelX, 1e-5f)
        assertEquals(2f, after.accelY, 1e-5f)
        assertEquals(9.8f, after.accelZ, 1e-5f)
        assertEquals(3000UL, after.tsUs)

        // Start a second calibration and cancel it; previous bias must remain intact
        processor.startCalibration(nowMs = 3000L)
        assertTrue(processor.isCalibrating)
        assertNull(
            processor.processSample(4000L, 0f, 0f, 9.8f, 9.0f, 9.0f, 9.0f, 0, false, nowMs = 3100L),
        )
        processor.cancelCalibration()
        assertFalse(processor.isCalibrating)

        val preserved = processor.processSample(
            5000L,
            0f,
            0f,
            9.8f,
            0.50f,
            -0.30f,
            0.40f,
            0,
            false,
            nowMs = 3200L,
        )
        assertNotNull(preserved)
        assertEquals(0.30f, preserved!!.gyroX, 1e-5f)
        assertEquals(0.0f, preserved.gyroY, 1e-5f)
        assertEquals(0.0f, preserved.gyroZ, 1e-5f)
    }

    @Test
    fun calibrationRequiresAtLeastOneSampleBeforeCompleting() {
        val processor = MotionProcessor()
        processor.startCalibration(nowMs = 1000L)

        // First sample arrives after duration already elapsed -> counts as the 1st sample and completes
        assertNull(
            processor.processSample(1000L, 0f, 0f, 9.8f, 0.5f, 0f, 0f, 0, false, nowMs = 2500L),
        )
        assertFalse(processor.isCalibrating)

        val next = processor.processSample(2000L, 0f, 0f, 9.8f, 0.5f, 0f, 0f, 0, false, nowMs = 2600L)
        assertNotNull(next)
        assertEquals(0.0f, next!!.gyroX, 1e-5f)
    }

    @Test
    fun appliesDeadzoneAndSensitivity() {
        val processor = MotionProcessor(
            MotionSettings(
                activationMode = MotionActivationMode.ALWAYS_ON,
                sensitivity = 2.0f,
                deadzoneRadPerSec = 0.05f,
            ),
        )

        val msg = processor.processSample(
            tsUs = 1000L,
            accelX = 0f,
            accelY = 0f,
            accelZ = 9.8f,
            gyroX = 0.04f,
            gyroY = -0.04f,
            gyroZ = 0.10f,
            rotation = 0,
            ltPressed = false,
            nowMs = 100L,
        )
        assertNotNull(msg)
        assertEquals(0.0f, msg!!.gyroX, 1e-5f)
        assertEquals(0.0f, msg.gyroY, 1e-5f)
        assertEquals(0.20f, msg.gyroZ, 1e-5f)

        // Invalid sensitivity falls back to 1.0f
        processor.updateSettings(
            MotionSettings(
                activationMode = MotionActivationMode.ALWAYS_ON,
                sensitivity = -1.0f,
                deadzoneRadPerSec = 0.0f,
            ),
        )
        val fallback = processor.processSample(
            tsUs = 2000L,
            accelX = 0f,
            accelY = 0f,
            accelZ = 9.8f,
            gyroX = 0.25f,
            gyroY = 0f,
            gyroZ = 0f,
            rotation = 0,
            ltPressed = false,
            nowMs = 110L,
        )
        assertNotNull(fallback)
        assertEquals(0.25f, fallback!!.gyroX, 1e-5f)
    }

    @Test
    fun setGyroBiasAndCalibrationCallbackPersistAndSubtractBias() {
        var callbackBias: Triple<Float, Float, Float>? = null
        val processor = MotionProcessor(
            initialSettings = MotionSettings(deadzoneRadPerSec = 0f),
            onCalibrationComplete = { x, y, z -> callbackBias = Triple(x, y, z) },
        )

        processor.setGyroBias(0.10f, -0.05f, 0.02f)
        val restored = processor.processSample(1000L, 0f, 0f, 9.8f, 0.25f, -0.05f, 0.02f, 0, false, 100L)
        assertNotNull(restored)
        assertEquals(0.15f, restored!!.gyroX, 1e-5f)
        assertEquals(0.0f, restored.gyroY, 1e-5f)
        assertEquals(0.0f, restored.gyroZ, 1e-5f)

        processor.startCalibration(nowMs = 1000L)
        assertNull(processor.processSample(2000L, 0f, 0f, 9.8f, 0.30f, 0.10f, -0.20f, 0, false, 1200L))
        assertNull(processor.processSample(3000L, 0f, 0f, 9.8f, 0.50f, 0.30f, -0.40f, 0, false, 2000L))
        assertNotNull(callbackBias)
        assertEquals(0.40f, callbackBias!!.first, 1e-5f)
        assertEquals(0.20f, callbackBias!!.second, 1e-5f)
        assertEquals(-0.30f, callbackBias!!.third, 1e-5f)
    }
}
