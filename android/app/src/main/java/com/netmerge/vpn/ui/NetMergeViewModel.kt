package com.netmerge.vpn.ui

import android.app.Application
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.graphics.drawable.Drawable
import android.net.VpnService
import android.os.PowerManager
import android.provider.Settings
import androidx.core.net.toUri
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.netmerge.vpn.core.AppBypassMode
import com.netmerge.vpn.core.AppPrefs
import com.netmerge.vpn.core.GoBridge
import com.netmerge.vpn.core.PersistedSettings
import com.netmerge.vpn.core.VpnNode
import com.netmerge.vpn.service.EngineStateBus
import com.netmerge.vpn.service.NetMergeVpnService
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import org.json.JSONObject

data class AdapterUi(
    val name: String,
    val alias: String,
    val kind: String,
    val isp: String,
    val ip: String,
    val state: String,
    val enabled: Boolean,
    val downMbps: Double,
    val upMbps: Double,
    val active: Long,
    val weightPct: Int,
    val limitMbps: Double,
    val phone: Boolean,
    val pingMs: Double,
    val totalBytes: Long,
    val dataCapGb: Double,
    val capReached: Boolean
)

data class SpeedTestUi(
    val running: Boolean = false,
    val completed: Boolean = false,
    val progressPct: Double = 0.0,
    val currentMbps: Double = 0.0,
    val avgMbps: Double = 0.0,
    val peakMbps: Double = 0.0,
    val totalMb: Double = 0.0,
    val error: String = "",
    val adapterMbps: Map<String, Double> = emptyMap()
)

data class LiveUiState(
    val running: Boolean = false,
    val vpnActive: Boolean = false,
    val vpnStatusText: String = "Выключен",
    val lastError: String = "",
    val totalDownMbps: Double = 0.0,
    val totalUpMbps: Double = 0.0,
    val vpnDownMbps: Double = 0.0,
    val vpnUpMbps: Double = 0.0,
    val directDownMbps: Double = 0.0,
    val directUpMbps: Double = 0.0,
    val adapters: List<AdapterUi> = emptyList(),
    val speedTest: SpeedTestUi = SpeedTestUi()
)

data class InstalledAppItem(
    val packageName: String,
    val label: String,
    val isSystem: Boolean,
    val icon: Drawable?
)

class NetMergeViewModel(app: Application) : AndroidViewModel(app) {
    private val ctx = app.applicationContext
    private val prefs = AppPrefs(ctx)

    private val _settings = MutableStateFlow(prefs.load())
    val settings: StateFlow<PersistedSettings> = _settings

    private val _live = MutableStateFlow(LiveUiState())
    val live: StateFlow<LiveUiState> = _live

    private val _chartHistory = MutableStateFlow<Map<String, List<Float>>>(emptyMap())
    val chartHistory: StateFlow<Map<String, List<Float>>> = _chartHistory

    private val _installedApps = MutableStateFlow<List<InstalledAppItem>>(emptyList())
    val installedApps: StateFlow<List<InstalledAppItem>> = _installedApps

    private val _appsLoading = MutableStateFlow(false)
    val appsLoading: StateFlow<Boolean> = _appsLoading

    private val _busyMsg = MutableStateFlow<String?>(null)
    val busyMsg: StateFlow<String?> = _busyMsg

    private val _toastMsg = MutableStateFlow<String?>(null)
    val toastMsg: StateFlow<String?> = _toastMsg

    init {
        viewModelScope.launch {
            EngineStateBus.stateJson.collect { raw ->
                val running = EngineStateBus.isRunning.value
                val parsed = parseLiveJson(running, raw)
                _live.value = parsed
                if (running) {
                    appendHistory(parsed.adapters)
                }
            }
        }
    }

    fun clearToast() {
        _toastMsg.value = null
    }

    private fun updateSettings(pushToService: Boolean = true, rebuildTun: Boolean = false, transform: (PersistedSettings) -> PersistedSettings) {
        val next = transform(_settings.value)
        _settings.value = next
        prefs.save(next)
        if (EngineStateBus.isRunning.value) {
            if (rebuildTun) {
                NetMergeVpnService.sendAction(ctx, NetMergeVpnService.ACTION_REBUILD_TUN)
            } else if (pushToService) {
                NetMergeVpnService.sendAction(ctx, NetMergeVpnService.ACTION_REFRESH_CONFIG)
            }
        }
    }

