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
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Slider
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import dev.thumbwave.android.haptics.RumbleStrategy
import dev.thumbwave.android.motion.MotionActivationMode
import dev.thumbwave.android.session.CalibrationStatus
import dev.thumbwave.android.session.HapticSettings
import dev.thumbwave.android.session.ProfileSyncState
import dev.thumbwave.android.ui.components.ProfileSelectorCard
import dev.thumbwave.android.ui.theme.Dimens
import java.util.Locale
import kotlin.math.roundToInt

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(
    settings: HapticSettings,
    onUpdateSettings: ((HapticSettings) -> HapticSettings) -> Unit,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
    profileState: ProfileSyncState? = null,
    onSelectProfile: (String) -> Unit = {},
    calibrationState: CalibrationStatus = CalibrationStatus.IDLE,
    hasGyro: Boolean = true,
    onCalibrateGyro: () -> Unit = {},
    onEditLayout: () -> Unit = {},
    onOpenDiagnostics: () -> Unit = {},
) {
    Scaffold(
        modifier = modifier.fillMaxSize(),
        topBar = {
            TopAppBar(
                title = { Text("Settings") },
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
        SettingsContent(
            settings = settings,
            onUpdateSettings = onUpdateSettings,
            profileState = profileState,
            onSelectProfile = onSelectProfile,
            calibrationState = calibrationState,
            hasGyro = hasGyro,
            onCalibrateGyro = onCalibrateGyro,
            onEditLayout = onEditLayout,
            onOpenDiagnostics = onOpenDiagnostics,
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .consumeWindowInsets(innerPadding),
        )
    }
}

@Composable
private fun SettingsContent(
    settings: HapticSettings,
    onUpdateSettings: ((HapticSettings) -> HapticSettings) -> Unit,
    profileState: ProfileSyncState?,
    onSelectProfile: (String) -> Unit,
    calibrationState: CalibrationStatus,
    hasGyro: Boolean,
    onCalibrateGyro: () -> Unit,
    onEditLayout: () -> Unit,
    onOpenDiagnostics: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier
            .verticalScroll(rememberScrollState())
            .padding(horizontal = Dimens.ScreenPadding, vertical = Dimens.ScreenPaddingTop),
        verticalArrangement = Arrangement.spacedBy(Dimens.ListItemSpacing),
    ) {
        HapticsTogglesCard(
            uiHapticsEnabled = settings.uiHapticsEnabled,
            gameHapticsEnabled = settings.gameHapticsEnabled,
            adaptiveTriggerHapticsEnabled = settings.adaptiveTriggerHapticsEnabled,
            onUiHapticsChange = { checked -> onUpdateSettings { it.copy(uiHapticsEnabled = checked) } },
            onGameHapticsChange = { checked -> onUpdateSettings { it.copy(gameHapticsEnabled = checked) } },
            onAdaptiveTriggerChange = { checked ->
                onUpdateSettings { it.copy(adaptiveTriggerHapticsEnabled = checked) }
            },
        )
        RumbleIntensityCard(
            intensity = settings.rumbleIntensity,
            enabled = settings.gameHapticsEnabled,
            onIntensityChange = { value -> onUpdateSettings { it.copy(rumbleIntensity = value) } },
        )
        RumbleStrategyCard(
            selectedStrategy = settings.rumbleStrategy,
            onStrategyChange = { strategy -> onUpdateSettings { it.copy(rumbleStrategy = strategy) } },
        )
        if (profileState != null) {
            ProfileSelectorCard(
                title = "Host Profile",
                profileState = profileState,
                onSelectProfile = onSelectProfile,
            )
        }
        MotionCard(
            activationMode = settings.motionActivationMode,
            sensitivity = settings.motionSensitivity,
            calibrationState = calibrationState,
            calibrationText = calibrationFeedbackText(calibrationState, hasGyro, settings),
            hasGyro = hasGyro,
            onActivationChange = { mode -> onUpdateSettings { it.copy(motionActivationMode = mode) } },
            onSensitivityChange = { value -> onUpdateSettings { it.copy(motionSensitivity = value) } },
            onCalibrateGyro = onCalibrateGyro,
        )
        SettingsLinkCard(
            title = "Controller Layout",
            subtitle = "Reposition and scale controls per active profile",
            buttonText = "Customize Layout",
            onClick = onEditLayout,
        )
        SettingsLinkCard(
            title = "Diagnostics",
            subtitle = "Capabilities, vibration test bench, and session stats",
            buttonText = "Open Diagnostics",
            onClick = onOpenDiagnostics,
        )
    }
}

@Composable
private fun HapticsTogglesCard(
    uiHapticsEnabled: Boolean,
    gameHapticsEnabled: Boolean,
    adaptiveTriggerHapticsEnabled: Boolean,
    onUiHapticsChange: (Boolean) -> Unit,
    onGameHapticsChange: (Boolean) -> Unit,
    onAdaptiveTriggerChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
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
            SettingsToggleRow(
                title = "UI Haptics",
                subtitle = "Local button press feedback",
                checked = uiHapticsEnabled,
                onCheckedChange = onUiHapticsChange,
            )
            SettingsToggleRow(
                title = "Game Haptics",
                subtitle = "In-game force feedback from Host",
                checked = gameHapticsEnabled,
                onCheckedChange = onGameHapticsChange,
            )
            SettingsToggleRow(
                title = "Adaptive Trigger Haptics",
                subtitle = "DualSense trigger resistance pulse (experimental)",
                checked = adaptiveTriggerHapticsEnabled,
                onCheckedChange = onAdaptiveTriggerChange,
            )
        }
    }
}

