package dev.thumbwave.android.input

import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.atan2
import kotlin.math.hypot
import kotlin.math.roundToInt

/**
 * Pure-Kotlin single-surface multitouch mapper tracking independent controls by pointerId.
 *
 * Once a pointer binds to a control on pointer-down, subsequent moves only update that bound
 * control (preventing cross-control hijacking). Calling [onCancel] clears all bindings back to
 * [ControllerSnapshot.NEUTRAL].
 */
class ControllerInputMapper {

    private sealed interface Binding {
        data object LeftStick : Binding
        data object RightStick : Binding
        data class Dpad(var bits: UInt) : Binding
        data class Button(val bit: UInt) : Binding
        data class Trigger(val side: TriggerSide) : Binding
        data class Touchpad(val slot: Int) : Binding
    }

    private val bindings = LinkedHashMap<Long, Binding>()
    private var leftStickPointerId: Long? = null
    private var rightStickPointerId: Long? = null
    private var leftStickX = 0f
    private var leftStickY = 0f
    private var rightStickX = 0f
    private var rightStickY = 0f
    private val touchSlotPointerIds = arrayOfNulls<Long>(2)
    private val touchSlots = arrayOf(TouchpadPoint.INACTIVE, TouchpadPoint.INACTIVE)
    private var nextTouchTrackingId = 0

    fun onPointerDown(id: Long, x: Float, y: Float, layout: ControllerLayout): ControllerSnapshot {
        // Release any stale binding if the platform reuses a pointerId without an intervening up.
        if (bindings.containsKey(id)) {
            onPointerUp(id)
        }

        // 1. Triggers (LT / RT)
        for (i in layout.triggers.indices) {
            val trigger = layout.triggers[i]
            if (hitRect(x, y, trigger.cx, trigger.cy, trigger.halfWidth * HIT_SLOP, trigger.halfHeight * HIT_SLOP)) {
                bindings[id] = Binding.Trigger(trigger.side)
                return snapshot()
            }
        }

        // 2. Buttons (A/B/X/Y, LB/RB, Back/Start/Guide, L3/R3)
        for (i in layout.buttons.indices) {
            val btn = layout.buttons[i]
            val hit = when (btn.shape) {
                ButtonShape.CIRCLE -> hypot(x - btn.cx, y - btn.cy) <= btn.halfWidth * HIT_SLOP
                ButtonShape.PILL -> hitRect(x, y, btn.cx, btn.cy, btn.halfWidth * HIT_SLOP, btn.halfHeight * HIT_SLOP)
            }
            if (hit) {
                bindings[id] = Binding.Button(btn.bit)
                return snapshot()
            }
        }

        // 3. DualSense touchpad (hit-tested before D-pad / sticks; max 2 simultaneous fingers)
        val tp = layout.touchpad
        if (tp != null && x in tp.left..tp.right && y in tp.top..tp.bottom) {
            val slot = when {
                touchSlotPointerIds[0] == null -> 0
                touchSlotPointerIds[1] == null -> 1
                else -> -1
            }
            if (slot >= 0) {
                val tid = (nextTouchTrackingId and 0x7f).toUByte()
                nextTouchTrackingId = (nextTouchTrackingId + 1) and 0x7f
                touchSlotPointerIds[slot] = id
                bindings[id] = Binding.Touchpad(slot)
                updateTouchpad(slot, tid, x, y, tp)
            }
            return snapshot()
        }

        // 4. D-pad
        val dpad = layout.dpad
        if (dpad.radius > 0f && hypot(x - dpad.cx, y - dpad.cy) <= dpad.radius * DPAD_HIT_SLOP) {
            bindings[id] = Binding.Dpad(resolveDpadBits(x, y, dpad))
            return snapshot()
        }

        // 4. Left thumbstick
        val ls = layout.leftStick
        if (leftStickPointerId == null &&
            ls.radius > 0f &&
            hypot(x - ls.cx, y - ls.cy) <= ls.radius * STICK_HIT_SLOP
        ) {
            leftStickPointerId = id
            bindings[id] = Binding.LeftStick
            updateLeftStick(x, y, ls)
            return snapshot()
        }

        // 5. Right thumbstick
        val rs = layout.rightStick
        if (rightStickPointerId == null &&
            rs.radius > 0f &&
            hypot(x - rs.cx, y - rs.cy) <= rs.radius * STICK_HIT_SLOP
        ) {
            rightStickPointerId = id
            bindings[id] = Binding.RightStick
            updateRightStick(x, y, rs)
            return snapshot()
        }

        return snapshot()
    }

    fun onPointerMove(id: Long, x: Float, y: Float, layout: ControllerLayout): ControllerSnapshot {
        when (val binding = bindings[id]) {
            Binding.LeftStick -> updateLeftStick(x, y, layout.leftStick)
            Binding.RightStick -> updateRightStick(x, y, layout.rightStick)
            is Binding.Dpad -> binding.bits = resolveDpadBits(x, y, layout.dpad)
            is Binding.Touchpad -> {
                val tp = layout.touchpad
                if (tp != null) {
                    updateTouchpad(binding.slot, touchSlots[binding.slot].trackingId, x, y, tp)
                }
            }
            is Binding.Button, is Binding.Trigger, null -> Unit
        }
        return snapshot()
    }

