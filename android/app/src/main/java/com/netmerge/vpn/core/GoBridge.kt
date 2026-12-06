package com.netmerge.vpn.core

import android.content.Context
import android.net.ConnectivityManager
import android.os.Build
import android.system.OsConstants
import androidx.annotation.Keep
import java.net.InetSocketAddress

@Keep
object GoBridge {
    init {
        System.loadLibrary("netmerge")
    }

    @Volatile
    private var appContext: Context? = null

    @Volatile
    private var protectFn: ((Int) -> Boolean)? = null

    fun attachService(ctx: Context, protector: ((Int) -> Boolean)?) {
        appContext = ctx.applicationContext
        protectFn = protector
    }

    @JvmStatic
    fun protectSocket(fd: Int): Boolean {
        val fn = protectFn ?: return true
        return try {
            fn(fd)
        } catch (_: Throwable) {
            false
        }
    }

    @JvmStatic
    fun resolveOwnerUid(proto: Int, srcIp: String, srcPort: Int, dstIp: String, dstPort: Int): Int {
        val ctx = appContext ?: return -1
        return try {
            val cm = ctx.getSystemService(ConnectivityManager::class.java) ?: return -1
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                val p = if (proto == 17) OsConstants.IPPROTO_UDP else OsConstants.IPPROTO_TCP
                cm.getConnectionOwnerUid(
                    p,
                    InetSocketAddress(srcIp, srcPort),
                    InetSocketAddress(dstIp, dstPort)
                )
            } else {
                -1
            }
        } catch (_: Throwable) {
            -1
        }
    }

    @JvmStatic external fun nativeStart(tunFd: Int, mtu: Int, configJson: String): String
    @JvmStatic external fun nativeStop()
    @JvmStatic external fun nativeUpdateNetworks(netsJson: String)
    @JvmStatic external fun nativeUpdateConfig(configJson: String): String
    @JvmStatic external fun nativeGetState(): String
    @JvmStatic external fun nativeSpeedTest(action: String, mode: String)
    @JvmStatic external fun nativeParseInput(text: String): String
    @JvmStatic external fun nativeFetchSubscription(url: String): String
    @JvmStatic external fun nativePingNode(rawUri: String): Int
}
