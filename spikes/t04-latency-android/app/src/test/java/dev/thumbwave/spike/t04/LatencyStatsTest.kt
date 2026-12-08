package dev.thumbwave.spike.t04

import org.junit.Assert.assertEquals
import org.junit.Test

class LatencyStatsTest {

    @Test
    fun computesNearestRankPercentilesAndLossFromUnsortedSamples() {
        // 100 samples: 1.0..100.0 (shuffled by reversing)
        val rttHalf = (1..100).map { it.toDouble() }.reversed()
        val hostDelta = (1..100).map { it * 0.5 }.reversed()

        val report = LatencyStats.compute(
            sentCount = 100,
            rttHalfUs = rttHalf,
            hostUinputUs = hostDelta,
        )

        assertEquals(100, report.sent)
        assertEquals(100, report.received)
        assertEquals(0.0, report.lossPct, 1e-9)

        assertEquals(50.0, report.rttHalfUs.p50, 1e-9)
        assertEquals(95.0, report.rttHalfUs.p95, 1e-9)
        assertEquals(99.0, report.rttHalfUs.p99, 1e-9)
        assertEquals(100.0, report.rttHalfUs.max, 1e-9)

        assertEquals(25.0, report.hostUinputUs.p50, 1e-9)
        assertEquals(47.5, report.hostUinputUs.p95, 1e-9)
        assertEquals(49.5, report.hostUinputUs.p99, 1e-9)
        assertEquals(50.0, report.hostUinputUs.max, 1e-9)
    }

    @Test
    fun computesPartialAndTotalPacketLoss() {
        val partial = LatencyStats.compute(
            sentCount = 10,
            rttHalfUs = listOf(100.0, 200.0, 300.0, 400.0, 500.0, 600.0, 700.0, 800.0),
            hostUinputUs = listOf(3.0, 4.0, 5.0, 6.0, 7.0, 8.0, 9.0, 10.0),
        )
        assertEquals(8, partial.received)
        assertEquals(20.0, partial.lossPct, 1e-9)

        val totalLoss = LatencyStats.compute(
            sentCount = 10,
            rttHalfUs = emptyList(),
            hostUinputUs = emptyList(),
        )
        assertEquals(0, totalLoss.received)
        assertEquals(100.0, totalLoss.lossPct, 1e-9)
        assertEquals(0.0, totalLoss.rttHalfUs.p95, 1e-9)
    }
}
