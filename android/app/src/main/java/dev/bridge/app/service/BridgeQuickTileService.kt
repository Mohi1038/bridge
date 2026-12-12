package dev.bridge.app.service

import android.app.PendingIntent
import android.content.Intent
import android.os.Build
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import dev.bridge.app.MainActivity
import dev.bridge.app.data.BridgeRepository

/**
 * Android pull-down Quick Settings Tile that opens the Scan / Push Clipboard actions.
 */
class BridgeQuickTileService : TileService() {
    companion object {
        const val ACTION_QUICK_SEND = "dev.bridge.app.QUICK_SEND"
    }

    override fun onStartListening() {
        super.onStartListening()
        val tile = qsTile ?: return
        val primaryPeerName = runCatching {
            BridgeRepository(applicationContext).trustedDevices.value
                .firstOrNull { !it.revoked }?.name
        }.getOrNull()

        tile.state = Tile.STATE_ACTIVE
        tile.label = "Bridge"
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            tile.subtitle = primaryPeerName ?: "Send / Scan"
        }
        tile.updateTile()
    }

    override fun onClick() {
        super.onClick()
        val launchIntent = Intent(this, MainActivity::class.java).apply {
            action = ACTION_QUICK_SEND
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP)
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            val pi = PendingIntent.getActivity(
                this,
                53319,
                launchIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
            startActivityAndCollapse(pi)
        } else {
            @Suppress("DEPRECATION")
            startActivityAndCollapse(launchIntent)
        }
    }
}
