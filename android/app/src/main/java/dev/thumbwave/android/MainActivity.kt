package dev.thumbwave.android

import android.content.pm.ActivityInfo
import android.graphics.Color as AndroidColor
import android.os.Build
import android.os.Bundle
import android.view.Surface
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.lifecycleScope
import dev.thumbwave.android.core.scanner.QrPairingScanner
import dev.thumbwave.android.input.ControllerInputMapper
import dev.thumbwave.android.input.ControllerSnapshot
import dev.thumbwave.android.input.InputTransmitter
import dev.thumbwave.android.net.AndroidWifiLockController
import dev.thumbwave.android.net.NetSessionTransport
import dev.thumbwave.android.net.NsdMdnsDiscovery
import dev.thumbwave.android.session.AppSessionViewModel
import dev.thumbwave.android.session.ClientIdentity
import dev.thumbwave.android.session.DataStoreClientStore
import dev.thumbwave.android.session.DataStoreLayoutStore
import dev.thumbwave.android.session.DataStoreSettingsStore
import dev.thumbwave.android.session.HostEndpoint
import dev.thumbwave.android.session.PairingUriParser
import dev.thumbwave.android.session.SessionState
import dev.thumbwave.android.ui.ConnectScreen
import dev.thumbwave.android.ui.ControllerScreen
import dev.thumbwave.android.ui.DiagnosticsScreen
import dev.thumbwave.android.ui.SettingsScreen
import dev.thumbwave.android.ui.theme.ThumbwaveTheme
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private class ProcessStores(
    val clientStore: DataStoreClientStore,
    val settingsStore: DataStoreSettingsStore,
    val layoutStore: DataStoreLayoutStore,
)

private object ProcessStoreHolder {
    private val storeScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    @Volatile
    private var instance: ProcessStores? = null

    fun get(context: android.content.Context): ProcessStores = instance ?: synchronized(this) {
        instance ?: run {
            val ds = DataStoreClientStore.createDataStore(context.applicationContext, storeScope)
            ProcessStores(
                clientStore = DataStoreClientStore(ds, storeScope),
                settingsStore = DataStoreSettingsStore(ds, storeScope),
                layoutStore = DataStoreLayoutStore(ds, storeScope),
            ).also { instance = it }
        }
    }
}

private enum class AppScreen {
    CONNECT,
    SETTINGS,
    CONTROLLER,
    DIAGNOSTICS,
}

class MainActivity : ComponentActivity() {

    private val mapper = ControllerInputMapper()
    private val snapshotState = mutableStateOf(ControllerSnapshot.NEUTRAL)

    private lateinit var clientStore: DataStoreClientStore
    private lateinit var settingsStore: DataStoreSettingsStore
    private lateinit var layoutStore: DataStoreLayoutStore
    private lateinit var mdnsDiscovery: NsdMdnsDiscovery
    private lateinit var sessionViewModel: AppSessionViewModel
    private lateinit var transmitter: InputTransmitter

    private var currentScreen by mutableStateOf(AppScreen.CONNECT)
    private var pairingError by mutableStateOf<String?>(null)
    private var diagnosticsReturnTo: AppScreen = AppScreen.CONNECT

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        currentScreen = savedInstanceState?.getString(KEY_CURRENT_SCREEN)
            ?.let { name -> AppScreen.entries.firstOrNull { it.name == name } }
            ?: AppScreen.CONNECT
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(AndroidColor.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(AndroidColor.TRANSPARENT),
        )

        val stores = ProcessStoreHolder.get(applicationContext)
        clientStore = stores.clientStore
        settingsStore = stores.settingsStore
        layoutStore = stores.layoutStore
        mdnsDiscovery = NsdMdnsDiscovery(applicationContext)

        sessionViewModel = ViewModelProvider(
            this,
            object : ViewModelProvider.Factory {
                @Suppress("UNCHECKED_CAST")
                override fun <T : ViewModel> create(modelClass: Class<T>): T = AppSessionViewModel(
                    appContext = applicationContext,
                    transport = NetSessionTransport(),
                    wifiLock = AndroidWifiLockController(applicationContext),
                    trustStore = clientStore,
                    settingsStore = settingsStore,
                    layoutStore = layoutStore,
                ) as T
            },
        )[AppSessionViewModel::class.java]

