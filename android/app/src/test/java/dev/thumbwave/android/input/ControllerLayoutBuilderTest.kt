package dev.thumbwave.android.input

import kotlin.math.hypot
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ControllerLayoutBuilderTest {

    @Test
    fun buildPlacesAllControlsInsideSafeBoundsWithoutOverlap() {
        val insets = SafeInsets(left = 80f, top = 24f, right = 60f, bottom = 40f)
        val layout = ControllerLayoutBuilder.build(
            width = 2400f,
            height = 1080f,
            insets = insets,
        )

        val expectedButtonBits = setOf(
            ControllerButtons.A,
            ControllerButtons.B,
            ControllerButtons.X,
            ControllerButtons.Y,
            ControllerButtons.LB,
            ControllerButtons.RB,
            ControllerButtons.BACK,
            ControllerButtons.START,
            ControllerButtons.GUIDE,
            ControllerButtons.L3,
            ControllerButtons.R3,
        )
        assertEquals(expectedButtonBits, layout.buttons.map { it.bit }.toSet())
        assertEquals(2, layout.triggers.size)
        assertTrue(layout.triggers.any { it.side == TriggerSide.LEFT })
        assertTrue(layout.triggers.any { it.side == TriggerSide.RIGHT })

        val minX = insets.left
        val maxX = 2400f - insets.right
        val minY = insets.top
        val maxY = 1080f - insets.bottom

        // Sticks and D-pad stay within safe bounds.
        for (stick in listOf(layout.leftStick, layout.rightStick)) {
            assertTrue("stick radius > 0", stick.radius > 0f)
            assertTrue("stick left in bounds", stick.cx - stick.radius >= minX - 1f)
            assertTrue("stick right in bounds", stick.cx + stick.radius <= maxX + 1f)
            assertTrue("stick top in bounds", stick.cy - stick.radius >= minY - 1f)
            assertTrue("stick bottom in bounds", stick.cy + stick.radius <= maxY + 1f)
        }
        assertTrue("dpad left in bounds", layout.dpad.cx - layout.dpad.radius >= minX - 1f)
        assertTrue("dpad right in bounds", layout.dpad.cx + layout.dpad.radius <= maxX + 1f)
        assertTrue("dpad top in bounds", layout.dpad.cy - layout.dpad.radius >= minY - 1f)
        assertTrue("dpad bottom in bounds", layout.dpad.cy + layout.dpad.radius <= maxY + 1f)

        // All buttons stay within safe bounds and do not overlap each other.
        for (btn in layout.buttons) {
            assertTrue("${btn.label} left in bounds", btn.cx - btn.halfWidth >= minX - 1f)
            assertTrue("${btn.label} right in bounds", btn.cx + btn.halfWidth <= maxX + 1f)
            assertTrue("${btn.label} top in bounds", btn.cy - btn.halfHeight >= minY - 1f)
            assertTrue("${btn.label} bottom in bounds", btn.cy + btn.halfHeight <= maxY + 1f)
        }
        for (i in layout.buttons.indices) {
            for (j in i + 1 until layout.buttons.size) {
                val a = layout.buttons[i]
                val b = layout.buttons[j]
                val overlapX = kotlin.math.abs(a.cx - b.cx) < (a.halfWidth + b.halfWidth) - 1f
                val overlapY = kotlin.math.abs(a.cy - b.cy) < (a.halfHeight + b.halfHeight) - 1f
                assertTrue("${a.label} overlaps ${b.label}", !(overlapX && overlapY))
            }
        }

        // Sticks and D-pad do not overlap each other.
        val leftStickToDpad = hypot(
            layout.leftStick.cx - layout.dpad.cx,
            layout.leftStick.cy - layout.dpad.cy,
        )
        assertTrue(
            "left stick overlaps dpad",
            leftStickToDpad >= layout.leftStick.radius + layout.dpad.radius - 1f,
        )
        val leftToRightStick = hypot(
            layout.leftStick.cx - layout.rightStick.cx,
            layout.leftStick.cy - layout.rightStick.cy,
        )
        assertTrue(
            "left stick overlaps right stick",
            leftToRightStick >= layout.leftStick.radius + layout.rightStick.radius - 1f,
        )
    }

    @Test
    fun buildHandlesZeroOrCompactViewportGracefully() {
        val compact = ControllerLayoutBuilder.build(width = 1280f, height = 720f)
        assertTrue(compact.leftStick.radius > 0f)
        assertTrue(compact.rightStick.radius > 0f)
        assertTrue(compact.dpad.radius > 0f)

        val empty = ControllerLayoutBuilder.build(width = 0f, height = 0f)
        assertEquals(0f, empty.leftStick.radius, 0.001f)
    }
}
