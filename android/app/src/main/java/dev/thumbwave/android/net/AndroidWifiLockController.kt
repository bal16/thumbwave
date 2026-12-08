package dev.thumbwave.android.net

import android.content.Context
import android.net.wifi.WifiManager
import dev.thumbwave.android.session.WifiLockController

class AndroidWifiLockController(
    context: Context,
) : WifiLockController {

    private val wifiLock: WifiManager.WifiLock? =
        (context.applicationContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager)
            ?.createWifiLock(WifiManager.WIFI_MODE_FULL_LOW_LATENCY, LOCK_TAG)
            ?.apply { setReferenceCounted(false) }

    @Synchronized
    override fun acquire() {
        val lock = wifiLock ?: return
        if (!lock.isHeld) {
            lock.acquire()
        }
    }

    @Synchronized
    override fun release() {
        val lock = wifiLock ?: return
        if (lock.isHeld) {
            lock.release()
        }
    }

    companion object {
        private const val LOCK_TAG = "Thumbwave::LowLatencySession"
    }
}
