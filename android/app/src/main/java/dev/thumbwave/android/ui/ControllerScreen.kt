package dev.thumbwave.android.ui

import android.graphics.Paint
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.systemGestureExclusion
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Slider
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.BiasAlignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import dev.thumbwave.android.input.ButtonShape
import dev.thumbwave.android.input.ControlGroup
import dev.thumbwave.android.input.ControllerButtons
import dev.thumbwave.android.input.ControllerInputMapper
import dev.thumbwave.android.input.ControllerLayout
import dev.thumbwave.android.input.ControllerLayoutBuilder
import dev.thumbwave.android.input.ControllerSnapshot
import dev.thumbwave.android.input.GroupLayoutOverride
import dev.thumbwave.android.input.LayoutOverrides
import dev.thumbwave.android.input.SafeInsets
import dev.thumbwave.android.input.TouchpadPoint
import dev.thumbwave.android.input.TouchpadZone
import dev.thumbwave.android.input.TriggerSide
import dev.thumbwave.android.input.isPressed
import dev.thumbwave.android.input.leftStickActive
import dev.thumbwave.android.input.ltPressed
import dev.thumbwave.android.input.rightStickActive
import dev.thumbwave.android.input.rtPressed
import dev.thumbwave.android.session.ConnectUiMapper
import dev.thumbwave.android.session.ControllerHudMapper
import dev.thumbwave.android.session.HudSeverity
import dev.thumbwave.android.session.LayoutEditState
import dev.thumbwave.android.session.SessionState
import dev.thumbwave.android.ui.theme.Dimens
import java.util.Locale
import kotlin.math.roundToInt
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map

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
    onDismissFallback: () -> Unit = {},
    layoutOverrides: LayoutOverrides = LayoutOverrides.DEFAULT,
    layoutEditState: LayoutEditState = LayoutEditState(),
    onEnterEditLayout: () -> Unit = {},
    onSaveEditLayout: () -> Unit = {},
    onDiscardEditLayout: () -> Unit = {},
    onResetEditLayout: () -> Unit = {},
    onSelectEditGroup: (ControlGroup?) -> Unit = {},
    onUpdateDraftGroup: (ControlGroup, GroupLayoutOverride) -> Unit = { _, _ -> },
) {
    val view = LocalView.current
    DisposableEffect(view) {
        view.keepScreenOn = true
        onDispose {
            view.keepScreenOn = false
        }
    }

    val activeMode by remember(sessionStateFlow) {
        sessionStateFlow.map { (it as? SessionState.Active)?.activeMode ?: "generic" }.distinctUntilChanged()
    }.collectAsState("generic")
    val lightbarState = remember(sessionStateFlow) {
        sessionStateFlow.map { (it as? SessionState.Active)?.lightbarRgb }.distinctUntilChanged()
    }.collectAsState(null)
    val switching by remember(sessionStateFlow) {
        sessionStateFlow.map { (it as? SessionState.Active)?.switching == true }.distinctUntilChanged()
    }.collectAsState(false)
    val fallbackReason by remember(sessionStateFlow) {
        sessionStateFlow.map { (it as? SessionState.Active)?.fallbackReason }.distinctUntilChanged()
    }.collectAsState(null)

    // Forwarded to ControllerContent unread: ControllerHudOverlay reads it in its own scope,
    // so per-second RTT emissions recompose only the HUD pill, never the Canvas composition.
    val sessionState = sessionStateFlow.collectAsState()

    val isEditing = layoutEditState.isEditing
    var isDraggingControl by remember(isEditing) { mutableStateOf(false) }

    ControllerContent(
        snapshotState = snapshotState,
        sessionState = sessionState,
        lightbarState = lightbarState,
        activeMode = activeMode,
        switching = switching,
        fallbackReason = fallbackReason,
        isDraggingControl = isDraggingControl,
        onDraggingChanged = { isDraggingControl = it },
        onSnapshotChanged = onSnapshotChanged,
        mapper = mapper,
        layoutOverrides = layoutOverrides,
        layoutEditState = layoutEditState,
        onEnterEditLayout = onEnterEditLayout,
        onSaveEditLayout = onSaveEditLayout,
        onDiscardEditLayout = onDiscardEditLayout,
        onResetEditLayout = onResetEditLayout,
        onSelectEditGroup = onSelectEditGroup,
        onUpdateDraftGroup = onUpdateDraftGroup,
        onDismissFallback = onDismissFallback,
        modifier = modifier,
    )
}

