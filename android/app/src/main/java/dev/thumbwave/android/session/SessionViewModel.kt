package dev.thumbwave.android.session

import android.content.Context
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import dev.thumbwave.android.haptics.AndroidGameHapticDriver
import dev.thumbwave.android.haptics.AndroidHapticPlatform
import dev.thumbwave.android.haptics.AndroidUiHapticDriver
import dev.thumbwave.android.haptics.HapticCapabilities
import dev.thumbwave.android.haptics.RumbleMixer
import dev.thumbwave.android.haptics.UiHapticsEngine
import dev.thumbwave.android.input.ControlGroup
import dev.thumbwave.android.input.GroupLayoutOverride
import dev.thumbwave.android.input.LayoutOverrides
import dev.thumbwave.android.motion.AndroidMotionCapturer
import dev.thumbwave.android.motion.MotionActivationMode
import dev.thumbwave.android.motion.MotionConfig
import dev.thumbwave.android.motion.MotionProcessor
import dev.thumbwave.android.motion.MotionSettings
import dev.thumbwave.android.session.ProfileSyncState
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

enum class CalibrationStatus {
    IDLE,
    CALIBRATING,
    COMPLETED,
    NO_GYRO,
}

class SessionViewModel(
    transport: SessionTransport,
    vibrator: VibratorSink,
    wifiLock: WifiLockController,
    trustStore: TrustStore,
) : ViewModel() {

    val controller: SessionController = SessionController(
        scope = viewModelScope,
        transport = transport,
        vibrator = vibrator,
        wifiLock = wifiLock,
        trustStore = trustStore,
    )

    val state: StateFlow<SessionState> get() = controller.state

    override fun onCleared() {
        controller.disconnect()
        super.onCleared()
    }
}

/**
 * ViewModel hosting both [SessionController] and [RumbleMixer] on [viewModelScope] so active
 * sessions and haptics survive Activity configuration changes (e.g., 180-degree landscape flips).
 */
