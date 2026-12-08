package dev.thumbwave.android.net

import dev.thumbwave.android.session.ClientIdentity
import dev.thumbwave.android.session.HostAddress
import dev.thumbwave.android.session.HostEndpoint
import dev.thumbwave.android.session.SessionConnection
import dev.thumbwave.android.session.SessionTransport
import java.io.EOFException
import java.io.IOException
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.Socket
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

class NetSessionTransport(
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
    private val connectTimeoutMs: Int = DEFAULT_CONNECT_TIMEOUT_MS,
) : SessionTransport {

    override suspend fun connect(host: HostEndpoint, identity: ClientIdentity): SessionConnection =
        withContext(ioDispatcher) {
            if (host.addresses.isEmpty()) {
                throw IOException("Host ${host.hostName} has no candidate addresses")
            }
            val (socket, remoteAddr) = dialFirstReachable(host.addresses)
            try {
                socket.tcpNoDelay = true
                socket.keepAlive = true
                socket.soTimeout = HANDSHAKE_TIMEOUT_MS

                val (channel, msg1) = NoiseControlChannel.startInitiator(
                    clientStaticPriv = identity.staticPriv,
                    hostStaticPub = host.hostStaticPub,
                )
                val noise = try {
                    NoiseControlChannel.writeFrame(socket.getOutputStream(), msg1)
                    val msg2 = NoiseControlChannel.readFrame(socket.getInputStream())
                    channel.completeHandshake(msg2)
                } catch (t: Throwable) {
                    runCatching { channel.close() }
                    throw t
                }

                // Clear handshake read timeout for long-lived control stream (TCP keepalive handles liveness).
                socket.soTimeout = 0
                NetSessionConnection(socket, remoteAddr, noise, ioDispatcher)
            } catch (t: Throwable) {
                runCatching { socket.close() }
                throw t
            }
        }

    private fun dialFirstReachable(addresses: List<HostAddress>): Pair<Socket, InetAddress> {
        var lastError: IOException? = null
        for (addr in addresses) {
            val socket = Socket()
            try {
                val resolved = InetAddress.getByName(addr.host)
                socket.connect(InetSocketAddress(resolved, addr.port), connectTimeoutMs)
                return socket to resolved
            } catch (e: IOException) {
                runCatching { socket.close() }
                lastError = e
            }
        }
        throw lastError ?: IOException("Failed to connect to any candidate address")
    }

    companion object {
        const val DEFAULT_CONNECT_TIMEOUT_MS = 1_000
        private const val HANDSHAKE_TIMEOUT_MS = 5_000
    }
}

private class NetSessionConnection(
    private val tcpSocket: Socket,
    private val remoteAddr: InetAddress,
    private val noise: NoiseTransport,
    private val ioDispatcher: CoroutineDispatcher,
) : SessionConnection {

    private val closed = AtomicBoolean(false)
    private val tcpWriteLock = Any()
    private val tcpReadLock = Any()
    private val udpWriteLock = Any()

    @Volatile
    private var udpSocket: DatagramSocket? = null

    @Volatile
    private var udpPort: Int = 0

    @Volatile
    private var sessionId: UInt = 0u

    @Volatile
    private var txCipher: UdpCipher? = null

    @Volatile
    private var rxCipher: UdpCipher? = null
    private val replayWindow = ReplayWindow()
    private var txCounter: ULong = 0UL

    override suspend fun sendControl(msg: ControlMessage) = withContext(ioDispatcher) {
        val frame = ControlCodec.encode(msg)
        synchronized(tcpWriteLock) {
            if (closed.get()) throw IOException("Connection closed")
            val encrypted = noise.encrypt(frame)
            NoiseControlChannel.writeFrame(tcpSocket.getOutputStream(), encrypted)
        }
    }

    override suspend fun receiveControl(): ControlMessage? = withContext(ioDispatcher) {
        while (!closed.get()) {
            val plaintext = try {
                synchronized(tcpReadLock) {
                    val ciphertext = NoiseControlChannel.readFrame(tcpSocket.getInputStream())
                    noise.decrypt(ciphertext)
                }
            } catch (_: EOFException) {
                return@withContext null
            } catch (e: IOException) {
                if (closed.get()) return@withContext null
                throw e
            }
            try {
                return@withContext ControlCodec.decode(plaintext)
            } catch (_: UnknownControlTypeException) {
                // Forward-compat: ignore unknown control message types per PROTOCOL.md Section 6.
            }
        }
        null
    }

    override fun startUdp(udpPort: Int, sessionId: UInt, udpMasterSecret: ByteArray) {
        synchronized(udpWriteLock) {
            if (closed.get()) return
            val keys = UdpCipher.deriveKeys(udpMasterSecret, noise.handshakeHash)
            this.udpPort = udpPort
            this.sessionId = sessionId
            this.txCipher = UdpCipher(keys.c2h)
            this.rxCipher = UdpCipher(keys.h2c)
            this.txCounter = 0UL
            this.udpSocket?.close()
            this.udpSocket = DatagramSocket()
        }
    }

    override suspend fun sendUdp(msg: UdpMessage) = withContext(ioDispatcher) {
        val sock = udpSocket ?: return@withContext
        val cipher = txCipher ?: return@withContext
        val sid = sessionId
        if (sid == 0u || closed.get()) return@withContext

        val plaintext = UdpCodec.encode(msg)
        val packetBytes = synchronized(udpWriteLock) {
            if (closed.get()) return@withContext
            if (txCounter == ULong.MAX_VALUE) {
                throw ProtocolException("UDP counter exhausted (reached 2^64 - 1)")
            }
            val counter = txCounter++
            cipher.seal(msg.msgType, sid, counter, plaintext)
        }
        val dp = DatagramPacket(packetBytes, packetBytes.size, remoteAddr, udpPort)
        sock.send(dp)
    }

    override suspend fun receiveUdp(): UdpMessage? = withContext(ioDispatcher) {
        val sock = udpSocket ?: return@withContext null
        val cipher = rxCipher ?: return@withContext null
        val sid = sessionId
        val buf = ByteArray(UdpCipher.MAX_DATAGRAM_SIZE)
        val dp = DatagramPacket(buf, buf.size)

        while (!closed.get()) {
            dp.length = buf.size
            try {
                sock.receive(dp)
            } catch (e: IOException) {
                if (closed.get()) return@withContext null
                throw e
            }
            val opened = try {
                cipher.open(sid, replayWindow, dp.data, dp.length)
            } catch (_: ProtocolException) {
                // Drop invalid/replayed/tampered datagrams silently per PROTOCOL.md Section 3.1.
                continue
            }
            val decoded = try {
                UdpCodec.decode(opened.header.type, opened.plaintext)
            } catch (_: ProtocolException) {
                continue
            }
            if (decoded != null) return@withContext decoded
        }
        null
    }

    override fun close() {
        if (!closed.compareAndSet(false, true)) return
        // Close sockets first to unblock any in-flight blocking I/O before acquiring locks.
        synchronized(udpWriteLock) {
            runCatching { udpSocket?.close() }
            udpSocket = null
        }
        runCatching { tcpSocket.close() }
        synchronized(tcpWriteLock) {
            synchronized(tcpReadLock) {
                runCatching { noise.close() }
            }
        }
    }
}
