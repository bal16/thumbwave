package dev.thumbwave.android.ui

import androidx.compose.foundation.layout.Arrangement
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
import dev.thumbwave.android.session.ProfileSyncState
import dev.thumbwave.android.session.SessionState
import dev.thumbwave.android.ui.components.EmptyStateText
import dev.thumbwave.android.ui.components.HostCard
import dev.thumbwave.android.ui.components.LanBadge
import dev.thumbwave.android.ui.components.PairHostCard
import dev.thumbwave.android.ui.components.ProfileSelectorCard
import dev.thumbwave.android.ui.components.SectionHeader
import dev.thumbwave.android.ui.components.StatusBannerCard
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
    onOpenSettings: () -> Unit,
    modifier: Modifier = Modifier,
    onOpenDiagnostics: () -> Unit = {},
    profileState: ProfileSyncState? = null,
    onSelectProfile: (String) -> Unit = {},
    onDismissFallback: () -> Unit = {},
) {
    var manualUri by rememberSaveable { mutableStateOf("") }
    ConnectContent(
        sessionState = sessionState,
        pairedHosts = pairedHosts,
        discoveredHosts = discoveredHosts,
        pairingError = pairingError,
        onScanQr = onScanQr,
        onPairUri = onPairUri,
        onConnectHost = onConnectHost,
        onForgetHost = onForgetHost,
        onDisconnect = onDisconnect,
        onOpenController = onOpenController,
        onOpenSettings = onOpenSettings,
        manualUri = manualUri,
        onManualUriChange = { manualUri = it },
        modifier = modifier,
        onOpenDiagnostics = onOpenDiagnostics,
        profileState = profileState,
        onSelectProfile = onSelectProfile,
        onDismissFallback = onDismissFallback,
    )
}

@Composable
private fun ConnectContent(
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
    onOpenSettings: () -> Unit,
    manualUri: String,
    onManualUriChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    onOpenDiagnostics: () -> Unit = {},
    profileState: ProfileSyncState? = null,
    onSelectProfile: (String) -> Unit = {},
    onDismissFallback: () -> Unit = {},
) {
    val banner = remember(sessionState) { ConnectUiMapper.statusBanner(sessionState) }
    val fallbackReason = (sessionState as? SessionState.Active)?.fallbackReason
    val merged = remember(pairedHosts, discoveredHosts) {
        ConnectUiMapper.mergeHosts(pairedHosts, discoveredHosts)
    }
    val layoutDirection = LocalLayoutDirection.current
    val isActive = ConnectUiMapper.isActive(sessionState)
    val canDisconnect = ConnectUiMapper.canDisconnect(sessionState)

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
                    Row {
                        TextButton(
                            onClick = onOpenDiagnostics,
                            modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                        ) {
                            Text("Diagnostics")
                        }
                        TextButton(
                            onClick = onOpenSettings,
                            modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                        ) {
                            Text("Settings")
                        }
                    }
                }
            }

            item(key = "status", contentType = "status") {
                StatusBannerCard(
                    banner = banner,
                    isActive = isActive,
                    showDisconnect = canDisconnect,
                    onDisconnect = onDisconnect,
                    onOpenController = onOpenController,
                )
            }

            if (fallbackReason != null) {
                item(key = "fallback_banner", contentType = "fallback_banner") {
                    FallbackBannerCard(
                        reason = fallbackReason,
                        onDismiss = onDismissFallback,
                    )
                }
            }

            if (isActive && profileState != null) {
                item(key = "profile_selector", contentType = "profile_selector") {
                    ProfileSelectorCard(
                        title = "Active Profile",
                        profileState = profileState,
                        onSelectProfile = onSelectProfile,
                    )
                }
            }

            item(key = "pair", contentType = "pair") {
                PairHostCard(
                    uri = manualUri,
                    onUriChange = onManualUriChange,
                    error = pairingError,
                    onScanQr = onScanQr,
                    onPair = { onPairUri(manualUri) },
                )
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
private fun FallbackBannerCard(reason: String, onDismiss: () -> Unit, modifier: Modifier = Modifier) {
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = Dimens.CardShape,
        colors = CardDefaults.cardColors(
            containerColor = MaterialTheme.colorScheme.errorContainer,
            contentColor = MaterialTheme.colorScheme.onErrorContainer,
        ),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = Dimens.CardPadding, vertical = Dimens.RowSpacing),
            horizontalArrangement = Arrangement.spacedBy(Dimens.RowSpacing),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = ConnectUiMapper.fallbackBannerMessage(reason),
                style = MaterialTheme.typography.bodySmall,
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
private fun PairedHostRow(
    item: PairedHostItem,
    onConnect: () -> Unit,
    onForget: () -> Unit,
    modifier: Modifier = Modifier,
) {
    HostCard(
        modifier = modifier,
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
private fun DiscoveredHostRow(host: DiscoveredHost, onScanQr: () -> Unit, modifier: Modifier = Modifier) {
    HostCard(
        modifier = modifier,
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
