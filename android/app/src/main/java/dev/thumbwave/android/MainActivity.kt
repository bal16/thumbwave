package dev.thumbwave.android

import android.graphics.Color as AndroidColor
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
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
import dev.thumbwave.android.haptics.AndroidGameHapticDriver
import dev.thumbwave.android.haptics.AndroidHapticPlatform
import dev.thumbwave.android.haptics.AndroidUiHapticDriver
import dev.thumbwave.android.haptics.HapticCapabilities
import dev.thumbwave.android.haptics.RumbleMixer
import dev.thumbwave.android.haptics.UiHapticsEngine
import dev.thumbwave.android.input.ControllerInputMapper
import dev.thumbwave.android.input.ControllerSnapshot
import dev.thumbwave.android.input.InputTransmitter
import dev.thumbwave.android.net.AndroidWifiLockController
import dev.thumbwave.android.net.NetSessionTransport
import dev.thumbwave.android.net.NsdMdnsDiscovery
import dev.thumbwave.android.session.ClientIdentity
import dev.thumbwave.android.session.DataStoreClientStore
import dev.thumbwave.android.session.HostEndpoint
import dev.thumbwave.android.session.PairingUriParser
import dev.thumbwave.android.session.SessionState
import dev.thumbwave.android.session.SessionViewModel
import dev.thumbwave.android.ui.ConnectScreen
import dev.thumbwave.android.ui.ControllerScreen
import dev.thumbwave.android.ui.QrPairingScanner
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

private object ProcessClientStoreHolder {
    private val storeScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    @Volatile
    private var instance: DataStoreClientStore? = null

    fun get(context: android.content.Context): DataStoreClientStore =
        instance ?: synchronized(this) {
            instance ?: DataStoreClientStore.create(context.applicationContext, storeScope).also {
                instance = it
            }
        }
}

class MainActivity : ComponentActivity() {

    private val mapper = ControllerInputMapper()
    private val snapshotState = mutableStateOf(ControllerSnapshot.NEUTRAL)

    private lateinit var clientStore: DataStoreClientStore
    private lateinit var mdnsDiscovery: NsdMdnsDiscovery
    private lateinit var sessionViewModel: SessionViewModel
    private lateinit var transmitter: InputTransmitter
    private lateinit var hapticCapabilities: HapticCapabilities
    private lateinit var uiHaptics: UiHapticsEngine
    private lateinit var rumbleMixer: RumbleMixer

    private var showController by mutableStateOf(false)
    private var pairingError by mutableStateOf<String?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(AndroidColor.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(AndroidColor.TRANSPARENT),
        )

        clientStore = ProcessClientStoreHolder.get(applicationContext)
        mdnsDiscovery = NsdMdnsDiscovery(applicationContext)

        val (vibrator, probedCaps) = AndroidHapticPlatform.probe(this)
        hapticCapabilities = probedCaps
        uiHaptics = UiHapticsEngine(
            capabilities = probedCaps,
            driver = AndroidUiHapticDriver(vibrator),
        )
        rumbleMixer = RumbleMixer(
            scope = lifecycleScope,
            capabilities = probedCaps,
            gameDriver = AndroidGameHapticDriver(vibrator),
            uiHaptics = uiHaptics,
        )

        sessionViewModel = ViewModelProvider(
            this,
            object : ViewModelProvider.Factory {
                @Suppress("UNCHECKED_CAST")
                override fun <T : ViewModel> create(modelClass: Class<T>): T =
                    SessionViewModel(
                        transport = NetSessionTransport(),
                        vibrator = rumbleMixer,
                        wifiLock = AndroidWifiLockController(applicationContext),
                        trustStore = clientStore,
                    ) as T
            },
        )[SessionViewModel::class.java]

        lifecycleScope.launch(Dispatchers.IO) {
            clientStore.initialize()
            clientStore.loadOrCreatePrivateKey()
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
        )

        setContent {
            val sessionState by sessionViewModel.state.collectAsState()
            val pairedHosts by clientStore.pairedHosts.collectAsState()
            val discoveredHosts by mdnsDiscovery.hosts.collectAsState()

            // Automatically open ControllerScreen when a session becomes Active.
            LaunchedEffect(sessionState) {
                if (sessionState is SessionState.Active) {
                    pairingError = null
                    showController = true
                    configureSystemBars(immersive = true)
                } else {
                    configureSystemBars(immersive = showController)
                }
            }

            MaterialTheme(colorScheme = darkColorScheme()) {
                if (showController) {
                    BackHandler {
                        showController = false
                        configureSystemBars(immersive = false)
                    }
                    ControllerScreen(
                        mapper = mapper,
                        snapshotState = snapshotState,
                        onSnapshotChanged = { next ->
                            val prev = snapshotState.value
                            snapshotState.value = next
                            rumbleMixer.onControllerSnapshot(prev, next)
                            transmitter.update(next)
                        },
                    )
                } else {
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
                        onForgetHost = { hostId -> clientStore.clearTrust(hostId) },
                        onDisconnect = { sessionViewModel.controller.disconnect() },
                        onOpenController = {
                            showController = true
                            configureSystemBars(immersive = true)
                        },
                    )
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
            val identity = buildClientIdentity()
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
            val identity = buildClientIdentity()
            sessionViewModel.controller.connect(
                host = endpoint,
                identity = identity,
            )
        }
    }

    private suspend fun buildClientIdentity(): ClientIdentity {
        val priv = clientStore.loadOrCreatePrivateKey()
        val deviceName = "${Build.MANUFACTURER} ${Build.MODEL}".trim().ifEmpty { "Android" }
        return ClientIdentity(
            staticPriv = priv,
            deviceName = deviceName,
            caps = hapticCapabilities.toClientCapsPayload(androidSdk = Build.VERSION.SDK_INT),
        )
    }

    override fun onStart() {
        super.onStart()
        mdnsDiscovery.start()
    }

    override fun onResume() {
        super.onResume()
        rumbleMixer.onResume()
        sessionViewModel.controller.onResume()
        transmitter.start()
    }

    override fun onPause() {
        val neutral = mapper.onCancel()
        snapshotState.value = neutral
        rumbleMixer.onPause()
        transmitter.resetToNeutral()
        transmitter.stop()
        sessionViewModel.controller.onPause()
        super.onPause()
    }

    override fun onStop() {
        mdnsDiscovery.stop()
        sessionViewModel.controller.onStop()
        super.onStop()
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus) {
            configureSystemBars(immersive = showController)
        }
    }

    private fun configureSystemBars(immersive: Boolean) {
        val controller = WindowCompat.getInsetsController(window, window.decorView)
        if (immersive) {
            controller.systemBarsBehavior =
                WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            controller.hide(WindowInsetsCompat.Type.systemBars())
        } else {
            controller.show(WindowInsetsCompat.Type.systemBars())
        }
    }
}
