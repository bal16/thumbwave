package dev.thumbwave.android.ui.components

import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/**
 * List section title, optionally suffixed with an item count.
 */
@Composable
fun SectionHeader(title: String, modifier: Modifier = Modifier, count: Int? = null, topSpacing: Dp = 0.dp) {
    Text(
        text = if (count != null) "$title ($count)" else title,
        style = MaterialTheme.typography.titleMedium,
        modifier = modifier.padding(top = topSpacing),
    )
}
