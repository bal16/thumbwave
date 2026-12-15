package dev.thumbwave.android.session

import dev.thumbwave.android.net.ClientCapsPayload
import dev.thumbwave.android.net.ControlMessage
import dev.thumbwave.android.net.UdpMessage
import java.io.Closeable

data class HostAddress(val host: String, val port: Int)

data class HostEndpoint(
    val hostId: String,
    val hostName: String,
    val addresses: List<HostAddress>,
    val hostStaticPub: ByteArray,
) {
    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is HostEndpoint) return false
        return hostId == other.hostId &&
            hostName == other.hostName &&
            addresses == other.addresses &&
            hostStaticPub.contentEquals(other.hostStaticPub)
    }

    override fun hashCode(): Int {
        var result = hostId.hashCode()
        result = 31 * result + hostName.hashCode()
        result = 31 * result + addresses.hashCode()
        result = 31 * result + hostStaticPub.contentHashCode()
        return result
    }
}

data class ClientIdentity(val staticPriv: ByteArray, val deviceName: String, val caps: ClientCapsPayload) {
    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is ClientIdentity) return false
        return staticPriv.contentEquals(other.staticPriv) &&
            deviceName == other.deviceName &&
            caps == other.caps
    }

    override fun hashCode(): Int {
        var result = staticPriv.contentHashCode()
        result = 31 * result + deviceName.hashCode()
        result = 31 * result + caps.hashCode()
        return result
    }

    override fun toString(): String = "ClientIdentity(staticPriv=<redacted>, deviceName=$deviceName, caps=$caps)"
}

enum class DisconnectReason {
    NONE,
    USER_DISCONNECT,
    APP_STOPPED,
    CONNECTION_LOST,
    PAIRING_FAILED,
    PROTOCOL_ERROR,
}

sealed interface SessionState {
    data class Disconnected(val reason: DisconnectReason = DisconnectReason.NONE) : SessionState
    data class Handshaking(val host: HostEndpoint) : SessionState
    data class Pairing(val host: HostEndpoint) : SessionState
    data class Connected(val host: HostEndpoint, val serverHello: ControlMessage.ServerHello) : SessionState
    data class Active(
        val host: HostEndpoint,
        val slotIndex: Int,
        val activeMode: String,
        val sessionId: UInt,
        val failsafeTripped: Boolean = false,
        val rttMs: Int? = null,
        val packetLossPercent: Float = 0f,
        val lightbarRgb: Triple<Int, Int, Int>? = null,
        val playerLedMask: UByte? = null,
        val switching: Boolean = false,
        val fallbackReason: String? = null,
    ) : SessionState

    data class Reconnecting(val host: HostEndpoint, val attempt: Int) : SessionState
    data class PairingRequired(val host: HostEndpoint, val reason: String) : SessionState
}

interface VibratorSink {
    fun onRumble(rumble: UdpMessage.Rumble)
    fun stopAll(rumbleSeq: Int? = null)

    /** Failsafe trip (no host UDP for 500ms): stop game haptics. Bench pulses may survive this path only. */
    fun stopAllForFailsafe() {
        stopAll()
    }
}

interface WifiLockController {
    fun acquire()
    fun release()
}

interface TrustStore {
    fun isTrusted(hostId: String): Boolean
    fun markTrusted(host: HostEndpoint)
    fun clearTrust(hostId: String)
}

interface SessionConnection : Closeable {
    suspend fun sendControl(msg: ControlMessage)
    suspend fun receiveControl(): ControlMessage?
    fun startUdp(udpPort: Int, sessionId: UInt, udpMasterSecret: ByteArray)
    suspend fun sendUdp(msg: UdpMessage)
    suspend fun receiveUdp(): UdpMessage?
}

interface SessionTransport {
    suspend fun connect(host: HostEndpoint, identity: ClientIdentity): SessionConnection
}
