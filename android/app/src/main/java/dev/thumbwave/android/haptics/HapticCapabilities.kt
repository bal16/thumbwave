package dev.thumbwave.android.haptics

import dev.thumbwave.android.net.ClientCapsPayload

/**
 * Bitmask flags for Android VibrationEffect.Composition primitives reported in ClientHello.caps.
 */
object HapticPrimitives {
    const val CLICK: Long = 1L shl 0
    const val TICK: Long = 1L shl 1
    const val QUICK_RISE: Long = 1L shl 2
    const val SLOW_RISE: Long = 1L shl 3
    const val QUICK_FALL: Long = 1L shl 4
    const val THUD: Long = 1L shl 5
    const val SPIN: Long = 1L shl 6
    const val LOW_TICK: Long = 1L shl 7

    const val KNOWN_MASK: Long = 0xFFL
}

data class HapticCapabilities(
    val hasVibrator: Boolean,
    val hasAmplitudeControl: Boolean,
    val primitivesMask: Long,
    val vibratorCount: Int = if (hasVibrator) 1 else 0,
) {
    fun supportsPrimitive(bit: Long): Boolean =
        hasVibrator && (primitivesMask and bit) != 0L

    fun toClientCapsPayload(
        sensors: Long = 0L,
        maxSensorHz: Int = 0,
        androidSdk: Int,
        batteryPercent: Int = 255,
    ): ClientCapsPayload = ClientCapsPayload(
        hasVibrator = hasVibrator,
        hasAmplitudeControl = hasAmplitudeControl,
        primitives = primitivesMask,
        sensors = sensors,
        maxSensorHz = maxSensorHz,
        androidSdk = androidSdk,
        batteryPercent = batteryPercent,
    )

    companion object {
        val NONE = HapticCapabilities(
            hasVibrator = false,
            hasAmplitudeControl = false,
            primitivesMask = 0L,
            vibratorCount = 0,
        )

        fun fromProbe(
            hasVibrator: Boolean,
            hasAmplitudeControl: Boolean,
            primitivesMask: Long,
            vibratorCount: Int = if (hasVibrator) 1 else 0,
        ): HapticCapabilities {
            if (!hasVibrator) return NONE
            return HapticCapabilities(
                hasVibrator = true,
                hasAmplitudeControl = hasAmplitudeControl,
                primitivesMask = primitivesMask and HapticPrimitives.KNOWN_MASK,
                vibratorCount = vibratorCount.coerceAtLeast(1),
            )
        }
    }
}
