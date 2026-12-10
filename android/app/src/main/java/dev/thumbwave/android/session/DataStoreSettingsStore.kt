package dev.thumbwave.android.session

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.floatPreferencesKey
import androidx.datastore.preferences.core.stringPreferencesKey
import dev.thumbwave.android.haptics.RumbleStrategy
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

data class HapticSettings(
    val uiHapticsEnabled: Boolean = true,
    val gameHapticsEnabled: Boolean = true,
    val rumbleIntensity: Float = 1.0f,
    val rumbleStrategy: RumbleStrategy = RumbleStrategy.SPLIT_BY_CHARACTER,
) {
    fun sanitized(): HapticSettings = copy(
        rumbleIntensity = if (rumbleIntensity.isNaN()) 0f else rumbleIntensity.coerceIn(0f, 1f),
    )
}

/**
 * App-private Jetpack DataStore persistence for user haptic settings.
 * Shares the process-scoped [DataStore] instance and preserves in-memory updates made
 * before [initialize] finishes.
 */
class DataStoreSettingsStore(private val dataStore: DataStore<Preferences>, private val scope: CoroutineScope) {

    private val lock = Any()
    private val writeMutex = Mutex()
    private val _settings = MutableStateFlow(HapticSettings())
    val settings: StateFlow<HapticSettings> = _settings.asStateFlow()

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
            val loaded = HapticSettings(
                uiHapticsEnabled = prefs[KEY_UI_HAPTICS_ENABLED] ?: true,
                gameHapticsEnabled = prefs[KEY_GAME_HAPTICS_ENABLED] ?: true,
                rumbleIntensity = prefs[KEY_RUMBLE_INTENSITY] ?: 1.0f,
                rumbleStrategy = parseStrategy(prefs[KEY_RUMBLE_STRATEGY]),
            ).sanitized()
            synchronized(lock) {
                if (!locallyModified) {
                    _settings.value = loaded
                }
            }
            initialized = true
        }
    }

    fun update(transform: (HapticSettings) -> HapticSettings) {
        synchronized(lock) {
            locallyModified = true
            _settings.value = transform(_settings.value).sanitized()
        }
        schedulePersist()
    }

    suspend fun awaitPendingWrites() {
        lastWriteJob?.join()
        writeMutex.withLock {}
    }

    private fun schedulePersist() {
        lastWriteJob = scope.launch {
            writeMutex.withLock {
                val latest = synchronized(lock) { _settings.value }
                dataStore.edit { prefs ->
                    prefs[KEY_UI_HAPTICS_ENABLED] = latest.uiHapticsEnabled
                    prefs[KEY_GAME_HAPTICS_ENABLED] = latest.gameHapticsEnabled
                    prefs[KEY_RUMBLE_INTENSITY] = latest.rumbleIntensity
                    prefs[KEY_RUMBLE_STRATEGY] = latest.rumbleStrategy.name
                }
            }
        }
    }

    private fun parseStrategy(raw: String?): RumbleStrategy = raw
        ?.let { name -> RumbleStrategy.entries.firstOrNull { it.name == name } }
        ?: RumbleStrategy.SPLIT_BY_CHARACTER

    companion object {
        internal val KEY_UI_HAPTICS_ENABLED = booleanPreferencesKey("ui_haptics_enabled")
        internal val KEY_GAME_HAPTICS_ENABLED = booleanPreferencesKey("game_haptics_enabled")
        internal val KEY_RUMBLE_INTENSITY = floatPreferencesKey("rumble_intensity")
        internal val KEY_RUMBLE_STRATEGY = stringPreferencesKey("rumble_strategy")
    }
}
