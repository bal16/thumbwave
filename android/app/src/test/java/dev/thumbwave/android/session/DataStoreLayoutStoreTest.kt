package dev.thumbwave.android.session

import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import androidx.datastore.preferences.core.edit
import dev.thumbwave.android.input.ControlGroup
import dev.thumbwave.android.input.GroupLayoutOverride
import dev.thumbwave.android.input.LayoutOverrides
import java.io.File
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class DataStoreLayoutStoreTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private fun openStore(file: File): Pair<DataStoreLayoutStore, CoroutineScope> {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val ds = PreferenceDataStoreFactory.create(scope = scope) { file }
        return DataStoreLayoutStore(ds, scope) to scope
    }

    @Test
    fun defaultsToEmptyAndUsesDefaultFallbackProfileId() = runTest {
        val file = File(tempFolder.newFolder(), "layout.preferences_pb")
        val (store, scope) = openStore(file)
        store.initialize()

        assertTrue(store.forProfile(null).isEmpty)
        assertTrue(store.forProfile("").isEmpty)
        assertTrue(store.forProfile("dualsense").isEmpty)
        scope.coroutineContext[Job]!!.cancelAndJoin()
    }

    @Test
    fun persistsPerProfileOverridesAcrossRestartAndIsolatesProfiles() = runTest {
        val file = File(tempFolder.newFolder(), "layout.preferences_pb")
        val (store1, scope1) = openStore(file)
        store1.initialize()

        val edenOverrides = LayoutOverrides.DEFAULT
            .withGroup(ControlGroup.LEFT_STICK, GroupLayoutOverride(dx = 0.1f, dy = -0.05f, scale = 1.25f))
            .withGroup(ControlGroup.TOUCHPAD, GroupLayoutOverride(dx = 0f, dy = 0.04f, scale = 0.85f))
        val defaultOverrides = LayoutOverrides.DEFAULT
            .withGroup(ControlGroup.DPAD, GroupLayoutOverride(dx = -0.04f, dy = 0.02f, scale = 0.9f))

        store1.save("eden-motion", edenOverrides)
        store1.save(null, defaultOverrides)
        store1.awaitPendingWrites()
        scope1.coroutineContext[Job]!!.cancelAndJoin()

        val (store2, scope2) = openStore(file)
        store2.initialize()

        assertEquals(edenOverrides, store2.forProfile("eden-motion"))
        assertEquals(defaultOverrides, store2.forProfile(null))
        assertEquals(defaultOverrides, store2.forProfile("  "))
        assertTrue(store2.forProfile("cemu-motion").isEmpty)

        store2.reset("eden-motion")
        store2.awaitPendingWrites()
        assertTrue(store2.forProfile("eden-motion").isEmpty)
        assertEquals(defaultOverrides, store2.forProfile(null))
        scope2.coroutineContext[Job]!!.cancelAndJoin()
    }

    @Test
    fun ignoresCorruptJsonAndUnknownGroupsAndClampsValues() = runTest {
        val file = File(tempFolder.newFolder(), "layout.preferences_pb")
        val scope1 = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val ds1 = PreferenceDataStoreFactory.create(scope = scope1) { file }
        ds1.edit { prefs ->
            prefs[DataStoreLayoutStore.KEY_PROFILE_LAYOUTS_JSON] =
                """{"p1":{"LEFT_STICK":{"dx":5.0,"dy":-2.0,"scale":3.0},"UNKNOWN_GROUP":{"dx":0.1,"dy":0.1,"scale":1.0}}}"""
        }
        scope1.coroutineContext[Job]!!.cancelAndJoin()

        val (store, scope2) = openStore(file)
        store.initialize()
        val loaded = store.forProfile("p1")
        assertEquals(1, loaded.groups.size)
        assertEquals(
            GroupLayoutOverride(dx = 1f, dy = -1f, scale = GroupLayoutOverride.MAX_SCALE),
            loaded[ControlGroup.LEFT_STICK],
        )
        scope2.coroutineContext[Job]!!.cancelAndJoin()

        val corruptFile = File(tempFolder.newFolder(), "corrupt.preferences_pb")
        val scope3 = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val ds3 = PreferenceDataStoreFactory.create(scope = scope3) { corruptFile }
        ds3.edit { prefs ->
            prefs[DataStoreLayoutStore.KEY_PROFILE_LAYOUTS_JSON] = "{not-valid-json"
        }
        scope3.coroutineContext[Job]!!.cancelAndJoin()

        val (corruptStore, scope4) = openStore(corruptFile)
        corruptStore.initialize()
        assertTrue(corruptStore.overridesByProfile.value.isEmpty())
        scope4.coroutineContext[Job]!!.cancelAndJoin()
    }

    @Test
    fun inMemorySaveBeforeInitializeIsNotOverwrittenByInitialize() = runTest {
        val file = File(tempFolder.newFolder(), "layout.preferences_pb")
        val (store, scope) = openStore(file)
        val early = LayoutOverrides.DEFAULT.withGroup(
            ControlGroup.FACE_CLUSTER,
            GroupLayoutOverride(dx = 0.05f, dy = 0.05f, scale = 1.15f),
        )
        store.save("dualsense", early)
        store.initialize()
        assertEquals(early, store.forProfile("dualsense"))
        store.awaitPendingWrites()
        scope.coroutineContext[Job]!!.cancelAndJoin()
    }
}
