package dev.thumbwave.android.session

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ProfileSyncCodecTest {

    @Test
    fun parseExtractsActiveProfileAndSummariesAndIgnoresUnknownFields() {
        val raw = """
            {
              "active": {
                "id": "eden-motion",
                "name": "Eden Motion",
                "mode": "generic_dsu",
                "built_in": true,
                "future_field": "ignored",
                "motion": {
                  "enabled": true,
                  "target_hz": 100,
                  "activation": "always_on",
                  "sensitivity": 1.25,
                  "deadzone": 0.02
                }
              },
              "profiles": [
                {"id": "default-generic", "name": "Default Generic", "mode": "generic", "built_in": true},
                {"id": "eden-motion", "name": "Eden Motion", "mode": "generic_dsu", "built_in": true}
              ]
            }
        """.trimIndent()

        val parsed = ProfileSyncCodec.parse(Json.parseToJsonElement(raw))
        assertNotNull(parsed)
        assertEquals("eden-motion", parsed!!.active.id)
        assertEquals("Eden Motion", parsed.active.name)
        assertEquals("generic_dsu", parsed.active.mode)
        assertTrue(parsed.active.builtIn)
        assertTrue(parsed.active.motion.enabled)
        assertEquals(100, parsed.active.motion.targetHz)
        assertEquals("always_on", parsed.active.motion.activation)
        assertEquals(1.25f, parsed.active.motion.sensitivity, 1e-5f)
        assertEquals(2, parsed.profiles.size)
        assertEquals("default-generic", parsed.profiles[0].id)
    }

    @Test
    fun parseRejectsMalformedOrMissingRequiredFields() {
        val missingActive = Json.parseToJsonElement("""{"profiles":[]}""")
        assertNull(ProfileSyncCodec.parse(missingActive))

        val blankId = Json.parseToJsonElement(
            """{"active":{"id":"","name":"X","mode":"generic"},"profiles":[]}""",
        )
        assertNull(ProfileSyncCodec.parse(blankId))
    }

    @Test
    fun encodeSelectBuildsSelectIdPayload() {
        val encoded = ProfileSyncCodec.encodeSelect("cemu-motion").jsonObject
        assertEquals("cemu-motion", encoded["select_id"]?.jsonPrimitive?.content)
    }
}
