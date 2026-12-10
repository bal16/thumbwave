package dev.thumbwave.android.ui

import android.graphics.Paint
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.systemGestureExclusion
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.BiasAlignment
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
import androidx.compose.ui.unit.dp
import dev.thumbwave.android.input.ButtonShape
import dev.thumbwave.android.input.ControllerButtons
import dev.thumbwave.android.input.ControllerInputMapper
import dev.thumbwave.android.input.ControllerLayout
import dev.thumbwave.android.input.ControllerLayoutBuilder
import dev.thumbwave.android.input.ControllerSnapshot
import dev.thumbwave.android.input.SafeInsets
import dev.thumbwave.android.input.TriggerSide
import dev.thumbwave.android.input.isPressed
import dev.thumbwave.android.input.leftStickActive
import dev.thumbwave.android.input.ltPressed
import dev.thumbwave.android.input.rightStickActive
import dev.thumbwave.android.input.rtPressed
import dev.thumbwave.android.session.ControllerHudMapper
import dev.thumbwave.android.session.HudSeverity
import dev.thumbwave.android.session.SessionState
import dev.thumbwave.android.ui.theme.Dimens
import kotlinx.coroutines.flow.StateFlow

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
    sessionStateFlow: StateFlow<SessionState>,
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
    val strokeWidthPx = density.density * ControllerMetrics.StrokeDp
    val drawCache = remember(strokeWidthPx) { ControllerDrawCache(strokeWidthPx) }

    Box(modifier = modifier.fillMaxSize()) {
        Canvas(
            modifier = Modifier
                .fillMaxSize()
                .background(palette.surface)
                .systemGestureExclusion()
                .semantics { contentDescription = "Gamepad controller surface" }
                .controllerPointerInput(
                    insets = safeInsets,
                    snapshot = snapshotState,
                    onSnapshotChanged = onSnapshotChanged,
                    mapper = mapper,
                ),
        ) {
            val layout = drawCache.layoutFor(size.width, size.height, safeInsets)
            val snap = snapshotState.value
            drawController(layout, snap, palette, drawCache)
        }
        Box(
            modifier = Modifier
                .fillMaxSize()
                .safeDrawingPadding(),
        ) {
            ControllerHudOverlay(
                sessionStateFlow = sessionStateFlow,
                modifier = Modifier.align(BiasAlignment(horizontalBias = 0f, verticalBias = -0.45f)),
            )
        }
    }
}

@Composable
private fun ControllerHudOverlay(sessionStateFlow: StateFlow<SessionState>, modifier: Modifier = Modifier) {
    val sessionState by sessionStateFlow.collectAsState()
    val hud = remember(sessionState) { ControllerHudMapper.from(sessionState) }
    val (containerColor, contentColor) = when (hud.severity) {
        HudSeverity.WARNING ->
            MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.85f) to
                MaterialTheme.colorScheme.onErrorContainer
        HudSeverity.NORMAL, HudSeverity.NEUTRAL ->
            MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.72f) to
                MaterialTheme.colorScheme.onSurfaceVariant
    }
    val summary = remember(hud) {
        listOfNotNull(hud.statusLabel, hud.modeLabel, hud.rttLabel).joinToString(" · ")
    }
    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(999.dp),
        color = containerColor,
        contentColor = contentColor,
    ) {
        Text(
            text = summary,
            style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
            modifier = Modifier.padding(horizontal = Dimens.RowSpacing, vertical = Dimens.BadgePaddingV),
        )
    }
}

