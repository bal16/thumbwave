package dev.thumbwave.android.haptics

import dev.thumbwave.android.input.ControllerSnapshot
import dev.thumbwave.android.net.RumbleOp
import dev.thumbwave.android.net.UdpMessage
import dev.thumbwave.android.session.VibratorSink
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

interface GameHapticDriver {
    fun apply(plan: GameHapticPlan)
    fun cancel()
}

/**
 * Translates Host [UdpMessage.Rumble] packets into Android vibration effects and arbitrates
 * single-vibrator contention with local [UiHapticsEngine].
 *
 * Implements [VibratorSink] for direct wiring into [dev.thumbwave.android.session.SessionController].
 */
class RumbleMixer(
    private val scope: CoroutineScope,
    private val capabilities: HapticCapabilities,
    private val gameDriver: GameHapticDriver,
    private val uiHaptics: UiHapticsEngine,
    private val clockMs: () -> Long = { System.nanoTime() / 1_000_000L },
    private val throttleMs: Long = DEFAULT_THROTTLE_MS,
    private val maxDurationMs: Long = MAX_SINGLE_DURATION_MS,
) : VibratorSink {

    init {
        require(throttleMs > 0L) { "throttleMs must be positive" }
        require(maxDurationMs > 0L) { "maxDurationMs must be positive" }
    }

    private class EffectSlot(val strong: Int, val weak: Int, var engaged: Boolean, var job: Job? = null)

    private val lock = Any()
    private val effects = HashMap<UShort, EffectSlot>()
    private val lastEffectSeq = HashMap<UShort, UShort>()
    private var lastStopAllSeq: UShort? = null

    private var isForeground: Boolean = true
    private var gameHapticsEnabled: Boolean = true
    private var adaptiveTriggerHapticsEnabled: Boolean = false
    private var gameIntensity: Float = 1.0f
    private var strategy: RumbleStrategy = RumbleStrategy.SPLIT_BY_CHARACTER
    private var arbitrationPolicy: HapticArbitrationPolicy =
        HapticArbitrationPolicy.SUPPRESS_UI_OVER_THRESHOLD

    private var activePlan: GameHapticPlan = GameHapticPlan.Stop
    private var pendingPlan: GameHapticPlan? = null
    private var lastApplyMs: Long = NEVER_APPLIED
    private var throttleJob: Job? = null
    private var reassertJob: Job? = null
    private var testPulseJob: Job? = null
    private var testPulsePlan: GameHapticPlan? = null
    private var testPulseGeneration: Int = 0

    fun setGameHapticsEnabled(enabled: Boolean) {
        synchronized(lock) {
            gameHapticsEnabled = enabled
            recomputeAndApplyLocked()
        }
    }

    fun setAdaptiveTriggerHapticsEnabled(enabled: Boolean) {
        synchronized(lock) {
            adaptiveTriggerHapticsEnabled = enabled
            if (!enabled) {
                removeEffectLocked(ADAPTIVE_TRIGGER_LEFT_EFFECT_ID)
                removeEffectLocked(ADAPTIVE_TRIGGER_RIGHT_EFFECT_ID)
                recomputeAndApplyLocked()
            }
        }
    }

    fun setGameIntensity(intensity: Float) {
        synchronized(lock) {
            gameIntensity = if (intensity.isNaN()) 0f else intensity.coerceIn(0f, 1f)
            recomputeAndApplyLocked()
        }
    }

    fun setStrategy(strategy: RumbleStrategy) {
        synchronized(lock) {
            this.strategy = strategy
            recomputeAndApplyLocked()
        }
    }

    fun setArbitrationPolicy(policy: HapticArbitrationPolicy) {
        synchronized(lock) {
            this.arbitrationPolicy = policy
        }
    }

    fun onResume() {
        synchronized(lock) {
            isForeground = true
            uiHaptics.setForeground(true)
        }
    }

    fun onPause() {
        synchronized(lock) {
            isForeground = false
            uiHaptics.setForeground(false)
            cancelTestPulseLocked()
            stopAllLocked(rumbleSeq = null)
        }
    }

    private fun cancelTestPulseLocked() {
        testPulseGeneration++
        testPulseJob?.cancel()
        testPulseJob = null
        testPulsePlan = null
    }

    override fun stopAllForFailsafe() {
        synchronized(lock) {
            val pulse = testPulsePlan
            if (pulse == null) {
                stopAllLocked(rumbleSeq = null)
                return
            }
            // Bench pulse keeps driving; clear only game-effect state.
            for (slot in effects.values) {
                slot.job?.cancel()
            }
            effects.clear()
            lastEffectSeq.clear()
            lastStopAllSeq = null
            throttleJob?.cancel()
            throttleJob = null
            reassertJob?.cancel()
            reassertJob = null
            pendingPlan = null
            activePlan = pulse
            lastApplyMs = clockMs()
        }
    }

    /**
     * Diagnostics bench pulse: bypasses [RumbleSeq] ordering and the
     * game-haptics/intensity settings at full scale, drives the game
     * driver directly for [durationMs], then restores the game plan
     * (or stops). The SessionController failsafe-trip path
     * (stopAllForFailsafe) does not cancel it; stopAll/[onPause] do.
     */
    fun playTestPulse(strong: Int, weak: Int, durationMs: Long) {
        synchronized(lock) {
            if (!isForeground || !capabilities.hasVibrator) return
            val plan = RumbleMapper.map(
                strong = strong,
                weak = weak,
                strategy = strategy,
                hasAmplitudeControl = capabilities.hasAmplitudeControl,
                intensity = 1.0f,
            )
            if (plan is GameHapticPlan.Stop) return
            testPulseGeneration++
            val generation = testPulseGeneration
            testPulsePlan = plan
            activePlan = plan
            lastApplyMs = clockMs()
            gameDriver.apply(plan)
            testPulseJob?.cancel()
            testPulseJob = scope.launch {
                delay(durationMs.coerceIn(1L, maxDurationMs))
                synchronized(lock) {
                    if (!isActive ||
                        testPulseGeneration != generation ||
                        testPulseJob !== coroutineContext[Job]
                    ) {
                        return@launch
                    }
                    testPulseJob = null
                    testPulsePlan = null
                    val hasGameTarget = isForeground &&
                        gameHapticsEnabled &&
                        capabilities.hasVibrator &&
                        effects.values.any { it.engaged }
                    if (hasGameTarget) {
                        activePlan = GameHapticPlan.Stop
                        recomputeAndApplyLocked()
                    } else {
                        activePlan = GameHapticPlan.Stop
                        lastApplyMs = NEVER_APPLIED
                        gameDriver.cancel()
                    }
                }
            }
        }
    }

    override fun onRumble(rumble: UdpMessage.Rumble) {
        synchronized(lock) {
            if (!isForeground) return
            when (rumble.op) {
                RumbleOp.STOP_ALL -> {
                    stopAllLocked(rumble.rumbleSeq.toInt())
                }
                RumbleOp.STOP -> {
                    if (!acceptEffectSeqLocked(rumble.effectId, rumble.rumbleSeq)) return
                    removeEffectLocked(rumble.effectId)
                    recomputeAndApplyLocked()
                }
                RumbleOp.PLAY -> {
                    if (isAdaptiveTriggerEffect(rumble.effectId) && !adaptiveTriggerHapticsEnabled) return
                    if (!acceptEffectSeqLocked(rumble.effectId, rumble.rumbleSeq)) return
                    val strong = rumble.strong.toInt()
                    val weak = rumble.weak.toInt()
                    if (strong == 0 && weak == 0) {
                        removeEffectLocked(rumble.effectId)
                        recomputeAndApplyLocked()
                        return
                    }
                    startOrReplaceEffectLocked(
                        effectId = rumble.effectId,
                        strong = strong,
                        weak = weak,
                        durationMs = rumble.durationMs.toLong(),
                        delayMs = rumble.delayMs.toLong(),
                    )
                }
                else -> Unit
            }
        }
    }

    override fun stopAll(rumbleSeq: Int?) {
        synchronized(lock) {
            stopAllLocked(rumbleSeq)
        }
    }

    fun onControllerSnapshot(prev: ControllerSnapshot, next: ControllerSnapshot) {
        val style = uiHaptics.resolveStyle(prev, next) ?: return
        synchronized(lock) {
            if (!isForeground) return
            when (val decision = HapticArbiter.decideUiClick(activePlan, arbitrationPolicy)) {
                UiArbitrationDecision.PlayUiOnly -> {
                    uiHaptics.trigger(style)
                }
                UiArbitrationDecision.SuppressUi -> Unit
                is UiArbitrationDecision.PlayUiThenReassert -> {
                    reassertJob?.cancel()
                    reassertJob = null
                    if (uiHaptics.trigger(style)) {
                        val resumePlan = decision.resumePlan
                        reassertJob = scope.launch {
                            delay(decision.reassertDelayMs)
                            synchronized(lock) {
                                if (!isActive || reassertJob !== coroutineContext[Job]) return@launch
                                reassertJob = null
                                if (isForeground && gameHapticsEnabled && activePlan == resumePlan) {
                                    lastApplyMs = clockMs()
                                    gameDriver.apply(resumePlan)
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    private fun acceptEffectSeqLocked(effectId: UShort, seq: UShort): Boolean {
        val stopSeq = lastStopAllSeq
        if (stopSeq != null) {
            val diff = seqDiff(seq, stopSeq)
            if (diff <= 0) return false
            // Retire ancient lastStopAllSeq once the stream advances > 1/4 of the u16 space past it
            // so normal u16 wrap-around during long sessions never blocks future rumble packets.
            if (diff > SEQ_RETIRE_WINDOW) {
                lastStopAllSeq = null
            }
        }
        val prevSeq = lastEffectSeq[effectId]
        if (prevSeq != null && !isNewerSeq(seq, prevSeq)) return false
        lastEffectSeq[effectId] = seq
        // Prune ancient inactive per-effect sequence entries to prevent u16 wrap-around starvation.
        val it = lastEffectSeq.entries.iterator()
        while (it.hasNext()) {
            val entry = it.next()
            if (entry.key != effectId &&
                !effects.containsKey(entry.key) &&
                seqDiff(seq, entry.value) > SEQ_RETIRE_WINDOW
            ) {
                it.remove()
            }
        }
        return true
    }

    private fun startOrReplaceEffectLocked(effectId: UShort, strong: Int, weak: Int, durationMs: Long, delayMs: Long) {
        val wasEngaged = effects[effectId]?.engaged == true
        removeEffectLocked(effectId)
        val effectiveDurationMs = if (durationMs == 0L) {
            maxDurationMs
        } else {
            minOf(durationMs, maxDurationMs)
        }
        val slot = EffectSlot(
            strong = strong,
            weak = weak,
            engaged = delayMs == 0L,
        )
        effects[effectId] = slot

        slot.job = scope.launch {
            if (delayMs > 0L) {
                delay(delayMs)
                synchronized(lock) {
                    if (!isActive || effects[effectId] !== slot || !isForeground) return@launch
                    slot.engaged = true
                    recomputeAndApplyLocked()
                }
            }
            delay(effectiveDurationMs)
            synchronized(lock) {
                if (!isActive || effects[effectId] !== slot) return@launch
                effects.remove(effectId)
                recomputeAndApplyLocked()
            }
        }

        if (slot.engaged || wasEngaged) {
            recomputeAndApplyLocked()
        }
    }

    private fun removeEffectLocked(effectId: UShort) {
        val existing = effects.remove(effectId) ?: return
        existing.job?.cancel()
        existing.job = null
    }

    private fun stopAllLocked(rumbleSeq: Int?) {
        if (rumbleSeq != null) {
            val seq = rumbleSeq.toUShort()
            val prevStop = lastStopAllSeq
            if (prevStop != null && seqDiff(seq, prevStop) <= 0) return
            lastStopAllSeq = seq
            cancelTestPulseLocked()

            // Only cancel effects that are not strictly newer than this StopAll sequence.
            val effectIt = effects.entries.iterator()
            while (effectIt.hasNext()) {
                val entry = effectIt.next()
                val effectSeq = lastEffectSeq[entry.key]
                if (effectSeq == null || seqDiff(effectSeq, seq) <= 0) {
                    entry.value.job?.cancel()
                    effectIt.remove()
                }
            }
            val seqIt = lastEffectSeq.entries.iterator()
            while (seqIt.hasNext()) {
                val entry = seqIt.next()
                if (seqDiff(entry.value, seq) <= 0) {
                    seqIt.remove()
                }
            }
            if (effects.isEmpty()) {
                throttleJob?.cancel()
                throttleJob = null
                reassertJob?.cancel()
                reassertJob = null
                pendingPlan = null
                activePlan = GameHapticPlan.Stop
                lastApplyMs = NEVER_APPLIED
                gameDriver.cancel()
            } else {
                recomputeAndApplyLocked()
            }
            return
        }

        // Local stop (disconnect, onPause): clear all effects and reset session sequences.
        cancelTestPulseLocked()
        for (slot in effects.values) {
            slot.job?.cancel()
        }
        effects.clear()
        lastEffectSeq.clear()
        lastStopAllSeq = null
        throttleJob?.cancel()
        throttleJob = null
        reassertJob?.cancel()
        reassertJob = null
        pendingPlan = null
        activePlan = GameHapticPlan.Stop
        lastApplyMs = NEVER_APPLIED
        gameDriver.cancel()
        uiHaptics.cancel()
    }

    private fun recomputeAndApplyLocked() {
        val target = if (!isForeground || !gameHapticsEnabled || !capabilities.hasVibrator) {
            GameHapticPlan.Stop
        } else {
            var maxStrong = 0
            var maxWeak = 0
            for (slot in effects.values) {
                if (!slot.engaged) continue
                if (slot.strong > maxStrong) maxStrong = slot.strong
                if (slot.weak > maxWeak) maxWeak = slot.weak
            }
            RumbleMapper.map(
                strong = maxStrong,
                weak = maxWeak,
                strategy = strategy,
                hasAmplitudeControl = capabilities.hasAmplitudeControl,
                intensity = gameIntensity,
            )
        }

        if (target is GameHapticPlan.Stop) {
            throttleJob?.cancel()
            throttleJob = null
            reassertJob?.cancel()
            reassertJob = null
            pendingPlan = null
            if (activePlan !is GameHapticPlan.Stop) {
                activePlan = GameHapticPlan.Stop
                lastApplyMs = NEVER_APPLIED
                gameDriver.cancel()
            }
            return
        }

        if (target == activePlan && throttleJob == null) return

        val now = clockMs()
        val elapsed = if (lastApplyMs == NEVER_APPLIED) throttleMs else now - lastApplyMs
        if (elapsed >= throttleMs) {
            throttleJob?.cancel()
            throttleJob = null
            pendingPlan = null
            activePlan = target
            lastApplyMs = now
            gameDriver.apply(target)
        } else {
            pendingPlan = target
            if (throttleJob == null) {
                val waitMs = (throttleMs - elapsed).coerceAtLeast(1L)
                throttleJob = scope.launch {
                    delay(waitMs)
                    synchronized(lock) {
                        if (!isActive || throttleJob !== coroutineContext[Job]) return@launch
                        throttleJob = null
                        val next = pendingPlan ?: return@launch
                        pendingPlan = null
                        if (!isForeground || !gameHapticsEnabled) return@launch
                        activePlan = next
                        lastApplyMs = clockMs()
                        gameDriver.apply(next)
                    }
                }
            }
        }
    }

    private fun isNewerSeq(seq: UShort, last: UShort): Boolean = seqDiff(seq, last) > 0

    private fun seqDiff(a: UShort, b: UShort): Int = (a.toInt() - b.toInt()).toShort().toInt()

    companion object {
        /** 25 Hz motor update ceiling (within the 20-30 Hz LRA throttle window). */
        const val DEFAULT_THROTTLE_MS: Long = 40L

        /** Hard 5-second cap per effect measured from motor engagement (PROTOCOL.md Section 5). */
        const val MAX_SINGLE_DURATION_MS: Long = 5_000L

        const val ADAPTIVE_TRIGGER_LEFT_EFFECT_ID: UShort = 0xFF01u
        const val ADAPTIVE_TRIGGER_RIGHT_EFFECT_ID: UShort = 0xFF02u

        fun isAdaptiveTriggerEffect(effectId: UShort): Boolean =
            effectId == ADAPTIVE_TRIGGER_LEFT_EFFECT_ID || effectId == ADAPTIVE_TRIGGER_RIGHT_EFFECT_ID

        private const val SEQ_RETIRE_WINDOW: Int = 16_384
        private const val NEVER_APPLIED: Long = Long.MIN_VALUE
    }
}
