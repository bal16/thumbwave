package dev.thumbwave.android.motion

import dev.thumbwave.android.net.UdpMessage
import kotlin.math.abs

class MotionProcessor(
    initialSettings: MotionSettings = MotionSettings(),
    private val onCalibrationComplete: ((Float, Float, Float) -> Unit)? = null,
) {
    @Volatile
    private var settings: MotionSettings = initialSettings

    private var calibrating: Boolean = false
    private var calibrationStartMs: Long = 0L
    private var sumX: Double = 0.0
    private var sumY: Double = 0.0
    private var sumZ: Double = 0.0
    private var sampleCount: Int = 0

    private var biasX: Float = 0f
    private var biasY: Float = 0f
    private var biasZ: Float = 0f

    val isCalibrating: Boolean
        @Synchronized get() = calibrating

    @Synchronized
    fun updateSettings(newSettings: MotionSettings) {
        settings = newSettings
    }

    @Synchronized
    fun setGyroBias(x: Float, y: Float, z: Float) {
        if (!x.isFinite() || !y.isFinite() || !z.isFinite()) return
        biasX = x
        biasY = y
        biasZ = z
    }

    @Synchronized
    fun startCalibration(nowMs: Long) {
        calibrating = true
        calibrationStartMs = nowMs
        sumX = 0.0
        sumY = 0.0
        sumZ = 0.0
        sampleCount = 0
    }

    @Synchronized
    fun cancelCalibration() {
        calibrating = false
        sumX = 0.0
        sumY = 0.0
        sumZ = 0.0
        sampleCount = 0
    }

    @Synchronized
    fun processSample(
        tsUs: Long,
        accelX: Float,
        accelY: Float,
        accelZ: Float,
        gyroX: Float,
        gyroY: Float,
        gyroZ: Float,
        rotation: Int,
        ltPressed: Boolean,
        nowMs: Long,
    ): UdpMessage.Motion? {
        if (tsUs < 0L) return null
        if (!accelX.isFinite() || !accelY.isFinite() || !accelZ.isFinite()) return null
        if (!gyroX.isFinite() || !gyroY.isFinite() || !gyroZ.isFinite()) return null

        if (calibrating) {
            sumX += gyroX
            sumY += gyroY
            sumZ += gyroZ
            sampleCount += 1
            if (nowMs - calibrationStartMs >= CALIBRATION_DURATION_MS && sampleCount > 0) {
                biasX = (sumX / sampleCount).toFloat()
                biasY = (sumY / sampleCount).toFloat()
                biasZ = (sumZ / sampleCount).toFloat()
                calibrating = false
                onCalibrationComplete?.invoke(biasX, biasY, biasZ)
            }
            return null
        }

        val currentSettings = settings
        when (currentSettings.activationMode) {
            MotionActivationMode.OFF -> return null
            MotionActivationMode.HOLD_LT -> if (!ltPressed) return null
            MotionActivationMode.ALWAYS_ON -> Unit
        }

        val deadzone = currentSettings.deadzoneRadPerSec.takeIf { it.isFinite() && it >= 0f } ?: 0f
        val sensitivity = currentSettings.sensitivity.takeIf { it.isFinite() && it >= 0f } ?: 1.0f

        val outGx = applyDeadzoneAndScale(gyroX - biasX, deadzone, sensitivity)
        val outGy = applyDeadzoneAndScale(gyroY - biasY, deadzone, sensitivity)
        val outGz = applyDeadzoneAndScale(gyroZ - biasZ, deadzone, sensitivity)
        val rotUByte = rotation.coerceIn(0, 3).toUByte()

        return UdpMessage.Motion(
            tsUs = tsUs.toULong(),
            accelX = accelX,
            accelY = accelY,
            accelZ = accelZ,
            gyroX = outGx,
            gyroY = outGy,
            gyroZ = outGz,
            rotation = rotUByte,
        )
    }

    private fun applyDeadzoneAndScale(value: Float, deadzone: Float, sensitivity: Float): Float {
        if (abs(value) < deadzone) return 0f
        return value * sensitivity
    }

    companion object {
        const val CALIBRATION_DURATION_MS = 1_000L
    }
}
