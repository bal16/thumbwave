package dev.thumbwave.android.ui

import android.graphics.Paint
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.systemGestureExclusion
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import dev.thumbwave.android.input.ButtonShape
import dev.thumbwave.android.input.ControllerButtons
import dev.thumbwave.android.input.ControllerInputMapper
import dev.thumbwave.android.input.ControllerLayout
import dev.thumbwave.android.input.ControllerLayoutBuilder
import dev.thumbwave.android.input.ControllerSnapshot
import dev.thumbwave.android.input.SafeInsets
import dev.thumbwave.android.input.TriggerSide

/**
 * Full-screen landscape controller surface.
 *
 * Reads [snapshotState] strictly inside the [Canvas] Draw lambda so pointer moves invalidate only
 * the Draw phase with zero Compose recompositions.
 */
@Composable
fun ControllerScreen(
    mapper: ControllerInputMapper,
    snapshotState: State<ControllerSnapshot>,
    onSnapshotChanged: (ControllerSnapshot) -> Unit,
    modifier: Modifier = Modifier,
) {
    val view = LocalView.current
    DisposableEffect(view) {
        view.keepScreenOn = true
        onDispose {
            view.keepScreenOn = false
        }
    }

    val density = LocalDensity.current
    val layoutDirection = LocalLayoutDirection.current
    val safeDrawing = WindowInsets.safeDrawing
    val safeInsets = SafeInsets(
        left = safeDrawing.getLeft(density, layoutDirection).toFloat(),
        top = safeDrawing.getTop(density).toFloat(),
        right = safeDrawing.getRight(density, layoutDirection).toFloat(),
        bottom = safeDrawing.getBottom(density).toFloat(),
    )

    val latestInsets by rememberUpdatedState(safeInsets)
    val latestSnapshotState by rememberUpdatedState(snapshotState)
    val latestOnSnapshotChanged by rememberUpdatedState(onSnapshotChanged)
    val latestMapper by rememberUpdatedState(mapper)

    val colorScheme = MaterialTheme.colorScheme
    val palette = remember(colorScheme) {
        ControllerPalette(
            surface = colorScheme.surface,
            controlFill = colorScheme.surfaceVariant,
            controlPressed = colorScheme.primary,
            controlOutline = colorScheme.outline,
            stickKnob = colorScheme.secondary,
            stickKnobActive = colorScheme.primary,
            labelColor = colorScheme.onSurface.toArgb(),
            labelPressedColor = colorScheme.onPrimary.toArgb(),
        )
    }
    val strokeWidthPx = density.density * 1.5f
    val drawCache = remember(strokeWidthPx) { ControllerDrawCache(strokeWidthPx) }

    Canvas(
        modifier = modifier
            .fillMaxSize()
            .background(palette.surface)
            .systemGestureExclusion()
            .semantics { contentDescription = "Gamepad controller surface" }
            .pointerInput(Unit) {
                var cachedPointerLayout = ControllerLayout.EMPTY
                var cachedW = -1f
                var cachedH = -1f
                var cachedInsets = SafeInsets.ZERO

                fun currentLayout(): ControllerLayout {
                    val w = size.width.toFloat()
                    val h = size.height.toFloat()
                    val insets = latestInsets
                    if (w != cachedW || h != cachedH || insets != cachedInsets) {
                        cachedW = w
                        cachedH = h
                        cachedInsets = insets
                        cachedPointerLayout = ControllerLayoutBuilder.build(w, h, insets)
                    }
                    return cachedPointerLayout
                }

                try {
                    awaitPointerEventScope {
                        while (true) {
                            val event = awaitPointerEvent()
                            val layout = currentLayout()
                            val prev = latestSnapshotState.value
                            val activeMapper = latestMapper
                            val next = if (event.type == PointerEventType.Exit || event.changes.none { it.pressed }) {
                                for (i in event.changes.indices) {
                                    event.changes[i].consume()
                                }
                                activeMapper.onCancel()
                            } else {
                                var latest = prev
                                for (i in event.changes.indices) {
                                    val change = event.changes[i]
                                    val id = change.id.value
                                    latest = when {
                                        change.pressed && !change.previousPressed ->
                                            activeMapper.onPointerDown(id, change.position.x, change.position.y, layout)
                                        !change.pressed && change.previousPressed ->
                                            activeMapper.onPointerUp(id)
                                        change.pressed ->
                                            activeMapper.onPointerMove(id, change.position.x, change.position.y, layout)
                                        else -> latest
                                    }
                                    change.consume()
                                }
                                latest
                            }
                            if (next != prev) {
                                latestOnSnapshotChanged(next)
                            }
                        }
                    }
                } finally {
                    val neutral = latestMapper.onCancel()
                    if (neutral != latestSnapshotState.value) {
                        latestOnSnapshotChanged(neutral)
                    }
                }
            },
    ) {
        val layout = drawCache.layoutFor(size.width, size.height, safeInsets)
        val snap = snapshotState.value
        drawController(layout, snap, palette, drawCache)
    }
}

