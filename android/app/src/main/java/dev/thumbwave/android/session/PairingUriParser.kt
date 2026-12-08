package dev.thumbwave.android.session

import java.net.URLDecoder
import java.nio.charset.StandardCharsets
import java.util.Base64

data class ParsedPairingUri(
    val endpoint: HostEndpoint,
    val token: String,
) {
    override fun toString(): String =
        "ParsedPairingUri(hostId=${endpoint.hostId}, hostName=${endpoint.hostName}, " +
            "addresses=${endpoint.addresses}, token=<redacted>)"
}

/**
 * Parses `thumbwave://pair?v=0&host=...&pk=...&tok=...&name=...` URIs per docs/PROTOCOL.md §2.1.
 */
object PairingUriParser {
    private const val PREFIX = "thumbwave://pair?"
    private const val SUPPORTED_VERSION = 0
    private const val PUBKEY_BYTES = 32
    private const val FINGERPRINT_BYTES = 8

    fun parse(raw: String): Result<ParsedPairingUri> = runCatching {
        val trimmed = raw.trim()
        require(trimmed.isNotEmpty()) { "Pairing URI is empty" }
        require(!trimmed.any { it.isWhitespace() }) { "Malformed pairing URI" }
        require(trimmed.startsWith(PREFIX)) { "Unsupported URI (expected thumbwave://pair?...)" }

        val rawQuery = trimmed.substring(PREFIX.length)
        val params = parseQuery(rawQuery)
        val version = params["v"]?.toIntOrNull()
            ?: throw IllegalArgumentException("Missing or invalid protocol version")
        require(version == SUPPORTED_VERSION) { "Unsupported protocol version: $version" }

        val rawHosts = params["host"]?.trim().orEmpty()
        require(rawHosts.isNotEmpty()) { "Missing host address" }
        val addresses = rawHosts.split(',')
            .map { it.trim() }
            .filter { it.isNotEmpty() }
            .map { parseHostPort(it) }
        require(addresses.isNotEmpty()) { "No valid host addresses found" }

        val pkStr = params["pk"]?.trim().orEmpty()
        require(pkStr.isNotEmpty()) { "Missing host public key" }
        val pubKey = try {
            Base64.getUrlDecoder().decode(pkStr)
        } catch (e: IllegalArgumentException) {
            throw IllegalArgumentException("Invalid base64url public key", e)
        }
        require(pubKey.size == PUBKEY_BYTES) { "Invalid host public key length: ${pubKey.size}" }

        val token = params["tok"]?.trim().orEmpty()
        require(token.isNotEmpty()) { "Missing pairing token" }

        val hostId = fingerprintFor(pubKey)
        val hostName = params["name"]?.trim()?.takeIf { it.isNotEmpty() } ?: addresses.first().host

        ParsedPairingUri(
            endpoint = HostEndpoint(
                hostId = hostId,
                hostName = hostName,
                addresses = addresses,
                hostStaticPub = pubKey,
            ),
            token = token,
        )
    }

    fun fingerprintFor(hostStaticPub: ByteArray): String {
        require(hostStaticPub.size == PUBKEY_BYTES) { "Expected 32-byte host public key" }
        return Base64.getUrlEncoder().withoutPadding()
            .encodeToString(hostStaticPub.copyOf(FINGERPRINT_BYTES))
    }

    private fun parseQuery(rawQuery: String): Map<String, String> {
        if (rawQuery.isEmpty()) return emptyMap()
        val out = LinkedHashMap<String, String>()
        for (pair in rawQuery.split('&')) {
            if (pair.isEmpty()) continue
            val eq = pair.indexOf('=')
            if (eq <= 0) continue
            val key = decodeComponent(pair.substring(0, eq))
            val value = decodeComponent(pair.substring(eq + 1))
            out[key] = value
        }
        return out
    }

    private fun decodeComponent(s: String): String = try {
        URLDecoder.decode(s, StandardCharsets.UTF_8.name())
    } catch (_: IllegalArgumentException) {
        throw IllegalArgumentException("Malformed percent-encoding in pairing URI")
    }

    private fun parseHostPort(raw: String): HostAddress {
        val host: String
        val portStr: String
        if (raw.startsWith("[")) {
            val closeBracket = raw.indexOf(']')
            require(closeBracket > 1 && closeBracket + 2 <= raw.length && raw[closeBracket + 1] == ':') {
                "Invalid IPv6 host:port: $raw"
            }
            host = raw.substring(1, closeBracket)
            portStr = raw.substring(closeBracket + 2)
        } else {
            val colon = raw.lastIndexOf(':')
            require(colon > 0 && colon < raw.length - 1) { "Invalid host:port: $raw" }
            host = raw.substring(0, colon)
            portStr = raw.substring(colon + 1)
        }
        require(host.isNotBlank()) { "Blank host in $raw" }
        val port = portStr.toIntOrNull()
            ?: throw IllegalArgumentException("Invalid port in $raw")
        require(port in 1..65535) { "Port out of range: $port" }
        return HostAddress(host = host, port = port)
    }
}
