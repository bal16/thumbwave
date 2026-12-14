package dev.thumbwave.android.session

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.floatPreferencesKey
import androidx.datastore.preferences.core.stringPreferencesKey
import dev.thumbwave.android.haptics.RumbleStrategy
import dev.thumbwave.android.motion.MotionActivationMode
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
    val adaptiveTriggerHapticsEnabled: Boolean = false,
    val rumbleIntensity: Float = 1.0f,
    val rumbleStrategy: RumbleStrategy = RumbleStrategy.SPLIT_BY_CHARACTER,
    val motionActivationMode: MotionActivationMode = MotionActivationMode.ALWAYS_ON,
    val motionSensitivity: Float = 1.0f,
    val gyroBiasX: Float = 0f,
    val gyroBiasY: Float = 0f,
    val gyroBiasZ: Float = 0f,
) {
    fun sanitized(): HapticSettings = copy(
        rumbleIntensity = if (rumbleIntensity.isNaN()) 0f else rumbleIntensity.coerceIn(0f, 1f),
        motionSensitivity = if (!motionSensitivity.isFinite()) 1.0f else motionSensitivity.coerceIn(0.2f, 2.5f),
        gyroBiasX = if (gyroBiasX.isFinite()) gyroBiasX else 0f,
        gyroBiasY = if (gyroBiasY.isFinite()) gyroBiasY else 0f,
        gyroBiasZ = if (gyroBiasZ.isFinite()) gyroBiasZ else 0f,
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
                adaptiveTriggerHapticsEnabled = prefs[KEY_ADAPTIVE_TRIGGER_HAPTICS_ENABLED] ?: false,
                rumbleIntensity = prefs[KEY_RUMBLE_INTENSITY] ?: 1.0f,
                rumbleStrategy = parseStrategy(prefs[KEY_RUMBLE_STRATEGY]),
                motionActivationMode = parseMotionActivation(prefs[KEY_MOTION_ACTIVATION]),
                motionSensitivity = prefs[KEY_MOTION_SENSITIVITY] ?: 1.0f,
                gyroBiasX = prefs[KEY_GYRO_BIAS_X] ?: 0f,
                gyroBiasY = prefs[KEY_GYRO_BIAS_Y] ?: 0f,
                gyroBiasZ = prefs[KEY_GYRO_BIAS_Z] ?: 0f,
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
                    prefs[KEY_ADAPTIVE_TRIGGER_HAPTICS_ENABLED] = latest.adaptiveTriggerHapticsEnabled
                    prefs[KEY_RUMBLE_INTENSITY] = latest.rumbleIntensity
                    prefs[KEY_RUMBLE_STRATEGY] = latest.rumbleStrategy.name
                    prefs[KEY_MOTION_ACTIVATION] = latest.motionActivationMode.name
                    prefs[KEY_MOTION_SENSITIVITY] = latest.motionSensitivity
                    prefs[KEY_GYRO_BIAS_X] = latest.gyroBiasX
                    prefs[KEY_GYRO_BIAS_Y] = latest.gyroBiasY
                    prefs[KEY_GYRO_BIAS_Z] = latest.gyroBiasZ
                }
            }
        }
    }

    private fun parseStrategy(raw: String?): RumbleStrategy = raw
        ?.let { name -> RumbleStrategy.entries.firstOrNull { it.name == name } }
        ?: RumbleStrategy.SPLIT_BY_CHARACTER

    private fun parseMotionActivation(raw: String?): MotionActivationMode = raw
        ?.let { name -> MotionActivationMode.entries.firstOrNull { it.name == name } }
        ?: MotionActivationMode.ALWAYS_ON

    companion object {
        internal val KEY_UI_HAPTICS_ENABLED = booleanPreferencesKey("ui_haptics_enabled")
        internal val KEY_GAME_HAPTICS_ENABLED = booleanPreferencesKey("game_haptics_enabled")
        internal val KEY_ADAPTIVE_TRIGGER_HAPTICS_ENABLED =
            booleanPreferencesKey("adaptive_trigger_haptics_enabled")
        internal val KEY_RUMBLE_INTENSITY = floatPreferencesKey("rumble_intensity")
        internal val KEY_RUMBLE_STRATEGY = stringPreferencesKey("rumble_strategy")
        internal val KEY_MOTION_ACTIVATION = stringPreferencesKey("motion_activation_mode")
        internal val KEY_MOTION_SENSITIVITY = floatPreferencesKey("motion_sensitivity")
        internal val KEY_GYRO_BIAS_X = floatPreferencesKey("gyro_bias_x")
        internal val KEY_GYRO_BIAS_Y = floatPreferencesKey("gyro_bias_y")
        internal val KEY_GYRO_BIAS_Z = floatPreferencesKey("gyro_bias_z")
    }
}
