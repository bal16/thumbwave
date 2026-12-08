package dev.thumbwave.android.ui

/**
 * Ratios and stroke widths for the Canvas-rendered gamepad. Values are fractions of the zone they
 * belong to unless the name ends with `Dp`.
 */
internal object ControllerMetrics {
    val StrokeDp = 1.5f
    val CircleLabelRatio = 0.72f
    val StickTravelRatio = 0.65f
    val StickKnobRatio = 0.38f
    val DpadArmRatio = 0.34f
    val DpadCornerRatio = 0.35f
    val DpadIdleAlpha = 0.35f
    val DpadArmOffset = 0.88f
    val DpadArmLength = 0.62f
    val DpadArmNear = 0.26f
    val PillLabelRatio = 0.85f
    val PillLabelMaxWidth = 1.55f
}
