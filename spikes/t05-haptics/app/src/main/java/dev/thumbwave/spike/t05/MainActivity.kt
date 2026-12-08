package dev.thumbwave.spike.t05

import android.content.Context
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.VibrationAttributes
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager
import android.util.Log
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp

data class DeviceHapticCaps(
    val model: String,
    val androidRelease: String,
    val sdkInt: Int,
    val hasVibrator: Boolean,
    val hasAmplitudeControl: Boolean,
    val vibratorIds: List<Int>,
    val supportedPrimitives: List<String>,
) {
    fun summaryLine(): String =
        "model=$model android=$androidRelease(API $sdkInt) hasVibrator=$hasVibrator " +
            "hasAmplitudeControl=$hasAmplitudeControl vibratorIds=$vibratorIds " +
            "primitives=$supportedPrimitives"
}

class MainActivity : ComponentActivity() {

    private val mainHandler = Handler(Looper.getMainLooper())
    private var isForeground = false

    private lateinit var vibrator: Vibrator
    private lateinit var caps: DeviceHapticCaps

    private var strategy by mutableStateOf(MappingStrategy.COMBINED)
    private var policy by mutableStateOf(ArbitrationPolicy.SUPPRESS_UI_OVER_THRESHOLD)
    private var activePlan by mutableStateOf<HapticPlan>(HapticPlan.Stop)
    private var lastActionText by mutableStateOf("Idle")

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val (vib, probed) = probeDeviceCapabilities()
        vibrator = vib
        caps = probed
        Log.i(TAG, "CAPS ${caps.summaryLine()}")