    fun toggleStartStop(onNeedVpnPermission: (Intent) -> Unit) {
        if (EngineStateBus.isRunning.value) {
            NetMergeVpnService.sendAction(ctx, NetMergeVpnService.ACTION_STOP)
            return
        }
        val prep = VpnService.prepare(ctx)
        if (prep != null) {
            onNeedVpnPermission(prep)
        } else {
            NetMergeVpnService.sendAction(ctx, NetMergeVpnService.ACTION_START)
        }
    }

    fun onVpnPermissionGranted() {
        NetMergeVpnService.sendAction(ctx, NetMergeVpnService.ACTION_START)
    }

    fun setVpnEnabled(enabled: Boolean) {
        if (enabled && _settings.value.nodes.isEmpty() && _settings.value.externalSocks.isBlank()) {
            _toastMsg.value = "Сначала добавьте VPN-ключ или подписку на вкладке «VPN»"
        }
        updateSettings { it.copy(vpnEnabled = enabled) }
    }

    fun setStrategy(st: String) = updateSettings { it.copy(strategy = st) }
    fun setKillSwitch(on: Boolean) = updateSettings { it.copy(killSwitch = on) }
    fun setGameMode(on: Boolean) = updateSettings { it.copy(gameMode = on) }
    fun setV6Mode(mode: String) = updateSettings { it.copy(v6Mode = mode) }
    fun setExternalSocks(addr: String) = updateSettings { it.copy(externalSocks = addr.trim()) }
    fun selectNode(nodeId: String) = updateSettings { it.copy(activeNodeId = nodeId, externalSocks = "") }

    fun deleteNode(nodeId: String) = updateSettings { s ->
        val rem = s.nodes.filterNot { it.id == nodeId }
        val nextActive = if (s.activeNodeId == nodeId) rem.firstOrNull()?.id.orEmpty() else s.activeNodeId
        s.copy(nodes = rem, activeNodeId = nextActive)
    }

    fun toggleNicEnabled(nicName: String, enabled: Boolean) = updateSettings { s ->
        val next = s.disabledNics.toMutableSet()
        if (enabled) next.remove(nicName) else next.add(nicName)
        s.copy(disabledNics = next)
    }

    fun setNicLimitMbps(nicName: String, mbps: Double) = updateSettings { s ->
        val next = s.limitsMbps.toMutableMap()
        if (mbps <= 0) next.remove(nicName) else next[nicName] = mbps
        s.copy(limitsMbps = next)
    }

    fun setNicDataCapGb(nicName: String, gb: Double) = updateSettings { s ->
        val next = s.dataCapsGb.toMutableMap()
        if (gb <= 0) next.remove(nicName) else next[nicName] = gb
        s.copy(dataCapsGb = next)
    }

    fun setAppBypassMode(pkg: String, mode: AppBypassMode) {
        val prev = _settings.value.appModes[pkg] ?: AppBypassMode.VIA_VPN
        val needsTunRebuild = (prev == AppBypassMode.EXCLUDE_TUN) != (mode == AppBypassMode.EXCLUDE_TUN)
        updateSettings(rebuildTun = needsTunRebuild) { s ->
            val next = s.appModes.toMutableMap()
            if (mode == AppBypassMode.VIA_VPN) next.remove(pkg) else next[pkg] = mode
            s.copy(appModes = next)
        }
    }

    fun runSpeedTest(action: String, mode: String) {
        viewModelScope.launch(Dispatchers.IO) {
            GoBridge.nativeSpeedTest(action, mode)
        }
    }

    fun importClipboardText(text: String) {
        viewModelScope.launch(Dispatchers.IO) {
            val trimmed = text.trim()
            if (trimmed.startsWith("http://", ignoreCase = true) || trimmed.startsWith("https://", ignoreCase = true)) {
                fetchSubscriptionInternal(trimmed)
                return@launch
            }
            val raw = GoBridge.nativeParseInput(trimmed)
            val o = JSONObject(raw)
            val err = o.optString("error")
            if (err.isNotBlank()) {
                _toastMsg.value = err
                return@launch
            }
            val parsed = parseNodesArray(o.optJSONArray("nodes"))
            if (parsed.isEmpty()) {
                _toastMsg.value = "Не найдено подходящих VPN-ссылок"
                return@launch
            }
            mergeImportedNodes(parsed, subUrl = null)
            _toastMsg.value = "Добавлено серверов: ${parsed.size}"
        }
    }

