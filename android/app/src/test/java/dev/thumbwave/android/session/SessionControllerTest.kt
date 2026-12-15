package dev.thumbwave.android.session

import dev.thumbwave.android.motion.MotionConfig
import dev.thumbwave.android.net.ClientCapsPayload
import dev.thumbwave.android.net.ControlMessage
import dev.thumbwave.android.net.RumbleOp
import dev.thumbwave.android.net.UdpMessage
import java.util.Base64
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class SessionControllerTest {

    @Test
    fun trustedConnectReachesActiveStartsUdpAndBindsReturnAddress() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher)
        val conn = env.transport.enqueueConnection()

        env.controller.connect(TEST_HOST, TEST_IDENTITY)
        runCurrent()

        // Client sends ClientHello
        val sentHello = conn.sentControl.removeFirst() as ControlMessage.ClientHello
        assertEquals(0, sentHello.protocolVersion)
        assertEquals(TEST_IDENTITY.deviceName, sentHello.deviceName)
        assertEquals("android", sentHello.platform)

        // Host replies ServerHello + SlotAssigned
        conn.pushControl(
            ControlMessage.ServerHello(
                protocolVersion = 0,
                hostName = "linux-pc",
                supportedModes = listOf("generic"),
                udpPort = 47801,
            ),
        )
        conn.pushControl(
            ControlMessage.SlotAssigned(
                slotIndex = 0,
                activeMode = "generic",
                sessionId = 0x11223344L,
                udpMasterSecret = TEST_SECRET_B64,
            ),
        )
        runCurrent()

        val active = env.controller.state.value as SessionState.Active
        assertEquals(0, active.slotIndex)
        assertEquals("generic", active.activeMode)
        assertEquals(0x11223344u, active.sessionId)
        assertEquals(1, env.wifiLock.acquireCount)
        assertEquals(47801, conn.udpPort)
        assertTrue(TEST_SECRET.contentEquals(conn.udpMasterSecret))

        // Client sends UDP PING to bind return address until PONG
        assertTrue(conn.sentUdp.any { it is UdpMessage.Ping })

        // Host sends UDP PING -> client replies PONG
        conn.pushUdp(UdpMessage.Ping(token = 42u, tsUs = 1000UL))
        runCurrent()
        val pong = conn.sentUdp.filterIsInstance<UdpMessage.Pong>().single()
        assertEquals(42u, pong.token)
        assertEquals(1000UL, pong.tsUs)

        // Host sends RUMBLE -> forwarded to VibratorSink
        val rumble = UdpMessage.Rumble(
            rumbleSeq = 1u,
            effectId = 7u,
            op = RumbleOp.PLAY,
            strong = 40000u,
            weak = 10000u,
            durationMs = 500u,
            delayMs = 0u,
        )
        conn.pushUdp(rumble)
        runCurrent()
        assertEquals(listOf(rumble), env.vibrator.rumbles)

        // Host sends TCP StopAll -> forwarded to VibratorSink
        conn.pushControl(ControlMessage.StopAll(rumbleSeq = 2))
        runCurrent()
        assertTrue(env.vibrator.stopAllSeqs.contains(2))

        env.controller.disconnect()
        runCurrent()
    }

    @Test
    fun firstTimePairingSendsPairRequestMarksHostTrustedAndBecomesActive() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher, trusted = mutableSetOf())
        val conn = env.transport.enqueueConnection()

        env.controller.connect(TEST_HOST, TEST_IDENTITY, pairingToken = "one-time-tok")
        runCurrent()

        assertTrue(env.controller.state.value is SessionState.Pairing)
        val pairReq = conn.sentControl.removeFirst() as ControlMessage.PairRequest
        assertEquals(0, pairReq.protocolVersion)
        assertEquals("one-time-tok", pairReq.token)

        conn.pushControl(ControlMessage.PairResult(ok = true))
        conn.pushControl(
            ControlMessage.ServerHello(
                protocolVersion = 0,
                hostName = "linux-pc",
                supportedModes = listOf("generic"),
                udpPort = 47801,
            ),
        )
        conn.pushControl(
            ControlMessage.SlotAssigned(
                slotIndex = 0,
                activeMode = "generic",
                sessionId = 0xAABBCCDDL,
                udpMasterSecret = TEST_SECRET_B64,
            ),
        )
        runCurrent()

        assertTrue(env.trustStore.isTrusted(TEST_HOST.hostId))
        assertTrue(env.controller.state.value is SessionState.Active)
        assertTrue(conn.sentControl.removeFirst() is ControlMessage.ClientHello)

        env.controller.disconnect()
        runCurrent()
    }

    @Test
    fun notPairedErrorClearsTrustAndPromptsRePairingWithoutLooping() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher)
        val conn = env.transport.enqueueConnection()

        env.controller.connect(TEST_HOST, TEST_IDENTITY)
        runCurrent()

        conn.pushControl(
            ControlMessage.ControlError(
                code = 2,
                name = "not_paired",
                message = "client key revoked",
            ),
        )
        runCurrent()

        advanceTimeBy(5_000)
        runCurrent()

        assertTrue(!env.trustStore.isTrusted(TEST_HOST.hostId))
        val state = env.controller.state.value as SessionState.PairingRequired
        assertEquals(TEST_HOST, state.host)
        assertEquals("client key revoked", state.reason)
        assertEquals(1, env.transport.connectCalls.size)
        assertTrue(!env.wifiLock.held)
        assertTrue(conn.closed)
    }

    @Test
    fun onPauseStopsVibrationAndSendsNeutralInputState() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher)
        val conn = env.connectToActive()

        env.controller.sendInput(buttons = 0x0Fu, lx = 12000, ly = -8000, rx = 500, ry = -500, lt = 200u, rt = 100u)
        runCurrent()
        val beforePause = conn.sentUdp.filterIsInstance<UdpMessage.InputState>().last()
        assertEquals(0x0Fu, beforePause.buttons)

        env.controller.onPause()
        runCurrent()

        assertTrue(env.vibrator.stopAllSeqs.isNotEmpty())
        val neutral = conn.sentUdp.filterIsInstance<UdpMessage.InputState>().last()
        assertEquals(0u, neutral.buttons)
        assertEquals(0.toShort(), neutral.lx)
        assertEquals(0.toShort(), neutral.ly)
        assertEquals(0.toShort(), neutral.rx)
        assertEquals(0.toShort(), neutral.ry)
        assertEquals(0u.toUByte(), neutral.lt)
        assertEquals(0u.toUByte(), neutral.rt)
        assertEquals((beforePause.seq + 1u).toUShort(), neutral.seq)

        // While paused, incoming RUMBLE must be ignored (Hard Rule 5)
        conn.pushUdp(
            UdpMessage.Rumble(
                rumbleSeq = 5u,
                effectId = 1u,
                op = RumbleOp.PLAY,
                strong = 65535u,
                weak = 65535u,
                durationMs = 500u,
                delayMs = 0u,
            ),
        )
        runCurrent()
        assertTrue(env.vibrator.rumbles.isEmpty())

        env.controller.disconnect()
        runCurrent()
    }

    @Test
    fun onStopDisconnectsAndReleasesWifiLockAndOnResumeAutoReconnects() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher)
        val conn1 = env.connectToActive(sessionId = 0x11111111L)

        env.controller.onStop()
        runCurrent()

        assertTrue(conn1.closed)
        assertTrue(conn1.sentControl.any { it is ControlMessage.Disconnect })
        assertTrue(!env.wifiLock.held)
        assertEquals(SessionState.Disconnected(DisconnectReason.APP_STOPPED), env.controller.state.value)

        // Return to app -> auto-reconnects cleanly with a fresh session (Host superseding)
        val conn2 = env.transport.enqueueConnection()
        env.controller.onResume()
        runCurrent()

        conn2.pushControl(
            ControlMessage.ServerHello(
                protocolVersion = 0,
                hostName = "linux-pc",
                supportedModes = listOf("generic"),
                udpPort = 47801,
            ),
        )
        conn2.pushControl(
            ControlMessage.SlotAssigned(
                slotIndex = 0,
                activeMode = "generic",
                sessionId = 0x22222222L,
                udpMasterSecret = TEST_SECRET_B64,
            ),
        )
        runCurrent()

        val active = env.controller.state.value as SessionState.Active
        assertEquals(0x22222222u, active.sessionId)
        assertTrue(env.wifiLock.held)
        assertEquals(2, env.transport.connectCalls.size)

        env.controller.disconnect()
        runCurrent()
    }

    @Test
    fun failsafeTripsWithin500msWithoutHostUdpPacketsAndResetsOnValidPacket() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher)
        val conn = env.connectToActive()

        // Host keeps sending PING every 200ms -> failsafe must NOT trip
        repeat(4) {
            advanceTimeBy(200)
            conn.pushUdp(UdpMessage.Ping(token = it.toUInt(), tsUs = 1000UL))
            runCurrent()
        }
        assertEquals(false, (env.controller.state.value as SessionState.Active).failsafeTripped)
        assertTrue(env.vibrator.stopAllSeqs.isEmpty())

        // Now Host packets stop -> within 500ms failsafe trips and stops vibration
        advanceTimeBy(500)
        runCurrent()
        assertEquals(true, (env.controller.state.value as SessionState.Active).failsafeTripped)
        assertEquals(1, env.vibrator.stopAllSeqs.size)

        // Valid Host UDP packet resumes -> failsafe clears
        conn.pushUdp(UdpMessage.Ping(token = 99u, tsUs = 2000UL))
        runCurrent()
        assertEquals(false, (env.controller.state.value as SessionState.Active).failsafeTripped)

        env.controller.disconnect()
        runCurrent()
    }

    @Test
    fun unexpectedConnectionDropTriggersAutoReconnectWithFreshSession() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher)
        val conn1 = env.connectToActive(sessionId = 0x11111111L)

        // Enqueue replacement connection for reconnect
        val conn2 = env.transport.enqueueConnection()
        conn1.closeRemote()
        runCurrent()

        assertTrue(env.vibrator.stopAllSeqs.isNotEmpty())
        val reconnecting = env.controller.state.value as SessionState.Reconnecting
        assertEquals(1, reconnecting.attempt)

        advanceTimeBy(SessionController.RECONNECT_INITIAL_DELAY_MS)
        runCurrent()

        conn2.pushControl(
            ControlMessage.ServerHello(
                protocolVersion = 0,
                hostName = "linux-pc",
                supportedModes = listOf("generic"),
                udpPort = 47801,
            ),
        )
        conn2.pushControl(
            ControlMessage.SlotAssigned(
                slotIndex = 0,
                activeMode = "generic",
                sessionId = 0x33333333L,
                udpMasterSecret = TEST_SECRET_B64,
            ),
        )
        runCurrent()

        val active = env.controller.state.value as SessionState.Active
        assertEquals(0x33333333u, active.sessionId)
        assertEquals(2, env.transport.connectCalls.size)

        env.controller.disconnect()
        runCurrent()
    }

    @Test
    fun unsupportedServerHelloVersionRejectsWithProtocolErrorWithoutLooping() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher)
        val conn = env.transport.enqueueConnection()

        env.controller.connect(TEST_HOST, TEST_IDENTITY)
        runCurrent()

        conn.pushControl(
            ControlMessage.ServerHello(
                protocolVersion = 99,
                hostName = "future-host",
                supportedModes = listOf("generic"),
                udpPort = 47801,
            ),
        )
        runCurrent()

        advanceTimeBy(5_000)
        runCurrent()

        assertEquals(SessionState.Disconnected(DisconnectReason.PROTOCOL_ERROR), env.controller.state.value)
        assertTrue(!env.wifiLock.held)
        assertEquals(1, env.transport.connectCalls.size)
        val errMsg = conn.sentControl.filterIsInstance<ControlMessage.ControlError>().single()
        assertEquals(SessionController.ERROR_CODE_UNSUPPORTED_VERSION, errMsg.code)
        assertEquals(SessionController.ERROR_NAME_UNSUPPORTED_VERSION, errMsg.name)
    }

    @Test
    fun matchingPongAfterBindPopulatesRttMsAndPeriodicPingUpdatesIt() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher)
        val conn = env.connectToActive()

        val firstPing = conn.sentUdp.filterIsInstance<UdpMessage.Ping>().last()
        advanceTimeBy(14)
        conn.pushUdp(UdpMessage.Pong(token = firstPing.token, tsUs = firstPing.tsUs, peerTsUs = 999UL))
        runCurrent()

        // Bind-phase probes are not tracked in the loss window: the first
        // PONG only switches cadence to 1 Hz, so RTT is still unknown.
        val active1 = env.controller.state.value as SessionState.Active
        assertEquals(null, active1.rttMs)

        // Mismatched token PONG is ignored
        conn.pushUdp(UdpMessage.Pong(token = firstPing.token + 99u, tsUs = 0UL, peerTsUs = 0UL))
        runCurrent()
        assertEquals(null, (env.controller.state.value as SessionState.Active).rttMs)

        // Advance to t=100ms so pingJob sends its next PING and switches to 1 Hz RTT pings
        advanceTimeBy(SessionController.UDP_BIND_PING_INTERVAL_MS - 14)
        runCurrent()
        val pingsAfterBind = conn.sentUdp.filterIsInstance<UdpMessage.Ping>()
        val secondPing = pingsAfterBind.last()
        advanceTimeBy(23)
        conn.pushUdp(UdpMessage.Pong(token = secondPing.token, tsUs = secondPing.tsUs, peerTsUs = 2000UL))
        runCurrent()
        assertEquals(23, (env.controller.state.value as SessionState.Active).rttMs)

        // Periodic 1 Hz ping sends after RTT_PING_INTERVAL_MS while host UDP keeps link alive
        val countBeforeRttInterval = conn.sentUdp.count { it is UdpMessage.Ping }
        repeat(2) {
            advanceTimeBy(400)
            conn.pushUdp(UdpMessage.Ping(token = (50 + it).toUInt(), tsUs = 1000UL))
            runCurrent()
        }
        advanceTimeBy(SessionController.RTT_PING_INTERVAL_MS - 800)
        runCurrent()
        val thirdPing = conn.sentUdp.filterIsInstance<UdpMessage.Ping>().last()
        assertTrue(conn.sentUdp.count { it is UdpMessage.Ping } > countBeforeRttInterval)
        // Future tsUs PONG is ignored
        conn.pushUdp(
            UdpMessage.Pong(
                token = thirdPing.token,
                tsUs = (thirdPing.tsUs + 500_000UL),
                peerTsUs = 3000UL,
            ),
        )
        runCurrent()
        assertEquals(23, (env.controller.state.value as SessionState.Active).rttMs)

        // Failsafe clears RTT to null
        advanceTimeBy(SessionController.FAILSAFE_TIMEOUT_MS)
        runCurrent()
        val tripped = env.controller.state.value as SessionState.Active
        assertTrue(tripped.failsafeTripped)
        assertEquals(null, tripped.rttMs)

        env.controller.disconnect()
        runCurrent()
    }

    @Test
    fun lightbarUpdatesInDualSenseResetsOnModeChangeAndPauseSendsNeutralTouchpad() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher)
        val conn = env.transport.enqueueConnection()
        env.controller.connect(TEST_HOST, TEST_IDENTITY)
        runCurrent()
        conn.pushControl(
            ControlMessage.ServerHello(
                protocolVersion = 0,
                hostName = "linux-pc",
                supportedModes = listOf("generic", "dualsense"),
                udpPort = 47801,
            ),
        )
        conn.pushControl(
            ControlMessage.SlotAssigned(
                slotIndex = 0,
                activeMode = "dualsense",
                sessionId = 0x11223344L,
                udpMasterSecret = TEST_SECRET_B64,
            ),
        )
        runCurrent()

        conn.pushUdp(UdpMessage.Lightbar(r = 10u, g = 200u, b = 255u, playerLed = 0x05u))
        runCurrent()
        val active = env.controller.state.value as SessionState.Active
        assertEquals(Triple(10, 200, 255), active.lightbarRgb)
        assertEquals(0x05u.toUByte(), active.playerLedMask)

        // Switching away from dualsense resets lightbar and playerLedMask to null.
        conn.pushControl(ControlMessage.ModeChanged(activeMode = "generic", switching = false))
        runCurrent()
        val afterMode = env.controller.state.value as SessionState.Active
        assertEquals(null, afterMode.lightbarRgb)
        assertEquals(null, afterMode.playerLedMask)

        // onPause sends neutral TOUCHPAD packet.
        env.controller.onPause()
        runCurrent()
        val neutralTp = conn.sentUdp.filterIsInstance<UdpMessage.Touchpad>().last()
        assertEquals(UdpMessage.Touchpad(), neutralTp)

        env.controller.disconnect()
        runCurrent()
    }

    private fun TestEnv.connectToActive(sessionId: Long = 0x11223344L): FakeSessionConnection {
        val conn = transport.enqueueConnection()
        controller.connect(TEST_HOST, TEST_IDENTITY)
        testScope.runCurrent()
        conn.pushControl(
            ControlMessage.ServerHello(
                protocolVersion = 0,
                hostName = "linux-pc",
                supportedModes = listOf("generic"),
                udpPort = 47801,
            ),
        )
        conn.pushControl(
            ControlMessage.SlotAssigned(
                slotIndex = 0,
                activeMode = "generic",
                sessionId = sessionId,
                udpMasterSecret = TEST_SECRET_B64,
            ),
        )
        testScope.runCurrent()
        return conn
    }

    @Test
    fun setMotionConfigUpdatesStateSendMotionAndResetsOnLifecycle() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher)

        assertEquals(MotionConfig(enabled = false, targetHz = 100), env.controller.motionConfig.value)

        val sampleMotion = UdpMessage.Motion(
            tsUs = 1234UL,
            accelX = 0f,
            accelY = 0f,
            accelZ = 9.8f,
            gyroX = 0.1f,
            gyroY = 0.2f,
            gyroZ = 0.3f,
            rotation = 0u,
        )

        // Dropped when disconnected
        env.controller.sendMotion(sampleMotion)
        runCurrent()

        val conn = env.connectToActive()
        assertEquals(MotionConfig(enabled = false, targetHz = 100), env.controller.motionConfig.value)

        // Dropped when motionConfig is disabled
        env.controller.sendMotion(sampleMotion)
        runCurrent()
        assertTrue(conn.sentUdp.filterIsInstance<UdpMessage.Motion>().isEmpty())

        // Host enables motion with out-of-range targetHz -> clamped to 200
        conn.pushControl(ControlMessage.SetMotionConfig(enabled = true, targetHz = 500))
        runCurrent()
        assertEquals(MotionConfig(enabled = true, targetHz = 200), env.controller.motionConfig.value)

        // Active + enabled + not paused -> sent over UDP
        env.controller.sendMotion(sampleMotion)
        runCurrent()
        assertEquals(listOf(sampleMotion), conn.sentUdp.filterIsInstance<UdpMessage.Motion>())

        // Paused -> dropped silently
        env.controller.onPause()
        env.controller.sendMotion(sampleMotion)
        runCurrent()
        assertEquals(1, conn.sentUdp.filterIsInstance<UdpMessage.Motion>().size)

        // Resumed -> sent again
        env.controller.onResume()
        env.controller.sendMotion(sampleMotion)
        runCurrent()
        assertEquals(2, conn.sentUdp.filterIsInstance<UdpMessage.Motion>().size)

        // Disconnect resets motionConfig
        env.controller.disconnect()
        runCurrent()
        assertEquals(MotionConfig(enabled = false, targetHz = 100), env.controller.motionConfig.value)
    }

    @Test
    fun motionConfigResetsOnStopAndAttemptEnd() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher)

        val conn1 = env.connectToActive()
        conn1.pushControl(ControlMessage.SetMotionConfig(enabled = true, targetHz = 150))
        runCurrent()
        assertEquals(MotionConfig(enabled = true, targetHz = 150), env.controller.motionConfig.value)

        env.controller.onStop()
        runCurrent()
        assertEquals(MotionConfig(enabled = false, targetHz = 100), env.controller.motionConfig.value)

        // Reconnect, enable motion, then host closes control channel (attempt ends)
        val conn2 = env.transport.enqueueConnection()
        env.controller.onResume()
        runCurrent()
        conn2.pushControl(
            ControlMessage.ServerHello(
                protocolVersion = 0,
                hostName = "linux-pc",
                supportedModes = listOf("generic"),
                udpPort = 47801,
            ),
        )
        conn2.pushControl(
            ControlMessage.SlotAssigned(
                slotIndex = 0,
                activeMode = "generic",
                sessionId = 0x11223344L,
                udpMasterSecret = TEST_SECRET_B64,
            ),
        )
        runCurrent()
        conn2.pushControl(ControlMessage.SetMotionConfig(enabled = true, targetHz = 120))
        runCurrent()
        assertEquals(MotionConfig(enabled = true, targetHz = 120), env.controller.motionConfig.value)

        conn2.pushControl(ControlMessage.Disconnect(code = "host_shutdown"))
        runCurrent()
        assertEquals(MotionConfig(enabled = false, targetHz = 100), env.controller.motionConfig.value)
    }

    @Test
    fun profileSyncUpdatesStateAndSelectProfileSendsWithoutReconnecting() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher)

        val conn = env.connectToActive()
        val syncJson = """
            {
              "active": {
                "id": "eden-motion",
                "name": "Eden Motion",
                "mode": "generic_dsu",
                "built_in": true,
                "motion": {"enabled": true, "target_hz": 100, "activation": "always_on", "sensitivity": 1.0, "deadzone": 0.02}
              },
              "profiles": [
                {"id": "default-generic", "name": "Default Generic", "mode": "generic", "built_in": true},
                {"id": "eden-motion", "name": "Eden Motion", "mode": "generic_dsu", "built_in": true}
              ]
            }
        """.trimIndent()
        conn.pushControl(ControlMessage.ProfileSync(Json.parseToJsonElement(syncJson)))
        runCurrent()

        val pState = env.controller.profileState.value
        assertNotNull(pState)
        assertEquals("eden-motion", pState!!.active.id)
        assertEquals(2, pState.profiles.size)
        // ProfileSync must NOT overwrite activeMode; SlotAssigned/ModeChanged is the sole source of truth.
        val beforeModeChanged = env.controller.state.value as SessionState.Active
        assertEquals("generic", beforeModeChanged.activeMode)

        conn.pushControl(ControlMessage.ModeChanged(activeMode = "generic_dsu", switching = false))
        runCurrent()
        val afterModeChanged = env.controller.state.value as SessionState.Active
        assertEquals("generic_dsu", afterModeChanged.activeMode)

        env.controller.selectProfile("default-generic")
        runCurrent()
        val sent = conn.sentControl.filterIsInstance<ControlMessage.ProfileSync>()
        assertEquals(1, sent.size)
        assertEquals("default-generic", sent[0].profile.jsonObject["select_id"]?.jsonPrimitive?.content)
        assertTrue(env.controller.state.value is SessionState.Active)

        env.controller.disconnect()
        runCurrent()
        assertNull(env.controller.profileState.value)
    }

    @Test
    fun modeChangedSwitchingGatesInputsAndFallbackReasonClearsOnDismissOrNextSwitch() = runTest {
        val dispatcher = StandardTestDispatcher(testScheduler)
        val env = TestEnv(this, dispatcher)
        val conn = env.connectToActive()

        conn.pushControl(ControlMessage.ModeChanged(activeMode = "dualsense", switching = false))
        runCurrent()
        conn.pushUdp(UdpMessage.Lightbar(r = 10u, g = 20u, b = 30u, playerLed = 0x05u))
        runCurrent()

        // 1. ModeChanged(switching = true) -> sets switching=true, stops vibration, gates UDP input/touchpad/motion.
        conn.pushControl(ControlMessage.SetMotionConfig(enabled = true, targetHz = 100))
        conn.pushControl(ControlMessage.ModeChanged(activeMode = "dualsense", switching = true))
        runCurrent()
        val switchingState = env.controller.state.value as SessionState.Active
        assertTrue(switchingState.switching)
        assertTrue(env.vibrator.stopAllSeqs.isNotEmpty())

        val sentBefore = conn.sentUdp.size
        env.controller.sendInput(buttons = 1u, lx = 100, ly = 0, rx = 0, ry = 0, lt = 0u, rt = 0u)
        env.controller.sendTouchpad(
            dev.thumbwave.android.input.TouchpadPoint(active = true, trackingId = 1u.toUByte(), x = 100u, y = 100u),
            dev.thumbwave.android.input.TouchpadPoint(),
        )
        env.controller.sendMotion(
            UdpMessage.Motion(
                tsUs = 100u,
                accelX = 0f,
                accelY = 0f,
                accelZ = 9.8f,
                gyroX = 0f,
                gyroY = 0f,
                gyroZ = 0f,
                rotation = 0u,
            ),
        )
        runCurrent()
        assertEquals("no UDP packets sent while switching=true", sentBefore, conn.sentUdp.size)

        // 2. ModeChanged fallback to generic with fallbackReason -> clears lightbar, sets fallbackReason.
        conn.pushControl(
            ControlMessage.ModeChanged(
                activeMode = "generic",
                switching = false,
                fallbackReason = "/dev/uhid: permission denied",
            ),
        )
        runCurrent()
        val fallbackState = env.controller.state.value as SessionState.Active
        assertEquals("generic", fallbackState.activeMode)
        assertEquals(false, fallbackState.switching)
        assertEquals("/dev/uhid: permission denied", fallbackState.fallbackReason)
        assertNull(fallbackState.lightbarRgb)
        assertNull(fallbackState.playerLedMask)

        // Manual dismiss clears fallbackReason.
        env.controller.dismissFallbackReason()
        runCurrent()
        assertNull((env.controller.state.value as SessionState.Active).fallbackReason)

        // Re-trigger fallbackReason, then clear via next successful ModeChanged.
        conn.pushControl(
            ControlMessage.ModeChanged(
                activeMode = "generic",
                switching = false,
                fallbackReason = "/dev/uhid: permission denied",
            ),
        )
        runCurrent()
        assertEquals("/dev/uhid: permission denied", (env.controller.state.value as SessionState.Active).fallbackReason)

        conn.pushControl(ControlMessage.ModeChanged(activeMode = "dualsense", switching = false))
        runCurrent()
        val recovered = env.controller.state.value as SessionState.Active
        assertEquals("dualsense", recovered.activeMode)
        assertNull(recovered.fallbackReason)

        env.controller.disconnect()
        runCurrent()
    }

    private class TestEnv(
        val testScope: TestScope,
        dispatcher: kotlinx.coroutines.CoroutineDispatcher,
        trusted: MutableSet<String> = mutableSetOf(TEST_HOST.hostId),
    ) {
        val transport = FakeSessionTransport()
        val vibrator = FakeVibratorSink()
        val wifiLock = FakeWifiLockController()
        val trustStore = FakeTrustStore(trusted)
        val controller = SessionController(
            scope = testScope,
            transport = transport,
            vibrator = vibrator,
            wifiLock = wifiLock,
            trustStore = trustStore,
            clockMs = { testScope.testScheduler.currentTime },
            ioDispatcher = dispatcher,
        )
    }

    private class FakeSessionTransport : SessionTransport {
        private val queue = ArrayDeque<FakeSessionConnection>()
        val connectCalls = mutableListOf<HostEndpoint>()

        fun enqueueConnection(): FakeSessionConnection = FakeSessionConnection().also { queue.addLast(it) }

        override suspend fun connect(host: HostEndpoint, identity: ClientIdentity): SessionConnection {
            connectCalls.add(host)
            return queue.removeFirstOrNull() ?: error("No fake connection enqueued")
        }
    }

    private class FakeSessionConnection : SessionConnection {
        private val rxControl = Channel<ControlMessage>(Channel.UNLIMITED)
        private val rxUdp = Channel<UdpMessage>(Channel.UNLIMITED)
        val sentControl = ArrayDeque<ControlMessage>()
        val sentUdp = mutableListOf<UdpMessage>()
        var udpPort: Int? = null
        var udpSessionId: UInt? = null
        var udpMasterSecret: ByteArray? = null
        var closed = false

        fun pushControl(msg: ControlMessage) {
            rxControl.trySend(msg)
        }

        fun pushUdp(msg: UdpMessage) {
            rxUdp.trySend(msg)
        }

        fun closeRemote() {
            rxControl.close()
            rxUdp.close()
        }

        override suspend fun sendControl(msg: ControlMessage) {
            check(!closed) { "Cannot sendControl on closed connection" }
            sentControl.addLast(msg)
        }

        override suspend fun receiveControl(): ControlMessage? = rxControl.receiveCatching().getOrNull()

        override fun startUdp(udpPort: Int, sessionId: UInt, udpMasterSecret: ByteArray) {
            this.udpPort = udpPort
            this.udpSessionId = sessionId
            this.udpMasterSecret = udpMasterSecret.copyOf()
        }

        override suspend fun sendUdp(msg: UdpMessage) {
            sentUdp.add(msg)
        }

        override suspend fun receiveUdp(): UdpMessage? = rxUdp.receiveCatching().getOrNull()

        override fun close() {
            closed = true
            rxControl.close()
            rxUdp.close()
        }
    }

    private class FakeVibratorSink : VibratorSink {
        val rumbles = mutableListOf<UdpMessage.Rumble>()
        val stopAllSeqs = mutableListOf<Int?>()

        override fun onRumble(rumble: UdpMessage.Rumble) {
            rumbles.add(rumble)
        }

        override fun stopAll(rumbleSeq: Int?) {
            stopAllSeqs.add(rumbleSeq)
        }
    }

    private class FakeWifiLockController : WifiLockController {
        var acquireCount = 0
        var releaseCount = 0
        var held = false

        override fun acquire() {
            acquireCount++
            held = true
        }

        override fun release() {
            releaseCount++
            held = false
        }
    }

    private class FakeTrustStore(val trusted: MutableSet<String> = mutableSetOf()) : TrustStore {
        override fun isTrusted(hostId: String): Boolean = hostId in trusted
        override fun markTrusted(host: HostEndpoint) {
            trusted.add(host.hostId)
        }

        override fun clearTrust(hostId: String) {
            trusted.remove(hostId)
        }
    }

    companion object {
        private val TEST_SECRET = ByteArray(32) { (it + 1).toByte() }
        private val TEST_SECRET_B64: String =
            Base64.getUrlEncoder().withoutPadding().encodeToString(TEST_SECRET)

        private val TEST_HOST = HostEndpoint(
            hostId = "host-1",
            hostName = "linux-pc",
            addresses = listOf(HostAddress("192.168.1.10", 47800)),
            hostStaticPub = ByteArray(32) { 0x42 },
        )

        private val TEST_IDENTITY = ClientIdentity(
            staticPriv = ByteArray(32) { 0x24 },
            deviceName = "Pixel 6a",
            caps = ClientCapsPayload(
                hasVibrator = true,
                hasAmplitudeControl = true,
                primitives = 0xFF,
                sensors = 0x03,
                maxSensorHz = 200,
                androidSdk = 35,
                batteryPercent = 90,
            ),
        )
    }
}
