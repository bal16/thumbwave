package dev.thumbwave.android.session

import dev.thumbwave.android.input.ControlGroup
import dev.thumbwave.android.input.GroupLayoutOverride
import dev.thumbwave.android.input.LayoutOverrides
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

data class LayoutEditState(
    val isEditing: Boolean = false,
    val activeProfileId: String = DataStoreLayoutStore.DEFAULT_PROFILE_ID,
    val pendingHostProfileId: String? = null,
    val draftOverrides: LayoutOverrides = LayoutOverrides.DEFAULT,
    val selectedGroup: ControlGroup? = null,
)

/**
 * Pure state machine managing layout Edit Mode, draft overrides, and deferral of incoming
 * host `ProfileSync` `profile_id` changes until Edit Mode exits.
 */
class LayoutEditController {

    private val _state = MutableStateFlow(LayoutEditState())
    val state: StateFlow<LayoutEditState> = _state.asStateFlow()

    fun onHostProfileChanged(profileId: String?) {
        val normalized = DataStoreLayoutStore.normalizeProfileId(profileId)
        _state.update { current ->
            if (current.isEditing) {
                current.copy(pendingHostProfileId = normalized)
            } else {
                current.copy(activeProfileId = normalized, pendingHostProfileId = null)
            }
        }
    }

    fun enterEdit(initialOverrides: LayoutOverrides) {
        _state.update { current ->
            if (current.isEditing) {
                current
            } else {
                current.copy(
                    isEditing = true,
                    draftOverrides = initialOverrides.sanitized(),
                    selectedGroup = null,
                    pendingHostProfileId = null,
                )
            }
        }
    }

    fun selectGroup(group: ControlGroup?) {
        _state.update { current ->
            if (!current.isEditing) current else current.copy(selectedGroup = group)
        }
    }

    fun updateDraftGroup(group: ControlGroup, override: GroupLayoutOverride) {
        _state.update { current ->
            if (!current.isEditing) {
                current
            } else {
                current.copy(draftOverrides = current.draftOverrides.withGroup(group, override))
            }
        }
    }

    fun resetDraft() {
        _state.update { current ->
            if (!current.isEditing) current else current.copy(draftOverrides = LayoutOverrides.DEFAULT)
        }
    }

    fun exitEdit(save: Boolean, onSave: (profileId: String, overrides: LayoutOverrides) -> Unit) {
        var frozenProfileId: String? = null
        var frozenDraft: LayoutOverrides? = null
        _state.update { current ->
            if (!current.isEditing) {
                return@update current
            }
            if (save) {
                frozenProfileId = current.activeProfileId
                frozenDraft = current.draftOverrides.sanitized()
            }
            val nextProfileId = current.pendingHostProfileId ?: current.activeProfileId
            LayoutEditState(
                isEditing = false,
                activeProfileId = nextProfileId,
                pendingHostProfileId = null,
                draftOverrides = LayoutOverrides.DEFAULT,
                selectedGroup = null,
            )
        }
        val pid = frozenProfileId
        val draft = frozenDraft
        if (save && pid != null && draft != null) {
            onSave(pid, draft)
        }
    }
}
