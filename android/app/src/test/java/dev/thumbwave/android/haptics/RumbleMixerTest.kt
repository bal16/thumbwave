package dev.thumbwave.android.haptics

import dev.thumbwave.android.input.ControllerButtons
import dev.thumbwave.android.input.ControllerSnapshot
import dev.thumbwave.android.net.RumbleOp
import dev.thumbwave.android.net.UdpMessage
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.currentTime
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class RumbleMixerTest {

    private class FakeGameDriver : GameHapticDriver {
        val applied = mutableListOf<GameHapticPlan>()
        var cancelCount = 0

        override fun apply(plan: GameHapticPlan) {
            applied.add(plan)
        }

        override fun cancel() {
            cancelCount++
        }
    }

    private class FakeUiDriver : HapticDriver {
        val played = mutableListOf<UiHapticCommand>()
        var cancelCount = 0

        override fun play(command: UiHapticCommand) {
            played.add(command)
        }

        override fun cancel() {
            cancelCount++
        }
    }

    private fun TestScope.newMixer(
        hasAmplitudeControl: Boolean = true,
        gameDriver: FakeGameDriver = FakeGameDriver(),
        uiDriver: FakeUiDriver = FakeUiDriver(),
    ): Triple<RumbleMixer, FakeGameDriver, FakeUiDriver> {
        val caps = HapticCapabilities.fromProbe(
            hasVibrator = true,
            hasAmplitudeControl = hasAmplitudeControl,
            primitivesMask = HapticPrimitives.CLICK or HapticPrimitives.TICK,
        )
        val ui = UiHapticsEngine(caps, uiDriver)
        val mixer = RumbleMixer(
            scope = backgroundScope,
            capabilities = caps,
            gameDriver = gameDriver,
            uiHaptics = ui,
            clockMs = { currentTime },
        )
        return Triple(mixer, gameDriver, uiDriver)
    }

    private fun playMsg(
        seq: Int,
        effectId: Int = 1,
        strong: Int = 65535,
        weak: Int = 0,
        durationMs: Int = 1000,
        delayMs: Int = 0,
    ) = UdpMessage.Rumble(
        rumbleSeq = seq.toUShort(),
        effectId = effectId.toUShort(),
        op = RumbleOp.PLAY,
        strong = strong.toUShort(),
        weak = weak.toUShort(),
        durationMs = durationMs.toUShort(),
        delayMs = delayMs.toUShort(),
    )

    @Test
    fun rejectsOutOfOrderAndPreStopAllPacketsAndHandlesWrapAround() = runTest {
        val (mixer, gameDriver, _) = newMixer()

        mixer.onRumble(playMsg(seq = 10, effectId = 1, strong = 65535))
        assertEquals(listOf(GameHapticPlan.Continuous(255)), gameDriver.applied)

        // Older seq=9 and duplicate seq=10 must be ignored.
        mixer.onRumble(playMsg(seq = 9, effectId = 1, strong = 10000))
        mixer.onRumble(playMsg(seq = 10, effectId = 1, strong = 10000))
        advanceTimeBy(100)
        runCurrent()
        assertEquals(1, gameDriver.applied.size)

        // TCP StopAll with rumbleSeq=20 stops motor and blocks older seq=15..20.
        mixer.stopAll(rumbleSeq = 20)
        assertEquals(1, gameDriver.cancelCount)
        mixer.onRumble(playMsg(seq = 15, effectId = 2, strong = 65535))
        mixer.onRumble(playMsg(seq = 20, effectId = 2, strong = 65535))
        assertEquals(1, gameDriver.applied.size)

        // Advance across u16 wrap-around boundary in < 32768 steps: 20 -> 20000 -> 45000 -> 65535 -> 1.
        mixer.onRumble(playMsg(seq = 20000, effectId = 2, strong = 16384))
        assertEquals(GameHapticPlan.Continuous(64), gameDriver.applied.last())

        advanceTimeBy(50)
        mixer.onRumble(playMsg(seq = 45000, effectId = 2, strong = 24576))
        assertEquals(GameHapticPlan.Continuous(96), gameDriver.applied.last())

        advanceTimeBy(50)
        mixer.onRumble(playMsg(seq = 65535, effectId = 2, strong = 32768))
        assertEquals(GameHapticPlan.Continuous(128), gameDriver.applied.last())

        advanceTimeBy(50)
        mixer.onRumble(playMsg(seq = 1, effectId = 2, strong = 65535))
        assertEquals(GameHapticPlan.Continuous(255), gameDriver.applied.last())
    }

    @Test
    fun mixesOverlappingEffectsByMaxAndStopsOnZeroMagnitude() = runTest {
        val (mixer, gameDriver, _) = newMixer()

        // Effect 1: strong only -> Continuous(128)
        mixer.onRumble(playMsg(seq = 1, effectId = 1, strong = 32768, weak = 0))
        assertEquals(GameHapticPlan.Continuous(128), gameDriver.applied.last())

        advanceTimeBy(50)
        // Effect 2: weak only -> mixed strong=32768 + weak=65535 -> PulsedWaveform(40, 10, 255)
        mixer.onRumble(playMsg(seq = 2, effectId = 2, strong = 0, weak = 65535))
        assertEquals(GameHapticPlan.PulsedWaveform(40L, 10L, 255), gameDriver.applied.last())

        advanceTimeBy(50)
        // Zero magnitudes on effect 2 acts as STOP; effect 1 continues at Continuous(128).
        mixer.onRumble(playMsg(seq = 3, effectId = 2, strong = 0, weak = 0))
        assertEquals(GameHapticPlan.Continuous(128), gameDriver.applied.last())

        // Zero magnitudes on effect 1 stops motor completely.
        mixer.onRumble(playMsg(seq = 4, effectId = 1, strong = 0, weak = 0))
        assertEquals(1, gameDriver.cancelCount)
    }

    @Test
    fun delayAndHardFiveSecondCapMeasuredFromEngagement() = runTest {
        val (mixer, gameDriver, _) = newMixer()

        // duration_ms=0 (indefinite) with delay_ms=1000: engages at t=1000, hard-caps at t=6000.
        mixer.onRumble(playMsg(seq = 1, effectId = 1, strong = 65535, durationMs = 0, delayMs = 1000))
        assertTrue("must not engage before delay", gameDriver.applied.isEmpty())

        advanceTimeBy(999)
        runCurrent()
        assertTrue(gameDriver.applied.isEmpty())

        advanceTimeBy(1)
        runCurrent()
        assertEquals(listOf(GameHapticPlan.Continuous(255)), gameDriver.applied)

        // Still active at t=5999 (4999 ms after engagement)
        advanceTimeBy(4999)
        runCurrent()
        assertEquals(0, gameDriver.cancelCount)

        // Hard-capped at t=6000 (5000 ms after engagement)
        advanceTimeBy(1)
        runCurrent()
        assertEquals(1, gameDriver.cancelCount)

        // STOP before delay fires prevents engagement altogether.
        mixer.onRumble(playMsg(seq = 2, effectId = 2, strong = 65535, durationMs = 1000, delayMs = 500))
        advanceTimeBy(200)
        runCurrent()
        mixer.onRumble(
            UdpMessage.Rumble(
                rumbleSeq = 3u,
                effectId = 2u,
                op = RumbleOp.STOP,
                strong = 0u,
                weak = 0u,
                durationMs = 0u,
                delayMs = 0u,
            ),
        )
        advanceTimeBy(500)
        runCurrent()
        assertEquals(1, gameDriver.applied.size)
    }

    @Test
    fun throttlesRapidUpdatesAt25HzWhileStopAppliesImmediately() = runTest {
        val (mixer, gameDriver, _) = newMixer()

        mixer.onRumble(playMsg(seq = 1, effectId = 1, strong = 10000))
        assertEquals(1, gameDriver.applied.size)

        // Rapid updates within 40 ms window coalesce into a single trailing apply.
        advanceTimeBy(10)
        mixer.onRumble(playMsg(seq = 2, effectId = 1, strong = 30000))
        advanceTimeBy(10)
        mixer.onRumble(playMsg(seq = 3, effectId = 1, strong = 65535))
        runCurrent()
        assertEquals("throttled during 40 ms window", 1, gameDriver.applied.size)

        advanceTimeBy(20)
        runCurrent()
        assertEquals(2, gameDriver.applied.size)
        assertEquals(GameHapticPlan.Continuous(255), gameDriver.applied.last())

        // STOP bypasses throttle immediately even 5 ms after apply.
        advanceTimeBy(5)
        mixer.onRumble(playMsg(seq = 4, effectId = 1, strong = 0, weak = 0))
        assertEquals(1, gameDriver.cancelCount)
    }

    @Test
    fun arbitratesUiClicksAndCancelsPendingReassertOnPause() = runTest {
        val (mixer, gameDriver, uiDriver) = newMixer()

        // Strong rumble (255 >= 64) suppresses UI click.
        mixer.onRumble(playMsg(seq = 1, effectId = 1, strong = 65535, durationMs = 2000))
        mixer.onControllerSnapshot(
            ControllerSnapshot.NEUTRAL,
            ControllerSnapshot(buttons = ControllerButtons.A),
        )
        assertTrue("UI click suppressed during strong rumble", uiDriver.played.isEmpty())

        advanceTimeBy(50)
        // Light rumble (~40/255 < 64) allows UI click and reasserts rumble after 25 ms.
        mixer.onRumble(playMsg(seq = 2, effectId = 1, strong = 10000, durationMs = 2000))
        val appliesBeforeUi = gameDriver.applied.size
        mixer.onControllerSnapshot(
            ControllerSnapshot.NEUTRAL,
            ControllerSnapshot(buttons = ControllerButtons.B),
        )
        assertEquals(1, uiDriver.played.size)
        assertEquals(appliesBeforeUi, gameDriver.applied.size)

        advanceTimeBy(25)
        runCurrent()
        assertEquals(appliesBeforeUi + 1, gameDriver.applied.size)
        assertEquals(GameHapticPlan.Continuous(39), gameDriver.applied.last())

        // Trigger another UI click then immediately onPause(): pending reassert must NOT fire.
        val appliesBeforePause = gameDriver.applied.size
        mixer.onControllerSnapshot(
            ControllerSnapshot.NEUTRAL,
            ControllerSnapshot(buttons = ControllerButtons.X),
        )
        mixer.onPause()
        assertTrue(gameDriver.cancelCount >= 1)
        assertTrue(uiDriver.cancelCount >= 1)

        advanceTimeBy(100)
        runCurrent()
        assertEquals("no reassert after onPause", appliesBeforePause, gameDriver.applied.size)
    }

    @Test
    fun noAmplitudeControlFallbackPreservesPulsedWaveform() = runTest {
        val (mixer, gameDriver, _) = newMixer(hasAmplitudeControl = false)

        mixer.onRumble(playMsg(seq = 1, effectId = 1, strong = 0, weak = 40000))
        assertEquals(
            listOf(GameHapticPlan.PulsedWaveform(18L, 14L, UiHapticCommand.DEFAULT_AMPLITUDE)),
            gameDriver.applied,
        )
    }

    @Test
    fun duplicateStopAllDoesNotKillNewerPlayAndLocalStopResetsSessionSeqs() = runTest {
        val (mixer, gameDriver, _) = newMixer()

        mixer.stopAll(rumbleSeq = 10)
        mixer.onRumble(playMsg(seq = 11, effectId = 1, strong = 65535))
        assertEquals(listOf(GameHapticPlan.Continuous(255)), gameDriver.applied)
        val cancelsBeforeDup = gameDriver.cancelCount

        // Retransmitted StopAll(seq=10) must be ignored and leave PLAY(seq=11) active.
        mixer.stopAll(rumbleSeq = 10)
        assertEquals(cancelsBeforeDup, gameDriver.cancelCount)

        // Local disconnect stopAll(null) clears sequence history so a new session at seq=1 works.
        mixer.stopAll(rumbleSeq = null)
        mixer.onRumble(playMsg(seq = 1, effectId = 1, strong = 32768))
        assertEquals(GameHapticPlan.Continuous(128), gameDriver.applied.last())
    }

    @Test
    fun replacingActiveEffectWithDelayedPlayStopsMotorDuringDelayAndCapsLongDuration() = runTest {
        val (mixer, gameDriver, _) = newMixer()

        mixer.onRumble(playMsg(seq = 1, effectId = 1, strong = 65535, durationMs = 2000))
        assertEquals(GameHapticPlan.Continuous(255), gameDriver.applied.last())

        // Replace engaged effect 1 with a delayed effect: motor must stop immediately during delay.
        mixer.onRumble(playMsg(seq = 2, effectId = 1, strong = 32768, durationMs = 65535, delayMs = 200))
        assertEquals(1, gameDriver.cancelCount)

        // Engages at t=200, hard-capped at t=5200 despite durationMs=65535.
        advanceTimeBy(200)
        runCurrent()
        assertEquals(GameHapticPlan.Continuous(128), gameDriver.applied.last())

        advanceTimeBy(5000)
        runCurrent()
        assertEquals(2, gameDriver.cancelCount)
    }

    @Test
    fun disabledUiHapticsDoesNotScheduleUnnecessaryReassert() = runTest {
        val gameDriver = FakeGameDriver()
        val uiDriver = FakeUiDriver()
        val caps = HapticCapabilities.fromProbe(
            hasVibrator = true,
            hasAmplitudeControl = true,
            primitivesMask = HapticPrimitives.CLICK,
        )
        val ui = UiHapticsEngine(caps, uiDriver, enabled = false)
        val mixer = RumbleMixer(
            scope = backgroundScope,
            capabilities = caps,
            gameDriver = gameDriver,
            uiHaptics = ui,
            clockMs = { currentTime },
        )

        mixer.onRumble(playMsg(seq = 1, effectId = 1, strong = 10000, durationMs = 2000))
        assertEquals(1, gameDriver.applied.size)

        mixer.onControllerSnapshot(
            ControllerSnapshot.NEUTRAL,
            ControllerSnapshot(buttons = ControllerButtons.A),
        )
        advanceTimeBy(50)
        runCurrent()
        assertTrue(uiDriver.played.isEmpty())
        assertEquals("no unnecessary rumble reassert", 1, gameDriver.applied.size)
    }

    @Test
    fun adaptiveTriggerEffectsDroppedByDefaultAndPlayWhenEnabled() = runTest {
        val (mixer, gameDriver, _) = newMixer()

        // Default disabled: 0xFF01 and 0xFF02 are dropped; 0x0000 still plays.
        mixer.onRumble(playMsg(seq = 1, effectId = 0xFF01, strong = 0x5000, weak = 0x9000, durationMs = 45))
        mixer.onRumble(playMsg(seq = 2, effectId = 0xFF02, strong = 0x5000, weak = 0x9000, durationMs = 45))
        runCurrent()
        assertTrue("trigger pulses must be dropped when disabled", gameDriver.applied.isEmpty())

        mixer.onRumble(playMsg(seq = 3, effectId = 0x0000, strong = 0x8000, weak = 0, durationMs = 200))
        runCurrent()
        assertEquals(1, gameDriver.applied.size)

        // Advance past 0x0000 expiry.
        advanceTimeBy(200)
        runCurrent()
        assertEquals(1, gameDriver.cancelCount)

        // Enable adaptive trigger haptics: 0xFF01 plays for 45 ms and auto-stops.
        mixer.setAdaptiveTriggerHapticsEnabled(true)
        mixer.onRumble(playMsg(seq = 4, effectId = 0xFF01, strong = 0x5000, weak = 0x9000, durationMs = 45))
        runCurrent()
        assertEquals(2, gameDriver.applied.size)

        advanceTimeBy(45)
        runCurrent()
        assertEquals(2, gameDriver.cancelCount)

        // Toggling off mid-pulse immediately cancels 0xFF02.
        mixer.onRumble(playMsg(seq = 5, effectId = 0xFF02, strong = 0x5000, weak = 0x9000, durationMs = 45))
        runCurrent()
        assertEquals(3, gameDriver.applied.size)

        mixer.setAdaptiveTriggerHapticsEnabled(false)
        runCurrent()
        assertEquals(3, gameDriver.cancelCount)
    }

    @Test
    fun disablingAdaptiveTriggerMidPulsePreservesActiveMainRumble() = runTest {
        val (mixer, gameDriver, _) = newMixer()
        mixer.setAdaptiveTriggerHapticsEnabled(true)

        // Main rumble 0x0000 active alongside 0xFF01.
        mixer.onRumble(playMsg(seq = 1, effectId = 0x0000, strong = 0x4000, weak = 0x0000, durationMs = 500))
        runCurrent()
        assertEquals(1, gameDriver.applied.size)

        advanceTimeBy(50)
        mixer.onRumble(playMsg(seq = 2, effectId = 0xFF01, strong = 0x5000, weak = 0x9000, durationMs = 45))
        runCurrent()
        assertEquals(2, gameDriver.applied.size)

        // Disable trigger haptics mid-pulse -> cancels 0xFF01 and falls back to 0x0000 without cancel().
        advanceTimeBy(50)
        val cancelsBefore = gameDriver.cancelCount
        mixer.setAdaptiveTriggerHapticsEnabled(false)
        runCurrent()
        assertEquals(cancelsBefore, gameDriver.cancelCount)
        assertEquals(3, gameDriver.applied.size)
        assertEquals(gameDriver.applied[0], gameDriver.applied[2])
    }

    @Test
    fun playTestPulseBypassesGameHapticsSettingAndExpires() = runTest {
        val (mixer, gameDriver, _) = newMixer()
        mixer.setGameHapticsEnabled(false)

        mixer.playTestPulse(strong = 65535, weak = 0, durationMs = 400)
        runCurrent()
        assertEquals(listOf(GameHapticPlan.Continuous(255)), gameDriver.applied)
        assertEquals(0, gameDriver.cancelCount)

        advanceTimeBy(400)
        runCurrent()
        assertEquals(1, gameDriver.cancelCount)
    }

    @Test
    fun playTestPulseStopsOnStopAllAndPause() = runTest {
        val (mixer, gameDriver, _) = newMixer()

        mixer.playTestPulse(strong = 65535, weak = 65535, durationMs = 500)
        runCurrent()
        assertEquals(1, gameDriver.applied.size)

        // The failsafe trip routes through stopAll: the bench pulse stops
        // immediately too (vibration failsafe, Hard Rule 5).
        mixer.stopAll()
        runCurrent()
        assertEquals(1, gameDriver.cancelCount)

        advanceTimeBy(500)
        runCurrent()
        assertEquals(1, gameDriver.cancelCount)

        // Full stopAll (disconnect) stops the pulse immediately.
        mixer.playTestPulse(strong = 65535, weak = 0, durationMs = 500)
        runCurrent()
        mixer.stopAll()
        runCurrent()
        assertEquals(2, gameDriver.cancelCount)

        advanceTimeBy(500)
        runCurrent()
        assertEquals(2, gameDriver.cancelCount)

        // onPause (app backgrounded) stops the pulse immediately.
        mixer.playTestPulse(strong = 65535, weak = 0, durationMs = 500)
        runCurrent()
        mixer.onPause()
        runCurrent()
        assertEquals(3, gameDriver.cancelCount)

        advanceTimeBy(500)
        runCurrent()
        assertEquals(3, gameDriver.cancelCount)
    }

    @Test
    fun gameRumbleDoesNotOverwriteBenchPulse() = runTest {
        val (mixer, gameDriver, _) = newMixer()

        mixer.playTestPulse(strong = 65535, weak = 0, durationMs = 500)
        runCurrent()
        assertEquals(listOf(GameHapticPlan.Continuous(255)), gameDriver.applied)

        // Game rumble arriving during the pulse must not steal the driver.
        mixer.onRumble(playMsg(seq = 1, effectId = 1, strong = 32768, durationMs = 2000))
        advanceTimeBy(100)
        runCurrent()
        assertEquals(1, gameDriver.applied.size)
        assertEquals(0, gameDriver.cancelCount)

        // At pulse expiry the engaged game effect takes over.
        advanceTimeBy(400)
        runCurrent()
        assertEquals(2, gameDriver.applied.size)
        assertEquals(GameHapticPlan.Continuous(128), gameDriver.applied.last())
    }

    @Test
    fun playTestPulseIgnoredWhilePaused() = runTest {
        val (mixer, gameDriver, _) = newMixer()
        mixer.onPause()
        mixer.playTestPulse(strong = 65535, weak = 0, durationMs = 400)
        runCurrent()
        assertEquals(0, gameDriver.applied.size)
    }
}
