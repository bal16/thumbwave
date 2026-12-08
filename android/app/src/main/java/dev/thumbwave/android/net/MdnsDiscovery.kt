package dev.thumbwave.android.net

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.net.wifi.WifiManager
import android.os.Build
import androidx.annotation.RequiresApi
import dev.thumbwave.android.session.HostAddress
import java.util.Base64
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

data class DiscoveredHostTxt(
    val protocolVersion: Int,
    val hostName: String,
    val pkFingerprint: String,
)

data class DiscoveredHost(
    val serviceName: String,
    val hostName: String,
    val pkFingerprint: String,
    val addresses: List<HostAddress>,
)

object MdnsTxtParser {
    const val SERVICE_TYPE = "_thumbwave._tcp."
    const val SUPPORTED_PROTOCOL_VERSION = 0
    const val PK_FINGERPRINT_BYTES = 8

    fun parse(attributes: Map<String, ByteArray?>): DiscoveredHostTxt? {
        val versionStr = attributes["v"]?.toString(Charsets.UTF_8)?.trim() ?: return null
        val version = versionStr.toIntOrNull() ?: return null
        if (version != SUPPORTED_PROTOCOL_VERSION) return null

        val name = attributes["name"]?.toString(Charsets.UTF_8)?.trim()
        if (name.isNullOrEmpty()) return null

        val pk = attributes["pk"]?.toString(Charsets.UTF_8)?.trim()
        if (pk.isNullOrEmpty()) return null
        val decoded = try {
            Base64.getUrlDecoder().decode(pk)
        } catch (_: IllegalArgumentException) {
            return null
        }
        if (decoded.size != PK_FINGERPRINT_BYTES) return null

        return DiscoveredHostTxt(
            protocolVersion = version,
            hostName = name,
            pkFingerprint = pk,
        )
    }
}

class SerializedResolveQueue<T>(
    private val keyOf: (T) -> String,
    private val dispatch: (T) -> Unit,
) {
    private val lock = Any()
    private val pending = ArrayDeque<T>()
    private val queuedKeys = HashSet<String>()
    private var activeKey: String? = null

    val isBusy: Boolean
        get() = synchronized(lock) { activeKey != null }

    fun enqueue(item: T) {
        val toRun: T? = synchronized(lock) {
            val key = keyOf(item)
            if (key == activeKey || !queuedKeys.add(key)) return@synchronized null
            if (activeKey == null) {
                activeKey = key
                queuedKeys.remove(key)
                item
            } else {
                pending.addLast(item)
                null
            }
        }
        if (toRun != null) dispatch(toRun)
    }

    fun onFinished(key: String) {
        val next: T? = synchronized(lock) {
            if (activeKey != key) return@synchronized null
            val item = pending.removeFirstOrNull()
            if (item == null) {
                activeKey = null
                null
            } else {
                val nextKey = keyOf(item)
                queuedKeys.remove(nextKey)
                activeKey = nextKey
                item
            }
        }
        if (next != null) dispatch(next)
    }

    fun clear() {
        synchronized(lock) {
            pending.clear()
            queuedKeys.clear()
            activeKey = null
        }
    }
}

