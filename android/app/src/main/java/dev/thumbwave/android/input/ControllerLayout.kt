package dev.thumbwave.android.input

import kotlin.math.min

enum class TriggerSide { LEFT, RIGHT }

enum class ButtonShape { CIRCLE, PILL }

data class SafeInsets(val left: Float = 0f, val top: Float = 0f, val right: Float = 0f, val bottom: Float = 0f) {
    companion object {
        val ZERO = SafeInsets()
    }
}

data class StickZone(val cx: Float, val cy: Float, val radius: Float)

data class DpadZone(val cx: Float, val cy: Float, val radius: Float)

data class ButtonZone(
    val bit: UInt,
    val label: String,
    val cx: Float,
    val cy: Float,
    val halfWidth: Float,
    val halfHeight: Float,
    val shape: ButtonShape,
)

data class TriggerZone(
    val side: TriggerSide,
    val label: String,
    val cx: Float,
    val cy: Float,
    val halfWidth: Float,
    val halfHeight: Float,
)

data class TouchpadZone(val left: Float, val top: Float, val right: Float, val bottom: Float)

data class ControllerLayout(
    val width: Float,
    val height: Float,
    val leftStick: StickZone,
    val rightStick: StickZone,
    val dpad: DpadZone,
    val triggers: List<TriggerZone>,
    val buttons: List<ButtonZone>,
    val touchpad: TouchpadZone? = null,
) {
    companion object {
        val EMPTY = ControllerLayout(
            width = 0f,
            height = 0f,
            leftStick = StickZone(0f, 0f, 0f),
            rightStick = StickZone(0f, 0f, 0f),
            dpad = DpadZone(0f, 0f, 0f),
            triggers = emptyList(),
            buttons = emptyList(),
        )
    }
}

object ControllerLayoutBuilder {
    const val MODE_DUALSENSE = "dualsense"

