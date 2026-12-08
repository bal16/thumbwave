package dev.thumbwave.android.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import dev.thumbwave.android.session.SessionStatusBanner
import dev.thumbwave.android.ui.theme.Dimens

/**
 * Session status card, coloured by error/active state with an optional disconnect action.
 */
@Composable
fun StatusBannerCard(
    banner: SessionStatusBanner,
    isActive: Boolean,
    showDisconnect: Boolean,
    onDisconnect: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val containerColor = when {
        banner.isError -> MaterialTheme.colorScheme.errorContainer
        isActive -> MaterialTheme.colorScheme.primaryContainer
        else -> MaterialTheme.colorScheme.surfaceVariant
    }
    val contentColor = when {
        banner.isError -> MaterialTheme.colorScheme.onErrorContainer
        isActive -> MaterialTheme.colorScheme.onPrimaryContainer
        else -> MaterialTheme.colorScheme.onSurfaceVariant
    }

    Card(
        modifier = modifier.fillMaxWidth(),
        shape = Dimens.CardShape,
        colors = CardDefaults.cardColors(
            containerColor = containerColor,
            contentColor = contentColor,
        ),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(Dimens.CardPadding),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(text = banner.title, style = MaterialTheme.typography.titleMedium)
                Text(text = banner.message, style = MaterialTheme.typography.bodyMedium)
            }
            if (showDisconnect) {
                TextButton(
                    onClick = onDisconnect,
                    modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                ) {
                    Text("Disconnect")
                }
            }
        }
    }
}
