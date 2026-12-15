package dev.thumbwave.android.input

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ControllerLayoutOverrideTest {

    private val insets = SafeInsets(left = 80f, top = 20f, right = 40f, bottom = 30f)

    @Test
    fun defaultOverridesMatchBaselineLayoutExactly() {
        val baseline = ControllerLayoutBuilder.build(2400f, 1080f, insets, ControllerLayoutBuilder.MODE_DUALSENSE)
        val withDefault = ControllerLayoutBuilder.build(
            width = 2400f,
            height = 1080f,
            insets = insets,
            activeMode = ControllerLayoutBuilder.MODE_DUALSENSE,
            overrides = LayoutOverrides.DEFAULT,
            reservedTopPx = 0f,
        )
        assertEquals(baseline, withDefault)
    }

    @Test
    fun repositionsAndScalesEveryGroupIncludingTpClickWithTouchpad() {
        val base = ControllerLayoutBuilder.build(2400f, 1080f, insets, ControllerLayoutBuilder.MODE_DUALSENSE)
        val overrides = LayoutOverrides(
            mapOf(
                ControlGroup.LEFT_STICK to GroupLayoutOverride(dx = 0.05f, dy = -0.05f, scale = 1.25f),
                ControlGroup.RIGHT_STICK to GroupLayoutOverride(dx = -0.04f, dy = -0.03f, scale = 0.8f),
                ControlGroup.DPAD to GroupLayoutOverride(dx = 0.03f, dy = 0.02f, scale = 1.15f),
                ControlGroup.FACE_CLUSTER to GroupLayoutOverride(dx = -0.05f, dy = 0.04f, scale = 1.2f),
                ControlGroup.LEFT_SHOULDERS to GroupLayoutOverride(dx = 0.04f, dy = 0.06f, scale = 1.1f),
                ControlGroup.RIGHT_SHOULDERS to GroupLayoutOverride(dx = -0.04f, dy = 0.06f, scale = 0.85f),
                ControlGroup.SYSTEM_PILLS to GroupLayoutOverride(dx = 0f, dy = 0.08f, scale = 1.1f),
                ControlGroup.STICK_CLICKS to GroupLayoutOverride(dx = 0f, dy = -0.05f, scale = 1.2f),
                ControlGroup.TOUCHPAD to GroupLayoutOverride(dx = 0.02f, dy = -0.04f, scale = 0.85f),
            ),
        )
        val scaled = ControllerLayoutBuilder.build(
            width = 2400f,
            height = 1080f,
            insets = insets,
            activeMode = ControllerLayoutBuilder.MODE_DUALSENSE,
            overrides = overrides,
        )

        assertTrue(scaled.leftStick.radius > base.leftStick.radius)
        assertTrue(scaled.leftStick.cx > base.leftStick.cx)
        assertTrue(scaled.rightStick.radius < base.rightStick.radius)
        assertTrue(scaled.dpad.radius > base.dpad.radius)

        val baseTp = base.touchpad!!
        val scaledTp = scaled.touchpad!!
        assertTrue((scaledTp.right - scaledTp.left) < (baseTp.right - baseTp.left))
        val baseTpClick = base.buttons.first { it.bit == ControllerButtons.TOUCHPAD_CLICK }
        val scaledTpClick = scaled.buttons.first { it.bit == ControllerButtons.TOUCHPAD_CLICK }
        assertTrue(scaledTpClick.halfWidth < baseTpClick.halfWidth)
        assertTrue(scaledTpClick.cx > scaledTp.left && scaledTpClick.cx < scaledTp.right)
        assertTrue(scaledTpClick.cy > scaledTp.top && scaledTpClick.cy < scaledTp.bottom)

        for (group in ControlGroup.entries) {
            val bounds = scaled.groupBounds(group)
            assertNotNull("bounds for $group", bounds)
            val cx = (bounds!!.left + bounds.right) * 0.5f
            val cy = (bounds.top + bounds.bottom) * 0.5f
            assertEquals(group, scaled.hitTestGroup(cx, cy))
        }
    }

    @Test
    fun extremeOffsetsClampStrictlyInsideSafeInsetsAndReservedTopArea() {
        val reservedTop = 140f
        val extreme = LayoutOverrides(
            ControlGroup.entries.associateWith { group ->
                when (group) {
                    ControlGroup.LEFT_STICK, ControlGroup.LEFT_SHOULDERS, ControlGroup.DPAD ->
                        GroupLayoutOverride(dx = -1f, dy = -1f, scale = 1.4f)
                    else ->
                        GroupLayoutOverride(dx = 1f, dy = 1f, scale = 1.4f)
                }
            },
        )
        val layout = ControllerLayoutBuilder.build(
            width = 2400f,
            height = 1080f,
            insets = insets,
            activeMode = ControllerLayoutBuilder.MODE_DUALSENSE,
            overrides = extreme,
            reservedTopPx = reservedTop,
        )

        val minX = insets.left
        val maxX = 2400f - insets.right
        val minY = insets.top + reservedTop
        val maxY = 1080f - insets.bottom

        for (group in ControlGroup.entries) {
            val b = layout.groupBounds(group)!!
            assertTrue("$group left >= $minX (was ${b.left})", b.left >= minX - 0.01f)
            assertTrue("$group top >= $minY (was ${b.top})", b.top >= minY - 0.01f)
            assertTrue("$group right <= $maxX (was ${b.right})", b.right <= maxX + 0.01f)
            assertTrue("$group bottom <= $maxY (was ${b.bottom})", b.bottom <= maxY + 0.01f)
        }
    }

    @Test
    fun touchpadBoundsAndHitTestAreNullInGenericMode() {
        val generic = ControllerLayoutBuilder.build(2400f, 1080f, insets, "generic")
        assertNull(generic.groupBounds(ControlGroup.TOUCHPAD))
    }
}
