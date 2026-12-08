package dev.thumbwave.android.session

import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import java.io.File
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class DataStoreClientStoreTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private fun openStore(file: File): Pair<DataStoreClientStore, CoroutineScope> {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val ds = PreferenceDataStoreFactory.create(scope = scope) { file }
        return DataStoreClientStore(ds, scope) to scope
    }

    @Test
    fun persistsClientPrivateKeyAndPairedHostsAcrossRestarts() = runTest {
        val file = File(tempFolder.newFolder(), "thumbwave_client.preferences_pb")
        val pubKey = ByteArray(32) { (it + 7).toByte() }
        val host = HostEndpoint(
            hostId = PairingUriParser.fingerprintFor(pubKey),
            hostName = "Gaming Rig",
            addresses = listOf(HostAddress("192.168.1.20", 47800), HostAddress("192.168.42.10", 47800)),
            hostStaticPub = pubKey,
        )

        val (store1, scope1) = openStore(file)
        val privKey1 = store1.loadOrCreatePrivateKey()
        assertEquals(32, privKey1.size)
        assertFalse(store1.isTrusted(host.hostId))

        store1.markTrusted(host)
        assertTrue(store1.isTrusted(host.hostId))
        assertEquals(listOf(host), store1.pairedHosts.value)
        store1.awaitPendingWrites()
        scope1.coroutineContext[Job]!!.cancelAndJoin()

        // Simulate app restart with a fresh DataStoreClientStore over the same file.
        val (store2, scope2) = openStore(file)
        store2.initialize()
        val privKey2 = store2.loadOrCreatePrivateKey()
        assertArrayEquals(privKey1, privKey2)
        assertTrue(store2.isTrusted(host.hostId))
        assertEquals(listOf(host), store2.pairedHosts.value)

        // Update addresses and revoke trust.
        val freshAddrs = listOf(HostAddress("192.168.1.99", 47800))
        store2.updateHostAddresses(host.hostId, freshAddrs)
        assertEquals(freshAddrs, store2.pairedHosts.value.single().addresses)

        store2.clearTrust(host.hostId)
        assertFalse(store2.isTrusted(host.hostId))
        assertTrue(store2.pairedHosts.value.isEmpty())
        store2.awaitPendingWrites()
        scope2.coroutineContext[Job]!!.cancelAndJoin()

        // Confirm removal persisted.
        val (store3, scope3) = openStore(file)
        store3.initialize()
        assertFalse(store3.isTrusted(host.hostId))
        assertTrue(store3.pairedHosts.value.isEmpty())
        scope3.coroutineContext[Job]!!.cancelAndJoin()
    }
}
