package dev.thumbwave.android.net

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class ReplayWindowTest {

    @Test
    fun rejectsHugeCounterGapGreaterThan32BitWithoutIntWraparound() {
        val window = ReplayWindow()
        val high = 1UL shl 40 // diff = 2^40 wraps to 0 if cast to Int before ULong guard
        assertTrue(window.accept(high))
        assertFalse(window.check(0UL))
        assertFalse(window.accept(0UL))
        // Window state remains intact for counters within [high - 127, high].
        assertTrue(window.accept(high - 1UL))
        assertFalse(window.accept(high - 1UL))
    }

    @Test
    fun allReplayVectorCasesPass() {
        val file = File("../../protocol/testdata/replay_vectors.json")
        require(file.exists()) { "Missing test vectors at ${file.absolutePath}" }
        val root = Json.parseToJsonElement(file.readText()).jsonObject
        assertEquals(ReplayWindow.WINDOW_SIZE, root.getValue("window_size").jsonPrimitive.int)

        for (caseEl in root.getValue("cases").jsonArray) {
            val caseObj = caseEl.jsonObject
            val caseName = caseObj.getValue("name").jsonPrimitive.content
            val window = ReplayWindow()

            for ((idx, stepEl) in caseObj.getValue("steps").jsonArray.withIndex()) {
                val step = stepEl.jsonObject
                val op = step.getValue("op").jsonPrimitive.content
                val counter = step.getValue("counter").jsonPrimitive.long.toULong()
                val want = step.getValue("want").jsonPrimitive.boolean

                val got = when (op) {
                    "check" -> window.check(counter)
                    "accept" -> window.accept(counter)
                    else -> error("Unknown replay op: $op")
                }
                assertEquals("case=$caseName step=$idx op=$op counter=$counter", want, got)
            }
        }
    }
}
