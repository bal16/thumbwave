package dev.thumbwave.android.input

/**
 * Canonical button bitmasks matching docs/PROTOCOL.md Section 3.7.
 */
object ControllerButtons {
    const val A: UInt = 0x0001u // bit 0
    const val B: UInt = 0x0002u // bit 1
    const val X: UInt = 0x0004u // bit 2
    const val Y: UInt = 0x0008u // bit 3
    const val LB: UInt = 0x0010u // bit 4
    const val RB: UInt = 0x0020u // bit 5
    const val BACK: UInt = 0x0040u // bit 6
    const val START: UInt = 0x0080u // bit 7
    const val GUIDE: UInt = 0x0100u // bit 8
    const val L3: UInt = 0x0200u // bit 9
    const val R3: UInt = 0x0400u // bit 10
    const val DPAD_UP: UInt = 0x0800u // bit 11
    const val DPAD_DOWN: UInt = 0x1000u // bit 12
    const val DPAD_LEFT: UInt = 0x2000u // bit 13
    const val DPAD_RIGHT: UInt = 0x4000u // bit 14
    const val TOUCHPAD_CLICK: UInt = 0x8000u // bit 15
    const val SHARE: UInt = 0x10000u // bit 16
}

data class TouchpadPoint(
    val active: Boolean = false,
    val trackingId: UByte = 0u,
    val x: UShort = 0u,
    val y: UShort = 0u,
) {
    companion object {
        val INACTIVE = TouchpadPoint()
    }
}

/**
 * Immutable snapshot of controller state ready for both wire transmission and Canvas rendering.
 * Axis polarity matches Linux evdev / docs/PROTOCOL.md: -X = left, +X = right, -Y = up, +Y = down.
 */
data class ControllerSnapshot(
    val buttons: UInt = 0u,
    val lx: Short = 0,
    val ly: Short = 0,
    val rx: Short = 0,
    val ry: Short = 0,
    val lt: UByte = 0u,
    val rt: UByte = 0u,
    val leftStickNormX: Float = 0f,
    val leftStickNormY: Float = 0f,
    val rightStickNormX: Float = 0f,
    val rightStickNormY: Float = 0f,
    val activePointerCount: Int = 0,
    val touch0: TouchpadPoint = TouchpadPoint.INACTIVE,
    val touch1: TouchpadPoint = TouchpadPoint.INACTIVE,
) {
    companion object {
        val NEUTRAL = ControllerSnapshot()
    }
}

fun ControllerSnapshot.isPressed(bit: UInt): Boolean = (buttons and bit) != 0u

val ControllerSnapshot.leftStickActive: Boolean
    get() = lx != 0.toShort() || ly != 0.toShort()

val ControllerSnapshot.rightStickActive: Boolean
    get() = rx != 0.toShort() || ry != 0.toShort()

val ControllerSnapshot.ltPressed: Boolean get() = lt.toInt() > 0

val ControllerSnapshot.rtPressed: Boolean get() = rt.toInt() > 0
