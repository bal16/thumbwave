package dev.thumbwave.android.input

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class InputTransmitterTest {

    @Test
    fun sendsFullStatePeriodicallyWithin60To120Hz() = runTest {
        val sent = mutableListOf<ControllerSnapshot>()
        val tx = InputTransmitter(
            scope = backgroundScope,
            periodMs = InputTransmitter.DEFAULT_PERIOD_MS,
            send = { sent.add(it) },
        )

        assertTrue(
            "default period must be within 60-120 Hz (8..16 ms)",
            InputTransmitter.DEFAULT_PERIOD_MS in 8L..16L,
        )

        tx.start()
        val moved = ControllerSnapshot(lx = 12345, ly = -5432)
        tx.update(moved)
        // Analog-only stick update should not flood synchronously before the periodic tick.
        assertEquals(0, sent.size)

        advanceTimeBy(InputTransmitter.DEFAULT_PERIOD_MS * 3 + 1)
        runCurrent()

        assertTrue("expected >= 3 periodic sends, got ${sent.size}", sent.size >= 3)
        assertEquals(moved, sent.last())
        tx.stop()
    }

    @Test
    fun buttonChangeTriggersImmediateSendWithoutWaitingForTick() = runTest {
        val sent = mutableListOf<ControllerSnapshot>()
        val tx = InputTransmitter(
            scope = backgroundScope,
            periodMs = 16L,
            send = { sent.add(it) },
        )

        tx.start()
        val pressed = ControllerSnapshot(buttons = ControllerButtons.A, lx = 1000)
        tx.update(pressed)
        // Must have fired immediately without advancing virtual time.
        assertEquals(1, sent.size)
        assertEquals(pressed, sent[0])

        val released = ControllerSnapshot(buttons = 0u, lx = 1000)
        tx.update(released)
        assertEquals(2, sent.size)
        assertEquals(released, sent[1])

        // Digital trigger press/release also sends immediately.
        val ltPressed = ControllerSnapshot(lt = 255u, lx = 1000)
        tx.update(ltPressed)
        assertEquals(3, sent.size)
        assertEquals(ltPressed, sent[2])
        tx.stop()
    }

    @Test
    fun resetToNeutralImmediatelyTransmitsNeutralState() = runTest {
        val sent = mutableListOf<ControllerSnapshot>()
        val tx = InputTransmitter(
            scope = backgroundScope,
            periodMs = 16L,
            send = { sent.add(it) },
        )

        tx.start()
        tx.update(ControllerSnapshot(buttons = ControllerButtons.X, lx = 30000, rt = 255u))
        assertEquals(1, sent.size)

        tx.resetToNeutral()
        assertEquals(2, sent.size)
        assertEquals(ControllerSnapshot.NEUTRAL, sent[1])

        // Redundant reset when already neutral does not spam extra packets.
        tx.resetToNeutral()
        assertEquals(2, sent.size)
        tx.stop()
    }

    @Test
    fun stickOnlyReturnToNeutralFlushesImmediately() = runTest {
        val sent = mutableListOf<ControllerSnapshot>()
        val tx = InputTransmitter(
            scope = backgroundScope,
            periodMs = 16L,
            send = { sent.add(it) },
        )

        tx.start()
        tx.update(ControllerSnapshot(lx = 24000, ly = -16000))
        assertEquals(0, sent.size)

        // Stick-only release / cancel returning to NEUTRAL must flush immediately.
        tx.update(ControllerSnapshot.NEUTRAL)
        assertEquals(1, sent.size)
        assertEquals(ControllerSnapshot.NEUTRAL, sent[0])
        tx.stop()
    }

    @Test
    fun touchpadChangeEmitsAndAllUpRetransmitsTwiceAt10msAndClickCoTransmits() = runTest {
        val sentEvents = mutableListOf<String>()
        val tx = InputTransmitter(
            scope = backgroundScope,
            periodMs = 16L,
            send = { sentEvents.add("input:${it.buttons}") },
            sendTouchpad = { t0, t1 -> sentEvents.add("tp:${t0.active},${t1.active}") },
        )
        tx.start()

        val activeTouch = ControllerSnapshot(
            touch0 = TouchpadPoint(active = true, trackingId = 1u, x = 500u, y = 300u),
        )
        tx.update(activeTouch)
        assertEquals(listOf("tp:true,false"), sentEvents)

        // Release all fingers -> immediate all-up + 2 redundant retransmits at 10 ms intervals.
        sentEvents.clear()
        tx.update(ControllerSnapshot.NEUTRAL)
        assertEquals(listOf("tp:false,false"), sentEvents.filter { it.startsWith("tp:") })

        advanceTimeBy(10L)
        runCurrent()
        assertEquals(listOf("tp:false,false", "tp:false,false"), sentEvents.filter { it.startsWith("tp:") })

        advanceTimeBy(10L)
        runCurrent()
        assertEquals(
            listOf("tp:false,false", "tp:false,false", "tp:false,false"),
            sentEvents.filter {
                it.startsWith("tp:")
            },
        )

        // TOUCHPAD_CLICK transition co-transmits TOUCHPAD followed immediately by INPUT_STATE.
        sentEvents.clear()
        tx.update(
            ControllerSnapshot(
                buttons = ControllerButtons.TOUCHPAD_CLICK,
                touch0 = TouchpadPoint(active = true, trackingId = 2u, x = 900u, y = 900u),
            ),
        )
        assertEquals(listOf("tp:true,false", "input:${ControllerButtons.TOUCHPAD_CLICK}"), sentEvents)
        tx.stop()
    }
}
