package dev.thumbwave.spike.t03

import kotlin.math.hypot
import kotlin.math.roundToInt

data class ButtonSpec(
    val bit: Int,
    val label: String,
    val cx: Float,
    val cy: Float,
    val radius: Float,
)

data class SurfaceLayout(
    val stickCenterX: Float,
    val stickCenterY: Float,
    val stickRadius: Float,
    val buttons: List<ButtonSpec>,
)

data class ControllerSnapshot(
    val buttons: Int = 0,
    val lx: Short = 0,
    val ly: Short = 0,
    val stickNormX: Float = 0f,
    val stickNormY: Float = 0f,
    val activePointerCount: Int = 0,
)

class MultitouchTracker {

    private sealed interface Binding {
        data object Stick : Binding
        data class Button(val bit: Int) : Binding
    }

    private val bindings = LinkedHashMap<Long, Binding>()
    private var stickPointerId: Long? = null
    private var stickNormX = 0f
    private var stickNormY = 0f

    fun onPointerDown(id: Long, x: Float, y: Float, layout: SurfaceLayout): ControllerSnapshot {
        val hitButton = layout.buttons.firstOrNull { btn ->
            hypot(x - btn.cx, y - btn.cy) <= btn.radius * 1.15f
        }
        if (hitButton != null) {
            bindings[id] = Binding.Button(hitButton.bit)
            return snapshot()
        }

        if (stickPointerId == null &&
            hypot(x - layout.stickCenterX, y - layout.stickCenterY) <= layout.stickRadius * 1.4f
        ) {
            stickPointerId = id
            bindings[id] = Binding.Stick
            updateStick(x, y, layout)
        }
        return snapshot()
    }

    fun onPointerMove(id: Long, x: Float, y: Float, layout: SurfaceLayout): ControllerSnapshot {
        if (bindings[id] === Binding.Stick) {
            updateStick(x, y, layout)
        }
        return snapshot()
    }

    fun onPointerUp(id: Long): ControllerSnapshot {
        val removed = bindings.remove(id)
        if (removed === Binding.Stick || stickPointerId == id) {
            stickPointerId = null
            stickNormX = 0f
            stickNormY = 0f
        }
        return snapshot()
    }

    fun onCancel(): ControllerSnapshot {
        bindings.clear()
        stickPointerId = null
        stickNormX = 0f
        stickNormY = 0f
        return snapshot()
    }

    private fun updateStick(x: Float, y: Float, layout: SurfaceLayout) {
        if (layout.stickRadius <= 0f) {
            stickNormX = 0f
            stickNormY = 0f
            return
        }
        val dx = (x - layout.stickCenterX) / layout.stickRadius
        val dy = (y - layout.stickCenterY) / layout.stickRadius
        val mag = hypot(dx, dy)
        if (mag > 1f) {
            stickNormX = dx / mag
            stickNormY = dy / mag
        } else {
            stickNormX = dx
            stickNormY = dy
        }
    }

    private fun snapshot(): ControllerSnapshot {
        var mask = 0
        for (binding in bindings.values) {
            if (binding is Binding.Button) {
                mask = mask or (1 shl binding.bit)
            }
        }
        return ControllerSnapshot(
            buttons = mask,
            lx = (stickNormX * Short.MAX_VALUE).roundToInt().coerceIn(-32768, 32767).toShort(),
            ly = (stickNormY * Short.MAX_VALUE).roundToInt().coerceIn(-32768, 32767).toShort(),
            stickNormX = stickNormX,
            stickNormY = stickNormY,
            activePointerCount = bindings.size,
        )
    }
}
