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
    private val sendTouchpad: (TouchpadPoint, TouchpadPoint) -> Unit = { _, _ -> },
) {
    init {
        require(periodMs > 0L) { "periodMs must be positive" }
    }

    private val latest = AtomicReference(ControllerSnapshot.NEUTRAL)
    private val running = AtomicBoolean(false)
    private val periodicJob = AtomicReference<Job?>(null)
    private val touchpadAllUpJob = AtomicReference<Job?>(null)

    fun start() {
        if (!running.compareAndSet(false, true)) return
        val job = scope.launch {
            while (isActive && running.get()) {
                delay(periodMs)
                if (!running.get()) break
                send(latest.get())
            }
        }
        periodicJob.getAndSet(job)?.cancel()
        if (!running.get()) {
            job.cancel()
            periodicJob.compareAndSet(job, null)
        }
    }

    fun stop() {
        running.set(false)
        periodicJob.getAndSet(null)?.cancel()
        touchpadAllUpJob.getAndSet(null)?.cancel()
    }

    fun update(next: ControllerSnapshot) {
        val prev = latest.getAndSet(next)
        val touchpadChanged = next.touch0 != prev.touch0 || next.touch1 != prev.touch1
        val prevButtons = prev.buttons
        val nextButtons = next.buttons
        val digitalChanged = nextButtons != prevButtons || next.lt != prev.lt || next.rt != prev.rt
        val returnedToNeutral = next == ControllerSnapshot.NEUTRAL && prev != ControllerSnapshot.NEUTRAL
        val tpClickTransition =
            ((prevButtons xor nextButtons) and ControllerButtons.TOUCHPAD_CLICK) != 0u

        if (running.get() && (touchpadChanged || tpClickTransition)) {
            val anyActive = next.touch0.active || next.touch1.active
            if (anyActive) {
                touchpadAllUpJob.getAndSet(null)?.cancel()
            }
            sendTouchpad(next.touch0, next.touch1)
            if (touchpadChanged && !anyActive && (prev.touch0.active || prev.touch1.active)) {
                scheduleAllUpRetransmits()
            }
        }
        if (running.get() && (digitalChanged || returnedToNeutral)) {
            send(next)
        }
    }

    private fun scheduleAllUpRetransmits() {
        val job = scope.launch {
            repeat(2) {
                delay(ALL_UP_RETRANSMIT_MS)
                val cur = latest.get()
                if (!running.get() || cur.touch0.active || cur.touch1.active) return@launch
                sendTouchpad(TouchpadPoint.INACTIVE, TouchpadPoint.INACTIVE)
            }
        }
        touchpadAllUpJob.getAndSet(job)?.cancel()
    }

    fun resetToNeutral() {
        touchpadAllUpJob.getAndSet(null)?.cancel()
        val prev = latest.getAndSet(ControllerSnapshot.NEUTRAL)
        if (prev.touch0.active || prev.touch1.active) {
            sendTouchpad(TouchpadPoint.INACTIVE, TouchpadPoint.INACTIVE)
        }
        if (prev != ControllerSnapshot.NEUTRAL) {
            send(ControllerSnapshot.NEUTRAL)
        }
    }

    companion object {
        /** ~83 Hz full-state cadence, squarely within the 60-120 Hz protocol target. */
        const val DEFAULT_PERIOD_MS: Long = 12L
        const val ALL_UP_RETRANSMIT_MS: Long = 10L
    }
}
