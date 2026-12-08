package dev.thumbwave.android.net

class ReplayWindow {
    private var initialized = false
    private var maxCounter: ULong = 0UL
    private var bitmapLo: ULong = 0UL
    private var bitmapHi: ULong = 0UL

    fun check(counter: ULong): Boolean {
        if (!initialized) return true
        if (counter > maxCounter) return true
        val diff = maxCounter - counter
        if (diff >= WINDOW_SIZE.toULong()) return false
        val d = diff.toInt()
        return if (d < 64) {
            (bitmapLo and (1UL shl d)) == 0UL
        } else {
            (bitmapHi and (1UL shl (d - 64))) == 0UL
        }
    }

    fun accept(counter: ULong): Boolean {
        if (!check(counter)) return false
        if (!initialized) {
            initialized = true
            maxCounter = counter
            bitmapLo = 1UL
            bitmapHi = 0UL
            return true
        }
        if (counter > maxCounter) {
            val shift = counter - maxCounter
            when {
                shift >= WINDOW_SIZE.toULong() -> {
                    bitmapLo = 1UL
                    bitmapHi = 0UL
                }
                shift >= 64UL -> {
                    bitmapHi = bitmapLo shl (shift.toInt() - 64)
                    bitmapLo = 1UL
                }
                else -> {
                    val s = shift.toInt()
                    bitmapHi = (bitmapHi shl s) or (bitmapLo shr (64 - s))
                    bitmapLo = (bitmapLo shl s) or 1UL
                }
            }
            maxCounter = counter
            return true
        }
        val d = (maxCounter - counter).toInt()
        if (d < 64) {
            bitmapLo = bitmapLo or (1UL shl d)
        } else {
            bitmapHi = bitmapHi or (1UL shl (d - 64))
        }
        return true
    }

    companion object {
        const val WINDOW_SIZE = 128
    }
}