private fun Modifier.controllerPointerInput(
    insets: SafeInsets,
    snapshot: State<ControllerSnapshot>,
    onSnapshotChanged: (ControllerSnapshot) -> Unit,
    mapper: ControllerInputMapper,
): Modifier = pointerInput(insets) {
    var cachedPointerLayout = ControllerLayout.EMPTY
    var cachedW = -1f
    var cachedH = -1f
    var cachedInsets = SafeInsets.ZERO

    fun currentLayout(): ControllerLayout {
        val w = size.width.toFloat()
        val h = size.height.toFloat()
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
                val prev = snapshot.value
                val next = if (event.type == PointerEventType.Exit || event.changes.none { it.pressed }) {
                    for (i in event.changes.indices) {
                        event.changes[i].consume()
                    }
                    mapper.onCancel()
                } else {
                    var latest = prev
                    for (i in event.changes.indices) {
                        val change = event.changes[i]
                        val id = change.id.value
                        latest = when {
                            change.pressed && !change.previousPressed ->
                                mapper.onPointerDown(id, change.position.x, change.position.y, layout)
                            !change.pressed && change.previousPressed ->
                                mapper.onPointerUp(id)
                            change.pressed ->
                                mapper.onPointerMove(id, change.position.x, change.position.y, layout)
                            else -> latest
                        }
                        change.consume()
                    }
                    latest
                }
                if (next != prev) {
                    onSnapshotChanged(next)
                }
            }
        }
    } finally {
        val neutral = mapper.onCancel()
        if (neutral != snapshot.value) {
            onSnapshotChanged(neutral)
        }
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

private fun ControllerPalette.fillFor(pressed: Boolean): Color = if (pressed) controlPressed else controlFill

private fun ControllerPalette.labelFor(pressed: Boolean): Int = if (pressed) labelPressedColor else labelColor

private fun ControllerPalette.dpadArmColor(pressed: Boolean): Color =
    if (pressed) controlPressed else controlOutline.copy(alpha = ControllerMetrics.DpadIdleAlpha)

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
        active = snap.leftStickActive,
        palette = palette,
        stroke = cache.outlineStroke,
    )
    drawStick(
        cx = layout.rightStick.cx,
        cy = layout.rightStick.cy,
        radius = layout.rightStick.radius,
        normX = snap.rightStickNormX,
        normY = snap.rightStickNormY,
        active = snap.rightStickActive,
        palette = palette,
        stroke = cache.outlineStroke,
    )

    // 2. D-pad cross
    drawDpad(layout, snap, palette, cache.outlineStroke)

    // 3. Triggers (LT / RT)
    val paint = cache.labelPaint
    for (i in layout.triggers.indices) {
        val trigger = layout.triggers[i]
        val pressed = when (trigger.side) {
            TriggerSide.LEFT -> snap.ltPressed
            TriggerSide.RIGHT -> snap.rtPressed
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
        val pressed = snap.isPressed(btn.bit)
        when (btn.shape) {
            ButtonShape.CIRCLE -> {
                drawOutlinedCircle(
                    center = Offset(btn.cx, btn.cy),
                    radius = btn.halfWidth,
                    fill = palette.fillFor(pressed),
                    outline = palette.controlOutline,
                    stroke = cache.outlineStroke,
                )
                drawCenteredLabel(
                    text = btn.label,
                    cx = btn.cx,
                    cy = btn.cy,
                    paint = paint,
                    color = palette.labelFor(pressed),
                    textSize = btn.halfWidth * ControllerMetrics.CircleLabelRatio,
                )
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
    drawOutlinedCircle(
        center = center,
        radius = radius,
        fill = palette.controlFill,
        outline = palette.controlOutline,
        stroke = stroke,
    )
    val knob = Offset(
        cx + normX * radius * ControllerMetrics.StickTravelRatio,
        cy + normY * radius * ControllerMetrics.StickTravelRatio,
    )
    drawCircle(
        color = if (active) palette.stickKnobActive else palette.stickKnob,
        radius = radius * ControllerMetrics.StickKnobRatio,
        center = knob,
    )
}

private fun DrawScope.drawDpad(
    layout: ControllerLayout,
    snap: ControllerSnapshot,
    palette: ControllerPalette,
    stroke: Stroke,
) {
    val d = layout.dpad
    val arm = d.radius * ControllerMetrics.DpadArmRatio
    val corner = CornerRadius(
        arm * ControllerMetrics.DpadCornerRatio,
        arm * ControllerMetrics.DpadCornerRatio,
    )

    // Base cross outline circle
    drawOutlinedCircle(
        center = Offset(d.cx, d.cy),
        radius = d.radius,
        fill = palette.controlFill,
        outline = palette.controlOutline,
        stroke = stroke,
    )

    // Four directional arms
    drawRoundRect(
        color = palette.dpadArmColor(snap.isPressed(ControllerButtons.DPAD_UP)),
        topLeft = Offset(d.cx - arm * 0.5f, d.cy - d.radius * ControllerMetrics.DpadArmOffset),
        size = Size(arm, d.radius * ControllerMetrics.DpadArmLength),
        cornerRadius = corner,
    )
    drawRoundRect(
        color = palette.dpadArmColor(snap.isPressed(ControllerButtons.DPAD_DOWN)),
        topLeft = Offset(d.cx - arm * 0.5f, d.cy + d.radius * ControllerMetrics.DpadArmNear),
        size = Size(arm, d.radius * ControllerMetrics.DpadArmLength),
        cornerRadius = corner,
    )
    drawRoundRect(
        color = palette.dpadArmColor(snap.isPressed(ControllerButtons.DPAD_LEFT)),
        topLeft = Offset(d.cx - d.radius * ControllerMetrics.DpadArmOffset, d.cy - arm * 0.5f),
        size = Size(d.radius * ControllerMetrics.DpadArmLength, arm),
        cornerRadius = corner,
    )
    drawRoundRect(
        color = palette.dpadArmColor(snap.isPressed(ControllerButtons.DPAD_RIGHT)),
        topLeft = Offset(d.cx + d.radius * ControllerMetrics.DpadArmNear, d.cy - arm * 0.5f),
        size = Size(d.radius * ControllerMetrics.DpadArmLength, arm),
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
    drawOutlinedRoundRect(
        topLeft = topLeft,
        rectSize = rectSize,
        cornerRadius = corner,
        fill = palette.fillFor(pressed),
        outline = palette.controlOutline,
        stroke = stroke,
    )
    drawCenteredLabel(
        text = label,
        cx = cx,
        cy = cy,
        paint = paint,
        color = palette.labelFor(pressed),
        textSize = halfH * ControllerMetrics.PillLabelRatio,
        maxWidth = halfW * ControllerMetrics.PillLabelMaxWidth,
    )
}

private fun DrawScope.drawOutlinedCircle(center: Offset, radius: Float, fill: Color, outline: Color, stroke: Stroke) {
    drawCircle(color = fill, radius = radius, center = center)
    drawCircle(color = outline, radius = radius, center = center, style = stroke)
}

private fun DrawScope.drawOutlinedRoundRect(
    topLeft: Offset,
    rectSize: Size,
    cornerRadius: CornerRadius,
    fill: Color,
    outline: Color,
    stroke: Stroke,
) {
    drawRoundRect(
        color = fill,
        topLeft = topLeft,
        size = rectSize,
        cornerRadius = cornerRadius,
    )
    drawRoundRect(
        color = outline,
        topLeft = topLeft,
        size = rectSize,
        cornerRadius = cornerRadius,
        style = stroke,
    )
}

private fun DrawScope.drawCenteredLabel(
    text: String,
    cx: Float,
    cy: Float,
    paint: Paint,
    color: Int,
    textSize: Float,
    maxWidth: Float = Float.MAX_VALUE,
) {
    paint.color = color
    paint.textSize = textSize
    val measured = paint.measureText(text)
    if (measured > maxWidth && measured > 0f) {
        paint.textSize = textSize * (maxWidth / measured)
    }
    val baseline = cy - (paint.descent() + paint.ascent()) * 0.5f
    drawContext.canvas.nativeCanvas.drawText(text, cx, baseline, paint)
}