    fun fetchSubscription(url: String) {
        viewModelScope.launch(Dispatchers.IO) {
            fetchSubscriptionInternal(url.trim())
        }
    }

    private suspend fun fetchSubscriptionInternal(url: String) {
        _busyMsg.value = "Загрузка подписки..."
        try {
            val raw = GoBridge.nativeFetchSubscription(url)
            val o = JSONObject(raw)
            val err = o.optString("error")
            if (err.isNotBlank()) {
                _toastMsg.value = err
                return
            }
            val parsed = parseNodesArray(o.optJSONArray("nodes"))
            if (parsed.isEmpty()) {
                _toastMsg.value = "Подписка не вернула ни одного сервера"
                return
            }
            mergeImportedNodes(parsed, subUrl = url)
            _toastMsg.value = "Подписка обновлена (${parsed.size} серверов)"
        } finally {
            _busyMsg.value = null
        }
    }

    private fun mergeImportedNodes(imported: List<VpnNode>, subUrl: String?) {
        updateSettings { s ->
            val merged = LinkedHashMap<String, VpnNode>()
            s.nodes.forEach { merged[it.id] = it }
            imported.forEach { merged[it.id] = it }
            val list = merged.values.toList()
            val active = if (s.activeNodeId.isBlank() || list.none { it.id == s.activeNodeId }) {
                imported.firstOrNull()?.id ?: list.firstOrNull()?.id.orEmpty()
            } else {
                s.activeNodeId
            }
            s.copy(
                nodes = list,
                activeNodeId = active,
                subscriptionUrl = subUrl ?: s.subscriptionUrl
            )
        }
    }

    fun pingAllNodes() {
        val list = _settings.value.nodes
        if (list.isEmpty()) return
        viewModelScope.launch(Dispatchers.IO) {
            _busyMsg.value = "Проверка пинга серверов..."
            try {
                val results = coroutineScope {
                    list.map { n ->
                        async { n.id to GoBridge.nativePingNode(n.rawUri) }
                    }.awaitAll().toMap()
                }
                updateSettings(pushToService = false) { s ->
                    s.copy(nodes = s.nodes.map { n -> n.copy(pingMs = results[n.id] ?: n.pingMs) })
                }
            } finally {
                _busyMsg.value = null
            }
        }
    }