        setContent {
            MaterialTheme {
                HapticsExperimentScreen(
                    caps = caps,
                    strategy = strategy,
                    onStrategyChange = { strategy = it },
                    policy = policy,
                    onPolicyChange = { policy = it },
                    activePlan = activePlan,
                    lastActionText = lastActionText,
                    onPlayRumble = { strong, weak, label -> startRumble(strong, weak, label) },
                    onStopRumble = { stopAll("Stop button") },
                    onUiClick = { triggerUiClick() },
                )
            }
        }
    }

    override fun onResume() {
        super.onResume()
        isForeground = true
    }

    override fun onPause() {
        isForeground = false
        stopAll("onPause failsafe")
        super.onPause()
    }

    private fun probeDeviceCapabilities(): Pair<Vibrator, DeviceHapticCaps> {
        val ids: List<Int>
        val vib: Vibrator
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            val vm = getSystemService(Context.VIBRATOR_MANAGER_SERVICE) as VibratorManager
            ids = vm.vibratorIds.toList()
            vib = vm.defaultVibrator
        } else {
            @Suppress("DEPRECATION")
            vib = getSystemService(Context.VIBRATOR_SERVICE) as Vibrator
            ids = emptyList()
        }

        val api30Names = listOf("CLICK", "TICK", "QUICK_RISE", "SLOW_RISE", "QUICK_FALL")
        val api30Flags = vib.arePrimitivesSupported(
            VibrationEffect.Composition.PRIMITIVE_CLICK,
            VibrationEffect.Composition.PRIMITIVE_TICK,
            VibrationEffect.Composition.PRIMITIVE_QUICK_RISE,
            VibrationEffect.Composition.PRIMITIVE_SLOW_RISE,
            VibrationEffect.Composition.PRIMITIVE_QUICK_FALL,
        )
        val supported = mutableListOf<String>()
        for (i in api30Names.indices) {
            if (api30Flags.getOrElse(i) { false }) supported.add(api30Names[i])
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            val api31Names = listOf("THUD", "SPIN", "LOW_TICK")
            val api31Flags = vib.arePrimitivesSupported(
                VibrationEffect.Composition.PRIMITIVE_THUD,
                VibrationEffect.Composition.PRIMITIVE_SPIN,
                VibrationEffect.Composition.PRIMITIVE_LOW_TICK,
            )
            for (i in api31Names.indices) {
                if (api31Flags.getOrElse(i) { false }) supported.add(api31Names[i])
            }
        }

        val deviceCaps = DeviceHapticCaps(
            model = "${Build.MANUFACTURER} ${Build.MODEL}",
            androidRelease = Build.VERSION.RELEASE,
            sdkInt = Build.VERSION.SDK_INT,
            hasVibrator = vib.hasVibrator(),
            hasAmplitudeControl = vib.hasAmplitudeControl(),
            vibratorIds = ids,
            supportedPrimitives = supported,
        )
        return vib to deviceCaps
    }

    private fun startRumble(strong: Int, weak: Int, label: String) {
        if (!isForeground) return
        mainHandler.removeCallbacksAndMessages(null)
        val plan = RumbleMapper.map(strong, weak, strategy, caps.hasAmplitudeControl)
        activePlan = plan
        applyGamePlan(plan)
        lastActionText = "Rumble $label ($strategy) -> $plan"
        Log.i(TAG, lastActionText)
    }

    private fun triggerUiClick() {
        if (!isForeground) return
        val decision = HapticArbiter.decideUiClick(activePlan, policy)
        when (decision) {
            UiHapticAction.PlayUiOnly -> {
                playUiPrimitive()
                lastActionText = "UI Click -> PlayUiOnly"
            }
            UiHapticAction.SuppressUi -> {
                lastActionText = "UI Click -> Suppressed (game rumble active)"
            }
            is UiHapticAction.PlayUiThenReassert -> {
                mainHandler.removeCallbacksAndMessages(null)
                playUiPrimitive()
                mainHandler.postDelayed(
                    {
                        if (isForeground && activePlan == decision.resumePlan) {
                            applyGamePlan(decision.resumePlan)
                        }
                    },
                    decision.reassertDelayMs,
                )
                lastActionText = "UI Click -> PlayUi + Reassert(${decision.reassertDelayMs}ms)"
            }
        }
        Log.i(TAG, lastActionText)
    }

    private fun stopAll(reason: String) {
        mainHandler.removeCallbacksAndMessages(null)
        vibrator.cancel()
        activePlan = HapticPlan.Stop
        lastActionText = "Stopped ($reason)"
    }

    private fun applyGamePlan(plan: HapticPlan) {
        when (plan) {
            HapticPlan.Stop -> vibrator.cancel()
            is HapticPlan.Continuous -> {
                val effect = VibrationEffect.createWaveform(
                    longArrayOf(0L, 4_000L),
                    intArrayOf(0, plan.amplitude),
                    0,
                )
                vibrateWithUsage(effect, isUi = false)
            }
            is HapticPlan.PulsedWaveform -> {
                val effect = VibrationEffect.createWaveform(
                    longArrayOf(0L, plan.onMs, plan.offMs),
                    intArrayOf(0, plan.amplitude, 0),
                    0,
                )
                vibrateWithUsage(effect, isUi = false)
            }
        }
    }

    private fun playUiPrimitive() {
        val effect = if ("CLICK" in caps.supportedPrimitives) {
            VibrationEffect.startComposition()
                .addPrimitive(VibrationEffect.Composition.PRIMITIVE_CLICK, 1.0f)
                .compose()
        } else {
            VibrationEffect.createOneShot(15L, VibrationEffect.DEFAULT_AMPLITUDE)
        }
        vibrateWithUsage(effect, isUi = true)
    }

    private fun vibrateWithUsage(effect: VibrationEffect, isUi: Boolean) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            val usage = if (isUi) {
                VibrationAttributes.USAGE_TOUCH
            } else {
                VibrationAttributes.USAGE_HARDWARE_FEEDBACK
            }
            vibrator.vibrate(effect, VibrationAttributes.Builder().setUsage(usage).build())
        } else {
            vibrator.vibrate(effect)
        }
    }

    companion object {
        private const val TAG = "T05"
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun HapticsExperimentScreen(
    caps: DeviceHapticCaps,
    strategy: MappingStrategy,
    onStrategyChange: (MappingStrategy) -> Unit,
    policy: ArbitrationPolicy,
    onPolicyChange: (ArbitrationPolicy) -> Unit,
    activePlan: HapticPlan,
    lastActionText: String,
    onPlayRumble: (strong: Int, weak: Int, label: String) -> Unit,
    onStopRumble: () -> Unit,
    onUiClick: () -> Unit,
) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(Color(0xFF101418))
            .verticalScroll(rememberScrollState())
            .padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text("T0.5 Haptics Experiment", color = Color.White, style = MaterialTheme.typography.titleLarge)
        Text(caps.summaryLine(), color = Color(0xFFB0BEC5), style = MaterialTheme.typography.bodySmall)
        Text("Active: $activePlan\nLast: $lastActionText", color = Color(0xFF81C784), style = MaterialTheme.typography.bodyMedium)

        Text("1. Mapping Strategy", color = Color.White, style = MaterialTheme.typography.titleMedium)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            for (s in MappingStrategy.entries) {
                Button(
                    onClick = { onStrategyChange(s) },
                    colors = ButtonDefaults.buttonColors(
                        containerColor = if (s == strategy) Color(0xFF1E88E5) else Color(0xFF37474F),
                    ),
                ) {
                    Text(s.name)
                }
            }
        }

        Text("2. UI-vs-Game Arbitration", color = Color.White, style = MaterialTheme.typography.titleMedium)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            for (p in ArbitrationPolicy.entries) {
                Button(
                    onClick = { onPolicyChange(p) },
                    colors = ButtonDefaults.buttonColors(
                        containerColor = if (p == policy) Color(0xFF8E24AA) else Color(0xFF37474F),
                    ),
                ) {
                    Text(if (p == ArbitrationPolicy.SUPPRESS_UI_OVER_THRESHOLD) "SUPPRESS" else "REASSERT")
                }
            }
        }

        Text("3. Game Rumble Presets", color = Color.White, style = MaterialTheme.typography.titleMedium)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Button(onClick = { onPlayRumble(65535, 0, "Strong") }) { Text("Strong") }
            Button(onClick = { onPlayRumble(0, 45000, "Weak") }) { Text("Weak") }
            Button(onClick = { onPlayRumble(55000, 40000, "Both") }) { Text("Both") }
            Button(onClick = { onPlayRumble(10000, 0, "Light") }) { Text("Light") }
            Button(
                onClick = onStopRumble,
                colors = ButtonDefaults.buttonColors(containerColor = Color(0xFFC62828)),
            ) {
                Text("STOP")
            }
        }

        Text("4. UI Button Click (test during active rumble)", color = Color.White, style = MaterialTheme.typography.titleMedium)
        Button(
            onClick = onUiClick,
            modifier = Modifier.fillMaxWidth(),
            colors = ButtonDefaults.buttonColors(containerColor = Color(0xFF2E7D32)),
        ) {
            Text("UI CLICK (Local Haptic)")
        }
    }
}
