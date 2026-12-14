package dev.thumbwave.android.session

import dev.thumbwave.android.net.DiscoveredHost

data class PairedHostItem(val endpoint: HostEndpoint, val isOnline: Boolean)

data class MergedHostLists(val pairedItems: List<PairedHostItem>, val unpairedDiscovered: List<DiscoveredHost>)

data class SessionStatusBanner(val title: String, val message: String, val isError: Boolean)

/**
 * Pure presentation mapper correlating paired hosts with mDNS LAN discoveries and formatting
 * [SessionState] into clear status and error banners.
 */
object ConnectUiMapper {

    fun mergeHosts(paired: List<HostEndpoint>, discovered: List<DiscoveredHost>): MergedHostLists {
        val discoveredByPk = LinkedHashMap<String, DiscoveredHost>()
        for (d in discovered) {
            discoveredByPk[d.pkFingerprint] = d
        }
        val pairedIds = HashSet<String>(paired.size)
        val pairedItems = paired.map { host ->
            pairedIds.add(host.hostId)
            val live = discoveredByPk[host.hostId]
            if (live != null) {
                val mergedAddrs = LinkedHashSet<HostAddress>().apply {
                    addAll(live.addresses)
                    addAll(host.addresses)
                }.toList()
                PairedHostItem(
                    endpoint = host.copy(
                        hostName = live.hostName.ifBlank { host.hostName },
                        addresses = mergedAddrs,
                    ),
                    isOnline = true,
                )
            } else {
                PairedHostItem(endpoint = host, isOnline = false)
            }
        }
        val unpaired = discovered.filter { it.pkFingerprint !in pairedIds }
        return MergedHostLists(pairedItems = pairedItems, unpairedDiscovered = unpaired)
    }

    fun statusBanner(state: SessionState): SessionStatusBanner = when (state) {
        is SessionState.Disconnected -> when (state.reason) {
            DisconnectReason.NONE -> SessionStatusBanner(
                title = "Not connected",
                message = "Scan a QR code from thumbwavectl pair or pick a paired Host.",
                isError = false,
            )
            DisconnectReason.USER_DISCONNECT -> SessionStatusBanner(
                title = "Disconnected",
                message = "Tap a paired Host to reconnect.",
                isError = false,
            )
            DisconnectReason.APP_STOPPED -> SessionStatusBanner(
                title = "Paused",
                message = "Session closed while app was in background.",
                isError = false,
            )
            DisconnectReason.PAIRING_FAILED -> SessionStatusBanner(
                title = "Pairing failed",
                message =
                "Pairing token expired/invalid, or Host unreachable. " +
                    "Check LAN/USB and run thumbwavectl pair again.",
                isError = true,
            )
            DisconnectReason.CONNECTION_LOST -> SessionStatusBanner(
                title = "Connection lost",
                message = "Could not reach the Host. Check Wi-Fi or USB tethering.",
                isError = true,
            )
            DisconnectReason.PROTOCOL_ERROR -> SessionStatusBanner(
                title = "Protocol error",
                message = "Incompatible Host version or malformed message.",
                isError = true,
            )
        }
        is SessionState.Handshaking -> SessionStatusBanner(
            title = "Connecting",
            message = "Handshaking with ${state.host.hostName}...",
            isError = false,
        )
        is SessionState.Pairing -> SessionStatusBanner(
            title = "Pairing",
            message = "Verifying pairing token with ${state.host.hostName}...",
            isError = false,
        )
        is SessionState.Connected -> SessionStatusBanner(
            title = "Setting up controller",
            message = "Waiting for virtual gamepad slot on ${state.host.hostName}...",
            isError = false,
        )
        is SessionState.Active -> SessionStatusBanner(
            title = if (state.switching) "Switching controller" else "Connected",
            message = if (state.switching) {
                "Switching virtual controller on ${state.host.hostName}..."
            } else {
                "Playing on ${state.host.hostName} (Player ${state.slotIndex + 1}, ${state.activeMode})"
            },
            isError = false,
        )
        is SessionState.Reconnecting -> SessionStatusBanner(
            title = "Reconnecting",
            message = "Retrying ${state.host.hostName} (attempt ${state.attempt})...",
            isError = false,
        )
        is SessionState.PairingRequired -> SessionStatusBanner(
            title = "Re-pair required",
            message = "${state.host.hostName} rejected this device (${state.reason}). Please re-pair.",
            isError = true,
        )
    }

    fun fallbackBannerMessage(reason: String): String =
        "DualSense unavailable ($reason). Using Generic mode. Run thumbwavectl doctor on your PC."

    fun isActive(state: SessionState): Boolean = state is SessionState.Active

    /** Disconnect is only offered while a session exists or is being established. */
    fun canDisconnect(state: SessionState): Boolean =
        state !is SessionState.Disconnected && state !is SessionState.PairingRequired
}
