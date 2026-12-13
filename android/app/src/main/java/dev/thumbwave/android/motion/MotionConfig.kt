package dev.thumbwave.android.motion

enum class MotionActivationMode {
    ALWAYS_ON,
    HOLD_LT,
    OFF,
}

data class MotionConfig(val enabled: Boolean = false, val targetHz: Int = DEFAULT_HZ) {
    fun clampedTargetHz(): Int = targetHz.coerceIn(MIN_HZ, MAX_HZ)

    companion object {
        const val DEFAULT_HZ = 100
        const val MIN_HZ = 1
        const val MAX_HZ = 200
    }
}

data class MotionSettings(
    val activationMode: MotionActivationMode = MotionActivationMode.ALWAYS_ON,
    val sensitivity: Float = 1.0f,
    val deadzoneRadPerSec: Float = 0.02f,
)
