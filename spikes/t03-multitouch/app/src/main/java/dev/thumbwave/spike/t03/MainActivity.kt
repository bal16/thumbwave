package dev.thumbwave.spike.t03

import android.content.Context
import android.os.Build
import android.os.Bundle
import android.os.SystemClock
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager
import android.util.Log
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.systemGestureExclusion
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.unit.dp
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong

class MainActivity : ComponentActivity() {

    private val tracker = MultitouchTracker()
    private val seqCounter = AtomicInteger(0)
    private val lastVibrateMs = AtomicLong(0L)
    private val lastButtons = AtomicInteger(0)
    private val vibrateOnNextEcho = AtomicBoolean(false)
    private val isForeground = AtomicBoolean(false)

    private var hostIp by mutableStateOf("192.168.1.100")
    private var connected by mutableStateOf(false)
    private var snapshot by mutableStateOf(ControllerSnapshot())
    private var txCount by mutableLongStateOf(0L)
    private var rxCount by mutableLongStateOf(0L)
    private var lastHostUinputUs by mutableLongStateOf(0L)
    private var statusText by mutableStateOf("Idle")

    @Volatile private var socket: DatagramSocket? = null
    @Volatile private var targetAddr: InetAddress? = null
    @Volatile private var txExecutor: ExecutorService? = null
    @Volatile private var rxThread: Thread? = null

    private val vibrator: Vibrator by lazy {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            val vm = getSystemService(Context.VIBRATOR_MANAGER_SERVICE) as VibratorManager
            vm.defaultVibrator
        } else {
            @Suppress("DEPRECATION")
            getSystemService(Context.VIBRATOR_SERVICE) as Vibrator
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            MaterialTheme {
                SpikeScreen(
                    hostIp = hostIp,
                    onHostIpChange = { hostIp = it },
                    connected = connected,
                    onToggleConnect = { if (connected) disconnect() else connect(hostIp) },
                    snapshot = snapshot,
                    txCount = txCount,
                    rxCount = rxCount,
                    lastHostUinputUs = lastHostUinputUs,
                    statusText = statusText,
                    tracker = tracker,
                    onSnapshotChanged = { next ->
                        snapshot = next
                        sendInput(next)
                    },
                )
            }
        }
    }

    override fun onResume() {
        super.onResume()
        isForeground.set(true)
    }

    override fun onPause() {
        super.onPause()
        isForeground.set(false)
        vibrateOnNextEcho.set(false)
        vibrator.cancel()
        val neutral = tracker.onCancel()
        snapshot = neutral
        sendInput(neutral)
    }

    override fun onDestroy() {
        disconnect()
        super.onDestroy()
    }

    private fun connect(ip: String) {
        disconnect()
        val exec = Executors.newSingleThreadExecutor()
        txExecutor = exec
        exec.execute {
            try {
                val addr = InetAddress.getByName(ip.trim())
                if (txExecutor !== exec || Thread.currentThread().isInterrupted) return@execute
                val sock = DatagramSocket()
                if (txExecutor !== exec || Thread.currentThread().isInterrupted) {
                    sock.close()
                    return@execute
                }
                targetAddr = addr
                socket = sock
                connected = true
                statusText = "UDP -> $ip:47801"

                val rx = Thread {
                    val buf = ByteArray(64)
                    val pkt = DatagramPacket(buf, buf.size)
                    while (!sock.isClosed) {
                        try {
                            sock.receive(pkt)
                            val echo = UdpSpikeCodec.decodeEcho(buf, pkt.length) ?: continue
                            rxCount += 1L
                            lastHostUinputUs = echo.hostUinputNs / 1000L
                            if (vibrateOnNextEcho.compareAndSet(true, false)) {
                                vibrateOnHostPacket()
                            }
                        } catch (_: Exception) {
                            if (sock.isClosed) break
                        }
                    }
                }.apply {
                    isDaemon = true
                    start()
                }
                rxThread = rx
            } catch (e: Exception) {
                statusText = "Err: ${e.message}"
                connected = false
            }
        }
    }

    private fun disconnect() {
        connected = false
        vibrateOnNextEcho.set(false)
        socket?.close()
        socket = null
        targetAddr = null
        rxThread?.interrupt()
        rxThread = null
        txExecutor?.shutdownNow()
        txExecutor = null
        vibrator.cancel()
        statusText = "Idle"
    }

    private fun sendInput(state: ControllerSnapshot) {
        val prevButtons = lastButtons.getAndSet(state.buttons)
        if ((state.buttons and prevButtons.inv()) != 0) {
            vibrateOnNextEcho.set(true)
        }
        Log.d(TAG, "state ptr=${state.activePointerCount} btn=0x${state.buttons.toString(16)} lx=${state.lx} ly=${state.ly}")
        val sock = socket ?: return
        val addr = targetAddr ?: return
        val exec = txExecutor ?: return
        val payload = UdpSpikeCodec.encodeInput(
            seq = seqCounter.incrementAndGet().toUInt(),
            clientTxNs = SystemClock.elapsedRealtimeNanos(),
            btnMask = state.buttons,
            lx = state.lx,
        )
        exec.execute {
            try {
                sock.send(DatagramPacket(payload, payload.size, addr, HOST_UDP_PORT))
                txCount += 1L
            } catch (_: Exception) {
                // Throwaway spike: ignore transient send errors.
            }
        }
    }

    private fun vibrateOnHostPacket() {
        if (!isForeground.get()) return
        val now = SystemClock.elapsedRealtime()
        val prev = lastVibrateMs.get()
        if (now - prev < VIBRATE_COOLDOWN_MS) return
        if (!lastVibrateMs.compareAndSet(prev, now)) return
        vibrator.vibrate(VibrationEffect.createOneShot(30L, VibrationEffect.DEFAULT_AMPLITUDE))
        Log.d(TAG, "vibrated on host UDP echo")
    }

    companion object {
        private const val TAG = "T03"
        private const val HOST_UDP_PORT = 47801
        private const val VIBRATE_COOLDOWN_MS = 60L
    }
}

