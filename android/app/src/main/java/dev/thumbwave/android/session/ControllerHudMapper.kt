package dev.thumbwave.android.session

enum class HudSeverity {
    NORMAL,
    WARNING,
    NEUTRAL,
}

data class ControllerHudState(
    val statusLabel: String,
    val modeLabel: String?,
    val rttLabel: String?,
    val severity: HudSeverity,
    val playerLedMask: UByte? = null,
)

/**
 * Pure mapper from [SessionState] into concise, non-obstructive labels for the Controller HUD.
 */
object ControllerHudMapper {
    fun from(state: SessionState): ControllerHudState = when (state) {
        is SessionState.Active -> when {
            state.switching -> ControllerHudState(
                statusLabel = "Switching...",
                modeLabel = state.activeMode,
                rttLabel = state.rttMs?.let { "$it ms" } ?: "-- ms",
                severity = HudSeverity.NEUTRAL,
            )
            state.failsafeTripped -> ControllerHudState(
                statusLabel = "Link lost",
                modeLabel = state.activeMode,
                rttLabel = "-- ms",
                severity = HudSeverity.WARNING,
            )
            else -> {
                val ledMask = if (state.activeMode == "dualsense") state.playerLedMask else null
                ControllerHudState(
                    statusLabel = "P${state.slotIndex + 1}",
                    modeLabel = state.activeMode,
                    rttLabel = state.rttMs?.let { "$it ms" } ?: "-- ms",
                    severity = HudSeverity.NORMAL,
                    playerLedMask = ledMask,
                )
            }
        }
        is SessionState.Reconnecting -> ControllerHudState(
            statusLabel = "Reconnecting (${state.attempt})",
            modeLabel = null,
            rttLabel = null,
            severity = HudSeverity.WARNING,
        )
        is SessionState.Handshaking,
        is SessionState.Pairing,
        is SessionState.Connected,
        -> ControllerHudState(
            statusLabel = "Connecting",
            modeLabel = null,
            rttLabel = null,
            severity = HudSeverity.NEUTRAL,
        )
        is SessionState.Disconnected,
        is SessionState.PairingRequired,
        -> ControllerHudState(
            statusLabel = "Test mode",
            modeLabel = null,
            rttLabel = null,
            severity = HudSeverity.NEUTRAL,
        )
    }
}
