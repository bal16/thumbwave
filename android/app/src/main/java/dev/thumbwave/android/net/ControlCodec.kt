package dev.thumbwave.android.net

import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement

class UnknownControlTypeException(val msgType: UByte) :
    ProtocolException("Unknown control message type: 0x${msgType.toString(16).padStart(2, '0')}")

object ControlMsgType {
    const val CLIENT_HELLO: UByte = 0x01u
    const val SERVER_HELLO: UByte = 0x02u
    const val PAIR_REQUEST: UByte = 0x03u
    const val PAIR_RESULT: UByte = 0x04u
    const val SLOT_ASSIGNED: UByte = 0x05u
    const val SET_MODE: UByte = 0x06u
    const val MODE_CHANGED: UByte = 0x07u
    const val PROFILE_SYNC: UByte = 0x08u
    const val STOP_ALL: UByte = 0x09u
    const val DISCONNECT: UByte = 0x0Au
    const val ERROR: UByte = 0x0Bu
    const val SET_MOTION_CONFIG: UByte = 0x0Cu
}

@Serializable
data class ClientCapsPayload(
    @SerialName("has_vibrator") val hasVibrator: Boolean,
    @SerialName("has_amplitude_control") val hasAmplitudeControl: Boolean,
    val primitives: Long,
    val sensors: Long,
    @SerialName("max_sensor_hz") val maxSensorHz: Int,
    @SerialName("android_sdk") val androidSdk: Int,
    @SerialName("battery_percent") val batteryPercent: Int,
)

sealed interface ControlMessage {
    val controlType: UByte

    @Serializable
    data class ClientHello(
        @SerialName("protocol_version") val protocolVersion: Int = 0,
        @SerialName("device_name") val deviceName: String,
        val platform: String,
        val caps: ClientCapsPayload,
    ) : ControlMessage {
        override val controlType: UByte get() = ControlMsgType.CLIENT_HELLO
    }

    @Serializable
    data class ServerHello(
        @SerialName("protocol_version") val protocolVersion: Int = 0,
        @SerialName("host_name") val hostName: String,
        @SerialName("supported_modes") val supportedModes: List<String>,
        @SerialName("udp_port") val udpPort: Int,
    ) : ControlMessage {
        override val controlType: UByte get() = ControlMsgType.SERVER_HELLO
    }

    @Serializable
    data class PairRequest(
        @SerialName("protocol_version") val protocolVersion: Int = 0,
        @SerialName("tok") val token: String,
    ) : ControlMessage {
        override val controlType: UByte get() = ControlMsgType.PAIR_REQUEST
    }

    @Serializable
    data class PairResult(
        val ok: Boolean,
        val reason: String? = null,
    ) : ControlMessage {
        override val controlType: UByte get() = ControlMsgType.PAIR_RESULT
    }

    @Serializable
    data class SlotAssigned(
        @SerialName("slot_index") val slotIndex: Int,
        @SerialName("active_mode") val activeMode: String,
        @SerialName("session_id") val sessionId: Long,
        @SerialName("udp_master_secret") val udpMasterSecret: String? = null,
    ) : ControlMessage {
        override val controlType: UByte get() = ControlMsgType.SLOT_ASSIGNED
    }

    @Serializable
    data class SetMode(
        val mode: String,
    ) : ControlMessage {
        override val controlType: UByte get() = ControlMsgType.SET_MODE
    }

    @Serializable
    data class ModeChanged(
        @SerialName("active_mode") val activeMode: String,
        val switching: Boolean,
        @SerialName("fallback_reason") val fallbackReason: String? = null,
    ) : ControlMessage {
        override val controlType: UByte get() = ControlMsgType.MODE_CHANGED
    }

    @Serializable
    data class ProfileSync(
        val profile: JsonElement,
    ) : ControlMessage {
        override val controlType: UByte get() = ControlMsgType.PROFILE_SYNC
    }

    @Serializable
    data class StopAll(
        @SerialName("rumble_seq") val rumbleSeq: Int,
    ) : ControlMessage {
        override val controlType: UByte get() = ControlMsgType.STOP_ALL
    }

    @Serializable
    data class Disconnect(
        val code: String? = null,
        val message: String? = null,
    ) : ControlMessage {
        override val controlType: UByte get() = ControlMsgType.DISCONNECT
    }