    fun build(
        width: Float,
        height: Float,
        insets: SafeInsets = SafeInsets.ZERO,
        activeMode: String = "generic",
    ): ControllerLayout {
        val safeW = (width - insets.left - insets.right).coerceAtLeast(0f)
        val safeH = (height - insets.top - insets.bottom).coerceAtLeast(0f)
        if (safeW <= 0f || safeH <= 0f) {
            return ControllerLayout.EMPTY
        }

        val left = insets.left
        val top = insets.top

        // Top shoulder row: LT, LB on left; RB, RT on right.
        val shoulderY = top + safeH * 0.11f
        val shoulderHalfW = min(safeW * 0.062f, safeH * 0.14f)
        val shoulderHalfH = safeH * 0.068f

        val triggers = listOf(
            TriggerZone(
                side = TriggerSide.LEFT,
                label = "LT",
                cx = left + safeW * 0.10f,
                cy = shoulderY,
                halfWidth = shoulderHalfW,
                halfHeight = shoulderHalfH,
            ),
            TriggerZone(
                side = TriggerSide.RIGHT,
                label = "RT",
                cx = left + safeW * 0.90f,
                cy = shoulderY,
                halfWidth = shoulderHalfW,
                halfHeight = shoulderHalfH,
            ),
        )

        // Center system row: Back, Guide, Start (aligned with shoulder row).
        val sysY = shoulderY
        val sysHalfW = min(safeW * 0.048f, safeH * 0.115f)
        val sysHalfH = safeH * 0.056f

        // Left thumbstick & D-pad.
        val leftStickR = min(safeH * 0.195f, safeW * 0.105f)
        val leftStick = StickZone(
            cx = left + safeW * 0.15f,
            cy = top + safeH * 0.48f,
            radius = leftStickR,
        )
        val dpadR = min(safeH * 0.145f, safeW * 0.082f)
        val dpad = DpadZone(
            cx = left + safeW * 0.33f,
            cy = top + safeH * 0.72f,
            radius = dpadR,
        )

        // Right thumbstick & face button diamond (A/B/X/Y).
        val rightStickR = min(safeH * 0.175f, safeW * 0.095f)
        val rightStick = StickZone(
            cx = left + safeW * 0.67f,
            cy = top + safeH * 0.72f,
            radius = rightStickR,
        )

        val faceR = min(safeH * 0.080f, safeW * 0.044f)
        val faceSpread = faceR * 2.15f
        val faceCx = left + safeW * 0.85f
        val faceCy = top + safeH * 0.48f

        // Bottom-center stick click pills (L3 / R3).
        val clickY = top + safeH * 0.89f
        val clickHalfW = min(safeW * 0.042f, safeH * 0.095f)
        val clickHalfH = safeH * 0.056f

        val buttons = mutableListOf(
            ButtonZone(ControllerButtons.A, "A", faceCx, faceCy + faceSpread, faceR, faceR, ButtonShape.CIRCLE),
            ButtonZone(ControllerButtons.B, "B", faceCx + faceSpread, faceCy, faceR, faceR, ButtonShape.CIRCLE),
            ButtonZone(ControllerButtons.X, "X", faceCx - faceSpread, faceCy, faceR, faceR, ButtonShape.CIRCLE),
            ButtonZone(ControllerButtons.Y, "Y", faceCx, faceCy - faceSpread, faceR, faceR, ButtonShape.CIRCLE),
            ButtonZone(
                ControllerButtons.LB,
                "LB",
                left + safeW * 0.25f,
                shoulderY,
                shoulderHalfW,
                shoulderHalfH,
                ButtonShape.PILL,
            ),
            ButtonZone(
                ControllerButtons.RB,
                "RB",
                left + safeW * 0.75f,
                shoulderY,
                shoulderHalfW,
                shoulderHalfH,
                ButtonShape.PILL,
            ),
            ButtonZone(
                ControllerButtons.BACK,
                "BACK",
                left + safeW * 0.39f,
                sysY,
                sysHalfW,
                sysHalfH,
                ButtonShape.PILL,
            ),
            ButtonZone(
                ControllerButtons.GUIDE,
                "HOME",
                left + safeW * 0.50f,
                sysY,
                sysHalfW,
                sysHalfH,
                ButtonShape.PILL,
            ),
            ButtonZone(
                ControllerButtons.START,
                "START",
                left + safeW * 0.61f,
                sysY,
                sysHalfW,
                sysHalfH,
                ButtonShape.PILL,
            ),
            ButtonZone(
                ControllerButtons.L3,
                "L3",
                left + safeW * 0.44f,
                clickY,
                clickHalfW,
                clickHalfH,
                ButtonShape.PILL,
            ),
            ButtonZone(
                ControllerButtons.R3,
                "R3",
                left + safeW * 0.56f,
                clickY,
                clickHalfW,
                clickHalfH,
                ButtonShape.PILL,
            ),
        )

        val touchpad = if (activeMode == MODE_DUALSENSE) {
            val tpLeft = left + safeW * 0.34f
            val tpRight = left + safeW * 0.66f
            val tpTop = top + safeH * 0.27f
            val tpBottom = min(dpad.cy - dpad.radius, rightStick.cy - rightStick.radius) - safeH * 0.02f
            val tpClickHalfH = safeH * 0.042f
            val tpClickHalfW = min(safeW * 0.060f, (tpRight - tpLeft) * 0.35f)
            buttons += ButtonZone(
                bit = ControllerButtons.TOUCHPAD_CLICK,
                label = "TP Click",
                cx = (tpLeft + tpRight) * 0.5f,
                cy = tpBottom - tpClickHalfH - safeH * 0.012f,
                halfWidth = tpClickHalfW,
                halfHeight = tpClickHalfH,
                shape = ButtonShape.PILL,
            )
            TouchpadZone(left = tpLeft, top = tpTop, right = tpRight, bottom = tpBottom)
        } else {
            null
        }

        return ControllerLayout(
            width = width,
            height = height,
            leftStick = leftStick,
            rightStick = rightStick,
            dpad = dpad,
            triggers = triggers,
            buttons = buttons,
            touchpad = touchpad,
        )
    }
}
