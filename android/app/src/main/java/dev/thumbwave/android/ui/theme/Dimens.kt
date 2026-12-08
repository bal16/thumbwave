package dev.thumbwave.android.ui.theme

import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.unit.dp

/**
 * Single source for spacing, corner and touch-target values used by the Compose UI.
 */
object Dimens {
    val ScreenPadding = 16.dp
    val ScreenPaddingTop = 12.dp
    val CardPadding = 14.dp
    val ListItemSpacing = 12.dp
    val RowSpacing = 10.dp
    val BadgeSpacing = 8.dp
    val SectionSpacing = 4.dp
    val BadgePaddingH = 6.dp
    val BadgePaddingV = 2.dp
    val BadgeCorner = 6.dp
    val MinTouchTarget = 48.dp

    /** Matches the Material 3 `shapes.medium` default (12dp). */
    val CardShape = RoundedCornerShape(12.dp)
}