    @Serializable
    data class ControlError(
        val code: Int,
        val name: String,
        val message: String? = null,
    ) : ControlMessage {
        override val controlType: UByte get() = ControlMsgType.ERROR
    }

    @Serializable
    data class SetMotionConfig(
        val enabled: Boolean,
        @SerialName("target_hz") val targetHz: Int,
    ) : ControlMessage {
        override val controlType: UByte get() = ControlMsgType.SET_MOTION_CONFIG
    }
}

object ControlCodec {
    const val MAX_PAYLOAD_BYTES = 65000

    @OptIn(ExperimentalSerializationApi::class)
    private val json = Json {
        ignoreUnknownKeys = true
        encodeDefaults = true
        explicitNulls = false
    }

    fun encode(msg: ControlMessage): ByteArray {
        val text = when (msg) {
            is ControlMessage.ClientHello -> json.encodeToString(msg)
            is ControlMessage.ServerHello -> json.encodeToString(msg)
            is ControlMessage.PairRequest -> json.encodeToString(msg)
            is ControlMessage.PairResult -> json.encodeToString(msg)
            is ControlMessage.SlotAssigned -> json.encodeToString(msg)
            is ControlMessage.SetMode -> json.encodeToString(msg)
            is ControlMessage.ModeChanged -> json.encodeToString(msg)
            is ControlMessage.ProfileSync -> json.encodeToString(msg)
            is ControlMessage.StopAll -> json.encodeToString(msg)
            is ControlMessage.Disconnect -> json.encodeToString(msg)
            is ControlMessage.ControlError -> json.encodeToString(msg)
            is ControlMessage.SetMotionConfig -> json.encodeToString(msg)
        }
        val payload = text.toByteArray(Charsets.UTF_8)
        if (payload.size > MAX_PAYLOAD_BYTES) {
            throw ProtocolException("Control payload exceeds max size: ${payload.size} > $MAX_PAYLOAD_BYTES")
        }
        return ByteArray(1 + payload.size).also { out ->
            out[0] = msg.controlType.toByte()
            payload.copyInto(out, 1)
        }
    }

    fun decode(frame: ByteArray): ControlMessage {
        if (frame.size < 2) throw ProtocolException("Empty control frame")
        val payloadSize = frame.size - 1
        if (payloadSize > MAX_PAYLOAD_BYTES) {
            throw ProtocolException("Control payload exceeds max size: $payloadSize > $MAX_PAYLOAD_BYTES")
        }
        val msgType = frame[0].toUByte()
        val text = String(frame, 1, payloadSize, Charsets.UTF_8)
        return try {
            when (msgType) {
                ControlMsgType.CLIENT_HELLO -> json.decodeFromString<ControlMessage.ClientHello>(text)
                ControlMsgType.SERVER_HELLO -> json.decodeFromString<ControlMessage.ServerHello>(text)
                ControlMsgType.PAIR_REQUEST -> json.decodeFromString<ControlMessage.PairRequest>(text)
                ControlMsgType.PAIR_RESULT -> json.decodeFromString<ControlMessage.PairResult>(text)
                ControlMsgType.SLOT_ASSIGNED -> json.decodeFromString<ControlMessage.SlotAssigned>(text)
                ControlMsgType.SET_MODE -> json.decodeFromString<ControlMessage.SetMode>(text)
                ControlMsgType.MODE_CHANGED -> json.decodeFromString<ControlMessage.ModeChanged>(text)
                ControlMsgType.PROFILE_SYNC -> json.decodeFromString<ControlMessage.ProfileSync>(text)
                ControlMsgType.STOP_ALL -> json.decodeFromString<ControlMessage.StopAll>(text)
                ControlMsgType.DISCONNECT -> json.decodeFromString<ControlMessage.Disconnect>(text)
                ControlMsgType.ERROR -> json.decodeFromString<ControlMessage.ControlError>(text)
                ControlMsgType.SET_MOTION_CONFIG -> json.decodeFromString<ControlMessage.SetMotionConfig>(text)
                else -> throw UnknownControlTypeException(msgType)
            }
        } catch (e: ProtocolException) {
            throw e
        } catch (e: Exception) {
            throw ProtocolException("Decode control 0x${msgType.toString(16)}: ${e.message}", e)
        }
    }
}