@Composable
private fun RumbleIntensityCard(
    intensity: Float,
    enabled: Boolean,
    onIntensityChange: (Float) -> Unit,
    modifier: Modifier = Modifier,
) {
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = Dimens.CardShape,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(Dimens.CardPadding),
            verticalArrangement = Arrangement.spacedBy(Dimens.SectionSpacing),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "Rumble Intensity",
                    style = MaterialTheme.typography.titleMedium,
                )
                Text(
                    text = "${(intensity * 100f).roundToInt()}%",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Slider(
                value = intensity,
                onValueChange = onIntensityChange,
                valueRange = 0f..1f,
                enabled = enabled,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

@Composable
private fun RumbleStrategyCard(
    selectedStrategy: RumbleStrategy,
    onStrategyChange: (RumbleStrategy) -> Unit,
    modifier: Modifier = Modifier,
) {
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = Dimens.CardShape,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(Dimens.CardPadding)
                .selectableGroup(),
            verticalArrangement = Arrangement.spacedBy(Dimens.SectionSpacing),
        ) {
            Text(
                text = "Rumble Mapping Strategy",
                style = MaterialTheme.typography.titleMedium,
            )
            for (option in STRATEGY_OPTIONS) {
                SettingsRadioRow(
                    title = option.title,
                    subtitle = option.subtitle,
                    selected = selectedStrategy == option.strategy,
                    onClick = { onStrategyChange(option.strategy) },
                )
            }
        }
    }
}

