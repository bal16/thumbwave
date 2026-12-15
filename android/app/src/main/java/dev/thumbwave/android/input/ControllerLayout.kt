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
    fun groupBounds(group: ControlGroup): LayoutBounds? = when (group) {
        ControlGroup.LEFT_STICK -> LayoutBounds(
            left = leftStick.cx - leftStick.radius,
            top = leftStick.cy - leftStick.radius,
            right = leftStick.cx + leftStick.radius,
            bottom = leftStick.cy + leftStick.radius,
        )
        ControlGroup.RIGHT_STICK -> LayoutBounds(
            left = rightStick.cx - rightStick.radius,
            top = rightStick.cy - rightStick.radius,
            right = rightStick.cx + rightStick.radius,
            bottom = rightStick.cy + rightStick.radius,
        )
        ControlGroup.DPAD -> LayoutBounds(
            left = dpad.cx - dpad.radius,
            top = dpad.cy - dpad.radius,
            right = dpad.cx + dpad.radius,
            bottom = dpad.cy + dpad.radius,
        )
        ControlGroup.FACE_CLUSTER -> buttonsBounds(FACE_BITS)
        ControlGroup.LEFT_SHOULDERS -> unionBounds(
            triggersBounds(TriggerSide.LEFT),
            buttonsBounds(LEFT_SHOULDER_BITS),
        )
        ControlGroup.RIGHT_SHOULDERS -> unionBounds(
            triggersBounds(TriggerSide.RIGHT),
            buttonsBounds(RIGHT_SHOULDER_BITS),
        )
        ControlGroup.SYSTEM_PILLS -> buttonsBounds(SYSTEM_BITS)
        ControlGroup.STICK_CLICKS -> buttonsBounds(STICK_CLICK_BITS)
        ControlGroup.TOUCHPAD -> touchpad?.let { tp ->
            unionBounds(
                LayoutBounds(tp.left, tp.top, tp.right, tp.bottom),
                buttonsBounds(TOUCHPAD_BITS),
            )
        }
    }

    fun hitTestGroup(x: Float, y: Float): ControlGroup? {
        for (group in HIT_TEST_ORDER) {
            val bounds = groupBounds(group) ?: continue
            if (bounds.contains(x, y)) return group
        }
        return null
    }

    private fun triggersBounds(side: TriggerSide): LayoutBounds? {
        var minX = Float.POSITIVE_INFINITY
        var minY = Float.POSITIVE_INFINITY
        var maxX = Float.NEGATIVE_INFINITY
        var maxY = Float.NEGATIVE_INFINITY
        var any = false
        for (t in triggers) {
            if (t.side != side) continue
            any = true
            minX = min(minX, t.cx - t.halfWidth)
            minY = min(minY, t.cy - t.halfHeight)
            maxX = maxOf(maxX, t.cx + t.halfWidth)
            maxY = maxOf(maxY, t.cy + t.halfHeight)
        }
        return if (any) LayoutBounds(minX, minY, maxX, maxY) else null
    }

    private fun buttonsBounds(bits: UInt): LayoutBounds? {
        var minX = Float.POSITIVE_INFINITY
        var minY = Float.POSITIVE_INFINITY
        var maxX = Float.NEGATIVE_INFINITY
        var maxY = Float.NEGATIVE_INFINITY
        var any = false
        for (b in buttons) {
            if ((b.bit and bits) == 0u) continue
            any = true
            minX = min(minX, b.cx - b.halfWidth)
            minY = min(minY, b.cy - b.halfHeight)
            maxX = maxOf(maxX, b.cx + b.halfWidth)
            maxY = maxOf(maxY, b.cy + b.halfHeight)
        }
        return if (any) LayoutBounds(minX, minY, maxX, maxY) else null
    }

    private fun unionBounds(a: LayoutBounds?, b: LayoutBounds?): LayoutBounds? = when {
        a == null -> b
        b == null -> a
        else -> LayoutBounds(
            left = min(a.left, b.left),
            top = min(a.top, b.top),
            right = maxOf(a.right, b.right),
            bottom = maxOf(a.bottom, b.bottom),
        )
    }

    companion object {
        private val FACE_BITS =
            ControllerButtons.A or ControllerButtons.B or ControllerButtons.X or ControllerButtons.Y
        private val LEFT_SHOULDER_BITS = ControllerButtons.LB
        private val RIGHT_SHOULDER_BITS = ControllerButtons.RB
        private val SYSTEM_BITS =
            ControllerButtons.BACK or ControllerButtons.GUIDE or ControllerButtons.START
        private val STICK_CLICK_BITS = ControllerButtons.L3 or ControllerButtons.R3
        private val TOUCHPAD_BITS = ControllerButtons.TOUCHPAD_CLICK

        private val HIT_TEST_ORDER = listOf(
            ControlGroup.LEFT_SHOULDERS,
            ControlGroup.RIGHT_SHOULDERS,
            ControlGroup.SYSTEM_PILLS,
            ControlGroup.STICK_CLICKS,
            ControlGroup.TOUCHPAD,
            ControlGroup.LEFT_STICK,
            ControlGroup.RIGHT_STICK,
            ControlGroup.DPAD,
            ControlGroup.FACE_CLUSTER,
        )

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
        overrides: LayoutOverrides = LayoutOverrides.DEFAULT,
        reservedTopPx: Float = 0f,
    ): ControllerLayout {
        val safeW = (width - insets.left - insets.right).coerceAtLeast(0f)
        val safeH = (height - insets.top - insets.bottom).coerceAtLeast(0f)
        if (safeW <= 0f || safeH <= 0f) {
            return ControllerLayout.EMPTY
        }

        val left = insets.left
        val top = insets.top
        val clampMinX = left
        val clampMaxX = width - insets.right
        val clampMinY = (top + reservedTopPx.coerceAtLeast(0f)).coerceAtMost(height - insets.bottom)
        val clampMaxY = height - insets.bottom

        // Top shoulder row: LT, LB on left; RB, RT on right.
        val shoulderY = top + safeH * 0.11f
        val shoulderHalfW = min(safeW * 0.062f, safeH * 0.14f)
        val shoulderHalfH = safeH * 0.068f

        val baseLtCx = left + safeW * 0.10f
        val baseLbCx = left + safeW * 0.25f
        val leftShOv = overrides[ControlGroup.LEFT_SHOULDERS]
        val leftShBaseCx = (baseLtCx + baseLbCx) * 0.5f
        val leftShHalfGroupW = (baseLbCx - baseLtCx) * 0.5f + shoulderHalfW
        val (leftShCx, leftShCy, leftShScale) = transformGroup(
            baseCx = leftShBaseCx,
            baseCy = shoulderY,
            baseHalfW = leftShHalfGroupW,
            baseHalfH = shoulderHalfH,
            override = leftShOv,
            safeW = safeW,
            safeH = safeH,
            minX = clampMinX,
            maxX = clampMaxX,
            minY = clampMinY,
            maxY = clampMaxY,
        )
        val leftShOffset = (baseLbCx - leftShBaseCx) * leftShScale

        val baseRbCx = left + safeW * 0.75f
        val baseRtCx = left + safeW * 0.90f
        val rightShOv = overrides[ControlGroup.RIGHT_SHOULDERS]
        val rightShBaseCx = (baseRbCx + baseRtCx) * 0.5f
        val rightShHalfGroupW = (baseRtCx - baseRbCx) * 0.5f + shoulderHalfW
        val (rightShCx, rightShCy, rightShScale) = transformGroup(
            baseCx = rightShBaseCx,
            baseCy = shoulderY,
            baseHalfW = rightShHalfGroupW,
            baseHalfH = shoulderHalfH,
            override = rightShOv,
            safeW = safeW,
            safeH = safeH,
            minX = clampMinX,
            maxX = clampMaxX,
            minY = clampMinY,
            maxY = clampMaxY,
        )
        val rightShOffset = (baseRtCx - rightShBaseCx) * rightShScale

        val triggers = listOf(
            TriggerZone(
                side = TriggerSide.LEFT,
                label = "LT",
                cx = leftShCx - leftShOffset,
                cy = leftShCy,
                halfWidth = shoulderHalfW * leftShScale,
                halfHeight = shoulderHalfH * leftShScale,
            ),
            TriggerZone(
                side = TriggerSide.RIGHT,
                label = "RT",
                cx = rightShCx + rightShOffset,
                cy = rightShCy,
                halfWidth = shoulderHalfW * rightShScale,
                halfHeight = shoulderHalfH * rightShScale,
            ),
        )

        // Center system row: Back, Guide, Start (aligned with shoulder row).
        val sysY = shoulderY
        val sysHalfW = min(safeW * 0.048f, safeH * 0.115f)
        val sysHalfH = safeH * 0.056f
        val sysBaseCx = left + safeW * 0.50f
        val sysHalfGroupW = safeW * 0.11f + sysHalfW
        val (sysCx, sysCy, sysScale) = transformGroup(
            baseCx = sysBaseCx,
            baseCy = sysY,
            baseHalfW = sysHalfGroupW,
            baseHalfH = sysHalfH,
            override = overrides[ControlGroup.SYSTEM_PILLS],
            safeW = safeW,
            safeH = safeH,
            minX = clampMinX,
            maxX = clampMaxX,
            minY = clampMinY,
            maxY = clampMaxY,
        )
        val sysPillOffset = safeW * 0.11f * sysScale

        // Left thumbstick & D-pad.
        val leftStickBaseR = min(safeH * 0.195f, safeW * 0.105f)
        val (lsCx, lsCy, lsScale) = transformGroup(
            baseCx = left + safeW * 0.15f,
            baseCy = top + safeH * 0.48f,
            baseHalfW = leftStickBaseR,
            baseHalfH = leftStickBaseR,
            override = overrides[ControlGroup.LEFT_STICK],
            safeW = safeW,
            safeH = safeH,
            minX = clampMinX,
            maxX = clampMaxX,
            minY = clampMinY,
            maxY = clampMaxY,
        )
        val leftStick = StickZone(
            cx = lsCx,
            cy = lsCy,
            radius = leftStickBaseR * lsScale,
        )

        val dpadBaseR = min(safeH * 0.145f, safeW * 0.082f)
        val (dpadCx, dpadCy, dpadScale) = transformGroup(
            baseCx = left + safeW * 0.33f,
            baseCy = top + safeH * 0.72f,
            baseHalfW = dpadBaseR,
            baseHalfH = dpadBaseR,
            override = overrides[ControlGroup.DPAD],
            safeW = safeW,
            safeH = safeH,
            minX = clampMinX,
            maxX = clampMaxX,
            minY = clampMinY,
            maxY = clampMaxY,
        )
        val dpad = DpadZone(
            cx = dpadCx,
            cy = dpadCy,
            radius = dpadBaseR * dpadScale,
        )

        // Right thumbstick & face button diamond (A/B/X/Y).
        val rightStickBaseR = min(safeH * 0.175f, safeW * 0.095f)
        val (rsCx, rsCy, rsScale) = transformGroup(
            baseCx = left + safeW * 0.67f,
            baseCy = top + safeH * 0.72f,
            baseHalfW = rightStickBaseR,
            baseHalfH = rightStickBaseR,
            override = overrides[ControlGroup.RIGHT_STICK],
            safeW = safeW,
            safeH = safeH,
            minX = clampMinX,
            maxX = clampMaxX,
            minY = clampMinY,
            maxY = clampMaxY,
        )
        val rightStick = StickZone(
            cx = rsCx,
            cy = rsCy,
            radius = rightStickBaseR * rsScale,
        )

        val faceBaseR = min(safeH * 0.080f, safeW * 0.044f)
        val faceBaseSpread = faceBaseR * 2.15f
        val faceHalfGroup = faceBaseSpread + faceBaseR
        val (faceCx, faceCy, faceScale) = transformGroup(
            baseCx = left + safeW * 0.85f,
            baseCy = top + safeH * 0.48f,
            baseHalfW = faceHalfGroup,
            baseHalfH = faceHalfGroup,
            override = overrides[ControlGroup.FACE_CLUSTER],
            safeW = safeW,
            safeH = safeH,
            minX = clampMinX,
            maxX = clampMaxX,
            minY = clampMinY,
            maxY = clampMaxY,
        )
        val faceR = faceBaseR * faceScale
        val faceSpread = faceBaseSpread * faceScale

        // Bottom-center stick click pills (L3 / R3).
        val clickBaseY = top + safeH * 0.89f
        val clickHalfW = min(safeW * 0.042f, safeH * 0.095f)
        val clickHalfH = safeH * 0.056f
        val clickHalfGroupW = safeW * 0.06f + clickHalfW
        val (clickCx, clickCy, clickScale) = transformGroup(
            baseCx = left + safeW * 0.50f,
            baseCy = clickBaseY,
            baseHalfW = clickHalfGroupW,
            baseHalfH = clickHalfH,
            override = overrides[ControlGroup.STICK_CLICKS],
            safeW = safeW,
            safeH = safeH,
            minX = clampMinX,
            maxX = clampMaxX,
            minY = clampMinY,
            maxY = clampMaxY,
        )
        val clickOffset = safeW * 0.06f * clickScale

        val buttons = mutableListOf(
            ButtonZone(ControllerButtons.A, "A", faceCx, faceCy + faceSpread, faceR, faceR, ButtonShape.CIRCLE),
            ButtonZone(ControllerButtons.B, "B", faceCx + faceSpread, faceCy, faceR, faceR, ButtonShape.CIRCLE),
            ButtonZone(ControllerButtons.X, "X", faceCx - faceSpread, faceCy, faceR, faceR, ButtonShape.CIRCLE),
            ButtonZone(ControllerButtons.Y, "Y", faceCx, faceCy - faceSpread, faceR, faceR, ButtonShape.CIRCLE),
            ButtonZone(
                ControllerButtons.LB,
                "LB",
                leftShCx + leftShOffset,
                leftShCy,
                shoulderHalfW * leftShScale,
                shoulderHalfH * leftShScale,
                ButtonShape.PILL,
            ),
            ButtonZone(
                ControllerButtons.RB,
                "RB",
                rightShCx - rightShOffset,
                rightShCy,
                shoulderHalfW * rightShScale,
                shoulderHalfH * rightShScale,
                ButtonShape.PILL,
            ),
            ButtonZone(
                ControllerButtons.BACK,
                "BACK",
                sysCx - sysPillOffset,
                sysCy,
                sysHalfW * sysScale,
                sysHalfH * sysScale,
                ButtonShape.PILL,
            ),
            ButtonZone(
                ControllerButtons.GUIDE,
                "HOME",
                sysCx,
                sysCy,
                sysHalfW * sysScale,
                sysHalfH * sysScale,
                ButtonShape.PILL,
            ),
            ButtonZone(
                ControllerButtons.START,
                "START",
                sysCx + sysPillOffset,
                sysCy,
                sysHalfW * sysScale,
                sysHalfH * sysScale,
                ButtonShape.PILL,
            ),
            ButtonZone(
                ControllerButtons.L3,
                "L3",
                clickCx - clickOffset,
                clickCy,
                clickHalfW * clickScale,
                clickHalfH * clickScale,
                ButtonShape.PILL,
            ),
            ButtonZone(
                ControllerButtons.R3,
                "R3",
                clickCx + clickOffset,
                clickCy,
                clickHalfW * clickScale,
                clickHalfH * clickScale,
                ButtonShape.PILL,
            ),
        )

        val touchpad = if (activeMode == MODE_DUALSENSE) {
            val tpBaseLeft = left + safeW * 0.34f
            val tpBaseRight = left + safeW * 0.66f
            val tpBaseTop = top + safeH * 0.27f
            val baseDpadTop = top + safeH * 0.72f - dpadBaseR
            val baseRightStickTop = top + safeH * 0.72f - rightStickBaseR
            val tpBaseBottom = min(baseDpadTop, baseRightStickTop) - safeH * 0.02f
            val tpBaseCx = (tpBaseLeft + tpBaseRight) * 0.5f
            val tpBaseCy = (tpBaseTop + tpBaseBottom) * 0.5f
            val tpBaseHalfW = (tpBaseRight - tpBaseLeft) * 0.5f
            val tpBaseHalfH = (tpBaseBottom - tpBaseTop) * 0.5f

            val (tpCx, tpCy, tpScale) = transformGroup(
                baseCx = tpBaseCx,
                baseCy = tpBaseCy,
                baseHalfW = tpBaseHalfW,
                baseHalfH = tpBaseHalfH,
                override = overrides[ControlGroup.TOUCHPAD],
                safeW = safeW,
                safeH = safeH,
                minX = clampMinX,
                maxX = clampMaxX,
                minY = clampMinY,
                maxY = clampMaxY,
            )
            val tpHalfW = tpBaseHalfW * tpScale
            val tpHalfH = tpBaseHalfH * tpScale
            val tpLeft = tpCx - tpHalfW
            val tpRight = tpCx + tpHalfW
            val tpTop = tpCy - tpHalfH
            val tpBottom = tpCy + tpHalfH

            val tpClickHalfH = safeH * 0.042f * tpScale
            val tpClickHalfW = min(safeW * 0.060f, (tpBaseRight - tpBaseLeft) * 0.35f) * tpScale
            buttons += ButtonZone(
                bit = ControllerButtons.TOUCHPAD_CLICK,
                label = "TP Click",
                cx = tpCx,
                cy = tpBottom - tpClickHalfH - safeH * 0.012f * tpScale,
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

    private data class GroupTransform(val cx: Float, val cy: Float, val scale: Float)

    private fun transformGroup(
        baseCx: Float,
        baseCy: Float,
        baseHalfW: Float,
        baseHalfH: Float,
        override: GroupLayoutOverride,
        safeW: Float,
        safeH: Float,
        minX: Float,
        maxX: Float,
        minY: Float,
        maxY: Float,
    ): GroupTransform {
        val clean = override.sanitized()
        val s = clean.scale
        val hw = baseHalfW * s
        val hh = baseHalfH * s
        val rawCx = baseCx + clean.dx * safeW
        val rawCy = baseCy + clean.dy * safeH
        val clampedCx = clampCenter(rawCx, hw, minX, maxX)
        val clampedCy = clampCenter(rawCy, hh, minY, maxY)
        return GroupTransform(clampedCx, clampedCy, s)
    }

    private fun clampCenter(center: Float, halfExtent: Float, minEdge: Float, maxEdge: Float): Float {
        val lo = minEdge + halfExtent
        val hi = maxEdge - halfExtent
        return if (lo <= hi) center.coerceIn(lo, hi) else (minEdge + maxEdge) * 0.5f
    }
}
