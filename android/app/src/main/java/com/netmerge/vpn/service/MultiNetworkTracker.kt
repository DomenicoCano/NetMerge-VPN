package com.netmerge.vpn.service

import android.content.Context
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.telephony.TelephonyManager
import org.json.JSONArray
import org.json.JSONObject
import java.net.Inet4Address
import java.net.Inet6Address
import java.util.concurrent.ConcurrentHashMap

data class TrackedLink(
    val key: String,
    val name: String,
    val alias: String,
    val kind: String,
    val carrier: String,
    val netHandle: Long,
    val ipv4: String,
    val ipv6: String,
    val dns: List<String>,
    val phone: Boolean
)

class MultiNetworkTracker(
    private val context: Context,
    private val onChanged: (String) -> Unit
) {
    private val cm = context.getSystemService(ConnectivityManager::class.java)
    private val tm = context.getSystemService(TelephonyManager::class.java)

    private val links = ConcurrentHashMap<String, TrackedLink>()
    private val netMap = ConcurrentHashMap<Long, String>() // networkHandle -> slot key

    @Volatile
    private var started = false

    private val wifiCb = makeCallback("wifi", "Wi-Fi", "wifi", phone = false)
    private val cellCb = makeCallback("cell", "Мобильная сеть 4G/5G", "phone", phone = true)
    private val ethCb = makeCallback("eth", "USB / Ethernet", "ethernet", phone = false)

    fun start() {
        if (started || cm == null) return
        started = true

        val wifiReq = NetworkRequest.Builder()
            .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
            .build()

        val cellReq = NetworkRequest.Builder()
            .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .addTransportType(NetworkCapabilities.TRANSPORT_CELLULAR)
            .build()

        val ethReq = NetworkRequest.Builder()
            .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .addTransportType(NetworkCapabilities.TRANSPORT_ETHERNET)
            .build()

        runCatching { cm.requestNetwork(wifiReq, wifiCb) }
        runCatching { cm.requestNetwork(cellReq, cellCb) }
        runCatching { cm.registerNetworkCallback(ethReq, ethCb) }
    }

    fun stop() {
        if (!started || cm == null) return
        started = false
        runCatching { cm.unregisterNetworkCallback(wifiCb) }
        runCatching { cm.unregisterNetworkCallback(cellCb) }
        runCatching { cm.unregisterNetworkCallback(ethCb) }
        links.clear()
        netMap.clear()
        emitLocked()
    }

    private fun makeCallback(slotKey: String, defaultAlias: String, kind: String, phone: Boolean) =
        object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                refresh(slotKey, defaultAlias, kind, phone, network)
            }

            override fun onLinkPropertiesChanged(network: Network, linkProperties: LinkProperties) {
                updateFromLP(slotKey, defaultAlias, kind, phone, network, linkProperties)
            }

            override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) {
                refresh(slotKey, defaultAlias, kind, phone, network)
            }

            override fun onLost(network: Network) {
                val handle = network.networkHandle
                val existingKey = netMap.remove(handle)
                if (existingKey == slotKey) {
                    links.remove(slotKey)
                    emitLocked()
                }
            }

            override fun onUnavailable() {
                links.remove(slotKey)
                emitLocked()
            }
        }

    private fun refresh(slotKey: String, defaultAlias: String, kind: String, phone: Boolean, network: Network) {
        val lp = cm?.getLinkProperties(network) ?: return
        updateFromLP(slotKey, defaultAlias, kind, phone, network, lp)
    }

    private fun updateFromLP(
        slotKey: String,
        defaultAlias: String,
        kind: String,
        phone: Boolean,
        network: Network,
        lp: LinkProperties
    ) {
        val handle = network.networkHandle
        netMap[handle] = slotKey

        val allAddrs = lp.linkAddresses
        var ip4 = ""
        var ip6 = ""
        for (la in allAddrs) {
            val addr = la.address
            if (addr.isLoopbackAddress || addr.isLinkLocalAddress) continue
            if (addr is Inet4Address && ip4.isEmpty()) {
                ip4 = addr.hostAddress ?: ""
            } else if (addr is Inet6Address && ip6.isEmpty()) {
                ip6 = addr.hostAddress?.substringBefore('%') ?: ""
            }
        }
        // Carrier networks with 464XLAT (clat4) often route IPv4 over IPv6 without listing 192.0.0.4 before first dial.
        if (ip4.isEmpty() && phone) {
            ip4 = "192.0.0.4"
        }

        val dnsList = lp.dnsServers.mapNotNull { it.hostAddress?.substringBefore('%') }.distinct()
        val ifName = lp.interfaceName?.takeIf { it.isNotBlank() } ?: slotKey
        val carrier = if (phone) {
            tm?.networkOperatorName?.takeIf { it.isNotBlank() } ?: "4G LTE / 5G"
        } else {
            if (kind == "wifi") "Wi-Fi точка доступа" else "Проводная сеть"
        }

        links[slotKey] = TrackedLink(
            key = slotKey,
            name = ifName,
            alias = defaultAlias,
            kind = kind,
            carrier = carrier,
            netHandle = handle,
            ipv4 = ip4,
            ipv6 = ip6,
            dns = dnsList,
            phone = phone
        )
        emitLocked()
    }

    @Synchronized
    private fun emitLocked() {
        val arr = JSONArray()
        for (l in links.values.sortedBy { it.key }) {
            arr.put(JSONObject().apply {
                put("name", l.name)
                put("alias", l.alias)
                put("kind", l.kind)
                put("carrier", l.carrier)
                put("net_handle", l.netHandle)
                put("ipv4", l.ipv4)
                put("ipv6", l.ipv6)
                put("dns", JSONArray(l.dns))
                put("phone", l.phone)
            })
        }
        onChanged(arr.toString())
    }
}
