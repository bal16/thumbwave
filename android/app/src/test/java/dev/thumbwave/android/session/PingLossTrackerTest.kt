package dev.thumbwave.android.session

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PingLossTrackerTest {

    @Test
    fun freshTrackerHasNoLossAndUnknownPongIsIgnored() {
        val tracker = PingLossTracker()
        assertEquals(0f, tracker.packetLossPercent(0L))
        assertNull(tracker.recordPong(token = 1u, receivedAtMs = 10L, echoedTsMs = 0L))
    }

    @Test
    fun ackedPingReportsRttFromWindowEntry() {
        val tracker = PingLossTracker()
        tracker.recordSent(token = 2u, sentAtMs = 100L)
        assertEquals(150, tracker.recordPong(token = 2u, receivedAtMs = 250L, echoedTsMs = 100L))
    }

    @Test
    fun pendingPingOlderThanLossWindowCountsAsLost() {
        val tracker = PingLossTracker()
        tracker.recordSent(token = 1u, sentAtMs = 0L)
        tracker.recordSent(token = 2u, sentAtMs = 100L)
        tracker.recordSent(token = 3u, sentAtMs = 200L)
        tracker.recordSent(token = 4u, sentAtMs = 300L)
        tracker.recordPong(token = 2u, receivedAtMs = 250L, echoedTsMs = 100L)

        // At t=2100 only token 1 (sent at 0) is unanswered past 2000ms: 1/4 lost.
        assertEquals(25f, tracker.packetLossPercent(2100L))
    }

    @Test
    fun lateAckAfterLossWindowDoesNotEraseLoss() {
        val tracker = PingLossTracker()
        tracker.recordSent(token = 1u, sentAtMs = 0L)
        tracker.recordSent(token = 3u, sentAtMs = 200L)
        assertEquals(50f, tracker.packetLossPercent(2100L))

        // Token 1 was already counted lost at t=2100; its late PONG is ignored.
        assertNull(tracker.recordPong(token = 1u, receivedAtMs = 2200L, echoedTsMs = 0L))
        assertEquals(50f, tracker.packetLossPercent(2200L))
    }

    @Test
    fun duplicatePongDoesNotRewriteRtt() {
        val tracker = PingLossTracker()
        tracker.recordSent(token = 2u, sentAtMs = 100L)
        assertEquals(150, tracker.recordPong(token = 2u, receivedAtMs = 250L, echoedTsMs = 100L))
        assertNull(tracker.recordPong(token = 2u, receivedAtMs = 400L, echoedTsMs = 100L))
    }

    @Test
    fun pongWithMismatchedEchoDoesNotAckEntry() {
        val tracker = PingLossTracker()
        tracker.recordSent(token = 7u, sentAtMs = 300L)
        assertNull(tracker.recordPong(token = 7u, receivedAtMs = 400L, echoedTsMs = 999L))
        assertEquals(100f, tracker.packetLossPercent(2400L))
    }

    @Test
    fun windowEvictsOldestBeyondThirtyPings() {
        val tracker = PingLossTracker()
        for (token in 1..31) {
            tracker.recordSent(token = token.toUInt(), sentAtMs = (token - 1) * 100L)
        }
        // Window holds tokens 2..31 (sent 100..3000). At t=3000 the unanswered
        // pings older than 2000ms are tokens 2..10 (sent 100..900): 9/30 = 30%.
        assertEquals(30f, tracker.packetLossPercent(3000L))
    }

    @Test
    fun resetClearsWindow() {
        val tracker = PingLossTracker()
        tracker.recordSent(token = 1u, sentAtMs = 0L)
        tracker.reset()
        assertEquals(0f, tracker.packetLossPercent(5000L))
        assertNull(tracker.recordPong(token = 1u, receivedAtMs = 5000L, echoedTsMs = 0L))
    }
}