        lifecycleScope.launch(Dispatchers.IO) {
            runCatching {
                clientStore.initialize()
                settingsStore.initialize()
                layoutStore.initialize()
                clientStore.loadOrCreatePrivateKey()
            }
        }

        transmitter = InputTransmitter(
            scope = lifecycleScope,
            send = { snap ->
                sessionViewModel.controller.sendInput(
                    buttons = snap.buttons,
                    lx = snap.lx,
                    ly = snap.ly,
                    rx = snap.rx,
                    ry = snap.ry,
                    lt = snap.lt,
                    rt = snap.rt,
                )
            },
            sendTouchpad = { f0, f1 ->
                sessionViewModel.controller.sendTouchpad(f0, f1)
            },
        )

        setContent {
            LaunchedEffect(currentScreen) {
                configureSystemBars(immersive = currentScreen == AppScreen.CONTROLLER)
            }

            // Auto-open ControllerScreen once per new Active session (not on Back-triggered rotation).
            LaunchedEffect(sessionViewModel) {
                sessionViewModel.state
                    .map { (it as? SessionState.Active)?.sessionId }
                    .distinctUntilChanged()
                    .collect { sid ->
                        if (sid != null && sessionViewModel.lastAutoOpenedSessionId != sid) {
                            sessionViewModel.lastAutoOpenedSessionId = sid
                            pairingError = null
                            currentScreen = AppScreen.CONTROLLER
                        }
                    }
            }

            LaunchedEffect(sessionViewModel) {
                sessionViewModel.layoutEditState
                    .map { it.isEditing }
                    .distinctUntilChanged()
                    .collect { editing ->
                        if (editing) {
                            val neutral = mapper.onCancel()
                            snapshotState.value = neutral
                            transmitter.resetToNeutral()
                        }
                    }
            }

            ThumbwaveTheme {
                when (currentScreen) {
                    AppScreen.CONTROLLER -> {
                        val layoutEditState by sessionViewModel.layoutEditState.collectAsState()
                        val effectiveLayoutOverrides by sessionViewModel.effectiveLayoutOverrides.collectAsState()
                        BackHandler {
                            if (layoutEditState.isEditing) {
                                sessionViewModel.discardLayoutEdit()
                            } else {
                                currentScreen = AppScreen.CONNECT
                                configureSystemBars(immersive = false)
                            }
                        }
                        ControllerScreen(
                            mapper = mapper,
                            snapshotState = snapshotState,
                            sessionStateFlow = sessionViewModel.state,
                            onSnapshotChanged = { next ->
                                if (sessionViewModel.layoutEditState.value.isEditing) {
                                    return@ControllerScreen
                                }
                                val prev = snapshotState.value
                                snapshotState.value = next
                                sessionViewModel.rumbleMixer.onControllerSnapshot(prev, next)
                                sessionViewModel.motionCapturer.updateLtPressed(next.lt >= 64u)
                                sessionViewModel.motionCapturer.updateRotation(
                                    display?.rotation ?: Surface.ROTATION_0,
                                )
                                transmitter.update(next)
                            },
                            onDismissFallback = sessionViewModel::dismissFallbackReason,
                            layoutOverrides = effectiveLayoutOverrides,
                            layoutEditState = layoutEditState,
                            onEnterEditLayout = sessionViewModel::enterLayoutEdit,
                            onSaveEditLayout = sessionViewModel::saveLayoutEdit,
                            onDiscardEditLayout = sessionViewModel::discardLayoutEdit,
                            onResetEditLayout = sessionViewModel::resetLayoutDraft,
                            onSelectEditGroup = sessionViewModel::selectEditGroup,
                            onUpdateDraftGroup = sessionViewModel::updateDraftGroup,
                        )
                    }
                    AppScreen.SETTINGS -> {
                        val hapticSettings by sessionViewModel.settings.collectAsState()
                        val profileState by sessionViewModel.profileState.collectAsState()
                        val calibrationState by sessionViewModel.calibrationState.collectAsState()
                        BackHandler {
                            currentScreen = AppScreen.CONNECT
                        }
                        SettingsScreen(
                            settings = hapticSettings,
                            onUpdateSettings = sessionViewModel::updateSettings,
                            onBack = { currentScreen = AppScreen.CONNECT },
                            profileState = profileState,
                            onSelectProfile = sessionViewModel::selectProfile,
                            calibrationState = calibrationState,
                            hasGyro = sessionViewModel.hasGyro,
                            onCalibrateGyro = sessionViewModel::startGyroCalibration,
                            onEditLayout = {
                                sessionViewModel.enterLayoutEdit()
                                currentScreen = AppScreen.CONTROLLER
                                configureSystemBars(immersive = true)
                            },
                            onOpenDiagnostics = {
                                diagnosticsReturnTo = AppScreen.SETTINGS
                                currentScreen = AppScreen.DIAGNOSTICS
                            },
                        )
                    }
                    AppScreen.DIAGNOSTICS -> {
                        val sessionState by sessionViewModel.state.collectAsState()
                        val sessionStats by sessionViewModel.sessionStats.collectAsState()
                        val profileState by sessionViewModel.profileState.collectAsState()
                        BackHandler {
                            currentScreen = diagnosticsReturnTo
                        }
                        DiagnosticsScreen(
                            capabilities = sessionViewModel.hapticCapabilities,
                            hasGyro = sessionViewModel.hasGyro,
                            hasAccel = sessionViewModel.hasAccel,
                            sessionState = sessionState,
                            sessionStats = sessionStats,
                            profileId = profileState?.active?.id,
                            onBack = { currentScreen = diagnosticsReturnTo },
                            onTestPulse = sessionViewModel::playTestPulse,
                            onTestUiClick = { sessionViewModel.playTestUiClick() },
                            onResetStats = sessionViewModel::resetSessionStats,
                        )
                    }
                    AppScreen.CONNECT -> {
                        val sessionState by sessionViewModel.state.collectAsState()
                        val profileState by sessionViewModel.profileState.collectAsState()
                        val pairedHosts by clientStore.pairedHosts.collectAsState()
                        val discoveredHosts by mdnsDiscovery.hosts.collectAsState()
                        ConnectScreen(
                            sessionState = sessionState,
                            pairedHosts = pairedHosts,
                            discoveredHosts = discoveredHosts,
                            pairingError = pairingError,
                            onScanQr = {
                                pairingError = null
                                QrPairingScanner.scan(
                                    context = this@MainActivity,
                                    onResult = { raw -> pairWithUri(raw) },
                                    onError = { msg -> pairingError = msg },
                                )
                            },
                            onPairUri = { raw -> pairWithUri(raw) },
                            onConnectHost = { endpoint -> connectToHost(endpoint) },
                            onForgetHost = { hostId -> forgetHost(hostId) },
                            onDisconnect = { sessionViewModel.controller.disconnect() },
                            onOpenController = {
                                currentScreen = AppScreen.CONTROLLER
                                configureSystemBars(immersive = true)
                            },
                            onOpenSettings = {
                                currentScreen = AppScreen.SETTINGS
                            },
                            onOpenDiagnostics = {
                                diagnosticsReturnTo = AppScreen.CONNECT
                                currentScreen = AppScreen.DIAGNOSTICS
                            },
                            profileState = profileState,
                            onSelectProfile = sessionViewModel::selectProfile,
                            onDismissFallback = sessionViewModel::dismissFallbackReason,
                        )
                    }
                }
            }
        }
    }

    private fun pairWithUri(raw: String) {
        val parsed = PairingUriParser.parse(raw).getOrElse { err ->
            pairingError = err.message ?: "Invalid pairing URI"
            return
        }
        pairingError = null
        lifecycleScope.launch {
            val identity = runCatching { buildClientIdentity() }.getOrElse {
                pairingError = "Could not load local client key."
                return@launch
            }
            sessionViewModel.controller.connect(
                host = parsed.endpoint,
                identity = identity,
                pairingToken = parsed.token,
            )
        }
    }

    private fun connectToHost(endpoint: HostEndpoint) {
        pairingError = null
        clientStore.updateHostAddresses(endpoint.hostId, endpoint.addresses)
        lifecycleScope.launch {
            val identity = runCatching { buildClientIdentity() }.getOrElse {
                pairingError = "Could not load local client key."
                return@launch
            }
            sessionViewModel.controller.connect(
                host = endpoint,
                identity = identity,
            )
        }
    }

    private fun forgetHost(hostId: String) {
        val currentHostId = when (val s = sessionViewModel.state.value) {
            is SessionState.Handshaking -> s.host.hostId
            is SessionState.Pairing -> s.host.hostId
            is SessionState.Connected -> s.host.hostId
            is SessionState.Active -> s.host.hostId
            is SessionState.Reconnecting -> s.host.hostId
            else -> null
        }
        if (currentHostId == hostId) {
            sessionViewModel.controller.disconnect()
        }
        clientStore.clearTrust(hostId)
    }

    private suspend fun buildClientIdentity(): ClientIdentity = withContext(Dispatchers.IO) {
        clientStore.initialize()
        val priv = clientStore.loadOrCreatePrivateKey()
        val deviceName = "${Build.MANUFACTURER} ${Build.MODEL}".trim().ifEmpty { "Android" }
        ClientIdentity(
            staticPriv = priv,
            deviceName = deviceName,
            caps = sessionViewModel.hapticCapabilities.toClientCapsPayload(
                sensors = sessionViewModel.motionCapturer.sensorsBitmask,
                maxSensorHz = sessionViewModel.motionCapturer.maxSensorHz,
                androidSdk = Build.VERSION.SDK_INT,
            ),
        )
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putString(KEY_CURRENT_SCREEN, currentScreen.name)
    }

    override fun onStart() {
        super.onStart()
        mdnsDiscovery.start()
    }

    override fun onResume() {
        super.onResume()
        sessionViewModel.rumbleMixer.onResume()
        sessionViewModel.controller.onResume()
        sessionViewModel.motionCapturer.updateRotation(currentDisplayRotation())
        sessionViewModel.setMotionLifecycleActive(true)
        transmitter.start()
    }

    override fun onConfigurationChanged(newConfig: android.content.res.Configuration) {
        super.onConfigurationChanged(newConfig)
        sessionViewModel.motionCapturer.updateRotation(currentDisplayRotation())
    }

    override fun onPause() {
        val neutral = mapper.onCancel()
        snapshotState.value = neutral
        sessionViewModel.setMotionLifecycleActive(false)
        sessionViewModel.rumbleMixer.onPause()
        transmitter.resetToNeutral()
        transmitter.stop()
        sessionViewModel.controller.onPause()
        super.onPause()
    }

    override fun onStop() {
        sessionViewModel.setMotionLifecycleActive(false)
        mdnsDiscovery.stop()
        if (!isChangingConfigurations) {
            sessionViewModel.controller.onStop()
        }
        super.onStop()
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus) {
            configureSystemBars(immersive = currentScreen == AppScreen.CONTROLLER)
        }
    }

    private fun currentDisplayRotation(): Int = display?.rotation ?: Surface.ROTATION_0

    private fun configureSystemBars(immersive: Boolean) {
        sessionViewModel.motionCapturer.updateRotation(currentDisplayRotation())
        requestedOrientation = if (immersive) {
            ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
        } else {
            ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
        }
        val controller = WindowCompat.getInsetsController(window, window.decorView)
        if (immersive) {
            controller.systemBarsBehavior =
                WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            controller.hide(WindowInsetsCompat.Type.systemBars())
        } else {
            controller.show(WindowInsetsCompat.Type.systemBars())
        }
    }

    companion object {
        private const val KEY_CURRENT_SCREEN = "current_screen"
    }
}
