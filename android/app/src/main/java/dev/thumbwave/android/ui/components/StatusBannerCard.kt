package dev.thumbwave.android.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import dev.thumbwave.android.session.SessionStatusBanner
import dev.thumbwave.android.ui.theme.Dimens

/**
 * Session status card, coloured by error/active state with controller and disconnect actions.
 */
@Composable
fun StatusBannerCard(
    banner: SessionStatusBanner,
    isActive: Boolean,
    showDisconnect: Boolean,
    onDisconnect: () -> Unit,
    onOpenController: () -> Unit,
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
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(Dimens.CardPadding),
            verticalArrangement = Arrangement.spacedBy(Dimens.RowSpacing),
        ) {
            Column(modifier = Modifier.fillMaxWidth()) {
                Text(text = banner.title, style = MaterialTheme.typography.titleMedium)
                Text(text = banner.message, style = MaterialTheme.typography.bodyMedium)
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(Dimens.BadgeSpacing, Alignment.End),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (showDisconnect) {
                    TextButton(
                        onClick = onDisconnect,
                        colors = ButtonDefaults.textButtonColors(contentColor = contentColor),
                        modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                    ) {
                        Text("Disconnect")
                    }
                }
                if (isActive) {
                    Button(
                        onClick = onOpenController,
                        modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                    ) {
                        Text("Open Controller")
                    }
                } else {
                    OutlinedButton(
                        onClick = onOpenController,
                        modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                    ) {
                        Text("Test Controller")
                    }
                }
            }
        }
    }
}
