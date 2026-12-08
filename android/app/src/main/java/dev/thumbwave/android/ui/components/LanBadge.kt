package dev.thumbwave.android.ui.components

import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import dev.thumbwave.android.ui.theme.Dimens

/**
 * Small container-coloured pill for short status labels ("LAN", "USB", ...).
 */
@Composable
fun LanBadge(text: String = "LAN", modifier: Modifier = Modifier) {
    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(Dimens.BadgeCorner),
        color = MaterialTheme.colorScheme.primaryContainer,
    ) {
        Text(
            text = text,
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onPrimaryContainer,
            modifier = Modifier.padding(
                horizontal = Dimens.BadgePaddingH,
                vertical = Dimens.BadgePaddingV,
            ),
        )
    }
}
