package dev.thumbwave.android.session

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.put

@Serializable
data class ProfileMotionSummary(
    val enabled: Boolean = false,
    @SerialName("target_hz") val targetHz: Int = 100,
    val activation: String = "off",
    val sensitivity: Float = 1.0f,
    val deadzone: Float = 0.02f,
)

@Serializable
data class ActiveProfile(
    val id: String,
    val name: String,
    val mode: String,
    @SerialName("built_in") val builtIn: Boolean = false,
    val motion: ProfileMotionSummary = ProfileMotionSummary(),
)

@Serializable
data class ProfileSummary(
    val id: String,
    val name: String,
    val mode: String,
    @SerialName("built_in") val builtIn: Boolean = false,
)

@Serializable
data class ProfileSyncState(val active: ActiveProfile, val profiles: List<ProfileSummary>)

object ProfileSyncCodec {
    private val json = Json {
        ignoreUnknownKeys = true
    }

    fun parse(element: JsonElement): ProfileSyncState? = runCatching {
        val state = json.decodeFromJsonElement<ProfileSyncState>(element)
        if (state.active.id.isBlank() || state.active.name.isBlank() || state.active.mode.isBlank()) {
            return null
        }
        state
    }.getOrNull()

    fun encodeSelect(profileId: String): JsonElement = buildJsonObject {
        put("select_id", profileId)
    }
}
