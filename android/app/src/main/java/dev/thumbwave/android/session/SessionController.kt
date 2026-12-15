package dev.thumbwave.android.session

import dev.thumbwave.android.input.TouchpadPoint
import dev.thumbwave.android.motion.MotionConfig
import dev.thumbwave.android.net.ControlMessage
import dev.thumbwave.android.net.TouchpadContact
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
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.channels.Channel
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
    private val onSessionActive: () -> Unit = {},
    private val onCleanDisconnect: () -> Unit = {},
    private val onUnexpectedDrop: () -> Unit = {},
) {
    private val _state = MutableStateFlow<SessionState>(SessionState.Disconnected())
    val state: StateFlow<SessionState> = _state.asStateFlow()

    private val _motionConfig = MutableStateFlow(MotionConfig())
    val motionConfig: StateFlow<MotionConfig> = _motionConfig.asStateFlow()

    private val _profileState = MutableStateFlow<ProfileSyncState?>(null)
    val profileState: StateFlow<ProfileSyncState?> = _profileState.asStateFlow()

    private var sessionJob: Job? = null
    private val sessionGen = AtomicLong(0L)
    private val activeConnection = AtomicReference<SessionConnection?>(null)
    private val gracefulCloseConn = AtomicReference<SessionConnection?>(null)
    private val lastNeutralJob = AtomicReference<Job?>(null)

    @Volatile
    private var isPaused: Boolean = false
    private var lastTarget: Pair<HostEndpoint, ClientIdentity>? = null
    private var resumeTarget: Pair<HostEndpoint, ClientIdentity>? = null
    private val pingToken = AtomicInteger(1)
    private val inputSeq = AtomicInteger(0)
    private val motionOutChannel = Channel<UdpMessage.Motion>(Channel.CONFLATED)

    fun connect(host: HostEndpoint, identity: ClientIdentity, pairingToken: String? = null) {
        isPaused = false
        resumeTarget = null
        lastTarget = host to identity
        val gen = sessionGen.incrementAndGet()
        val previousJob = sessionJob
        val previousConn = activeConnection.getAndSet(null)
        previousJob?.cancel()
        sessionJob = scope.launch(ioDispatcher) {
            previousConn?.close()
            previousJob?.cancelAndJoin()
            if (sessionGen.get() != gen) return@launch
            wifiLock.acquire()
            runSessionLoop(gen, host, identity, pairingToken)
        }
    }

    fun disconnect() {
        vibrator.stopAll()
        val conn = activeConnection.get()
        if (conn != null && _state.value is SessionState.Active) {
            lastNeutralJob.set(
                scope.launch(ioDispatcher) {
                    runCatching { conn.sendUdp(UdpMessage.Touchpad()) }
                },
            )
        }
        isPaused = false
        lastTarget = null
        resumeTarget = null
        _motionConfig.value = MotionConfig()
        _profileState.value = null
        closeGracefully(code = "user_disconnect")
        wifiLock.release()
        onCleanDisconnect()
        _state.value = SessionState.Disconnected(DisconnectReason.USER_DISCONNECT)
    }

    fun sendInput(buttons: UInt, lx: Short, ly: Short, rx: Short, ry: Short, lt: UByte, rt: UByte) {
        if (isPaused) return
        val conn = activeConnection.get() ?: return
        val active = _state.value as? SessionState.Active ?: return
        if (active.switching) return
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

    fun sendTouchpad(finger0: TouchpadPoint, finger1: TouchpadPoint) {
        if (isPaused) return
        val conn = activeConnection.get() ?: return
        val active = _state.value as? SessionState.Active ?: return
        if (active.switching) return
        val msg = UdpMessage.Touchpad(
            finger0 = TouchpadContact(
                active = finger0.active,
                trackingId = finger0.trackingId,
                x = finger0.x,
                y = finger0.y,
            ),
            finger1 = TouchpadContact(
                active = finger1.active,
                trackingId = finger1.trackingId,
                x = finger1.x,
                y = finger1.y,
            ),
        )
        scope.launch(ioDispatcher) {
            runCatching { conn.sendUdp(msg) }
        }
    }

    fun sendMotion(msg: UdpMessage.Motion) {
        if (isPaused || !_motionConfig.value.enabled) return
        if (activeConnection.get() == null) return
        val active = _state.value as? SessionState.Active ?: return
        if (active.switching) return
        motionOutChannel.trySend(msg)
    }

    fun dismissFallbackReason() {
        _state.update { current ->
            if (current is SessionState.Active && current.fallbackReason != null) {
                current.copy(fallbackReason = null)
            } else {
                current
            }
        }
    }

    fun selectProfile(profileId: String) {
        if (profileId.isBlank()) return
        val conn = activeConnection.get() ?: return
        if (_state.value !is SessionState.Active) return
        scope.launch(ioDispatcher) {
            runCatching {
                conn.sendControl(ControlMessage.ProfileSync(ProfileSyncCodec.encodeSelect(profileId)))
            }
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
        val neutralJob = scope.launch(ioDispatcher) {
            runCatching { conn.sendUdp(UdpMessage.Touchpad()) }
            runCatching { conn.sendUdp(neutral) }
        }
        lastNeutralJob.set(neutralJob)
    }

    fun onStop() {
        isPaused = true
        vibrator.stopAll()
        _motionConfig.value = MotionConfig()
        _profileState.value = null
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
        onCleanDisconnect()
        if (_state.value !is SessionState.PairingRequired) {
            _state.value = SessionState.Disconnected(DisconnectReason.APP_STOPPED)
        }
    }

    private fun closeGracefully(code: String) {
        sessionGen.incrementAndGet()
        val conn = activeConnection.getAndSet(null)
        val pendingNeutral = lastNeutralJob.getAndSet(null)
        val job = sessionJob
        sessionJob = null
        if (conn != null && scope.isActive) {
            gracefulCloseConn.set(conn)
            job?.cancel()
            val closeJob = scope.launch(ioDispatcher) {
                try {
                    runCatching { pendingNeutral?.join() }
                    runCatching { conn.sendControl(ControlMessage.Disconnect(code = code)) }
                } finally {
                    conn.close()
                    gracefulCloseConn.compareAndSet(conn, null)
                }
            }
            closeJob.invokeOnCompletion {
                conn.close()
                gracefulCloseConn.compareAndSet(conn, null)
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
        gen: Long,
        host: HostEndpoint,
        identity: ClientIdentity,
        initialPairingToken: String?,
    ) {
        var token = initialPairingToken
        var attempt = 0
        var wasActive = false
        while (sessionGen.get() == gen) {
            val outcome = runSingleAttempt(gen, host, identity, token) {
                attempt = 0
                token = null
                wasActive = true
            }
            if (outcome == SessionOutcome.TERMINAL || sessionGen.get() != gen) return
            if (wasActive) {
                // Connection dropped mid-session; the reconnect recycle below
                // counts this dropped session exactly once.
                onUnexpectedDrop()
                wasActive = false
            }
            if (token != null || !trustStore.isTrusted(host.hostId)) {
                if (sessionGen.get() == gen) {
                    wifiLock.release()
                    _state.value = SessionState.Disconnected(
                        if (token != null) DisconnectReason.PAIRING_FAILED else DisconnectReason.CONNECTION_LOST,
                    )
                }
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
        gen: Long,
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
                            return failTerminal(gen, DisconnectReason.PAIRING_FAILED)
                        }
                        trustStore.markTrusted(host)
                    }
                    is ControlMessage.ControlError -> {
                        handleControlError(gen, host, reply, duringPairing = true)
                        return SessionOutcome.TERMINAL
                    }
                    else -> {
                        return failTerminal(gen, DisconnectReason.PAIRING_FAILED)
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
                    handleControlError(gen, host, reply, duringPairing = false)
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
                return failTerminal(gen, DisconnectReason.PROTOCOL_ERROR)
            }
            if (serverHello.udpPort !in 1..65535) {
                return failTerminal(gen, DisconnectReason.PROTOCOL_ERROR)
            }
            _state.value = SessionState.Connected(host, serverHello)

            val slot = when (val reply = conn.receiveControl()) {
                is ControlMessage.SlotAssigned -> reply
                is ControlMessage.ControlError -> {
                    handleControlError(gen, host, reply, duringPairing = false)
                    return SessionOutcome.TERMINAL
                }
                else -> return SessionOutcome.RETRY
            }
            if (slot.sessionId !in 1L..0xFFFF_FFFFL) {
                return failTerminal(gen, DisconnectReason.PROTOCOL_ERROR)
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
            onSessionActive()

            return runActiveLoops(gen, host, conn)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            return SessionOutcome.RETRY
        } finally {
            vibrator.stopAll()
            _motionConfig.value = MotionConfig()
            _profileState.value = null
            activeConnection.compareAndSet(conn, null)
            if (gracefulCloseConn.get() !== conn) {
                conn.close()
            }
        }
    }

    private fun failTerminal(gen: Long, reason: DisconnectReason): SessionOutcome {
        if (sessionGen.get() == gen) {
            wifiLock.release()
            _state.value = SessionState.Disconnected(reason)
        }
        return SessionOutcome.TERMINAL
    }

    private fun handleControlError(
        gen: Long,
        host: HostEndpoint,
        error: ControlMessage.ControlError,
        duringPairing: Boolean,
    ) {
        if (sessionGen.get() != gen) return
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

    private suspend fun runActiveLoops(gen: Long, host: HostEndpoint, conn: SessionConnection): SessionOutcome =
        coroutineScope {
            val pongReceived = AtomicBoolean(false)
            val pingTracker = PingLossTracker()
            val lastHostUdpMs = AtomicLong(clockMs())
            val failsafeTripped = AtomicBoolean(false)
            val outcome = AtomicReference(SessionOutcome.RETRY)

            val pingJob = launch {
                while (isActive) {
                    val tok = pingToken.getAndIncrement().toUInt()
                    val sentAtMs = clockMs()
                    // Only steady-state 1 Hz pings enter the loss window; the
                    // 100 ms bind probes before the first PONG would otherwise
                    // fill the 30-entry window with mostly-unanswered tokens.
                    if (pongReceived.get()) {
                        pingTracker.recordSent(tok, sentAtMs)
                        _state.update { current ->
                            if (current is SessionState.Active) {
                                current.copy(packetLossPercent = pingTracker.packetLossPercent(sentAtMs))
                            } else {
                                current
                            }
                        }
                    }
                    runCatching {
                        conn.sendUdp(UdpMessage.Ping(token = tok, tsUs = sentAtMs.toULong() * 1000UL))
                    }
                    delay(if (pongReceived.get()) RTT_PING_INTERVAL_MS else UDP_BIND_PING_INTERVAL_MS)
                }
            }

            val failsafeJob = launch {
                while (isActive) {
                    val elapsed = clockMs() - lastHostUdpMs.get()
                    if (elapsed >= FAILSAFE_TIMEOUT_MS) {
                        if (failsafeTripped.compareAndSet(false, true)) {
                            pingTracker.reset()
                            vibrator.stopAll()
                            _state.update { current ->
                                if (current is SessionState.Active) {
                                    current.copy(
                                        failsafeTripped = true,
                                        rttMs = null,
                                        packetLossPercent = 0f,
                                    )
                                } else {
                                    current
                                }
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
                            val nowMs = clockMs()
                            val rtt = pingTracker.recordPong(
                                token = msg.token,
                                receivedAtMs = nowMs,
                                echoedTsMs = (msg.tsUs / 1000UL).toLong(),
                            )
                            _state.update { current ->
                                if (current is SessionState.Active) {
                                    current.copy(
                                        rttMs = rtt ?: current.rttMs,
                                        packetLossPercent = pingTracker.packetLossPercent(nowMs),
                                    )
                                } else {
                                    current
                                }
                            }
                        }
                        is UdpMessage.Rumble -> {
                            if (!isPaused) {
                                vibrator.onRumble(msg)
                            }
                        }
                        is UdpMessage.Lightbar -> {
                            _state.update { current ->
                                if (current is SessionState.Active && current.activeMode == "dualsense") {
                                    current.copy(
                                        lightbarRgb = Triple(msg.r.toInt(), msg.g.toInt(), msg.b.toInt()),
                                        playerLedMask = msg.playerLed,
                                    )
                                } else {
                                    current
                                }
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
                        is ControlMessage.SetMotionConfig -> {
                            _motionConfig.value = MotionConfig(
                                enabled = msg.enabled,
                                targetHz = msg.targetHz.coerceIn(MotionConfig.MIN_HZ, MotionConfig.MAX_HZ),
                            )
                        }
                        is ControlMessage.ProfileSync -> {
                            ProfileSyncCodec.parse(msg.profile)?.let { parsed ->
                                _profileState.value = parsed
                            }
                        }
                        is ControlMessage.ModeChanged -> {
                            if (msg.switching) {
                                vibrator.stopAll()
                            }
                            _state.update { current ->
                                if (current is SessionState.Active) {
                                    val resetLb = msg.activeMode != "dualsense"
                                    val nextFallback = when {
                                        msg.switching -> current.fallbackReason
                                        !msg.fallbackReason.isNullOrBlank() -> msg.fallbackReason
                                        else -> null
                                    }
                                    current.copy(
                                        activeMode = msg.activeMode,
                                        switching = msg.switching,
                                        fallbackReason = nextFallback,
                                        lightbarRgb = if (resetLb) null else current.lightbarRgb,
                                        playerLedMask = if (resetLb) null else current.playerLedMask,
                                    )
                                } else {
                                    current
                                }
                            }
                        }
                        is ControlMessage.ControlError -> {
                            handleControlError(gen, host, msg, duringPairing = false)
                            onUnexpectedDrop()
                            outcome.set(SessionOutcome.TERMINAL)
                            break
                        }
                        is ControlMessage.Disconnect -> {
                            if (sessionGen.get() == gen) {
                                wifiLock.release()
                                onCleanDisconnect()
                                _state.value = SessionState.Disconnected(DisconnectReason.CONNECTION_LOST)
                            }
                            outcome.set(SessionOutcome.TERMINAL)
                            break
                        }
                        else -> Unit
                    }
                }
            }

            while (motionOutChannel.tryReceive().isSuccess) {
                // Drain stale motion from any prior session attempt.
            }
            val motionTxJob = launch {
                for (msg in motionOutChannel) {
                    if (!isPaused && _motionConfig.value.enabled) {
                        runCatching { conn.sendUdp(msg) }
                    }
                }
            }

            controlJob.join()
            pingJob.cancel()
            failsafeJob.cancel()
            udpJob.cancel()
            motionTxJob.cancel()
            outcome.get()
        }

    companion object {
        const val PROTOCOL_VERSION = 0
        const val UDP_BIND_PING_INTERVAL_MS = 100L
        const val RTT_PING_INTERVAL_MS = 1_000L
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
