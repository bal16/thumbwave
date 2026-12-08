package dev.thumbwave.spike.t03

import org.junit.Assert.assertEquals
import org.junit.Test

class MultitouchTrackerTest {

    private val layout = SurfaceLayout(
        stickCenterX = 200f,
        stickCenterY = 300f,
        stickRadius = 100f,
        buttons = listOf(
            ButtonSpec(bit = 0, label = "A", cx = 800f, cy = 380f, radius = 60f),
            ButtonSpec(bit = 1, label = "B", cx = 920f, cy = 280f, radius = 60f),
            ButtonSpec(bit = 2, label = "X", cx = 680f, cy = 280f, radius = 60f),
            ButtonSpec(bit = 3, label = "Y", cx = 800f, cy = 180f, radius = 60f),
        ),
    )

    @Test
    fun simultaneousStickAndMultipleButtonsTrackIndependently() {
        val tracker = MultitouchTracker()

        tracker.onPointerDown(1L, 200f, 300f, layout)
        val afterMove = tracker.onPointerMove(1L, 300f, 300f, layout)
        assertEquals(32767.toShort(), afterMove.lx)
        assertEquals(0.toShort(), afterMove.ly)
        assertEquals(0, afterMove.buttons)

        val afterA = tracker.onPointerDown(2L, 800f, 380f, layout)
        assertEquals(0b0001, afterA.buttons)
        assertEquals(32767.toShort(), afterA.lx)

        val afterB = tracker.onPointerDown(3L, 920f, 280f, layout)
        assertEquals(0b0011, afterB.buttons)
        assertEquals(3, afterB.activePointerCount)

        val afterReleaseA = tracker.onPointerUp(2L)
        assertEquals(0b0010, afterReleaseA.buttons)
        assertEquals(32767.toShort(), afterReleaseA.lx)

        val afterReleaseStick = tracker.onPointerUp(1L)
        assertEquals(0.toShort(), afterReleaseStick.lx)
        assertEquals(0.toShort(), afterReleaseStick.ly)
        assertEquals(0b0010, afterReleaseStick.buttons)
    }

    @Test
    fun draggingStickOverButtonDoesNotHijackButton() {
        val tracker = MultitouchTracker()

        tracker.onPointerDown(1L, 200f, 300f, layout)
        val dragged = tracker.onPointerMove(1L, 800f, 380f, layout) // over Button A
        assertEquals(0, dragged.buttons)
        assertEquals(32480.toShort(), dragged.lx)

        val withButtonA = tracker.onPointerDown(2L, 800f, 380f, layout)
        assertEquals(0b0001, withButtonA.buttons)
        assertEquals(32480.toShort(), withButtonA.lx)
    }

    @Test
    fun cancelResetsAllPointersToNeutral() {
        val tracker = MultitouchTracker()

        tracker.onPointerDown(1L, 250f, 250f, layout)
        tracker.onPointerDown(2L, 800f, 380f, layout)
        tracker.onPointerDown(3L, 680f, 280f, layout)

        val cancelled = tracker.onCancel()
        assertEquals(0, cancelled.buttons)
        assertEquals(0.toShort(), cancelled.lx)
        assertEquals(0.toShort(), cancelled.ly)
        assertEquals(0, cancelled.activePointerCount)
    }

    @Test
    fun pressABReleaseOneRePressAndReleaseAllReturnsToNeutral() {
        val tracker = MultitouchTracker()

        assertEquals(0b0001, tracker.onPointerDown(10L, 800f, 380f, layout).buttons) // A
        assertEquals(0b0011, tracker.onPointerDown(11L, 920f, 280f, layout).buttons) // A+B
        assertEquals(0b0010, tracker.onPointerUp(10L).buttons) // B only
        assertEquals(0b0011, tracker.onPointerDown(12L, 800f, 380f, layout).buttons) // A+B again
        assertEquals(0b0001, tracker.onPointerUp(11L).buttons) // A only
        val neutral = tracker.onPointerUp(12L)
        assertEquals(0, neutral.buttons)
        assertEquals(0, neutral.activePointerCount)
    }
}
