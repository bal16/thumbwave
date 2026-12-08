package dev.thumbwave.android.input

import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

/**
 * Transmits full [ControllerSnapshot] periodically (60-120 Hz) and immediately on any button
 * bitmask change or neutral reset, per docs/PROTOCOL.md Section 3.3.
 */
class InputTransmitter(
    private val scope: CoroutineScope,
    private val periodMs: Long = DEFAULT_PERIOD_MS,
    private val send: (ControllerSnapshot) -> Unit,
) {
    init {
        require(periodMs > 0L) { "periodMs must be positive" }
    }

    private val latest = AtomicReference(ControllerSnapshot.NEUTRAL)
    private val running = AtomicBoolean(false)
    private var periodicJob: Job? = null

    fun start() {
        if (!running.compareAndSet(false, true)) return
        periodicJob = scope.launch {
            while (isActive && running.get()) {
                delay(periodMs)
                if (!running.get()) break
                send(latest.get())
            }
        }
    }

    fun stop() {
        running.set(false)
        periodicJob?.cancel()
        periodicJob = null
    }

    fun update(next: ControllerSnapshot) {
        val prev = latest.getAndSet(next)
        if (running.get() && next.buttons != prev.buttons) {
            send(next)
        }
    }

    fun resetToNeutral() {
        val prev = latest.getAndSet(ControllerSnapshot.NEUTRAL)
        if (prev != ControllerSnapshot.NEUTRAL) {
            send(ControllerSnapshot.NEUTRAL)
        }
    }

    companion object {
        /** ~83 Hz full-state cadence, squarely within the 60-120 Hz protocol target. */
        const val DEFAULT_PERIOD_MS: Long = 12L
    }
}
