package dev.thumbwave.android.ui.components

import androidx.compose.foundation.layout.Column
import androidx.compose.material3.Button
import androidx.compose.material3.Text
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import dev.thumbwave.android.session.ActiveProfile
import dev.thumbwave.android.session.ProfileSummary
import dev.thumbwave.android.session.ProfileSyncState
import dev.thumbwave.android.session.SessionStatusBanner
import dev.thumbwave.android.ui.theme.ThumbwaveTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h1400dp")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ComponentsTest {

    @get:Rule
    val composeRule = createComposeRule()

    @Test
    fun hostCard_showsTitleSubtitleBadgeAndFiresAction() {
        var clicked = false
        composeRule.setContent {
            ThumbwaveTheme {
                HostCard(
                    title = "Desk PC",
                    subtitle = "192.168.1.10:54321",
                    badge = { LanBadge() },
                    actions = {
                        Button(onClick = { clicked = true }) {
                            Text("Connect")
                        }
                    },
                )
            }
        }

        composeRule.onNodeWithText("Desk PC").assertExists()
        composeRule.onNodeWithText("192.168.1.10:54321").assertExists()
        composeRule.onNodeWithText("LAN").assertExists()
        composeRule.onNodeWithText("Connect").performClick()
        assertTrue(clicked)
    }

    @Test
    fun pairHostCard_scanButtonAndManualUriPairFlow() {
        var uri by mutableStateOf("")
        var scanned = false
        var pairedWith: String? = null
        composeRule.setContent {
            ThumbwaveTheme {
                // Controlled component: hoist the text state like ConnectScreen does.
                var current by remember { mutableStateOf(uri) }
                uri = current
                PairHostCard(
                    uri = current,
                    onUriChange = { current = it },
                    error = "token expired",
                    onScanQr = { scanned = true },
                    onPair = { pairedWith = current },
                )
            }
        }

        composeRule.onNodeWithText("Pair a Linux Host").assertExists()
        composeRule.onNodeWithText("token expired").assertExists()
        composeRule.onNodeWithText("Scan QR Code").performClick()
        assertTrue(scanned)

        // Pair stays disabled until the URI field is non-blank.
        composeRule.onNodeWithText("Pair").assertIsNotEnabled()

        composeRule.onNode(hasSetTextAction()).performTextInput("thumbwave://pair?x=1")
        composeRule.onNodeWithText("Pair").assertIsEnabled().performClick()
        assertEquals("thumbwave://pair?x=1", pairedWith)
    }

    @Test
    fun profileSelectorCard_selectingRowFiresProfileId() {
        var selectedId: String? = null
        val state = ProfileSyncState(
            active = ActiveProfile(id = "default-generic", name = "Default", mode = "generic"),
            profiles = listOf(
                ProfileSummary(id = "default-generic", name = "Default", mode = "generic"),
                ProfileSummary(id = "eden-motion", name = "Eden Motion", mode = "generic_dsu"),
            ),
        )
        composeRule.setContent {
            ThumbwaveTheme {
                ProfileSelectorCard(
                    title = "Host Profile",
                    profileState = state,
                    onSelectProfile = { selectedId = it },
                )
            }
        }

        composeRule.onNodeWithText("Eden Motion").assertExists()
        composeRule.onNode(
            hasAnyDescendant(hasText("Eden Motion")) and hasClickAction(),
            useUnmergedTree = true,
        ).performClick()
        assertEquals("eden-motion", selectedId)
    }

    @Test
    fun statusBannerCard_disconnectedShowsTestControllerAndNoDisconnect() {
        var opened = false
        var disconnected = false
        composeRule.setContent {
            ThumbwaveTheme {
                StatusBannerCard(
                    banner = SessionStatusBanner(
                        title = "Not connected",
                        message = "pick a paired Host",
                        isError = false,
                    ),
                    isActive = false,
                    showDisconnect = false,
                    onDisconnect = { disconnected = true },
                    onOpenController = { opened = true },
                )
            }
        }

        composeRule.onNodeWithText("Not connected").assertExists()
        composeRule.onNodeWithText("Test Controller").performClick()
        assertTrue(opened)
        assertTrue(!disconnected)
        composeRule.onNodeWithText("Disconnect").assertDoesNotExist()
    }

    @Test
    fun statusBannerCard_activeShowsOpenControllerAndDisconnect() {
        var opened = false
        var disconnected = false
        composeRule.setContent {
            ThumbwaveTheme {
                StatusBannerCard(
                    banner = SessionStatusBanner(
                        title = "Connected",
                        message = "Playing on Desk PC (Player 1, generic)",
                        isError = false,
                    ),
                    isActive = true,
                    showDisconnect = true,
                    onDisconnect = { disconnected = true },
                    onOpenController = { opened = true },
                )
            }
        }

        composeRule.onNodeWithText("Open Controller").performClick()
        composeRule.onNodeWithText("Disconnect").performClick()
        assertTrue(opened)
        assertTrue(disconnected)
    }

    @Test
    fun sectionHeaderAndEmptyStateAndLanBadge_renderText() {
        composeRule.setContent {
            ThumbwaveTheme {
                Column {
                    SectionHeader(title = "Paired Hosts", count = 3)
                    SectionHeader(title = "Discovered on LAN")
                    EmptyStateText(text = "Nothing here yet")
                    LanBadge(text = "USB")
                }
            }
        }

        composeRule.onNodeWithText("Paired Hosts (3)").assertExists()
        composeRule.onNodeWithText("Discovered on LAN").assertExists()
        composeRule.onNodeWithText("Nothing here yet").assertExists()
        composeRule.onNodeWithText("USB").assertExists()
    }
}
