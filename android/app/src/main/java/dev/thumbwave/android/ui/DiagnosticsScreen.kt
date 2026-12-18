package dev.thumbwave.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import dev.thumbwave.android.haptics.HapticCapabilities
import dev.thumbwave.android.haptics.HapticPrimitives
import dev.thumbwave.android.session.SessionState
import dev.thumbwave.android.session.SessionStats
import dev.thumbwave.android.ui.theme.Dimens
import java.util.Locale

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DiagnosticsScreen(
    capabilities: HapticCapabilities,
    hasGyro: Boolean,
    hasAccel: Boolean,
    sessionState: SessionState,
    sessionStats: SessionStats,
    profileId: String?,
    onBack: () -> Unit,
    onTestPulse: (strong: Int, weak: Int, durationMs: Long) -> Unit,
    onTestUiClick: () -> Unit,
    onResetStats: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Scaffold(
        modifier = modifier.fillMaxSize(),
        topBar = {
            TopAppBar(
                title = { Text("Diagnostics") },
                navigationIcon = {
                    TextButton(
                        onClick = onBack,
                        modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                    ) {
                        Text("Back")
                    }
                },
            )
        },
        contentWindowInsets = WindowInsets.safeDrawing,
    ) { innerPadding ->
        DiagnosticsContent(
            capabilities = capabilities,
            hasGyro = hasGyro,
            hasAccel = hasAccel,
            sessionState = sessionState,
            sessionStats = sessionStats,
            profileId = profileId,
            onTestPulse = onTestPulse,
            onTestUiClick = onTestUiClick,
            onResetStats = onResetStats,
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .consumeWindowInsets(innerPadding),
        )
    }
}

@Composable
private fun DiagnosticsContent(
    capabilities: HapticCapabilities,
    hasGyro: Boolean,
    hasAccel: Boolean,
    sessionState: SessionState,
    sessionStats: SessionStats,
    profileId: String?,
    onTestPulse: (strong: Int, weak: Int, durationMs: Long) -> Unit,
    onTestUiClick: () -> Unit,
    onResetStats: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val primitiveNames = remember(capabilities) {
        PRIMITIVE_NAMES.filter { (bit, _) -> capabilities.supportsPrimitive(bit) }.values.toList()
    }
    val active = sessionState as? SessionState.Active

    Column(
        modifier = modifier
            .verticalScroll(rememberScrollState())
            .padding(horizontal = Dimens.ScreenPadding, vertical = Dimens.ScreenPaddingTop),
        verticalArrangement = Arrangement.spacedBy(Dimens.ListItemSpacing),
    ) {
        CapabilitiesCard(
            capabilities = capabilities,
            hasGyro = hasGyro,
            hasAccel = hasAccel,
            primitiveNames = primitiveNames,
        )
        TestBenchCard(
            hasVibrator = capabilities.hasVibrator,
            onTestPulse = onTestPulse,
            onTestUiClick = onTestUiClick,
        )
        LiveSessionCard(active = active, profileId = profileId)
        SessionStatsCard(sessionStats = sessionStats, onResetStats = onResetStats)
    }
}

@Composable
private fun CapabilitiesCard(
    capabilities: HapticCapabilities,
    hasGyro: Boolean,
    hasAccel: Boolean,
    primitiveNames: List<String>,
    modifier: Modifier = Modifier,
) {
    DiagnosticsCard(title = "Device Capabilities", modifier = modifier) {
        DiagnosticsRow("Vibrator", if (capabilities.hasVibrator) "Present" else "Missing")
        DiagnosticsRow("Amplitude control", capabilities.hasAmplitudeControl.yesNo())
        DiagnosticsRow("Vibrators", capabilities.vibratorCount.toString())
        DiagnosticsStackedRow(
            "Haptic primitives",
            if (primitiveNames.isEmpty()) "None" else primitiveNames.joinToString(", "),
        )
        DiagnosticsRow("Gyroscope", hasGyro.yesNo())
        DiagnosticsRow("Accelerometer", hasAccel.yesNo())
    }
}

