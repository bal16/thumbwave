package dev.thumbwave.spike.t04

import android.content.Context
import android.net.wifi.WifiManager
import android.os.SystemClock
import android.util.Log
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.SocketTimeoutException
import java.util.Locale
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.locks.LockSupport

@RunWith(AndroidJUnit4::class)
class LatencyBenchmarkInstrumentedTest {

    @Test
    fun measureCrossDeviceLatency() {
        val args = InstrumentationRegistry.getArguments()
        val hostIp = args.getString("hostIp").orEmpty()
        assumeTrue("Pass -Pandroid.testInstrumentationRunnerArguments.hostIp=<ip>", hostIp.isNotBlank())

        val port = args.getString("port")?.toIntOrNull() ?: 47801
        val count = args.getString("count")?.toIntOrNull() ?: 500
        val rateHz = args.getString("rateHz")?.toIntOrNull() ?: 120
        val medium = args.getString("medium") ?: "unknown"

        val context = InstrumentationRegistry.getInstrumentation().targetContext.applicationContext
        val wifiManager = context.getSystemService(Context.WIFI_SERVICE) as WifiManager
        val wifiLock = wifiManager.createWifiLock(
            WifiManager.WIFI_MODE_FULL_LOW_LATENCY,
            "thumbwave:t04-latency",
        )
        wifiLock.setReferenceCounted(false)
        wifiLock.acquire()

        try {
            val hostAddr = InetAddress.getByName(hostIp)
            val rttHalfUs = ArrayList<Double>(count)
            val hostUinputUs = ArrayList<Double>(count)
            val seen = BooleanArray(count)

            DatagramSocket().use { sock ->
                sock.soTimeout = 500
                val baseNs = SystemClock.elapsedRealtimeNanos()
                val sendDoneAtNs = AtomicLong(0L)

                val rxThread = Thread {
                    val buf = ByteArray(64)
                    val pkt = DatagramPacket(buf, buf.size)
                    var received = 0
                    while (received < count) {
                        pkt.setLength(buf.size)
                        try {
                            sock.receive(pkt)
                        } catch (_: SocketTimeoutException) {
                            val doneAt = sendDoneAtNs.get()
                            if (doneAt > 0L && SystemClock.elapsedRealtimeNanos() - doneAt >= 500_000_000L) {
                                break
                            }
                            continue
                        } catch (_: Exception) {
                            break
                        }
                        val rxNs = SystemClock.elapsedRealtimeNanos() - baseNs
                        val echo = LatencyPacketCodec.decodeEcho(buf, pkt.length) ?: continue
                        val idx = echo.seq.toInt()
                        if (idx !in 0 until count || seen[idx]) continue
                        seen[idx] = true
                        received++
                        val rttNs = (rxNs - echo.clientTxNs).coerceAtLeast(0L)
                        rttHalfUs.add(rttNs / 2_000.0)
                        hostUinputUs.add(echo.hostUinputNs / 1_000.0)
                    }
                }.apply { start() }

                val periodNs = 1_000_000_000L / rateHz.toLong()
                var nextSendNs = SystemClock.elapsedRealtimeNanos()
                for (i in 0 until count) {
                    val now = SystemClock.elapsedRealtimeNanos()
                    if (nextSendNs > now) {
                        LockSupport.parkNanos(nextSendNs - now)
                    }
                    val txRelNs = SystemClock.elapsedRealtimeNanos() - baseNs
                    val btn = i and 1
                    val lx = ((i * 257) - 32768).coerceIn(-32768, 32767).toShort()
                    val payload = LatencyPacketCodec.encodeRequest(i.toUInt(), txRelNs, btn, lx)
                    sock.send(DatagramPacket(payload, payload.size, hostAddr, port))
                    nextSendNs += periodNs
                }
                sendDoneAtNs.set(SystemClock.elapsedRealtimeNanos())

                rxThread.join(3_000L)
                if (rxThread.isAlive) {
                    sock.close()
                    rxThread.join(1_000L)
                }
            }

            val report = LatencyStats.compute(count, rttHalfUs, hostUinputUs)
            val prdTargetStatus = if (report.rttHalfUs.p95 <= 30_000.0) "PASS" else "EXCEEDED"
            val summary = String.format(
                Locale.US,
                "MEDIUM=%s host=%s:%d sent=%d recv=%d loss=%.2f%% " +
                    "rtt_half_ms(p50=%.3f p95=%.3f p99=%.3f max=%.3f) " +
                    "host_uinput_us(p50=%.1f p95=%.1f p99=%.1f max=%.1f) prd_p95_30ms=%s",
                medium,
                hostIp,
                port,
                report.sent,
                report.received,
                report.lossPct,
                report.rttHalfUs.p50 / 1000.0,
                report.rttHalfUs.p95 / 1000.0,
                report.rttHalfUs.p99 / 1000.0,
                report.rttHalfUs.max / 1000.0,
                report.hostUinputUs.p50,
                report.hostUinputUs.p95,
                report.hostUinputUs.p99,
                report.hostUinputUs.max,
                prdTargetStatus,
            )
            Log.i("T04", summary)

            assertTrue("Expected echoes from host ($summary)", report.received > 0)
        } finally {
            if (wifiLock.isHeld) {
                wifiLock.release()
            }
        }
    }
}