@Composable
private fun MotionCard(
    activationMode: MotionActivationMode,
    sensitivity: Float,
    calibrationState: CalibrationStatus,
    calibrationText: String,
    hasGyro: Boolean,
    onActivationChange: (MotionActivationMode) -> Unit,
    onSensitivityChange: (Float) -> Unit,
    onCalibrateGyro: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = Dimens.CardShape,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(Dimens.CardPadding),
            verticalArrangement = Arrangement.spacedBy(Dimens.SectionSpacing),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .selectableGroup(),
                verticalArrangement = Arrangement.spacedBy(Dimens.SectionSpacing),
            ) {
                Text(
                    text = "Motion Activation",
                    style = MaterialTheme.typography.titleMedium,
                )
                for (option in MOTION_ACTIVATION_OPTIONS) {
                    SettingsRadioRow(
                        title = option.title,
                        subtitle = option.subtitle,
                        selected = activationMode == option.mode,
                        onClick = { onActivationChange(option.mode) },
                    )
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "Motion Sensitivity",
                    style = MaterialTheme.typography.titleMedium,
                )
                Text(
                    text = String.format(Locale.US, "%.2fx", sensitivity),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Slider(
                value = sensitivity,
                onValueChange = onSensitivityChange,
                valueRange = 0.2f..2.5f,
                enabled = activationMode != MotionActivationMode.OFF,
                modifier = Modifier.fillMaxWidth(),
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = "Gyro Calibration",
                        style = MaterialTheme.typography.titleMedium,
                    )
                    Text(
                        text = calibrationText,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                OutlinedButton(
                    onClick = onCalibrateGyro,
                    enabled = hasGyro && calibrationState != CalibrationStatus.CALIBRATING,
                    modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
                ) {
                    Text(
                        if (calibrationState == CalibrationStatus.CALIBRATING) {
                            "Calibrating..."
                        } else {
                            "Calibrate Gyro"
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun SettingsLinkCard(
    title: String,
    subtitle: String,
    buttonText: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = Dimens.CardShape,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(Dimens.CardPadding),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = title,
                    style = MaterialTheme.typography.titleMedium,
                )
                Text(
                    text = subtitle,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            OutlinedButton(
                onClick = onClick,
                modifier = Modifier.heightIn(min = Dimens.MinTouchTarget),
            ) {
                Text(buttonText)
            }
        }
    }
}

@Composable
private fun SettingsRadioRow(
    title: String,
    subtitle: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier
            .fillMaxWidth()
            .heightIn(min = Dimens.MinTouchTarget)
            .selectable(
                selected = selected,
                onClick = onClick,
                role = Role.RadioButton,
            ),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Dimens.RowSpacing),
    ) {
        RadioButton(
            selected = selected,
            onClick = null,
        )
        Column(modifier = Modifier.weight(1f)) {
            Text(text = title, style = MaterialTheme.typography.bodyLarge)
            Text(
                text = subtitle,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun SettingsToggleRow(
    title: String,
    subtitle: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier
            .fillMaxWidth()
            .heightIn(min = Dimens.MinTouchTarget),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Text(text = title, style = MaterialTheme.typography.titleMedium)
            Text(
                text = subtitle,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Switch(
            checked = checked,
            onCheckedChange = onCheckedChange,
        )
    }
}

private data class StrategyOption(val strategy: RumbleStrategy, val title: String, val subtitle: String)

private val STRATEGY_OPTIONS = listOf(
    StrategyOption(
        strategy = RumbleStrategy.SPLIT_BY_CHARACTER,
        title = "Split by character (Default)",
        subtitle = "Strong motor continuous, weak motor fast pulse",
    ),
    StrategyOption(
        strategy = RumbleStrategy.COMBINED,
        title = "Combined",
        subtitle = "Blends strong (70%) and weak (30%) continuously",
    ),
    StrategyOption(
        strategy = RumbleStrategy.DOMINANT,
        title = "Dominant",
        subtitle = "Plays whichever motor is stronger",
    ),
)

private data class MotionActivationOption(val mode: MotionActivationMode, val title: String, val subtitle: String)

private val MOTION_ACTIVATION_OPTIONS = listOf(
    MotionActivationOption(
        mode = MotionActivationMode.ALWAYS_ON,
        title = "Always-On (Default)",
        subtitle = "Stream gyro/accel continuously when active",
    ),
    MotionActivationOption(
        mode = MotionActivationMode.HOLD_LT,
        title = "Hold LT",
        subtitle = "Stream motion only while holding LT",
    ),
    MotionActivationOption(
        mode = MotionActivationMode.OFF,
        title = "Off",
        subtitle = "Pause client motion output",
    ),
)

private fun calibrationFeedbackText(status: CalibrationStatus, hasGyro: Boolean, settings: HapticSettings): String =
    when {
        !hasGyro -> "No gyroscope detected on this device"
        status == CalibrationStatus.CALIBRATING -> "Keep phone still for 1 second..."
        status == CalibrationStatus.COMPLETED -> "Calibrated (bias saved)"
        status == CalibrationStatus.NO_GYRO -> "No gyroscope detected on this device"
        settings.gyroBiasX != 0f || settings.gyroBiasY != 0f || settings.gyroBiasZ != 0f ->
            "Saved bias offset active"
        else -> "Place phone flat and tap Calibrate Gyro (1s)"
    }
