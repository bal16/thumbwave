package dev.thumbwave.android.session

/**
 * Bounded rolling window of the last [MAX_WINDOW] client PING tokens used to
 * derive RTT and packet-loss percentage for diagnostics. A PONG only
 * acknowledges its window entry when the echoed timestamp matches the
 * timestamp recorded at send time; unanswered entries older than
 * [LOSS_AFTER_MS] count as lost. Acknowledged entries are consumed, so a
 * duplicate PONG cannot rewrite RTT, and a PONG arriving after the loss
 * window does not retroactively erase a counted loss.
 *
 * All methods are synchronized: the ping loop and UDP receive loop call in
 * from different coroutines.
 */
class PingLossTracker {
    private data class Entry(val token: UInt, val sentAtMs: Long, var ackedAtMs: Long? = null)

    private val entries = ArrayDeque<Entry>()

    @Synchronized
    fun recordSent(token: UInt, sentAtMs: Long) {
        entries.addLast(Entry(token = token, sentAtMs = sentAtMs))
        while (entries.size > MAX_WINDOW) {
            entries.removeFirst()
        }
    }

    @Synchronized
    fun recordPong(token: UInt, receivedAtMs: Long, echoedTsMs: Long): Int? {
        val entry = entries.firstOrNull { it.token == token } ?: return null
        if (entry.sentAtMs != echoedTsMs) return null
        if (entry.ackedAtMs != null) return null
        if (receivedAtMs - entry.sentAtMs > LOSS_AFTER_MS) return null
        entry.ackedAtMs = receivedAtMs
        return (receivedAtMs - entry.sentAtMs).coerceAtLeast(0L).coerceAtMost(Int.MAX_VALUE.toLong()).toInt()
    }

    @Synchronized
    fun packetLossPercent(nowMs: Long): Float {
        if (entries.isEmpty()) return 0f
        val lost = entries.count { it.ackedAtMs == null && nowMs - it.sentAtMs > LOSS_AFTER_MS }
        return lost * 100f / entries.size
    }

    @Synchronized
    fun reset() {
        entries.clear()
    }

    companion object {
        const val MAX_WINDOW: Int = 30
        const val LOSS_AFTER_MS: Long = 2_000L
    }
}
