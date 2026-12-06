package com.netmerge.vpn.service

import android.content.ComponentName
import android.content.Context
import android.net.VpnService
import android.os.Build
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import com.netmerge.vpn.MainActivity

class QuickTileService : TileService() {

    companion object {
        fun requestSync(ctx: Context) {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
                runCatching {
                    requestListeningState(ctx, ComponentName(ctx, QuickTileService::class.java))
                }
            }
        }
    }

    override fun onStartListening() {
        super.onStartListening()
        syncTile()
    }

    override fun onClick() {
        super.onClick()
        val running = EngineStateBus.isRunning.value
        if (running) {
            NetMergeVpnService.sendAction(this, NetMergeVpnService.ACTION_STOP)
            syncTile(false)
        } else {
            val prep = VpnService.prepare(this)
            if (prep != null) {
                // System VPN consent required first -> open UI cleanly
                val i = android.content.Intent(this, MainActivity::class.java).apply {
                    addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK)
                }
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                    val pi = android.app.PendingIntent.getActivity(
                        this, 10, i, android.app.PendingIntent.FLAG_IMMUTABLE
                    )
                    startActivityAndCollapse(pi)
                } else {
                    @Suppress("DEPRECATION")
                    startActivityAndCollapse(i)
                }
            } else {
                NetMergeVpnService.sendAction(this, NetMergeVpnService.ACTION_START)
                syncTile(true)
            }
        }
    }

    private fun syncTile(forceState: Boolean? = null) {
        val tile = qsTile ?: return
        val on = forceState ?: EngineStateBus.isRunning.value
        tile.state = if (on) Tile.STATE_ACTIVE else Tile.STATE_INACTIVE
        tile.label = if (on) "NetMerge Вкл" else "NetMerge VPN"
        tile.updateTile()
    }
}
