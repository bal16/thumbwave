package dev.thumbwave.android.input

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ControllerInputMapperTest {

    private val layout = ControllerLayoutBuilder.build(width = 2400f, height = 1080f)

    @Test
    fun pressingEachButtonSetsExactProtocolBitmask() {
        // Explicit wire-bit literals from docs/PROTOCOL.md Section 3.7 (independent of ControllerButtons).
        val expectedBitsByLabel = mapOf(
            "A" to (1u shl 0),
            "B" to (1u shl 1),
            "X" to (1u shl 2),
            "Y" to (1u shl 3),
            "LB" to (1u shl 4),
            "RB" to (1u shl 5),
            "BACK" to (1u shl 6),
            "START" to (1u shl 7),
            "HOME" to (1u shl 8),
            "L3" to (1u shl 9),
            "R3" to (1u shl 10),
        )
        val mapper = ControllerInputMapper()
        for ((idx, btn) in layout.buttons.withIndex()) {
            val expectedBit = expectedBitsByLabel.getValue(btn.label)
            val down = mapper.onPointerDown(idx.toLong(), btn.cx, btn.cy, layout)
            assertEquals("wire bit for ${btn.label}", expectedBit, down.buttons)
            val up = mapper.onPointerUp(idx.toLong())
            assertEquals("release for ${btn.label}", 0u, up.buttons)
        }
    }

    @Test
    fun dpadSupportsCardinalsDiagonalsAndFingerSlide() {
        val mapper = ControllerInputMapper()
        val d = layout.dpad
        val offset = d.radius * 0.65f

        // Up (-Y)
        var s = mapper.onPointerDown(1L, d.cx, d.cy - offset, layout)
        assertEquals(ControllerButtons.DPAD_UP, s.buttons)

        // Slide to Up-Right diagonal
        s = mapper.onPointerMove(1L, d.cx + offset, d.cy - offset, layout)
        assertEquals(ControllerButtons.DPAD_UP or ControllerButtons.DPAD_RIGHT, s.buttons)

        // Slide to Down-Left diagonal
        s = mapper.onPointerMove(1L, d.cx - offset, d.cy + offset, layout)
        assertEquals(ControllerButtons.DPAD_DOWN or ControllerButtons.DPAD_LEFT, s.buttons)

        // Release
        s = mapper.onPointerUp(1L)
        assertEquals(0u, s.buttons)
    }

    @Test
    fun dualSticksUseNegativeYUpAndClampToUnitCircle() {
        val mapper = ControllerInputMapper()
        val ls = layout.leftStick
        val rs = layout.rightStick

        // Left stick full up (-Y = -32767), clamped beyond radius
        mapper.onPointerDown(10L, ls.cx, ls.cy, layout)
        val upState = mapper.onPointerMove(10L, ls.cx, ls.cy - ls.radius * 2f, layout)
        assertEquals(0.toShort(), upState.lx)
        assertEquals((-32767).toShort(), upState.ly)
        assertEquals(-1f, upState.leftStickNormY, 0.001f)

        // Right stick full right (+X = 32767) simultaneously
        mapper.onPointerDown(20L, rs.cx, rs.cy, layout)
        val both = mapper.onPointerMove(20L, rs.cx + rs.radius * 1.8f, rs.cy, layout)
        assertEquals((-32767).toShort(), both.ly)
        assertEquals(32767.toShort(), both.rx)
        assertEquals(0.toShort(), both.ry)

        // Diagonal clamp keeps vector magnitude <= 1.0
        val diag = mapper.onPointerMove(10L, ls.cx + ls.radius * 2f, ls.cy + ls.radius * 2f, layout)
        val normMag = kotlin.math.hypot(diag.leftStickNormX, diag.leftStickNormY)
        assertTrue("clamped mag=$normMag", normMag <= 1.001f)
        assertTrue(diag.lx > 20000)
        assertTrue(diag.ly > 20000)

        // Releasing left stick does not affect right stick
        val rightOnly = mapper.onPointerUp(10L)
        assertEquals(0.toShort(), rightOnly.lx)
        assertEquals(0.toShort(), rightOnly.ly)
        assertEquals(32767.toShort(), rightOnly.rx)
    }

    @Test
    fun triggersSetFullAnalogValueAndReleaseIndependently() {
        val mapper = ControllerInputMapper()
        val lt = layout.triggers.first { it.side == TriggerSide.LEFT }
        val rt = layout.triggers.first { it.side == TriggerSide.RIGHT }

        var s = mapper.onPointerDown(1L, lt.cx, lt.cy, layout)
        assertEquals(255u.toUByte(), s.lt)
        assertEquals(0u.toUByte(), s.rt)

        s = mapper.onPointerDown(2L, rt.cx, rt.cy, layout)
        assertEquals(255u.toUByte(), s.lt)
        assertEquals(255u.toUByte(), s.rt)

        s = mapper.onPointerUp(1L)
        assertEquals(0u.toUByte(), s.lt)
        assertEquals(255u.toUByte(), s.rt)
    }

    @Test
    fun sixSimultaneousFingersTrackIndependentlyWithoutHijacking() {
        val mapper = ControllerInputMapper()
        val ls = layout.leftStick
        val rs = layout.rightStick
        val lt = layout.triggers.first { it.side == TriggerSide.LEFT }
        val rt = layout.triggers.first { it.side == TriggerSide.RIGHT }
        val btnA = layout.buttons.first { it.bit == ControllerButtons.A }
        val btnRb = layout.buttons.first { it.bit == ControllerButtons.RB }

        mapper.onPointerDown(1L, ls.cx, ls.cy, layout)
        mapper.onPointerDown(2L, rs.cx, rs.cy, layout)
        mapper.onPointerDown(3L, lt.cx, lt.cy, layout)
        mapper.onPointerDown(4L, rt.cx, rt.cy, layout)
        mapper.onPointerDown(5L, btnA.cx, btnA.cy, layout)
        mapper.onPointerDown(6L, btnRb.cx, btnRb.cy, layout)

        // Move finger 1 (left stick) far right over D-pad/buttons: must NOT hijack other controls
        mapper.onPointerMove(1L, btnA.cx, btnA.cy, layout)
        // Move finger 5 (button A) over left stick: must NOT hijack left stick
        val s = mapper.onPointerMove(5L, ls.cx - ls.radius, ls.cy, layout)

        assertEquals(6, s.activePointerCount)
        assertEquals(ControllerButtons.A or ControllerButtons.RB, s.buttons)
        assertEquals(255u.toUByte(), s.lt)
        assertEquals(255u.toUByte(), s.rt)
        assertTrue("left stick stayed pushed right by finger 1", s.lx > 30000)

        // Release finger 5 (A): other 5 controls stay intact
        val afterReleaseA = mapper.onPointerUp(5L)
        assertEquals(5, afterReleaseA.activePointerCount)
        assertEquals(ControllerButtons.RB, afterReleaseA.buttons)
        assertEquals(255u.toUByte(), afterReleaseA.lt)
        assertEquals(255u.toUByte(), afterReleaseA.rt)
        assertTrue(afterReleaseA.lx > 30000)
    }

    @Test
    fun onCancelResetsAllControlsToNeutral() {
        val mapper = ControllerInputMapper()
        val ls = layout.leftStick
        val btnX = layout.buttons.first { it.bit == ControllerButtons.X }
        val rt = layout.triggers.first { it.side == TriggerSide.RIGHT }

        mapper.onPointerDown(1L, ls.cx + ls.radius, ls.cy - ls.radius, layout)
        mapper.onPointerDown(2L, btnX.cx, btnX.cy, layout)
        mapper.onPointerDown(3L, rt.cx, rt.cy, layout)

        val neutral = mapper.onCancel()
        assertEquals(ControllerSnapshot.NEUTRAL, neutral)
    }

    @Test
    fun dualsenseLayoutHasTouchpadAndTpClickWhileGenericDoesNot() {
        assertNull(layout.touchpad)
        val dsLayout = ControllerLayoutBuilder.build(width = 2400f, height = 1080f, activeMode = "dualsense")
        val tp = dsLayout.touchpad
        assertNotNull(tp)
        val tpClick = dsLayout.buttons.firstOrNull { it.bit == ControllerButtons.TOUCHPAD_CLICK }
        assertNotNull(tpClick)
        assertEquals(0x8000u, ControllerButtons.TOUCHPAD_CLICK)
        assertEquals(0x10000u, ControllerButtons.SHARE)
        // Touchpad zone stays in open center below HUD and above D-pad/right stick: x=0.34..0.66, y=0.27..~0.525.
        assertTrue(tp!!.left >= 2400f * 0.33f && tp.right <= 2400f * 0.67f)
        assertTrue(tp.top >= 1080f * 0.26f && tp.bottom <= 1080f * 0.56f)
    }

    @Test
    fun dualsenseTouchpadTracksTwoFingersPreservesSlotIgnoresThirdAndSeparatesTpClick() {
        val dsLayout = ControllerLayoutBuilder.build(width = 2400f, height = 1080f, activeMode = "dualsense")
        val tp = dsLayout.touchpad!!
        val tpClick = dsLayout.buttons.first { it.bit == ControllerButtons.TOUCHPAD_CLICK }
        val mapper = ControllerInputMapper()

        // 1. Finger 101 touches center of touchpad -> slot 0 active.
        val cx = (tp.left + tp.right) / 2f
        val cy = (tp.top + tp.bottom) / 2f
        val s1 = mapper.onPointerDown(101L, cx, cy, dsLayout)
        assertTrue(s1.touch0.active)
        assertFalse(s1.touch1.active)
        assertEquals(0u, s1.buttons)
        assertTrue(s1.touch0.x.toInt() in 940..980)
        assertTrue(s1.touch0.y.toInt() in 520..560)

        // 2. Finger 102 touches top-left of touchpad -> slot 1 active; finger 103 ignored.
        val s2 = mapper.onPointerDown(102L, tp.left + 1f, tp.top + 1f, dsLayout)
        assertTrue(s2.touch0.active && s2.touch1.active)
        val tid0 = s2.touch0.trackingId
        val tid1 = s2.touch1.trackingId
        val s3 = mapper.onPointerDown(103L, tp.right - 1f, tp.top + 1f, dsLayout)
        assertEquals(tid0, s3.touch0.trackingId)
        assertEquals(tid1, s3.touch1.trackingId)

        // 3. Lifting finger 101 keeps finger 102 in slot 1 (preserving slot index by trackingId).
        val afterLift0 = mapper.onPointerUp(101L)
        assertFalse(afterLift0.touch0.active)
        assertTrue(afterLift0.touch1.active)
        assertEquals(tid1, afterLift0.touch1.trackingId)

        // 4. Pressing TP Click pill sets TOUCHPAD_CLICK without creating a swipe contact.
        val withClick = mapper.onPointerDown(104L, tpClick.cx, tpClick.cy, dsLayout)
        assertEquals(ControllerButtons.TOUCHPAD_CLICK, withClick.buttons)
        assertFalse(withClick.touch0.active)
        assertTrue(withClick.touch1.active)

        val cancelled = mapper.onCancel()
        assertEquals(ControllerSnapshot.NEUTRAL, cancelled)
    }

    @Test
    fun dualSenseTouchpadDoesNotOverlapOtherControlsAcrossAspectRatios() {
        val viewports = listOf(
            1920f to 1080f, // 16:9
            2400f to 1080f, // 20:9
        )
        for ((w, h) in viewports) {
            val layout = ControllerLayoutBuilder.build(
                width = w,
                height = h,
                insets = SafeInsets(left = 80f, top = 0f, right = 40f, bottom = 30f),
                activeMode = ControllerLayoutBuilder.MODE_DUALSENSE,
            )
            val tp = layout.touchpad!!
            assertTrue("touchpad height positive for ${w}x$h", tp.bottom > tp.top)
            assertTrue("touchpad above dpad for ${w}x$h", tp.bottom < layout.dpad.cy - layout.dpad.radius)
            assertTrue(
                "touchpad above rightStick for ${w}x$h",
                tp.bottom < layout.rightStick.cy - layout.rightStick.radius,
            )
            assertTrue(
                "touchpad right of leftStick for ${w}x$h",
                tp.left > layout.leftStick.cx + layout.leftStick.radius,
            )

            for (btn in layout.buttons) {
                if (btn.bit == ControllerButtons.TOUCHPAD_CLICK) continue
                val overlapsX = btn.cx + btn.halfWidth > tp.left && btn.cx - btn.halfWidth < tp.right
                val overlapsY = btn.cy + btn.halfHeight > tp.top && btn.cy - btn.halfHeight < tp.bottom
                assertFalse("button ${btn.label} overlaps touchpad for ${w}x$h", overlapsX && overlapsY)
            }
        }
    }
}