private data class ControllerPalette(
    val surface: Color,
    val controlFill: Color,
    val controlPressed: Color,
    val controlOutline: Color,
    val stickKnob: Color,
    val stickKnobActive: Color,
    val labelColor: Int,
    val labelPressedColor: Int,
)

private class ControllerDrawCache(strokeWidthPx: Float) {
    var lastW = -1f
    var lastH = -1f
    var lastInsets = SafeInsets.ZERO
    var layout = ControllerLayout.EMPTY

    val outlineStroke = Stroke(width = strokeWidthPx)
    val labelPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        textAlign = Paint.Align.CENTER
        isFakeBoldText = true
    }

    fun layoutFor(w: Float, h: Float, insets: SafeInsets): ControllerLayout {
        if (w != lastW || h != lastH || insets != lastInsets) {
            lastW = w
            lastH = h
            lastInsets = insets
            layout = ControllerLayoutBuilder.build(w, h, insets)
        }
        return layout
    }
}

private fun DrawScope.drawController(
    layout: ControllerLayout,
    snap: ControllerSnapshot,
    palette: ControllerPalette,
    cache: ControllerDrawCache,
) {
    if (layout.width <= 0f || layout.height <= 0f) return

    // 1. Dual thumbsticks
    drawStick(
        cx = layout.leftStick.cx,
        cy = layout.leftStick.cy,
        radius = layout.leftStick.radius,
        normX = snap.leftStickNormX,
        normY = snap.leftStickNormY,
        active = snap.lx != 0.toShort() || snap.ly != 0.toShort(),
        palette = palette,
        stroke = cache.outlineStroke,
    )
    drawStick(
        cx = layout.rightStick.cx,
        cy = layout.rightStick.cy,
        radius = layout.rightStick.radius,
        normX = snap.rightStickNormX,
        normY = snap.rightStickNormY,
        active = snap.rx != 0.toShort() || snap.ry != 0.toShort(),
        palette = palette,
        stroke = cache.outlineStroke,
    )

    // 2. D-pad cross
    drawDpad(layout, snap.buttons, palette, cache.outlineStroke)

    // 3. Triggers (LT / RT)
    val paint = cache.labelPaint
    for (i in layout.triggers.indices) {
        val trigger = layout.triggers[i]
        val pressed = when (trigger.side) {
            TriggerSide.LEFT -> snap.lt > 0u
            TriggerSide.RIGHT -> snap.rt > 0u
        }
        drawPill(
            cx = trigger.cx,
            cy = trigger.cy,
            halfW = trigger.halfWidth,
            halfH = trigger.halfHeight,
            label = trigger.label,
            pressed = pressed,
            palette = palette,
            stroke = cache.outlineStroke,
            paint = paint,
        )
    }

    // 4. Buttons (A/B/X/Y, LB/RB, Back/Home/Start, L3/R3)
    for (i in layout.buttons.indices) {
        val btn = layout.buttons[i]
        val pressed = (snap.buttons and btn.bit) != 0u
        when (btn.shape) {
            ButtonShape.CIRCLE -> {
                val center = Offset(btn.cx, btn.cy)
                drawCircle(
                    color = if (pressed) palette.controlPressed else palette.controlFill,
                    radius = btn.halfWidth,
                    center = center,
                )
                drawCircle(
                    color = palette.controlOutline,
                    radius = btn.halfWidth,
                    center = center,
                    style = cache.outlineStroke,
                )
                paint.color = if (pressed) palette.labelPressedColor else palette.labelColor
                paint.textSize = btn.halfWidth * 0.72f
                val baseline = btn.cy - (paint.descent() + paint.ascent()) * 0.5f
                drawContext.canvas.nativeCanvas.drawText(btn.label, btn.cx, baseline, paint)
            }
            ButtonShape.PILL -> {
                drawPill(
                    cx = btn.cx,
                    cy = btn.cy,
                    halfW = btn.halfWidth,
                    halfH = btn.halfHeight,
                    label = btn.label,
                    pressed = pressed,
                    palette = palette,
                    stroke = cache.outlineStroke,
                    paint = paint,
                )
            }
        }
    }
}

