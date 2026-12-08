package dev.thumbwave.android.haptics

import android.content.Context
import android.os.Build
import android.os.VibrationAttributes
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager

/**
 * Android platform adapter for startup haptic capability probing and local UI haptic playback.
 *
 * Uses [VibratorManager] on API 31+ (with [Vibrator] fallback on API 30) and
 * [VibrationAttributes.USAGE_TOUCH] on API 33+.
 */
object AndroidHapticPlatform {

    fun probe(context: Context): Pair<Vibrator?, HapticCapabilities> {
        val vibrator: Vibrator?
        val vibratorCount: Int
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            val vm = context.getSystemService(Context.VIBRATOR_MANAGER_SERVICE) as? VibratorManager
            vibrator = vm?.defaultVibrator
            vibratorCount = vm?.vibratorIds?.size ?: 0
        } else {
            @Suppress("DEPRECATION")
            vibrator = context.getSystemService(Context.VIBRATOR_SERVICE) as? Vibrator
            vibratorCount = if (vibrator?.hasVibrator() == true) 1 else 0
        }

        if (vibrator == null || !vibrator.hasVibrator()) {
            return null to HapticCapabilities.NONE
        }

        var mask = 0L
        val api30Flags = vibrator.arePrimitivesSupported(
            VibrationEffect.Composition.PRIMITIVE_CLICK,
            VibrationEffect.Composition.PRIMITIVE_TICK,
            VibrationEffect.Composition.PRIMITIVE_QUICK_RISE,
            VibrationEffect.Composition.PRIMITIVE_SLOW_RISE,
            VibrationEffect.Composition.PRIMITIVE_QUICK_FALL,
        )
        if (api30Flags.getOrElse(0) { false }) mask = mask or HapticPrimitives.CLICK
        if (api30Flags.getOrElse(1) { false }) mask = mask or HapticPrimitives.TICK
        if (api30Flags.getOrElse(2) { false }) mask = mask or HapticPrimitives.QUICK_RISE
        if (api30Flags.getOrElse(3) { false }) mask = mask or HapticPrimitives.SLOW_RISE
        if (api30Flags.getOrElse(4) { false }) mask = mask or HapticPrimitives.QUICK_FALL

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            val api31Flags = vibrator.arePrimitivesSupported(
                VibrationEffect.Composition.PRIMITIVE_THUD,
                VibrationEffect.Composition.PRIMITIVE_SPIN,
                VibrationEffect.Composition.PRIMITIVE_LOW_TICK,
            )
            if (api31Flags.getOrElse(0) { false }) mask = mask or HapticPrimitives.THUD
            if (api31Flags.getOrElse(1) { false }) mask = mask or HapticPrimitives.SPIN
            if (api31Flags.getOrElse(2) { false }) mask = mask or HapticPrimitives.LOW_TICK
        }

        val caps = HapticCapabilities.fromProbe(
            hasVibrator = true,
            hasAmplitudeControl = vibrator.hasAmplitudeControl(),
            primitivesMask = mask,
            vibratorCount = vibratorCount,
        )
        return vibrator to caps
    }
}

class AndroidUiHapticDriver(
    private val vibrator: Vibrator?,
) : HapticDriver {

    private val touchAttributes: VibrationAttributes? =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            VibrationAttributes.Builder()
                .setUsage(VibrationAttributes.USAGE_TOUCH)
                .build()
        } else {
            null
        }

    override fun play(command: UiHapticCommand) {
        val vib = vibrator ?: return
        val effect = when (command) {
            is UiHapticCommand.Primitive -> {
                val primitiveId = toAndroidPrimitiveId(command.primitiveBit) ?: return
                VibrationEffect.startComposition()
                    .addPrimitive(primitiveId, command.scale)
                    .compose()
            }
            is UiHapticCommand.OneShot -> {
                val amp = if (command.amplitude == UiHapticCommand.DEFAULT_AMPLITUDE) {
                    VibrationEffect.DEFAULT_AMPLITUDE
                } else {
                    command.amplitude.coerceIn(1, 255)
                }
                VibrationEffect.createOneShot(command.durationMs, amp)
            }
        }

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU && touchAttributes != null) {
            vib.vibrate(effect, touchAttributes)
        } else {
            @Suppress("DEPRECATION")
            vib.vibrate(effect)
        }
    }

    override fun cancel() {
        vibrator?.cancel()
    }

    private fun toAndroidPrimitiveId(bit: Long): Int? = when (bit) {
        HapticPrimitives.CLICK -> VibrationEffect.Composition.PRIMITIVE_CLICK
        HapticPrimitives.TICK -> VibrationEffect.Composition.PRIMITIVE_TICK
        HapticPrimitives.QUICK_RISE -> VibrationEffect.Composition.PRIMITIVE_QUICK_RISE
        HapticPrimitives.SLOW_RISE -> VibrationEffect.Composition.PRIMITIVE_SLOW_RISE
        HapticPrimitives.QUICK_FALL -> VibrationEffect.Composition.PRIMITIVE_QUICK_FALL
        HapticPrimitives.THUD -> if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            VibrationEffect.Composition.PRIMITIVE_THUD
        } else {
            null
        }
        HapticPrimitives.SPIN -> if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            VibrationEffect.Composition.PRIMITIVE_SPIN
        } else {
            null
        }
        HapticPrimitives.LOW_TICK -> if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            VibrationEffect.Composition.PRIMITIVE_LOW_TICK
        } else {
            null
        }
        else -> null
    }
}

class AndroidGameHapticDriver(
    private val vibrator: Vibrator?,
) : GameHapticDriver {

    private val gameAttributes: VibrationAttributes? =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            VibrationAttributes.Builder()
                .setUsage(VibrationAttributes.USAGE_HARDWARE_FEEDBACK)
                .build()
        } else {
            null
        }

    override fun apply(plan: GameHapticPlan) {
        val vib = vibrator ?: return
        val effect = when (plan) {
            GameHapticPlan.Stop -> {
                vib.cancel()
                return
            }
            is GameHapticPlan.Continuous -> {
                val amp = toAndroidAmplitude(plan.amplitude)
                VibrationEffect.createWaveform(
                    longArrayOf(0L, CONTINUOUS_SEGMENT_MS),
                    intArrayOf(0, amp),
                    0,
                )
            }
            is GameHapticPlan.PulsedWaveform -> {
                val amp = toAndroidAmplitude(plan.amplitude)
                VibrationEffect.createWaveform(
                    longArrayOf(0L, plan.onMs, plan.offMs),
                    intArrayOf(0, amp, 0),
                    0,
                )
            }
        }

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU && gameAttributes != null) {
            vib.vibrate(effect, gameAttributes)
        } else {
            @Suppress("DEPRECATION")
            vib.vibrate(effect)
        }
    }

    override fun cancel() {
        vibrator?.cancel()
    }

    private fun toAndroidAmplitude(amplitude: Int): Int =
        if (amplitude == UiHapticCommand.DEFAULT_AMPLITUDE) {
            VibrationEffect.DEFAULT_AMPLITUDE
        } else {
            amplitude.coerceIn(1, 255)
        }

    companion object {
        private const val CONTINUOUS_SEGMENT_MS = 4_000L
    }
}
