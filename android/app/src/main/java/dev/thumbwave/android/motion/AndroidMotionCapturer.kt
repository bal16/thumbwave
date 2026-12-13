package dev.thumbwave.android.motion

import android.content.Context
import android.hardware.Sensor
import android.hardware.SensorEvent
import android.hardware.SensorEventListener
import android.hardware.SensorManager
import android.os.Handler
import android.os.HandlerThread
import android.os.SystemClock
import dev.thumbwave.android.net.UdpMessage
import java.util.concurrent.atomic.AtomicLong

class AndroidMotionCapturer(
    context: Context,
    private val onMotion: (UdpMessage.Motion) -> Unit,
    private val processor: MotionProcessor = MotionProcessor(),
    private val clockMs: () -> Long = { SystemClock.elapsedRealtime() },
) {
    private val sensorManager: SensorManager? =
        context.applicationContext.getSystemService(Context.SENSOR_SERVICE) as? SensorManager
    private val gyroSensor: Sensor? = sensorManager?.getDefaultSensor(Sensor.TYPE_GYROSCOPE)
    private val accelSensor: Sensor? = sensorManager?.getDefaultSensor(Sensor.TYPE_ACCELEROMETER)

    val hasGyro: Boolean = gyroSensor != null
    val hasAccel: Boolean = accelSensor != null
    val sensorsBitmask: Long = (if (hasGyro) 1L else 0L) or (if (hasAccel) 2L else 0L)
    val maxSensorHz: Int = computeMaxSensorHz(gyroSensor, accelSensor)

    private var handlerThread: HandlerThread? = null
    private var listener: SensorEventListener? = null
    private var activeTargetHz: Int = 0
    private val activeGeneration = AtomicLong(0L)

    @Volatile
    private var ltPressed: Boolean = false

    @Volatile
    private var rotation: Int = 0

    @Volatile
    private var latestAccelX: Float = 0f

    @Volatile
    private var latestAccelY: Float = 0f

    @Volatile
    private var latestAccelZ: Float = 0f

    fun updateLtPressed(pressed: Boolean) {
        ltPressed = pressed
    }

    fun updateRotation(rot: Int) {
        rotation = rot.coerceIn(0, 3)
    }

    fun updateSettings(settings: MotionSettings) {
        processor.updateSettings(settings)
    }

    fun setGyroBias(x: Float, y: Float, z: Float) {
        processor.setGyroBias(x, y, z)
    }

    fun startCalibration() {
        processor.startCalibration(clockMs())
    }

    fun cancelCalibration() {
        processor.cancelCalibration()
    }

    @Synchronized
    fun start(targetHz: Int) {
        val manager = sensorManager ?: return
        val gyro = gyroSensor ?: return
        val clampedHz = targetHz.coerceIn(MotionConfig.MIN_HZ, MotionConfig.MAX_HZ)
        if (listener != null && activeTargetHz == clampedHz) return

        stop()

        val gen = activeGeneration.incrementAndGet()
        val thread = HandlerThread("ThumbwaveMotion").apply { start() }
        val handler = Handler(thread.looper)
        val periodUs = 1_000_000 / clampedHz

        val sensorListener = object : SensorEventListener {
            override fun onSensorChanged(event: SensorEvent) {
                if (activeGeneration.get() != gen) return
                when (event.sensor.type) {
                    Sensor.TYPE_ACCELEROMETER -> {
                        if (event.values.size >= 3) {
                            val ax = event.values[0]
                            val ay = event.values[1]
                            val az = event.values[2]
                            if (ax.isFinite() && ay.isFinite() && az.isFinite()) {
                                latestAccelX = ax
                                latestAccelY = ay
                                latestAccelZ = az
                            }
                        }
                    }
                    Sensor.TYPE_GYROSCOPE -> {
                        if (event.values.size >= 3) {
                            val msg = processor.processSample(
                                tsUs = event.timestamp / 1_000L,
                                accelX = latestAccelX,
                                accelY = latestAccelY,
                                accelZ = latestAccelZ,
                                gyroX = event.values[0],
                                gyroY = event.values[1],
                                gyroZ = event.values[2],
                                rotation = rotation,
                                ltPressed = ltPressed,
                                nowMs = clockMs(),
                            )
                            if (msg != null) {
                                onMotion(msg)
                            }
                        }
                    }
                }
            }

            override fun onAccuracyChanged(sensor: Sensor?, accuracy: Int) = Unit
        }

        manager.registerListener(sensorListener, gyro, periodUs, handler)
        if (accelSensor != null) {
            manager.registerListener(sensorListener, accelSensor, periodUs, handler)
        }
        handlerThread = thread
        listener = sensorListener
        activeTargetHz = clampedHz
    }

    @Synchronized
    fun stop() {
        activeGeneration.incrementAndGet()
        val currentListener = listener
        if (currentListener != null) {
            sensorManager?.unregisterListener(currentListener)
            listener = null
        }
        handlerThread?.quitSafely()
        handlerThread = null
        activeTargetHz = 0
    }

    companion object {
        private fun computeMaxSensorHz(gyro: Sensor?, accel: Sensor?): Int {
            val delays = listOfNotNull(gyro?.minDelay, accel?.minDelay).filter { it > 0 }
            if (gyro == null && accel == null) return 0
            if (delays.isEmpty()) return MotionConfig.DEFAULT_HZ
            val maxMinDelayUs = delays.max()
            return (1_000_000 / maxMinDelayUs).coerceIn(MotionConfig.MIN_HZ, MotionConfig.MAX_HZ)
        }
    }
}
