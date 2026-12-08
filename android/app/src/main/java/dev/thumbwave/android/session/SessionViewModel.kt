package dev.thumbwave.android.session

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.StateFlow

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