@Composable
private fun SpikeScreen(
    hostIp: String,
    onHostIpChange: (String) -> Unit,
    connected: Boolean,
    onToggleConnect: () -> Unit,
    snapshot: ControllerSnapshot,
    txCount: Long,
    rxCount: Long,
    lastHostUinputUs: Long,
    statusText: String,
    tracker: MultitouchTracker,
    onSnapshotChanged: (ControllerSnapshot) -> Unit,
) {
    var layout by rememberSurfaceLayout()
    val latestLayout by rememberUpdatedState(layout)
    val latestSnapshot by rememberUpdatedState(snapshot)
    val latestOnSnapshotChanged by rememberUpdatedState(onSnapshotChanged)

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(Color(0xFF101418)),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            OutlinedTextField(
                value = hostIp,
                onValueChange = onHostIpChange,
                singleLine = true,
                label = { Text("Host IP") },
                modifier = Modifier.weight(1f),
            )
            Button(onClick = onToggleConnect) {
                Text(if (connected) "Stop" else "Start")
            }
            Text(
                text = "$statusText | ptr=${snapshot.activePointerCount} btn=0x${snapshot.buttons.toString(16)} lx=${snapshot.lx} tx=$txCount rx=$rxCount host=${lastHostUinputUs}us",
                color = Color(0xFFE0E6ED),
                style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.weight(2f),
            )
        }

        Canvas(
            modifier = Modifier
                .fillMaxSize()
                .systemGestureExclusion()
                .onSizeChanged { size ->
                    layout = buildLayout(size.width.toFloat(), size.height.toFloat())
                }
                .pointerInput(Unit) {
                    try {
                        awaitPointerEventScope {
                            while (true) {
                                val event = awaitPointerEvent()
                                val currentLayout = latestLayout
                                val prevSnapshot = latestSnapshot
                                val next = if (event.type == PointerEventType.Exit || event.changes.none { it.pressed }) {
                                    for (change in event.changes) change.consume()
                                    tracker.onCancel()
                                } else {
                                    var latest = prevSnapshot
                                    for (change in event.changes) {
                                        val id = change.id.value
                                        latest = when {
                                            change.pressed && !change.previousPressed ->
                                                tracker.onPointerDown(id, change.position.x, change.position.y, currentLayout)
                                            !change.pressed && change.previousPressed ->
                                                tracker.onPointerUp(id)
                                            change.pressed ->
                                                tracker.onPointerMove(id, change.position.x, change.position.y, currentLayout)
                                            else -> latest
                                        }
                                        change.consume()
                                    }
                                    latest
                                }
                                if (next != prevSnapshot) {
                                    latestOnSnapshotChanged(next)
                                }
                            }
                        }
                    } finally {
                        val neutral = tracker.onCancel()
                        if (neutral != latestSnapshot) {
                            latestOnSnapshotChanged(neutral)
                        }
                    }
                },
        ) {
            val currentLayout = layout
            // Left analog stick base & knob.
            val stickCenter = Offset(currentLayout.stickCenterX, currentLayout.stickCenterY)
            drawCircle(
                color = Color(0xFF2B3540),
                radius = currentLayout.stickRadius,
                center = stickCenter,
            )
            drawCircle(
                color = Color(0xFF64B5F6),
                radius = currentLayout.stickRadius,
                center = stickCenter,
                style = Stroke(width = 4f),
            )
            val knobOffset = Offset(
                x = currentLayout.stickCenterX + snapshot.stickNormX * currentLayout.stickRadius * 0.7f,
                y = currentLayout.stickCenterY + snapshot.stickNormY * currentLayout.stickRadius * 0.7f,
            )
            drawCircle(
                color = if (snapshot.lx != 0.toShort() || snapshot.ly != 0.toShort()) Color(0xFF29B6F6) else Color(0xFF90A4AE),
                radius = currentLayout.stickRadius * 0.4f,
                center = knobOffset,
            )

            // Face buttons A / B / X / Y.
            val labelPaint = android.graphics.Paint().apply {
                color = android.graphics.Color.WHITE
                textAlign = android.graphics.Paint.Align.CENTER
                textSize = 42f
                isAntiAlias = true
            }
            for (btn in currentLayout.buttons) {
                val pressed = (snapshot.buttons and (1 shl btn.bit)) != 0
                val center = Offset(btn.cx, btn.cy)
                drawCircle(
                    color = if (pressed) Color(0xFF4CAF50) else Color(0xFF2B3540),
                    radius = btn.radius,
                    center = center,
                )
                drawCircle(
                    color = Color(0xFFCFD8DC),
                    radius = btn.radius,
                    center = center,
                    style = Stroke(width = 4f),
                )
                drawContext.canvas.nativeCanvas.drawText(btn.label, btn.cx, btn.cy + 14f, labelPaint)
            }
        }
    }
}

