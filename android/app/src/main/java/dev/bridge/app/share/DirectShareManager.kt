package dev.bridge.app.share

import android.content.Context
import android.content.Intent
import androidx.core.app.Person
import androidx.core.content.pm.ShortcutInfoCompat
import androidx.core.content.pm.ShortcutManagerCompat
import androidx.core.graphics.drawable.IconCompat
import dev.bridge.app.MainActivity
import dev.bridge.app.R
import dev.bridge.app.data.TrustedDevice

object DirectShareManager {
    const val SHARE_CATEGORY = "dev.bridge.app.category.SHARE_TARGET"
    const val SHORTCUT_PREFIX = "bridge_peer_"
    private const val MAX_DIRECT_SHARE_PEERS = 4

    fun syncShortcuts(context: Context, trustedDevices: List<TrustedDevice>) {
        runCatching {
            val ranked = trustedDevices
                .filter { !it.revoked }
                .sortedWith(compareByDescending<TrustedDevice> { it.favorite }.thenByDescending { it.lastSeenAt })
                .take(MAX_DIRECT_SHARE_PEERS)

            val shortcuts = ranked.map { dev ->
                ShortcutInfoCompat.Builder(context, "$SHORTCUT_PREFIX${dev.deviceId}")
                    .setShortLabel(dev.name.take(24).ifBlank { "Bridge Peer" })
                    .setLongLabel("Send to ${dev.name.ifBlank { "Bridge Peer" }}")
                    .setCategories(setOf(SHARE_CATEGORY))
                    .setLongLived(true)
                    .setPerson(Person.Builder().setName(dev.name.ifBlank { "Bridge Peer" }).build())
                    .setIcon(IconCompat.createWithResource(context, R.mipmap.ic_launcher))
                    .setIntent(
                        Intent(context, MainActivity::class.java).apply {
                            action = Intent.ACTION_SEND
                        },
                    )
                    .build()
            }

            ShortcutManagerCompat.removeAllDynamicShortcuts(context)
            if (shortcuts.isNotEmpty()) {
                ShortcutManagerCompat.addDynamicShortcuts(context, shortcuts)
            }
        }
    }

    fun extractTargetDeviceId(intent: Intent?): String? {
        val raw = intent?.getStringExtra(ShortcutManagerCompat.EXTRA_SHORTCUT_ID) ?: return null
        return if (raw.startsWith(SHORTCUT_PREFIX)) {
            raw.removePrefix(SHORTCUT_PREFIX).takeIf { it.isNotBlank() }
        } else {
            null
        }
    }
}
