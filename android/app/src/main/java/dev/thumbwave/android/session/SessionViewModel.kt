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
import dev.thumbwave.android.motion.AndroidMotionCapturer
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.launch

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
) : ViewModel() {

    val hapticCapabilities: HapticCapabilities
    val uiHaptics: UiHapticsEngine
    val rumbleMixer: RumbleMixer
    val controller: SessionController
    val motionCapturer: AndroidMotionCapturer

    private val isLifecycleActive = MutableStateFlow(false)

    val settings: StateFlow<HapticSettings> get() = settingsStore.settings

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
        )
        motionCapturer = AndroidMotionCapturer(
            context = appContext.applicationContext,
            onMotion = controller::sendMotion,
        )
        applyHapticSettings(settingsStore.settings.value)
        viewModelScope.launch {
            settingsStore.settings.collect { applyHapticSettings(it) }
        }
        viewModelScope.launch {
            combine(controller.motionConfig, isLifecycleActive) { cfg, active ->
                cfg to active
            }.collect { (cfg, active) ->
                if (active && cfg.enabled) {
                    motionCapturer.start(cfg.clampedTargetHz())
                } else {
                    motionCapturer.stop()
                }
            }
        }
    }

    fun setMotionLifecycleActive(active: Boolean) {
        isLifecycleActive.value = active
        if (!active) {
            motionCapturer.stop()
        }
    }

    fun updateSettings(transform: (HapticSettings) -> HapticSettings) {
        settingsStore.update(transform)
    }

    private fun applyHapticSettings(s: HapticSettings) {
        uiHaptics.setEnabled(s.uiHapticsEnabled)
        rumbleMixer.setGameHapticsEnabled(s.gameHapticsEnabled)
        rumbleMixer.setGameIntensity(s.rumbleIntensity)
        rumbleMixer.setStrategy(s.rumbleStrategy)
    }

    val state: StateFlow<SessionState> get() = controller.state

    // Tracks the last Active sessionId that auto-navigated to ControllerScreen so pressing Back
    // and rotating to portrait does not re-open ControllerScreen for the same session.
    var lastAutoOpenedSessionId: UInt? = null

    override fun onCleared() {
        motionCapturer.stop()
        rumbleMixer.onPause()
        controller.disconnect()
        super.onCleared()
    }
}
