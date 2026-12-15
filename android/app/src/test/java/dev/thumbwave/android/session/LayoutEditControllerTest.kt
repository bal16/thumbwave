package dev.thumbwave.android.session

import dev.thumbwave.android.input.ControlGroup
import dev.thumbwave.android.input.GroupLayoutOverride
import dev.thumbwave.android.input.LayoutOverrides
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LayoutEditControllerTest {

    @Test
    fun hostProfileChangesImmediatelyOutsideEditAndDefersDuringEdit() {
        val controller = LayoutEditController()
        assertEquals(DataStoreLayoutStore.DEFAULT_PROFILE_ID, controller.state.value.activeProfileId)

        controller.onHostProfileChanged("eden-motion")
        assertEquals("eden-motion", controller.state.value.activeProfileId)

        val initialOverrides = LayoutOverrides.DEFAULT.withGroup(
            ControlGroup.LEFT_STICK,
            GroupLayoutOverride(dx = 0.05f, dy = 0f, scale = 1.1f),
        )
        controller.enterEdit(initialOverrides)
        assertTrue(controller.state.value.isEditing)
        assertEquals("eden-motion", controller.state.value.activeProfileId)

        controller.onHostProfileChanged("dualsense")
        // Deferred while editing
        assertEquals("eden-motion", controller.state.value.activeProfileId)
        assertEquals("dualsense", controller.state.value.pendingHostProfileId)

        var savedProfileId: String? = null
        var savedOverrides: LayoutOverrides? = null
        controller.exitEdit(save = false) { id, ov ->
            savedProfileId = id
            savedOverrides = ov
        }
        assertNull(savedProfileId)
        assertNull(savedOverrides)
        assertFalse(controller.state.value.isEditing)
        assertEquals("dualsense", controller.state.value.activeProfileId)
        assertNull(controller.state.value.pendingHostProfileId)
    }

    @Test
    fun savePersistsDraftToFrozenProfileIdAndDiscardDropsDraft() {
        val controller = LayoutEditController()
        controller.onHostProfileChanged("dualsense")
        controller.enterEdit(LayoutOverrides.DEFAULT)

        controller.selectGroup(ControlGroup.TOUCHPAD)
        val edited = GroupLayoutOverride(dx = 0.03f, dy = -0.02f, scale = 0.9f)
        controller.updateDraftGroup(ControlGroup.TOUCHPAD, edited)
        assertEquals(edited, controller.state.value.draftOverrides[ControlGroup.TOUCHPAD])

        controller.onHostProfileChanged("generic")

        var savedId: String? = null
        var savedOv: LayoutOverrides? = null
        controller.exitEdit(save = true) { id, ov ->
            savedId = id
            savedOv = ov
        }

        assertEquals("dualsense", savedId)
        assertEquals(edited, savedOv!![ControlGroup.TOUCHPAD])
        assertFalse(controller.state.value.isEditing)
        assertNull(controller.state.value.selectedGroup)
        assertEquals("generic", controller.state.value.activeProfileId)
    }

    @Test
    fun resetDraftClearsDraftWithoutMutatingStoreUntilSave() {
        val controller = LayoutEditController()
        val initial = LayoutOverrides.DEFAULT.withGroup(
            ControlGroup.DPAD,
            GroupLayoutOverride(dx = 0.1f, dy = 0.1f, scale = 1.2f),
        )
        controller.enterEdit(initial)
        controller.selectGroup(ControlGroup.DPAD)
        controller.resetDraft()

        assertTrue(controller.state.value.draftOverrides.isEmpty)
        assertEquals(ControlGroup.DPAD, controller.state.value.selectedGroup)
    }
}
