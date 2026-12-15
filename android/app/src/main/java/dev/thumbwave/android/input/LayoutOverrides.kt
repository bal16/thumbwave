package dev.thumbwave.android.input

import kotlin.math.abs

enum class ControlGroup(val displayName: String) {
    LEFT_STICK("Left Stick"),
    RIGHT_STICK("Right Stick"),
    DPAD("D-Pad"),
    FACE_CLUSTER("Face Buttons"),
    LEFT_SHOULDERS("LT / LB"),
    RIGHT_SHOULDERS("RT / RB"),
    SYSTEM_PILLS("Back / Home / Start"),
    STICK_CLICKS("L3 / R3"),
    TOUCHPAD("Touchpad"),
}

data class GroupLayoutOverride(val dx: Float = 0f, val dy: Float = 0f, val scale: Float = 1f) {
    val isDefault: Boolean
        get() = abs(dx) < EPSILON && abs(dy) < EPSILON && abs(scale - 1f) < EPSILON

    fun sanitized(): GroupLayoutOverride {
        val cleanDx = if (dx.isFinite()) dx.coerceIn(-1f, 1f) else 0f
        val cleanDy = if (dy.isFinite()) dy.coerceIn(-1f, 1f) else 0f
        val cleanScale = if (scale.isFinite()) scale.coerceIn(MIN_SCALE, MAX_SCALE) else 1f
        return GroupLayoutOverride(dx = cleanDx, dy = cleanDy, scale = cleanScale)
    }

    companion object {
        const val MIN_SCALE = 0.7f
        const val MAX_SCALE = 1.4f
        private const val EPSILON = 0.0005f
        val DEFAULT = GroupLayoutOverride()
    }
}

data class LayoutOverrides(val groups: Map<ControlGroup, GroupLayoutOverride> = emptyMap()) {
    val isEmpty: Boolean get() = groups.isEmpty()

    operator fun get(group: ControlGroup): GroupLayoutOverride = groups[group] ?: GroupLayoutOverride.DEFAULT

    fun withGroup(group: ControlGroup, override: GroupLayoutOverride): LayoutOverrides {
        val clean = override.sanitized()
        val next = groups.toMutableMap()
        if (clean.isDefault) {
            next.remove(group)
        } else {
            next[group] = clean
        }
        return LayoutOverrides(next)
    }

    fun sanitized(): LayoutOverrides {
        if (groups.isEmpty()) return DEFAULT
        val next = LinkedHashMap<ControlGroup, GroupLayoutOverride>(groups.size)
        for ((group, value) in groups) {
            val clean = value.sanitized()
            if (!clean.isDefault) {
                next[group] = clean
            }
        }
        return if (next.isEmpty()) DEFAULT else LayoutOverrides(next)
    }

    companion object {
        val DEFAULT = LayoutOverrides()
    }
}

data class LayoutBounds(val left: Float, val top: Float, val right: Float, val bottom: Float) {
    fun contains(x: Float, y: Float): Boolean = x in left..right && y in top..bottom
}
