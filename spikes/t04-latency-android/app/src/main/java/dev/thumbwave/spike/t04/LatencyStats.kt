package dev.thumbwave.spike.t04

import kotlin.math.ceil

data class PercentileSummary(
    val p50: Double,
    val p95: Double,
    val p99: Double,
    val max: Double,
)

data class LatencyReport(
    val sent: Int,
    val received: Int,
    val lossPct: Double,
    val rttHalfUs: PercentileSummary,
    val hostUinputUs: PercentileSummary,
)

object LatencyStats {

    fun compute(
        sentCount: Int,
        rttHalfUs: List<Double>,
        hostUinputUs: List<Double>,
    ): LatencyReport {
        require(sentCount > 0) { "sentCount must be > 0" }
        val received = rttHalfUs.size
        val lossPct = ((sentCount - received).coerceAtLeast(0).toDouble() / sentCount.toDouble()) * 100.0
        return LatencyReport(
            sent = sentCount,
            received = received,
            lossPct = lossPct,
            rttHalfUs = summarize(rttHalfUs),
            hostUinputUs = summarize(hostUinputUs),
        )
    }

    private fun summarize(samples: List<Double>): PercentileSummary {
        if (samples.isEmpty()) return PercentileSummary(0.0, 0.0, 0.0, 0.0)
        val sorted = samples.sorted()
        return PercentileSummary(
            p50 = percentile(sorted, 0.50),
            p95 = percentile(sorted, 0.95),
            p99 = percentile(sorted, 0.99),
            max = sorted.last(),
        )
    }

    private fun percentile(sorted: List<Double>, p: Double): Double {
        val idx = (ceil(p * sorted.size).toInt() - 1).coerceIn(0, sorted.lastIndex)
        return sorted[idx]
    }
}
