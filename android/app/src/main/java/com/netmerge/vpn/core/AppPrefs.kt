package com.netmerge.vpn.core

import android.content.Context
import android.content.pm.PackageManager
import org.json.JSONArray
import org.json.JSONObject

data class VpnNode(
    val id: String,
    val name: String,
    val protocol: String,
    val host: String,
    val port: Int,
    val rawUri: String,
    val summary: String,
    val pingMs: Int = 0
)

enum class AppBypassMode(val code: String) {
    VIA_VPN("vpn"),
    BYPASS_ACCEL("bypass"),
    EXCLUDE_TUN("exclude");

    companion object {
        fun fromCode(c: String?): AppBypassMode = entries.firstOrNull { it.code == c } ?: VIA_VPN
    }
}

data class PersistedSettings(
    val vpnEnabled: Boolean = false,
    val activeNodeId: String = "",
    val subscriptionUrl: String = "",
    val externalSocks: String = "",
    val killSwitch: Boolean = false,
    val strategy: String = "smart",
    val gameMode: Boolean = true,
    val v6Mode: String = "auto",
    val disabledNics: Set<String> = emptySet(),
    val limitsMbps: Map<String, Double> = emptyMap(),
    val dataCapsGb: Map<String, Double> = emptyMap(),
    val nodes: List<VpnNode> = emptyList(),
    val appModes: Map<String, AppBypassMode> = emptyMap()
)

class AppPrefs(context: Context) {
    private val prefs = context.applicationContext.getSharedPreferences("netmerge_prefs", Context.MODE_PRIVATE)
    private val pm = context.applicationContext.packageManager

    fun load(): PersistedSettings {
        val raw = prefs.getString("settings_v1", null) ?: return PersistedSettings()
        return try {
            val o = JSONObject(raw)
            val disabled = mutableSetOf<String>()
            o.optJSONArray("disabled_nics")?.let { arr ->
                for (i in 0 until arr.length()) disabled.add(arr.optString(i))
            }
            val limits = mutableMapOf<String, Double>()
            o.optJSONObject("limits_mbps")?.let { lm ->
                lm.keys().forEach { k -> limits[k] = lm.optDouble(k, 0.0) }
            }
            val caps = mutableMapOf<String, Double>()
            o.optJSONObject("data_caps_gb")?.let { cm ->
                cm.keys().forEach { k -> caps[k] = cm.optDouble(k, 0.0) }
            }
            val nodes = mutableListOf<VpnNode>()
            o.optJSONArray("nodes")?.let { arr ->
                for (i in 0 until arr.length()) {
                    val n = arr.optJSONObject(i) ?: continue
                    nodes.add(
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
            }
            val appModes = mutableMapOf<String, AppBypassMode>()
            o.optJSONObject("app_modes")?.let { am ->
                am.keys().forEach { pkg -> appModes[pkg] = AppBypassMode.fromCode(am.optString(pkg)) }
            }
            PersistedSettings(
                vpnEnabled = o.optBoolean("vpn_enabled", false),
                activeNodeId = o.optString("active_node_id", ""),
                subscriptionUrl = o.optString("subscription_url", ""),
                externalSocks = o.optString("external_socks", ""),
                killSwitch = o.optBoolean("kill_switch", false),
                strategy = o.optString("strategy", "smart"),
                gameMode = o.optBoolean("game_mode", true),
                v6Mode = o.optString("v6_mode", "auto"),
                disabledNics = disabled,
                limitsMbps = limits,
                dataCapsGb = caps,
                nodes = nodes,
                appModes = appModes
            )
        } catch (_: Throwable) {
            PersistedSettings()
        }
    }

    fun save(s: PersistedSettings) {
        val o = JSONObject()
        o.put("vpn_enabled", s.vpnEnabled)
        o.put("active_node_id", s.activeNodeId)
        o.put("subscription_url", s.subscriptionUrl)
        o.put("external_socks", s.externalSocks)
        o.put("kill_switch", s.killSwitch)
        o.put("strategy", s.strategy)
        o.put("game_mode", s.gameMode)
        o.put("v6_mode", s.v6Mode)

        o.put("disabled_nics", JSONArray(s.disabledNics.toList()))
        val lm = JSONObject().apply { s.limitsMbps.forEach { (k, v) -> put(k, v) } }
        o.put("limits_mbps", lm)
        val cm = JSONObject().apply { s.dataCapsGb.forEach { (k, v) -> put(k, v) } }
        o.put("data_caps_gb", cm)

        val na = JSONArray()
        s.nodes.forEach { n ->
            na.put(JSONObject().apply {
                put("id", n.id)
                put("name", n.name)
                put("protocol", n.protocol)
                put("host", n.host)
                put("port", n.port)
                put("raw_uri", n.rawUri)
                put("summary", n.summary)
                put("ping_ms", n.pingMs)
            })
        }
        o.put("nodes", na)

        val am = JSONObject().apply {
            s.appModes.forEach { (k, v) ->
                if (v != AppBypassMode.VIA_VPN) put(k, v.code)
            }
        }
        o.put("app_modes", am)
        prefs.edit().putString("settings_v1", o.toString()).apply()
    }

    fun toGoEngineConfigJson(s: PersistedSettings, merging: Boolean): String {
        val activeNode = s.nodes.firstOrNull { it.id == s.activeNodeId } ?: s.nodes.firstOrNull()
        val bypassUids = JSONArray()
        s.appModes.forEach { (pkg, mode) ->
            if (mode == AppBypassMode.BYPASS_ACCEL) {
                try {
                    val ai = if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.TIRAMISU) {
                        pm.getApplicationInfo(pkg, PackageManager.ApplicationInfoFlags.of(0))
                    } else {
                        @Suppress("DEPRECATION")
                        pm.getApplicationInfo(pkg, 0)
                    }
                    if (ai.uid > 0) bypassUids.put(ai.uid)
                } catch (_: Throwable) {
                }
            }
        }

        return JSONObject().apply {
            put("merging", merging)
            put("vpn_enabled", s.vpnEnabled)
            put("vpn_node_raw", activeNode?.rawUri ?: "")
            put("vpn_external_socks", s.externalSocks.trim())
            put("kill_switch", s.killSwitch)
            put("strategy", s.strategy)
            put("game_mode", s.gameMode)
            put("v6_mode", s.v6Mode)
            put("bypass_uids", bypassUids)
            put("disabled_nics", JSONArray(s.disabledNics.toList()))
            put("limits_mbps", JSONObject().apply { s.limitsMbps.forEach { (k, v) -> put(k, v) } })
            put("data_caps_gb", JSONObject().apply { s.dataCapsGb.forEach { (k, v) -> put(k, v) } })
        }.toString()
    }
}
