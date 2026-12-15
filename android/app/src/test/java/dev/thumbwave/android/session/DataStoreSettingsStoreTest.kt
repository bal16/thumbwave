package dev.thumbwave.android.session

import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import androidx.datastore.preferences.core.edit
import dev.thumbwave.android.haptics.RumbleStrategy
import dev.thumbwave.android.motion.MotionActivationMode
import java.io.File
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class DataStoreSettingsStoreTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private fun openStore(file: File): Pair<DataStoreSettingsStore, CoroutineScope> {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val ds = PreferenceDataStoreFactory.create(scope = scope) { file }
        return DataStoreSettingsStore(ds, scope) to scope
    }

    @Test
    fun defaultsToEnabledSplitByCharacterAndFullIntensity() = runTest {
        val file = File(tempFolder.newFolder(), "settings.preferences_pb")
        val (store, scope) = openStore(file)
        store.initialize()

        assertEquals(
            HapticSettings(
                uiHapticsEnabled = true,
                gameHapticsEnabled = true,
                rumbleIntensity = 1.0f,
                rumbleStrategy = RumbleStrategy.SPLIT_BY_CHARACTER,
            ),
            store.settings.value,
        )
        scope.coroutineContext[Job]!!.cancelAndJoin()
    }

    @Test
    fun persistsUpdatedSettingsAcrossSimulatedRestart() = runTest {
        val file = File(tempFolder.newFolder(), "settings.preferences_pb")
        val (store1, scope1) = openStore(file)
        store1.initialize()

        store1.update {
            it.copy(
                uiHapticsEnabled = false,
                gameHapticsEnabled = false,
                rumbleIntensity = 0.45f,
                rumbleStrategy = RumbleStrategy.COMBINED,
            )
        }
        store1.awaitPendingWrites()
        scope1.coroutineContext[Job]!!.cancelAndJoin()

        val (store2, scope2) = openStore(file)
        store2.initialize()
        assertEquals(
            HapticSettings(
                uiHapticsEnabled = false,
                gameHapticsEnabled = false,
                rumbleIntensity = 0.45f,
                rumbleStrategy = RumbleStrategy.COMBINED,
            ),
            store2.settings.value,
        )
        scope2.coroutineContext[Job]!!.cancelAndJoin()
    }

    @Test
    fun sanitizesInvalidIntensityAndUnknownStrategyString() = runTest {
        val file = File(tempFolder.newFolder(), "settings.preferences_pb")
        val scope1 = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val ds1 = PreferenceDataStoreFactory.create(scope = scope1) { file }
        ds1.edit { prefs ->
            prefs[DataStoreSettingsStore.KEY_RUMBLE_INTENSITY] = 2.5f
            prefs[DataStoreSettingsStore.KEY_RUMBLE_STRATEGY] = "UNKNOWN_STRATEGY"
        }
        scope1.coroutineContext[Job]!!.cancelAndJoin()

        val (store, scope2) = openStore(file)
        store.initialize()
        assertEquals(1.0f, store.settings.value.rumbleIntensity, 0.0001f)
        assertEquals(RumbleStrategy.SPLIT_BY_CHARACTER, store.settings.value.rumbleStrategy)

        store.update { it.copy(rumbleIntensity = Float.NaN) }
        assertEquals(0.0f, store.settings.value.rumbleIntensity, 0.0001f)

        store.update { it.copy(rumbleIntensity = -0.3f) }
        assertEquals(0.0f, store.settings.value.rumbleIntensity, 0.0001f)
        store.awaitPendingWrites()
        scope2.coroutineContext[Job]!!.cancelAndJoin()
    }

    @Test
    fun rapidSequentialUpdatesPersistFinalState() = runTest {
        val file = File(tempFolder.newFolder(), "settings.preferences_pb")
        val (store1, scope1) = openStore(file)
        store1.initialize()

        for (i in 1..20) {
            store1.update {
                it.copy(
                    rumbleIntensity = i / 20f,
                    rumbleStrategy = if (i % 2 == 0) RumbleStrategy.DOMINANT else RumbleStrategy.COMBINED,
                )
            }
        }
        store1.awaitPendingWrites()
        scope1.coroutineContext[Job]!!.cancelAndJoin()

        val (store2, scope2) = openStore(file)
        store2.initialize()
        assertEquals(1.0f, store2.settings.value.rumbleIntensity, 0.0001f)
        assertEquals(RumbleStrategy.DOMINANT, store2.settings.value.rumbleStrategy)
        scope2.coroutineContext[Job]!!.cancelAndJoin()
    }

    @Test
    fun persistsMotionSettingsAndGyroBiasAcrossRestartAndSanitizesBounds() = runTest {
        val file = File(tempFolder.newFolder(), "motion_settings.preferences_pb")
        val (store1, scope1) = openStore(file)
        store1.initialize()

        store1.update {
            it.copy(
                motionActivationMode = MotionActivationMode.HOLD_LT,
                motionSensitivity = 1.75f,
                gyroBiasX = 0.012f,
                gyroBiasY = -0.008f,
                gyroBiasZ = 0.003f,
            )
        }
        store1.awaitPendingWrites()
        scope1.coroutineContext[Job]!!.cancelAndJoin()

        val (store2, scope2) = openStore(file)
        store2.initialize()
        assertEquals(MotionActivationMode.HOLD_LT, store2.settings.value.motionActivationMode)
        assertEquals(1.75f, store2.settings.value.motionSensitivity, 1e-5f)
        assertEquals(0.012f, store2.settings.value.gyroBiasX, 1e-5f)
        assertEquals(-0.008f, store2.settings.value.gyroBiasY, 1e-5f)
        assertEquals(0.003f, store2.settings.value.gyroBiasZ, 1e-5f)

        store2.update {
            it.copy(
                motionSensitivity = Float.NaN,
                gyroBiasX = Float.POSITIVE_INFINITY,
            )
        }
        assertEquals(1.0f, store2.settings.value.motionSensitivity, 1e-5f)
        assertEquals(0.0f, store2.settings.value.gyroBiasX, 1e-5f)
        store2.awaitPendingWrites()
        scope2.coroutineContext[Job]!!.cancelAndJoin()
    }

    @Test
    fun adaptiveTriggerHapticsDefaultsToFalseAndPersistsAcrossRestart() = runTest {
        val file = File(tempFolder.newFolder(), "adaptive_trigger.preferences_pb")
        val (store1, scope1) = openStore(file)
        store1.initialize()
        assertEquals(false, store1.settings.value.adaptiveTriggerHapticsEnabled)

        store1.update { it.copy(adaptiveTriggerHapticsEnabled = true) }
        store1.awaitPendingWrites()
        scope1.coroutineContext[Job]!!.cancelAndJoin()

        val (store2, scope2) = openStore(file)
        store2.initialize()
        assertEquals(true, store2.settings.value.adaptiveTriggerHapticsEnabled)
        scope2.coroutineContext[Job]!!.cancelAndJoin()
    }

    @Test
    fun sessionInFlightAtStartupCountsAsCrashedSession() = runTest {
        val file = File(tempFolder.newFolder(), "settings.preferences_pb")
        val (store1, scope1) = openStore(file)
        store1.initialize()
        store1.markSessionStarted()
        assertEquals(true, store1.sessionStats.value.sessionInFlight)
        store1.awaitPendingWrites()
        scope1.coroutineContext[Job]!!.cancelAndJoin()

        val (store2, scope2) = openStore(file)
        store2.initialize()
        assertEquals(
            SessionStats(sessionsStarted = 1, crashedSessions = 1),
            store2.sessionStats.value,
        )
        scope2.coroutineContext[Job]!!.cancelAndJoin()
    }

    @Test
    fun cleanDisconnectPreventsCrashCountAndUnexpectedDropCountsOnce() = runTest {
        val file = File(tempFolder.newFolder(), "settings.preferences_pb")
        val (store1, scope1) = openStore(file)
        store1.initialize()

        store1.markSessionStarted()
        store1.markCleanDisconnect()
        // Second clean call without an in-flight session is a no-op.
        store1.markCleanDisconnect()
        assertEquals(1, store1.sessionStats.value.cleanDisconnects)

        store1.markSessionStarted()
        store1.recordUnexpectedDrop()
        store1.recordUnexpectedDrop()
        assertEquals(
            SessionStats(sessionsStarted = 2, cleanDisconnects = 1, unexpectedDrops = 1),
            store1.sessionStats.value,
        )
        store1.awaitPendingWrites()
        scope1.coroutineContext[Job]!!.cancelAndJoin()

        val (store2, scope2) = openStore(file)
        store2.initialize()
        assertEquals(0, store2.sessionStats.value.crashedSessions)
        scope2.coroutineContext[Job]!!.cancelAndJoin()
    }

    @Test
    fun resetSessionStatsZeroesCountersButPreservesInFlight() = runTest {
        val file = File(tempFolder.newFolder(), "settings.preferences_pb")
        val (store1, scope1) = openStore(file)
        store1.initialize()
        store1.markSessionStarted()
        store1.resetSessionStats()
        assertEquals(SessionStats(sessionInFlight = true), store1.sessionStats.value)

        store1.markCleanDisconnect()
        assertEquals(SessionStats(cleanDisconnects = 1), store1.sessionStats.value)
        store1.awaitPendingWrites()
        scope1.coroutineContext[Job]!!.cancelAndJoin()

        val (store2, scope2) = openStore(file)
        store2.initialize()
        assertEquals(SessionStats(cleanDisconnects = 1), store2.sessionStats.value)
        scope2.coroutineContext[Job]!!.cancelAndJoin()
    }

    @Test
    fun sessionStartedBeforeInitializeStillRecordsRecoveredCrash() = runTest {
        val file = File(tempFolder.newFolder(), "settings.preferences_pb")
        val scope1 = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val ds1 = PreferenceDataStoreFactory.create(scope = scope1) { file }
        ds1.edit { prefs ->
            prefs[DataStoreSettingsStore.KEY_SESSIONS_STARTED] = 0
            prefs[DataStoreSettingsStore.KEY_SESSION_IN_FLIGHT] = true
        }
        scope1.coroutineContext[Job]!!.cancelAndJoin()

        val (store, scope2) = openStore(file)
        // Session starts before initialize() finishes loading: the recovered
        // crash from the previous launch must still be recorded and persisted.
        store.markSessionStarted()
        store.initialize()
        assertEquals(1, store.sessionStats.value.crashedSessions)
        // End this process's session cleanly so the simulated restart does
        // not count a second crash for the still in-flight session.
        store.markCleanDisconnect()
        store.awaitPendingWrites()
        scope2.coroutineContext[Job]!!.cancelAndJoin()

        val (store2, scope3) = openStore(file)
        store2.initialize()
        assertEquals(1, store2.sessionStats.value.crashedSessions)
        scope3.coroutineContext[Job]!!.cancelAndJoin()
    }
}