@Composable
private fun TestBenchCard(
    hasVibrator: Boolean,
    onTestPulse: (strong: Int, weak: Int, durationMs: Long) -> Unit,
    onTestUiClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    DiagnosticsCard(title = "Vibration Test Bench", modifier = modifier) {
        Text(
            text = "Plays regardless of the Settings haptics toggles. Stops when the app is paused.",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(Dimens.RowSpacing),
        ) {
            Button(
                onClick = { onTestPulse(65535, 0, 500L) },
                enabled = hasVibrator,
                modifier = Modifier
                    .weight(1f)
                    .heightIn(min = Dimens.MinTouchTarget),
            ) {
                Text("Strong")
            }
            Button(
                onClick = { onTestPulse(0, 65535, 500L) },
                enabled = hasVibrator,
                modifier = Modifier
                    .weight(1f)
                    .heightIn(min = Dimens.MinTouchTarget),
            ) {
                Text("Weak")
            }
            Button(
                onClick = { onTestPulse(65535, 65535, 600L) },
                enabled = hasVibrator,
                modifier = Modifier
                    .weight(1f)
                    .heightIn(min = Dimens.MinTouchTarget),
            ) {
                Text("Both")
            }
        }
        OutlinedButton(
            onClick = onTestUiClick,
            enabled = hasVibrator,
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = Dimens.MinTouchTarget),
        ) {
            Text("UI Click")
        }
    }
}

@Composable
private fun LiveSessionCard(active: SessionState.Active?, profileId: String?, modifier: Modifier = Modifier) {
    DiagnosticsCard(title = "Live Session", modifier = modifier) {
        if (active == null) {
            Text(
                text = "Not connected. Connect a host to see live session telemetry.",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        } else {
            DiagnosticsRow("Slot", active.slotIndex.toString())
            DiagnosticsRow("Mode", active.activeMode)
            DiagnosticsRow("Profile", profileId ?: "—")
            DiagnosticsRow("RTT", active.rttMs?.let { "$it ms" } ?: "—")
            DiagnosticsRow(
                "Packet loss",
                String.format(Locale.US, "%.1f%%", active.packetLossPercent),
            )
            DiagnosticsRow("Fallback reason", active.fallbackReason ?: "None")
        }
    }
}

@Composable
private fun SessionStatsCard(sessionStats: SessionStats, onResetStats: () -> Unit, modifier: Modifier = Modifier) {
    DiagnosticsCard(title = "Session Stats", modifier = modifier) {
        DiagnosticsRow("Sessions started", sessionStats.sessionsStarted.toString())
        DiagnosticsRow("Clean disconnects", sessionStats.cleanDisconnects.toString())
        DiagnosticsRow("Unexpected drops", sessionStats.unexpectedDrops.toString())
        DiagnosticsRow("Crashed sessions", sessionStats.crashedSessions.toString())
        DiagnosticsRow("Session in flight", sessionStats.sessionInFlight.yesNo())
        OutlinedButton(
            onClick = onResetStats,
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = Dimens.MinTouchTarget),
        ) {
            Text("Reset Stats")
        }
    }
}

@Composable
private fun DiagnosticsCard(title: String, modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = Dimens.CardShape,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(Dimens.CardPadding),
            verticalArrangement = Arrangement.spacedBy(Dimens.ListItemSpacing),
        ) {
            Text(text = title, style = MaterialTheme.typography.titleMedium)
            content()
        }
    }
}

@Composable
private fun DiagnosticsRow(label: String, value: String, modifier: Modifier = Modifier) {
    Row(
        modifier = modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(Dimens.RowSpacing),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(text = label, style = MaterialTheme.typography.bodyLarge)
        Text(
            text = value,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.End,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun DiagnosticsStackedRow(label: String, value: String, modifier: Modifier = Modifier) {
    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(Dimens.SectionSpacing),
    ) {
        Text(text = label, style = MaterialTheme.typography.bodyLarge)
        Text(
            text = value,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

private fun Boolean.yesNo(): String = if (this) "Yes" else "No"

private val PRIMITIVE_NAMES = linkedMapOf(
    HapticPrimitives.CLICK to "Click",
    HapticPrimitives.TICK to "Tick",
    HapticPrimitives.QUICK_RISE to "Quick Rise",
    HapticPrimitives.SLOW_RISE to "Slow Rise",
    HapticPrimitives.QUICK_FALL to "Quick Fall",
    HapticPrimitives.THUD to "Thud",
    HapticPrimitives.SPIN to "Spin",
    HapticPrimitives.LOW_TICK to "Low Tick",
)