    fun loadInstalledAppsIfNeeded() {
        if (_installedApps.value.isNotEmpty() || _appsLoading.value) return
        _appsLoading.value = true
        viewModelScope.launch(Dispatchers.IO) {
            try {
                val pm = ctx.packageManager
                val installed = if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.TIRAMISU) {
                    pm.getInstalledApplications(PackageManager.ApplicationInfoFlags.of(PackageManager.GET_META_DATA.toLong()))
                } else {
                    @Suppress("DEPRECATION")
                    pm.getInstalledApplications(PackageManager.GET_META_DATA)
                }
                val apps = installed
                    .filter { it.packageName != ctx.packageName }
                    .map { ai ->
                        val isSys = (ai.flags and ApplicationInfo.FLAG_SYSTEM) != 0 &&
                            (ai.flags and ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) == 0
                        val label = runCatching { pm.getApplicationLabel(ai).toString() }.getOrDefault(ai.packageName)
                        val icon = runCatching { pm.getApplicationIcon(ai) }.getOrNull()
                        InstalledAppItem(ai.packageName, label, isSys, icon)
                    }
                    .sortedWith(compareBy<InstalledAppItem> { it.isSystem }.thenBy { it.label.lowercase() })
                _installedApps.value = apps
            } finally {
                _appsLoading.value = false
            }
        }
    }

    fun isBatteryOptimizationIgnored(): Boolean {
        val pm = ctx.getSystemService(PowerManager::class.java) ?: return true
        return pm.isIgnoringBatteryOptimizations(ctx.packageName)
    }

    fun createBatterySettingsIntent(): Intent {
        return Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS).apply {
            data = "package:${ctx.packageName}".toUri()
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
    }

    private fun appendHistory(adapters: List<AdapterUi>) {
        val cur = _chartHistory.value.toMutableMap()
        val maxPts = 60
        adapters.filter { it.enabled }.forEach { a ->
            val list = (cur[a.name] ?: List(maxPts) { 0f }).toMutableList()
            list.add((a.downMbps + a.upMbps).toFloat())
            while (list.size > maxPts) list.removeAt(0)
            cur[a.name] = list
        }
        _chartHistory.value = cur
    }

    private fun parseNodesArray(arr: org.json.JSONArray?): List<VpnNode> {
        if (arr == null) return emptyList()
        val out = mutableListOf<VpnNode>()
        for (i in 0 until arr.length()) {
            val n = arr.optJSONObject(i) ?: continue
            out.add(
                VpnNode(
                    id = n.optString("id"),
                    name = n.optString("name"),
                    protocol = n.optString("protocol"),
                    host = n.optString("host"),
                    port = n.optInt("port"),
                    rawUri = n.optString("raw_uri"),
                    summary = n.optString("summary"),
                    pingMs = n.optInt("ping_ms", 0)
                )
            )
        }
        return out
    }

    private fun parseLiveJson(running: Boolean, raw: String): LiveUiState {
        if (raw.isBlank() || raw == "{}") {
            return LiveUiState(running = running)
        }
        return try {
            val o = JSONObject(raw)
            val vt = o.optJSONObject("vpn_traffic")
            val stObj = o.optJSONObject("speed_test")
            val adArr = o.optJSONArray("adapters")
            val adapters = mutableListOf<AdapterUi>()
            if (adArr != null) {
                for (i in 0 until adArr.length()) {
                    val a = adArr.optJSONObject(i) ?: continue
                    adapters.add(
                        AdapterUi(
                            name = a.optString("name"),
                            alias = a.optString("alias"),
                            kind = a.optString("kind"),
                            isp = a.optString("isp"),
                            ip = a.optString("ip"),
                            state = a.optString("state"),
                            enabled = a.optBoolean("enabled", true),
                            downMbps = a.optDouble("down_mbps", 0.0),
                            upMbps = a.optDouble("up_mbps", 0.0),
                            active = a.optLong("active", 0),
                            weightPct = a.optInt("weight_pct", 0),
                            limitMbps = a.optDouble("limit_mbps", 0.0),
                            phone = a.optBoolean("phone", false),
                            pingMs = a.optDouble("ping_ms", 0.0),
                            totalBytes = a.optLong("total_bytes", 0L),
                            dataCapGb = a.optDouble("data_cap_gb", 0.0),
                            capReached = a.optBoolean("cap_reached", false)
                        )
                    )
                }
            }
            val am = mutableMapOf<String, Double>()
            stObj?.optJSONObject("adapter_mbps")?.let { obj ->
                obj.keys().forEach { k -> am[k] = obj.optDouble(k, 0.0) }
            }
            val st = if (stObj != null) {
                SpeedTestUi(
                    running = stObj.optBoolean("running", false),
                    completed = stObj.optBoolean("completed", false),
                    progressPct = stObj.optDouble("progress_pct", 0.0),
                    currentMbps = stObj.optDouble("current_mbps", 0.0),
                    avgMbps = stObj.optDouble("avg_mbps", 0.0),
                    peakMbps = stObj.optDouble("peak_mbps", 0.0),
                    totalMb = stObj.optDouble("total_mb", 0.0),
                    error = stObj.optString("error", ""),
                    adapterMbps = am
                )
            } else SpeedTestUi()

            LiveUiState(
                running = o.optBoolean("running", running),
                vpnActive = o.optBoolean("vpn_active", false),
                vpnStatusText = o.optString("vpn_status_text", "Выключен"),
                lastError = o.optString("last_error", ""),
                totalDownMbps = o.optDouble("total_down_mbps", 0.0),
                totalUpMbps = o.optDouble("total_up_mbps", 0.0),
                vpnDownMbps = (vt?.optDouble("vpn_rate_in", 0.0) ?: 0.0) * 8.0 / 1e6,
                vpnUpMbps = (vt?.optDouble("vpn_rate_out", 0.0) ?: 0.0) * 8.0 / 1e6,
                directDownMbps = (vt?.optDouble("direct_rate_in", 0.0) ?: 0.0) * 8.0 / 1e6,
                directUpMbps = (vt?.optDouble("direct_rate_out", 0.0) ?: 0.0) * 8.0 / 1e6,
                adapters = adapters,
                speedTest = st
            )
        } catch (_: Throwable) {
            LiveUiState(running = running)
        }
    }
}
