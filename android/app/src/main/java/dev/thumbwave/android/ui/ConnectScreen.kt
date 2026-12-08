package dev.thumbwave.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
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
import androidx.compose.ui.unit.dp
import dev.thumbwave.android.net.DiscoveredHost
import dev.thumbwave.android.session.ConnectUiMapper
import dev.thumbwave.android.session.HostEndpoint
import dev.thumbwave.android.session.PairedHostItem
import dev.thumbwave.android.session.SessionState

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
                start = innerPadding.calculateStartPadding(layoutDirection) + 16.dp,
                top = innerPadding.calculateTopPadding() + 12.dp,
                end = innerPadding.calculateEndPadding(layoutDirection) + 16.dp,
                bottom = innerPadding.calculateBottomPadding() + 16.dp,
            ),
            verticalArrangement = Arrangement.spacedBy(12.dp),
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
                        modifier = Modifier.heightIn(min = 48.dp),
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
                    shape = RoundedCornerShape(12.dp),
                    colors = CardDefaults.cardColors(
                        containerColor = containerColor,
                        contentColor = contentColor,
                    ),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(14.dp),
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
                                modifier = Modifier.heightIn(min = 48.dp),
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
                    shape = RoundedCornerShape(12.dp),
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(14.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Text(
                            text = "Pair a Linux Host",
                            style = MaterialTheme.typography.titleMedium,
                        )
                        Button(
                            onClick = onScanQr,
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(min = 48.dp),
                        ) {
                            Text("Scan QR Code")
                        }
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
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
                                modifier = Modifier.heightIn(min = 48.dp),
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
                Text(
                    text = "Paired Hosts (${merged.pairedItems.size})",
                    style = MaterialTheme.typography.titleMedium,
                )
            }

            if (merged.pairedItems.isEmpty()) {
                item(key = "paired_empty", contentType = "empty") {
                    Text(
                        text = "No paired Hosts yet. Run thumbwavectl pair on your PC.",
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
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
                Spacer(modifier = Modifier.height(4.dp))
                Text(
                    text = "Discovered on LAN (${merged.unpairedDiscovered.size})",
                    style = MaterialTheme.typography.titleMedium,
                )
            }

            if (merged.unpairedDiscovered.isEmpty()) {
                item(key = "discovered_empty", contentType = "empty") {
                    Text(
                        text = "Scanning _thumbwave._tcp on local network...",
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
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
private fun PairedHostRow(
    item: PairedHostItem,
    onConnect: () -> Unit,
    onForget: () -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(12.dp),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(14.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Row(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = item.endpoint.hostName,
                        style = MaterialTheme.typography.titleMedium,
                    )
                    if (item.isOnline) {
                        Surface(
                            shape = RoundedCornerShape(6.dp),
                            color = MaterialTheme.colorScheme.primaryContainer,
                        ) {
                            Text(
                                text = "LAN",
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onPrimaryContainer,
                                modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                            )
                        }
                    }
                }
                Text(
                    text = item.endpoint.addresses.joinToString(", ") { "${it.host}:${it.port}" },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            TextButton(
                onClick = onForget,
                modifier = Modifier.heightIn(min = 48.dp),
            ) {
                Text("Forget")
            }
            Button(
                onClick = onConnect,
                modifier = Modifier.heightIn(min = 48.dp),
            ) {
                Text("Connect")
            }
        }
    }
}

@Composable
private fun DiscoveredHostRow(
    host: DiscoveredHost,
    onScanQr: () -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(12.dp),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(14.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(text = host.hostName, style = MaterialTheme.typography.titleMedium)
                Text(
                    text = host.addresses.joinToString(", ") { "${it.host}:${it.port}" } +
                        " • Run thumbwavectl pair to connect",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            OutlinedButton(
                onClick = onScanQr,
                modifier = Modifier.heightIn(min = 48.dp),
            ) {
                Text("Pair")
            }
        }
    }
}
