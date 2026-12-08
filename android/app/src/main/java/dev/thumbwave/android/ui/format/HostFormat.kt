package dev.thumbwave.android.ui.format

import dev.thumbwave.android.session.HostAddress

/**
 * Renders host addresses as `host:port`, comma separated.
 */
fun formatAddresses(addresses: List<HostAddress>): String = addresses.joinToString(", ") { "${it.host}:${it.port}" }
