package dev.thumbwave.android.session

import dev.thumbwave.android.net.ControlMessage
import dev.thumbwave.android.net.UdpMessage
import java.util.Base64
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

class SessionController(
    private val scope: CoroutineScope,
    private val transport: SessionTransport,
    private val vibrator: VibratorSink,
    private val wifiLock: WifiLockController,
    private val trustStore: TrustStore,
    private val clockMs: () -> Long = { System.nanoTime() / 1_000_000L },
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
) {
    private val _state = MutableStateFlow<SessionState>(SessionState.Disconnected())
    val state: StateFlow<SessionState> = _state.asStateFlow()

    private var sessionJob: Job? = null
    @Volatile
    private var activeConnection: SessionConnection? = null
    @Volatile
    private var isPaused: Boolean = false
    private var lastTarget: Pair<HostEndpoint, ClientIdentity>? = null
    private var resumeTarget: Pair<HostEndpoint, ClientIdentity>? = null
    private var pingToken: UInt = 1u
    private var inputSeq: UShort = 0u

    fun connect(
        host: HostEndpoint,
        identity: ClientIdentity,
        pairingToken: String? = null,
    ) {
        isPaused = false
        resumeTarget = null
        lastTarget = host to identity
        sessionJob?.cancel()
        activeConnection?.close()
        activeConnection = null
        wifiLock.acquire()
        sessionJob = scope.launch(ioDispatcher) {
            runSessionLoop(host, identity, pairingToken)
        }
    }

    fun disconnect() {
        vibrator.stopAll()
        isPaused = false
        lastTarget = null
        resumeTarget = null
        val conn = activeConnection
        activeConnection = null
        sessionJob?.cancel()
        sessionJob = null
        if (conn != null) {
            scope.launch(ioDispatcher) {
                runCatching { conn.sendControl(ControlMessage.Disconnect(code = "user_disconnect")) }
                conn.close()
            }
        }
        wifiLock.release()
        _state.value = SessionState.Disconnected(DisconnectReason.USER_DISCONNECT)
    }

    fun sendInput(
        buttons: UInt,
        lx: Short,
        ly: Short,
        rx: Short,
        ry: Short,
        lt: UByte,
        rt: UByte,
    ) {
        if (isPaused) return
        val conn = activeConnection ?: return
        if (_state.value !is SessionState.Active) return
        val seq = ++inputSeq
        val msg = UdpMessage.InputState(
            seq = seq,
            buttons = buttons,
            lx = lx,
            ly = ly,
            rx = rx,
            ry = ry,
            lt = lt,
            rt = rt,
        )
        scope.launch(ioDispatcher) {
            runCatching { conn.sendUdp(msg) }
        }
    }

    fun onPause() {
        isPaused = true
        vibrator.stopAll()
        val conn = activeConnection ?: return
        if (_state.value !is SessionState.Active) return
        val seq = ++inputSeq
        val neutral = UdpMessage.InputState(
            seq = seq,
            buttons = 0u,
            lx = 0,
            ly = 0,
            rx = 0,
            ry = 0,
            lt = 0u,
            rt = 0u,
        )
        scope.launch(ioDispatcher) {
            runCatching { conn.sendUdp(neutral) }
        }
    }

    fun onStop() {
        isPaused = true
        vibrator.stopAll()
        val shouldAutoReconnect = when (_state.value) {
            is SessionState.Handshaking,
            is SessionState.Connected,
            is SessionState.Active,
            is SessionState.Reconnecting,
            -> true
            else -> false
        }
        if (shouldAutoReconnect) {
            resumeTarget = lastTarget
        }
        val conn = activeConnection
        activeConnection = null
        sessionJob?.cancel()
        sessionJob = null
        if (conn != null) {
            scope.launch(ioDispatcher) {
                runCatching { conn.sendControl(ControlMessage.Disconnect(code = "app_stopped")) }
                conn.close()
            }
        }
        wifiLock.release()
        if (_state.value !is SessionState.PairingRequired) {
            _state.value = SessionState.Disconnected(DisconnectReason.APP_STOPPED)
        }
    }

    fun onResume() {
        isPaused = false
        val target = resumeTarget ?: return
        if (_state.value == SessionState.Disconnected(DisconnectReason.APP_STOPPED) &&
            trustStore.isTrusted(target.first.hostId)
        ) {
            resumeTarget = null
            connect(target.first, target.second)
        }
    }

    private enum class SessionOutcome { TERMINAL, RETRY }

    private suspend fun runSessionLoop(
        host: HostEndpoint,
        identity: ClientIdentity,
        initialPairingToken: String?,
    ) {
        var token = initialPairingToken
        var attempt = 0
        while (true) {
            val outcome = runSingleAttempt(host, identity, token) {
                attempt = 0
                token = null
            }
            if (outcome == SessionOutcome.TERMINAL) return
            if (token != null || !trustStore.isTrusted(host.hostId)) {
                wifiLock.release()
                _state.value = SessionState.Disconnected(
                    if (token != null) DisconnectReason.PAIRING_FAILED else DisconnectReason.CONNECTION_LOST,
                )
                return
            }
            attempt++
            _state.value = SessionState.Reconnecting(host, attempt)
            val backoffMs = (RECONNECT_INITIAL_DELAY_MS shl (attempt - 1).coerceAtMost(4))
                .coerceAtMost(RECONNECT_MAX_DELAY_MS)
            delay(backoffMs)
        }
    }

    private suspend fun runSingleAttempt(
        host: HostEndpoint,
        identity: ClientIdentity,
        pairingToken: String?,
        onActive: () -> Unit,
    ): SessionOutcome {
        _state.value = SessionState.Handshaking(host)
        val conn = try {
            transport.connect(host, identity)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            vibrator.stopAll()
            return SessionOutcome.RETRY
        }
        activeConnection = conn
        try {
            if (pairingToken != null) {
                _state.value = SessionState.Pairing(host)
                conn.sendControl(
                    ControlMessage.PairRequest(
                        protocolVersion = PROTOCOL_VERSION,
                        token = pairingToken,
                    ),
                )
                when (val reply = conn.receiveControl()) {
                    is ControlMessage.PairResult -> {
                        if (!reply.ok) {
                            wifiLock.release()
                            _state.value = SessionState.Disconnected(DisconnectReason.PAIRING_FAILED)
                            return SessionOutcome.TERMINAL
                        }
                        trustStore.markTrusted(host)
                    }
                    is ControlMessage.ControlError -> {
                        handleControlError(host, reply, duringPairing = true)
                        return SessionOutcome.TERMINAL
                    }
                    else -> {
                        wifiLock.release()
                        _state.value = SessionState.Disconnected(DisconnectReason.PAIRING_FAILED)
                        return SessionOutcome.TERMINAL
                    }
                }
            }

            conn.sendControl(
                ControlMessage.ClientHello(
                    protocolVersion = PROTOCOL_VERSION,
                    deviceName = identity.deviceName,
                    platform = "android",
                    caps = identity.caps,
                ),
            )
            val serverHello = when (val reply = conn.receiveControl()) {
                is ControlMessage.ServerHello -> reply
                is ControlMessage.ControlError -> {
                    handleControlError(host, reply, duringPairing = false)
                    return SessionOutcome.TERMINAL
                }
                else -> return SessionOutcome.RETRY
            }
            _state.value = SessionState.Connected(host, serverHello)

            val slot = when (val reply = conn.receiveControl()) {
                is ControlMessage.SlotAssigned -> reply
                is ControlMessage.ControlError -> {
                    handleControlError(host, reply, duringPairing = false)
                    return SessionOutcome.TERMINAL
                }
                else -> return SessionOutcome.RETRY
            }
            val secretB64 = slot.udpMasterSecret
                ?: return SessionOutcome.RETRY
            val secret = Base64.getUrlDecoder().decode(secretB64)
            val sessionId = slot.sessionId.toUInt()
            conn.startUdp(serverHello.udpPort, sessionId, secret)

            _state.value = SessionState.Active(
                host = host,
                slotIndex = slot.slotIndex,
                activeMode = slot.activeMode,
                sessionId = sessionId,
            )
            onActive()

            return runActiveLoops(host, conn)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            return SessionOutcome.RETRY
        } finally {
            vibrator.stopAll()
            activeConnection = null
            conn.close()
        }
    }

    private fun handleControlError(
        host: HostEndpoint,
        error: ControlMessage.ControlError,
        duringPairing: Boolean,
    ) {
        wifiLock.release()
        if (error.code == ERROR_CODE_NOT_PAIRED || error.name == ERROR_NAME_NOT_PAIRED) {
            trustStore.clearTrust(host.hostId)
            _state.value = SessionState.PairingRequired(
                host = host,
                reason = error.message ?: error.name,
            )
        } else {
            _state.value = SessionState.Disconnected(
                if (duringPairing) DisconnectReason.PAIRING_FAILED else DisconnectReason.PROTOCOL_ERROR,
            )
        }
    }

    private suspend fun runActiveLoops(
        host: HostEndpoint,
        conn: SessionConnection,
    ): SessionOutcome = coroutineScope {
        var pongReceived = false
        var lastHostUdpMs = clockMs()
        var failsafeTripped = false
        var outcome = SessionOutcome.RETRY

        val bindPingJob = launch {
            while (isActive && !pongReceived) {
                val tok = pingToken++
                runCatching {
                    conn.sendUdp(UdpMessage.Ping(token = tok, tsUs = clockMs().toULong() * 1000UL))
                }
                delay(UDP_BIND_PING_INTERVAL_MS)
            }
        }

        val failsafeJob = launch {
            while (isActive) {
                val elapsed = clockMs() - lastHostUdpMs
                if (elapsed >= FAILSAFE_TIMEOUT_MS) {
                    if (!failsafeTripped) {
                        failsafeTripped = true
                        vibrator.stopAll()
                        val current = _state.value
                        if (current is SessionState.Active) {
                            _state.value = current.copy(failsafeTripped = true)
                        }
                    }
                    delay(FAILSAFE_POLL_MS)
                } else {
                    delay(FAILSAFE_TIMEOUT_MS - elapsed)
                }
            }
        }

        val udpJob = launch {
            while (isActive) {
                val msg = conn.receiveUdp() ?: break
                lastHostUdpMs = clockMs()
                if (failsafeTripped) {
                    failsafeTripped = false
                    val current = _state.value
                    if (current is SessionState.Active) {
                        _state.value = current.copy(failsafeTripped = false)
                    }
                }
                when (msg) {
                    is UdpMessage.Ping -> {
                        runCatching {
                            conn.sendUdp(
                                UdpMessage.Pong(
                                    token = msg.token,
                                    tsUs = msg.tsUs,
                                    peerTsUs = clockMs().toULong() * 1000UL,
                                ),
                            )
                        }
                    }
                    is UdpMessage.Pong -> {
                        pongReceived = true
                    }
                    is UdpMessage.Rumble -> {
                        if (!isPaused) {
                            vibrator.onRumble(msg)
                        }
                    }
                    else -> Unit
                }
            }
        }

        val controlJob = launch {
            while (isActive) {
                val msg = conn.receiveControl() ?: break
                when (msg) {
                    is ControlMessage.StopAll -> vibrator.stopAll(msg.rumbleSeq)
                    is ControlMessage.ControlError -> {
                        handleControlError(host, msg, duringPairing = false)
                        outcome = SessionOutcome.TERMINAL
                        break
                    }
                    is ControlMessage.Disconnect -> {
                        wifiLock.release()
                        _state.value = SessionState.Disconnected(DisconnectReason.CONNECTION_LOST)
                        outcome = SessionOutcome.TERMINAL
                        break
                    }
                    else -> Unit
                }
            }
        }

        controlJob.join()
        bindPingJob.cancel()
        failsafeJob.cancel()
        udpJob.cancel()
        outcome
    }

    companion object {
        const val PROTOCOL_VERSION = 0
        const val UDP_BIND_PING_INTERVAL_MS = 100L
        const val FAILSAFE_TIMEOUT_MS = 500L
        private const val FAILSAFE_POLL_MS = 50L
        const val RECONNECT_INITIAL_DELAY_MS = 500L
        const val RECONNECT_MAX_DELAY_MS = 5_000L
        const val ERROR_CODE_NOT_PAIRED = 2
        const val ERROR_NAME_NOT_PAIRED = "not_paired"
    }
}