@Composable
private fun ControllerContent(
    snapshotState: State<ControllerSnapshot>,
    sessionState: State<SessionState>,
    lightbarState: State<Triple<Int, Int, Int>?>,
    activeMode: String,
    switching: Boolean,
    fallbackReason: String?,
    isDraggingControl: Boolean,
    onDraggingChanged: (Boolean) -> Unit,
    onSnapshotChanged: (ControllerSnapshot) -> Unit,
    mapper: ControllerInputMapper,
    layoutOverrides: LayoutOverrides,
    layoutEditState: LayoutEditState,
    onEnterEditLayout: () -> Unit,
    onSaveEditLayout: () -> Unit,
    onDiscardEditLayout: () -> Unit,
    onResetEditLayout: () -> Unit,
    onSelectEditGroup: (ControlGroup?) -> Unit,
    onUpdateDraftGroup: (ControlGroup, GroupLayoutOverride) -> Unit,
    onDismissFallback: () -> Unit,
    modifier: Modifier = Modifier,
) {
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
    val lightbarHeightPx = density.density * 4f
    val touchDotRadiusPx = density.density * 14f
    val drawCache = remember(strokeWidthPx) { ControllerDrawCache(strokeWidthPx) }

    val isEditing = layoutEditState.isEditing
    val latestOverrides by rememberUpdatedState(layoutOverrides)
    val latestSelectedGroup by rememberUpdatedState(layoutEditState.selectedGroup)
    val latestOnSelectGroup by rememberUpdatedState(onSelectEditGroup)
    val latestOnUpdateGroup by rememberUpdatedState(onUpdateDraftGroup)

    val pointerModifier = if (isEditing) {
        Modifier.controllerEditPointerInput(
            insets = safeInsets,
            activeMode = activeMode,
            overridesProvider = { latestOverrides },
            selectedGroupProvider = { latestSelectedGroup },
            onSelectGroup = { latestOnSelectGroup(it) },
            onUpdateGroup = { g, ov -> latestOnUpdateGroup(g, ov) },
            onDraggingChanged = onDraggingChanged,
        )
    } else {
        Modifier.controllerPointerInput(
            insets = safeInsets,
            activeMode = activeMode,
            switching = switching,
            overrides = layoutOverrides,
            snapshot = snapshotState,
            onSnapshotChanged = onSnapshotChanged,
            mapper = mapper,
        )
    }

    Box(modifier = modifier.fillMaxSize()) {
        Canvas(
            modifier = Modifier
                .fillMaxSize()
                .background(palette.surface)
                .systemGestureExclusion()
                .semantics { contentDescription = "Gamepad controller surface" }
                .then(pointerModifier),
        ) {
            val layout = drawCache.layoutFor(size.width, size.height, safeInsets, activeMode, layoutOverrides)
            val snap = if (isEditing) ControllerSnapshot.NEUTRAL else snapshotState.value
            drawController(
                layout = layout,
                snap = snap,
                palette = palette,
                cache = drawCache,
                lightbarRgb = lightbarState.value,
                lightbarHeightPx = lightbarHeightPx,
                touchDotRadiusPx = touchDotRadiusPx,
            )
            if (isEditing) {
                drawEditOutlines(
                    layout = layout,
                    selectedGroup = layoutEditState.selectedGroup,
                    palette = palette,
                    stroke = drawCache.outlineStroke,
                )
            }
        }
        Box(
            modifier = Modifier
                .fillMaxSize()
                .safeDrawingPadding(),
        ) {
            if (isEditing) {
                ControllerEditOverlay(
                    layoutEditState = layoutEditState,
                    layoutOverrides = layoutOverrides,
                    isDraggingControl = isDraggingControl,
                    onUpdateDraftGroup = onUpdateDraftGroup,
                    onResetEditLayout = onResetEditLayout,
                    onDiscardEditLayout = onDiscardEditLayout,
                    onSaveEditLayout = onSaveEditLayout,
                    modifier = Modifier
                        .align(BiasAlignment(horizontalBias = 0f, verticalBias = -0.15f))
                        .padding(Dimens.RowSpacing),
                )
            } else {
                ControllerHudOverlay(
                    sessionState = sessionState,
                    onEditLayout = onEnterEditLayout,
                    modifier = Modifier.align(BiasAlignment(horizontalBias = 0f, verticalBias = -0.58f)),
                )
            }
            val fbReason = fallbackReason
            if (!isEditing && fbReason != null) {
                ControllerFallbackBanner(
                    reason = fbReason,
                    onDismiss = onDismissFallback,
                    modifier = Modifier
                        .align(Alignment.TopCenter)
                        .fillMaxWidth(0.75f)
                        .padding(top = Dimens.RowSpacing),
                )
            }
        }
    }
}