class NsdMdnsDiscovery(
    context: Context,
) {
    private val appContext = context.applicationContext
    private val nsdManager = appContext.getSystemService(Context.NSD_SERVICE) as? NsdManager
    private val multicastLock: WifiManager.MulticastLock? =
        (appContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager)
            ?.createMulticastLock("Thumbwave::MdnsDiscovery")
            ?.apply { setReferenceCounted(false) }

    private val stateLock = Any()
    private var callbackExecutor: java.util.concurrent.ExecutorService? = null
    private val discovered = ConcurrentHashMap<String, DiscoveredHost>()
    private val api34Callbacks = ConcurrentHashMap<String, NsdManager.ServiceInfoCallback>()

    private val _hosts = MutableStateFlow<List<DiscoveredHost>>(emptyList())
    val hosts: StateFlow<List<DiscoveredHost>> = _hosts.asStateFlow()

    @Volatile
    private var discoveryListener: NsdManager.DiscoveryListener? = null

    private val legacyQueue = SerializedResolveQueue<NsdServiceInfo>(
        keyOf = { it.serviceName },
        dispatch = { info -> resolveLegacy(info) },
    )

    fun start() {
        val mgr = nsdManager ?: return
        val listener: NsdManager.DiscoveryListener = synchronized(stateLock) {
            if (discoveryListener != null) return
            if (multicastLock?.isHeld == false) {
                multicastLock.acquire()
            }
            if (callbackExecutor == null || callbackExecutor?.isShutdown == true) {
                callbackExecutor = Executors.newSingleThreadExecutor()
            }
            val l = object : NsdManager.DiscoveryListener {
                override fun onDiscoveryStarted(serviceType: String) = Unit
                override fun onDiscoveryStopped(serviceType: String) = Unit
                override fun onStartDiscoveryFailed(serviceType: String, errorCode: Int) {
                    stop()
                }

                override fun onStopDiscoveryFailed(serviceType: String, errorCode: Int) {
                    synchronized(stateLock) { discoveryListener = null }
                }

                override fun onServiceFound(serviceInfo: NsdServiceInfo) {
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                        registerApi34Callback(mgr, serviceInfo)
                    } else if (discoveryListener != null) {
                        legacyQueue.enqueue(serviceInfo)
                    }
                }

                override fun onServiceLost(serviceInfo: NsdServiceInfo) {
                    val name = serviceInfo.serviceName
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                        api34Callbacks.remove(name)?.let { cb ->
                            runCatching { mgr.unregisterServiceInfoCallback(cb) }
                        }
                    }
                    if (discovered.remove(name) != null) {
                        publish()
                    }
                }
            }
            discoveryListener = l
            l
        }
        runCatching {
            mgr.discoverServices(MdnsTxtParser.SERVICE_TYPE, NsdManager.PROTOCOL_DNS_SD, listener)
        }.onFailure {
            stop()
        }
    }

    fun stop() {
        val mgr = nsdManager
        val listener: NsdManager.DiscoveryListener?
        val callbacksToUnregister: List<NsdManager.ServiceInfoCallback>
        val execToShutdown: java.util.concurrent.ExecutorService?
        synchronized(stateLock) {
            listener = discoveryListener
            discoveryListener = null
            callbacksToUnregister = api34Callbacks.values.toList()
            api34Callbacks.clear()
            execToShutdown = callbackExecutor
            callbackExecutor = null
            releaseMulticastLock()
        }
        if (mgr != null && listener != null) {
            runCatching { mgr.stopServiceDiscovery(listener) }
        }
        if (mgr != null && Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            for (cb in callbacksToUnregister) {
                runCatching { mgr.unregisterServiceInfoCallback(cb) }
            }
        }
        execToShutdown?.shutdownNow()
        legacyQueue.clear()
        discovered.clear()
        publish()
    }

    @RequiresApi(Build.VERSION_CODES.UPSIDE_DOWN_CAKE)
    private fun registerApi34Callback(mgr: NsdManager, serviceInfo: NsdServiceInfo) {
        val name = serviceInfo.serviceName
        val cb = object : NsdManager.ServiceInfoCallback {
            override fun onServiceInfoCallbackRegistrationFailed(errorCode: Int) {
                api34Callbacks.remove(name, this)
            }

            override fun onServiceUpdated(updated: NsdServiceInfo) {
                if (discoveryListener == null || updated.port <= 0) return
                val addresses = updated.hostAddresses
                    .mapNotNull { it.hostAddress }
                    .map { HostAddress(it, updated.port) }
                upsert(updated.serviceName, updated.attributes, addresses)
            }

            override fun onServiceLost() {
                if (discovered.remove(name) != null) {
                    publish()
                }
            }

            override fun onServiceInfoCallbackUnregistered() {
                api34Callbacks.remove(name, this)
            }
        }
        synchronized(stateLock) {
            if (discoveryListener == null) return
            val exec = callbackExecutor ?: return
            val prev = api34Callbacks.put(name, cb)
            if (prev != null) {
                runCatching { mgr.unregisterServiceInfoCallback(prev) }
            }
            runCatching {
                mgr.registerServiceInfoCallback(serviceInfo, exec, cb)
            }.onFailure {
                api34Callbacks.remove(name, cb)
            }
        }
    }

    @Suppress("DEPRECATION")
    private fun resolveLegacy(serviceInfo: NsdServiceInfo) {
        val mgr = nsdManager ?: run {
            legacyQueue.onFinished(serviceInfo.serviceName)
            return
        }
        val name = serviceInfo.serviceName
        val listener = object : NsdManager.ResolveListener {
            override fun onResolveFailed(info: NsdServiceInfo, errorCode: Int) {
                legacyQueue.onFinished(name)
            }

            override fun onServiceResolved(resolved: NsdServiceInfo) {
                if (discoveryListener != null) {
                    val hostAddr = resolved.host?.hostAddress
                    if (hostAddr != null && resolved.port > 0) {
                        upsert(
                            serviceName = resolved.serviceName,
                            attributes = resolved.attributes,
                            addresses = listOf(HostAddress(hostAddr, resolved.port)),
                        )
                    }
                }
                legacyQueue.onFinished(name)
            }
        }
        runCatching {
            mgr.resolveService(serviceInfo, listener)
        }.onFailure {
            legacyQueue.onFinished(name)
        }
    }

    private fun upsert(
        serviceName: String,
        attributes: Map<String, ByteArray?>,
        addresses: List<HostAddress>,
    ) {
        if (addresses.isEmpty()) return
        val txt = MdnsTxtParser.parse(attributes) ?: return
        discovered[serviceName] = DiscoveredHost(
            serviceName = serviceName,
            hostName = txt.hostName,
            pkFingerprint = txt.pkFingerprint,
            addresses = addresses,
        )
        publish()
    }

    private fun publish() {
        _hosts.value = discovered.values.sortedBy { it.hostName.lowercase() }
    }

    private fun releaseMulticastLock() {
        if (multicastLock?.isHeld == true) {
            multicastLock.release()
        }
    }
}