class AppSessionViewModel(
    appContext: Context,
    transport: SessionTransport,
    wifiLock: WifiLockController,
    trustStore: TrustStore,
    private val settingsStore: DataStoreSettingsStore,
    private val layoutStore: DataStoreLayoutStore,
) : ViewModel() {

    val hapticCapabilities: HapticCapabilities
    val uiHaptics: UiHapticsEngine
    val rumbleMixer: RumbleMixer
    val controller: SessionController
    val motionCapturer: AndroidMotionCapturer

    private val isLifecycleActive = MutableStateFlow(false)
    private val calibratingFlow = MutableStateFlow(false)
    private val _calibrationState = MutableStateFlow(CalibrationStatus.IDLE)
    val calibrationState: StateFlow<CalibrationStatus> = _calibrationState.asStateFlow()

    @Volatile
    private var syncedDeadzoneRadPerSec: Float = MotionSettings().deadzoneRadPerSec
    private var lastSyncedProfileId: String? = null

    private val layoutEdit = LayoutEditController()
    val layoutEditState: StateFlow<LayoutEditState> = layoutEdit.state
    val effectiveLayoutOverrides: StateFlow<LayoutOverrides> =
        combine(layoutEdit.state, layoutStore.overridesByProfile) { edit, saved ->
            if (edit.isEditing) {
                edit.draftOverrides
            } else {
                saved[edit.activeProfileId] ?: LayoutOverrides.DEFAULT
            }
        }.stateIn(viewModelScope, SharingStarted.Eagerly, LayoutOverrides.DEFAULT)

    val settings: StateFlow<HapticSettings> get() = settingsStore.settings
    val hasGyro: Boolean get() = motionCapturer.hasGyro
    val hasAccel: Boolean get() = motionCapturer.hasAccel
    val sessionStats: StateFlow<SessionStats> get() = settingsStore.sessionStats
    val profileState: StateFlow<ProfileSyncState?> get() = controller.profileState

    fun playTestPulse(strong: Int, weak: Int, durationMs: Long) {
        rumbleMixer.playTestPulse(strong, weak, durationMs)
    }

    fun playTestUiClick(): Boolean = uiHaptics.playTestClick()

    fun resetSessionStats() {
        settingsStore.resetSessionStats()
    }

    init {
        val (vibrator, probedCaps) = AndroidHapticPlatform.probe(appContext.applicationContext)
        hapticCapabilities = probedCaps
        uiHaptics = UiHapticsEngine(
            capabilities = probedCaps,
            driver = AndroidUiHapticDriver(vibrator),
        )
        rumbleMixer = RumbleMixer(
            scope = viewModelScope,
            capabilities = probedCaps,
            gameDriver = AndroidGameHapticDriver(vibrator),
            uiHaptics = uiHaptics,
        )
        controller = SessionController(
            scope = viewModelScope,
            transport = transport,
            vibrator = rumbleMixer,
            wifiLock = wifiLock,
            trustStore = trustStore,
            onSessionActive = { settingsStore.markSessionStarted() },
            onCleanDisconnect = { settingsStore.markCleanDisconnect() },
            onUnexpectedDrop = { settingsStore.recordUnexpectedDrop() },
        )
        motionCapturer = AndroidMotionCapturer(
            context = appContext.applicationContext,
            onMotion = controller::sendMotion,
            processor = MotionProcessor(
                onCalibrationComplete = { bx, by, bz ->
                    calibrationTimeoutJob?.cancel()
                    calibrationTimeoutJob = null
                    calibratingFlow.value = false
                    _calibrationState.value = CalibrationStatus.COMPLETED
                    settingsStore.update { it.copy(gyroBiasX = bx, gyroBiasY = by, gyroBiasZ = bz) }
                },
            ),
        )
        applyHapticSettings(settingsStore.settings.value)
        viewModelScope.launch {
            settingsStore.settings.collect { applyHapticSettings(it) }
        }
        viewModelScope.launch {
            controller.profileState.collect { sync ->
                layoutEdit.onHostProfileChanged(sync?.active?.id)
                if (sync == null) {
                    lastSyncedProfileId = null
                    return@collect
                }
                val prevId = lastSyncedProfileId
                if (sync.active.id == prevId) return@collect
                lastSyncedProfileId = sync.active.id
                val motion = sync.active.motion
                syncedDeadzoneRadPerSec = motion.deadzone.takeIf { it.isFinite() && it >= 0f }
                    ?: MotionSettings().deadzoneRadPerSec
                if (prevId != null && motion.enabled) {
                    val mode = when (motion.activation.lowercase()) {
                        "hold_lt" -> MotionActivationMode.HOLD_LT
                        "off" -> MotionActivationMode.OFF
                        else -> MotionActivationMode.ALWAYS_ON
                    }
                    settingsStore.update {
                        it.copy(
                            motionActivationMode = mode,
                            motionSensitivity = motion.sensitivity,
                        )
                    }
                } else {
                    applyHapticSettings(settingsStore.settings.value)
                }
            }
        }
        viewModelScope.launch {
            val isEditingFlow = layoutEdit.state.map { it.isEditing }.distinctUntilChanged()
            combine(controller.motionConfig, isLifecycleActive, calibratingFlow, isEditingFlow) {
                    cfg,
                    active,
                    cal,
                    editing,
                ->
                Pair(cfg, active && !editing && (cfg.enabled || cal))
            }.collect { (cfg, shouldRun) ->
                if (shouldRun) {
                    val hz = if (cfg.enabled) cfg.clampedTargetHz() else MotionConfig.DEFAULT_HZ
                    motionCapturer.start(hz)
                } else {
                    motionCapturer.stop()
                }
            }
        }
    }

    private var calibrationTimeoutJob: Job? = null

    fun setMotionLifecycleActive(active: Boolean) {
        isLifecycleActive.value = active
        if (!active) {
            calibrationTimeoutJob?.cancel()
            calibrationTimeoutJob = null
            calibratingFlow.value = false
            motionCapturer.cancelCalibration()
            if (_calibrationState.value == CalibrationStatus.CALIBRATING) {
                _calibrationState.value = CalibrationStatus.IDLE
            }
            motionCapturer.stop()
        }
    }

    fun selectProfile(profileId: String) {
        controller.selectProfile(profileId)
    }

    fun dismissFallbackReason() {
        controller.dismissFallbackReason()
    }

    fun enterLayoutEdit() {
        val profileId = layoutEdit.state.value.activeProfileId
        layoutEdit.enterEdit(layoutStore.forProfile(profileId))
    }

    fun saveLayoutEdit() {
        layoutEdit.exitEdit(save = true) { profileId, overrides ->
            layoutStore.save(profileId, overrides)
        }
    }

    fun discardLayoutEdit() {
        layoutEdit.exitEdit(save = false) { _, _ -> }
    }

    fun resetLayoutDraft() {
        layoutEdit.resetDraft()
    }

    fun selectEditGroup(group: ControlGroup?) {
        layoutEdit.selectGroup(group)
    }

    fun updateDraftGroup(group: ControlGroup, override: GroupLayoutOverride) {
        layoutEdit.updateDraftGroup(group, override)
    }

    fun startGyroCalibration() {
        if (!motionCapturer.hasGyro) {
            _calibrationState.value = CalibrationStatus.NO_GYRO
            return
        }
        _calibrationState.value = CalibrationStatus.CALIBRATING
        calibratingFlow.value = true
        motionCapturer.startCalibration()
        calibrationTimeoutJob?.cancel()
        calibrationTimeoutJob = viewModelScope.launch {
            delay(CALIBRATION_TIMEOUT_MS)
            if (_calibrationState.value == CalibrationStatus.CALIBRATING) {
                calibratingFlow.value = false
                motionCapturer.cancelCalibration()
                _calibrationState.value = CalibrationStatus.IDLE
            }
        }
    }

    fun updateSettings(transform: (HapticSettings) -> HapticSettings) {
        settingsStore.update(transform)
    }

    private fun applyHapticSettings(s: HapticSettings) {
        uiHaptics.setEnabled(s.uiHapticsEnabled)
        rumbleMixer.setGameHapticsEnabled(s.gameHapticsEnabled)
        rumbleMixer.setAdaptiveTriggerHapticsEnabled(s.adaptiveTriggerHapticsEnabled)
        rumbleMixer.setGameIntensity(s.rumbleIntensity)
        rumbleMixer.setStrategy(s.rumbleStrategy)
        motionCapturer.updateSettings(
            MotionSettings(
                activationMode = s.motionActivationMode,
                sensitivity = s.motionSensitivity,
                deadzoneRadPerSec = syncedDeadzoneRadPerSec,
            ),
        )
        motionCapturer.setGyroBias(s.gyroBiasX, s.gyroBiasY, s.gyroBiasZ)
    }

    val state: StateFlow<SessionState> get() = controller.state

    // Tracks the last Active sessionId that auto-navigated to ControllerScreen so pressing Back
    // and rotating to portrait does not re-open ControllerScreen for the same session.
    var lastAutoOpenedSessionId: UInt? = null

    override fun onCleared() {
        calibrationTimeoutJob?.cancel()
        motionCapturer.stop()
        rumbleMixer.onPause()
        controller.disconnect()
        super.onCleared()
    }

    private companion object {
        const val CALIBRATION_TIMEOUT_MS = 2_500L
    }
}
