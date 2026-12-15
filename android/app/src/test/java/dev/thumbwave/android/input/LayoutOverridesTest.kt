package dev.thumbwave.android.input

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class LayoutOverridesTest {

    @Test
    fun sanitizedClampsScaleAndOffsetsAndReplacesNonFiniteValues() {
        val clamped = GroupLayoutOverride(dx = 2.5f, dy = -1.7f, scale = 3.0f).sanitized()
        assertEquals(1f, clamped.dx, 0.0001f)
        assertEquals(-1f, clamped.dy, 0.0001f)
        assertEquals(GroupLayoutOverride.MAX_SCALE, clamped.scale, 0.0001f)

        val lowScale = GroupLayoutOverride(dx = -0.2f, dy = 0.3f, scale = 0.1f).sanitized()
        assertEquals(GroupLayoutOverride.MIN_SCALE, lowScale.scale, 0.0001f)

        val nonFinite = GroupLayoutOverride(dx = Float.NaN, dy = Float.POSITIVE_INFINITY, scale = Float.NaN).sanitized()
        assertEquals(GroupLayoutOverride.DEFAULT, nonFinite)
        assertTrue(nonFinite.isDefault)
    }

    @Test
    fun withGroupSanitizesAndDropsDefaultEntries() {
        val updated = LayoutOverrides.DEFAULT
            .withGroup(ControlGroup.LEFT_STICK, GroupLayoutOverride(dx = 0.15f, dy = -0.25f, scale = 1.2f))
            .withGroup(ControlGroup.DPAD, GroupLayoutOverride(dx = 0f, dy = 0f, scale = 1f))

        assertFalse(updated.isEmpty)
        assertEquals(1, updated.groups.size)
        assertEquals(
            GroupLayoutOverride(dx = 0.15f, dy = -0.25f, scale = 1.2f),
            updated[ControlGroup.LEFT_STICK],
        )
        assertEquals(GroupLayoutOverride.DEFAULT, updated[ControlGroup.DPAD])

        val cleared = updated.withGroup(ControlGroup.LEFT_STICK, GroupLayoutOverride.DEFAULT)
        assertTrue(cleared.isEmpty)
    }

    @Test
    fun controlGroupHasAllNineExpectedGroups() {
        assertEquals(
            setOf(
                ControlGroup.LEFT_STICK,
                ControlGroup.RIGHT_STICK,
                ControlGroup.DPAD,
                ControlGroup.FACE_CLUSTER,
                ControlGroup.LEFT_SHOULDERS,
                ControlGroup.RIGHT_SHOULDERS,
                ControlGroup.SYSTEM_PILLS,
                ControlGroup.STICK_CLICKS,
                ControlGroup.TOUCHPAD,
            ),
            ControlGroup.entries.toSet(),
        )
    }
}
