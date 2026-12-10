package dev.thumbwave.android.session

import android.content.Context
import androidx.datastore.core.DataStore
import androidx.datastore.core.handlers.ReplaceFileCorruptionHandler
import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.emptyPreferences
import androidx.datastore.preferences.core.stringPreferencesKey
import com.southernstorm.noise.protocol.Noise
import java.io.File
import java.util.Base64
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json

@Serializable
private data class StoredAddress(val host: String, val port: Int)

@Serializable
private data class StoredHost(
    val hostId: String,
    val hostName: String,
    val addresses: List<StoredAddress>,
    val hostStaticPubB64: String,
)

/**
 * App-private Jetpack DataStore persistence for the Client's static X25519 private key and
 * paired [HostEndpoint] list. Implements [TrustStore] with an in-memory cache kept in sync
 * with DataStore.
 */
class DataStoreClientStore(private val dataStore: DataStore<Preferences>, private val scope: CoroutineScope) :
    TrustStore {

    private val lock = Any()
    private val writeMutex = Mutex()
    private val hostsById = LinkedHashMap<String, HostEndpoint>()
    private val _pairedHosts = MutableStateFlow<List<HostEndpoint>>(emptyList())
    val pairedHosts: StateFlow<List<HostEndpoint>> = _pairedHosts.asStateFlow()

    @Volatile
    private var cachedPrivKey: ByteArray? = null

    @Volatile
    private var initialized: Boolean = false

    @Volatile
    private var lastWriteJob: Job? = null

    suspend fun initialize() {
        if (initialized) return
        writeMutex.withLock {
            if (initialized) return@withLock
            val prefs = dataStore.data.first()
            val privB64 = prefs[KEY_CLIENT_PRIV]
            if (!privB64.isNullOrBlank()) {
                runCatching { Base64.getUrlDecoder().decode(privB64) }
                    .getOrNull()
                    ?.takeIf { it.size == KEY_LEN }
                    ?.let { cachedPrivKey = it }
            }
            val rawHosts = prefs[KEY_PAIRED_HOSTS]
            val loaded = decodeHosts(rawHosts)
            synchronized(lock) {
                // Preserve any in-memory additions that arrived before initial load completed.
                for (h in loaded) {
                    hostsById.putIfAbsent(h.hostId, h)
                }
                _pairedHosts.value = hostsById.values.toList()
            }
            initialized = true
        }
    }

    suspend fun loadOrCreatePrivateKey(): ByteArray {
        cachedPrivKey?.let { return it.copyOf() }
        return writeMutex.withLock {
            cachedPrivKey?.let { return@withLock it.copyOf() }
            val prefs = dataStore.data.first()
            val existing = prefs[KEY_CLIENT_PRIV]
                ?.let { runCatching { Base64.getUrlDecoder().decode(it) }.getOrNull() }
                ?.takeIf { it.size == KEY_LEN }
            if (existing != null) {
                cachedPrivKey = existing
                return@withLock existing.copyOf()
            }
            val fresh = generateX25519PrivateKey()
            val encoded = Base64.getUrlEncoder().withoutPadding().encodeToString(fresh)
            dataStore.edit { it[KEY_CLIENT_PRIV] = encoded }
            cachedPrivKey = fresh
            fresh.copyOf()
        }
    }

    override fun isTrusted(hostId: String): Boolean = synchronized(lock) { hostsById.containsKey(hostId) }

    override fun markTrusted(host: HostEndpoint) {
        synchronized(lock) {
            hostsById[host.hostId] = host
            _pairedHosts.value = hostsById.values.toList()
        }
        schedulePersist()
    }

    override fun clearTrust(hostId: String) {
        synchronized(lock) {
            if (hostsById.remove(hostId) == null) return
            _pairedHosts.value = hostsById.values.toList()
        }
        schedulePersist()
    }

    fun updateHostAddresses(hostId: String, addresses: List<HostAddress>) {
        if (addresses.isEmpty()) return
        synchronized(lock) {
            val existing = hostsById[hostId] ?: return
            if (existing.addresses == addresses) return
            hostsById[hostId] = existing.copy(addresses = addresses)
            _pairedHosts.value = hostsById.values.toList()
        }
        schedulePersist()
    }

    suspend fun awaitPendingWrites() {
        lastWriteJob?.join()
        // Wait for any in-flight mutex write to finish.
        writeMutex.withLock {}
    }

    private fun schedulePersist() {
        lastWriteJob = scope.launch {
            writeMutex.withLock {
                // Always read the latest in-memory snapshot under writeMutex so out-of-order
                // coroutines can never overwrite newer state with a stale snapshot.
                val latest = synchronized(lock) { hostsById.values.toList() }
                val encoded = encodeHosts(latest)
                dataStore.edit { it[KEY_PAIRED_HOSTS] = encoded }
            }
        }
    }

    private fun encodeHosts(hosts: List<HostEndpoint>): String {
        val stored = hosts.map { h ->
            StoredHost(
                hostId = h.hostId,
                hostName = h.hostName,
                addresses = h.addresses.map { StoredAddress(it.host, it.port) },
                hostStaticPubB64 = Base64.getUrlEncoder().withoutPadding().encodeToString(h.hostStaticPub),
            )
        }
        return json.encodeToString(stored)
    }

    private fun decodeHosts(raw: String?): List<HostEndpoint> {
        if (raw.isNullOrBlank()) return emptyList()
        val stored = runCatching { json.decodeFromString<List<StoredHost>>(raw) }.getOrNull()
            ?: return emptyList()
        return stored.mapNotNull { h ->
            val pub = runCatching { Base64.getUrlDecoder().decode(h.hostStaticPubB64) }.getOrNull()
                ?.takeIf { it.size == KEY_LEN }
                ?: return@mapNotNull null
            val addrs = h.addresses
                .filter { it.host.isNotBlank() && it.port in 1..65535 }
                .map { HostAddress(it.host, it.port) }
            if (addrs.isEmpty()) return@mapNotNull null
            HostEndpoint(
                hostId = h.hostId,
                hostName = h.hostName,
                addresses = addrs,
                hostStaticPub = pub,
            )
        }
    }

    private fun generateX25519PrivateKey(): ByteArray {
        val dh = Noise.createDH("25519")
        try {
            dh.generateKeyPair()
            val priv = ByteArray(dh.privateKeyLength)
            dh.getPrivateKey(priv, 0)
            return priv
        } finally {
            dh.destroy()
        }
    }

    companion object {
        private const val KEY_LEN = 32
        private const val STORE_FILE_NAME = "thumbwave_client.preferences_pb"
        private val KEY_CLIENT_PRIV = stringPreferencesKey("client_static_priv_b64")
        private val KEY_PAIRED_HOSTS = stringPreferencesKey("paired_hosts_json")
        private val json = Json { ignoreUnknownKeys = true }

        fun createDataStore(context: Context, scope: CoroutineScope): DataStore<Preferences> =
            PreferenceDataStoreFactory.create(
                corruptionHandler = ReplaceFileCorruptionHandler { emptyPreferences() },
                scope = scope,
            ) {
                File(context.applicationContext.filesDir, "datastore/$STORE_FILE_NAME")
            }

        fun create(context: Context, scope: CoroutineScope): DataStoreClientStore =
            DataStoreClientStore(createDataStore(context, scope), scope)
    }
}
