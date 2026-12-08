package dev.thumbwave.android.ui.format

import dev.thumbwave.android.session.HostAddress
import org.junit.Assert.assertEquals
import org.junit.Test

class HostFormatTest {

    @Test
    fun joinsHostAndPortWithComma() {
        val text = formatAddresses(
            listOf(
                HostAddress("192.168.1.10", 47800),
                HostAddress("10.0.0.2", 47800),
            ),
        )

        assertEquals("192.168.1.10:47800, 10.0.0.2:47800", text)
    }

    @Test
    fun emptyListRendersEmptyString() {
        assertEquals("", formatAddresses(emptyList()))
    }
}