@Composable
private fun ControllerEditOverlay(
    layoutEditState: LayoutEditState,
    layoutOverrides: LayoutOverrides,
    isDraggingControl: Boolean,
    onUpdateDraftGroup: (ControlGroup, GroupLayoutOverride) -> Unit,
    onResetEditLayout: () -> Unit,
    onDiscardEditLayout: () -> Unit,
    onSaveEditLayout: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val selected = layoutEditState.selectedGroup
    var barOffset by remember(layoutEditState.isEditing) { mutableStateOf(Offset.Zero) }
    val cardAlpha by animateFloatAsState(
        targetValue = if (isDraggingControl) 0.25f else 0.94f,
        label = "editBarAlpha",
    )
    LayoutEditBar(
        profileId = layoutEditState.activeProfileId,
        selectedGroup = selected,
        selectedOverride = selected?.let { layoutOverrides[it] },
        onScaleChange = { newScale ->
            if (selected != null) {
                val current = layoutOverrides[selected]
                onUpdateDraftGroup(selected, current.copy(scale = newScale))
            }
        },
        onReset = onResetEditLayout,
        onDiscard = onDiscardEditLayout,
        onSave = onSaveEditLayout,
        alphaProvider = { cardAlpha },
        offsetProvider = { IntOffset(barOffset.x.roundToInt(), barOffset.y.roundToInt()) },
        onDragBar = { delta -> barOffset += delta },
        modifier = modifier,
    )
}

@Composable
private fun ControllerFallbackBanner(reason: String, onDismiss: () -> Unit, modifier: Modifier = Modifier) {
    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(12.dp),
        color = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.92f),
        contentColor = MaterialTheme.colorScheme.onErrorContainer,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = Dimens.RowSpacing, vertical = Dimens.BadgePaddingV),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Dimens.RowSpacing),
        ) {
            Text(
                text = ConnectUiMapper.fallbackBannerMessage(reason),
                style = MaterialTheme.typography.labelSmall,
                modifier = Modifier.weight(1f),
            )
            TextButton(
                onClick = onDismiss,
                modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
            ) {
                Text("Dismiss")
            }
        }
    }
}