    fun onPointerUp(id: Long): ControllerSnapshot {
        val removed = bindings.remove(id)
        if (removed === Binding.LeftStick || leftStickPointerId == id) {
            leftStickPointerId = null
            leftStickX = 0f
            leftStickY = 0f
        }
        if (removed === Binding.RightStick || rightStickPointerId == id) {
            rightStickPointerId = null
            rightStickX = 0f
            rightStickY = 0f
        }
        if (removed is Binding.Touchpad) {
            touchSlotPointerIds[removed.slot] = null
            touchSlots[removed.slot] = TouchpadPoint.INACTIVE
        }
        return snapshot()
    }

    fun onCancel(): ControllerSnapshot {
        bindings.clear()
        leftStickPointerId = null
        rightStickPointerId = null
        leftStickX = 0f
        leftStickY = 0f
        rightStickX = 0f
        rightStickY = 0f
        touchSlotPointerIds[0] = null
        touchSlotPointerIds[1] = null
        touchSlots[0] = TouchpadPoint.INACTIVE
        touchSlots[1] = TouchpadPoint.INACTIVE
        return ControllerSnapshot.NEUTRAL
    }

    private fun updateTouchpad(slot: Int, trackingId: UByte, x: Float, y: Float, tp: TouchpadZone) {
        val w = (tp.right - tp.left).coerceAtLeast(1f)
        val h = (tp.bottom - tp.top).coerceAtLeast(1f)
        val normX = ((x - tp.left) / w).coerceIn(0f, 1f)
        val normY = ((y - tp.top) / h).coerceIn(0f, 1f)
        touchSlots[slot] = TouchpadPoint(
            active = true,
            trackingId = trackingId,
            x = (normX * MAX_TOUCHPAD_X).roundToInt().coerceIn(0, MAX_TOUCHPAD_X).toUShort(),
            y = (normY * MAX_TOUCHPAD_Y).roundToInt().coerceIn(0, MAX_TOUCHPAD_Y).toUShort(),
        )
    }

    private fun updateLeftStick(x: Float, y: Float, zone: StickZone) {
        if (zone.radius <= 0f) {
            leftStickX = 0f
            leftStickY = 0f
            return
        }
        val dx = (x - zone.cx) / zone.radius
        val dy = (y - zone.cy) / zone.radius
        val mag = hypot(dx, dy)
        if (mag > 1f) {
            leftStickX = dx / mag
            leftStickY = dy / mag
        } else {
            leftStickX = dx
            leftStickY = dy
        }
    }

    private fun updateRightStick(x: Float, y: Float, zone: StickZone) {
        if (zone.radius <= 0f) {
            rightStickX = 0f
            rightStickY = 0f
            return
        }
        val dx = (x - zone.cx) / zone.radius
        val dy = (y - zone.cy) / zone.radius
        val mag = hypot(dx, dy)
        if (mag > 1f) {
            rightStickX = dx / mag
            rightStickY = dy / mag
        } else {
            rightStickX = dx
            rightStickY = dy
        }
    }

    private fun resolveDpadBits(x: Float, y: Float, dpad: DpadZone): UInt {
        if (dpad.radius <= 0f) return 0u
        val dx = (x - dpad.cx) / dpad.radius
        val dy = (y - dpad.cy) / dpad.radius
        if (hypot(dx, dy) < DPAD_DEADZONE) return 0u

        val angleDeg = atan2(dy.toDouble(), dx.toDouble()) * (180.0 / PI)
        var bits = 0u
        if (abs(angleDeg) <= 67.5) bits = bits or ControllerButtons.DPAD_RIGHT
        if (abs(angleDeg) >= 112.5) bits = bits or ControllerButtons.DPAD_LEFT
        if (angleDeg in 22.5..157.5) bits = bits or ControllerButtons.DPAD_DOWN
        if (angleDeg in -157.5..-22.5) bits = bits or ControllerButtons.DPAD_UP
        return bits
    }

    private fun hitRect(x: Float, y: Float, cx: Float, cy: Float, halfW: Float, halfH: Float): Boolean =
        abs(x - cx) <= halfW && abs(y - cy) <= halfH

    private fun snapshot(): ControllerSnapshot {
        var mask = 0u
        var lt: UByte = 0u
        var rt: UByte = 0u
        for (binding in bindings.values) {
            when (binding) {
                is Binding.Button -> mask = mask or binding.bit
                is Binding.Dpad -> mask = mask or binding.bits
                is Binding.Trigger -> when (binding.side) {
                    TriggerSide.LEFT -> lt = 255u
                    TriggerSide.RIGHT -> rt = 255u
                }
                Binding.LeftStick, Binding.RightStick, is Binding.Touchpad -> Unit
            }
        }
        return ControllerSnapshot(
            buttons = mask,
            lx = scaleAxis(leftStickX),
            ly = scaleAxis(leftStickY),
            rx = scaleAxis(rightStickX),
            ry = scaleAxis(rightStickY),
            lt = lt,
            rt = rt,
            leftStickNormX = leftStickX,
            leftStickNormY = leftStickY,
            rightStickNormX = rightStickX,
            rightStickNormY = rightStickY,
            activePointerCount = bindings.size,
            touch0 = touchSlots[0],
            touch1 = touchSlots[1],
        )
    }

    private fun scaleAxis(norm: Float): Short = (norm * Short.MAX_VALUE).roundToInt().coerceIn(-32768, 32767).toShort()

    companion object {
        private const val HIT_SLOP = 1.15f
        private const val DPAD_HIT_SLOP = 1.25f
        private const val STICK_HIT_SLOP = 1.35f
        private const val DPAD_DEADZONE = 0.22f
        private const val MAX_TOUCHPAD_X = 1919
        private const val MAX_TOUCHPAD_Y = 1079
    }
}
