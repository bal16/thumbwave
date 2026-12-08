package dev.thumbwave.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalLayoutDirection
import dev.thumbwave.android.net.DiscoveredHost
import dev.thumbwave.android.session.ConnectUiMapper
import dev.thumbwave.android.session.HostEndpoint
import dev.thumbwave.android.session.PairedHostItem
import dev.thumbwave.android.session.SessionState
import dev.thumbwave.android.ui.components.EmptyStateText
import dev.thumbwave.android.ui.components.HostCard
import dev.thumbwave.android.ui.components.LanBadge
import dev.thumbwave.android.ui.components.SectionHeader
import dev.thumbwave.android.ui.format.formatAddresses
import dev.thumbwave.android.ui.theme.Dimens

@Composable
fun ConnectScreen(
    sessionState: SessionState,
    pairedHosts: List<HostEndpoint>,
    discoveredHosts: List<DiscoveredHost>,
    pairingError: String?,
    onScanQr: () -> Unit,
    onPairUri: (String) -> Unit,
    onConnectHost: (HostEndpoint) -> Unit,
    onForgetHost: (String) -> Unit,
    onDisconnect: () -> Unit,
    onOpenController: () -> Unit,
    modifier: Modifier = Modifier,
) {
    var manualUri by rememberSaveable { mutableStateOf("") }
    val banner = remember(sessionState) { ConnectUiMapper.statusBanner(sessionState) }
    val merged = remember(pairedHosts, discoveredHosts) {
        ConnectUiMapper.mergeHosts(pairedHosts, discoveredHosts)
    }
    val layoutDirection = LocalLayoutDirection.current
    val isBusyOrActive = sessionState !is SessionState.Disconnected &&
        sessionState !is SessionState.PairingRequired

    Scaffold(
        modifier = modifier.fillMaxSize(),
        contentWindowInsets = WindowInsets.safeDrawing,
    ) { innerPadding ->
        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .consumeWindowInsets(innerPadding),
            contentPadding = PaddingValues(
                start = innerPadding.calculateStartPadding(layoutDirection) + Dimens.ScreenPadding,
                top = innerPadding.calculateTopPadding() + Dimens.ScreenPaddingTop,
                end = innerPadding.calculateEndPadding(layoutDirection) + Dimens.ScreenPadding,
                bottom = innerPadding.calculateBottomPadding() + Dimens.ScreenPadding,
            ),
            verticalArrangement = Arrangement.spacedBy(Dimens.ListItemSpacing),
        ) {
            item(key = "header", contentType = "header") {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = "Thumbwave",
                        style = MaterialTheme.typography.headlineSmall,
                    )
                    OutlinedButton(
                        onClick = onOpenController,
                        modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                    ) {
                        Text(if (sessionState is SessionState.Active) "Open Controller" else "Test Controller")
                    }
                }
            }

            item(key = "status", contentType = "status") {
                val containerColor = when {
                    banner.isError -> MaterialTheme.colorScheme.errorContainer
                    sessionState is SessionState.Active -> MaterialTheme.colorScheme.primaryContainer
                    else -> MaterialTheme.colorScheme.surfaceVariant
                }
                val contentColor = when {
                    banner.isError -> MaterialTheme.colorScheme.onErrorContainer
                    sessionState is SessionState.Active -> MaterialTheme.colorScheme.onPrimaryContainer
                    else -> MaterialTheme.colorScheme.onSurfaceVariant
                }
                Card(
                    modifier = Modifier.fillMaxWidth(),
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
                        if (isBusyOrActive) {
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

            item(key = "pair", contentType = "pair") {
                Card(
                    modifier = Modifier.fillMaxWidth(),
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
                                value = manualUri,
                                onValueChange = { manualUri = it },
                                label = { Text("thumbwave://pair?...") },
                                singleLine = true,
                                modifier = Modifier.weight(1f),
                            )
                            Button(
                                onClick = {
                                    if (manualUri.isNotBlank()) {
                                        onPairUri(manualUri)
                                    }
                                },
                                enabled = manualUri.isNotBlank(),
                                modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                            ) {
                                Text("Pair")
                            }
                        }
                        if (!pairingError.isNullOrBlank()) {
                            Text(
                                text = pairingError,
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.error,
                            )
                        }
                    }
                }
            }

            item(key = "paired_header", contentType = "section_header") {
                SectionHeader(
                    title = "Paired Hosts",
                    count = merged.pairedItems.size,
                )
            }

            if (merged.pairedItems.isEmpty()) {
                item(key = "paired_empty", contentType = "empty") {
                    EmptyStateText(
                        text = "No paired Hosts yet. Run thumbwavectl pair on your PC.",
                    )
                }
            } else {
                items(
                    items = merged.pairedItems,
                    key = { "paired_${it.endpoint.hostId}" },
                    contentType = { "paired_host" },
                ) { item ->
                    PairedHostRow(
                        item = item,
                        onConnect = { onConnectHost(item.endpoint) },
                        onForget = { onForgetHost(item.endpoint.hostId) },
                    )
                }
            }

            item(key = "discovered_header", contentType = "section_header") {
                SectionHeader(
                    title = "Discovered on LAN",
                    count = merged.unpairedDiscovered.size,
                    topSpacing = Dimens.SectionSpacing,
                )
            }

            if (merged.unpairedDiscovered.isEmpty()) {
                item(key = "discovered_empty", contentType = "empty") {
                    EmptyStateText(
                        text = "Scanning _thumbwave._tcp on local network...",
                    )
                }
            } else {
                items(
                    items = merged.unpairedDiscovered,
                    key = { "mdns_${it.pkFingerprint}_${it.serviceName}" },
                    contentType = { "discovered_host" },
                ) { host ->
                    DiscoveredHostRow(host = host, onScanQr = onScanQr)
                }
            }
        }
    }
}

@Composable
private fun PairedHostRow(item: PairedHostItem, onConnect: () -> Unit, onForget: () -> Unit) {
    HostCard(
        title = item.endpoint.hostName,
        subtitle = formatAddresses(item.endpoint.addresses),
        badge = { if (item.isOnline) LanBadge() },
        actions = {
            TextButton(
                onClick = onForget,
                modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
            ) {
                Text("Forget")
            }
            Button(
                onClick = onConnect,
                modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
            ) {
                Text("Connect")
            }
        },
    )
}

@Composable
private fun DiscoveredHostRow(host: DiscoveredHost, onScanQr: () -> Unit) {
    HostCard(
        title = host.hostName,
        subtitle = formatAddresses(host.addresses) + " • Run thumbwavectl pair to connect",
        actions = {
            OutlinedButton(
                onClick = onScanQr,
                modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
            ) {
                Text("Pair")
            }
        },
    )
}
