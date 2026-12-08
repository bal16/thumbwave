package dev.thumbwave.android.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import dev.thumbwave.android.ui.theme.Dimens

/**
 * Pairing card: QR scan shortcut plus manual `thumbwave://pair` URI entry.
 */
@Composable
fun PairHostCard(
    uri: String,
    onUriChange: (String) -> Unit,
    error: String?,
    onScanQr: () -> Unit,
    onPair: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = Dimens.CardShape,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(Dimens.CardPadding),
            verticalArrangement = Arrangement.spacedBy(Dimens.RowSpacing),
        ) {
            Text(
                text = "Pair a Linux Host",
                style = MaterialTheme.typography.titleMedium,
            )
            Button(
                onClick = onScanQr,
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = Dimens.MinTouchTarget),
            ) {
                Text("Scan QR Code")
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(Dimens.RowSpacing),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                OutlinedTextField(
                    value = uri,
                    onValueChange = onUriChange,
                    label = { Text("thumbwave://pair?...") },
                    singleLine = true,
                    modifier = Modifier.weight(1f),
                )
                Button(
                    onClick = { if (uri.isNotBlank()) onPair() },
                    enabled = uri.isNotBlank(),
                    modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                ) {
                    Text("Pair")
                }
            }
            if (!error.isNullOrBlank()) {
                Text(
                    text = error,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                )
            }
        }
    }
}
