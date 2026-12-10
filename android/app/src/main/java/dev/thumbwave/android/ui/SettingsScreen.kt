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
import dev.thumbwave.android.session.HapticSettings
import dev.thumbwave.android.ui.theme.Dimens
import kotlin.math.roundToInt

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(
    settings: HapticSettings,
    onUpdateSettings: ((HapticSettings) -> HapticSettings) -> Unit,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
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
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .consumeWindowInsets(innerPadding)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = Dimens.ScreenPadding, vertical = Dimens.ScreenPaddingTop),
            verticalArrangement = Arrangement.spacedBy(Dimens.ListItemSpacing),
        ) {
            Card(
                modifier = Modifier.fillMaxWidth(),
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
                        checked = settings.uiHapticsEnabled,
                        onCheckedChange = { checked ->
                            onUpdateSettings { it.copy(uiHapticsEnabled = checked) }
                        },
                    )
                    SettingsToggleRow(
                        title = "Game Haptics",
                        subtitle = "In-game force feedback from Host",
                        checked = settings.gameHapticsEnabled,
                        onCheckedChange = { checked ->
                            onUpdateSettings { it.copy(gameHapticsEnabled = checked) }
                        },
                    )
                }
            }

            Card(
                modifier = Modifier.fillMaxWidth(),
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
                            text = "${(settings.rumbleIntensity * 100f).roundToInt()}%",
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    Slider(
                        value = settings.rumbleIntensity,
                        onValueChange = { value ->
                            onUpdateSettings { it.copy(rumbleIntensity = value) }
                        },
                        valueRange = 0f..1f,
                        enabled = settings.gameHapticsEnabled,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }

            Card(
                modifier = Modifier.fillMaxWidth(),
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
                        val selected = settings.rumbleStrategy == option.strategy
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(min = Dimens.MinTouchTarget)
                                .selectable(
                                    selected = selected,
                                    onClick = {
                                        onUpdateSettings { it.copy(rumbleStrategy = option.strategy) }
                                    },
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
                                Text(
                                    text = option.title,
                                    style = MaterialTheme.typography.bodyLarge,
                                )
                                Text(
                                    text = option.subtitle,
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun SettingsToggleRow(title: String, subtitle: String, checked: Boolean, onCheckedChange: (Boolean) -> Unit) {
    Row(
        modifier = Modifier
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
