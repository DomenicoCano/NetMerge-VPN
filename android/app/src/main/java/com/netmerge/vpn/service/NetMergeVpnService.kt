package com.netmerge.vpn.service

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.VpnService
import android.os.Build
import android.os.ParcelFileDescriptor
import androidx.core.app.NotificationCompat
import com.netmerge.vpn.MainActivity
import com.netmerge.vpn.R
import com.netmerge.vpn.core.AppBypassMode
import com.netmerge.vpn.core.AppPrefs
import com.netmerge.vpn.core.GoBridge
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import org.json.JSONObject
import java.util.Locale

object EngineStateBus {
    private val _stateJson = MutableStateFlow("{}")
    val stateJson: StateFlow<String> = _stateJson

    private val _isRunning = MutableStateFlow(false)
    val isRunning: StateFlow<Boolean> = _isRunning

    fun publish(running: Boolean, json: String) {
        _isRunning.value = running
        _stateJson.value = json
    }
}

class NetMergeVpnService : VpnService() {

    companion object {
        const val ACTION_START = "com.netmerge.vpn.START"
        const val ACTION_STOP = "com.netmerge.vpn.STOP"
        const val ACTION_TOGGLE_VPN = "com.netmerge.vpn.TOGGLE_VPN"
        const val ACTION_REFRESH_CONFIG = "com.netmerge.vpn.REFRESH_CONFIG"
        const val ACTION_REBUILD_TUN = "com.netmerge.vpn.REBUILD_TUN"

        private const val CHANNEL_ID = "netmerge_vpn_status"
        private const val NOTIF_ID = 1042

        @Volatile
        var current: NetMergeVpnService? = null
            private set

        fun sendAction(ctx: Context, action: String) {
            val intent = Intent(ctx, NetMergeVpnService::class.java).apply { this.action = action }
            if (action == ACTION_START && Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                ctx.startForegroundService(intent)
            } else {
                ctx.startService(intent)
            }
        }
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private lateinit var prefs: AppPrefs
    private var tracker: MultiNetworkTracker? = null
    private var tunPfd: ParcelFileDescriptor? = null
    @Volatile
    private var engineActive = false
    private var pollJob: Job? = null
    private var lastConfigError: String = ""

    override fun onCreate() {
        super.onCreate()
        current = this
        prefs = AppPrefs(this)
        GoBridge.attachService(this) { fd -> protect(fd) }
        ensureChannel()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                stopEngine()
                stopSelf()
                return START_NOT_STICKY
            }
            ACTION_TOGGLE_VPN -> {
                val cur = prefs.load()
                val next = cur.copy(vpnEnabled = !cur.vpnEnabled)
                prefs.save(next)
                if (engineActive) {
                    scope.launch {
                        lastConfigError = GoBridge.nativeUpdateConfig(prefs.toGoEngineConfigJson(next, merging = true))
                        pushState()
                    }
                } else {
                    startEngine()
                }
            }
            ACTION_REFRESH_CONFIG -> {
                if (engineActive) {
                    val cur = prefs.load()
                    scope.launch {
                        lastConfigError = GoBridge.nativeUpdateConfig(prefs.toGoEngineConfigJson(cur, merging = true))
                        pushState()
                    }
                }
            }
            ACTION_REBUILD_TUN -> {
                if (engineActive) {
                    stopEngine()
                    startEngine()
                }
            }
            else -> startEngine()
        }
        return START_STICKY
    }

    override fun onRevoke() {
        stopEngine()
        stopSelf()
        super.onRevoke()
    }

    override fun onDestroy() {
        stopEngine()
        if (current === this) current = null
        scope.cancel()
        super.onDestroy()
    }

    private fun startEngine() {
        if (engineActive) return

        val initNotif = buildNotification("Запуск NetMerge VPN...", 0.0, 0.0, prefs.load().vpnEnabled)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(NOTIF_ID, initNotif, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(NOTIF_ID, initNotif)
        }

        val settings = prefs.load()
        val builder = Builder()
            .setSession("NetMerge VPN")
            .setMtu(1500)
            .addAddress("198.18.0.1", 24)
            .addRoute("0.0.0.0", 1)
            .addRoute("128.0.0.0", 1)
            .addAddress("fd6e:6d65:7267::1", 64)
            .addRoute("::", 1)
            .addRoute("8000::", 1)
            .addDnsServer("77.88.8.8")
            .addDnsServer("8.8.8.8")

        settings.appModes.forEach { (pkg, mode) ->
            if (mode == AppBypassMode.EXCLUDE_TUN && pkg != packageName) {
                runCatching { builder.addDisallowedApplication(pkg) }
            }
        }

        val pfd = try {
            builder.establish()
        } catch (_: Throwable) {
            null
        }
        if (pfd == null) {
            lastConfigError = "Не выдано системное разрешение VPN"
            stopForeground(STOP_FOREGROUND_REMOVE)
            stopSelf()
            return
        }

        tunPfd = pfd
        val rawFd = pfd.detachFd()
        tunPfd = null // fd ownership moved to Go fdbased device

        val cfgJson = prefs.toGoEngineConfigJson(settings, merging = true)
        lastConfigError = GoBridge.nativeStart(rawFd, 1500, cfgJson)
        engineActive = true

        val t = MultiNetworkTracker(this) { netsJson ->
            GoBridge.nativeUpdateNetworks(netsJson)
        }
        tracker = t
        t.start()

        EngineStateBus.publish(true, GoBridge.nativeGetState())
        QuickTileService.requestSync(this)

        pollJob?.cancel()
        pollJob = scope.launch {
            var tickCount = 0
            while (isActive) {
                pushState()
                tickCount++
                if (tickCount % 2 == 0) {
                    updateNotificationFromState()
                }
                delay(1000)
            }
        }
    }

    private fun stopEngine() {
        engineActive = false
        pollJob?.cancel()
        pollJob = null
        tracker?.stop()
        tracker = null
        runCatching { GoBridge.nativeStop() }
        runCatching { tunPfd?.close() }
        tunPfd = null
        EngineStateBus.publish(false, "{}")
        QuickTileService.requestSync(this)
        stopForeground(STOP_FOREGROUND_REMOVE)
    }

    private fun pushState() {
        val raw = runCatching { GoBridge.nativeGetState() }.getOrDefault("{}")
        EngineStateBus.publish(true, raw)
    }

    private fun updateNotificationFromState() {
        val json = EngineStateBus.stateJson.value
        runCatching {
            val o = JSONObject(json)
            val down = o.optDouble("total_down_mbps", 0.0)
            val up = o.optDouble("total_up_mbps", 0.0)
            val vpnOn = o.optBoolean("vpn_enabled", false)
            val vpnText = o.optString("vpn_status_text", "")
            val status = if (vpnText.isNotBlank()) vpnText else if (vpnOn) "VPN активен" else "Без VPN (Wi-Fi + 4G)"
            val nm = getSystemService(NotificationManager::class.java)
            nm?.notify(NOTIF_ID, buildNotification(status, down, up, vpnOn))
        }
    }

    private fun ensureChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val nm = getSystemService(NotificationManager::class.java) ?: return
            if (nm.getNotificationChannel(CHANNEL_ID) == null) {
                nm.createNotificationChannel(
                    NotificationChannel(
                        CHANNEL_ID,
                        "Состояние NetMerge VPN",
                        NotificationManager.IMPORTANCE_LOW
                    ).apply {
                        setShowBadge(false)
                    }
                )
            }
        }
    }

    private fun buildNotification(statusText: String, downMbps: Double, upMbps: Double, vpnOn: Boolean): Notification {
        val openIntent = PendingIntent.getActivity(
            this, 0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
        )
        val toggleVpnIntent = PendingIntent.getService(
            this, 1,
            Intent(this, NetMergeVpnService::class.java).apply { action = ACTION_TOGGLE_VPN },
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
        )
        val stopIntent = PendingIntent.getService(
            this, 2,
            Intent(this, NetMergeVpnService::class.java).apply { action = ACTION_STOP },
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
        )

        val speedLine = String.format(Locale.US, "↓ %.1f ↑ %.1f Мбит/с · %s", downMbps, upMbps, statusText)
        val vpnActionLabel = if (vpnOn) "Выкл VPN" else "Вкл VPN"

        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_tile_netmerge)
            .setContentTitle("NetMerge VPN")
            .setContentText(speedLine)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(openIntent)
            .addAction(0, vpnActionLabel, toggleVpnIntent)
            .addAction(0, "Остановить", stopIntent)
            .build()
    }
}
