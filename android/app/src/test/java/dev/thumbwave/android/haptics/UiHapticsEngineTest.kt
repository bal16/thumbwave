package dev.thumbwave.android.haptics

import dev.thumbwave.android.input.ControllerButtons
import dev.thumbwave.android.input.ControllerSnapshot
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class UiHapticsEngineTest {

    private class FakeHapticDriver : HapticDriver {
        val played = mutableListOf<UiHapticCommand>()
        var cancelCount = 0

        override fun play(command: UiHapticCommand) {
            played.add(command)
        }

        override fun cancel() {
            cancelCount++
        }
    }

    @Test
    fun triggersLocallyOnlyOnButtonAndTriggerRisingEdges() {
        val driver = FakeHapticDriver()
        val caps = HapticCapabilities.fromProbe(
            hasVibrator = true,
            hasAmplitudeControl = true,
            primitivesMask = HapticPrimitives.CLICK or HapticPrimitives.TICK,
        )
        val engine = UiHapticsEngine(caps, driver)

        val neutral = ControllerSnapshot.NEUTRAL
        val pressA = ControllerSnapshot(buttons = ControllerButtons.A)
        val holdAWithStick = ControllerSnapshot(buttons = ControllerButtons.A, lx = 15000)
        val pressLtWhileHoldingA = ControllerSnapshot(buttons = ControllerButtons.A, lx = 15000, lt = 255u)
        val releaseAll = ControllerSnapshot.NEUTRAL

        engine.onControllerSnapshot(neutral, pressA)
        engine.onControllerSnapshot(pressA, holdAWithStick)
        engine.onControllerSnapshot(holdAWithStick, pressLtWhileHoldingA)
        engine.onControllerSnapshot(pressLtWhileHoldingA, releaseAll)

        // Only 2 rising edges: A press and LT press. Hold and release must not trigger.
        assertEquals(2, driver.played.size)
        assertEquals(UiHapticCommand.Primitive(HapticPrimitives.CLICK, 1.0f), driver.played[0])
        assertEquals(UiHapticCommand.Primitive(HapticPrimitives.CLICK, 1.0f), driver.played[1])
    }

    @Test
    fun dpadAndSystemButtonsUseTickPrimitiveWhenAvailable() {
        val driver = FakeHapticDriver()
        val caps = HapticCapabilities.fromProbe(
            hasVibrator = true,
            hasAmplitudeControl = true,
            primitivesMask = HapticPrimitives.CLICK or HapticPrimitives.TICK,
        )
        val engine = UiHapticsEngine(caps, driver)

        engine.onControllerSnapshot(
            ControllerSnapshot.NEUTRAL,
            ControllerSnapshot(buttons = ControllerButtons.DPAD_UP),
        )
        engine.onControllerSnapshot(
            ControllerSnapshot.NEUTRAL,
            ControllerSnapshot(buttons = ControllerButtons.START),
        )

        assertEquals(2, driver.played.size)
        assertEquals(UiHapticCommand.Primitive(HapticPrimitives.TICK, 0.85f), driver.played[0])
        assertEquals(UiHapticCommand.Primitive(HapticPrimitives.TICK, 0.85f), driver.played[1])
    }

    @Test
    fun fallsBackToAmplitudeOneShotWhenNoPrimitivesSupported() {
        val driver = FakeHapticDriver()
        val caps = HapticCapabilities.fromProbe(
            hasVibrator = true,
            hasAmplitudeControl = true,
            primitivesMask = 0L,
        )
        val engine = UiHapticsEngine(caps, driver, intensity = 0.5f)

        engine.onControllerSnapshot(
            ControllerSnapshot.NEUTRAL,
            ControllerSnapshot(buttons = ControllerButtons.B),
        )

        assertEquals(1, driver.played.size)
        val cmd = driver.played[0] as UiHapticCommand.OneShot
        assertEquals(15L, cmd.durationMs)
        assertTrue("scaled amplitude=${cmd.amplitude}", cmd.amplitude in 1..255)
    }

    @Test
    fun fallsBackToDefaultAmplitudeWhenNoAmplitudeControl() {
        val driver = FakeHapticDriver()
        val caps = HapticCapabilities.fromProbe(
            hasVibrator = true,
            hasAmplitudeControl = false,
            primitivesMask = 0L,
        )
        val engine = UiHapticsEngine(caps, driver)

        engine.onControllerSnapshot(
            ControllerSnapshot.NEUTRAL,
            ControllerSnapshot(buttons = ControllerButtons.X),
        )

        assertEquals(1, driver.played.size)
        assertEquals(
            UiHapticCommand.OneShot(durationMs = 15L, amplitude = UiHapticCommand.DEFAULT_AMPLITUDE),
            driver.played[0],
        )
    }

    @Test
    fun noOpsWhenDisabledOrWithoutVibratorAndCancelDelegates() {
        val driver = FakeHapticDriver()
        val noVibEngine = UiHapticsEngine(HapticCapabilities.NONE, driver)
        noVibEngine.onControllerSnapshot(
            ControllerSnapshot.NEUTRAL,
            ControllerSnapshot(buttons = ControllerButtons.Y),
        )
        assertTrue(driver.played.isEmpty())

        val caps = HapticCapabilities.fromProbe(
            hasVibrator = true,
            hasAmplitudeControl = true,
            primitivesMask = HapticPrimitives.CLICK,
        )
        val engine = UiHapticsEngine(caps, driver)
        engine.setEnabled(false)
        engine.onControllerSnapshot(
            ControllerSnapshot.NEUTRAL,
            ControllerSnapshot(buttons = ControllerButtons.Y),
        )
        assertTrue(driver.played.isEmpty())

        engine.cancel()
        assertEquals(1, driver.cancelCount)
    }

    @Test
    fun crossPrimitiveFallbackAndZeroOrNanIntensityAreSafe() {
        val driver = FakeHapticDriver()
        val tickOnlyCaps = HapticCapabilities.fromProbe(
            hasVibrator = true,
            hasAmplitudeControl = true,
            primitivesMask = HapticPrimitives.TICK,
        )
        val engine = UiHapticsEngine(tickOnlyCaps, driver)
        engine.onControllerSnapshot(
            ControllerSnapshot.NEUTRAL,
            ControllerSnapshot(buttons = ControllerButtons.A),
        )
        assertEquals(1, driver.played.size)
        assertEquals(UiHapticCommand.Primitive(HapticPrimitives.TICK, 1.0f), driver.played[0])

        engine.setIntensity(0f)
        engine.trigger(UiHapticStyle.CLICK)
        engine.setIntensity(Float.NaN)
        engine.trigger(UiHapticStyle.CLICK)
        assertEquals(1, driver.played.size)
    }

    @Test
    fun playTestClickBypassesEnabledAndIntensityGates() {
        val driver = FakeHapticDriver()
        val caps = HapticCapabilities.fromProbe(
            hasVibrator = true,
            hasAmplitudeControl = true,
            primitivesMask = HapticPrimitives.CLICK or HapticPrimitives.TICK,
        )
        val engine = UiHapticsEngine(caps, driver, enabled = false, intensity = 0f)

        assertEquals(false, engine.trigger(UiHapticStyle.CLICK))
        assertEquals(0, driver.played.size)

        assertEquals(true, engine.playTestClick())
        assertEquals(1, driver.played.size)
        assertEquals(UiHapticCommand.Primitive(HapticPrimitives.CLICK, 1.0f), driver.played[0])

        engine.setForeground(false)
        assertEquals(false, engine.playTestClick())
        assertEquals(false, engine.trigger(UiHapticStyle.CLICK))
        assertEquals(1, driver.played.size)
    }
}
