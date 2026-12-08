package dev.thumbwave.android.input

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ControllerSnapshotTest {

    @Test
    fun isPressedMatchesOnlySetBits() {
        val snap = ControllerSnapshot(buttons = ControllerButtons.A or ControllerButtons.DPAD_LEFT)

        assertTrue(snap.isPressed(ControllerButtons.A))
        assertTrue(snap.isPressed(ControllerButtons.DPAD_LEFT))
        assertFalse(snap.isPressed(ControllerButtons.B))
    }

    @Test
    fun stickAndTriggerActivityFollowNonZeroValues() {
        assertFalse(ControllerSnapshot.NEUTRAL.leftStickActive)
        assertTrue(ControllerSnapshot(lx = 1).leftStickActive)
        assertTrue(ControllerSnapshot(ry = -1).rightStickActive)

        assertFalse(ControllerSnapshot.NEUTRAL.ltPressed)
        assertTrue(ControllerSnapshot(lt = 1u.toUByte()).ltPressed)
        assertTrue(ControllerSnapshot(rt = 255u.toUByte()).rtPressed)
    }
}