private fun DrawScope.drawStick(
    cx: Float,
    cy: Float,
    radius: Float,
    normX: Float,
    normY: Float,
    active: Boolean,
    palette: ControllerPalette,
    stroke: Stroke,
) {
    val center = Offset(cx, cy)
    drawCircle(color = palette.controlFill, radius = radius, center = center)
    drawCircle(color = palette.controlOutline, radius = radius, center = center, style = stroke)
    val knob = Offset(cx + normX * radius * 0.65f, cy + normY * radius * 0.65f)
    drawCircle(
        color = if (active) palette.stickKnobActive else palette.stickKnob,
        radius = radius * 0.38f,
        center = knob,
    )
}

private fun DrawScope.drawDpad(
    layout: ControllerLayout,
    buttons: UInt,
    palette: ControllerPalette,
    stroke: Stroke,
) {
    val d = layout.dpad
    val arm = d.radius * 0.34f
    val corner = CornerRadius(arm * 0.35f, arm * 0.35f)

    // Base cross outline circle
    drawCircle(color = palette.controlFill, radius = d.radius, center = Offset(d.cx, d.cy))
    drawCircle(color = palette.controlOutline, radius = d.radius, center = Offset(d.cx, d.cy), style = stroke)

    // Four directional arms
    val upPressed = (buttons and ControllerButtons.DPAD_UP) != 0u
    val downPressed = (buttons and ControllerButtons.DPAD_DOWN) != 0u
    val leftPressed = (buttons and ControllerButtons.DPAD_LEFT) != 0u
    val rightPressed = (buttons and ControllerButtons.DPAD_RIGHT) != 0u

    drawRoundRect(
        color = if (upPressed) palette.controlPressed else palette.controlOutline.copy(alpha = 0.35f),
        topLeft = Offset(d.cx - arm * 0.5f, d.cy - d.radius * 0.88f),
        size = Size(arm, d.radius * 0.62f),
        cornerRadius = corner,
    )
    drawRoundRect(
        color = if (downPressed) palette.controlPressed else palette.controlOutline.copy(alpha = 0.35f),
        topLeft = Offset(d.cx - arm * 0.5f, d.cy + d.radius * 0.26f),
        size = Size(arm, d.radius * 0.62f),
        cornerRadius = corner,
    )
    drawRoundRect(
        color = if (leftPressed) palette.controlPressed else palette.controlOutline.copy(alpha = 0.35f),
        topLeft = Offset(d.cx - d.radius * 0.88f, d.cy - arm * 0.5f),
        size = Size(d.radius * 0.62f, arm),
        cornerRadius = corner,
    )
    drawRoundRect(
        color = if (rightPressed) palette.controlPressed else palette.controlOutline.copy(alpha = 0.35f),
        topLeft = Offset(d.cx + d.radius * 0.26f, d.cy - arm * 0.5f),
        size = Size(d.radius * 0.62f, arm),
        cornerRadius = corner,
    )
}

private fun DrawScope.drawPill(
    cx: Float,
    cy: Float,
    halfW: Float,
    halfH: Float,
    label: String,
    pressed: Boolean,
    palette: ControllerPalette,
    stroke: Stroke,
    paint: Paint,
) {
    val topLeft = Offset(cx - halfW, cy - halfH)
    val rectSize = Size(halfW * 2f, halfH * 2f)
    val corner = CornerRadius(halfH, halfH)
    drawRoundRect(
        color = if (pressed) palette.controlPressed else palette.controlFill,
        topLeft = topLeft,
        size = rectSize,
        cornerRadius = corner,
    )
    drawRoundRect(
        color = palette.controlOutline,
        topLeft = topLeft,
        size = rectSize,
        cornerRadius = corner,
        style = stroke,
    )
    paint.color = if (pressed) palette.labelPressedColor else palette.labelColor
    val baseSize = halfH * 0.85f
    paint.textSize = baseSize
    val maxTextWidth = halfW * 1.55f
    val measured = paint.measureText(label)
    if (measured > maxTextWidth && measured > 0f) {
        paint.textSize = baseSize * (maxTextWidth / measured)
    }
    val baseline = cy - (paint.descent() + paint.ascent()) * 0.5f
    drawContext.canvas.nativeCanvas.drawText(label, cx, baseline, paint)
}
