package dev.thumbwave.android.haptics

import dev.thumbwave.android.input.ControllerButtons
import dev.thumbwave.android.input.ControllerSnapshot
import kotlin.math.roundToInt

enum class UiHapticStyle {
    CLICK,
    TICK,
}

sealed interface UiHapticCommand {
    data class Primitive(val primitiveBit: Long, val scale: Float) : UiHapticCommand
    data class OneShot(val durationMs: Long, val amplitude: Int) : UiHapticCommand

    companion object {
        /** Mirrors android.os.VibrationEffect.DEFAULT_AMPLITUDE without Android SDK dependency. */
        const val DEFAULT_AMPLITUDE: Int = -1
    }
}

interface HapticDriver {
    fun play(command: UiHapticCommand)
    fun cancel()
}

/**
 * Local, network-independent UI Haptics engine for on-screen button presses.
 *
 * Selects the best available haptic effect based on [HapticCapabilities]:
 * composition primitive (CLICK/TICK) -> amplitude-scaled OneShot -> DEFAULT_AMPLITUDE OneShot.
 */
class UiHapticsEngine(
    private val capabilities: HapticCapabilities,
    private val driver: HapticDriver,
    enabled: Boolean = true,
    intensity: Float = 1.0f,
) {
    @Volatile
    private var enabled: Boolean = enabled

    @Volatile
    private var intensity: Float = sanitizeIntensity(intensity)

    @Volatile
    private var foreground: Boolean = true

    fun setForeground(active: Boolean) {
        foreground = active
    }

    fun setEnabled(enabled: Boolean) {
        this.enabled = enabled
    }

    fun setIntensity(intensity: Float) {
        this.intensity = sanitizeIntensity(intensity)
    }

    fun resolveStyle(prev: ControllerSnapshot, next: ControllerSnapshot): UiHapticStyle? {
        val newlyPressedButtons = next.buttons and prev.buttons.inv()
        val triggerPressed = (next.lt > 0u && prev.lt == 0u.toUByte()) ||
            (next.rt > 0u && prev.rt == 0u.toUByte())
        if (newlyPressedButtons == 0u && !triggerPressed) return null

        val hasClickControl = triggerPressed || (newlyPressedButtons and LIGHT_TICK_MASK.inv()) != 0u
        return if (hasClickControl) UiHapticStyle.CLICK else UiHapticStyle.TICK
    }

    fun onControllerSnapshot(prev: ControllerSnapshot, next: ControllerSnapshot) {
        val style = resolveStyle(prev, next) ?: return
        trigger(style)
    }

    fun trigger(style: UiHapticStyle): Boolean {
        if (!capabilities.hasVibrator || !enabled || !foreground) return false
        val scale = intensity
        if (!(scale > 0f)) return false
        driver.play(buildCommand(style, scale))
        return true
    }

    /** Diagnostics bench click: bypasses the enabled/intensity settings gates at full scale. */
    fun playTestClick(): Boolean {
        if (!capabilities.hasVibrator || !foreground) return false
        driver.play(buildCommand(UiHapticStyle.CLICK, 1.0f))
        return true
    }

    fun cancel() {
        driver.cancel()
    }

    private fun buildCommand(style: UiHapticStyle, intensity: Float): UiHapticCommand {
        val preferred = when (style) {
            UiHapticStyle.CLICK -> HapticPrimitives.CLICK
            UiHapticStyle.TICK -> HapticPrimitives.TICK
        }
        val fallback = when (style) {
            UiHapticStyle.CLICK -> HapticPrimitives.TICK
            UiHapticStyle.TICK -> HapticPrimitives.CLICK
        }
        val baseScale = when (style) {
            UiHapticStyle.CLICK -> 1.0f
            UiHapticStyle.TICK -> 0.85f
        }

        if (capabilities.supportsPrimitive(preferred)) {
            return UiHapticCommand.Primitive(preferred, (baseScale * intensity).coerceIn(0.05f, 1.0f))
        }
        if (capabilities.supportsPrimitive(fallback)) {
            return UiHapticCommand.Primitive(fallback, (baseScale * intensity).coerceIn(0.05f, 1.0f))
        }

        val durationMs = when (style) {
            UiHapticStyle.CLICK -> CLICK_DURATION_MS
            UiHapticStyle.TICK -> TICK_DURATION_MS
        }
        val amplitude = if (capabilities.hasAmplitudeControl) {
            val baseAmp = when (style) {
                UiHapticStyle.CLICK -> CLICK_AMPLITUDE
                UiHapticStyle.TICK -> TICK_AMPLITUDE
            }
            (baseAmp * intensity).roundToInt().coerceIn(1, 255)
        } else {
            UiHapticCommand.DEFAULT_AMPLITUDE
        }
        return UiHapticCommand.OneShot(durationMs = durationMs, amplitude = amplitude)
    }

    companion object {
        private val LIGHT_TICK_MASK: UInt =
            ControllerButtons.DPAD_UP or
                ControllerButtons.DPAD_DOWN or
                ControllerButtons.DPAD_LEFT or
                ControllerButtons.DPAD_RIGHT or
                ControllerButtons.BACK or
                ControllerButtons.START or
                ControllerButtons.GUIDE

        private const val CLICK_DURATION_MS = 15L
        private const val TICK_DURATION_MS = 10L
        private const val CLICK_AMPLITUDE = 180
        private const val TICK_AMPLITUDE = 120

        private fun sanitizeIntensity(value: Float): Float = if (value.isNaN()) 0f else value.coerceIn(0f, 1f)
    }
}