@Composable
private fun rememberSurfaceLayout() =
    androidx.compose.runtime.remember { mutableStateOf(buildLayout(1600f, 700f)) }

private fun buildLayout(width: Float, height: Float): SurfaceLayout {
    val stickRadius = (minOf(width, height) * 0.24f).coerceAtLeast(80f)
    val stickCx = width * 0.22f
    val stickCy = height * 0.55f

    val btnRadius = (minOf(width, height) * 0.11f).coerceAtLeast(48f)
    val clusterCx = width * 0.78f
    val clusterCy = height * 0.55f
    val spread = btnRadius * 2.1f

    return SurfaceLayout(
        stickCenterX = stickCx,
        stickCenterY = stickCy,
        stickRadius = stickRadius,
        buttons = listOf(
            ButtonSpec(bit = 0, label = "A", cx = clusterCx, cy = clusterCy + spread, radius = btnRadius),
            ButtonSpec(bit = 1, label = "B", cx = clusterCx + spread, cy = clusterCy, radius = btnRadius),
            ButtonSpec(bit = 2, label = "X", cx = clusterCx - spread, cy = clusterCy, radius = btnRadius),
            ButtonSpec(bit = 3, label = "Y", cx = clusterCx, cy = clusterCy - spread, radius = btnRadius),
        ),
    )
}
