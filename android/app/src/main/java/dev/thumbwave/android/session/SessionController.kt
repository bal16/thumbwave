package dev.thumbwave.android.session

import dev.thumbwave.android.net.ControlMessage
import dev.thumbwave.android.net.UdpMessage
import java.util.Base64
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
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
import kotlinx.coroutines.flow.update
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
    private val activeConnection = AtomicReference<SessionConnection?>(null)
    private val gracefulCloseConn = AtomicReference<SessionConnection?>(null)
    @Volatile
    private var isPaused: Boolean = false
    private var lastTarget: Pair<HostEndpoint, ClientIdentity>? = null
    private var resumeTarget: Pair<HostEndpoint, ClientIdentity>? = null
    private val pingToken = AtomicInteger(1)
    private val inputSeq = AtomicInteger(0)

    fun connect(
        host: HostEndpoint,
        identity: ClientIdentity,
        pairingToken: String? = null,
    ) {
        isPaused = false
        resumeTarget = null
        lastTarget = host to identity
        sessionJob?.cancel()
        activeConnection.getAndSet(null)?.close()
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
        closeGracefully(code = "user_disconnect")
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
        val conn = activeConnection.get() ?: return
        if (_state.value !is SessionState.Active) return
        val seq = inputSeq.incrementAndGet().toUShort()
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
        val conn = activeConnection.get() ?: return
        if (_state.value !is SessionState.Active) return
        val seq = inputSeq.incrementAndGet().toUShort()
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
        closeGracefully(code = "app_stopped")
        wifiLock.release()
        if (_state.value !is SessionState.PairingRequired) {
            _state.value = SessionState.Disconnected(DisconnectReason.APP_STOPPED)
        }
    }

    private fun closeGracefully(code: String) {
        val conn = activeConnection.getAndSet(null)
        val job = sessionJob
        sessionJob = null
        if (conn != null && scope.isActive) {
            gracefulCloseConn.set(conn)
            job?.cancel()
            scope.launch(ioDispatcher) {
                try {
                    runCatching { conn.sendControl(ControlMessage.Disconnect(code = code)) }
                } finally {
                    conn.close()
                    gracefulCloseConn.compareAndSet(conn, null)
                }
            }
        } else {
            job?.cancel()
            conn?.close()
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
        activeConnection.set(conn)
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
            if (serverHello.protocolVersion != PROTOCOL_VERSION) {
                runCatching {
                    conn.sendControl(
                        ControlMessage.ControlError(
                            code = ERROR_CODE_UNSUPPORTED_VERSION,
                            name = ERROR_NAME_UNSUPPORTED_VERSION,
                            message = "Unsupported protocol version ${serverHello.protocolVersion}",
                        ),
                    )
                }
                wifiLock.release()
                _state.value = SessionState.Disconnected(DisconnectReason.PROTOCOL_ERROR)
                return SessionOutcome.TERMINAL
            }
            if (serverHello.udpPort !in 1..65535) {
                wifiLock.release()
                _state.value = SessionState.Disconnected(DisconnectReason.PROTOCOL_ERROR)
                return SessionOutcome.TERMINAL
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
            if (slot.sessionId !in 1L..0xFFFF_FFFFL) {
                wifiLock.release()
                _state.value = SessionState.Disconnected(DisconnectReason.PROTOCOL_ERROR)
                return SessionOutcome.TERMINAL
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
            activeConnection.compareAndSet(conn, null)
            if (gracefulCloseConn.get() !== conn) {
                conn.close()
            }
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
        val pongReceived = AtomicBoolean(false)
        val lastHostUdpMs = AtomicLong(clockMs())
        val failsafeTripped = AtomicBoolean(false)
        val outcome = AtomicReference(SessionOutcome.RETRY)

        val bindPingJob = launch {
            while (isActive && !pongReceived.get()) {
                val tok = pingToken.getAndIncrement().toUInt()
                runCatching {
                    conn.sendUdp(UdpMessage.Ping(token = tok, tsUs = clockMs().toULong() * 1000UL))
                }
                delay(UDP_BIND_PING_INTERVAL_MS)
            }
        }

        val failsafeJob = launch {
            while (isActive) {
                val elapsed = clockMs() - lastHostUdpMs.get()
                if (elapsed >= FAILSAFE_TIMEOUT_MS) {
                    if (failsafeTripped.compareAndSet(false, true)) {
                        vibrator.stopAll()
                        _state.update { current ->
                            if (current is SessionState.Active) current.copy(failsafeTripped = true) else current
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
                lastHostUdpMs.set(clockMs())
                if (failsafeTripped.compareAndSet(true, false)) {
                    _state.update { current ->
                        if (current is SessionState.Active) current.copy(failsafeTripped = false) else current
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
                        pongReceived.set(true)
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
                        outcome.set(SessionOutcome.TERMINAL)
                        break
                    }
                    is ControlMessage.Disconnect -> {
                        wifiLock.release()
                        _state.value = SessionState.Disconnected(DisconnectReason.CONNECTION_LOST)
                        outcome.set(SessionOutcome.TERMINAL)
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
        outcome.get()
    }

    companion object {
        const val PROTOCOL_VERSION = 0
        const val UDP_BIND_PING_INTERVAL_MS = 100L
        const val FAILSAFE_TIMEOUT_MS = 500L
        private const val FAILSAFE_POLL_MS = 50L
        const val RECONNECT_INITIAL_DELAY_MS = 500L
        const val RECONNECT_MAX_DELAY_MS = 5_000L
        const val ERROR_CODE_UNSUPPORTED_VERSION = 1
        const val ERROR_NAME_UNSUPPORTED_VERSION = "unsupported_version"
        const val ERROR_CODE_NOT_PAIRED = 2
        const val ERROR_NAME_NOT_PAIRED = "not_paired"
    }
}
