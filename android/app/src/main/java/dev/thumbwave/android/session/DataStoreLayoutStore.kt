package dev.thumbwave.android.session

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import dev.thumbwave.android.input.ControlGroup
import dev.thumbwave.android.input.GroupLayoutOverride
import dev.thumbwave.android.input.LayoutOverrides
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
private data class StoredGroupLayoutOverride(val dx: Float = 0f, val dy: Float = 0f, val scale: Float = 1f)

/**
 * App-private Jetpack DataStore persistence for per-profile controller layout overrides.
 * Shares the process-scoped [DataStore] instance and preserves in-memory updates made
 * before [initialize] finishes.
 */
class DataStoreLayoutStore(private val dataStore: DataStore<Preferences>, private val scope: CoroutineScope) {

    private val lock = Any()
    private val writeMutex = Mutex()
    private val _overridesByProfile = MutableStateFlow<Map<String, LayoutOverrides>>(emptyMap())
    val overridesByProfile: StateFlow<Map<String, LayoutOverrides>> = _overridesByProfile.asStateFlow()

    @Volatile
    private var initialized: Boolean = false

    private var locallyModified: Boolean = false

    @Volatile
    private var lastWriteJob: Job? = null

    suspend fun initialize() {
        if (initialized) return
        writeMutex.withLock {
            if (initialized) return@withLock
            val prefs = dataStore.data.first()
            val loaded = decodeOverrides(prefs[KEY_PROFILE_LAYOUTS_JSON])
            synchronized(lock) {
                if (!locallyModified) {
                    _overridesByProfile.value = loaded
                }
            }
            initialized = true
        }
    }

    fun forProfile(profileId: String?): LayoutOverrides {
        val key = normalizeProfileId(profileId)
        return _overridesByProfile.value[key] ?: LayoutOverrides.DEFAULT
    }

    fun save(profileId: String?, overrides: LayoutOverrides) {
        val key = normalizeProfileId(profileId)
        val clean = overrides.sanitized()
        synchronized(lock) {
            locallyModified = true
            val next = _overridesByProfile.value.toMutableMap()
            if (clean.isEmpty) {
                next.remove(key)
            } else {
                next[key] = clean
            }
            _overridesByProfile.value = next
        }
        schedulePersist()
    }

    fun reset(profileId: String?) {
        save(profileId, LayoutOverrides.DEFAULT)
    }

    suspend fun awaitPendingWrites() {
        lastWriteJob?.join()
        writeMutex.withLock {}
    }

    private fun schedulePersist() {
        lastWriteJob = scope.launch {
            writeMutex.withLock {
                val snapshot = synchronized(lock) { _overridesByProfile.value }
                val encoded = encodeOverrides(snapshot)
                dataStore.edit { prefs ->
                    if (encoded == null) {
                        prefs.remove(KEY_PROFILE_LAYOUTS_JSON)
                    } else {
                        prefs[KEY_PROFILE_LAYOUTS_JSON] = encoded
                    }
                }
            }
        }
    }

    private fun encodeOverrides(map: Map<String, LayoutOverrides>): String? {
        if (map.isEmpty()) return null
        val wire = LinkedHashMap<String, Map<String, StoredGroupLayoutOverride>>(map.size)
        for ((profileId, layout) in map) {
            if (layout.isEmpty) continue
            val groups = LinkedHashMap<String, StoredGroupLayoutOverride>(layout.groups.size)
            for ((group, ov) in layout.groups) {
                val clean = ov.sanitized()
                if (!clean.isDefault) {
                    groups[group.name] = StoredGroupLayoutOverride(clean.dx, clean.dy, clean.scale)
                }
            }
            if (groups.isNotEmpty()) {
                wire[profileId] = groups
            }
        }
        return if (wire.isEmpty()) null else json.encodeToString(wire)
    }

    private fun decodeOverrides(raw: String?): Map<String, LayoutOverrides> {
        if (raw.isNullOrBlank()) return emptyMap()
        val parsed = runCatching {
            json.decodeFromString<Map<String, Map<String, StoredGroupLayoutOverride>>>(raw)
        }.getOrNull() ?: return emptyMap()

        val result = LinkedHashMap<String, LayoutOverrides>(parsed.size)
        for ((profileId, rawGroups) in parsed) {
            val key = normalizeProfileId(profileId)
            val mapped = LinkedHashMap<ControlGroup, GroupLayoutOverride>(rawGroups.size)
            for ((groupName, stored) in rawGroups) {
                val group = ControlGroup.entries.firstOrNull { it.name == groupName } ?: continue
                val clean = GroupLayoutOverride(stored.dx, stored.dy, stored.scale).sanitized()
                if (!clean.isDefault) {
                    mapped[group] = clean
                }
            }
            if (mapped.isNotEmpty()) {
                result[key] = LayoutOverrides(mapped)
            }
        }
        return result
    }

    companion object {
        const val DEFAULT_PROFILE_ID = "default"
        internal val KEY_PROFILE_LAYOUTS_JSON = stringPreferencesKey("profile_layout_overrides_json")
        private val json = Json { ignoreUnknownKeys = true }

        fun normalizeProfileId(profileId: String?): String =
            profileId?.trim()?.takeIf { it.isNotEmpty() } ?: DEFAULT_PROFILE_ID
    }
}