@Composable
private fun ControllerHudOverlay(
    sessionState: State<SessionState>,
    onEditLayout: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val state by sessionState
    val hud = remember(state) { ControllerHudMapper.from(state) }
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
        modifier = modifier.pointerInput(onEditLayout) {
            detectTapGestures(onLongPress = { onEditLayout() })
        },
        shape = RoundedCornerShape(999.dp),
        color = containerColor,
        contentColor = contentColor,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = Dimens.RowSpacing, vertical = Dimens.BadgePaddingV),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(
                text = summary,
                style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
            )
            val ledMask = hud.playerLedMask
            if (ledMask != null) {
                Row(horizontalArrangement = Arrangement.spacedBy(3.dp)) {
                    for (bit in 0..4) {
                        val lit = (ledMask.toInt() and (1 shl bit)) != 0
                        Box(
                            modifier = Modifier
                                .size(4.dp)
                                .clip(CircleShape)
                                .background(if (lit) contentColor else contentColor.copy(alpha = 0.25f)),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun LayoutEditBar(
    profileId: String,
    selectedGroup: ControlGroup?,
    selectedOverride: GroupLayoutOverride?,
    onScaleChange: (Float) -> Unit,
    onReset: () -> Unit,
    onDiscard: () -> Unit,
    onSave: () -> Unit,
    alphaProvider: () -> Float,
    offsetProvider: () -> IntOffset,
    onDragBar: (Offset) -> Unit,
    modifier: Modifier = Modifier,
) {
    Surface(
        modifier = modifier
            .offset { offsetProvider() }
            .graphicsLayer { alpha = alphaProvider() }
            .wrapContentWidth()
            .widthIn(max = 400.dp)
            .pointerInput(Unit) {
                detectDragGestures { change, dragAmount ->
                    change.consume()
                    onDragBar(dragAmount)
                }
            },
        shape = RoundedCornerShape(14.dp),
        color = MaterialTheme.colorScheme.surfaceContainerHigh,
        contentColor = MaterialTheme.colorScheme.onSurface,
        tonalElevation = 4.dp,
    ) {
        Column(
            modifier = Modifier.padding(horizontal = Dimens.CardPadding, vertical = Dimens.BadgeSpacing),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = if (selectedGroup != null) {
                        "≡ ${selectedGroup.displayName}"
                    } else {
                        "≡ $profileId"
                    },
                    style = MaterialTheme.typography.labelMedium,
                    modifier = Modifier.weight(1f, fill = false),
                )
                Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                    TextButton(
                        onClick = onReset,
                        modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                    ) {
                        Text("Reset")
                    }
                    TextButton(
                        onClick = onDiscard,
                        modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                    ) {
                        Text("Discard")
                    }
                    Button(
                        onClick = onSave,
                        modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                    ) {
                        Text("Save")
                    }
                }
            }
            if (selectedGroup != null && selectedOverride != null) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(Dimens.RowSpacing),
                ) {
                    Text(
                        text = String.format(Locale.US, "Scale %.2fx", selectedOverride.scale),
                        style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
                    )
                    Slider(
                        value = selectedOverride.scale,
                        onValueChange = onScaleChange,
                        valueRange = GroupLayoutOverride.MIN_SCALE..GroupLayoutOverride.MAX_SCALE,
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }
    }
}

private fun Modifier.controllerPointerInput(
    insets: SafeInsets,
    activeMode: String,
    switching: Boolean,
    overrides: LayoutOverrides,
    snapshot: State<ControllerSnapshot>,
    onSnapshotChanged: (ControllerSnapshot) -> Unit,
    mapper: ControllerInputMapper,
): Modifier = pointerInput(insets, activeMode, switching, overrides) {
    var cachedPointerLayout = ControllerLayout.EMPTY
    var cachedW = -1f
    var cachedH = -1f
    var cachedInsets = SafeInsets.ZERO
    var cachedMode = ""
    var cachedOverrides = LayoutOverrides.DEFAULT

    fun currentLayout(): ControllerLayout {
        val w = size.width.toFloat()
        val h = size.height.toFloat()
        if (w != cachedW ||
            h != cachedH ||
            insets != cachedInsets ||
            activeMode != cachedMode ||
            overrides != cachedOverrides
        ) {
            cachedW = w
            cachedH = h
            cachedInsets = insets
            cachedMode = activeMode
            cachedOverrides = overrides
            cachedPointerLayout = ControllerLayoutBuilder.build(w, h, insets, activeMode, overrides)
        }
        return cachedPointerLayout
    }

    try {
        awaitPointerEventScope {
            while (true) {
                val event = awaitPointerEvent()
                val layout = currentLayout()
                val prev = snapshot.value
                val next = if (switching || event.type == PointerEventType.Exit || event.changes.none { it.pressed }) {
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

private fun Modifier.controllerEditPointerInput(
    insets: SafeInsets,
    activeMode: String,
    overridesProvider: () -> LayoutOverrides,
    selectedGroupProvider: () -> ControlGroup?,
    onSelectGroup: (ControlGroup?) -> Unit,
    onUpdateGroup: (ControlGroup, GroupLayoutOverride) -> Unit,
    onDraggingChanged: (Boolean) -> Unit,
): Modifier = pointerInput(insets, activeMode) {
    try {
        awaitPointerEventScope {
            var draggingGroup: ControlGroup? = null
            var dragPointerId: Long? = null
            var lastX = 0f
            var lastY = 0f

            while (true) {
                val event = awaitPointerEvent()
                val safeW = (size.width.toFloat() - insets.left - insets.right).coerceAtLeast(1f)
                val safeH = (size.height.toFloat() - insets.top - insets.bottom).coerceAtLeast(1f)

                if (event.type == PointerEventType.Exit || event.changes.none { it.pressed }) {
                    draggingGroup = null
                    dragPointerId = null
                    onDraggingChanged(false)
                    for (i in event.changes.indices) {
                        event.changes[i].consume()
                    }
                    continue
                }

                for (i in event.changes.indices) {
                    val change = event.changes[i]
                    val pid = change.id.value
                    if (change.pressed && !change.previousPressed && dragPointerId == null) {
                        val layout = ControllerLayoutBuilder.build(
                            width = size.width.toFloat(),
                            height = size.height.toFloat(),
                            insets = insets,
                            activeMode = activeMode,
                            overrides = overridesProvider(),
                        )
                        val hit = layout.hitTestGroup(change.position.x, change.position.y)
                        onSelectGroup(hit)
                        if (hit != null) {
                            draggingGroup = hit
                            dragPointerId = pid
                            lastX = change.position.x
                            lastY = change.position.y
                            onDraggingChanged(true)
                        }
                    } else if (!change.pressed && change.previousPressed && pid == dragPointerId) {
                        draggingGroup = null
                        dragPointerId = null
                        onDraggingChanged(false)
                    } else if (change.pressed && pid == dragPointerId) {
                        val group = draggingGroup ?: selectedGroupProvider()
                        if (group != null) {
                            val dxPx = change.position.x - lastX
                            val dyPx = change.position.y - lastY
                            lastX = change.position.x
                            lastY = change.position.y
                            if (dxPx != 0f || dyPx != 0f) {
                                val current = overridesProvider()[group]
                                onUpdateGroup(
                                    group,
                                    current.copy(
                                        dx = (current.dx + dxPx / safeW).coerceIn(-0.9f, 0.9f),
                                        dy = (current.dy + dyPx / safeH).coerceIn(-0.9f, 0.9f),
                                    ),
                                )
                            }
                        }
                    }
                    change.consume()
                }
            }
        }
    } finally {
        onDraggingChanged(false)
    }
}

private fun DrawScope.drawEditOutlines(
    layout: ControllerLayout,
    selectedGroup: ControlGroup?,
    palette: ControllerPalette,
    stroke: Stroke,
) {
    val pad = 6f
    for (group in ControlGroup.entries) {
        val b = layout.groupBounds(group) ?: continue
        val isSelected = group == selectedGroup
        drawRoundRect(
            color = if (isSelected) palette.controlPressed else palette.controlOutline.copy(alpha = 0.45f),
            topLeft = Offset(b.left - pad, b.top - pad),
            size = Size((b.right - b.left) + pad * 2f, (b.bottom - b.top) + pad * 2f),
            cornerRadius = CornerRadius(12f, 12f),
            style = stroke,
        )
    }
}

private class ControllerDrawCache(strokeWidthPx: Float) {
    var lastW = -1f
    var lastH = -1f
    var lastInsets = SafeInsets.ZERO
    var lastMode = ""
    var lastOverrides = LayoutOverrides.DEFAULT
    var layout = ControllerLayout.EMPTY

    val outlineStroke = Stroke(width = strokeWidthPx)
    val labelPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        textAlign = Paint.Align.CENTER
        isFakeBoldText = true
    }

    fun layoutFor(
        w: Float,
        h: Float,
        insets: SafeInsets,
        activeMode: String,
        overrides: LayoutOverrides = LayoutOverrides.DEFAULT,
    ): ControllerLayout {
        if (w != lastW || h != lastH || insets != lastInsets || activeMode != lastMode || overrides != lastOverrides) {
            lastW = w
            lastH = h
            lastInsets = insets
            lastMode = activeMode
            lastOverrides = overrides
            layout = ControllerLayoutBuilder.build(w, h, insets, activeMode, overrides)
        }
        return layout
    }
}

private fun DrawScope.drawController(
    layout: ControllerLayout,
    snap: ControllerSnapshot,
    palette: ControllerPalette,
    cache: ControllerDrawCache,
    lightbarRgb: Triple<Int, Int, Int>?,
    lightbarHeightPx: Float,
    touchDotRadiusPx: Float,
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

    // 3b. DualSense Touchpad + Lightbar accent bar (drawn before buttons so TP Click pill renders on top)
    val tp = layout.touchpad
    if (tp != null) {
        drawTouchpad(
            tp = tp,
            snap = snap,
            palette = palette,
            stroke = cache.outlineStroke,
            lightbarRgb = lightbarRgb,
            lightbarHeightPx = lightbarHeightPx,
            touchDotRadiusPx = touchDotRadiusPx,
        )
    }

    // 4. Buttons (A/B/X/Y, LB/RB, Back/Home/Start, L3/R3, TP Click)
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

private fun DrawScope.drawTouchpad(
    tp: TouchpadZone,
    snap: ControllerSnapshot,
    palette: ControllerPalette,
    stroke: Stroke,
    lightbarRgb: Triple<Int, Int, Int>?,
    lightbarHeightPx: Float,
    touchDotRadiusPx: Float,
) {
    val w = tp.right - tp.left
    val h = tp.bottom - tp.top
    val corner = CornerRadius(h * 0.08f, h * 0.08f)
    drawOutlinedRoundRect(
        topLeft = Offset(tp.left, tp.top),
        rectSize = Size(w, h),
        cornerRadius = corner,
        fill = palette.controlFill.copy(alpha = 0.65f),
        outline = palette.controlOutline,
        stroke = stroke,
    )
    val barColor = if (lightbarRgb != null) {
        Color(
            red = lightbarRgb.first.coerceIn(0, 255),
            green = lightbarRgb.second.coerceIn(0, 255),
            blue = lightbarRgb.third.coerceIn(0, 255),
        )
    } else {
        palette.controlOutline.copy(alpha = 0.55f)
    }
    drawRoundRect(
        color = barColor,
        topLeft = Offset(tp.left + w * 0.06f, tp.top + lightbarHeightPx * 0.5f),
        size = Size(w * 0.88f, lightbarHeightPx),
        cornerRadius = CornerRadius(lightbarHeightPx * 0.5f, lightbarHeightPx * 0.5f),
    )
    drawTouchPoint(tp, snap.touch0, palette.stickKnobActive, touchDotRadiusPx)
    drawTouchPoint(tp, snap.touch1, palette.stickKnobActive, touchDotRadiusPx)
}

private fun DrawScope.drawTouchPoint(tp: TouchpadZone, pt: TouchpadPoint, color: Color, radius: Float) {
    if (!pt.active) return
    val px = tp.left + (pt.x.toFloat() / 1919f) * (tp.right - tp.left)
    val py = tp.top + (pt.y.toFloat() / 1079f) * (tp.bottom - tp.top)
    drawCircle(color = color.copy(alpha = 0.65f), radius = radius, center = Offset(px, py))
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
